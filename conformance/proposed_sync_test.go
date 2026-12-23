package conformance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/sync"
)

const syncVectors = "proposed/vectors/sync/sync.json"

// The number of vectors the file holds. A test that reads fewer has lost
// cases.
const wantSyncVectors = 27

type syncVector struct {
	Name     string           `json:"name"`
	Files    []fileSystemNode `json:"files"`
	Now      time.Time        `json:"now"`
	Hashes   string           `json:"hashes"`
	Expected string           `json:"error"`
	Changes  []struct {
		Unit  string `json:"unit"`
		Field string `json:"field"`
		Old   string `json:"old"`
		New   string `json:"new"`
	} `json:"changes"`
	Diagnostics []struct {
		Code     string `json:"code"`
		Severity string `json:"severity"`
		Unit     string `json:"unit"`
	} `json:"diagnostics"`
}

// TestConformanceProposedSync runs the proposed sync vectors: each is a small
// tree with a manifest in it and the complete list of changes that keeping
// its computed fields true makes (conformance/proposed/vectors/README.md).
// The changes are then made, and a second run must have none.
func TestConformanceProposedSync(t *testing.T) {
	data, err := os.ReadFile(syncVectors)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Vectors []syncVector `json:"vectors"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	policies := map[string]sync.HashPolicy{"all": sync.HashAll, "existing": sync.HashExisting}
	for _, v := range file.Vectors {
		t.Run(v.Name, func(t *testing.T) {
			policy, ok := policies[v.Hashes]
			if !ok {
				t.Fatalf("unknown hash policy %q", v.Hashes)
			}
			root := materialiseTree(t, v.Files)
			src, err := root.ReadFile("knowledge.yaml")
			if err != nil {
				t.Fatal(err)
			}
			opts := sync.Options{Root: root, Now: v.Now, Hashes: policy}
			p, err := sync.NewPlan(context.Background(), src, opts)
			var refused *sync.Error
			if errors.As(err, &refused); v.Expected != "" {
				if refused == nil || refused.Code != diag.Code(v.Expected) {
					t.Fatalf("error %v, want %s", err, v.Expected)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var got, want []string
			for _, c := range p.Changes() {
				got = append(got, fmt.Sprintf("%s %s %q -> %q", c.Unit, c.Field, c.Old, c.New))
			}
			for _, d := range p.Diagnostics() {
				got = append(got, fmt.Sprintf("%s %s %s", d.Severity, d.Code, d.Unit))
			}
			for _, c := range v.Changes {
				want = append(want, fmt.Sprintf("%s %s %q -> %q", c.Unit, c.Field, c.Old, c.New))
			}
			for _, d := range v.Diagnostics {
				want = append(want, fmt.Sprintf("%s %s %s", d.Severity, d.Code, d.Unit))
			}
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Errorf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
			}
			out, err := p.Apply()
			if err != nil {
				t.Fatal(err)
			}
			opts.Now = opts.Now.AddDate(0, 0, 1)
			again, err := sync.NewPlan(context.Background(), out, opts)
			if err != nil {
				t.Fatal(err)
			}
			if n := len(again.Changes()); n != 0 {
				t.Errorf("a second run makes %d changes: %+v", n, again.Changes())
			}
		})
	}
	if len(file.Vectors) != wantSyncVectors {
		t.Fatalf("ran %d vectors, want %d", len(file.Vectors), wantSyncVectors)
	}
}
