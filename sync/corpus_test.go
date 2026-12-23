package sync_test

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/sync"
	"github.com/descoped/dkcp/validate"
)

// corpusRoots hold every manifest of this repository. They are read, never
// written.
var corpusRoots = []string{"../testdata/corpus", "../conformance"}

// The number of manifests in the corpus that can be synced. The others are
// fixtures of manifests that are refused. A test that syncs fewer has lost
// cases.
const minCorpusManifests = 250

// maxUnitsChanged is about how many units of one manifest are changed, each
// in a run of its own.
const maxUnitsChanged = 6

// eachCorpusManifest calls f for every manifest of the corpus that is
// accepted, in a tree made for it: a file with content of its own for every
// unit path, and a directory with two files for a path that ends in "/".
func eachCorpusManifest(t *testing.T, f func(t *testing.T, src string, root *os.Root, dir string)) {
	t.Helper()
	ran := 0
	for _, corpus := range corpusRoots {
		err := filepath.WalkDir(corpus, func(name string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(name, ".yaml") {
				return err
			}
			src, err := os.ReadFile(name)
			if err != nil {
				return err
			}
			m, ds := manifest.Parse(src, document.Limits{})
			if m == nil || diag.HasErrors(append(ds, validate.Validate(m, validate.Options{Now: now})...)) {
				return nil
			}
			ran++
			t.Run(filepath.ToSlash(name), func(t *testing.T) {
				root, dir := tree{}.build(t)
				for i, u := range m.Units.Value() {
					fill(t, dir, u.Path.Value(), i)
				}
				f(t, string(src), root, dir)
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if ran < minCorpusManifests {
		t.Errorf("%d manifests were synced, want at least %d", ran, minCorpusManifests)
	}
	t.Logf("%d manifests", ran)
}

// fill creates what a unit path names, as far as this platform can hold it.
func fill(t *testing.T, dir, name string, i int) {
	t.Helper()
	content := strings.Repeat("content "+strconv.Itoa(i)+"\n", i%7+1)
	p := filepath.Join(dir, filepath.FromSlash(name))
	if _, err := os.Lstat(p); err == nil || strings.ContainsAny(name, `<>:"|?*`) {
		return
	}
	files := []string{p}
	if strings.HasSuffix(name, "/") {
		files = []string{filepath.Join(p, "one.md"), filepath.Join(p, "sub", "two.md")}
	}
	for _, file := range files {
		// A path below a file of another unit cannot be made; the unit is
		// then one whose file is missing, which is a case as well.
		if os.MkdirAll(filepath.Dir(file), 0o755) == nil {
			_ = os.WriteFile(file, []byte(content), 0o644)
		}
	}
}

// Property: a second sync of the result changes nothing, on any later day,
// and the validator finds no computed field that disagrees with the tree.
func TestCorpusSyncTwice(t *testing.T) {
	eachCorpusManifest(t, func(t *testing.T, src string, root *os.Root, _ string) {
		for _, policy := range []sync.HashPolicy{sync.HashAll, sync.HashExisting} {
			p := plan(t, root, src, sync.Options{Hashes: policy})
			out := apply(t, p)
			again := plan(t, root, out, sync.Options{Hashes: policy, Now: now.AddDate(0, 1, 0)})
			if len(again.Changes()) != 0 {
				t.Errorf("the second run changes:\n%s", lines(again.Changes()))
			}
			if got := apply(t, again); got != out {
				t.Error("the second run gives other bytes")
			}
			for _, d := range validate.Validate(parse(t, out), validate.Options{Now: now, Root: root}) {
				if d.Code == diag.ContentHashMismatch || d.Code == diag.SizeBytesMismatch {
					t.Errorf("after the sync: %s", d)
				}
			}
		}
	})
}

// Property: reading the result gives the manifest the plan describes. The
// model of the result has the new value in every field the plan lists, and
// with those fields taken out it is the model of the original.
func TestCorpusResultIsThePlan(t *testing.T) {
	eachCorpusManifest(t, func(t *testing.T, src string, root *os.Root, _ string) {
		p := plan(t, root, src, sync.Options{})
		before, after := plainOf(t, src), plainOf(t, apply(t, p))
		for _, c := range p.Changes() {
			if got := text(at(after, c)); got != c.New {
				t.Errorf("%s of %q is %q, planned %q", c.Field, c.Unit, got, c.New)
			}
			remove(before, c)
			remove(after, c)
		}
		if !reflect.DeepEqual(before, after) {
			t.Error("a field the plan does not list differs")
		}
	})
}

func plainOf(t *testing.T, src string) map[string]any {
	t.Helper()
	root, _ := parse(t, src).Document().Root().Value().(map[string]any)
	return root
}

// owner returns the mapping a change is in, and the name of its field there.
func owner(root map[string]any, c sync.Change) (map[string]any, string) {
	in := root
	if c.Index >= 0 {
		in = root["units"].([]any)[c.Index].(map[string]any)
	}
	if name, ok := strings.CutPrefix(c.Field, "hints."); ok {
		hints, _ := in["hints"].(map[string]any)
		return hints, name
	}
	return in, c.Field
}

func at(root map[string]any, c sync.Change) any {
	in, name := owner(root, c)
	return in[name]
}

// remove takes a field out, and a hints block that is empty then.
func remove(root map[string]any, c sync.Change) {
	in, name := owner(root, c)
	delete(in, name)
	if c.Index >= 0 {
		root = root["units"].([]any)[c.Index].(map[string]any)
	}
	if hints, ok := root["hints"].(map[string]any); !ok && root["hints"] == nil || ok && len(hints) == 0 {
		delete(root, "hints")
	}
}

func text(v any) string {
	if h, ok := v.(map[string]any); ok {
		return fmt.Sprintf("%v:%v", h["algorithm"], h["value"])
	}
	return fmt.Sprint(v)
}

// Property: when the content of one unit changes, a sync changes the lines
// of that unit, the root sums and the date, and no other line.
func TestCorpusOneFileChanges(t *testing.T) {
	compared := 0
	eachCorpusManifest(t, func(t *testing.T, src string, root *os.Root, dir string) {
		synced := apply(t, plan(t, root, src, sync.Options{}))
		m := parse(t, synced)
		units := m.Units.Value()
		if len(units) == 0 || units[len(units)-1].Line-units[0].Line < len(units)-1 {
			return // not one unit on each line
		}
		// Each unit changed is a full run, so a long manifest is sampled.
		for i := 0; i < len(units); i += 1 + len(units)/maxUnitsChanged {
			name := units[i].Path.Value()
			file := filepath.Join(dir, filepath.FromSlash(name))
			if strings.HasSuffix(name, "/") {
				file = filepath.Join(file, "one.md")
			}
			old, err := os.ReadFile(file)
			if err != nil {
				continue
			}
			if err := os.WriteFile(file, append(old, "one more line\n"...), 0o644); err != nil {
				t.Fatal(err)
			}
			p := plan(t, root, synced, sync.Options{Now: now.AddDate(0, 0, 1)})
			out := apply(t, p)
			if err := os.WriteFile(file, old, 0o644); err != nil {
				t.Fatal(err)
			}
			// Two units may name one file, or a directory that holds it.
			mayChange := map[int]bool{}
			for j := range units {
				other := path.Clean(units[j].Path.Value())
				if self := path.Clean(name); other == self || other == "." || strings.HasPrefix(self, other+"/") {
					mayChange[j] = true
				}
			}
			before, after := sections(t, synced), sections(t, out)
			for j := range before {
				if before[j] != after[j] && !mayChange[j] {
					t.Fatalf("a change to unit %d (%s) changes section %d:\n%s\n---\n%s", i, name, j, before[j], after[j])
				}
			}
			compared++
		}
	})
	t.Logf("%d units were changed", compared)
	if compared < 400 {
		t.Errorf("%d units were changed, want at least 400", compared)
	}
}

// sections splits a manifest into the lines of each unit, and one last
// section for the lines of the root without the date and the sums.
func sections(t *testing.T, src string) []string {
	t.Helper()
	m := parse(t, src)
	all := strings.SplitAfter(src, "\n")
	units := m.Units.Value()
	end := len(all) + 1
	first := m.Document().Root().Get("units").Line
	for _, e := range m.Document().Root().Entries {
		if e.Key.Line > first {
			end = min(end, e.Key.Line)
		}
	}
	out := make([]string, len(units)+1)
	for i := range units {
		to := end
		if i+1 < len(units) {
			to = units[i+1].Line
		}
		out[i] = strings.Join(all[units[i].Line-1:to-1], "")
	}
	for i, line := range all {
		inUnits := len(units) > 0 && i+1 >= units[0].Line && i+1 < end
		if !inUnits && !strings.HasPrefix(line, "updated:") && !strings.Contains(line, "total_token_estimate") {
			out[len(units)] += line
		}
	}
	return out
}

// specTag is the tag of the specification this repository follows, and
// specHashes the number of content hashes its own manifest declares there.
const (
	specTag    = "v0.34.0"
	specHashes = 27
	specUnits  = 53
)

// Acceptance: sync on the specification repository's own manifest, over the
// tree at the tag, reproduces every content hash it declares. The tree comes
// from "git archive", so neither the working tree nor the state of that
// checkout matters, and nothing is written there.
func TestUpstreamHashesAreReproduced(t *testing.T) {
	repo := os.Getenv("KCP_UPSTREAM")
	if repo == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Skipf("no home directory to look for the specification repository in: %v", err)
		}
		repo = filepath.Join(home, "Code", "cantara", "knowledge-context-protocol")
	}
	if _, err := os.Stat(repo); err != nil {
		t.Skipf("the specification repository is not at %s, and its full tree is not vendored here; set KCP_UPSTREAM to a checkout with the tag %s", repo, specTag)
	}
	archive, err := exec.Command("git", "-C", repo, "archive", "--format=tar", specTag).Output()
	if err != nil {
		t.Skipf("git archive %s does not work in %s, so there is no tree to hash: %v", specTag, repo, err)
	}
	files := tree{}
	for r := tar.NewReader(bytes.NewReader(archive)); ; {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		switch h.Typeflag {
		case tar.TypeSymlink:
			files[h.Name] = "-> " + h.Linkname
		case tar.TypeReg:
			content, err := io.ReadAll(r)
			if err != nil {
				t.Fatal(err)
			}
			files[h.Name] = string(content)
		}
	}
	root, _ := files.build(t)
	src := files["knowledge.yaml"]

	declared := map[string]bool{}
	units := parse(t, src).Units.Value()
	for i := range units {
		if units[i].ContentHash.IsSet() {
			declared[units[i].ID.Value()] = true
		}
	}
	if len(declared) != specHashes || len(units) != specUnits {
		t.Errorf("%d hashes on %d units, want %d on %d", len(declared), len(units), specHashes, specUnits)
	}
	p := plan(t, root, src, sync.Options{})
	added := 0
	for _, c := range p.Changes() {
		switch {
		case c.Field == sync.ReviewField, c.Field == "content_hash" && declared[c.Unit]:
			t.Errorf("not reproduced: %+v", c)
		case c.Field == "content_hash":
			added++
		}
	}
	for _, d := range p.Diagnostics() {
		if d.Code == diag.SyncUnitSkipped {
			t.Errorf("not read: %s", d)
		}
	}
	if added != specUnits-specHashes {
		t.Errorf("%d hashes added, want %d", added, specUnits-specHashes)
	}
	out := apply(t, p)
	if again := plan(t, root, out, sync.Options{}); len(again.Changes()) != 0 {
		t.Errorf("the second run changes:\n%s", lines(again.Changes()))
	}
	for _, d := range validate.Validate(parse(t, out), validate.Options{Now: now, Root: root}) {
		if d.Severity == diag.SeverityError {
			t.Errorf("after the sync: %s", d)
		}
	}
}

// FuzzSync plans and applies a sync of an arbitrary manifest over a small
// fixed tree. Nothing may panic, every error has a code, and a result is
// accepted, in sync, and different from the original in nothing but the
// computed fields.
func FuzzSync(f *testing.F) {
	root, _ := tree{"a.md": "a\n", "b.md": "b\r\n", "d/x.md": "x", "d/s/y.md": "yy", "e/": ""}.build(f)
	extras := []string{
		"", hash("a\n"), hash("old\n"), "    hints:\n      token_estimate: 1\n", "    hints: {}\n    x-dkcp-review: draft\n",
		"    hints: {token_estimate: 5, token_estimate_method: measured}\n", "    content_hash:\n", "    x-dkcp-review: |\n      text\n",
	}
	for i, extra := range extras {
		other := extras[(i+1)%len(extras)]
		f.Add(head+unit("a", "a.md", extra)+unit("d", "d/", other)+"hints:\n", i%2 == 0)
		f.Add(strings.ReplaceAll(head+unit("a", "b.md", extra)+"\n# c\n"+unit("m", ".", other), "\n", "\r\n"), i%2 == 1)
	}
	f.Add("%YAML 1.2\n---\n{project: p, units: [{id: a, path: a.md, intent: i, scope: global, audience: [x]}]}", true)
	f.Add("project: p\nunits:\n  - &u {id: a, path: a.md, intent: i, scope: global, audience: [x]}\n  - *u\n", true)
	f.Add("project: p\nhints: &h {unit_count: 1}\nunits:\n- id: a\n  path: d\n  intent: i\n  scope: global\n  audience: [x]\n  hints: *h", false)
	f.Fuzz(func(t *testing.T, src string, existing bool) {
		opts := sync.Options{Root: root, Now: now, Files: validate.FileLimits{MaxEntries: 1000}}
		if existing {
			opts.Hashes = sync.HashExisting
		}
		p, err := sync.NewPlan(context.Background(), []byte(src), opts)
		if err != nil {
			if codeOf(err) == "" {
				t.Fatalf("an error without a code: %v", err)
			}
			return
		}
		out, err := p.Apply()
		if err != nil {
			if out != nil || codeOf(err) == "" {
				t.Fatalf("bytes with an error, or no code: %v", err)
			}
			// NewPlan left out what cannot be edited, and yamledit checks
			// each edit. The manifest the plan describes must follow.
			if codeOf(err) == diag.SyncResultInvalid && !diag.Has(resultDiagnostics(err), diag.TooLarge) {
				t.Fatalf("the plan does not describe its result: %v\n%q", err, src)
			}
			return
		}
		if len(p.Changes()) == 0 && string(out) != src {
			t.Fatal("no change, and other bytes")
		}
		again, err := sync.NewPlan(context.Background(), out, opts)
		if err != nil {
			t.Fatalf("the result has no plan: %v\n%q", err, out)
		}
		if len(again.Changes()) != 0 {
			t.Fatalf("the second run changes:\n%s\n%q\n%q", lines(again.Changes()), src, out)
		}
		before, after := parse(t, src).Units.Value(), parse(t, string(out)).Units.Value()
		for i := range before {
			if before[i].Validated.Value() != after[i].Validated.Value() || before[i].Path.Value() != after[i].Path.Value() {
				t.Fatalf("unit %d changed", i)
			}
		}
		var skipped, changed []int
		for _, d := range p.Diagnostics() {
			var i int
			if n, _ := fmt.Sscanf(d.Path, "units[%d]", &i); n == 1 && d.Code == diag.SyncUnitSkipped {
				skipped = append(skipped, i)
			}
		}
		for _, c := range p.Changes() {
			changed = append(changed, c.Index)
		}
		sort.Ints(changed)
		for _, i := range skipped {
			if at := sort.SearchInts(changed, i); at < len(changed) && changed[at] == i {
				t.Fatalf("unit %d is skipped and changed", i)
			}
		}
	})
}

func resultDiagnostics(err error) []diag.Diagnostic {
	var e *sync.Error
	if errors.As(err, &e) {
		return e.Diagnostics
	}
	return nil
}
