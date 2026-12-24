package query_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/unicode/norm"

	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
)

// One test for each defect the review of the package found, written while the
// package had it: what "the package" does in the comments is what it did at
// commit d8b96e9. All are fixed, and each test failed before its fix. The
// findings are in docs/findings-inbox/query-review.md under the same numbers.
// SPEC.md:n is a line at tag v0.34.0.

var reviewNow = time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)

// reviewManifest parses the units, each written as the inside of a flow
// mapping after the required fields.
func reviewManifest(t *testing.T, units ...string) *manifest.Manifest {
	t.Helper()
	var b strings.Builder
	b.WriteString("kcp_version: \"0.34\"\nproject: review\nunits:\n")
	for i, unit := range units {
		id := string(rune('a' + i))
		fmt.Fprintf(&b, "  - {id: %s, path: docs/%s.md, intent: \"What is it?\", scope: global, audience: [agent], %s}\n", id, id, unit)
	}
	m, diags := manifest.Parse([]byte(b.String()), document.Limits{})
	if m == nil {
		t.Fatalf("the manifest does not parse: %v", diags)
	}
	return m
}

// reviewIDs gives the ids of the results, or the error code.
func reviewIDs(r query.Response) string {
	if r.Error != nil {
		return "error " + r.Error.Code
	}
	ids := make([]string, len(r.Results))
	for i, result := range r.Results {
		ids[i] = result.UnitID
	}
	return strings.Join(ids, ",")
}

// R1, critical. A requires_capabilities list with an entry that cannot be
// read is taken to require only the entries that can.
//
// SPEC.md:4161-4162: a unit whose requires_capabilities "contains values not
// present in the has_capabilities list" is excluded. In the first unit the
// author left a space after "permission:", and YAML reads the entry as a
// mapping. The agent has kubectl and nothing else.
//
// The package returns all three units. Rule R3 and the package comment say
// that a unit whose requirement cannot be read fails every capability
// filter, which is what happens when the whole field has a wrong type.
// manifest.Opt.Dropped tells that an entry was lost; the query does not ask.
func TestReviewCapabilityEntryThatCannotBeRead(t *testing.T) {
	m := reviewManifest(t,
		`requires_capabilities: ["tool:kubectl", permission: deploy-prod]`,
		`requires_capabilities: [[permission, deploy-prod]]`,
		`requires_capabilities: ["tool:kubectl", null]`,
	)
	got := query.Run(m, query.Request{Now: reviewNow, HasCapabilities: []string{"tool:kubectl"}})
	if ids := reviewIDs(got); ids != "" {
		t.Errorf("returned %s; want no unit, each excluded with the code capabilities", ids)
	}
}

// R2, critical. A filter that is written as the empty string in a JSON
// request is read as a filter that was not written.
//
// The unit is restricted, for agents, and of scope global.
// SPEC.md:4077: units above the ceiling are excluded, and "" is no level, so
// the ceiling is unknown and must be refused like "secret" is
// (sensitivity_max_unknown, finding Q10: "ignoring the value answers another
// question than the one asked"). SPEC.md:4075-4076: "If set, only return
// units whose audience list includes this value", and no unit includes "".
// SPEC.md:4780: an as_of that is not a date is rejected; the register reads
// an empty bound of a manifest as "neither absent nor null nor a date" (Q7).
//
// The package returns the unit in every case; as_of "" is answered for today.
func TestReviewEmptyFilterInRequestJSON(t *testing.T) {
	m := reviewManifest(t, `sensitivity: restricted`)
	for _, field := range []string{"sensitivity_max", "audience", "scope", "as_of"} {
		t.Run(field, func(t *testing.T) {
			req, err := query.ParseRequest([]byte(`{"now":"2026-07-01T12:00:00Z","` + field + `":""}`))
			if err != nil {
				return // refused when it is read: also right
			}
			if got := query.Run(m, req); got.Error == nil && len(got.Results) > 0 {
				t.Errorf("%s \"\" returned %s; want an error, or no unit", field, reviewIDs(got))
			}
		})
	}
}

// R3, major. A not_for that cannot be read, whole or in part, is ignored
// without a word, also on a unit with not_for_strict: true.
//
// SPEC.md:3443-3444: the bridge MUST exclude a strict unit when any not_for
// entry matches. SPEC.md:3460-3461: it "MUST NOT silently ignore not_for when
// scoring". The first unit writes one phrase where a list belongs. In the
// second a phrase with ": " in it is a mapping to YAML. Both phrases have the
// term in them.
//
// The package returns both units with their full score, no caution and no
// warning. The text does not say which recovery is right, so the test accepts
// each that is not silent: the unit left out, a caution, or a warning.
func TestReviewNotForThatCannotBeRead(t *testing.T) {
	for name, field := range map[string]string{
		"not a list":   `not_for: "Frontend login flows"`,
		"a lost entry": `not_for: ["Database access", Frontend: login flows]`,
	} {
		t.Run(name, func(t *testing.T) {
			m := reviewManifest(t, `triggers: [login], not_for_strict: true, `+field)
			got := query.Run(m, query.Request{Now: reviewNow, Terms: []string{"login"}})
			if len(got.Results) == 1 && got.Results[0].Caution == "" && len(got.Warnings) == 0 {
				t.Errorf("returned %s with score %d, no caution and no warning", reviewIDs(got), got.Results[0].Score)
			}
		})
	}
}

// R4, major. Under a budget a unit without token_estimate can be left out.
//
// SPEC.md:4145 makes the algorithm of §15.5 a MUST, and :4154-4155 is part of
// it: "Units without hints.token_estimate are treated as having an estimate
// of 0 — they are always included". The unit declares size_bytes and no
// token_estimate; the request sets nothing that SPEC §15.2 does not have,
// apart from now.
//
// The package takes size_bytes / 4 as the cost and excludes the unit with
// over_budget. That is a decision of the register (Q4) and safer than the
// text, but it is not the text, the request has no way to ask for the text,
// and the case budget-size-bytes-rounded-up pins it without _open. The doc
// comment of Request says such a request "is answered as the specification
// says".
func TestReviewUnitWithoutTokenEstimateUnderABudget(t *testing.T) {
	m := reviewManifest(t, `hints: {size_bytes: 1001}`)
	got := query.Run(m, query.Request{Now: reviewNow, MaxTokenBudget: new(int64(250))})
	if ids := reviewIDs(got); ids != "a" {
		t.Errorf("returned %q, excluded %v; want the unit, at cost 0", ids, got.Excluded)
	}
}

// R5, minor. A now that is no evaluation date is accepted, and every unit is
// then "outside its validity window".
//
// SPEC.md:4424: units without a temporal block are not excluded. The time is
// 9999-12-31 in its own zone and in the year 10000 in UTC. temporal.Day
// refuses it with the code temporal_clock_invalid, which the query drops.
//
// The package answers with no results and excludes the unit, which has no
// temporal block, as outside_validity. Wanted: the request refused, as a
// missing now is, or the unit returned.
func TestReviewNowOutsideTheYears(t *testing.T) {
	m := reviewManifest(t, `sensitivity: public`)
	req, err := query.ParseRequest([]byte(`{"now":"9999-12-31T23:59:59-10:00"}`))
	if err != nil {
		return
	}
	if got := query.Run(m, req); got.Error == nil && len(got.Results) == 0 {
		t.Errorf("no error and no result; excluded %v", got.Excluded)
	}
}

// R6, minor. Under include_all_temporal a bound that cannot be read is not
// shown, and neither is that there is one.
//
// SPEC.md:4457-4459: "The temporal block is included in every result, allowing
// audit tooling to inspect validity windows." Both units are never active in
// an ordinary query, because their valid_until cannot be read (rule R3).
//
// The package returns them with no temporal block and no warning, which reads
// as "always valid" (SPEC.md:4424).
func TestReviewUnreadableWindowInAnAudit(t *testing.T) {
	m := reviewManifest(t, `temporal: {valid_until: ["2025-12-31"]}`, `temporal: "2025-12-31"`)
	got := query.Run(m, query.Request{Now: reviewNow, IncludeAllTemporal: true})
	for _, r := range got.Results {
		if r.Temporal == nil && len(got.Warnings) == 0 {
			t.Errorf("unit %s: no temporal block and no warning, for a unit that is never active", r.UnitID)
		}
	}
}

// R7, minor. The normal form is not Form C for a text with more than 30
// combining marks in a row, and the difference changes a match.
//
// SPEC.md:4131-4133: the field matches when the term is a substring of it.
// The field is "x", five marks and thirty-five marks of another kind; the
// term is the thirty-five. Both are in Form C and lower case as written, so
// by finding Q2 (NFC, fold, NFC) nothing changes and the field contains the
// term. norm.NFC of golang.org/x/text writes stream-safe text instead: it
// puts U+034F after 30 marks, counted from another place in the field than in
// the term.
//
// The package finds no match, for a trigger as for a strict not_for entry.
// docs/findings-inbox/query.md (Q2, "Note on the library") says that matching
// is unaffected.
func TestReviewNormalFormOfLongMarkSequences(t *testing.T) {
	term := strings.Repeat("\u0317", 35)
	field := "x" + strings.Repeat("\u0316", 5) + term
	if !strings.Contains(field, term) || !norm.NFC.IsNormalString("x\u0316\u0317") {
		t.Fatal("the premise does not hold")
	}
	if !strings.Contains(query.Normalize(field), query.Normalize(term)) {
		t.Errorf("the normal form of the field, %+q, does not contain the normal form of the term, %+q",
			query.Normalize(field), query.Normalize(term))
	}
}

// R8, minor. U+FB05 does not fold to U+FB06.
//
// Normalize and foldRune are documented as the simple case folding of
// CaseFolding.txt (status C and S), and finding Q2 proposes that form for the
// specification. The file has "FB05; S; FB06". The package leaves U+FB05 and
// folds U+FB06 to it. No answer of a query changes, because the two still
// have one form; an implementation that compares its normal form with this
// one, as the vectors of normal-form.json do, gets another text.
func TestReviewFoldingOfLongST(t *testing.T) {
	for _, text := range []string{"\uFB05", "\uFB06"} {
		if got := query.Normalize(text); got != "\uFB06" {
			t.Errorf("Normalize(%+q) = %+q, want %+q", text, got, "\uFB06")
		}
	}
}

// R9, minor. A null among the terms of a JSON request is read as the empty
// term and dropped, so the request becomes one without terms, which matches
// every unit (SPEC.md:4054).
//
// ParseRequest documents that a value of the wrong type is refused with
// request_invalid and that a field written as null is absent; an entry of a
// list is not a field, and SPEC.md:4074 gives terms the type list[string].
//
// The package returns the unit, with score 0.
func TestReviewNullTermInRequestJSON(t *testing.T) {
	m := reviewManifest(t, `sensitivity: public`)
	req, err := query.ParseRequest([]byte(`{"now":"2026-07-01T12:00:00Z","terms":[null]}`))
	if err != nil {
		return
	}
	if got := query.Run(m, req); got.Error == nil {
		t.Errorf("terms [null] is accepted and returns %q; want request_invalid", reviewIDs(got))
	}
}
