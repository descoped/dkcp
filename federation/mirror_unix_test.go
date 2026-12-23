//go:build unix

package federation

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Rule: a named pipe at the mirror path is refused and never opened for
// reading. A plain open would wait for a writer for ever.
func TestMirrorNamedPipe(t *testing.T) {
	root := tree(t, map[string]string{"mirrors/keep": ""})
	if err := syscall.Mkfifo(filepath.Join(root.Name(), "mirrors", "a.yaml"), 0o644); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	done := make(chan *Result, 1)
	go func() { done <- resolve(t, doc("hub", ref("a", mirrored)), Options{Root: root}) }()
	select {
	case res := <-done:
		if a := only(t, res, "a"); a.State != StateMirrorUnreadable || a.Cause != CauseNotRegular {
			t.Errorf("a: %s (%s)", a.State, a.Cause)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("reading the mirror blocks on a named pipe")
	}
}
