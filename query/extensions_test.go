package query

import (
	"testing"

	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
)

// TestKindAndFormatAreOptIn checks the two filters that the specification
// does not define (dkcp extensions): a request that sets neither is not
// filtered by kind or format at all, and a request that sets one is.
func TestKindAndFormatAreOptIn(t *testing.T) {
	m := parse(t, `
units:
  - {id: plain, path: a.md, intent: "x"}
  - {id: knowledge, path: b.md, intent: "x", kind: knowledge, format: markdown}
  - {id: skill, path: c.md, intent: "x", kind: skill, format: markdown}
  - {id: playbook, path: d.yaml, intent: "x", kind: playbook, format: yaml}
  - {id: service, path: e.json, intent: "x", kind: service, format: openapi}
`)
	resp := mustRun(t, m, Request{Limit: new(0)})
	wantIDs(t, resp, "plain", "knowledge", "skill", "playbook", "service")
	if len(resp.Excluded) != 0 {
		t.Errorf("excluded without a filter: %v", resp.Excluded)
	}

	// A unit that declares no kind is of kind knowledge (SPEC §4.3a).
	resp = mustRun(t, m, Request{Kind: "knowledge", Limit: new(0)})
	wantIDs(t, resp, "plain", "knowledge")
	wantExcluded(t, resp, "skill", ExcludedKind)

	// A unit that declares no format has none.
	resp = mustRun(t, m, Request{Format: "markdown", Limit: new(0)})
	wantIDs(t, resp, "knowledge", "skill")
	wantExcluded(t, resp, "plain", ExcludedFormat)
	wantExcluded(t, resp, "playbook", ExcludedFormat)
}

// TestRequestWithoutExtensionsIsTheSpecRequest runs every fixture case, none
// of which sets kind or format, and checks what "the specification's
// request" promises: no unit is left out under a code of an added filter,
// the scorer is the baseline, and writing the defaults of the added fields
// out gives the same response byte for byte.
func TestRequestWithoutExtensionsIsTheSpecRequest(t *testing.T) {
	ran := 0
	for _, c := range fixtureCases(t) {
		req, rerr := ParseRequest(c.request)
		if rerr != nil {
			continue // a case about a request that cannot be read
		}
		if req.Kind != "" || req.Format != "" || req.Scorer != "" || req.OnMissingEstimate != "" {
			continue
		}
		ran++
		m, _ := manifest.Parse(c.manifest, document.Limits{})
		resp := Run(m, req)
		for _, e := range resp.Excluded {
			switch e.Code {
			case ExcludedKind, ExcludedFormat, ExcludedEstimateMissing:
				t.Errorf("%s: %s is left out with the code %s", c.name, e.UnitID, e.Code)
			}
		}
		if resp.Error == nil && resp.Scoring != ScorerBaseline {
			t.Errorf("%s: scoring %q", c.name, resp.Scoring)
		}
		explicit := req
		explicit.Scorer = ScorerBaseline
		explicit.OnMissingEstimate = EstimateInclude
		if a, b := asJSON(t, resp), asJSON(t, Run(m, explicit)); a != b {
			t.Errorf("%s: the defaults written out change the response:\n%s\n%s", c.name, a, b)
		}
	}
	if ran < 100 {
		t.Errorf("only %d cases ran", ran)
	}
}
