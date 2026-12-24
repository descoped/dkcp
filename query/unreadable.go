package query

import "github.com/descoped/dkcp/manifest"

// fieldSet is a set of fields of a unit.
type fieldSet uint8

// The fields a query reads, other than for matching text, where a value or
// an entry that cannot be read is not already part of the value the query
// uses. Each has a rule of its own:
//
//   - requiresField limits: the unit fails every capability filter.
//
// The other fields a filter reads need no entry here:
//
//   - audience admits: only an entry that was read lets a unit through, so
//     an entry that is lost can only leave a unit out.
//   - format is compared with the text that was read, and an unreadable one
//     equals no format.
//   - sensitivity, compliance and visibility are unknown to every ceiling
//     (manifest.SensitivityForCeiling).
//   - validated is stale and max_age_days is 0 days
//     (manifest.EffectiveFreshnessPolicy).
//   - access is not read: the request of SPEC §15.2 does not say what access
//     the caller has.
const (
	requiresField fieldSet = 1 << iota
)

func (f fieldSet) has(field fieldSet) bool { return f&field != 0 }

// unreadableFields returns the fields of the unit that hold something that
// cannot be read.
func unreadableFields(_ *manifest.Manifest, src *manifest.Unit) fieldSet {
	var set fieldSet
	mark := func(field fieldSet, unreadable bool) {
		if unreadable {
			set |= field
		}
	}
	mark(requiresField, incomplete(src.RequiresCapabilities))
	return set
}

// incomplete reports whether a list field is not the list its author wrote:
// the value is no list, or an entry was left out because it could not be
// read (manifest.Opt.Dropped).
func incomplete[T any](list manifest.Opt[[]T]) bool {
	return list.IsInvalid() || list.Dropped() > 0
}
