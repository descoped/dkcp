package rootfs

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func newRoot(t *testing.T) (*os.Root, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "root")
	if err := os.MkdirAll(filepath.Join(dir, "d"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "d", "a.md"), []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root, dir
}

// Rule: opening without waiting does not change what is read from a regular
// file or listed from a directory.
func TestOpenReadRegularFile(t *testing.T) {
	root, _ := newRoot(t)
	f, err := OpenRead(root, filepath.Join("d", "a.md"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	buf := make([]byte, 8)
	n, err := f.Read(buf)
	if err != nil || string(buf[:n]) != "abc" {
		t.Fatalf("read %q, %v", buf[:n], err)
	}
	if n, err := f.Read(buf); n != 0 || err != io.EOF {
		t.Fatalf("at the end of the file: %d, %v, want 0 and io.EOF", n, err)
	}
	d, err := OpenRead(root, "d")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if entries, err := d.ReadDir(-1); err != nil || len(entries) != 1 {
		t.Fatalf("entries %v, %v", entries, err)
	}
}

// Rule: the error of a path that leaves the root is told apart from a path
// that does not exist.
func TestEscapeError(t *testing.T) {
	root, dir := newRoot(t)
	escape := EscapeError(root)
	if escape == nil {
		t.Skip("this platform has no error of its own for a path that leaves the root")
	}
	if _, err := root.Stat("missing.md"); errors.Is(err, escape) {
		t.Errorf("a missing file reads as leaving the root: %v", err)
	}
	if _, err := root.Stat(filepath.Join("..", "x")); !errors.Is(err, escape) {
		t.Errorf("a path through .. does not read as leaving the root: %v", err)
	}
	if err := os.Symlink(filepath.Join("..", "outside"), filepath.Join(dir, "link")); err != nil {
		t.Skipf("cannot create a symbolic link here: %v", err)
	}
	if _, err := root.Stat("link"); !errors.Is(err, escape) {
		t.Errorf("a link that leaves the root: %v", err)
	}
	if EscapeError(nil) != nil {
		t.Error("no root has no escape error")
	}
}
