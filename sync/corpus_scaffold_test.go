package sync_test

import (
	"context"
	"os"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/drift"
	"github.com/descoped/dkcp/scaffold"
	"github.com/descoped/dkcp/sync"
)

// Property: over the tree of every manifest of the corpus, a scaffold has no
// drift but the marker of each unit, and none at all once every unit is
// accepted.
func TestCorpusScaffoldThenCheck(t *testing.T) {
	made := 0
	scan := scaffold.ScanOptions{Include: []string{"**", "**/*.go", "**/*.ts", "**/*.py", "**/*.java"}}
	eachCorpusManifest(t, func(t *testing.T, _ string, root *os.Root, _ string) {
		r, err := scaffold.Build(context.Background(), scaffold.Options{Root: root, Project: "p", Now: now, Scan: scan})
		if codeOfScaffold(err) == scaffold.CodeNoFiles {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		made++
		check := func(src string) *drift.Report {
			t.Helper()
			report, err := drift.Check(context.Background(), []byte(src), drift.Options{Root: root, Now: now, Scan: scan})
			if err != nil {
				t.Fatal(err)
			}
			return report
		}
		report := check(string(r.Manifest))
		for _, d := range report.Diagnostics {
			if d.Code != diag.UnitNotReviewed {
				t.Errorf("%s", d)
			}
		}
		if len(report.Diagnostics) != r.Units || !report.Complete {
			t.Errorf("%d findings for %d units", len(report.Diagnostics), r.Units)
		}
		done, _ := accepted(t, root, string(r.Manifest), sync.AcceptOptions{All: true})
		if left := check(done).Diagnostics; len(left) != 0 {
			t.Errorf("after every unit was accepted: %v", left)
		}
	})
	t.Logf("%d scaffolds", made)
	if made < 200 {
		t.Errorf("%d scaffolds, want at least 200", made)
	}
}

func codeOfScaffold(err error) scaffold.Code {
	if e, ok := err.(*scaffold.Error); ok {
		return e.Code
	}
	return ""
}
