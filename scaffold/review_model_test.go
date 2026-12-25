package scaffold_test

// An independent check of a scaffold: whatever the files are called and
// whatever is in them, the manifest is valid, names exactly the files that
// the documented rules find, keeps every path inside the directory, and is
// in sync. The rules are those of the package documentation, SPEC §1.3,
// §4.2, §4.3 and §4.7, and the decisions CL17 and CL18.

import (
	"context"
	"io/fs"
	"maps"
	"math/rand/v2"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/scaffold"
	"github.com/descoped/dkcp/sync"
	"github.com/descoped/dkcp/validate"
)

var rvNames = []string{
	"a", "b", "a b", "a-b", "a.b", "-", "--", "~", "null", "yes", "1", "0x1", "1e3", "%41", "%2e%2e", "{x}", "[x]", "'x'", "#x", "x #y", "&x", "*x", "!x", "@x", "`x`", "$(x)",
	"é", "e\u0301", "日本", "\U0001f600", "\u00a0", "\ufffe", "\ue000", "\u200b", "\u202ex", "x\ty", "x\ny", "x: y", "x:y", "CON", "nul", "x.", " x", "x ", "..x", ".x", "README", "AGENTS",
	"openapi", "=", "<<", "-x", "?", "? x", "|", ">", "\\x", "x\\y", "\"x\"", "x\x7f", "x\u0085", "x\u2028",
}

var rvExtensions = []string{".md", ".md", ".md", ".MD", ".markdown", ".yaml", ".json", ".txt", ".html", ".rst", ".adoc", ".png", ".proto", ""}

var rvLines = []string{
	"# Title", "# ", "#", "## How to do it.", "# What is it?", "# a: b # c", "# - x", "# [link](a.md)", "# ![i](x) t", "# \"quoted\"", "# 'q'", "# {{ x }}", "# \u202eevil\u0000", "# \ufffe\ufeff",
	"# &lt;b&gt; &#0; &#10;x", "# \\# \\*", "# `code`", "# <b>x</b>", "# " + strings.Repeat("long ", 100), "# " + strings.Repeat("界", 300), "Title\n=====", "Title\n-----", "---", "---\ntitle: x\n---",
	"<h1>Html\ntitle</h1>", "<title>T</title>", "<!-- # no -->", "<!--", "```\n# no\n```", "~~~", "[a](a.md)", "[b](./b.md#x)", "[c](../a.md)", "[d](../../../../etc/passwd)", "[e](/etc/passwd)",
	"[f](%2e%2e/a.md)", "[g](docs/a.md?x)", "[h](https://x.test/a.md)", "[i]( <a b.md> )", "[j]: b.md", "[k](docs/)", "[l](.)", "[m](%zz)", "[n](a.md) [o](b.md)", "openapi: 3.1.0\ninfo: {title: \"T: x\"}",
	"{\"$schema\": \"https://json-schema.org/draft/x\", \"title\": \"S\"}", "openapi: [", "= Adoc", "Rst\n===", "\r", "\xff\xfe", "\x00", "text",
}

var rvID = regexp.MustCompile(`^[a-z0-9.-]+$`)

// rvBuild makes the files that this file system can hold, and leaves in files
// the names it gave them.
func rvBuild(t *testing.T, files tree) *os.Root {
	dir := t.TempDir()
	for _, name := range slices.Sorted(maps.Keys(files)) {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if _, err := os.Lstat(p); err == nil || os.MkdirAll(filepath.Dir(p), 0o755) != nil {
			continue
		}
		_ = os.WriteFile(p, []byte(files[name]), 0o644)
	}
	clear(files)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil && name != "." && !validate.PortablePath(name) {
			return fs.SkipDir // Windows makes a directory "CON" and does not open it
		}
		if err == nil && !d.IsDir() {
			files[name] = ""
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func rvRun(t *testing.T, seed uint64, tally map[string]int) {
	r := rand.New(rand.NewPCG(seed, 17))
	word := func() string { return rvNames[r.IntN(len(rvNames))] }
	files := tree{}
	for range 1 + r.IntN(12) {
		name := word() + rvExtensions[r.IntN(len(rvExtensions))]
		for range r.IntN(3) {
			dir := word()
			if r.IntN(2) == 0 {
				dir = "docs"
			}
			name = dir + "/" + name
		}
		var lines []string
		for range r.IntN(8) {
			lines = append(lines, rvLines[r.IntN(len(rvLines))])
		}
		files[name] = strings.Join(lines, rvPickText(r, "\n", "\n\n", "\r\n"))
	}
	root := rvBuild(t, files)
	include := []string{"**"}
	if r.IntN(2) == 0 {
		include = nil
	}
	project := rvNames[r.IntN(len(rvNames))]
	made, err := scaffold.Build(context.Background(), scaffold.Options{Root: root, Project: project, Now: now, Scan: scaffold.ScanOptions{Include: include}})
	if err != nil {
		if codeOf(err) == scaffold.CodeNoFiles || strings.TrimSpace(project) == "" {
			tally["none"]++
			return
		}
		t.Fatalf("seed %d: %v\n%q", seed, err, files)
	}
	tally["made"]++
	m, ds := manifest.Parse(made.Manifest, document.Limits{})
	if m != nil {
		ds = append(ds, validate.Validate(m, validate.Options{Now: now, Root: root, Strict: true})...)
	}
	if m == nil || len(diag.WithSeverity(ds, diag.SeverityError))+len(diag.WithSeverity(ds, diag.SeverityWarning)) > 0 {
		t.Fatalf("seed %d: the manifest has findings: %v\n%s", seed, ds, made.Manifest)
	}
	if m.Project.Value() != project {
		t.Fatalf("seed %d: the project is %q, want %q", seed, m.Project.Value(), project)
	}
	units := m.Units.Value()
	at := map[string]int{}
	var paths []string
	for i := range units {
		u := &units[i]
		p, id, intent := u.Path.Value(), u.ID.Value(), u.Intent.Value()
		paths = append(paths, p)
		if _, twice := at[id]; twice || !rvID.MatchString(id) {
			t.Fatalf("seed %d: the id %q", seed, id)
		}
		at[id] = i
		if _, there := files[p]; !there || !filepath.IsLocal(filepath.FromSlash(p)) || path.Clean(p) != p {
			t.Fatalf("seed %d: the path %q is not a file of the tree\n%s", seed, p, made.Manifest)
		}
		if marker, _ := sync.Marker(u); marker != sync.ReviewScaffold || !u.Validated.IsAbsent() || u.Discovery.IsSet() {
			t.Fatalf("seed %d: the unit %q claims that somebody confirmed it", seed, id)
		}
		if !utf8.ValidString(intent) || !strings.ContainsFunc(intent, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) || strings.TrimSpace(intent) != intent || strings.HasSuffix(intent, ".") || utf8.RuneCountInString(intent) > 400 || strings.ContainsFunc(intent, func(r rune) bool { return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) }) {
			t.Fatalf("seed %d: the intent %q", seed, intent)
		}
	}
	if !slices.IsSorted(paths) {
		t.Fatalf("seed %d: the units are not in the order of their paths: %q", seed, paths)
	}
	// Every file is a unit, or is reported, or is one the rules leave out.
	left := map[string]bool{}
	for _, s := range made.Skipped {
		left[s.Path] = true
	}
	for name := range files {
		_, listed := slices.BinarySearch(paths, name)
		byRule := false
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			byRule = byRule || strings.HasPrefix(path.Base(dir), ".") || left[dir]
		}
		wanted := include != nil || strings.HasPrefix(name, "docs/") || !strings.Contains(name, "/") && (strings.HasSuffix(name, ".md") || strings.HasPrefix(name, "README")) ||
			strings.HasPrefix(path.Base(name), "openapi.") && (strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".json"))
		if wanted && !byRule && !listed && !left[name] {
			t.Fatalf("seed %d: %q is neither listed nor reported\n%v", seed, name, made.Skipped)
		}
		if listed && (byRule || !wanted || left[name]) {
			t.Fatalf("seed %d: %q is listed", seed, name)
		}
	}
	// depends_on has no cycle and names units (SPEC §4.7).
	state := map[int]int{}
	var visit func(i int)
	visit = func(i int) {
		state[i] = 1
		for _, id := range units[i].DependsOn.Value() {
			j, ok := at[id]
			if !ok || state[j] == 1 {
				t.Fatalf("seed %d: depends_on of %q: %q is unknown or closes a cycle", seed, units[i].ID.Value(), id)
			}
			if state[j] == 0 {
				visit(j)
			}
		}
		state[i] = 2
	}
	for i := range units {
		if state[i] == 0 {
			visit(i)
		}
	}
	plan, err := sync.NewPlan(context.Background(), made.Manifest, sync.Options{Root: root, Now: now.AddDate(0, 0, 9)})
	if err != nil || len(plan.Changes()) != 0 {
		t.Fatalf("seed %d: a sync of the scaffold: %v, %d changes", seed, err, len(plan.Changes()))
	}
	again, err := scaffold.Build(context.Background(), scaffold.Options{Root: root, Project: project, Now: now, Scan: scaffold.ScanOptions{Include: include}})
	if err != nil || string(again.Manifest) != string(made.Manifest) {
		t.Fatalf("seed %d: a second scaffold is another one: %v", seed, err)
	}
}

func rvPickText(r *rand.Rand, from ...string) string { return from[r.IntN(len(from))] }

// TestReviewModel checks scaffolds of generated trees.
func TestReviewModel(t *testing.T) {
	tally := map[string]int{}
	for seed := range uint64(1500) {
		rvRun(t, seed, tally)
	}
	t.Log(tally)
	if tally["made"] < 700 {
		t.Error("too few scaffolds were made")
	}
}

// FuzzReviewModel does the same for seeds that the fuzzer chooses.
func FuzzReviewModel(f *testing.F) {
	for seed := range uint64(20) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, seed uint64) { rvRun(t, seed, map[string]int{}) })
}

// Rule: a directory whose name cannot be in a unit path is not entered, and
// is reported once. Windows does not open one with the name of a device.
func TestDirectoryWithAnUnusableName(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows cannot hold these names")
	}
	root := tree{"docs/a.md": "# A\n", "docs/CON/b.md": "# B\n", "docs/x./c.md": "# C\n", "docs/x./d.md": "# D\n"}.build(t)
	found, err := scaffold.Scan(context.Background(), root, scaffold.ScanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	want := []scaffold.Skipped{{Path: "docs/CON", Reason: scaffold.ReasonNameUnusable}, {Path: "docs/x.", Reason: scaffold.ReasonNameUnusable}}
	if !slices.Equal(found.Files, []string{"docs/a.md"}) || !slices.Equal(found.Skipped, want) {
		t.Errorf("files %q, skipped %v", found.Files, found.Skipped)
	}
}

// TestReviewModelGaps holds the inputs that tell the package from the
// planted defects no other test found. It passes.
func TestReviewModelGaps(t *testing.T) {
	// What is left out is listed by path, whatever the order of the walk.
	root := tree{"a/z/knowledge.yaml": "", "a/z/x.md": "", "a-b/knowledge.yaml": "", "a-b/x.md": "", "a/b/knowledge.yaml": "", "a/b/x.md": ""}.build(t)
	found, err := scaffold.Scan(context.Background(), root, scaffold.ScanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range found.Skipped {
		got = append(got, s.Path)
	}
	if len(got) != 3 || !slices.IsSorted(got) {
		t.Errorf("skipped %q", got)
	}

	// A name without a character of an id gives an id all the same.
	root = tree{"\u00e9.md": "# A\n", "docs/_.md": "# B\n"}.build(t)
	made, err := scaffold.Build(context.Background(), scaffold.Options{Root: root, Project: "p", Now: now})
	if err != nil {
		t.Fatal(err)
	}
	m, _ := manifest.Parse(made.Manifest, document.Limits{})
	for _, u := range m.Units.Value() {
		if u.ID.Value() == "" {
			t.Errorf("%s has no id", u.Path.Value())
		}
	}
}
