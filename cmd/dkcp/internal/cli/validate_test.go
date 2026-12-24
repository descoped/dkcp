package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/validate"
)

// fixedNow is the --now of the tests with golden output.
const fixedNow = "2026-12-01T00:00:00Z"

// runWithClock runs dkcp with the clock of its commands fixed.
func runWithClock(t *testing.T, now time.Time, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	return runWithClockFunc(t, func() time.Time { return now }, args...)
}

func runWithClockFunc(t *testing.T, clock func() time.Time, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	return runWithFetcher(t, clock, noFetcher(t), args...)
}

// runWithFetcher runs dkcp with the clock and the network of its commands
// replaced.
func runWithFetcher(t *testing.T, clock func() time.Time, fetcher openFetcher, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	app := New("1.2.3", strings.NewReader(""), &out, &errOut)
	app.commands["validate"] = newValidateCommand(clock)
	app.commands["sign"] = newSignCommand(clock)
	app.commands["query"] = newQueryCommand(clock, fetcher)
	app.commands["federation"] = newFederationCommand(clock, fetcher)
	app.commands["accept"] = newAcceptCommand(clock)
	app.commands["check"] = newCheckCommand(clock)
	app.commands["init"] = newInitCommand(clock)
	app.commands["sync"] = newSyncCommand(clock)
	app.commands["draft"] = newDraftCommand(clock)
	app.commands["review"] = newReviewCommand(clock)
	app.commands["summarize"] = newSummarizeCommand(clock)
	app.commands["eval"] = newEvalCommand(clock)
	app.commands["tune"] = newTuneCommand(clock)
	app.commands["index"] = newIndexCommand(clock)
	return app.Run(args), out.String(), errOut.String()
}

// validateOutput is the --json output of validate as a program in another
// language reads it: every member a plain JSON type.
type validateOutput struct {
	File    string `json:"file"`
	Verdict string `json:"verdict"`
	Strict  bool   `json:"strict"`
	Counts  struct {
		Error, Warning, Info int
	} `json:"counts"`
	Diagnostics []struct {
		Code     string `json:"code"`
		Severity string `json:"severity"`
		Message  string `json:"message"`
		Path     string `json:"path"`
		Unit     string `json:"unit"`
		Line     int    `json:"line"`
		Column   int    `json:"column"`
	} `json:"diagnostics"`
}

func decodeValidate(t *testing.T, out string) validateOutput {
	t.Helper()
	var doc validateOutput
	dec := json.NewDecoder(strings.NewReader(out))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return doc
}

// TestValidateOutput pins the text and the JSON output of validate, and
// the exit code, for a manifest of each verdict. The manifests are named
// with forward slashes, which every system accepts, so the output is the
// same everywhere.
func TestValidateOutput(t *testing.T) {
	for _, tc := range []struct {
		name   string
		args   []string
		golden string
		exit   int
	}{
		{"valid", []string{"testdata/validate/valid.yaml"}, "valid.txt", ExitOK},
		{"valid, JSON", []string{"--json", "testdata/validate/valid.yaml"}, "valid.json", ExitOK},
		{"warnings leave the manifest valid", []string{"testdata/validate/warnings.yaml"}, "warnings.txt", ExitOK},
		{"warnings, JSON", []string{"testdata/validate/warnings.yaml", "--json"}, "warnings.json", ExitOK},
		{"a warning fails with --strict", []string{"--strict", "testdata/validate/warnings.yaml"}, "warnings-strict.txt", ExitFindings},
		{"--strict, JSON", []string{"--strict", "--json", "testdata/validate/warnings.yaml"}, "warnings-strict.json", ExitFindings},
		{"errors", []string{"testdata/validate/errors.yaml"}, "errors.txt", ExitFindings},
		{"errors, JSON", []string{"testdata/validate/errors.yaml", "--json"}, "errors.json", ExitFindings},
		{"a file the reader refuses", []string{"testdata/validate/refused.yaml"}, "refused.txt", ExitFindings},
		{"refused, JSON", []string{"--json", "testdata/validate/refused.yaml"}, "refused.json", ExitFindings},
		{"an expired unit is a warning", []string{"testdata/validate/expired.yaml"}, "expired.txt", ExitOK},
		{"control characters are escaped", []string{"testdata/validate/control.yaml"}, "control.txt", ExitOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, errOut := run(t, append([]string{"validate", "--now", fixedNow}, tc.args...)...)
			if code != tc.exit || errOut != "" {
				t.Errorf("exit %d, want %d; stderr %q", code, tc.exit, errOut)
			}
			checkGolden(t, "validate/"+tc.golden, out)
		})
	}
}

// TestValidateExitCodes has one row for each way validate can end.
func TestValidateExitCodes(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name string
		args []string
		exit int
		code string
	}{
		{"0: a valid manifest", []string{"testdata/validate/valid.yaml"}, ExitOK, ""},
		{"0: warnings without --strict", []string{"testdata/validate/warnings.yaml"}, ExitOK, ""},
		{"1: an error", []string{"testdata/validate/errors.yaml"}, ExitFindings, ""},
		{"1: a warning with --strict", []string{"testdata/validate/expired.yaml", "--strict", "--now", fixedNow}, ExitFindings, ""},
		{"1: a file that is not a manifest", []string{"testdata/validate/refused.yaml"}, ExitFindings, ""},
		{"2: a file that does not exist", []string{filepath.Join(dir, "absent.yaml")}, ExitUsage, CodeFileUnreadable},
		{"2: a directory", []string{dir}, ExitUsage, CodeFileNotRegular},
		{"2: two manifests", []string{"a.yaml", "b.yaml"}, ExitUsage, CodeUsage},
		{"2: --now that is not a time", []string{"--now", "yesterday", "testdata/validate/valid.yaml"}, ExitUsage, CodeTimeInvalid},
		{"2: --now without an offset", []string{"--now", "2026-12-01T00:00:00", "testdata/validate/valid.yaml"}, ExitUsage, CodeTimeInvalid},
		{"2: --max-diagnostics below the minimum", []string{"--max-diagnostics", "1", "testdata/validate/valid.yaml"}, ExitUsage, CodeUsage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, errOut := run(t, append([]string{"validate"}, tc.args...)...)
			if code != tc.exit {
				t.Errorf("exit %d, want %d; stderr %q", code, tc.exit, errOut)
			}
			if tc.code != "" {
				// A refusal is one line on standard error that ends in the
				// code, and nothing on standard output.
				if out != "" || !strings.HasSuffix(errOut, " ["+tc.code+"]\n") || !strings.HasPrefix(errOut, "dkcp validate: ") {
					t.Errorf("stdout %q, stderr %q", out, errOut)
				}
				// With --json the same refusal is a JSON document on
				// standard output.
				jcode, jout, jerr := run(t, append([]string{"validate", "--json"}, tc.args...)...)
				var doc refusalJSON
				if err := json.Unmarshal([]byte(jout), &doc); err != nil || doc.Error != tc.code || doc.Message == "" || jcode != tc.exit || jerr != "" {
					t.Errorf("--json: exit %d, stdout %q, stderr %q", jcode, jout, jerr)
				}
			}
		})
	}
}

func TestValidateDefaultsToKnowledgeYAMLInTheCurrentDirectory(t *testing.T) {
	project(t)
	code, out, errOut := run(t, "validate")
	if code != ExitOK || out != "knowledge.yaml: valid (0 errors, 0 warnings, 0 infos)\n" || errOut != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestValidateTakesFlagsBeforeAndAfterTheFile(t *testing.T) {
	_, before, _ := run(t, "validate", "--json", "--strict", "testdata/validate/warnings.yaml", "--now", fixedNow)
	_, after, _ := run(t, "validate", "testdata/validate/warnings.yaml", "--now", fixedNow, "--strict", "--json")
	if before != after || !strings.Contains(before, `"strict": true`) {
		t.Errorf("the two orders differ:\n%s\n%s", before, after)
	}
}

// TestValidateClock checks that the time comes from the command's clock,
// read once, and that --now replaces it. The library is never asked.
func TestValidateClock(t *testing.T) {
	const file = "testdata/validate/expired.yaml" // valid_until 2026-06-30
	before := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	after := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name    string
		clock   time.Time
		args    []string
		expired bool
	}{
		{"the clock is before the bound", before, nil, false},
		{"the clock is after the bound", after, nil, true},
		{"--now after the bound replaces the clock", before, []string{"--now", "2026-07-01T00:00:00Z"}, true},
		{"--now before the bound replaces the clock", after, []string{"--now", "2026-06-01T00:00:00+02:00"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, _ := runWithClock(t, tc.clock, append([]string{"validate", file}, tc.args...)...)
			if got := strings.Contains(out, string(diag.TemporalExpired)); got != tc.expired || code != ExitOK {
				t.Errorf("exit %d, expired %v, want %v\n%s", code, got, tc.expired, out)
			}
			// The clock was given, so the rule ran.
			if strings.Contains(out, string(diag.TemporalExpiryNotChecked)) {
				t.Errorf("the expiry rule did not run:\n%s", out)
			}
		})
	}
}

func TestValidateRefusesAFileOverTheSizeLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "large.yaml")
	writeFile(t, path, "project: x\n"+strings.Repeat("# padding\n", maxManifestBytes/10+1))
	code, out, _ := run(t, "validate", "--json", path)
	doc := decodeValidate(t, out)
	if code != ExitFindings || doc.Verdict != "invalid" || len(doc.Diagnostics) != 1 || doc.Diagnostics[0].Code != string(diag.TooLarge) {
		t.Errorf("exit %d, output %s", code, out)
	}
}

func TestValidateMaxDiagnostics(t *testing.T) {
	var b strings.Builder
	b.WriteString("kcp_version: \"0.34\"\nproject: many\nunits:\n")
	for i := 0; i < 40; i++ {
		b.WriteString("  - id: u" + strings.Repeat("x", i) + "\n    path: a.md\n    intent: i\n    scope: global\n    audience: [agent]\n    kind: nope\n")
	}
	path := filepath.Join(t.TempDir(), "many.yaml")
	writeFile(t, path, b.String())

	code, out, _ := run(t, "validate", "--json", "--max-diagnostics", "5", path)
	doc := decodeValidate(t, out)
	if code != ExitOK || len(doc.Diagnostics) != 5 {
		t.Fatalf("exit %d, %d diagnostics, want 5", code, len(doc.Diagnostics))
	}
	// The notice that the rest is left out is the last entry.
	if last := doc.Diagnostics[4]; last.Code != string(diag.DiagnosticsTruncated) {
		t.Errorf("the last diagnostic is %s", last.Code)
	}

	// The counts, and with --strict the verdict, come from everything that
	// was found: the limit only shortens the list.
	if doc.Counts.Warning != 40 {
		t.Errorf("%d warnings counted, want 40", doc.Counts.Warning)
	}
	infos := strings.ReplaceAll(b.String(), "    kind: nope\n", "    temporal: {valid_from: \"2030-01-01\"}\n")
	writeFile(t, path, infos+"  - {id: w, path: a.md, intent: i, scope: global, audience: [agent], kind: nope}\n")
	for _, limit := range []string{"2", "1000"} {
		if code, out, _ := run(t, "validate", "--strict", "--max-diagnostics", limit, path); code != ExitFindings || !strings.Contains(out, " warning "+string(diag.UnknownKind)+": ") {
			t.Errorf("--strict with the limit %s: exit %d\n%s", limit, code, out)
		}
	}

	// The reader of the file and the rules share the limit: 40 fields of
	// the wrong type are 4 diagnostics and a notice.
	writeFile(t, path, strings.ReplaceAll(b.String(), "kind: nope", "deprecated: perhaps"))
	code, out, _ = run(t, "validate", "--json", "--max-diagnostics", "5", path)
	doc = decodeValidate(t, out)
	wrongType := 0
	for _, d := range doc.Diagnostics {
		if d.Code == string(diag.WrongType) {
			wrongType++
		}
	}
	if code != ExitOK || wrongType != 4 || len(doc.Diagnostics) != 5 {
		t.Errorf("exit %d, %d wrong_type diagnostics of %d, want 4 of 5", code, wrongType, len(doc.Diagnostics))
	}

	// The verdict does not depend on the limit: an error is always listed.
	writeFile(t, path, b.String()+"  - id: last\n    intent: no path\n    scope: global\n    audience: [agent]\n")
	code, out, _ = run(t, "validate", "--max-diagnostics", "2", path)
	if code != ExitFindings || !strings.Contains(out, " error "+string(diag.UnitPathMissing)+": ") {
		t.Errorf("exit %d\n%s", code, out)
	}
}

func TestValidateNeverWritesAControlCharacterToATerminal(t *testing.T) {
	_, out, _ := run(t, "validate", "testdata/validate/control.yaml")
	if strings.ContainsAny(out, "\x1b\u202e") || strings.Count(out, "\n") != 3 {
		t.Errorf("control characters or extra lines in the output: %q", out)
	}
	if !strings.Contains(out, `unit gu\x1b[2Jide\u{202e})`) {
		t.Errorf("the unit id is not shown escaped: %q", out)
	}
	// JSON output keeps the text and lets JSON escape it.
	_, out, _ = run(t, "validate", "--json", "testdata/validate/control.yaml")
	if strings.ContainsRune(out, '\x1b') || !strings.Contains(out, `"unit": "gu\u001b[2Jide`) {
		t.Errorf("JSON output: %q", out)
	}
}

func TestValidateReadsNothingButTheNamedFile(t *testing.T) {
	// The unit file does not exist and the directory holds nothing else:
	// the verdict is the same, because no rule looks at the file system.
	dir := t.TempDir()
	t.Chdir(dir)
	writeFile(t, "knowledge.yaml", projectManifest(contentHashLines("content that is not there")...))
	if code, out, _ := run(t, "validate"); code != ExitOK {
		t.Errorf("exit %d\n%s", code, out)
	}
}

// upstreamFixtures is the conformance suite, read in place and never copied.
const upstreamFixtures = "../../../../conformance/upstream/fixtures"

// TestValidateAgreesWithTheConformanceRunner runs the command over upstream
// fixtures and compares its verdict with two things: the judging steps of
// the conformance runner (manifest.Parse, then validate.Validate, valid
// when there is no error), and for the named fixtures the "valid" member of
// the expected file itself.
func TestValidateAgreesWithTheConformanceRunner(t *testing.T) {
	named := map[string]bool{
		"level1/valid-minimal.yaml":                   true,
		"level1/valid-full-fields.yaml":               true,
		"level1/invalid-missing-id.yaml":              false,
		"level1/invalid-missing-intent.yaml":          false,
		"level2/invalid-circular-dependency.yaml":     true,
		"edge-cases/invalid-path-traversal.yaml":      false,
		"edge-cases/invalid-absolute-path.yaml":       false,
		"edge-cases/valid-empty-units.yaml":           false,
		"edge-cases/valid-unicode-ids.yaml":           true,
		"edge-cases/invalid-federation-http-url.yaml": false,
		"diagnostics/near-miss-and-malformed.yaml":    true,
	}
	for name, valid := range named {
		raw, err := os.ReadFile(filepath.Join(upstreamFixtures, filepath.FromSlash(strings.TrimSuffix(name, ".yaml")+".expected.json")))
		if err != nil {
			t.Fatal(err)
		}
		var expected struct {
			Valid      *bool `json:"valid"`
			ParseError bool  `json:"parse_error"`
		}
		if err := json.Unmarshal(raw, &expected); err != nil {
			t.Fatal(err)
		}
		// A fixture the parser must refuse has parse_error and no "valid".
		fileSays := !expected.ParseError && expected.Valid != nil && *expected.Valid
		if (expected.Valid == nil && !expected.ParseError) || fileSays != valid {
			t.Errorf("%s: the test expects valid=%v and the expected file says otherwise", name, valid)
		}
	}

	var files []string
	for _, family := range []string{"level1", "level2", "level3", "edge-cases", "diagnostics", "value-semantics", "eligibility"} {
		matches, err := filepath.Glob(filepath.Join(upstreamFixtures, family, "*.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, matches...)
	}
	if len(files) < 50 {
		t.Fatalf("only %d fixtures found under %s", len(files), upstreamFixtures)
	}
	seen := 0
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		m, ds := manifest.Parse(data, document.Limits{})
		runnerValid := m != nil && !diag.HasErrors(ds) && !diag.HasErrors(validate.Validate(m, validate.Options{}))

		code, out, errOut := run(t, "validate", path)
		if code != ExitOK && code != ExitFindings {
			t.Errorf("%s: exit %d, stderr %q", path, code, errOut)
			continue
		}
		if got := code == ExitOK; got != runnerValid {
			t.Errorf("%s: the command says valid=%v, the runner says %v\n%s", path, got, runnerValid, out)
		}
		rel, _ := filepath.Rel(upstreamFixtures, path)
		if want, ok := named[filepath.ToSlash(rel)]; ok {
			seen++
			if got := code == ExitOK; got != want {
				t.Errorf("%s: the command says valid=%v, the expected file says %v\n%s", path, got, want, out)
			}
		}
	}
	if seen != len(named) {
		t.Errorf("%d of the %d named fixtures were run", seen, len(named))
	}
}

// Rule: a Go program reads the --json output of validate into the types
// of the library: each diagnostic decodes into a diag.Diagnostic with its
// severity, and encoding it again gives the same document.
func TestValidateJSONDecodesIntoDiagnostics(t *testing.T) {
	for _, file := range []string{"testdata/validate/errors.yaml", "testdata/validate/expired.yaml", "testdata/validate/control.yaml"} {
		for _, args := range [][]string{{"validate", "--json", file}, {"validate", "--json", "--strict", file}} {
			_, out, _ := run(t, args...)
			var doc validateJSON
			dec := json.NewDecoder(strings.NewReader(out))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&doc); err != nil {
				t.Fatalf("%v: %v\n%s", args, err, out)
			}
			if len(doc.Diagnostics) == 0 {
				t.Fatalf("%v: no diagnostics to read", args)
			}
			plain := decodeValidate(t, out)
			for i, d := range doc.Diagnostics {
				if d.Severity.String() != plain.Diagnostics[i].Severity || string(d.Code) != plain.Diagnostics[i].Code {
					t.Errorf("%v: diagnostic %d read as %s %s, the document says %s %s", args, i,
						d.Severity, d.Code, plain.Diagnostics[i].Severity, plain.Diagnostics[i].Code)
				}
			}
			again, err := marshalJSON(doc, "  ")
			if err != nil || string(again) != out {
				t.Errorf("%v: encoding what was read gives another document (%v):\n%s\nwant:\n%s", args, err, again, out)
			}
		}
	}
}
