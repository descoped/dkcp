package manifest

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
)

// Rule: what an author writes about an agent that loads the content of a unit is one answer, from the unit's own
// fields and the root defaults. A value that cannot be read counts as the strictest. The answer is the same for a unit
// that carries its root defaults to another manifest.
func TestLoadLimits(t *testing.T) {
	denied, approval := LoadLimits{Denied: true}, LoadLimits{NeedsApproval: true}
	only := func(names ...string) LoadLimits { return LoadLimits{Restrictions: names} }
	everyRestriction := LoadLimits{NeedsApproval: true, Restrictions: []string{
		"no-external-llm", "no-logging", "no-cross-border", "no-ai-training", "audit-required"}}
	var none Manifest
	for _, tc := range []struct {
		root, unit string
		want       LoadLimits
	}{
		{"", "", LoadLimits{}},

		{"", "authority: {read: initiative}", LoadLimits{}},
		{"", "authority: {modify: denied, summarize: denied}", LoadLimits{}},
		{"", "authority: {read: denied}", denied},
		{"", "authority: {read: requires_approval}", approval},
		{"", "authority: {read: deny}", denied},
		{"", "authority: {read: 7}", denied},
		{"", "authority: nothing", denied},
		{"authority: {read: denied}\n", "", denied},
		{"authority: {read: denied}\n", "authority: {read: initiative}", LoadLimits{}},
		{"authority: [x]\n", "", denied},

		{"", "indexing: open", LoadLimits{}},
		{"", "indexing: read-only", LoadLimits{}},
		{"", "indexing: no-train", LoadLimits{}},
		{"", "indexing: none", denied},
		{"", "indexing: noone", denied},
		{"", "indexing: {deny: [train, read]}", denied},
		{"", "indexing: {deny: [train]}", LoadLimits{}},
		{"", "indexing: {deny: [raed]}", denied},
		{"", "indexing: {allow: [index]}", LoadLimits{}},
		{"indexing: none\n", "", denied},
		{"indexing: none\n", "indexing: open", LoadLimits{}},

		{"", "delegation: {human_in_the_loop: {required: true}}", approval},
		{"", "delegation: {human_in_the_loop: {required: false}}", LoadLimits{}},
		{"", "delegation: {human_in_the_loop: {approval_mechanism: uma}}", LoadLimits{}},
		{"", "delegation: {human_in_the_loop: always}", approval},
		{"delegation: {human_in_the_loop: {required: true}}\n", "delegation: {max_depth: 2}", approval},
		{"delegation: {human_in_the_loop: {required: true}}\n", "delegation: {human_in_the_loop: {approval_mechanism: uma}}", approval},
		{"", "delegation: {max_depth: 1}", LoadLimits{}},
		{"", "delegation: {max_depth: 0}", denied},
		{"", "delegation: {max_depth: many}", denied},
		{"", "delegation: strict", LoadLimits{Denied: true, NeedsApproval: true}},

		{"", "compliance: {restrictions: []}", LoadLimits{}},
		{"", "compliance: {restrictions: [human-approval-required]}", approval},
		{"", "compliance: {restrictions: [no-logging, no-external-llm, no-logging]}", only("no-logging", "no-external-llm")},
		{"", "compliance: {restrictions: [no-external-lm]}", only("no-external-lm")},
		{"", "compliance: {restrictions: no-logging}", everyRestriction},
		{"", "compliance: {restrictions: [no-logging, [x]]}", everyRestriction},
		{"", "compliance: strict", everyRestriction},
		{"compliance: {restrictions: [no-logging]}\n", "", only("no-logging")},
		{"compliance: {restrictions: [no-logging]}\n", "compliance: {sensitivity: public}", only("no-logging")},
		{"compliance: {restrictions: [no-logging]}\n", "compliance: {restrictions: [audit-required]}", only("audit-required")},
		{"compliance: {restrictions: [no-logging]}\n", "compliance: {restrictions: audit-required}", everyRestriction},
		{"compliance: {restrictions: no-logging}\n", "", everyRestriction},
	} {
		t.Run(tc.root+tc.unit, func(t *testing.T) {
			unit := tc.unit
			if unit == "" {
				unit = "license: MIT"
			}
			m, u := parseUnit(t, tc.root, unit)
			if got := m.LoadLimits(&u); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("%+v, want %+v", got, tc.want)
			}
			for _, source := range []bool{false, true} {
				carried := m.WithRootDefaults(u, source)
				if got := none.LoadLimits(&carried); !reflect.DeepEqual(got, tc.want) {
					t.Errorf("with the root defaults on the unit: %+v, want %+v", got, tc.want)
				}
			}
		})
	}
}

// Rule: a list of more restrictions than anybody judges one by one is a denial, so none of them is lost.
func TestTooManyRestrictionsAreADenial(t *testing.T) {
	list := func(n int) string {
		var names []string
		for i := range n {
			names = append(names, fmt.Sprintf("r%d", i))
		}
		return "compliance: {restrictions: [" + strings.Join(names, ", ") + ", r0]}"
	}
	for n, denied := range map[int]bool{maxLoadRestrictions: false, maxLoadRestrictions + 1: true} {
		m, u := parseUnit(t, "", list(n))
		if got := m.LoadLimits(&u); got.Denied != denied || len(got.Restrictions) != maxLoadRestrictions {
			t.Errorf("%d restrictions: %+v, want denied %t", n, got, denied)
		}
	}
}

// Rule: an approval lifts the need for one, a statement about a restriction lifts that restriction, nothing lifts a
// denial, and the strictest reason comes first.
func TestLoadRefusals(t *testing.T) {
	all := LoadLimits{Denied: true, NeedsApproval: true, Restrictions: []string{"no-logging", "audit-required"}}
	for name, tc := range map[string]struct {
		limits    LoadLimits
		approved  bool
		respected []string
		want      []diag.Code
	}{
		"nothing":                    {want: nil},
		"everything":                 {limits: all, want: []diag.Code{diag.UnitReadDenied, diag.UnitApprovalRequired, diag.UnitRestrictionNotCleared}},
		"everything cleared":         {limits: all, approved: true, respected: all.Restrictions, want: []diag.Code{diag.UnitReadDenied}},
		"one restriction respected":  {limits: LoadLimits{Restrictions: all.Restrictions}, respected: all.Restrictions[:1], want: []diag.Code{diag.UnitRestrictionNotCleared}},
		"both restrictions":          {limits: LoadLimits{Restrictions: all.Restrictions}, respected: all.Restrictions},
		"approval is no restriction": {limits: LoadLimits{Restrictions: all.Restrictions}, approved: true, want: []diag.Code{diag.UnitRestrictionNotCleared}},
		"a restriction no approval":  {limits: LoadLimits{NeedsApproval: true}, respected: Restrictions(), want: []diag.Code{diag.UnitApprovalRequired}},
	} {
		if got := tc.limits.Refusals(tc.approved, tc.respected); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

// Rule: each restriction is judged by its text: whether it stands before the loading, and whether the use of the unit
// may be logged.
func TestEachRestriction(t *testing.T) {
	want := map[string]struct{ held, mayLog bool }{
		"no-external-llm": {true, true},
		"no-logging":      {true, false},
		"no-cross-border": {true, true},
		"no-ai-training":  {false, true},
		"audit-required":  {true, true},
		"no-loging":       {true, false},
	}
	for _, name := range append(Restrictions(), "no-loging") {
		if name == RestrictionHumanApproval {
			continue // An approval, not a restriction: TestLoadLimits.
		}
		l := LoadLimits{Restrictions: []string{name}}
		tc, ok := want[name]
		if held := len(l.Uncleared(nil)) > 0; !ok || held != tc.held || l.MayLog() != tc.mayLog {
			t.Errorf("%s: held %t, may log %t, want %+v", name, held, l.MayLog(), tc)
		}
	}
	if !(LoadLimits{}).MayLog() {
		t.Error("a unit without a restriction may not be logged")
	}
}
