//go:build unix

package trust

import (
	"context"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/descoped/dkcp/integrity"
)

// TestNamedPipeIsRefusedWithoutWaiting: a path that names a pipe is refused as not a regular file. Opening it
// must not wait for a writer, for a unit, an allowlist or an envelope.
func TestNamedPipeIsRefusedWithoutWaiting(t *testing.T) {
	root, dir := contentDir(t)
	for _, name := range []string{"pipe.md", "pipe.yaml", "pipe.yaml.sig"} {
		if err := syscall.Mkfifo(filepath.Join(dir, name), 0o600); err != nil {
			t.Skipf("no named pipes here: %v", err)
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		ctx := context.Background()
		u := unitOf(t, "path: pipe.md")
		if got := of(unsigned, u).ForUnit(ctx, root, u, ServeOptions{}); got.Code != integrity.CodeNotRegular {
			t.Errorf("ForUnit: %+v", got)
		}
		if data, got := of(unsigned, u).Load(ctx, root, u, ServeOptions{}); data != nil || got.Code != integrity.CodeNotRegular {
			t.Errorf("Load: %+v", got)
		}
		if a, _ := ReadAllowlist(root, "pipe.yaml"); a.Valid() || a.InvalidCode() != CodeAllowlistUnreadable {
			t.Errorf("ReadAllowlist: valid %v, code %q", a.Valid(), a.InvalidCode())
		}
		if d := Decide(Input{Envelope: ReadEnvelope(root, "pipe.yaml")}); d.Tier != TierFailed || !d.HasReason(ReasonEnvelopeUnreadable) {
			t.Errorf("ReadEnvelope: tier %s, reasons %v", d.Tier, d.Reasons)
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("reading a named pipe waits for a writer")
	}
}
