package manifest

import (
	"reflect"
	"slices"
	"strings"

	"github.com/descoped/dkcp/internal/textform"
)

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

// The limits the specification sets on the triggers of a unit (SPEC §4.9).
const (
	// MaxTriggers is the most triggers of a unit a consumer reads.
	MaxTriggers = 20
	// MaxTriggerLength is the longest trigger, in Unicode code points.
	MaxTriggerLength = 60
)

// EffectiveTriggers returns the triggers of the unit as a consumer reads
// them. u.Triggers holds the triggers as written, and validation reports
// each entry that is changed or left out here.
//
// The recovery is applied to the entries in the order they were written,
// and each step sees the result of the one before:
//
//  1. An entry is cut to its first MaxTriggerLength code points, never
//     inside a code point (SPEC §4.9: "truncate ... rather than rejecting").
//  2. An entry that is empty is left out. Empty means that it holds nothing
//     but white space, after the cut: a consumer that reads 60 characters
//     of white space has read no trigger.
//  3. An entry that equals an earlier one without regard to letter case is
//     left out, and the earlier spelling stays as written (SPEC §4.9:
//     "Trigger values are case-insensitive for matching"). Two entries are
//     equal when their TriggerKey is: the normal form a query term is
//     matched in, so entries that differ only in letter case, or only in
//     how an accented letter is encoded, are one. Entries that differ only
//     after the cut are one trigger to a consumer, so this comes after the
//     cut.
//  4. The first MaxTriggers entries that remain are the triggers of the
//     unit (SPEC §4.9: "ignore triggers beyond the 20th").
//
// The limit comes last on purpose. Counted on the list as written, an empty
// entry or a repeated one in the first twenty would push a real trigger out
// of the unit, and a list of twenty-one would lose its last trigger to an
// entry no consumer reads.
//
// The returned slice is shared with the model when nothing was changed, and
// must not be changed.
func (u *Unit) EffectiveTriggers() []string {
	written := u.Triggers.Value()
	out := make([]string, 0, min(len(written), MaxTriggers))
	seen := make(map[string]struct{}, cap(out))
	changed := false
	for _, trigger := range written {
		if len(out) == MaxTriggers {
			changed = true
			break
		}
		cut := cutCodePoints(trigger, MaxTriggerLength)
		key := triggerKey(cut)
		if _, repeated := seen[key]; repeated || key == "" {
			changed = true
			continue
		}
		seen[key] = struct{}{}
		changed = changed || len(cut) != len(trigger)
		out = append(out, cut)
	}
	if !changed {
		return written[:len(written):len(written)]
	}
	return out
}

// TextKey returns the form in which the core compares text without regard to
// letter case: Normalization Form C, simple case folding, Form C again
// (internal/textform, finding Q2). Two texts are the same to a reader who
// looks neither at letter case nor at how an accented letter is encoded
// exactly when their keys are equal. The text is not cut and white space is
// kept, so it is the key for text of any length, such as a not_for entry.
// For a trigger, which a consumer cuts, use TriggerKey.
func TextKey(text string) string { return textform.Normalize(text) }

// TriggerKey returns the form in which the triggers of a unit are compared
// with each other: the TextKey of the trigger cut to MaxTriggerLength code
// points. It is "" for an empty trigger,
// one that holds nothing but white space once it is cut. Two triggers with
// the same key are one trigger to a consumer. EffectiveTriggers and the
// validator both use it, so that what is reported is what is left out.
//
// The query matches a term against a trigger in the same normal form, from
// the same function. Two triggers with one key therefore match exactly the
// same terms, and two triggers with different keys can be told apart by a
// term: "OAuth2" equals "oauth2", "ſ" equals "s", and "é" written as one
// code point equals "é" written as "e" and a combining accent, while "ß"
// and "ss", and "İ" and "i", stay different.
//
// The cut is made on the trigger as written, before the normal form: SPEC
// §4.9 counts the characters of the value in the file.
func TriggerKey(trigger string) string {
	return triggerKey(cutCodePoints(trigger, MaxTriggerLength))
}

// triggerKey is TriggerKey for a trigger that is cut already. An entry of
// nothing but white space has the empty key; white space is the Unicode
// White_Space property (unicode.IsSpace), so U+00A0 and U+3000 count.
func triggerKey(cut string) string {
	if strings.TrimSpace(cut) == "" {
		return ""
	}
	return TextKey(cut)
}

// cutCodePoints returns the first n code points of s.
func cutCodePoints(s string, n int) string {
	// A string of n bytes or fewer has at most n code points.
	if len(s) <= n {
		return s
	}
	count := 0
	for i := range s {
		if count == n {
			return s[:i]
		}
		count++
	}
	return s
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
//
// A describing field that is invalid counts as not declared and takes the
// default. A limiting field that is written and cannot be read takes its
// most restrictive value instead, at the root and on a unit alike; see
// LimitingFields.

// EffectiveLanguage is the unit's language, or the root default.
func (m *Manifest) EffectiveLanguage(u *Unit) Opt[string] { return firstSet(u.Language, m.Language) }

// EffectiveLicense is the unit's license, or the root default. The whole
// value is replaced; the sub-fields are not merged.
func (m *Manifest) EffectiveLicense(u *Unit) Opt[License] { return firstSet(u.License, m.License) }

// EffectiveIndexing is the unit's indexing permissions, or the root default,
// replaced as a whole. Indexing limits: a value that is written and cannot
// be read (a wrong type, an unknown keyword, a deny list with an entry that
// is not a known permission) reads as the keyword none.
func (m *Manifest) EffectiveIndexing(u *Unit) Opt[Indexing] {
	if !u.Indexing.IsAbsent() {
		return restrictIndexing(u.Indexing)
	}
	return restrictIndexing(m.Indexing)
}

// EffectiveAuth is the unit's auth block, or the root block (SPEC §3.3).
func (m *Manifest) EffectiveAuth(u *Unit) Opt[Auth] { return firstSet(u.Auth, m.Auth) }

// EffectivePayment is the unit's payment block, or the root block. The unit
// block replaces the root block entirely (SPEC §4.14).
func (m *Manifest) EffectivePayment(u *Unit) Opt[Payment] { return firstSet(u.Payment, m.Payment) }

// EffectiveRateLimits is the unit's rate limits, or the root block. The
// specification says the unit overrides the root without saying how deep;
// the block is replaced as a whole, like payment. Rate limits are advisory
// (SPEC §4.15), so they are read as a describing field.
func (m *Manifest) EffectiveRateLimits(u *Unit) Opt[RateLimits] {
	return firstSet(u.RateLimits, m.RateLimits)
}

// EffectiveFreshnessPolicy is the unit's freshness policy, or the root
// block, replaced as a whole (SPEC §3.7).
//
// The policy limits what a filter on staleness returns. A max_age_days that
// is written and cannot be read, or a block that is not a mapping, reads as
// an age limit of 0 days, and the unit's unreadable policy does not fall
// back to the root's.
func (m *Manifest) EffectiveFreshnessPolicy(u *Unit) Opt[FreshnessPolicy] {
	if !u.FreshnessPolicy.IsAbsent() {
		return restrictFreshnessPolicy(u.FreshnessPolicy)
	}
	return restrictFreshnessPolicy(m.FreshnessPolicy)
}

// EffectiveVisibility is the unit's visibility block, or the root block,
// replaced as a whole (SPEC §3.8).
//
// Visibility limits. A default that is written and cannot be read, or a
// block that is not a mapping, reads as the default restricted, and the
// unit's unreadable block does not fall back to the root's. The conditions
// are as written. SensitivityForCeiling gives the sensitivity of a unit
// with the visibility default taken into account.
func (m *Manifest) EffectiveVisibility(u *Unit) Opt[Visibility] {
	if !u.Visibility.IsAbsent() {
		return restrictVisibility(u.Visibility)
	}
	return restrictVisibility(m.Visibility)
}

// EffectiveAuthority is the unit's authority block, or the root block,
// replaced as a whole: an action the unit block leaves out takes the safe
// default of the specification, not the root value (SPEC §3.8).
//
// Authority limits. A block that is written and is not a mapping reads as
// every action denied, and an action with a value that cannot be read reads
// as denied; neither falls back to the root block. Authority.Permission
// gives the permission of one action, defaults and custom actions included.
func (m *Manifest) EffectiveAuthority(u *Unit) Opt[Authority] {
	if !u.Authority.IsAbsent() {
		return restrictAuthority(u.Authority)
	}
	return restrictAuthority(m.Authority)
}

// EffectiveDiscovery is the unit's discovery block with every field it does
// not set taken from the root block (SPEC §3.9).
func (m *Manifest) EffectiveDiscovery(u *Unit) Discovery {
	return mergeFields(u.Discovery, m.Discovery)
}

// EffectiveTemporal is the unit's temporal block with every field it does
// not set taken from the root block (SPEC §4.22).
//
// valid_from and valid_until limit when the unit is active. A bound that is
// written on the unit and has the wrong type does not take the root value:
// it stays invalid in the result, and a consumer treats a unit with an
// invalid bound as never active. A temporal block that is written and is
// not a mapping, on the unit or at the root, reads as a block whose two
// bounds are invalid: what it was meant to limit cannot be known.
func (m *Manifest) EffectiveTemporal(u *Unit) Temporal {
	return mergeFields(restrictTemporal(u.Temporal), restrictTemporal(m.Temporal), "valid_from", "valid_until")
}

// EffectiveDelegation is the unit's delegation block with every field it
// does not write taken from the root block, at every level: a unit that
// sets human_in_the_loop.approval_mechanism keeps the root's
// human_in_the_loop.required. The specification lets a unit tighten the
// root constraints and does not say what an unwritten field means; falling
// back to the root keeps every root constraint in force.
//
// Delegation limits. A constraint that is written and cannot be read takes
// its strictest value (max_depth 0, a required flag true), and a block that
// is not a mapping reads as every constraint at its strictest.
func (m *Manifest) EffectiveDelegation(u *Unit) Delegation {
	return mergeFields(restrictDelegation(u.Delegation), restrictDelegation(m.Delegation))
}

// EffectiveCompliance is the unit's compliance block with every field it
// does not set taken from the root block (SPEC §3.5: "per-unit compliance
// values override root"). Two of its fields limit: a sensitivity that is
// written and cannot be read is restricted, and a list of restrictions that
// cannot be read in full is every restriction the specification defines. A
// block that is not a mapping reads as both.
func (m *Manifest) EffectiveCompliance(u *Unit) Compliance {
	return mergeFields(restrictCompliance(u.Compliance), restrictCompliance(m.Compliance))
}

// EffectiveSensitivity is the declared sensitivity of the unit before any
// visibility condition: the unit's own sensitivity, else the sensitivity of
// its effective compliance block (SPEC §4.16, precedence). It is not set
// when nothing declares one; undeclared means unknown, never public
// (SPEC §4.12).
//
// Sensitivity limits. A value that is written and cannot be read, of the
// wrong type or outside the vocabulary, reads as restricted. The
// specification says to ignore an unknown value (SPEC §4.12), which would
// let a misspelled "restricted" fall back to a lower root value.
//
// The result is the label to show and to gate a single unit on. It is not
// the value to compare with a ceiling ("nothing above internal"): for that
// use SensitivityForCeiling, which reads the visibility block first and
// gives an unreadable value as unknown, above every ceiling. Under a
// ceiling of restricted the label restricted would let the unit through,
// although nobody could read its level.
func (m *Manifest) EffectiveSensitivity(u *Unit) Opt[string] {
	if !u.Sensitivity.IsAbsent() {
		return restrictText(u.Sensitivity, isSensitivity, SensitivityRestricted)
	}
	return m.EffectiveCompliance(u).Sensitivity
}

// mergeFields returns the unit block with each field that is not set taken
// from the root block, at every level of nesting. The position and the
// unknown fields are the unit block's when it was written, the root block's
// otherwise.
//
// A field that is written with a value of the wrong type takes the root
// value, and stays invalid when the root has none. A field named in
// keepInvalid, at any level, inherits only when it is absent: written with a
// value of the wrong type, it always stays invalid in the result.
func mergeFields[T any](unit, root Opt[T], keepInvalid ...string) T {
	u, uok := unit.Get()
	r, rok := root.Get()
	switch {
	case !uok:
		return r
	case !rok:
		return u
	}
	mergeStruct(reflect.ValueOf(&u).Elem(), reflect.ValueOf(&r).Elem(), keepInvalid)
	return u
}

// mergeStruct fills the fields of the unit block uv from the root block rv.
// Both are addressable copies, so nothing the model shares is changed.
func mergeStruct(uv, rv reflect.Value, keepInvalid []string) {
	info := infoFor(uv.Type())
	for _, name := range info.names {
		i := info.fields[name].index
		unitField, ok := uv.Field(i).Addr().Interface().(optional)
		if !ok {
			continue
		}
		unitValue, set := unitField.get()
		if !set {
			// Where the root has nothing to give, a value that cannot be read
			// stays as it is: turned into an absent one, nobody could tell
			// that something was written.
			inherits := !rv.Field(i).Addr().Interface().(optional).absent() && !slices.Contains(keepInvalid, name)
			if unitField.absent() || inherits {
				uv.Field(i).Set(rv.Field(i))
			}
			continue
		}
		// A nested block is merged the same way; replacing it as a whole
		// would drop the root fields the unit block does not write.
		rootValue, rootSet := rv.Field(i).Addr().Interface().(optional).get()
		if !rootSet || !isPlainBlock(unitValue.Type()) {
			continue
		}
		merged := reflect.New(unitValue.Type()).Elem()
		merged.Set(unitValue)
		from := reflect.New(rootValue.Type()).Elem()
		from.Set(rootValue)
		mergeStruct(merged, from, keepInvalid)
		unitField.replace(merged)
	}
}

// isPlainBlock reports whether t models a mapping with no shape of its own:
// a struct that embeds Block and is not written in a short form too.
func isPlainBlock(t reflect.Type) bool {
	if t.Kind() != reflect.Struct || infoFor(t).block < 0 {
		return false
	}
	_, shaped := reflect.New(t).Interface().(nodeDecoder)
	return !shaped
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
// wins, and a later unit with the same id is not part of the graph. A unit
// with no id, or an empty one, is not part of it either. Only canonical ids
// are references; an alias is not (SPEC §4.2a).
//
// DependencyEdge.Unit is an index into m.Units.Value(), the list as written.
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
		// A lookup of an id that is not in the index gives 0, which is a
		// valid position, so the id is checked first.
		id, ok := units[start].ID.Get()
		if first, indexed := index[id]; !ok || !indexed || first != start || state[start] != unvisited {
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
