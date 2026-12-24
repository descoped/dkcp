package mcpserver

import (
	"strings"
	"testing"
)

// TestIncludedUnitIsBoundByItsManifest: what the catalog says of an included
// unit can lower what the tier of the served manifest gives and never raise
// it, and its origin goes through clean where the server writes a text.
func TestIncludedUnitIsBoundByItsManifest(t *testing.T) {
	f := newFake("Included")
	f.manifests[0].Trust.Tier = TierKnown
	for id, in := range map[string]*Included{
		"own":       nil,
		"higher":    {From: "a.yaml", Verified: true, Tier: TierTrusted},
		"lower":     {From: "a\u001b[2J\u202e.yaml", Tier: TierUnsigned},
		"no-tier":   {From: "a.yaml"},
		"refused":   {From: "a.yaml", Verified: true, Tier: TierKnown, Refusal: "unit_include_unverified"},
		"no-reason": {From: "a.yaml", Verified: true, Tier: TierKnown, Refusal: "Not a code of dkcp"},
	} {
		u := agentUnit(id)
		u.Included = in
		f.add("", u, "content of "+id)
	}
	cs := connect(t, f, testConfig())
	hits := map[string]SearchHit{}
	var search SearchOutput
	call(t, cs, ToolSearch, map[string]any{"limit": 0}, &search)
	for _, h := range search.Results {
		hits[h.ID] = h
	}
	for id, want := range map[string]struct{ tier, integrity, refusal string }{
		"own": {TierKnown, "", ""}, "higher": {TierKnown, "verified", ""}, "lower": {TierUnsigned, "unverified", ""},
		"no-tier": {TierFailed, "unverified", ""}, "refused": {TierKnown, "verified", "unit_include_unverified"},
		"no-reason": {TierKnown, "verified", CodeContentUnavailable},
	} {
		h := hits[id]
		if h.TrustTier != want.tier || h.IncludeIntegrity != want.integrity || h.ContentRefusal != want.refusal {
			t.Errorf("%s: %+v, want %+v", id, h, want)
		}
		var out UnitOutput
		call(t, cs, ToolGetUnit, map[string]any{"unit_id": id}, &out)
		switch {
		case want.refusal == "" && (out.Error != nil || out.Results[0].TrustTier != want.tier):
			t.Errorf("%s: %+v", id, out)
		case want.refusal != "" && (out.Error == nil || out.Error.Code != want.refusal || out.Error.Message == ""):
			t.Errorf("%s: %+v, want %s", id, out, want.refusal)
		}
	}
	if n := len(f.reads); n != 4 {
		t.Errorf("%d units were read, want the four that are not refused", n)
	}
	all, _ := walkResourceList(t, cs)
	for _, r := range all {
		if strings.HasSuffix(r.URI, "/lower") && !strings.HasSuffix(r.Description, "\nIncluded from: a [2J.yaml") {
			t.Errorf("the description: %q", r.Description)
		}
	}
}
