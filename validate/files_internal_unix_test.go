//go:build unix

package validate

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Rule: a file that is replaced by a named pipe after it was examined, and
// before it is opened, does not hang the run. A plain open of a pipe waits
// for a writer.
func TestEntrySwappedForNamedPipe(t *testing.T) {
	f, dir := newTestChecker(t, map[string]string{"a.md": "a\n"}, FileLimits{})
	e := f.lookup("a.md")
	if e.state != entryFound {
		t.Fatalf("state %d", e.state)
	}
	pipe := filepath.Join(dir, "a.md")
	if err := os.Remove(pipe); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Skipf("cannot create a named pipe here: %v", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.open(e, "a.md")
	}()
	select {
	case <-done:
		if !e.changed {
			t.Fatalf("the entry is not seen as changed: %+v", e)
		}
	case <-time.After(10 * time.Second):
		// Let the blocked open return, so the goroutine ends and the
		// directory can be removed.
		if w, err := os.OpenFile(pipe, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			w.Close()
		}
		t.Fatal("the open hung on the named pipe")
	}
}
