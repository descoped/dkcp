package eval

import (
	"context"
	"fmt"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
)

// Report is the result of a run. The documentation of the package defines the
// numbers.
type Report struct {
	// Scoring names the scorer that was used.
	Scoring string
	// Ranked is the number of cases with expect. The rates are about these.
	Ranked int
	// HitsAt1 and HitsAt3 are the numbers of ranked cases with a rank of 1, and
	// of 3 or better.
	HitsAt1, HitsAt3 int
	// ReciprocalSum is the sum of 1/rank over the ranked cases.
	ReciprocalSum float64
	// Unwanted is the number of cases with a not_expect unit among the results.
	Unwanted int
	// Drafts is the number of cases that no person has confirmed.
	Drafts int
	// Cases are the results, in the order of the suite.
	Cases []Result
}

// Result is what became of one case.
type Result struct {
	// Case is the case, in the suite that was run.
	Case *Case
	// Rank is the best place of an expected unit, and 0 when none has a place
	// or the case is not ranked.
	Rank int
	// Expected are the expected units, in the order of the case.
	Expected []Placed
	// First is the unit in the first place, nil when there was no result.
	First *Placed
	// Unwanted are the not_expect units that are among the results.
	Unwanted []Placed
}

// Placed is a unit and its place in the results of one query.
type Placed struct {
	// UnitID is the id of the unit.
	UnitID string
	// Place is the 1-based position in the results, 0 when the unit is not among
	// them.
	Place int
	// Score is the score of the result, 0 without a place.
	Score int
	// Code says why a unit without a place was left out: an exclusion code of
	// package query, such as query.ExcludedNoMatch.
	Code string
}

// Misrouted reports whether the case expects a unit and another unit, or none,
// is in the first place.
func (r *Result) Misrouted() bool { return len(r.Case.Expect) > 0 && r.Rank != 1 }

// HitRateAt1 returns the hit rate at 1. ok is false when no case is ranked.
func (r *Report) HitRateAt1() (rate float64, ok bool) { return r.mean(float64(r.HitsAt1)) }

// HitRateAt3 returns the hit rate at 3. ok is false when no case is ranked.
func (r *Report) HitRateAt3() (rate float64, ok bool) { return r.mean(float64(r.HitsAt3)) }

// MeanReciprocalRank returns the mean reciprocal rank. ok is false when no case
// is ranked.
func (r *Report) MeanReciprocalRank() (mean float64, ok bool) { return r.mean(r.ReciprocalSum) }

func (r *Report) mean(sum float64) (float64, bool) {
	if r.Ranked == 0 {
		return 0, false
	}
	return sum / float64(r.Ranked), true
}

// InvalidError says that the suite does not fit the manifest or the query
// engine: a case names a unit that does not exist, or has a question that a
// query refuses. Nothing was measured.
type InvalidError struct {
	// Diagnostics are the errors, each with its position in the file of cases.
	Diagnostics []diag.Diagnostic
}

// Error implements the error interface.
func (e *InvalidError) Error() string {
	if len(e.Diagnostics) == 0 {
		return "eval: the test cases cannot be run"
	}
	return fmt.Sprintf("eval: the test cases cannot be run: %v", e.Diagnostics[0])
}

// Run asks every question of the suite and reports where the expected units
// came.
//
// request turns a question into the request that is run. It holds everything a
// query depends on beside the manifest: the rule that makes terms of a
// question, the scorer, the filters, the budget and the time. A caller gives
// the function its own queries go through, so that a case is answered as the
// same question would be.
//
// The error is an *InvalidError, or the *query.Error of a request that the
// query engine refuses, such as one without a time.
//
// The work is one query for each case, and what is kept for a case is no more
// than the units it names. When ctx ends, the run stops before the next case
// with its error.
func Run(ctx context.Context, m *manifest.Manifest, s *Suite, request func(question string) (query.Request, *query.Error)) (*Report, error) {
	requests, err := prepare(m, s, request)
	if err != nil {
		return nil, err
	}
	ix := query.NewIndex(m)
	out := &Report{Cases: make([]Result, len(s.Cases))}
	for i := range s.Cases {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		resp := ix.Run(requests[i])
		if resp.Error != nil {
			return nil, resp.Error
		}
		out.Scoring = resp.Scoring
		out.Cases[i] = judge(&s.Cases[i], &resp)
		out.add(&out.Cases[i])
	}
	return out, nil
}

// prepare checks every case before the first query, so that all that is wrong
// with a file is reported at once, and returns the request of each case.
func prepare(m *manifest.Manifest, s *Suite, request func(string) (query.Request, *query.Error)) ([]query.Request, error) {
	known := map[string]bool{}
	if m != nil {
		for _, u := range m.EffectiveUnits() {
			known[u.ID.Or("")] = true
		}
	}
	out := diag.NewCollector(maxDiagnostics)
	requests := make([]query.Request, len(s.Cases))
	for i := range s.Cases {
		c := &s.Cases[i]
		var refused *query.Error
		if requests[i], refused = request(c.Question); refused != nil {
			out.Add(diag.Diagnostic{Code: diag.Code(refused.Code), Severity: diag.SeverityError, Message: refused.Message,
				Path: fmt.Sprintf("cases[%d].question", i), Line: c.Line, Column: c.Column})
		}
		check := func(list string, refs []UnitRef) {
			for j, ref := range refs {
				if known[ref.ID] {
					continue
				}
				out.Add(diag.Diagnostic{Code: diag.EvalUnitUnknown, Severity: diag.SeverityError,
					Message: fmt.Sprintf("the manifest has no unit with the id %q", diag.Clip(ref.ID, diag.MaxValueLength)),
					Path:    fmt.Sprintf("cases[%d].%s[%d]", i, list, j), Line: ref.Line, Column: ref.Column})
			}
		}
		check("expect", c.Expect)
		check("not_expect", c.NotExpect)
	}
	if ds := out.Diagnostics(); len(ds) > 0 {
		return nil, &InvalidError{Diagnostics: ds}
	}
	return requests, nil
}

// judge finds the places of the units that the case names. It walks the
// response once, whatever the number of units.
func judge(c *Case, resp *query.Response) Result {
	named := make(map[string]Placed, len(c.Expect)+len(c.NotExpect))
	for _, refs := range [][]UnitRef{c.Expect, c.NotExpect} {
		for _, ref := range refs {
			named[ref.ID] = Placed{UnitID: ref.ID}
		}
	}
	for _, e := range resp.Excluded {
		if p, ok := named[e.UnitID]; ok {
			p.Code = e.Code
			named[e.UnitID] = p
		}
	}
	for i, r := range resp.Results {
		// A summary stands for the unit it was returned in place of.
		for _, id := range []string{r.UnitID, r.SubstitutedFor} {
			if p, ok := named[id]; ok && p.Place == 0 {
				named[id] = Placed{UnitID: id, Place: i + 1, Score: r.Score}
			}
		}
	}

	out := Result{Case: c}
	if len(resp.Results) > 0 {
		out.First = &Placed{UnitID: resp.Results[0].UnitID, Place: 1, Score: resp.Results[0].Score}
	}
	for _, ref := range c.Expect {
		p := named[ref.ID]
		out.Expected = append(out.Expected, p)
		if p.Place > 0 && (out.Rank == 0 || p.Place < out.Rank) {
			out.Rank = p.Place
		}
	}
	for _, ref := range c.NotExpect {
		if p := named[ref.ID]; p.Place > 0 {
			out.Unwanted = append(out.Unwanted, p)
		}
	}
	return out
}

// add counts one case.
func (r *Report) add(c *Result) {
	if c.Case.Draft {
		r.Drafts++
	}
	if len(c.Unwanted) > 0 {
		r.Unwanted++
	}
	if len(c.Case.Expect) == 0 {
		return
	}
	r.Ranked++
	if c.Rank == 0 {
		return
	}
	r.ReciprocalSum += 1 / float64(c.Rank)
	if c.Rank == 1 {
		r.HitsAt1++
	}
	if c.Rank <= 3 {
		r.HitsAt3++
	}
}
