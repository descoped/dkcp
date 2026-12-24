package sync_test

import (
	"strings"
	"testing"

	"github.com/descoped/dkcp/sync"
)

func tuning(t *testing.T, src, fields string) *sync.Plan {
	t.Helper()
	p, err := sync.NewTuning([]byte(src), now, []sync.Drafted{{Fields: drafted(t, fields)}})
	if err != nil {
		t.Fatalf("no plan: %v", err)
	}
	return p
}

// Rule: a tuning writes triggers and not_for, whatever else the fields hold, and
// marks the unit as a draft, also one that a person had accepted.
func TestTuningWritesTwoFields(t *testing.T) {
	src := head + unit("a", "a.md", "    triggers: [old]\n    depends_on: [b]\n    kind: schema\n") + unit("b", "b.md", "")
	p := tuning(t, src, newFields)
	if got := fieldsOf(p.Changes(), "a"); got != "triggers not_for discovery x-dkcp-review" {
		t.Errorf("changes of a: %s", got)
	}
	for _, c := range p.Changes() {
		if c.Unit == "a" && c.Reason != sync.ReasonTuned || c.Unit == "b" {
			t.Errorf("%+v", c)
		}
	}
	out := apply(t, p)
	for _, line := range strings.Split(src, "\n") {
		if !strings.HasPrefix(line, "updated") && !strings.Contains(line, "triggers") && !strings.Contains(out, line+"\n") {
			t.Errorf("the line %q is gone:\n%s", line, out)
		}
	}
	if !strings.Contains(out, "x-dkcp-review: draft") || !strings.Contains(out, "llm_inference") {
		t.Errorf("no marks:\n%s", out)
	}
}

// Rule: a tuning never opens a unit and leaves the units that a draft leaves.
func TestTuningKeepsTheRulesOfADraft(t *testing.T) {
	strict := tuning(t, head+unit("a", "a.md", "    not_for: [secrets]\n    not_for_strict: true\n"), "    intent: x\n    scope: global\n    audience: [agent]\n    not_for: [new]\n")
	if codes(strict.Diagnostics()) != "draft_field_kept:a" || strings.Contains(fieldsOf(strict.Changes(), "a"), "not_for") {
		t.Errorf("%s, changes %s", codes(strict.Diagnostics()), fieldsOf(strict.Changes(), "a"))
	}
	for extra, code := range map[string]string{
		"    discovery:\n      verification_status: verified\n      verified_by: kari\n": "draft_discovery_kept:a",
		marker("someday"): "sync_review_marker_unknown:a",
		"    triggers: &shared [one]\n    x-more: *shared\n": "sync_not_editable:a",
	} {
		p := tuning(t, head+unit("a", "a.md", extra), newFields[:strings.Index(newFields, "    depends_on")])
		if !strings.HasPrefix(codes(p.Diagnostics()), code) || len(p.Left()) != 1 || len(p.Changes()) != 0 {
			t.Errorf("%s: %s, %d changes", code, codes(p.Diagnostics()), len(p.Changes()))
		}
	}
}
