package governance

import (
	"fmt"
	"slices"
	"testing"
)

// testPlaybook is a granted playbook of two steps, each using a granted
// skill with a scope, in a manifest with the fixed scale.
func testPlaybook() (Playbook, Declarations) {
	p := Playbook{
		Unit:  Unit{ID: "pb", Kind: KindPlaybook, LoadEligible: Bool(true)},
		Scope: &Scope{Deny: Tokens{Tools: []string{"shell.exec"}}},
		Steps: []StepDecl{
			{ID: "one", Uses: String("reader"), SuccessCondition: true, Level: Level("observe")},
			{ID: "two", Uses: String("writer"), SuccessCondition: true, Level: Level("commit")},
		},
		Targets: map[string]StepTarget{
			"reader": {Unit: Unit{ID: "reader", Kind: KindSkill, LoadEligible: Bool(true)}, Scope: &Scope{Allow: Tokens{Tools: []string{"fs.read"}}}},
			"writer": {Unit: Unit{ID: "writer", Kind: KindSkill, LoadEligible: Bool(true)}, Scope: &Scope{Allow: Tokens{Tools: []string{"fs.write"}, Paths: []string{"out/**"}}}},
		},
	}
	d := Declarations{
		Scale: StandardScale(),
		Units: []Entity{{ID: "pb"}, {ID: "reader"}, {ID: "writer"}},
	}
	return p, d
}

func reasonCodes(e Enactment) []Code {
	var out []Code
	for _, r := range e.Reasons {
		out = append(out, r.Code)
	}
	return out
}

var completedOne = []StepRecord{{Step: "one", Phase: PhaseTerminated, Condition: ConditionConfirmed}}

func TestEnactmentOfAPlainPlaybook(t *testing.T) {
	p, d := testPlaybook()
	pl := CheckPlaybook(p, Check(d))
	if !pl.Enactable() || len(pl.Diagnostics()) != 0 || pl.InlineSteps() != 0 || !pl.ScopeVerifiable() {
		t.Fatalf("plan: enactable %v, diagnostics %v", pl.Enactable(), pl.Diagnostics())
	}
	e := pl.Enactment(StepQuery{Step: "one"})
	if !e.Enactable() || e.Authority.Level != "observe" || e.Status != StepReady || e.Run != RunActive {
		t.Errorf("step one: %+v", e)
	}
	e = pl.Enactment(StepQuery{Step: "two"})
	if e.Verdict != EnactWait || !slices.Equal(reasonCodes(e), []Code{CodeStepDependencyNotComplete}) {
		t.Errorf("step two before one: %q %v", e.Verdict, reasonCodes(e))
	}
	e = pl.Enactment(StepQuery{Step: "two", Run: completedOne})
	if !e.Enactable() || e.Authority.Level != "commit" {
		t.Errorf("step two after one: %q %v", e.Verdict, reasonCodes(e))
	}
}

// A playbook that cannot be enacted as written is refused before its first
// step, in every state of a run.
func TestEnactmentRefusesEveryStepOfABlockedPlaybook(t *testing.T) {
	p, d := testPlaybook()
	p.Steps[1].Timeout = String("soon")
	pl := CheckPlaybook(p, Check(d))
	if pl.Enactable() {
		t.Fatal("the plan is enactable")
	}
	for _, run := range [][]StepRecord{nil, completedOne, {{Step: "one", Phase: PhaseRunning}}} {
		for _, id := range []string{"one", "two"} {
			e := pl.Enactment(StepQuery{Step: id, Run: run, Concurrent: true})
			if e.Verdict == EnactNow || e.Verdict == EnactWait || e.Verdict == EnactSuspend {
				t.Errorf("step %q with run %v: verdict %q", id, run, e.Verdict)
			}
		}
	}
	e := pl.Enactment(StepQuery{Step: "one"})
	if len(e.Reasons) != 1 || e.Reasons[0].Code != CodePlaybookNotEnactable || e.Reasons[0].Step != "two" || !e.Reasons[0].Final {
		t.Errorf("step one: %+v", e.Reasons)
	}
}

// The plan asks about authority with the playbook and the used unit as
// subjects. A unit the declarations do not list cannot be resolved, and
// that is no authority, never an unconstrained one.
func TestCheckPlaybookUnitsMustBeDeclared(t *testing.T) {
	p, d := testPlaybook()
	d.Units = d.Units[:2] // writer is not listed
	pl := CheckPlaybook(p, Check(d))
	reasons := pl.StaticReasons()
	if pl.Enactable() || len(reasons[0]) != 0 || len(reasons[1]) != 1 || reasons[1][0].Code != CodeReferenceUnknown {
		t.Errorf("static reasons %+v", reasons)
	}
}

// Authority levels are optional. With no scale and no level anywhere the
// result is unconstrained, which the caller can see, and the step is not
// refused for it.
func TestEnactmentWithNoAuthorityDeclared(t *testing.T) {
	p, d := testPlaybook()
	d.Scale = Scale{}
	p.Steps[0].Level, p.Steps[1].Level = OptLevel{}, OptLevel{}
	pl := CheckPlaybook(p, Check(d))
	e := pl.Enactment(StepQuery{Step: "one"})
	if !e.Enactable() || e.Authority.Status != StatusUnconstrained {
		t.Errorf("verdict %q, authority %q, reasons %v", e.Verdict, e.Authority.Status, reasonCodes(e))
	}
	// SPEC.md:2089-2090: the two steps omit their level and their units
	// allow something.
	n := 0
	for _, dg := range pl.Diagnostics() {
		if dg.Code == CodeStepLevelOmitted && dg.Severity == SeverityWarning {
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d warnings for an omitted level, want 2", n)
	}
}

// SPEC.md:1991-1993: the tenant's ceiling, the task type's and the agent's
// authority are sources of the minimum. The caller adds them.
func TestEnactmentTakesTheLowestOfEverySource(t *testing.T) {
	p, d := testPlaybook()
	d.TaskTypes = []Entity{{ID: "release", Level: Level("prepare")}}
	d.Agents = []Entity{{ID: "bot", Level: Level("suggest")}}
	pl := CheckPlaybook(p, Check(d))
	q := StepQuery{Step: "two", Run: completedOne}

	e := pl.Enactment(q)
	if e.Authority.Level != "commit" {
		t.Errorf("the step alone: %q", e.Authority.Level)
	}
	q.Subjects = []Subject{{Kind: RefTaskType, ID: "release"}}
	if e = pl.Enactment(q); e.Authority.Level != "prepare" {
		t.Errorf("with the task type: %q", e.Authority.Level)
	}
	q.Subjects = append(q.Subjects, Subject{Kind: RefAgent, ID: "bot"})
	if e = pl.Enactment(q); e.Authority.Level != "suggest" {
		t.Errorf("with the agent: %q", e.Authority.Level)
	}
	q.Levels = []InlineLevel{{Label: "tenant", Level: Level("explain")}}
	e = pl.Enactment(q)
	if e.Authority.Level != "explain" || !slices.Equal(e.Authority.Binding, []SourceRef{{Origin: OriginInline, ID: "tenant"}}) {
		t.Errorf("with the tenant ceiling: %q %v", e.Authority.Level, e.Authority.Binding)
	}
	if !e.Enactable() {
		t.Errorf("a low level alone refuses nothing: %v", reasonCodes(e))
	}
	// An agent the manifest does not declare is no authority.
	q.Subjects = []Subject{{Kind: RefAgent, ID: "stranger"}}
	e = pl.Enactment(q)
	if e.Verdict != EnactRefused || !slices.Equal(reasonCodes(e), []Code{CodeReferenceUnknown}) || e.Reasons[0].Final {
		t.Errorf("an undeclared agent: %q %v", e.Verdict, reasonCodes(e))
	}
}

// SPEC.md:2139-2141: the playbook's deny applies to inline steps too. The
// step is refused for eligibility anyway; the prohibited attempt is still
// found and named.
func TestEnactmentPlaybookDenyReachesAnInlineStep(t *testing.T) {
	p, d := testPlaybook()
	p.Unit.LoadEligible = OptBool{}
	p.Steps[0] = StepDecl{ID: "one", Action: true, SuccessCondition: true}
	pl := CheckPlaybook(p, Check(d))
	if pl.InlineSteps() != 1 || pl.ScopeVerifiable() {
		t.Fatalf("inline steps %d, scope verifiable %v", pl.InlineSteps(), pl.ScopeVerifiable())
	}
	e := pl.Enactment(StepQuery{Step: "one", Attempts: []Attempt{
		{Dimension: DimensionTools, Token: "shell.exec"},
		{Dimension: DimensionTools, Token: "anything.else"},
	}})
	if len(e.Scope) != 2 || !e.Scope[0].Prohibited() || e.Scope[0].Source != DenyPlaybook || e.Scope[1].Verdict != VerdictUnbounded {
		t.Fatalf("scope decisions %+v", e.Scope)
	}
	want := []Code{CodePlaybookNotEligible, CodePlaybookNotEnactable, CodeScopeDeny}
	if e.Verdict != EnactRefused || !slices.Equal(reasonCodes(e), want) {
		t.Errorf("verdict %q reasons %v, want %v", e.Verdict, reasonCodes(e), want)
	}
}

// A used unit with no action_scope allows nothing (SPEC §4.3a).
func TestEnactmentAttemptAgainstAUnitWithoutScope(t *testing.T) {
	p, d := testPlaybook()
	t1 := p.Targets["reader"]
	t1.Scope = nil
	p.Targets["reader"] = t1
	pl := CheckPlaybook(p, Check(d))
	e := pl.Enactment(StepQuery{Step: "one", Attempts: []Attempt{{Dimension: DimensionTools, Token: "fs.read"}}})
	if !slices.Contains(reasonCodes(e), CodeScopeAbsent) || !slices.Contains(reasonCodes(e), CodeStepTargetIneligible) {
		t.Errorf("reasons %v", reasonCodes(e))
	}
}

// StepTarget.Unit.HasActionScope is taken from Scope, so the two cannot
// disagree.
func TestCheckPlaybookScopeDecidesHasActionScope(t *testing.T) {
	p, d := testPlaybook()
	t1 := p.Targets["reader"]
	t1.Scope, t1.Unit.HasActionScope = nil, true
	p.Targets["reader"] = t1
	if pl := CheckPlaybook(p, Check(d)); pl.Enactable() || pl.ScopeVerifiable() {
		t.Error("a granted skill with no scope passed as eligible")
	}
}

func TestEnactmentAttemptsLimit(t *testing.T) {
	p, d := testPlaybook()
	pl := CheckPlaybook(p, Check(d))
	attempts := slices.Repeat([]Attempt{{Dimension: DimensionTools, Token: "fs.read"}}, MaxAttempts)
	if e := pl.Enactment(StepQuery{Step: "one", Attempts: attempts}); !e.Enactable() || len(e.Scope) != MaxAttempts {
		t.Errorf("MaxAttempts attempts: %q", e.Verdict)
	}
	attempts = append(attempts, attempts[0])
	e := pl.Enactment(StepQuery{Step: "one", Attempts: attempts})
	if e.Verdict != EnactRefused || !slices.Equal(reasonCodes(e), []Code{CodeStepAttemptsLimit}) || len(e.Scope) != 0 {
		t.Errorf("MaxAttempts+1 attempts: %q %v", e.Verdict, reasonCodes(e))
	}
}

// A plan allows something only when CheckPlaybook made it. The zero value,
// and a plan with a graph and no static check behind it, are refused with
// one code, and asking them about a step does not panic.
func TestPlanNotMadeByCheckPlaybookIsRefused(t *testing.T) {
	graph := NewStepGraph([]StepDecl{{ID: "a", Action: true, SuccessCondition: true}})
	if !graph.Usable() {
		t.Fatalf("graph: %q", graph.Problem())
	}
	checked := CheckPlaybook(Playbook{
		Unit:    Unit{ID: "p", Kind: KindPlaybook, LoadEligible: Bool(true)},
		Steps:   []StepDecl{{ID: "a", Uses: String("s"), SuccessCondition: true}},
		Targets: map[string]StepTarget{"s": {Unit: Unit{ID: "s", Kind: KindSkill, LoadEligible: Bool(true)}, Scope: &Scope{}}},
	}, Check(Declarations{Units: []Entity{{ID: "p"}, {ID: "s"}}}))
	if !checked.Checked() || !checked.Enactable() || !checked.Enactment(StepQuery{Step: "a"}).Enactable() {
		t.Fatalf("the checked plan must be enactable for this test to mean anything: %+v", checked.Enactment(StepQuery{Step: "a"}))
	}
	// Each of these has a part of the checked plan and not all of it. Only
	// code inside the package can write them; the fields are unexported.
	withoutStatic, withoutSteps, unchecked := checked, checked, checked
	withoutStatic.static = nil
	withoutSteps.playbook.Steps = nil
	unchecked.checked = false
	for name, pl := range map[string]Plan{
		"the zero value":             {},
		"a graph alone":              {graph: graph},
		"marked checked, no checks":  {checked: true, graph: graph},
		"a checked plan, unmarked":   unchecked,
		"the static reasons missing": withoutStatic,
		"the declarations missing":   withoutSteps,
	} {
		if pl.Enactable() {
			t.Errorf("%s: enactable", name)
		}
		for _, step := range []string{"a", "", "nope"} {
			e := pl.Enactment(StepQuery{Step: step, Concurrent: true})
			if e.Enactable() || e.Verdict != EnactRefused || e.Run != RunRefused || !slices.Equal(reasonCodes(e), []Code{CodePlanNotChecked}) {
				t.Errorf("%s, step %q: %+v", name, step, e)
			}
			if e.Authority.Status == StatusUnconstrained || e.Authority.Status == StatusLevel || e.Authority.Rank() != RankNone {
				t.Errorf("%s: authority %+v", name, e.Authority)
			}
		}
	}
	var zero Plan
	if zero.Checked() || zero.Graph().Usable() || len(zero.StaticReasons()) != 0 || len(zero.Diagnostics()) != 0 ||
		zero.InlineSteps() != 0 || zero.ScopeVerifiable() {
		t.Errorf("zero plan: %+v", zero)
	}
}

func TestCheckPlaybookOverTheStepLimit(t *testing.T) {
	p, d := testPlaybook()
	for i := range MaxSteps {
		p.Steps = append(p.Steps, StepDecl{ID: fmt.Sprintf("s%d", i), Uses: String("reader"), SuccessCondition: true})
	}
	pl := CheckPlaybook(p, Check(d))
	if pl.Enactable() || pl.Graph().Problem() != CodeStepsLimit || len(pl.StaticReasons()) != 0 || len(pl.Diagnostics()) != 1 {
		t.Fatalf("problem %q, %d diagnostics", pl.Graph().Problem(), len(pl.Diagnostics()))
	}
	if e := pl.Enactment(StepQuery{Step: "one"}); e.Verdict != EnactRefused || !slices.Equal(reasonCodes(e), []Code{CodeStepsLimit}) {
		t.Errorf("verdict %q reasons %v", e.Verdict, reasonCodes(e))
	}
}

// The plan is a value of its own: what the caller does with its playbook
// afterwards does not change an answer.
func TestPlanDoesNotShareTheCallersLists(t *testing.T) {
	p, d := testPlaybook()
	pl := CheckPlaybook(p, Check(d))
	p.Steps[0].Uses = String("writer")
	delete(p.Targets, "reader")
	d.Units[0].Level = Level("nope")
	if e := pl.Enactment(StepQuery{Step: "one"}); !e.Enactable() {
		t.Errorf("verdict %q reasons %v", e.Verdict, reasonCodes(e))
	}
}

// SPEC.md:2144-2145. For paths only the containments that need no pattern
// algebra count (GA-36).
func TestSelfNullified(t *testing.T) {
	for _, c := range []struct {
		dim   Dimension
		allow []string
		deny  [][]string
		want  bool
	}{
		{DimensionTools, []string{"a"}, [][]string{{"a"}}, true},
		{DimensionTools, []string{"a", "b"}, [][]string{{"a"}, {"b"}}, true},
		{DimensionTools, []string{"a", "b"}, [][]string{{"a"}}, false},
		{DimensionTools, nil, [][]string{{"a"}}, false},
		{DimensionTools, []string{"a"}, nil, false},
		{DimensionTools, []string{"a/b"}, [][]string{{"a/**"}}, false},
		{DimensionCapabilities, []string{"network"}, [][]string{{"network"}}, true},
		{DimensionPaths, []string{"a/b/**"}, [][]string{{"a/**"}}, true},
		{DimensionPaths, []string{"a/b.txt"}, [][]string{{"**"}}, true},
		{DimensionPaths, []string{"a/*.txt"}, [][]string{{"a/*.txt"}}, true},
		{DimensionPaths, []string{"ab/c"}, [][]string{{"a/**"}}, false},
		{DimensionPaths, []string{"a/b"}, [][]string{{"a/*"}}, false},
		{DimensionPaths, []string{"a/b"}, [][]string{{"*/**"}}, false},
		{DimensionPaths, []string{"a/**"}, [][]string{{"a/b/**"}}, false},
		// Held in fact, and not reported: the text before "**" has a
		// wildcard, and the lint does no pattern algebra.
		{DimensionPaths, []string{"*/secrets/prod"}, [][]string{{"*/secrets/**"}}, false},
	} {
		if got := selfNullified(c.dim, c.allow, c.deny...); got != c.want {
			t.Errorf("selfNullified(%s, %v, %v) = %v, want %v", c.dim, c.allow, c.deny, got, c.want)
		}
	}
}

// The lint is sound: where it reports a paths dimension as self-nullified,
// no path the allowlist matches escapes the deny list.
func TestSelfNullifiedIsSoundForPaths(t *testing.T) {
	entries := []string{"a/**", "a/b/**", "a/*.txt", "a/b.txt", "**", "b/**", "a/b/c"}
	paths := []string{"a/b.txt", "a/b/c", "a/b/c/d", "b/x", "a/x.txt", "c"}
	for _, allow := range entries {
		for _, deny := range entries {
			if !selfNullified(DimensionPaths, []string{allow}, []string{deny}) {
				continue
			}
			for _, path := range paths {
				if MatchPath(allow, path) && !MatchPath(deny, path) {
					t.Errorf("allow %q is reported as held by deny %q, and %q escapes", allow, deny, path)
				}
			}
		}
	}
}

func TestNestingCyclesLimits(t *testing.T) {
	many := make([]PlaybookUses, MaxPlaybooks)
	for i := range many {
		many[i] = PlaybookUses{ID: fmt.Sprintf("p%d", i), Uses: []string{fmt.Sprintf("p%d", i+1)}}
	}
	// A chain as deep as the limit, with no cycle.
	if cycles, code := NestingCycles(many); cycles != nil || code != "" {
		t.Errorf("a chain: %d cycles, code %q", len(cycles), code)
	}
	// Closed into one cycle through every playbook.
	many[MaxPlaybooks-1].Uses = []string{"p0"}
	if cycles, code := NestingCycles(many); len(cycles) != 1 || len(cycles[0]) != MaxPlaybooks || code != CodeNestingCycle {
		t.Errorf("a cycle: %d cycles, code %q", len(cycles), code)
	}
	if _, code := NestingCycles(append(many, PlaybookUses{ID: "one-more"})); code != CodeNestingLimit {
		t.Errorf("MaxPlaybooks+1 playbooks: code %q", code)
	}
	uses := slices.Repeat([]string{"x"}, MaxSteps+1)
	if _, code := NestingCycles([]PlaybookUses{{ID: "p", Uses: uses}}); code != CodeStepsLimit {
		t.Errorf("MaxSteps+1 uses: code %q", code)
	}
	// The first declaration of an id counts; a use of an id that is not a
	// playbook is no edge.
	cycles, _ := NestingCycles([]PlaybookUses{{ID: "p", Uses: []string{"skill"}}, {ID: "p", Uses: []string{"p"}}})
	if cycles != nil {
		t.Errorf("cycles %v", cycles)
	}
}

func TestStepLevelLabel(t *testing.T) {
	p, d := testPlaybook()
	e := CheckPlaybook(p, Check(d)).Enactment(StepQuery{Step: "one"})
	want := []SourceRef{{Origin: OriginInline, ID: StepLevelLabel("one")}}
	if StepLevelLabel("one") != "step:one" || !slices.Equal(e.Authority.Binding, want) {
		t.Errorf("binding %v", e.Authority.Binding)
	}
}

// TestEnactmentNeverExceedsItsParts takes the composed decision apart
// again. For every playbook of the vector file, every step, and every
// combination of records from a small alphabet: a step that is enactable is
// enactable under each rule asked on its own, and a step that is not has a
// reason with a code.
func TestEnactmentNeverExceedsItsParts(t *testing.T) {
	_, plans := loadEnactments(t)
	own, d := testPlaybook()
	plans["the test's own playbook"] = CheckPlaybook(own, Check(d))
	alphabet := []StepRecord{
		{},
		{Phase: PhaseRunning},
		{Phase: PhaseTerminated, Condition: ConditionConfirmed},
		{Phase: PhaseTerminated, Condition: ConditionNotEvaluated},
		{Phase: PhaseTerminated, Condition: ConditionNotConfirmed},
		{Phase: PhaseAbnormal},
		{Phase: PhaseAbnormal, FailureGrant: GrantGranted},
		{Approval: GrantPending},
		{Approval: GrantGranted},
		{Approval: GrantDenied},
		{Phase: PhaseTerminated, Condition: ConditionConfirmed, Approval: GrantGranted},
	}
	attempts := []Attempt{
		{Dimension: DimensionTools, Token: "shell.exec"}, {Dimension: DimensionTools, Token: "vcs.merge"},
		{Dimension: DimensionTools, Token: "ci.run"}, {Dimension: DimensionPaths, Token: "releases/archive/x"},
		{Dimension: DimensionPaths, Token: "releases/x"}, {Dimension: DimensionPaths, Token: "../x"},
		{Dimension: DimensionTools, Token: "docker.push"}, {Dimension: DimensionTools, Token: "chat.post"},
		{Dimension: DimensionTools, Token: "editor.write"}, {Dimension: DimensionTools, Token: "fs.read"},
	}
	checked, enacted, done, doneAndRefused := 0, 0, 0, 0
	for name, pl := range plans {
		steps := pl.playbook.Steps
		if len(steps) > 3 {
			t.Fatalf("%s: the test walks playbooks of up to three steps", name)
		}
		combos := 1
		for range steps {
			combos *= len(alphabet)
		}
		for c := range combos {
			var run []StepRecord
			for i, k := 0, c; i < len(steps); i, k = i+1, k/len(alphabet) {
				if r := alphabet[k%len(alphabet)]; r != (StepRecord{}) {
					r.Step = steps[i].ID
					run = append(run, r)
				}
			}
			for _, concurrent := range []bool{false, true} {
				st := pl.Graph().Progress(run, concurrent)
				for i, s := range steps {
					// Every state is asked without attempts, and with one
					// or two of them in turn.
					q := StepQuery{Step: s.ID, Run: run, Concurrent: concurrent}
					if pick := (c + i) % (len(attempts) + 2); pick < len(attempts) {
						q.Attempts = attempts[pick:min(pick+2, len(attempts))]
					}
					if c%3 == 0 {
						q.Required = String("commit")
					}
					e := pl.Enactment(q)
					checked++
					for _, r := range e.Reasons {
						if r.Code == "" || r.Effect != EffectRefuse && r.Effect != EffectSuspend && r.Effect != EffectWait {
							t.Fatalf("%s/%s: a reason without a code or an effect: %+v", name, s.ID, r)
						}
						if r.Final && r.Effect != EffectRefuse {
							t.Fatalf("%s/%s: a final reason that is not a refusal: %+v", name, s.ID, r)
						}
					}
					if (len(e.Reasons) == 0) != e.Enactable() {
						t.Fatalf("%s/%s: verdict %q with reasons %v", name, s.ID, e.Verdict, reasonCodes(e))
					}
					// The verdict is the strictest effect among the reasons,
					// except that a completed step is "done".
					if want := verdict(e.Reasons); e.Verdict != want && e.Verdict != EnactDone {
						t.Fatalf("%s/%s: verdict %q, the reasons %v give %q", name, s.ID, e.Verdict, reasonCodes(e), want)
					}
					if e.Verdict == EnactDone {
						// "done" stands for a refusal: it is never a
						// permission, and the reason says the step completed.
						done++
						if e.Enactable() || e.Status != StepCompleted || verdict(e.Reasons) != EnactRefused ||
							!slices.ContainsFunc(e.Reasons, func(r Reason) bool { return r.Code == CodeStepCompleted && r.Effect == EffectRefuse }) {
							t.Fatalf("%s/%s: done with %+v", name, s.ID, e)
						}
						if len(e.Reasons) > 1 {
							doneAndRefused++
						}
					}
					if !e.Enactable() {
						continue
					}
					enacted++
					use, target, _ := pl.use(i)
					switch {
					case !pl.Enactable():
						t.Fatalf("%s/%s: enactable in a playbook that is not", name, s.ID)
					case !slices.Contains(st.Enactable, s.ID):
						t.Fatalf("%s/%s: enactable, and the run allows %v", name, s.ID, st.Enactable)
					case !StepEnactable(pl.playbook.Unit, use):
						t.Fatalf("%s/%s: enactable, and not eligible", name, s.ID)
					case e.Authority.Status == StatusNone:
						t.Fatalf("%s/%s: enactable with no authority", name, s.ID)
					case q.Required.Set && CheckLevel(pl.decl.Scale(), e.Authority, q.Required.Value).Outcome != LevelWithinCeiling:
						t.Fatalf("%s/%s: enactable above its level %q", name, s.ID, e.Authority.Level)
					}
					for _, a := range q.Attempts {
						if dec := DecideStep(Step{PlaybookDeny: pl.deny(), Skill: target.Scope}, a); dec.Verdict != VerdictAllowed {
							t.Fatalf("%s/%s: enactable with attempt %v: %q", name, s.ID, a, dec.Code)
						}
					}
					rec := StepRecord{}
					for _, r := range run {
						if r.Step == s.ID {
							rec = r
						}
					}
					if slices.Contains(s.Escalation, string(TriggerRequiresApproval)) && rec.Approval != GrantGranted {
						t.Fatalf("%s/%s: enactable without its approval", name, s.ID)
					}
				}
			}
		}
	}
	if checked < 10_000 || enacted < 50 || done < 1_000 || doneAndRefused < 100 {
		t.Fatalf("%d decisions checked, %d enactable, %d done, %d of those with another refusal: the walk is too small to mean anything",
			checked, enacted, done, doneAndRefused)
	}
}

// A completed step gets the verdict "done" also when other refusals are
// found for it. The verdict is not a permission: the step is not enacted
// again, whatever else holds.
func TestEnactmentDoneIsNeverAPermission(t *testing.T) {
	p, d := testPlaybook()
	pl := CheckPlaybook(p, Check(d))
	both := append(slices.Clone(completedOne), StepRecord{Step: "two", Phase: PhaseAbnormal})
	for _, c := range []struct {
		name string
		q    StepQuery
		want []Code
	}{
		{"completed, the run goes on", StepQuery{Step: "one", Run: completedOne}, []Code{CodeStepCompleted}},
		{"completed, and the run aborted at a later step", StepQuery{Step: "one", Run: both}, []Code{CodeStepCompleted, CodeRunAborted}},
		{
			"completed, and asked with an attempt the playbook denies",
			StepQuery{Step: "one", Run: completedOne, Attempts: []Attempt{{Dimension: DimensionTools, Token: "shell.exec"}}},
			[]Code{CodeStepCompleted, CodeScopeDeny},
		},
		{
			"completed, and asked for a level above its cap",
			StepQuery{Step: "one", Run: completedOne, Required: String("commit")},
			[]Code{CodeStepCompleted, CodeBindingNotGrantable},
		},
	} {
		e := pl.Enactment(c.q)
		if e.Verdict != EnactDone || e.Enactable() || !slices.Equal(reasonCodes(e), c.want) {
			t.Errorf("%s: verdict %q, enactable %v, reasons %v", c.name, e.Verdict, e.Enactable(), reasonCodes(e))
		}
		for _, r := range e.Reasons {
			if r.Effect != EffectRefuse {
				t.Errorf("%s: reason %q has effect %q", c.name, r.Code, r.Effect)
			}
		}
	}
	// A run that is refused has no completed step: the records are not read.
	bad := append(slices.Clone(completedOne), StepRecord{Step: "nope"})
	if e := pl.Enactment(StepQuery{Step: "one", Run: bad}); e.Verdict != EnactRefused || e.Status != "" {
		t.Errorf("refused run: verdict %q status %q", e.Verdict, e.Status)
	}
}

// The verdict of a list of reasons: only the empty list allows, and an
// effect outside the vocabulary refuses.
func TestVerdictOfReasons(t *testing.T) {
	r := func(effects ...Effect) []Reason {
		var out []Reason
		for _, e := range effects {
			out = append(out, Reason{Code: "x", Effect: e})
		}
		return out
	}
	for _, c := range []struct {
		reasons []Reason
		want    EnactVerdict
	}{
		{nil, EnactNow},
		{r(EffectSuspend), EnactSuspend},
		{r(EffectWait), EnactWait},
		{r(EffectSuspend, EffectWait), EnactWait},
		{r(EffectWait, EffectSuspend), EnactWait},
		{r(EffectSuspend, EffectWait, EffectRefuse), EnactRefused},
		{r(EffectRefuse, EffectSuspend), EnactRefused},
		{r(""), EnactRefused},
		{r("allow"), EnactRefused},
		{r(EffectSuspend, ""), EnactRefused},
		{[]Reason{{}}, EnactRefused},
	} {
		if got := verdict(c.reasons); got != c.want {
			t.Errorf("%v: %q, want %q", c.reasons, got, c.want)
		}
	}
}

// SPEC.md:2055-2056: the declared scope is expected to be the union of the
// steps' scopes. It is compared only when the union is computable, and only
// on a playbook.
func TestCheckPlaybookDeclaredScopeAgainstTheUnion(t *testing.T) {
	exceeds := func(pl Plan) []string {
		var out []string
		for _, d := range pl.Diagnostics() {
			if d.Code == CodePlaybookScopeExceedsUnion {
				out = append(out, d.Ref)
			}
		}
		return out
	}
	p, d := testPlaybook()
	p.Scope.Allow = Tokens{Tools: []string{"fs.read", "fs.write"}, Paths: []string{"out/reports/**", "out/**"}}
	if got := exceeds(CheckPlaybook(p, Check(d))); len(got) != 0 {
		t.Errorf("a declared scope inside the union: %v", got)
	}
	p.Scope.Allow = Tokens{Tools: []string{"fs.read", "net.fetch"}, Paths: []string{"**"}, Capabilities: []string{"network"}}
	if got, want := exceeds(CheckPlaybook(p, Check(d))), []string{"tools:net.fetch", "paths:**", "capabilities:network"}; !slices.Equal(got, want) {
		t.Errorf("a declared scope beyond the union: %v, want %v", got, want)
	}

	// Not computable: unverified, and nothing is compared.
	q, _ := testPlaybook()
	q.Scope.Allow = p.Scope.Allow
	q.Steps[0] = StepDecl{ID: "one", Action: true, SuccessCondition: true}
	pl := CheckPlaybook(q, Check(d))
	codes := []Code{}
	for _, dg := range pl.Diagnostics() {
		codes = append(codes, dg.Code)
	}
	if len(exceeds(pl)) != 0 || !slices.Contains(codes, CodePlaybookScopeUnverified) {
		t.Errorf("an unverifiable declared scope: %v", codes)
	}
	// SPEC.md:2142: a playbook deny does not make the allow scope verified.
	q.Scope.Allow = Tokens{}
	if pl = CheckPlaybook(q, Check(d)); pl.ScopeVerifiable() {
		t.Error("a playbook with a deny and an inline step has a verifiable scope")
	}
}

// A list over its limit is not read by the lints, and is reported.
func TestCheckPlaybookScopeListsOverTheLimit(t *testing.T) {
	p, d := testPlaybook()
	tgt := p.Targets["reader"]
	tgt.Scope = &Scope{Allow: Tokens{Tools: slices.Repeat([]string{"x"}, MaxPatterns+1)}}
	p.Targets["reader"] = tgt
	p.Scope.Allow = Tokens{Tools: []string{"never.allowed"}}
	pl := CheckPlaybook(p, Check(d))
	var codes []Code
	for _, dg := range pl.Diagnostics() {
		codes = append(codes, dg.Code)
	}
	if !slices.Equal(codes, []Code{CodeScopeLimit}) {
		t.Errorf("codes %v", codes)
	}
	e := pl.Enactment(StepQuery{Step: "one", Attempts: []Attempt{{Dimension: DimensionTools, Token: "x"}}})
	if e.Verdict != EnactRefused || !slices.Equal(reasonCodes(e), []Code{CodeScopeLimit}) {
		t.Errorf("an attempt on the list: %q %v", e.Verdict, reasonCodes(e))
	}
}
