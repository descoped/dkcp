package validate_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/descoped/descoped-kcp/diag"
	"github.com/descoped/descoped-kcp/document"
	"github.com/descoped/descoped-kcp/manifest"
	"github.com/descoped/descoped-kcp/validate"
)

const head = "kcp_version: \"0.34\"\nproject: p\n"

// unit renders a valid unit with the given id, followed by extra fields.
func unit(id string, fields ...string) string {
	s := "  - id: " + id + "\n    path: " + id + ".md\n    intent: i\n    scope: global\n    audience: [agent]\n"
	for _, field := range fields {
		for _, line := range strings.Split(strings.TrimRight(field, "\n"), "\n") {
			s += "    " + line + "\n"
		}
	}
	return s
}

// doc renders a manifest: the two root fields every manifest needs, more
// root fields, and the units.
func doc(root string, units ...string) string {
	if root != "" && !strings.HasSuffix(root, "\n") {
		root += "\n"
	}
	return head + root + "units:\n" + strings.Join(units, "")
}

// one is a manifest with one valid unit that has extra fields.
func one(fields ...string) string { return doc("", unit("a", fields...)) }

// root is a manifest with one valid unit and extra root fields.
func root(fields string) string { return doc(fields, unit("a")) }

func run(t *testing.T, src string, opts validate.Options) []diag.Diagnostic {
	t.Helper()
	m, parseDiags := manifest.Parse([]byte(src), document.Limits{})
	if m == nil {
		t.Fatalf("the test manifest is refused: %v\n%s", parseDiags, src)
	}
	return validate.Validate(m, opts)
}

func TestCleanManifestHasNoDiagnostics(t *testing.T) {
	if diags := run(t, one(), validate.Options{}); len(diags) != 0 {
		t.Errorf("diagnostics: %v", diags)
	}
}

func TestNilManifest(t *testing.T) {
	if diags := validate.Validate(nil, validate.Options{}); diags != nil {
		t.Errorf("diagnostics: %v", diags)
	}
}

func TestEmptyManifestDoesNotPanic(t *testing.T) {
	diags := validate.Validate(&manifest.Manifest{}, validate.Options{Now: time.Now(), Strict: true})
	if !diag.Has(diags, diag.ProjectMissing) || !diag.Has(diags, diag.UnitsMissing) {
		t.Errorf("diagnostics: %v", diags)
	}
}

func TestDiagnosticsAreSortedAndCarryTheUnit(t *testing.T) {
	diags := run(t, doc("", unit("b", "kind: robot"), unit("a", "format: clay", "kind: robot")), validate.Options{})
	if len(diags) != 3 {
		t.Fatalf("diagnostics: %v", diags)
	}
	if !sort.SliceIsSorted(diags, func(i, j int) bool {
		if diags[i].Line != diags[j].Line {
			return diags[i].Line < diags[j].Line
		}
		return diags[i].Column < diags[j].Column
	}) {
		t.Errorf("not sorted by position: %v", diags)
	}
	if diags[0].Unit != "b" || diags[0].Path != "units[0].kind" || diags[0].Line != 9 {
		t.Errorf("first diagnostic = %+v", diags[0])
	}
	if diags[2].Unit != "a" {
		t.Errorf("last diagnostic = %+v", diags[2])
	}
}

// TestStrict covers the warnings a validator in CI raises to errors.
func TestStrict(t *testing.T) {
	tests := map[diag.Code]string{
		diag.DuplicateUnitID: doc("", unit("a"), unit("a")),
		diag.UnitIDPattern:   doc("", unit("My_Unit")),
		diag.AliasPattern:    one("aliases: [Bad_Alias]"),
		diag.AliasCollision:  doc("", unit("a", "aliases: [b]"), unit("b")),
		diag.TriggerTooLong:  one("triggers: [" + strings.Repeat("x", 61) + "]"),
		diag.TooManyTriggers: one("triggers: [" + strings.Repeat("t, ", 21) + "]"),
	}
	for code, src := range tests {
		t.Run(string(code), func(t *testing.T) {
			lenient := run(t, src, validate.Options{})
			if diag.HasErrors(lenient) || !diag.Has(lenient, code) {
				t.Errorf("without strict, want a warning: %v", lenient)
			}
			strict := run(t, src, validate.Options{Strict: true})
			if !diag.Has(diag.WithSeverity(strict, diag.SeverityError), code) {
				t.Errorf("with strict, want an error: %v", strict)
			}
		})
	}
	// Strict leaves every other warning a warning.
	if diags := run(t, one("kind: robot"), validate.Options{Strict: true}); diag.HasErrors(diags) {
		t.Errorf("unknown kind must stay a warning: %v", diags)
	}
}

// TestKCPVersionNeverRejects is finding S2: any kcp_version is processed.
func TestKCPVersionNeverRejects(t *testing.T) {
	for _, version := range []string{"0.1", "0.20", "0.34", "0.35", "1.0", "99.0", "banana", "0.15"} {
		src := "kcp_version: \"" + version + "\"\nproject: p\nunits:\n" + unit("a")
		if diags := run(t, src, validate.Options{}); diag.HasErrors(diags) {
			t.Errorf("kcp_version %q: %v", version, diags)
		}
	}
}

// TestTriggerLengthCountsCodePoints is finding P8: the limit of 60 is in
// Unicode code points, not bytes and not UTF-16 units.
func TestTriggerLengthCountsCodePoints(t *testing.T) {
	sixty := strings.Repeat("ø", 60)  // 120 bytes
	astral := strings.Repeat("𝒳", 60) // 240 bytes, 120 UTF-16 units
	if diags := run(t, one("triggers: [\""+sixty+"\", \""+astral+"\"]"), validate.Options{}); len(diags) != 0 {
		t.Errorf("60 code points are within the limit: %v", diags)
	}
	if diags := run(t, one("triggers: [\""+sixty+"ø\"]"), validate.Options{}); !diag.Has(diags, diag.TriggerTooLong) {
		t.Errorf("61 code points are over the limit: %v", diags)
	}
}

// TestRules has one entry per rule. Each rule has cases where it must be
// reported, with its severity, and cases close to them where it must not.
func TestRules(t *testing.T) {
	for _, r := range rules {
		t.Run(string(r.code), func(t *testing.T) {
			for _, c := range r.cases {
				t.Run(c.name, func(t *testing.T) {
					diags := run(t, c.src, c.opts)
					var found []diag.Diagnostic
					for _, d := range diags {
						if d.Code == r.code {
							found = append(found, d)
						}
					}
					if !c.hit {
						if len(found) > 0 {
							t.Errorf("must not be reported: %v", found)
						}
						return
					}
					if len(found) == 0 {
						t.Fatalf("not reported; got %v\n%s", diags, c.src)
					}
					for _, d := range found {
						if d.Severity != r.severity {
							t.Errorf("severity = %s, want %s: %v", d.Severity, r.severity, d)
						}
						if d.Message == "" || d.Path == "" || d.Line == 0 {
							t.Errorf("a diagnostic needs a message, a path and a position: %+v", d)
						}
					}
				})
			}
		})
	}
}

// TestEveryCodeHasARule reads the code registry and fails when a code of
// this package has no entry in the rule table, so a rule cannot be added
// without a test.
func TestEveryCodeHasARule(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "../diag/codes.go", nil, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	tested := map[string]bool{}
	for _, r := range rules {
		if tested[string(r.code)] {
			t.Errorf("code %q has two entries in the rule table", r.code)
		}
		tested[string(r.code)] = true
		if len(r.cases) == 0 {
			t.Errorf("code %q has no cases", r.code)
		}
		hit := false
		for _, c := range r.cases {
			hit = hit || c.hit
		}
		if !hit {
			t.Errorf("code %q has no case where it is reported", r.code)
		}
	}
	seen := 0
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST || gen.Doc == nil || !strings.Contains(gen.Doc.Text(), "validate package") {
			continue
		}
		for _, spec := range gen.Specs {
			vs := spec.(*ast.ValueSpec)
			value, err := strconv.Unquote(vs.Values[0].(*ast.BasicLit).Value)
			if err != nil {
				t.Fatal(err)
			}
			seen++
			if vs.Doc == nil {
				t.Errorf("code %s has no documentation", vs.Names[0].Name)
			}
			if !tested[value] {
				t.Errorf("code %s (%q) has no entry in the rule table", vs.Names[0].Name, value)
			}
		}
	}
	if seen == 0 {
		t.Fatal("found no codes of the validate package in ../diag/codes.go")
	}
	if seen != len(rules) {
		t.Errorf("the registry has %d codes of this package, the rule table has %d entries", seen, len(rules))
	}
}

func FuzzValidate(f *testing.F) {
	f.Add([]byte(one()))
	for _, r := range rules {
		for _, c := range r.cases {
			f.Add([]byte(c.src))
		}
	}
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	f.Fuzz(func(t *testing.T, data []byte) {
		m, _ := manifest.Parse(data, document.Limits{MaxBytes: 64 << 10, MaxNodes: 20_000, MaxDepth: 32})
		if m == nil {
			return
		}
		for _, d := range validate.Validate(m, validate.Options{Now: now, Strict: true}) {
			if d.Code == "" || d.Message == "" {
				t.Fatalf("a diagnostic without a code or a message: %+v", d)
			}
		}
		m.Map()
		m.MapCompact()
		m.Dependencies()
	})
}
