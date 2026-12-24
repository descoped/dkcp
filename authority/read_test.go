package authority

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/governance"
	"github.com/descoped/dkcp/manifest"
)

// parse reads a manifest from its governance fields. Damage gives warnings
// and errors, never a manifest that cannot be modelled.
func parse(t testing.TB, text string) *manifest.Manifest {
	t.Helper()
	m, ds := manifest.Parse([]byte(text), document.Limits{})
	if m == nil {
		t.Fatalf("no model: %v\n%s", ds, text)
	}
	return m
}

const head = "kcp_version: \"0.34\"\nproject: p\nversion: 1.0.0\n"
const standard = "authority_level_scale: [observe, explain, suggest, prepare, commit]\n"

// unitWith returns a manifest with one unit, u, that has the given lines.
func unitWith(root string, lines ...string) string {
	return head + root + "units:\n  - id: u\n    path: u.md\n    " + strings.Join(lines, "\n    ") + "\n"
}

func codesOf(r governance.Result) []governance.Code {
	var out []governance.Code
	for _, d := range r.Diagnostics {
		if d.Severity == governance.SeverityError {
			out = append(out, d.Code)
		}
	}
	return out
}

// Rule: a declaration of a level that is written and cannot be read gives no
// authority. Every row is the manifest whose unit u has the level commit,
// with one field in one of the two states of the table in the package
// documentation.
func TestDeclarations(t *testing.T) {
	const commit = "authority_level: commit"
	const org = "grant_ceiling: {sources: [{id: org, authority_level: commit}]}\n"
	for _, row := range []struct {
		name, root, unit string
		want             governance.Code // "" when the level stands
	}{
		{"everything is readable", standard + org, commit, ""},
		{"scale absent", "", commit, governance.CodeScaleUndeclared},
		{"scale is a scalar", "authority_level_scale: commit\n", commit, governance.CodeScaleEmpty},
		{"scale is a mapping", "authority_level_scale: {commit: 1}\n", commit, governance.CodeScaleEmpty},
		{"scale lost an entry", "authority_level_scale: [observe, [explain], suggest, prepare, commit]\n", commit, governance.CodeScaleInvalidLevel},
		{"scale lost a null", "authority_level_scale: [observe, null, suggest, prepare, commit]\n", commit, governance.CodeScaleInvalidLevel},
		{"level is a list", standard, "authority_level: [commit]", governance.CodeLevelUnknown},
		{"level is a mapping, and the scale has its name", "authority_level_scale: [observe, mapping]\n", "authority_level: {a: b}", governance.CodeLevelUnknown},

		{"grant_ceiling is null", standard + "grant_ceiling: null\n", commit, ""},
		{"grant_ceiling is a scalar", standard + "grant_ceiling: commit\n", commit, governance.CodeCeilingUnreadable},
		{"grant_ceiling is a list", standard + "grant_ceiling: [{id: org, authority_level: commit}]\n", commit, governance.CodeCeilingUnreadable},
		{"sources is a mapping", standard + "grant_ceiling: {sources: {id: org, authority_level: commit}}\n", commit, governance.CodeCeilingUnreadable},
		{"sources absent", standard + "grant_ceiling: {}\n", commit, governance.CodeNoBindingSource},
		{"a source is a scalar", standard + "grant_ceiling: {sources: [org, {id: a, authority_level: commit}]}\n", commit, governance.CodeCeilingUnreadable},
		{"a source is null", standard + "grant_ceiling: {sources: [null, {id: a, authority_level: commit}]}\n", commit, governance.CodeCeilingUnreadable},
		{"a source id is a list", standard + "grant_ceiling: {sources: [{id: [org], authority_level: commit}]}\n", commit, governance.CodeCeilingUnreadable},
		{"an unreadable source id is not the mandatory empty name", standard + "grant_ceiling: {sources: [{id: [org], authority_level: commit}], mandatory_sources: [\"\"]}\n", commit, governance.CodeCeilingUnreadable},
		{"a source level is a list", standard + "grant_ceiling: {sources: [{id: a, authority_level: commit}, {id: org, authority_level: [observe]}]}\n", commit, governance.CodeLevelUnknown},
		{"unit_ref is a list", standard + "grant_ceiling: {sources: [{id: a, authority_level: commit}, {id: org, unit_ref: [u]}]}\n", commit, governance.CodeReferenceUnknown},
		{"unit_ref names a unit an include may supply", standard + "composition: {includes: [{source: b.yaml, as: p}]}\ngrant_ceiling: {sources: [{id: a, authority_level: commit}, {id: org, unit_ref: \"p:u\"}]}\n", commit, governance.CodeReferenceUnknown},
		{"task_type_ref is a list", standard + "grant_ceiling: {sources: [{id: a, authority_level: commit}, {id: org, task_type_ref: [u]}]}\n", commit, governance.CodeReferenceUnknown},
		{"agent_ref is a list", standard + "grant_ceiling: {sources: [{id: a, authority_level: commit}, {id: org, agent_ref: [u]}]}\n", commit, governance.CodeReferenceUnknown},
		{"an unreadable reference beside a level is a second field", standard + "grant_ceiling: {sources: [{id: org, authority_level: commit, agent_ref: [u]}]}\n", commit, governance.CodeSourceAmbiguous},
		{"mandatory_sources is a scalar", standard + "grant_ceiling: {sources: [{id: org, authority_level: commit}], mandatory_sources: tenant}\n", commit, governance.CodeCeilingUnreadable},
		{"mandatory_sources lost an entry", standard + "grant_ceiling: {sources: [{id: org, authority_level: commit}], mandatory_sources: [org, [tenant]]}\n", commit, governance.CodeCeilingUnreadable},

		{"task_types is a scalar", standard + "task_types: x\n", commit, governance.CodeEntityUnreadable},
		{"task_types lost an entry", standard + "task_types: [x, {id: a, authority_level: observe}]\n", commit, governance.CodeEntityUnreadable},
		{"a task type id is a list", standard + "task_types: [{id: [a], authority_level: observe}]\n", commit, governance.CodeEntityUnreadable},
		{"a task type level is a list", standard + "task_types: [{id: a, authority_level: [observe]}]\n", commit, governance.CodeLevelUnknown},
		{"the block of a task type is a scalar", standard + "task_types: [{id: a, grant_ceiling: x}]\n", commit, governance.CodeCeilingUnreadable},
		{"agents is a mapping", standard + "agents: {id: a}\n", commit, governance.CodeEntityUnreadable},
		{"agents lost an entry", standard + "agents: [{id: a, authority_level: observe}, null]\n", commit, governance.CodeEntityUnreadable},
		{"an agent id is a mapping", standard + "agents: [{id: {a: b}, authority_level: observe}]\n", commit, governance.CodeEntityUnreadable},
		{"an agent level is a list", standard + "agents: [{id: a, authority_level: [observe]}]\n", commit, governance.CodeLevelUnknown},
		{"units lost an entry", standard, commit + "\n  - x", governance.CodeEntityUnreadable},
		{"a unit id is a list", standard, commit + "\n  - id: [v]", governance.CodeEntityUnreadable},
	} {
		t.Run(row.name, func(t *testing.T) {
			r := Read(parse(t, unitWith(row.root, row.unit)))
			res := r.Unit(0).Effective
			if row.want == "" {
				if res.Status != governance.StatusLevel || res.Level != "commit" {
					t.Errorf("%s %q, codes %v, want commit", res.Status, res.Level, codesOf(res))
				}
				return
			}
			if res.Status != governance.StatusNone || !slices.Contains(codesOf(res), row.want) {
				t.Errorf("%s %q, codes %v, want none with %s", res.Status, res.Level, codesOf(res), row.want)
			}
		})
	}

	// Units that are no list have nothing to ask about; what names one has no
	// authority either.
	c := Read(parse(t, head+standard+"units: x\n")).Checked()
	if res := governance.Evaluate(c, governance.Request{Levels: []governance.InlineLevel{{Label: "l", Level: governance.Level("commit")}}}); !slices.Contains(codesOf(res), governance.CodeEntityUnreadable) {
		t.Errorf("units is a scalar: %s, %v", res.Status, codesOf(res))
	}
}

// Rule: an authority block or an action that cannot be read is denied, and a
// unit's own block is never replaced by the root's.
func TestPermission(t *testing.T) {
	const root = "authority: {read: initiative, modify: initiative, deploy: initiative}\n"
	for _, row := range []struct {
		name, root, unit, action string
		want                     governance.OptString
	}{
		{"root", root, "kind: skill", "modify", governance.String("initiative")},
		{"no block at all", "", "kind: skill", "modify", governance.OptString{}},
		{"the unit's block replaces the root's", root, "authority: {read: denied}", "modify", governance.OptString{}},
		{"the unit's block is null", root, "authority: null", "modify", governance.String("initiative")},
		{"the unit's block is a scalar", root, "authority: denied", "modify", governance.String("")},
		{"the root block is a list", "authority: [denied]\n", "kind: skill", "read", governance.String("")},
		{"read is a list", root, "authority: {read: [denied]}", "read", governance.String("")},
		{"summarize is a mapping", root, "authority: {summarize: {a: b}}", "summarize", governance.String("")},
		{"modify is a list", root, "authority: {modify: [denied]}", "modify", governance.String("")},
		{"share_externally is a list", root, "authority: {share_externally: [denied]}", "share_externally", governance.String("")},
		{"execute is a list", root, "authority: {execute: [denied]}", "execute", governance.String("")},
		{"a custom action", root, "kind: skill", "deploy", governance.String("initiative")},
		{"a custom action that is a list", root, "authority: {deploy: [initiative]}", "deploy", governance.String("")},
		{"a custom action that is null", root, "authority: {deploy: null}", "deploy", governance.OptString{}},
		{"a value outside the vocabulary is passed on", root, "authority: {read: sometimes}", "read", governance.String("sometimes")},
	} {
		m := parse(t, unitWith(row.root, row.unit))
		u := &m.Units.Value()[0]
		if got := Permission(m, u, row.action); got != row.want {
			t.Errorf("%s: %+v, want %+v", row.name, got, row.want)
		}
		// The model has its own reading of the block. The two agree on
		// what applies when no level caps it.
		d := governance.EffectivePermission(governance.Scale{}, row.action, Permission(m, u, row.action), governance.StatusUnconstrained, "")
		if model := m.EffectiveAuthority(u).Value().Permission(row.action); string(d.Effective) != model {
			t.Errorf("%s: governance gives %s and the model %s", row.name, d.Effective, model)
		}
	}
}

// Rule: a kind that cannot be read is no kind, and is not knowledge; a
// load_eligible that is not a boolean is no grant; a skill whose action_scope
// cannot be read is not eligible.
func TestUnit(t *testing.T) {
	for _, row := range []struct {
		name, unit string
		want       governance.Unit
	}{
		{"nothing", "intent: i", governance.Unit{ID: "u", Kind: "knowledge"}},
		{"a granted skill", "kind: skill\n    load_eligible: true\n    action_scope: {}", governance.Unit{ID: "u", Kind: "skill", LoadEligible: governance.Bool(true), HasActionScope: true}},
		{"kind is a list", "kind: [skill]", governance.Unit{ID: "u"}},
		{"load_eligible is a word", "kind: skill\n    load_eligible: yes", governance.Unit{ID: "u", Kind: "skill"}},
		{"action_scope is a scalar", "kind: skill\n    load_eligible: true\n    action_scope: git", governance.Unit{ID: "u", Kind: "skill", LoadEligible: governance.Bool(true)}},
	} {
		if got := Unit(&parse(t, unitWith("", row.unit)).Units.Value()[0]); got != row.want {
			t.Errorf("%s: %+v, want %+v", row.name, got, row.want)
		}
	}
}

// Rule: every list of an action_scope that cannot be read in full says so, on
// both sides, and a scope that is no mapping says so of every list.
func TestScope(t *testing.T) {
	all := []governance.Dimension{governance.DimensionTools, governance.DimensionPaths, governance.DimensionCapabilities}
	if s := Scope(&parse(t, unitWith("", "action_scope: null")).Units.Value()[0]); s != nil {
		t.Errorf("a null action_scope is declared: %+v", s)
	}
	for _, row := range []struct {
		name, scope string
		allow, deny []governance.Dimension
	}{
		{"readable", "{tools: [a], paths: [b], capabilities: [c], deny: {tools: [d], paths: [e], capabilities: [f]}}", nil, nil},
		{"the scope is a scalar", "git", all, all},
		{"deny is a list", "{tools: [a], deny: [b]}", nil, all},
		{"deny is null", "{tools: [a], deny: null}", nil, nil},
		{"tools is a scalar", "{tools: a, deny: {tools: b}}", all[:1], all[:1]},
		{"paths lost an entry", "{paths: [a, [b]], deny: {paths: [null]}}", all[1:2], all[1:2]},
		{"capabilities is a mapping", "{capabilities: {a: b}, deny: {capabilities: {a: b}}}", all[2:], all[2:]},
	} {
		s := Scope(&parse(t, unitWith("", "action_scope: "+row.scope)).Units.Value()[0])
		if s == nil || !slices.Equal(s.Allow.Unreadable, row.allow) || !slices.Equal(s.Deny.Unreadable, row.deny) {
			t.Errorf("%s: %+v", row.name, s)
		}
	}
}

// Rule: a spend that cannot be read holds every purchase.
func TestSpend(t *testing.T) {
	buy := governance.Purchase{Vendor: "acme", Amount: 1, Currency: "EUR"}
	many := strings.Repeat("v, ", governance.MaxVendors-1)
	for _, row := range []struct {
		name, scope string
		held        bool
	}{
		{"readable", "{spend: {max_spend: 5, currency: EUR, allowed_vendors: [acme]}}", false},
		{"no spend", "{}", true},
		{"the scope is a scalar", "x", true},
		{"spend is a scalar", "{spend: 5}", true},
		{"max_spend is a word", "{spend: {max_spend: lots, currency: EUR, allowed_vendors: [acme]}}", true},
		{"currency is a list", "{spend: {max_spend: 5, currency: [EUR], allowed_vendors: [acme]}}", true},
		{"allowed_vendors is a scalar", "{spend: {max_spend: 5, currency: EUR, allowed_vendors: acme}}", true},
		{"allowed_vendors lost an entry", "{spend: {max_spend: 5, currency: EUR, allowed_vendors: [acme, [x]]}}", true},
		{"a lost entry does not repair a list over the limit", "{spend: {max_spend: 5, currency: EUR, allowed_vendors: [" + many + "acme, [x]]}}", true},
	} {
		d := governance.AdjudicatePurchase(Spend(&parse(t, unitWith("", "action_scope: "+row.scope)).Units.Value()[0]), buy)
		if d.Held() != row.held {
			t.Errorf("%s: held %v, codes %v", row.name, d.Held(), d.Codes)
		}
	}
}

// Rule: a confidence_threshold that cannot be read always escalates; one that
// is not written never does.
func TestConfidenceThreshold(t *testing.T) {
	for value, escalates := range map[string]bool{"0.5": false, "null": false, "high": true, "[0.5]": true, "7": true} {
		m := parse(t, head+"task_types: [{id: a, confidence_threshold: "+value+"}]\n")
		if got := governance.ConfidenceEscalates(ConfidenceThreshold(&m.TaskTypes.Value()[0]), 0.9); got != escalates {
			t.Errorf("%s: escalates %v, want %v", value, got, escalates)
		}
	}
}

// Rule: what cannot be read of a step makes it stricter, and what cannot be
// read of the list of steps makes the playbook unusable.
func TestSteps(t *testing.T) {
	base := governance.StepDecl{ID: "a", DependsOn: governance.OptList{Values: []string{}}, Escalation: []string{}}
	with := func(change func(*governance.StepDecl)) []governance.StepDecl {
		d := base
		change(&d)
		return []governance.StepDecl{d}
	}
	unreadable := governance.String("")
	for _, row := range []struct {
		name, steps string
		want        []governance.StepDecl
	}{
		{"absent", "null", nil},
		{"a scalar", "x", []governance.StepDecl{{}}},
		{"a lost entry", "[{id: a}, x]", []governance.StepDecl{base, {}}},
		{"nothing but an id", "[{id: a}]", []governance.StepDecl{base}},
		{"id", "[{id: [a]}]", with(func(d *governance.StepDecl) { d.ID = "" })},
		{"uses", "[{id: a, uses: [s]}]", with(func(d *governance.StepDecl) { d.Uses = unreadable })},
		{"action", "[{id: a, action: [s]}]", with(func(d *governance.StepDecl) {})},
		{"an action", "[{id: a, action: s}]", with(func(d *governance.StepDecl) { d.Action = true })},
		{"depends_on", "[{id: a, depends_on: b}]", with(func(d *governance.StepDecl) { d.DependsOn = governance.List("") })},
		{"depends_on, an empty list", "[{id: a, depends_on: []}]", with(func(d *governance.StepDecl) { d.DependsOn = governance.List([]string{}...) })},
		{"depends_on, an entry", "[{id: a, depends_on: [b, [c]]}]", with(func(d *governance.StepDecl) { d.DependsOn = governance.List("b", "") })},
		{"authority_level", "[{id: a, authority_level: [commit]}]", with(func(d *governance.StepDecl) { d.Level = governance.Level("") })},
		{"escalation", "[{id: a, escalation: {a: b}}]", with(func(d *governance.StepDecl) { d.Escalation = []string{""} })},
		{"escalation, an entry", "[{id: a, escalation: [requires_approval, [b]]}]", with(func(d *governance.StepDecl) { d.Escalation = []string{"requires_approval", ""} })},
		{"success_condition", "[{id: a, success_condition: [done]}]", with(func(d *governance.StepDecl) { d.SuccessCondition = true })},
		{"on_failure", "[{id: a, on_failure: [continue]}]", with(func(d *governance.StepDecl) { d.OnFailure = unreadable })},
		{"timeout", "[{id: a, timeout: [PT5M]}]", with(func(d *governance.StepDecl) { d.Timeout = unreadable })},
	} {
		got := Steps(&parse(t, unitWith("", "steps: "+row.steps)).Units.Value()[0])
		if fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", row.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", row.name, got, row.want)
		}
	}
	// "Unknown" has to mean something to package governance.
	if _, known := governance.ParseTrigger(""); known || governance.ValidTimeout("") {
		t.Error("the empty text is a trigger or a duration")
	}
	if _, known := governance.ParseOnFailure(unreadable); known {
		t.Error("the empty text is an on_failure")
	}
}

// Rule: an unreadable uses names no unit, also when the manifest has a unit
// without an id; a used unit with an unreadable action_scope is no eligible
// skill; the deny of a playbook that cannot be read is not gone.
func TestPlaybook(t *testing.T) {
	const skill = "\n  - id: s\n    kind: skill\n    load_eligible: true\n    action_scope: "
	const playbook = "kind: playbook\n    load_eligible: true\n    steps: [{id: a, uses: "
	read := func(unit string) (*Reading, governance.Plan) {
		r := Read(parse(t, unitWith("", unit)))
		return r, governance.CheckPlaybook(r.Playbook(&r.m.Units.Value()[0]), r.Checked())
	}
	if _, pl := read(playbook + "s, success_condition: ok}]" + skill + "{tools: [git]}"); !pl.Enactable() {
		t.Fatalf("the readable playbook is not enactable: %+v", pl.StaticReasons())
	}
	if _, pl := read(playbook + "[s]}]\n  - kind: skill\n    load_eligible: true\n    action_scope: {tools: [git]}"); pl.Enactable() || pl.ScopeVerifiable() {
		t.Error("an unreadable uses resolves to the unit without an id")
	}
	if _, pl := read(playbook + "s}]" + skill + "git"); pl.Enactable() {
		t.Error("a skill with an unreadable action_scope is enactable")
	}
	_, pl := read(playbook + "s}]\n    action_scope: git" + skill + "{tools: [git]}")
	e := pl.Enactment(governance.StepQuery{Step: "a", Attempts: []governance.Attempt{{Dimension: governance.DimensionTools, Token: "git"}}})
	if len(e.Scope) != 1 || e.Scope[0].Code != governance.CodeScopeUnreadable {
		t.Errorf("an unreadable action_scope of the playbook leaves the attempt %+v", e.Scope)
	}
}

// Rule: the adapter fills every input of package governance that comes from
// a manifest. A field added there without a reading here fails this test:
// each field is either filled by the full manifest below or named with the
// reason why no manifest fills it.
func TestEveryInputIsFilled(t *testing.T) {
	m := parse(t, unitWith(standard+`grant_ceiling: {sources: [{id: a, authority_level: observe}, {id: b, unit_ref: u}, {id: c, task_type_ref: t}, {id: d, agent_ref: g}, x], mandatory_sources: [a]}
task_types: [{id: t, authority_level: observe, confidence_threshold: 0.5, grant_ceiling: {sources: [{id: a, authority_level: observe}]}}, x]
agents: [{id: g, authority_level: observe}]
`, "kind: playbook", "load_eligible: true", "authority_level: observe",
		"action_scope: {tools: [a, []], paths: [a], capabilities: [a], spend: {max_spend: 1, currency: EUR, allowed_vendors: [v]}, deny: {tools: [a], paths: [a], capabilities: [a, []]}}",
		"steps: [{id: a, uses: s, action: x, depends_on: [], authority_level: observe, escalation: x, success_condition: x, on_failure: abort, timeout: PT1M}]",
		"\n  - {id: s, kind: skill, action_scope: {}}"))
	r := Read(m)
	u := &m.Units.Value()[0]
	filled := map[string]bool{}
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Pointer:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Slice:
			for i := range v.Len() {
				walk(v.Index(i))
			}
		case reflect.Map:
			for _, k := range v.MapKeys() {
				walk(v.MapIndex(k))
			}
		case reflect.Struct:
			for i := range v.NumField() {
				f := v.Type().Field(i)
				if !f.IsExported() {
					continue
				}
				name := v.Type().Name() + "." + f.Name
				filled[name] = filled[name] || !v.Field(i).IsZero()
				walk(v.Field(i))
			}
		}
	}
	for _, input := range []any{r.Declarations(), r.Playbook(u), Spend(u), ConfidenceThreshold(&m.TaskTypes.Value()[0]), Permission(m, u, "read")} {
		walk(reflect.ValueOf(input))
	}
	notFromAManifest := map[string]string{
		"StepTarget.Composed": "this package reads one manifest and resolves no composition",
	}
	for name, ok := range filled {
		_, excused := notFromAManifest[name]
		// An OptBool, OptString or OptLevel is seen in every state above.
		if ok == excused {
			t.Errorf("%s: filled %v, excused %v", name, ok, excused)
		}
	}
	if len(filled) < 40 {
		t.Errorf("only %d input fields were seen", len(filled))
	}
	if !math.IsNaN(ConfidenceThreshold(&manifest.TaskType{ConfidenceThreshold: parse(t, head+"task_types: [{id: a, confidence_threshold: x}]\n").TaskTypes.Value()[0].ConfidenceThreshold}).Value) {
		t.Error("an unreadable threshold is a number")
	}
}
