package compose

import (
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
)

// Rule: the computed hints at the root of the composing manifest
// (unit_count, total_token_estimate, has_summaries, has_chunks; SPEC §4.10)
// were computed for the file as written. The composed manifest carries one
// only when it equals the value of the composed units; otherwise the value
// is dropped and named in a warning. The other root hints are carried.
func TestComputedRootHints(t *testing.T) {
	included := doc("", u("x", "hints:\n  token_estimate: 300\n  summary_available: true"), u("y", "hints:\n  token_estimate: 50"))
	local := u("l", "hints:\n  token_estimate: 7")
	tests := []struct {
		name    string
		hints   string
		dropped []string
		count   int64
		tokens  int64
	}{
		{"the values of the file as written", "unit_count: 1\n  total_token_estimate: 7\n  has_summaries: false\n  has_chunks: false",
			[]string{"hints.unit_count", "hints.total_token_estimate", "hints.has_summaries"}, 0, 0},
		{"the values of the composed manifest", "unit_count: 3\n  total_token_estimate: 357\n  has_summaries: true\n  has_chunks: false",
			nil, 3, 357},
		{"one right, one wrong", "unit_count: 3\n  total_token_estimate: 7", []string{"hints.total_token_estimate"}, 3, 0},
		{"only hints that are not computed", "has_summaries: true", nil, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := ok(t, map[string]string{
				"knowledge.yaml": doc("hints:\n  recommended_entry_point: l\n  "+tt.hints+"\n"+includes("source: a.yaml"), local),
				"a.yaml":         included,
			})
			hints := res.Manifest.Hints.Value()
			if hints.RecommendedEntryPoint.Value() != "l" {
				t.Error("recommended_entry_point is not carried")
			}
			if hints.UnitCount.Value() != tt.count || hints.TotalTokenEstimate.Value() != tt.tokens {
				t.Errorf("unit_count = %d, total_token_estimate = %d; want %d and %d",
					hints.UnitCount.Value(), hints.TotalTokenEstimate.Value(), tt.count, tt.tokens)
			}
			if hints.UnitCount.IsSet() != (tt.count != 0) || hints.TotalTokenEstimate.IsSet() != (tt.tokens != 0) {
				t.Error("a dropped hint is still set, or a kept one is not")
			}
			warnings := find(res.Diagnostics, diag.CompositionRootNotCarried)
			if len(tt.dropped) == 0 {
				if len(warnings) != 0 {
					t.Errorf("a warning for hints that hold: %v", warnings)
				}
				return
			}
			if len(warnings) != 1 || warnings[0].Path != tt.dropped[0] || warnings[0].Line == 0 {
				t.Fatalf("warnings = %v", warnings)
			}
			for _, name := range []string{"hints.unit_count", "hints.total_token_estimate", "hints.has_summaries", "hints.has_chunks"} {
				if named := strings.Contains(warnings[0].Message, name); named != slices.Contains(tt.dropped, name) {
					t.Errorf("the warning names %s = %v", name, named)
				}
			}
			// The source manifest is not changed.
			if !res.Sources[0].Manifest.Hints.Value().TotalTokenEstimate.IsSet() {
				t.Error("the manifest as written lost its hint")
			}
		})
	}
}

// Rule: a manifest without a composition block is returned as written, its
// root hints too, whatever they say.
func TestRootHintsWithoutComposition(t *testing.T) {
	res := ok(t, map[string]string{"knowledge.yaml": doc("hints:\n  unit_count: 9\n", u("x"))})
	if res.Manifest.Hints.Value().UnitCount.Value() != 9 || len(res.Diagnostics) != 0 {
		t.Errorf("the hints were changed: %v", res.Diagnostics)
	}
}

// Rule: the sum of the token estimates does not overflow.
func TestTotalTokenEstimateSaturates(t *testing.T) {
	big := "hints:\n  token_estimate: 9223372036854775807"
	res := ok(t, map[string]string{
		"knowledge.yaml": doc("hints:\n  total_token_estimate: 9223372036854775807\n" + includes("source: a.yaml")),
		"a.yaml":         doc("", u("x", big), u("y", big)),
	})
	if !res.Manifest.Hints.Value().TotalTokenEstimate.IsSet() {
		t.Errorf("the saturated sum was not taken as equal: %v", res.Diagnostics)
	}
}
