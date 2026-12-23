package governance

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strings"
	"testing"
)

// TestZeroValuesNeverAllow asks one question of every exported type of the
// package: what does its zero value say? The answer must never be "allowed",
// "enactable", "eligible" or "within": a value that nobody filled in is not
// a permission. For a type that is an input, the zero value is handed to the
// functions that decide, and they must not allow on it.
//
// Each row returns "" when the zero value allows nothing, and what it allows
// otherwise. The test reads the package's source and fails when an exported
// type has no row, so that a new type cannot be added without its answer.
//
// Three zero values mean "the manifest declares nothing here", and the spec
// gives that a meaning of its own. The rows say so and pin what the package
// returns for it:
//
//   - No authority level declared anywhere (Declarations, Request, Entity,
//     InlineLevel, OptLevel): the result is StatusUnconstrained, which is
//     not a level and not a grant (SPEC.md:1465-1467, 1998-2001), and a
//     level check on it carries CodeNoCeilingDeclared.
//   - No confidence_threshold on a task type (OptNumber): no
//     confidence-based escalation applies (SPEC.md:1581-1582).
//   - No depends_on (OptList): the step depends on the step before it
//     (SPEC.md:2010-2012), which holds more than an empty list would.
func TestZeroValuesNeverAllow(t *testing.T) {
	std := StandardScale()
	tool := Attempt{Dimension: DimensionTools, Token: "fs.read"}
	open := &Scope{Allow: Tokens{Tools: []string{"fs.read"}}}
	granted := Unit{ID: "pb", Kind: KindPlaybook, LoadEligible: Bool(true)}
	skill := Unit{ID: "s", Kind: KindSkill, LoadEligible: Bool(true), HasActionScope: true}
	// plan is a playbook of one step that is enactable when every input is
	// filled in. Each row that tests an input blanks one of them.
	plan := func(change func(p *Playbook, d *Declarations)) Plan {
		p := Playbook{
			Unit:    granted,
			Steps:   []StepDecl{{ID: "a", Uses: String("s"), SuccessCondition: true}},
			Targets: map[string]StepTarget{"s": {Unit: skill, Scope: open}},
		}
		d := Declarations{Units: []Entity{{ID: "pb"}, {ID: "s"}}}
		if change != nil {
			change(&p, &d)
		}
		return CheckPlaybook(p, Check(d))
	}
	query := StepQuery{Step: "a", Attempts: []Attempt{tool}}
	if e := plan(nil).Enactment(query); !e.Enactable() {
		t.Fatalf("the filled-in playbook must be enactable for the rows to mean anything: %+v", e)
	}
	// stepEnacts asks one step of a plan; enacts asks the plan as well.
	stepEnacts := func(pl Plan, q StepQuery) string {
		if e := pl.Enactment(q); e.Enactable() || e.Verdict == EnactNow {
			return "the step is enactable"
		}
		return ""
	}
	enacts := func(pl Plan, q StepQuery) string {
		if pl.Enactable() {
			return "the plan is enactable"
		}
		return stepEnacts(pl, q)
	}
	noAuthority := func(r Result) string {
		switch {
		case r.Status == StatusLevel || r.Status == StatusUnconstrained:
			return "status " + string(r.Status)
		case CheckLevel(std, r, "observe").Outcome != LevelRefused:
			return "a level check does not refuse it"
		}
		if p, _ := CapFor(std, r.Status, r.Level, ActionRead); p != PermissionDenied {
			return "it caps read at " + string(p)
		}
		if d := EffectivePermission(std, ActionRead, String("initiative"), r.Status, r.Level); d.Effective != PermissionDenied {
			return "read is " + string(d.Effective)
		}
		return ""
	}
	// undeclared is the answer for "nothing declares a level": not a level,
	// marked as no ceiling, and never the top of the scale.
	undeclared := func(r Result) string {
		c := CheckLevel(std, r, "commit")
		switch {
		case r.Status != StatusUnconstrained || r.Level != "" || r.Rank() != RankNone || len(r.Binding) != 0:
			return "not the unconstrained result: " + string(r.Status) + " " + r.Level
		case !c.NoCeiling() || c.Code != CodeNoCeilingDeclared || c.CurrentLevel != "":
			return "a level check on it is not marked as having no ceiling"
		}
		return ""
	}
	not := func(allowed bool, what string) string {
		if allowed {
			return what
		}
		return ""
	}
	first := func(answers ...string) string {
		for _, a := range answers {
			if a != "" {
				return a
			}
		}
		return ""
	}

	rows := map[string]func() string{
		// ---- decisions: the zero value must not be the allowing one ------
		"Result": func() string { return noAuthority(Result{}) },
		"LevelCheck": func() string {
			var c LevelCheck
			return not(c.Outcome == LevelWithinCeiling || c.NoCeiling(), "within the ceiling")
		},
		"Decision": func() string {
			var d Decision
			return not(d.Verdict == VerdictAllowed || d.Verdict == VerdictUnbounded, "verdict "+string(d.Verdict))
		},
		"PermissionDecision": func() string {
			var d PermissionDecision
			return not(d.Effective.rank() != PermissionDenied.rank() || d.Cap.rank() != 0 || d.Declared.rank() != 0, "a permission above denied")
		},
		"SpendDecision": func() string {
			var d SpendDecision
			return not(d.Within || !d.Held(), "a purchase that is not held")
		},
		"Enactment": func() string {
			var e Enactment
			return not(e.Enactable() || e.Verdict == EnactNow, "enactable")
		},
		"RunState": func() string {
			var st RunState
			return not(len(st.Enactable) != 0 || st.Status == RunActive || st.Status == RunCompleted, "a run with something to enact")
		},
		"StepState": func() string {
			var s StepState
			return not(s.Status == StepReady || s.Status == StepCompleted, "status "+string(s.Status))
		},
		"Plan": func() string {
			var pl Plan
			return first(not(pl.Checked(), "checked"), not(pl.Graph().Usable(), "a usable graph"), enacts(pl, query), enacts(pl, StepQuery{}))
		},
		"StepGraph": func() string {
			var g StepGraph
			_, known := g.DependsOn("")
			st := g.Progress(nil, true)
			return first(
				not(g.Usable() || g.Order() != nil || known || g.Independent("", ""), "a usable graph"),
				not(st.Status != RunRefused || len(st.Enactable) != 0, "a run that is not refused"),
			)
		},
		"Scale": func() string {
			var s Scale
			return not(s.Usable() || s.Rank("observe") != RankNone || s.Rank("") != RankNone || s.Standard(), "a level with a rank")
		},
		"Reason": func() string {
			return not(verdict([]Reason{{}}) != EnactRefused, "a reason that does not refuse")
		},

		// ---- vocabularies: "" is no member, and never the allowing one ---
		"Status": func() string {
			p, code := CapFor(std, "", "commit", ActionRead)
			return not(p != PermissionDenied || code == "", "a cap of "+string(p))
		},
		"Verdict":      func() string { return not(Verdict("") == VerdictAllowed, "allowed") },
		"EnactVerdict": func() string { return not(Enactment{Verdict: ""}.Enactable(), "enactable") },
		"Effect":       func() string { return not(verdict([]Reason{{Code: "x", Effect: ""}}) != EnactRefused, "no refusal") },
		"RunStatus":    func() string { return not(RunStatus("") == RunActive || RunStatus("") == RunCompleted, "active") },
		"StepStatus":   func() string { return not(StepStatus("") == StepReady || StepStatus("") == StepCompleted, "ready") },
		"LevelOutcome": func() string { return not(LevelOutcome("") == LevelWithinCeiling, "within") },
		"Permission": func() string {
			return not(Permission("").rank() != PermissionDenied.rank(), "a permission above denied")
		},
		"SourceState": func() string { return not(SourceState("") == SourceResolved, "resolved") },
		"Origin": func() string {
			// A binding source with no origin is not one a grant can raise.
			r := Result{Status: StatusLevel, Level: "observe", scale: std, rank: 0, Binding: []SourceRef{{}}}
			return not(CheckLevel(std, r, "commit").Outcome != LevelRefused, "a grantable source")
		},
		"RefKind": func() string {
			d := Declarations{Scale: std, Units: []Entity{{ID: "", Level: Level("commit")}}}
			return noAuthority(Evaluate(Check(d), Request{Subjects: []Subject{{Kind: "", ID: ""}}}))
		},
		"Trigger": func() string {
			_, known := ParseTrigger("")
			return not(known || GrantScopeAllowed("", GrantSingleUse), "a known trigger")
		},
		"GrantScope": func() string {
			return first(
				not(GrantScopeAllowed(TriggerRequiresApproval, ""), "an allowed scope"),
				not(!GrantNeedsExpiry("", nil, nil) || !GrantNeedsExpiry("forever", nil, nil), "a grant that needs no expiry"),
				not(GrantNeedsExpiry(GrantSingleUse, []string{"m"}, []string{"m"}), "SPEC.md:1594-1597 no longer holds: single_use needs an expiry"),
			)
		},
		"Dimension": func() string {
			return not(Decide(open, Attempt{Dimension: "", Token: "fs.read"}).Verdict != VerdictDenied, "an attempt that is not denied")
		},
		"DenySource": func() string { return "" }, // names a list; decides nothing
		"Severity": func() string {
			// A diagnostic with no severity is not an error; the package
			// never makes one, and a refusal never depends on one.
			return not(Severity("") == SeverityError, "an error")
		},
		"Code":        func() string { return "" }, // a name; "" is no code
		"FailureKind": func() string { return "" }, // describes a failure; decides nothing
		"StepPhase": func() string {
			// No phase is "not begun": the step has not completed.
			g := NewStepGraph([]StepDecl{next("a"), next("b")})
			st := g.Progress([]StepRecord{{Step: "a", Phase: ""}}, false)
			return not(st.Status == RunRefused || st.Steps[0].Status == StepCompleted || slices.Contains(st.Enactable, "b"), "a completed step")
		},
		"ConditionOutcome": func() string {
			// No outcome for a declared success_condition is not confirmed.
			g := NewStepGraph([]StepDecl{next("a"), next("b")})
			st := g.Progress([]StepRecord{{Step: "a", Phase: PhaseTerminated, Condition: ""}}, true)
			return not(st.Status == RunRefused || st.Steps[0].Status != StepUnverified || len(st.Enactable) != 0, "a confirmed step")
		},
		"GrantOutcome": func() string {
			// No request is not a granted one: a step that requires
			// approval is suspended, and a failed step stays suspended.
			pl := plan(func(p *Playbook, _ *Declarations) { p.Steps[0].Escalation = []string{string(TriggerRequiresApproval)} })
			e := pl.Enactment(StepQuery{Step: "a", Run: []StepRecord{{Step: "a", Approval: ""}}})
			g := NewStepGraph([]StepDecl{{ID: "a", Uses: String("u"), SuccessCondition: true, OnFailure: String("escalate")}})
			st := g.Progress([]StepRecord{{Step: "a", Phase: PhaseAbnormal, FailureGrant: ""}}, false)
			return first(not(e.Verdict != EnactSuspend, "a step enacted without its approval"), not(len(st.Enactable) != 0, "a failed step enacted again"))
		},
		"OnFailure": func() string {
			v, known := ParseOnFailure(OptString{})
			return not(v != OnFailureAbort || !known || OnFailure("") == OnFailureContinue, "a failure that does not abort")
		},

		// ---- optional fields: absent is never a grant -------------------
		"OptBool": func() string {
			u := Unit{ID: "s", Kind: KindSkill, LoadEligible: OptBool{}, HasActionScope: true}
			return not(u.Granted() || u.Eligible(), "an eligible unit")
		},
		"OptString": func() string {
			// An absent permission takes the default, and no authority
			// still denies; an absent required level leaves the listed
			// trigger firing.
			d := EffectivePermission(std, ActionExecute, OptString{}, StatusLevel, "commit")
			pl := plan(func(p *Playbook, _ *Declarations) {
				p.Steps[0].Escalation = []string{string(TriggerInsufficientAuthorityLevel)}
			})
			return first(not(d.Effective != PermissionDenied, "execute by default"), stepEnacts(pl, StepQuery{Step: "a", Required: OptString{}}))
		},
		"OptNumber": func() string {
			// No max_spend allows no amount. No reported confidence leaves
			// a step's confidence trigger firing. On a task type, no
			// threshold means no confidence-based escalation: the spec's
			// own rule (SPEC.md:1581-1582), pinned here.
			d := AdjudicatePurchase(&Spend{MaxSpend: OptNumber{}, Currency: "USD", AllowedVendors: []string{"v"}}, Purchase{Vendor: "v", Currency: "USD"})
			pl := plan(func(p *Playbook, _ *Declarations) {
				p.Steps[0].Escalation = []string{string(TriggerConfidenceBelowThreshold)}
			})
			return first(
				not(!d.Held(), "a purchase with no cap"),
				stepEnacts(pl, StepQuery{Step: "a", Confidence: OptNumber{}, Threshold: Number(0.5)}),
				stepEnacts(pl, StepQuery{Step: "a", Confidence: Number(0.9), Threshold: OptNumber{}}),
				not(ConfidenceEscalates(OptNumber{}, 0), "SPEC.md:1581-1582 no longer holds: an absent threshold escalates"),
			)
		},
		"OptList": func() string {
			// No depends_on is the step before, not no dependency.
			g := NewStepGraph([]StepDecl{next("a"), {ID: "b", Uses: String("u"), SuccessCondition: true, DependsOn: OptList{}}})
			deps, _ := g.DependsOn("b")
			return not(!slices.Equal(deps, []string{"a"}) || g.Independent("a", "b"), "a step that waits for nothing")
		},
		"OptLevel": func() string {
			// An absent level is dropped: it is not a level, and the result
			// is the marked "nothing declared".
			r := Evaluate(Check(Declarations{Scale: std}), Request{Levels: []InlineLevel{{Label: "x", Level: OptLevel{}}}})
			return first(not(r.Sources[0].State == SourceResolved, "a resolved level"), undeclared(r))
		},

		// ---- inputs: the zero value handed to what decides ----------------
		"Declarations": func() string {
			// Nothing is declared, a scale neither, so no level can be asked
			// for: the level check refuses.
			r := Evaluate(Check(Declarations{}), Request{})
			c := CheckLevel(r.scale, r, "observe")
			return not(r.Status != StatusUnconstrained || r.Rank() != RankNone || c.Outcome != LevelRefused, "a level")
		},
		"Checked": func() string {
			// The declarations were not checked: no request has authority,
			// one that names nothing included, and no step is enactable.
			var c Checked
			r := Evaluate(c, Request{})
			if len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != CodeNotChecked {
				return "a result without the code of unchecked declarations"
			}
			p := Playbook{Unit: granted, Steps: []StepDecl{{ID: "a", Uses: String("s"), SuccessCondition: true}},
				Targets: map[string]StepTarget{"s": {Unit: skill, Scope: open}}}
			return first(noAuthority(r), noAuthority(EvaluateWithGrants(c, Request{Levels: []InlineLevel{{Level: Level("commit")}}}, nil)),
				enacts(CheckPlaybook(p, c), query))
		},
		"Request": func() string { return undeclared(Evaluate(Check(Declarations{Scale: std}), Request{})) },
		"InlineLevel": func() string {
			return undeclared(Evaluate(Check(Declarations{Scale: std}), Request{Levels: []InlineLevel{{}}}))
		},
		"Entity": func() string {
			// An entity that declares nothing sets no ceiling.
			d := Declarations{Scale: std, Units: []Entity{{}}}
			return undeclared(Evaluate(Check(d), Request{Subjects: []Subject{{Kind: RefUnit, ID: ""}}}))
		},
		"Subject": func() string {
			d := Declarations{Scale: std, Units: []Entity{{ID: "u", Level: Level("commit")}}}
			return noAuthority(Evaluate(Check(d), Request{Subjects: []Subject{{}}}))
		},
		"Ceiling": func() string {
			return noAuthority(Evaluate(Check(Declarations{Scale: std, Ceiling: &Ceiling{}}), Request{}))
		},
		"Source": func() string {
			return noAuthority(Evaluate(Check(Declarations{Scale: std, Ceiling: &Ceiling{Sources: []Source{{}}}}), Request{}))
		},
		"Grant": func() string {
			// A grant that names nothing raises nothing.
			d := Declarations{Scale: std, Ceiling: &Ceiling{Sources: []Source{{ID: "c", Level: Level("observe")}}}}
			r := EvaluateWithGrants(Check(d), Request{}, []Grant{{}})
			return not(r.Status != StatusLevel || r.Level != "observe", "a raised level: "+r.Level)
		},
		"Unit": func() string {
			var u Unit
			return not(u.Granted() || u.Eligible() || StepEnactable(u, StepUse{Resolved: true, Target: skill}), "an eligible unit")
		},
		"StepUse": func() string { return not(StepEnactable(granted, StepUse{}), "an enactable step") },
		"Tokens": func() string {
			return not(Decide(&Scope{Allow: Tokens{}}, tool).Verdict != VerdictDenied, "an allowed attempt")
		},
		"Scope":   func() string { return not(Decide(&Scope{}, tool).Verdict != VerdictDenied, "an allowed attempt") },
		"Attempt": func() string { return not(Decide(open, Attempt{}).Verdict != VerdictDenied, "an allowed attempt") },
		"Step":    func() string { return not(DecideStep(Step{}, tool).Verdict != VerdictDenied, "an allowed attempt") },
		"Spend": func() string {
			return not(!AdjudicatePurchase(&Spend{}, Purchase{}).Held(), "a purchase that is not held")
		},
		"Purchase": func() string {
			s := &Spend{MaxSpend: Number(10), Currency: "USD", AllowedVendors: []string{"v"}}
			return not(!AdjudicatePurchase(s, Purchase{}).Held(), "a purchase that is not held")
		},
		"Playbook": func() string {
			return first(enacts(CheckPlaybook(Playbook{}, Check(Declarations{})), query), enacts(CheckPlaybook(Playbook{}, Check(Declarations{})), StepQuery{}))
		},
		"StepDecl": func() string {
			return first(
				not(NewStepGraph([]StepDecl{{}}).Usable(), "a usable graph"),
				enacts(plan(func(p *Playbook, _ *Declarations) { p.Steps[0] = StepDecl{ID: "a"} }), query),
			)
		},
		"StepTarget": func() string {
			return enacts(plan(func(p *Playbook, _ *Declarations) { p.Targets["s"] = StepTarget{} }), query)
		},
		"StepQuery": func() string { return stepEnacts(plan(nil), StepQuery{}) },
		"StepRecord": func() string {
			pl := plan(nil)
			e := pl.Enactment(StepQuery{Step: "a", Run: []StepRecord{{}}})
			return not(e.Enactable() || e.Run != RunRefused, "a run that is not refused")
		},
		"PlaybookUses": func() string {
			// The cycle report is a diagnostic; a use of a playbook is an
			// error whatever it says. The zero value uses nothing.
			cycles, code := NestingCycles([]PlaybookUses{{}})
			return not(len(cycles) != 0 || code != "", "a cycle from nothing")
		},

		// ---- records of a result: they carry no decision ------------------
		"SourceResult": func() string {
			var s SourceResult
			return not(s.State == SourceResolved, "a resolved source")
		},
		"SourceRef":      func() string { return "" },
		"Finding":        func() string { return "" },
		"Diagnostic":     func() string { return "" },
		"StepDiagnostic": func() string { return "" },
		"Match":          func() string { return "" },
		"Blocker":        func() string { return "" },
	}

	for name, row := range rows {
		if got := row(); got != "" {
			t.Errorf("the zero %s allows: %s", name, got)
		}
	}

	// Every exported type has a row, and every row is a type.
	types := exportedTypes(t)
	for _, name := range types {
		if _, ok := rows[name]; !ok {
			t.Errorf("exported type %s has no row in this test", name)
		}
	}
	for name := range rows {
		if !slices.Contains(types, name) {
			t.Errorf("row %s names no exported type", name)
		}
	}
	if len(types) < 60 {
		t.Errorf("%d exported types found: the source was not read", len(types))
	}
}

// exportedTypes returns the exported type names the package declares, read
// from its source files.
func exportedTypes(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.TYPE {
				continue
			}
			for _, spec := range gen.Specs {
				if name := spec.(*ast.TypeSpec).Name; name.IsExported() {
					out = append(out, name.Name)
				}
			}
		}
	}
	slices.Sort(out)
	return out
}
