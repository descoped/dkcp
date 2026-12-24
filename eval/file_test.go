package eval

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/sync"
)

// parse reads a file of cases that must have no error.
func parse(t *testing.T, text string) *Suite {
	t.Helper()
	s, ds := Parse([]byte(text))
	if s == nil || len(ds) > 0 {
		t.Fatalf("the file was refused: %v", ds)
	}
	return s
}

// Rule: every field is read, with the positions that a later error needs, and a
// case can have expect, not_expect or both.
func TestParse(t *testing.T) {
	got := parse(t, `cases:
  - id: rollback
    question: "How do I roll back?"
    expect: [deploy, 2026]
    not_expect: [ftp]
  - {id: 7, question: yes, expect: [], not_expect: [ftp], x-dkcp-review: draft}
`)
	want := &Suite{Cases: []Case{
		{ID: "rollback", Question: "How do I roll back?", Line: 3, Column: 15,
			Expect: []UnitRef{{"deploy", 4, 14}, {"2026", 4, 22}}, NotExpect: []UnitRef{{"ftp", 5, 18}}},
		{ID: "7", Question: "yes", Line: 6, Column: 23, NotExpect: []UnitRef{{"ftp", 6, 53}}, Draft: true},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

// Rule: the marker is the one that marks a unit, so one word means one thing in
// both files.
func TestReviewMarkerIsThatOfAUnit(t *testing.T) {
	if ReviewField != sync.ReviewField || ReviewDraft != sync.ReviewDraft {
		t.Errorf("%s: %s, and a unit has %s: %s", ReviewField, ReviewDraft, sync.ReviewField, sync.ReviewDraft)
	}
}

// Rule: a file that is not read in full is refused, with a stable code and the
// position of what is wrong.
func TestParseRefuses(t *testing.T) {
	const ok = "cases:\n  - id: a\n    question: Why?\n    expect: [u]\n"
	for name, c := range map[string]struct {
		text      string
		code      diag.Code
		path      string
		line, col int
	}{
		"not YAML":                    {"cases: [", diag.InvalidYAML, "", 2, 1},
		"an empty file":               {"", diag.EmptyDocument, "", 0, 0},
		"a list at the top":           {"- a\n", diag.RootNotMapping, "", 1, 1},
		"no cases":                    {"{}\n", diag.EvalCasesMissing, "cases", 1, 1},
		"cases without a value":       {"cases:\n", diag.EvalCasesMissing, "cases", 1, 7},
		"cases is empty":              {"cases: []\n", diag.EvalCasesMissing, "cases", 1, 8},
		"cases is text":               {"cases: none\n", diag.EvalCasesMissing, "cases", 1, 8},
		"an unknown field":            {ok + "version: 2\n", diag.EvalFieldUnknown, "version", 5, 1},
		"an unknown field of a case":  {ok + "    expected: [u]\n", diag.EvalFieldUnknown, "cases[0].expected", 5, 5},
		"a field twice":               {ok + "    id: b\n", diag.DuplicateKey, "", 5, 5},
		"a duplicate id":              {ok + "  - id: a\n    question: What?\n    expect: [u]\n", diag.EvalCaseDuplicate, "cases[1].id", 5, 9},
		"a case that is text":         {"cases: [why]\n", diag.EvalCaseInvalid, "cases[0]", 1, 9},
		"no id":                       {"cases:\n  - question: Why?\n    expect: [u]\n", diag.EvalCaseInvalid, "cases[0]", 2, 5},
		"an id without a value":       {"cases:\n  - id:\n    question: Why?\n    expect: [u]\n", diag.EvalCaseInvalid, "cases[0].id", 2, 8},
		"no question":                 {"cases:\n  - id: a\n    expect: [u]\n", diag.EvalCaseInvalid, "cases[0]", 2, 5},
		"a blank question":            {"cases:\n  - id: a\n    question: \" \"\n    expect: [u]\n", diag.EvalCaseInvalid, "cases[0].question", 3, 15},
		"a misspelled expect":         {"cases:\n  - id: a\n    question: Why?\n    expects: [u]\n", diag.EvalFieldUnknown, "cases[0].expects", 4, 5},
		"no unit":                     {"cases:\n  - id: a\n    question: Why?\n", diag.EvalCaseInvalid, "cases[0]", 2, 5},
		"no unit in the lists":        {"cases:\n  - id: a\n    question: Why?\n    expect: []\n", diag.EvalCaseInvalid, "cases[0]", 2, 5},
		"expect is text":              {"cases:\n  - id: a\n    question: Why?\n    expect: u\n", diag.EvalCaseInvalid, "cases[0].expect", 4, 13},
		"an entry that is no id":      {"cases:\n  - id: a\n    question: Why?\n    expect: [[u]]\n", diag.EvalCaseInvalid, "cases[0].expect[0]", 4, 14},
		"a unit twice in a list":      {"cases:\n  - id: a\n    question: Why?\n    expect: [u, u]\n", diag.EvalCaseInvalid, "cases[0].expect[1]", 4, 17},
		"a unit in both lists":        {ok + "    not_expect: [u]\n", diag.EvalCaseInvalid, "cases[0].not_expect[0]", 5, 18},
		"a marker that is no draft":   {ok + "    x-dkcp-review: changed\n", diag.EvalCaseInvalid, "cases[0].x-dkcp-review", 5, 20},
		"a marker without a value":    {ok + "    x-dkcp-review:\n", diag.EvalCaseInvalid, "cases[0].x-dkcp-review", 5, 19},
		"a file over the size limit":  {ok + strings.Repeat("#\n", MaxFileBytes/2), diag.TooLarge, "", 0, 0},
		"more cases than the limit":   {"cases: [" + strings.Repeat("a,", MaxCases+1) + "]\n", diag.EvalTooManyCases, "cases", 1, 8},
		"a tag that is not core YAML": {"cases: !!python/object []\n", diag.UnsupportedTag, "", 1, 8},
	} {
		t.Run(name, func(t *testing.T) {
			s, ds := Parse([]byte(c.text))
			if s != nil || len(ds) != 1 {
				t.Fatalf("got %v and %v, want one diagnostic", s, ds)
			}
			d := ds[0]
			if d.Severity != diag.SeverityError || d.Code != c.code || d.Path != c.path || d.Line != c.line || d.Column != c.col {
				t.Errorf("got %v, want %s at %d:%d %s", d, c.code, c.line, c.col, c.path)
			}
		})
	}
}

// Rule: the limit on the number of cases is inclusive.
func TestParseReadsTheLimit(t *testing.T) {
	var b strings.Builder
	b.WriteString("cases:\n")
	for i := range MaxCases {
		fmt.Fprintf(&b, "- {id: c%d, question: Why?, expect: [u]}\n", i)
	}
	if got := len(parse(t, b.String()).Cases); got != MaxCases {
		t.Errorf("%d cases, want %d", got, MaxCases)
	}
}

func FuzzParse(f *testing.F) {
	f.Add("cases:\n  - id: a\n    question: Why?\n    expect: [u]\n    x-dkcp-review: draft\n")
	f.Add("cases: [{}, a, [], {id: , expect: }]\n")
	f.Add("a: &a [u]\ncases: [{id: *a, question: *a, expect: *a, not_expect: *a}]\n")
	f.Fuzz(func(t *testing.T, text string) {
		s, ds := Parse([]byte(text))
		if (s == nil) != diag.HasErrors(ds) || s != nil && len(ds) > 0 {
			t.Errorf("a suite: %v, and %v", s != nil, ds)
		}
	})
}
