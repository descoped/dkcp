package query

// loadOrder returns the results, given as units in rank order, in an order in
// which every unit comes after the units it depends on.
//
// A dependency counts when it is direct and when it runs through units that
// are not among the results. The order is a depth-first walk from each
// result in rank order, so it is the rank order wherever the dependencies
// allow, and it is the same on every run. The graph has no cycle: the
// manifest package drops the entry that would close one. A dependency is on a
// unit of the same manifest.
//
// The walk keeps its own stack and visits a unit once, so its cost is the
// size of the part of the graph that the results reach. It also returns the
// units of that part, in the order they would be loaded.
func (ix *Index) loadOrder(results []int) (out []string, reached []int) {
	out = make([]string, 0, len(results))
	if len(results) == 0 {
		return out, nil
	}
	wanted := make(map[int]struct{}, len(results))
	for _, i := range results {
		wanted[i] = struct{}{}
	}
	visited := make(map[int]struct{}, len(results))
	type frame struct{ unit, next int }
	var stack []frame
	for _, start := range results {
		if _, seen := visited[start]; seen {
			continue
		}
		visited[start] = struct{}{}
		stack = append(stack[:0], frame{unit: start})
		for len(stack) > 0 {
			top := &stack[len(stack)-1]
			own, offset := ix.partOf(top.unit)
			deps := own.deps[ix.units[top.unit].id]
			if top.next < len(deps) {
				dep, known := own.byID[deps[top.next]]
				top.next++
				if !known {
					continue
				}
				dep += offset
				if _, seen := visited[dep]; !seen {
					visited[dep] = struct{}{}
					stack = append(stack, frame{unit: dep})
				}
				continue
			}
			if _, ok := wanted[top.unit]; ok {
				out = append(out, ix.refOf(top.unit))
			}
			reached = append(reached, top.unit)
			stack = stack[:len(stack)-1]
		}
	}
	return out, reached
}
