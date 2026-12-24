package authority

import (
	"math"

	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/governance"
	"github.com/descoped/dkcp/manifest"
)

// Reading is a manifest as package governance reads it. [Read] makes it; the
// manifest must not be changed while it is in use.
type Reading struct {
	m            *manifest.Manifest
	declarations governance.Declarations
	checked      governance.Checked
	// units holds the first unit with each id, for the steps that name one.
	units map[string]*manifest.Unit
	// included holds the units that an included manifest declares.
	included map[*manifest.Unit]bool
}

// Read reads the authority declarations of a manifest and checks them. For a
// composed manifest use [ReadComposed].
func Read(m *manifest.Manifest) *Reading { return ReadComposed(m, nil) }

// ReadComposed is [Read] for a composed manifest. included says for the index
// of a unit whether an included manifest declares it. An eligibility grant is
// a statement of the manifest the consumer judges, so the grant of such a
// skill or playbook does not count, and a step cannot use it.
func ReadComposed(m *manifest.Manifest, included func(index int) bool) *Reading {
	r := &Reading{m: m, declarations: declarations(m), units: map[string]*manifest.Unit{}, included: map[*manifest.Unit]bool{}}
	r.checked = governance.Check(r.declarations)
	units := m.Units.Value()
	for i := range units {
		if included != nil && included(i) {
			r.included[&units[i]] = true
		}
		// A unit without a readable id cannot be named. Indexed under "", it
		// would be what an unreadable uses resolves to.
		id := units[i].ID.Value()
		if _, repeated := r.units[id]; id != "" && !repeated {
			r.units[id] = &units[i]
		}
	}
	return r
}

// Declarations returns the authority declarations of the manifest. The lists
// are shared and must not be changed.
func (r *Reading) Declarations() governance.Declarations { return r.declarations }

// Checked returns the declarations after [governance.Check], which is what
// [governance.Evaluate] answers for.
func (r *Reading) Checked() governance.Checked { return r.checked }

func declarations(m *manifest.Manifest) governance.Declarations {
	d := governance.Declarations{Scale: scale(m.AuthorityLevelScale), Ceiling: ceiling(m.GrantCeiling)}
	unreadable := func(kind governance.RefKind, lost bool) {
		if lost {
			d.Unreadable = append(d.Unreadable, kind)
		}
	}
	lost := incomplete(m.Units)
	for i := range m.Units.Value() {
		u := &m.Units.Value()[i]
		lost = lost || u.ID.IsInvalid()
		d.Units = append(d.Units, governance.Entity{ID: u.ID.Value(), Level: level(u.AuthorityLevel)})
	}
	unreadable(governance.RefUnit, lost)
	lost = incomplete(m.TaskTypes)
	for _, t := range m.TaskTypes.Value() {
		lost = lost || t.ID.IsInvalid()
		d.TaskTypes = append(d.TaskTypes, governance.Entity{ID: t.ID.Value(), Level: level(t.AuthorityLevel), Ceiling: ceiling(t.GrantCeiling)})
	}
	unreadable(governance.RefTaskType, lost)
	lost = incomplete(m.Agents)
	for _, a := range m.Agents.Value() {
		lost = lost || a.ID.IsInvalid()
		d.Agents = append(d.Agents, governance.Entity{ID: a.ID.Value(), Level: level(a.AuthorityLevel)})
	}
	unreadable(governance.RefAgent, lost)
	return d
}

// incomplete reports whether a list is written and is not the list its author
// wrote: it is no list, or it lost an entry for its type.
func incomplete[T any](o manifest.Opt[T]) bool { return o.IsInvalid() || o.Dropped() > 0 }

// text gives a text field that a value is needed of. An unreadable one is
// declared with the empty text, which is no id, no level, no permission and
// no duration. The source text of the value is not used: for a mapping it is
// the word "mapping", which a scale or an id may be.
func text(o manifest.Opt[string]) governance.OptString {
	return governance.OptString{Value: o.Value(), Set: !o.IsAbsent()}
}

func level(o manifest.Opt[string]) governance.OptLevel {
	return governance.OptLevel{Name: o.Value(), Set: !o.IsAbsent()}
}

func scale(o manifest.Opt[[]string]) governance.Scale {
	if o.IsAbsent() {
		return governance.NewScale(nil)
	}
	levels := append([]string{}, o.Value()...)
	if o.Dropped() > 0 {
		// The order of the levels that are left is known and the place of
		// the lost one is not, so no level can be ranked.
		levels = append(levels, "")
	}
	return governance.NewScale(levels)
}

func ceiling(o manifest.Opt[manifest.GrantCeiling]) *governance.Ceiling {
	if o.IsAbsent() {
		return nil
	}
	block := o.Value()
	c := &governance.Ceiling{
		Mandatory:  block.MandatorySources.Value(),
		Unreadable: o.IsInvalid() || incomplete(block.Sources) || incomplete(block.MandatorySources),
	}
	for _, s := range block.Sources.Value() {
		c.Unreadable = c.Unreadable || s.ID.IsInvalid()
		c.Sources = append(c.Sources, governance.Source{
			ID: s.ID.Value(), Level: level(s.AuthorityLevel),
			UnitRef: text(s.UnitRef), TaskTypeRef: text(s.TaskTypeRef), AgentRef: text(s.AgentRef),
		})
	}
	return c
}

// ConfidenceThreshold returns the confidence_threshold of a task type for
// [governance.ConfidenceEscalates]. An unreadable one is not a number, so
// that every confidence is below it.
func ConfidenceThreshold(t *manifest.TaskType) governance.OptNumber {
	return number(t.ConfidenceThreshold)
}

func number(o manifest.Opt[float64]) governance.OptNumber {
	if o.IsInvalid() {
		return governance.Number(math.NaN())
	}
	return governance.OptNumber{Value: o.Value(), Set: o.IsSet()}
}

// Permission returns what the manifest declares for an action on a unit, for
// [governance.EffectivePermission]. The authority block of the unit replaces
// the root's as a whole (SPEC §3.8), also when it cannot be read.
func Permission(m *manifest.Manifest, u *manifest.Unit, action string) governance.OptString {
	block := u.Authority
	if block.IsAbsent() {
		block = m.Authority
	}
	if block.IsInvalid() {
		return governance.String("")
	}
	a := block.Value()
	switch action {
	case governance.ActionRead:
		return text(a.Read)
	case governance.ActionSummarize:
		return text(a.Summarize)
	case governance.ActionModify:
		return text(a.Modify)
	case governance.ActionShareExternally:
		return text(a.ShareExternally)
	case governance.ActionExecute:
		return text(a.Execute)
	}
	// A custom action is a field that the model does not know (SPEC §4.17).
	node := a.Extra[action]
	switch {
	case node == nil || node.IsNull():
		return governance.OptString{}
	case node.Kind != document.ScalarKind:
		return governance.String("")
	}
	return governance.String(node.Text)
}

// Unit returns a unit as the eligibility rules read it.
func Unit(u *manifest.Unit) governance.Unit {
	out := governance.Unit{ID: u.ID.Value(), Kind: u.Kind.Or(manifest.KindKnowledge), HasActionScope: u.ActionScope.IsSet()}
	if u.Kind.IsInvalid() {
		// Not knowledge, the kind of a unit that does not say: the author
		// said something, and a kind nobody knows is never eligible.
		out.Kind = ""
	}
	if v, ok := u.LoadEligible.Get(); ok {
		out.LoadEligible = governance.Bool(v)
	}
	return out
}

// everyDimension is what is unreadable of a block that is not a mapping.
func everyDimension() []governance.Dimension {
	return []governance.Dimension{governance.DimensionTools, governance.DimensionPaths, governance.DimensionCapabilities}
}

func tokens(tools, paths, capabilities manifest.Opt[[]string]) governance.Tokens {
	t := governance.Tokens{Tools: tools.Value(), Paths: paths.Value(), Capabilities: capabilities.Value()}
	for i, o := range []manifest.Opt[[]string]{tools, paths, capabilities} {
		if incomplete(o) {
			t.Unreadable = append(t.Unreadable, everyDimension()[i])
		}
	}
	return t
}

// Scope returns the action_scope of a unit, nil when it declares none. One
// that is not a mapping allows nothing, and all its deny lists are unreadable:
// a playbook's deny holds for every step, so it must not read as no deny.
func Scope(u *manifest.Unit) *governance.Scope {
	if u.ActionScope.IsAbsent() {
		return nil
	}
	if u.ActionScope.IsInvalid() {
		return &governance.Scope{Allow: governance.Tokens{Unreadable: everyDimension()}, Deny: governance.Tokens{Unreadable: everyDimension()}}
	}
	a := u.ActionScope.Value()
	deny := a.Deny.Value()
	s := &governance.Scope{
		Allow: tokens(a.Tools, a.Paths, a.Capabilities),
		Deny:  tokens(deny.Tools, deny.Paths, deny.Capabilities),
	}
	if a.Deny.IsInvalid() {
		s.Deny.Unreadable = everyDimension()
	}
	return s
}

// Spend returns the action_scope.spend of a unit for
// [governance.AdjudicatePurchase], nil when it declares none. An absent and
// an unreadable part both permit nothing.
func Spend(u *manifest.Unit) *governance.Spend {
	spend := u.ActionScope.Value().Spend
	if spend.IsAbsent() && !u.ActionScope.IsInvalid() {
		return nil
	}
	s := spend.Value()
	out := &governance.Spend{MaxSpend: number(s.MaxSpend), Currency: s.Currency.Value(), AllowedVendors: s.AllowedVendors.Value()}
	if incomplete(s.AllowedVendors) {
		// A list one entry over the limit allows no vendor. Losing an entry
		// must not bring it under the limit.
		out.AllowedVendors = nil
	}
	return out
}

// Steps returns the steps of a unit in declaration order. A list that is not
// one, or that lost an entry, ends in a step without an id, which makes the
// whole playbook unusable: what the lost step was to do, and which steps
// were to wait for it, is not known.
func Steps(u *manifest.Unit) []governance.StepDecl {
	var out []governance.StepDecl
	for _, s := range u.Steps.Value() {
		d := governance.StepDecl{
			ID: s.ID.Value(), Uses: text(s.Uses),
			// A step whose action cannot be read has none. That is stricter
			// than an inline step, which no allowlist bounds.
			Action:    s.Action.IsSet(),
			DependsOn: governance.OptList{Values: named(s.DependsOn), Set: !s.DependsOn.IsAbsent()},
			Level:     level(s.AuthorityLevel),
			// Declared, whatever it says: without one a step that ends
			// normally counts as done (SPEC.md:2028-2031).
			SuccessCondition: !s.SuccessCondition.IsAbsent(),
			OnFailure:        text(s.OnFailure), Timeout: text(s.Timeout),
			Escalation: named(s.Escalation),
		}
		out = append(out, d)
	}
	if incomplete(u.Steps) {
		out = append(out, governance.StepDecl{})
	}
	return out
}

// named returns the names in a list, and the empty name for what could not be
// read: a dependency on no step, a trigger outside the vocabulary.
func named[T ~[]string](o manifest.Opt[T]) []string {
	names := append([]string{}, o.Value()...)
	if incomplete(o) {
		names = append(names, "")
	}
	return names
}

// Playbook returns a unit and its steps for [governance.CheckPlaybook], with
// the units the steps name. Of several units with one id it takes the first;
// package governance refuses the step, because the id names no one unit.
func (r *Reading) Playbook(u *manifest.Unit) governance.Playbook {
	p := governance.Playbook{Unit: Unit(u), Scope: Scope(u), Steps: Steps(u), Targets: map[string]governance.StepTarget{}}
	for _, s := range p.Steps {
		target := r.units[s.Uses.Value]
		if target == nil {
			continue
		}
		t := governance.StepTarget{Unit: Unit(target), Scope: Scope(target), Composed: r.included[target]}
		if target.ActionScope.IsInvalid() {
			// CheckPlaybook takes a scope for a declared action_scope, which
			// makes a skill eligible. No scope refuses the unit and every
			// attempt.
			t.Scope = nil
		}
		p.Targets[s.Uses.Value] = t
	}
	return p
}
