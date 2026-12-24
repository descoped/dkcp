package federated

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/federation"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/temporal"
)

const head = "kcp_version: \"0.34\"\nproject: demo\nversion: 1.0.0\n"

// TestResolveEach: every entry is read for itself, in the order written: one
// outside its validity window too, and one with the url of an earlier entry.
// An entry after the last one that is read has the state limit_count.
func TestResolveEach(t *testing.T) {
	const entry = "  - {id: %s, url: \"https://%s.example/k.yaml\", local_mirror: leaf.yaml%s}\n"
	many := ""
	for i := range federation.DefaultMaxManifests + 1 {
		many += fmt.Sprintf(entry, fmt.Sprintf("m%d", i), fmt.Sprintf("m%d", i), "")
	}
	past := string(federation.StateResolvedMirror) + " "
	for _, tc := range []struct{ name, entries, want string }{
		{"outside its window", fmt.Sprintf(entry, "old", "old", ", temporal: {valid_until: \"2020-01-01\"}"), past},
		{"one url twice", fmt.Sprintf(entry, "a", "same", "") + fmt.Sprintf(entry, "b", "same", ""), strings.Repeat(past, 2)},
		{"more than are read", many, strings.Repeat(past, federation.DefaultMaxManifests) + string(federation.StateLimitCount) + " "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			leaf := head + "units:\n  - {id: a, path: a.md, intent: \"What is a?\", scope: global, audience: [agent]}\n"
			if err := os.WriteFile(filepath.Join(dir, "leaf.yaml"), []byte(leaf), 0o600); err != nil {
				t.Fatal(err)
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			m, _ := manifest.Parse([]byte(head+"manifests:\n"+tc.entries+"units: []\n"), document.Limits{})
			now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
			sources, err := ResolveEach(t.Context(), Input{Manifest: m, Root: root, Name: "knowledge.yaml", At: temporal.Instant(now), Now: now})
			if err != nil {
				t.Fatal(err)
			}
			got := ""
			for i, s := range sources {
				got += string(s.State) + " "
				if want := m.Manifests.Value()[i].ID.Value(); s.Entry.ID != want {
					t.Errorf("source %d is that of entry %q, want %q", i, s.Entry.ID, want)
				}
			}
			if got != tc.want {
				t.Errorf("states %q, want %q", got, tc.want)
			}
		})
	}
}
