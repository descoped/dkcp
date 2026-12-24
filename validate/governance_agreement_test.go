package validate_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/governance"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/validate"
)

// The governance rules exist twice. Package validate reports on a manifest
// with source positions, and package governance decides from declarations and
// does not know the manifest. This file runs both on the same generated
// manifests and compares what they report, so that they cannot drift apart
// unseen. Where they differ on purpose, agreedDifferences says so and why;
// any other difference fails, and so does an entry that no input shows any
// more.

// fact is one thing both packages can say about a manifest: a rule and the
// place it is about. The value it is stored with is the severity.
type fact struct{ rule, place string }

func (f fact) String() string { return f.rule + " at " + f.place }

// The place of a playbook step or a unit is written by index, the place of
// an entity by kind and id, the place of a source by its block and its id.
func unitPlace(i int) string             { return fmt.Sprintf("units[%d]", i) }
func stepPlace(i, j int) string          { return fmt.Sprintf("units[%d].steps[%d]", i, j) }
func entityPlace(kind, id string) string { return kind + ":" + id }

const rootBlock = "root"

// generated is one manifest with what the two packages say about it.
type generated struct {
	text     string
	m        *manifest.Manifest
	d        governance.Declarations
	validate map[fact]string
	govern   map[fact]string
}

// ---- What validate says ----

var pathParts = regexp.MustCompile(`^(units|task_types|agents)\[(\d+)\](?:\.(.*))?$`)

// validateRules maps a code of package validate to the rule it stands for.
// The codes of the other rules of the package are not about governance, or
// have no counterpart in package governance; onlyInValidate lists the latter.
var validateRules = map[diag.Code]string{
	diag.DuplicateUnitID: "repeated id", diag.DuplicateTaskTypeID: "repeated id", diag.DuplicateAgentID: "repeated id",
	diag.UnknownAuthorityLevel:              "unknown level",
	diag.AuthorityCeilingUndeclared:         "no ceiling",
	diag.GrantSourceNotExactlyOne:           "source fields",
	diag.GrantSourceUnknownRef:              "unknown reference",
	diag.GrantCeilingMandatorySourceMissing: "mandatory source",
	diag.GrantCeilingCycle:                  "reference cycle",
	diag.LoadEligibleWrongKind:              "grant on another kind",
	diag.EligibleSkillWithoutActionScope:    "granted skill without scope",
	diag.PlaybookWithoutSteps:               "no steps",
	diag.DuplicateStepID:                    "repeated step id",
	diag.StepDependsOnUnknown:               "unknown dependency",
	diag.StepDependsOnCycle:                 "step cycle",
	diag.StepWithoutUsesOrAction:            "neither uses nor action",
	diag.EligiblePlaybookInlineStep:         "inline step of a granted playbook",
	diag.StepUsesUnknownUnit:                "unknown unit",
	diag.StepUsesPlaybook:                   "uses a playbook",
	diag.StepUsesNeverEligible:              "uses a kind that is never eligible",
	diag.StepUsesNotSkill:                   "uses another kind",
	diag.EligiblePlaybookIneligibleStep:     "uses an ineligible unit",
	diag.PlaybookIneligibleStep:             "uses an ineligible unit",
	diag.StepSelfNullified:                  "nothing left of the scope",
	diag.PlaybookInlineSteps:                "inline steps",
	diag.PlaybookScopeUnverified:            "scope unverified",
}

func validateFacts(t *testing.T, m *manifest.Manifest) map[fact]string {
	out := map[fact]string{}
	for _, dg := range validate.Validate(m, validate.Options{MaxDiagnostics: 100_000}) {
		rule, ok := validateRules[dg.Code]
		part := pathParts.FindStringSubmatch(dg.Path)
		if dg.Code == diag.UnknownStepValue {
			rule, ok = "unknown trigger", true
			if strings.HasSuffix(dg.Path, "on_failure") {
				rule = "unknown on_failure"
			}
		}
		if !ok {
			// A required field is reported with one code everywhere. Only
			// the id of a step has a counterpart.
			if part == nil || !regexp.MustCompile(`^steps\[\d+\]\.id$`).MatchString(part[3]) || dg.Code != diag.RequiredFieldMissing {
				continue
			}
			rule = "step without an id"
		}
		place := rootBlock
		if part != nil {
			i, _ := strconv.Atoi(part[2])
			switch part[1] {
			case "task_types":
				place = entityPlace("task_type", m.TaskTypes.Value()[i].ID.Value())
			case "agents":
				place = entityPlace("agent", m.Agents.Value()[i].ID.Value())
			default:
				place = unitPlace(i)
				if s := regexp.MustCompile(`^steps\[(\d+)\]`).FindStringSubmatch(part[3]); s != nil {
					j, _ := strconv.Atoi(s[1])
					place = stepPlace(i, j)
				} else if rule == "unknown level" || rule == "repeated id" {
					place = entityPlace("unit", m.Units.Value()[i].ID.Value())
				}
			}
			if s := regexp.MustCompile(`^grant_ceiling\.sources\[(\d+)\]`).FindStringSubmatch(part[3]); s != nil {
				j, _ := strconv.Atoi(s[1])
				place += "/" + m.TaskTypes.Value()[i].GrantCeiling.Value().Sources.Value()[j].ID.Value()
			}
		} else if s := regexp.MustCompile(`^grant_ceiling\.sources\[(\d+)\]`).FindStringSubmatch(dg.Path); s != nil {
			j, _ := strconv.Atoi(s[1])
			place = rootBlock + "/" + m.GrantCeiling.Value().Sources.Value()[j].ID.Value()
		}
		switch rule {
		case "reference cycle":
			place = "manifest" // one report for the whole manifest
		case "step cycle":
			place = strings.Split(place, ".")[0] // one report for each playbook
		}
		out[fact{rule, place}] = dg.Severity.String()
	}
	return out
}

// ---- What governance says ----

// sourcesAt returns the sources that a place names: those with the id in the
// block. It is empty for a place that is not a source.
func sourcesAt(d governance.Declarations, place string) []governance.Source {
	block, id, ok := strings.Cut(place, "/")
	if !ok {
		return nil
	}
	var out []governance.Source
	collect := func(c *governance.Ceiling) {
		if c != nil {
			for _, s := range c.Sources {
				if s.ID == id {
					out = append(out, s)
				}
			}
		}
	}
	if block == rootBlock {
		collect(d.Ceiling)
	}
	for _, task := range d.TaskTypes {
		if block == entityPlace("task_type", task.ID) {
			collect(task.Ceiling)
		}
	}
	return out
}

// fields counts what a source declares of the four fields of which it may
// have one.
func fields(s governance.Source) int {
	n := 0
	for _, set := range []bool{s.Level.Set, s.UnitRef.Set, s.TaskTypeRef.Set, s.AgentRef.Set} {
		if set {
			n++
		}
	}
	return n
}

func optString(o manifest.Opt[string]) governance.OptString {
	v, ok := o.Get()
	return governance.OptString{Value: v, Set: ok}
}

func optLevel(o manifest.Opt[string]) governance.OptLevel {
	v, ok := o.Get()
	return governance.OptLevel{Name: v, Set: ok}
}

func ceilingOf(o manifest.Opt[manifest.GrantCeiling]) *governance.Ceiling {
	c, ok := o.Get()
	if !ok {
		return nil
	}
	out := &governance.Ceiling{Mandatory: c.MandatorySources.Value()}
	for _, s := range c.Sources.Value() {
		out.Sources = append(out.Sources, governance.Source{
			ID: s.ID.Value(), Level: optLevel(s.AuthorityLevel),
			UnitRef: optString(s.UnitRef), TaskTypeRef: optString(s.TaskTypeRef), AgentRef: optString(s.AgentRef),
		})
	}
	return out
}

func declarationsOf(m *manifest.Manifest) governance.Declarations {
	scale, _ := m.AuthorityLevelScale.Get()
	if m.AuthorityLevelScale.IsSet() && scale == nil {
		scale = []string{}
	}
	d := governance.Declarations{Scale: governance.NewScale(scale), Ceiling: ceilingOf(m.GrantCeiling)}
	for _, u := range m.Units.Value() {
		d.Units = append(d.Units, governance.Entity{ID: u.ID.Value(), Level: optLevel(u.AuthorityLevel)})
	}
	for _, x := range m.TaskTypes.Value() {
		d.TaskTypes = append(d.TaskTypes, governance.Entity{ID: x.ID.Value(), Level: optLevel(x.AuthorityLevel), Ceiling: ceilingOf(x.GrantCeiling)})
	}
	for _, a := range m.Agents.Value() {
		d.Agents = append(d.Agents, governance.Entity{ID: a.ID.Value(), Level: optLevel(a.AuthorityLevel)})
	}
	return d
}

func scopeOf(o manifest.Opt[manifest.ActionScope]) *governance.Scope {
	s, ok := o.Get()
	if !ok {
		return nil
	}
	deny := s.Deny.Value()
	return &governance.Scope{
		Allow: governance.Tokens{Tools: s.Tools.Value(), Paths: s.Paths.Value(), Capabilities: s.Capabilities.Value()},
		Deny:  governance.Tokens{Tools: deny.Tools.Value(), Paths: deny.Paths.Value(), Capabilities: deny.Capabilities.Value()},
	}
}

func unitOf(u *manifest.Unit) governance.Unit {
	eligible, declared := u.LoadEligible.Get()
	return governance.Unit{
		ID: u.ID.Value(), Kind: u.KindOrDefault(),
		LoadEligible: governance.OptBool{Value: eligible, Set: declared}, HasActionScope: u.ActionScope.IsSet(),
	}
}

func playbookOf(m *manifest.Manifest, u *manifest.Unit) governance.Playbook {
	p := governance.Playbook{Unit: unitOf(u), Scope: scopeOf(u.ActionScope), Targets: map[string]governance.StepTarget{}}
	for i := range m.Units.Value() {
		target := &m.Units.Value()[i]
		if _, repeated := p.Targets[target.ID.Value()]; !repeated {
			p.Targets[target.ID.Value()] = governance.StepTarget{Unit: unitOf(target), Scope: scopeOf(target.ActionScope)}
		}
	}
	for _, s := range u.Steps.Value() {
		deps, declared := s.DependsOn.Get()
		p.Steps = append(p.Steps, governance.StepDecl{
			ID: s.ID.Value(), Uses: optString(s.Uses), Action: s.Action.IsSet(),
			DependsOn: governance.OptList{Values: deps, Set: declared}, Level: optLevel(s.AuthorityLevel),
			Escalation: s.Escalation.Value(), SuccessCondition: s.SuccessCondition.IsSet(),
			OnFailure: optString(s.OnFailure), Timeout: optString(s.Timeout),
		})
	}
	return p
}

// governanceRules maps a code of package governance to the rule it stands
// for.
var governanceRules = map[governance.Code]string{
	governance.CodeReferenceAmbiguous:              "repeated id",
	governance.CodeLevelUnknown:                    "unknown level",
	governance.CodeScaleUndeclared:                 "unknown level",
	governance.CodeScaleEmpty:                      "unknown level",
	governance.CodeScaleDuplicateLevel:             "unknown level",
	governance.CodeScaleInvalidLevel:               "unknown level",
	governance.CodeCeilingUndeclared:               "no ceiling",
	governance.CodeSourceEmpty:                     "source fields",
	governance.CodeSourceAmbiguous:                 "source fields",
	governance.CodeReferenceUnknown:                "unknown reference",
	governance.CodeMandatoryMissing:                "mandatory source",
	governance.CodeReferenceCycle:                  "reference cycle",
	governance.CodeEligibleWrongKind:               "grant on another kind",
	governance.CodeEligibleSkillNoScope:            "granted skill without scope",
	governance.CodeStepsEmpty:                      "no steps",
	governance.CodeStepIDEmpty:                     "step without an id",
	governance.CodeStepIDDuplicate:                 "repeated step id",
	governance.CodeStepDependsOnUnknown:            "unknown dependency",
	governance.CodeStepsCycle:                      "step cycle",
	governance.CodeStepNoUsesNoAction:              "neither uses nor action",
	governance.CodeEligibleInlineStep:              "inline step of a granted playbook",
	governance.CodeStepTargetUnresolved:            "unknown unit",
	governance.CodeStepTargetPlaybook:              "uses a playbook",
	governance.CodeStepTargetNeverEligible:         "uses a kind that is never eligible",
	governance.CodeStepTargetNotSkill:              "uses another kind",
	governance.CodeStepTargetIneligible:            "uses an ineligible unit",
	governance.CodeStepTargetIneligibleUnreachable: "uses an ineligible unit",
	governance.CodeStepSelfNullified:               "nothing left of the scope",
	governance.CodeStepOnFailureUnknown:            "unknown on_failure",
	governance.CodeStepEscalationUnknown:           "unknown trigger",
	governance.CodePlaybookScopeUnverified:         "scope unverified",

	// Rules that package validate does not have.
	governance.CodeScaleNonStandard:          "a scale that is not the standard one",
	governance.CodeReferenceDepth:            "a chain of references that is too long",
	governance.CodeSourceDuplicate:           "a repeated source id",
	governance.CodeMandatoryNonBinding:       "a mandatory source without a ceiling",
	governance.CodeNoBindingSource:           "a grant_ceiling that binds nothing",
	governance.CodeStepUsesAndAction:         "a step with uses and action",
	governance.CodeStepIDNonStandard:         "a step id in another form",
	governance.CodeStepDependsOnDuplicate:    "a repeated dependency",
	governance.CodeStepDependsOnLater:        "a dependency on a later step",
	governance.CodeStepDefaultSkipsBranch:    "a branch that the default dependency leaves out",
	governance.CodeStepTimeoutInvalid:        "a timeout that is no duration",
	governance.CodeStepNoSuccessCondition:    "a step without a success_condition",
	governance.CodeStepContinueHasDependents: "on_failure: continue on a step with dependents",
	governance.CodePlaybookScopeExceedsUnion: "a playbook scope wider than its steps",
	governance.CodeStepLevelOmitted:          "a step without a level that uses a scope",
}

// governanceFacts asks package governance about the same manifest: Check for
// the authority declarations, CheckUnitEligibility for each unit and
// CheckPlaybook for each playbook.
func governanceFacts(t *testing.T, m *manifest.Manifest, d governance.Declarations) map[fact]string {
	out := map[fact]string{}
	add := func(code governance.Code, place string, sev governance.Severity) {
		rule, ok := governanceRules[code]
		if !ok {
			t.Fatalf("package governance reports %s, which this test does not map to a rule", code)
		}
		if rule == "reference cycle" {
			place = "manifest"
		}
		f := fact{rule, place}
		if out[f] != string(governance.SeverityError) {
			out[f] = string(sev)
		}
	}
	findings := governance.Check(d).Findings()
	onScale := len(d.Scale.Check())
	for i, f := range findings {
		if i < onScale {
			if f.Code != governance.CodeScaleNonStandard {
				out[fact{"a scale that orders nothing", "manifest"}] = string(f.Severity)
			} else {
				add(f.Code, "manifest", f.Severity)
			}
			continue
		}
		place := rootBlock
		if f.Entity.Kind != "" {
			place = entityPlace(string(f.Entity.Kind), f.Entity.ID)
		}
		if f.Entity.Kind == "" || f.InBlock {
			// A finding is about a source when the block has one with the
			// id, and about the block when it has not: it lacks a mandatory
			// source, or binds nothing.
			if at := place + "/" + f.Subject; len(sourcesAt(d, at)) > 0 {
				place = at
			}
		}
		add(f.Code, place, f.Severity)
	}

	// The levels of the steps are asked about on declarations without other
	// levels, so that a finding on a step is about that step. A scale that
	// orders nothing refuses every step and is one fact above.
	plain := governance.Declarations{Scale: d.Scale}
	named := map[string]bool{}
	for _, u := range d.Units {
		if !named[u.ID] {
			named[u.ID] = true
			plain.Units = append(plain.Units, governance.Entity{ID: u.ID})
		}
	}
	checked := governance.Check(plain)
	for i := range m.Units.Value() {
		u := &m.Units.Value()[i]
		for _, dg := range governance.CheckUnitEligibility(unitOf(u)) {
			add(dg.Code, unitPlace(i), dg.Severity)
		}
		if u.KindOrDefault() != manifest.KindPlaybook {
			continue
		}
		pl := governance.CheckPlaybook(playbookOf(m, u), checked)
		for _, sd := range pl.Diagnostics() {
			if len(checked.Rejected()) > 0 && sd.Code == d.Scale.Problem() {
				continue
			}
			place := unitPlace(i)
			if sd.Index >= 0 && sd.Code != governance.CodeStepsCycle {
				place = stepPlace(i, sd.Index)
			}
			add(sd.Code, place, sd.Severity)
		}
		if pl.InlineSteps() > 0 {
			out[fact{"inline steps", unitPlace(i)}] = diag.SeverityInfo.String()
		}
	}
	return out
}

// ---- The manifests ----

type obj = map[string]any

// generateManifest writes one manifest. Every field has its right type:
// what a wrong type means is decided in package manifest, before either
// package reads the value.
func generateManifest(r *rand.Rand) obj {
	pick := func(s ...string) string { return s[r.IntN(len(s))] }
	one := func(n int) bool { return r.IntN(n) == 0 }
	scale := [][]string{
		{"observe", "explain", "suggest", "prepare", "commit"}, {"observe", "explain", "suggest", "prepare", "commit"},
		{"low", "suggest", "high"}, {"observe", "commit", "observe"}, {}, {"observe", ""}, nil,
	}[r.IntN(7)]
	level := func(o obj, n int) {
		if !one(n) {
			o["authority_level"] = pick("observe", "explain", "suggest", "prepare", "commit", "high", "bogus", "")
		}
	}
	taskIDs := []string{"a", "b", "c", "d"}
	block := func() obj {
		sources := []any{}
		for range r.IntN(4) {
			s := obj{"id": pick("s1", "s2", "policy", "policy", "org")}
			switch r.IntN(12) {
			case 0, 1, 2, 3:
				level(s, 1000)
			case 4, 5, 6:
				s["task_type_ref"] = pick("a", "b", "c", "d", "nope", "")
			case 7, 8:
				s["agent_ref"] = pick("bot", "human", "nope", "")
			case 9:
				s["unit_ref"] = pick("u0", "u1", "u2", "nope", "")
			case 10:
				s["task_type_ref"], s["agent_ref"] = pick("a", "b", "nope"), pick("bot", "nope")
			}
			sources = append(sources, s)
		}
		b := obj{"sources": sources}
		if one(6) {
			b["mandatory_sources"] = []string{pick("policy", "org", "policy")}
		}
		return b
	}
	tokens := func() []string {
		var out []string
		for range 1 + r.IntN(2) {
			out = append(out, pick("git", "schema/**", "schema/a/**", "schema/a/key", "docs/x"))
		}
		return out
	}
	scope := func() obj {
		s := obj{}
		for _, dim := range []string{"tools", "paths", "capabilities"} {
			if one(2) {
				s[dim] = tokens()
			}
		}
		if one(2) {
			s["deny"] = obj{pick("tools", "paths", "capabilities"): tokens()}
		}
		return s
	}
	steps := func() []any {
		out := []any{}
		ids := []string{"one", "two", "three", "four", "five"}
		for j := range r.IntN(5) {
			s := obj{"id": ids[j]}
			switch r.IntN(24) {
			case 0:
				s["id"] = ids[0]
			case 1:
				s["id"] = ""
			case 2:
				delete(s, "id")
			case 3:
				s["id"] = fmt.Sprint("Step ", j)
			}
			if !one(4) {
				s["uses"] = pick("u0", "u1", "u2", "u3", "u4", "u5", "nope")
			}
			if one(4) {
				s["action"] = "do it"
			}
			if one(2) {
				deps := []string{}
				for range r.IntN(3) {
					deps = append(deps, pick("one", "one", "two", "two", "three", "four", "five", "nope"))
				}
				s["depends_on"] = deps
			}
			level(s, 2)
			if one(4) {
				s["escalation"] = pick("requires_approval", "confidence_below_threshold", "human", "")
			}
			if one(4) {
				s["on_failure"] = pick("abort", "continue", "escalate", "retry", "")
			}
			if one(2) {
				s["success_condition"] = "it is done"
			}
			if one(8) {
				s["timeout"] = pick("PT5M", "5m")
			}
			out = append(out, s)
		}
		return out
	}

	m := obj{"project": "p", "version": "1.0.0", "kcp_version": "0.34"}
	if scale != nil {
		m["authority_level_scale"] = scale
	}
	units := []any{}
	for i := range 6 {
		u := obj{
			"id": fmt.Sprint("u", i), "path": fmt.Sprintf("u%d.md", i), "intent": "i", "scope": "global", "audience": []string{"agent"},
			"kind": pick("skill", "skill", "skill", "playbook", "playbook", "playbook", "knowledge", "policy", "executable", "service", "robot"),
		}
		if one(24) {
			u["id"] = "u1"
		}
		if one(12) {
			delete(u, "kind")
		}
		level(u, 3)
		if !one(3) {
			u["load_eligible"] = !one(3)
		}
		if !one(3) {
			u["action_scope"] = scope()
		}
		if u["kind"] == "playbook" && !one(12) {
			u["steps"] = steps()
		}
		units = append(units, u)
	}
	m["units"] = units
	entities := func(ids []string, blocks bool) []any {
		out := []any{}
		for _, id := range ids {
			if one(6) {
				continue
			}
			// A repeated entry has no block, so that the id of a task type
			// names one block.
			repeated := len(out) > 0 && one(24)
			if repeated {
				id = out[0].(obj)["id"].(string)
			}
			e := obj{"id": id}
			level(e, 2)
			if blocks && !repeated && one(2) {
				e["grant_ceiling"] = block()
			}
			out = append(out, e)
		}
		return out
	}
	if one(40) { // a chain over the depth limit
		chain := []any{}
		for i := range governance.MaxRefDepth + 3 {
			chain = append(chain, obj{"id": fmt.Sprint("t", i), "grant_ceiling": obj{"sources": []any{obj{"id": "next", "task_type_ref": fmt.Sprint("t", i+1)}}}})
		}
		m["task_types"] = append(chain, obj{"id": fmt.Sprint("t", governance.MaxRefDepth+3), "authority_level": "suggest"})
	} else {
		m["task_types"] = entities(taskIDs, true)
	}
	m["agents"] = entities([]string{"bot", "human"}, false)
	if !one(3) {
		m["grant_ceiling"] = block()
	}
	return m
}

func generate(t *testing.T, r *rand.Rand) generated {
	t.Helper()
	text, err := json.MarshalIndent(generateManifest(r), "", " ")
	if err != nil {
		t.Fatal(err)
	}
	m, diags := manifest.Parse(text, document.Limits{})
	if m == nil || slices.ContainsFunc(diags, func(d diag.Diagnostic) bool { return d.Severity == diag.SeverityError }) {
		t.Fatalf("the generated manifest does not parse: %v\n%s", diags, text)
	}
	g := generated{text: string(text), m: m, d: declarationsOf(m)}
	g.validate, g.govern = validateFacts(t, m), governanceFacts(t, m, g.d)
	return g
}

// TestGovernanceRulesAgree is the comparison. Set -v to see how often each
// agreed difference and each rule was met.
func TestGovernanceRulesAgree(t *testing.T) {
	r := rand.New(rand.NewPCG(31, 32))
	seen, rules := map[string]int{}, map[string]int{}
	unexplained := map[string]int{}
	const rounds = 6_000
	for range rounds {
		g := generate(t, r)
		facts := maps.Clone(g.validate)
		maps.Copy(facts, g.govern)
		for f := range facts {
			v, inValidate := g.validate[f]
			w, inGovernance := g.govern[f]
			if inValidate && inGovernance && v == w {
				rules[f.rule]++
				continue
			}
			explained := false
			for _, diff := range agreedDifferences {
				if diff.applies(&g, f, v, w) {
					seen[diff.name]++
					explained = true
				}
			}
			if !explained {
				key := fmt.Sprintf("%s: validate %q, governance %q", f.rule, v, w)
				if unexplained[key]++; unexplained[key] == 1 {
					t.Errorf("%s: validate says %q, governance says %q; no agreed difference covers it\n%s", f, v, w, g.text)
				}
			}
		}
	}
	for _, diff := range agreedDifferences {
		if seen[diff.name] == 0 {
			t.Errorf("no input shows the difference %q any more; remove it", diff.name)
		}
	}
	for _, rule := range validateRules {
		if rules[rule] == 0 && !alwaysAnotherSeverity[rule] {
			t.Errorf("the two never agree on the rule %q", rule)
		}
	}
	t.Logf("agreed, by rule: %v", rules)
	t.Logf("agreed differences met: %v", seen)
	if len(unexplained) > 0 {
		t.Logf("unexplained: %v", unexplained)
	}
}

// alwaysAnotherSeverity are rules on which the packages agree on the fact and
// never on its severity.
var alwaysAnotherSeverity = map[string]bool{"unknown level": true, "scope unverified": true}

// difference is a place where the two packages say different things and both
// are meant to.
type difference struct {
	name string
	// applies reports whether the difference explains fact f, which package
	// validate reports with severity v and package governance with w, empty
	// when it does not report it.
	applies func(g *generated, f fact, v, w string) bool
}

func onlyGovernance(rules ...string) func(*generated, fact, string, string) bool {
	return func(_ *generated, f fact, v, _ string) bool { return v == "" && slices.Contains(rules, f.rule) }
}

func anotherSeverity(v0, w0 string, rules ...string) func(*generated, fact, string, string) bool {
	return func(_ *generated, f fact, v, w string) bool {
		return v == v0 && w == w0 && slices.Contains(rules, f.rule)
	}
}

// hasEntity reports whether a source names, with its one field, an entity
// that is declared.
func (g *generated) hasEntity(s governance.Source) bool {
	named := func(list []governance.Entity, ref governance.OptString) bool {
		return ref.Set && slices.ContainsFunc(list, func(e governance.Entity) bool { return e.ID == ref.Value })
	}
	return fields(s) == 1 && (named(g.d.Units, s.UnitRef) || named(g.d.TaskTypes, s.TaskTypeRef) || named(g.d.Agents, s.AgentRef))
}

var agreedDifferences = []difference{
	{
		// SPEC.md:3693 makes an unknown level a warning; package governance
		// reads it as below every level, so nothing is granted (GA-2).
		name:    "an unknown level is a warning to the validator and an error to the evaluator",
		applies: anotherSeverity("warning", "error", "unknown level"),
	},
	{
		// The validator falls back on the five levels of the specification.
		// The evaluator does not guess a scale (GA-1).
		name: "levels without a scale",
		applies: func(g *generated, f fact, v, _ string) bool {
			return f.rule == "unknown level" && v == "" && g.d.Scale.Problem() == governance.CodeScaleUndeclared
		},
	},
	{
		// The validator reads authority_level_scale as a set of names and has
		// no rule for the list itself (GA-1).
		name: "a scale that orders nothing",
		applies: func(g *generated, f fact, v, w string) bool {
			p := g.d.Scale.Problem()
			broken := p != "" && p != governance.CodeScaleUndeclared
			return broken && (f.rule == "a scale that orders nothing" || f.rule == "unknown level" && (v == "" || w == ""))
		},
	},
	{
		// The evaluator reports on a source what is wrong with the entity it
		// names. The validator reports it on the entity only.
		name: "a source that names an entity in error",
		applies: func(g *generated, f fact, v, _ string) bool {
			return v == "" && slices.ContainsFunc(sourcesAt(g.d, f.place), g.hasEntity)
		},
	},
	{
		// The evaluator stops at the number of fields.
		name: "a source with several fields, one of them an unknown reference",
		applies: func(g *generated, f fact, _, w string) bool {
			return f.rule == "unknown reference" && w == "" &&
				slices.ContainsFunc(sourcesAt(g.d, f.place), func(s governance.Source) bool { return fields(s) > 1 })
		},
	},
	{
		// The evaluator has no graph where an id is repeated or a source has
		// several fields, and reports that error instead.
		name: "a reference cycle through a source or an id in error",
		applies: func(g *generated, f fact, _, w string) bool {
			if f.rule != "reference cycle" || w != "" {
				return false
			}
			for other := range g.govern {
				if other.rule == "source fields" || other.rule == "repeated id" && strings.HasPrefix(other.place, "task_type:") {
					return true
				}
			}
			return false
		},
	},
	{
		// The same for the graph of the steps.
		name: "a cycle of steps beside an id or a dependency in error",
		applies: func(g *generated, f fact, _, w string) bool {
			if f.rule != "step cycle" || w != "" {
				return false
			}
			for other := range g.govern {
				if strings.HasPrefix(other.place, f.place+".") && slices.Contains([]string{"repeated step id", "unknown dependency", "step without an id"}, other.rule) {
					return true
				}
			}
			return false
		},
	},
	{
		// The evaluator refuses such a step for that reason and asks nothing
		// more about it.
		name: "the level of a step with neither uses nor action",
		applies: func(g *generated, f fact, _, w string) bool {
			_, bare := g.govern[fact{"neither uses nor action", f.place}]
			return f.rule == "unknown level" && w == "" && bare
		},
	},
	{
		// The error is on the skill itself in both; the evaluator refuses
		// the step that uses it as well.
		name: "a step that uses a granted skill without a scope",
		applies: func(g *generated, f fact, v, _ string) bool {
			if f.rule != "uses an ineligible unit" || v != "" {
				return false
			}
			var i, j int
			if _, err := fmt.Sscanf(f.place, "units[%d].steps[%d]", &i, &j); err != nil {
				return false
			}
			uses := g.m.Units.Value()[i].Steps.Value()[j].Uses.Value()
			for k, u := range g.m.Units.Value() {
				if u.ID.Value() == uses {
					_, both := g.validate[fact{"granted skill without scope", unitPlace(k)}]
					return both
				}
			}
			return false
		},
	},
	{
		// The specification does not say when one pattern contains another.
		// The validator compares entries as text, the evaluator also finds an
		// entry below a "**" (GA-36). Neither warns without cause.
		name:    "a paths entry contained in another",
		applies: func(_ *generated, f fact, v, _ string) bool { return f.rule == "nothing left of the scope" && v == "" },
	},
	{
		name: "the scope of a playbook without steps",
		applies: func(g *generated, f fact, v, _ string) bool {
			_, empty := g.validate[fact{"no steps", f.place}]
			return f.rule == "scope unverified" && v == "" && empty
		},
	},
	{
		name:    "an unverified scope is a notice to the validator and a warning to the evaluator",
		applies: anotherSeverity("info", "warning", "scope unverified"),
	},
	{
		// The validator warns on a value outside a vocabulary. To the
		// evaluator the value decides, and the most restrictive reading of it
		// is an error in the playbook (GA-31).
		name:    "an unknown on_failure, an unknown trigger, a step without an id",
		applies: anotherSeverity("warning", "error", "unknown on_failure", "unknown trigger", "step without an id"),
	},
	{
		name: "authority rules the validator does not have",
		applies: onlyGovernance("a grant_ceiling that binds nothing", "a mandatory source without a ceiling",
			"a chain of references that is too long"),
	},
	{
		name:    "authority warnings the validator does not have",
		applies: onlyGovernance("a scale that is not the standard one", "a repeated source id"),
	},
	{
		name:    "a timeout that is no duration",
		applies: onlyGovernance("a timeout that is no duration"),
	},
	{
		name: "playbook warnings the validator does not have",
		applies: onlyGovernance("a step with uses and action", "a step id in another form", "a repeated dependency", "a dependency on a later step",
			"a branch that the default dependency leaves out", "a step without a success_condition",
			"on_failure: continue on a step with dependents", "a playbook scope wider than its steps",
			"a step without a level that uses a scope"),
	},
}
