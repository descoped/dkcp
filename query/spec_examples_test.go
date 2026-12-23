package query

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
)

// interopManifest reads a manifest of the interoperability harness. The
// harness records what the reference tools return for the same file.
func interopManifest(t testing.TB, name string) *manifest.Manifest {
	t.Helper()
	data, err := os.ReadFile("../testdata/interop/queries/" + name + "/knowledge.yaml")
	if err != nil {
		t.Fatal(err)
	}
	m, diags := manifest.Parse(data, document.Limits{})
	if m == nil || diag.HasErrors(diags) {
		t.Fatalf("%s does not parse: %v", name, diags)
	}
	return m
}

// summary writes results as "id score [reasons]" joined by "; ", with
// "<-original" after a substitute.
func summary(resp Response) string {
	parts := make([]string, len(resp.Results))
	for i, r := range resp.Results {
		parts[i] = fmt.Sprintf("%s %d [%s]", r.UnitID, r.Score, strings.Join(r.MatchReason, " "))
		if r.SubstitutedFor != "" {
			parts[i] += " <-" + r.SubstitutedFor
		}
	}
	return strings.Join(parts, "; ")
}

// TestSpecWorkedExamples runs the three worked examples of SPEC §15.10
// through the engine, on the manifests the interoperability harness
// reconstructed from the spec, with the terms the spec prints. The spec does
// not print the manifests of §15.10.1 and §15.10.3; the harness wrote the
// smallest ones that fit the score comments of the examples.
//
// Each expected value is derived by hand from the scoring table, in the
// comment of its case. The scores the spec prints and the scores the
// reference tools return are beside them in docs/findings-inbox/query.md:
// no example is reproduced by the table as printed.
func TestSpecWorkedExamples(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name, manifest string
		req            Request
		want           string
		wantExcluded   map[string]string
	}{
		{
			// SPEC.md:4240-4277 prints 10, 5 and the summary with 3.
			// submit-expense-report: both triggers contain a term, 5 + 5.
			// expense-policy-eu: one trigger, 5. expense-approval-workflow:
			// its intent has the word "expense" and not the term "expense
			// report", so it scores 0 and its summary is never asked for.
			name:     "15.10.1, terms as printed",
			manifest: "spec-15-10-1",
			req: Request{
				Terms: []string{"expense report", "reimbursement"}, Audience: "agent", SensitivityMax: "internal",
				MaxTokenBudget: new(int64(4000)), IncludeSummaries: new(true), ExcludeDeprecated: new(true),
				ExcludeStale: true,
			},
			want: "submit-expense-report 10 [trigger]; expense-policy-eu 5 [trigger]",
			wantExcluded: map[string]string{
				"expense-approval-workflow":      ExcludedNoMatch,
				"expense-approval-workflow-tldr": ExcludedNoMatch,
			},
		},
		{
			// The same request with the terms split into words, which is
			// what the comment "intent(\"expense\")=3" at SPEC.md:4269
			// assumes and what the reference tools do. The response then
			// has the shape the spec prints, with other scores.
			// submit-expense-report: "expense" trigger 5 + id and path 1,
			// "report" trigger 5 + id 1, "reimbursement" trigger 5 = 17.
			// expense-policy-eu: "expense" trigger 5 + id and path 1,
			// "report" trigger 5 = 11. expense-approval-workflow: "expense"
			// intent 3 + id 1 = 4; its 6000 tokens do not fit the 1000
			// left, its summary's 600 do.
			name:     "15.10.1, terms split into words",
			manifest: "spec-15-10-1",
			req: Request{
				Terms: SplitQuestion("expense report reimbursement"), Audience: "agent", SensitivityMax: "internal",
				MaxTokenBudget: new(int64(4000)), ExcludeStale: true,
			},
			want: "submit-expense-report 17 [id path trigger]; expense-policy-eu 11 [id path trigger]; " +
				"expense-approval-workflow-tldr 4 [id intent] <-expense-approval-workflow",
			wantExcluded: map[string]string{"expense-approval-workflow": ExcludedOverBudget},
		},
		{
			// SPEC.md:4303-4316 prints 6 with [trigger, path]. The trigger
			// "deploy" gives 5; the intent "What is the deployment
			// architecture ..." contains "deploy", 3; the id and the path
			// both contain it, one award of 1. 9.
			name:     "15.10.2",
			manifest: "spec-15-10-2",
			req:      Request{Terms: []string{"deploy"}, HasCapabilities: []string{"tool:kubectl"}},
			want:     "deploy-overview 9 [id intent path trigger]",
			wantExcluded: map[string]string{
				"deploy-to-prod": ExcludedCapabilities,
			},
		},
		{
			// SPEC.md:4335-4360 prints 6 [trigger, id], 5 [trigger] and
			// 1 [path]. api-key-rotation: trigger 5, and the id and the
			// path "docs/api-keys.md" both contain "api-key", one award.
			// oauth2-token-exchange: trigger 5. portal-getting-started:
			// neither its id nor "docs/getting-started.md" contains a term.
			name:     "15.10.3, the three units in one manifest",
			manifest: "spec-15-10-3-flat",
			req:      Request{Terms: []string{"api-key", "authentication"}},
			want:     "api-key-rotation 6 [id path trigger]; oauth2-token-exchange 5 [trigger]",
			wantExcluded: map[string]string{
				"portal-getting-started": ExcludedNoMatch,
			},
		},
		{
			// The hub alone, as a consumer without federation sees it:
			// declared is answered as local (SPEC.md:4212-4213) and the one
			// local unit does not match.
			name:     "15.10.3, the hub with federation_scope: declared",
			manifest: "spec-15-10-3",
			req:      Request{Terms: []string{"api-key", "authentication"}, FederationScope: FederationDeclared},
			want:     "",
			wantExcluded: map[string]string{
				"portal-getting-started": ExcludedNoMatch,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.req.Now = now
			resp := Run(interopManifest(t, tc.manifest), tc.req)
			if resp.Error != nil {
				t.Fatal(resp.Error)
			}
			if got := summary(resp); got != tc.want {
				t.Errorf("results:\n got %s\nwant %s", got, tc.want)
			}
			got := excluded(resp)
			if len(got) != len(tc.wantExcluded) {
				t.Errorf("excluded: got %v, want %v", got, tc.wantExcluded)
			}
			for id, code := range tc.wantExcluded {
				if got[id] != code {
					t.Errorf("excluded[%s] = %q, want %q", id, got[id], code)
				}
			}
		})
	}
}
