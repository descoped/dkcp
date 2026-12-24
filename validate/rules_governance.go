package validate

import (
	"sort"
	"strings"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/manifest"
)

// neverEligible reports whether a unit of this kind can never carry an
// eligibility grant: executable, service and every unknown kind
// (SPEC §4.3c).
func neverEligible(kind string) bool {
	return kind == manifest.KindExecutable || kind == manifest.KindService || !contains(kinds, kind)
}

// checkGovernedUnits applies the rules for load_eligible and action_scope on
// a single unit (SPEC §4.3a, §4.3c).
func checkGovernedUnits(c *checker) {
	c.eachUnit(func(_ int, u *manifest.Unit, path loc) {
		kind := u.KindOrDefault()
		governed := kind == manifest.KindSkill || kind == manifest.KindPlaybook

		// Declaring the field at all on another kind is the error, whatever
		// its value. A value that is not a boolean was dropped when the
		// manifest was read and cannot trigger this.
		if u.LoadEligible.IsSet() && !governed {
			c.errorf(diag.LoadEligibleWrongKind, at(u.LoadEligible), path.field("load_eligible"),
				"load_eligible is only allowed on a skill or a playbook; the kind is %s", kind)
		}
		if kind == manifest.KindSkill && u.LoadEligible.Or(false) && !u.ActionScope.IsSet() {
			c.errorf(diag.EligibleSkillWithoutActionScope, at(u.LoadEligible), path.field("action_scope"),
				"a skill with load_eligible: true must declare an action_scope")
		}

		scope, ok := u.ActionScope.Get()
		if !ok {
			return
		}
		path = path.field("action_scope")
		// A deny that cannot be read in full forbids less than its author
		// wrote, so it is an error on every kind of unit. The specification
		// states it for a playbook (SPEC §4.3b); the other kinds get a code
		// of their own.
		if scope.Deny.IsInvalid() || denyMalformed(scope.Deny.Value()) {
			code := diag.DenyMalformed
			if kind == manifest.KindPlaybook {
				code = diag.PlaybookDenyMalformed
			}
			c.errorf(code, at(scope.Deny).or(atBlock(scope.Block)), path.field("deny"),
				"the deny block must be a mapping of lists of strings; an invalid entry prohibits nothing")
		}
		deny, ok := scope.Deny.Get()
		if !ok {
			return
		}
		if len(deny.Tools.Value())+len(deny.Paths.Value())+len(deny.Capabilities.Value()) == 0 {
			c.warnf(diag.DenyEmpty, atBlock(deny.Block), path.field("deny"), "the deny block prohibits nothing")
		}
		for _, dim := range []struct {
			name          string
			allowed, deny manifest.Opt[[]string]
		}{
			{"tools", scope.Tools, deny.Tools},
			{"paths", scope.Paths, deny.Paths},
			{"capabilities", scope.Capabilities, deny.Capabilities},
		} {
			allowed := setOf(dim.allowed.Value())
			for _, token := range dim.deny.Value() {
				if allowed[token] {
					c.warnf(diag.DenyOverlapsAllow, at(dim.deny), path.field("deny").field(dim.name),
						"%q is both allowed and denied; the denial has precedence", token)
				}
			}
		}
	})
}

// denyMalformed reports whether a list of the deny block is not a list, or
// lost an entry that was not text when the manifest was read.
func denyMalformed(d manifest.ScopeDeny) bool {
	for _, list := range []manifest.Opt[[]string]{d.Tools, d.Paths, d.Capabilities} {
		if list.IsInvalid() || list.Dropped() > 0 {
			return true
		}
	}
	return false
}

// selfNullifiedBudget is the most token comparisons the step_self_nullified
// lint makes in one validation. Whether everything a unit allows is denied
// by a playbook is a subset test for each pair of a playbook and a unit it
// uses, and units are used by id, so the number of pairs is not bounded by
// the size of the file. The lint is a hint to the author; when it would
// cost more than this it stops, and says so.
const selfNullifiedBudget = 4_000_000

// checkPlaybooks applies the rules for the steps of a playbook and for how
// an eligibility grant composes (SPEC §4.3b, §4.3c).
func checkPlaybooks(c *checker) {
	lint := selfNullifiedLint{open: map[*manifest.Unit]*openScope{}, budget: selfNullifiedBudget}
	c.eachUnit(func(_ int, u *manifest.Unit, path loc) {
		if u.KindOrDefault() != manifest.KindPlaybook {
			return
		}
		// An entry of steps that is not a mapping is a step that declares
		// neither uses nor action.
		c.malformedEntries(u.Steps, path.field("steps"), "a step must be a mapping with uses or action")
		steps := u.Steps.Value()
		if len(steps) == 0 {
			c.errorf(diag.PlaybookWithoutSteps, at(u.Steps).or(atBlock(u.Block)), path.field("steps"),
				"a playbook must declare at least one step")
			return
		}
		eligible := u.IsLoadEligible()
		playbookDeny := denySets(u.ActionScope.Value().Deny.Value())
		// A unit used by many steps of one playbook is judged once.
		nullified := map[*manifest.Unit][]string{}

		ids := map[string]int{}
		for j, step := range steps {
			if id, ok := step.ID.Get(); ok && !blank(id) {
				if _, dup := ids[id]; dup {
					c.errorf(diag.DuplicateStepID, at(step.ID), path.field("steps").item(j).field("id"),
						"the step id %q is used twice in this playbook", id)
				} else {
					ids[id] = j
				}
			}
		}

		inline, computable := 0, true
		for j, step := range steps {
			stepPath := path.field("steps").item(j)
			here := atBlock(step.Block)
			c.required(step.ID, here, stepPath.field("id"))
			c.oneOf(step.OnFailure, stepOnFailureValues, diag.UnknownStepValue, stepPath.field("on_failure"))
			for _, trigger := range step.Escalation.Value() {
				if !contains(escalationTriggers, trigger) {
					c.warnf(diag.UnknownStepValue, at(step.Escalation), stepPath.field("escalation"),
						"unknown escalation trigger %q; known values are %s", trigger, list(escalationTriggers))
				}
			}
			for k, dep := range step.DependsOn.Value() {
				if _, known := ids[dep]; !known {
					c.errorf(diag.StepDependsOnUnknown, at(step.DependsOn), stepPath.field("depends_on").item(k),
						"the step depends on the unknown step %q", dep)
				}
			}

			uses, hasUses := step.Uses.Get()
			if !hasUses {
				computable = false
				if !step.Action.IsSet() {
					c.errorf(diag.StepWithoutUsesOrAction, here, stepPath, "a step must declare uses or action")
					continue
				}
				inline++
				if eligible {
					c.errorf(diag.EligiblePlaybookInlineStep, at(step.Action), stepPath.field("action"),
						"an eligible playbook must not have an inline step; reference a unit with uses")
				}
				continue
			}
			target := c.unitByID(uses)
			if target == nil {
				computable = false
				if c.maybeIncluded(uses, at(step.Uses), stepPath.field("uses")) {
					continue
				}
				c.errorf(diag.StepUsesUnknownUnit, at(step.Uses), stepPath.field("uses"),
					"uses names the unknown unit %q", uses)
				continue
			}
			if !target.ActionScope.IsSet() {
				computable = false
			}
			switch kind := target.KindOrDefault(); {
			case kind == manifest.KindPlaybook:
				c.errorf(diag.StepUsesPlaybook, at(step.Uses), stepPath.field("uses"),
					"uses references the playbook %q; a step must not use a playbook", uses)
				continue
			case neverEligible(kind):
				c.errorf(diag.StepUsesNeverEligible, at(step.Uses), stepPath.field("uses"),
					"uses references unit %q of kind %s, which can never be eligible", uses, kind)
				continue
			case kind != manifest.KindSkill:
				c.warnf(diag.StepUsesNotSkill, at(step.Uses), stepPath.field("uses"),
					"uses references unit %q of kind %s; a step should use a skill", uses, kind)
			}
			// A grant on a playbook does not reach its parts: each used
			// unit needs its own.
			if !target.IsLoadEligible() {
				if eligible {
					c.errorf(diag.EligiblePlaybookIneligibleStep, at(step.Uses), stepPath.field("uses"),
						"the playbook is eligible but unit %q, which this step uses, is not", uses)
				} else {
					c.warnf(diag.PlaybookIneligibleStep, at(step.Uses), stepPath.field("uses"),
						"unit %q, which this step uses, is not eligible", uses)
				}
			}
			dims, judged := nullified[target]
			if !judged {
				dims = lint.judge(target, playbookDeny)
				nullified[target] = dims
			}
			for _, dim := range dims {
				c.warnf(diag.StepSelfNullified, at(step.Uses), stepPath.field("uses"),
					"every entry of %s that unit %q allows is denied for this step", dim, uses)
			}
		}

		if cycle := stepCycle(steps, ids); cycle >= 0 {
			step := steps[cycle]
			// The step before is a dependency nobody wrote, so the path is
			// then that of the step and not of a field it does not have.
			where := path.field("steps").item(cycle)
			if !step.DependsOn.IsAbsent() {
				where = where.field("depends_on")
			}
			c.errorf(diag.StepDependsOnCycle, at(step.DependsOn).or(atBlock(step.Block)), where,
				"what step %q depends on leads back to the step itself; a step without depends_on depends on the step before it", step.ID.Value())
		}

		// The two reports the specification asks of a validator.
		if inline > 0 {
			c.infof(diag.PlaybookInlineSteps, at(u.Steps), path.field("steps"),
				"the playbook has %d inline step(s); no unit limits their scope", inline)
		}
		if u.ActionScope.IsSet() && !computable {
			c.infof(diag.PlaybookScopeUnverified, at(u.ActionScope), path.field("action_scope"),
				"the action_scope of the playbook is unverified: a step does not use a unit with an action_scope")
		}
	})
	if lint.exhausted {
		c.infof(diag.LintBudgetExceeded, atBlock(c.m.Block), field("units"),
			"the check for steps with a fully denied scope stopped after %d comparisons; not all steps were checked", selfNullifiedBudget)
	}
}

// dimensions are the three lists of an action_scope and of its deny block.
var dimensions = [3]string{"tools", "paths", "capabilities"}

func scopeLists(tools, paths, capabilities manifest.Opt[[]string]) [3][]string {
	return [3][]string{tools.Value(), paths.Value(), capabilities.Value()}
}

func denySets(d manifest.ScopeDeny) [3]map[string]bool {
	lists := scopeLists(d.Tools, d.Paths, d.Capabilities)
	return [3]map[string]bool{setOf(lists[0]), setOf(lists[1]), setOf(lists[2])}
}

func setOf(values []string) map[string]bool {
	if len(values) == 0 {
		return nil
	}
	set := make(map[string]bool, len(values))
	for _, v := range values {
		set[v] = true
	}
	return set
}

// openScope is what a unit allows and does not itself deny, per dimension.
type openScope struct {
	// allows is true when the unit allows anything on the dimension.
	allows [3]bool
	// open lists, once each, the allowed tokens the unit's own deny does
	// not hold. A playbook nullifies the dimension when it denies them all.
	open [3][]string
}

// selfNullifiedLint finds the steps that can do nothing on a dimension:
// everything the used unit allows there is forbidden, by the deny of the
// playbook or of the unit itself (SPEC §4.3b).
//
// A unit is used by id from any number of playbooks, so what depends on the
// unit alone is worked out once per unit, not once per playbook that uses
// it. What is left for each pair is to look up the unit's open tokens in the
// playbook's deny set, and that is counted against a budget.
type selfNullifiedLint struct {
	open      map[*manifest.Unit]*openScope
	budget    int
	exhausted bool
}

func (l *selfNullifiedLint) scopeOf(target *manifest.Unit) *openScope {
	if cached, ok := l.open[target]; ok {
		return cached
	}
	scope := target.ActionScope.Value()
	allowed := scopeLists(scope.Tools, scope.Paths, scope.Capabilities)
	own := denySets(scope.Deny.Value())
	out := &openScope{}
	for i := range dimensions {
		out.allows[i] = len(allowed[i]) > 0
		seen := map[string]bool{}
		for _, token := range allowed[i] {
			if !own[i][token] && !seen[token] {
				seen[token] = true
				out.open[i] = append(out.open[i], token)
			}
		}
	}
	l.open[target] = out
	return out
}

// judge returns the dimensions on which a step that uses target can do
// nothing under the deny of its playbook.
func (l *selfNullifiedLint) judge(target *manifest.Unit, playbookDeny [3]map[string]bool) []string {
	scope := l.scopeOf(target)
	var out []string
	for i, name := range dimensions {
		if !scope.allows[i] {
			continue
		}
		// A deny set with fewer tokens than are open cannot hold them all.
		if len(scope.open[i]) > len(playbookDeny[i]) {
			continue
		}
		if l.budget < len(scope.open[i]) {
			l.exhausted = true
			continue
		}
		all := true
		for _, token := range scope.open[i] {
			l.budget--
			if !playbookDeny[i][token] {
				all = false
				break
			}
		}
		if all {
			out = append(out, name)
		}
	}
	return out
}

// stepCycle returns the index of a step whose dependencies lead back to the
// step itself, or -1 when the steps have no cycle. A step that declares no
// depends_on depends on the step before it, the first on none (SPEC §4.3b).
// That default closes a cycle when an earlier step depends on a later one.
//
// The result is fixed for a given list: steps are walked in list order,
// the dependencies of each in the order written, depth first, and the step
// returned is the one whose dependency closes the first cycle that walk
// meets. It is on that cycle, and it need not be the first step of the list
// that is on a cycle.
func stepCycle(steps []manifest.Step, ids map[string]int) int {
	const (
		unvisited = iota
		onPath
		done
	)
	state := make([]uint8, len(steps))
	type frame struct{ step, next int }
	for start := range steps {
		if state[start] != unvisited {
			continue
		}
		stack := []frame{{step: start}}
		state[start] = onPath
		for len(stack) > 0 {
			top := &stack[len(stack)-1]
			deps, declared := steps[top.step].DependsOn.Get()
			var target int
			var known bool
			switch {
			case !declared && top.next == 0 && top.step > 0:
				target, known = top.step-1, true
			case top.next < len(deps):
				target, known = ids[deps[top.next]]
			default:
				state[top.step] = done
				stack = stack[:len(stack)-1]
				continue
			}
			top.next++
			if !known {
				continue
			}
			switch state[target] {
			case onPath:
				return top.step
			case unvisited:
				state[target] = onPath
				stack = append(stack, frame{step: target})
			}
		}
	}
	return -1
}

// checkCharters applies the rules for the agent charter (SPEC §4.3d). The
// section is marked as proposed in the specification, and its rules are
// stated as validator errors; they are applied as stated.
func checkCharters(c *checker) {
	c.eachUnit(func(_ int, u *manifest.Unit, path loc) {
		if u.Charter.IsAbsent() {
			return
		}
		unitPath := path
		path = path.field("charter")
		if kind := u.KindOrDefault(); kind != manifest.KindKnowledge {
			c.errorf(diag.CharterWrongKind, at(u.Charter), path,
				"a charter is only allowed on a unit of kind knowledge; the kind is %s", kind)
		}
		charter, ok := u.Charter.Get()
		if !ok {
			c.errorf(diag.CharterIncomplete, at(u.Charter), path, "the charter must be a mapping with scope and authority")
			return
		}
		here := atBlock(charter.Block)
		if !charter.Scope.IsSet() {
			c.errorf(diag.CharterIncomplete, at(charter.Scope).or(here), path.field("scope"), "the charter has no scope")
		}
		if authority, ok := charter.Authority.Get(); !ok || blank(authority) {
			c.errorf(diag.CharterIncomplete, at(charter.Authority).or(here), path.field("authority"), "the charter has no authority")
		}
		if scope, ok := charter.Scope.Get(); ok {
			// A never list that lost an entry forbids less than was written.
			c.malformedEntries(scope.Never, path.field("scope.never"), "an entry of never must be a string")
			never := scope.Never.Value()
			if len(never) == 0 {
				c.errorf(diag.CharterNeverEmpty, at(scope.Never).or(atBlock(scope.Block)), path.field("scope.never"),
					"the never list of a charter is required and must not be empty")
			}
			forbidden := setOf(never)
			for _, entry := range scope.Propose.Value() {
				if forbidden[entry] {
					c.errorf(diag.CharterProposeNeverOverlap, at(scope.Propose), path.field("scope.propose"),
						"%q is listed under both propose and never", entry)
				}
			}
		}
		seen := map[string]bool{}
		persona := charter.Persona.Value()
		for j, rule := range charter.Rules.Value() {
			rulePath := path.field("rules").item(j)
			c.required(rule.Text, atBlock(rule.Block), rulePath.field("text"))
			if c.required(rule.ID, atBlock(rule.Block), rulePath.field("id")) {
				if seen[rule.ID.Value()] {
					c.errorf(diag.DuplicateCharterRuleID, at(rule.ID), rulePath.field("id"),
						"the rule id %q is used twice in this charter", rule.ID.Value())
				}
				seen[rule.ID.Value()] = true
			}
			if persona != "" && strings.Contains(rule.Text.Value(), persona) {
				c.warnf(diag.CharterPersonaInText, at(rule.Text), rulePath.field("text"),
					"the persona appears word for word in the text of a rule; no text may depend on the persona")
			}
		}
		if persona != "" && strings.Contains(u.Intent.Value(), persona) {
			c.warnf(diag.CharterPersonaInText, at(u.Intent), unitPath.field("intent"),
				"the persona appears word for word in the intent; no text may depend on the persona")
		}
	})
}

// checkAuthorityLevels applies the rules for the authority scale and for the
// task types and agents that carry a level (SPEC §3.13, §4.23).
func checkAuthorityLevels(c *checker) {
	m := c.m
	// A level is checked against the scale the manifest declares, and
	// against the five levels of the specification when it declares none.
	scale, which := setOf(authorityLevels), "the scale of the specification"
	if declared, ok := m.AuthorityLevelScale.Get(); ok {
		scale, which = setOf(declared), "the declared authority_level_scale"
	}
	level := func(o manifest.Opt[string], path loc) {
		if value, ok := o.Get(); ok && !scale[value] {
			c.warnf(diag.UnknownAuthorityLevel, at(o), path, "the authority_level %q is not in %s", value, which)
		}
	}

	// With an entry lost, no authority is computed from the manifest
	// (finding GA-58).
	c.malformed(m.TaskTypes, field("task_types"), "a task type must be a mapping with id")
	c.malformed(m.Agents, field("agents"), "an agent must be a mapping with id")
	seen := map[string]bool{}
	for i, task := range m.TaskTypes.Value() {
		path := field("task_types").item(i)
		here := atBlock(task.Block)
		if c.required(task.ID, here, path.field("id")) {
			if seen[task.ID.Value()] {
				c.errorf(diag.DuplicateTaskTypeID, at(task.ID), path.field("id"),
					"the task type id %q is declared twice", task.ID.Value())
			}
			seen[task.ID.Value()] = true
		}
		level(task.AuthorityLevel, path.field("authority_level"))
		if threshold, ok := task.ConfidenceThreshold.Get(); ok && (threshold < 0 || threshold > 1) {
			c.warnf(diag.ConfidenceOutOfRange, at(task.ConfidenceThreshold), path.field("confidence_threshold"),
				"confidence_threshold %v is outside the range 0.0 to 1.0", threshold)
		}
		// Opting into the scale and leaving a task type without a ceiling is
		// far more likely an oversight than a choice.
		if m.AuthorityLevelScale.IsSet() && !task.AuthorityLevel.IsSet() && !task.GrantCeiling.IsSet() {
			c.warnf(diag.AuthorityCeilingUndeclared, here, path,
				"the manifest declares an authority_level_scale but task type %q declares neither authority_level nor grant_ceiling", task.ID.Value())
		}
	}

	seen = map[string]bool{}
	for i, agent := range m.Agents.Value() {
		path := field("agents").item(i)
		if c.required(agent.ID, atBlock(agent.Block), path.field("id")) {
			if seen[agent.ID.Value()] {
				c.errorf(diag.DuplicateAgentID, at(agent.ID), path.field("id"),
					"the agent id %q is declared twice", agent.ID.Value())
			}
			seen[agent.ID.Value()] = true
		}
		level(agent.AuthorityLevel, path.field("authority_level"))
	}

	for i, source := range m.GrantCeiling.Value().Sources.Value() {
		level(source.AuthorityLevel, field("grant_ceiling.sources").item(i).field("authority_level"))
	}
	for i, task := range m.TaskTypes.Value() {
		for j, source := range task.GrantCeiling.Value().Sources.Value() {
			level(source.AuthorityLevel, field("task_types").item(i).field("grant_ceiling.sources").item(j).field("authority_level"))
		}
	}
	c.eachUnit(func(_ int, u *manifest.Unit, path loc) {
		level(u.AuthorityLevel, path.field("authority_level"))
		for j, step := range u.Steps.Value() {
			level(step.AuthorityLevel, path.field("steps").item(j).field("authority_level"))
		}
	})
}

// checkGrantCeiling applies the rules for grant_ceiling (SPEC §3.13).
//
// The specification shows the block at the root and gives no field table
// for it anywhere else, but three of its rules speak of a block on a task
// type: mandatory sources "MUST appear in every grant_ceiling block in the
// manifest", the undeclared-ceiling warning, and the reference cycle, which
// can only form between task types that each carry a block. So the root
// block and the block of every task type are checked alike.
func checkGrantCeiling(c *checker) {
	m := c.m
	// An entry with no id, or a blank one, has no id that a reference
	// could name.
	taskTypes, agents := map[string]bool{}, map[string]bool{}
	for _, task := range m.TaskTypes.Value() {
		if id := task.ID.Value(); !blank(id) {
			taskTypes[id] = true
		}
	}
	for _, agent := range m.Agents.Value() {
		if id := agent.ID.Value(); !blank(id) {
			agents[id] = true
		}
	}

	type ceiling struct {
		block manifest.GrantCeiling
		path  loc
		owner string // the id of the task type; empty for the root block
	}
	var ceilings []ceiling
	const ceilingShape = "a grant_ceiling must be a mapping with sources"
	c.malformed(m.GrantCeiling, field("grant_ceiling"), ceilingShape)
	if root, ok := m.GrantCeiling.Get(); ok {
		ceilings = append(ceilings, ceiling{block: root, path: field("grant_ceiling")})
	}
	for i, task := range m.TaskTypes.Value() {
		path := field("task_types").item(i).field("grant_ceiling")
		c.malformed(task.GrantCeiling, path, ceilingShape)
		if block, ok := task.GrantCeiling.Get(); ok {
			ceilings = append(ceilings, ceiling{block: block, path: path, owner: task.ID.Value()})
		}
	}

	// A mandatory source is one any block names as such; it binds every
	// block, which is what lets an organisation pin a ceiling that a task
	// type cannot leave out.
	var mandatory []string
	isMandatory := map[string]bool{}
	for _, b := range ceilings {
		// A list of mandatory sources that cannot be read in full binds
		// less than was written.
		c.malformed(b.block.MandatorySources, b.path.field("mandatory_sources"), "mandatory_sources must be a list of source ids")
		for _, id := range b.block.MandatorySources.Value() {
			if !isMandatory[id] {
				isMandatory[id] = true
				mandatory = append(mandatory, id)
			}
		}
	}

	// refs maps a task type to the task types its block refers to. A
	// unit_ref or an agent_ref reads the authority_level of that entity and
	// goes no further, so only task types can form a chain.
	refs := map[string][]string{}
	for _, b := range ceilings {
		here := atBlock(b.block.Block)
		// An empty mapping among the sources declares none of the four
		// fields, which is an error; an entry that is not a mapping
		// declares no more.
		c.malformed(b.block.Sources, b.path.field("sources"), "sources must be a list of mappings")
		declared := map[string]bool{}
		// found counts the mandatory sources this block declares.
		found := 0
		for i, source := range b.block.Sources.Value() {
			sourcePath := b.path.field("sources").item(i)
			sourceHere := atBlock(source.Block)
			if c.required(source.ID, sourceHere, sourcePath.field("id")) {
				id := source.ID.Value()
				if !declared[id] && isMandatory[id] {
					found++
				}
				declared[id] = true
			}
			count := btoi(source.AuthorityLevel.IsSet()) + btoi(source.UnitRef.IsSet()) +
				btoi(source.TaskTypeRef.IsSet()) + btoi(source.AgentRef.IsSet())
			if count != 1 {
				c.errorf(diag.GrantSourceNotExactlyOne, sourceHere, sourcePath,
					"a source declares exactly one of authority_level, unit_ref, task_type_ref and agent_ref; this one declares %d", count)
			}
			if id, ok := source.UnitRef.Get(); ok && !c.hasUnit(id) &&
				!c.maybeIncluded(id, at(source.UnitRef), sourcePath.field("unit_ref")) {
				c.errorf(diag.GrantSourceUnknownRef, at(source.UnitRef), sourcePath.field("unit_ref"),
					"unit_ref names the unknown unit %q", id)
			}
			if id, ok := source.AgentRef.Get(); ok && !agents[id] {
				c.errorf(diag.GrantSourceUnknownRef, at(source.AgentRef), sourcePath.field("agent_ref"),
					"agent_ref names the unknown agent %q", id)
			}
			if id, ok := source.TaskTypeRef.Get(); ok {
				if !taskTypes[id] {
					c.errorf(diag.GrantSourceUnknownRef, at(source.TaskTypeRef), sourcePath.field("task_type_ref"),
						"task_type_ref names the unknown task type %q", id)
				} else if b.owner != "" {
					refs[b.owner] = append(refs[b.owner], id)
				}
			}
		}
		// The number of mandatory sources a block lacks is known from the
		// count, so a block that has them all costs nothing more, and one
		// that lacks some is walked only while its diagnostics are listed.
		// Looking each mandatory id up for every block would be the number
		// of blocks times the number of ids.
		missing := len(mandatory) - found
		for _, id := range mandatory {
			if missing == 0 {
				break
			}
			if c.full(diag.SeverityError) {
				c.diags.Omit(missing)
				break
			}
			if !declared[id] {
				missing--
				c.errorf(diag.GrantCeilingMandatorySourceMissing, at(b.block.Sources).or(here), b.path.field("sources"),
					"the mandatory source %q is not among the sources", id)
			}
		}
	}

	if id, found := referenceCycle(refs); found {
		p, path := atBlock(m.Block), field("task_types")
		for _, b := range ceilings {
			if b.owner == id {
				p, path = atBlock(b.block.Block), b.path
				break
			}
		}
		c.errorf(diag.GrantCeilingCycle, p, path,
			"the task_type_ref chain in the grant_ceiling of task type %q is a cycle", id)
	}
}

// referenceCycle reports a node that lies on a cycle of the graph.
func referenceCycle(edges map[string][]string) (string, bool) {
	nodes := make([]string, 0, len(edges))
	for n := range edges {
		nodes = append(nodes, n)
	}
	sort.Strings(nodes)
	const (
		onPath = 1
		done   = 2
	)
	state := map[string]uint8{}
	type frame struct {
		node string
		next int
	}
	for _, start := range nodes {
		if state[start] != 0 {
			continue
		}
		stack := []frame{{node: start}}
		state[start] = onPath
		for len(stack) > 0 {
			top := &stack[len(stack)-1]
			out := edges[top.node]
			if top.next >= len(out) {
				state[top.node] = done
				stack = stack[:len(stack)-1]
				continue
			}
			target := out[top.next]
			top.next++
			switch state[target] {
			case onPath:
				return target, true
			case 0:
				state[target] = onPath
				stack = append(stack, frame{node: target})
			}
		}
	}
	return "", false
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}
