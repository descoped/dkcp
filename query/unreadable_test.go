package query

import (
	"fmt"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
)

// warned returns the warnings of a response as "code path units", where
// units is the part of the message that names them.
func warned(resp Response) []string {
	out := make([]string, len(resp.Warnings))
	for i, w := range resp.Warnings {
		named, _, _ := strings.Cut(w.Message, ":")
		out[i] = fmt.Sprintf("%s %s %s", w.Code, w.Path, named)
	}
	return out
}

func wantWarned(t testing.TB, resp Response, want ...string) {
	t.Helper()
	if got := warned(resp); !equal(got, want) {
		t.Errorf("warnings:\n got %q\nwant %q", got, want)
	}
}

// TestNotForThatCannotBeRead pins finding Q9 for a not_for of the wrong type
// and for one that lost an entry (R3): what it says is not known, so a strict
// unit is left out with a code of its own, and any other is returned with a
// warning that names it.
func TestNotForThatCannotBeRead(t *testing.T) {
	m := parse(t, `
units:
  - {id: strict-text, path: a.md, intent: "login", not_for: "Billing", not_for_strict: true}
  - {id: strict-entry, path: b.md, intent: "login", not_for: ["Database access", Frontend: login flows], not_for_strict: true}
  - {id: strict-match, path: c.md, intent: "login", not_for: ["Login pages", null], not_for_strict: true}
  - {id: strict-readable, path: d.md, intent: "login", not_for: ["Billing"], not_for_strict: true}
  - {id: soft-text, path: e.md, intent: "login", not_for: "Login pages"}
  - {id: soft-entry, path: f.md, intent: "login", not_for: [["Login pages"]]}
  - {id: soft-match, path: g.md, intent: "login", not_for: ["Login pages", null]}
  - {id: other, path: h.md, intent: "x", not_for: 7}
`)
	for _, scorer := range []string{ScorerBaseline, ScorerGuarded} {
		resp := mustRun(t, m, Request{Terms: []string{"login"}, Scorer: scorer, Limit: new(0)})
		wantIDs(t, resp, "strict-readable", "soft-text", "soft-entry", "soft-match")
		wantExcluded(t, resp, "strict-text", ExcludedNotForUnreadable)
		wantExcluded(t, resp, "strict-entry", ExcludedNotForUnreadable)
		// An entry that was read matches: that is the plain answer.
		wantExcluded(t, resp, "strict-match", ExcludedNotForStrict)
		wantExcluded(t, resp, "other", ExcludedNoMatch)
		wantWarned(t, resp, "not_for_unreadable units[4].not_for 2 units 'soft-text', 'soft-entry'")
	}
	// Without terms there is nothing for not_for to match.
	resp := mustRun(t, m, Request{Limit: new(0)})
	if len(resp.Results) != 8 || len(resp.Warnings) != 0 {
		t.Errorf("without terms: %v, %v", ids(resp), warned(resp))
	}

	// The manifest's own not_for changes no unit and gives the same warning.
	m = parse(t, `
not_for: ["Billing", {Login: pages}]
units:
  - {id: a, path: a.md, intent: "login or billing"}
`)
	wantWarned(t, mustRun(t, m, Request{Terms: []string{"login"}}),
		"not_for_unreadable not_for the manifest's own not_for or one of its entries cannot be read, so it is not known whether it matches the terms")
	if codes := warningCodes(mustRun(t, m, Request{Terms: []string{"billing"}})); !equal(codes, []string{CodeManifestNotFor}) {
		t.Errorf("an entry that was read matches: %v", codes)
	}
	if codes := warningCodes(mustRun(t, m, Request{})); len(codes) != 0 {
		t.Errorf("without terms: %v", codes)
	}
}

// TestUnreadableNotForAndSummaries checks both sides of a substitution: a
// strict summary whose not_for cannot be read does not stand in, and a
// summary that stands in for a unit carries the warning about that unit.
func TestUnreadableNotForAndSummaries(t *testing.T) {
	m := parse(t, `
units:
  - {id: big, path: a.md, intent: "deploy", hints: {token_estimate: 6000, summary_unit: strict}}
  - {id: strict, path: b.md, intent: "y", hints: {token_estimate: 1}, not_for: [{Legacy: pipeline}], not_for_strict: true}
  - {id: soft, path: c.md, intent: "deploy", not_for: "Legacy", hints: {token_estimate: 6000, summary_unit: tldr}}
  - {id: tldr, path: d.md, intent: "y", hints: {token_estimate: 1}}
`)
	resp := mustRun(t, m, Request{Terms: []string{"deploy"}, MaxTokenBudget: new(int64(100))})
	wantIDs(t, resp, "tldr")
	wantExcluded(t, resp, "big", ExcludedOverBudget)
	wantExcluded(t, resp, "strict", ExcludedNoMatch)
	wantWarned(t, resp, "not_for_unreadable units[2].not_for unit 'soft'")
}

// TestUnreadableWindowUnderIncludeAllTemporal checks that an audit sees that
// a window cannot be read (R6). Without the warning a unit with no temporal
// block in the result reads as always valid, and no other request returns it.
func TestUnreadableWindowUnderIncludeAllTemporal(t *testing.T) {
	m := parse(t, `
units:
  - {id: list, path: a.md, intent: "x", temporal: {valid_until: ["2025-12-31"]}}
  - {id: block, path: b.md, intent: "x", temporal: "2025-12-31"}
  - {id: words, path: c.md, intent: "x", temporal: {valid_from: "next year"}}
  - {id: expired, path: d.md, intent: "x", temporal: {valid_until: "2025-12-31"}}
  - {id: none, path: e.md, intent: "x"}
`)
	resp := mustRun(t, m, Request{IncludeAllTemporal: true, Limit: new(0)})
	wantIDs(t, resp, "list", "block", "words", "expired", "none")
	wantWarned(t, resp, "validity_unreadable units[0].temporal 3 units 'list', 'block', 'words'")
	resp = mustRun(t, m, Request{})
	wantIDs(t, resp, "none")
	wantWarned(t, resp)
}

// TestFieldsReadAsUndeclaredAreReported checks the fields that a rule of the
// request reads and that count as not declared when they cannot be read. The
// unit is returned, as SPEC.md:150 says for a boolean, and the response says
// which rule could not judge it. A rule that the request does not use, and a
// unit that is not returned, give no warning.
func TestFieldsReadAsUndeclaredAreReported(t *testing.T) {
	m := parse(t, `
units:
  - {id: deprecated, path: a.md, intent: "x", deprecated: "yes"}
  - {id: scope, path: b.md, intent: "x", scope: [module]}
  - {id: kind, path: c.md, intent: "x", kind: [skill]}
  - {id: strict, path: d.md, intent: "x", not_for: ["Login pages"], not_for_strict: "yes", triggers: [login]}
  - {id: old, path: e.md, intent: "x", temporal: {superseded_by: [scope]}}
  - {id: needs, path: f.md, intent: "x", depends_on: [between]}
  - {id: between, path: g.md, intent: "y", scope: module, depends_on: [scope, {id: kind}]}
`)
	successor := "wrong_type units[4].temporal.superseded_by unit 'old'"
	depends := "wrong_type units[6].depends_on unit 'between'"
	deprecated := "wrong_type units[0].deprecated unit 'deprecated'"
	cases := []struct {
		name string
		req  Request
		want []string
	}{
		{"no filter", Request{}, []string{deprecated, successor, depends}},
		{"deprecated units are wanted", Request{ExcludeDeprecated: new(false)}, []string{successor, depends}},
		{"scope", Request{Scope: "global"}, []string{deprecated, "wrong_type units[1].scope unit 'scope'", successor, depends}},
		{"scope that is not the default", Request{Scope: "module"}, []string{depends}},
		{"kind", Request{Kind: "knowledge"}, []string{deprecated, "wrong_type units[2].kind unit 'kind'", successor, depends}},
		{"not_for_strict, and an entry matches", Request{Terms: []string{"login"}}, []string{"wrong_type units[3].not_for_strict unit 'strict'"}},
		{"not_for_strict, and no entry matches", Request{Terms: []string{"d.md"}}, nil},
		{"one result that is not concerned", Request{Terms: []string{"c.md"}}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.req.Limit = new(0)
			wantWarned(t, mustRun(t, m, tc.req), tc.want...)
		})
	}

	// The root's superseded_by applies to a unit that writes none.
	m = parse(t, `
temporal: {superseded_by: [b]}
units:
  - {id: a, path: a.md, intent: "x"}
  - {id: b, path: b.md, intent: "x", temporal: {superseded_by: c}}
`)
	wantWarned(t, mustRun(t, m, Request{}), "wrong_type units[0].temporal.superseded_by unit 'a'")
}

// TestWarningNamesABoundedNumberOfUnits checks that a warning about many
// units has the exact count and names only the first ones.
func TestWarningNamesABoundedNumberOfUnits(t *testing.T) {
	var b strings.Builder
	b.WriteString("units:\n")
	for i := range 500 {
		fmt.Fprintf(&b, "  - {id: %s-%d, path: a.md, intent: x}\n", strings.Repeat("long", 200), i)
	}
	resp := mustRun(t, parse(t, b.String()), Request{MaxTokenBudget: new(int64(0))})
	if len(resp.Results) != 500 || len(resp.Warnings) != 1 {
		t.Fatalf("%d results, %d warnings", len(resp.Results), len(resp.Warnings))
	}
	message := resp.Warnings[0].Message
	if !strings.HasPrefix(message, "500 units ") || !strings.Contains(message, " and 490 more: ") || len(message) > 4096 {
		t.Errorf("%d bytes: %s", len(message), message)
	}
}

// TestUnitWithARefusedPath: Parse reports a path that leaves the directory of
// the manifest as an error and does not keep it. A caller that queries the
// manifest all the same must not be given the unit with an empty path.
func TestUnitWithARefusedPath(t *testing.T) {
	m, diags := manifest.Parse([]byte(`
project: p
units:
  - {id: outside, path: ../b.md, intent: "deploy"}
  - {id: inside, path: b.md, intent: "deploy", hints: {token_estimate: 9000, summary_unit: outside}}
  - {id: list, path: [a.md], intent: "deploy"}
`), document.Limits{})
	if m == nil || !diag.HasErrors(diags) {
		t.Fatalf("the premise does not hold: %v", diags)
	}
	for _, req := range []Request{{}, {Terms: []string{"deploy"}}, {IncludeAllTemporal: true}} {
		resp := mustRun(t, m, req)
		wantIDs(t, resp, "inside")
		wantExcluded(t, resp, "outside", ExcludedPathInvalid)
		wantExcluded(t, resp, "list", ExcludedPathInvalid)
	}
	// Nor is it returned as a summary.
	wantIDs(t, mustRun(t, m, Request{MaxTokenBudget: new(int64(100))}))
}

// TestUnitsThatAreLost checks that entries of units that are no unit, and a
// units field that is no list, are reported: such an entry has no id to list
// as excluded.
func TestUnitsThatAreLost(t *testing.T) {
	m := parse(t, `
units:
  - {id: a, path: a.md, intent: "x"}
  - just text
  - null
`)
	resp := mustRun(t, m, Request{})
	wantIDs(t, resp, "a")
	wantWarned(t, resp, "wrong_type units 2 entries of units cannot be read and are neither results nor excluded")

	m, _ = manifest.Parse([]byte("project: p\nunits: {a: b}\n"), document.Limits{})
	wantWarned(t, mustRun(t, m, Request{}), "wrong_type units units cannot be read as a list of units; the query has no units")
}
