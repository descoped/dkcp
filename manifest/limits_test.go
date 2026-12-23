package manifest_test

import (
	"strings"
	"testing"
	"unsafe"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
)

// TestAbsentFieldCostsOneWord guards the memory bound of the model. A unit
// has some forty optional fields and nested blocks; if an absent field held
// its value inline, one empty unit would take about 9 KB and a 1 MiB file of
// empty units would need gigabytes.
func TestAbsentFieldCostsOneWord(t *testing.T) {
	if got, want := unsafe.Sizeof(manifest.Opt[manifest.RateLimits]{}), unsafe.Sizeof(uintptr(0)); got != want {
		t.Errorf("an absent block takes %d bytes, want %d", got, want)
	}
	if got := unsafe.Sizeof(manifest.Unit{}); got > 512 {
		t.Errorf("an empty unit takes %d bytes, want at most 512", got)
	}
}

func TestUnitCeiling(t *testing.T) {
	atLimit := "project: p\nunits:\n" + strings.Repeat("- {}\n", manifest.MaxUnits)
	m, diags := manifest.Parse([]byte(atLimit), document.Limits{})
	if m == nil || diag.HasErrors(diags) || len(m.Units.Value()) != manifest.MaxUnits {
		t.Fatalf("a manifest with MaxUnits units must be read: %v", diags)
	}

	m, diags = manifest.Parse([]byte(atLimit+"- {}\n"), document.Limits{})
	if !diag.Has(diag.WithSeverity(diags, diag.SeverityError), diag.TooManyUnits) {
		t.Fatalf("one unit over the ceiling must be refused: %v", diags)
	}
	if m != nil && m.Units.IsSet() {
		t.Error("the units of a refused manifest must not be readable")
	}
}

// TestAliasedUnitsCountAgainstTheCeiling covers the short way to write very
// many units: one unit and a list of aliases to it.
func TestAliasedUnitsCountAgainstTheCeiling(t *testing.T) {
	src := "project: p\nx-template: &u {id: a}\nunits: [" + strings.Repeat("*u,", manifest.MaxUnits+1) + "]\n"
	_, diags := manifest.Parse([]byte(src), document.Limits{})
	if !diag.Has(diags, diag.TooManyUnits) {
		t.Fatalf("diagnostics: %v", diags)
	}
}

func TestDiagnosticsAreTruncated(t *testing.T) {
	// 1,500 list items of the wrong type, then a path that is refused.
	src := "project: p\nunits:\n  - id: a\n    triggers: [" + strings.Repeat("[x],", 1500) + "]\n    path: ../escape\n"
	m, diags := manifest.Parse([]byte(src), document.Limits{})
	if m == nil {
		t.Fatal("no manifest")
	}
	// The limit is the number of entries returned, the notice included.
	if got, want := len(diags), manifest.MaxDiagnostics; got != want {
		t.Fatalf("%d diagnostics, want %d", got, want)
	}
	if !diag.Has(diag.WithSeverity(diags, diag.SeverityError), diag.PathEscapesRoot) {
		t.Error("the error after the limit must be kept, or the verdict would depend on the limit")
	}
	// 1,501 diagnostics, 999 listed.
	last := diags[len(diags)-1]
	if last.Code != diag.DiagnosticsTruncated || last.Severity != diag.SeverityInfo || !strings.HasPrefix(last.Message, "502 more") {
		t.Errorf("last diagnostic = %v", last)
	}
}

// TestLongValuesAreCutInMessages covers the amplification through an alias:
// one long value, repeated in a message at every place that refers to it.
func TestLongValuesAreCutInMessages(t *testing.T) {
	long := strings.Repeat("ø", 50_000)
	src := "project: p\nx-long: &long \"" + long + "\"\nunits:\n  - id: *long\n    deprecated: *long\n    path: [*long]\n"
	_, diags := manifest.Parse([]byte(src), document.Limits{})
	if len(diags) != 2 {
		t.Fatalf("diagnostics: %d", len(diags))
	}
	for _, d := range diags {
		if len(d.Message) > 300 || len(d.Unit) > diag.MaxValueLength+3 {
			t.Errorf("message of %d bytes, unit of %d bytes", len(d.Message), len(d.Unit))
		}
		if !strings.Contains(d.Unit, "øøø...") {
			t.Errorf("the unit id should be cut at a character boundary: %q", d.Unit[len(d.Unit)-8:])
		}
	}
}
