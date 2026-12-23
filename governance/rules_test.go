package governance

import (
	"math"
	"slices"
	"testing"
)

// TestDefaultPermission: SPEC.md:3173-3179 and 3216-3217.
func TestDefaultPermission(t *testing.T) {
	for action, want := range map[string]Permission{
		ActionRead: PermissionInitiative, ActionSummarize: PermissionInitiative,
		ActionModify: PermissionDenied, ActionShareExternally: PermissionDenied, ActionExecute: PermissionDenied,
		"export_to_pdf": PermissionDenied, "": PermissionDenied, "Read": PermissionDenied,
	} {
		if got := DefaultPermission(action); got != want {
			t.Errorf("%q: %s", action, got)
		}
	}
	if !StandardAction("execute") || StandardAction("export_to_pdf") {
		t.Error("StandardAction")
	}
}

// TestCapNeverGrants: over every level, action and declared value, the
// effective permission is at most the declared one and at most the cap, and
// a higher level never has a lower cap.
func TestCapNeverGrants(t *testing.T) {
	actions := []string{ActionRead, ActionSummarize, ActionModify, ActionShareExternally, ActionExecute, "custom"}
	values := []string{"initiative", "requires_approval", "denied", "bogus"}
	for _, action := range actions {
		prev := PermissionDenied
		for _, level := range std.Levels() {
			limit, code := CapFor(std, StatusLevel, level, action)
			if code != "" || limit.rank() < prev.rank() {
				t.Errorf("cap for %s at %s is %s (%s), below the level before", action, level, limit, code)
			}
			prev = limit
			for _, v := range values {
				d := EffectivePermission(std, action, String(v), StatusLevel, level)
				if d.Effective.rank() > d.Declared.rank() || d.Effective.rank() > d.Cap.rank() {
					t.Errorf("%s %s at %s: %+v", action, v, level, d)
				}
				if (d.Trigger == TriggerRequiresApproval) != (d.Effective == PermissionRequiresApproval) {
					t.Errorf("trigger: %+v", d)
				}
			}
		}
		if got, _ := CapFor(std, StatusLevel, "commit", action); got != PermissionInitiative {
			t.Errorf("commit caps %s to %s", action, got)
		}
	}
	// An unknown status is no authority.
	if got, code := CapFor(std, "", "commit", ActionRead); got != PermissionDenied || code != CodeNoAuthority {
		t.Errorf("%s %s", got, code)
	}
}

// TestCapNeedsTheFixedScale: the capping table is keyed by level name, so
// it is read only on the scale it was written for. On any other scale no
// level has a cap, whatever its name, and nothing is granted under it.
func TestCapNeedsTheFixedScale(t *testing.T) {
	actions := []string{ActionRead, ActionSummarize, ActionModify, ActionShareExternally, ActionExecute, "custom"}
	for name, levels := range map[string][]string{
		"reordered":      {"commit", "prepare", "suggest", "explain", "observe"},
		"two swapped":    {"observe", "explain", "prepare", "suggest", "commit"},
		"shorter":        {"observe", "commit"},
		"longer":         {"observe", "explain", "suggest", "prepare", "commit", "admin"},
		"other names":    {"low", "high"},
		"empty":          {},
		"repeated level": {"observe", "observe"},
		"undeclared":     nil,
	} {
		scale := NewScale(levels)
		for _, level := range append(slices.Clone(levels), "commit", "observe", "") {
			for _, action := range actions {
				if got, code := CapFor(scale, StatusLevel, level, action); got != PermissionDenied || code != CodeCapUndefined {
					t.Errorf("%s: CapFor(%s, %s) = %s %q", name, level, action, got, code)
				}
				d := EffectivePermission(scale, action, String("initiative"), StatusLevel, level)
				if d.Effective != PermissionDenied || !slices.Contains(d.Codes, CodeCapUndefined) {
					t.Errorf("%s: %s at %s: %+v", name, action, level, d)
				}
			}
		}
		// With no ceiling no level applies and the table is not read; with
		// no authority the answer does not depend on the scale.
		if got, code := CapFor(scale, StatusUnconstrained, "", ActionExecute); got != PermissionInitiative || code != "" {
			t.Errorf("%s: unconstrained: %s %q", name, got, code)
		}
		if got, code := CapFor(scale, StatusNone, "", ActionRead); got != PermissionDenied || code != CodeNoAuthority {
			t.Errorf("%s: none: %s %q", name, got, code)
		}
	}
	// The case from review: the minimum on [commit, observe] is "commit",
	// which the table would give initiative on every action.
	scale := NewScale([]string{"commit", "observe"})
	r := Evaluate(Declarations{Scale: scale, Ceiling: &Ceiling{Sources: []Source{
		{ID: "a", Level: Level("commit")}, {ID: "b", Level: Level("observe")},
	}}}, Request{})
	if r.Status != StatusLevel || r.Level != "commit" {
		t.Fatalf("%+v", r)
	}
	if d := EffectivePermission(scale, ActionExecute, String("initiative"), r.Status, r.Level); d.Effective != PermissionDenied {
		t.Errorf("%+v", d)
	}
}

// TestKinds: SPEC.md:2156, 2169-2171.
func TestKinds(t *testing.T) {
	for kind, want := range map[string][2]bool{
		KindSkill: {true, false}, KindPlaybook: {true, false},
		KindKnowledge: {false, false}, KindSchema: {false, false}, KindPolicy: {false, false},
		KindExecutable: {false, true}, KindService: {false, true},
		"workflow": {false, true}, "": {false, true}, "Skill": {false, true},
	} {
		if GovernedKind(kind) != want[0] || NeverEligibleKind(kind) != want[1] {
			t.Errorf("%q: governed %v, never eligible %v", kind, GovernedKind(kind), NeverEligibleKind(kind))
		}
	}
}

// TestStepEnactableNeedsAPlaybook: the playbook argument must be a granted
// playbook; a granted skill in its place enacts nothing.
func TestStepEnactableNeedsAPlaybook(t *testing.T) {
	skill := Unit{ID: "s", Kind: KindSkill, LoadEligible: Bool(true), HasActionScope: true}
	if StepEnactable(skill, StepUse{Resolved: true, Target: skill}) {
		t.Error("a skill is not a playbook")
	}
	playbook := Unit{ID: "p", Kind: KindPlaybook, LoadEligible: Bool(true)}
	if !StepEnactable(playbook, StepUse{Resolved: true, Target: skill}) {
		t.Error("granted playbook, eligible skill")
	}
	if StepEnactable(playbook, StepUse{Resolved: true, Target: playbook}) {
		t.Error("a step cannot enact a playbook")
	}
}

// TestTriggers: the vocabulary of SPEC.md:1572-1578, three values.
func TestTriggers(t *testing.T) {
	want := []Trigger{"requires_approval", "insufficient_authority_level", "confidence_below_threshold"}
	if !slices.Equal(Triggers(), want) {
		t.Errorf("%v", Triggers())
	}
	for _, tr := range want {
		if got, ok := ParseTrigger(string(tr)); !ok || got != tr {
			t.Errorf("%s", tr)
		}
	}
}

// TestConfidenceNotANumber: a value that is not a number escalates.
func TestConfidenceNotANumber(t *testing.T) {
	nan := math.NaN()
	if !ConfidenceEscalates(Number(0.5), nan) || !ConfidenceEscalates(Number(nan), 0.9) ||
		!ConfidenceEscalates(Number(-0.1), 0.9) || !ConfidenceEscalates(Number(0.5), math.Inf(1)) {
		t.Error("an unreadable confidence or threshold must escalate")
	}
	if ConfidenceEscalates(OptNumber{}, nan) {
		t.Error("no threshold, no escalation")
	}
}

// TestCheckLevelOnAnUnusableScale: no level can be requested on it.
func TestCheckLevelOnAnUnusableScale(t *testing.T) {
	c := CheckLevel(Scale{}, Result{Status: StatusUnconstrained, Rank: RankNone}, "commit")
	if c.Outcome != LevelRefused || c.Code != CodeRequestedLevelUnknown {
		t.Errorf("%+v", c)
	}
}

// TestCheckLevelReadsAResultOfEvaluateOnly: a Result with fields left out,
// or with a level and a rank that do not agree on the scale, is no
// authority. Writing Status alone does not make a level or lift a ceiling.
func TestCheckLevelReadsAResultOfEvaluateOnly(t *testing.T) {
	for name, r := range map[string]Result{
		"the zero value":                        {},
		"a level with nothing else":             {Status: StatusLevel},
		"a level with a rank and no name":       {Status: StatusLevel, Rank: 4},
		"a level with a name and no rank":       {Status: StatusLevel, Level: "commit"},
		"a level with the rank of another":      {Status: StatusLevel, Level: "observe", Rank: 4},
		"a level that is not on the scale":      {Status: StatusLevel, Level: "root", Rank: 9},
		"a level with the rank of no authority": {Status: StatusLevel, Level: "commit", Rank: RankNone},
		"unconstrained with a rank":             {Status: StatusUnconstrained},
		"unconstrained with a level":            {Status: StatusUnconstrained, Level: "commit", Rank: RankNone},
		"a status outside the vocabulary":       {Status: "granted", Level: "commit", Rank: 4},
	} {
		for _, requested := range []string{"observe", "commit"} {
			if c := CheckLevel(std, r, requested); c.Outcome != LevelRefused || c.Code != CodeNotGrantable || c.NoCeiling() {
				t.Errorf("%s, %s requested: %+v", name, requested, c)
			}
		}
	}
	// The two forms Evaluate returns are read.
	if c := CheckLevel(std, Result{Status: StatusLevel, Level: "commit", Rank: 4}, "commit"); c.Outcome != LevelWithinCeiling || c.Code != "" {
		t.Errorf("a level: %+v", c)
	}
	if c := CheckLevel(std, Evaluate(Declarations{Scale: std}, Request{}), "commit"); !c.NoCeiling() {
		t.Errorf("nothing declared: %+v", c)
	}
}

// TestCheckLevelMarksNoCeiling: within_ceiling means that the ceiling does
// not refuse. When there is no ceiling the check says so with a code, and
// only then; a level that was compared with a ceiling carries none.
func TestCheckLevelMarksNoCeiling(t *testing.T) {
	prepare := Result{Status: StatusLevel, Level: "prepare", Rank: std.Rank("prepare"),
		Binding: []SourceRef{{Origin: OriginCeiling, ID: "policy"}}}
	for name, c := range map[string]struct {
		effective Result
		requested string
		outcome   LevelOutcome
		code      Code
	}{
		"no ceiling, top level":     {Result{Status: StatusUnconstrained, Rank: RankNone}, "commit", LevelWithinCeiling, CodeNoCeilingDeclared},
		"no ceiling, lowest level":  {Result{Status: StatusUnconstrained, Rank: RankNone}, "observe", LevelWithinCeiling, CodeNoCeilingDeclared},
		"no ceiling, no such level": {Result{Status: StatusUnconstrained, Rank: RankNone}, "execute", LevelRefused, CodeRequestedLevelUnknown},
		"below the ceiling":         {prepare, "suggest", LevelWithinCeiling, ""},
		"at the ceiling":            {prepare, "prepare", LevelWithinCeiling, ""},
		"above the ceiling":         {prepare, "commit", LevelEscalate, ""},
		"no authority":              {Result{Status: StatusNone, Rank: RankNone}, "observe", LevelRefused, CodeNotGrantable},
	} {
		got := CheckLevel(std, c.effective, c.requested)
		if got.Outcome != c.outcome || got.Code != c.code || got.NoCeiling() != (c.code == CodeNoCeilingDeclared) {
			t.Errorf("%s: %+v", name, got)
		}
		if got.NoCeiling() && (got.CurrentLevel != "" || got.Trigger != "" || got.BindingSourceRefs != nil) {
			t.Errorf("%s: a check with no ceiling names no level, trigger or source: %+v", name, got)
		}
	}
}

// TestSpendNumbers: an amount or a cap that is not a finite, non-negative
// number is held.
func TestSpendNumbers(t *testing.T) {
	s := func(limit float64) *Spend {
		return &Spend{MaxSpend: Number(limit), Currency: "USD", AllowedVendors: []string{"v"}}
	}
	p := func(amount float64) Purchase { return Purchase{Vendor: "v", Amount: amount, Currency: "USD"} }
	for name, d := range map[string]SpendDecision{
		"nan amount":   AdjudicatePurchase(s(2), p(math.NaN())),
		"inf amount":   AdjudicatePurchase(s(2), p(math.Inf(1))),
		"nan cap":      AdjudicatePurchase(s(math.NaN()), p(1)),
		"inf cap":      AdjudicatePurchase(s(math.Inf(1)), p(1)),
		"negative cap": AdjudicatePurchase(s(-1), p(0)),
	} {
		if !d.Held() || !slices.Equal(d.Codes, []Code{CodeSpendAmountInvalid}) {
			t.Errorf("%s: %+v", name, d)
		}
	}
	if d := AdjudicatePurchase(s(0), p(0)); d.Held() || !d.Within {
		t.Errorf("zero within a zero cap: %+v", d)
	}
}
