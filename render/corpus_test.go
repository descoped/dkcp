package render

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/trust"
)

// Every manifest of the vendored corpus renders, and nothing that its authors wrote in good faith is quarantined or
// dropped for its form.
func TestCorpus(t *testing.T) {
	n := 0
	err := filepath.WalkDir(filepath.Join("..", "testdata", "corpus", "upstream"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".yaml" {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		m, _ := manifest.Parse(data, document.Limits{})
		if m == nil || !m.Composition.IsAbsent() || m.Units.IsAbsent() {
			return nil
		}
		res, err := Render(context.Background(), Input{Manifest: m,
			Decision: trust.Decide(trust.Input{Manifest: data, Envelope: trust.NoEnvelope(), Model: m})})
		if err != nil {
			t.Errorf("%s: %v", path, err)
			return nil
		}
		n++
		checkOutput(t, res)
		for _, q := range res.Quarantined {
			t.Errorf("%s: %s %s", path, q.Path, q.Reason)
		}
		for _, d := range res.Dropped {
			if d.Reason != ReasonNotInSchema && d.Reason != ReasonContentHashMismatch {
				t.Errorf("%s: %s %s", path, d.Path, d.Reason)
			}
		}
		return nil
	})
	if err != nil || n < 10 {
		t.Fatalf("%d manifests rendered, %v", n, err)
	}
}
