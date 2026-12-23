package compose

import (
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/manifest"
)

// unitFieldNames are the fields of the unit model, by name.
func unitFieldNames() []string {
	var names []string
	for _, f := range unitFields() {
		names = append(names, f.name)
	}
	return names
}

// Rule: a unit field that the manifest package reads as its most
// restrictive value when it cannot be read replaces the unit's own value on
// an override too, whatever its type (R3). The list of the manifest package
// is the authority; load_eligible is the one addition, for the reason given
// at limitingOnOverride.
func TestLimitingFieldsReplaceOnOverride(t *testing.T) {
	want := map[string]bool{"load_eligible": true}
	for _, field := range manifest.LimitingFields() {
		name, _, _ := strings.Cut(field.Field, ".")
		if slices.Contains(unitFieldNames(), name) {
			want[name] = true
		}
	}
	for name := range want {
		if !limitingOnOverride[name] {
			t.Errorf("%s limits, and an override that cannot be read would leave the unit's own value", name)
		}
	}
	for name := range limitingOnOverride {
		if !want[name] {
			t.Errorf("%s is in limitingOnOverride and does not limit by manifest.LimitingFields", name)
		}
	}
}
