package codes

import (
	"regexp"
	"strings"
	"testing"
)

var codeForm = regexp.MustCompile(`^[a-z0-9]+([_-][a-z0-9]+)*$`)

// TestEntriesAreComplete checks every entry of the generated list: a code
// in the form of a code, a package, a name, a meaning, and a severity that
// is one.
func TestEntriesAreComplete(t *testing.T) {
	if len(All()) < 100 {
		t.Fatalf("the list has %d entries; run go generate", len(All()))
	}
	seen := map[string]bool{}
	for _, e := range All() {
		if !codeForm.MatchString(e.Code) || e.Package == "" || e.Name == "" || e.Text == "" {
			t.Errorf("incomplete entry: %+v", e)
		}
		switch e.Severity {
		case "", "error", "warning", "info", "hint":
		default:
			t.Errorf("%s: severity %q", e.Code, e.Severity)
		}
		if e.Strict && e.Severity != "warning" {
			t.Errorf("%s: strict applies to a warning, not to %q", e.Code, e.Severity)
		}
		// A package declares a code once. Two packages may share one.
		if key := e.Package + " " + e.Code; seen[key] {
			t.Errorf("%s is listed twice for %s", e.Code, e.Package)
		} else {
			seen[key] = true
		}
	}
}

// TestEveryDiagnosticHasASeverity: a diagnostic is an error, a warning or
// an info; the generator must have found which for every code of diag.
func TestEveryDiagnosticHasASeverity(t *testing.T) {
	n := 0
	for _, e := range All() {
		if e.Package != "diag" {
			continue
		}
		n++
		if e.Severity != "error" && e.Severity != "warning" && e.Severity != "info" {
			t.Errorf("%s: severity %q", e.Code, e.Severity)
		}
	}
	if n < 100 {
		t.Errorf("%d codes of diag are listed", n)
	}
}

func TestLookup(t *testing.T) {
	if got := Lookup("unit_id_pattern"); len(got) != 1 || got[0].Package != "diag" || !got[0].Strict || got[0].Severity != "warning" {
		t.Errorf("unit_id_pattern: %+v", got)
	}
	if got := Lookup("content_hash_mismatch"); len(got) != 4 {
		t.Errorf("content_hash_mismatch has %d entries, want one each for diag, integrity, render and the MCP server", len(got))
	}
	if got := Lookup("no_such_code"); got != nil {
		t.Errorf("an unknown code has entries: %+v", got)
	}
}

func TestFormat(t *testing.T) {
	e := Entry{Code: "a_code", Package: "pkg", Name: "ACode", Severity: "warning", Strict: true, Text: "What it means.", Refs: []string{"SPEC §1", "finding T2"}}
	want := "a_code\n  severity:  warning (error with --strict)\n  declared:  pkg (ACode)\n  see:       SPEC §1; finding T2\n  What it means.\n"
	if got := e.Format(); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	if got := (Entry{Code: "b", Package: "p", Name: "B", Text: "T."}).Format(); strings.Contains(got, "see:") || !strings.Contains(got, "severity:  -\n") {
		t.Errorf("an entry without a severity and references: %q", got)
	}
}
