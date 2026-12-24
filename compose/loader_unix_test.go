//go:build unix

package compose

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
)

// Rule: only a regular file is read. A source that names a named pipe is
// refused without waiting for a writer.
func TestNamedPipeIsNotRead(t *testing.T) {
	root, dir := tree(t, map[string]string{"knowledge.yaml": doc(includes("source: pipe.yaml"))})
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe.yaml"), 0o644); err != nil {
		t.Skipf("cannot create a named pipe here: %v", err)
	}
	done := make(chan *Result, 1)
	go func() { done <- Compose(bg, NewRootLoader(root, document.Limits{}), "knowledge.yaml", Options{}) }()
	select {
	case res := <-done:
		wantCodes(t, res, diag.CompositionSourceUnreadable)
	case <-time.After(10 * time.Second):
		t.Fatal("the composition blocked on the named pipe")
	}
}
