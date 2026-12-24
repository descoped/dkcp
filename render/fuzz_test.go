package render

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/trust"
)

// FuzzRender renders any manifest that can be read. The render never panics, gives the same bytes twice, keeps the
// invariants of checkOutput, and has no eligible unit, because an unsigned manifest is not trusted.
func FuzzRender(f *testing.F) {
	files, err := filepath.Glob(filepath.Join("testdata", "experiment", "*.yaml"))
	if err != nil || len(files) == 0 {
		f.Fatal("no fixtures", err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data, "internal")
	}
	f.Add([]byte("units: [{id: a, triggers: [], license: {}, payment: {methods: [{}]}, x: {y: [1, {z: null}]}}]\nmanifests: [{}]\nrelationships: [{from: a}]\ntrust: {}\n"), "")
	f.Fuzz(func(t *testing.T, data []byte, ceiling string) {
		m, _ := manifest.Parse(data, document.Limits{MaxBytes: 1 << 16, MaxNodes: 10_000})
		if m == nil {
			return
		}
		in := Input{Manifest: m, Decision: trust.Decide(trust.Input{Manifest: data, Envelope: trust.NoEnvelope(), Model: m}),
			Options: Options{SensitivityMax: ceiling}}
		res, err := Render(context.Background(), in)
		if err != nil {
			if CodeOf(err) == "" || res != nil {
				t.Fatalf("%v", err)
			}
			return
		}
		checkOutput(t, res)
		if strings.Contains(string(res.Output), "load_eligible: true") {
			t.Fatal("a unit of an unsigned manifest is eligible")
		}
		again, err := Render(context.Background(), in)
		if err != nil || string(again.Output) != string(res.Output) {
			t.Fatalf("a second render differs: %v", err)
		}
	})
}
