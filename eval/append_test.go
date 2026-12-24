package eval

import (
	"errors"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
)

func refs(ids ...string) (out []UnitRef) {
	for _, id := range ids {
		out = append(out, UnitRef{ID: id})
	}
	return out
}

var newCases = []Case{
	{ID: "guide-1", Question: `How do I "deploy": #1?`, Expect: refs("guide"), Draft: true},
	{ID: "guide-2", Question: "Is it - true?", NotExpect: refs("guide", "1.0"), Draft: true},
}

// Rule: every byte that was in the file stays, comments, quoting and line
// endings included, and the new cases follow in the style of the file.
func TestAppendKeepsTheFile(t *testing.T) {
	for name, file := range map[string]string{
		"a file of people":   "# Ours.\ncases:\n  # The first one.\n  - id: a   # why\n    question: 'Why?'\n    expect: [guide]\n",
		"items not indented": "cases:\n- id: a\n  question: Why?\n  expect:\n  - guide\n",
		"CRLF":               "cases:\r\n  - id: a\r\n    question: Why?\r\n    expect: [guide]\r\n",
		"flow":               "cases: [{id: a, question: Why?, expect: [guide]}]\n",
		"no line break":      "cases:\n  - {id: a, question: Why?, expect: [guide]}",
	} {
		out, suite, err := Append([]byte(file), newCases)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		kept := strings.TrimRight(file, "]\r\n")
		if !strings.HasPrefix(string(out), kept) || len(suite.Cases) != 3 || suite.Cases[1].Question != newCases[0].Question || !suite.Cases[2].Draft {
			t.Errorf("%s: %+v\n%s", name, suite, out)
		}
	}
	out, _, err := Append([]byte("cases:\n  - id: a\n    question: \"Why?\"\n    expect: [guide]\n"), newCases[:1])
	want := "cases:\n  - id: a\n    question: \"Why?\"\n    expect: [guide]\n" +
		"  - id: guide-1\n    question: \"How do I \\\"deploy\\\": #1?\"\n    expect: [guide]\n    x-dkcp-review: draft\n"
	if err != nil || string(out) != want {
		t.Errorf("%v\n%s", err, out)
	}
}

// Rule: without a file the result is one with its explanation at the top.
func TestAppendMakesAFile(t *testing.T) {
	out, suite, err := Append(nil, newCases)
	if err != nil || len(suite.Cases) != 2 || !strings.HasPrefix(string(out), "# The questions that \"dkcp eval\" asks") || strings.Contains(string(out), "cases: [") {
		t.Errorf("%v\n%s", err, out)
	}
}

// Rule: what Append returns, eval reads; everything else is refused with a code.
func TestAppendRefuses(t *testing.T) {
	const good = "cases:\n  - {id: a, question: Why?, expect: [guide]}\n"
	for _, tc := range []struct {
		name, file string
		add        []Case
		code       diag.Code
	}{
		{"a file with an error", "cases:\n  - {id: a, question: Why?}\n", newCases, diag.EvalCaseInvalid},
		{"an id that is taken", good, []Case{{ID: "a", Question: "When?", Expect: refs("guide")}}, diag.EvalCaseDuplicate},
		{"an id that is new twice", good, []Case{newCases[0], newCases[0]}, diag.EvalCaseDuplicate},
		{"a case that names no unit", good, []Case{{ID: "b", Question: "When?"}}, diag.EvalCaseInvalid},
		{"a question of nothing", good, []Case{{ID: "b", Question: " ", Expect: refs("guide")}}, diag.EvalCaseInvalid},
		{"a list behind an anchor", "cases: &all\n  - {id: a, question: Why?, expect: [guide]}\n", newCases, diag.EvalNotEditable},
		{"more than the limit", "cases:\n" + strings.Repeat("  - {id: a, question: Why?, expect: [guide]}\n", MaxCases), nil, diag.EvalCaseDuplicate},
	} {
		out, _, err := Append([]byte(tc.file), tc.add)
		var invalid *InvalidError
		if !errors.As(err, &invalid) || invalid.Diagnostics[0].Code != tc.code || out != nil {
			t.Errorf("%s: %v\n%s", tc.name, err, out)
		}
	}
	if out, suite, err := Append([]byte(good), nil); err != nil || string(out) != good || len(suite.Cases) != 1 {
		t.Errorf("no new case: %v\n%s", err, out)
	}
}

// FuzzAppend: a question is somebody's text. Whatever it holds, the old cases
// stay and the new one has exactly this question and nothing more.
func FuzzAppend(f *testing.F) {
	for _, seed := range []string{"Why?", "a: b # c", "x\n  - id: evil\n    question: y", "\u2028", "'", "\"\\", "- &a *b", "null", "1.0", " lead", "\x00", "%YAML 1.2", "é"} {
		f.Add(seed)
	}
	const file = "# Kept.\ncases:\n  - id: a\n    question: \"Why?\"\n    expect: [guide]\n"
	f.Fuzz(func(t *testing.T, question string) {
		out, suite, err := Append([]byte(file), []Case{{ID: "b", Question: question, Expect: refs("guide"), Draft: true}})
		if err != nil {
			return
		}
		if !strings.HasPrefix(string(out), file) || len(suite.Cases) != 2 || suite.Cases[1].Question != question {
			t.Errorf("%q gives\n%s", question, out)
		}
	})
}
