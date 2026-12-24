package compose

import (
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/validate"
)

// Rule: composition carries the triggers of a unit as written. The limit of
// 20 triggers, the cut to 60 code points and the removal of empty and
// repeated entries belong to the consumer view (EffectiveTriggers) and are
// reported by the validator; the composed manifest never holds the
// recovered list.
func TestTriggersAreCarriedAsWritten(t *testing.T) {
	long := strings.Repeat("é", 70)
	var written []string
	for i := range 23 {
		written = append(written, "t"+string(rune('a'+i)))
	}
	written = append(written, "", "ta", "TA", long)
	var list strings.Builder
	list.WriteString("triggers:")
	for _, trigger := range written {
		list.WriteString("\n  - \"" + trigger + "\"")
	}
	for _, tt := range []struct {
		name  string
		files map[string]string
		id    string
	}{
		{"an included unit", map[string]string{
			"knowledge.yaml": doc(includes("source: a.yaml\nas: p")),
			"a.yaml":         doc("", u("x", list.String())),
		}, "p:x"},
		{"a unit of the composing manifest", map[string]string{
			"knowledge.yaml": doc(includes("source: a.yaml"), u("x", list.String())),
			"a.yaml":         doc("", u("y")),
		}, "x"},
		{"an included unit with another field overridden", map[string]string{
			"knowledge.yaml": doc(includes("source: a.yaml") + "  overrides:\n    - id: x\n      intent: \"Other?\"\n"),
			"a.yaml":         doc("", u("x", list.String())),
		}, "x"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			res := ok(t, tt.files)
			unit, _ := unitOf(t, res, tt.id)
			if got := unit.Triggers.Value(); !slices.Equal(got, written) {
				t.Errorf("triggers = %q, want the %d as written", got, len(written))
			}
			if got := unit.EffectiveTriggers(); len(got) != 20 || len(got) >= len(written) {
				t.Errorf("the consumer view has %d triggers", len(got))
			}
			// The validator still sees what the author wrote.
			found := validate.Validate(res.Manifest, validate.Options{QualifiedIDs: true})
			for _, code := range []diag.Code{diag.TriggerEmpty, diag.TriggerDuplicate} {
				if !diag.Has(found, code) {
					t.Errorf("the validator does not report %s on the composed manifest: %v", code, codesOf(found))
				}
			}
		})
	}
}

// Rule: an included manifest may begin with a "%YAML 1.2" directive; any
// other version is refused as it is for a manifest read on its own.
func TestIncludedManifestWithYAMLDirective(t *testing.T) {
	res := ok(t, map[string]string{
		"knowledge.yaml": doc(includes("source: a.yaml")),
		"a.yaml":         "%YAML 1.2\n---\n" + doc("", u("x")),
	})
	wantIDs(t, res, "x")

	res = run(t, map[string]string{
		"knowledge.yaml": doc(includes("source: a.yaml")),
		"a.yaml":         "%YAML 1.1\n---\n" + doc("", u("x")),
	})
	if res.Manifest != nil || !diag.Has(res.Diagnostics, diag.CompositionSourceInvalid) {
		t.Fatalf("a manifest with %%YAML 1.1 was included: %v", res.Diagnostics)
	}
	if !diag.Has(res.Sources[1].Diagnostics, diag.YAMLVersionUnsupported) {
		t.Errorf("the source does not say why: %v", res.Sources[1].Diagnostics)
	}
}
