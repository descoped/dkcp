package manifest

import "testing"

// Rule (E15): devops and operator are one audience; every other value is itself.
func TestHasAudience(t *testing.T) {
	for _, c := range []struct {
		list  []string
		value string
		want  bool
	}{
		{[]string{"operator"}, "devops", true},
		{[]string{"human", "devops"}, "operator", true},
		{[]string{"devops"}, "devops", true},
		{[]string{"agent"}, "agent", true},
		{[]string{"agent"}, "operator", false},
		{[]string{"DevOps"}, "operator", false},
		{nil, "operator", false},
	} {
		if got := HasAudience(c.list, c.value); got != c.want {
			t.Errorf("HasAudience(%q, %q) = %t", c.list, c.value, got)
		}
	}
}
