package query

import (
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
)

const hybridManifest = `
units:
  - {id: rollback, path: docs/a.md, intent: "How is a release undone?", triggers: [rollback, revert]}
  - {id: deploy, path: docs/b.md, intent: "How is a release deployed?", triggers: [deploy, rollout]}
  - {id: billing, path: docs/c.md, intent: "What does an invoice hold?", triggers: [invoice]}
  - {id: holidays, path: docs/d.md, intent: "Who approves a holiday?", triggers: [holiday]}
`

// hybrid is a request for the hybrid scorer without a limit.
func hybrid(min float64, similarities map[string]float64, terms ...string) Request {
	return Request{Terms: terms, Scorer: ScorerHybrid, Limit: new(0), Semantic: &Semantic{MinSimilarity: &min, Similarities: similarities}}
}

// TestHybridFusion works the scores out by hand: 1/(60+rank) for each ranking,
// in billionths, rounded down.
func TestHybridFusion(t *testing.T) {
	m := parse(t, hybridManifest)
	// By words: deploy (trigger, id: 6), rollback has no word, billing 0.
	// "release" is in the intent of both.
	resp := mustRun(t, m, hybrid(0.3, map[string]float64{"rollback": 0.61, "deploy": 0.5, "billing": 0.29}, "deploy", "release"))
	wantIDs(t, resp, "deploy", "rollback")
	wantExcluded(t, resp, "billing", ExcludedNoMatch) // below the cut-off
	wantExcluded(t, resp, "holidays", ExcludedNoMatch)
	const first, second = 1_000_000_000 / 61, 1_000_000_000 / 62
	for i, want := range []struct {
		score, lexical, lexicalScore, semantic int
		similarity                             float64
		reasons                                string
	}{
		{first + second, 1, 12, 2, 0.5, "id intent semantic trigger"},
		{second + first, 2, 3, 1, 0.61, "intent semantic"},
	} {
		r := resp.Results[i]
		if r.Score != want.score || *r.Ranks.Lexical != want.lexical || r.Ranks.LexicalScore != want.lexicalScore ||
			*r.Ranks.Semantic != want.semantic || *r.Ranks.Similarity != want.similarity || strings.Join(r.MatchReason, " ") != want.reasons {
			t.Errorf("%s: %s", r.UnitID, asJSON(t, resp))
		}
	}
	if resp.Scoring != "hybrid" || resp.Semantic.WithoutSimilarity != 1 || resp.Semantic.MinSimilarity != 0.3 {
		t.Errorf("%+v %+v", resp.Scoring, resp.Semantic)
	}

	// A unit that no word matched comes in by its similarity.
	resp = mustRun(t, m, hybrid(0.3, map[string]float64{"rollback": 0.61, "deploy": 0.2}, "cancel", "publication"))
	wantIDs(t, resp, "rollback")
	if r := resp.Results[0].Ranks; r.Lexical != nil || r.LexicalScore != 0 || *r.Semantic != 1 {
		t.Errorf("%+v", r)
	}
	// A question about nothing in the manifest finds nothing.
	resp = mustRun(t, m, hybrid(0.3, map[string]float64{"rollback": 0.1, "deploy": 0.29999, "billing": -1, "holidays": 0}, "soup"))
	wantIDs(t, resp)
	// Without any similarity the words alone answer.
	resp = mustRun(t, m, hybrid(0.3, nil, "deploy"))
	wantIDs(t, resp, "deploy")
	if resp.Semantic.WithoutSimilarity != 4 {
		t.Errorf("%+v", resp.Semantic)
	}
}

// TestHybridTies: equal similarities keep the declaration order, two that
// differ by less than a step are equal, the cut-off itself passes, and at equal
// score the unit with the better place by words comes first.
func TestHybridTies(t *testing.T) {
	m := parse(t, hybridManifest)
	resp := mustRun(t, m, hybrid(0.4, map[string]float64{"rollback": 0.4, "deploy": 0.4000000004, "billing": 0.4, "holidays": 0.39}, "soup"))
	wantIDs(t, resp, "rollback", "deploy", "billing")
	// rollback is second by words and first by similarity, deploy the reverse.
	resp = mustRun(t, m, hybrid(0.1, map[string]float64{"rollback": 0.9, "deploy": 0.8}, "deploy", "release"))
	if wantIDs(t, resp, "deploy", "rollback"); resp.Results[0].Score != resp.Results[1].Score {
		t.Errorf("no tie: %s", asJSON(t, resp))
	}
	// holidays has a place by words only, billing the same place by similarity.
	resp = mustRun(t, m, hybrid(0.1, map[string]float64{"billing": 0.8}, "holiday"))
	if wantIDs(t, resp, "holidays", "billing"); resp.Results[0].Score != resp.Results[1].Score {
		t.Errorf("no tie: %s", asJSON(t, resp))
	}
}

// TestHybridWindow: only the first SemanticWindow units get a place, and a unit
// that another step leaves out takes none.
func TestHybridWindow(t *testing.T) {
	var units strings.Builder
	similarities := map[string]float64{}
	for i := range SemanticWindow + 3 {
		id := string(rune('a' + i))
		deprecated := "false"
		if i == 0 {
			deprecated = "true"
		}
		units.WriteString("  - {id: " + id + ", path: docs/" + id + ".md, intent: \"x\", deprecated: " + deprecated + "}\n")
		similarities[id] = 0.9 - float64(i)/100
	}
	resp := mustRun(t, parse(t, "units:\n"+units.String()), hybrid(0, similarities, "soup"))
	wantIDs(t, resp, "b", "c", "d", "e", "f", "g", "h", "i", "j", "k")
	wantExcluded(t, resp, "a", ExcludedDeprecated)
	wantExcluded(t, resp, "l", ExcludedNoMatch)
}

// TestHybridNotFor: similarity does not lift not_for. A strict unit is left
// out. Any other keeps its place among the words, which is demoted, and gets
// none by similarity: one that no word matched stays out.
func TestHybridNotFor(t *testing.T) {
	m := parse(t, `
units:
  - {id: strict, path: a.md, intent: "one", not_for: ["Refund rules"], not_for_strict: true}
  - {id: soft, path: b.md, intent: "two", not_for: ["Refund rules"]}
  - {id: unread, path: c.md, intent: "three", not_for: [{Refund: rules}], not_for_strict: true}
  - {id: other, path: d.md, intent: "four"}
  - {id: named, path: e.md, intent: "refund", not_for: ["Refund rules"]}
`)
	resp := mustRun(t, m, hybrid(0.2, map[string]float64{"strict": 0.9, "soft": 0.8, "unread": 0.85, "other": 0.3, "named": 0.95}, "refund", "four"))
	wantIDs(t, resp, "other", "named")
	wantExcluded(t, resp, "soft", ExcludedNoMatch)
	wantExcluded(t, resp, "strict", ExcludedNotForStrict)
	wantExcluded(t, resp, "unread", ExcludedNotForUnreadable)
	// The rule is that of guarded, whole words: "fun" in "Refund" is no match.
	wantIDs(t, mustRun(t, m, hybrid(0.2, map[string]float64{"strict": 0.9, "soft": 0.8}, "fun")), "named", "strict", "soft")
	if other := resp.Results[0]; *other.Ranks.Semantic != 1 {
		t.Errorf("a unit with a caution took a place: %s", asJSON(t, resp))
	}
	if named := resp.Results[1]; named.Score != 1_000_000_000/62 || named.Caution == "" || named.Ranks.Semantic != nil || *named.Ranks.Similarity != 0.95 {
		t.Errorf("%s", asJSON(t, resp))
	}
}

// TestHybridWithoutSimilarities: with nothing similar the words alone decide,
// so the order is that of guarded, also for units with a caution.
func TestHybridWithoutSimilarities(t *testing.T) {
	m := parse(t, `
units:
  - {id: cautioned, path: a.md, intent: "refund", triggers: [refund], not_for: ["Refund rules"]}
  - {id: first, path: b.md, intent: "refund", triggers: [refund]}
  - {id: last, path: c.md, intent: "refund"}
`)
	resp := mustRun(t, m, hybrid(1, nil, "refund"))
	wantIDs(t, resp, "first", "cautioned", "last")
}

// TestHybridRefusals: every input that cannot be used is refused with its
// code. No other scorer answers in place of the hybrid one.
func TestHybridRefusals(t *testing.T) {
	m := parse(t, hybridManifest)
	with := func(change func(*Request)) Request {
		req := hybrid(0.3, map[string]float64{"deploy": 0.5}, "deploy")
		req.Now = testNow
		change(&req)
		return req
	}
	similarity := func(id string, v float64) Request {
		return with(func(r *Request) { r.Semantic.Similarities[id] = v })
	}
	for name, c := range map[string]struct {
		req  Request
		code string
	}{
		"no input":             {with(func(r *Request) { r.Semantic = nil }), CodeSemanticMissing},
		"no cut-off":           {with(func(r *Request) { r.Semantic.MinSimilarity = nil }), CodeSemanticInvalid},
		"a cut-off of NaN":     {with(func(r *Request) { r.Semantic.MinSimilarity = new(math.NaN()) }), CodeSemanticInvalid},
		"a cut-off over 1":     {with(func(r *Request) { r.Semantic.MinSimilarity = new(1.1) }), CodeSemanticInvalid},
		"no terms":             {with(func(r *Request) { r.Terms = []string{""} }), CodeSemanticInvalid},
		"another scorer":       {with(func(r *Request) { r.Scorer = ScorerGuarded }), CodeSemanticInvalid},
		"no scorer":            {with(func(r *Request) { r.Scorer = "" }), CodeSemanticInvalid},
		"declared manifests":   {with(func(r *Request) { r.FederationScope = FederationDeclared }), CodeSemanticScope},
		"a similarity of NaN":  {similarity("deploy", math.NaN()), CodeSemanticInvalid},
		"a similarity over 1":  {similarity("deploy", 1.000001), CodeSemanticInvalid},
		"an infinity":          {similarity("deploy", math.Inf(-1)), CodeSemanticInvalid},
		"a unit that is not":   {similarity("nope", 0.5), CodeSemanticInvalid},
		"it is fine as it was": {with(func(*Request) {}), ""},
	} {
		resp := Run(m, c.req)
		code := ""
		if resp.Error != nil {
			code = resp.Error.Code
		}
		if code != c.code || c.code != "" && resp.Results != nil {
			t.Errorf("%s: code %q, want %q", name, code, c.code)
		}
	}
	for _, text := range []string{`{"similarities":{"deploy":null},"min_similarity":0.1}`, `{"similarities":{"deploy":0.1,"deploy":0.2},"min_similarity":0.1}`, `{"min_similarity":0.1,"model":"x"}`, `{"min_similarity":null}`} {
		if _, err := ParseRequest([]byte(`{"scorer":"hybrid","terms":["a"],"now":"2026-07-01T12:00:00Z","semantic":` + text + `}`)); err == nil || err.Code != CodeRequestInvalid {
			t.Errorf("%s: %v", text, err)
		}
	}
}

// TestHybridOnlyReorders is the property that makes the scorer safe to try:
// whatever the similarities say, no unit is returned that a filter leaves out.
// For every fixture manifest and many random rankings:
//
//   - a unit that the guarded scorer leaves out has the same code, unless the
//     code is no_match (a similarity can bring it in), or one of the budget and
//     the limit, which depend on the order; and the reverse;
//   - a result is a unit that a query without terms returns, which is every
//     unit that passes the filters, and it is not one whose not_for excludes it;
//   - a budget and a limit hold;
//   - a unit without a word and without a place by similarity is no result;
//   - the same request gives the same bytes.
func TestHybridOnlyReorders(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	brought, kept := 0, 0
	for _, c := range fixtureCases(t) {
		base, ok := c.parseRequest(t)
		if !ok || base.Scorer == ScorerHybrid {
			continue
		}
		m, _ := manifest.Parse(c.manifest, document.Limits{})
		ix := NewIndex(m)
		base.Scorer, base.FederationScope = ScorerGuarded, ""
		if len(base.Terms) == 0 || !slices.ContainsFunc(base.Terms, func(s string) bool { return Normalize(s) != "" }) {
			base.Terms = []string{"deploy"}
		}
		for range 12 {
			// The filters of the case, and one or two more.
			req := base
			if random.IntN(3) == 0 {
				req.SensitivityMax = []string{"public", "internal", "confidential"}[random.IntN(3)]
			}
			if random.IntN(3) == 0 {
				req.Audience = []string{"agent", "human"}[random.IntN(2)]
			}
			if random.IntN(3) == 0 {
				req.HasCapabilities = []string{}
			}
			guarded := ix.Run(req)
			if guarded.Error != nil {
				break
			}
			unfiltered := req
			unfiltered.Terms, unfiltered.Limit, unfiltered.MaxTokenBudget = nil, new(0), nil
			passes := map[string]bool{}
			for _, r := range ix.Run(unfiltered).Results {
				passes[r.UnitID] = true
			}

			similarities := map[string]float64{}
			for i := range ix.units {
				if random.IntN(5) > 0 {
					similarities[ix.units[i].id] = 2*random.Float64() - 1
				}
			}
			cut := 2*random.Float64() - 1
			req.Scorer, req.Semantic = ScorerHybrid, &Semantic{MinSimilarity: &cut, Similarities: similarities}
			got := ix.Run(req)
			if got.Error != nil {
				t.Fatalf("%s: %v", c.name, got.Error)
			}
			if asJSON(t, got) != asJSON(t, ix.Run(req)) {
				t.Errorf("%s: two runs differ", c.name)
			}
			alone := req
			alone.Semantic = &Semantic{MinSimilarity: &cut}
			if words := ix.Run(alone); !slices.Equal(ids(words), ids(guarded)) {
				t.Errorf("%s: without similarities %v, by the guarded scorer %v", c.name, ids(words), ids(guarded))
			}
			left := excluded(got)
			for id, code := range excluded(guarded) {
				switch code {
				case ExcludedNoMatch, ExcludedLimit, ExcludedOverBudget, ExcludedEstimateMissing:
				default:
					if kept++; left[id] != code && !substituted(got, id) {
						t.Errorf("%s: %s is left out as %q, by the guarded scorer as %q", c.name, id, left[id], code)
					}
				}
			}
			returned := map[string]bool{}
			for _, r := range guarded.Results {
				returned[r.UnitID] = true
			}
			for id, code := range left {
				switch code {
				case ExcludedNoMatch, ExcludedLimit, ExcludedOverBudget, ExcludedEstimateMissing:
				default:
					if returned[id] && !substituted(guarded, id) {
						t.Errorf("%s: %s is left out as %q, and the guarded scorer returns it", c.name, id, code)
					}
				}
			}
			var used int64
			for _, r := range got.Results {
				if r.TokenEstimate != nil && *r.TokenEstimate > 0 {
					used += *r.TokenEstimate
				}
				if r.SubstitutedFor != "" {
					continue // a summary stands for its unit, under every scorer
				}
				if !passes[r.UnitID] {
					t.Errorf("%s: %s is returned and passes no query", c.name, r.UnitID)
				}
				if r.Ranks.Lexical == nil {
					brought++
					if v, ok := similarities[r.UnitID]; r.Ranks.Semantic == nil || !ok || v < cut-similarityStep {
						t.Errorf("%s: %s is returned for nothing: %+v", c.name, r.UnitID, r.Ranks)
					}
				}
			}
			if req.MaxTokenBudget != nil && used > *req.MaxTokenBudget {
				t.Errorf("%s: %d tokens of %d", c.name, used, *req.MaxTokenBudget)
			}
			if req.Limit != nil && *req.Limit > 0 && len(got.Results) > *req.Limit {
				t.Errorf("%s: %d results", c.name, len(got.Results))
			}
		}
	}
	if brought < 100 || kept < 100 {
		t.Errorf("%d units came in by similarity and %d codes were compared: the property was hardly exercised", brought, kept)
	}
}

// substituted reports whether id is a result only as the summary of another
// unit, which can return a unit that a filter left out.
func substituted(resp Response, id string) bool {
	return slices.ContainsFunc(resp.Results, func(r Result) bool { return r.UnitID == id && r.SubstitutedFor != "" })
}

// TestHybridResponseSharesNothing overwrites the ranks of a response.
func TestHybridResponseSharesNothing(t *testing.T) {
	ix := NewIndex(parse(t, hybridManifest))
	req := hybrid(0, map[string]float64{"deploy": 0.5}, "deploy")
	req.Now = testNow
	resp := ix.Run(req)
	want := asJSON(t, resp)
	*resp.Results[0].Ranks.Similarity, *resp.Results[0].Ranks.Semantic = 9, 9
	if got := asJSON(t, ix.Run(req)); got != want || req.Semantic.Similarities["deploy"] != 0.5 {
		t.Errorf("%s\n%s", got, want)
	}
}
