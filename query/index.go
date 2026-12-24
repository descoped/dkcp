package query

import (
	"fmt"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/temporal"
)

// Index is a manifest prepared for queries: the text of every unit in normal
// form, and everything about a unit that does not depend on the request.
// Building it costs one pass over the manifest; a caller that answers many
// queries over one manifest builds it once.
//
// An Index is read-only after NewIndex and safe for concurrent use. It keeps
// a reference to the manifest, which must not change while the Index is in
// use.
type Index struct {
	manifest *manifest.Manifest
	units    []unit
	byID     map[string]int
	// deps is the depends_on graph after the recovery of the manifest
	// package: no dangling entry, no cycle.
	deps map[string][]string
	// rootNotFor is the manifest's own not_for, as written and in normal
	// form.
	rootNotFor, rootNotForNormal []string
	// rootNotForUnreadable is set when that not_for or one of its entries
	// cannot be read.
	rootNotForUnreadable bool
	warnings             []diag.Diagnostic
	// federated is set on the index of NewFederatedIndex. Of the fields
	// above, only manifest and units are then set: the units are those of
	// all the manifests, and the rest is in the part of each manifest.
	federated *federated
}

// unit is one unit of the manifest with its request-independent facts.
type unit struct {
	src *manifest.Unit
	id  string
	// position is the index of the unit in the units list as written.
	position int
	// part is the index of the manifest of the unit in federated.parts.
	part int

	// The matched text, in normal form.
	idNormal, pathNormal, intentNormal string
	triggers, aliasesNormal            []string
	notFor, notForNormal               []string
	aliases                            []string
	strict                             bool

	audience            []string
	scope, kind, format string
	deprecated          bool
	// sensitivity is the rank of the sensitivity a ceiling is compared
	// with, -1 when it is unknown (manifest.SensitivityForCeiling).
	sensitivity int
	// requires is the capabilities the unit requires, as capability keys.
	// When the field or one of its entries cannot be read, what the unit
	// requires is not known, and no set of capabilities satisfies it
	// (cannotRead has requiresField, rule R3).
	requires []string
	// cannotRead is the set of fields the query reads and that are written
	// with something in them that cannot be read.
	cannotRead fieldSet

	// validated and maxAge decide staleness. maxAgeSet is false when no
	// freshness policy gives a max_age_days, and the unit is then never
	// stale. A policy that cannot be read is an age limit of 0 days
	// (manifest.EffectiveFreshnessPolicy).
	validated temporal.Bound
	maxAge    int64
	maxAgeSet bool

	// window is the effective validity window. An end that is written
	// and cannot be read is invalid in it, and the unit is then never
	// active (rule R3).
	window   temporal.Window
	temporal *Temporal
	// successor is the index of the superseded_by unit, -1 when there is
	// none, it does not exist, or the entry closes a cycle.
	successor int

	// estimate is hints.token_estimate, and sizeCost the cost worked out
	// from hints.size_bytes. Each is noCost when the unit does not declare
	// it. The method cost says which of them a request counts.
	estimate, sizeCost int64
	// summary is the index of the summary unit, -1 when there is none or it
	// does not exist.
	summary int

	path          string
	tokenEstimate *int64
	summaryUnit   *string
}

// noCost marks a cost that the unit does not declare. A declared cost is
// never negative.
const noCost = -1

// cost is what the unit costs under the budget of the request: its
// token_estimate; without one the cost of its size_bytes, when the request
// asks for that; and otherwise 0, with known false.
func (u *unit) cost(s *settings) (tokens int64, known bool) {
	if u.estimate != noCost {
		return u.estimate, true
	}
	if s.costFromSize && u.sizeCost != noCost {
		return u.sizeCost, true
	}
	return 0, false
}

// NewIndex prepares a manifest for queries. A nil manifest gives an Index
// whose every query is refused with the code manifest_missing.
//
// Two recoveries are applied here, each reported as a warning on every
// response: a unit without an id is skipped, because a result names a unit by
// its id; and a unit that repeats an earlier id is skipped, because the first
// wins (SPEC §7, finding P5). Neither is a unit of the manifest for a query:
// it is not scored, not returned and not listed as excluded. An entry of the
// units list that is no mapping is lost before that, in package manifest; its
// loss is reported with the warning wrong_type.
func NewIndex(m *manifest.Manifest) *Index {
	ix := &Index{manifest: m}
	if m == nil {
		return ix
	}
	// The units of a query are the consumer view of the model, which leaves
	// out a later unit that repeats an id, less the units without an id.
	// The walk over the list as written finds where each one stands in the
	// file, for the warnings.
	written, effective := m.Units.Value(), m.EffectiveUnits()
	ix.units = make([]unit, 0, len(effective))
	ix.byID = make(map[string]int, len(effective))

	var noID, duplicate tally
	next := 0
	for i := range written {
		src := &written[i]
		id, ok := src.ID.Get()
		if next == len(effective) || !sameUnit(src, &effective[next]) {
			duplicate.add(id, i, src)
			continue
		}
		next++
		if !ok || id == "" {
			noID.add("", i, src)
			continue
		}
		ix.byID[id] = len(ix.units)
		ix.units = append(ix.units, newUnit(m, src, id, i))
	}

	// References between units are resolved once every id is known. Only a
	// canonical id is a reference; an alias is not (SPEC §4.2a).
	for i := range ix.units {
		u := &ix.units[i]
		u.summary, u.successor = -1, -1
		if u.summaryUnit != nil {
			if target, ok := ix.byID[*u.summaryUnit]; ok {
				u.summary = target
			}
		}
		if u.temporal != nil && u.temporal.SupersededBy != "" {
			if target, ok := ix.byID[u.temporal.SupersededBy]; ok {
				u.successor = target
			}
		}
	}
	var cycle tally
	ix.dropSupersessionCycles(&cycle)

	ix.deps = m.Dependencies().Kept
	ix.rootNotFor = m.NotFor.Value()
	ix.rootNotForNormal = normalizeAll(ix.rootNotFor)
	ix.rootNotForUnreadable = incomplete(m.NotFor)

	noID.warn(ix, CodeUnitIDMissing, "has no id and cannot be returned", "have no id and cannot be returned")
	duplicate.warn(ix, CodeDuplicateUnitID,
		"repeats the id of an earlier unit and is ignored; the first wins",
		"repeat the id of an earlier unit and are ignored; the first wins")
	cycle.warn(ix, CodeSupersededCycle,
		"closes a superseded_by cycle; that entry is ignored",
		"close a superseded_by cycle; those entries are ignored")
	ix.unitsWarnings()
	return ix
}

// Len returns the number of units a query can return or exclude: the units
// of the manifest with an id, the first of each id, and those of the
// federated manifests. It is 0 for a nil Index, which Run refuses.
func (ix *Index) Len() int {
	if ix == nil {
		return 0
	}
	return len(ix.units)
}

// tally collects the units one warning is about. A response carries one
// warning for each kind of problem, with the count and the first unit, so the
// number of warnings does not grow with the manifest.
type tally struct {
	count       int
	id          string
	index       int
	line, colmn int
}

func (t *tally) add(id string, index int, src *manifest.Unit) {
	if t.count == 0 {
		t.id, t.index, t.line, t.colmn = id, index, src.Line, src.Column
	}
	t.count++
}

func (t *tally) warn(ix *Index, code, one, many string) {
	if t.count == 0 {
		return
	}
	path := fmt.Sprintf("units[%d]", t.index)
	message := fmt.Sprintf("%s %s", path, one)
	if t.count > 1 {
		message = fmt.Sprintf("%d units %s; the first is %s", t.count, many, path)
	}
	ix.warnings = append(ix.warnings, diag.Diagnostic{
		Code:     diag.Code(code),
		Severity: diag.SeverityWarning,
		Message:  message,
		Path:     path,
		Unit:     diag.Clip(t.id, diag.MaxValueLength),
		Line:     t.line,
		Column:   t.colmn,
	})
}

func newUnit(m *manifest.Manifest, src *manifest.Unit, id string, position int) unit {
	u := unit{
		src:        src,
		id:         id,
		position:   position,
		idNormal:   Normalize(id),
		path:       src.Path.Value(),
		audience:   src.Audience.Value(),
		scope:      src.ScopeOrDefault(),
		kind:       src.KindOrDefault(),
		format:     src.Format.Value(),
		deprecated: src.IsDeprecated(),
		strict:     src.IsNotForStrict(),
		aliases:    src.Aliases.Value(),
		notFor:     src.NotFor.Value(),
	}
	u.pathNormal = Normalize(u.path)
	u.intentNormal = Normalize(src.Intent.Value())
	u.aliasesNormal = normalizeAll(u.aliases)
	u.notForNormal = normalizeAll(u.notFor)

	// The triggers after the recovery of SPEC §4.9: the first 20, each cut
	// to 60 code points.
	u.triggers = normalizeAll(src.EffectiveTriggers())

	u.sensitivity = -1
	if level, known := m.SensitivityForCeiling(src); known {
		u.sensitivity, _ = manifest.SensitivityRank(level)
	}

	if required, ok := src.RequiresCapabilities.Get(); ok {
		u.requires = make([]string, len(required))
		for i, c := range required {
			u.requires[i] = capabilityKey(c)
		}
	}
	u.cannotRead = unreadableFields(m, src)

	// A date that is written and cannot be read, the empty string and a
	// value that is not text included, is an invalid bound, which counts
	// as stale.
	u.validated, _ = temporal.ParseField(src.Validated)
	if policy, ok := m.EffectiveFreshnessPolicy(src).Get(); ok {
		if days, ok := policy.MaxAgeDays.Get(); ok {
			u.maxAge, u.maxAgeSet = days, true
		}
	}

	u.setTemporal(m, src)

	u.estimate, u.sizeCost = noCost, noCost
	if hints, ok := src.Hints.Get(); ok {
		if estimate, ok := hints.TokenEstimate.Get(); ok {
			u.tokenEstimate = &estimate
		}
		if summary, ok := hints.SummaryUnit.Get(); ok && summary != "" {
			u.summaryUnit = &summary
		}
		// A negative figure is not a cost. It is read as not declared, so
		// that it can never add to a budget.
		if estimate, ok := hints.TokenEstimate.Get(); ok && estimate >= 0 {
			u.estimate = estimate
		}
		if size, ok := hints.SizeBytes.Get(); ok && size >= 0 {
			// Four bytes to a token, rounded up (finding Q4).
			u.sizeCost = size / 4
			if size%4 != 0 {
				u.sizeCost++
			}
		}
	}
	return u
}

// setTemporal reads the effective temporal block: the unit's own fields, and
// the root's for those the unit does not set (SPEC §4.22).
//
// A bound that is written and cannot be read stays invalid in the model, as
// does every bound of a block that is not a mapping, and the unit is then
// never active (rule R3, manifest.LimitingFields).
func (u *unit) setTemporal(m *manifest.Manifest, src *manifest.Unit) {
	effective := m.EffectiveTemporal(src)
	block := Temporal{
		ValidFrom:    effective.ValidFrom.Value(),
		ValidUntil:   effective.ValidUntil.Value(),
		RecordedAt:   effective.RecordedAt.Value(),
		SupersededBy: effective.SupersededBy.Value(),
	}
	if block != (Temporal{}) {
		u.temporal = &block
	}
	// A bound that cannot be read is invalid in the window, and such a
	// window is never active: text that is not a date, the empty string,
	// and a value that is not text.
	var err error
	if u.window, err = temporal.ParseWindow(effective.ValidFrom, effective.ValidUntil); err != nil {
		u.cannotRead |= windowField
	}
}

// sameUnit reports whether a unit of the list as written is the given unit
// of the consumer view. The view keeps the order and leaves out only later
// units that repeat an id, so a unit that is not the next one of the view
// is one of those. The source position tells two units apart; a manifest
// built in code has none, and there the id does, because a unit that was
// left out has the id of an earlier unit and never that of the next one.
func sameUnit(written, kept *manifest.Unit) bool {
	if written.Line != kept.Line || written.Column != kept.Column {
		return false
	}
	a, aok := written.ID.Get()
	b, bok := kept.ID.Get()
	return a == b && aok == bok
}

// dropSupersessionCycles removes the superseded_by entry that closes a
// cycle. A cycle is a manifest error (SPEC §4.22), and a consumer still has
// to answer: with the cycle left in, every unit on it has a successor and
// all of them would be left out. The walk is the one the manifest package
// uses for depends_on: units in declaration order, and the entry that leads
// back to a unit on the current path is the one dropped.
func (ix *Index) dropSupersessionCycles(cycle *tally) {
	const (
		unvisited = iota
		onPath
		done
	)
	state := make([]uint8, len(ix.units))
	var path []int
	for start := range ix.units {
		if state[start] != unvisited {
			continue
		}
		path = path[:0]
		for at := start; ; {
			state[at] = onPath
			path = append(path, at)
			next := ix.units[at].successor
			if next < 0 || state[next] == done {
				break
			}
			if state[next] == onPath {
				cycle.add(ix.units[at].id, ix.units[at].position, ix.units[at].src)
				ix.units[at].successor = -1
				break
			}
			at = next
		}
		for _, i := range path {
			state[i] = done
		}
	}
}

func normalizeAll(texts []string) []string {
	if len(texts) == 0 {
		return nil
	}
	out := make([]string, len(texts))
	for i, text := range texts {
		out[i] = Normalize(text)
	}
	return out
}

// stale reports whether the unit is stale today (SPEC §15.7). A unit
// without a validated date is never stale, and neither is a unit under no
// freshness policy. A validated date that cannot be read is stale.
func (u *unit) stale(today temporal.Bound) bool {
	return u.maxAgeSet && temporal.Stale(u.validated, today, u.maxAge)
}
