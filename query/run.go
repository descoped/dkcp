package query

import (
	"cmp"
	"slices"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/temporal"
)

// Run answers one query over a manifest. It is NewIndex followed by
// Index.Run; a caller with many queries over one manifest keeps the Index.
//
// Run never panics and never reads a clock, a file or the network. A request
// that cannot be answered gives a Response with Error set and nothing else.
func Run(m *manifest.Manifest, req Request) Response {
	return NewIndex(m).Run(req)
}

// Run answers one query. See the package documentation for the pipeline.
func (ix *Index) Run(req Request) Response {
	return ix.run(req)
}

// The bits of a set of match reasons, in the sorted order of their names.
const (
	bitAlias = 1 << iota
	bitID
	bitIntent
	bitPath
	bitSemantic
	bitTrigger
)

var reasonNames = [...]string{ReasonAlias, ReasonID, ReasonIntent, ReasonPath, ReasonSemantic, ReasonTrigger}

// candidate is the state of one unit during a query.
type candidate struct {
	// excluded is the code of the step that removed the unit, "" while it
	// is a candidate.
	excluded string
	score    int
	reasons  uint8
	// alias is the index of the matched alias, -1 when none matched.
	alias int
	// notFor is the index of the first not_for entry that matched, -1 when
	// none did.
	notFor int
	// superseded is set when the unit has a selectable successor, whether
	// or not an earlier step left the unit out under another code.
	superseded bool
	// lexicalRank is the place in the lexical ranking of the hybrid scorer. It
	// is 0 without a place, and under every other scorer.
	lexicalRank int
}

// taken is one result of the budget step: the unit that is returned, and
// the unit whose rank, score and reasons it carries. The two differ when a
// summary was substituted.
type taken struct {
	unit, rankedAs int
}

func (ix *Index) run(req Request) Response {
	if ix == nil || ix.manifest == nil {
		return refuse(newError(CodeManifestMissing, "there is no manifest to query"))
	}
	s, err := req.check()
	if err != nil {
		return refuse(err)
	}
	if ix.federated != nil && !s.declared {
		return ix.federated.parts[0].run(req)
	}

	// The evaluation dates. Staleness is always judged today; the validity
	// window on as_of, which is today unless the request says otherwise.
	today := temporal.Day(req.Now)
	asOf := today
	if req.AsOf != "" {
		parsed, perr := temporal.ParseBound(req.AsOf)
		if perr != nil {
			return refuse(newError(CodeAsOfInvalid,
				"as_of must be a date (YYYY-MM-DD) or an RFC 3339 datetime with an offset"))
		}
		// The conflict is a "non-default as_of" with include_all_temporal
		// (SPEC.md:4085, clause C16 at :4765), and the default is the
		// current date (:4084, :4451). Only today's date is the default.
		// An instant of today is not: it can leave out a unit that the
		// whole day keeps, so include_all_temporal would ignore a
		// parameter that changes the answer, which :4465 forbids. The
		// wording at :4463, "a date other than today", does not say what
		// an as_of with a time is (finding Q7).
		isToday := parsed.IsDate() && parsed.String() == today.String()
		if s.includeAllTemporal && !isToday {
			return refuse(newError(CodeTemporalQueryConflict,
				"include_all_temporal cannot be combined with an as_of other than today"))
		}
		asOf = parsed
	}

	var fused *fusion // nil but for the hybrid scorer
	if s.scorer == ScorerHybrid {
		if fused, err = ix.newFusion(req.Semantic); err != nil {
			return refuse(err)
		}
	}

	state := make([]candidate, len(ix.units))

	// Step 1, predicates. Each looks at one unit only, so their order
	// cannot change which units pass; it decides only which code a unit
	// that fails two of them gets.
	for i := range ix.units {
		state[i] = candidate{alias: -1, notFor: -1}
		state[i].excluded = ix.units[i].failsPredicate(s, today, asOf)
	}

	// Step 2, score. With terms given, a unit that scores 0 is left out. Under
	// the hybrid scorer a unit stays that is similar enough to the question; the
	// steps below judge it as any other.
	if len(s.terms) > 0 {
		for i := range ix.units {
			c := &state[i]
			if c.excluded != "" {
				continue
			}
			c.score, c.reasons, c.alias = ix.units[i].score(s.terms, s.wholeWord)
			if c.score == 0 && !fused.similar(i) {
				c.excluded = ExcludedNoMatch
			}
		}
	}

	// Step 3, not_for. A strict unit is left out; any other is demoted and
	// carries a caution. The baseline scorer matches an entry by substring,
	// as SPEC.md:4372-4373 says; the guarded scorer by whole words, which
	// is not the text of the specification (finding Q9).
	if len(s.terms) > 0 {
		for i := range ix.units {
			c := &state[i]
			if c.excluded != "" {
				continue
			}
			c.notFor = s.notFor.firstMatch(ix.units[i].notForNormal, s.terms)
			if c.notFor < 0 {
				// What cannot be read may be the entry that matches. For a
				// strict unit a match excludes, so the unit is left out;
				// any other gets a warning (resultWarnings).
				if u := &ix.units[i]; u.strict && u.cannotRead.has(notForField) {
					c.excluded = ExcludedNotForUnreadable
				}
				continue
			}
			if ix.units[i].strict {
				c.excluded = ExcludedNotForStrict
				continue
			}
			if c.score > 0 {
				c.score = max(1, c.score/2)
			}
		}
	}

	// Step 4, supersession. A unit is left out when its successor is
	// selectable, which depends on the successor's validity window and
	// audience only (see selectable). Whether the successor matched a term,
	// and whether it is itself superseded, does not count, so the place of
	// this step in the order decides only which code a unit gets that
	// another step leaves out as well.
	if !s.includeAllTemporal {
		for i := range ix.units {
			next := ix.units[i].successor
			if next < 0 || !ix.units[next].selectable(s, asOf) {
				continue
			}
			state[i].superseded = true
			if state[i].excluded == "" {
				state[i].excluded = ExcludedSuperseded
			}
		}
	}

	// Step 5, sort (see compareCandidates). The stable sort keeps the
	// declaration order of equal units. The hybrid scorer first replaces the
	// scores by those of the two rankings.
	if fused != nil {
		fused.fuse(state)
	}
	order := make([]int, 0, len(ix.units))
	for i := range ix.units {
		if state[i].excluded == "" {
			order = append(order, i)
		}
	}
	slices.SortStableFunc(order, func(a, b int) int { return compareCandidates(&state[a], &state[b]) })

	// Step 6, budget.
	selected := make([]taken, 0, len(order))
	if s.budgetSet {
		selected = ix.applyBudget(s, state, order)
	} else {
		for _, i := range order {
			selected = append(selected, taken{unit: i, rankedAs: i})
		}
	}

	// Step 7, cap. A unit below the limit gets the code "limit", unless it
	// was only there as a substitute and had been left out before: then the
	// earlier code stands, as the code of the first step that removed it.
	if s.limit > 0 && len(selected) > s.limit {
		for _, t := range selected[s.limit:] {
			if state[t.unit].excluded == "" {
				state[t.unit].excluded = ExcludedLimit
			}
		}
		selected = selected[:s.limit]
	}
	returned := make([]bool, len(ix.units))
	for _, t := range selected {
		returned[t.unit] = true
	}

	resp := Response{Scoring: s.scorer}
	if fused != nil {
		resp.Semantic = &SemanticUse{MinSimilarity: fused.min, WithoutSimilarity: fused.missing}
	}
	if s.budgetSet {
		// The figures describe the results as returned, after the cap.
		var used int64
		exact := true
		for _, t := range selected {
			cost, known := ix.units[t.unit].cost(s)
			used += cost
			exact = exact && known
		}
		resp.BudgetExact, resp.BudgetUsed = &exact, &used
	}

	resp.Results = make([]Result, len(selected))
	units := make([]int, len(selected))
	for n, t := range selected {
		resp.Results[n] = ix.result(s, state, t)
		if fused != nil {
			resp.Results[n].Ranks = fused.ranks[t.rankedAs].clone()
		}
		units[n] = t.unit
	}
	resp.Excluded = make([]Exclusion, 0, len(ix.units)-len(selected))
	for i := range ix.units {
		if !returned[i] {
			resp.Excluded = append(resp.Excluded, Exclusion{
				UnitID: ix.units[i].id, Code: state[i].excluded, SourceManifest: ix.sourceOf(i),
			})
		}
	}

	// Step 8, load order.
	var loaded []int
	resp.LoadOrder, loaded = ix.loadOrder(units)

	resp.Warnings = append(ix.responseWarnings(s), ix.resultWarnings(s, state, selected, loaded)...)
	return resp
}

// compareCandidates is the order of the results: score, highest first; at equal
// score a unit without a caution before a unit with one. Equal hybrid scores,
// such as those of a unit that is first by its words and second by similarity
// and of one that is second and first, go by the words: that is the ranking the
// specification describes.
func compareCandidates(a, b *candidate) int {
	if order := cmp.Compare(b.score, a.score); order != 0 {
		return order
	}
	if (a.notFor < 0) != (b.notFor < 0) {
		if a.notFor < 0 {
			return -1
		}
		return 1
	}
	if (a.lexicalRank == 0) != (b.lexicalRank == 0) {
		return cmp.Compare(b.lexicalRank, a.lexicalRank)
	}
	return cmp.Compare(a.lexicalRank, b.lexicalRank)
}

// refuse returns the response of a request that is not answered.
func refuse(err *Error) Response {
	return Response{Error: err}
}

// failsPredicate returns the exclusion code of the first predicate the unit
// fails, or "" when it passes all of them.
func (u *unit) failsPredicate(s *settings, today, asOf temporal.Bound) string {
	if u.cannotRead.has(pathField) {
		return ExcludedPathInvalid
	}
	if s.audience != "" && !manifest.HasAudience(u.audience, s.audience) {
		return ExcludedAudience
	}
	if s.scope != "" && u.scope != s.scope {
		return ExcludedScope
	}
	if s.kind != "" && u.kind != s.kind {
		return ExcludedKind
	}
	if s.format != "" && u.format != s.format {
		return ExcludedFormat
	}
	if s.excludeDeprecated && u.deprecated {
		return ExcludedDeprecated
	}
	if s.ceiling >= 0 {
		if u.sensitivity < 0 {
			return ExcludedSensitivityUnknown
		}
		if u.sensitivity > s.ceiling {
			return ExcludedSensitivity
		}
	}
	if s.capabilities != nil {
		if u.cannotRead.has(requiresField) {
			return ExcludedCapabilities
		}
		for _, c := range u.requires {
			if _, has := s.capabilities[c]; !has {
				return ExcludedCapabilities
			}
		}
	}
	if s.excludeStale && u.stale(today) {
		return ExcludedStale
	}
	if !s.includeAllTemporal && !u.window.ActiveOn(asOf) {
		return ExcludedOutsideValidity
	}
	return ""
}

// selectable reports whether the unit, as the successor that another unit
// names in superseded_by, takes that unit's place. The words are those of
// SPEC §4.22: a unit "whose declared superseded_by successor is itself
// selectable (active as of the evaluation date and audience/access-eligible)
// SHOULD NOT be selected" (SPEC.md:3563-3566).
//
// So the test is the successor's validity window at the evaluation instant
// and the audience filter of the request, and nothing else. The request of
// SPEC §15.2 has no field that says what access the caller has, so there is
// no access filter to apply. The score of the successor does not count, nor
// does any other filter: a successor that matches no term, is deprecated, is
// above the sensitivity ceiling or needs a capability the agent lacks still
// supersedes, and the query then returns neither unit. Nor does it count
// that the successor is itself superseded: in a chain every unit but the
// last selectable one is left out.
func (u *unit) selectable(s *settings, asOf temporal.Bound) bool {
	if s.audience != "" && !manifest.HasAudience(u.audience, s.audience) {
		return false
	}
	return u.window.ActiveOn(asOf)
}

// score applies the table of SPEC §15.4 to one unit: for each term, 5 points
// when any trigger contains it, 3 when the intent does, and 1 when the id,
// the path or an alias does. Each award is given once per term, however many
// triggers or aliases contain the term, so a term gives at most 9 points.
// It also returns the index of the first alias that contains a term, or -1.
//
// wholeWord is nil for the baseline scorer. For the guarded scorer it marks
// the terms that match a field only as whole words.
func (u *unit) score(terms []string, wholeWord []bool) (score int, reasons uint8, alias int) {
	alias = -1
	for n, term := range terms {
		whole := wholeWord != nil && wholeWord[n]
		for _, trigger := range u.triggers {
			if matches(trigger, term, whole) {
				score += 5
				reasons |= bitTrigger
				break
			}
		}
		if matches(u.intentNormal, term, whole) {
			score += 3
			reasons |= bitIntent
		}
		named := false
		if matches(u.idNormal, term, whole) {
			named = true
			reasons |= bitID
		}
		if matches(u.pathNormal, term, whole) {
			named = true
			reasons |= bitPath
		}
		for i, a := range u.aliasesNormal {
			if matches(a, term, whole) {
				named = true
				reasons |= bitAlias
				if alias < 0 || i < alias {
					alias = i
				}
				break
			}
		}
		if named {
			score++
		}
	}
	return score, reasons, alias
}

// matches is the comparison of the scorers: field contains term, as a
// substring, or as whole words when whole is set. It is a direct call on
// purpose: the baseline scorer runs it for every term and field of every
// unit.
func matches(field, term string, whole bool) bool {
	if whole {
		return containsWord(field, term)
	}
	return contains(field, term)
}

// result builds the result for one taken unit.
func (ix *Index) result(s *settings, state []candidate, t taken) Result {
	u := &ix.units[t.unit]
	ranked := &state[t.rankedAs]
	r := Result{
		UnitID:        u.id,
		Score:         ranked.score,
		Path:          u.path,
		TokenEstimate: clone(u.tokenEstimate),
		SummaryUnit:   clone(u.summaryUnit),
		MatchReason:   make([]string, 0, len(reasonNames)),

		SourceManifest: ix.sourceOf(t.unit),
	}
	for bit, name := range reasonNames {
		if ranked.reasons&(1<<bit) != 0 {
			r.MatchReason = append(r.MatchReason, name)
		}
	}
	if entry := ranked.notFor; entry >= 0 {
		r.Caution = caution(ix.units[t.rankedAs].notFor[entry])
	}
	if about := ix.sourceCaution(t.unit); about != "" {
		if r.Caution != "" {
			r.Caution += "; "
		}
		r.Caution += about
	}
	if t.unit != t.rankedAs {
		// A substitute carries the score, the reasons and the caution of
		// the unit it replaces: they say why this place in the ranking
		// was earned. An alias of that unit is not an alias of this one.
		r.SubstitutedFor = ix.units[t.rankedAs].id
	} else if ranked.alias >= 0 {
		r.MatchedAlias = u.aliases[ranked.alias]
	}
	if s.includeAllTemporal {
		r.Temporal = clone(u.temporal)
	}
	return r
}

// clone copies what a pointer of the index points to. A response shares no
// memory with the Index, so a caller may change a response while other
// goroutines query the same Index.
func clone[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// caution is the annotation of a soft not_for match, in the form of the
// example at SPEC.md:4394: the entry as written, in single quotes.
func caution(entry string) string {
	return "not_for match: '" + entry + "'"
}

// responseWarnings returns the warnings of a response that do not depend on
// the results: those of the index, those of the request, and the advisory
// match of the manifest's own not_for.
func (ix *Index) responseWarnings(s *settings) []diag.Diagnostic {
	out := make([]diag.Diagnostic, 0, len(ix.warnings)+2)
	if f := ix.federated; f != nil {
		for n, part := range f.parts {
			for _, d := range append(append([]diag.Diagnostic(nil), part.warnings...), part.notForWarning(s)...) {
				d.Source = f.ids[n]
				out = append(out, d)
			}
		}
		return append(out, f.missingWarning()...)
	}
	out = append(out, ix.warnings...)
	if s.declared {
		out = append(out, diag.Diagnostic{
			Code: diag.FederationScopeLocal, Severity: diag.SeverityWarning,
			Message: "federation_scope: declared is answered as local; this engine queries one manifest",
		})
	}
	return append(out, ix.notForWarning(s)...)
}

// notForWarning is the advisory match of the manifest's own not_for, or the
// warning that it cannot be judged.
func (ix *Index) notForWarning(s *settings) []diag.Diagnostic {
	var out []diag.Diagnostic
	if entry := s.notFor.firstMatch(ix.rootNotForNormal, s.terms); entry >= 0 {
		line, column := ix.manifest.NotFor.Pos()
		out = append(out, diag.Diagnostic{
			Code:     diag.ManifestNotForMatch,
			Severity: diag.SeverityWarning,
			Message: "the manifest says it is not for '" + diag.Clip(ix.rootNotFor[entry], diag.MaxValueLength) +
				"'; another manifest may be the place to search",
			Path:   "not_for",
			Line:   line,
			Column: column,
		})
	} else if ix.rootNotForUnreadable && len(s.terms) > 0 {
		line, column := ix.manifest.NotFor.Pos()
		out = append(out, diag.Diagnostic{
			Code:     diag.NotForUnreadable,
			Severity: diag.SeverityWarning,
			Message: "the manifest's own not_for or one of its entries cannot be read, " +
				"so it is not known whether it matches the terms",
			Path:   "not_for",
			Line:   line,
			Column: column,
		})
	}
	return out
}
