package conformance_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/validate"
)

const fileSystemVectors = "proposed/vectors/file-system/file-system.json"

// The number of vectors the file holds. A test that reads fewer has lost
// cases.
const wantFileSystemVectors = 52

// The number of vectors marked open: they pin today's answer on a point the
// spec leaves open. None is, because every vector gives the same result on
// every platform; the field is read so that the format is the one of the
// content-hash vectors.
const wantOpenFileSystemVectors = 0

type fileSystemVector struct {
	Name     string           `json:"name"`
	Files    []fileSystemNode `json:"files"`
	Manifest string           `json:"manifest"`
	Valid    bool             `json:"valid"`
	// Open marks a vector that pins today's answer on a point the spec
	// leaves open.
	Open bool `json:"open"`
	// SkipOn names the operating systems the vector is not run on.
	SkipOn      []string `json:"skip_on"`
	Diagnostics []struct {
		Code     string `json:"code"`
		Severity string `json:"severity"`
		Unit     string `json:"unit"`
	} `json:"diagnostics"`
}

// fileSystemNode is one node of a vector's tree: the format of the
// content-hash vectors, with a hard link added.
type fileSystemNode struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	Symlink   string `json:"symlink"`
	Hardlink  string `json:"hardlink"`
	Directory bool   `json:"directory"`
}

// TestConformanceProposedFileSystem runs the proposed file system vectors:
// each is a small tree with a manifest in it and the complete list of
// diagnostics that validating the manifest against the tree gives
// (conformance/proposed/vectors/README.md). The upstream suite has no such
// family. A vector whose tree needs a symbolic or a hard link is skipped
// where the platform cannot create one.
func TestConformanceProposedFileSystem(t *testing.T) {
	data, err := os.ReadFile(fileSystemVectors)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Vectors []fileSystemVector `json:"vectors"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	ran, open := 0, 0
	for _, v := range file.Vectors {
		if v.Open {
			open++
		}
		t.Run(v.Name, func(t *testing.T) {
			if slices.Contains(v.SkipOn, runtime.GOOS) {
				t.Skipf("not run on %s", runtime.GOOS)
			}
			name := v.Manifest
			if name == "" {
				name = "knowledge.yaml"
			}
			root := materialiseTree(t, v.Files)
			src, err := root.ReadFile(filepath.FromSlash(name))
			if err != nil {
				t.Fatalf("the vector has no manifest at %q: %v", name, err)
			}
			m, parseDiags := manifest.Parse(src, document.Limits{})
			if m == nil {
				t.Fatalf("the manifest is refused: %v", parseDiags)
			}
			diags := append(parseDiags, validate.Validate(m, validate.Options{Root: root, ManifestPath: name})...)

			var got, want []string
			for _, d := range diags {
				got = append(got, strings.TrimSpace(fmt.Sprintf("%s %s %s", d.Severity, d.Code, d.Unit)))
			}
			for _, d := range v.Diagnostics {
				want = append(want, strings.TrimSpace(fmt.Sprintf("%s %s %s", d.Severity, d.Code, d.Unit)))
			}
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Errorf("diagnostics:\n  got  %s\n  want %s\n%v", strings.Join(got, "; "), strings.Join(want, "; "), diags)
			}
			if valid := !diag.HasErrors(diags); valid != v.Valid {
				t.Errorf("valid = %v, want %v", valid, v.Valid)
			}
		})
		ran++
	}
	if ran != wantFileSystemVectors {
		t.Fatalf("ran %d vectors, want %d", ran, wantFileSystemVectors)
	}
	if open != wantOpenFileSystemVectors {
		t.Fatalf("%d vectors are marked open, want %d", open, wantOpenFileSystemVectors)
	}
}

// materialiseTree creates the tree of a vector in a new directory and opens
// it as a root. The root sits one level down, so that a link to
// "../outside" stays inside the test's own directory, and it is closed
// before the directory is removed.
func materialiseTree(t *testing.T, nodes []fileSystemNode) *os.Root {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "root")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range nodes {
		p := filepath.Join(dir, filepath.FromSlash(n.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		var err error
		switch {
		case n.Directory:
			err = os.MkdirAll(p, 0o755)
		case n.Symlink != "":
			if err = os.Symlink(filepath.FromSlash(n.Symlink), p); err != nil {
				t.Skipf("cannot create a symbolic link here: %v", err)
			}
		case n.Hardlink != "":
			if err = os.Link(filepath.Join(dir, filepath.FromSlash(n.Hardlink)), p); err != nil {
				t.Skipf("cannot create a hard link here: %v", err)
			}
		default:
			err = os.WriteFile(p, []byte(n.Content), 0o644)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root
}
