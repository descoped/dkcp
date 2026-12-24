package compose

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
)

// everything is a composition that uses every feature and provokes most
// diagnostics.
func everything() map[string]string {
	base := doc(restrictiveRoot+"relationships:\n  - from: a\n    to: b\n    type: enables\n",
		u("a", "depends_on: [b]", "access: restricted"), u("b"), u("c", "external_depends_on:\n  - manifest: m\n    unit: x"))
	return map[string]string{
		"knowledge.yaml": doc(permissiveRoot+`composition:
  includes:
    - source: base.yaml
      as: base
      integrity:
        manifest_hash:
          algorithm: sha256
          value: "`+sha256Of(base)+`"
    - source: sub/other.yaml
    - source: sub/other.yaml
      as: again
      integrity:
        expected_signer: key-1
    - source: leaf.yaml
  overrides:
    - id: base:a
      access: public
      title: "Extension"
    - id: nothing
      intent: "x"
  excludes:
    - id: base:b
    - id: nothing
`, u("local", "depends_on: [base:b]"), u("x")),
		"base.yaml":      base,
		"sub/other.yaml": doc(includes("source: ../leaf.yaml")+"trust:\n  audit:\n    agent_must_log: true\n", u("x"), u("y")),
		"leaf.yaml":      doc("", u("y"), u("z")),
	}
}

// Rule: the same input gives byte-identical output, with the diagnostics in
// the same order.
func TestSameInputSameOutput(t *testing.T) {
	first := snapshot(t, run(t, everything()))
	for i := 0; i < 20; i++ {
		if again := snapshot(t, run(t, everything())); again != first {
			t.Fatalf("run %d differs:\n%s\n%s", i, first, again)
		}
	}
	res := ok(t, everything())
	// The scenario is only worth repeating if it exercises the features.
	for _, code := range []diag.Code{
		diag.CompositionIncludeUnverified, diag.CompositionSignerNotChecked, diag.CompositionIDCollision,
		diag.CompositionOverrideWidens, diag.CompositionTargetUnknown, diag.CompositionExcludeReferenced,
		diag.CompositionLocalReplaces, diag.CompositionExternalDropped, diag.CompositionRootNotCarried,
	} {
		if !diag.Has(res.Diagnostics, code) {
			t.Errorf("the scenario does not report %s: %v", code, codesOf(res.Diagnostics))
		}
	}
	// The same through a file system.
	root, _ := tree(t, everything())
	loader := NewRootLoader(root, document.Limits{})
	if onDisk := snapshot(t, Compose(bg, loader, "knowledge.yaml", Options{})); onDisk != first {
		t.Errorf("the result from disk differs:\n%s\n%s", first, onDisk)
	}
}

// codeCases has, for every code of this package, one composition that
// reports it and the severity it has.
var codeCases = map[diag.Code]struct {
	severity diag.Severity
	files    map[string]string
	opts     Options
}{
	diag.CompositionCycle: {diag.SeverityError,
		map[string]string{"knowledge.yaml": doc(includes("source: knowledge.yaml"))}, Options{}},
	diag.CompositionTooDeep: {diag.SeverityError,
		map[string]string{"knowledge.yaml": doc(includes("source: a.yaml")), "a.yaml": doc(includes("source: b.yaml")), "b.yaml": doc("", u("x"))},
		Options{Limits: Limits{MaxDepth: 1}}},
	diag.CompositionTooManyIncludes: {diag.SeverityError,
		map[string]string{"knowledge.yaml": doc(includes("source: a.yaml", "source: a.yaml")), "a.yaml": doc("", u("x"))},
		Options{Limits: Limits{MaxIncludes: 1}}},
	diag.CompositionTooManyUnits: {diag.SeverityError,
		map[string]string{"knowledge.yaml": doc(includes("source: a.yaml")), "a.yaml": doc("", u("a"), u("b"))},
		Options{Limits: Limits{MaxUnits: 3}}},
	diag.CompositionTooManyReferences: {diag.SeverityError,
		map[string]string{"knowledge.yaml": doc(includes("source: a.yaml")), "a.yaml": doc("", u("a", "depends_on: [b, c]"), u("b"), u("c"))},
		Options{Limits: Limits{MaxReferences: 1}}},
	diag.CompositionTooLarge: {diag.SeverityError,
		map[string]string{"knowledge.yaml": doc(includes("source: a.yaml")), "a.yaml": doc("", u("a"))},
		Options{Limits: Limits{MaxBytes: 120}}},
	diag.CompositionCancelled: {diag.SeverityError, nil, Options{}}, // TestCancelled
	diag.CompositionRemoteUnsupported: {diag.SeverityError,
		map[string]string{"knowledge.yaml": doc(includes("source: https://example.com/k.yaml"))}, Options{}},
	diag.CompositionSourceNotFound: {diag.SeverityError,
		map[string]string{"knowledge.yaml": doc(includes("source: missing.yaml"))}, Options{}},
	diag.CompositionSourceUnreadable: {diag.SeverityError, nil, Options{}}, // TestSourceRefusals
	diag.CompositionSourceInvalid: {diag.SeverityError,
		map[string]string{"knowledge.yaml": doc(includes("source: a.yaml")), "a.yaml": "- not a manifest\n"}, Options{}},
	diag.CompositionEntryMalformed: {diag.SeverityError,
		map[string]string{"knowledge.yaml": doc("composition:\n  excludes:\n    - {}\n")}, Options{}},
	diag.CompositionPrefixInvalid: {diag.SeverityError,
		map[string]string{"knowledge.yaml": doc(includes("source: a.yaml\nas: \"a:b\"")), "a.yaml": doc("", u("x"))}, Options{}},
	diag.CompositionPrefixConflict: {diag.SeverityError,
		map[string]string{"knowledge.yaml": doc(includes("source: a.yaml\nas: p", "source: b.yaml\nas: p")), "a.yaml": doc("", u("x")), "b.yaml": doc("", u("x"))}, Options{}},
	diag.CompositionIDInvalid: {diag.SeverityError,
		map[string]string{"knowledge.yaml": doc(includes("source: a.yaml")), "a.yaml": doc("", u("p:x"))}, Options{}},
	diag.CompositionIntegrityFailed: {diag.SeverityError,
		map[string]string{"knowledge.yaml": doc(includes("source: a.yaml\n" + pin("sha256", sha256Of("other")))), "a.yaml": doc("", u("x"))}, Options{}},
	diag.CompositionIncludeFailed: {diag.SeverityWarning,
		map[string]string{"knowledge.yaml": doc(includes("source: a.yaml\nas: a\n" + pin("sha256", sha256Of("other")))), "a.yaml": doc("", u("x"))},
		Options{KeepFailedIncludesAsPointers: true}},
	diag.CompositionIncludeUnverified: {diag.SeverityInfo,
		map[string]string{"knowledge.yaml": doc(includes("source: a.yaml")), "a.yaml": doc("", u("x"))}, Options{}},
	diag.CompositionSignerNotChecked: {diag.SeverityWarning,
		map[string]string{"knowledge.yaml": doc(includes("source: a.yaml\nintegrity:\n  expected_signer: k")), "a.yaml": doc("", u("x"))}, Options{}},
	diag.CompositionIDCollision: {diag.SeverityWarning,
		map[string]string{"knowledge.yaml": doc(includes("source: a.yaml", "source: b.yaml")), "a.yaml": doc("", u("x")), "b.yaml": doc("", u("x"))}, Options{}},
	diag.CompositionAliasCollision: {diag.SeverityWarning,
		map[string]string{"knowledge.yaml": doc(includes("source: a.yaml", "source: b.yaml")),
			"a.yaml": doc("", u("x", "aliases: [n]")), "b.yaml": doc("", u("y", "aliases: [n]"))}, Options{}},
	diag.CompositionLocalReplaces: {diag.SeverityInfo,
		map[string]string{"knowledge.yaml": doc(includes("source: a.yaml"), u("x")), "a.yaml": doc("", u("x"))}, Options{}},
	diag.CompositionOverrideWidens: {diag.SeverityWarning,
		map[string]string{"knowledge.yaml": doc(includes("source: a.yaml") + "  overrides:\n    - id: x\n      access: public\n"),
			"a.yaml": doc("", u("x", "access: restricted"))}, Options{}},
	diag.CompositionExcludeReferenced: {diag.SeverityWarning,
		map[string]string{"knowledge.yaml": doc(includes("source: a.yaml") + "  excludes:\n    - id: x\n"),
			"a.yaml": doc("", u("x"), u("y", "depends_on: [x]"))}, Options{}},
	diag.CompositionAttestationLost: {diag.SeverityError,
		map[string]string{"knowledge.yaml": doc(includes("source: a.yaml")),
			"a.yaml": doc("trust:\n  agent_requirements:\n    require_attestation: true\n", u("x", "access: restricted"))}, Options{}},
	diag.CompositionRootNotCarried: {diag.SeverityWarning,
		map[string]string{"knowledge.yaml": doc(includes("source: a.yaml")),
			"a.yaml": doc("agents:\n  - id: g\n    authority_level: observe\n", u("x"))}, Options{}},
	diag.CompositionExternalDropped: {diag.SeverityWarning,
		map[string]string{"knowledge.yaml": doc(includes("source: a.yaml")),
			"a.yaml": doc("", u("x", "external_depends_on:\n  - manifest: m\n    unit: y"))}, Options{}},
}

// TestEveryCodeHasARule reads the code registry and fails when a code of
// this package has no composition that reports it, so a code cannot be
// added without a test. Each diagnostic names its file, its field and, for
// a field of a file, its position.
func TestEveryCodeHasARule(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "../diag/codes_composition.go", nil, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST || gen.Doc == nil || !strings.Contains(gen.Doc.Text(), "compose package") {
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
			if _, ok := codeCases[diag.Code(value)]; !ok {
				t.Errorf("code %s (%q) has no case", vs.Names[0].Name, value)
			}
		}
	}
	if seen == 0 || seen != len(codeCases) {
		t.Errorf("the registry has %d codes of this package, the table has %d cases", seen, len(codeCases))
	}
	for code, tc := range codeCases {
		if tc.files == nil {
			continue // reported only by a loader or a context; see the test named beside it
		}
		t.Run(string(code), func(t *testing.T) {
			res := run(t, tc.files, tc.opts)
			found := find(res.Diagnostics, code)
			if len(found) == 0 {
				t.Fatalf("not reported: %v", res.Diagnostics)
			}
			for _, d := range found {
				if d.Severity != tc.severity {
					t.Errorf("severity = %s, want %s", d.Severity, tc.severity)
				}
				if d.Message == "" || d.Source == "" {
					t.Errorf("a diagnostic needs a message and a source: %+v", d)
				}
			}
			if (tc.severity == diag.SeverityError) != (res.Manifest == nil) {
				t.Errorf("severity %s and manifest nil = %v", tc.severity, res.Manifest == nil)
			}
		})
	}
}
