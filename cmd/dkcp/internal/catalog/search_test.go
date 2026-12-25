package catalog

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/cmd/dkcp/internal/terms"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
)

func refs(ids ...string) []mcpserver.UnitRef {
	var out []mcpserver.UnitRef
	for _, id := range ids {
		out = append(out, mcpserver.UnitRef{Unit: id})
	}
	return out
}

// TestScorer: a question is matched by the guarded scorer and explicit terms
// by the baseline, unless the operator chose one for both.
func TestScorer(t *testing.T) {
	dir := writeTree(t, map[string]string{"knowledge.yaml": head + unitYAML("doc", "doc.md")})
	for scorer, want := range map[string][2]string{
		"":                   {query.ScorerGuarded, query.ScorerBaseline},
		terms.ScorerAuto:     {query.ScorerGuarded, query.ScorerBaseline},
		query.ScorerBaseline: {query.ScorerBaseline, query.ScorerBaseline},
		query.ScorerGuarded:  {query.ScorerGuarded, query.ScorerGuarded},
	} {
		opts := options()
		opts.Scorer = scorer
		c := open(t, dir, opts)
		for i, req := range []mcpserver.SearchRequest{{Query: "a handbook?"}, {Terms: []string{"handbook"}, Query: "ignored"}} {
			req.Now, req.Candidates = testNow, refs("doc")
			resp, err := c.Search(context.Background(), req)
			if err != nil || resp.Scoring != want[i] || len(resp.Results) != 1 {
				t.Errorf("scorer %q, request %d: %+v, %v; want %s", scorer, i, resp, err, want[i])
			}
		}
	}
}

// TestSearchErrorsHaveTheEngineCode: a request the engine refuses reaches the
// server as an *mcpserver.Error, and a request that is accepted as no error
// at all, not as a nil pointer in an error.
func TestSearchErrorsHaveTheEngineCode(t *testing.T) {
	c := open(t, writeTree(t, map[string]string{"knowledge.yaml": head + unitYAML("doc", "doc.md")}), options())
	minus := -1
	for code, req := range map[string]mcpserver.SearchRequest{
		"":                              {Query: "handbook"},
		terms.CodeNoSearchTerm:          {Query: "?!"},
		query.CodeQuestionTooLong:       {Query: strings.Repeat("x", query.MaxQuestionBytes+1)},
		query.CodeTooManyTerms:          {Terms: strings.Fields(strings.Repeat("a ", query.MaxTerms+1))},
		query.CodeAsOfInvalid:           {AsOf: "June"},
		query.CodeBudgetNegative:        {MaxTokenBudget: &minus},
		query.CodeLimitNegative:         {Limit: &minus},
		query.CodeSensitivityMaxUnknown: {SensitivityMax: "top"},
	} {
		req.Now, req.Candidates = testNow, refs("doc")
		_, err := c.Search(context.Background(), req)
		var coded *mcpserver.Error
		switch {
		case code == "" && err != nil:
			t.Errorf("a good request: %v", err)
		case code != "" && (!errors.As(err, &coded) || coded.Code != code):
			t.Errorf("%v, want %s", err, code)
		}
	}
}

// TestQueryWarningsReachTheClient compares the warnings of the query engine
// with those in the answer of the server: every one, with its code, unit and
// field. A hidden unit that would cause each of them stands first in the
// manifest, and nothing in the answer tells of it.
func TestQueryWarningsReachTheClient(t *testing.T) {
	unreadable := []string{"triggers: [billing]", "not_for: billing", "not_for_strict: maybe", "deprecated: maybe", "kind: [knowledge]",
		"depends_on: doc", "temporal: {valid_from: [x], superseded_by: [x]}"}
	visible := unitYAML("one", "one.md", "temporal: {superseded_by: two}") + unitYAML("two", "two.md", "temporal: {superseded_by: one}") +
		unitYAML("bad", "bad.md", unreadable...) + unitYAML("bad-too", "bad.md", unreadable...) +
		unitYAML("free", "free.md", "triggers: [billing]") +
		unitYAML("doc", "doc.md", "not_for: [\"billing\"]", "triggers: [billing]", "hints: {token_estimate: 5}")
	hidden := unitYAML("m-"+marker, "m.md", append(unreadable, "audience: [human]")...) +
		unitYAML("n-"+marker, "n.md", "audience: [human]", "triggers: [billing]", "temporal: {superseded_by: n-"+marker+"}")
	root := "not_for: [\"billing questions\"]\n" + head
	// These fields do not validate; the engine warns of them all the same.
	opts := options()
	opts.unchecked = true
	with := open(t, writeTree(t, map[string]string{"knowledge.yaml": root + hidden + visible}), opts)
	without := open(t, writeTree(t, map[string]string{"knowledge.yaml": root + visible}), opts)
	cs := overMemory(t, newServer(t, with, mcpserver.Config{AgentOnly: true}))

	words, refused := query.SplitQuestion("billing questions")
	if refused != nil {
		t.Fatal(refused)
	}
	budget, yes := int64(1000), true
	found := map[string]bool{}
	for name, req := range map[string]query.Request{
		"plain":    {},
		"budget":   {MaxTokenBudget: &budget},
		"scope":    {Scope: "global"},
		"temporal": {IncludeAllTemporal: yes},
	} {
		req.Terms, req.Scorer, req.Now = words, query.ScorerGuarded, testNow
		args := map[string]any{"query": "billing questions"}
		if req.MaxTokenBudget != nil {
			args["max_token_budget"] = budget
		}
		if req.Scope != "" {
			args["scope"] = req.Scope
		}
		if req.IncludeAllTemporal {
			args["include_all_temporal"] = true
		}
		var want []string
		for _, w := range query.NewIndex(without.model).Run(req).Warnings {
			found[string(w.Code)] = true
			want = append(want, string(w.Code)+" "+w.Unit+" "+fieldOf(w.Path))
		}
		var out mcpserver.SearchOutput
		call(t, cs, mcpserver.ToolSearch, args, &out)
		var got []string
		for _, w := range out.Warnings {
			if w.Code != mcpserver.WarnTemporalFilterBypassed {
				got = append(got, w.Code+" "+w.UnitID+" "+w.Field)
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: the server warns\n%q, the engine\n%q", name, got, want)
		}
		if text := fmt.Sprintf("%+v", out); strings.Contains(text, marker) {
			t.Errorf("%s: the answer names the hidden unit: %s", name, text)
		}
		// The caution of a soft not_for match is checked against the unit's own
		// list, which the catalog has to give.
		i := slices.IndexFunc(out.Results, func(h mcpserver.SearchHit) bool { return h.ID == "doc" })
		if i < 0 || out.Results[i].Caution == nil || *out.Results[i].Caution != "not_for match: 'billing'" {
			t.Errorf("%s: doc has no caution: %+v", name, out.Results)
		}
	}
	for _, code := range []diag.Code{diag.ManifestNotForMatch, diag.TemporalSupersededCycle, diag.WrongType, diag.NotForUnreadable,
		diag.ValidityUnreadable, diag.BudgetEstimateMissing} {
		if !found[string(code)] {
			t.Errorf("no request of the test makes the engine warn %s", code)
		}
	}
}

// TestSearchPassesEveryField has one request for each field of the request
// that changes the answer.
func TestSearchPassesEveryField(t *testing.T) {
	c := open(t, writeTree(t, map[string]string{"knowledge.yaml": head +
		unitYAML("big", "big.md", "triggers: [topic, topics]", "hints: {token_estimate: 900, summary_unit: small}", "depends_on: [base]") +
		unitYAML("small", "small.md", "hints: {token_estimate: 10, summary_of: big}") +
		unitYAML("base", "base.md", "triggers: [topic]", "hints: {token_estimate: 20}") +
		unitYAML("old", "old.md", "triggers: [topic]", "deprecated: true") +
		unitYAML("later", "later.md", "triggers: [topic]", "temporal: {valid_from: \"2027-01-01\"}") +
		unitYAML("needs", "needs.md", "triggers: [topic]", "requires_capabilities: [shell]") +
		unitYAML("open", "open.md", "triggers: [topic]", "sensitivity: public", "audience: [human]") +
		unitYAML("nick", "nick.md", "triggers: [other]", "aliases: [topical]", "not_for: [\"a topic of others\"]"),
	}), options())
	all := refs("big", "small", "base", "old", "later", "needs", "open", "nick")
	zero, one, budget := 0, 1, 100
	base := mcpserver.SearchRequest{Query: "topic", ExcludeDeprecated: true, IncludeSummaries: true, Limit: &zero, Now: testNow, Candidates: all}
	tests := []struct {
		name string
		edit func(*mcpserver.SearchRequest)
		want []string
	}{
		{"nothing else", func(*mcpserver.SearchRequest) {}, []string{"big", "base", "needs", "open", "nick"}},
		{"limit", func(r *mcpserver.SearchRequest) { r.Limit = &one }, []string{"big"}},
		{"deprecated", func(r *mcpserver.SearchRequest) { r.ExcludeDeprecated = false }, []string{"big", "base", "old", "needs", "open", "nick"}},
		{"as_of", func(r *mcpserver.SearchRequest) { r.AsOf = "2027-02-01" }, []string{"big", "base", "later", "needs", "open", "nick"}},
		{"include_all_temporal", func(r *mcpserver.SearchRequest) { r.IncludeAllTemporal = true }, []string{"big", "base", "later", "needs", "open", "nick"}},
		{"capabilities", func(r *mcpserver.SearchRequest) { r.HasCapabilities = []string{} }, []string{"big", "base", "open", "nick"}},
		{"audience", func(r *mcpserver.SearchRequest) { r.Audience = "human" }, []string{"open"}},
		{"sensitivity", func(r *mcpserver.SearchRequest) { r.SensitivityMax = "public" }, []string{"open"}},
		{"budget", func(r *mcpserver.SearchRequest) { r.MaxTokenBudget = &budget; r.Limit = nil }, []string{"small", "base", "needs", "open", "nick"}},
		{"candidates", func(r *mcpserver.SearchRequest) { r.Candidates = refs("open", "base") }, []string{"base", "open"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := base
			tt.edit(&req)
			resp, err := c.Search(context.Background(), req)
			var got []string
			for _, r := range resp.Results {
				got = append(got, r.Ref.Unit)
				if r.Ref.Unit == "nick" && (r.MatchedAlias != "topical" || r.Caution == "") {
					t.Errorf("nick: %+v", r)
				}
				if tt.name == "budget" && r.Ref.Unit == "small" && r.SubstitutedFor != "big" {
					t.Errorf("small: %+v", r)
				}
			}
			if err != nil || !reflect.DeepEqual(got, tt.want) {
				t.Errorf("%v, %v; want %v", got, err, tt.want)
			}
			if tt.name == "nothing else" && !reflect.DeepEqual(resp.LoadOrder[:2], refs("base", "big")) {
				t.Errorf("load order %v", resp.LoadOrder)
			}
			if resp.BudgetInexact != (tt.name == "budget") {
				t.Errorf("budget inexact: %v", resp.BudgetInexact)
			}
		})
	}
}

// TestSearchAnswersAsQueryDoes: search_knowledge gives the results, the
// exclusions with their codes and the load order that the query engine, and so
// dkcp query, gives for the same request on the same manifest. Units that the
// operator hides are left out of that manifest, and of nothing else: a hidden
// successor supersedes nothing.
func TestSearchAnswersAsQueryDoes(t *testing.T) {
	const human, agent = "audience: [human]", "audience: [agent, human]"
	type part struct{ id, text string }
	unit := func(id string, extra ...string) part { return part{id, unitYAML(id, id+".md", extra...)} }
	parts := []part{
		// The middle of the chain is deprecated.
		unit("v1", "temporal: {superseded_by: v2}"),
		unit("v2", "deprecated: true", "temporal: {superseded_by: v3}"),
		unit("v3"),
		// The successor is outside its window today, or its predecessor is.
		unit("early", "temporal: {superseded_by: later}"),
		unit("later", "temporal: {valid_from: \"2026-09-01\"}"),
		unit("ended", "temporal: {valid_until: \"2026-03-01\", superseded_by: ending}"),
		unit("ending", "deprecated: true", "temporal: {valid_until: \"2026-07-01\"}"),
		// The successor is left out by a filter of the request.
		unit("for-all", agent, "temporal: {superseded_by: for-people}"),
		unit("for-people", human),
		unit("open", "sensitivity: public", "temporal: {superseded_by: secret}"),
		unit("secret", "sensitivity: confidential", "deprecated: true"),
		unit("plain", "temporal: {superseded_by: needs}"),
		unit("needs", "requires_capabilities: [tool:x]", "depends_on: [v3]"),
		// A deprecated unit with no part in a chain, and a long one with a
		// deprecated summary.
		unit("old", "deprecated: true"),
		unit("long", "hints: {token_estimate: 5000, summary_unit: short}"),
		unit("short", "deprecated: true", "hints: {token_estimate: 10}"),
	}
	files := map[string]string{"knowledge.yaml": head}
	for _, p := range parts {
		files["knowledge.yaml"] += p.text
		files[p.id+".md"] = p.id
	}
	c := open(t, writeTree(t, files), options())
	no, budget, limit := false, 100, 3
	budget64 := int64(budget)
	for _, server := range []struct {
		name   string
		cfg    mcpserver.Config
		hidden []string
	}{
		{"nothing hidden", mcpserver.Config{}, nil},
		{"no deprecated units", mcpserver.Config{NoDeprecated: true}, []string{"v2", "ending", "secret", "old", "short"}},
		{"units for agents only", mcpserver.Config{AgentOnly: true}, []string{"for-people"}},
	} {
		text := head
		for _, p := range parts {
			if !slices.Contains(server.hidden, p.id) {
				text += p.text
			}
		}
		m, _ := manifest.Parse([]byte(text), document.Limits{})
		cs := overMemory(t, newServer(t, c, server.cfg))
		for _, tc := range []struct {
			name string
			args map[string]any
			req  query.Request
		}{
			{"the defaults", map[string]any{}, query.Request{}},
			{"with deprecated units", map[string]any{"exclude_deprecated": false}, query.Request{ExcludeDeprecated: &no}},
			{"a later date", map[string]any{"as_of": "2026-10-01"}, query.Request{AsOf: "2026-10-01"}},
			{"an earlier date", map[string]any{"as_of": "2026-02-01"}, query.Request{AsOf: "2026-02-01"}},
			{"an instant", map[string]any{"as_of": "2026-09-01T00:00:00Z"}, query.Request{AsOf: "2026-09-01T00:00:00Z"}},
			{"every window", map[string]any{"include_all_temporal": true}, query.Request{IncludeAllTemporal: true}},
			{"an audience", map[string]any{"audience": "agent"}, query.Request{Audience: "agent"}},
			{"a sensitivity ceiling", map[string]any{"sensitivity_max": "public"}, query.Request{SensitivityMax: "public"}},
			{"no capability", map[string]any{"has_capabilities": []string{}}, query.Request{HasCapabilities: []string{}}},
			{"a budget", map[string]any{"max_token_budget": budget}, query.Request{MaxTokenBudget: &budget64}},
			{"a limit", map[string]any{"limit": limit}, query.Request{Limit: &limit}},
		} {
			tc.args["terms"], tc.req.Terms, tc.req.Now = []string{"handbook"}, []string{"handbook"}, testNow
			want := query.Run(m, tc.req)
			if want.Error != nil {
				t.Fatal(want.Error)
			}
			var ids, left, gotLeft []string
			for _, r := range want.Results {
				ids = append(ids, r.UnitID)
			}
			for _, x := range want.Excluded {
				left = append(left, x.UnitID+": "+x.Code)
			}
			got := search(t, cs, tc.args)
			for _, x := range got.Excluded {
				gotLeft = append(gotLeft, x.UnitID+": "+x.Code)
			}
			if !slices.Equal(hitIDs(got), ids) || !slices.Equal(gotLeft, left) || !slices.Equal(got.LoadOrder, want.LoadOrder) {
				t.Errorf("%s, %s:\n got %v, excluded %v, load order %v\nwant %v, excluded %v, load order %v",
					server.name, tc.name, hitIDs(got), gotLeft, got.LoadOrder, ids, left, want.LoadOrder)
			}
		}
	}
}

// TestIndexCacheIsBounded: any number of candidate sets keeps a few indexes.
func TestIndexCacheIsBounded(t *testing.T) {
	text := head
	for i := range 40 {
		text += unitYAML(fmt.Sprintf("u%d", i), "x.md")
	}
	c := open(t, writeTree(t, map[string]string{"knowledge.yaml": text}), options())
	for i := range 40 {
		id := fmt.Sprintf("u%d", i)
		resp, err := c.Search(context.Background(), mcpserver.SearchRequest{Now: testNow, Candidates: refs(id)})
		if err != nil || len(resp.Results) != 1 || resp.Results[0].Ref.Unit != id {
			t.Fatalf("%s: %+v, %v", id, resp, err)
		}
	}
	if n := len(c.indexes.byKey); n != maxIndexes || len(c.indexes.order) != maxIndexes {
		t.Errorf("%d indexes kept, want %d", n, maxIndexes)
	}
}

// TestUnitFields: the restrictive reading of the fields the server's gate
// decides on, and the type of the content.
func TestUnitFields(t *testing.T) {
	c := open(t, writeTree(t, map[string]string{"knowledge.yaml": "compliance: {sensitivity: internal}\n" + head +
		unitYAML("plain", "a.md", "aliases: [first, dated]") +
		unitYAML("dated", "a.yaml", "temporal: {valid_from: \"2026-01-01\", valid_until: \"2026-12-31\", superseded_by: plain}", "sensitivity: public") +
		unitYAML("typed", "a.md", "content_type: \"application/vnd.oai.openapi+yaml;version=3.1\"", "format: json", "access: restricted") +
		unitYAML("formatted", "a.bin", "format: csv", "hints: {token_estimate: 7}"),
	}), options())
	units, err := c.Units(context.Background(), "")
	if err != nil || len(units) != 4 {
		t.Fatalf("%d units, %v", len(units), err)
	}
	plain, dated, typed, formatted := units[0], units[1], units[2], units[3]
	if !reflect.DeepEqual(plain.Aliases, []string{"first"}) || plain.Sensitivity != "internal" || plain.Temporal != nil || plain.MIMEType != "text/markdown" {
		t.Errorf("plain: %+v", plain)
	}
	if w := dated.Temporal; w == nil || w.Invalid || w.SupersededBy != "plain" ||
		w.NotBefore.Format("2006-01-02T15:04") != "2026-01-01T00:00" || w.NotAfter.Format("2006-01-02T15:04") != "2026-12-31T23:59" ||
		dated.Sensitivity != "public" || dated.MIMEType != "application/yaml" {
		t.Errorf("dated: %+v %+v", dated, dated.Temporal)
	}
	if typed.MIMEType != "application/vnd.oai.openapi+yaml" || typed.Access != "restricted" {
		t.Errorf("typed: %+v", typed)
	}
	if formatted.MIMEType != "text/csv" || formatted.TokenEstimate == nil || *formatted.TokenEstimate != 7 {
		t.Errorf("formatted: %+v", formatted)
	}
	if _, err := c.Units(context.Background(), "other"); err == nil {
		t.Error("units of another manifest")
	}
}

// TestAudienceOfOneMeaning: the gate reads the audience as the query does, so
// a search for operator finds the unit for devops, and the other way round
// (finding E15).
func TestAudienceOfOneMeaning(t *testing.T) {
	c := open(t, writeTree(t, map[string]string{"knowledge.yaml": head +
		unitYAML("runbook", "a.md", "audience: [devops]") +
		unitYAML("console", "a.md", "audience: [operator]") +
		unitYAML("guide", "a.md", "audience: [human]")}), options())
	cs := overMemory(t, newServer(t, c, mcpserver.Config{}))
	for _, audience := range []string{"operator", "devops"} {
		got := hitIDs(search(t, cs, map[string]any{"terms": []string{"handbook"}, "audience": audience}))
		slices.Sort(got)
		if !slices.Equal(got, []string{"console", "runbook"}) {
			t.Errorf("audience %s: %v", audience, got)
		}
	}
}

// TestSearchEstimatesOmittedFields: a token budget over a manifest that omits
// the computed fields counts the sizes of the files.
func TestSearchEstimatesOmittedFields(t *testing.T) {
	budget := 10
	for field, want := range map[string]int{"x-dkcp-computed: omit\n": 1, "": 2} {
		dir := writeTree(t, map[string]string{
			"knowledge.yaml": strings.Replace(head, "units:", field+"units:", 1) + unitYAML("large", "large.md") + unitYAML("small", "small.md"),
			"large.md":       strings.Repeat("x", 400), "small.md": "x",
		})
		resp, err := open(t, dir, options()).Search(context.Background(), mcpserver.SearchRequest{Query: "handbook", Now: testNow, Candidates: refs("large", "small"), MaxTokenBudget: &budget})
		if err != nil || len(resp.Results) != want {
			t.Errorf("%q: %d results, want %d, %v", field, len(resp.Results), want, err)
		}
	}
}
