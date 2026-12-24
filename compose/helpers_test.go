package compose

import (
	"context"
	"encoding/json"
	"net/url"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/manifest"
)

var bg = context.Background()

// memLoader is a Loader over a map of file names to contents. A name that
// is a URL is a remote manifest. It counts the reads of each name.
type memLoader struct {
	files map[string]string
	reads map[string]int
}

func newMem(files map[string]string) *memLoader {
	return &memLoader{files: files, reads: map[string]int{}}
}

func (l *memLoader) Resolve(from Identity, ref string) (Identity, error) {
	if strings.Contains(ref, "://") {
		if _, ok := l.files[ref]; !ok {
			return Identity{}, &LoadError{Code: diag.CompositionRemoteUnsupported, Ref: ref, Detail: "no loader for a URL"}
		}
		return Identity{Name: ref, Remote: true}, nil
	}
	if from.Remote {
		base, err := url.Parse(from.Name)
		if err != nil {
			return Identity{}, err
		}
		rel, err := url.Parse(ref)
		if err != nil {
			return Identity{}, err
		}
		return Identity{Name: base.ResolveReference(rel).String(), Remote: true}, nil
	}
	joined := ref
	if from.Name != "" {
		joined = path.Dir(from.Name) + "/" + ref
	}
	if code, problem := manifest.CheckPath(joined); code != "" {
		return Identity{}, &LoadError{Code: code, Ref: ref, Detail: problem}
	}
	return Identity{Name: path.Clean(joined)}, nil
}

func (l *memLoader) Read(_ context.Context, id Identity) ([]byte, error) {
	l.reads[id.Name]++
	data, ok := l.files[id.Name]
	if !ok {
		return nil, &LoadError{Code: diag.CompositionSourceNotFound, Ref: id.Name, Detail: "no such file"}
	}
	return []byte(data), nil
}

// run composes knowledge.yaml of the given files.
func run(t *testing.T, files map[string]string, opts ...Options) *Result {
	t.Helper()
	var o Options
	if len(opts) > 0 {
		o = opts[0]
	}
	res := Compose(bg, newMem(files), "knowledge.yaml", o)
	checkInvariants(t, res)
	return res
}

// ok composes and fails the test when the composition has an error.
func ok(t *testing.T, files map[string]string, opts ...Options) *Result {
	t.Helper()
	res := run(t, files, opts...)
	if res.Manifest == nil {
		t.Fatalf("the composition failed: %v", res.Diagnostics)
	}
	return res
}

// checkInvariants holds for every Result.
func checkInvariants(t *testing.T, res *Result) {
	t.Helper()
	if res == nil {
		t.Fatal("no result")
	}
	if (res.Manifest == nil) != diag.HasErrors(res.Diagnostics) {
		t.Errorf("Manifest is nil = %v, an error is reported = %v: %v",
			res.Manifest == nil, diag.HasErrors(res.Diagnostics), res.Diagnostics)
	}
	if res.Manifest == nil {
		if res.Units != nil {
			t.Error("a failed composition has unit provenance")
		}
		return
	}
	units := res.Manifest.Units.Value()
	if len(units) != len(res.Units) {
		t.Fatalf("%d units and %d provenance entries", len(units), len(res.Units))
	}
	if !res.Manifest.Composition.IsAbsent() && len(res.Sources) > 0 && !res.Sources[0].Manifest.Composition.IsAbsent() {
		t.Error("the composed manifest still has a composition block")
	}
	if res.Sources[0].Manifest.Composition.IsAbsent() {
		return
	}
	seen := map[string]bool{}
	for i := range units {
		id := units[i].ID.Value()
		if id != "" && seen[id] {
			t.Errorf("the id %q is in the composed manifest twice", id)
		}
		seen[id] = true
		if p := res.Units[i]; p.Source < 0 || p.Source >= len(res.Sources) || p.PathBase < 0 || p.PathBase >= len(res.Sources) {
			t.Errorf("unit %q: provenance out of range: %+v", id, p)
		} else if p.Included == (p.Source == 0) {
			t.Errorf("unit %q: Included = %v with source %d", id, p.Included, p.Source)
		}
	}
}

func ids(res *Result) []string {
	if res.Manifest == nil {
		return nil
	}
	units := res.Manifest.Units.Value()
	out := make([]string, len(units))
	for i := range units {
		out[i] = units[i].ID.Value()
	}
	return out
}

func codesOf(ds []diag.Diagnostic) []diag.Code {
	out := make([]diag.Code, len(ds))
	for i, d := range ds {
		out[i] = d.Code
	}
	return out
}

func find(ds []diag.Diagnostic, code diag.Code) []diag.Diagnostic {
	var out []diag.Diagnostic
	for _, d := range ds {
		if d.Code == code {
			out = append(out, d)
		}
	}
	return out
}

// unitOf returns the unit of the composed manifest with the id, and its
// provenance.
func unitOf(t *testing.T, res *Result, id string) (*manifest.Unit, Provenance) {
	t.Helper()
	units := res.Manifest.Units.Value()
	for i := range units {
		if units[i].ID.Value() == id {
			return &units[i], res.Units[i]
		}
	}
	t.Fatalf("no unit %q in %v", id, ids(res))
	return nil, Provenance{}
}

func wantIDs(t *testing.T, res *Result, want ...string) {
	t.Helper()
	if got := ids(res); !slices.Equal(got, want) {
		t.Errorf("units = %v, want %v", got, want)
	}
}

func wantCodes(t *testing.T, res *Result, want ...diag.Code) {
	t.Helper()
	if got := codesOf(res.Diagnostics); !slices.Equal(got, want) {
		t.Errorf("diagnostics = %v, want %v\n%v", got, want, res.Diagnostics)
	}
}

// u is the YAML of a unit with the given id and extra lines, each a field.
func u(id string, fields ...string) string {
	var b strings.Builder
	b.WriteString("  - id: " + id + "\n    path: " + strings.ReplaceAll(id, ":", "-") + ".md\n    intent: \"What is " + id + "?\"\n    scope: global\n    audience: [agent]\n")
	for _, f := range fields {
		b.WriteString("    " + strings.ReplaceAll(f, "\n", "\n    ") + "\n")
	}
	return b.String()
}

// doc is the YAML of a manifest: head lines, then the units.
func doc(head string, units ...string) string {
	out := "kcp_version: \"0.34\"\nproject: p\n" + head
	if len(units) > 0 {
		out += "units:\n" + strings.Join(units, "")
	}
	return out
}

// includes is a composition block that includes the sources as written.
func includes(entries ...string) string {
	out := "composition:\n  includes:\n"
	for _, e := range entries {
		out += "    - " + strings.ReplaceAll(e, "\n", "\n      ") + "\n"
	}
	return out
}

// snapshot is everything a Result holds, as JSON.
func snapshot(t *testing.T, res *Result) string {
	t.Helper()
	type source struct {
		ID        Identity
		Entry     bool
		Size      int
		Digest    string
		Integrity Integrity
		Parsed    bool
	}
	sources := make([]source, len(res.Sources))
	for i, s := range res.Sources {
		sources[i] = source{s.ID, s.Entry, s.Size, s.Digest.String(), s.Integrity, s.Manifest != nil}
	}
	var composed map[string]any
	if res.Manifest != nil {
		composed = res.Manifest.MapCompact()
	}
	out, err := json.Marshal(map[string]any{
		"manifest": composed, "units": res.Units, "sources": sources,
		"includes": res.Includes, "cycle": res.Cycle, "diagnostics": res.Diagnostics,
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}
