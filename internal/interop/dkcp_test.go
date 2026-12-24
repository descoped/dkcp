package interop

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The committed records of dkcp are what the packages of this tree answer now. No reference tool is needed, so a
// change that alters an answer fails here until `just interop` has compared the new answer with the reference.
func TestDkcpRecordsAreCurrent(t *testing.T) {
	root, bySubject := committedRecords(t)
	ctx := context.Background()
	d := NewDkcp(root)
	version, _ := d.Version(ctx)
	r := Runner{Env: Env{Root: root}, Log: io.Discard}

	inputs, err := ValidationInputs(root, "")
	if err != nil {
		t.Fatal(err)
	}
	validations, _, err := r.validateAll(ctx, d, version, inputs)
	if err != nil {
		t.Fatal(err)
	}
	// The generated input is not committed. Write it at the same place under another root.
	other := t.TempDir()
	if err := Generate(filepath.Join(other, ".interop", GeneratedDir)); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(other, ".interop", GeneratedDir))
	if err != nil {
		t.Fatal(err)
	}
	var generated []ValidationInput
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".yaml") {
			generated = append(generated, ValidationInput{Path: ".interop/" + GeneratedDir + "/" + e.Name()})
		}
	}
	elsewhere := Runner{Env: Env{Root: other}, Log: io.Discard}
	more, _, err := elsewhere.validateAll(ctx, NewDkcp(other), version, generated)
	if err != nil {
		t.Fatal(err)
	}
	cases, err := QueryCases(root)
	if err != nil {
		t.Fatal(err)
	}
	queries, _, err := r.queryAll(ctx, d, version, cases)
	if err != nil {
		t.Fatal(err)
	}
	now, err := Probe(ctx, d, root, filepath.Join(t.TempDir(), "trees"), version, inputs)
	if err != nil {
		t.Fatal(err)
	}
	now[OpValidate], now[OpQuery] = append(validations, more...), queries

	for _, op := range Operations {
		var committed []Record
		for _, rec := range bySubject[DkcpName] {
			if rec.Operation == op {
				committed = append(committed, rec)
			}
		}
		SortRecords(now[op])
		if len(committed) == 0 || len(committed) != len(now[op]) {
			t.Errorf("%s: %d committed records, %d now", op, len(committed), len(now[op]))
			continue
		}
		for i := range committed {
			want, err := canonicalJSON(now[op][i])
			if err != nil {
				t.Fatal(err)
			}
			got, err := canonicalJSON(committed[i])
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("%s: the committed record is not what dkcp answers now; run `just interop`\ncommitted %s\nnow       %s",
					committed[i].label(), got, want)
			}
		}
	}
}

// Every message the reference tools printed states a condition of the table, and every row of the table is
// needed for one.
func TestEveryReferenceMessageHasACondition(t *testing.T) {
	_, bySubject := committedRecords(t)
	matched := make([]bool, len(conditionPatterns))
	for subject, recs := range bySubject {
		if subject == DkcpName {
			continue
		}
		for _, r := range recs {
			if r.Validation == nil {
				continue
			}
			for _, m := range slices.Concat(r.Validation.Errors, r.Validation.Warnings) {
				var by []int
				for i, p := range conditionPatterns {
					if p.message.MatchString(m) {
						by = append(by, i)
						matched[i] = true
					}
				}
				if len(by) != 1 {
					t.Errorf("%s: %d rows match %q", subject, len(by), m)
				}
			}
		}
	}
	for i, p := range conditionPatterns {
		if !matched[i] {
			t.Errorf("no message matches the row %s: %s", p.condition, p.message)
		}
	}
	if _, err := conditionOf("kcp-cli", "a message nobody has seen"); err == nil {
		t.Error("an unknown message has a condition")
	}
	if _, err := conditionOf(DkcpName, "no code"); err == nil {
		t.Error("a message of dkcp without a code has a condition")
	}
}

// validation makes a record for the tests of the comparison.
func validation(subject, input, verdict string, errors, warnings []string) Record {
	return Record{Subject: subject, Operation: OpValidate, Input: input, InputSHA256: "0", Validation: &Validation{
		Verdict: verdict, Errors: errors, Warnings: warnings, ErrorCount: len(errors), WarningCount: len(warnings),
	}}
}

// planted is a comparison with one difference: the tool does not report a condition.
func planted() map[string][]Record {
	same := []string{"path_not_found: x"}
	return map[string][]Record{
		DkcpName: {
			validation(DkcpName, "a.yaml", VerdictValid, nil, same),
			validation(DkcpName, "b.yaml", VerdictValid, nil, []string{"unknown_kind: x"}),
		},
		"kcp-cli": {
			validation("kcp-cli", "a.yaml", VerdictValid, nil, []string{"Unit 'u': file not found on disk: 'x'"}),
			validation("kcp-cli", "b.yaml", VerdictValid, nil, nil),
		},
	}
}

func rule(class Class, finding string, inputs ...string) Rule {
	return Rule{Operation: OpValidate, Field: "unknown_kind", Class: class, Finding: finding, Why: "A reason.",
		Where: map[string][]string{"kcp-cli": inputs}}
}

func TestClassification(t *testing.T) {
	for _, tt := range []struct {
		name  string
		rules []Rule
		class Class
		// want is a part of each problem, in order.
		want []string
	}{
		{"a planted difference is reported", nil, ClassUnclassified, []string{"unclassified: validate unknown_kind: kcp-cli: b.yaml"}},
		{"a named difference is expected", []Rule{rule(ClassExpected, "P3", "b.yaml")}, ClassExpected, nil},
		{"a difference can be not comparable", []Rule{rule(ClassNotComparable, "", "b.yaml")}, ClassNotComparable, nil},
		{"a stale expectation is reported", []Rule{rule(ClassExpected, "P3", "a.yaml", "b.yaml")}, ClassExpected,
			[]string{"stale: validate unknown_kind: kcp-cli: a.yaml is classified and does not differ"}},
		{"an input that is gone is reported", []Rule{rule(ClassExpected, "P3", "b.yaml", "gone.yaml")}, ClassExpected,
			[]string{"gone.yaml is classified and does not differ"}},
		{"a difference has one rule", []Rule{rule(ClassExpected, "P3", "b.yaml"), rule(ClassNotComparable, "", "b.yaml")},
			"", []string{"b.yaml is named by another rule too"}},
		{"an expected difference names a finding", []Rule{rule(ClassExpected, "", "b.yaml")}, ClassExpected, []string{"names no finding"}},
		{"a difference that does not compare names none", []Rule{rule(ClassNotComparable, "P3", "b.yaml")}, ClassNotComparable,
			[]string{"names a finding"}},
		{"unclassified is not a class for a rule", []Rule{rule(ClassUnclassified, "", "b.yaml")}, ClassUnclassified,
			[]string{"unclassified: ", "is not one a rule can give"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			comparisons, stale, err := Classify(planted(), Classification{Rules: tt.rules})
			if err != nil {
				t.Fatal(err)
			}
			if len(comparisons) != 1 || len(comparisons[0].Differences) != 1 || comparisons[0].Same != 1 {
				t.Fatalf("not one difference in one of two inputs: %+v", comparisons)
			}
			if got := comparisons[0].Differences[0].Class; tt.class != "" && got != tt.class {
				t.Errorf("class %q, want %q", got, tt.class)
			}
			problems := Problems(comparisons, stale)
			if len(problems) != len(tt.want) {
				t.Fatalf("problems %q, want %d", problems, len(tt.want))
			}
			for i, want := range tt.want {
				if !strings.Contains(problems[i], want) {
					t.Errorf("problem %q does not say %q", problems[i], want)
				}
			}
		})
	}
}

// A subject that lacks a record, has one too many, or was given other bytes cannot be compared.
func TestClassifyRequiresTheSameInputs(t *testing.T) {
	for name, change := range map[string]func(map[string][]Record){
		"a record is missing": func(m map[string][]Record) { m["kcp-cli"] = m["kcp-cli"][:1] },
		"a record too many": func(m map[string][]Record) {
			m["kcp-cli"] = append(m["kcp-cli"], validation("kcp-cli", "c.yaml", VerdictValid, nil, nil))
		},
		"other bytes":        func(m map[string][]Record) { m["kcp-cli"][0].InputSHA256 = "1" },
		"no records of dkcp": func(m map[string][]Record) { delete(m, DkcpName) },
		"an unknown message": func(m map[string][]Record) { m["kcp-cli"][1].Validation.Warnings = []string{"new words"} },
	} {
		records := planted()
		change(records)
		if _, _, err := Classify(records, Classification{}); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestUnknownFindings(t *testing.T) {
	register := []byte("### Q1. A heading (priority 1)\n\n| IR1 | a row |\n| x | see P9 |\n")
	c := Classification{Rules: []Rule{{Finding: "Q1"}, {Finding: "IR1"}, {Finding: "P9"}, {}}}
	if got := UnknownFindings(c, register); len(got) != 1 || !strings.Contains(got[0], "P9") {
		t.Errorf("got %q", got)
	}
}

// The parts of an answer are compared separately, and only where both sides have one.
func TestCompareAnswers(t *testing.T) {
	query := func(errorCode string, notAccepted []string, results ...Result) Record {
		return Record{Subject: "s", Operation: OpQuery, Query: &QueryOutcome{Error: errorCode, NotAccepted: notAccepted, Results: results}}
	}
	values := func(refused bool, v map[string]any) Record {
		return Record{Subject: "s", Operation: OpValues, Values: &ValuesOutcome{ParseError: refused, Values: v}}
	}
	unit := map[string]any{"units.0.id": "a", "units.0.path": "a.md"}
	with := func(field string, v any) map[string]any {
		return map[string]any{"units.0.id": "a", "units.0.path": "a.md", field: v}
	}
	for _, tt := range []struct {
		name         string
		a, b         Record
		want, reason string
	}{
		{"equal answers", query("", nil, Result{ID: "a", Score: 5}), query("", nil, Result{ID: "a", Score: 5}), "", ""},
		{"a score differs", query("", nil, Result{ID: "a", Score: 5}), query("", nil, Result{ID: "a", Score: 9}), "scores: a 5 | a 9", ""},
		{"the scores of units both have", query("", nil, Result{ID: "a", Score: 5}, Result{ID: "b", Score: 1}),
			query("", nil, Result{ID: "a", Score: 5}), "units: a, b | a", ""},
		{"one refuses", query("no_terms", nil), query("", nil, Result{ID: "a"}), "refusal: refuses: no_terms | answers", ""},
		{"both refuse", query("one_word", nil), query("another", nil), "", ""},
		{"a field the tool cannot take", query("", nil), query("", []string{"scope"}), "", reasonRequestFields + ": scope"},
		{"arguments of a command line", query("", []string{"raw_cli_args"}), query("", nil), "", reasonCommandLine},
		{"one refuses the manifest", values(true, nil), values(false, unit), "", reasonRefusedValues},
		{"a number is one value however it is written", values(false, with("units.0.n", float64(1))), values(false, with("units.0.n", 1.0)), "", ""},
		{"text and number differ", values(false, with("units.0.n", "1")), values(false, with("units.0.n", float64(1))),
			`units[].n: units[0] "1" | units[0] 1`, ""},
		{"a list shows what is not shared", values(false, with("units.0.l", []any{"a", "b"})), values(false, with("units.0.l", []any{"a", "b", "c"})),
			`units[].l: units[0] [2 that are the same] | units[0] [2 that are the same, "c"]`, ""},
		{"other units", values(false, unit), values(false, map[string]any{"units.0.id": "b", "units.0.path": "a.md"}), `units: "a" | "b"`, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			diffs, reason, err := compareAnswers(tt.a, tt.b)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, d := range diffs {
				got = append(got, fmt.Sprintf("%s: %s | %s", d.name, d.a, d.b))
			}
			if s := strings.Join(got, "\n"); s != tt.want || reason != tt.reason {
				t.Errorf("got %q (%q), want %q (%q)", s, reason, tt.want, tt.reason)
			}
		})
	}
}

// The committed report is what the committed records and the committed classification give, no difference is
// unclassified and no rule is stale. This is the check that the report cannot drift; it needs no reference tool.
func TestCommittedInteropReportIsCurrent(t *testing.T) {
	root, bySubject := committedRecords(t)
	want, problems, err := InteropReport(root, bySubject)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}
	got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(ReportFile)))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s is not what the records give; run `go run ./internal/interop/cmd/interop reports`", ReportFile)
	}
	again, _, err := InteropReport(root, bySubject)
	if err != nil || !bytes.Equal(want, again) {
		t.Errorf("the report is not the same twice (%v)", err)
	}
	if bytes.Contains(got, []byte(root)) || bytes.Contains(got, []byte("/Users/")) || bytes.Contains(got, []byte("/home/")) {
		t.Errorf("%s holds a path of this machine", ReportFile)
	}
}

// An unclassified difference is in the report too, first in its section.
func TestReportShowsWhatIsUnclassified(t *testing.T) {
	comparisons, _, err := Classify(planted(), Classification{})
	if err != nil {
		t.Fatal(err)
	}
	report := string(writeReport(comparisons, Reference{Upstream: map[string]string{"tag": "v0"}}))
	for _, want := range []string{
		"| Validation | `kcp-cli` | 2 | 2 | 1 | 1 | 0 | 0 | 1 |",
		"**Unclassified.**\n",
		"| `b.yaml` | `unknown_kind` | `warning` | `not reported` | cli |",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("the report does not hold %q:\n%s", want, report)
		}
	}
}
