package composed

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/descoped/dkcp/diag"
)

var testNow = time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

const (
	head = "kcp_version: \"0.34\"\nproject: p\nversion: 1.0.0\n"
	unit = "units:\n  - {id: guide, path: guide.md, intent: \"Which guide?\", scope: global, audience: [agent]}\n"
)

func open(t *testing.T, manifest, rootDir string) (*os.Root, string) {
	t.Helper()
	root, name, err := OpenRoot(manifest, rootDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root, name
}

// TestResolveUsesTheBytesGiven: the composing manifest is not read again, so
// what is composed is what the caller judged.
func TestResolveUsesTheBytesGiven(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{"knowledge.yaml": "not: a manifest", "lib.yaml": head + unit})
	root, name := open(t, filepath.Join(dir, "knowledge.yaml"), "")
	r, failed := Resolve(context.Background(), root, name, []byte(head+"composition: {includes: [{source: lib.yaml, as: lib}]}\n"+unit), testNow)
	if failed != nil || len(r.Units) != 2 {
		t.Fatalf("%+v", failed)
	}
	if r.IncludedFrom(0) != "lib.yaml" || r.IncludedFrom(1) != "" {
		t.Errorf("from %q and %q", r.IncludedFrom(0), r.IncludedFrom(1))
	}
}

// TestFailureNamesTheFile: the code is the one the manifests cause, and the
// file of each error is named relative to the composing manifest.
func TestFailureNamesTheFile(t *testing.T) {
	dir := t.TempDir()
	noPath := "units:\n  - {id: guide, intent: \"No path?\", scope: global, audience: [agent]}\n"
	write(t, dir, map[string]string{
		"app/knowledge.yaml": head + "composition: {includes: [{source: ../lib/knowledge.yaml}]}\n" + unit,
		"lib/knowledge.yaml": head + "units:\n  - {id: other, intent: \"No path?\", scope: global, audience: [agent]}\n",
		"broken/list.yaml":   "- a list\n", "ok/lib.yaml": head + noPath,
	})
	root, name := open(t, filepath.Join(dir, "app", "knowledge.yaml"), dir)
	if name != "app/knowledge.yaml" {
		t.Fatalf("name %q", name)
	}
	for _, tc := range []struct {
		composition, code, source string
		line                      bool
	}{
		{"{includes: [{source: ../lib/knowledge.yaml}]}", CodeInvalid, "../lib/knowledge.yaml", true},
		{"{includes: [{source: ../lib/knowledge.yaml}], overrides: [{id: other, intent: \"Changed?\"}]}", CodeInvalid, "../lib/knowledge.yaml", false},
		{"{includes: [{source: ../broken/list.yaml}]}", string(diag.CompositionSourceInvalid), "", true},
		{"{includes: [{source: ../none.yaml}]}", string(diag.CompositionSourceNotFound), "", true},
	} {
		_, failed := Resolve(context.Background(), root, name, []byte(head+"composition: "+tc.composition+"\n"+unit), testNow)
		if failed == nil || failed.Code != tc.code || failed.Message == "" || len(failed.Diagnostics) == 0 {
			t.Fatalf("%s: %+v", tc.composition, failed)
		}
		d := failed.Diagnostics[0]
		if d.Source != tc.source || d.Line > 0 != tc.line {
			t.Errorf("%s: source %q line %d, want %q: %s", tc.composition, d.Source, d.Line, tc.source, d)
		}
	}
	// An error that the manifests cause comes before one that says the work was not done.
	f := failure("", []diag.Diagnostic{{Code: diag.CompositionSourceNotFound, Severity: diag.SeverityError}, {Code: diag.CompositionCycle, Severity: diag.SeverityError}})
	if f.Code != string(diag.CompositionCycle) || !Forbids(f.Code) || Forbids(string(diag.CompositionSourceNotFound)) {
		t.Errorf("%+v", f)
	}
}

// TestOpenRoot: the root is the directory of the manifest or one above it,
// compared as directories and not as text.
func TestOpenRoot(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{"a/b/knowledge.yaml": head, "c/x": ""})
	manifest := filepath.Join(dir, "a", "b", "knowledge.yaml")
	for rootDir, want := range map[string]string{
		"": "knowledge.yaml", dir: "a/b/knowledge.yaml", filepath.Join(dir, "a"): "b/knowledge.yaml",
		filepath.Join(dir, "a", "b"): "knowledge.yaml", filepath.Join(dir, "c") + "/../a": "b/knowledge.yaml",
	} {
		if _, name := open(t, manifest, rootDir); name != want {
			t.Errorf("--root %q: %q, want %q", rootDir, name, want)
		}
	}
	if err := os.Symlink(filepath.Join(dir, "a"), filepath.Join(dir, "link")); err == nil {
		if _, name := open(t, filepath.Join(dir, "link", "b", "knowledge.yaml"), filepath.Join(dir, "a")); name != "b/knowledge.yaml" {
			t.Errorf("through a link: %q", name)
		}
	}
	if _, _, err := OpenRoot(manifest, filepath.Join(dir, "c")); !errors.Is(err, ErrOutsideRoot) {
		t.Errorf("beside: %v", err)
	}
	for _, bad := range []string{filepath.Join(dir, "none"), filepath.Join(dir, "c", "x")} {
		if _, _, err := OpenRoot(manifest, bad); err == nil || errors.Is(err, ErrOutsideRoot) {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

// TestWarningsAreThoseOfTheResolution: a warning is kept, an error is not
// one, and an unpinned include is no warning.
func TestWarningsAreThoseOfTheResolution(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{"lib.yaml": head + unit})
	root, name := open(t, filepath.Join(dir, "knowledge.yaml"), "")
	r, failed := Resolve(context.Background(), root, name, []byte(head+"composition: {includes: [{source: lib.yaml}], excludes: [{id: none}]}\nunits: []\n"), testNow)
	if failed != nil {
		t.Fatalf("%+v", failed)
	}
	var codes []diag.Code
	for _, d := range r.Warnings() {
		codes = append(codes, d.Code)
	}
	if !slices.Equal(codes, []diag.Code{diag.CompositionTargetUnknown}) {
		t.Errorf("warnings %v", codes)
	}
}
