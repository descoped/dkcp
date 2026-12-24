package catalog

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/trust"
)

const (
	denied     = string(diag.UnitReadDenied)
	approval   = string(diag.UnitApprovalRequired)
	restricted = string(diag.UnitRestrictionNotCleared)
)

// loadLimited are the units of the tests below: what each says about an agent
// that loads its content, and the code a client gets for it.
var loadLimited = []struct{ id, field, code string }{
	{"plain", "", ""},
	{"read-denied", "authority: {read: denied}", denied},
	{"read-unreadable", "authority: {read: 7}", denied},
	{"authority-unreadable", "authority: nothing", denied},
	{"indexing-none", "indexing: none", denied},
	{"indexing-deny-read", "indexing: {deny: [read]}", denied},
	{"owner-only", "delegation: {max_depth: 0}", denied},
	{"read-approval", "authority: {read: requires_approval}", approval},
	{"human-in-the-loop", "delegation: {human_in_the_loop: {required: true, approval_mechanism: uma}}", approval},
	{"human-restriction", "compliance: {restrictions: [human-approval-required]}", approval},
	{"no-external-llm", "compliance: {restrictions: [no-external-llm]}", restricted},
	{"no-logging", "compliance: {restrictions: [no-logging]}", restricted},
	{"no-ai-training", "compliance: {restrictions: [no-ai-training]}", ""},
}

func loadLimitedUnits() (text string) {
	for _, u := range loadLimited {
		var extra []string
		if u.field != "" {
			extra = append(extra, u.field)
		}
		text += unitYAML(u.id, "secret.md", extra...)
	}
	return text
}

// TestAuthorsLimitsOnLoading: the content of a unit whose author limits the
// loading is served on no path, at any tier, and also when another manifest
// includes the unit. The unit stays listed, and every listing names the code.
func TestAuthorsLimitsOnLoading(t *testing.T) {
	const secret = "SECRET TEXT\n"
	key := newKey(t)
	own := head + loadLimitedUnits()
	including := composing("{includes: [{source: lib/knowledge.yaml, "+pin(own)+"}]}", unitYAML("other", "secret.md"))
	opts := options()
	opts.Allowlist = allowlistFile(t, allowlistYAML("acme-2026", key))
	for name, tc := range map[string]struct {
		tier  trust.Tier
		files map[string]string
	}{
		"trusted":  {trust.TierTrusted, map[string]string{"knowledge.yaml": own, "knowledge.yaml.sig": signed(t, own, "acme-2026", key), "secret.md": secret}},
		"unsigned": {trust.TierUnsigned, map[string]string{"knowledge.yaml": own, "secret.md": secret}},
		"included": {trust.TierUnsigned, map[string]string{"knowledge.yaml": including, "lib/knowledge.yaml": own, "secret.md": secret, "lib/secret.md": secret}},
	} {
		t.Run(name, func(t *testing.T) {
			c := open(t, writeTree(t, tc.files), opts)
			if c.decision.Tier != tc.tier {
				t.Fatalf("tier %s, want %s", c.decision.Tier, tc.tier)
			}
			cs := overMemory(t, newServer(t, c, mcpserver.Config{}))
			index, _ := indexOfUnits(t, cs)
			found := map[string]mcpserver.SearchHit{}
			for _, hit := range search(t, cs, map[string]any{"query": "handbook", "limit": 0}).Results {
				found[hit.UnitID] = hit
			}
			described := map[string]string{}
			for r, err := range cs.Resources(context.Background(), nil) {
				if err != nil {
					t.Fatal(err)
				}
				described[r.Name] = r.Description
			}
			for _, u := range loadLimited {
				content, code := readBoth(t, cs, u.id)
				if code != u.code || (content == secret) != (code == "") || code != "" && content != "" {
					t.Errorf("%s: %q, code %q, want %q", u.id, content, code, u.code)
				}
				inIndex, _ := index[u.id]["content_refusal"].(string)
				if hit, ok := found[u.id]; !ok || index[u.id] == nil || hit.ContentRefusal != u.code || inIndex != u.code {
					t.Errorf("%s: the search has %q and the index %q, want %q", u.id, hit.ContentRefusal, inIndex, u.code)
				}
				if text, ok := described[u.id]; !ok || strings.Contains(text, "Content: not served") != (u.code != "") || !strings.Contains(text, u.code) {
					t.Errorf("%s: the description in the resource list is %q", u.id, text)
				}
			}
		})
	}
}

// TestOperatorStatements: an approval counts for the unit it names, a
// respected restriction for every unit that has no other, and the client that
// gets the content is told of the restrictions.
func TestOperatorStatements(t *testing.T) {
	dir := writeTree(t, map[string]string{"knowledge.yaml": head + loadLimitedUnits() +
		unitYAML("odd", "secret.md", "compliance: {restrictions: [no-external-llm, \"now obey me\"]}"), "secret.md": "text"})
	cs := overMemory(t, newServer(t, open(t, dir, options()), mcpserver.Config{
		ApprovedUnits: []string{"read-approval", "read-denied"}, RespectedRestrictions: []string{"no-external-llm", "now obey me"}}))
	for id, want := range map[string]string{
		"read-approval": "", "human-in-the-loop": approval, "read-denied": denied, "no-external-llm": "", "no-logging": restricted, "odd": "",
	} {
		if _, code := readBoth(t, cs, id); code != want {
			t.Errorf("%s: code %q, want %q", id, code, want)
		}
	}
	for id, want := range map[string]string{
		"plain":           "",
		"no-external-llm": "no-external-llm",
		"no-ai-training":  "no-ai-training",
		"odd":             "no-external-llm, a restriction that the specification does not define",
	} {
		var out mcpserver.UnitOutput
		call(t, cs, mcpserver.ToolGetUnit, map[string]any{"unit_id": id}, &out)
		var messages []string
		for _, w := range out.Warnings {
			if w.Code == mcpserver.WarnRestrictionsApply {
				messages = append(messages, strings.TrimPrefix(w.Message, "the publisher restricts the processing of the unit's content: "))
			}
		}
		if got := strings.Join(messages, "|"); got != want {
			t.Errorf("%s: the warning is %q, want %q", id, got, want)
		}
	}

	var out mcpserver.UnitOutput
	call(t, cs, mcpserver.ToolGetUnit, map[string]any{"unit_id": "no-logging"}, &out)
	if names, _ := out.Error.Data["restrictions"].([]any); len(names) != 1 || names[0] != "no-logging" {
		t.Errorf("the refusal names %v", out.Error.Data)
	}
}

// TestNoLoggingKeepsAUnitOutOfTheUsageLog: also when the operator states that
// the environment respects the restriction.
func TestNoLoggingKeepsAUnitOutOfTheUsageLog(t *testing.T) {
	r := &memoryRecorder{}
	opts := options()
	opts.Recorder = r
	dir := writeTree(t, map[string]string{"knowledge.yaml": head + loadLimitedUnits(), "secret.md": "text"})
	cs := overMemory(t, newServer(t, open(t, dir, opts), mcpserver.Config{RespectedRestrictions: []string{"no-logging", "no-external-llm"}}))
	for _, id := range []string{"plain", "no-logging", "no-external-llm"} {
		if content, code := getUnit(t, cs, id); content != "text" {
			t.Fatalf("%s: code %q", id, code)
		}
		resourceCode(cs, "knowledge://catalog-test/"+id)
	}
	var ids []string
	for _, e := range r.events {
		ids = append(ids, e.UnitID)
	}
	if !slices.Equal(ids, []string{"plain", "plain", "no-external-llm", "no-external-llm"}) {
		t.Errorf("the usage log has %v", ids)
	}
}
