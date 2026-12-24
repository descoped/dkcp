package query

// loadOrder returns ids, the ids of the results in rank order, in an order
// in which every unit comes after the units it depends on.
//
// A dependency counts when it is direct and when it runs through units that
// are not among the results. The order is a depth-first walk from each
// result in rank order, so it is the rank order wherever the dependencies
// allow, and it is the same on every run. The graph has no cycle: the
// manifest package drops the entry that would close one.
//
// The walk keeps its own stack and visits a unit once, so its cost is the
// size of the part of the graph that the results reach. It also returns the
// indexes of the units of that part, in the order they would be loaded.
func (ix *Index) loadOrder(ids []string) (out []string, reached []int) {
	out = make([]string, 0, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	wanted := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		wanted[id] = struct{}{}
	}
	visited := make(map[string]struct{}, len(ids))
	type frame struct {
		id   string
		next int
	}
	var stack []frame
	for _, start := range ids {
		if _, seen := visited[start]; seen {
			continue
		}
		visited[start] = struct{}{}
		stack = append(stack[:0], frame{id: start})
		for len(stack) > 0 {
			top := &stack[len(stack)-1]
			deps := ix.deps[top.id]
			if top.next < len(deps) {
				dep := deps[top.next]
				top.next++
				if _, seen := visited[dep]; !seen {
					visited[dep] = struct{}{}
					stack = append(stack, frame{id: dep})
				}
				continue
			}
			if _, ok := wanted[top.id]; ok {
				out = append(out, top.id)
			}
			reached = append(reached, ix.byID[top.id])
			stack = stack[:len(stack)-1]
		}
	}
	return out, reached
}
