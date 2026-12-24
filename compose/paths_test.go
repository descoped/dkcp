package compose

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/validate"
)

// Rule: the path of a unit from an include outside the directory of the
// composing manifest is no path under that directory. The validator accepts
// it on the manifest alone, refuses it against the directory, and
// Result.Location names the file (doc.go, "Paths").
func TestPathThatLeavesTheComposingDirectory(t *testing.T) {
	const remote = "https://example.com/kb/knowledge.yaml"
	files := map[string]string{
		"eu/knowledge.yaml": doc(includes("source: ../platform/knowledge.yaml\nas: platform", "source: "+remote+"\nas: far"),
			u("local")),
		"platform/knowledge.yaml": doc("", u("deploy")),
		remote:                    doc("", u("guide")),
	}
	res := Compose(bg, newMem(files), "eu/knowledge.yaml", Options{})
	checkInvariants(t, res)
	if res.Manifest == nil {
		t.Fatalf("the composition failed: %v", res.Diagnostics)
	}
	want := []struct {
		path, location string
		code           diag.Code // against the directory; "" when accepted
	}{
		{"../platform/deploy.md", "platform/deploy.md", diag.PathEscapesRoot},
		{"https://example.com/kb/guide.md", "https://example.com/kb/guide.md", diag.PathHasScheme},
		{"local.md", "eu/local.md", ""},
	}
	units := res.Manifest.Units.Value()
	if len(units) != len(want) {
		t.Fatalf("units = %v", ids(res))
	}

	dir := t.TempDir()
	for _, name := range []string{"eu/local.md", "platform/deploy.md"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	alone := validate.Validate(res.Manifest, validate.Options{QualifiedIDs: true})
	if diag.HasErrors(alone) {
		t.Errorf("the manifest alone: %v", alone)
	}
	against := validate.Validate(res.Manifest, validate.Options{QualifiedIDs: true, Root: root, ManifestPath: "eu/knowledge.yaml"})
	for i, w := range want {
		if got := units[i].Path.Value(); got != w.path {
			t.Errorf("unit %d has the path %q, want %q", i, got, w.path)
		}
		if at, found := res.Location(i); !found || at.Name != w.location {
			t.Errorf("unit %d is at %q, want %q", i, at.Name, w.location)
		}
		var codes []diag.Code
		for _, d := range against {
			if d.Unit == units[i].ID.Value() {
				codes = append(codes, d.Code)
				if d.Severity != diag.SeverityError {
					t.Errorf("unit %d: %s is a %s, want an error", i, d.Code, d.Severity)
				}
			}
		}
		if w.code == "" && len(codes) > 0 || w.code != "" && (len(codes) != 1 || codes[0] != w.code) {
			t.Errorf("unit %d against the directory gives %v, want %q", i, codes, w.code)
		}
	}
}
