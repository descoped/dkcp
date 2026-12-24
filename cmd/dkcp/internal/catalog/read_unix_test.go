//go:build unix

package catalog

import (
	"context"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/integrity"
)

// TestNamedPipes: a pipe without a writer would block an open for ever. It is
// refused at once, in the place of a unit and of the manifest.
func TestNamedPipes(t *testing.T) {
	dir := writeTree(t, map[string]string{"knowledge.yaml": head + unitYAML("pipe", "pipe.md")})
	other := t.TempDir()
	for _, path := range []string{filepath.Join(dir, "pipe.md"), filepath.Join(other, "knowledge.yaml")} {
		if err := syscall.Mkfifo(path, 0o600); err != nil {
			t.Skipf("no named pipes here: %v", err)
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		c, err := Open(context.Background(), filepath.Join(dir, "knowledge.yaml"), options())
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		if _, err := c.Read(context.Background(), mcpserver.UnitRef{Unit: "pipe"}, 100); codeOf(err) != integrity.CodeNotRegular {
			t.Errorf("a unit that is a pipe: %v", err)
		}
		if _, err := Open(context.Background(), filepath.Join(other, "knowledge.yaml"), options()); startCode(t, err) != CodeManifestUnreadable {
			t.Errorf("a manifest that is a pipe: %v", err)
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the open of a pipe blocks")
	}
}
