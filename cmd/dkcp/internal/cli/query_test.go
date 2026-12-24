package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
	"github.com/descoped/dkcp/signature"
)

const (
	queryManifest    = "testdata/query/knowledge.yaml"
	composedManifest = "testdata/query/composed.yaml"
)

// decodeQuery reads a --json document of query with the package's own type
// and refuses a member it does not have.
func decodeQuery(t *testing.T, out string) queryJSON {
	t.Helper()
	var doc queryJSON
	dec := json.NewDecoder(strings.NewReader(out))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return doc
}

// responseOf is the document as a response of package query.
func responseOf(doc queryJSON) query.Response {
	resp := query.Response{Error: doc.Error, Scoring: doc.Scoring, Semantic: doc.Semantic, Excluded: doc.Excluded, LoadOrder: doc.LoadOrder,
		BudgetExact: doc.BudgetExact, BudgetUsed: doc.BudgetUsed, Warnings: doc.Warnings}
	if doc.Results != nil {
		resp.Results = make([]query.Result, len(doc.Results))
	}
	for i, r := range doc.Results {
		resp.Results[i] = r.Result
	}
	return resp
}

// TestQueryJSONHasTheMembersOfTheResponse: a member that package query adds
// is not lost by the command, and the order is that of the package.
func TestQueryJSONHasTheMembersOfTheResponse(t *testing.T) {
	members := func(v any) (names []string) {
		typ := reflect.TypeOf(v)
		for i := range typ.NumField() {
			names = append(names, typ.Field(i).Tag.Get("json"))
		}
		return names
	}
	if got, want := members(queryJSON{}), append(members(query.Response{}), "manifests,omitzero", "hybrid,omitzero", "diagnostics,omitempty"); !reflect.DeepEqual(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

func resultIDs(resp query.Response) string {
	ids := make([]string, len(resp.Results))
	for i, r := range resp.Results {
		ids[i] = r.UnitID
	}
	return strings.Join(ids, " ")
}

// TestQueryOutput pins the text and the JSON output of query, and the exit
// code, with one case for each thing the output can show.
func TestQueryOutput(t *testing.T) {
	for _, tc := range []struct {
		name, golden, manifest string
		args                   []string
		exit                   int
	}{
		{"a question", "question", queryManifest, []string{"How do I deploy?"}, ExitOK},
		{"terms, a caution and an alias", "terms", queryManifest, []string{"--term", "login", "--term", "kubernetes"}, ExitOK},
		{"what was left out", "excluded", queryManifest, []string{"--show-excluded", "--audience", "operator", "deploy"}, ExitOK},
		{"a budget and a summary", "budget", queryManifest, []string{"--max-token-budget", "1500", "deploy"}, ExitOK},
		{"a budget that is a lower bound", "budget-inexact", queryManifest, []string{"--max-token-budget", "1500", "authentication"}, ExitOK},
		{"validity windows", "temporal", queryManifest, []string{"--include-all-temporal", "2024"}, ExitOK},
		{"no terms", "no-terms", queryManifest, []string{"--scope", "global"}, ExitOK},
		{"no unit answers", "no-results", queryManifest, []string{"zeppelin"}, ExitFindings},
		{"warnings of the query", "warnings", queryManifest, []string{"--federation-scope", "declared", "billing"}, ExitFindings},
		{"a manifest that includes others", "composed", composedManifest, []string{"deploy"}, ExitOK},
		{"a composition that fails", "uncomposed", "testdata/query/uncomposed.yaml", []string{"deploy"}, ExitUsage},
		{"a manifest with errors", "invalid", "testdata/query/invalid.yaml", []string{"deploy"}, ExitUsage},
		{"a refused request", "refused", queryManifest, []string{"--sensitivity-max", "secret", "deploy"}, ExitUsage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"query", "--now", fixedNow, "--manifest", tc.manifest}, tc.args...)
			code, out, errOut := run(t, args...)
			if code != tc.exit || (out == "") != (tc.exit == ExitUsage) || (errOut == "") == (tc.exit == ExitUsage) {
				t.Errorf("exit %d, want %d\nstdout %q\nstderr %q", code, tc.exit, out, errOut)
			}
			checkGolden(t, "query/"+tc.golden+".txt", out+errOut)
			jcode, jout, jerr := run(t, append(args, "--json")...)
			if jcode != tc.exit || jerr != "" {
				t.Errorf("--json: exit %d, want %d, stderr %q", jcode, tc.exit, jerr)
			}
			doc := decodeQuery(t, jout)
			if (doc.Error != nil) != (tc.exit == ExitUsage) {
				t.Errorf("--json: error %v", doc.Error)
			}
			checkGolden(t, "query/"+tc.golden+".json", jout)
		})
	}
}

const proposedQueries = "../../../../conformance/proposed/query"

// queryFlags writes a request of the proposed query cases as the flags of
// the command. ok is false when the command line cannot say it.
func queryFlags(t *testing.T, raw []byte) (args []string, ok bool) {
	t.Helper()
	var fields map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&fields); err != nil {
		t.Fatal(err)
	}
	if _, hasNow := fields["now"]; !hasNow {
		return nil, false // the command always has a time
	}
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		flagName := "--" + strings.ReplaceAll(name, "_", "-")
		switch v := fields[name].(type) {
		case string:
			args = append(args, flagName, v)
		case json.Number:
			args = append(args, flagName, v.String())
		case []any:
			flagName = map[string]string{"terms": "--term", "has_capabilities": "--has-capability"}[name]
			if len(v) == 0 && name == "has_capabilities" {
				args = append(args, flagName, "")
			}
			for _, entry := range v {
				text, ok := entry.(string)
				if !ok {
					return nil, false // a flag has a text value
				}
				args = append(args, flagName, text)
			}
		case bool:
			switch name {
			case "include_summaries", "exclude_deprecated":
				flagName = map[string]string{"include_summaries": "--no-summaries", "exclude_deprecated": "--include-deprecated"}[name]
				v = !v
			}
			if v {
				args = append(args, flagName)
			}
		case map[string]any:
			return nil, false // semantic, which the command works out itself
		default:
			t.Fatalf("%s has a value of type %T", name, v)
		}
	}
	return args, true
}

// TestQueryEqualsThePackageOnTheProposedCases runs the proposed query cases
// through the command and compares its JSON with the response of package
// query to the same request, byte for byte once compacted. The conformance
// runner compares the package with the expected files, so the two together
// say that the command gives the expected answers.
//
// The cases the command cannot be asked, or answers itself, are named with
// the reason; the test fails when that list is not exact.
func TestQueryEqualsThePackageOnTheProposedCases(t *testing.T) {
	differs := map[string]string{
		"error-now-missing":           "the command always has a time",
		"error-request-unknown-field": "a flag that does not exist is a usage error",
		"error-request-empty-field":   "an empty flag value is a usage error",
		"error-request-null-term":     "a flag value is a text",
		"temporal-superseded-cycle":   "the validator refuses the manifest",
		// The command works the similarities out itself; hybrid_test.go has its rules.
		"hybrid-two-rankings":           "a flag cannot give similarities",
		"hybrid-similar-without-a-word": "a flag cannot give similarities",
		"hybrid-below-the-cut-off":      "a flag cannot give similarities",
		"hybrid-not-for-strict":         "a flag cannot give similarities",
		"hybrid-tie-words-first":        "a flag cannot give similarities",
		"error-semantic-missing":        "the command never leaves them out",
		// The unit as SPEC §4.20 prints it, without scope and audience.
		"spec-4-20-not-for-strict-example":         "the validator refuses the manifest",
		"guarded-spec-4-20-not-for-strict-example": "the validator refuses the manifest",
	}
	entries, err := os.ReadDir(proposedQueries)
	if err != nil {
		t.Fatal(err)
	}
	compared := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		file := filepath.Join(proposedQueries, name, "knowledge.yaml")
		raw := []byte(readFile(t, filepath.Join(proposedQueries, name, "request.json")))

		same := false
		if args, ok := queryFlags(t, raw); ok {
			code, out, _ := run(t, append([]string{"query", "--json", "--manifest", file}, args...)...)
			req, reqErr := query.ParseRequest(raw)
			m, _ := manifest.Parse([]byte(readFile(t, file)), document.Limits{})
			resp := query.Run(m, req)
			// Encoded as the command does, but on one line.
			want, err := marshalJSON(resp, "")
			if err != nil {
				t.Fatal(err)
			}
			var got bytes.Buffer
			if reqErr == nil && json.Compact(&got, []byte(out)) == nil {
				same = got.String() == strings.TrimSuffix(string(want), "\n")
			}
			exit := ExitOK
			switch {
			case resp.Error != nil:
				exit = ExitUsage
			case len(resp.Results) == 0:
				exit = ExitFindings
			}
			if same && code != exit {
				t.Errorf("%s: exit %d, want %d", name, code, exit)
			}
			if !same && differs[name] == "" {
				t.Errorf("%s: the command gives another answer than the package\n got %s\nwant %s", name, out, want)
			}
		}
		if same {
			compared++
			if differs[name] != "" {
				t.Errorf("%s: the exception %q is not needed", name, differs[name])
			}
		}
	}
	if want := 183 - len(differs); compared != want {
		t.Errorf("%d cases compared, want %d", compared, want)
	}
}

// TestQueryAnswersAQuestionAsThePackageDoes: over the 30 questions of the
// interoperability harness, a question is the terms of query.SplitQuestion
// under the guarded scorer, whether it is one argument or many.
func TestQueryAnswersAQuestionAsThePackageDoes(t *testing.T) {
	const repository = "../../../../"
	var set struct {
		Questions []struct{ Name, Manifest, Question string }
	}
	if err := json.Unmarshal([]byte(readFile(t, repository+"testdata/interop/questions.json")), &set); err != nil || len(set.Questions) != 30 {
		t.Fatalf("%d questions (%v)", len(set.Questions), err)
	}
	at, _ := evaluationTime(nil, fixedNow)
	for _, q := range set.Questions {
		m, _ := manifest.Parse([]byte(readFile(t, repository+q.Manifest)), document.Limits{})
		terms, qerr := query.SplitQuestion(q.Question)
		if qerr != nil {
			t.Fatal(qerr)
		}
		want := query.Run(m, query.Request{Terms: terms, Scorer: query.ScorerGuarded, Now: at})
		for _, words := range [][]string{{q.Question}, strings.Fields(q.Question)} {
			_, out, errOut := run(t, append([]string{"query", "--json", "--now", fixedNow, "--manifest", repository + q.Manifest}, words...)...)
			got := decodeQuery(t, out)
			if got.Scoring != query.ScorerGuarded || !reflect.DeepEqual(responseOf(got).Results, want.Results) || !reflect.DeepEqual(got.Excluded, want.Excluded) {
				t.Errorf("%s: %s, want %s\n%s", q.Name, resultIDs(responseOf(got)), resultIDs(want), errOut)
			}
		}
	}
}

// TestQueryDefaultScorer: the default follows from where the terms come
// from, --scorer replaces it, and both outputs name the scorer.
func TestQueryDefaultScorer(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"deploy"}, query.ScorerGuarded},
		{[]string{"--term", "deploy"}, query.ScorerBaseline},
		{[]string{"--scorer", "baseline", "deploy"}, query.ScorerBaseline},
		{[]string{"--scorer", "guarded", "--term", "deploy"}, query.ScorerGuarded},
	} {
		args := append([]string{"query", "--manifest", queryManifest}, tc.args...)
		if _, out, _ := run(t, args...); !strings.Contains(strings.SplitN(out, "\n", 2)[0], ", scorer "+tc.want) {
			t.Errorf("%v: %s", tc.args, out)
		}
		_, out, _ := run(t, append(args, "--json")...)
		if got := decodeQuery(t, out).Scoring; got != tc.want {
			t.Errorf("%v --json: scoring %q, want %q", tc.args, got, tc.want)
		}
	}
}

// TestQueryClock: the time comes from the command's clock and --now
// replaces it. The unit old-deploy is valid in 2024 only.
func TestQueryClock(t *testing.T) {
	in2024 := time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC)
	in2026 := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name  string
		clock time.Time
		args  []string
		found bool
	}{
		{"the clock is in the window", in2024, nil, true},
		{"the clock is after the window", in2026, nil, false},
		{"--now replaces the clock", in2026, []string{"--now", "2024-06-01T00:00:00Z"}, true},
		{"--as-of names another day", in2026, []string{"--as-of", "2024-06-01"}, true},
	} {
		// The successor is active too, so the unit is superseded in every
		// row; its window is seen in the code it is left out with.
		_, out, _ := runWithClock(t, tc.clock, append([]string{"query", "--json", "--manifest", queryManifest, "2024"}, tc.args...)...)
		code := ""
		for _, e := range decodeQuery(t, out).Excluded {
			if e.UnitID == "old-deploy" {
				code = e.Code
			}
		}
		if want := map[bool]string{true: query.ExcludedSuperseded, false: query.ExcludedOutsideValidity}[tc.found]; code != want {
			t.Errorf("%s: old-deploy is left out as %q, want %q", tc.name, code, want)
		}
	}
}

// TestQueryRefusesAnEmptyFilter: a filter whose value is empty would not
// apply, so it is refused and never read as "no filter".
func TestQueryRefusesAnEmptyFilter(t *testing.T) {
	for _, name := range []string{"manifest", "scorer", "audience", "scope", "kind", "format", "sensitivity-max", "as-of", "on-missing-estimate", "federation-scope", "now"} {
		code, out, errOut := run(t, "query", "--"+name, "", "deploy")
		if code != ExitUsage || out != "" || !strings.HasSuffix(errOut, " ["+CodeUsage+"]\n") || !strings.Contains(errOut, "--"+name+" is empty") {
			t.Errorf("--%s: exit %d, stdout %q, stderr %q", name, code, out, errOut)
		}
	}
}

// TestQueryFlagsReachTheRequest: each flag changes the answer as the
// request field it stands for does.
func TestQueryFlagsReachTheRequest(t *testing.T) {
	for _, tc := range []struct {
		args string
		want string
	}{
		{"--term deploy", "deploy-runbook cluster-setup deploy-tldr"},
		{"--term deploy --include-deprecated", "deploy-runbook ftp-deploy cluster-setup deploy-tldr"},
		{"--term deploy --limit 1", "deploy-runbook"},
		{"--term deploy --max-token-budget 1500", "deploy-tldr cluster-setup"},
		{"--term deploy --max-token-budget 1500 --no-summaries", "cluster-setup deploy-tldr"},
		{"--term authentication --max-token-budget 0", "api-auth"},
		{"--term authentication --max-token-budget 0 --on-missing-estimate exclude", ""},
		{"--term deploy --audience developer", ""},
		{"--term deploy --sensitivity-max restricted", ""},
		{"--kind skill", ""},
		{"--format markdown", ""},
		{"--scope global", "api-auth"},
		{"--limit 0", "deploy-runbook deploy-tldr cluster-setup api-auth"},
	} {
		code, out, errOut := run(t, append([]string{"query", "--json", "--now", fixedNow, "--manifest", queryManifest}, strings.Fields(tc.args)...)...)
		if got := resultIDs(responseOf(decodeQuery(t, out))); got != tc.want || (code == ExitOK) != (tc.want != "") {
			t.Errorf("%s: exit %d, results %q, want %q\n%s", tc.args, code, got, tc.want, errOut)
		}
	}

	path := filepath.Join(t.TempDir(), "knowledge.yaml")
	writeFile(t, path, projectManifest("requires_capabilities: [kubectl]", `validated: "2020-01-01"`, "freshness_policy: {max_age_days: 30}"))
	for args, want := range map[string]string{
		"":                              "guide",
		"--has-capability tool:kubectl": "guide",
		"--has-capability git":          "",
		"--has-capability git,kubectl":  "", // one value, not a list
		"--has-capability git --has-capability kubectl": "guide",
		"--has-capability=":                             "",
		"--exclude-stale":                               "",
	} {
		_, out, _ := run(t, append([]string{"query", "--json", "--manifest", path}, strings.Fields(args)...)...)
		if got := resultIDs(responseOf(decodeQuery(t, out))); got != want {
			t.Errorf("%q: results %q, want %q", args, got, want)
		}
	}
}

// TestQueryDoesNotQueryAnInvalidManifest: the errors are reported and no
// unit is, in text and in JSON.
func TestQueryDoesNotQueryAnInvalidManifest(t *testing.T) {
	_, out, _ := run(t, "query", "--json", "--manifest", "testdata/query/invalid.yaml", "deploy")
	doc := decodeQuery(t, out)
	if doc.Error == nil || doc.Error.Code != CodeManifestInvalid || doc.Results != nil || doc.Excluded != nil || len(doc.Diagnostics) == 0 {
		t.Fatalf("%s", out)
	}
	for _, d := range doc.Diagnostics {
		if d.Severity != diag.SeverityError {
			t.Errorf("%s is no reason to refuse: severity %s", d.Code, d.Severity)
		}
	}
}

// TestQueryReadsNothingButTheManifest: the answer about a manifest without a
// composition is the same with the unit
// files and the envelope there and without them.
func TestQueryReadsNothingButTheManifest(t *testing.T) {
	signed(t, signature.EdDSA)
	_, before, _ := run(t, "query", "deploy")
	for _, file := range []string{"docs/guide.md", "knowledge.yaml.sig"} {
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
	}
	if _, after, _ := run(t, "query", "deploy"); after != before || !strings.Contains(before, "1. guide (score ") {
		t.Errorf("the answers differ:\n%s\n%s", before, after)
	}
}

// TestQueryMakesNoTrustDecision: no output about a signed manifest has a
// word that reads as a statement about trust, and the help says that the
// command makes none.
func TestQueryMakesNoTrustDecision(t *testing.T) {
	signed(t, signature.EdDSA)
	for _, args := range [][]string{{"deploy"}, {"zeppelin"}, {"--json", "deploy"}, {"--include-all-temporal", "--show-excluded", "deploy"}} {
		_, out, errOut := run(t, append([]string{"query"}, args...)...)
		for _, word := range []string{"trust", "verif", "sign", "valid", "safe", "eligible"} {
			if strings.Contains(strings.ToLower(out+errOut), word) {
				t.Errorf("%v: the output has %q:\n%s%s", args, word, out, errOut)
			}
		}
	}
	if _, help, _ := run(t, "help", "query"); !strings.Contains(help, "The command makes no trust decision.") {
		t.Error("the help does not say that the command makes no trust decision")
	}
}

// TestQueryTextCountsEveryUnit: the counts of the text output add up to the
// units of the manifest.
func TestQueryTextCountsEveryUnit(t *testing.T) {
	_, out, _ := run(t, "query", "--now", fixedNow, "--manifest", queryManifest, "--limit", "1", "deploy")
	_, left, _ := strings.Cut(out, "excluded: ")
	left, _, _ = strings.Cut(left, ";")
	total := 1
	for _, part := range strings.Split(left, ", ") {
		n, err := strconv.Atoi(strings.Fields(part)[0])
		if err != nil {
			t.Fatal(err)
		}
		total += n
	}
	if total != 6 || !strings.Contains(out, ": 1 result from 6 units, ") {
		t.Errorf("the counts add up to %d:\n%s", total, out)
	}
}

// TestQueryEscapesUnitText: a unit id, an alias, a not_for entry and a
// temporal field reach a terminal escaped, in a result and in the list of
// what was left out. TestNoCommandWritesAHostileValue looks at every
// command; this test checks that the query prints the values at all.
func TestQueryEscapesUnitText(t *testing.T) {
	const evil = `a\u009bb\ndeploy`
	path := filepath.Join(t.TempDir(), "knowledge.yaml")
	writeFile(t, path, strings.Replace(projectManifest("aliases: [\"other "+evil+"\"]", "not_for: [\""+evil+"\"]",
		"temporal: {superseded_by: \"next "+evil+"\"}"), "id: guide", "id: \""+evil+"\"", 1))
	const shown = `a\x9bb\x0adeploy`
	_, out, errOut := run(t, "query", "--manifest", path, "--include-all-temporal", "deploy")
	for _, want := range []string{"1. " + shown + " (score ", "alias:         other " + shown, "not_for match: '" + shown + "'", "superseded by: next " + shown} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is not in the output\n%s%s", want, out, errOut)
		}
	}
	if _, out, _ = run(t, "query", "--manifest", path, "--show-excluded", "zeppelin"); !strings.Contains(out, "\n  "+shown+": no_match\n") {
		t.Errorf("%s", out)
	}
}
