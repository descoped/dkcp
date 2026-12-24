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
// restrictive value when it cannot be read is one that an override must
// write readably (K24). The list of the manifest package is the authority.
func TestLimitingFieldsMustBeReadableOnAnOverride(t *testing.T) {
	for _, field := range manifest.LimitingFields() {
		name, _, _ := strings.Cut(field.Field, ".")
		if len(limiting([]string{name})) == 0 {
			t.Errorf("%s limits, and an override of it that cannot be read is left out without a word", name)
		}
	}
}

// overrideExample is a unit and an override that replaces one limit of it.
type overrideExample struct{ unit, override string }

// comparedExamples are the fields that widened judges, each with an override
// that it must report.
var comparedExamples = map[string]overrideExample{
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
	"audience":         {"language: en", "audience: [agent, human]"},
	"kind":             {"kind: executable", "kind: knowledge"},
	"deprecated":       {"deprecated: true", "deprecated: false"},
	"discovery":        {"discovery:\n  verification_status: deprecated\n  source: manual", "discovery:\n  source: manual"},
}

// uncomparedExamples has an override to report for each field of uncompared.
var uncomparedExamples = map[string]overrideExample{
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
	"format":              "how to read the content",
	"content_type":        "how to read the content",
	"language":            "how to read the content",
	"scope":               "text for selection",
	"license":             "a statement about the content",
	"update_frequency":    "a statement about the content",
	"depends_on":          "a reference",
	"supersedes":          "a reference",
	"triggers":            "text for selection",
	"hints":               "never change validity or access (SPEC §4.10)",
	"payment":             "advisory for an agent; the serving system enforces it",
	"rate_limits":         "advisory (SPEC §4.15)",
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
		_, judged := comparedExamples[name]
		_, describes := describingFields[name]
		places := 0
		for _, in := range []bool{judged, slices.Contains(uncompared, name), describes} {
			if in {
				places++
			}
		}
		if places != 1 {
			t.Errorf("the unit field %s is in %d places; it must be judged by widened, or named in uncompared, or be in describingFields", name, places)
		}
		if judged != slices.Contains(compared, name) {
			t.Errorf("the unit field %s: in compared = %v, has an example = %v", name, !judged, judged)
		}
	}
	for _, list := range [][]string{uncompared, slices.Collect(maps.Keys(comparedExamples)), slices.Collect(maps.Keys(describingFields)), compared} {
		for _, name := range list {
			if !slices.Contains(names, name) {
				t.Errorf("%s is not a field of the unit model", name)
			}
		}
	}
	if len(uncomparedExamples) != len(uncompared) {
		t.Errorf("%d examples for the %d fields of uncompared", len(uncomparedExamples), len(uncompared))
	}

	examples := maps.Clone(comparedExamples)
	maps.Copy(examples, uncomparedExamples)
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

// Rule (K8, K23, RD27): an override that takes the status deprecated out of
// discovery makes a withdrawn unit load eligible again, so it is reported.
// Every other change of discovery describes, and is not.
func TestOverrideOfAWithdrawnUnitIsReported(t *testing.T) {
	const withdrawn = "discovery: {verification_status: deprecated, source: manual, confidence: 0.9}"
	for name, tc := range map[string]struct {
		root, unit, override string
		reported             bool
	}{
		"another status":           {"", withdrawn, "discovery: {verification_status: verified, confidence: 0.9}", true},
		"a block without a status": {"", withdrawn, "discovery: {source: manual, confidence: 0.8}", true},
		"withdrawn by the root":    {withdrawn + "\n", "", "discovery: {source: manual}", true},
		"still withdrawn":          {"", withdrawn, "discovery: {verification_status: deprecated}", false},
		"another field":            {"", withdrawn, "language: en", false},
		"never withdrawn":          {"", "discovery: {verification_status: rumored, confidence: 0.3}", "discovery: {verification_status: verified, confidence: 0.9}", false},
	} {
		t.Run(name, func(t *testing.T) {
			var lines []string
			if tc.unit != "" {
				lines = append(lines, tc.unit)
			}
			res := ok(t, map[string]string{
				"base.yaml":      doc(tc.root, u("a", lines...)),
				"knowledge.yaml": doc(includes("source: base.yaml") + "  overrides:\n    - id: a\n      " + tc.override + "\n"),
			})
			found := find(res.Diagnostics, diag.CompositionOverrideWidens)
			if len(found) > 0 != tc.reported || tc.reported && !strings.Contains(found[0].Message, "discovery.verification_status") {
				t.Errorf("reported %v, want %v", found, tc.reported)
			}
		})
	}
}
