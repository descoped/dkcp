package query

import (
	"fmt"
	"strings"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/manifest"
)

// fieldSet is a set of fields of a unit.
type fieldSet uint16

// The fields that a rule of the query reads and where something that cannot
// be read would otherwise be lost: the value the rule uses does not show it.
// What follows depends on what the field does (rule R3 of
// docs/spec-findings.md).
const (
	// pathField names what to load: the unit is never returned.
	pathField fieldSet = 1 << iota
	// requiresField limits: the unit fails every capability filter.
	requiresField
	// notForField limits when terms are given: a strict unit is left out,
	// and any other unit is returned with a warning (finding Q9).
	notForField
	// The other fields describe, or are booleans, which SPEC §2.1 says to
	// read as undeclared (SPEC.md:150). The unit is returned, and a warning
	// says that it might not have been.
	strictField
	deprecatedField
	scopeField
	kindField
	// successorField is temporal.superseded_by.
	successorField
	// dependsField is depends_on: the load order may lack a dependency.
	dependsField
	// windowField is a validity window that cannot be read. The unit is
	// never active, so only include_all_temporal returns it.
	windowField
)

// The remaining fields a filter reads need no entry, because the value that
// is used denies already:
//
//   - audience: only an entry that was read lets a unit through, so an entry
//     that is lost can only leave a unit out.
//   - format is compared with the text that was read, and a value that is
//     not text equals no format.
//   - sensitivity, compliance and visibility are unknown to every ceiling
//     (manifest.SensitivityForCeiling).
//   - validated is stale, and max_age_days is 0 days
//     (manifest.EffectiveFreshnessPolicy).
//
// A token_estimate that cannot be read is an estimate that is missing, for
// which the request has on_missing_estimate and the response a warning. The
// field access is not read: the request of SPEC §15.2 does not say what
// access the caller has.

func (f fieldSet) has(field fieldSet) bool { return f&field != 0 }

// unreadableFields returns the fields of the unit that hold something that
// cannot be read. The window is added by the caller, which parses it.
func unreadableFields(m *manifest.Manifest, src *manifest.Unit) fieldSet {
	var set fieldSet
	mark := func(field fieldSet, unreadable bool) {
		if unreadable {
			set |= field
		}
	}
	mark(pathField, src.Path.IsInvalid())
	mark(requiresField, incomplete(src.RequiresCapabilities))
	mark(notForField, incomplete(src.NotFor))
	mark(strictField, src.NotForStrict.IsInvalid())
	mark(deprecatedField, src.Deprecated.IsInvalid())
	mark(scopeField, src.Scope.IsInvalid())
	mark(kindField, src.Kind.IsInvalid())
	mark(dependsField, incomplete(src.DependsOn))
	// The root's superseded_by applies where the unit writes none.
	successor := src.Temporal.Value().SupersededBy
	if successor.IsAbsent() {
		successor = m.Temporal.Value().SupersededBy
	}
	mark(successorField, successor.IsInvalid())
	return set
}

// incomplete reports whether a list field is not the list its author wrote:
// the value is no list, or an entry was left out because it could not be
// read (manifest.Opt.Dropped).
func incomplete[T any](list manifest.Opt[[]T]) bool {
	return list.IsInvalid() || list.Dropped() > 0
}

// maxNamedUnits is the most units a warning names. A response has one
// warning for each kind of problem, so its size does not grow with the
// manifest; the count is always exact.
const maxNamedUnits = 10

// unitGroup is the units one warning is about.
type unitGroup struct {
	count int
	first *unit
	// source is the federated manifest of the first.
	source string
	names  []string
}

// add takes a unit; source is the id of its federated manifest, "" for a unit
// of the local one.
func (g *unitGroup) add(u *unit, source string) {
	if g.count == 0 {
		g.first, g.source = u, source
	}
	if g.count++; g.count <= maxNamedUnits {
		g.names = append(g.names, "'"+ref(source, diag.Clip(u.id, diag.MaxValueLength/2))+"'")
	}
}

// warning returns the warning for the group: the number of units, their ids
// and what the matter is. The path and the position are those of the first.
func (g *unitGroup) warning(code diag.Code, field, matter string) diag.Diagnostic {
	noun := "unit"
	if g.count > 1 {
		noun = fmt.Sprintf("%d units", g.count)
	}
	names := strings.Join(g.names, ", ")
	if more := g.count - len(g.names); more > 0 {
		names += fmt.Sprintf(" and %d more", more)
	}
	return diag.Diagnostic{
		Code:     code,
		Severity: diag.SeverityWarning,
		Message:  noun + " " + names + ": " + matter,
		Path:     fmt.Sprintf("units[%d].%s", g.first.position, field),
		Unit:     diag.Clip(g.first.id, diag.MaxValueLength),
		Line:     g.first.src.Line,
		Column:   g.first.src.Column,
		Source:   g.source,
	}
}

// resultWarnings returns the warnings about the units of the response: for
// each rule of this request, the units it could not judge because a field
// cannot be read or, for the budget, is missing. Only units that are returned
// count. For a unit that is left out the exclusion code is the answer.
//
// A summary that stands in for another unit is a returned unit for every rule
// but not_for: it carries the score and the caution of the unit it replaces
// (finding E7), so the warnings about not_for are about that unit as well.
//
// loaded is the units the load order was built from: the results and what
// they depend on.
func (ix *Index) resultWarnings(s *settings, state []candidate, selected []taken, loaded []int) []diag.Diagnostic {
	var out []diag.Diagnostic
	group := func(code diag.Code, field, matter string, units []int, concerns func(i int) bool) {
		var g unitGroup
		for _, i := range units {
			if concerns(i) {
				source := ""
				if ix.federated != nil {
					source = ix.federated.ids[ix.units[i].part]
				}
				g.add(&ix.units[i], source)
			}
		}
		if g.count > 0 {
			out = append(out, g.warning(code, field, matter))
		}
	}
	unreadable := func(field fieldSet) func(i int) bool {
		return func(i int) bool { return ix.units[i].cannotRead.has(field) }
	}
	// ranked is the units whose score and not_for the results carry; for a
	// substituted summary that is the unit it replaces.
	returned, ranked := make([]int, len(selected)), make([]int, len(selected))
	for n, t := range selected {
		returned[n], ranked[n] = t.unit, t.rankedAs
	}

	if len(s.terms) > 0 {
		// Where a readable entry matched, the unit is demoted already, and
		// no other entry would change that.
		open := func(i int) bool { return state[i].notFor < 0 && ix.units[i].cannotRead.has(notForField) }
		group(diag.NotForUnreadable, "not_for",
			"not_for or one of its entries cannot be read, so it is not known whether it matches the terms",
			ranked, open)
		group(diag.WrongType, "not_for_strict",
			"not_for_strict is not true or false and counts as not declared, so a match of not_for does not leave the unit out",
			ranked, func(i int) bool {
				return ix.units[i].cannotRead.has(strictField) && (state[i].notFor >= 0 || open(i))
			})
	}
	if s.budgetSet {
		// Not a field that cannot be read, but the same kind of gap: a rule
		// of the request that could not be applied to a unit it returned.
		group(diag.BudgetEstimateMissing, "hints.token_estimate",
			"the cost is not known and was counted as 0, so the results may cost more than the budget",
			returned, func(i int) bool { _, known := ix.units[i].cost(s); return !known })
	}
	if s.excludeDeprecated {
		group(diag.WrongType, "deprecated",
			"deprecated is not true or false and counts as not declared", returned, unreadable(deprecatedField))
	}
	if s.scope != "" {
		group(diag.WrongType, "scope", "scope cannot be read and counts as global", returned, unreadable(scopeField))
	}
	if s.kind != "" {
		group(diag.WrongType, "kind", "kind cannot be read and counts as knowledge", returned, unreadable(kindField))
	}
	if s.includeAllTemporal {
		group(diag.ValidityUnreadable, "temporal",
			"the validity window cannot be read; without include_all_temporal the unit is never returned",
			returned, unreadable(windowField))
	}
	group(diag.WrongType, "temporal.superseded_by",
		"superseded_by cannot be read, so it is not known whether another unit replaces this one",
		returned, unreadable(successorField))
	group(diag.WrongType, "depends_on",
		"depends_on or one of its entries cannot be read, so load_order may lack a dependency",
		loaded, unreadable(dependsField))
	return out
}

// unitsWarnings reports entries of the units list that are lost: the list
// or an entry of it cannot be read. Such an entry is in neither the results
// nor the excluded list.
func (ix *Index) unitsWarnings() {
	units := ix.manifest.Units
	message := "units cannot be read as a list of units; the query has no units"
	if !units.IsInvalid() {
		n := units.Dropped()
		if n == 0 {
			return
		}
		message = fmt.Sprintf("%d entries of units cannot be read and are neither results nor excluded", n)
		if n == 1 {
			message = "an entry of units cannot be read and is neither a result nor excluded"
		}
	}
	line, column := units.Pos()
	ix.warnings = append(ix.warnings, diag.Diagnostic{
		Code: diag.WrongType, Severity: diag.SeverityWarning, Message: message, Path: "units", Line: line, Column: column,
	})
}
