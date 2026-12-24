package sync_test

import (
	"context"
	"strings"
	"testing"

	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/sync"
	"github.com/descoped/dkcp/validate"
)

func summaryOf(t *testing.T, source, text string) []byte {
	t.Helper()
	digest, err := integrity.Sum(integrity.SHA256, []byte(source))
	if err != nil {
		t.Fatal(err)
	}
	return sync.SummaryFile(digest, text)
}

func summarized(t *testing.T, src string, summaries ...sync.Summarized) *sync.Plan {
	t.Helper()
	p, err := sync.NewSummaries([]byte(src), now, summaries)
	if err != nil {
		t.Fatalf("no plan: %v", err)
	}
	return p
}

// Rule: a new summary is a unit at the end of the list, marked as a draft,
// with every limit of the unit it summarizes and none of its grants. A sync
// and the validator have nothing to say about the result.
func TestNewSummary(t *testing.T) {
	const limits = "    sensitivity: confidential\n    access: authenticated\n    authority: {read: requires_approval, summarize: allowed}\n    x-own-limit: [1, \"2\", {deep: true}]\n"
	src := head + unit("a", "a.md", limits+"    triggers: [t]\n"+hash("a\n")+"    hints: {size_bytes: 2, token_estimate: 1, token_estimate_method: estimated}\n") +
		"hints:\n  total_token_estimate: 1\n  unit_count: 1\n"
	content := summaryOf(t, "a\n", "It says a.")
	root, _ := tree{"a.md": "a\n", ".kcp/summaries/a.md": string(content)}.build(t)
	p := summarized(t, src, sync.Summarized{Content: content})
	out := apply(t, p)
	m := parse(t, out)
	units := m.Units.Value()
	if len(units) != 2 || len(p.Diagnostics()) != 0 {
		t.Fatalf("%d units, %s\n%s", len(units), codes(p.Diagnostics()), out)
	}
	was, now2 := units[0], units[1]
	if now2.ID.Value() != "a-summary" || now2.Path.Value() != ".kcp/summaries/a.md" || now2.Hints.Value().SummaryOf.Value() != "a" ||
		was.Hints.Value().SummaryUnit.Value() != "a-summary" || !was.Hints.Value().SummaryAvailable.Value() {
		t.Errorf("got\n%s", out)
	}
	if text, _ := sync.Marker(&now2); text != sync.ReviewDraft || now2.Discovery.Value().Source.Value() != sync.DraftSource {
		t.Errorf("the summary is not marked:\n%s", out)
	}
	if !now2.Triggers.IsAbsent() || !now2.Validated.IsAbsent() {
		t.Errorf("the summary took a trigger or a confirmation over:\n%s", out)
	}
	if now2.Sensitivity.Value() != "confidential" || now2.Access.Value() != "authenticated" || !m.LoadLimits(&now2).NeedsApproval || now2.Extra["x-own-limit"] == nil {
		t.Errorf("the summary lost a limit:\n%s", out)
	}
	for _, d := range validate.Validate(m, validate.Options{Now: now, Root: root}) {
		if strings.Contains(string(d.Code), "summary") || strings.Contains(string(d.Code), "hash") {
			t.Errorf("the validator: %s", d)
		}
	}
	synced, err := sync.NewPlan(context.Background(), []byte(out), sync.Options{Root: root, Now: now})
	if err != nil || len(synced.Changes()) != 0 {
		t.Errorf("a sync finds more to do: %v\n%s", err, lines(synced.Changes()))
	}
}

// Rule: the summary of content that changed takes the place of the old one.
// A summary that a person had confirmed is then marked again.
func TestRefreshedSummary(t *testing.T) {
	first := apply(t, summarized(t, head+unit("a", "a.md", ""), sync.Summarized{Content: summaryOf(t, "a\n", "Old.")}))
	confirmed := strings.Replace(strings.Replace(first, marker("draft"), "", 1), draftDiscovery, "", 1)
	for name, src := range map[string]string{"draft": first, "confirmed": confirmed} {
		p := summarized(t, src, sync.Summarized{Content: summaryOf(t, "b\n", "New and longer.")})
		out := apply(t, p)
		if n := len(parse(t, out).Units.Value()); n != 2 || !strings.HasPrefix(fieldsOf(p.Changes(), "a-summary"), "content_hash hints.size_bytes") || fieldsOf(p.Changes(), "a") != "" {
			t.Errorf("%s: %d units\n%s", name, n, lines(p.Changes()))
		}
		if marked := strings.Contains(out, marker("changed")); marked != (name == "confirmed") {
			t.Errorf("%s: marker:\n%s", name, out)
		}
	}
}

// Rule: where the summary would take the place of something else, or would
// be more open than its document, the unit is left.
func TestSummaryLeavesAUnit(t *testing.T) {
	content := summaryOf(t, "a\n", "Text.")
	written := apply(t, summarized(t, head+unit("a", "a.md", "    sensitivity: internal\n"), sync.Summarized{Content: content}))
	for _, tc := range []struct{ name, src, code string }{
		{"a skill", head + unit("a", "a.md", "    kind: skill\n"), "summary_not_supported"},
		{"a summary", head + unit("a", "a.md", "    hints: {summary_of: b}\n"), "summary_not_supported"},
		{"no intent", strings.Replace(head+unit("a", "a.md", ""), "intent: ", "x-was: ", 1), "summary_not_supported"},
		{"another summary", head + unit("a", "a.md", "    hints: {summary_unit: b}\n"), "summary_unit_conflict"},
		{"the id is taken", head + unit("a", "a.md", "") + unit("a-summary", "b.md", ""), "summary_unit_conflict"},
		{"the path is taken", head + unit("a", "a.md", "") + unit("b", ".kcp/summaries/a.md", ""), "summary_unit_conflict"},
		{"the unit was limited since", strings.Replace(written, "sensitivity: internal", "sensitivity: restricted", 1), "summary_limits_differ"},
		{"a limit was added since", strings.Replace(written, "    sensitivity: internal\n", "    sensitivity: internal\n    access: restricted\n", 1), "summary_limits_differ"},
		{"a tag", head + unit("a", "a.md", "    x-own: !!str 5\n"), "sync_not_editable"},
	} {
		p := summarized(t, tc.src, sync.Summarized{Content: content})
		if !strings.HasPrefix(codes(p.Diagnostics()), tc.code+":") || len(p.Changes()) != 0 || len(p.Left()) != 1 {
			t.Errorf("%s: %s\n%s", tc.name, codes(p.Diagnostics()), lines(p.Changes()))
		}
	}
}

// Rule: two summaries of one run are two units.
func TestTwoSummaries(t *testing.T) {
	src := head + unit("a", "a.md", "") + unit("b", "b.md", "")
	out := apply(t, summarized(t, src, sync.Summarized{Unit: 1, Content: summaryOf(t, "b\n", "B.")}, sync.Summarized{Content: summaryOf(t, "a\n", "A.")}))
	units := parse(t, out).Units.Value()
	if len(units) != 4 || units[2].ID.Value() != "b-summary" || units[3].ID.Value() != "a-summary" {
		t.Errorf("got\n%s", out)
	}
}

// Rule: only a file that SummaryFile wrote names a source.
func TestSummarySource(t *testing.T) {
	content := summaryOf(t, "a\n", "Text.")
	if digest, ok := sync.SummarySource(content); !ok || digest.Value != sum("a\n") {
		t.Errorf("%v %v", digest, ok)
	}
	for _, other := range []string{"", "# A page\n", "<!-- dkcp summary of sha256:12 -->\n", strings.TrimSuffix(strings.SplitN(string(content), "\n", 2)[0], "-->")} {
		if _, ok := sync.SummarySource([]byte(other)); ok {
			t.Errorf("%q is taken for a summary", other)
		}
	}
	for _, id := range []string{"", "a/b", "../a", "con"} {
		if path, ok := sync.SummaryPath(id); ok {
			t.Errorf("%q gives %s", id, path)
		}
	}
}
