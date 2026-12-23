package validate

import (
	"fmt"
	"sort"
	"strings"

	"github.com/descoped/descoped-kcp/diag"
	"github.com/descoped/descoped-kcp/document"
	"github.com/descoped/descoped-kcp/manifest"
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
	c.eachUnit(func(_ int, u *manifest.Unit, path string) {
		kind := u.KindOrDefault()
		governed := kind == manifest.KindSkill || kind == manifest.KindPlaybook

		// Declaring the field at all on another kind is the error, whatever
		// its value. A value that is not a boolean was dropped when the
		// manifest was read and cannot trigger this.
		if u.LoadEligible.IsSet() && !governed {
			c.errorf(diag.LoadEligibleWrongKind, at(u.LoadEligible), path+".load_eligible",
				"load_eligible is only allowed on a skill or a playbook; the kind is %s", kind)
		}
		if kind == manifest.KindSkill && u.LoadEligible.Or(false) && !u.ActionScope.IsSet() {
			c.errorf(diag.EligibleSkillWithoutActionScope, at(u.LoadEligible), path+".action_scope",
				"a skill with load_eligible: true must declare an action_scope")
		}

		scope, ok := u.ActionScope.Get()
		if !ok {
			return
		}
		path += ".action_scope"
		if kind == manifest.KindPlaybook && (scope.Deny.IsInvalid() || denyHasInvalidList(scope.Deny.Value())) {
			c.errorf(diag.PlaybookDenyMalformed, at(scope.Deny).or(atBlock(scope.Block)), path+".deny",
				"the deny block of a playbook must be a mapping of lists")
		}
		deny, ok := scope.Deny.Get()
		if !ok {
			return
		}
		if len(deny.Tools.Value())+len(deny.Paths.Value())+len(deny.Capabilities.Value()) == 0 {
			c.warnf(diag.DenyEmpty, atBlock(deny.Block), path+".deny", "the deny block forbids nothing")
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
					c.warnf(diag.DenyOverlapsAllow, at(dim.deny), path+".deny."+dim.name,
						"%q is both allowed and denied; the deny wins", token)
				}
			}
		}
	})
}

func denyHasInvalidList(d manifest.ScopeDeny) bool {
	return d.Tools.IsInvalid() || d.Paths.IsInvalid() || d.Capabilities.IsInvalid()
}

// checkPlaybooks applies the rules for the steps of a playbook and for how
// an eligibility grant composes (SPEC §4.3b, §4.3c).
func checkPlaybooks(c *checker) {
	c.eachUnit(func(_ int, u *manifest.Unit, path string) {
		if u.KindOrDefault() != manifest.KindPlaybook {
			return
		}
		steps := u.Steps.Value()
		if len(steps) == 0 {
			c.errorf(diag.PlaybookWithoutSteps, at(u.Steps).or(atBlock(u.Block)), path+".steps",
				"a playbook must declare at least one step")
			return
		}
		eligible := u.IsLoadEligible()
		playbookDeny := denySets(u.ActionScope.Value().Deny.Value())
		// A unit used by many steps is judged once per playbook, so the
		// work stays linear in the size of the manifest.
		nullified := map[*manifest.Unit][]string{}

		ids := map[string]int{}
		for j, step := range steps {
			if id, ok := step.ID.Get(); ok && id != "" {
				if _, dup := ids[id]; dup {
					c.errorf(diag.DuplicateStepID, at(step.ID), fmt.Sprintf("%s.steps[%d].id", path, j),
						"the step id %q is used twice in this playbook", id)
				} else {
					ids[id] = j
				}
			}
		}

		inline, computable := 0, true
		for j, step := range steps {
			stepPath := fmt.Sprintf("%s.steps[%d]", path, j)
			here := atBlock(step.Block)
			c.required(step.ID, here, stepPath+".id")
			c.oneOf(step.OnFailure, stepOnFailureValues, diag.UnknownStepValue, stepPath+".on_failure")
			for _, trigger := range step.Escalation.Value() {
				if !contains(escalationTriggers, trigger) {
					c.warnf(diag.UnknownStepValue, at(step.Escalation), stepPath+".escalation",
						"unknown escalation trigger %q; known values are %s", trigger, list(escalationTriggers))
				}
			}
			for k, dep := range step.DependsOn.Value() {
				if _, known := ids[dep]; !known {
					c.errorf(diag.StepDependsOnUnknown, at(step.DependsOn), fmt.Sprintf("%s.depends_on[%d]", stepPath, k),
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
					c.errorf(diag.EligiblePlaybookInlineStep, at(step.Action), stepPath+".action",
						"an eligible playbook may not have an inline step; name a unit with uses")
				}
				continue
			}
			target := c.unitByID(uses)
			if target == nil {
				computable = false
				c.errorf(diag.StepUsesUnknownUnit, at(step.Uses), stepPath+".uses",
					"uses names the unknown unit %q", uses)
				continue
			}
			if !target.ActionScope.IsSet() {
				computable = false
			}
			switch kind := target.KindOrDefault(); {
			case kind == manifest.KindPlaybook:
				c.errorf(diag.StepUsesPlaybook, at(step.Uses), stepPath+".uses",
					"uses names the playbook %q; a step may not use a playbook", uses)
				continue
			case neverEligible(kind):
				c.errorf(diag.StepUsesNeverEligible, at(step.Uses), stepPath+".uses",
					"uses names unit %q of kind %s, which can never be eligible", uses, kind)
				continue
			case kind != manifest.KindSkill:
				c.warnf(diag.StepUsesNotSkill, at(step.Uses), stepPath+".uses",
					"uses names unit %q of kind %s; a step should use a skill", uses, kind)
			}
			// A grant on a playbook does not reach its parts: each used
			// unit needs its own.
			if !target.IsLoadEligible() {
				if eligible {
					c.errorf(diag.EligiblePlaybookIneligibleStep, at(step.Uses), stepPath+".uses",
						"the playbook is eligible but unit %q, which this step uses, is not", uses)
				} else {
					c.warnf(diag.PlaybookIneligibleStep, at(step.Uses), stepPath+".uses",
						"unit %q, which this step uses, is not eligible", uses)
				}
			}
			dims, judged := nullified[target]
			if !judged {
				dims = selfNullified(target, playbookDeny)
				nullified[target] = dims
			}
			for _, dim := range dims {
				c.warnf(diag.StepSelfNullified, at(step.Uses), stepPath+".uses",
					"every entry of %s that unit %q allows is denied for this step", dim, uses)
			}
		}

		if cycle := stepCycle(steps, ids); cycle >= 0 {
			c.errorf(diag.StepDependsOnCycle, at(steps[cycle].DependsOn), fmt.Sprintf("%s.steps[%d].depends_on", path, cycle),
				"the depends_on of step %q is part of a cycle", steps[cycle].ID.Value())
		}

		// The two reports the specification asks of a validator.
		if inline > 0 {
			c.infof(diag.PlaybookInlineSteps, at(u.Steps), path+".steps",
				"the playbook has %d inline step(s); their scope is not bounded by any unit", inline)
		}
		if u.ActionScope.IsSet() && !computable {
			c.infof(diag.PlaybookScopeUnverified, at(u.ActionScope), path+".action_scope",
				"the action_scope of the playbook is unverified: not every step uses a unit that declares one")
		}
	})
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

// selfNullified returns the dimensions on which everything the used unit
// allows is forbidden, by the deny of the playbook or of the unit itself,
// so that a step using it can do nothing there (SPEC §4.3b).
func selfNullified(target *manifest.Unit, playbookDeny [3]map[string]bool) []string {
	scope := target.ActionScope.Value()
	allowed := scopeLists(scope.Tools, scope.Paths, scope.Capabilities)
	own := denySets(scope.Deny.Value())
	var out []string
	for i, name := range dimensions {
		if len(allowed[i]) == 0 {
			continue
		}
		all := true
		for _, token := range allowed[i] {
			if !playbookDeny[i][token] && !own[i][token] {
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

// stepCycle returns the index of the first step whose depends_on is part of
// a cycle, or -1. Only declared dependencies count; the implicit order of
// steps that declare none cannot form a cycle.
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
			deps := steps[top.step].DependsOn.Value()
			if top.next >= len(deps) {
				state[top.step] = done
				stack = stack[:len(stack)-1]
				continue
			}
			target, known := ids[deps[top.next]]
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
	c.eachUnit(func(_ int, u *manifest.Unit, path string) {
		if u.Charter.IsAbsent() {
			return
		}
		path += ".charter"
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
			c.errorf(diag.CharterIncomplete, at(charter.Scope).or(here), path+".scope", "the charter has no scope")
		}
		if authority, ok := charter.Authority.Get(); !ok || authority == "" {
			c.errorf(diag.CharterIncomplete, at(charter.Authority).or(here), path+".authority", "the charter has no authority")
		}
		if scope, ok := charter.Scope.Get(); ok {
			never := scope.Never.Value()
			if len(never) == 0 {
				c.errorf(diag.CharterNeverEmpty, at(scope.Never).or(atBlock(scope.Block)), path+".scope.never",
					"the never list of a charter is required and must not be empty")
			}
			forbidden := setOf(never)
			for _, entry := range scope.Propose.Value() {
				if forbidden[entry] {
					c.errorf(diag.CharterProposeNeverOverlap, at(scope.Propose), path+".scope.propose",
						"%q is listed under both propose and never", entry)
				}
			}
		}
		seen := map[string]bool{}
		persona := charter.Persona.Value()
		for j, rule := range charter.Rules.Value() {
			rulePath := fmt.Sprintf("%s.rules[%d]", path, j)
			c.required(rule.Text, atBlock(rule.Block), rulePath+".text")
			if c.required(rule.ID, atBlock(rule.Block), rulePath+".id") {
				if seen[rule.ID.Value()] {
					c.errorf(diag.DuplicateCharterRuleID, at(rule.ID), rulePath+".id",
						"the rule id %q is used twice in this charter", rule.ID.Value())
				}
				seen[rule.ID.Value()] = true
			}
			if persona != "" && strings.Contains(rule.Text.Value(), persona) {
				c.warnf(diag.CharterPersonaInText, at(rule.Text), rulePath+".text",
					"the persona appears word for word in the text of a rule; nothing may depend on the persona")
			}
		}
		if persona != "" && strings.Contains(u.Intent.Value(), persona) {
			c.warnf(diag.CharterPersonaInText, at(u.Intent), strings.TrimSuffix(path, ".charter")+".intent",
				"the persona appears word for word in the intent; nothing may depend on the persona")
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
	level := func(o manifest.Opt[string], path string) {
		if value, ok := o.Get(); ok && !scale[value] {
			c.warnf(diag.UnknownAuthorityLevel, at(o), path, "the authority_level %q is not in %s", value, which)
		}
	}

	seen := map[string]bool{}
	for i, task := range m.TaskTypes.Value() {
		path := fmt.Sprintf("task_types[%d]", i)
		here := atBlock(task.Block)
		if c.required(task.ID, here, path+".id") {
			if seen[task.ID.Value()] {
				c.errorf(diag.DuplicateTaskTypeID, at(task.ID), path+".id",
					"the task type id %q is declared twice", task.ID.Value())
			}
			seen[task.ID.Value()] = true
		}
		level(task.AuthorityLevel, path+".authority_level")
		if threshold, ok := task.ConfidenceThreshold.Get(); ok && (threshold < 0 || threshold > 1) {
			c.warnf(diag.ConfidenceOutOfRange, at(task.ConfidenceThreshold), path+".confidence_threshold",
				"confidence_threshold %v is outside the range 0.0 to 1.0", threshold)
		}
		// Opting into the scale and leaving a task type without a ceiling is
		// far more likely an oversight than a choice.
		if m.AuthorityLevelScale.IsSet() && !task.AuthorityLevel.IsSet() && task.Extra["grant_ceiling"] == nil {
			c.warnf(diag.AuthorityCeilingUndeclared, here, path,
				"the manifest declares an authority_level_scale but task type %q declares neither authority_level nor grant_ceiling", task.ID.Value())
		}
	}

	seen = map[string]bool{}
	for i, agent := range m.Agents.Value() {
		path := fmt.Sprintf("agents[%d]", i)
		if c.required(agent.ID, atBlock(agent.Block), path+".id") {
			if seen[agent.ID.Value()] {
				c.errorf(diag.DuplicateAgentID, at(agent.ID), path+".id",
					"the agent id %q is declared twice", agent.ID.Value())
			}
			seen[agent.ID.Value()] = true
		}
		level(agent.AuthorityLevel, path+".authority_level")
	}

	for i, source := range m.GrantCeiling.Value().Sources.Value() {
		level(source.AuthorityLevel, fmt.Sprintf("grant_ceiling.sources[%d].authority_level", i))
	}
	c.eachUnit(func(_ int, u *manifest.Unit, path string) {
		level(u.AuthorityLevel, path+".authority_level")
		for j, step := range u.Steps.Value() {
			level(step.AuthorityLevel, fmt.Sprintf("%s.steps[%d].authority_level", path, j))
		}
	})
}

// A grant ceiling names its sources by reference to units, task types and
// agents. The three kinds of entity share no id space, so a node of the
// reference graph is the kind and the id together.
type entity struct{ kind, id string }

const (
	entityUnit     = "unit"
	entityTaskType = "task type"
	entityAgent    = "agent"
)

// checkGrantCeiling applies the rules for grant_ceiling (SPEC §3.13).
func checkGrantCeiling(c *checker) {
	m := c.m
	taskTypes, agents := map[string]bool{}, map[string]bool{}
	for _, task := range m.TaskTypes.Value() {
		taskTypes[task.ID.Value()] = true
	}
	for _, agent := range m.Agents.Value() {
		agents[agent.ID.Value()] = true
	}
	known := func(e entity) bool {
		switch e.kind {
		case entityUnit:
			return c.hasUnit(e.id)
		case entityTaskType:
			return taskTypes[e.id]
		}
		return agents[e.id]
	}

	ceiling, ok := m.GrantCeiling.Get()
	if ok {
		path := "grant_ceiling"
		here := atBlock(ceiling.Block)
		declared := map[string]bool{}
		for i, source := range ceiling.Sources.Value() {
			sourcePath := fmt.Sprintf("%s.sources[%d]", path, i)
			sourceHere := atBlock(source.Block)
			if c.required(source.ID, sourceHere, sourcePath+".id") {
				declared[source.ID.Value()] = true
			}
			refs := sourceRefs(source)
			if count := len(refs) + btoi(source.AuthorityLevel.IsSet()); count != 1 {
				c.errorf(diag.GrantSourceNotExactlyOne, sourceHere, sourcePath,
					"a source declares exactly one of authority_level, unit_ref, task_type_ref and agent_ref; this one declares %d", count)
			}
			for _, ref := range refs {
				if !known(ref.entity) {
					c.errorf(diag.GrantSourceUnknownRef, ref.pos, sourcePath+"."+ref.field,
						"%s names the unknown %s %q", ref.field, ref.kind, ref.id)
				}
			}
		}
		for _, id := range ceiling.MandatorySources.Value() {
			if !declared[id] {
				c.errorf(diag.GrantCeilingMandatorySourceMissing, at(ceiling.Sources).or(here), path+".sources",
					"the mandatory source %q is not among the sources", id)
			}
		}
	}

	// A cycle needs an entity that is referred to by a source and carries a
	// grant ceiling of its own. The specification requires the check and
	// defines the block only at the root, so the nested block is read from
	// the fields the model does not know.
	edges := map[entity][]entity{}
	nested := func(owner entity, extra map[string]*document.Node) {
		if refs := nestedRefs(extra["grant_ceiling"]); len(refs) > 0 {
			edges[owner] = append(edges[owner], refs...)
		}
	}
	for i := range c.units {
		nested(entity{entityUnit, c.units[i].ID.Value()}, c.units[i].Extra)
	}
	for _, task := range m.TaskTypes.Value() {
		nested(entity{entityTaskType, task.ID.Value()}, task.Extra)
	}
	for _, agent := range m.Agents.Value() {
		nested(entity{entityAgent, agent.ID.Value()}, agent.Extra)
	}
	if len(edges) == 0 {
		return
	}
	if cycle, found := entityCycle(edges); found {
		c.errorf(diag.GrantCeilingCycle, atBlock(ceiling.Block).or(atBlock(m.Block)), "grant_ceiling",
			"the grant_ceiling references form a cycle through %s %q", cycle.kind, cycle.id)
	}
}

type sourceRef struct {
	entity
	field string
	pos   pos
}

func sourceRefs(s manifest.GrantSource) []sourceRef {
	var refs []sourceRef
	for _, ref := range []struct {
		field, kind string
		value       manifest.Opt[string]
	}{
		{"unit_ref", entityUnit, s.UnitRef},
		{"task_type_ref", entityTaskType, s.TaskTypeRef},
		{"agent_ref", entityAgent, s.AgentRef},
	} {
		if id, ok := ref.value.Get(); ok {
			refs = append(refs, sourceRef{entity{ref.kind, id}, ref.field, at(ref.value)})
		}
	}
	return refs
}

// nestedRefs reads the references of a grant_ceiling block that is not part
// of the model.
func nestedRefs(block *document.Node) []entity {
	var refs []entity
	sources := block.Get("sources")
	if sources == nil || sources.Kind != document.SequenceKind {
		return nil
	}
	for _, source := range sources.Items {
		for field, kind := range map[string]string{
			"unit_ref": entityUnit, "task_type_ref": entityTaskType, "agent_ref": entityAgent,
		} {
			if ref := source.Get(field); ref != nil && ref.Kind == document.ScalarKind && !ref.IsNull() {
				refs = append(refs, entity{kind, ref.Text})
			}
		}
	}
	sort.Slice(refs, func(i, j int) bool {
		if refs[i].kind != refs[j].kind {
			return refs[i].kind < refs[j].kind
		}
		return refs[i].id < refs[j].id
	})
	return refs
}

// entityCycle reports a node that lies on a cycle of the reference graph.
func entityCycle(edges map[entity][]entity) (entity, bool) {
	nodes := make([]entity, 0, len(edges))
	for n := range edges {
		nodes = append(nodes, n)
	}
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].kind != nodes[j].kind {
			return nodes[i].kind < nodes[j].kind
		}
		return nodes[i].id < nodes[j].id
	})
	const (
		onPath = 1
		done   = 2
	)
	state := map[entity]uint8{}
	type frame struct {
		node entity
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
	return entity{}, false
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}
