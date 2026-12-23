package compose

import (
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/validate"
)

// Rule: an alias that two manifests of a composition use is reported, and
// kept on both units (SPEC §4.2a, finding K3).
func TestAliasCollision(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		// want has for each warning the unit it is about and the unit or
		// file it names.
		want [][2]string
	}{
		{"two includes", map[string]string{
			"knowledge.yaml": doc(includes("source: a.yaml\nas: one", "source: b.yaml\nas: two")),
			"a.yaml":         doc("", u("x", "aliases: [n, m]")),
			"b.yaml":         doc("", u("y", "aliases: [n]")),
		}, [][2]string{{"two:y", "one:x"}}},
		{"an include and the composing manifest", map[string]string{
			"knowledge.yaml": doc(includes("source: a.yaml"), u("local", "aliases: [n]")),
			"a.yaml":         doc("", u("x", "aliases: [n]")),
		}, [][2]string{{"local", "\"x\" from \"a.yaml\""}}},
		{"an alias that is the id of another manifest's unit", map[string]string{
			"knowledge.yaml": doc(includes("source: a.yaml"), u("local")),
			"a.yaml":         doc("", u("x", "aliases: [local]")),
		}, [][2]string{{"x", "\"local\" of unit \"x\" is the id of a unit from \"knowledge.yaml\""}}},
		{"one file under two prefixes", map[string]string{
			"knowledge.yaml": doc(includes("source: a.yaml\nas: one", "source: a.yaml\nas: two")),
			"a.yaml":         doc("", u("x", "aliases: [n]")),
		}, [][2]string{{"two:x", "one:x"}}},
		{"one file by two paths is one unit", map[string]string{
			"knowledge.yaml": doc(includes("source: b.yaml", "source: c.yaml")),
			"b.yaml":         doc(includes("source: a.yaml")),
			"c.yaml":         doc(includes("source: a.yaml")),
			"a.yaml":         doc("", u("x", "aliases: [n]")),
		}, nil},
		{"two units of one file: the validator's finding", map[string]string{
			"knowledge.yaml": doc(includes("source: a.yaml\nas: one")),
			"a.yaml":         doc("", u("x", "aliases: [n]"), u("y", "aliases: [n]")),
		}, nil},
		{"an alias equal to an id that took a prefix", map[string]string{
			"knowledge.yaml": doc(includes("source: a.yaml\nas: one"), u("local", "aliases: [x]")),
			"a.yaml":         doc("", u("x")),
		}, nil},
		{"the unit with the alias was replaced", map[string]string{
			"knowledge.yaml": doc(includes("source: a.yaml", "source: b.yaml"), u("local", "aliases: [n]")),
			"a.yaml":         doc("", u("x", "aliases: [n]")),
			"b.yaml":         doc("", u("x")),
		}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := ok(t, tt.files)
			got := find(res.Diagnostics, diag.CompositionAliasCollision)
			if len(got) != len(tt.want) {
				t.Fatalf("%d warnings, want %d: %v", len(got), len(tt.want), got)
			}
			for i, want := range tt.want {
				if got[i].Unit != want[0] || !strings.Contains(got[i].Message, want[1]) || got[i].Line == 0 {
					t.Errorf("warning %d is %+v, want one about %q that names %q", i, got[i], want[0], want[1])
				}
				if un, _ := unitOf(t, res, want[0]); un.Aliases.IsAbsent() {
					t.Errorf("the alias was removed from %q", want[0])
				}
			}
			// The validator sees every collision of the composed manifest.
			if all := validate.Validate(res.Manifest, validate.Options{QualifiedIDs: true}); len(tt.want) > 0 && !diag.Has(all, diag.AliasCollision) {
				t.Errorf("the validator does not report alias_collision: %v", codesOf(all))
			}
		})
	}
}

// Rule: aliases count against the limit on references each time they are
// merged, so one long list cannot be multiplied through many includes.
func TestAliasesAreBounded(t *testing.T) {
	files := map[string]string{
		"knowledge.yaml": doc(includes("source: a.yaml\nas: one", "source: a.yaml\nas: two")),
		"a.yaml":         doc("", u("x", "aliases: [k, l, m]")),
	}
	// Three when a.yaml is composed and three for each include.
	if res := run(t, files, Options{Limits: Limits{MaxReferences: 9}}); res.Manifest == nil {
		t.Errorf("nine aliases under a limit of nine: %v", res.Diagnostics)
	}
	if res := run(t, files, Options{Limits: Limits{MaxReferences: 8}}); !diag.Has(res.Diagnostics, diag.CompositionTooManyReferences) {
		t.Errorf("nine aliases under a limit of eight: %v", res.Diagnostics)
	}
}
