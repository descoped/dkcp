package manifest_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
)

// manyWrongTypes is a manifest whose n units each have one field of the
// wrong type, so the model stage has n warnings to report.
func manyWrongTypes(n int) []byte {
	var b strings.Builder
	b.WriteString("project: p\nunits:\n")
	for i := range n {
		fmt.Fprintf(&b, "  - id: u%d\n    path: a.md\n    intent: i\n    deprecated: perhaps\n", i)
	}
	return []byte(b.String())
}

// TestParseWithBoundsTheDiagnostics: the limit is the number of diagnostics
// returned, the notice included, and the notice says how many are missing.
func TestParseWithBoundsTheDiagnostics(t *testing.T) {
	src := manyWrongTypes(50)
	_, all := manifest.ParseWith(src, manifest.Options{})
	if len(all) != 50 || diag.Has(all, diag.DiagnosticsTruncated) {
		t.Fatalf("without a limit: %d diagnostics", len(all))
	}
	for _, limit := range []int{2, 3, 10, 49} {
		m, got := manifest.ParseWith(src, manifest.Options{MaxDiagnostics: limit})
		if m == nil || len(got) != limit {
			t.Fatalf("limit %d: %d diagnostics", limit, len(got))
		}
		last := got[len(got)-1]
		if last.Code != diag.DiagnosticsTruncated || !strings.Contains(last.Message, fmt.Sprint(50-(limit-1))) {
			t.Errorf("limit %d: the last diagnostic is %v", limit, last)
		}
		if !reflect.DeepEqual(got[:limit-1], all[:limit-1]) {
			t.Errorf("limit %d: the diagnostics kept are not the first ones", limit)
		}
	}
	// At the limit and above it nothing is left out.
	for _, limit := range []int{50, 51, 5000} {
		if _, got := manifest.ParseWith(src, manifest.Options{MaxDiagnostics: limit}); !reflect.DeepEqual(got, all) {
			t.Errorf("limit %d: %d diagnostics, want all 50", limit, len(got))
		}
	}
	// A limit below the smallest is raised to it; zero and less mean the
	// default.
	if _, got := manifest.ParseWith(src, manifest.Options{MaxDiagnostics: 1}); len(got) != diag.MinLimit {
		t.Errorf("limit 1: %d diagnostics, want %d", len(got), diag.MinLimit)
	}
	for _, limit := range []int{0, -1} {
		if _, got := manifest.ParseWith(src, manifest.Options{MaxDiagnostics: limit}); len(got) != 50 {
			t.Errorf("limit %d: %d diagnostics, want the default limit", limit, len(got))
		}
	}
}

// TestParseWithDefaultIsParse: the zero Options are what Parse applies, and
// a limit above the default lists more than Parse does.
func TestParseWithDefaultIsParse(t *testing.T) {
	src := manyWrongTypes(manifest.MaxDiagnostics + 200)
	_, viaParse := manifest.Parse(src, document.Limits{})
	_, viaWith := manifest.ParseWith(src, manifest.Options{})
	if len(viaParse) != manifest.MaxDiagnostics || !reflect.DeepEqual(viaParse, viaWith) {
		t.Errorf("Parse: %d diagnostics, ParseWith: %d", len(viaParse), len(viaWith))
	}
	if _, more := manifest.ParseWith(src, manifest.Options{MaxDiagnostics: 5000}); len(more) != manifest.MaxDiagnostics+200 {
		t.Errorf("with a limit of 5000: %d diagnostics", len(more))
	}
}

// TestParseWithKeepsAnErrorUnderTheLimit: whether the file is refused does
// not depend on the limit.
func TestParseWithKeepsAnErrorUnderTheLimit(t *testing.T) {
	src := append(manyWrongTypes(20), "  - id: last\n    path: ../outside.md\n    intent: i\n"...)
	_, all := manifest.ParseWith(src, manifest.Options{})
	if !diag.HasErrors(all) {
		t.Fatalf("the test manifest has no error: %v", all)
	}
	for _, limit := range []int{2, 5, 21} {
		if _, got := manifest.ParseWith(src, manifest.Options{MaxDiagnostics: limit}); !diag.HasErrors(got) || len(got) > limit {
			t.Errorf("limit %d: %d diagnostics, has an error: %v", limit, len(got), diag.HasErrors(got))
		}
	}
}

// TestParseWithPassesTheDocumentLimits: Options.Limits are the limits of
// the document stage.
func TestParseWithPassesTheDocumentLimits(t *testing.T) {
	src := manyWrongTypes(5)
	m, got := manifest.ParseWith(src, manifest.Options{Limits: document.Limits{MaxBytes: 10}})
	if m != nil || !diag.Has(got, diag.TooLarge) {
		t.Errorf("a file over MaxBytes: manifest %v, diagnostics %v", m != nil, got)
	}
	doc, _ := document.Parse(src, document.Limits{})
	if _, got := manifest.FromDocumentWith(doc, manifest.Options{MaxDiagnostics: 3}); len(got) != 3 {
		t.Errorf("FromDocumentWith with a limit of 3: %d diagnostics", len(got))
	}
}
