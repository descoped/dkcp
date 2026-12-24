package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/descoped/dkcp/query"
)

const evalManifest = "testdata/eval/knowledge.yaml"

// decodeEval reads a --json document of eval and refuses a member that the type
// of the command does not have.
func decodeEval(t *testing.T, out string) evalJSON {
	t.Helper()
	var doc evalJSON
	dec := json.NewDecoder(strings.NewReader(out))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return doc
}

// TestEvalOutput pins the text and the JSON output of eval, and the exit code.
func TestEvalOutput(t *testing.T) {
	for _, tc := range []struct {
		name, golden string
		args         []string
		exit         int
	}{
		{"the default file", "measured", nil, ExitOK},
		{"thresholds that are missed", "missed", []string{"--min-hit-at-1", "0.9", "--min-hit-at-3", "0.75", "--max-unwanted", "0"}, ExitFindings},
		{"no case with expect", "only-not-expect", []string{"--eval", "testdata/eval/only-not-expect.yaml"}, ExitOK},
		{"a unit that does not exist, and a question without a term", "unknown", []string{"--eval", "testdata/eval/unknown.yaml"}, ExitUsage},
		{"a field that does not exist", "malformed", []string{"--eval", "testdata/eval/malformed.yaml"}, ExitUsage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"eval", "--now", fixedNow, evalManifest}, tc.args...)
			code, out, errOut := run(t, args...)
			if code != tc.exit || (out == "") != (tc.exit == ExitUsage) || (errOut == "") == (tc.exit == ExitUsage) {
				t.Errorf("exit %d, want %d\nstdout %q\nstderr %q", code, tc.exit, out, errOut)
			}
			checkGolden(t, "eval/"+tc.golden+".txt", out+errOut)
			jcode, jout, jerr := run(t, append(args, "--json")...)
			if jcode != tc.exit || jerr != "" {
				t.Errorf("--json: exit %d, want %d, stderr %q", jcode, tc.exit, jerr)
			}
			if tc.exit != ExitUsage {
				decodeEval(t, jout)
			}
			checkGolden(t, "eval/"+tc.golden+".json", jout)
		})
	}
}

// TestEvalThresholds: a number equal to its threshold passes, and 0 is a
// threshold like any other. The case file has four ranked cases, with the ranks 1,
// 2, none and 1: the hit rate at 1 is 2/4 and at 3 it is 3/4. Two cases have an
// unwanted unit.
func TestEvalThresholds(t *testing.T) {
	for _, tc := range []struct {
		args []string
		exit int
	}{
		{[]string{"--min-hit-at-1", "0.5", "--min-hit-at-3", "0.75", "--max-unwanted", "2"}, ExitOK},
		{[]string{"--min-hit-at-1", "0.51"}, ExitFindings},
		{[]string{"--min-hit-at-3", "0.76"}, ExitFindings},
		{[]string{"--max-unwanted", "1"}, ExitFindings},
		{[]string{"--min-hit-at-1", "0"}, ExitOK},
	} {
		if code, out, errOut := run(t, append([]string{"eval", "--now", fixedNow, evalManifest}, tc.args...)...); code != tc.exit {
			t.Errorf("%v: exit %d, want %d\n%s%s", tc.args, code, tc.exit, out, errOut)
		}
	}
}

// TestEvalThresholdIsNotARoundingQuestion: a rate that has no exact float, 4 of
// 5, reaches the threshold 0.8.
func TestEvalThresholdIsNotARoundingQuestion(t *testing.T) {
	cases := "cases:\n"
	for i, unit := range []string{"deploy-runbook", "deploy-runbook", "deploy-runbook", "deploy-runbook", "api-auth"} {
		cases += "  - {id: c" + string(rune('0'+i)) + ", question: \"How do I deploy?\", expect: [" + unit + "]}\n"
	}
	file := filepath.Join(t.TempDir(), "eval.yaml")
	if err := os.WriteFile(file, []byte(cases), 0o600); err != nil {
		t.Fatal(err)
	}
	for threshold, want := range map[string]int{"0.8": ExitOK, "0.8000001": ExitFindings} {
		code, out, errOut := run(t, "eval", "--now", fixedNow, "--eval", file, "--min-hit-at-1", threshold, evalManifest)
		if code != want || !strings.Contains(out, "0.800 (4 of 5)") {
			t.Errorf("%s: exit %d, want %d\n%s%s", threshold, code, want, out, errOut)
		}
	}
}

// TestEvalAnswersAsQueryDoes: under every kind of flag, the first result and the
// places of a case are those that "dkcp query" gives for the same question, also
// over a composed manifest.
func TestEvalAnswersAsQueryDoes(t *testing.T) {
	const questions = `"How do I deploy?", "authentication", "login tokens for 2024", "What is the cluster?", "zeppelin"`
	for _, tc := range []struct {
		manifest, expect string
		flags            []string
	}{
		{evalManifest, "deploy-runbook, deploy-tldr, cluster-setup, api-auth, old-deploy, ftp-deploy", nil},
		{evalManifest, "deploy-runbook, cluster-setup, api-auth", []string{"--scorer", "baseline"}},
		{evalManifest, "deploy-runbook, cluster-setup, api-auth", []string{"--audience", "operator"}},
		{evalManifest, "deploy-runbook, old-deploy, ftp-deploy", []string{"--as-of", "2024-06-01", "--include-deprecated"}},
		{evalManifest, "deploy-tldr, cluster-setup, api-auth", []string{"--max-token-budget", "1500"}},
		{evalManifest, "deploy-runbook, deploy-tldr, cluster-setup", []string{"--limit", "1"}},
		{composedManifest, "deploy-guide", nil},
	} {
		t.Run(tc.manifest+" "+strings.Join(tc.flags, " "), func(t *testing.T) {
			asked := strings.Split(strings.Trim(questions, `"`), `", "`)
			var cases strings.Builder
			cases.WriteString("cases:\n")
			for i, q := range asked {
				cases.WriteString("  - {id: c" + string(rune('0'+i)) + ", question: \"" + q + "\", expect: [" + tc.expect + "]}\n")
			}
			file := t.TempDir() + "/cases.yaml"
			writeFile(t, file, cases.String())
			flags := append([]string{"--json", "--now", fixedNow}, tc.flags...)
			code, out, errOut := run(t, append(append([]string{"eval"}, flags...), "--eval", file, tc.manifest)...)
			if code != ExitOK {
				t.Fatalf("exit %d, stderr %q\n%s", code, errOut, out)
			}
			doc := decodeEval(t, out)
			for i, q := range asked {
				_, out, _ := run(t, append(append([]string{"query"}, flags...), "--manifest", tc.manifest, q)...)
				answer := decodeQuery(t, out)
				got := doc.Results[i]
				if doc.Scoring != answer.Scoring || (got.First == nil) != (len(answer.Results) == 0) ||
					got.First != nil && (got.First.UnitID != answer.Results[0].UnitID || got.First.Score != answer.Results[0].Score) {
					t.Errorf("%q: first %+v by %s, and query gives %+v by %s", q, got.First, doc.Scoring, answer.Results, answer.Scoring)
				}
				for _, p := range got.Expected {
					place, code := queryPlace(answer, p.UnitID)
					if (p.Place == nil) != (place == 0) || p.Place != nil && *p.Place != place || p.Code != code {
						t.Errorf("%q: %s has %v %q, and query gives %d %q", q, p.UnitID, p.Place, p.Code, place, code)
					}
				}
			}
		})
	}
}

// queryPlace is the place of a unit in the answer of query, or why it was left
// out.
func queryPlace(answer queryJSON, id string) (place int, code string) {
	for i, r := range answer.Results {
		if r.UnitID == id || r.SubstitutedFor == id {
			return i + 1, ""
		}
	}
	for _, e := range answer.Excluded {
		if e.UnitID == id {
			return 0, e.Code
		}
	}
	return 0, "not in the answer"
}

// TestEvalReportsTheCompositionWarnings: what the composition warns of is
// printed as "dkcp query" prints it.
func TestEvalReportsTheCompositionWarnings(t *testing.T) {
	file := t.TempDir() + "/cases.yaml"
	writeFile(t, file, "cases:\n  - {id: a, question: deploy, expect: [deploy-guide]}\n")
	_, out, _ := run(t, "eval", "--json", "--now", fixedNow, "--eval", file, composedManifest)
	_, queried, _ := run(t, "query", "--json", "--now", fixedNow, "--manifest", composedManifest, "deploy")
	got, want := decodeEval(t, out).Warnings, decodeQuery(t, queried).Warnings
	if len(got) == 0 || len(got) != len(want) || got[0] != want[0] {
		t.Errorf("%v, want %v", got, want)
	}
}

// TestEvalDefaultFileStaysInTheDirectory: the default file is read through the
// directory of the manifest, so a link in a checkout cannot name another file.
func TestEvalDefaultFileStaysInTheDirectory(t *testing.T) {
	project(t)
	outside := t.TempDir() + "/eval.yaml"
	writeFile(t, outside, "cases:\n  - {id: a, question: deploy, expect: [guide]}\n")
	writeFile(t, ".kcp/keep", "")
	if !symlink(t, outside, ".kcp/eval.yaml") {
		t.Skip("no symbolic link on this system")
	}
	if code, out, errOut := run(t, "eval"); code != ExitUsage || out != "" || !strings.HasSuffix(errOut, "["+CodeFileUnreadable+"]\n") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	// Named by the user, the same file is read.
	if code, _, errOut := run(t, "eval", "--eval", outside); code != ExitOK {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

// TestEvalUsesTheGuardedScorer: a question of a case gets the scorer of a
// question and not the one of explicit terms.
func TestEvalUsesTheGuardedScorer(t *testing.T) {
	_, out, _ := run(t, "eval", "--json", evalManifest)
	if got := decodeEval(t, out).Scoring; got != query.ScorerGuarded {
		t.Errorf("scorer %q", got)
	}
}
