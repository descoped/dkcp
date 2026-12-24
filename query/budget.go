package query

// applyBudget is the budget step (SPEC §15.5, findings Q4 and Q5). It walks
// the whole sorted list of candidates and returns the units taken, in rank
// order.
//
// A unit is taken when its cost fits what is left. Otherwise its summary
// unit is taken in its place, when the request allows summaries and the
// summary is selectable and fits. Otherwise the unit is left out. The walk
// does not stop when the budget reaches 0, because a unit of cost 0 still
// fits.
//
// The remaining budget only ever decreases, and by the cost of a unit that
// fits, so the summed cost never exceeds the budget.
func (ix *Index) applyBudget(s *settings, state []candidate, order []int) []taken {
	selected := make([]taken, 0, len(order))
	inResults := make([]bool, len(ix.units))
	remaining := s.budget

	take := func(i, rankedAs int, cost int64) {
		remaining -= cost
		inResults[i] = true
		selected = append(selected, taken{unit: i, rankedAs: rankedAs})
	}

	for _, i := range order {
		if inResults[i] {
			// Already returned in place of the unit it summarises, at
			// that unit's rank. A unit is returned once.
			continue
		}
		u := &ix.units[i]
		cost, known := u.cost(s)
		if s.excludeNoCost && !known {
			state[i].excluded = ExcludedEstimateMissing
			continue
		}
		if cost <= remaining {
			take(i, i, cost)
			continue
		}
		state[i].excluded = ExcludedOverBudget
		if sum := u.summary; s.includeSummaries && sum >= 0 && ix.substitutable(s, state, sum) &&
			!inResults[sum] {
			if cost, _ := ix.units[sum].cost(s); cost <= remaining {
				take(sum, i, cost)
			}
		}
	}
	return selected
}

// substitutable reports whether a summary unit may stand in for the unit it
// summarises. A summary need not match the terms itself: it is returned for
// the unit it summarises. A filter, though, is never bypassed (rule R3): a
// summary that a predicate removed, that is superseded, or whose strict
// not_for matches the request or cannot be read is not returned through
// another unit either.
// Nor is a summary of unknown cost when the request excludes those.
func (ix *Index) substitutable(s *settings, state []candidate, sum int) bool {
	u := &ix.units[sum]
	switch state[sum].excluded {
	case "":
	case ExcludedNoMatch:
		// It was not judged by the not_for step, so it is judged here.
		if u.strict && (u.cannotRead.has(notForField) || s.notFor.firstMatch(u.notForNormal, s.terms) >= 0) {
			return false
		}
		// Nor does its code say that it is superseded.
		if state[sum].superseded {
			return false
		}
	default:
		return false
	}
	_, known := u.cost(s)
	return known || !s.excludeNoCost
}
