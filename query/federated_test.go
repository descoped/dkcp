package query

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/manifest"
)

// refs returns the results as Result.Ref writes them.
func refs(resp Response) []string {
	out := make([]string, len(resp.Results))
	for i := range resp.Results {
		out[i] = resp.Results[i].Ref()
	}
	return out
}

// left returns the excluded units as "ref code".
func left(resp Response) []string {
	out := []string{}
	for _, e := range resp.Excluded {
		r := Result{UnitID: e.UnitID, SourceManifest: e.SourceManifest}
		out = append(out, r.Ref()+" "+e.Code)
	}
	return out
}

// federate runs a request over a local manifest and the sources, with the
// scope declared.
func federate(t *testing.T, local string, f Federation, req Request) Response {
	t.Helper()
	req.FederationScope = FederationDeclared
	if req.Now.IsZero() {
		req.Now = time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	}
	resp := NewFederatedIndex(parse(t, local), f).Run(req)
	if resp.Error != nil {
		t.Fatal(resp.Error)
	}
	return resp
}

func units(lines ...string) string { return "\nunits:\n  - " + strings.Join(lines, "\n  - ") + "\n" }

// TestFederatedSpecExample is SPEC §15.10.3 with the three units in the three
// manifests the example puts them in.
func TestFederatedSpecExample(t *testing.T) {
	flat := interopManifest(t, "spec-15-10-3-flat").Units.Value()
	leaf := func(i int) *manifest.Manifest {
		return parse(t, units(fmt.Sprintf(`{id: %s, path: %s, intent: "x", triggers: [%s]}`,
			flat[i].ID.Value(), flat[i].Path.Value(), flat[i].Triggers.Value()[0])))
	}
	ix := NewFederatedIndex(interopManifest(t, "spec-15-10-3"), Federation{Sources: []Source{
		{ID: "payments-service", Manifest: leaf(0)}, {ID: "identity-service", Manifest: leaf(1)},
	}})
	resp := ix.Run(Request{Terms: []string{"api-key", "authentication"}, FederationScope: FederationDeclared,
		Now: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)})
	if got := refs(resp); !equal(got, []string{"payments-service#api-key-rotation", "identity-service#oauth2-token-exchange"}) {
		t.Errorf("results %v", got)
	}
	if resp.Results[0].Score != 6 || resp.Results[1].Score != 5 || len(resp.Warnings) != 0 {
		t.Errorf("%+v", resp)
	}
	// The hub's own unit has no term in it; the example prints 1 for it.
	if got := left(resp); !equal(got, []string{"portal-getting-started no_match"}) {
		t.Errorf("excluded %v", got)
	}
}

// TestFederatedUnitsAreRankedByOneRule: score first, whatever the manifest;
// at equal score the local units and then the sources as declared, also when
// an id is in several manifests.
func TestFederatedUnitsAreRankedByOneRule(t *testing.T) {
	low := `{id: same, path: a.md, intent: "deploy"}`
	high := `{id: best, path: b.md, intent: "deploy", triggers: [deploy]}`
	resp := federate(t, units(low), Federation{Sources: []Source{
		{ID: "zulu", Manifest: parse(t, units(low, high))}, {ID: "alpha", Manifest: parse(t, units(low))},
	}}, Request{Terms: []string{"deploy"}})
	if got, want := refs(resp), []string{"zulu#best", "same", "zulu#same", "alpha#same"}; !equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if !equal(resp.LoadOrder, refs(resp)) {
		t.Errorf("load order %v", resp.LoadOrder)
	}
	if resp.Results[1].SourceManifest != nil || resp.Results[3].SourceManifest == nil || *resp.Results[3].SourceManifest != "alpha" {
		t.Errorf("source_manifest: %+v", resp.Results)
	}
}

// TestFederatedFiltersApplyToEverySource: "all active filters to sub-manifest
// units identically to local units" (SPEC §15.8), and one limit and one budget
// over all of them.
func TestFederatedFiltersApplyToEverySource(t *testing.T) {
	both := units(
		`{id: open, path: a.md, intent: "deploy", hints: {token_estimate: 60}}`,
		`{id: secret, path: b.md, intent: "deploy", sensitivity: restricted}`,
		`{id: human, path: c.md, intent: "deploy", audience: [human]}`,
		`{id: old, path: d.md, intent: "deploy", deprecated: true}`)
	f := Federation{Sources: []Source{{ID: "leaf", Manifest: parse(t, both)}}}
	req := Request{Terms: []string{"deploy"}, SensitivityMax: "internal", Audience: "operator"}
	resp := federate(t, both, f, req)
	local := mustRun(t, parse(t, both), req)
	want := append([]string(nil), left(local)...)
	for _, line := range left(local) {
		want = append(want, "leaf#"+line)
	}
	if got := left(resp); !equal(got, want) || len(want) < 6 {
		t.Errorf("excluded %v, want %v", got, want)
	}
	req = Request{Terms: []string{"deploy"}, MaxTokenBudget: new(int64(100))}
	resp = federate(t, units(`{id: open, path: a.md, intent: "deploy", hints: {token_estimate: 60}}`),
		Federation{Sources: []Source{{ID: "leaf", Manifest: parse(t, units(`{id: open, path: a.md, intent: "deploy", hints: {token_estimate: 60}}`))}}}, req)
	if got := left(resp); !equal(refs(resp), []string{"open"}) || !equal(got, []string{"leaf#open " + ExcludedOverBudget}) {
		t.Errorf("one budget: %v, left %v", refs(resp), got)
	}
	one := 1
	resp = federate(t, both, f, Request{Terms: []string{"deploy"}, Limit: &one})
	if len(resp.Results) != 1 {
		t.Errorf("one limit: %v", refs(resp))
	}
}

// TestFederatedReferencesStayInTheirManifest: superseded_by, summary_unit and
// depends_on name a unit of their own manifest, never one with the same id in
// another (finding FD31).
func TestFederatedReferencesStayInTheirManifest(t *testing.T) {
	leaf := units(
		`{id: old, path: a.md, intent: "deploy", temporal: {superseded_by: new}}`,
		`{id: new, path: b.md, intent: "deploy", depends_on: [base]}`,
		`{id: base, path: c.md, intent: "deploy"}`)
	f := Federation{Sources: []Source{{ID: "leaf", Manifest: parse(t, leaf)}}}
	resp := federate(t, units(
		`{id: base, path: z.md, intent: "deploy"}`,
		`{id: new, path: y.md, intent: "nothing", temporal: {valid_until: "2020-01-01"}}`,
		`{id: points, path: x.md, intent: "deploy", depends_on: [old]}`), f, Request{Terms: []string{"deploy"}})
	if got, want := resp.LoadOrder, []string{"base", "points", "leaf#base", "leaf#new"}; !equal(got, want) {
		t.Errorf("load order %v, want %v", got, want)
	}
	// The same leaf by itself supersedes the same unit.
	if got := left(resp); !equal(got, []string{"new outside_validity", "leaf#old " + excluded(mustRun(t, parse(t, leaf), Request{Terms: []string{"deploy"}}))["old"]}) {
		t.Errorf("excluded %v", got)
	}

	// A summary is taken from the manifest of the unit it stands for.
	big := units(
		`{id: big, path: a.md, intent: "deploy", hints: {token_estimate: 900, summary_unit: tldr}}`,
		`{id: tldr, path: b.md, intent: "short", hints: {token_estimate: 10}}`)
	resp = federate(t, units(`{id: tldr, path: z.md, intent: "short", hints: {token_estimate: 5}}`),
		Federation{Sources: []Source{{ID: "leaf", Manifest: parse(t, big)}}},
		Request{Terms: []string{"deploy"}, MaxTokenBudget: new(int64(100))})
	if len(resp.Results) != 1 || resp.Results[0].Ref() != "leaf#tldr" || resp.Results[0].SubstitutedFor != "big" || resp.Results[0].Path != "b.md" {
		t.Errorf("%+v", resp.Results)
	}
}

// TestFederatedScopeLocal: any other scope is answered by the local manifest
// as an index of it alone answers, byte for byte.
func TestFederatedScopeLocal(t *testing.T) {
	local := units(`{id: a, path: a.md, intent: "deploy"}`)
	ix := NewFederatedIndex(parse(t, local), Federation{
		Sources: []Source{{ID: "leaf", Manifest: parse(t, local)}}, Missing: []Missing{{ID: "gone", Reason: "not_fetched"}},
	})
	for _, scope := range []string{"", FederationLocal} {
		req := Request{Terms: []string{"deploy"}, FederationScope: scope, Now: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)}
		if got, want := asJSON(t, ix.Run(req)), asJSON(t, Run(parse(t, local), req)); got != want {
			t.Errorf("scope %q:\n got %s\nwant %s", scope, got, want)
		}
	}
	if ix.Len() != 2 {
		t.Errorf("Len %d", ix.Len())
	}
}

// TestFederatedAnswerSaysWhatIsMissing: an answer without the units of a
// declared manifest is never taken for the whole answer (finding FD30).
func TestFederatedAnswerSaysWhatIsMissing(t *testing.T) {
	local := units(`{id: a, path: a.md, intent: "deploy"}`)
	leaf := Source{ID: "leaf", Manifest: parse(t, local)}
	var many []Missing
	for i := range 14 {
		many = append(many, Missing{ID: fmt.Sprintf("m%d", i), Reason: "not_fetched"})
	}
	for _, tc := range []struct {
		name    string
		f       Federation
		code    string
		message string
	}{
		{"nothing is declared", Federation{}, "", ""},
		{"every one took part", Federation{Sources: []Source{leaf}}, "", ""},
		{"none took part", Federation{Missing: []Missing{{"x", "not_fetched"}}}, CodeFederationScopeLocal, "'x' (not_fetched)"},
		{"one did not", Federation{Sources: []Source{leaf}, Missing: []Missing{{"x", "malformed"}}}, CodeFederationScopePartial, "'x' (malformed)"},
		{"one has no name", Federation{Sources: []Source{leaf}, Unlisted: 1}, CodeFederationScopePartial, "1 that were excluded by a limit"},
		{"the names are bounded", Federation{Sources: []Source{leaf}, Missing: many, Unlisted: 2}, CodeFederationScopePartial, "16 federated manifests"},
		{"the names are bounded, the rest is counted", Federation{Sources: []Source{leaf}, Missing: many}, CodeFederationScopePartial, "'m9' (not_fetched), 4 more"},
		{"a source without a manifest", Federation{Sources: []Source{leaf, {ID: "nil"}}}, CodeFederationScopePartial, "'nil' (" + CodeManifestMissing + ")"},
	} {
		resp := federate(t, local, tc.f, Request{})
		if tc.code == "" {
			if len(resp.Warnings) != 0 {
				t.Errorf("%s: %v", tc.name, resp.Warnings)
			}
			continue
		}
		if len(resp.Warnings) != 1 || string(resp.Warnings[0].Code) != tc.code || !strings.Contains(resp.Warnings[0].Message, tc.message) {
			t.Errorf("%s: %v", tc.name, resp.Warnings)
		}
	}
}

// TestFederatedWarningsNameTheirManifest: a warning about a source has its id
// in Source, and a unit in a grouped one is named with it.
func TestFederatedWarningsNameTheirManifest(t *testing.T) {
	leaf := "not_for: [\"deploy the moon\"]" + units(`{id: a, path: a.md, intent: "deploy"}`, `{id: a, path: b.md, intent: "deploy"}`)
	resp := federate(t, units(`{id: a, path: a.md, intent: "deploy"}`), Federation{Sources: []Source{{ID: "leaf", Manifest: parse(t, leaf)}}},
		Request{Terms: []string{"deploy"}, MaxTokenBudget: new(int64(10))})
	got := map[string]string{}
	for _, w := range resp.Warnings {
		got[string(w.Code)] = w.Source
		if string(w.Code) == CodeBudgetEstimateMissing && !strings.Contains(w.Message, "'a', 'leaf#a'") {
			t.Errorf("%s", w.Message)
		}
	}
	want := map[string]string{CodeDuplicateUnitID: "leaf", CodeManifestNotFor: "leaf", CodeBudgetEstimateMissing: ""}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// TestFederatedCaution: the caution of a source is on every result from it,
// after that of a not_for match, and on no other.
func TestFederatedCaution(t *testing.T) {
	leaf := units(`{id: plain, path: a.md, intent: "deploy"}`, `{id: other, path: b.md, intent: "deploy", not_for: ["deploy"]}`)
	resp := federate(t, units(`{id: a, path: a.md, intent: "deploy"}`),
		Federation{Sources: []Source{{ID: "leaf", Manifest: parse(t, leaf), Caution: "source_manifest inactive_window"}}},
		Request{Terms: []string{"deploy"}})
	got := map[string]string{}
	for i := range resp.Results {
		got[resp.Results[i].Ref()] = resp.Results[i].Caution
	}
	want := map[string]string{"a": "", "leaf#plain": "source_manifest inactive_window",
		"leaf#other": "not_for match: 'deploy'; source_manifest inactive_window"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// TestFederatedIndexWithoutALocalManifest is refused as NewIndex(nil) is.
func TestFederatedIndexWithoutALocalManifest(t *testing.T) {
	resp := NewFederatedIndex(nil, Federation{}).Run(Request{Now: time.Now(), FederationScope: FederationDeclared})
	if resp.Error == nil || resp.Error.Code != CodeManifestMissing {
		t.Errorf("%+v", resp.Error)
	}
}
