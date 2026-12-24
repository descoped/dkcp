package query

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// The fixtures in conformance/proposed/query pin the baseline case by case,
// and TestConformanceProposedQuery runs them. The tests here pin what the
// fixtures do not cover: the choices the engine had to make beyond them, the
// recoveries for a manifest that is not valid, and the fields of a result
// that the fixtures do not compare.

// TestDefaultRequest checks the zero request with a time: every unit, score
// 0, no reasons, declaration order, at most five.
func TestDefaultRequest(t *testing.T) {
	var b strings.Builder
	b.WriteString("units:\n")
	for i := 0; i < 7; i++ {
		fmt.Fprintf(&b, "  - {id: u%d, path: docs/u%d.md, intent: \"What is %d?\"}\n", i, i, i)
	}
	resp := mustRun(t, parse(t, b.String()), Request{})
	wantIDs(t, resp, "u0", "u1", "u2", "u3", "u4")
	for _, r := range resp.Results {
		if r.Score != 0 || r.MatchReason == nil || len(r.MatchReason) != 0 {
			t.Errorf("%s: score %d, reasons %v; want 0 and an empty list", r.UnitID, r.Score, r.MatchReason)
		}
	}
	wantExcluded(t, resp, "u5", ExcludedLimit)
	wantExcluded(t, resp, "u6", ExcludedLimit)
	if resp.Scoring != ScorerBaseline {
		t.Errorf("scoring %q", resp.Scoring)
	}
	if resp.BudgetExact != nil || resp.BudgetUsed != nil {
		t.Error("budget fields without a budget")
	}
}

// TestPredicateCodeOrder pins the code of a unit that fails more than one
// predicate: the first in the order of the exclusion codes. The order
// decides the code only.
func TestPredicateCodeOrder(t *testing.T) {
	m := parse(t, `
units:
  - id: alpha
    path: a.md
    intent: "x"
    audience: [human]
    scope: project
    kind: skill
    format: pdf
    deprecated: true
    sensitivity: restricted
    requires_capabilities: [kubectl]
    validated: "2020-01-01"
    freshness_policy: {max_age_days: 1}
    temporal: {valid_until: "2020-01-01"}
`)
	// Each request adds one filter the unit passes in front of the ones it
	// fails, so the reported code moves down the list.
	full := Request{
		Audience: "agent", Scope: "module", Kind: "knowledge", Format: "markdown",
		SensitivityMax: "public", HasCapabilities: []string{}, ExcludeStale: true,
	}
	steps := []struct {
		relax func(*Request)
		want  string
	}{
		{func(*Request) {}, ExcludedAudience},
		{func(r *Request) { r.Audience = "" }, ExcludedScope},
		{func(r *Request) { r.Scope = "" }, ExcludedKind},
		{func(r *Request) { r.Kind = "" }, ExcludedFormat},
		{func(r *Request) { r.Format = "" }, ExcludedDeprecated},
		{func(r *Request) { r.ExcludeDeprecated = new(false) }, ExcludedSensitivity},
		{func(r *Request) { r.SensitivityMax = "" }, ExcludedCapabilities},
		{func(r *Request) { r.HasCapabilities = nil }, ExcludedStale},
		{func(r *Request) { r.ExcludeStale = false }, ExcludedOutsideValidity},
	}
	req := full
	for _, step := range steps {
		step.relax(&req)
		resp := mustRun(t, m, req)
		wantExcluded(t, resp, "alpha", step.want)
	}
	req.IncludeAllTemporal = true
	wantIDs(t, mustRun(t, m, req), "alpha")
}

// TestPredicatesCommute checks rule R5 on the engine itself: a unit passes
// all filters together exactly when it passes each of them alone.
func TestPredicatesCommute(t *testing.T) {
	m := parse(t, `
freshness_policy: {max_age_days: 30}
units:
  - {id: a, path: a.md, intent: "x", audience: [agent], scope: module, sensitivity: public}
  - {id: b, path: b.md, intent: "x", audience: [human], scope: module, sensitivity: public}
  - {id: c, path: c.md, intent: "x", audience: [agent], scope: global, sensitivity: internal}
  - {id: d, path: d.md, intent: "x", audience: [agent], scope: module, deprecated: true, sensitivity: public}
  - {id: e, path: e.md, intent: "x", audience: [agent], scope: module, sensitivity: public, validated: "2026-01-01"}
  - {id: f, path: f.md, intent: "x", audience: [agent], scope: module, sensitivity: public, requires_capabilities: [helm]}
  - {id: g, path: g.md, intent: "x", audience: [agent], scope: module, sensitivity: public, temporal: {valid_from: "2027-01-01"}}
  - {id: h, path: h.md, intent: "x", audience: [agent], scope: module}
`)
	single := []Request{
		{Audience: "agent"},
		{Scope: "module"},
		{SensitivityMax: "public"},
		{HasCapabilities: []string{"kubectl"}},
		{ExcludeStale: true},
	}
	passesAll := map[string]bool{}
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		passesAll[id] = true
	}
	for _, req := range single {
		req.Limit = new(0)
		resp := mustRun(t, m, req)
		for id := range excluded(resp) {
			passesAll[id] = false
		}
	}
	all := Request{
		Audience: "agent", Scope: "module", SensitivityMax: "public",
		HasCapabilities: []string{"kubectl"}, ExcludeStale: true, Limit: new(0),
	}
	resp := mustRun(t, m, all)
	got := map[string]bool{}
	for _, id := range ids(resp) {
		got[id] = true
	}
	for id, want := range passesAll {
		if got[id] != want {
			t.Errorf("%s: returned %v with all filters, passes each alone %v", id, got[id], want)
		}
	}
	wantIDs(t, resp, "a")
}

// TestKindAndFormatFilters checks the two filters this engine adds to SPEC
// §15.2. A unit that declares no kind is of kind knowledge; a unit that
// declares no format has none and does not pass a format filter.
func TestKindAndFormatFilters(t *testing.T) {
	m := parse(t, `
units:
  - {id: doc, path: a.md, intent: "x", format: markdown}
  - {id: skill, path: b.md, intent: "x", kind: skill, format: markdown}
  - {id: spec, path: c.yaml, intent: "x", kind: schema, format: openapi}
  - {id: bare, path: d.txt, intent: "x"}
`)
	resp := mustRun(t, m, Request{Kind: "knowledge"})
	wantIDs(t, resp, "doc", "bare")
	wantExcluded(t, resp, "skill", ExcludedKind)
	wantExcluded(t, resp, "spec", ExcludedKind)

	resp = mustRun(t, m, Request{Format: "markdown"})
	wantIDs(t, resp, "doc", "skill")
	wantExcluded(t, resp, "spec", ExcludedFormat)
	wantExcluded(t, resp, "bare", ExcludedFormat)
}

// TestLimitingFieldOfWrongType pins rule R3 for the fields that limit: a
// value that cannot be read is the most restrictive value, never "not
// declared".
func TestLimitingFieldOfWrongType(t *testing.T) {
	m := parse(t, `
compliance: {sensitivity: public}
units:
  - {id: plain, path: a.md, intent: "x"}
  - {id: caps, path: b.md, intent: "x", requires_capabilities: kubectl}
  - {id: sens, path: c.md, intent: "x", sensitivity: [public]}
  - {id: from, path: d.md, intent: "x", temporal: {valid_from: [2020]}}
  - {id: block, path: e.md, intent: "x", temporal: "always"}
  - {id: date, path: f.md, intent: "x", temporal: {valid_until: "next year"}}
`)
	// With no filter, only the validity window applies.
	resp := mustRun(t, m, Request{Limit: new(0)})
	wantIDs(t, resp, "plain", "caps", "sens")
	wantExcluded(t, resp, "from", ExcludedOutsideValidity)
	wantExcluded(t, resp, "block", ExcludedOutsideValidity)
	wantExcluded(t, resp, "date", ExcludedOutsideValidity)

	// requires_capabilities written as a scalar: what it requires is not
	// known, so no set of capabilities satisfies it.
	resp = mustRun(t, m, Request{HasCapabilities: []string{"kubectl"}, Limit: new(0)})
	wantExcluded(t, resp, "caps", ExcludedCapabilities)

	// An entry that cannot be read is a requirement that is not known (R1).
	// Without a capability filter such a unit is returned.
	lost := parse(t, `
units:
  - {id: mapping, path: a.md, intent: "x", requires_capabilities: ["tool:kubectl", permission: deploy-prod]}
  - {id: list, path: b.md, intent: "x", requires_capabilities: [[permission, deploy-prod]]}
  - {id: "null", path: c.md, intent: "x", requires_capabilities: ["tool:kubectl", null]}
  - {id: whole, path: d.md, intent: "x", requires_capabilities: ["tool:kubectl"]}
  - {id: empty, path: e.md, intent: "x", requires_capabilities: []}
`)
	resp = mustRun(t, lost, Request{HasCapabilities: []string{"kubectl", "permission:deploy-prod"}})
	wantIDs(t, resp, "whole", "empty")
	for _, id := range []string{"mapping", "list", "null"} {
		wantExcluded(t, resp, id, ExcludedCapabilities)
	}
	wantIDs(t, mustRun(t, lost, Request{}), "mapping", "list", "null", "whole", "empty")

	// sensitivity written as a list: the root default does not stand in.
	resp = mustRun(t, m, Request{SensitivityMax: "restricted", Limit: new(0)})
	wantExcluded(t, resp, "sens", ExcludedSensitivityUnknown)
	if _, out := excluded(resp)["plain"]; out {
		t.Error("the unit that inherits the root sensitivity was left out")
	}

	// Under include_all_temporal the window is not looked at.
	resp = mustRun(t, m, Request{IncludeAllTemporal: true, Limit: new(0)})
	if len(resp.Excluded) != 0 {
		t.Errorf("excluded under include_all_temporal: %v", resp.Excluded)
	}

	// A validated date that cannot be read does not prove freshness. A
	// policy that cannot be read is an age limit of 0 days in the model
	// (manifest.EffectiveFreshnessPolicy): a unit validated before today is
	// stale, and the root policy does not stand in for the unit's. A unit
	// without a validated date is never stale (SPEC §15.7).
	m = parse(t, `
freshness_policy: {max_age_days: 30}
units:
  - {id: fresh, path: a.md, intent: "x", validated: "2026-06-20"}
  - {id: list, path: b.md, intent: "x", validated: [2026]}
  - {id: words, path: c.md, intent: "x", validated: "last week"}
  - {id: undated, path: d.md, intent: "x"}
  - {id: days, path: e.md, intent: "x", validated: "2026-06-20", freshness_policy: {max_age_days: soon}}
  - {id: policy, path: f.md, intent: "x", validated: "2026-06-20", freshness_policy: 30}
  - {id: undated-policy, path: g.md, intent: "x", freshness_policy: 30}
  - {id: own, path: h.md, intent: "x", validated: "2020-01-01", freshness_policy: {on_stale: warn}}
  - {id: today, path: i.md, intent: "x", validated: "2026-07-01", freshness_policy: 30}
`)
	resp = mustRun(t, m, Request{ExcludeStale: true, Limit: new(0)})
	wantIDs(t, resp, "fresh", "undated", "undated-policy", "own", "today")
	for _, id := range []string{"list", "words", "days", "policy"} {
		wantExcluded(t, resp, id, ExcludedStale)
	}
	if resp = mustRun(t, m, Request{Limit: new(0)}); len(resp.Excluded) != 0 {
		t.Errorf("excluded without exclude_stale: %v", resp.Excluded)
	}

	// A cost that cannot be read is an unknown cost.
	m = parse(t, `
units:
  - {id: words, path: a.md, intent: "x", hints: {token_estimate: many}}
  - {id: block, path: b.md, intent: "x", hints: large}
`)
	resp = mustRun(t, m, Request{MaxTokenBudget: new(int64(10))})
	wantIDs(t, resp, "words", "block")
	if *resp.BudgetExact || *resp.BudgetUsed != 0 {
		t.Errorf("budget_exact %v, budget_used %d", *resp.BudgetExact, *resp.BudgetUsed)
	}
	resp = mustRun(t, m, Request{MaxTokenBudget: new(int64(10)), OnMissingEstimate: EstimateExclude})
	wantExcluded(t, resp, "words", ExcludedEstimateMissing)
	wantExcluded(t, resp, "block", ExcludedEstimateMissing)
}

// TestRootTemporalOfWrongType checks that an unreadable root bound applies
// to the units that inherit it and not to a unit that sets its own.
func TestRootTemporalOfWrongType(t *testing.T) {
	m := parse(t, `
temporal: {valid_from: [2020]}
units:
  - {id: inherits, path: a.md, intent: "x"}
  - {id: own, path: b.md, intent: "x", temporal: {valid_from: "2020-01-01"}}
`)
	resp := mustRun(t, m, Request{})
	wantIDs(t, resp, "own")
	wantExcluded(t, resp, "inherits", ExcludedOutsideValidity)
}

// TestStalenessIsJudgedToday pins the choice for a gap of finding Q7:
// exclude_stale looks at the day of Now, as SPEC.md:4181 says ("today"),
// also when as_of names another day. as_of asks which units were valid then;
// staleness asks whether the text was checked recently enough to trust now.
func TestStalenessIsJudgedToday(t *testing.T) {
	m := parse(t, `
freshness_policy: {max_age_days: 30}
units:
  - {id: old, path: a.md, intent: "x", validated: "2026-01-01"}
  - {id: fresh, path: b.md, intent: "x", validated: "2026-06-20"}
  - {id: unreadable, path: c.md, intent: "x", validated: "last week"}
  - {id: never, path: d.md, intent: "x"}
`)
	// On 2026-01-15 "old" was 14 days old; today it is 181.
	resp := mustRun(t, m, Request{ExcludeStale: true, AsOf: "2026-01-15"})
	wantIDs(t, resp, "fresh", "never")
	wantExcluded(t, resp, "old", ExcludedStale)
	wantExcluded(t, resp, "unreadable", ExcludedStale)
}

// TestTriggerLimits pins the recovery of SPEC §4.9 at query time: a trigger
// is cut to its first 60 code points and triggers after the twentieth are
// ignored (finding P8).
func TestTriggerLimits(t *testing.T) {
	long := strings.Repeat("é", 60) + "needle"
	var triggers []string
	for i := 0; i < 20; i++ {
		triggers = append(triggers, fmt.Sprintf("t%02d", i))
	}
	triggers = append(triggers, "twentyfirst")
	m := parse(t, fmt.Sprintf(`
units:
  - {id: alpha, path: a.md, intent: "x", triggers: [%q]}
  - {id: bravo, path: b.md, intent: "x", triggers: [%s]}
`, long, strings.Join(triggers, ", ")))
	wantIDs(t, mustRun(t, m, Request{Terms: []string{"needle"}}))
	wantIDs(t, mustRun(t, m, Request{Terms: []string{strings.Repeat("é", 60)}}), "alpha")
	wantIDs(t, mustRun(t, m, Request{Terms: []string{"twentyfirst"}}))
	wantIDs(t, mustRun(t, m, Request{Terms: []string{"t19"}}), "bravo")
}

// TestMatchedAlias checks the matched_alias of a result: the first alias in
// list order that contains a term (SPEC §4.2a).
func TestMatchedAlias(t *testing.T) {
	m := parse(t, `
units:
  - id: reg-art-021
    path: articles/twenty-one.txt
    intent: "What measures must entities implement?"
    aliases: [nis2-article-21, art-21-old, art-21]
  - id: other
    path: docs/art-21.md
    intent: "x"
`)
	resp := mustRun(t, m, Request{Terms: []string{"old", "art-21"}})
	if len(resp.Results) != 2 {
		t.Fatalf("results: %v", ids(resp))
	}
	first := resp.Results[0]
	if first.UnitID != "reg-art-021" || first.MatchedAlias != "art-21-old" {
		t.Errorf("got %s with matched_alias %q, want reg-art-021 with art-21-old", first.UnitID, first.MatchedAlias)
	}
	if got := strings.Join(first.MatchReason, ","); got != "alias" {
		t.Errorf("reasons %s", got)
	}
	if resp.Results[1].MatchedAlias != "" {
		t.Errorf("matched_alias on a unit without aliases: %q", resp.Results[1].MatchedAlias)
	}
}

// TestMatchedAliasIsTheFirstInTheList: the alias a result names is the first
// of the unit's list that contains any term, not the alias of the first term
// and not the last that matches.
func TestMatchedAliasIsTheFirstInTheList(t *testing.T) {
	m := parse(t, `
units:
  - {id: a, path: a.md, intent: "x", aliases: [none, one-rollout, two-release, three-rollout]}
`)
	for _, terms := range [][]string{{"release", "rollout"}, {"rollout", "release"}, {"rollout"}} {
		if got := mustRun(t, m, Request{Terms: terms}).Results[0].MatchedAlias; got != "one-rollout" {
			t.Errorf("terms %v: matched_alias %q, want one-rollout", terms, got)
		}
	}
}

// TestUnitWithoutAudienceFailsTheFilter: SPEC.md:4075 returns only units
// whose audience list includes the value. A unit that declares no audience,
// an empty one or one that cannot be read is not for every audience.
func TestUnitWithoutAudienceFailsTheFilter(t *testing.T) {
	m := parse(t, `
units:
  - {id: none, path: a.md, intent: "x"}
  - {id: empty, path: b.md, intent: "x", audience: []}
  - {id: text, path: c.md, intent: "x", audience: agent}
  - {id: lost, path: d.md, intent: "x", audience: [[agent], null]}
  - {id: agent, path: e.md, intent: "x", audience: [human, agent, null]}
`)
	resp := mustRun(t, m, Request{Audience: "agent"})
	wantIDs(t, resp, "agent")
	for _, id := range []string{"none", "empty", "text", "lost"} {
		wantExcluded(t, resp, id, ExcludedAudience)
	}
}

// TestTermsAreNotTrimmed: a term is taken as given, white space included.
func TestTermsAreNotTrimmed(t *testing.T) {
	m := parse(t, `
units:
  - {id: start, path: a.md, intent: "deploy the service"}
  - {id: middle, path: b.md, intent: "how to deploy"}
`)
	wantIDs(t, mustRun(t, m, Request{Terms: []string{" deploy"}}), "middle")
	wantIDs(t, mustRun(t, m, Request{Terms: []string{"deploy "}}), "start")
	wantIDs(t, mustRun(t, m, Request{Terms: []string{" "}}), "start", "middle")
}

// TestResultPathIsAsWritten: matching reads the normal form of a path, and a
// result gives the path of the file.
func TestResultPathIsAsWritten(t *testing.T) {
	const path = "Docs/Cafe\u0301-\u212A.md"
	m := parse(t, "units:\n  - {id: a, path: \""+path+"\", intent: \"x\"}\n")
	resp := mustRun(t, m, Request{Terms: []string{"docs/caf\u00E9-k"}})
	wantIDs(t, resp, "a")
	if got := resp.Results[0].Path; got != path {
		t.Errorf("path %+q, want %+q", got, path)
	}
}

// TestNotForRuleOfEachScorer pins the not_for rule of the two scorers. The
// baseline scorer matches an entry by substring, which is the text of the
// specification (SPEC.md:4372-4373). The guarded scorer matches whole words
// only: the guard against short terms of finding Q12.
func TestNotForRuleOfEachScorer(t *testing.T) {
	m := parse(t, `
units:
  - id: strict
    path: a.md
    intent: "How do services authenticate to the API with tokens?"
    triggers: [api tokens, authentication, i, in, log]
    not_for: ["End-user login and session management"]
    not_for_strict: true
`)
	cases := []struct {
		term              string
		baseline, guarded bool
	}{
		{"i", true, false},    // a letter of "login"
		{"in", true, false},   // inside "login"
		{"log", true, false},  // the start of "login"
		{"login", true, true}, // a word
		{"LOGIN", true, true}, // in another case
		{"user", true, true},  // a word of "End-user"
		{"end-user", true, true},
		{"session management", true, true},
		{"login and", true, true},
		{"and session manage", true, false}, // ends inside "management"
		{"logins", false, false},            // not in the entry at all
		{"sessions", false, false},
	}
	for _, tc := range cases {
		for scorer, fires := range map[string]bool{ScorerBaseline: tc.baseline, ScorerGuarded: tc.guarded} {
			resp := mustRun(t, m, Request{Terms: []string{"authentication", tc.term}, Scorer: scorer})
			fired := excluded(resp)["strict"] == ExcludedNotForStrict
			if fired != fires {
				t.Errorf("%s, term %q: fired %v, want %v", scorer, tc.term, fired, fires)
			}
		}
	}
	// A request that names no scorer gets the baseline, so the text of the
	// specification.
	resp := mustRun(t, m, Request{Terms: []string{"authentication", "i"}})
	wantExcluded(t, resp, "strict", ExcludedNotForStrict)
}

// TestNotForRuleIsUsedEverywhere checks that the rule of the scorer decides
// the strict exclusion, the soft demotion and the manifest-level warning
// alike.
func TestNotForRuleIsUsedEverywhere(t *testing.T) {
	m := parse(t, `
not_for: ["Billing and invoices"]
units:
  - {id: soft, path: a.md, intent: "x", triggers: [billing, bill], not_for: ["Billing disputes"]}
  - {id: strict, path: b.md, intent: "x", triggers: [billing, bill], not_for: ["Billing disputes"], not_for_strict: true}
`)
	// "bill" is inside the word "billing" of all three entries.
	resp := mustRun(t, m, Request{Terms: []string{"bill"}, Scorer: ScorerGuarded})
	wantIDs(t, resp, "soft", "strict")
	if resp.Results[0].Caution != "" || len(resp.Warnings) != 0 {
		t.Errorf("guarded: 'bill' fired an entry with the word 'billing': %+v %v", resp.Results[0], resp.Warnings)
	}
	resp = mustRun(t, m, Request{Terms: []string{"bill"}, Scorer: ScorerBaseline})
	wantIDs(t, resp, "soft")
	wantExcluded(t, resp, "strict", ExcludedNotForStrict)
	if got, want := resp.Results[0].Caution, "not_for match: 'Billing disputes'"; got != want {
		t.Errorf("baseline: caution %q, want %q", got, want)
	}
	if got := warningCodes(resp); !equal(got, []string{CodeManifestNotFor}) {
		t.Errorf("baseline: warnings %v", got)
	}
	// A whole word fires under both.
	for _, scorer := range []string{ScorerBaseline, ScorerGuarded} {
		resp = mustRun(t, m, Request{Terms: []string{"billing"}, Scorer: scorer})
		wantIDs(t, resp, "soft")
		wantExcluded(t, resp, "strict", ExcludedNotForStrict)
		if got, want := resp.Results[0].Caution, "not_for match: 'Billing disputes'"; got != want {
			t.Errorf("%s: caution %q, want %q", scorer, got, want)
		}
		if got := warningCodes(resp); !equal(got, []string{CodeManifestNotFor}) {
			t.Errorf("%s: warnings %v", scorer, got)
		}
		if resp.Results[0].Score != 2 {
			t.Errorf("%s: score %d, want max(1, 5/2) = 2", scorer, resp.Results[0].Score)
		}
	}
}

// TestSupersessionCycle pins the recovery for a superseded_by cycle, which a
// validator reports as an error: the entry that closes the cycle is ignored,
// so one unit of the cycle stays. Without the recovery every unit of the
// cycle has a selectable successor, and all of them are left out.
func TestSupersessionCycle(t *testing.T) {
	m := parse(t, `
units:
  - {id: a, path: a.md, intent: "x", temporal: {superseded_by: b}}
  - {id: b, path: b.md, intent: "x", temporal: {superseded_by: c}}
  - {id: c, path: c.md, intent: "x", temporal: {superseded_by: a}}
  - {id: self, path: d.md, intent: "x", temporal: {superseded_by: self}}
  - {id: tail, path: e.md, intent: "x", temporal: {superseded_by: a}}
`)
	resp := mustRun(t, m, Request{})
	// The walk starts at a: a to b, b to c, and c back to a closes the
	// cycle. c stays; a and b have a selectable successor, and so has
	// tail: its successor a is active, and that a is itself superseded does
	// not count.
	wantIDs(t, resp, "c", "self")
	wantExcluded(t, resp, "a", ExcludedSuperseded)
	wantExcluded(t, resp, "b", ExcludedSuperseded)
	wantExcluded(t, resp, "tail", ExcludedSuperseded)
	if got := warningCodes(resp); !equal(got, []string{CodeSupersededCycle}) {
		t.Fatalf("warnings %v", got)
	}
	if w := resp.Warnings[0]; !strings.Contains(w.Message, "2 units") || w.Unit != "c" {
		t.Errorf("warning %+v", w)
	}
}

// TestSupersession is one case per consequence of the rule of SPEC §4.22: a
// unit is left out when its superseded_by successor is selectable, and
// selectable means "active as of the evaluation date and
// audience/access-eligible" (SPEC.md:3563-3566). The successor's validity
// window and the audience filter count; its score and every other filter do
// not.
func TestSupersession(t *testing.T) {
	old := `  - {id: old, path: a.md, intent: "x", audience: [agent], triggers: [vpn], temporal: {superseded_by: new}}` + "\n"
	unit := func(extra string) string {
		return old + `  - {id: new, path: b.md, intent: "y", audience: [agent], triggers: [vpn]` + extra + "}\n"
	}
	cases := []struct {
		name, units string
		req         Request
		want        []string          // the results
		codes       map[string]string // the code of each unit that is left out
	}{
		{"the successor matches", unit(""), Request{Terms: []string{"vpn"}},
			[]string{"new"}, map[string]string{"old": ExcludedSuperseded}},
		{"the successor does not match a term: the query returns nothing",
			old + `  - {id: new, path: b.md, intent: "y", triggers: [wireguard]}` + "\n", Request{Terms: []string{"vpn"}},
			nil, map[string]string{"old": ExcludedSuperseded, "new": ExcludedNoMatch}},
		{"the superseded unit does not match: it keeps the code of the earlier step",
			unit(""), Request{Terms: []string{"b.md"}},
			[]string{"new"}, map[string]string{"old": ExcludedNoMatch}},

		{"the successor is not yet valid", unit(`, temporal: {valid_from: "2026-08-01"}`), Request{},
			[]string{"old"}, map[string]string{"new": ExcludedOutsideValidity}},
		{"the successor is no longer valid", unit(`, temporal: {valid_until: "2026-06-30"}`), Request{},
			[]string{"old"}, map[string]string{"new": ExcludedOutsideValidity}},
		{"the successor starts today", unit(`, temporal: {valid_from: "2026-07-01"}`), Request{},
			[]string{"new"}, map[string]string{"old": ExcludedSuperseded}},
		{"the successor has a bound that cannot be read", unit(`, temporal: {valid_from: soon}`), Request{},
			[]string{"old"}, map[string]string{"new": ExcludedOutsideValidity}},
		{"the successor is valid at as_of", unit(`, temporal: {valid_from: "2026-08-01"}`), Request{AsOf: "2026-09-01"},
			[]string{"new"}, map[string]string{"old": ExcludedSuperseded}},
		{"the successor is not valid at as_of", unit(`, temporal: {valid_from: "2026-06-01"}`), Request{AsOf: "2026-05-01"},
			[]string{"old"}, map[string]string{"new": ExcludedOutsideValidity}},

		{"the successor is for another audience",
			old + `  - {id: new, path: b.md, intent: "y", audience: [human]}` + "\n", Request{Audience: "agent"},
			[]string{"old"}, map[string]string{"new": ExcludedAudience}},
		{"no audience is asked for, so every audience is eligible",
			old + `  - {id: new, path: b.md, intent: "y", audience: [human]}` + "\n", Request{},
			[]string{"new"}, map[string]string{"old": ExcludedSuperseded}},

		// The filters that "selectable" does not name: the successor is
		// left out by its own filter and still supersedes.
		{"the successor has another scope", unit(`, scope: module`), Request{Scope: "global"},
			nil, map[string]string{"old": ExcludedSuperseded, "new": ExcludedScope}},
		{"the successor is of another kind", unit(`, kind: skill`), Request{Kind: "knowledge"},
			nil, map[string]string{"old": ExcludedSuperseded, "new": ExcludedKind}},
		{"the successor is deprecated", unit(`, deprecated: true`), Request{},
			nil, map[string]string{"old": ExcludedSuperseded, "new": ExcludedDeprecated}},
		{"the successor is above the ceiling",
			`  - {id: old, path: a.md, intent: "x", sensitivity: public, temporal: {superseded_by: new}}` + "\n" +
				`  - {id: new, path: b.md, intent: "y", sensitivity: restricted}` + "\n",
			Request{SensitivityMax: "internal"},
			nil, map[string]string{"old": ExcludedSuperseded, "new": ExcludedSensitivity}},
		{"the successor needs a capability the agent lacks", unit(`, requires_capabilities: ["tool:kubectl"]`),
			Request{HasCapabilities: []string{}},
			nil, map[string]string{"old": ExcludedSuperseded, "new": ExcludedCapabilities}},
		{"the successor is stale",
			unit(`, validated: "2026-01-01", freshness_policy: {max_age_days: 30}`), Request{ExcludeStale: true},
			nil, map[string]string{"old": ExcludedSuperseded, "new": ExcludedStale}},
		{"the successor is strictly not for the question",
			unit(`, not_for: ["vpn for guests"], not_for_strict: true`), Request{Terms: []string{"vpn"}},
			nil, map[string]string{"old": ExcludedSuperseded, "new": ExcludedNotForStrict}},

		{"a chain: only the last unit is returned",
			old + `  - {id: new, path: b.md, intent: "y", temporal: {superseded_by: newest}}` + "\n" +
				`  - {id: newest, path: c.md, intent: "z"}` + "\n", Request{},
			[]string{"newest"}, map[string]string{"old": ExcludedSuperseded, "new": ExcludedSuperseded}},
		{"a chain whose last unit is not yet valid: the middle unit is returned",
			old + `  - {id: new, path: b.md, intent: "y", temporal: {superseded_by: newest}}` + "\n" +
				`  - {id: newest, path: c.md, intent: "z", temporal: {valid_from: "2027-01-01"}}` + "\n", Request{},
			[]string{"new"}, map[string]string{"old": ExcludedSuperseded, "newest": ExcludedOutsideValidity}},
		{"a chain whose middle unit is not valid: both ends are returned",
			old + `  - {id: new, path: b.md, intent: "y", temporal: {valid_until: "2026-01-01", superseded_by: newest}}` + "\n" +
				`  - {id: newest, path: c.md, intent: "z"}` + "\n", Request{},
			[]string{"old", "newest"}, map[string]string{"new": ExcludedOutsideValidity}},

		{"the successor does not exist",
			`  - {id: old, path: a.md, intent: "x", temporal: {superseded_by: gone}}` + "\n", Request{},
			[]string{"old"}, nil},
		{"include_all_temporal returns both", unit(""), Request{IncludeAllTemporal: true},
			[]string{"old", "new"}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.req.Limit = new(0)
			resp := mustRun(t, parse(t, "units:\n"+tc.units), tc.req)
			wantIDs(t, resp, tc.want...)
			for id, code := range tc.codes {
				wantExcluded(t, resp, id, code)
			}
			if len(resp.Excluded) != len(tc.codes) {
				t.Errorf("excluded %v, want %v", excluded(resp), tc.codes)
			}
		})
	}
}

// TestSupersededByRootDefault checks that superseded_by is inherited from
// the root block field by field, like the other temporal fields, and that
// the successor does not supersede itself.
func TestSupersededByRootDefault(t *testing.T) {
	m := parse(t, `
temporal: {superseded_by: new}
units:
  - {id: old, path: a.md, intent: "x"}
  - {id: new, path: b.md, intent: "x"}
`)
	resp := mustRun(t, m, Request{})
	wantIDs(t, resp, "new")
	wantExcluded(t, resp, "old", ExcludedSuperseded)
}

// TestUnitsWithoutIdentity pins the two recoveries of the index: a unit with
// no id and a unit that repeats an id are not units of the manifest for a
// query. Each kind gives one warning with a count.
func TestUnitsWithoutIdentity(t *testing.T) {
	m := parse(t, `
units:
  - {id: alpha, path: a.md, intent: "first", triggers: [deploy]}
  - {path: b.md, intent: "no id", triggers: [deploy]}
  - {id: "", path: c.md, intent: "empty id", triggers: [deploy]}
  - {id: alpha, path: d.md, intent: "second", triggers: [deploy]}
  - {id: alpha, path: e.md, intent: "third", triggers: [deploy]}
  - {id: bravo, path: f.md, intent: "x", triggers: [deploy], depends_on: [alpha]}
`)
	ix := NewIndex(m)
	if ix.Len() != 2 {
		t.Fatalf("Len() = %d, want 2", ix.Len())
	}
	resp := ix.Run(Request{Now: testNow, Terms: []string{"deploy"}})
	wantIDs(t, resp, "alpha", "bravo")
	if resp.Results[0].Path != "a.md" {
		t.Errorf("the first alpha does not win: path %s", resp.Results[0].Path)
	}
	if len(resp.Excluded) != 0 {
		t.Errorf("excluded: %v", resp.Excluded)
	}
	if got := warningCodes(resp); !equal(got, []string{CodeUnitIDMissing, CodeDuplicateUnitID}) {
		t.Fatalf("warnings %v", got)
	}
	if w := resp.Warnings[0]; w.Path != "units[1]" || !strings.Contains(w.Message, "2 units") {
		t.Errorf("warning %+v", w)
	}
	if w := resp.Warnings[1]; w.Path != "units[3]" || w.Unit != "alpha" || !strings.Contains(w.Message, "2 units") {
		t.Errorf("warning %+v", w)
	}
}

// TestIncludeAllTemporalBlock checks that every result carries its effective
// temporal block under include_all_temporal (SPEC.md:4458), and never
// otherwise.
func TestIncludeAllTemporalBlock(t *testing.T) {
	m := parse(t, `
temporal: {recorded_at: "2026-03-28"}
units:
  - {id: old, path: a.md, intent: "x", temporal: {valid_until: "2026-03-01", superseded_by: new}}
  - {id: new, path: b.md, intent: "x", temporal: {valid_from: "2026-03-01", recorded_at: "2026-02-01"}}
`)
	resp := mustRun(t, m, Request{IncludeAllTemporal: true})
	wantIDs(t, resp, "old", "new")
	old, new_ := resp.Results[0].Temporal, resp.Results[1].Temporal
	if old == nil || *old != (Temporal{ValidUntil: "2026-03-01", RecordedAt: "2026-03-28", SupersededBy: "new"}) {
		t.Errorf("old: %+v", old)
	}
	if new_ == nil || *new_ != (Temporal{ValidFrom: "2026-03-01", RecordedAt: "2026-02-01"}) {
		t.Errorf("new: %+v", new_)
	}
	resp = mustRun(t, m, Request{})
	wantIDs(t, resp, "new")
	if resp.Results[0].Temporal != nil {
		t.Error("a temporal block without include_all_temporal")
	}
}

// TestFederationScopeDeclared checks SPEC §15.8 for an implementation
// without federation: declared is answered as local, with no error, and the
// response says so.
func TestFederationScopeDeclared(t *testing.T) {
	m := parse(t, `
units:
  - {id: alpha, path: a.md, intent: "x"}
`)
	resp := mustRun(t, m, Request{FederationScope: FederationDeclared})
	wantIDs(t, resp, "alpha")
	if got := warningCodes(resp); !equal(got, []string{CodeFederationScopeLocal}) {
		t.Errorf("warnings %v", got)
	}
	if resp.Results[0].SourceManifest != nil {
		t.Error("source_manifest on a local unit")
	}
	if got := warningCodes(mustRun(t, m, Request{FederationScope: FederationLocal})); len(got) != 0 {
		t.Errorf("warnings for local: %v", got)
	}
}

// TestResultFields checks the fields of a result that come straight from the
// unit: path, token_estimate and summary_unit, absent when not declared.
func TestResultFields(t *testing.T) {
	m := parse(t, `
units:
  - id: alpha
    path: docs/alpha.md
    intent: "x"
    hints: {token_estimate: 4200, summary_unit: alpha-tldr}
  - {id: alpha-tldr, path: docs/alpha-tldr.md, intent: "x", hints: {size_bytes: 400}}
`)
	resp := mustRun(t, m, Request{})
	a, s := resp.Results[0], resp.Results[1]
	if a.Path != "docs/alpha.md" || a.TokenEstimate == nil || *a.TokenEstimate != 4200 ||
		a.SummaryUnit == nil || *a.SummaryUnit != "alpha-tldr" {
		t.Errorf("alpha: %+v", a)
	}
	// size_bytes is a cost under a budget, not a token estimate.
	if s.TokenEstimate != nil || s.SummaryUnit != nil {
		t.Errorf("alpha-tldr: %+v", s)
	}
}

// TestLimit checks the three states of the limit.
func TestLimit(t *testing.T) {
	var b strings.Builder
	b.WriteString("units:\n")
	for i := 0; i < 8; i++ {
		fmt.Fprintf(&b, "  - {id: u%d, path: u%d.md, intent: \"x\", hints: {token_estimate: 10}}\n", i, i)
	}
	m := parse(t, b.String())
	if n := len(mustRun(t, m, Request{}).Results); n != DefaultLimit {
		t.Errorf("default: %d results", n)
	}
	if n := len(mustRun(t, m, Request{Limit: new(0)}).Results); n != 8 {
		t.Errorf("limit 0: %d results", n)
	}
	if n := len(mustRun(t, m, Request{Limit: new(3)}).Results); n != 3 {
		t.Errorf("limit 3: %d results", n)
	}
	if n := len(mustRun(t, m, Request{Limit: new(100)}).Results); n != 8 {
		t.Errorf("limit 100: %d results", n)
	}
	// A budget lifts the default and keeps an explicit limit.
	if n := len(mustRun(t, m, Request{MaxTokenBudget: new(int64(1000))}).Results); n != 8 {
		t.Errorf("budget, no limit: %d results", n)
	}
	if n := len(mustRun(t, m, Request{MaxTokenBudget: new(int64(1000)), Limit: new(2)}).Results); n != 2 {
		t.Errorf("budget and limit 2: %d results", n)
	}
}

// TestNowIsTheOnlyClock checks that the result follows Request.Now and
// nothing else: the same request a year apart sees another validity window.
func TestNowIsTheOnlyClock(t *testing.T) {
	m := parse(t, `
units:
  - {id: y2026, path: a.md, intent: "x", temporal: {valid_from: "2026-01-01", valid_until: "2026-12-31"}}
  - {id: y2027, path: b.md, intent: "x", temporal: {valid_from: "2027-01-01", valid_until: "2027-12-31"}}
`)
	wantIDs(t, mustRun(t, m, Request{Now: testNow}), "y2026")
	wantIDs(t, mustRun(t, m, Request{Now: testNow.AddDate(1, 0, 0)}), "y2027")
	// The day is the UTC day, whatever zone Now is written in: 23:30 on
	// 31 December in New York is 1 January in UTC.
	newYork := time.FixedZone("EST", -5*3600)
	wantIDs(t, mustRun(t, m, Request{Now: time.Date(2026, 12, 31, 23, 30, 0, 0, newYork)}), "y2027")
}

// TestSensitivityUnderACeiling checks which sensitivity a ceiling is compared
// with: the visibility default before the flat field, the unit before the
// root, and unknown whenever a written value is not a level.
func TestSensitivityUnderACeiling(t *testing.T) {
	cases := []struct {
		name, root, unit string
		// want is the lowest ceiling that returns the unit; "" when no
		// ceiling does, because the sensitivity is unknown.
		want string
	}{
		{"nothing declared", ``, ``, ""},
		{"unit sensitivity", ``, `sensitivity: internal`, "internal"},
		{"root compliance", `compliance: {sensitivity: confidential}`, ``, "confidential"},
		{"unit before root compliance", `compliance: {sensitivity: restricted}`, `sensitivity: public`, "public"},
		{"unit compliance block", ``, `compliance: {sensitivity: internal}`, "internal"},
		{"unit sensitivity and compliance differ", ``, `sensitivity: public, compliance: {sensitivity: confidential}`, "confidential"},
		{"unit compliance without sensitivity", `compliance: {sensitivity: internal}`, `compliance: {regulations: [GDPR]}`, "internal"},
		{"unit compliance of a wrong type", `compliance: {sensitivity: public}`, `compliance: [public]`, ""},
		{"unit compliance sensitivity of a wrong type", `compliance: {sensitivity: public}`, `compliance: {sensitivity: [public]}`, ""},
		{"unit sensitivity outside the vocabulary", `compliance: {sensitivity: public}`, `sensitivity: secret`, ""},
		{"root sensitivity outside the vocabulary", `compliance: {sensitivity: open}`, ``, ""},

		{"own visibility default raises", ``, `sensitivity: public, visibility: {default: confidential}`, "confidential"},
		{"own visibility default lowers", ``, `sensitivity: restricted, visibility: {default: internal}`, "internal"},
		{"own visibility without default", ``, `sensitivity: internal, visibility: {conditions: []}`, "internal"},
		{"own visibility default alone", ``, `visibility: {default: internal}`, "internal"},
		{"own visibility of a wrong type", ``, `sensitivity: public, visibility: confidential`, ""},
		{"own visibility default of a wrong type", ``, `sensitivity: public, visibility: {default: [public]}`, ""},
		{"own visibility default outside the vocabulary", ``, `sensitivity: public, visibility: {default: hidden}`, ""},
		{"a condition is not read",
			``, `visibility: {default: internal, conditions: [{when: {environment: dev}, then: {sensitivity: public}}]}`, "internal"},

		{"root visibility default", `visibility: {default: confidential}`, ``, "confidential"},
		{"root visibility before root compliance",
			"visibility: {default: internal}\ncompliance: {sensitivity: restricted}", ``, "internal"},
		{"root visibility and a higher unit sensitivity", `visibility: {default: public}`, `sensitivity: restricted`, "restricted"},
		{"root visibility and a lower unit sensitivity", `visibility: {default: restricted}`, `sensitivity: public`, "restricted"},
		{"own visibility replaces the root block",
			`visibility: {default: restricted}`, `sensitivity: internal, visibility: {conditions: []}`, "internal"},
		{"own visibility default before the root block",
			`visibility: {default: restricted}`, `visibility: {default: public}`, "public"},
		{"root visibility of a wrong type", `visibility: public`, `sensitivity: public`, ""},
	}
	levels := []string{"public", "internal", "confidential", "restricted"}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			unit := "  - {id: a, path: a.md, intent: x"
			if tc.unit != "" {
				unit += ", " + tc.unit
			}
			m := parse(t, tc.root+"\nunits:\n"+unit+"}\n")
			lowest := ""
			for i := len(levels) - 1; i >= 0; i-- {
				resp := mustRun(t, m, Request{SensitivityMax: levels[i]})
				switch code := excluded(resp)["a"]; {
				case len(resp.Results) == 1:
					if lowest != "" && i+1 < len(levels) && lowest != levels[i+1] {
						t.Fatalf("returned under %s but not under a higher ceiling", levels[i])
					}
					lowest = levels[i]
				case tc.want == "" && code != ExcludedSensitivityUnknown:
					t.Errorf("under %s: code %q, want %q", levels[i], code, ExcludedSensitivityUnknown)
				case tc.want != "" && code != ExcludedSensitivity:
					t.Errorf("under %s: code %q, want %q", levels[i], code, ExcludedSensitivity)
				}
			}
			if lowest != tc.want {
				t.Errorf("the lowest ceiling that returns the unit is %q, want %q", lowest, tc.want)
			}
			// Without a ceiling the sensitivity is not looked at.
			if resp := mustRun(t, m, Request{}); len(resp.Results) != 1 {
				t.Errorf("without a ceiling the unit is left out: %v", excluded(resp))
			}
		})
	}
}
