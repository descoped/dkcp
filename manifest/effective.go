package manifest

import "reflect"

// The values of the closed vocabularies that have a default or an order.
const (
	KindKnowledge  = "knowledge"
	KindSchema     = "schema"
	KindService    = "service"
	KindPolicy     = "policy"
	KindExecutable = "executable"
	KindSkill      = "skill"
	KindPlaybook   = "playbook"

	ScopeGlobal  = "global"
	ScopeProject = "project"
	ScopeModule  = "module"

	AccessPublic        = "public"
	AccessAuthenticated = "authenticated"
	AccessRestricted    = "restricted"
)

// KindOrDefault returns the kind of the unit: the written value, known or
// not, or "knowledge" when none was written (SPEC §4.3a).
func (u *Unit) KindOrDefault() string { return u.Kind.Or(KindKnowledge) }

// ScopeOrDefault returns the scope of the unit, or "global" when none was
// written (SPEC §8).
func (u *Unit) ScopeOrDefault() string { return u.Scope.Or(ScopeGlobal) }

// AccessOrDefault returns the access level of the unit, or "public" when
// none was written (SPEC §4.11).
func (u *Unit) AccessOrDefault() string { return u.Access.Or(AccessPublic) }

// EffectiveAccess returns the access level a consumer applies: public,
// authenticated or restricted. The field limits access, so a value that is
// not understood is read as the most restrictive level, restricted: a value
// outside the vocabulary (finding P3), and also a value of the wrong type,
// which for any other field would count as not declared. Only a unit that
// writes nothing is public. AccessOrDefault gives the text as written.
func (u *Unit) EffectiveAccess() string {
	if u.Access.IsInvalid() {
		return AccessRestricted
	}
	switch access := u.AccessOrDefault(); access {
	case AccessPublic, AccessAuthenticated:
		return access
	}
	return AccessRestricted
}

// IsDeprecated reports whether the unit is marked deprecated. A value that
// is not a boolean counts as not declared, so false.
func (u *Unit) IsDeprecated() bool { return u.Deprecated.Or(false) }

// IsNotForStrict reports whether a not_for match must exclude the unit.
func (u *Unit) IsNotForStrict() bool { return u.NotForStrict.Or(false) }

// IsLoadEligible reports whether the unit carries an eligibility grant: its
// kind is skill or playbook and load_eligible is true. Any other kind, an
// unknown kind included, is never eligible (SPEC §4.3c).
func (u *Unit) IsLoadEligible() bool {
	kind := u.KindOrDefault()
	return (kind == KindSkill || kind == KindPlaybook) && u.LoadEligible.Or(false)
}

// The methods below give the value of a unit field once the root default is
// applied. Each follows the merge the specification states for that field.
// A unit field that is invalid counts as not declared and takes the default.

// EffectiveLanguage is the unit's language, or the root default.
func (m *Manifest) EffectiveLanguage(u *Unit) Opt[string] { return firstSet(u.Language, m.Language) }

// EffectiveLicense is the unit's license, or the root default. The whole
// value is replaced; the sub-fields are not merged.
func (m *Manifest) EffectiveLicense(u *Unit) Opt[License] { return firstSet(u.License, m.License) }

// EffectiveIndexing is the unit's indexing permissions, or the root default,
// replaced as a whole.
func (m *Manifest) EffectiveIndexing(u *Unit) Opt[Indexing] {
	return firstSet(u.Indexing, m.Indexing)
}

// EffectiveAuth is the unit's auth block, or the root block (SPEC §3.3).
func (m *Manifest) EffectiveAuth(u *Unit) Opt[Auth] { return firstSet(u.Auth, m.Auth) }

// EffectivePayment is the unit's payment block, or the root block. The unit
// block replaces the root block entirely (SPEC §4.14).
func (m *Manifest) EffectivePayment(u *Unit) Opt[Payment] { return firstSet(u.Payment, m.Payment) }

// EffectiveRateLimits is the unit's rate limits, or the root block. The
// specification says the unit overrides the root without saying how deep;
// the block is replaced as a whole, like payment.
func (m *Manifest) EffectiveRateLimits(u *Unit) Opt[RateLimits] {
	return firstSet(u.RateLimits, m.RateLimits)
}

// EffectiveFreshnessPolicy is the unit's freshness policy, or the root
// block, replaced as a whole (SPEC §3.7).
func (m *Manifest) EffectiveFreshnessPolicy(u *Unit) Opt[FreshnessPolicy] {
	return firstSet(u.FreshnessPolicy, m.FreshnessPolicy)
}

// EffectiveVisibility is the unit's visibility block, or the root block,
// replaced as a whole (SPEC §3.8).
func (m *Manifest) EffectiveVisibility(u *Unit) Opt[Visibility] {
	return firstSet(u.Visibility, m.Visibility)
}

// EffectiveAuthority is the unit's authority block, or the root block,
// replaced as a whole: an action the unit block leaves out takes the safe
// default of the specification, not the root value (SPEC §3.8).
func (m *Manifest) EffectiveAuthority(u *Unit) Opt[Authority] {
	return firstSet(u.Authority, m.Authority)
}

// EffectiveDiscovery is the unit's discovery block with every field it does
// not set taken from the root block (SPEC §3.9).
func (m *Manifest) EffectiveDiscovery(u *Unit) Discovery {
	return mergeFields(u.Discovery, m.Discovery)
}

// EffectiveTemporal is the unit's temporal block with every field it does
// not set taken from the root block (SPEC §4.22).
func (m *Manifest) EffectiveTemporal(u *Unit) Temporal {
	return mergeFields(u.Temporal, m.Temporal)
}

// EffectiveDelegation is the unit's delegation block with every field it
// does not set taken from the root block. The specification lets a unit
// tighten the root constraints and does not say what an unset field means;
// falling back to the root keeps every root constraint in force.
func (m *Manifest) EffectiveDelegation(u *Unit) Delegation {
	return mergeFields(u.Delegation, m.Delegation)
}

// EffectiveCompliance is the unit's compliance block with every field it
// does not set taken from the root block (SPEC §3.5: "per-unit compliance
// values override root").
func (m *Manifest) EffectiveCompliance(u *Unit) Compliance {
	return mergeFields(u.Compliance, m.Compliance)
}

// EffectiveSensitivity is the declared sensitivity of the unit before any
// visibility condition: the unit's own sensitivity, else the sensitivity of
// its effective compliance block (SPEC §4.16, precedence). It is not set
// when nothing declares one; undeclared means unknown, never public
// (SPEC §4.12).
func (m *Manifest) EffectiveSensitivity(u *Unit) Opt[string] {
	if u.Sensitivity.IsSet() {
		return u.Sensitivity
	}
	return m.EffectiveCompliance(u).Sensitivity
}

// mergeFields returns the unit block with each field that is not set taken
// from the root block. The position and the unknown fields are the unit
// block's when it was written, the root block's otherwise.
func mergeFields[T any](unit, root Opt[T]) T {
	u, uok := unit.Get()
	r, rok := root.Get()
	switch {
	case !uok:
		return r
	case !rok:
		return u
	}
	uv := reflect.ValueOf(&u).Elem()
	rv := reflect.ValueOf(&r).Elem()
	info := infoFor(uv.Type())
	for _, name := range info.names {
		i := info.fields[name].index
		field, ok := uv.Field(i).Addr().Interface().(optional)
		if !ok {
			continue
		}
		if _, set := field.get(); !set {
			uv.Field(i).Set(rv.Field(i))
		}
	}
	return u
}

// DependencyEdge is one depends_on entry: unit From depends on unit To.
type DependencyEdge struct {
	From, To string
	// Unit and Index locate the entry: units[Unit].depends_on[Index].
	Unit, Index int
}

// DependencyGraph is the depends_on graph of a manifest after the recovery
// the specification defines: an entry that names no declared unit is
// ignored, and an entry that would close a cycle is dropped (SPEC §4.7).
type DependencyGraph struct {
	// Kept maps a unit id to the ids it depends on, in the order written.
	// The graph it describes has no cycle.
	Kept map[string][]string
	// Dangling lists the entries that name no declared unit.
	Dangling []DependencyEdge
	// Dropped lists the entries that were dropped to break a cycle.
	Dropped []DependencyEdge
}

// Dependencies builds the depends_on graph. Which entry closes a cycle
// depends on the order of the walk, and the specification gives none, so
// the order is fixed here: units in declaration order, the entries of each
// unit in list order, depth first. The entry that leads back to a unit on
// the current path is the one dropped. For a duplicate id the first unit
// wins. Only canonical ids are references; an alias is not (SPEC §4.2a).
func (m *Manifest) Dependencies() DependencyGraph {
	units := m.Units.Value()
	index := make(map[string]int, len(units))
	for i := range units {
		if id, ok := units[i].ID.Get(); ok && id != "" {
			if _, seen := index[id]; !seen {
				index[id] = i
			}
		}
	}
	g := DependencyGraph{Kept: make(map[string][]string, len(index))}

	const (
		unvisited = iota
		onPath
		done
	)
	state := make([]uint8, len(units))
	// The walk keeps its own stack, so a long dependency chain cannot
	// exhaust the goroutine stack.
	type frame struct{ unit, next int }
	for start := range units {
		id, ok := units[start].ID.Get()
		if !ok || index[id] != start || state[start] != unvisited {
			continue
		}
		stack := []frame{{unit: start}}
		state[start] = onPath
		for len(stack) > 0 {
			top := &stack[len(stack)-1]
			from := units[top.unit].ID.Value()
			deps := units[top.unit].DependsOn.Value()
			if top.next >= len(deps) {
				state[top.unit] = done
				stack = stack[:len(stack)-1]
				continue
			}
			to := deps[top.next]
			edge := DependencyEdge{From: from, To: to, Unit: top.unit, Index: top.next}
			top.next++
			target, known := index[to]
			switch {
			case !known:
				g.Dangling = append(g.Dangling, edge)
			case state[target] == onPath:
				g.Dropped = append(g.Dropped, edge)
			default:
				g.Kept[from] = append(g.Kept[from], to)
				if state[target] == unvisited {
					state[target] = onPath
					stack = append(stack, frame{unit: target})
				}
			}
		}
	}
	return g
}
