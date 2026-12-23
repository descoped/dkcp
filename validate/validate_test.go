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

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/validate"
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
		t.Fatalf("the test manifest is refused: %v\n%s", parseDiags, diag.Clip(src, 2000))
	}
	diags := validate.Validate(m, opts)
	// Every rule test goes through here, so every code of this package is
	// held to the severity the table of package diag gives it.
	for _, d := range diags {
		want, known := diag.DefaultSeverity(d.Code)
		if opts.Strict {
			want, known = diag.StrictSeverity(d.Code)
		}
		if !known || d.Severity != want {
			t.Errorf("%s is reported as %s; the table of package diag says %s (known: %v)", d.Code, d.Severity, want, known)
		}
	}
	return diags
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
	// The cases are the codes the table of package diag marks strict, no
	// more and no fewer.
	marked := 0
	for _, code := range diag.Codes() {
		if diag.RaisedByStrict(code) {
			marked++
		}
	}
	if marked != 6 {
		t.Errorf("package diag marks %d codes strict, this test has 6 cases", marked)
	}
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
			if !diag.RaisedByStrict(code) {
				t.Errorf("package diag does not mark %s strict", code)
			}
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

// TestComposingManifestNeedsNoUnits is finding K18: a manifest with includes
// may leave out its own units, and only then.
func TestComposingManifestNeedsNoUnits(t *testing.T) {
	const includes = "composition:\n  includes:\n    - source: base.yaml\n"
	tests := []struct {
		name string
		src  string
		want diag.Code // "" for none of the two
	}{
		{"includes and no units", head + includes, ""},
		{"includes and an empty list", head + includes + "units: []\n", ""},
		{"includes and units that are not a list", head + includes + "units: none\n", diag.UnitsMissing},
		{"no composition", head, diag.UnitsMissing},
		{"an empty list and no composition", head + "units: []\n", diag.UnitsEmpty},
		{"a composition block without includes", head + "composition:\n  excludes:\n    - id: a\n", diag.UnitsMissing},
		{"an empty includes list", head + "composition:\n  includes: []\n", diag.UnitsMissing},
	}
	for _, tt := range tests {
		diags := run(t, tt.src, validate.Options{})
		for _, code := range []diag.Code{diag.UnitsMissing, diag.UnitsEmpty} {
			if got := diag.Has(diags, code); got != (code == tt.want) {
				t.Errorf("%s: %s reported = %v; diagnostics %v", tt.name, code, got, diags)
			}
		}
	}
}

// TestCompositionTargetJudgedStatically covers what the validator can say
// about an override or exclude target without the included files: it names
// no unit when there is no include, or when every include has a prefix and
// the id carries none of them. An include without a prefix can supply any
// id, also a prefixed one from an include of its own.
func TestCompositionTargetJudgedStatically(t *testing.T) {
	tests := []struct {
		name     string
		includes string
		id       string
		unknown  bool
	}{
		{"no includes", "", "alpha", true},
		{"a flat include", "    - source: a.yaml\n", "alpha", false},
		{"a flat include and a prefixed id", "    - source: a.yaml\n", "c:alpha", false},
		{"a flat and a prefixed include", "    - source: a.yaml\n    - source: b.yaml\n      as: p\n", "c:alpha", false},
		{"its prefix", "    - source: a.yaml\n      as: p\n", "p:alpha", false},
		{"its prefix, nested", "    - source: a.yaml\n      as: p\n", "p:c:alpha", false},
		{"another prefix", "    - source: a.yaml\n      as: p\n", "q:alpha", true},
		{"no prefix where every include has one", "    - source: a.yaml\n      as: p\n", "alpha", true},
	}
	for _, tt := range tests {
		src := head + "composition:\n"
		if tt.includes != "" {
			src += "  includes:\n" + tt.includes
		}
		src += "  excludes:\n    - id: \"" + tt.id + "\"\nunits:\n" + unit("local")
		if got := diag.Has(run(t, src, validate.Options{}), diag.CompositionTargetUnknown); got != tt.unknown {
			t.Errorf("%s: reported unknown = %v, want %v", tt.name, got, tt.unknown)
		}
	}
}

// TestQualifiedIDs covers the id of a unit after composition: prefixes and
// an id joined by colons, accepted only when the caller says the manifest is
// a composed one.
func TestQualifiedIDs(t *testing.T) {
	tests := []struct {
		id        string
		qualified bool // accepted with QualifiedIDs
	}{
		{"plain", true},
		{"platform:deploy", true},
		{"a.b:c-d:e", true},
		{":deploy", false},
		{"platform:", false},
		{"a::b", false},
		{"Platform:deploy", false},
		{"platform/deploy", false},
		{"platform:My_Unit", false},
	}
	for _, tt := range tests {
		src := doc("", "  - id: \""+tt.id+"\"\n    path: a.md\n    intent: i\n    scope: global\n    audience: [agent]\n")
		plain := tt.id == "plain"
		if got := !diag.Has(run(t, src, validate.Options{}), diag.UnitIDPattern); got != plain {
			t.Errorf("%q as written: accepted = %v", tt.id, got)
		}
		if got := !diag.Has(run(t, src, validate.Options{QualifiedIDs: true}), diag.UnitIDPattern); got != tt.qualified {
			t.Errorf("%q with QualifiedIDs: accepted = %v, want %v", tt.id, got, tt.qualified)
		}
	}
	// A reference to a qualified id resolves like any other.
	src := doc("", "  - id: \"p:a\"\n    path: a.md\n    intent: i\n    scope: global\n    audience: [agent]\n    depends_on: [\"p:b\"]\n",
		"  - id: \"p:b\"\n    path: b.md\n    intent: i\n    scope: global\n    audience: [agent]\n")
	if diags := run(t, src, validate.Options{QualifiedIDs: true, Strict: true}); len(diags) != 0 {
		t.Errorf("diagnostics = %v", diags)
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
						t.Fatalf("not reported; got %v\n%s", diags, diag.Clip(c.src, 2000))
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
	var decls []ast.Decl
	for _, name := range []string{"../diag/codes.go", "../diag/codes_lists.go"} {
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		decls = append(decls, file.Decls...)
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
	for _, decl := range decls {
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
		t.Fatal("found no codes of the validate package in ../diag")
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
		for i, u := range m.EffectiveUnits() {
			u.EffectiveTriggers()
			u.EffectiveAccess()
			m.EffectiveSensitivity(&m.EffectiveUnits()[i])
			m.EffectiveAuthority(&u).Value().Permission("execute")
			m.EffectiveIndexing(&u)
			m.EffectiveDelegation(&u)
			m.EffectiveTemporal(&u)
		}
	})
}

// TestDiagnosticsAreTruncated covers the limit on the number of diagnostics:
// the rest are counted, and an error is kept so the verdict stays the same.
func TestDiagnosticsAreTruncated(t *testing.T) {
	var units []string
	for i := 0; i < 50; i++ {
		units = append(units, unit("u"+strconv.Itoa(i), "kind: robot"))
	}
	// The serving rule runs after the unit rules, so its error comes after
	// fifty warnings.
	src := doc("serving: {manifest: [\"http://example.com/knowledge.yaml\"]}", units...)

	all := run(t, src, validate.Options{})
	if len(all) != 51 || diag.Has(all, diag.DiagnosticsTruncated) {
		t.Fatalf("with the default limit: %d diagnostics", len(all))
	}

	// The limit is the number of entries returned: eight warnings, the
	// error and the notice.
	cut := run(t, src, validate.Options{MaxDiagnostics: 10})
	if len(cut) != 10 {
		t.Fatalf("%d diagnostics, want 10", len(cut))
	}
	if !diag.Has(diag.WithSeverity(cut, diag.SeverityError), diag.ServingNotHTTPS) {
		t.Error("the error after the limit must be kept")
	}
	last := cut[len(cut)-1]
	if last.Code != diag.DiagnosticsTruncated || last.Severity != diag.SeverityInfo || !strings.HasPrefix(last.Message, "42 more") {
		t.Errorf("last diagnostic = %v", last)
	}
}

// TestStrictErrorsSurviveTheLimit: a warning that strict raises to an error
// counts as an error when the limit decides what to keep.
func TestStrictErrorsSurviveTheLimit(t *testing.T) {
	src := doc("", unit("a", "kind: robot"), unit("b", "kind: robot"), unit("b"))
	diags := run(t, src, validate.Options{Strict: true, MaxDiagnostics: 1})
	if !diag.Has(diag.WithSeverity(diags, diag.SeverityError), diag.DuplicateUnitID) {
		t.Errorf("diagnostics: %v", diags)
	}
}

// TestLongValuesAreCutInMessages covers one long value that many places
// refer to through an alias: each diagnostic stays small.
func TestLongValuesAreCutInMessages(t *testing.T) {
	long := strings.Repeat("ø", 50_000)
	src := head + "x-long: &long \"" + long + "\"\nunits:\n" +
		"  - {id: *long, path: a.md, intent: i, scope: *long, audience: [*long, *long], kind: *long, authority: {*long : *long}}\n"
	diags := run(t, src, validate.Options{})
	if len(diags) < 5 {
		t.Fatalf("diagnostics: %d", len(diags))
	}
	for _, d := range diags {
		if len(d.Message) > 600 || len(d.Path) > 2*diag.MaxValueLength+3 || len(d.Unit) > diag.MaxValueLength+3 {
			t.Errorf("%s: message of %d bytes, path of %d bytes, unit of %d bytes", d.Code, len(d.Message), len(d.Path), len(d.Unit))
		}
	}
}

// TestLargeListsStayFast feeds the rules that compare two lists with lists
// of 20,000 entries, and a playbook of 2,000 steps that all use the same
// skill. Each rule must stay linear in the size of the file; a rule that
// compares every pair for every step would run for hours here.
func TestLargeListsStayFast(t *testing.T) {
	tokens := "[" + numberedLong("t", 20_000) + "]"
	src := doc("authority_level_scale: "+tokens+"\ntask_types:\n"+strings.Repeat("  - {id: x, authority_level: nope}\n", 2000),
		unit("s", "kind: skill", "action_scope: {tools: "+tokens+", deny: {tools: "+tokens+"}}"),
		unit("c", "charter: {scope: {propose: "+tokens+", never: "+tokens+"}, authority: suggest}"),
		playbook("action_scope: {deny: {tools: "+tokens+"}}", "steps: ["+strings.Repeat("{id: x, uses: s},", 2000)+"]"),
	)
	start := time.Now()
	diags := run(t, src, validate.Options{})
	if elapsed := time.Since(start); elapsed > slowdown*5*time.Second {
		t.Errorf("validation took %v", elapsed)
	}
	if !diag.Has(diags, diag.DiagnosticsTruncated) {
		t.Errorf("expected the diagnostics to reach the limit, got %d", len(diags))
	}
}

func numberedLong(prefix string, n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(prefix)
		b.WriteString(strconv.Itoa(i))
	}
	return b.String()
}
