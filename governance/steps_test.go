package governance

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// step returns a step that uses a unit and declares a success_condition, so
// that only what a test adds is reported.
func step(id string, dependsOn ...string) StepDecl {
	return StepDecl{ID: id, Uses: String("u"), SuccessCondition: true, DependsOn: List(dependsOn...)}
}

// next returns a step with no depends_on: it takes the default.
func next(id string) StepDecl {
	return StepDecl{ID: id, Uses: String("u"), SuccessCondition: true}
}

func stepCodes(g StepGraph) []Code {
	var out []Code
	for _, d := range g.Diagnostics() {
		out = append(out, d.Code)
	}
	return out
}

func mustDeps(t *testing.T, g StepGraph, id string) []string {
	t.Helper()
	deps, ok := g.DependsOn(id)
	if !ok {
		t.Fatalf("DependsOn(%q) on a graph with problem %q", id, g.Problem())
	}
	return deps
}

// SPEC.md:2010-2011: absent depends_on is the step immediately before.
func TestStepsDefaultDependsOnIsThePreviousStep(t *testing.T) {
	g := NewStepGraph([]StepDecl{next("a"), next("b"), step("c", "a"), next("d")})
	for id, want := range map[string][]string{"b": {"a"}, "c": {"a"}, "d": {"c"}} {
		if got := mustDeps(t, g, id); !slices.Equal(got, want) {
			t.Errorf("DependsOn(%q) = %v, want %v", id, got, want)
		}
	}
}

// RFC-0027:176-177: the first step, with no depends_on, depends on nothing.
func TestStepsFirstStepDependsOnNothing(t *testing.T) {
	g := NewStepGraph([]StepDecl{next("a"), next("b")})
	if got := mustDeps(t, g, "a"); len(got) != 0 {
		t.Errorf("DependsOn(a) = %v, want none", got)
	}
}

// An absent depends_on and a declared empty one are different values.
func TestStepsExplicitEmptyDependsOnIsNoDependency(t *testing.T) {
	g := NewStepGraph([]StepDecl{next("a"), step("b")})
	if got := mustDeps(t, g, "b"); len(got) != 0 {
		t.Errorf("DependsOn(b) = %v, want none", got)
	}
	if !g.Independent("a", "b") {
		t.Error("a and b have no dependency path and are not independent")
	}
	if (OptList{}).Set || !List().Set {
		t.Error("the zero OptList is absent and List() is a declared empty list")
	}
}

// SPEC.md:2080: step ids are unique. The second use is the one reported.
func TestStepsDuplicateIDIsRefused(t *testing.T) {
	g := NewStepGraph([]StepDecl{next("a"), next("b"), next("a")})
	if g.Problem() != CodeStepIDDuplicate || g.Usable() {
		t.Fatalf("problem %q", g.Problem())
	}
	ds := g.Diagnostics()
	if len(ds) != 1 || ds[0].Index != 2 || ds[0].Subject != "a" || ds[0].Severity != SeverityError {
		t.Errorf("diagnostics %+v", ds)
	}
}

func TestStepsIDLimits(t *testing.T) {
	long := strings.Repeat("a", MaxStepIDLength)
	if g := NewStepGraph([]StepDecl{next(long)}); !g.Usable() {
		t.Errorf("an id of MaxStepIDLength bytes is refused: %q", g.Problem())
	}
	if g := NewStepGraph([]StepDecl{next(long + "a")}); g.Problem() != CodeStepIDTooLong {
		t.Errorf("an id over MaxStepIDLength: problem %q", g.Problem())
	}
	if g := NewStepGraph([]StepDecl{next("a"), next("")}); g.Problem() != CodeStepIDEmpty {
		t.Errorf("an empty id: problem %q", g.Problem())
	}
}

// The spec gives a step id no grammar. The form of a unit id
// (SPEC.md:1681-1682) is asked for with a warning, and never changes what
// the graph means.
func TestStepsNonStandardIDIsAWarning(t *testing.T) {
	for id, standard := range map[string]bool{
		"verify": true, "step-2": true, "a.b": true, "2nd": true, "-a": true, ".a": true,
		"Verify": false, "step 2": false, "a_b": false, "trinn-å": false, "a/b": false, "a:b": false,
	} {
		g := NewStepGraph([]StepDecl{next(id)})
		if !g.Usable() {
			t.Errorf("%q: not usable: %q", id, g.Problem())
		}
		if got := !slices.Contains(stepCodes(g), CodeStepIDNonStandard); got != standard {
			t.Errorf("%q: standard = %v, want %v", id, got, standard)
		}
	}
}

// SPEC.md:2081: a depends_on that names an unknown step.
func TestStepsUnknownDependencyIsRefused(t *testing.T) {
	g := NewStepGraph([]StepDecl{next("a"), step("b", "a", "x", "y")})
	if g.Problem() != CodeStepDependsOnUnknown {
		t.Fatalf("problem %q", g.Problem())
	}
	var refs []string
	for _, d := range g.Diagnostics() {
		refs = append(refs, d.Ref)
	}
	if !slices.Equal(refs, []string{"x", "y"}) {
		t.Errorf("every unknown name is reported: %v", refs)
	}
	if g.Order() != nil || len(g.Cycles()) != 0 {
		t.Errorf("order %v cycles %v on a graph that is not usable", g.Order(), g.Cycles())
	}
}

// SPEC.md:2014: the graph MUST be acyclic. A step that names itself is the
// shortest cycle.
func TestStepsSelfReferenceIsACycleOfOne(t *testing.T) {
	g := NewStepGraph([]StepDecl{step("a"), step("b", "b"), step("c")})
	if g.Problem() != CodeStepsCycle || !slices.EqualFunc(g.Cycles(), [][]string{{"b"}}, slices.Equal[[]string]) {
		t.Errorf("problem %q cycles %v", g.Problem(), g.Cycles())
	}
}

// The members of a cycle are reported in declaration order, whatever order
// the edges are written in, and the cycles by their first member.
func TestStepsCyclesHaveAStableOrder(t *testing.T) {
	want := [][]string{{"a", "c", "d"}, {"b", "e"}}
	variants := [][]StepDecl{
		{step("a", "d"), step("b", "e"), step("c", "a"), step("d", "c"), step("e", "b")},
		{step("a", "c"), step("b", "e"), step("c", "d"), step("d", "a"), step("e", "b")},
		{step("a", "c", "d"), step("b", "e"), step("c", "d", "a"), step("d", "a", "c"), step("e", "b")},
	}
	for i, steps := range variants {
		g := NewStepGraph(steps)
		if !slices.EqualFunc(g.Cycles(), want, slices.Equal[[]string]) {
			t.Errorf("variant %d: cycles %v, want %v", i, g.Cycles(), want)
		}
		var subjects []string
		for _, d := range g.Diagnostics() {
			if d.Code == CodeStepsCycle {
				subjects = append(subjects, d.Subject)
			}
		}
		if !slices.Equal(subjects, []string{"a", "b"}) {
			t.Errorf("variant %d: one diagnostic per cycle on its first member: %v", i, subjects)
		}
	}
}

func TestStepsDuplicateDependencyIsDropped(t *testing.T) {
	g := NewStepGraph([]StepDecl{next("a"), next("b"), step("c", "b", "a", "b", "b")})
	if got := mustDeps(t, g, "c"); !slices.Equal(got, []string{"b", "a"}) {
		t.Errorf("DependsOn(c) = %v", got)
	}
	n := 0
	for _, c := range stepCodes(g) {
		if c == CodeStepDependsOnDuplicate {
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d duplicate warnings, want 2", n)
	}
}

// Rule 5 of the project: input over a limit is refused with a code, never
// truncated.
func TestStepsLimitsRefuse(t *testing.T) {
	many := func(n int) []StepDecl {
		out := make([]StepDecl, n)
		for i := range out {
			out[i] = next(fmt.Sprintf("s%d", i))
		}
		return out
	}
	if g := NewStepGraph(many(MaxSteps)); !g.Usable() || len(g.Order()) != MaxSteps {
		t.Errorf("MaxSteps steps: problem %q", g.Problem())
	}
	g := NewStepGraph(many(MaxSteps + 1))
	if g.Problem() != CodeStepsLimit || len(g.Steps()) != 0 || len(g.Diagnostics()) != 1 {
		t.Errorf("MaxSteps+1 steps: problem %q, %d steps read", g.Problem(), len(g.Steps()))
	}

	steps := many(MaxStepDependencies + 2)
	last := &steps[len(steps)-1]
	for i := range MaxStepDependencies {
		last.DependsOn.Values = append(last.DependsOn.Values, steps[i].ID)
	}
	last.DependsOn.Set = true
	if g := NewStepGraph(steps); !g.Usable() {
		t.Errorf("MaxStepDependencies entries: problem %q", g.Problem())
	}
	last.DependsOn.Values = append(last.DependsOn.Values, steps[MaxStepDependencies].ID)
	if g := NewStepGraph(steps); g.Problem() != CodeStepDependsOnLimit {
		t.Errorf("MaxStepDependencies+1 entries: problem %q", g.Problem())
	}

	s := next("a")
	s.Escalation = slices.Repeat([]string{string(TriggerRequiresApproval)}, MaxStepTriggers)
	if g := NewStepGraph([]StepDecl{s}); !g.Usable() {
		t.Errorf("MaxStepTriggers triggers: problem %q", g.Problem())
	}
	s.Escalation = append(s.Escalation, string(TriggerRequiresApproval))
	if g := NewStepGraph([]StepDecl{s}); g.Problem() != CodeStepEscalationLimit {
		t.Errorf("MaxStepTriggers+1 triggers: problem %q", g.Problem())
	}
}

// SPEC.md:2015-2016: without concurrency, declaration order.
func TestStepsOrderIsDeclarationOrderWithoutForwardEdges(t *testing.T) {
	steps := []StepDecl{step("d"), step("b", "d"), step("c"), step("a", "c", "d"), next("e")}
	g := NewStepGraph(steps)
	if got := g.Order(); !slices.Equal(got, g.Steps()) {
		t.Errorf("order %v, want declaration order %v", got, g.Steps())
	}
}

// SPEC.md:2038-2039 wins over declaration order: a dependency goes first.
func TestStepsOrderPutsADependencyFirst(t *testing.T) {
	g := NewStepGraph([]StepDecl{step("a", "d"), step("b"), step("c", "a"), step("d")})
	if got, want := g.Order(), []string{"b", "d", "a", "c"}; !slices.Equal(got, want) {
		t.Errorf("order %v, want %v", got, want)
	}
	if !slices.Contains(stepCodes(g), CodeStepDependsOnLater) {
		t.Error("a dependency on a later step is not reported")
	}
}

// SPEC.md:2038-2039: "transitively".
func TestStepsRequiresIsTransitive(t *testing.T) {
	g := NewStepGraph([]StepDecl{step("a"), step("b", "a"), step("x"), step("c", "b"), step("d", "c", "x")})
	got, _ := g.Requires("d")
	if want := []string{"a", "b", "x", "c"}; !slices.Equal(got, want) {
		t.Errorf("Requires(d) = %v, want %v", got, want)
	}
	if _, ok := g.Requires("nope"); ok {
		t.Error("Requires answers for an unknown step")
	}
}

// R3: on_failure limits what a run may do after a failure. A value that is
// not understood is read as abort, never as continue.
func TestStepsUnknownOnFailureReadsAsAbort(t *testing.T) {
	s := next("a")
	s.OnFailure = String("ignore")
	g := NewStepGraph([]StepDecl{s, next("b")})
	if !g.Usable() {
		t.Fatalf("problem %q", g.Problem())
	}
	if got, _ := g.OnFailure("a"); got != OnFailureAbort {
		t.Errorf("OnFailure(a) = %q", got)
	}
	st := g.Progress([]StepRecord{{Step: "a", Phase: PhaseAbnormal}}, true)
	if st.Status != RunAborted || len(st.Enactable) != 0 {
		t.Errorf("a failure of the step: run %q, enactable %v", st.Status, st.Enactable)
	}
}

func TestStepsZeroGraphIsNotUsable(t *testing.T) {
	var g StepGraph
	if g.Usable() || g.Problem() != CodeStepsEmpty || g.Order() != nil || g.Independent("a", "b") {
		t.Errorf("zero graph: usable %v problem %q", g.Usable(), g.Problem())
	}
	if st := g.Progress(nil, false); st.Status != RunRefused || st.Code != CodeStepsEmpty {
		t.Errorf("zero graph: run %+v", st)
	}
	if g := NewStepGraph(nil); g.Problem() != CodeStepsEmpty || len(g.Diagnostics()) != 1 {
		t.Errorf("no steps: %q %v", g.Problem(), g.Diagnostics())
	}
}

// What a graph returns is a copy; a caller cannot change the graph.
func TestStepsResultsAreCopies(t *testing.T) {
	g := NewStepGraph([]StepDecl{step("a", "b"), step("b", "a")})
	g.Cycles()[0][0] = "x"
	g.Diagnostics()[0].Code = "x"
	g.Steps()[0] = "x"
	if g.Cycles()[0][0] != "a" || g.Diagnostics()[0].Code == "x" || g.Steps()[0] != "a" {
		t.Error("a returned slice shares memory with the graph")
	}
	g = NewStepGraph([]StepDecl{step("a"), step("b", "a")})
	g.Order()[0] = "x"
	deps, _ := g.DependsOn("b")
	deps[0] = "x"
	if got, _ := g.DependsOn("b"); g.Order()[0] != "a" || got[0] != "a" {
		t.Error("a returned slice shares memory with the graph")
	}
}

// An error with a defined reading does not make the graph unusable: the
// unknown on_failure is abort, the unknown trigger always fires, and the
// step that cannot be enacted is refused by [Plan.Enactment].
func TestStepsNonStructuralErrorsLeaveTheGraphUsable(t *testing.T) {
	s := StepDecl{ID: "a", OnFailure: String("x"), Timeout: String("x"), Escalation: []string{"x"}}
	g := NewStepGraph([]StepDecl{s})
	want := []Code{CodeStepNoUsesNoAction, CodeStepOnFailureUnknown, CodeStepEscalationUnknown, CodeStepNoSuccessCondition, CodeStepTimeoutInvalid}
	if !g.Usable() || !slices.Equal(stepCodes(g), want) {
		t.Errorf("usable %v codes %v, want %v", g.Usable(), stepCodes(g), want)
	}
}

func TestStepInline(t *testing.T) {
	for _, c := range []struct {
		s    StepDecl
		want bool
	}{
		{StepDecl{Action: true}, true},
		{StepDecl{Uses: String("u")}, false},
		{StepDecl{Uses: String("u"), Action: true}, false},
		{StepDecl{}, false},
	} {
		if got := c.s.Inline(); got != c.want {
			t.Errorf("%+v: Inline() = %v", c.s, got)
		}
	}
}

// isoDuration is the shape of an ISO 8601 duration, written a second time
// and in another way than ValidTimeout, for the fuzz target and the table.
var isoDuration = regexp.MustCompile(`^P(?:\d+(?:[.,]\d+)?W|(?:\d+(?:[.,]\d+)?Y)?(?:\d+(?:[.,]\d+)?M)?(?:\d+(?:[.,]\d+)?D)?(?:T(?:\d+(?:[.,]\d+)?H)?(?:\d+(?:[.,]\d+)?M)?(?:\d+(?:[.,]\d+)?S)?)?)$`)

var fractionAtEnd = regexp.MustCompile(`^[^.,]*[.,]\d+[A-Z]$`)

func modelTimeout(s string) bool {
	if len(s) > 64 || !isoDuration.MatchString(s) || s == "P" || strings.HasSuffix(s, "T") {
		return false
	}
	if strings.ContainsAny(s, ".,") && !fractionAtEnd.MatchString(s) {
		return false
	}
	return true
}

func TestValidTimeout(t *testing.T) {
	for s, want := range map[string]bool{
		"P1Y2M3DT4H5M6S": true, "P1Y": true, "PT0,5H": true, "P0.5W": true, "P1.5D": true, "P1YT1S": true,
		"P1.5DT1H": false, "P1.5": false, "P.5D": false, "P1.D": false, "P1..5D": false, "P1,5.5D": false,
		"PT1S1S": false, "P1D1Y": false, "PT1D": false, "P1H": false, "P1S": false, "PW": false, "PTW": false,
		"P1W1W": false, "P 1D": false, "P1d": false, "P+1D": false, "P١D": false, "PT1M2W": false,
		"P" + strings.Repeat("1", 62) + "D": true, "P" + strings.Repeat("1", 63) + "D": false,
	} {
		if got := ValidTimeout(s); got != want {
			t.Errorf("ValidTimeout(%q) = %v, want %v", s, got, want)
		}
		if got := modelTimeout(s); got != want {
			t.Errorf("the test's model gives %v for %q, want %v", got, s, want)
		}
	}
}

func FuzzValidTimeout(f *testing.F) {
	for _, s := range []string{"PT5M", "P1DT12H", "P2W", "PT0.5S", "P", "PT", "5m", "P1W2D", "PT1.5H30M", "P1,5D", "PT1M2W", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if got, want := ValidTimeout(s), modelTimeout(s); got != want {
			t.Fatalf("ValidTimeout(%q) = %v, the model gives %v", s, got, want)
		}
	})
}

// ---- the independent model of the graph ---------------------------------

// modelGraph is the depends_on graph worked out the slow and obvious way:
// an adjacency matrix and its transitive closure.
type modelGraph struct {
	n       int
	usable  bool
	edge    [][]bool // edge[i][j]: i depends directly on j
	reaches [][]bool // reaches[i][j]: i depends on j, directly or not
}

func newModelGraph(steps []StepDecl) modelGraph {
	n := len(steps)
	m := modelGraph{n: n, usable: n > 0 && n <= MaxSteps}
	if !m.usable {
		return m
	}
	at := map[string]int{}
	for i, s := range steps {
		if _, dup := at[s.ID]; dup || s.ID == "" || len(s.ID) > MaxStepIDLength {
			m.usable = false
		}
		at[s.ID] = i
	}
	m.edge = make([][]bool, n)
	m.reaches = make([][]bool, n)
	for i, s := range steps {
		m.edge[i] = make([]bool, n)
		m.reaches[i] = make([]bool, n)
		if !s.DependsOn.Set {
			if i > 0 {
				m.edge[i][i-1] = true
			}
			continue
		}
		if len(s.DependsOn.Values) > MaxStepDependencies {
			m.usable = false
		}
		for _, name := range s.DependsOn.Values {
			j, ok := at[name]
			if !ok {
				m.usable = false
				continue
			}
			m.edge[i][j] = true
		}
	}
	if !m.usable {
		return m
	}
	for i := range n {
		copy(m.reaches[i], m.edge[i])
	}
	for k := range n {
		for i := range n {
			for j := range n {
				if m.reaches[i][k] && m.reaches[k][j] {
					m.reaches[i][j] = true
				}
			}
		}
	}
	return m
}

func (m modelGraph) cyclic() bool {
	for i := range m.n {
		if m.reaches[i][i] {
			return true
		}
	}
	return false
}

// order picks, again and again, the first step in declaration order whose
// dependencies are all placed.
func (m modelGraph) order() []int {
	placed := make([]bool, m.n)
	var out []int
	for len(out) < m.n {
		for i := range m.n {
			if placed[i] {
				continue
			}
			ready := true
			for j := range m.n {
				if m.edge[i][j] && !placed[j] {
					ready = false
				}
			}
			if ready {
				placed[i] = true
				out = append(out, i)
				break
			}
		}
	}
	return out
}

// checkAgainstModel compares everything a graph answers with the model.
func checkAgainstModel(t *testing.T, steps []StepDecl) (StepGraph, modelGraph) {
	t.Helper()
	g, m := NewStepGraph(steps), newModelGraph(steps)
	hasError := false
	for _, d := range g.Diagnostics() {
		if d.Code == "" || d.Severity != SeverityError && d.Severity != SeverityWarning {
			t.Fatalf("a diagnostic without a code or a severity: %+v", d)
		}
		if d.Index < -1 || d.Index >= len(steps) || d.Index >= 0 && d.Subject != steps[d.Index].ID {
			t.Fatalf("a diagnostic that names no step of the list: %+v", d)
		}
		hasError = hasError || d.Severity == SeverityError
	}
	wantUsable := m.usable && !m.cyclic()
	if g.Usable() != wantUsable {
		t.Fatalf("usable %v (problem %q), the model says %v", g.Usable(), g.Problem(), wantUsable)
	}
	if !g.Usable() {
		if g.Problem() == "" || !hasError || g.Order() != nil {
			t.Fatalf("a refusal without a code, without an error, or with an order: %q %v", g.Problem(), g.Order())
		}
		if m.usable {
			// A cycle: the members are the steps that reach themselves,
			// grouped by reaching each other.
			seen := map[string]bool{}
			for _, c := range g.Cycles() {
				if !slices.IsSortedFunc(c, func(a, b string) int { return g.index[a] - g.index[b] }) {
					t.Fatalf("cycle %v is not in declaration order", c)
				}
				for _, a := range c {
					for _, b := range c {
						if !m.reaches[g.index[a]][g.index[b]] {
							t.Fatalf("cycle %v: %q does not depend on %q", c, a, b)
						}
					}
					if seen[a] {
						t.Fatalf("step %q is in two cycles", a)
					}
					seen[a] = true
				}
			}
			for i := range m.n {
				if m.reaches[i][i] != seen[steps[i].ID] {
					t.Fatalf("step %q: on a cycle %v, reported %v", steps[i].ID, m.reaches[i][i], seen[steps[i].ID])
				}
			}
			first := -1
			for _, c := range g.Cycles() {
				if g.index[c[0]] <= first {
					t.Fatalf("cycles %v are not ordered by their first member", g.Cycles())
				}
				first = g.index[c[0]]
			}
		} else if len(g.Cycles()) != 0 {
			t.Fatalf("cycles %v on a graph whose edges cannot be read", g.Cycles())
		}
		return g, m
	}

	// The order is a permutation in which every step comes after all it
	// depends on, and it is the one the model picks.
	order := g.Order()
	want := m.order()
	if len(order) != m.n {
		t.Fatalf("order %v has %d of %d steps", order, len(order), m.n)
	}
	pos := map[string]int{}
	for k, id := range order {
		if _, dup := pos[id]; dup {
			t.Fatalf("order %v repeats %q", order, id)
		}
		pos[id] = k
		if id != steps[want[k]].ID {
			t.Fatalf("order %v, the model picks %q at %d", order, steps[want[k]].ID, k)
		}
	}
	for i := range m.n {
		var requires []string
		for j := range m.n {
			if m.reaches[i][j] {
				requires = append(requires, steps[j].ID)
				if pos[steps[j].ID] >= pos[steps[i].ID] {
					t.Fatalf("order %v: %q comes before %q, which it depends on", order, steps[i].ID, steps[j].ID)
				}
			}
			wantIndependent := i != j && !m.reaches[i][j] && !m.reaches[j][i]
			if got := g.Independent(steps[i].ID, steps[j].ID); got != wantIndependent {
				t.Fatalf("Independent(%q, %q) = %v, the model says %v", steps[i].ID, steps[j].ID, got, wantIndependent)
			}
		}
		if got, _ := g.Requires(steps[i].ID); !slices.Equal(got, requires) {
			t.Fatalf("Requires(%q) = %v, the model says %v", steps[i].ID, got, requires)
		}
		deps, _ := g.DependsOn(steps[i].ID)
		for j := range m.n {
			if m.edge[i][j] != slices.Contains(deps, steps[j].ID) {
				t.Fatalf("DependsOn(%q) = %v, the model disagrees on %q", steps[i].ID, deps, steps[j].ID)
			}
		}
	}
	return g, m
}

// decodeSteps reads a small list of steps from fuzz bytes. Each step takes
// two bytes: the first says how depends_on is declared and what on_failure
// is, the second which steps it names.
func decodeSteps(data []byte) ([]StepDecl, []byte) {
	if len(data) == 0 {
		return nil, nil
	}
	n := int(data[0]) % 9
	data = data[1:]
	ids := []string{"a", "b", "c", "d", "e", "f", "g", "h", "a", ""}
	steps := make([]StepDecl, 0, n)
	for i := 0; i < n && len(data) >= 2; i++ {
		shape, mask := data[0], data[1]
		data = data[2:]
		s := StepDecl{ID: ids[i], Uses: String("u"), SuccessCondition: shape&0x40 == 0}
		switch shape & 0x30 {
		case 0x10:
			s.OnFailure = String("continue")
		case 0x20:
			s.OnFailure = String("escalate")
		case 0x30:
			s.OnFailure = String("bogus")
		}
		switch shape & 0x07 {
		case 0, 1, 2:
			// absent: the default
		case 3:
			s.DependsOn = List()
		case 7:
			s.DependsOn = List("unknown")
			if shape&0x08 != 0 {
				s.ID = ids[8+int(mask&1)]
			}
		default:
			s.DependsOn = List()
			for j := range 8 {
				if mask&(1<<j) != 0 && j < n {
					s.DependsOn.Values = append(s.DependsOn.Values, ids[j])
				}
			}
		}
		steps = append(steps, s)
	}
	return steps, data
}

// FuzzStepGraph compares the graph with the model on small graphs, and the
// state of a run on them with the rules stated one step at a time.
func FuzzStepGraph(f *testing.F) {
	f.Add([]byte{3, 0, 0, 0, 0, 0, 0})
	f.Add([]byte{3, 4, 2, 0, 0, 0, 0})             // a depends on b, b on a by default
	f.Add([]byte{4, 3, 0, 4, 1, 4, 1, 4, 6})       // a diamond
	f.Add([]byte{4, 4, 8, 3, 0, 3, 0, 4, 1})       // a forward edge
	f.Add([]byte{2, 7, 0, 0, 0})                   // an unknown step
	f.Add([]byte{2, 15, 0, 0, 0})                  // a repeated id
	f.Add([]byte{3, 4, 1, 4, 2, 4, 4})             // three self-references
	f.Add([]byte{3, 0x13, 0, 0, 0, 3, 0, 2, 5, 1}) // continue, with records
	f.Add([]byte{3, 0x23, 0, 0, 0, 0, 0, 5, 0x41, 0x82})
	f.Add([]byte{5, 3, 0, 4, 1, 4, 1, 4, 6, 3, 0, 1, 1, 2, 1, 1, 0})
	f.Fuzz(func(t *testing.T, data []byte) {
		steps, rest := decodeSteps(data)
		g, m := checkAgainstModel(t, steps)
		for _, concurrent := range []bool{false, true} {
			checkRun(t, steps, g, m, decodeRecords(steps, rest), concurrent)
		}
	})
}

// decodeRecords reads one record per byte: the low bits pick the step, the
// rest the phase, the condition and the grants.
func decodeRecords(steps []StepDecl, data []byte) []StepRecord {
	if len(steps) == 0 {
		return nil
	}
	phases := []StepPhase{"", PhaseNotBegun, PhaseRunning, PhaseTerminated, PhaseTerminated, PhaseTerminated, PhaseAbnormal, PhaseTimedOut, PhaseCancelled, PhaseSuperseded, "bogus"}
	conditions := []ConditionOutcome{ConditionConfirmed, ConditionConfirmed, ConditionNotConfirmed, ConditionNotEvaluated, "", "bogus"}
	grants := []GrantOutcome{"", "", "", GrantGranted, GrantPending, GrantDenied, GrantExpired, "bogus"}
	var out []StepRecord
	for len(data) >= 3 && len(out) < 12 {
		a, b, c := data[0], data[1], data[2]
		data = data[3:]
		r := StepRecord{
			Step: steps[int(a)%len(steps)].ID, Phase: phases[int(b)%len(phases)], Condition: conditions[int(b>>4)%len(conditions)],
			Approval: grants[int(c)%len(grants)], FailureGrant: grants[int(c>>4)%len(grants)],
		}
		if a == 0xff {
			r.Step = "no-such-step"
		}
		out = append(out, r)
	}
	return out
}

// checkRun checks the state of a run against the rules of SPEC §4.3b, each
// stated on its own and worked out from the model.
func checkRun(t *testing.T, steps []StepDecl, g StepGraph, m modelGraph, run []StepRecord, concurrent bool) {
	t.Helper()
	st := g.Progress(run, concurrent)
	if !g.Usable() {
		if st.Status != RunRefused || st.Code != g.Problem() {
			t.Fatalf("a run on a graph that is not usable: %+v", st)
		}
		return
	}
	if st.Status == RunRefused {
		if st.Code == "" || st.Steps != nil || st.Enactable != nil || st.WaitingOn != nil {
			t.Fatalf("a refused run without a code, or with content: %+v", st)
		}
		// Only a run without concurrency is refused for its order, and the
		// same records are then a valid run with concurrency.
		if st.Code == CodeRunNotSequential && (concurrent || g.Progress(run, true).Status == RunRefused) {
			t.Fatalf("refused as not sequential: concurrent %v, %+v", concurrent, st)
		}
		return
	}
	// A run without concurrency is the stricter reading of the same records.
	if !concurrent && g.Progress(run, true).Status == RunRefused {
		t.Fatalf("records refused with concurrency and read without: %+v", st)
	}
	if len(st.Steps) != len(steps) {
		t.Fatalf("%d step states for %d steps", len(st.Steps), len(steps))
	}
	record := map[string]StepRecord{}
	for _, r := range run {
		record[r.Step] = r
	}
	// completed, by the definition of SPEC.md:2029-2031 alone.
	completed := make([]bool, len(steps))
	for i, s := range steps {
		r := record[s.ID]
		completed[i] = r.Phase == PhaseTerminated &&
			(r.Condition == ConditionConfirmed || !s.SuccessCondition && r.Condition != ConditionNotConfirmed)
	}
	all := true
	for i, s := range st.Steps {
		if s.ID != steps[i].ID || s.Status == "" {
			t.Fatalf("step state %d: %+v", i, s)
		}
		if (s.Status == StepCompleted) != completed[i] {
			t.Fatalf("step %q: status %q, completed by the definition: %v (record %+v)", s.ID, s.Status, completed[i], record[s.ID])
		}
		all = all && completed[i]
		if slices.Contains(st.Enactable, s.ID) != (s.Status == StepReady) {
			t.Fatalf("step %q is %q and enactable is %v", s.ID, s.Status, st.Enactable)
		}
		if s.Status == StepReady {
			// SPEC.md:2038-2039: every step it transitively depends on
			// completed successfully.
			for j := range steps {
				if m.reaches[i][j] && !completed[j] {
					t.Fatalf("step %q is enactable and %q, which it depends on, has not completed", s.ID, steps[j].ID)
				}
			}
			if r := record[s.ID]; r.Approval != "" && r.Approval != GrantGranted {
				t.Fatalf("step %q is enactable with its approval %q", s.ID, r.Approval)
			}
		}
		if (s.Status == StepPending || s.Status == StepBlocked) && len(s.BlockedBy) == 0 && s.Code == "" && st.Status != RunAborted {
			t.Fatalf("step %q is %q and nothing says why", s.ID, s.Status)
		}
		for _, b := range s.BlockedBy {
			j, ok := g.index[b.Step]
			if !ok || b.Code == "" {
				t.Fatalf("step %q: blocker %+v", s.ID, b)
			}
			// What a blocker says about a step is what the step's own state
			// says.
			want := map[Code]StepStatus{
				CodeStepDependencySuspended: StepSuspended, CodeStepDependencyNotEvaluated: StepUnverified,
				CodeStepDependencyFailed: StepFailed, CodeStepDependencyBlocked: StepBlocked,
			}
			if w, ok := want[b.Code]; ok && st.Steps[j].Status != w {
				t.Fatalf("step %q: blocker %+v, and that step is %q", s.ID, b, st.Steps[j].Status)
			}
		}
	}
	// Without concurrency the run acts on one step or waits on one step,
	// never both and never two (SPEC.md:2015-2016). Every other step has
	// not begun or is settled.
	if !concurrent && st.Status != RunAborted {
		open := 0
		for _, s := range st.Steps {
			switch s.Status {
			case StepReady, StepRunning, StepSuspended, StepUnverified:
				open++
			}
		}
		if open > 1 || len(st.Enactable)+len(st.WaitingOn) != open {
			t.Fatalf("a run without concurrency with %d open steps: enactable %v, waiting on %v", open, st.Enactable, st.WaitingOn)
		}
		// No step has begun after a step, in the order of enactment, that
		// is not settled.
		reached := ""
		for _, id := range g.Order() {
			r, s := record[id], st.Steps[g.index[id]]
			if reached != "" && r.Phase != "" && r.Phase != PhaseNotBegun {
				t.Fatalf("a run without concurrency: %q has begun (%q) and %q before it is not settled", id, r.Phase, reached)
			}
			if reached == "" && s.Status != StepCompleted && s.Status != StepFailed && s.Status != StepBlocked {
				reached = id
			}
		}
	}
	if (st.Status == RunCompleted) != all {
		t.Fatalf("run %q, every step completed: %v", st.Status, all)
	}
	if !concurrent && len(st.Enactable) > 1 {
		t.Fatalf("a run without concurrency may begin %v at once", st.Enactable)
	}
	switch st.Status {
	case RunAborted:
		// SPEC.md:2043-2044: no further step after an abort.
		if len(st.Enactable) != 0 || st.Code != CodeRunAborted {
			t.Fatalf("an aborted run: %+v", st)
		}
		if _, ok := g.index[st.Subject]; !ok {
			t.Fatalf("an aborted run names no step: %+v", st)
		}
	case RunCompleted, RunIncomplete, RunWaiting:
		if len(st.Enactable) != 0 {
			t.Fatalf("run %q with enactable steps %v", st.Status, st.Enactable)
		}
	case RunActive:
	default:
		t.Fatalf("run status %q", st.Status)
	}
	// With concurrency, a step is enactable exactly when it has not begun,
	// everything before it completed, no grant holds it and the run did
	// not abort: the rule of SPEC.md:2014-2015 and 2038-2039, and nothing
	// else.
	if concurrent && st.Status != RunAborted {
		for i, s := range steps {
			r := record[s.ID]
			ready := (r.Phase == "" || r.Phase == PhaseNotBegun) && (r.Approval == "" || r.Approval == GrantGranted)
			for j := range steps {
				if m.reaches[i][j] && !completed[j] {
					ready = false
				}
			}
			retry := r.FailureGrant == GrantGranted
			if got := slices.Contains(st.Enactable, s.ID); got != (ready || retry) {
				t.Fatalf("step %q: enactable %v, by the rule %v (record %+v)", s.ID, got, ready || retry, r)
			}
		}
	}
	// The order of enactment is a run: taking the one enactable step and
	// completing it, again and again, completes the playbook in Order.
	if len(run) == 0 {
		var done []StepRecord
		var taken []string
		for range steps {
			now := g.Progress(done, false)
			if len(now.Enactable) != 1 {
				t.Fatalf("after %v: enactable %v", taken, now.Enactable)
			}
			taken = append(taken, now.Enactable[0])
			done = append(done, StepRecord{Step: now.Enactable[0], Phase: PhaseTerminated, Condition: ConditionConfirmed})
		}
		if end := g.Progress(done, false); end.Status != RunCompleted || !slices.Equal(taken, g.Order()) {
			t.Fatalf("stepping through the run: %v, order %v, end %q", taken, g.Order(), end.Status)
		}
	}
}

// Every graph of three steps where each step's depends_on is absent or any
// subset of the three ids, 9^3 graphs, agrees with the model.
func TestStepGraphModelOnAllSmallGraphs(t *testing.T) {
	ids := []string{"a", "b", "c"}
	shapes := []OptList{{}}
	for mask := range 8 {
		l := List()
		for j, id := range ids {
			if mask&(1<<j) != 0 {
				l.Values = append(l.Values, id)
			}
		}
		shapes = append(shapes, l)
	}
	count := 0
	for _, x := range shapes {
		for _, y := range shapes {
			for _, z := range shapes {
				steps := []StepDecl{next("a"), next("b"), next("c")}
				steps[0].DependsOn, steps[1].DependsOn, steps[2].DependsOn = x, y, z
				g, m := checkAgainstModel(t, steps)
				checkRun(t, steps, g, m, nil, false)
				checkRun(t, steps, g, m, nil, true)
				count++
			}
		}
	}
	if count != 729 {
		t.Fatalf("%d graphs", count)
	}
}

// The state of a run against the model, for every combination of records
// from a small alphabet on three-step graphs, with and without concurrency.
// It is the walk the fuzz target makes at random, made in full where it is
// small enough. Of the twelve shapes two have a cycle (b names c, and c
// names b by default or by name), which leaves ten, each with sixteen
// choices of on_failure.
func TestRunModelOnAllSmallRuns(t *testing.T) {
	ids := []string{"a", "b", "c"}
	shapes := [][3]OptList{}
	for _, b := range []OptList{{}, List(), List("c")} {
		for _, c := range []OptList{{}, List(), List("a"), List("a", "b")} {
			shapes = append(shapes, [3]OptList{{}, b, c})
		}
	}
	failures := []string{"abort", "continue", "escalate"}
	alphabet := []StepRecord{
		{},
		{Phase: PhaseRunning},
		{Phase: PhaseTerminated, Condition: ConditionConfirmed},
		{Phase: PhaseTerminated, Condition: ConditionNotEvaluated},
		{Phase: PhaseAbnormal},
		{Phase: PhaseTimedOut, FailureGrant: GrantPending},
		{Phase: PhaseAbnormal, FailureGrant: GrantGranted},
		{Approval: GrantPending},
		{Approval: GrantGranted},
	}
	graphs, runs, refused, sequential := 0, 0, 0, 0
	for _, shape := range shapes {
		for f := range 16 {
			steps := make([]StepDecl, 3)
			for i, id := range ids {
				steps[i] = next(id)
				steps[i].DependsOn = shape[i]
				// Two bits a step pick its on_failure; the fourth value
				// leaves it absent.
				if k := (f >> (2 * i)) & 3; k < 3 && i < 2 {
					steps[i].OnFailure = String(failures[k])
				}
			}
			g, m := checkAgainstModel(t, steps)
			if !g.Usable() {
				continue
			}
			graphs++
			for combo := range len(alphabet) * len(alphabet) * len(alphabet) {
				var run []StepRecord
				for i, k := 0, combo; i < 3; i, k = i+1, k/len(alphabet) {
					if r := alphabet[k%len(alphabet)]; r != (StepRecord{}) {
						r.Step = ids[i]
						run = append(run, r)
					}
				}
				checkRun(t, steps, g, m, run, false)
				checkRun(t, steps, g, m, run, true)
				runs++
				switch st := g.Progress(run, false); {
				case st.Code == CodeRunNotSequential:
					sequential++
				case st.Status == RunRefused:
					refused++
				}
			}
		}
	}
	if graphs != 160 || runs != 160*729 || refused < 1_000 || sequential < 1_000 {
		t.Fatalf("%d graphs, %d runs, %d refused, %d of them for their order: the walk is too small to mean anything", graphs, runs, refused, sequential)
	}
}

// ---- size ----------------------------------------------------------------

// The graph functions do work in proportion to the steps and edges. A
// quadratic step would need ten thousand million operations on these inputs
// and cannot finish in the time allowed, on any machine.
func TestStepGraphStaysLinear(t *testing.T) {
	const n = 100_000
	const allowed = 20 * time.Second
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprintf("s%d", i)
	}
	timed := func(name string, f func()) {
		t.Helper()
		start := time.Now()
		f()
		if d := time.Since(start); d > allowed {
			t.Errorf("%s took %v", name, d)
		}
	}

	// The exported constructor refuses the list by its length alone.
	chain := make([]StepDecl, n)
	for i := range chain {
		chain[i] = next(ids[i])
	}
	if g := NewStepGraph(chain); g.Problem() != CodeStepsLimit || len(g.Steps()) != 0 {
		t.Fatalf("%d steps: problem %q", n, g.Problem())
	}

	// With the limit lifted: a chain as deep as it is long.
	timed("a chain", func() {
		g := newStepGraph(chain, n, MaxStepDependencies, nil)
		if !g.Usable() || len(g.Order()) != n {
			t.Fatalf("chain: problem %q", g.Problem())
		}
		if req, _ := g.Requires(ids[n-1]); len(req) != n-1 {
			t.Fatalf("the last step requires %d steps", len(req))
		}
		if g.Independent(ids[0], ids[n-1]) {
			t.Fatal("the ends of a chain are independent")
		}
		run := make([]StepRecord, n/2)
		for i := range run {
			run[i] = StepRecord{Step: ids[i], Phase: PhaseTerminated, Condition: ConditionConfirmed}
		}
		for _, concurrent := range []bool{false, true} {
			st := g.Progress(run, concurrent)
			if st.Status != RunActive || !slices.Equal(st.Enactable, []string{ids[n/2]}) {
				t.Fatalf("half the chain done: %q %v", st.Status, st.Enactable)
			}
		}
	})

	// The same chain written backwards: every edge points forward, and the
	// order of enactment is the reverse of the declaration.
	timed("a reversed chain", func() {
		steps := make([]StepDecl, n)
		for i := range steps {
			steps[i] = step(ids[i])
			if i+1 < n {
				steps[i].DependsOn = List(ids[i+1])
			}
		}
		g := newStepGraph(steps, n, MaxStepDependencies, nil)
		order := g.Order()
		if !g.Usable() || len(order) != n || order[0] != ids[n-1] || order[n-1] != ids[0] {
			t.Fatalf("reversed chain: problem %q", g.Problem())
		}
	})

	// One cycle through every step: the search must not recurse.
	timed("a cycle", func() {
		steps := slices.Clone(chain)
		steps[0].DependsOn = List(ids[n-1])
		g := newStepGraph(steps, n, MaxStepDependencies, nil)
		if g.Problem() != CodeStepsCycle || len(g.Cycles()) != 1 || len(g.Cycles()[0]) != n {
			t.Fatalf("cycle: problem %q, %d cycles", g.Problem(), len(g.Cycles()))
		}
	})

	// A dense graph: every step depends on all before it, two million edges.
	timed("a dense graph", func() {
		const m = 2000
		steps := make([]StepDecl, m)
		for i := range steps {
			steps[i] = step(ids[i], ids[:i]...)
		}
		if g := NewStepGraph(steps); g.Problem() != CodeStepsLimit {
			t.Fatalf("dense graph through the exported constructor: problem %q", g.Problem())
		}
		if g := newStepGraph(steps, m, MaxStepDependencies, nil); g.Problem() != CodeStepDependsOnLimit {
			t.Fatalf("dense graph with the step limit lifted: problem %q", g.Problem())
		}
		g := newStepGraph(steps, m, m, nil)
		if !g.Usable() || !slices.Equal(g.Order(), ids[:m]) {
			t.Fatalf("dense graph: problem %q", g.Problem())
		}
		if st := g.Progress(nil, true); !slices.Equal(st.Enactable, ids[:1]) {
			t.Fatalf("dense graph: enactable %v", st.Enactable)
		}
	})

	// A dense graph at the exported limits is the largest input that is read.
	timed("the largest graph that is read", func() {
		steps := make([]StepDecl, MaxSteps)
		for i := range steps {
			steps[i] = step(ids[i], ids[max(0, i-MaxStepDependencies):i]...)
		}
		g := NewStepGraph(steps)
		if !g.Usable() {
			t.Fatalf("problem %q", g.Problem())
		}
		for _, id := range ids[:MaxSteps] {
			g.Requires(id)
		}
	})

	// The work is also counted, so that the bound does not rest on a clock.
	// Every second step takes the default right after a step that declares
	// depends_on, and the first step is one that nothing depends on: each
	// of those steps gets the warning that the default skips a branch. At
	// the largest size that is read, and at n with the limit lifted, the
	// steps and edges visited stay within six times their number. A walk of
	// the graph for each warning would visit a quarter of the square of the
	// steps: 65,000 visits at 512 steps, where 6,132 are allowed.
	for _, size := range []int{MaxSteps, n} {
		steps := make([]StepDecl, size)
		steps[0], steps[1] = step(ids[0]), step(ids[1])
		for i := 2; i < size; i++ {
			if steps[i] = next(ids[i]); i%2 == 1 {
				steps[i] = step(ids[i], ids[i-1])
			}
		}
		var ops int
		g := newStepGraph(steps, size, MaxStepDependencies, &ops)
		warnings := 0
		for _, d := range g.Diagnostics() {
			if d.Code != CodeStepDefaultSkipsBranch {
				continue
			}
			if warnings++; d.Ref != ids[0] || d.Index%2 != 0 {
				t.Fatalf("%d steps: warning %+v", size, d)
			}
		}
		edges := size - 2
		if !g.Usable() || warnings != (size-1)/2 {
			t.Fatalf("%d steps: problem %q, %d warnings, want %d", size, g.Problem(), warnings, (size-1)/2)
		}
		if limit := 6 * (size + edges); ops > limit {
			t.Errorf("%d steps and %d edges: %d visits, more than %d", size, edges, ops, limit)
		}
		// The walk behind Requires is counted too: one walk visits each
		// step and edge once.
		ops = 0
		if req, _ := g.Requires(ids[size-1]); len(req) != size-2 {
			t.Fatalf("%d steps: the last step requires %d steps", size, len(req))
		}
		if ops > size+edges {
			t.Errorf("%d steps: one walk made %d visits", size, ops)
		}
	}
}

// SPEC.md:2015-2016: without concurrency, steps are enacted in declaration
// order. The run then acts on one step or waits on one step: the first that
// is not settled. Every later step is pending behind it, also one whose own
// grant request is pending, and a later step that has begun makes the
// records those of another kind of run.
func TestSequentialRunActsOnOneStep(t *testing.T) {
	g := NewStepGraph([]StepDecl{
		next("a"),
		{ID: "b", Uses: String("u"), SuccessCondition: true, DependsOn: List("a"), OnFailure: String("escalate")},
		step("c", "a"),
		step("d", "c"),
	})
	done := StepRecord{Step: "a", Phase: PhaseTerminated, Condition: ConditionConfirmed}
	status := func(st RunState, id string) StepState {
		for _, s := range st.Steps {
			if s.ID == id {
				return s
			}
		}
		return StepState{}
	}
	behind := func(st RunState, id, head string) bool {
		s := status(st, id)
		return s.Status == StepPending && s.Code == "" && slices.Equal(s.BlockedBy, []Blocker{{Step: head, Code: CodeStepNotNext}})
	}
	for _, c := range []struct {
		name               string
		run                []StepRecord
		enactable, waiting []string
		status             RunStatus
		// concurrentWaiting is WaitingOn for the same records with
		// concurrency.
		concurrentEnactable, concurrentWaiting []string
	}{
		{
			"a later step has its request pending", []StepRecord{done, {Step: "c", Approval: GrantPending}},
			[]string{"b"}, nil, RunActive, []string{"b"}, []string{"c"},
		},
		{
			"the head has its request pending", []StepRecord{done, {Step: "b", Approval: GrantPending}},
			nil, []string{"b"}, RunWaiting, []string{"c"}, []string{"b"},
		},
		{
			"both have a request pending", []StepRecord{done, {Step: "b", Approval: GrantPending}, {Step: "c", Approval: GrantPending}},
			nil, []string{"b"}, RunWaiting, nil, []string{"b", "c"},
		},
		{
			"the head failed and escalates, a later request is pending",
			[]StepRecord{done, {Step: "b", Phase: PhaseAbnormal}, {Step: "c", Approval: GrantPending}},
			nil, []string{"b"}, RunWaiting, nil, []string{"b", "c"},
		},
		{
			"the head is unverified", []StepRecord{done, {Step: "b", Phase: PhaseTerminated, Condition: ConditionNotEvaluated}},
			nil, []string{"b"}, RunWaiting, []string{"c"}, []string{"b"},
		},
	} {
		st := g.Progress(c.run, false)
		if st.Status != c.status || !slices.Equal(st.Enactable, c.enactable) || !slices.Equal(st.WaitingOn, c.waiting) {
			t.Errorf("%s: %q, enactable %v, waiting on %v", c.name, st.Status, st.Enactable, st.WaitingOn)
		}
		if !behind(st, "c", "b") {
			t.Errorf("%s: c is %+v, want pending behind b", c.name, status(st, "c"))
		}
		// d waits for c, which has not completed: it is told nothing else.
		if d := status(st, "d"); d.Status != StepPending || !slices.Equal(d.BlockedBy, []Blocker{{Step: "c", Code: CodeStepDependencyNotComplete}}) {
			t.Errorf("%s: d is %+v", c.name, d)
		}
		with := g.Progress(c.run, true)
		if !slices.Equal(with.Enactable, c.concurrentEnactable) || !slices.Equal(with.WaitingOn, c.concurrentWaiting) {
			t.Errorf("%s, with concurrency: enactable %v, waiting on %v", c.name, with.Enactable, with.WaitingOn)
		}
	}

	// A later step that has begun: the records are refused without
	// concurrency and read with it.
	for name, later := range map[string]StepRecord{
		"running":    {Step: "c", Phase: PhaseRunning},
		"completed":  {Step: "c", Phase: PhaseTerminated, Condition: ConditionConfirmed},
		"unverified": {Step: "c", Phase: PhaseTerminated},
	} {
		for head, record := range map[string][]StepRecord{
			"not begun":       nil,
			"running":         {{Step: "b", Phase: PhaseRunning}},
			"unverified":      {{Step: "b", Phase: PhaseTerminated}},
			"suspended":       {{Step: "b", Phase: PhaseTimedOut}},
			"request pending": {{Step: "b", Approval: GrantPending}},
		} {
			run := append([]StepRecord{done}, record...)
			run = append(run, later)
			if st := g.Progress(run, false); st.Status != RunRefused || st.Code != CodeRunNotSequential || st.Subject != "c" {
				t.Errorf("c %s while b is %s: %+v", name, head, st)
			}
			if st := g.Progress(run, true); st.Status == RunRefused {
				t.Errorf("c %s while b is %s, with concurrency: %+v", name, head, st)
			}
		}
	}
	// A step that is settled is passed: completed, failed with continue,
	// or blocked.
	passed := NewStepGraph([]StepDecl{
		{ID: "a", Uses: String("u"), SuccessCondition: true, OnFailure: String("continue")},
		next("b"),
		step("c"),
	})
	st := passed.Progress([]StepRecord{{Step: "a", Phase: PhaseAbnormal}, {Step: "c", Phase: PhaseRunning}}, false)
	if st.Status != RunActive || len(st.Enactable) != 0 || !slices.Equal(st.WaitingOn, []string{"c"}) {
		t.Errorf("a failed with continue, b blocked, c running: %+v", st)
	}
}

// More records than steps are not read past the first that cannot belong.
func TestRunRecordsAreBounded(t *testing.T) {
	g := NewStepGraph([]StepDecl{next("a"), next("b")})
	run := make([]StepRecord, 1_000_000)
	for i := range run {
		run[i].Step = "a"
	}
	if st := g.Progress(run, false); st.Status != RunRefused || st.Code != CodeRunDuplicateRecord {
		t.Errorf("run %+v", st)
	}
}

// The default joins the step before only (SPEC.md:2010-2012). Where a step
// takes it right after a step that declares depends_on, a branch that
// nothing waits for is named.
func TestStepsDefaultAfterABranchIsReported(t *testing.T) {
	for _, c := range []struct {
		name  string
		steps []StepDecl
		want  string // "step ref", "" for no warning
	}{
		{"a chain of defaults", []StepDecl{next("a"), next("b"), next("c")}, ""},
		{"two branches and a default", []StepDecl{next("a"), step("b", "a"), step("c", "a"), next("d")}, "d b"},
		{"the branches are joined by name", []StepDecl{next("a"), step("b", "a"), step("c", "a"), step("j", "b", "c"), next("d")}, ""},
		{"a second root", []StepDecl{next("a"), step("b"), next("c")}, "c a"},
		{"the step before is the only other", []StepDecl{step("a"), next("b")}, ""},
		{"an explicit chain, then the default", []StepDecl{next("a"), step("b", "a"), next("c")}, ""},
		{"once, where the default resumes", []StepDecl{next("a"), step("b"), next("c"), next("d")}, "c a"},
		{"a later step joins the branch", []StepDecl{next("a"), step("b"), next("c"), step("d", "a", "c")}, ""},
	} {
		g := NewStepGraph(c.steps)
		got := ""
		for _, d := range g.Diagnostics() {
			if d.Code == CodeStepDefaultSkipsBranch {
				if got != "" || d.Severity != SeverityWarning {
					t.Errorf("%s: more than one warning, or not a warning: %+v", c.name, d)
				}
				got = d.Subject + " " + d.Ref
			}
		}
		if got != c.want || !g.Usable() {
			t.Errorf("%s: warning %q, want %q (problem %q)", c.name, got, c.want, g.Problem())
		}
	}
}
