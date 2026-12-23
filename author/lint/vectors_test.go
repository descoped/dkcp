package lint

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// lintVectorFile is the vector file of finding A9, shared with other
// implementations of the lint.
const lintVectorFile = "../../conformance/proposed/vectors/lint/imperative.json"

// The number of vectors in the file and how many of them are open. A vector
// that is added, removed or settled changes one of them, so no case can stop
// running without a change here.
const (
	wantLintVectors     = 76
	wantOpenLintVectors = 8
)

// TestConformanceProposedLintVectors runs the vector file. Its expected values
// were decided by hand from the spec's boundary between describing and
// instructing. A vector marked open is one where this rule set gives the other
// result: it is skipped and counted, and it fails the test once the rule set
// agrees with it, so that the mark is removed.
func TestConformanceProposedLintVectors(t *testing.T) {
	data, err := os.ReadFile(lintVectorFile)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		RuleSet string `json:"rule_set"`
		Vectors []struct {
			Name     string  `json:"name"`
			Text     string  `json:"text"`
			Flagged  bool    `json:"flagged"`
			Rule     *string `json:"rule"`
			Open     bool    `json:"_open"`
			OpenNote string  `json:"_note"`
		} `json:"vectors"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if file.RuleSet != Version {
		t.Fatalf("the file names rule set %q, this is %q", file.RuleSet, Version)
	}
	ran, open := 0, 0
	seen := map[string]bool{}
	for _, v := range file.Vectors {
		if v.Name == "" || seen[v.Name] {
			t.Errorf("vector name %q is empty or used twice", v.Name)
		}
		seen[v.Name] = true
		got := ruleNames(Check(v.Text))
		agrees := (len(got) > 0) == v.Flagged
		if agrees && v.Flagged && v.Rule != nil {
			agrees = slices.Contains(got, *v.Rule)
		}
		if v.Open {
			open++
		} else {
			ran++
		}
		t.Run(v.Name, func(t *testing.T) {
			switch {
			case v.Open && v.OpenNote == "":
				t.Error("an open vector must say why in _note")
			case v.Open && agrees:
				t.Errorf("the rule set now gives the expected result (%v): remove _open", got)
			case v.Open:
				t.Skipf("open: flagged=%v expected, rules reported %v: %s", v.Flagged, got, v.OpenNote)
			case v.Flagged && v.Rule == nil:
				t.Error("a flagged vector that is not open must name its rule")
			case !v.Flagged && v.Rule != nil:
				t.Error("a vector that is not flagged names a rule")
			case !agrees && v.Flagged:
				t.Errorf("want rule %s, rules reported %v", *v.Rule, got)
			case !agrees:
				t.Errorf("want no finding, rules reported %v", got)
			}
		})
	}
	if ran+open != wantLintVectors || open != wantOpenLintVectors {
		t.Errorf("ran %d vectors and skipped %d open ones, want %d in all with %d open",
			ran, open, wantLintVectors, wantOpenLintVectors)
	}
}
