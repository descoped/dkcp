//go:build unix

package integrity

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Rule: only regular files are read. A named pipe is never opened, because
// opening one blocks until a writer appears.
func TestNamedPipeIsNotOpened(t *testing.T) {
	root, dir := newTree(t, map[string]string{"unit/a.md": "a\n"})
	plain, err := HashDir(root, "unit", SHA256)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "unit", "pipe"), 0o644); err != nil {
		t.Skipf("cannot create a named pipe here: %v", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		// As the unit path it is refused.
		if _, err := Hash(root, "unit/pipe", SHA256); codeOf(err) != CodeNotRegular {
			t.Errorf("a named pipe as the unit path: %v, want code %s", err, CodeNotRegular)
		}
		if _, err := HashFile(root, "unit/pipe", SHA256); codeOf(err) != CodeNotRegular {
			t.Errorf("HashFile of a named pipe: %v, want code %s", err, CodeNotRegular)
		}
		if r := Verify(root, "unit/pipe", Digest{SHA256, emptySHA256}); r.Code != CodeNotRegular {
			t.Errorf("Verify of a named pipe: %+v", r)
		}
		// Inside a directory it is skipped, like every entry that is not a
		// regular file.
		got, err := HashDir(root, "unit", SHA256)
		if err != nil || got != plain {
			t.Errorf("a named pipe inside the directory: %v, %v, want %v", got, err, plain)
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("hashing blocked on the named pipe")
	}
}

// Rule: a path the operating system refuses is an error with a code.
func TestPathWithNUL(t *testing.T) {
	root, _ := newTree(t, map[string]string{"a.md": "a\n"})
	r := Verify(root, "a\x00.md", Digest{SHA256, emptySHA256})
	if r.Status != StatusError || r.Code != CodeUnreadable {
		t.Fatalf("%+v, want code %s", r, CodeUnreadable)
	}
}
