package conformance_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
)

// The totals for the proposed query fixtures in conformance/proposed/query.
// The open cases are marked "_open": true because the findings and the
// design do not settle them: the spec is silent or reads two ways, or
// the case is about something this implementation adds (the scorer
// "guarded" or "hybrid", load_order, the request errors).
//
// A case that is not open must pass. An open case is run and reported, and
// does not fail the test: it either agrees with the choice its _note records
// or differs from it, and both numbers are asserted so that a change is
// seen. A change in these numbers means the fixtures or the engine changed.
// Find out which; never adjust the numbers to make the test pass.
const (
	wantQueryPassed        = 106
	wantQueryOpenAgreeing  = 78
	wantQueryOpenDiffering = 0
	wantQueryFailed        = 0
)

const queryCasesDir = "proposed/query"

// queryExpected is an expected.json of a query case. Keys that start with
// "_" are for readers; only _open is read, to tell an open case from a fixed
// one.
type queryExpected struct {
	Scoring *string `json:"scoring"`
	Results []struct {
		UnitID         string   `json:"unit_id"`
		Score          int      `json:"score"`
		MatchReason    []string `json:"match_reason"`
		Caution        *string  `json:"caution"`
		SubstitutedFor *string  `json:"substituted_for"`

		// The optional keys of a result. Each is nil when the case does not
		// have it, and the text null when the case says there is no value.
		Path          json.RawMessage `json:"path"`
		TokenEstimate json.RawMessage `json:"token_estimate"`
		SummaryUnit   json.RawMessage `json:"summary_unit"`
		MatchedAlias  json.RawMessage `json:"matched_alias"`
		Temporal      json.RawMessage `json:"temporal"`
	} `json:"results"`
	Excluded []struct {
		UnitID string `json:"unit_id"`
		Code   string `json:"code"`
	} `json:"excluded"`
	BudgetExact *bool     `json:"budget_exact"`
	BudgetUsed  *int64    `json:"budget_used"`
	LoadOrder   *[]string `json:"load_order"`
	Warnings    *[]string `json:"warnings"`
	Error       *string   `json:"error"`
	Open        bool      `json:"_open"`
}

// TestConformanceProposedQuery runs every case under
// conformance/proposed/query through the query engine and compares as the
// README of the fixtures says a runner must:
//
//  1. With "error" expected, the request fails with that code and nothing
//     else is compared.
//  2. The results are the same units in the same order, each with the same
//     score and the same set of match reasons. caution and substituted_for
//     are equal when expected and absent when not.
//  3. The excluded list is the same set of unit and code pairs, and every
//     unit of the manifest is in the results or in the excluded list, once.
//  4. budget_exact is equal when expected, and absent when not.
//  5. budget_used, load_order, warnings and scoring are optional: each is
//     compared only when the case has the key. budget_used is the summed cost
//     of the results, load_order the ids of the results in load order,
//     warnings the codes of the warnings, compared as a multiset, and scoring
//     the name of the scorer.
//  6. path, token_estimate, summary_unit, matched_alias and temporal of a
//     result are optional in the same way. null in the case is null or
//     absent in the response.
//
// A request that cannot be read is compared by its error code as well: the
// case expects request_invalid.
//
// Every case is run twice, and the two responses must be the same bytes of
// JSON.
func TestConformanceProposedQuery(t *testing.T) {
	entries, err := os.ReadDir(queryCasesDir)
	if err != nil {
		t.Fatal(err)
	}
	var passed, openAgreeing, openDiffering, failed int
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		open, problems := runQueryCase(t, filepath.Join(queryCasesDir, name))
		switch {
		case len(problems) == 0 && open:
			openAgreeing++
		case len(problems) == 0:
			passed++
		case open:
			openDiffering++
			t.Logf("OPEN, differs  %s\n    %s", name, strings.Join(problems, "\n    "))
		default:
			failed++
			t.Errorf("FAIL  %s\n    %s", name, strings.Join(problems, "\n    "))
		}
	}
	t.Logf("proposed query fixtures: %d passed, %d open and agreeing, %d open and differing, %d failed",
		passed, openAgreeing, openDiffering, failed)
	if passed != wantQueryPassed || openAgreeing != wantQueryOpenAgreeing ||
		openDiffering != wantQueryOpenDiffering || failed != wantQueryFailed {
		t.Errorf("totals: %d passed, %d open and agreeing, %d open and differing, %d failed; want %d, %d, %d, %d",
			passed, openAgreeing, openDiffering, failed,
			wantQueryPassed, wantQueryOpenAgreeing, wantQueryOpenDiffering, wantQueryFailed)
	}
}

// runQueryCase runs one case directory and returns whether the case is open
// and every difference between the response and the expected file.
func runQueryCase(t *testing.T, dir string) (open bool, problems []string) {
	t.Helper()
	read := func(name string) []byte {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("%s: %v", dir, err)
		}
		return data
	}
	var want queryExpected
	if err := json.Unmarshal(read("expected.json"), &want); err != nil {
		t.Fatalf("%s: expected.json: %v", dir, err)
	}
	open = want.Open
	fail := func(format string, args ...any) {
		problems = append(problems, fmt.Sprintf(format, args...))
	}

	m, diags := manifest.Parse(read("knowledge.yaml"), document.Limits{})
	if m == nil || diag.HasErrors(diags) {
		fail("the manifest does not parse: %v", diags)
		return open, problems
	}
	req, reqErr := query.ParseRequest(read("request.json"))
	if reqErr != nil {
		if want.Error == nil || *want.Error != reqErr.Code {
			fail("the request does not parse: %v", reqErr)
		}
		return open, problems
	}

	got := query.Run(m, req)
	first, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("%s: marshal: %v", dir, err)
	}
	second, err := json.Marshal(query.Run(m, req))
	if err != nil {
		t.Fatalf("%s: marshal: %v", dir, err)
	}
	if !bytes.Equal(first, second) {
		fail("two runs give different JSON:\n%s\n%s", first, second)
	}

	if want.Error != nil {
		switch {
		case got.Error == nil:
			fail("error: got none, want %s", *want.Error)
		case got.Error.Code != *want.Error:
			fail("error: got %s, want %s", got.Error.Code, *want.Error)
		}
		if got.Results != nil || got.Excluded != nil {
			fail("a refused request has results or an excluded list")
		}
		return open, problems
	}
	if got.Error != nil {
		fail("error: got %s, want none", got.Error.Code)
		return open, problems
	}

	// Results, in order.
	if len(got.Results) != len(want.Results) {
		fail("results: got %s, want %s", resultIDs(got), wantIDs(want))
	}
	for i := 0; i < len(got.Results) && i < len(want.Results); i++ {
		g, w := got.Results[i], want.Results[i]
		at := fmt.Sprintf("results[%d]", i)
		if g.UnitID != w.UnitID {
			fail("%s: got unit %s, want %s", at, g.UnitID, w.UnitID)
			continue
		}
		at += " " + w.UnitID
		if g.Score != w.Score {
			fail("%s: score: got %d, want %d", at, g.Score, w.Score)
		}
		if !sameSet(g.MatchReason, w.MatchReason) {
			fail("%s: match_reason: got %v, want %v", at, g.MatchReason, w.MatchReason)
		}
		if !sort.StringsAreSorted(g.MatchReason) {
			fail("%s: match_reason is not sorted: %v", at, g.MatchReason)
		}
		if wantCaution := deref(w.Caution); g.Caution != wantCaution {
			fail("%s: caution: got %q, want %q", at, g.Caution, wantCaution)
		}
		if wantFor := deref(w.SubstitutedFor); g.SubstitutedFor != wantFor {
			fail("%s: substituted_for: got %q, want %q", at, g.SubstitutedFor, wantFor)
		}
		written := resultFields(t, g)
		for name, wantValue := range map[string]json.RawMessage{
			"path":           w.Path,
			"token_estimate": w.TokenEstimate,
			"summary_unit":   w.SummaryUnit,
			"matched_alias":  w.MatchedAlias,
			"temporal":       w.Temporal,
		} {
			if wantValue == nil {
				continue
			}
			var value any
			if err := json.Unmarshal(wantValue, &value); err != nil {
				t.Fatalf("%s: expected.json: %s: %v", dir, name, err)
			}
			if !reflect.DeepEqual(written[name], value) {
				fail("%s: %s: got %v, want %v", at, name, written[name], value)
			}
		}
	}

	// Excluded, as a set.
	gotExcluded := map[string]string{}
	for _, e := range got.Excluded {
		if _, twice := gotExcluded[e.UnitID]; twice {
			fail("excluded: %s is listed twice", e.UnitID)
		}
		gotExcluded[e.UnitID] = e.Code
	}
	wantExcluded := map[string]string{}
	for _, e := range want.Excluded {
		wantExcluded[e.UnitID] = e.Code
	}
	for _, e := range want.Excluded {
		switch code, ok := gotExcluded[e.UnitID]; {
		case !ok:
			fail("excluded: %s is missing, want %s", e.UnitID, e.Code)
		case code != e.Code:
			fail("excluded: %s: got %s, want %s", e.UnitID, code, e.Code)
		}
	}
	for _, e := range got.Excluded {
		if _, ok := wantExcluded[e.UnitID]; !ok {
			fail("excluded: %s (%s) is not expected", e.UnitID, e.Code)
		}
	}

	// Every unit of the manifest is in the results or in the excluded
	// list, never both and never neither. For a duplicate id the first
	// unit is the unit of the manifest (case duplicate-id-first-wins).
	inResults := map[string]bool{}
	for _, r := range got.Results {
		if inResults[r.UnitID] {
			fail("results: %s is returned twice", r.UnitID)
		}
		inResults[r.UnitID] = true
	}
	for _, u := range m.Units.Value() {
		id := u.ID.Value()
		_, isExcluded := gotExcluded[id]
		switch {
		case inResults[id] && isExcluded:
			fail("%s is both a result and excluded", id)
		case !inResults[id] && !isExcluded:
			fail("%s is neither a result nor excluded", id)
		}
	}

	// budget_exact.
	switch {
	case want.BudgetExact == nil && got.BudgetExact != nil:
		fail("budget_exact: got %v, want absent", *got.BudgetExact)
	case want.BudgetExact != nil && got.BudgetExact == nil:
		fail("budget_exact: got absent, want %v", *want.BudgetExact)
	case want.BudgetExact != nil && *got.BudgetExact != *want.BudgetExact:
		fail("budget_exact: got %v, want %v", *got.BudgetExact, *want.BudgetExact)
	}

	// The optional keys.
	if want.Scoring != nil && got.Scoring != *want.Scoring {
		fail("scoring: got %q, want %q", got.Scoring, *want.Scoring)
	}
	if want.BudgetUsed != nil {
		switch {
		case got.BudgetUsed == nil:
			fail("budget_used: got absent, want %d", *want.BudgetUsed)
		case *got.BudgetUsed != *want.BudgetUsed:
			fail("budget_used: got %d, want %d", *got.BudgetUsed, *want.BudgetUsed)
		}
	}
	if want.LoadOrder != nil && strings.Join(got.LoadOrder, ",") != strings.Join(*want.LoadOrder, ",") {
		fail("load_order: got %v, want %v", got.LoadOrder, *want.LoadOrder)
	}
	if want.Warnings != nil {
		codes := make([]string, len(got.Warnings))
		for i, w := range got.Warnings {
			codes[i] = string(w.Code)
		}
		wantCodes := append([]string(nil), *want.Warnings...)
		sort.Strings(codes)
		sort.Strings(wantCodes)
		if strings.Join(codes, ",") != strings.Join(wantCodes, ",") {
			fail("warnings: got %v, want %v", codes, wantCodes)
		}
	}
	return open, problems
}

// resultFields returns a result as the values of its JSON, the form in which
// a case states them. A key that is absent has the value nil, as null has.
func resultFields(t *testing.T, r query.Result) map[string]any {
	t.Helper()
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	return fields
}

func resultIDs(r query.Response) []string {
	ids := make([]string, len(r.Results))
	for i, res := range r.Results {
		ids[i] = res.UnitID
	}
	return ids
}

func wantIDs(want queryExpected) []string {
	ids := make([]string, len(want.Results))
	for i, res := range want.Results {
		ids[i] = res.UnitID
	}
	return ids
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// sameSet reports whether a and b hold the same strings, in any order.
func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	as := append([]string(nil), a...)
	bs := append([]string(nil), b...)
	sort.Strings(as)
	sort.Strings(bs)
	for i := range as {
		if as[i] != bs[i] {
			return false
		}
	}
	return true
}
