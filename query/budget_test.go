package query

import (
	"math"
	"strings"
	"testing"
)

// TestBudgetUsed checks the sum the response reports and that it never
// exceeds the budget.
func TestBudgetUsed(t *testing.T) {
	m := parse(t, `
units:
  - {id: a, path: a.md, intent: "x", hints: {token_estimate: 400}}
  - {id: b, path: b.md, intent: "x", hints: {token_estimate: 700}}
  - {id: c, path: c.md, intent: "x", hints: {size_bytes: 1001}}
  - {id: d, path: d.md, intent: "x"}
`)
	resp := mustRun(t, m, Request{MaxTokenBudget: new(int64(700)), OnMissingEstimate: EstimateSizeBytes})
	// a takes 400; b (700) does not fit the 300 left; c costs 251 and
	// fits; d has no declared cost and is taken at 0.
	wantIDs(t, resp, "a", "c", "d")
	wantExcluded(t, resp, "b", ExcludedOverBudget)
	if *resp.BudgetUsed != 651 {
		t.Errorf("budget_used %d, want 651", *resp.BudgetUsed)
	}
	if *resp.BudgetExact {
		t.Error("budget_exact is true with a unit of unknown cost among the results")
	}
}

// TestOnMissingEstimate pins the three values of the field on one manifest
// (finding Q4). The default is SPEC.md:4154-4155: a unit without
// token_estimate counts 0 and is always included, whatever its size_bytes
// says, and the response names it.
func TestOnMissingEstimate(t *testing.T) {
	m := parse(t, `
units:
  - {id: known, path: a.md, intent: "x", hints: {token_estimate: 100}}
  - {id: small, path: b.md, intent: "x", hints: {size_bytes: 401}}
  - {id: large, path: c.md, intent: "x", hints: {size_bytes: 40000}}
  - {id: unknown, path: d.md, intent: "x"}
`)
	cases := []struct {
		value   string
		results []string
		used    int64
		exact   bool
		code    string // the exclusion code of every unit that is left out
		named   string // the units the warning names
	}{
		{"", []string{"known", "small", "large", "unknown"}, 100, false, "", "3 units 'small', 'large', 'unknown':"},
		{EstimateInclude, []string{"known", "small", "large", "unknown"}, 100, false, "", "3 units 'small', 'large', 'unknown':"},
		{EstimateSizeBytes, []string{"known", "small", "unknown"}, 201, false, ExcludedOverBudget, "unit 'unknown':"},
		{EstimateExclude, []string{"known", "small"}, 201, true, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.value, func(t *testing.T) {
			resp := mustRun(t, m, Request{MaxTokenBudget: new(int64(1000)), OnMissingEstimate: tc.value})
			wantIDs(t, resp, tc.results...)
			if *resp.BudgetUsed != tc.used || *resp.BudgetExact != tc.exact {
				t.Errorf("used %d exact %v, want %d %v", *resp.BudgetUsed, *resp.BudgetExact, tc.used, tc.exact)
			}
			if tc.code != "" {
				wantExcluded(t, resp, "large", tc.code)
			}
			if tc.value == EstimateExclude {
				wantExcluded(t, resp, "large", ExcludedOverBudget)
				wantExcluded(t, resp, "unknown", ExcludedEstimateMissing)
			}
			if tc.named == "" {
				if len(resp.Warnings) != 0 {
					t.Errorf("warnings: %v", resp.Warnings)
				}
				return
			}
			if len(resp.Warnings) != 1 || string(resp.Warnings[0].Code) != CodeBudgetEstimateMissing ||
				!strings.HasPrefix(resp.Warnings[0].Message, tc.named) {
				t.Errorf("warnings %v, want %s about %s", resp.Warnings, CodeBudgetEstimateMissing, tc.named)
			}
		})
	}
	// Without a budget the cost is not looked at.
	if resp := mustRun(t, m, Request{}); len(resp.Warnings) != 0 || len(resp.Results) != 4 {
		t.Errorf("without a budget: %v, %v", ids(resp), resp.Warnings)
	}
}

// TestSummaryAtTheEdgeOfTheBudget pins three points of the substitution: a
// summary that costs exactly what is left is taken, a summary that is a
// result already is not returned again, and a summary of unknown cost is not
// taken under on_missing_estimate: exclude.
func TestSummaryAtTheEdgeOfTheBudget(t *testing.T) {
	units := func(summary string) string {
		return `
units:
  - {id: first, path: a.md, intent: "deploy", triggers: [deploy], hints: {token_estimate: 60}}
  - {id: big, path: b.md, intent: "x", triggers: [deploy], hints: {token_estimate: 6000, summary_unit: tldr}}
  - ` + summary + "\n"
	}
	req := Request{Terms: []string{"deploy"}, MaxTokenBudget: new(int64(100))}

	exact := parse(t, units(`{id: tldr, path: t.md, intent: "y", hints: {token_estimate: 40}}`))
	resp := mustRun(t, exact, req)
	wantIDs(t, resp, "first", "tldr")
	if *resp.BudgetUsed != 100 {
		t.Errorf("budget_used %d, want 100", *resp.BudgetUsed)
	}

	taken := parse(t, units(`{id: tldr, path: t.md, intent: "deploy deploy", triggers: [deploy], hints: {token_estimate: 10}}`))
	resp = mustRun(t, taken, req)
	wantIDs(t, resp, "first", "tldr")
	if resp.Results[1].SubstitutedFor != "" {
		t.Errorf("the summary had a place of its own: %+v", resp.Results[1])
	}
	wantExcluded(t, resp, "big", ExcludedOverBudget)

	unknown := parse(t, units(`{id: tldr, path: t.md, intent: "y"}`))
	wantIDs(t, mustRun(t, unknown, req), "first", "tldr")
	req.OnMissingEstimate = EstimateExclude
	resp = mustRun(t, unknown, req)
	wantIDs(t, resp, "first")
	wantExcluded(t, resp, "tldr", ExcludedNoMatch)
	if !*resp.BudgetExact {
		t.Error("budget_exact is false under exclude")
	}
}

// TestOnMissingEstimateExclude pins the strict option of finding Q4: under a
// budget, a unit that declares no cost is left out with its own code. A unit
// with only size_bytes has a cost and stays. Without a budget the option has
// no effect.
func TestOnMissingEstimateExclude(t *testing.T) {
	m := parse(t, `
units:
  - {id: known, path: a.md, intent: "x", hints: {token_estimate: 100}}
  - {id: sized, path: b.md, intent: "x", hints: {size_bytes: 400}}
  - {id: unknown, path: c.md, intent: "x"}
  - {id: big, path: d.md, intent: "x", hints: {token_estimate: 9000, summary_unit: unknown}}
`)
	resp := mustRun(t, m, Request{MaxTokenBudget: new(int64(1000)), OnMissingEstimate: EstimateExclude})
	wantIDs(t, resp, "known", "sized")
	wantExcluded(t, resp, "unknown", ExcludedEstimateMissing)
	// The summary of big has no cost either, so it is not substituted.
	wantExcluded(t, resp, "big", ExcludedOverBudget)
	if !*resp.BudgetExact {
		t.Error("budget_exact is false though every result has a declared cost")
	}

	resp = mustRun(t, m, Request{OnMissingEstimate: EstimateExclude})
	wantIDs(t, resp, "known", "sized", "unknown", "big")
}

// TestNegativeEstimateIsNotACost checks that a negative figure can never add
// to a budget: it is read as not declared.
func TestNegativeEstimateIsNotACost(t *testing.T) {
	m := parse(t, `
units:
  - {id: negative, path: a.md, intent: "x", hints: {token_estimate: -5000}}
  - {id: fallback, path: b.md, intent: "x", hints: {token_estimate: -1, size_bytes: 40}}
  - {id: both, path: c.md, intent: "x", hints: {token_estimate: -1, size_bytes: -40}}
  - {id: big, path: d.md, intent: "x", hints: {token_estimate: 600}}
`)
	resp := mustRun(t, m, Request{MaxTokenBudget: new(int64(500)), OnMissingEstimate: EstimateSizeBytes})
	wantIDs(t, resp, "negative", "fallback", "both")
	wantExcluded(t, resp, "big", ExcludedOverBudget)
	if *resp.BudgetUsed != 10 || *resp.BudgetExact {
		t.Errorf("used %d exact %v, want 10 and false", *resp.BudgetUsed, *resp.BudgetExact)
	}
}

// TestHugeCosts checks that the largest figures a manifest can hold neither
// overflow nor fit.
func TestHugeCosts(t *testing.T) {
	m := parse(t, `
units:
  - {id: a, path: a.md, intent: "x", hints: {token_estimate: 9223372036854775807}}
  - {id: b, path: b.md, intent: "x", hints: {size_bytes: 9223372036854775807}}
  - {id: c, path: c.md, intent: "x", hints: {token_estimate: 1}}
`)
	resp := mustRun(t, m, Request{MaxTokenBudget: new(int64(math.MaxInt64)), OnMissingEstimate: EstimateSizeBytes})
	// a takes the whole budget; b costs a quarter of it and no longer
	// fits; neither does c.
	wantIDs(t, resp, "a")
	if *resp.BudgetUsed != math.MaxInt64 {
		t.Errorf("used %d", *resp.BudgetUsed)
	}
	resp = mustRun(t, m, Request{MaxTokenBudget: new(int64(math.MaxInt64 - 1)), OnMissingEstimate: EstimateSizeBytes})
	// a no longer fits; b costs ceil(MaxInt64 / 4) and c fits after it.
	wantIDs(t, resp, "b", "c")
}

// TestSummaryIsNeverReturnedPastAFilter pins rule R3 for substitution beyond
// the case budget-summary-fails-predicate: a summary that any filter removed
// for this request is not returned through its original either. A summary
// that only failed to match the terms is a different matter: it is returned
// for the unit it summarises.
func TestSummaryIsNeverReturnedPastAFilter(t *testing.T) {
	const big = `
units:
  - id: big
    path: big.md
    intent: "x"
    audience: [agent]
    sensitivity: public
    triggers: [deploy]
    hints: {token_estimate: 6000, summary_unit: tldr}
`
	cases := []struct {
		name, summary string
		req           Request
		wantCode      string
	}{
		{
			"strict not_for on a summary that does not match the terms",
			`  - {id: tldr, path: t.md, intent: "y", hints: {token_estimate: 100}, not_for: ["Legacy pipeline"], not_for_strict: true}`,
			Request{Terms: []string{"deploy", "legacy"}},
			ExcludedNoMatch,
		},
		{
			"strict not_for on a summary that matches the terms",
			`  - {id: tldr, path: t.md, intent: "y", triggers: [deploy], hints: {token_estimate: 100}, not_for: ["Legacy pipeline"], not_for_strict: true}`,
			Request{Terms: []string{"deploy", "legacy"}},
			ExcludedNotForStrict,
		},
		{
			"superseded summary",
			`  - {id: tldr, path: t.md, intent: "y", triggers: [deploy], hints: {token_estimate: 100}, temporal: {superseded_by: next}}
  - {id: next, path: n.md, intent: "y", triggers: [deploy], hints: {token_estimate: 7000}}`,
			Request{Terms: []string{"deploy"}},
			ExcludedSuperseded,
		},
		{
			"superseded summary that does not match the terms",
			`  - {id: tldr, path: t.md, intent: "y", hints: {token_estimate: 100}, temporal: {superseded_by: next}}
  - {id: next, path: n.md, intent: "y", hints: {token_estimate: 100}}`,
			Request{Terms: []string{"deploy"}},
			ExcludedNoMatch,
		},
		{
			"summary for another audience",
			`  - {id: tldr, path: t.md, intent: "y", audience: [human], hints: {token_estimate: 100}}`,
			Request{Terms: []string{"deploy"}, Audience: "agent"},
			ExcludedAudience,
		},
		{
			"summary above the sensitivity ceiling",
			`  - {id: tldr, path: t.md, intent: "y", sensitivity: restricted, hints: {token_estimate: 100}}`,
			Request{Terms: []string{"deploy"}, SensitivityMax: "internal"},
			ExcludedSensitivity,
		},
		{
			"summary outside its validity window",
			`  - {id: tldr, path: t.md, intent: "y", hints: {token_estimate: 100}, temporal: {valid_until: "2020-01-01"}}`,
			Request{Terms: []string{"deploy"}},
			ExcludedOutsideValidity,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := parse(t, big+tc.summary+"\n")
			tc.req.MaxTokenBudget = new(int64(1000))
			resp := mustRun(t, m, tc.req)
			for _, r := range resp.Results {
				if r.UnitID == "tldr" {
					t.Fatalf("the summary was returned: %+v", r)
				}
			}
			wantExcluded(t, resp, "big", ExcludedOverBudget)
			wantExcluded(t, resp, "tldr", tc.wantCode)
		})
	}
}

// TestSubstituteCarriesCaution checks that a substituted summary carries the
// caution of the unit it replaces, with that unit's demoted score. The
// summary's own soft not_for is not looked at: the result stands at the
// place the original earned, and a caution of its own would put a cautioned
// result before an uncautioned one of the same score.
func TestSubstituteCarriesCaution(t *testing.T) {
	m := parse(t, `
units:
  - id: big
    path: big.md
    intent: "x"
    triggers: [deploy]
    not_for: ["Legacy pipeline"]
    hints: {token_estimate: 6000, summary_unit: tldr}
  - {id: tldr, path: t.md, intent: "y", hints: {token_estimate: 100}, not_for: ["Rollback steps"]}
`)
	resp := mustRun(t, m, Request{Terms: []string{"deploy", "legacy"}, MaxTokenBudget: new(int64(1000))})
	wantIDs(t, resp, "tldr")
	r := resp.Results[0]
	if r.Score != 2 || r.Caution != "not_for match: 'Legacy pipeline'" || r.SubstitutedFor != "big" {
		t.Errorf("got %+v", r)
	}
	resp = mustRun(t, m, Request{Terms: []string{"deploy", "rollback"}, MaxTokenBudget: new(int64(1000))})
	r = resp.Results[0]
	if r.Score != 5 || r.Caution != "" || r.SubstitutedFor != "big" {
		t.Errorf("got %+v", r)
	}
}

// TestSubstituteBelowTheLimit checks the code of a summary that was taken as
// a substitute and then cut by the limit: a unit that had been left out
// before keeps that code, as the code of the first step that removed it; a
// unit that was still a candidate gets "limit". Either way every unit is
// listed once.
func TestSubstituteBelowTheLimit(t *testing.T) {
	m := parse(t, `
units:
  - {id: top, path: a.md, intent: "deploy", triggers: [deploy], hints: {token_estimate: 10}}
  - {id: big, path: b.md, intent: "x", triggers: [deploy], hints: {token_estimate: 6000, summary_unit: tldr}}
  - {id: tldr, path: c.md, intent: "y", hints: {token_estimate: 100}}
  - {id: big2, path: d.md, intent: "x", triggers: [deploy], hints: {token_estimate: 6000, summary_unit: tldr2}}
  - {id: tldr2, path: deploy.md, intent: "y", hints: {token_estimate: 100}}
`)
	req := Request{Terms: []string{"deploy"}, MaxTokenBudget: new(int64(1000)), Limit: new(1)}
	resp := mustRun(t, m, req)
	wantIDs(t, resp, "top")
	wantExcluded(t, resp, "big", ExcludedOverBudget)
	wantExcluded(t, resp, "tldr", ExcludedNoMatch)
	wantExcluded(t, resp, "big2", ExcludedOverBudget)
	wantExcluded(t, resp, "tldr2", ExcludedLimit)
	if len(resp.Excluded) != 4 {
		t.Errorf("excluded: %v", resp.Excluded)
	}

	req.Limit = nil
	resp = mustRun(t, m, req)
	wantIDs(t, resp, "top", "tldr", "tldr2")
	if resp.Results[1].SubstitutedFor != "big" || resp.Results[2].SubstitutedFor != "big2" {
		t.Errorf("substituted_for: %+v", resp.Results)
	}
}

// TestSummaryOfItself checks that a unit that names itself as its summary is
// simply left out when it does not fit.
func TestSummaryOfItself(t *testing.T) {
	m := parse(t, `
units:
  - {id: a, path: a.md, intent: "x", hints: {token_estimate: 6000, summary_unit: a}}
`)
	resp := mustRun(t, m, Request{MaxTokenBudget: new(int64(1000))})
	wantIDs(t, resp)
	wantExcluded(t, resp, "a", ExcludedOverBudget)
}
