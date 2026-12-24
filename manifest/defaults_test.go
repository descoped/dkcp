package manifest

import (
	"slices"
	"testing"

	"github.com/descoped/dkcp/document"
)

func parseUnit(t *testing.T, root, unit string) (*Manifest, Unit) {
	t.Helper()
	m, ds := Parse([]byte("kcp_version: \"0.34\"\nproject: p\n"+root+"units:\n  - id: a\n    path: a.md\n    "+unit+"\n"), document.Limits{})
	if m == nil || len(m.Units.Value()) != 1 {
		t.Fatalf("no unit: %v", ds)
	}
	return m, m.Units.Value()[0]
}

// Rule: a unit that carries its root defaults has the same ceiling without
// its manifest, and a unit that replaces an inherited block states the new
// one itself.
func TestWithRootDefaultsRemembersWhoStatedAValue(t *testing.T) {
	var none Manifest
	for name, tc := range map[string]struct{ root, unit, level string }{
		"visibility default below the sensitivity": {"visibility: {default: public}\n", "sensitivity: restricted", "restricted"},
		"visibility default above the sensitivity": {"visibility: {default: restricted}\n", "sensitivity: public", "restricted"},
		"compliance above the sensitivity":         {"compliance: {sensitivity: restricted}\n", "sensitivity: public", "public"},
		"visibility of the unit":                   {"visibility: {default: restricted}\n", "visibility: {default: public}", "public"},
		"unreadable compliance":                    {"compliance: {sensitivity: secret}\n", "license: MIT", ""},
		"compliance that is no mapping":            {"compliance: 5\n", "license: MIT", ""},
	} {
		t.Run(name, func(t *testing.T) {
			m, u := parseUnit(t, tc.root, tc.unit)
			carried := m.WithRootDefaults(u, true)
			for where, got := range map[string]string{"own": first(m.SensitivityForCeiling(&u)), "carried": first(none.SensitivityForCeiling(&carried))} {
				if got != tc.level {
					t.Errorf("%s: %q, want %q", where, got, tc.level)
				}
			}
		})
	}

	m, u := parseUnit(t, "visibility: {default: public}\n", "sensitivity: restricted")
	carried := m.WithRootDefaults(u, true)
	carried.Visibility = Some(carried.Visibility.Value())
	if level, _ := none.SensitivityForCeiling(&carried); level != SensitivityPublic {
		t.Errorf("a visibility block that replaces the inherited one is read as the root default: %q", level)
	}

	m, u = parseUnit(t, "compliance: {sensitivity: restricted}\n", "sensitivity: internal")
	carried = m.WithRootDefaults(u, true)
	carried.Compliance = Some(Compliance{Sensitivity: Some(SensitivityConfidential)})
	if level, _ := none.SensitivityForCeiling(&carried); level != SensitivityConfidential {
		t.Errorf("a compliance block that replaces the inherited one is read as the root default: %q", level)
	}
}

func first(level string, known bool) string {
	if !known {
		return ""
	}
	return level
}

// Rule: a value that cannot be read is carried as written, not as the most
// restrictive value it is read as.
func TestWithRootDefaultsKeepsUnreadableValues(t *testing.T) {
	m, u := parseUnit(t, "authority: {modify: [x]}\nindexing: [open]\nvisibility: 5\nfreshness_policy: 5\n", "license: MIT")
	carried := m.WithRootDefaults(u, true)
	if !carried.Authority.Value().Modify.IsInvalid() || !carried.Indexing.IsInvalid() ||
		!carried.Visibility.IsInvalid() || !carried.FreshnessPolicy.IsInvalid() {
		t.Errorf("unreadable fields after the move: %v", carried.UnreadableFields())
	}
}

// Rule: the source blocks are written only when they are asked for.
func TestWithRootDefaultsSourceBlocks(t *testing.T) {
	m, u := parseUnit(t, "payment: {default_tier: free}\n", "license: MIT")
	if with, without := m.WithRootDefaults(u, true), m.WithRootDefaults(u, false); !with.Payment.IsSet() || !without.Payment.IsAbsent() {
		t.Errorf("payment with source = %v, without = %v", with.Payment.IsSet(), !without.Payment.IsAbsent())
	}
}

// Rule: a field is unreadable when any part of it is.
func TestUnreadableFields(t *testing.T) {
	for unit, want := range map[string][]string{
		"access: restricted":       nil,
		"access: secret":           {"access"},
		"kind: novel":              nil,
		"intent: [x]":              {"intent"},
		"not_for: [x, {y: z}]":     {"not_for"},
		"steps: [{depends_on: x}]": {"steps"},
		"delegation: {human_in_the_loop: {required: maybe}}":             {"delegation"},
		"visibility: {conditions: [{then: {sensitivity: secret}}]}":      {"visibility"},
		"authority: {deploy: maybe}":                                     {"authority"},
		"authority: {deploy: denied, x-note: free}":                      nil,
		"visibility: {conditions: [{then: {authority: {deploy: [x]}}}]}": {"visibility"},
	} {
		_, u := parseUnit(t, "", unit)
		if got := u.UnreadableFields(); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", unit, got, want)
		}
	}
}
