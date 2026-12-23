package query

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata")

// goldenManifest has one unit for each thing a response can say about a
// unit.
const goldenManifest = `
not_for: ["Rollback of the legacy pipeline"]
temporal: {recorded_at: "2026-03-28"}
units:
  - id: deploy-guide
    path: docs/deploy-guide.md
    intent: "How do I deploy the service?"
    triggers: [deploy, release]
    depends_on: [concepts]
    hints: {token_estimate: 1200}
  - id: deploy-runbook
    path: runbooks/prod.md
    intent: "How is production rolled out?"
    aliases: [prod-rollout, deploy-prod]
    triggers: [deploy, rollout]
    not_for: ["Legacy pipeline"]
    hints: {token_estimate: 6000, summary_unit: deploy-runbook-tldr}
  - id: deploy-runbook-tldr
    path: runbooks/prod-tldr.md
    intent: "What are the key points of the production rollout?"
    hints: {token_estimate: 300}
  - id: concepts
    path: docs/concepts.md
    intent: "What does deploy mean here?"
    hints: {size_bytes: 1001}
  - id: old-deploy
    path: docs/old.md
    intent: "How was the service deployed before?"
    triggers: [deploy]
    temporal: {valid_until: "2026-01-01", superseded_by: deploy-guide}
  - id: internal-deploy
    path: docs/internal.md
    intent: "Who may deploy?"
    audience: [human]
  - id: deploy-guide
    path: docs/duplicate.md
    intent: "A second unit with the same id"
  - id: unrelated
    path: docs/hr.md
    intent: "How do I book a holiday?"
`

// TestResponseJSON pins the JSON of a response, field for field and in
// order, against a golden file: an answered query with a budget, a
// substitution, a caution and warnings; a query under include_all_temporal;
// and a refused request. Run with -update to rewrite the files after a
// change that is meant.
func TestResponseJSON(t *testing.T) {
	m := parse(t, goldenManifest)
	cases := map[string]Request{
		"response-budget": {
			Terms:           []string{"deploy", "legacy"},
			MaxTokenBudget:  new(int64(2000)),
			FederationScope: FederationDeclared,
			Now:             testNow,
		},
		"response-all-temporal": {
			Terms:              []string{"deploy"},
			IncludeAllTemporal: true,
			Limit:              new(2),
			Now:                testNow,
		},
		"response-refused": {
			AsOf:               "2025-06-15",
			IncludeAllTemporal: true,
			Now:                testNow,
		},
	}
	for name, req := range cases {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			enc := json.NewEncoder(&buf)
			enc.SetEscapeHTML(false)
			enc.SetIndent("", "  ")
			if err := enc.Encode(Run(m, req)); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join("testdata", name+".golden.json")
			if *update {
				if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(buf.Bytes(), want) {
				t.Errorf("the response differs from %s:\n%s", path, buf.Bytes())
			}
		})
	}
}

// TestRequestJSONRoundTrip checks that a request written as JSON reads back
// as the same request, so a request can be logged and replayed.
func TestRequestJSONRoundTrip(t *testing.T) {
	requests := []Request{
		{Now: testNow},
		{
			Terms: []string{"deploy", "café"}, Audience: "agent", Scope: "module", Kind: "skill", Format: "markdown",
			SensitivityMax: "internal", MaxTokenBudget: new(int64(0)), IncludeSummaries: new(false),
			OnMissingEstimate: EstimateExclude, ExcludeDeprecated: new(false), HasCapabilities: []string{},
			ExcludeStale: true, FederationScope: FederationLocal, AsOf: "2026-06-01", Limit: new(0), Now: testNow,
		},
	}
	m := parse(t, goldenManifest)
	for _, req := range requests {
		data, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		back, perr := ParseRequest(data)
		if perr != nil {
			t.Fatalf("%s: %v", data, perr)
		}
		again, err := json.Marshal(back)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(data, again) {
			t.Errorf("round trip:\n%s\n%s", data, again)
		}
		first, _ := json.Marshal(Run(m, req))
		second, _ := json.Marshal(Run(m, back))
		if !bytes.Equal(first, second) {
			t.Errorf("the request read back gives another response:\n%s\n%s", first, second)
		}
	}
}
