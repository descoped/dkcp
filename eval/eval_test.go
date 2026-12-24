package eval

import (
	"context"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
)

// The question "apple" gives first and second 5 points each for a trigger, third
// 3 for the intent and fourth 1 for the path, so the results are first, second,
// third, fourth. fifth never matches it.
const fruit = `kcp_version: "0.34"
project: fruit
version: 1.0.0
units:
  - {id: fourth, path: apple.md, intent: "Where?", scope: global, audience: [agent]}
  - {id: third, path: c.md, intent: "How is an apple peeled?", scope: global, audience: [agent]}
  - {id: first, path: a.md, intent: "What?", scope: global, audience: [agent], triggers: [apple]}
  - {id: second, path: b.md, intent: "Which?", scope: global, audience: [agent], triggers: [apple], aliases: [other]}
  - {id: fifth, path: e.md, intent: "Who?", scope: global, audience: [human], triggers: [pear], hints: {token_estimate: 6000, summary_unit: short}}
  - {id: short, path: f.md, intent: "When?", scope: global, audience: [agent], hints: {token_estimate: 100}}
`

func load(t *testing.T, text string) *manifest.Manifest {
	t.Helper()
	m, ds := manifest.Parse([]byte(text), document.Limits{})
	if m == nil || diag.HasErrors(ds) {
		t.Fatal(ds)
	}
	return m
}

// ask makes requests as a question of the command line does, with the settings
// of base.
func ask(base query.Request) func(string) (query.Request, *query.Error) {
	return func(question string) (query.Request, *query.Error) {
		req := base
		req.Scorer = query.ScorerGuarded
		if req.Now.IsZero() {
			req.Now = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
		}
		var refused *query.Error
		req.Terms, refused = query.SplitQuestion(question)
		return req, refused
	}
}

func measure(t *testing.T, base query.Request, cases string) *Report {
	t.Helper()
	r, err := Run(t.Context(), load(t, fruit), parse(t, "cases:\n"+cases), ask(base))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The numbers of the package documentation, worked out by hand:
//
//	case      expected units        rank   1/rank
//	top       first in place 1      1      1
//	tie       second in place 2     2      1/2    its score is that of the first
//	three     third in place 3      3      1/3
//	four      fourth in place 4     4      1/4
//	several   places 4 and 2        2      1/2    the best of the two
//	nothing   no result at all      none   0
//	filtered  fifth did not match   none   0
//	both      first in place 1      1      1      and third is unwanted
//	absent    only not_expect: not ranked, and fifth is no result
//	present   only not_expect: not ranked, and fourth is unwanted
//
// Eight cases are ranked. Two have rank 1, and five have a rank of 3 or better.
// The sum of 1/rank is 1 + 1/2 + 1/3 + 1/4 + 1/2 + 1 = 43/12, and the mean 43/96.
func TestNumbers(t *testing.T) {
	r := measure(t, query.Request{}, `
  - {id: top, question: apple, expect: [first]}
  - {id: tie, question: apple, expect: [second], x-dkcp-review: draft}
  - {id: three, question: apple, expect: [third]}
  - {id: four, question: apple, expect: [fourth]}
  - {id: several, question: apple, expect: [fourth, second]}
  - {id: nothing, question: zeppelin, expect: [first]}
  - {id: filtered, question: apple, expect: [fifth]}
  - {id: both, question: apple, expect: [first], not_expect: [third]}
  - {id: absent, question: apple, not_expect: [fifth]}
  - {id: present, question: apple, not_expect: [fifth, fourth]}
`)
	if r.Ranked != 8 || r.HitsAt1 != 2 || r.HitsAt3 != 5 || r.Unwanted != 2 || r.Drafts != 1 || r.Scoring != query.ScorerGuarded {
		t.Errorf("%+v", r)
	}
	at1, ok1 := r.HitRateAt1()
	at3, ok3 := r.HitRateAt3()
	mrr, ok := r.MeanReciprocalRank()
	if !ok1 || !ok3 || !ok || at1 != 0.25 || at3 != 0.625 || math.Abs(mrr-43.0/96) > 1e-12 {
		t.Errorf("hit rate at 1 %v, at 3 %v, mean reciprocal rank %v", at1, at3, mrr)
	}
	ranks, misrouted := map[string]int{}, map[string]bool{}
	for i := range r.Cases {
		c := &r.Cases[i]
		ranks[c.Case.ID] = c.Rank
		if c.Misrouted() {
			misrouted[c.Case.ID] = true
		}
	}
	if want := map[string]int{"top": 1, "tie": 2, "three": 3, "four": 4, "several": 2, "nothing": 0, "filtered": 0, "both": 1, "absent": 0, "present": 0}; !reflect.DeepEqual(ranks, want) {
		t.Errorf("ranks %v, want %v", ranks, want)
	}
	if want := map[string]bool{"tie": true, "three": true, "four": true, "several": true, "nothing": true, "filtered": true}; !reflect.DeepEqual(misrouted, want) {
		t.Errorf("misroutes %v, want %v", misrouted, want)
	}
}

// Rule: a misroute says what came first and, for each expected unit, its place
// or the code of the step that left it out.
func TestResultSaysWhatCameFirst(t *testing.T) {
	r := measure(t, query.Request{}, `
  - {id: several, question: apple, expect: [fifth, second], not_expect: [third, short]}
  - {id: nothing, question: zeppelin, expect: [first]}
`)
	first := &Placed{UnitID: "first", Place: 1, Score: 5}
	if got := r.Cases[0]; !reflect.DeepEqual(got.First, first) ||
		!reflect.DeepEqual(got.Expected, []Placed{{UnitID: "fifth", Code: query.ExcludedNoMatch}, {UnitID: "second", Place: 2, Score: 5}}) ||
		!reflect.DeepEqual(got.Unwanted, []Placed{{UnitID: "third", Place: 3, Score: 3}}) {
		t.Errorf("%+v", got)
	}
	if got := r.Cases[1]; got.First != nil || !reflect.DeepEqual(got.Expected, []Placed{{UnitID: "first", Code: query.ExcludedNoMatch}}) {
		t.Errorf("%+v", got)
	}
}

// Rule: a place is one in the results as they are returned. With a limit of two
// the third unit has none, so it adds 0 to the sum and not 1/3, and it is not
// unwanted either.
func TestALimitTakesThePlaceAway(t *testing.T) {
	r := measure(t, query.Request{Limit: new(2)}, `
  - {id: a, question: apple, expect: [third]}
  - {id: b, question: apple, not_expect: [third]}
`)
	if r.ReciprocalSum != 0 || r.HitsAt3 != 0 || r.Unwanted != 0 || r.Cases[0].Expected[0].Code != query.ExcludedLimit {
		t.Errorf("%+v", r)
	}
}

// Rule: a filter applies to a case as to a query: an expected unit that it leaves
// out is a miss with the code of the filter, and no error.
func TestAFilterLeavesAnExpectedUnitOut(t *testing.T) {
	r := measure(t, query.Request{Audience: "agent"}, "  - {id: a, question: pear, expect: [fifth]}\n")
	if r.Cases[0].Rank != 0 || r.Cases[0].Expected[0].Code != query.ExcludedAudience {
		t.Errorf("%+v", r.Cases[0])
	}
}

// Rule: a summary that is returned in place of a unit gives that unit its place,
// for expect and for not_expect, and has the same place under its own id.
func TestASummaryStandsForItsUnit(t *testing.T) {
	r := measure(t, query.Request{MaxTokenBudget: new(int64(500))}, `
  - {id: unit, question: pear, expect: [fifth]}
  - {id: summary, question: pear, expect: [short]}
  - {id: unwanted, question: pear, not_expect: [fifth]}
`)
	if r.HitsAt1 != 2 || r.Unwanted != 1 || r.Cases[0].First.UnitID != "short" || r.Cases[0].Expected[0] != (Placed{UnitID: "fifth", Place: 1, Score: 5}) {
		t.Errorf("%+v", r)
	}
}

// Rule: without a ranked case there is no rate. It is not 0, which would miss
// every threshold, and not 1, which would pass every one.
func TestNoRankedCaseHasNoRate(t *testing.T) {
	r := measure(t, query.Request{}, "  - {id: a, question: apple, not_expect: [fifth]}\n")
	_, ok1 := r.HitRateAt1()
	_, ok3 := r.HitRateAt3()
	_, ok := r.MeanReciprocalRank()
	if ok1 || ok3 || ok || r.Ranked != 0 {
		t.Errorf("%+v", r)
	}
}

// Rule: a case that cannot be run is an error with a code and a position, never a
// miss, and all of them are reported together. An alias is not an id.
func TestRunRefusesACaseThatCannotBeRun(t *testing.T) {
	s := parse(t, `cases:
  - {id: a, question: apple, expect: [first, sixth]}
  - {id: b, question: apple, expect: [first], not_expect: [other]}
  - {id: c, question: "`+strings.Repeat("a", query.MaxTermLength+1)+`", expect: [first]}
`)
	_, err := Run(t.Context(), load(t, fruit), s, ask(query.Request{}))
	var invalid *InvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("got %v", err)
	}
	type found struct {
		code      diag.Code
		path      string
		line, col int
	}
	var got []found
	for _, d := range invalid.Diagnostics {
		got = append(got, found{d.Code, d.Path, d.Line, d.Column})
	}
	if want := []found{
		{diag.EvalUnitUnknown, "cases[0].expect[1]", 2, 46},
		{diag.EvalUnitUnknown, "cases[1].not_expect[0]", 3, 60},
		{query.CodeTermTooLong, "cases[2].question", 4, 23},
	}; !reflect.DeepEqual(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

// Rule: a request that the engine refuses is the error of the engine, with its
// code: it is about the settings and not about a case.
func TestRunPassesOnARefusedRequest(t *testing.T) {
	_, err := Run(t.Context(), load(t, fruit), parse(t, "cases:\n  - {id: a, question: apple, expect: [first]}\n"),
		ask(query.Request{SensitivityMax: "secret"}))
	var refused *query.Error
	if !errors.As(err, &refused) || refused.Code != query.CodeSensitivityMaxUnknown {
		t.Errorf("got %v", err)
	}
}

// Rule: a run that is cancelled gives no numbers.
func TestRunStopsWhenTheContextEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	report, err := Run(ctx, load(t, fruit), parse(t, "cases:\n  - {id: a, question: apple, expect: [first]}\n"), ask(query.Request{}))
	if report != nil || !errors.Is(err, context.Canceled) {
		t.Errorf("got %v, %v", report, err)
	}
}

// TestInvalidErrorWithoutDiagnostics: the type is exported, so its text must not depend on who made the value.
func TestInvalidErrorWithoutDiagnostics(t *testing.T) {
	if (&InvalidError{}).Error() == "" {
		t.Error("no text")
	}
}
