package eval

import (
	"crypto/sha256"
	"encoding/binary"
	"slices"
	"strings"

	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
)

// heldOutOf is the size of the held-out part: one question in heldOutOf.
const heldOutOf = 3

// QuestionKey returns what a query makes of a question: its different words in
// their normal form, in a fixed order. Two questions with the same key are the
// same query and get the same answer, so letter case, punctuation and the order
// of the words do not make a new question.
func QuestionKey(question string) string {
	words, refused := query.SplitQuestion(question)
	if refused != nil {
		return manifest.TextKey(question)
	}
	slices.Sort(words)
	return strings.Join(words, " ")
}

// HeldOut reports whether the case belongs to the held-out part of its file:
// the cases that a change of the manifest is measured with and never made
// from. A manifest that is fitted to the questions it is measured with proves
// nothing.
//
// The part follows from a hash of [QuestionKey], about one question in three.
// It is the same in every run, no other case has a say in it, and two cases
// that ask the same are in the same part, whatever their ids.
func (c *Case) HeldOut() bool {
	sum := sha256.Sum256([]byte(QuestionKey(c.Question)))
	return binary.BigEndian.Uint64(sum[:8])%heldOutOf == 0
}

// Part returns the report about the cases that in selects, with the numbers
// counted for these alone.
func (r *Report) Part(in func(*Case) bool) *Report {
	out := &Report{Scoring: r.Scoring, Cases: []Result{}}
	for i := range r.Cases {
		if in(r.Cases[i].Case) {
			out.Cases = append(out.Cases, r.Cases[i])
			out.add(&r.Cases[i])
		}
	}
	return out
}

// Difference is a case that went another way in a later run.
type Difference struct {
	// Case is the case.
	Case *Case
	// Before and After are its ranks in the two runs, 0 for none.
	Before, After int
	// NewUnwanted are the not_expect units that have a place in the later run
	// and had none in the earlier one, and GoneUnwanted those that lost theirs.
	NewUnwanted, GoneUnwanted []string
}

// Better reports whether the rank rose.
func (d *Difference) Better() bool { return d.After > 0 && (d.Before == 0 || d.After < d.Before) }

// Worse reports whether the rank fell or was lost. A new unwanted unit is
// another matter, see NewUnwanted.
func (d *Difference) Worse() bool { return d.Before > 0 && (d.After == 0 || d.After > d.Before) }

// Compare returns the cases whose rank is another one in the later of two runs
// of one suite, or that gained or lost an unwanted unit, in the order of the suite. As
// long as no case is worse, the mean reciprocal rank rose exactly when one is
// better.
func Compare(before, after *Report) []Difference {
	var out []Difference
	for i := range min(len(before.Cases), len(after.Cases)) {
		was, is := &before.Cases[i], &after.Cases[i]
		d := Difference{Case: is.Case, Before: was.Rank, After: is.Rank,
			NewUnwanted: without(is.Unwanted, was.Unwanted), GoneUnwanted: without(was.Unwanted, is.Unwanted)}
		if d.Before != d.After || d.NewUnwanted != nil || d.GoneUnwanted != nil {
			out = append(out, d)
		}
	}
	return out
}

// without returns the ids of the units in list that are not in other.
func without(list, other []Placed) (ids []string) {
	for _, p := range list {
		if !slices.ContainsFunc(other, func(q Placed) bool { return q.UnitID == p.UnitID }) {
			ids = append(ids, p.UnitID)
		}
	}
	return ids
}
