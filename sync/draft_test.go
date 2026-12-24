package sync_test

import (
	"strings"
	"testing"

	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/sync"
)

// drafted reads the fields of a draft as package author gives them: from the
// YAML of a unit.
func drafted(t *testing.T, fields string) manifest.Unit {
	t.Helper()
	return parse(t, head+"  - id: x\n    path: x.md\n"+fields).Units.Value()[0]
}

const newFields = "    intent: \"How is a released?\"\n    scope: module\n    audience: [agent]\n    triggers: [release, \"a, b\"]\n    not_for: [billing]\n    depends_on: [b]\n    kind: policy\n"

func drafting(t *testing.T, src string, drafts ...sync.Drafted) *sync.Plan {
	t.Helper()
	p, err := sync.NewDrafting([]byte(src), now, drafts)
	if err != nil {
		t.Fatalf("no plan: %v", err)
	}
	return p
}

// Rule: a draft replaces the seven fields, adds the block that says a model
// wrote them and the marker, and changes no other line. Accepting the unit
// then takes both out again.
func TestDraftUnit(t *testing.T) {
	root, _ := tree{"a.md": "a\n", "b.md": "b\n"}.build(t)
	other := unit("b", "b.md", marker("scaffold")+"    # a comment\n")
	src := head + unit("a", "a.md", "    sensitivity: internal # stays\n"+hash("a\n")+marker("scaffold")) + other
	p := drafting(t, src, sync.Drafted{Unit: 0, Fields: drafted(t, newFields)})
	out := apply(t, p)
	want := strings.Replace(head, "2026-01-01", "2026-12-24", 1) +
		"  - id: a\n    path: a.md\n    intent: \"How is a released?\"\n    scope: module\n    audience: [agent]\n    validated: \"2026-01-01\"\n" +
		"    sensitivity: internal # stays\n" + hash("a\n") + marker("draft") +
		"    depends_on:\n      - b\n    triggers:\n      - release\n      - a, b\n    not_for:\n      - billing\n    kind: policy\n" + draftDiscovery + other
	if out != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
	if got := lines(p.Changes()); !strings.Contains(got, `a triggers "" -> "[\"release\",\"a, b\"]" (drafted)`) || !strings.Contains(got, `a discovery "" -> "llm_inference" (drafted)`) {
		t.Errorf("changes:\n%s", got)
	}
	if again := drafting(t, out, sync.Drafted{Unit: 0, Fields: drafted(t, newFields)}); len(again.Changes()) != 0 {
		t.Errorf("a second run changes\n%s", lines(again.Changes()))
	}
	final, _ := accepted(t, root, out, sync.AcceptOptions{Units: []string{"a"}})
	if strings.Contains(final, "llm_inference") || strings.Contains(final, "x-dkcp-review: draft") {
		t.Errorf("an accepted draft keeps its marks:\n%s", final)
	}
}

// Rule: a draft that says what an accepted unit says already is no change, so
// the unit needs no second review. A unit that nobody has reviewed is marked.
func TestDraftOfAnAcceptedUnitThatChangesNothing(t *testing.T) {
	fields := "    kind: policy\n    depends_on: [b]\n    triggers: [release]\n"
	same := "    intent: \"What is a?\"\n    scope: global\n    audience: [agent]\n" + fields
	for _, tc := range []struct {
		name, extra string
		changes     bool
	}{{"accepted", "", false}, {"not reviewed", marker("scaffold"), true}} {
		src := head + strings.Replace(unit("a", "a.md", fields+tc.extra), "intent: a", "intent: \"What is a?\"", 1) + unit("b", "b.md", "")
		if !strings.Contains(src, "What is a?") {
			t.Fatalf("the unit has another intent:\n%s", src)
		}
		p := drafting(t, src, sync.Drafted{Fields: drafted(t, same)})
		if got := len(p.Changes()) != 0; got != tc.changes {
			t.Errorf("%s: changes\n%s", tc.name, lines(p.Changes()))
		}
	}
}

// Rule: a list that the draft leaves empty is removed.
func TestDraftRemovesAnEmptyList(t *testing.T) {
	src := head + unit("a", "a.md", "    triggers: [old]\n    not_for: [older]\n")
	out := apply(t, drafting(t, src, sync.Drafted{Fields: drafted(t, "    intent: \"What is a?\"\n    scope: global\n    audience: [agent]\n")}))
	if strings.Contains(out, "old") {
		t.Errorf("got\n%s", out)
	}
}

// Rule: what a model wrote and nobody confirmed never opens a unit.
func TestDraftNeverOpensAUnit(t *testing.T) {
	const draft = "    intent: \"New?\"\n    scope: global\n    audience: [human, agent]\n    not_for: [new]\n    kind: knowledge\n"
	for _, tc := range []struct{ name, src, keeps, codes string }{
		{"an audience with one more reader", strings.Replace(unit("a", "a.md", ""), "[agent]", "[human]", 1), "audience: [human]\n", "draft_field_kept:a"},
		{"a kind that is not a document", unit("a", "a.md", "    kind: service\n"), "kind: service\n", "draft_field_kept:a draft_field_kept:a"},
		{"a kind nobody knows", unit("a", "a.md", "    kind: gadget\n"), "kind: gadget\n", "draft_field_kept:a draft_field_kept:a"},
		{"an entry of a strict not_for", unit("a", "a.md", "    not_for: [secrets]\n    not_for_strict: true\n"), "not_for: [secrets]\n", "draft_field_kept:a draft_field_kept:a"},
	} {
		p := drafting(t, head+tc.src, sync.Drafted{Fields: drafted(t, draft)})
		out := apply(t, p)
		if !strings.Contains(out, tc.keeps) || !strings.Contains(out, "New?") || codes(p.Diagnostics()) != tc.codes {
			t.Errorf("%s: %s\n%s", tc.name, codes(p.Diagnostics()), out)
		}
	}
	// To name fewer readers is no opening, and the three kinds of document
	// replace one another.
	src := head + strings.Replace(unit("a", "a.md", "    kind: schema\n"), "[agent]", "[human, agent]", 1)
	out := apply(t, drafting(t, src, sync.Drafted{Fields: drafted(t, strings.Replace(draft, "[human, agent]", "[human]", 1))}))
	if !strings.Contains(out, "audience: [human]\n") || !strings.Contains(out, "kind: knowledge\n") {
		t.Errorf("got\n%s", out)
	}
}

// Rule: a unit whose trust somebody described, whose marker is not known or
// that cannot be edited exactly is left whole, and the others are drafted.
func TestDraftLeavesAUnit(t *testing.T) {
	fields := drafted(t, newFields)
	for _, tc := range []struct{ name, extra, rootExtra, code string }{
		{"discovery of a person", "    discovery:\n      verification_status: verified\n      verified_by: kari\n", "", "draft_discovery_kept:a"},
		{"a draft somebody changed", strings.Replace(draftDiscovery, "0.6", "0.9", 1), "", "draft_discovery_kept:a"},
		{"withdrawn by the root", "", "discovery:\n  verification_status: deprecated\n", "draft_discovery_kept:a"},
		{"a marker of another tool", marker("someday"), "", "sync_review_marker_unknown:a"},
		{"behind an anchor", "    triggers: &shared [one]\n", "x-more: *shared\n", "sync_not_editable:a"},
	} {
		src := head + unit("a", "a.md", tc.extra) + unit("b", "b.md", "") + tc.rootExtra
		p := drafting(t, src, sync.Drafted{Fields: fields}, sync.Drafted{Unit: 1, Fields: drafted(t, strings.Replace(newFields, "[b]", "[]", 1))})
		if codes(p.Diagnostics()) != tc.code && !strings.HasPrefix(codes(p.Diagnostics()), tc.code+" ") || len(p.Left()) == 0 || p.Left()[0] != 0 {
			t.Errorf("%s: %s, left %v", tc.name, codes(p.Diagnostics()), p.Left())
		}
		if got := fieldsOf(p.Changes(), "a"); got != "" {
			t.Errorf("%s: changes %s", tc.name, got)
		}
		if tc.rootExtra == "" && fieldsOf(p.Changes(), "b") == "" {
			t.Errorf("%s: the other unit was not drafted", tc.name)
		}
	}
}
