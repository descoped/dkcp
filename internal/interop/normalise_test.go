package interop

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func exit(code int) *int { return &code }

// The colour codes of the TypeScript tool, as it writes them.
const (
	bold   = "\x1b[1m"
	dim    = "\x1b[2m"
	red    = "\x1b[31m"
	yellow = "\x1b[33m"
	cyan   = "\x1b[36m"
	reset  = "\x1b[0m"
)

func TestNormaliseCLIValidate(t *testing.T) {
	header := "\n" + bold + "m.yaml" + reset + " " + dim + "(2 units, kcp_version: 0.34)" + reset + "\n\n"
	errorsBlock := bold + red + "✗ 1 error:\n" + reset + reset + "  " + red + "●" + reset + " Unit 'a': missing required field 'audience'\n\n"
	warningsBlock := bold + yellow + "⚠ 2 warnings:\n" + reset + reset +
		"  " + yellow + "●" + reset + " first line\nsecond line of the same warning\n" +
		"  " + yellow + "●" + reset + " another\n\n"
	tests := []struct {
		name string
		raw  Raw
		want Validation
	}{
		{
			name: "valid without messages",
			raw:  Raw{ExitCode: exit(0), Stdout: []byte(header + "\x1b[32m✓ Valid — no errors or warnings\n\n" + reset)},
			want: Validation{Verdict: VerdictValid, Errors: []string{}, Warnings: []string{}, UnitCount: exit(2), KCPVersion: "0.34"},
		},
		{
			name: "errors and a warning that spans two lines",
			raw:  Raw{ExitCode: exit(1), Stdout: []byte(header + errorsBlock + warningsBlock)},
			want: Validation{
				Verdict: VerdictInvalid, UnitCount: exit(2), KCPVersion: "0.34",
				Errors:     []string{"Unit 'a': missing required field 'audience'"},
				Warnings:   []string{"first line\nsecond line of the same warning", "another"},
				ErrorCount: 1, WarningCount: 2,
			},
		},
		{
			name: "warnings only are valid",
			raw:  Raw{ExitCode: exit(0), Stdout: []byte(header + warningsBlock)},
			want: Validation{
				Verdict: VerdictValid, UnitCount: exit(2), KCPVersion: "0.34", Errors: []string{},
				Warnings: []string{"first line\nsecond line of the same warning", "another"}, WarningCount: 2,
			},
		},
		{
			name: "parse error",
			raw:  Raw{ExitCode: exit(1), Stderr: []byte(red + "Error: Unit path escapes manifest root: \"../x\"\n" + reset)},
			want: Validation{
				Verdict: VerdictInvalid, ParseError: true, Warnings: []string{},
				Errors: []string{`Unit path escapes manifest root: "../x"`}, ErrorCount: 1,
			},
		},
		{
			name: "uncaught failure",
			raw:  Raw{ExitCode: exit(1), Stderr: []byte("Fatal: boom\n")},
			want: Validation{Verdict: VerdictError, Warnings: []string{}, Errors: []string{"boom"}, ErrorCount: 1},
		},
		{
			name: "no answer in time",
			raw:  Raw{TimedOut: 3 * time.Second},
			want: Validation{Verdict: VerdictError, Warnings: []string{}, Errors: []string{"no result within 3s"}, ErrorCount: 1},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := normaliseCLIValidate(tc.raw)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got  %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

// Output the normaliser does not understand is an error of the harness, never a guessed record.
func TestNormaliseCLIValidateRejectsWhatItCannotRead(t *testing.T) {
	header := "\n" + bold + "m.yaml" + reset + " " + dim + "(1 unit, kcp_version: 0.34)" + reset + "\n\n"
	for name, raw := range map[string]Raw{
		"count in the header differs": {ExitCode: exit(1), Stdout: []byte(header + bold + red + "✗ 2 errors:\n" + reset + reset + "  " + red + "●" + reset + " one\n\n")},
		"exit 0 with an error":        {ExitCode: exit(0), Stdout: []byte(header + bold + red + "✗ 1 error:\n" + reset + reset + "  " + red + "●" + reset + " one\n\n")},
		"no header":                   {ExitCode: exit(0), Stdout: []byte("something else\n")},
		"silent success":              {ExitCode: exit(0)},
	} {
		if _, err := normaliseCLIValidate(raw); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestNormaliseCLIQuery(t *testing.T) {
	out := "\n" + bold + `Search: "ledger export"` + reset + "\n" + dim + "Project: demo | 2 result(s)\n\n" + reset +
		bold + "1." + reset + " " + cyan + "first" + reset + dim + " [trigger, intent]" + reset + "\n" +
		"   An intent\n   that spans two lines\n" +
		dim + "   docs/a.md | score: 8 | audience: agent\n" + reset +
		"   " + yellow + "⚠ not_for match: 'ledger archive'" + reset + "\n\n" +
		bold + "2." + reset + " " + cyan + "second" + reset + "\n" +
		"   2. an intent that looks like a rank line\n" +
		dim + "   docs/b.md | score: 1 | audience: all\n" + reset + "\n"
	got, err := normaliseCLIQuery(Raw{ExitCode: exit(0), Stdout: []byte(out)})
	if err != nil {
		t.Fatal(err)
	}
	want := QueryOutcome{
		Echo: "ledger export",
		Results: []Result{
			{Rank: 1, ID: "first", Score: 8, MatchReason: []string{"trigger", "intent"}, Path: "docs/a.md", Caution: "not_for match: 'ledger archive'"},
			{Rank: 2, ID: "second", Score: 1, MatchReason: []string{}, Path: "docs/b.md"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}

	none, err := normaliseCLIQuery(Raw{ExitCode: exit(0), Stdout: []byte("No units matched \"zebra\".\n")})
	if err != nil || none.Message != `No units matched "zebra".` || len(none.Results) != 0 {
		t.Errorf("no match: %+v, %v", none, err)
	}
	short, err := normaliseCLIQuery(Raw{ExitCode: exit(1), Stderr: []byte("Query too short — use at least one word with 3+ characters.\n")})
	if err != nil || !strings.HasPrefix(short.Error, "Query too short") {
		t.Errorf("too short: %+v, %v", short, err)
	}
	if _, err := normaliseCLIQuery(Raw{ExitCode: exit(0), Stdout: []byte(strings.Replace(out, "2 result(s)", "3 result(s)", 1))}); err == nil {
		t.Error("a result count that does not match the results read is not an error")
	}
}

func TestNormaliseParserValidate(t *testing.T) {
	tests := []struct {
		name string
		raw  Raw
		want Validation
	}{
		{
			name: "valid with a warning",
			raw: Raw{
				ExitCode: exit(0),
				Stdout:   []byte("✓ m.yaml is valid — project 'p' v1.1, 3 unit(s), 2 relationship(s)\n"),
				Stderr:   []byte("  ⚠ unit 'a': path 'x.md' does not exist\n"),
			},
			want: Validation{
				Verdict: VerdictValid, Errors: []string{}, Warnings: []string{"unit 'a': path 'x.md' does not exist"},
				WarningCount: 1, UnitCount: exit(3), RelationshipCount: exit(2),
			},
		},
		{
			name: "Python prints the error list on standard output",
			raw: Raw{
				ExitCode: exit(1),
				Stdout:   []byte("Validation failed — 2 error(s):\n  • one\n  • two\n"),
				Stderr:   []byte("  ⚠ a warning\n"),
			},
			want: Validation{Verdict: VerdictInvalid, Errors: []string{"one", "two"}, Warnings: []string{"a warning"}, ErrorCount: 2, WarningCount: 1},
		},
		{
			name: "Java prints the error list on standard error",
			raw: Raw{
				ExitCode: exit(1),
				Stderr:   []byte("  ⚠ a warning\nValidation failed — 1 error(s):\n  • one\n"),
			},
			want: Validation{Verdict: VerdictInvalid, Errors: []string{"one"}, Warnings: []string{"a warning"}, ErrorCount: 1, WarningCount: 1},
		},
		{
			name: "parse error over two lines",
			raw:  Raw{ExitCode: exit(1), Stderr: []byte("Parse error: mapping values are not allowed here\n  in line 3\n")},
			want: Validation{
				Verdict: VerdictInvalid, ParseError: true, Warnings: []string{},
				Errors: []string{"mapping values are not allowed here\n  in line 3"}, ErrorCount: 1,
			},
		},
		{
			name: "Java stack trace",
			raw: Raw{ExitCode: exit(1), Stderr: []byte("Exception in thread \"main\" java.lang.ClassCastException: x\n" +
				"\tat no.cantara.kcp.KcpParser.parse(KcpParser.java:1)\n")},
			want: Validation{
				Verdict: VerdictError, Warnings: []string{},
				Errors: []string{`Exception in thread "main" java.lang.ClassCastException: x`}, ErrorCount: 1,
			},
		},
		{
			name: "Python traceback",
			raw: Raw{ExitCode: exit(1), Stderr: []byte("Traceback (most recent call last):\n" +
				"  File \"x.py\", line 1, in <module>\nTypeError: unhashable type: 'list'\n")},
			want: Validation{Verdict: VerdictError, Warnings: []string{}, Errors: []string{"TypeError: unhashable type: 'list'"}, ErrorCount: 1},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := normaliseParserValidate("tool", tc.raw)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got  %+v\nwant %+v", got, tc.want)
			}
		})
	}
	if _, err := normaliseParserValidate("tool", Raw{ExitCode: exit(0), Stdout: []byte("something else\n")}); err == nil {
		t.Error("unknown output with exit 0 is not an error")
	}
}

func TestNormaliseMCPQuery(t *testing.T) {
	response := func(text string, isError bool) []byte {
		line, err := canonicalJSON(map[string]any{"jsonrpc": "2.0", "id": 3, "result": map[string]any{
			"content": []any{map[string]any{"type": "text", "text": text}}, "isError": isError,
		}})
		if err != nil {
			t.Fatal(err)
		}
		return line
	}
	results := `[{"id":"a","path":"docs/a.md","score":2,"match_reason":["trigger"],"token_estimate":900,
		"summary_unit":"a-tldr","caution":"not_for match: 'x'","matched_alias":"old-a","requires_attestation":true},
		{"id":"b","path":"docs/b.md","score":1,"match_reason":["id"],"token_estimate":null,"summary_unit":null,"caution":null}]`
	got, err := normaliseMCPQuery(Raw{Response: response(results, false)})
	if err != nil {
		t.Fatal(err)
	}
	want := []Result{
		{Rank: 1, ID: "a", Score: 2, MatchReason: []string{"trigger"}, Path: "docs/a.md", Caution: "not_for match: 'x'",
			TokenEstimate: exit(900), SummaryUnit: "a-tldr", MatchedAlias: "old-a", RequiresAttestation: true},
		{Rank: 2, ID: "b", Score: 1, MatchReason: []string{"id"}, Path: "docs/b.md"},
	}
	if !reflect.DeepEqual(got.Results, want) {
		t.Errorf("got  %+v\nwant %+v", got.Results, want)
	}

	conflict, err := normaliseMCPQuery(Raw{Response: response(`{"error":"temporal_query_conflict","message":"both set"}`, true)})
	if err != nil || conflict.Error != "temporal_query_conflict" || conflict.Message != "both set" {
		t.Errorf("error object: %+v, %v", conflict, err)
	}
	none, err := normaliseMCPQuery(Raw{Response: response(`No units matched query "z". Available units: a`, false)})
	if err != nil || none.Message == "" || none.Error != "" || len(none.Results) != 0 {
		t.Errorf("sentence: %+v, %v", none, err)
	}
	refused, err := normaliseMCPQuery(Raw{Stderr: []byte("  [kcp-mcp] warning: x\nError: Invalid manifest m.yaml:\nUnit 'a': missing required field 'audience'\n")})
	if err != nil || refused.Error != "Error: Invalid manifest m.yaml:\nUnit 'a': missing required field 'audience'" {
		t.Errorf("refused manifest: %+v, %v", refused, err)
	}
	if _, err := normaliseMCPQuery(Raw{}); err == nil {
		t.Error("no response and no error output is not an error")
	}
}

func TestJudge(t *testing.T) {
	yes, no := true, false
	valid := Validation{Verdict: VerdictValid, UnitCount: exit(2), Warnings: []string{"Unit 'a': file not found on disk: 'a.md'"}, WarningCount: 1}
	invalid := Validation{Verdict: VerdictInvalid, Errors: []string{"e"}, ErrorCount: 1}
	parseFailed := Validation{Verdict: VerdictInvalid, ParseError: true, Errors: []string{"e"}, ErrorCount: 1}
	one := 1
	tests := []struct {
		name          string
		exp           Expectation
		v             Validation
		agrees        bool
		verdictAgrees bool
	}{
		{"valid as expected", Expectation{Valid: &yes, UnitCount: exit(2)}, valid, true, true},
		{"unit count differs", Expectation{Valid: &yes, UnitCount: exit(3)}, valid, false, true},
		{"expected invalid, accepted", Expectation{Valid: &no}, valid, false, false},
		{"expected valid, rejected", Expectation{Valid: &yes}, invalid, false, false},
		{"parse error expected and seen", Expectation{ParseError: true}, parseFailed, true, true},
		{"parse error expected, rejected at validation", Expectation{ParseError: true}, invalid, false, true},
		{"parse error expected, accepted", Expectation{ParseError: true}, valid, false, false},
		{"parse error where validation was expected", Expectation{Valid: &no}, parseFailed, false, true},
		{"parse error also acceptable", Expectation{Valid: &no, ParseErrorAlsoAcceptable: true}, parseFailed, true, true},
		{"a missing-file warning is not the expected warning", Expectation{Valid: &yes, Warnings: &one}, valid, false, true},
		{"the tool failed", Expectation{Valid: &no}, Validation{Verdict: VerdictError}, false, false},
	}
	for _, tc := range tests {
		got := tc.exp.judge(tc.v)
		if got.Agrees != tc.agrees || got.VerdictAgrees != tc.verdictAgrees {
			t.Errorf("%s: agrees %t (want %t), verdict agrees %t (want %t): %v",
				tc.name, got.Agrees, tc.agrees, got.VerdictAgrees, tc.verdictAgrees, got.Disagreements)
		}
		if got.Agrees != (len(got.Disagreements) == 0) {
			t.Errorf("%s: agrees %t with %d disagreements", tc.name, got.Agrees, len(got.Disagreements))
		}
	}
}

func TestCompareAndWriteDifferences(t *testing.T) {
	val := func(subject, input, verdict string, units int) Record {
		return Record{Subject: subject, Operation: OpValidate, Input: input, InputSHA256: "s",
			Validation: &Validation{Verdict: verdict, UnitCount: &units}}
	}
	query := func(subject, name string, results ...Result) Record {
		return Record{Subject: subject, Operation: OpQuery, Input: "m.yaml", InputSHA256: "s", Case: name,
			Query: &QueryOutcome{Results: results}}
	}
	a := []Record{
		val("a", "same.yaml", VerdictValid, 1),
		val("a", "verdict.yaml", VerdictValid, 1),
		val("a", "only-a.yaml", VerdictValid, 1),
		query("a", "q1", Result{ID: "x", Score: 5, MatchReason: []string{"trigger"}}),
	}
	b := []Record{
		query("b", "q1", Result{ID: "x", Score: 2, MatchReason: []string{"trigger"}, Caution: "not_for match: 'y'"}),
		val("b", "verdict.yaml", VerdictInvalid, 2),
		val("b", "same.yaml", VerdictValid, 1),
	}
	diffs := Compare(a, b)
	var out bytes.Buffer
	if err := WriteDifferences(&out, "a", "b", diffs); err != nil {
		t.Fatal(err)
	}
	want := `# a against b

query m.yaml [q1]
  results
    a  x=5[trigger]
    b  x=2[trigger]!"not_for match: 'y'"

validate only-a.yaml
  record
    a  present
    b  (none)

validate verdict.yaml
  verdict
    a  valid
    b  invalid
  unit_count
    a  1
    b  2

4 differences in 3 inputs
`
	if out.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", out.String(), want)
	}

	// A subject with no records of an operation is not different on every input of it.
	if d := Compare(a, []Record{val("b", "same.yaml", VerdictValid, 1)}); len(d) != 2 {
		t.Errorf("want the two validation inputs b lacks, got %+v", d)
	}
}

// Records in any order give the same bytes, and decoding those bytes gives the records back.
func TestMarshalRecordsIsDeterministic(t *testing.T) {
	units := 1
	recs := []Record{
		{Subject: "b", Operation: OpValidate, Input: "x.yaml", Validation: &Validation{Verdict: VerdictValid, Errors: []string{}, Warnings: []string{"<&>"}, UnitCount: &units}},
		{Subject: "a", Operation: OpQuery, Input: "x.yaml", Case: "c2", Query: &QueryOutcome{Results: []Result{}, NotAccepted: []string{}}},
		{Subject: "a", Operation: OpQuery, Input: "x.yaml", Case: "c1", Query: &QueryOutcome{Results: []Result{}, NotAccepted: []string{}}},
	}
	first, err := MarshalRecords(recs)
	if err != nil {
		t.Fatal(err)
	}
	reversed := []Record{recs[2], recs[1], recs[0]}
	second, err := MarshalRecords(reversed)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Error("the order of the input changes the output")
	}
	if !bytes.Contains(first, []byte(`"<&>"`)) {
		t.Error("characters are escaped for HTML")
	}
	back, err := UnmarshalRecords(first)
	if err != nil {
		t.Fatal(err)
	}
	if back[0].Case != "c1" || back[1].Case != "c2" || back[2].Operation != OpValidate {
		t.Errorf("unexpected order: %+v", back)
	}
	if _, err := UnmarshalRecords([]byte(`[{"subject":"a","surprise":1}]`)); err == nil {
		t.Error("an unknown field is accepted")
	}
}

func TestReplacePathsLongestFirst(t *testing.T) {
	got := replacePaths([]byte("/work/repo/x /work/repo/home/y /work z"), map[string]string{
		"/work/repo":      "<root>",
		"/work/repo/home": "<home>",
	})
	if string(got) != "<root>/x <home>/y /work z" {
		t.Errorf("got %q", got)
	}
}

// The generated inputs are a pure function of the code.
func TestGenerateIsDeterministic(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	if err := Generate(a); err != nil {
		t.Fatal(err)
	}
	if err := Generate(b); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"limits-10001-units.yaml", "doc.md"} {
		sa, err := sha256File(a + "/" + name)
		if err != nil {
			t.Fatal(err)
		}
		sb, err := sha256File(b + "/" + name)
		if err != nil || sa != sb {
			t.Errorf("%s differs between two runs (%v)", name, err)
		}
	}
	if n := strings.Count(manyUnits(3), "  - id: "); n != 3 {
		t.Errorf("manyUnits(3) has %d units", n)
	}
}

// Raw output with neither an exit code nor a timeout is damaged. Every normaliser says so; none reads on.
func TestNormalisersRefuseRawOutputWithoutAnExitCode(t *testing.T) {
	damaged := Raw{Stdout: []byte("something\n"), Stderr: []byte("something\n")}
	tests := []struct {
		subject string
		op      Operation
		raw     Raw
	}{
		{"kcp-cli", OpValidate, damaged},
		{"kcp-cli", OpValidate, Raw{}},
		{"kcp-cli", OpQuery, damaged},
		{"kcp-cli", OpQuery, Raw{}},
		{"kcp-python", OpValidate, damaged},
		{"kcp-python", OpValidate, Raw{}},
		{"kcp-java", OpValidate, damaged},
		{"kcp-java", OpValidate, Raw{}},
		// The bridge has no exit code; what it must have is a response, an error text or a timeout.
		{"kcp-mcp", OpQuery, Raw{}},
	}
	for _, tc := range tests {
		_, _, known, err := Renormalise(tc.subject, tc.op, tc.raw)
		if !known || err == nil {
			t.Errorf("%s %s, raw %+v: known %t, error %v; want an error", tc.subject, tc.op, tc.raw, known, err)
		}
	}
}

// A timeout is a result in every normaliser, with no exit code to read.
func TestNormalisersRecordATimeout(t *testing.T) {
	raw := Raw{TimedOut: 90 * time.Second}
	const want = "no result within 1m30s"
	for _, tc := range []struct {
		subject string
		op      Operation
	}{
		{"kcp-cli", OpValidate}, {"kcp-python", OpValidate}, {"kcp-java", OpValidate},
		{"kcp-cli", OpQuery}, {"kcp-mcp", OpQuery},
	} {
		v, q, known, err := Renormalise(tc.subject, tc.op, raw)
		if !known || err != nil {
			t.Errorf("%s %s: known %t, error %v", tc.subject, tc.op, known, err)
			continue
		}
		switch tc.op {
		case OpValidate:
			if v.Verdict != VerdictError || !reflect.DeepEqual(v.Errors, []string{want}) {
				t.Errorf("%s validate: %+v", tc.subject, *v)
			}
		case OpQuery:
			if q.Error != want || len(q.Results) != 0 {
				t.Errorf("%s query: %+v", tc.subject, *q)
			}
		}
	}
}

// What a query run writes as raw output reads back as the same raw output, a timeout included: the committed
// records are checked against these files.
func TestRawQueryFilesRoundTrip(t *testing.T) {
	tests := []struct {
		name    string
		subject string
		raw     Raw
		files   []string
	}{
		{"command-line answer", "kcp-cli", Raw{ExitCode: exit(0), Stdout: []byte("No units matched \"zebra\".\n")}, []string{"q.stdout"}},
		{"command-line error", "kcp-cli", Raw{ExitCode: exit(1), Stderr: []byte("Query too short\n")}, []string{"q.stderr"}},
		{"command-line timeout", "kcp-cli", Raw{TimedOut: time.Minute}, []string{"q.timeout"}},
		{"bridge timeout", "kcp-mcp", Raw{TimedOut: 1500 * time.Millisecond}, []string{"q.timeout"}},
		{"bridge refusal", "kcp-mcp", Raw{Stderr: []byte("Error: Invalid manifest\n")}, []string{"q.stderr"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			base := filepath.Join(dir, "q")
			if err := writeRawQuery(base, tc.raw); err != nil {
				t.Fatal(err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, e := range entries {
				names = append(names, e.Name())
			}
			if !reflect.DeepEqual(names, tc.files) {
				t.Errorf("files %v, want %v", names, tc.files)
			}
			// The exit code is not in the files; it comes from the record, as in the test of the committed records.
			back, err := readRawQuery(base, tc.raw.ExitCode)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(back, tc.raw) {
				t.Errorf("read back %+v, wrote %+v", back, tc.raw)
			}
			if _, _, _, err := Renormalise(tc.subject, OpQuery, back); err != nil {
				t.Errorf("the raw output does not normalise: %v", err)
			}
		})
	}

	base := filepath.Join(t.TempDir(), "q")
	if err := os.WriteFile(base+rawTimeoutExt, []byte("soon\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readRawQuery(base, nil); err == nil {
		t.Error("a timeout file that holds no duration is accepted")
	}
}

func TestReadBounded(t *testing.T) {
	file := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(file, []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	if data, err := readBounded(file, 5); err != nil || string(data) != "12345" {
		t.Errorf("at the limit: %q, %v", data, err)
	}
	if _, err := readBounded(file, 4); err == nil {
		t.Error("a file over the limit is read")
	}
}

func TestEachKeepsTheLowestError(t *testing.T) {
	var ran atomic.Int32
	err := each(context.Background(), 50, func(i int) error {
		ran.Add(1)
		if i == 7 || i == 30 {
			return fmt.Errorf("index %d", i)
		}
		return nil
	})
	if err == nil || err.Error() != "index 7" || ran.Load() != 50 {
		t.Errorf("error %v after %d calls", err, ran.Load())
	}
}

// After the context is done, each starts no further call.
func TestEachStopsWhenTheContextIsDone(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var ran atomic.Int32
	if err := each(ctx, 100, func(int) error { ran.Add(1); return nil }); !errors.Is(err, context.Canceled) || ran.Load() != 0 {
		t.Errorf("already cancelled: error %v after %d calls", err, ran.Load())
	}

	// Cancelled by the first call: the calls already started may finish, and no call is started afterwards.
	// Each call blocks until the cancellation, so without the check all 10,000 would run.
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	ran.Store(0)
	err := each(ctx, 10000, func(int) error {
		ran.Add(1)
		cancel()
		<-ctx.Done()
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled on the way: error %v", err)
	}
	if n := int(ran.Load()); n == 0 || n > runtime.NumCPU() {
		t.Errorf("%d calls ran after a cancellation by the first", n)
	}
}
