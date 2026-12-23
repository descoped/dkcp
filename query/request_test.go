package query

import (
	"strings"
	"testing"
	"time"
)

var testNow = time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)

// TestParseRequestFields checks that every field of SPEC §15.2 is read under
// its name, with now, limit and the added filters.
func TestParseRequestFields(t *testing.T) {
	req, err := ParseRequest([]byte(`{
		"terms": ["authentication", "oauth2"],
		"scorer": "guarded",
		"audience": "agent",
		"scope": "module",
		"kind": "skill",
		"format": "markdown",
		"sensitivity_max": "internal",
		"max_token_budget": 8000,
		"include_summaries": false,
		"on_missing_estimate": "exclude",
		"exclude_deprecated": false,
		"has_capabilities": ["tool:kubectl", "permission:deploy-prod"],
		"exclude_stale": true,
		"federation_scope": "declared",
		"as_of": "2026-06-01",
		"include_all_temporal": false,
		"limit": 3,
		"now": "2026-07-01T12:00:00Z"
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Terms) != 2 || req.Scorer != ScorerGuarded || req.Audience != "agent" || req.Scope != "module" || req.Kind != "skill" ||
		req.Format != "markdown" || req.SensitivityMax != "internal" ||
		req.MaxTokenBudget == nil || *req.MaxTokenBudget != 8000 ||
		req.IncludeSummaries == nil || *req.IncludeSummaries ||
		req.OnMissingEstimate != EstimateExclude ||
		req.ExcludeDeprecated == nil || *req.ExcludeDeprecated ||
		len(req.HasCapabilities) != 2 || !req.ExcludeStale || req.FederationScope != FederationDeclared ||
		req.AsOf != "2026-06-01" || req.IncludeAllTemporal ||
		req.Limit == nil || *req.Limit != 3 || !req.Now.Equal(testNow) {
		t.Errorf("a field was not read: %+v", req)
	}
}

// TestParseRequestAbsentAndNull checks the three states the engine tells
// apart: a field that is absent or null has its default, and a list that is
// present and empty is set.
func TestParseRequestAbsentAndNull(t *testing.T) {
	req, err := ParseRequest([]byte(`{"now": "2026-07-01T12:00:00Z", "limit": null, "max_token_budget": null, "has_capabilities": null, "terms": null}`))
	if err != nil {
		t.Fatal(err)
	}
	if req.Limit != nil || req.MaxTokenBudget != nil || req.HasCapabilities != nil || req.Terms != nil ||
		req.IncludeSummaries != nil || req.ExcludeDeprecated != nil {
		t.Errorf("a null or absent field is set: %+v", req)
	}
	req, err = ParseRequest([]byte(`{"has_capabilities": [], "max_token_budget": 0, "limit": 0}`))
	if err != nil {
		t.Fatal(err)
	}
	if req.HasCapabilities == nil || req.MaxTokenBudget == nil || req.Limit == nil {
		t.Errorf("an empty list or a zero is read as absent: %+v", req)
	}
}

// TestParseRequestStrict checks that a request that cannot be read exactly
// is refused with request_invalid. An ignored field would be a filter that
// silently does not apply.
func TestParseRequestStrict(t *testing.T) {
	cases := map[string]string{
		"unknown field":         `{"sensitivty_max": "public"}`,
		"field in another case": `{"Terms": ["deploy"]}`,
		"name given twice":      `{"audience": "agent", "audience": "human"}`,
		"wrong type":            `{"terms": "deploy"}`,
		"number as text":        `{"limit": "5"}`,
		"fraction":              `{"limit": 1.5}`,
		"data after the object": `{} {}`,
		"not an object":         `["deploy"]`,
		"not JSON":              `terms: [deploy]`,
		"empty":                 ``,
		"invalid UTF-8":         "{\"audience\": \"\xff\"}",
		"now without an offset": `{"now": "2026-07-01T12:00:00"}`,
		"now as a date":         `{"now": "2026-07-01"}`,
		"too large":             `{"terms": ["` + strings.Repeat("a", MaxRequestBytes) + `"]}`,
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := ParseRequest([]byte(in))
			if err == nil {
				t.Fatal("accepted")
			}
			if err.Code != CodeRequestInvalid {
				t.Errorf("code %s, want %s", err.Code, CodeRequestInvalid)
			}
		})
	}
}

// TestRequestRefused checks the stable code of every request Run refuses.
func TestRequestRefused(t *testing.T) {
	m := parse(t, `
units:
  - {id: alpha, path: a.md, intent: "How is the service shipped?"}
`)
	long := strings.Repeat("é", MaxTermLength+1)
	cases := []struct {
		name string
		req  Request
		want string
	}{
		{"no evaluation time", Request{}, CodeNowMissing},
		{"too many terms", Request{Now: testNow, Terms: make([]string, MaxTerms+1)}, CodeTooManyTerms},
		{"term too long", Request{Now: testNow, Terms: []string{long}}, CodeTermTooLong},
		{"term not UTF-8", Request{Now: testNow, Terms: []string{"de\xffploy"}}, CodeTermInvalid},
		{"unknown ceiling", Request{Now: testNow, SensitivityMax: "secret"}, CodeSensitivityMaxUnknown},
		{"ceiling in another case", Request{Now: testNow, SensitivityMax: "Public"}, CodeSensitivityMaxUnknown},
		{"negative budget", Request{Now: testNow, MaxTokenBudget: new(int64(-1))}, CodeBudgetNegative},
		{"negative limit", Request{Now: testNow, Limit: new(-1)}, CodeLimitNegative},
		{"unknown estimate rule", Request{Now: testNow, OnMissingEstimate: "skip"}, CodeOnMissingEstimateUnknown},
		{"too many capabilities", Request{Now: testNow, HasCapabilities: make([]string, MaxCapabilities+1)}, CodeTooManyCapabilities},
		{"unknown federation scope", Request{Now: testNow, FederationScope: "recursive"}, CodeFederationScopeUnknown},
		{"scorer unknown", Request{Now: testNow, Scorer: "bm25"}, CodeScorerUnknown},
		{"scorer in another case", Request{Now: testNow, Scorer: "Guarded"}, CodeScorerUnknown},
		{"as_of not a date", Request{Now: testNow, AsOf: "yesterday"}, CodeAsOfInvalid},
		{"as_of without an offset", Request{Now: testNow, AsOf: "2026-07-01T12:00:00"}, CodeAsOfInvalid},
		{"conflict with a past date", Request{Now: testNow, AsOf: "2025-06-15", IncludeAllTemporal: true}, CodeTemporalQueryConflict},
		{"conflict with an instant of today", Request{Now: testNow, AsOf: "2026-07-01T12:00:00Z", IncludeAllTemporal: true}, CodeTemporalQueryConflict},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := Run(m, tc.req)
			if resp.Error == nil {
				t.Fatalf("answered: %+v", resp)
			}
			if resp.Error.Code != tc.want {
				t.Errorf("code %s, want %s", resp.Error.Code, tc.want)
			}
			if resp.Err() == nil || !strings.Contains(resp.Err().Error(), tc.want) {
				t.Errorf("Err() = %v", resp.Err())
			}
			if resp.Results != nil || resp.Excluded != nil || resp.LoadOrder != nil || resp.Warnings != nil ||
				resp.Scoring != "" || resp.BudgetExact != nil {
				t.Errorf("a refused request carries more than its error: %+v", resp)
			}
		})
	}
}

// TestRequestAtTheLimits checks that the largest request that is allowed is
// answered.
func TestRequestAtTheLimits(t *testing.T) {
	m := parse(t, `
units:
  - {id: alpha, path: a.md, intent: "How is the service shipped?"}
`)
	terms := make([]string, MaxTerms)
	for i := range terms {
		terms[i] = strings.Repeat("é", MaxTermLength)
	}
	resp := Run(m, Request{Now: testNow, Terms: terms, HasCapabilities: make([]string, MaxCapabilities)})
	if resp.Error != nil {
		t.Fatal(resp.Error)
	}
}

// TestAsOfTodayIsNoConflict pins that include_all_temporal with as_of equal
// to today's date is accepted: the error is for "a date other than today"
// (SPEC.md:4463).
func TestAsOfTodayIsNoConflict(t *testing.T) {
	m := parse(t, `
units:
  - {id: alpha, path: a.md, intent: "x"}
`)
	resp := Run(m, Request{Now: testNow, AsOf: "2026-07-01", IncludeAllTemporal: true})
	if resp.Error != nil {
		t.Fatal(resp.Error)
	}
}

// TestRunWithoutManifest checks that a nil manifest and a nil Index are
// refused with a code and do not panic.
func TestRunWithoutManifest(t *testing.T) {
	if resp := Run(nil, Request{Now: testNow}); resp.Error == nil || resp.Error.Code != CodeManifestMissing {
		t.Errorf("Run(nil): %+v", resp)
	}
	var ix *Index
	if resp := ix.Run(Request{Now: testNow}); resp.Error == nil || resp.Error.Code != CodeManifestMissing {
		t.Errorf("nil Index: %+v", resp)
	}
}
