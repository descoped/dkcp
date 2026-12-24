package eval

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/descoped/dkcp/query"
)

// Rule: the part of a case follows from what its question asks and from nothing
// else, and it is the same for ever: a part that moved would show a model what
// was held out before.
func TestHeldOutIsStable(t *testing.T) {
	for question, want := range map[string]bool{
		"How do I roll back?":             false,
		"Which ports are open?":           true,
		"What does exit code 2 mean?":     false,
		"Can I install it with Homebrew?": true,
		"Who may read the audit log?":     false,
		"apple":                           false,
	} {
		c := Case{ID: "a", Question: question}
		if c.HeldOut() != want {
			t.Errorf("%q: held out %v", question, !want)
		}
	}
	for _, same := range []string{"how do i ROLL back", "  How do I roll back?!", "Roll back: how do I?", "\"How\" do I roll, roll back?"} {
		if QuestionKey(same) != QuestionKey("How do I roll back?") {
			t.Errorf("%q has the key %q", same, QuestionKey(same))
		}
	}
	if QuestionKey("How do I roll back?") == QuestionKey("How do I roll?") {
		t.Error("two questions have one key")
	}
	held := 0
	for i := range 3000 {
		if c := (Case{Question: fmt.Sprintf("Question number %d?", i)}); c.HeldOut() {
			held++
		}
	}
	if held < 900 || held > 1100 {
		t.Errorf("%d of 3000 are held out", held)
	}
	// A question that no query takes has a part too.
	QuestionKey(strings.Repeat("a", query.MaxTermLength+1))
}

// Rule: the numbers of a part are those of a file with these cases only, and the
// two parts add up to the whole.
func TestPart(t *testing.T) {
	r := measure(t, query.Request{}, `
  - {id: a, question: apple, expect: [first]}
  - {id: b, question: apple, expect: [second], x-dkcp-review: draft}
  - {id: c, question: apple, not_expect: [fourth]}
`)
	one := r.Part(func(c *Case) bool { return c.ID != "a" })
	other := r.Part(func(c *Case) bool { return c.ID == "a" })
	if one.Ranked != 1 || one.HitsAt1 != 0 || one.ReciprocalSum != 0.5 || one.Unwanted != 1 || one.Drafts != 1 || len(one.Cases) != 2 || one.Scoring != r.Scoring {
		t.Errorf("%+v", one)
	}
	if other.Ranked+one.Ranked != r.Ranked || other.ReciprocalSum+one.ReciprocalSum != r.ReciprocalSum {
		t.Errorf("%+v and %+v of %+v", one, other, r)
	}
}

// Rule: no rank is the worst rank.
func TestCompare(t *testing.T) {
	for _, tc := range []struct {
		before, after int
		better, worse bool
	}{
		{0, 5, true, false}, {5, 0, false, true}, {2, 1, true, false}, {1, 2, false, true}, {0, 0, false, false}, {3, 3, false, false},
	} {
		d := Difference{Before: tc.before, After: tc.after}
		if d.Better() != tc.better || d.Worse() != tc.worse {
			t.Errorf("%d to %d: better %v, worse %v", tc.before, tc.after, d.Better(), d.Worse())
		}
	}
	c := []Case{{ID: "same"}, {ID: "moved"}, {ID: "unwanted"}, {ID: "still"}}
	place := func(ids ...string) (out []Placed) {
		for _, id := range ids {
			out = append(out, Placed{UnitID: id, Place: 2})
		}
		return out
	}
	before := &Report{Cases: []Result{{Case: &c[0], Rank: 1}, {Case: &c[1], Rank: 2}, {Case: &c[2], Unwanted: place("x")}, {Case: &c[3], Unwanted: place("x", "y")}}}
	after := &Report{Cases: []Result{{Case: &c[0], Rank: 1}, {Case: &c[1], Rank: 1}, {Case: &c[2], Unwanted: place("y")}, {Case: &c[3], Unwanted: place("y")}}}
	want := []Difference{{Case: &c[1], Before: 2, After: 1}, {Case: &c[2], NewUnwanted: []string{"y"}, GoneUnwanted: []string{"x"}}, {Case: &c[3], GoneUnwanted: []string{"x"}}}
	if got := Compare(before, after); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
