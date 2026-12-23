package query

import (
	"testing"
)

// TestScorerDefault checks that a request that names no scorer, and one
// that names the baseline, are scored alike and say so.
func TestScorerDefault(t *testing.T) {
	m := parse(t, `
units:
  - {id: alpha, path: docs/billing.md, intent: "Billing invoices", triggers: [pricing]}
`)
	for _, scorer := range []string{"", ScorerBaseline} {
		resp := mustRun(t, m, Request{Terms: []string{"i"}, Scorer: scorer})
		if resp.Scoring != ScorerBaseline {
			t.Errorf("scorer %q: scoring %q", scorer, resp.Scoring)
		}
		// "i" is a letter of the trigger, of the intent and of the path.
		if len(resp.Results) != 1 || resp.Results[0].Score != 9 {
			t.Errorf("scorer %q: %+v", scorer, resp.Results)
		}
	}
	if resp := mustRun(t, m, Request{Terms: []string{"i"}, Scorer: ScorerGuarded}); resp.Scoring != ScorerGuarded {
		t.Errorf("scoring %q", resp.Scoring)
	}
}

// TestGuardedScorer is the one rule that sets the guarded scorer apart: a
// term of fewer than three code points matches a field as a whole word
// only. Each case gives the score under the baseline and under the guard.
func TestGuardedScorer(t *testing.T) {
	cases := []struct {
		name, unit, term  string
		baseline, guarded int
	}{
		{"one letter inside words",
			`{id: alpha, path: docs/billing.md, intent: "Billing invoices", triggers: [pricing]}`, "i", 9, 0},
		{"one letter that is a word of the intent",
			`{id: alpha, path: docs/x.md, intent: "How do I rotate a key?", triggers: [rotation]}`, "i", 8, 3},
		{"one letter that is a word of a trigger",
			`{id: alpha, path: docs/x.md, intent: "Grades", triggers: ["plan a"]}`, "a", 9, 5},
		{"two letters inside a word",
			`{id: alpha, path: docs/x.md, intent: "Categories", triggers: [logo]}`, "go", 8, 0},
		{"two letters that are a word",
			`{id: alpha, path: docs/x.md, intent: "How are Go modules built?", triggers: [go modules]}`, "go", 8, 8},
		{"a word of the id, between hyphens",
			`{id: ci-pipeline, path: docs/x.md, intent: "x"}`, "ci", 1, 1},
		{"letters of the path, not a word of it",
			`{id: alpha, path: docs/pricing.md, intent: "x"}`, "ci", 1, 0},
		{"a word of the path, between a slash and a full stop",
			`{id: alpha, path: docs/ci.md, intent: "x"}`, "ci", 1, 1},
		{"a word of an alias",
			`{id: alpha, path: docs/x.md, intent: "x", aliases: [ui-kit]}`, "ui", 1, 1},
		{"letters of an alias",
			`{id: alpha, path: docs/x.md, intent: "x", aliases: [build]}`, "ui", 1, 0},
		{"three letters are matched by substring",
			`{id: alpha, path: docs/x.md, intent: "Rapid releases", triggers: [capital]}`, "api", 8, 8},
		{"the length is in code points: two letters of three bytes",
			`{id: alpha, path: docs/x.md, intent: "Føle", triggers: [søle]}`, "øl", 8, 0},
		{"the length is in code points: three letters",
			`{id: alpha, path: docs/x.md, intent: "Blåbær", triggers: [blåbærsyltetøy]}`, "blå", 8, 8},
		{"a short term is folded like any other",
			`{id: alpha, path: docs/x.md, intent: "What is CI?", triggers: [CI]}`, "ci", 8, 8},
		{"two characters of a script without spaces",
			`{id: alpha, path: docs/x.md, intent: "前端登录流程", triggers: [登录页面]}`, "登录", 8, 8},
		{"a digit is a word",
			`{id: alpha, path: docs/x.md, intent: "Level 2 conformance", triggers: [level 2, v2 api]}`, "2", 8, 8},
		{"a digit inside a word",
			`{id: alpha, path: docs/x.md, intent: "The v2 API", triggers: [oauth2]}`, "2", 8, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := parse(t, "units:\n  - "+tc.unit+"\n")
			for scorer, want := range map[string]int{ScorerBaseline: tc.baseline, ScorerGuarded: tc.guarded} {
				resp := mustRun(t, m, Request{Terms: []string{tc.term}, Scorer: scorer})
				got := 0
				if len(resp.Results) == 1 {
					got = resp.Results[0].Score
				}
				if got != want {
					t.Errorf("%s: score %d, want %d (%+v)", scorer, got, want, resp.Results)
				}
				if want == 0 {
					wantExcluded(t, resp, "alpha", ExcludedNoMatch)
				}
			}
		})
	}
}

// TestGuardedScorerLeavesTheRestAlone checks that the guard changes scoring
// and nothing else: with terms of three code points or more, and with no
// terms, the two scorers give the same response apart from the name.
func TestGuardedScorerLeavesTheRestAlone(t *testing.T) {
	requests := []Request{
		{},
		{Terms: []string{"deploy", "legacy"}, MaxTokenBudget: new(int64(2000))},
		{Terms: []string{"rollout", "pipeline", "deploy-prod"}, Limit: new(0)},
		{Terms: []string{"deploy"}, IncludeAllTemporal: true, Limit: new(0)},
	}
	m := parse(t, goldenManifest)
	for i, req := range requests {
		req.Scorer = ScorerBaseline
		baseline := mustRun(t, m, req)
		req.Scorer = ScorerGuarded
		guarded := mustRun(t, m, req)
		if guarded.Scoring != ScorerGuarded {
			t.Errorf("request %d: scoring %q", i, guarded.Scoring)
		}
		guarded.Scoring = baseline.Scoring
		if a, b := asJSON(t, baseline), asJSON(t, guarded); a != b {
			t.Errorf("request %d:\nbaseline %s\nguarded  %s", i, a, b)
		}
	}
}

// TestGuardedScorerDoesNotChangeNotFor checks that not_for matching, which
// is by whole words under every scorer, is the same under both.
func TestGuardedScorerDoesNotChangeNotFor(t *testing.T) {
	m := parse(t, `
units:
  - id: strict
    path: a.md
    intent: "How do services authenticate?"
    triggers: [authentication]
    not_for: ["End-user login and session management"]
    not_for_strict: true
`)
	for _, scorer := range []string{ScorerBaseline, ScorerGuarded} {
		resp := mustRun(t, m, Request{Terms: []string{"authentication", "i"}, Scorer: scorer})
		wantIDs(t, resp, "strict")
		resp = mustRun(t, m, Request{Terms: []string{"authentication", "login"}, Scorer: scorer})
		wantExcluded(t, resp, "strict", ExcludedNotForStrict)
	}
}
