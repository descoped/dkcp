package governance

import (
	"container/heap"
	"slices"
	"strings"
)

// OptList is a list field that may be absent. The zero value is absent. An
// absent list and a declared empty list are different values: for
// depends_on the first means "the step before" and the second "nothing"
// (SPEC.md:2010-2011).
type OptList struct {
	Values []string
	Set    bool
}

// List returns a declared list field. List() is a declared empty list.
func List(values ...string) OptList { return OptList{Values: values, Set: true} }

// OnFailure is what a playbook does when a step has failed (SPEC.md:1981).
type OnFailure string

// The on_failure vocabulary.
const (
	// OnFailureAbort halts the whole run, not only the steps that depend
	// on the failed one (SPEC.md:2042-2044). It is the default.
	OnFailureAbort OnFailure = "abort"
	// OnFailureContinue lets the run go on with the steps that do not
	// depend on the failed one. It does not let a dependent step run
	// (SPEC.md:2037-2039).
	OnFailureContinue OnFailure = "continue"
	// OnFailureEscalate suspends the failed step and raises a grant
	// request. A granted request enacts the step again; a denied or expired
	// one is an abort (SPEC.md:2049-2050).
	OnFailureEscalate OnFailure = "escalate"
)

// ParseOnFailure reads an on_failure field. An absent field is abort, the
// default. A value outside the vocabulary is read as abort too, the most
// restrictive of the three, and reported as false: the field limits what a
// run may do after a failure, so a value that is not understood must not
// read as the freest one.
func ParseOnFailure(v OptString) (OnFailure, bool) {
	switch {
	case !v.Set:
		return OnFailureAbort, true
	case v.Value == string(OnFailureAbort), v.Value == string(OnFailureContinue), v.Value == string(OnFailureEscalate):
		return OnFailure(v.Value), true
	}
	return OnFailureAbort, false
}

// StepDecl is one entry of a playbook's steps, as the manifest declares it
// (SPEC.md:1972-1982).
type StepDecl struct {
	// ID is the step's id.
	ID string
	// Uses is the id of the unit the step enacts.
	Uses OptString
	// Action is true when the step declares action, an inline description.
	Action bool
	// DependsOn is the step's depends_on. Absent means the step before it
	// in declaration order.
	DependsOn OptList
	// Level is the step's authority_level, a ceiling.
	Level OptLevel
	// Escalation is the step's escalation triggers. A bare string in the
	// manifest is a list of one (SPEC.md:1979).
	Escalation []string
	// SuccessCondition is true when the step declares success_condition.
	SuccessCondition bool
	// OnFailure is the step's on_failure.
	OnFailure OptString
	// Timeout is the step's timeout, an ISO 8601 duration.
	Timeout OptString
}

// Inline reports whether the step is an inline step: it declares action and
// no uses. A step that declares both enacts the unit; its action is a
// description.
func (s StepDecl) Inline() bool { return s.Action && !s.Uses.Set }

// StepDiagnostic is a finding on a playbook's steps.
type StepDiagnostic struct {
	// Diagnostic holds the code and the severity. Subject is the step's
	// id, "" for a finding on the list as a whole.
	Diagnostic
	// Index is the step's position in the list, -1 for a finding on the
	// list as a whole. Two steps can have the same id; the position tells
	// them apart.
	Index int
	// Ref is the value the finding is about: the step named in depends_on,
	// the unknown on_failure value, the trigger, the timeout.
	Ref string
}

// StepGraph is the depends_on graph of one playbook, checked.
//
// The zero value is the graph of a playbook with no steps, which is not
// usable.
type StepGraph struct {
	ids        []string
	index      map[string]int
	deps       [][]int // direct dependencies, after the default
	dependents [][]int
	failure    []OnFailure
	condition  []bool
	order      []int
	problem    Code
	diags      []StepDiagnostic
	cycles     [][]string
	// ops is a test hook: when it is set, the walks over the graph add the
	// steps and edges they visit to it, so that a test can bound the work
	// without a clock. It is nil outside tests.
	ops *int
}

// count adds k visits to the operation counter of a test.
func count(ops *int, k int) {
	if ops != nil {
		*ops += k
	}
}

// NewStepGraph builds and checks the depends_on graph of a playbook's steps
// (SPEC.md:2008-2016 and the conformance list at 2078-2081).
//
// The dependencies of a step are the steps its depends_on names. A step
// with no depends_on depends on the step before it in declaration order,
// and the first step on nothing. A declared empty list is no dependency.
//
// The graph is not usable, and nothing can be enacted from it, when the
// list is empty or over MaxSteps, an id is empty, over MaxStepIDLength or
// used twice, a depends_on is over MaxStepDependencies or names a step that
// does not exist, or the graph has a cycle. Problem gives the first such
// code and Diagnostics all of them.
func NewStepGraph(steps []StepDecl) StepGraph {
	return newStepGraph(steps, MaxSteps, MaxStepDependencies, nil)
}

// newStepGraph is NewStepGraph with the limits as parameters, so that a
// test can show the work stays linear beyond them, and with the operation
// counter of [StepGraph], nil when nothing counts.
func newStepGraph(steps []StepDecl, maxSteps, maxDeps int, ops *int) StepGraph {
	g := StepGraph{ops: ops}
	list := func(code Code) StepGraph {
		g.problem = code
		g.diags = []StepDiagnostic{{Diagnostic: Diagnostic{Code: code, Severity: SeverityError}, Index: -1}}
		return g
	}
	switch {
	case len(steps) == 0:
		return list(CodeStepsEmpty)
	case len(steps) > maxSteps:
		return list(CodeStepsLimit)
	}

	n := len(steps)
	perStep := make([][]StepDiagnostic, n)
	report := func(i int, code Code, sev Severity, ref string) {
		perStep[i] = append(perStep[i], StepDiagnostic{
			Diagnostic: Diagnostic{Code: code, Severity: sev, Subject: steps[i].ID}, Index: i, Ref: ref,
		})
		if sev == SeverityError && structural(code) && g.problem == "" {
			g.problem = code
		}
	}

	g.ids = make([]string, n)
	g.index = make(map[string]int, n)
	count(ops, n)
	for i, s := range steps {
		g.ids[i] = s.ID
		switch {
		case s.ID == "":
			report(i, CodeStepIDEmpty, SeverityError, "")
		case len(s.ID) > MaxStepIDLength:
			report(i, CodeStepIDTooLong, SeverityError, "")
		default:
			if _, dup := g.index[s.ID]; dup {
				report(i, CodeStepIDDuplicate, SeverityError, "")
				continue
			}
			g.index[s.ID] = i
			if !standardID(s.ID) {
				report(i, CodeStepIDNonStandard, SeverityWarning, "")
			}
		}
	}

	g.deps = make([][]int, n)
	g.dependents = make([][]int, n)
	g.failure = make([]OnFailure, n)
	g.condition = make([]bool, n)
	for i, s := range steps {
		count(ops, 1)
		switch {
		case !s.DependsOn.Set:
			if i > 0 {
				g.deps[i] = []int{i - 1}
			}
		case len(s.DependsOn.Values) > maxDeps:
			report(i, CodeStepDependsOnLimit, SeverityError, "")
		default:
			count(ops, len(s.DependsOn.Values))
			seen := make(map[string]bool, len(s.DependsOn.Values))
			for _, name := range s.DependsOn.Values {
				if seen[name] {
					report(i, CodeStepDependsOnDuplicate, SeverityWarning, name)
					continue
				}
				seen[name] = true
				j, ok := g.index[name]
				if !ok {
					report(i, CodeStepDependsOnUnknown, SeverityError, name)
					continue
				}
				g.deps[i] = append(g.deps[i], j)
				if j > i {
					report(i, CodeStepDependsOnLater, SeverityWarning, name)
				}
			}
		}

		if !s.Uses.Set && !s.Action {
			report(i, CodeStepNoUsesNoAction, SeverityError, "")
		}
		if s.Uses.Set && s.Action {
			report(i, CodeStepUsesAndAction, SeverityWarning, "")
		}
		var known bool
		if g.failure[i], known = ParseOnFailure(s.OnFailure); !known {
			report(i, CodeStepOnFailureUnknown, SeverityError, s.OnFailure.Value)
		}
		if len(s.Escalation) > MaxStepTriggers {
			report(i, CodeStepEscalationLimit, SeverityError, "")
		} else {
			for _, name := range s.Escalation {
				if _, ok := ParseTrigger(name); !ok {
					report(i, CodeStepEscalationUnknown, SeverityError, name)
				}
			}
		}
		if g.condition[i] = s.SuccessCondition; !s.SuccessCondition {
			report(i, CodeStepNoSuccessCondition, SeverityWarning, "")
		}
		if s.Timeout.Set && !ValidTimeout(s.Timeout.Value) {
			report(i, CodeStepTimeoutInvalid, SeverityError, s.Timeout.Value)
		}
	}
	for i, ds := range g.deps {
		count(ops, 1+len(ds))
		for _, j := range ds {
			g.dependents[j] = append(g.dependents[j], i)
		}
	}
	// loose is the first step that nothing depends on, n when the graph has
	// a cycle through every step.
	loose := n
	for i := range steps {
		if len(g.dependents[i]) == 0 && i < loose {
			loose = i
		}
		if g.failure[i] == OnFailureContinue && len(g.dependents[i]) > 0 {
			report(i, CodeStepContinueHasDependents, SeverityWarning, g.ids[g.dependents[i][0]])
		}
	}

	// With ids or references in error there is no graph to search for a
	// cycle.
	var cycles [][]int
	if g.problem == "" {
		if cycles = cyclicComponents(g.deps, ops); len(cycles) == 0 {
			g.order = topologicalOrder(g.deps, g.dependents, ops)
			// The default joins one step only. Where a step takes it right
			// after a step that declares depends_on, an earlier branch may
			// be left out of what it waits for: a step before the one it
			// joins that nothing depends on. No step waits for such a step,
			// so this step does not either, and no walk of the graph is
			// needed to know it. The first such step of the playbook is
			// named, which keeps the pass at one comparison a step.
			count(ops, n)
			for i := 2; i < n; i++ {
				if !steps[i].DependsOn.Set && steps[i-1].DependsOn.Set && loose < i-1 {
					report(i, CodeStepDefaultSkipsBranch, SeverityWarning, g.ids[loose])
				}
			}
		}
	}
	for _, ds := range perStep {
		g.diags = append(g.diags, ds...)
	}
	for _, comp := range cycles {
		members := make([]string, len(comp))
		for k, i := range comp {
			members[k] = g.ids[i]
		}
		g.cycles = append(g.cycles, members)
		g.diags = append(g.diags, StepDiagnostic{
			Diagnostic: Diagnostic{Code: CodeStepsCycle, Severity: SeverityError, Subject: members[0]}, Index: comp[0],
		})
		g.problem = CodeStepsCycle
	}
	return g
}

// structural reports whether a code makes the graph unusable: the ids or
// the edges cannot be read, or a list is over its limit and so was not
// read. Other errors have a defined reading and leave the graph usable.
func structural(code Code) bool {
	switch code {
	case CodeStepIDEmpty, CodeStepIDTooLong, CodeStepIDDuplicate, CodeStepDependsOnLimit, CodeStepDependsOnUnknown,
		CodeStepEscalationLimit:
		return true
	}
	return false
}

// standardID reports whether an id has the form the spec gives a unit id
// (SPEC.md:1681-1682): lowercase ASCII letters, digits, hyphens and dots,
// and not empty.
func standardID(id string) bool {
	for i := 0; i < len(id); i++ {
		c := id[i]
		switch {
		case 'a' <= c && c <= 'z', '0' <= c && c <= '9', c == '-', c == '.':
		default:
			return false
		}
	}
	return id != ""
}

// Usable reports whether the graph can be evaluated.
func (g StepGraph) Usable() bool { return g.Problem() == "" }

// Problem returns why the graph is not usable, or "" when it is.
func (g StepGraph) Problem() Code {
	if g.problem == "" && len(g.ids) == 0 {
		return CodeStepsEmpty
	}
	return g.problem
}

// Diagnostics returns every finding: those on the list, then those on each
// step in declaration order, then one per cycle.
func (g StepGraph) Diagnostics() []StepDiagnostic { return slices.Clone(g.diags) }

// Cycles returns the cycles of the graph. Each entry lists the steps of one
// strongly connected part of the graph, the steps that can reach each other
// along depends_on, in declaration order; a step that names itself is a
// cycle of one. The entries are ordered by their first step.
func (g StepGraph) Cycles() [][]string {
	out := make([][]string, len(g.cycles))
	for i, c := range g.cycles {
		out[i] = slices.Clone(c)
	}
	return out
}

// Steps returns the step ids in declaration order.
func (g StepGraph) Steps() []string { return slices.Clone(g.ids) }

// Order returns the order of enactment an implementation without
// concurrency follows: every step after all it depends on, and among the
// steps that could come next, the one declared first. Where no step depends
// on a later one this is declaration order, as SPEC.md:2015-2016 requires;
// where one does, declaration order would enact a step before its
// dependency, which SPEC.md:2038-2039 forbids, and the dependency goes
// first. It is nil for a graph that is not usable.
func (g StepGraph) Order() []string {
	if !g.Usable() {
		return nil
	}
	out := make([]string, len(g.order))
	for k, i := range g.order {
		out[k] = g.ids[i]
	}
	return out
}

// DependsOn returns the steps a step depends on directly, after the default
// has been applied and repeated entries dropped, in the order declared. It
// reports false for an unknown step and for a graph that is not usable.
func (g StepGraph) DependsOn(step string) ([]string, bool) {
	i, ok := g.lookup(step)
	if !ok {
		return nil, false
	}
	return g.names(g.deps[i]), true
}

// Requires returns every step a step depends on, directly or through other
// steps, in declaration order. All of them must have completed successfully
// before the step may be enacted (SPEC.md:2038-2039).
func (g StepGraph) Requires(step string) ([]string, bool) {
	i, ok := g.lookup(step)
	if !ok {
		return nil, false
	}
	reach := g.reach(i)
	var out []int
	for j, r := range reach {
		if r && j != i {
			out = append(out, j)
		}
	}
	return g.names(out), true
}

// OnFailure returns the on_failure that applies to a step: the declared
// value, abort when it is absent or not understood.
func (g StepGraph) OnFailure(step string) (OnFailure, bool) {
	i, ok := g.lookup(step)
	if !ok {
		return OnFailureAbort, false
	}
	return g.failure[i], true
}

// Independent reports whether two steps have no dependency path between
// them, in either direction. Such steps MAY be enacted concurrently
// (SPEC.md:2014-2015). It is false for a step and itself, for an unknown
// step and for a graph that is not usable.
func (g StepGraph) Independent(a, b string) bool {
	i, okA := g.lookup(a)
	j, okB := g.lookup(b)
	if !okA || !okB || i == j {
		return false
	}
	return !g.reach(i)[j] && !g.reach(j)[i]
}

func (g StepGraph) lookup(step string) (int, bool) {
	if !g.Usable() {
		return 0, false
	}
	i, ok := g.index[step]
	return i, ok
}

func (g StepGraph) names(idx []int) []string {
	out := make([]string, len(idx))
	for k, i := range idx {
		out[k] = g.ids[i]
	}
	return out
}

// reach marks a step and everything it depends on, in one walk.
func (g StepGraph) reach(from int) []bool {
	seen := make([]bool, len(g.ids))
	seen[from] = true
	stack := []int{from}
	for len(stack) > 0 {
		v := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		count(g.ops, 1+len(g.deps[v]))
		for _, w := range g.deps[v] {
			if !seen[w] {
				seen[w] = true
				stack = append(stack, w)
			}
		}
	}
	return seen
}

// intHeap is a min-heap of step positions.
type intHeap []int

func (h intHeap) Len() int           { return len(h) }
func (h intHeap) Less(i, j int) bool { return h[i] < h[j] }
func (h intHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *intHeap) Push(x any)        { *h = append(*h, x.(int)) }
func (h *intHeap) Pop() any {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]
	return x
}

// topologicalOrder orders an acyclic graph so that every node comes after
// its dependencies, taking the lowest position whenever several nodes can
// come next.
func topologicalOrder(deps, dependents [][]int, ops *int) []int {
	waiting := make([]int, len(deps))
	ready := &intHeap{}
	for i, ds := range deps {
		if waiting[i] = len(ds); waiting[i] == 0 {
			*ready = append(*ready, i)
		}
	}
	heap.Init(ready)
	order := make([]int, 0, len(deps))
	for ready.Len() > 0 {
		i := heap.Pop(ready).(int)
		order = append(order, i)
		count(ops, 1+len(dependents[i]))
		for _, j := range dependents[i] {
			if waiting[j]--; waiting[j] == 0 {
				heap.Push(ready, j)
			}
		}
	}
	return order
}

// cyclicComponents returns the strongly connected components of a graph
// that hold a cycle: more than one node, or one node with an edge to
// itself. Each component is sorted, and the components are ordered by their
// first node. The search keeps its own stack, so a long chain does not
// deepen the call stack.
func cyclicComponents(adj [][]int, ops *int) [][]int {
	const unvisited = -1
	n := len(adj)
	index := make([]int, n)
	low := make([]int, n)
	onStack := make([]bool, n)
	for i := range index {
		index[i] = unvisited
	}
	type frame struct{ node, next int }
	var (
		stack   []int
		frames  []frame
		out     [][]int
		counter int
	)
	visit := func(v int) {
		index[v], low[v] = counter, counter
		counter++
		stack = append(stack, v)
		onStack[v] = true
		frames = append(frames, frame{node: v})
	}
	for root := range n {
		if index[root] != unvisited {
			continue
		}
		visit(root)
		for len(frames) > 0 {
			top := len(frames) - 1
			v := frames[top].node
			count(ops, 1)
			if k := frames[top].next; k < len(adj[v]) {
				frames[top].next++
				switch w := adj[v][k]; {
				case index[w] == unvisited:
					visit(w)
				case onStack[w]:
					low[v] = min(low[v], index[w])
				}
				continue
			}
			frames = frames[:top]
			if top > 0 {
				parent := frames[top-1].node
				low[parent] = min(low[parent], low[v])
			}
			if low[v] != index[v] {
				continue
			}
			var comp []int
			for {
				w := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				onStack[w] = false
				comp = append(comp, w)
				if w == v {
					break
				}
			}
			if len(comp) > 1 || slices.Contains(adj[v], v) {
				slices.Sort(comp)
				out = append(out, comp)
			}
		}
	}
	slices.SortFunc(out, func(a, b []int) int { return a[0] - b[0] })
	return out
}

// ValidTimeout reports whether a step's timeout is an ISO 8601 duration
// (SPEC.md:1982): "P", then years, months and days, then optionally "T" and
// hours, minutes and seconds, each a decimal number and its letter, in that
// order, with at least one of them; or "P" and a number of weeks. Only the
// last number may have a fraction. Designators are upper case.
//
// A timeout that is not one bounds nothing that can be measured. The step
// then counts as timed out from the start, so it cannot be enacted.
func ValidTimeout(s string) bool {
	const maxLength = 64
	if len(s) > maxLength || !strings.HasPrefix(s, "P") {
		return false
	}
	rest := s[1:]
	if w, ok := strings.CutSuffix(rest, "W"); ok {
		whole, fraction, hasFraction := cutFraction(w)
		return digits(whole) && (!hasFraction || digits(fraction))
	}
	date, clock, hasClock := strings.Cut(rest, "T")
	if hasClock && clock == "" {
		return false
	}
	// A fraction is allowed on the last component only: after it come
	// digits and one letter, and then the text ends.
	if at := strings.IndexAny(rest, ".,"); at >= 0 {
		tail := rest[at+1:]
		end := strings.IndexFunc(tail, func(r rune) bool { return r < '0' || r > '9' })
		if end <= 0 || end != len(tail)-1 {
			return false
		}
	}
	count := 0
	for _, part := range []struct{ text, letters string }{{date, "YMD"}, {clock, "HMS"}} {
		text := part.text
		for _, letter := range part.letters {
			number, after, ok := strings.Cut(text, string(letter))
			if !ok {
				continue
			}
			whole, fraction, hasFraction := cutFraction(number)
			if !digits(whole) || hasFraction && !digits(fraction) {
				return false
			}
			text = after
			count++
		}
		if text != "" {
			return false
		}
	}
	return count > 0
}

func cutFraction(s string) (whole, fraction string, found bool) {
	if i := strings.IndexAny(s, ".,"); i >= 0 {
		return s[:i], s[i+1:], true
	}
	return s, "", false
}

// digits reports whether s is one or more ASCII digits.
func digits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}
