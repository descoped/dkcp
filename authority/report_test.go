package authority

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/governance"
)

// Rule: a unit is governed when it can be enacted or says something about
// authority, also when what it says cannot be read.
func TestGoverns(t *testing.T) {
	for line, want := range map[string]bool{
		"intent: x":                 false,
		"kind: knowledge":           false,
		"kind: skill":               true,
		"kind: playbook":            true,
		"kind: [skill]":             true,
		"authority_level: observe":  true,
		"authority_level: [x]":      true,
		"authority_level: null":     false,
		"authority: {read: denied}": true,
		"authority: denied":         true,
		"action_scope: {}":          true,
		"action_scope: git":         true,
		"load_eligible: false":      true,
		"load_eligible: yes":        true,
		"steps: []":                 true,
		"steps: one":                true,
	} {
		m := parse(t, unitWith("", line))
		if got := Governs(&m.Units.Value()[0]); got != want {
			t.Errorf("%s: %v, want %v", line, got, want)
		}
	}
}

// Rule: a grant_ceiling on a unit or an agent sets no ceiling, and the report
// says so, since its author believes that it does.
func TestCeilingIgnored(t *testing.T) {
	const block = "grant_ceiling: {sources: [{id: org, authority_level: observe}]}"
	r := Read(parse(t, unitWith(standard+"agents: [{id: bot, "+block+"}]\ntask_types: [{id: a, "+block+"}]\n", "authority_level: commit", block)))
	var got []string
	for _, f := range r.Findings() {
		got = append(got, fmt.Sprintf("%s %s %s %s", f.Severity, f.Code, f.Entity.Kind, f.Entity.ID))
	}
	want := []string{"warning authority_ceiling_ignored unit u", "warning authority_ceiling_ignored agent bot"}
	if !slices.Equal(got, want) {
		t.Errorf("findings %q, want %q", got, want)
	}
	if u := r.Unit(0); u.Effective.Level != "commit" || u.Denied() {
		t.Errorf("the block of the unit changed its level: %+v", u.Effective)
	}
	if ds := Read(parse(t, unitWith("", "grant_ceiling: null"))).Findings(); len(ds) != 0 {
		t.Errorf("a null is reported: %v", ds)
	}
}

// Rule: everything in a unit that takes authority away because of an error is
// reported on the unit, with the place in the subject.
func TestUnitDiagnostics(t *testing.T) {
	many := func(n int, format string) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, format+",", i)
		}
		return b.String()
	}
	for _, tc := range []struct {
		name, unit string
		want       string // step, code and subject of an error; "" for none
	}{
		{"nothing is wrong", "kind: skill\n    load_eligible: true\n    action_scope: {tools: [git], spend: {max_spend: 0, currency: EUR, allowed_vendors: [a]}}", ""},
		{"kind", "kind: [skill]", "-1 authority_field_unreadable kind"},
		{"load_eligible", "kind: skill\n    load_eligible: yes", "-1 authority_field_unreadable load_eligible"},
		{"an action", "authority: {read: often}", "-1 authority_permission_unknown read"},
		{"spend", "action_scope: {spend: 5}", "-1 authority_field_unreadable action_scope.spend"},
		{"currency", "action_scope: {spend: {currency: [EUR]}}", "-1 authority_field_unreadable action_scope.spend.currency"},
		{"vendors", "action_scope: {spend: {allowed_vendors: a}}", "-1 authority_field_unreadable action_scope.spend.allowed_vendors"},
		{"max_spend", "action_scope: {spend: {max_spend: -1}}", "-1 " + string(governance.CodeSpendAmountInvalid) + " max_spend"},
		{"vendors over the limit", "action_scope: {spend: {allowed_vendors: [" + many(governance.MaxVendors+1, "v%d") + "]}}", "-1 " + string(governance.CodeSpendLimit) + " allowed_vendors"},
		{"tools", "action_scope: {tools: git}", "-1 action_scope_unreadable tools"},
		{"denied paths", "action_scope: {deny: {paths: [[x]]}}", "-1 action_scope_unreadable deny.paths"},
		{"a path in another form", "action_scope: {deny: {paths: [/etc]}}", "-1 " + string(governance.CheckPathPattern("/etc")) + " deny.paths: /etc"},
		{"tools over the limit", "action_scope: {tools: [" + many(governance.MaxPatterns+1, "t%d") + "]}", "-1 " + string(governance.CodeScopeLimit) + " tools"},
		{"a long entry", "action_scope: {deny: {tools: [" + strings.Repeat("x", governance.MaxPatternLength+1) + "]}}", "-1 " + string(governance.CodeScopeLimit) + " deny.tools"},
		{"action of a step", "kind: playbook\n    steps: [{id: a, action: x}, {id: b, action: [x]}]", "1 authority_field_unreadable action"},
		{"success_condition of a step", "kind: playbook\n    steps: [{id: a, action: x, success_condition: [x]}]", "0 authority_field_unreadable success_condition"},
	} {
		u := Read(parse(t, unitWith("", tc.unit))).Unit(0)
		var got []string
		for _, d := range u.Diagnostics {
			if d.Severity == governance.SeverityError {
				got = append(got, fmt.Sprintf("%d %s %s", d.Step, d.Code, d.Subject))
			}
		}
		if tc.want == "" && len(got) > 0 || tc.want != "" && !slices.Contains(got, tc.want) {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
		if u.Denied() != (tc.want != "") {
			t.Errorf("%s: Denied is %v", tc.name, u.Denied())
		}
	}
}

// Rule: the report says whether the declarations allow enacting a skill or a
// playbook, and has nothing to say about that for another kind.
func TestRefusals(t *testing.T) {
	const skill = "  - {id: s, path: s.md, kind: skill, load_eligible: true, action_scope: {tools: [git]}}\n"
	for _, tc := range []struct {
		name, unit string
		governed   bool
		refused    bool
	}{
		{"knowledge", "kind: knowledge\n    load_eligible: true", false, false},
		{"a skill with a grant", "kind: skill\n    load_eligible: true\n    action_scope: {tools: [git]}", true, false},
		{"a skill without one", "kind: skill\n    action_scope: {tools: [git]}", true, true},
		{"a playbook", "kind: playbook\n    load_eligible: true\n    steps: [{id: a, uses: s, success_condition: x}]", true, false},
		{"a playbook without steps", "kind: playbook\n    load_eligible: true", true, true},
		{"a playbook that uses no unit there is", "kind: playbook\n    load_eligible: true\n    steps: [{id: a, uses: gone}]", true, true},
	} {
		u := Read(parse(t, unitWith("", tc.unit)+skill)).Unit(0)
		if u.Governed != tc.governed || (len(u.Refusals) > 0) != tc.refused {
			t.Errorf("%s: governed %v, refusals %v", tc.name, u.Governed, u.Refusals)
		}
	}
}

// Rule: the limit of a purchase is a number that is not negative, or there is
// none and nothing can be bought.
func TestSpendLimit(t *testing.T) {
	for scope, want := range map[string]string{
		"{}":                         "0 false",
		"{spend: {}}":                "0 false",
		"{spend: {max_spend: 2.5}}":  "2.5 true",
		"{spend: {max_spend: 0}}":    "0 true",
		"{spend: {max_spend: -1}}":   "0 false",
		"{spend: {max_spend: much}}": "0 false",
		"{spend: {max_spend: .inf}}": "0 false",
	} {
		limit, ok := Read(parse(t, unitWith("", "action_scope: "+scope))).Unit(0).SpendLimit()
		if got := fmt.Sprint(limit, ok); got != want {
			t.Errorf("%s: %s, want %s", scope, got, want)
		}
	}
}

// Rule: a confidence_threshold that cannot be read is an error on its task
// type.
func TestThresholdUnreadable(t *testing.T) {
	r := Read(parse(t, unitWith("task_types: [{id: a, confidence_threshold: high}, {id: b, confidence_threshold: 0.5}]\n", "kind: skill")))
	fs := r.Findings()
	if len(fs) != 1 || fs[0].Code != CodeFieldUnreadable || fs[0].Severity != governance.SeverityError || fs[0].Entity.ID != "a" {
		t.Errorf("findings %+v", fs)
	}
}

// Rule: the reported permission is the lower of the authority block and the
// cap of the unit's effective level (the capping table of SPEC §3.13).
func TestActionsAreCapped(t *testing.T) {
	const all = "authority: {read: initiative, summarize: initiative, modify: initiative, share_externally: initiative, execute: initiative}"
	for level, want := range map[string]string{
		"observe": "initiative requires_approval denied denied denied",
		"suggest": "initiative initiative requires_approval denied denied",
		"commit":  "initiative initiative initiative initiative initiative",
		"boss":    "denied denied denied denied denied",
	} {
		var got []string
		for _, a := range Read(parse(t, unitWith(standard, "authority_level: "+level, all))).Unit(0).Actions {
			got = append(got, string(a.Effective))
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s: %v, want %s", level, got, want)
		}
	}
}
