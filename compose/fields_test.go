package compose

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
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

// overrideExample is a unit and an override that replaces one limit of it.
type overrideExample struct{ unit, override string }

// comparedFields are the fields that widened judges, each with an override
// that it must report.
var comparedFields = map[string]overrideExample{
	"access":           {"access: restricted", "access: public"},
	"sensitivity":      {"sensitivity: restricted", "sensitivity: public"},
	"compliance":       {"compliance:\n  regulations: [GDPR]", "compliance:\n  regulations: []"},
	"authority":        {"authority:\n  modify: denied", "authority:\n  modify: initiative"},
	"indexing":         {"indexing: none", "indexing: open"},
	"delegation":       {"delegation:\n  max_depth: 1", "delegation:\n  max_depth: 2"},
	"load_eligible":    {"kind: skill", "load_eligible: true"},
	"not_for":          {"not_for: [x]\nnot_for_strict: true", "not_for: [y]"},
	"not_for_strict":   {"not_for: [x]\nnot_for_strict: true", "not_for_strict: false"},
	"temporal":         {"temporal:\n  valid_until: \"2026-01-01\"", "temporal:\n  valid_until: \"2027-01-01\""},
	"freshness_policy": {"freshness_policy:\n  max_age_days: 1", "freshness_policy:\n  max_age_days: 2"},
}

// uncomparedFields has an override to report for each field of uncompared.
var uncomparedFields = map[string]overrideExample{
	"action_scope":          {"kind: skill\naction_scope:\n  tools: [read]", "action_scope:\n  tools: [shell]"},
	"authority_level":       {"kind: skill\nauthority_level: observe", "authority_level: act"},
	"charter":               {"kind: policy\ncharter:\n  purpose: \"a\"", "charter:\n  purpose: \"b\""},
	"steps":                 {"kind: playbook\nsteps:\n  - id: s\n    action: \"a\"", "steps:\n  - id: s\n    action: \"b\""},
	"visibility":            {"visibility:\n  default: restricted", "visibility:\n  default: public"},
	"auth":                  {"auth:\n  methods:\n    - type: oauth2", "auth:\n  methods:\n    - type: none"},
	"auth_scope":            {"auth_scope: admin", "auth_scope: read"},
	"requires_capabilities": {"requires_capabilities: [x]", "requires_capabilities: [y]"},
	"content_hash": {"content_hash:\n  algorithm: sha256\n  value: \"" + strings.Repeat("a", 64) + "\"",
		"content_hash:\n  algorithm: sha256\n  value: \"" + strings.Repeat("b", 64) + "\""},
	"validated": {"validated: \"2020-01-01\"", "validated: \"2026-01-01\""},
}

// describingFields neither grant nor limit, so an override of one needs no
// report. The reason is the ground for the place: read it before adding a
// field here.
var describingFields = map[string]string{
	"id":                  "the target of an override; never replaced",
	"aliases":             "names for lookup, never for a reference (SPEC §4.2a)",
	"path":                "which content the unit is; Provenance names the file whose override replaced it",
	"intent":              "text for selection",
	"kind":                "a kind grants nothing itself; what it changes for load_eligible is compared there",
	"format":              "how to read the content",
	"content_type":        "how to read the content",
	"language":            "how to read the content",
	"scope":               "text for selection",
	"audience":            "who the unit is written for; access says who may read it (SPEC §4.6, §4.11)",
	"license":             "a statement about the content",
	"update_frequency":    "a statement about the content",
	"depends_on":          "a reference",
	"supersedes":          "a reference",
	"triggers":            "text for selection",
	"hints":               "never change validity or access (SPEC §4.10)",
	"deprecated":          "a statement about the content",
	"payment":             "advisory for an agent; the serving system enforces it",
	"rate_limits":         "advisory (SPEC §4.15)",
	"discovery":           "how the unit was found and how certain it is",
	"content_structure":   "how the content is organised",
	"external_depends_on": "a reference",
}

// Rule: every field of the unit model is placed. A field that grants or
// limits is judged by widened or named in uncompared, and the example shows
// that an override of it is reported; any other field is in
// describingFields with its reason. A field added to the model is in none
// of them and fails here, so an override cannot widen it without a report.
func TestEveryUnitFieldIsClassified(t *testing.T) {
	names := unitFieldNames()
	for _, name := range names {
		_, compared := comparedFields[name]
		_, describes := describingFields[name]
		places := 0
		for _, in := range []bool{compared, slices.Contains(uncompared, name), describes} {
			if in {
				places++
			}
		}
		if places != 1 {
			t.Errorf("the unit field %s is in %d places; it must be judged by widened, or named in uncompared, or be in describingFields", name, places)
		}
		if limitingOnOverride[name] && describes {
			t.Errorf("the unit field %s limits (limitingOnOverride) and is listed as describing", name)
		}
	}
	for _, list := range [][]string{uncompared, slices.Collect(maps.Keys(comparedFields)), slices.Collect(maps.Keys(describingFields)),
		slices.Collect(maps.Keys(limitingOnOverride))} {
		for _, name := range list {
			if !slices.Contains(names, name) {
				t.Errorf("%s is not a field of the unit model", name)
			}
		}
	}
	if len(uncomparedFields) != len(uncompared) {
		t.Errorf("%d examples for the %d fields of uncompared", len(uncomparedFields), len(uncompared))
	}

	examples := maps.Clone(comparedFields)
	maps.Copy(examples, uncomparedFields)
	for name, example := range examples {
		t.Run(name, func(t *testing.T) {
			res := ok(t, map[string]string{
				"knowledge.yaml": doc(includes("source: base.yaml") + "  overrides:\n    - id: a\n      " +
					strings.ReplaceAll(example.override, "\n", "\n      ") + "\n"),
				"base.yaml": doc("", u("a", example.unit)),
			})
			found := find(res.Diagnostics, diag.CompositionOverrideWidens)
			if len(found) != 1 || !strings.Contains(found[0].Message, ": "+name) {
				t.Errorf("the override of %s is not reported: %v", name, res.Diagnostics)
			}
		})
	}
}
