package manifest

import (
	"reflect"
	"strings"

	"github.com/descoped/dkcp/document"
)

// inherited remembers what a unit took from the root of its manifest when
// WithRootDefaults wrote the root defaults onto it, for the two values where
// it matters who stated them: a visibility block and a compliance
// sensitivity come before the unit's own sensitivity when the unit states
// them, and after it when they are defaults (SensitivityForCeiling). A
// manifest has no field for this.
//
// Each is the field itself and not a flag, so the mark lasts exactly as long
// as the value does: a unit whose visibility is replaced, by an override for
// example, no longer holds the field that is remembered here.
type inherited struct {
	visibility  Opt[Visibility]
	sensitivity Opt[string]
}

// inheritsVisibility reports whether the visibility block of the unit is a
// root default that WithRootDefaults wrote.
func (u *Unit) inheritsVisibility() bool {
	return !u.Visibility.IsAbsent() && u.Visibility == u.inherited.visibility
}

// inheritsSensitivity reports whether the sensitivity in the compliance
// block of the unit is a root default that WithRootDefaults wrote.
func (u *Unit) inheritsSensitivity() bool {
	level := u.Compliance.Value().Sensitivity
	return !level.IsAbsent() && level == u.inherited.sensitivity
}

// WithRootDefaults returns the unit with the root defaults of m written onto
// it. Every Effective method, and SensitivityForCeiling, then gives for it in
// a manifest without those defaults what it gives for u in m. It is for a
// package that moves a unit to another manifest, as composition does.
//
// A value that limits and cannot be read stays unreadable: it is written as
// it is, not as the restrictive value it is read as, because a consumer may
// have a stricter answer for it, as SensitivityForCeiling has.
//
// The defaults for content are always written. With source set, the blocks
// that describe the source that serves the manifest (auth, payment,
// rate_limits) are written too.
//
// The returned unit is right in memory. Written to a file it would lose the
// distinction between a root default and a value of its own for visibility
// and compliance.sensitivity.
func (m *Manifest) WithRootDefaults(u Unit, source bool) Unit {
	// Every default is read from the unit as written.
	w := u
	u.Language = m.EffectiveLanguage(&w)
	u.License = m.EffectiveLicense(&w)
	u.Indexing = firstWritten(w.Indexing, m.Indexing)
	u.FreshnessPolicy = firstWritten(w.FreshnessPolicy, m.FreshnessPolicy)
	u.Authority = firstWritten(w.Authority, m.Authority)
	if w.Visibility.IsAbsent() {
		u.Visibility, u.inherited.visibility = m.Visibility, m.Visibility
	}
	// The blocks below merge field by field. Discovery describes: where
	// neither side can be read there is nothing to write, and the unit keeps
	// what it has.
	if w.Discovery.IsSet() || m.Discovery.IsSet() {
		u.Discovery = w.Discovery.with(m.EffectiveDiscovery(&w))
	}
	// EffectiveTemporal keeps a bound that cannot be read as it is.
	if !w.Temporal.IsAbsent() || !m.Temporal.IsAbsent() {
		u.Temporal = w.Temporal.with(m.EffectiveTemporal(&w))
	}
	if !w.Delegation.IsAbsent() || !m.Delegation.IsAbsent() {
		u.Delegation = w.Delegation.with(mergeFields(spreadDelegation(w.Delegation), spreadDelegation(m.Delegation),
			"max_depth", "require_capability_attenuation", "require_delegation_proof", "audit_chain", "required"))
	}
	if !w.Compliance.IsAbsent() || !m.Compliance.IsAbsent() {
		own := spreadCompliance(w.Compliance)
		merged := mergeFields(own, spreadCompliance(m.Compliance), "sensitivity", "restrictions")
		if own.Value().Sensitivity.IsAbsent() {
			u.inherited.sensitivity = merged.Sensitivity
		}
		u.Compliance = w.Compliance.with(merged)
	}
	if source {
		u.Auth = m.EffectiveAuth(&w)
		u.Payment = m.EffectivePayment(&w)
		u.RateLimits = m.EffectiveRateLimits(&w)
	}
	return u
}

// firstWritten returns a when it was written, readable or not, and b
// otherwise. It is the rule for a limiting field that falls back to a root
// default.
func firstWritten[T any](a, b Opt[T]) Opt[T] {
	if a.IsAbsent() {
		return b
	}
	return a
}

// spreadDelegation returns a delegation block that is not a mapping as a
// block in which every constraint cannot be read, and the same for the
// human_in_the_loop block in it.
func spreadDelegation(o Opt[Delegation]) Opt[Delegation] {
	if o.IsInvalid() {
		line, column := o.Pos()
		block := Block{Line: line, Column: column}
		return o.with(Delegation{
			Block:                        block,
			MaxDepth:                     unreadable[int64](o),
			RequireCapabilityAttenuation: unreadable[bool](o),
			RequireDelegationProof:       unreadable[bool](o),
			AuditChain:                   unreadable[bool](o),
			HumanInTheLoop:               Some(HumanInTheLoop{Block: block, Required: unreadable[bool](o)}),
		})
	}
	d, ok := o.Get()
	if !ok || !d.HumanInTheLoop.IsInvalid() {
		return o
	}
	line, column := d.HumanInTheLoop.Pos()
	d.HumanInTheLoop = d.HumanInTheLoop.with(HumanInTheLoop{
		Block: Block{Line: line, Column: column}, Required: unreadable[bool](d.HumanInTheLoop)})
	return o.with(d)
}

// spreadCompliance returns a compliance block that is not a mapping as a
// block whose sensitivity and restrictions cannot be read.
func spreadCompliance(o Opt[Compliance]) Opt[Compliance] {
	if !o.IsInvalid() {
		return o
	}
	line, column := o.Pos()
	return o.with(Compliance{Block: Block{Line: line, Column: column}, Sensitivity: unreadable[string](o), Restrictions: unreadable[[]string](o)})
}

// UnreadableFields names the fields of the unit that were written and cannot
// be read in full: a value of the wrong type at any depth, a list that lost
// an entry, and in a field that limits, text outside the vocabulary of the
// field. The names are in the order of the model. Dates and digests are text
// here; the packages temporal and integrity read them.
func (u *Unit) UnreadableFields() []string {
	var out []string
	v := reflect.ValueOf(u).Elem()
	info := infoFor(v.Type())
	for _, name := range info.names {
		if !readInFull(v.Field(info.fields[name].index)) || !u.knownWords(name) {
			out = append(out, name)
		}
	}
	return out
}

// readInFull reports whether an Opt, and every Opt in its value, was read as
// it was written.
func readInFull(field reflect.Value) bool {
	opt, ok := field.Addr().Interface().(optional)
	if !ok || opt.absent() {
		return true
	}
	value, set := opt.get()
	if !set || opt.lost() > 0 {
		return false
	}
	switch value.Kind() {
	case reflect.Struct:
		return blockInFull(value)
	case reflect.Slice:
		if value.Type().Elem().Kind() == reflect.Struct {
			for i := range value.Len() {
				if !blockInFull(value.Index(i)) {
					return false
				}
			}
		}
	}
	return true
}

func blockInFull(block reflect.Value) bool {
	addressable := reflect.New(block.Type()).Elem()
	addressable.Set(block)
	info := infoFor(block.Type())
	for _, name := range info.names {
		if !readInFull(addressable.Field(info.fields[name].index)) {
			return false
		}
	}
	return true
}

// knownWords reports whether the text in a limiting field is in the
// vocabulary of the field.
func (u *Unit) knownWords(field string) bool {
	level := func(o Opt[string]) bool { return restrictText(o, isSensitivity, "") == o }
	switch field {
	case "access":
		return u.Access.IsAbsent() || u.EffectiveAccess() == u.Access.Value()
	case "sensitivity":
		return level(u.Sensitivity)
	case "compliance":
		return level(u.Compliance.Value().Sensitivity)
	case "authority":
		return knownPermissions(u.Authority)
	case "indexing":
		return restrictIndexing(u.Indexing) == u.Indexing
	case "freshness_policy":
		switch u.FreshnessPolicy.Value().OnStale.Or("warn") {
		case "warn", "degrade", "block":
		default:
			return false
		}
	case "visibility":
		v := u.Visibility.Value()
		if !level(v.Default) {
			return false
		}
		for _, condition := range v.Conditions.Value() {
			then := condition.Then.Value()
			if !level(then.Sensitivity) || !knownPermissions(then.Authority) {
				return false
			}
		}
	}
	return true
}

// knownPermissions reports whether every action of the block has a readable
// permission, custom actions included: they are the fields the model does
// not know (SPEC §4.17). An extension field, "x-" and a name, is no action
// and is never reported (SPEC §13).
func knownPermissions(o Opt[Authority]) bool {
	if restrictAuthority(o) != o {
		return false
	}
	for action, node := range o.Value().Extra {
		if strings.HasPrefix(action, "x-") {
			continue
		}
		if node == nil || node.Kind != document.ScalarKind || !isPermission(node.Text) {
			return false
		}
	}
	return true
}
