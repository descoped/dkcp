package mcpserver

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/cmd/dkcp/internal/codes"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// answering is a catalog whose query engine gives the answer of the test.
type answering struct {
	*fakeCatalog
	answer func(req SearchRequest) (SearchResponse, error)
}

func (c *answering) Search(_ context.Context, req SearchRequest) (SearchResponse, error) {
	return c.answer(req)
}

// TestEngineTextIsChecked gives every text field of a search response the
// name of a hidden unit, and then a value the server can vouch for.
func TestEngineTextIsChecked(t *testing.T) {
	f := newFake("Engine")
	hidden := agentUnit("secret-unit")
	hidden.Audience, hidden.Aliases, hidden.NotFor = []string{"human"}, []string{"secret-alias"}, []string{"secret topic"}
	f.add("", hidden, "")
	u := agentUnit("u")
	u.Aliases, u.NotFor = []string{"u-alias", "other"}, []string{"it's quoted", "a\u202eb\nc"}
	f.add("", u, "")
	f.add("", agentUnit("other"), "")
	cat := &answering{fakeCatalog: f}
	cfg := testConfig()
	cfg.AgentOnly = true
	cs := connect(t, cat, cfg)
	search := func(resp SearchResponse, err error) (SearchOutput, string) {
		t.Helper()
		cat.answer = func(SearchRequest) (SearchResponse, error) { return resp, err }
		var out SearchOutput
		res := call(t, cs, ToolSearch, map[string]any{}, &out)
		text := raw(t, res)
		if strings.Contains(text, "secret") {
			t.Errorf("the answer names the hidden unit: %s", text)
		}
		return out, text
	}
	ref := UnitRef{Unit: "u"}

	out, _ := search(SearchResponse{
		Results: []SearchResult{{Ref: ref, MatchReason: []string{"secret-unit", "id", "alias", "id"},
			MatchedAlias: "secret-alias", Caution: "not_for match: 'secret topic'", SubstitutedFor: "secret-unit"}},
		Excluded:  []Exclusion{{Ref: UnitRef{Unit: "other"}, Code: "secret-unit"}, {Ref: UnitRef{Unit: "other"}, Code: "limit"}, {Ref: UnitRef{Unit: "secret-unit"}, Code: "limit"}},
		LoadOrder: []UnitRef{ref, {Unit: "secret-unit"}, ref},
		Scoring:   "secret-unit",
	}, nil)
	if len(out.Results) != 1 {
		t.Fatalf("results %+v", out.Results)
	}
	h := out.Results[0]
	if !slices.Equal(h.MatchReason, []string{"id", "alias"}) || h.MatchedAlias != "" || h.Caution != nil || h.SubstitutedFor != "" || out.Scoring != "" {
		t.Errorf("hit %+v, scoring %q", h, out.Scoring)
	}
	if len(out.Excluded) != 1 || out.Excluded[0].Code != CodeExcluded || !slices.Equal(out.LoadOrder, []string{"u"}) {
		t.Errorf("excluded %+v, load order %v", out.Excluded, out.LoadOrder)
	}

	for _, tt := range []struct {
		name string
		in   SearchResult
		want string // alias|caution
	}{
		{"its own alias and entry", SearchResult{MatchedAlias: "u-alias", Caution: "not_for match: 'it's quoted'"}, "u-alias|not_for match: 'it's quoted'"},
		{"an entry with invisible text", SearchResult{Caution: "not_for match: 'a\u202eb\nc'"}, "|not_for match: 'ab c'"},
		{"an alias another unit has as its id", SearchResult{MatchedAlias: "other"}, "|"},
		{"its id is not an alias", SearchResult{MatchedAlias: "u"}, "|"},
		{"a caution of its own words", SearchResult{Caution: "secret-unit is better"}, "|"},
		{"more than the entry", SearchResult{Caution: "not_for match: 'it's quoted', see secret-unit"}, "|"},
	} {
		tt.in.Ref = ref
		out, text := search(SearchResponse{Results: []SearchResult{tt.in}, Scoring: "baseline"}, nil)
		h := out.Results[0]
		caution := ""
		if h.Caution != nil {
			caution = *h.Caution
		}
		if got := h.MatchedAlias + "|" + caution; got != tt.want || out.Scoring != "baseline" {
			t.Errorf("%s: %q, want %q: %s", tt.name, got, tt.want, text)
		}
	}

	// A hidden unit whose id is a word of the engine does not change how the
	// word is shown.
	word := agentUnit("limit")
	word.Audience = []string{"human"}
	f.add("", word, "")
	cs = connect(t, cat, cfg)
	out, _ = search(SearchResponse{Excluded: []Exclusion{{Ref: ref, Code: "limit"}}}, nil)
	if len(out.Excluded) != 1 || out.Excluded[0].Code != "limit" {
		t.Errorf("excluded %+v", out.Excluded)
	}

	// An error: the code reaches the client, the message does not.
	for code, want := range map[string]string{
		"term_too_long": "term_too_long", "secret-unit": CodeInternalError, "Not a code": CodeInternalError,
		"": CodeInternalError, strings.Repeat("a", maxWordBytes): strings.Repeat("a", maxWordBytes),
		strings.Repeat("a", maxWordBytes+1): CodeInternalError,
	} {
		out, _ := search(SearchResponse{}, &Error{Code: code, Message: "see secret-unit"})
		if out.Error == nil || out.Error.Code != want {
			t.Errorf("the error code %q: %+v", code, out.Error)
		}
	}
}

// TestEngineFiltersAreChecked checks the filters of one request on what the
// engine returns: an engine that ignores them shows nothing.
func TestEngineFiltersAreChecked(t *testing.T) {
	f := newFake("Filters")
	ok := agentUnit("ok")
	ok.Scope, ok.Sensitivity = "module", "internal"
	f.add("", ok, "")
	for id, change := range map[string]func(*Unit){
		"audience":   func(u *Unit) { u.Audience = []string{"human"} },
		"scope":      func(u *Unit) { u.Scope = "global" },
		"above":      func(u *Unit) { u.Sensitivity = "confidential" },
		"undeclared": func(u *Unit) { u.Sensitivity = "" },
	} {
		u := ok
		u.ID = id
		change(&u)
		f.add("", u, "")
	}
	cs := connect(t, f, testConfig()) // the fake engine applies no filter
	var out SearchOutput
	call(t, cs, ToolSearch, map[string]any{"audience": "agent", "scope": "module", "sensitivity_max": "internal"}, &out)
	if len(out.Results) != 1 || out.Results[0].ID != "ok" {
		t.Errorf("results %+v", out.Results)
	}
	out = SearchOutput{}
	if call(t, cs, ToolSearch, map[string]any{}, &out); len(out.Results) != 5 {
		t.Errorf("without filters: %d results", len(out.Results))
	}
}

// TestBypassedWindowHasACaution checks that a result that only
// include_all_temporal returns says so in its caution, beside the engine's.
func TestBypassedWindowHasACaution(t *testing.T) {
	f := newFake("Caution")
	u := agentUnit("future")
	u.NotFor = []string{"x"}
	u.Temporal = &Temporal{ValidFrom: "2027-01-01", NotBefore: day(2027, 1, 1)}
	f.add("", u, "")
	f.add("", agentUnit("now"), "")
	cat := &answering{fakeCatalog: f}
	engine := ""
	cat.answer = func(req SearchRequest) (SearchResponse, error) {
		var resp SearchResponse
		for _, ref := range req.Candidates {
			resp.Results = append(resp.Results, SearchResult{Ref: ref, Caution: engine})
		}
		return resp, nil
	}
	cs := connect(t, cat, testConfig())
	for caution, want := range map[string]string{
		"":                   cautionOutsideWindow,
		"not_for match: 'x'": "not_for match: 'x'; " + cautionOutsideWindow,
	} {
		engine = caution
		var out SearchOutput
		call(t, cs, ToolSearch, map[string]any{"include_all_temporal": true}, &out)
		for _, h := range out.Results {
			switch {
			case h.ID == "future" && (h.Caution == nil || *h.Caution != want):
				t.Errorf("caution %v, want %q", h.Caution, want)
			case h.ID == "now" && h.Caution != nil:
				t.Errorf("a unit inside its window has the caution %q", *h.Caution)
			}
		}
	}
}

// TestEveryPathNamesTheSameTier compares the tier of a unit on every path,
// for a source below the primary manifest and for one above it.
func TestEveryPathNamesTheSameTier(t *testing.T) {
	for _, tt := range []struct {
		primary, source string
		warned          bool
	}{
		{TierTrusted, TierUnsigned, true}, {TierTrusted, TierKnown, true}, {TierKnown, TierUnsigned, true},
		{TierUnsigned, TierUnsigned, false}, {TierUnsigned, TierTrusted, false},
	} {
		f := newFake("Tiers")
		f.manifests[0].Trust.Tier = tt.primary
		f.source(Manifest{ID: "src", Trust: Trust{Tier: tt.source}})
		f.add("", agentUnit("own"), "own")
		f.add("src", agentUnit("sourced"), "sourced")
		cs := connect(t, f, testConfig())
		for id, tier := range map[string]string{"own": tt.primary, "sourced": tt.source} {
			var unit UnitOutput
			call(t, cs, ToolGetUnit, map[string]any{"unit_id": id}, &unit)
			var search SearchOutput
			call(t, cs, ToolSearch, map[string]any{"query": id}, &search)
			read, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "knowledge://tiers/" + id})
			if err != nil {
				t.Fatal(err)
			}
			index, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "knowledge://tiers/manifest"})
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]any{
				"get_unit": unit.Results[0].TrustTier, "search": search.Results[0].TrustTier,
				"read": read.Contents[0].Meta[metaPrefix+"trust_tier"], "index": indexTier(t, index.Contents[0].Text, id),
			}
			list, _ := walkResourceList(t, cs)
			for _, r := range list {
				if r.Name == id {
					got["list"] = r.Meta[metaPrefix+"trust_tier"]
				}
			}
			if len(got) != 5 {
				t.Errorf("%s is not listed", id)
			}
			for path, g := range got {
				if g != tier {
					t.Errorf("primary %s, source %s: %s gives %s the tier %v", tt.primary, tt.source, path, id, g)
				}
			}
			warned := func(ws []Warning) bool {
				return slices.ContainsFunc(ws, func(w Warning) bool { return w.Code == WarnSourceTrustLower && w.UnitID == id })
			}
			want := tt.warned && id == "sourced"
			if warned(unit.Warnings) != want || warned(search.Warnings) != want {
				t.Errorf("primary %s, source %s, %s: the warnings are %v and %v", tt.primary, tt.source, id, unit.Warnings, search.Warnings)
			}
		}
	}
}

// indexTier is the trust_tier of a unit in the text of the manifest index.
func indexTier(t *testing.T, text, id string) string {
	t.Helper()
	var doc indexDocument
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatal(err)
	}
	for _, u := range doc.Units {
		if u.ID == id {
			return u.TrustTier
		}
	}
	return ""
}

// TestEngineWordsHoldEveryQueryCode compares engineWords with the codes the
// query package declares. A code that is missing there would be blanked when
// a hidden unit has it as its id, and so tell that the unit exists. The
// reasons of a match are checked elsewhere, against a list of their own.
func TestEngineWordsHoldEveryQueryCode(t *testing.T) {
	n := 0
	for _, e := range codes.All() {
		if e.Package != "query" || strings.HasPrefix(e.Name, "Reason") {
			continue
		}
		n++
		if !engineWords[e.Code] {
			t.Errorf("engineWords does not have %s", e.Code)
		}
	}
	if n == 0 {
		t.Error("the list of codes has none of the query package")
	}
}
