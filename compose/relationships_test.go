package compose

import (
	"slices"
	"testing"
)

// Rule: a relationship is listed once when the same declaration arrives by
// two paths, or when two declarations say the same in from, to and type and
// nothing else. Two declarations with fields outside the model are both
// kept, and so are two that are not complete.
func TestRelationshipsThatAreOne(t *testing.T) {
	rel := func(lines string) string {
		return "relationships:\n  - from: x\n    to: y\n    type: enables\n" + lines
	}
	diamond := func(shared string) map[string]string {
		return map[string]string{
			"knowledge.yaml": doc(includes("source: a.yaml", "source: b.yaml")),
			"a.yaml":         doc(includes("source: c.yaml\nas: p")),
			"b.yaml":         doc(includes("source: c.yaml\nas: p")),
			"c.yaml":         doc(shared, u("x"), u("y")),
		}
	}
	two := func(a, b string) map[string]string {
		return map[string]string{
			"knowledge.yaml": doc(includes("source: a.yaml", "source: b.yaml")),
			"a.yaml":         doc(a, u("x")),
			"b.yaml":         doc(b, u("y")),
		}
	}
	tests := []struct {
		name  string
		files map[string]string
		want  []string // the note of each relationship that is kept
	}{
		{"the same three fields in two files", two(rel(""), rel("")), []string{""}},
		{"different fields outside the model", two(rel("    note: one\n"), rel("    note: two\n")), []string{"one", "two"}},
		{"a field outside the model on one side", two(rel(""), rel("    note: two\n")), []string{"", "two"}},
		{"equal fields outside the model, two declarations", two(rel("    note: one\n"), rel("    note: one\n")), []string{"one", "one"}},
		{"one declaration by two paths", diamond(rel("")), []string{""}},
		{"one declaration with a field outside the model by two paths", diamond(rel("    note: one\n")), []string{"one"}},
		{"two declarations that name no end", two("relationships:\n  - from: [x]\n    to: y\n", "relationships:\n  - from: [z]\n    to: y\n"),
			[]string{"", ""}},
		{"one incomplete declaration by two paths", diamond("relationships:\n  - from: [x]\n    to: y\n"), []string{""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := ok(t, tt.files)
			var got []string
			for _, r := range res.Manifest.Relationships.Value() {
				note := ""
				if node := r.Extra["note"]; node != nil {
					note = node.Text
				}
				got = append(got, note)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("notes = %q, want %q", got, tt.want)
			}
		})
	}
}
