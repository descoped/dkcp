package query

import (
	"fmt"
	"math"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/temporal"
)

// The trigger limits of SPEC §4.9. A trigger is cut to its first
// maxTriggerLength code points and triggers after the first maxTriggers are
// ignored: the recovery the specification asks of a parser (finding P8).
const (
	maxTriggers      = 20
	maxTriggerLength = 60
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
	warnings                     []diag.Diagnostic
}

// unit is one unit of the manifest with its request-independent facts.
type unit struct {
	src *manifest.Unit
	id  string
	// position is the index of the unit in the units list as written.
	position int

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
	// with, -1 when it is unknown. See ceilingRank.
	sensitivity int
	// requires is the capabilities the unit requires, as capability keys.
	// requiresInvalid is set when the field is written with a wrong type:
	// what it requires cannot be read, so no set of capabilities satisfies
	// it (rule R3).
	requires        []string
	requiresInvalid bool

	// validated and maxAge decide staleness. maxAgeSet is false when no
	// freshness policy gives a max_age_days, and the unit is then never
	// stale. maxAgeUnreadable is set when the policy in force, or its
	// max_age_days, is written with a wrong type: a unit with a validated
	// date is then stale, because nothing shows it is fresh (rule R3).
	validated        temporal.Bound
	validatedWritten bool
	maxAge           int
	maxAgeSet        bool
	maxAgeUnreadable bool

	// window is the effective validity window. neverActive is set when a
	// bound is written with a wrong type (rule R3).
	window      temporal.Window
	neverActive bool
	temporal    *Temporal
	// successor is the index of the superseded_by unit, -1 when there is
	// none, it does not exist, or the entry closes a cycle.
	successor int

	// cost is the token cost under a budget. costKnown is false when the
	// unit declares neither token_estimate nor size_bytes; the cost is
	// then 0.
	cost      int64
	costKnown bool
	// summary is the index of the summary unit, -1 when there is none or it
	// does not exist.
	summary int

	path          string
	tokenEstimate *int64
	summaryUnit   *string
}

// NewIndex prepares a manifest for queries. A nil manifest gives an Index
// whose every query is refused with the code manifest_missing.
//
// Two recoveries are applied here, each reported as a warning on every
// response: a unit without an id is skipped, because a result names a unit by
// its id; and a unit that repeats an earlier id is skipped, because the first
// wins (SPEC §7, finding P5). Neither is a unit of the manifest for a query:
// it is not scored, not returned and not listed as excluded.
func NewIndex(m *manifest.Manifest) *Index {
	ix := &Index{manifest: m}
	if m == nil {
		return ix
	}
	written := m.Units.Value()
	ix.units = make([]unit, 0, len(written))
	ix.byID = make(map[string]int, len(written))

	var noID, duplicate tally
	for i := range written {
		src := &written[i]
		id, ok := src.ID.Get()
		if !ok || id == "" {
			noID.add("", i, src)
			continue
		}
		if _, seen := ix.byID[id]; seen {
			duplicate.add(id, i, src)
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

	noID.warn(ix, CodeUnitIDMissing, "has no id and cannot be returned", "have no id and cannot be returned")
	duplicate.warn(ix, CodeDuplicateUnitID,
		"repeats the id of an earlier unit and is ignored; the first wins",
		"repeat the id of an earlier unit and are ignored; the first wins")
	cycle.warn(ix, CodeSupersededCycle,
		"closes a superseded_by cycle; that entry is ignored",
		"close a superseded_by cycle; those entries are ignored")
	return ix
}

// Len returns the number of units a query can return or exclude: the units
// of the manifest with an id, the first of each id.
func (ix *Index) Len() int { return len(ix.units) }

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

	triggers := src.Triggers.Value()
	if len(triggers) > maxTriggers {
		triggers = triggers[:maxTriggers]
	}
	u.triggers = make([]string, len(triggers))
	for i, trigger := range triggers {
		u.triggers[i] = Normalize(cutRunes(trigger, maxTriggerLength))
	}

	u.sensitivity = ceilingRank(m, src)

	if required, ok := src.RequiresCapabilities.Get(); ok {
		u.requires = make([]string, len(required))
		for i, c := range required {
			u.requires[i] = capabilityKey(c)
		}
	}
	u.requiresInvalid = src.RequiresCapabilities.IsInvalid()

	switch {
	case src.Validated.IsSet():
		// An unreadable date gives an invalid bound, which counts as stale.
		u.validated, _ = temporal.ParseBound(src.Validated.Value())
	case src.Validated.IsInvalid():
		// Written, but not as text: present and unreadable. The empty
		// string is not a date, so this is the invalid bound.
		u.validated, _ = temporal.ParseBound("")
	}
	u.validatedWritten = !src.Validated.IsAbsent()
	// The unit's policy replaces the root's as a whole (SPEC §3.7), also
	// when it cannot be read.
	policy := src.FreshnessPolicy
	if policy.IsAbsent() {
		policy = m.FreshnessPolicy
	}
	if block, ok := policy.Get(); ok {
		if days, ok := block.MaxAgeDays.Get(); ok {
			u.maxAge, u.maxAgeSet = clampInt(days), true
		}
		u.maxAgeUnreadable = block.MaxAgeDays.IsInvalid()
	} else {
		u.maxAgeUnreadable = policy.IsInvalid()
	}

	u.setTemporal(m, src)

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
			u.cost, u.costKnown = estimate, true
		} else if size, ok := hints.SizeBytes.Get(); ok && size >= 0 {
			// Four bytes to a token, rounded up (finding Q4).
			u.cost, u.costKnown = size/4, true
			if size%4 != 0 {
				u.cost++
			}
		}
	}
	return u
}

// setTemporal reads the effective temporal block: the unit's own fields, and
// the root's for those the unit does not set (SPEC §4.22).
//
// A bound written with a wrong type limits nothing that can be read, so the
// unit is never active (rule R3). The same holds when the block that should
// give the bound is written as something other than a mapping.
func (u *unit) setTemporal(m *manifest.Manifest, src *manifest.Unit) {
	own, root := src.Temporal, m.Temporal
	from, fromBad := temporalField(own, root, func(t *manifest.Temporal) manifest.Opt[string] { return t.ValidFrom })
	until, untilBad := temporalField(own, root, func(t *manifest.Temporal) manifest.Opt[string] { return t.ValidUntil })
	recorded, _ := temporalField(own, root, func(t *manifest.Temporal) manifest.Opt[string] { return t.RecordedAt })
	successor, _ := temporalField(own, root, func(t *manifest.Temporal) manifest.Opt[string] { return t.SupersededBy })

	block := Temporal{ValidFrom: from, ValidUntil: until, RecordedAt: recorded, SupersededBy: successor}
	if block != (Temporal{}) {
		u.temporal = &block
	}
	u.neverActive = fromBad || untilBad
	// A bound that cannot be parsed is invalid in the window, and such a
	// window is never active.
	u.window, _ = temporal.ParseWindow(from, until)
}

// temporalField returns one field of the effective temporal block, and
// whether what should give it cannot be read.
func temporalField(own, root manifest.Opt[manifest.Temporal], field func(*manifest.Temporal) manifest.Opt[string]) (value string, unreadable bool) {
	for _, block := range []manifest.Opt[manifest.Temporal]{own, root} {
		if block.IsInvalid() {
			return "", true
		}
		t, ok := block.Get()
		if !ok {
			continue
		}
		f := field(&t)
		if f.IsInvalid() {
			return "", true
		}
		if v, ok := f.Get(); ok {
			return v, false
		}
	}
	return "", false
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

// cutRunes returns the first n code points of text.
func cutRunes(text string, n int) string {
	if len(text) <= n {
		return text
	}
	count := 0
	for i := range text {
		if count == n {
			return text[:i]
		}
		count++
	}
	return text
}

// clampInt converts a count of days to int without overflow.
func clampInt(v int64) int {
	switch {
	case v > math.MaxInt32:
		return math.MaxInt32
	case v < math.MinInt32:
		return math.MinInt32
	}
	return int(v)
}

// unknownSensitivity is the rank of a sensitivity that is not declared, is
// written with a wrong type or is outside the vocabulary. Under a ceiling a
// unit of unknown sensitivity is left out (SPEC §4.12: undeclared is unknown,
// never public).
const unknownSensitivity = -1

// ceilingRank is the rank of the sensitivity that sensitivity_max is compared
// with. The request names no environment and no agent role, so no visibility
// condition can match and visibility.default stands for the block (SPEC
// §4.16, evaluation semantics). The order is that of SPEC §4.16, precedence:
//
//  1. visibility.default of the unit's own visibility block;
//  2. the unit's sensitivity and the sensitivity of its compliance block,
//     which SPEC §3.5 calls equivalent: when both are written, the higher;
//  3. visibility.default of the root block, when the unit has no visibility
//     block of its own, then the root compliance.sensitivity.
//
// Three choices follow rule R3, that a mistake in a field that limits must
// deny. A value that is written but is not a level (a wrong type, a word
// outside the vocabulary) makes the sensitivity unknown, and nothing lower
// in the order stands in for it. A unit that states its own sensitivity
// under a root visibility default gets the higher of the two, because the
// specification orders them both ways (the precedence list puts
// visibility.default first; every other root default yields to the unit).
// The levels of visibility conditions are not read at all: they apply in an
// environment the request does not name.
func ceilingRank(m *manifest.Manifest, src *manifest.Unit) int {
	if !src.Visibility.IsAbsent() {
		if rank, written := visibilityDefault(src.Visibility); written {
			return rank
		}
	}

	flat, flatWritten := level(src.Sensitivity)
	if !src.Compliance.IsAbsent() {
		block, ok := src.Compliance.Get()
		if !ok {
			return unknownSensitivity
		}
		if rank, written := level(block.Sensitivity); written {
			if flatWritten {
				rank = stricter(flat, rank)
			}
			flat, flatWritten = rank, true
		}
	}

	if src.Visibility.IsAbsent() {
		if root, written := visibilityDefault(m.Visibility); written {
			if flatWritten {
				return stricter(flat, root)
			}
			return root
		}
	}
	if flatWritten {
		return flat
	}
	if block, ok := m.Compliance.Get(); ok {
		if rank, written := level(block.Sensitivity); written {
			return rank
		}
	}
	return unknownSensitivity
}

// level reads one sensitivity field. written is false when the field is
// absent; a field that is written but is not a level has the unknown rank.
func level(field manifest.Opt[string]) (rank int, written bool) {
	if field.IsAbsent() {
		return 0, false
	}
	value, ok := field.Get()
	if !ok {
		return unknownSensitivity, true
	}
	return sensitivityRank(value), true
}

// visibilityDefault reads visibility.default of a block. A block of a wrong
// type counts as written and unknown: it was meant to limit.
func visibilityDefault(block manifest.Opt[manifest.Visibility]) (rank int, written bool) {
	if block.IsAbsent() {
		return 0, false
	}
	visibility, ok := block.Get()
	if !ok {
		return unknownSensitivity, true
	}
	return level(visibility.Default)
}

// stricter is the higher of two ranks, and unknown when either is unknown.
func stricter(a, b int) int {
	if a == unknownSensitivity || b == unknownSensitivity {
		return unknownSensitivity
	}
	return max(a, b)
}

// stale reports whether the unit is stale today (SPEC §15.7). A unit
// without a validated date is never stale, and neither is a unit under no
// freshness policy.
func (u *unit) stale(today temporal.Bound) bool {
	if u.maxAgeUnreadable {
		return u.validatedWritten
	}
	return u.maxAgeSet && temporal.Stale(u.validated, today, u.maxAge)
}
