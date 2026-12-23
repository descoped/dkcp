package conformance_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
)

// TestConformanceTriggerNormalFormTouchesOnlyItsOwnCases checks what the
// one normal form changed for the triggers of a unit. Two triggers are the
// same trigger when they are equal in the normal form a query term is
// matched in (manifest.TriggerKey: NFC, simple case folding, NFC). Before,
// only letter case was folded, which is strings.EqualFold.
//
// The test reads every manifest under conformance/ and testdata/ and lists
// the units that have two triggers with one key that differ by more than
// letter case. Those are the units whose triggers the change touched. They
// must be the two fixtures written to pin the change, and nothing else: no
// upstream fixture, no corpus manifest and no other proposed pair or case.
func TestConformanceTriggerNormalFormTouchesOnlyItsOwnCases(t *testing.T) {
	want := []string{
		"proposed/fixtures/triggers/triggers-differ-only-in-normal-form.yaml: alpha",
		"proposed/query/score-trigger-repeated-normal-form/knowledge.yaml: alpha",
	}
	var touched []string
	manifests, units, triggers := 0, 0, 0
	for _, root := range []string{".", "../testdata"} {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || (!strings.HasSuffix(path, ".yaml") && !strings.HasSuffix(path, ".yml")) {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			// A file that is refused has no units to look at.
			m, _ := manifest.Parse(data, document.Limits{})
			if m == nil {
				return nil
			}
			manifests++
			for _, u := range m.Units.Value() {
				units++
				written := u.Triggers.Value()
				triggers += len(written)
				if differOnlyInNormalForm(written) {
					touched = append(touched, filepath.ToSlash(path)+": "+u.ID.Value())
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	slices.Sort(touched)
	t.Logf("%d manifests, %d units, %d triggers; touched: %v", manifests, units, triggers, touched)
	if !slices.Equal(touched, want) {
		t.Errorf("units with two triggers that differ only in normal form:\n got %v\nwant %v", touched, want)
	}
	// The walk must have seen the suites, or the list proves nothing.
	if manifests < 400 || triggers < 1000 {
		t.Errorf("only %d manifests and %d triggers were read", manifests, triggers)
	}
}

// differOnlyInNormalForm reports whether two of the triggers have one key
// and are not equal under simple case folding alone.
func differOnlyInNormalForm(triggers []string) bool {
	for i, a := range triggers {
		key := manifest.TriggerKey(a)
		if key == "" {
			continue
		}
		for _, b := range triggers[:i] {
			if manifest.TriggerKey(b) == key && !strings.EqualFold(cut(a), cut(b)) {
				return true
			}
		}
	}
	return false
}

// cut returns the first manifest.MaxTriggerLength code points of s, the
// part of a trigger a consumer reads.
func cut(s string) string {
	n := 0
	for i := range s {
		if n == manifest.MaxTriggerLength {
			return s[:i]
		}
		n++
	}
	return s
}
