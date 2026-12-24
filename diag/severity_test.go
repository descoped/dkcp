package diag_test

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
)

// declaredCodes reads the codes from the constants of codes.go and of every
// codes_*.go.
func declaredCodes(t *testing.T) map[diag.Code]string {
	t.Helper()
	names, err := filepath.Glob("codes*.go")
	if err != nil {
		t.Fatal(err)
	}
	var decls []ast.Decl
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		decls = append(decls, file.Decls...)
	}
	declared := map[diag.Code]string{}
	for _, decl := range decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs := spec.(*ast.ValueSpec)
			if ident, ok := vs.Type.(*ast.Ident); !ok || ident.Name != "Code" {
				continue
			}
			value, err := strconv.Unquote(vs.Values[0].(*ast.BasicLit).Value)
			if err != nil {
				t.Fatal(err)
			}
			if other, twice := declared[diag.Code(value)]; twice {
				t.Errorf("%s and %s are the same code %q", other, vs.Names[0].Name, value)
			}
			declared[diag.Code(value)] = vs.Names[0].Name
		}
	}
	if len(declared) < 100 {
		t.Fatalf("found %d codes", len(declared))
	}
	return declared
}

// TestEveryCodeHasASeverity: a code cannot be added to a codes file without an
// entry in the table, and the table has no entry for a code that is gone.
func TestEveryCodeHasASeverity(t *testing.T) {
	declared := declaredCodes(t)
	listed := map[diag.Code]bool{}
	for _, code := range diag.Codes() {
		listed[code] = true
		if _, ok := declared[code]; !ok {
			t.Errorf("the table has the code %q, which no codes file declares", code)
		}
	}
	for code, name := range declared {
		if !listed[code] {
			t.Errorf("%s (%q) has no entry in the table of severity.go", name, code)
		}
		if _, known := diag.DefaultSeverity(code); !known {
			t.Errorf("DefaultSeverity does not know %s", name)
		}
	}
	codes := diag.Codes()
	for i := 1; i < len(codes); i++ {
		if codes[i-1] >= codes[i] {
			t.Fatalf("Codes is not sorted: %q before %q", codes[i-1], codes[i])
		}
	}
}

func TestSeverityOfACode(t *testing.T) {
	for _, tc := range []struct {
		code            diag.Code
		normal, strict  diag.Severity
		raised, isKnown bool
	}{
		{diag.TooLarge, diag.SeverityError, diag.SeverityError, false, true},
		{diag.WrongType, diag.SeverityWarning, diag.SeverityWarning, false, true},
		{diag.DuplicateUnitID, diag.SeverityWarning, diag.SeverityError, true, true},
		{diag.TooManyTriggers, diag.SeverityWarning, diag.SeverityError, true, true},
		{diag.PathPercentEncoded, diag.SeverityError, diag.SeverityError, false, true},
		// A code that is not declared: an error, so that a caller who does
		// not look at the second result fails closed.
		{"no_such_code", diag.SeverityError, diag.SeverityError, false, false},
		{"", diag.SeverityError, diag.SeverityError, false, false},
	} {
		normal, known := diag.DefaultSeverity(tc.code)
		strict, strictKnown := diag.StrictSeverity(tc.code)
		if normal != tc.normal || strict != tc.strict || known != tc.isKnown || strictKnown != tc.isKnown || diag.RaisedByStrict(tc.code) != tc.raised {
			t.Errorf("%q: default %s, strict %s, raised %v, known %v", tc.code, normal, strict, diag.RaisedByStrict(tc.code), known)
		}
	}
}

// TestStrictRaisesOnlyWarnings: strict validation turns a warning into an
// error. An info or an error marked strict would be a mistake in the table.
func TestStrictRaisesOnlyWarnings(t *testing.T) {
	raised := 0
	for _, code := range diag.Codes() {
		if !diag.RaisedByStrict(code) {
			continue
		}
		raised++
		if s, _ := diag.DefaultSeverity(code); s != diag.SeverityWarning {
			t.Errorf("%s is marked strict and is %s by default", code, s)
		}
	}
	if raised == 0 {
		t.Error("no code is marked strict")
	}
}

func TestParseSeverity(t *testing.T) {
	for _, s := range []diag.Severity{diag.SeverityInfo, diag.SeverityWarning, diag.SeverityError} {
		got, err := diag.ParseSeverity(s.String())
		if err != nil || got != s {
			t.Errorf("ParseSeverity(%q) = %v, %v", s.String(), got, err)
		}
	}
	for _, name := range []string{"", "Error", "ERROR", "fatal", "severity(7)", " error", "error\n", "2"} {
		if got, err := diag.ParseSeverity(name); err == nil {
			t.Errorf("ParseSeverity(%q) = %v, want an error", name, got)
		}
	}
}

// TestDiagnosticRoundTripsThroughJSON: what a program reads from the JSON
// of a diagnostic is the diagnostic that was written.
func TestDiagnosticRoundTripsThroughJSON(t *testing.T) {
	in := []diag.Diagnostic{
		{Code: diag.DuplicateKey, Severity: diag.SeverityError, Message: "the key appears twice", Path: "units[3].id", Unit: "guide", Line: 12, Column: 5},
		{Code: diag.WrongType, Severity: diag.SeverityWarning, Message: "m"},
		{Code: diag.DiagnosticsTruncated, Severity: diag.SeverityInfo, Message: "3 more"},
	}
	data, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out []diag.Diagnostic
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Errorf("got %+v\nwant %+v", out, in)
	}
	// A severity that is not one is an error, never a default.
	for _, text := range []string{`{"code":"c","severity":"fatal"}`, `{"code":"c","severity":2}`, `{"code":"c","severity":""}`} {
		var d diag.Diagnostic
		if err := json.Unmarshal([]byte(text), &d); err == nil {
			t.Errorf("%s was read as %+v", text, d)
		}
	}
}
