package sync_test

import (
	"context"
	"strconv"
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
	const limits = "    sensitivity: confidential\n    access: authenticated\n    authority: {read: requires_approval, summarize: allowed}\n    authority_level: suggest\n    x-own-limit: [1, \"2\", {deep: true}]\n"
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
	if now2.Sensitivity.Value() != "confidential" || now2.Access.Value() != "authenticated" || !m.LoadLimits(&now2).NeedsApproval || now2.AuthorityLevel.Value() != "suggest" || now2.Extra["x-own-limit"] == nil {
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

// Rule: the summary of content that changed takes the place of the old one, and
// a text that a model wrote is a draft, also in the unit of a summary that a
// person had accepted or declared.
func TestRefreshedSummary(t *testing.T) {
	content := summaryOf(t, "b\n", "New and longer.")
	first := apply(t, summarized(t, head+unit("a", "a.md", ""), sync.Summarized{Content: summaryOf(t, "a\n", "Old.")}))
	accepted := strings.Replace(strings.Replace(first, marker("draft"), "", 1), draftDiscovery, "", 1)
	declared := func(hints string) string {
		return head + unit("a", "a.md", "    hints: {summary_available: true, summary_unit: a-summary}\n") +
			unit("a-summary", ".kcp/summaries/a.md", "    hints: {summary_of: a"+hints+"}\n")
	}
	for name, src := range map[string]string{
		"a draft":                 first,
		"accepted":                accepted,
		"changed since":           accepted + marker("changed"),
		"from a scaffold":         accepted + marker("scaffold"),
		"declared without a hash": declared(""),
		"declared with this size": declared(", size_bytes: " + strconv.Itoa(len(content))),
		"declared with a sha512":  strings.Replace(declared(""), "    hints: {summary_of", "    content_hash: {algorithm: sha512, value: \""+strings.Repeat("0", 128)+"\"}\n    hints: {summary_of", 1),
		"changed to this text":    strings.Replace(accepted, sumOfDeclared(t, first), sum(string(content)), 1) + marker("changed"),
	} {
		p := summarized(t, src, sync.Summarized{Content: content})
		out := apply(t, p)
		units := parse(t, out).Units.Value()
		if len(units) != 2 || len(p.Left()) != 0 || fieldsOf(p.Changes(), "a") != "" {
			t.Fatalf("%s: %d units, left %v\n%s", name, len(units), p.Left(), lines(p.Changes()))
		}
		s := units[1]
		if text, _ := sync.Marker(&s); text != sync.ReviewDraft || s.Discovery.Value().Source.Value() != sync.DraftSource || s.Discovery.Value().VerificationStatus.Value() != sync.DraftVerificationStatus {
			t.Errorf("%s: the text of a model is not a draft:\n%s", name, out)
		}
		hash := s.ContentHash.Value()
		if digest, err := integrity.Sum(integrity.Algorithm(hash.Algorithm.Value()), content); err != nil || digest.Value != hash.Value.Value() || s.Hints.Value().SizeBytes.Value() != int64(len(content)) {
			t.Errorf("%s: the unit describes other content:\n%s", name, out)
		}
		if again := summarized(t, out, sync.Summarized{Content: content}); len(again.Changes()) != 0 {
			t.Errorf("%s: a second run changes\n%s", name, lines(again.Changes()))
		}
	}
}

// Rule: a model that gives the text a person has accepted changes nothing, and
// the acceptance stays, with what the person said in discovery.
func TestSummaryThatWasAcceptedStays(t *testing.T) {
	content := summaryOf(t, "a\n", "Text.")
	first := apply(t, summarized(t, head+unit("a", "a.md", ""), sync.Summarized{Content: content}))
	accepted := strings.Replace(first, marker("draft"), "", 1)
	for name, discovery := range map[string]string{"no block": "", "of a person": "    discovery: {verification_status: verified, verified_by: kari}\n"} {
		p := summarized(t, strings.Replace(accepted, draftDiscovery, discovery, 1), sync.Summarized{Content: content})
		if len(p.Changes()) != 0 || len(p.Left()) != 0 || len(p.Diagnostics()) != 0 {
			t.Errorf("%s: %s\n%s", name, codes(p.Diagnostics()), lines(p.Changes()))
		}
	}
}

// Rule: when the unit of the summary cannot say what the new text is, the
// document is left and neither unit changes.
func TestSummaryThatCannotBeDescribedIsLeft(t *testing.T) {
	first := apply(t, summarized(t, head+unit("a", "a.md", ""), sync.Summarized{Content: summaryOf(t, "a\n", "Old.")}))
	accepted := strings.Replace(strings.Replace(first, marker("draft"), "", 1), draftDiscovery, "", 1)
	hash := accepted[strings.Index(accepted, "    content_hash:"):]
	hash = hash[:strings.Index(hash, "    hints:")]
	for _, tc := range []struct{ name, src, codes string }{
		{"a marker of somebody", accepted + marker("reviewed"), "sync_review_marker_unknown:a-summary"},
		{"a discovery of somebody", accepted + "    discovery: {verification_status: verified, verified_by: kari}\n", "draft_discovery_kept:a-summary"},
		{"withdrawn by the root", strings.Replace(accepted, "    path: a.md\n", "    path: a.md\n    discovery: {verification_status: observed}\n", 1) + "discovery: {verification_status: deprecated}\n", "draft_discovery_kept:a-summary"},
		{"a hash behind an alias", strings.Replace(accepted, hash, "    content_hash: *shared\n", 1) + "x-shared: 1\n", "sync_unit_skipped:a sync_not_editable:a-summary sync_unit_skipped:a-summary"},
		{"a marker with an anchor", strings.Replace(accepted, hash, "    x-dkcp-review: &none ~\n"+hash, 1) + "x-other: *none\n", "sync_not_editable:a-summary"},
	} {
		if strings.Contains(tc.src, "*shared") {
			tc.src = strings.Replace(tc.src, "units:\n", "x-hash: &shared {algorithm: sha256, value: \""+sum("old")+"\"}\nunits:\n", 1)
		}
		// The hints of the document are to be written too, so that a change that stays would show.
		tc.src = strings.Replace(tc.src, "summary_available: true, ", "", 1)
		p := summarized(t, tc.src, sync.Summarized{Content: summaryOf(t, "b\n", "New and longer.")})
		if got := codes(p.Diagnostics()); got != tc.codes || len(p.Changes()) != 0 || len(p.Left()) != 1 {
			t.Errorf("%s: %s, left %v\n%s", tc.name, got, p.Left(), lines(p.Changes()))
		}
	}
}

// sumOfDeclared returns the digest that the summary unit of a manifest declares.
func sumOfDeclared(t *testing.T, src string) string {
	t.Helper()
	return parse(t, src).Units.Value()[1].ContentHash.Value().Value.Value()
}

// Rule: where the summary would take the place of something else, or would
// be more open than its document, the unit is left.
func TestSummaryLeavesAUnit(t *testing.T) {
	content := summaryOf(t, "a\n", "Text.")
	written := apply(t, summarized(t, head+unit("a", "a.md", "    sensitivity: internal\n"), sync.Summarized{Content: content}))
	for _, tc := range []struct{ name, src, code string }{
		{"a skill", head + unit("a", "a.md", "    kind: skill\n"), "summary_not_supported"},
		{"a summary", head + unit("a", "a.md", "    hints: {summary_of: b}\n"), "summary_not_supported"},
		{"another summary", head + unit("a", "a.md", "    hints: {summary_unit: b}\n"), "summary_unit_conflict"},
		{"the id is taken", head + unit("a", "a.md", "") + unit("a-summary", "b.md", ""), "summary_unit_conflict"},
		{"the path is taken", head + unit("a", "a.md", "") + unit("b", ".kcp/summaries/a.md", ""), "summary_unit_conflict"},
		{"the unit was limited since", strings.Replace(written, "sensitivity: internal", "sensitivity: restricted", 1), "summary_limits_differ"},
		{"a limit was added since", strings.Replace(written, "    sensitivity: internal\n", "    sensitivity: internal\n    access: restricted\n", 1), "summary_limits_differ"},
		{"withdrawn", head + unit("a", "a.md", "    discovery: {verification_status: deprecated}\n"), "summary_not_supported"},
		{"withdrawn by the root", head + unit("a", "a.md", "") + "discovery: {verification_status: deprecated}\n", "summary_not_supported"},
		{"withdrawn since", strings.Replace(written, "    sensitivity: internal\n", "    sensitivity: internal\n    discovery: {verification_status: deprecated}\n", 1), "summary_not_supported"},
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
