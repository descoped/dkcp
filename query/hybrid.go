package query

import (
	"maps"
	"math"
	"slices"

	"github.com/descoped/dkcp/diag"
)

// The constants of ScorerHybrid. They were taken from the literature before
// the scorer was measured on any question, and they are not settings: a
// scorer with settings is more than one scorer (finding Q15).
const (
	// FusionConstant is the k of reciprocal rank fusion: a unit gets
	// 1/(k+rank) from each ranking it has a place in. 60 is the value of
	// Cormack, Clarke and Buettcher (SIGIR 2009) and the usual default.
	FusionConstant = 60
	// SemanticWindow is the most units that get a place in the semantic
	// ranking. Search engines fuse the first ten results of each ranking by
	// default.
	SemanticWindow = 10
	// fusionUnit is the score that stands for 1. A hybrid score is counted in
	// whole parts of it, each quotient rounded down, so that two systems never
	// differ in the last bit of a fraction.
	fusionUnit = 1_000_000_000
	// similarityStep is the precision of a similarity. Two similarities that
	// round to the same step are equal, so the noise of a floating point sum
	// decides no rank.
	similarityStep = 1e-6
)

// Semantic is the input of ScorerHybrid: how similar the question is to the
// text of each unit. The engine does not know what made the numbers. It calls
// no model, and the same numbers always give the same response.
type Semantic struct {
	// MinSimilarity is the cut-off: a unit below it has no place in the
	// semantic ranking. It is required, because without one a question about
	// nothing in the manifest would find units all the same. What a similarity
	// says depends on the model, so the caller works the cut-off out.
	MinSimilarity *float64 `json:"min_similarity,omitzero"`
	// Similarities has the similarity of units by id, from -1 to 1. A unit
	// that is not in it has no semantic part and is ranked by its words alone;
	// the response says how many there are.
	Similarities map[string]float64 `json:"similarities"`
}

// SemanticUse is what a hybrid response says about its semantic input.
type SemanticUse struct {
	// MinSimilarity is the cut-off that was applied.
	MinSimilarity float64 `json:"min_similarity"`
	// WithoutSimilarity is the number of units of the manifest that the request
	// had no similarity for.
	WithoutSimilarity int `json:"units_without_similarity"`
}

// Ranks says which part each ranking had in a hybrid score. Each ranking holds
// only units that no other step left out.
type Ranks struct {
	// Lexical is the place in the ranking of ScorerGuarded and LexicalScore the
	// score there. The place is nil when no term matched the unit.
	Lexical      *int `json:"lexical_rank"`
	LexicalScore int  `json:"lexical_score"`
	// Semantic is the place by similarity. It is nil when the unit has no
	// similarity, is below the cut-off or is not among the first
	// SemanticWindow.
	Semantic *int `json:"semantic_rank"`
	// Similarity is the similarity of the unit, rounded to six decimals, and
	// nil when the request has none for it.
	Similarity *float64 `json:"similarity"`
}

// checkSemantic refuses a semantic input that is missing, that the scorer does
// not use, or that cannot be used.
func (req *Request) checkSemantic(s *settings) *Error {
	invalid := func(format string, args ...any) *Error { return newError(CodeSemanticInvalid, format, args...) }
	in := req.Semantic
	switch {
	case s.scorer != ScorerHybrid && in != nil:
		return invalid("semantic is supported only by the scorer %s", ScorerHybrid)
	case s.scorer != ScorerHybrid:
		return nil
	case in == nil:
		return newError(CodeSemanticMissing, "the scorer %s requires semantic, the similarity of each unit to the query", ScorerHybrid)
	case in.MinSimilarity == nil:
		return invalid("semantic.min_similarity is required")
	case !isSimilarity(*in.MinSimilarity):
		return invalid("semantic.min_similarity must be a number from -1 to 1")
	case len(s.terms) == 0:
		// not_for is compared with the terms. Without any, a strict unit would
		// be returned for the question it excludes.
		return invalid("the scorer %s also requires the terms of the query", ScorerHybrid)
	}
	for _, id := range slices.Sorted(maps.Keys(in.Similarities)) {
		if !isSimilarity(in.Similarities[id]) {
			return invalid("the similarity of '%s' must be a number from -1 to 1", diag.Clip(id, diag.MaxValueLength))
		}
	}
	return nil
}

// isSimilarity is false for NaN too.
func isSimilarity(v float64) bool { return v >= -1 && v <= 1 }

func roundSimilarity(v float64) float64 {
	// Adding 0 makes a negative zero, which JSON writes as -0, a plain one.
	return math.Round(v/similarityStep)/math.Round(1/similarityStep) + 0
}

// fusion is the state of a hybrid query.
type fusion struct {
	min float64
	// similarity and has are by unit.
	similarity []float64
	has        []bool
	missing    int
	// ranks is set by fuse.
	ranks []Ranks
}

// newFusion resolves the ids of the semantic input.
func (ix *Index) newFusion(in *Semantic) (*fusion, *Error) {
	f := &fusion{min: roundSimilarity(*in.MinSimilarity), similarity: make([]float64, len(ix.units)), has: make([]bool, len(ix.units))}
	for i := range ix.units {
		if v, ok := in.Similarities[ix.units[i].id]; ok {
			f.similarity[i], f.has[i] = roundSimilarity(v), true
		} else {
			f.missing++
		}
	}
	if len(ix.units)-f.missing != len(in.Similarities) {
		for _, id := range slices.Sorted(maps.Keys(in.Similarities)) {
			if _, known := ix.byID[id]; !known {
				return nil, newError(CodeSemanticInvalid, "semantic has a similarity for '%s', which is not a unit of the manifest", diag.Clip(id, diag.MaxValueLength))
			}
		}
	}
	return f, nil
}

// similar reports whether the similarity of a unit reaches the cut-off.
func (f *fusion) similar(i int) bool { return f != nil && f.has[i] && f.similarity[i] >= f.min }

// fuse gives every candidate its hybrid score: the sum of 1/(k+rank) over the
// two rankings. Units that an earlier step left out take no place in either.
// A unit that only its similarity kept, and that gets no place there, is left
// out as one that nothing matched.
//
// A unit with a caution takes no place by similarity. The not_for step has
// demoted its place among the words, but its similarity knows no not_for, and
// could put it first for the very question it is not for. So without any
// similarity the order is that of the guarded scorer.
func (f *fusion) fuse(state []candidate) {
	f.ranks = make([]Ranks, len(state))
	var lexical, semantic []int
	for i := range state {
		if state[i].excluded != "" {
			continue
		}
		if state[i].score > 0 {
			lexical = append(lexical, i)
		}
		if f.similar(i) && state[i].notFor < 0 {
			semantic = append(semantic, i)
		}
	}
	// Both sorts are stable, so equal units keep the declaration order.
	slices.SortStableFunc(lexical, func(a, b int) int { return compareCandidates(&state[a], &state[b]) })
	slices.SortStableFunc(semantic, func(a, b int) int {
		switch {
		case f.similarity[a] > f.similarity[b]:
			return -1
		case f.similarity[a] < f.similarity[b]:
			return 1
		}
		return 0
	})
	semantic = semantic[:min(len(semantic), SemanticWindow)]

	for n, i := range lexical {
		f.ranks[i].Lexical, f.ranks[i].LexicalScore = new(n+1), state[i].score
		state[i].lexicalRank = n + 1
	}
	for n, i := range semantic {
		f.ranks[i].Semantic = new(n + 1)
	}
	for i := range state {
		c, r := &state[i], &f.ranks[i]
		if f.has[i] {
			r.Similarity = &f.similarity[i]
		}
		if c.excluded != "" {
			continue
		}
		c.score = 0
		for _, rank := range []*int{r.Lexical, r.Semantic} {
			if rank != nil {
				c.score += fusionUnit / (FusionConstant + *rank)
			}
		}
		if r.Semantic != nil {
			c.reasons |= bitSemantic
		}
		if c.score == 0 {
			c.excluded = ExcludedNoMatch
		}
	}
}

// clone returns a copy that shares no memory with r.
func (r *Ranks) clone() *Ranks {
	return &Ranks{Lexical: clone(r.Lexical), LexicalScore: r.LexicalScore, Semantic: clone(r.Semantic), Similarity: clone(r.Similarity)}
}
