package mcpserver

import "testing"

// TestEmptyHint has one case for each code that decides the hint of a search without a result.
func TestEmptyHint(t *testing.T) {
	for _, tc := range []struct {
		name     string
		excluded map[string]int
		want     string
	}{
		{"no unit at all", nil, "no_match"},
		{"no unit matches", map[string]int{"no_match": 3}, "no_match"},
		{"a filter excludes some, the others do not match", map[string]int{"audience": 2, "no_match": 1}, "no_match"},
		{"a filter excludes every unit", map[string]int{"audience": 2, "outside_validity": 1}, "filtered"},
		{"a match with not_for_strict", map[string]int{"not_for_strict": 1, "no_match": 3}, "filtered"},
		{"a match with an unreadable not_for", map[string]int{"not_for_unreadable": 1, "no_match": 3}, "filtered"},
		{"a superseded match", map[string]int{"superseded": 1, "no_match": 3}, "filtered"},
		{"a match over the budget", map[string]int{"over_budget": 1, "no_match": 3}, "over_budget"},
		{"the budget is named before a rule of the manifest", map[string]int{"over_budget": 1, "not_for_strict": 1}, "over_budget"},
	} {
		if got := emptyHint(tc.excluded); got.Code != tc.want || got.Message == "" {
			t.Errorf("%s: %+v, want %s", tc.name, got, tc.want)
		}
	}
}
