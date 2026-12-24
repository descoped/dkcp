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
	r := Evaluate(Check(Declarations{Scale: scale, Ceiling: &Ceiling{Sources: []Source{
		{ID: "a", Level: Level("commit")}, {ID: "b", Level: Level("observe")},
	}}}), Request{})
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
	c := CheckLevel(Scale{}, Result{Status: StatusUnconstrained, rank: RankNone}, "commit")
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
		"a level with nothing else":             {Status: StatusLevel, scale: std},
		"a level with a rank and no name":       {Status: StatusLevel, scale: std, rank: 4},
		"a level with a name and no rank":       {Status: StatusLevel, Level: "commit", scale: std},
		"a level with the rank of another":      {Status: StatusLevel, Level: "observe", scale: std, rank: 4},
		"a level that is not on the scale":      {Status: StatusLevel, Level: "root", scale: std, rank: 9},
		"a level with the rank of no authority": {Status: StatusLevel, Level: "commit", scale: std, rank: RankNone},
		"unconstrained with a rank":             {Status: StatusUnconstrained, scale: std},
		"unconstrained with a level":            {Status: StatusUnconstrained, Level: "commit", scale: std, rank: RankNone},
		"a status outside the vocabulary":       {Status: "granted", Level: "commit", scale: std, rank: 4},
	} {
		for _, requested := range []string{"observe", "commit"} {
			if c := CheckLevel(std, r, requested); c.Outcome != LevelRefused || c.Code != CodeNotGrantable || c.NoCeiling() {
				t.Errorf("%s, %s requested: %+v", name, requested, c)
			}
		}
	}
	// The two forms Evaluate returns are read.
	if c := CheckLevel(std, Result{Status: StatusLevel, Level: "commit", scale: std, rank: 4}, "commit"); c.Outcome != LevelWithinCeiling || c.Code != "" {
		t.Errorf("a level: %+v", c)
	}
	if c := CheckLevel(std, Evaluate(Check(Declarations{Scale: std}), Request{}), "commit"); !c.NoCeiling() {
		t.Errorf("nothing declared: %+v", c)
	}
}

// TestCheckLevelMarksNoCeiling: within_ceiling means that the ceiling does
// not refuse. When there is no ceiling the check says so with a code, and
// only then; a level that was compared with a ceiling carries none.
func TestCheckLevelMarksNoCeiling(t *testing.T) {
	prepare := Result{Status: StatusLevel, Level: "prepare", scale: std, rank: std.Rank("prepare"),
		Binding: []SourceRef{{Origin: OriginCeiling, ID: "policy"}}}
	for name, c := range map[string]struct {
		effective Result
		requested string
		outcome   LevelOutcome
		code      Code
	}{
		"no ceiling, top level":     {Result{Status: StatusUnconstrained, scale: std, rank: RankNone}, "commit", LevelWithinCeiling, CodeNoCeilingDeclared},
		"no ceiling, lowest level":  {Result{Status: StatusUnconstrained, scale: std, rank: RankNone}, "observe", LevelWithinCeiling, CodeNoCeilingDeclared},
		"no ceiling, no such level": {Result{Status: StatusUnconstrained, scale: std, rank: RankNone}, "execute", LevelRefused, CodeRequestedLevelUnknown},
		"below the ceiling":         {prepare, "suggest", LevelWithinCeiling, ""},
		"at the ceiling":            {prepare, "prepare", LevelWithinCeiling, ""},
		"above the ceiling":         {prepare, "commit", LevelEscalate, ""},
		"no authority":              {Result{Status: StatusNone, scale: std, rank: RankNone}, "observe", LevelRefused, CodeNotGrantable},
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
	// A purchase that names no currency is not in the declared one, and not
	// in an undeclared one either.
	for _, currency := range []string{"USD", ""} {
		sp := s(2)
		sp.Currency = currency
		if d := AdjudicatePurchase(sp, Purchase{Vendor: "v", Amount: 1}); !d.Held() || !slices.Equal(d.Codes, []Code{CodeSpendCurrency}) {
			t.Errorf("no currency against %q: %+v", currency, d)
		}
	}
	if d := AdjudicatePurchase(s(0), p(0)); d.Held() || !d.Within {
		t.Errorf("zero within a zero cap: %+v", d)
	}
}

// TestSpendVendorsLimit: a vendor list of MaxVendors entries is read to its
// end, and a longer one holds every purchase.
func TestSpendVendorsLimit(t *testing.T) {
	vendors := slices.Repeat([]string{"x"}, MaxVendors)
	vendors[MaxVendors-1] = "v"
	s := &Spend{MaxSpend: Number(1), Currency: "USD", AllowedVendors: vendors}
	p := Purchase{Vendor: "v", Amount: 1, Currency: "USD"}
	if d := AdjudicatePurchase(s, p); d.Held() {
		t.Errorf("the last of MaxVendors vendors: %+v", d)
	}
	s.AllowedVendors = append(vendors, "y")
	if d := AdjudicatePurchase(s, p); !d.Held() || !slices.Equal(d.Codes, []Code{CodeSpendLimit}) {
		t.Errorf("MaxVendors+1 vendors: %+v", d)
	}
}

// TestGrantNeedsExpiryLimit: a list that is too long to read is read as one
// that names a mandatory source.
func TestGrantNeedsExpiryLimit(t *testing.T) {
	full, over := slices.Repeat([]string{"x"}, MaxSources), slices.Repeat([]string{"x"}, MaxSources+1)
	ref := []string{"task"}
	for name, c := range map[string]struct {
		refs, mandatory []string
		want            bool
	}{
		"at the limits":  {full, slices.Repeat([]string{"y"}, MaxSources), false},
		"refs over":      {over, ref, true},
		"mandatory over": {ref, over, true},
	} {
		if got := GrantNeedsExpiry(GrantStanding, c.refs, c.mandatory); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
		if GrantNeedsExpiry(GrantSingleUse, c.refs, c.mandatory) {
			t.Errorf("%s: a single_use grant needs an expiry", name)
		}
	}
}

// TestCheckLevelOnAnotherScale: a rank is compared on its own scale only.
// Two scales are the same when they have the same names in the same order,
// whoever built them.
func TestCheckLevelOnAnotherScale(t *testing.T) {
	result := func(levels []string, sources ...Source) Result {
		d := Declarations{Scale: NewScale(levels)}
		if sources != nil {
			d.Ceiling = &Ceiling{Sources: sources}
		}
		return Evaluate(Check(d), Request{})
	}
	reversed := []string{"commit", "prepare", "suggest", "explain", "observe"}
	short := []string{"observe", "commit"}
	for name, c := range map[string]struct {
		effective Result
		want      Code
	}{
		"a scale built again":             {result(standardLevels, inline("p", "commit")), ""},
		"reversed":                        {result(reversed, inline("p", "observe")), CodeScaleMismatch},
		"reversed, a level in the middle": {result(reversed, inline("p", "suggest")), CodeScaleMismatch},
		"a subset, same rank":             {result(short, inline("p", "observe")), CodeScaleMismatch},
		"no ceiling, same scale":          {result(standardLevels), CodeNoCeilingDeclared},
		"no ceiling, another scale":       {result(short), CodeScaleMismatch},
		"no ceiling, no scale":            {result(nil), CodeScaleMismatch},
		"no authority on another scale":   {result(short, inline("p", "suggest")), CodeNotGrantable},
	} {
		got := CheckLevel(std, c.effective, "observe")
		if got.Code != c.want || (got.Outcome == LevelRefused) != (c.want != "" && c.want != CodeNoCeilingDeclared) {
			t.Errorf("%s: %+v, want code %q", name, got, c.want)
		}
	}
}

// TestResultRank: a result without a level has no rank, the zero value
// included, and a level that was written over is not one.
func TestResultRank(t *testing.T) {
	r := Evaluate(Check(Declarations{Scale: std, Ceiling: ceiling(inline("p", "suggest"))}), Request{})
	if r.Rank() != 2 {
		t.Errorf("suggest: rank %d", r.Rank())
	}
	r.Level = "commit"
	if r.Rank() != RankNone {
		t.Errorf("a level written over: rank %d", r.Rank())
	}
	for name, r := range map[string]Result{
		"the zero value": {},
		"unconstrained":  Evaluate(Check(Declarations{Scale: std}), Request{}),
		"none":           Evaluate(Checked{}, Request{}),
	} {
		if r.Rank() != RankNone {
			t.Errorf("%s: rank %d", name, r.Rank())
		}
	}
}

// TestEveryRefusalHasACode asks every function that can refuse for a refusal
// of each kind it can give, and reads the code. A bare no leaves an enactor
// with nothing to record.
//
// What answers no without refusing anything is not here: a predicate about a
// value (Scale.Usable, GovernedKind, MatchPath, ConfidenceEscalates), and a
// boolean that is defined as "the function beside it returned no code", which
// the test checks at the end.
func TestEveryRefusalHasACode(t *testing.T) {
	skill := Unit{ID: "s", Kind: KindSkill, LoadEligible: Bool(true), HasActionScope: true}
	playbook := Unit{ID: "p", Kind: KindPlaybook, LoadEligible: Bool(true)}
	with := func(u Unit, change func(u *Unit)) Unit { change(&u); return u }
	ungranted := func(u *Unit) { u.LoadEligible = OptBool{} }
	uses := func(target Unit) StepUse { return StepUse{StepID: "a", Resolved: true, Target: target} }
	step := func(playbook Unit, s StepUse) func() []Code {
		return func() []Code { return StepRefusals(playbook, s) }
	}
	one := func(c Code) func() []Code { return func() []Code { return []Code{c} } }
	evaluate := func(c Checked, r Request) func() []Code {
		return func() []Code {
			res := Evaluate(c, r)
			if res.Status != StatusNone {
				return nil
			}
			return errorCodes(res.Diagnostics)
		}
	}
	level := func(scale Scale, r Result, requested string) func() []Code {
		return func() []Code { return []Code{CheckLevel(scale, r, requested).Code} }
	}
	decide := func(s Step, a Attempt) func() []Code {
		return func() []Code {
			d := DecideStep(s, a)
			if d.Verdict != VerdictDenied {
				return nil
			}
			return []Code{d.Code}
		}
	}
	plan := func(pl Plan, q StepQuery) func() []Code {
		return func() []Code { return reasonCodes(pl.Enactment(q)) }
	}
	p, d := testPlaybook()
	clean := Check(Declarations{Scale: std, Units: []Entity{{ID: "u", Level: Level("observe")}}})
	low := Evaluate(clean, Request{Subjects: []Subject{{RefUnit, "u"}}})
	git := Attempt{DimensionTools, "git"}
	for name, row := range map[string]struct {
		refuse func() []Code
		want   []Code
	}{
		"unit: no grant":                      {one(with(skill, ungranted).Refusal()), []Code{CodeUnitNotEligible}},
		"unit: a kind that cannot be granted": {one(with(skill, func(u *Unit) { u.Kind = KindPolicy }).Refusal()), []Code{CodeUnitNotEligible}},
		"unit: no action_scope":               {one(with(skill, func(u *Unit) { u.HasActionScope = false }).Refusal()), []Code{CodeEligibleSkillNoScope}},
		"unit: the zero value":                {one(Unit{}.Refusal()), []Code{CodeUnitNotEligible}},

		"step: playbook not granted":         {step(with(playbook, ungranted), uses(skill)), []Code{CodePlaybookNotEligible}},
		"step: inline, playbook not granted": {step(with(playbook, ungranted), StepUse{Inline: true}), []Code{CodePlaybookNotEligible}},
		"step: a skill as the playbook":      {step(skill, uses(skill)), []Code{CodeStepsOnOtherKind}},
		"step: inline":                       {step(playbook, StepUse{Inline: true}), []Code{CodeEligibleInlineStep}},
		"step: unresolved":                   {step(playbook, StepUse{}), []Code{CodeStepTargetUnresolved}},
		"step: composed":                     {step(playbook, StepUse{Resolved: true, Composed: true, Target: skill}), []Code{CodeStepTargetComposed}},
		"step: target not granted":           {step(playbook, uses(with(skill, ungranted))), []Code{CodeStepTargetIneligible}},
		"step: target is a playbook":         {step(playbook, uses(playbook)), []Code{CodeStepTargetPlaybook}},
		"step: target of an unknown kind":    {step(playbook, uses(Unit{Kind: "x"})), []Code{CodeStepTargetNeverEligible}},
		"step: target is a policy":           {step(playbook, uses(Unit{Kind: KindPolicy})), []Code{CodeStepTargetNotSkill, CodeStepTargetIneligible}},

		"authority: not checked":     {evaluate(Checked{}, Request{}), []Code{CodeNotChecked}},
		"authority: request too big": {evaluate(clean, Request{Levels: make([]InlineLevel, MaxSources+1)}), []Code{CodeTooManySources}},
		"authority: unknown subject": {evaluate(clean, Request{Subjects: []Subject{{}}}), []Code{CodeReferenceUnknown}},
		"authority: unknown level":   {evaluate(clean, Request{Levels: []InlineLevel{{Level: Level("x")}}}), []Code{CodeLevelUnknown}},

		"level: off the scale":  {level(std, low, "x"), []Code{CodeRequestedLevelUnknown}},
		"level: no authority":   {level(std, Result{}, "observe"), []Code{CodeNotGrantable}},
		"level: other scale":    {level(NewScale([]string{"observe"}), low, "observe"), []Code{CodeScaleMismatch}},
		"level: not grantable":  {level(std, low, "commit"), []Code{CodeBindingNotGrantable}},
		"cap: no authority":     {func() []Code { _, c := CapFor(std, StatusNone, "", ActionRead); return []Code{c} }, []Code{CodeNoAuthority}},
		"cap: undefined":        {func() []Code { _, c := CapFor(std, StatusLevel, "x", ActionRead); return []Code{c} }, []Code{CodeCapUndefined}},
		"permission: unknown":   {func() []Code { return EffectivePermission(std, ActionRead, String("x"), StatusUnconstrained, "").Codes }, []Code{CodePermissionUnknown}},
		"permission: no value":  {func() []Code { return EffectivePermission(std, "x", OptString{}, StatusUnconstrained, "").Codes }, []Code{CodeActionUndeclared}},
		"request: not above":    {one(CheckLevelRequest(std, "commit", "commit")), []Code{CodeRequestNotAbove}},
		"request: current off":  {one(CheckLevelRequest(std, "x", "commit")), []Code{CodeRequestNotAbove}},
		"request: level off":    {one(CheckLevelRequest(std, "observe", "x")), []Code{CodeRequestedLevelUnknown}},
		"scope: unknown":        {one(CheckGrantScope(TriggerRequiresApproval, "x")), []Code{CodeGrantScopeUnknown}},
		"scope: trigger":        {one(CheckGrantScope("x", GrantSingleUse)), []Code{CodeTriggerUnknown}},
		"scope: not single_use": {one(CheckGrantScope(TriggerConfidenceBelowThreshold, GrantStanding)), []Code{CodeGrantScopeNotSingleUse}},

		"attempt: dimension":     {decide(Step{}, Attempt{Token: "x"}), []Code{CodeScopeDimensionUnknown}},
		"attempt: token":         {decide(Step{}, Attempt{Dimension: DimensionTools}), []Code{CodeScopeTokenInvalid}},
		"attempt: path form":     {decide(Step{}, Attempt{DimensionPaths, "/x"}), []Code{CodeScopePathNotCanonical}},
		"attempt: no scope":      {decide(Step{}, git), []Code{CodeScopeAbsent}},
		"attempt: no match":      {decide(Step{Skill: &Scope{}}, git), []Code{CodeScopeNoMatch}},
		"attempt: deny":          {decide(Step{PlaybookDeny: &Tokens{Tools: []string{"git"}}}, git), []Code{CodeScopeDeny}},
		"attempt: limit":         {decide(Step{PlaybookDeny: &Tokens{Tools: make([]string, MaxPatterns+1)}}, git), []Code{CodeScopeLimit}},
		"purchase: no spend":     {func() []Code { return AdjudicatePurchase(nil, Purchase{}).Codes }, []Code{CodeSpendUndeclared}},
		"purchase: empty spend":  {func() []Code { return AdjudicatePurchase(&Spend{}, Purchase{}).Codes }, []Code{CodeSpendVendor, CodeSpendCapUndeclared, CodeSpendCurrency}},
		"plan: not checked":      {plan(Plan{}, StepQuery{}), []Code{CodePlanNotChecked}},
		"plan: unknown step":     {plan(CheckPlaybook(p, Check(d)), StepQuery{Step: "x"}), []Code{CodeRunUnknownStep}},
		"plan: unchecked levels": {plan(CheckPlaybook(p, Checked{}), StepQuery{Step: "one"}), []Code{CodeNotChecked, CodePlaybookNotEnactable}},
	} {
		if got := row.refuse(); !slices.Equal(got, row.want) {
			t.Errorf("%s: codes %q, want %q", name, got, row.want)
		}
	}

	// The booleans say what the functions with a code say.
	for _, u := range []Unit{skill, playbook, with(skill, ungranted), with(skill, func(u *Unit) { u.HasActionScope = false }), {}} {
		if u.Eligible() != (u.Refusal() == "") {
			t.Errorf("%+v: Eligible %v, Refusal %q", u, u.Eligible(), u.Refusal())
		}
		for _, target := range []Unit{skill, playbook, {}} {
			if got := StepRefusals(u, uses(target)); StepEnactable(u, uses(target)) != (len(got) == 0) || slices.Contains(got, "") {
				t.Errorf("%+v uses %+v: %q", u, target, got)
			}
		}
	}
	for _, tr := range append(Triggers(), "", "x") {
		for _, scope := range []GrantScope{GrantSingleUse, GrantTimeBound, GrantStanding, "", "x"} {
			if GrantScopeAllowed(tr, scope) != (CheckGrantScope(tr, scope) == "") {
				t.Errorf("%q %q", tr, scope)
			}
		}
	}
	for _, current := range append(std.Levels(), "", "x") {
		for _, requested := range append(std.Levels(), "", "x") {
			if ValidLevelRequest(std, current, requested) != (CheckLevelRequest(std, current, requested) == "") {
				t.Errorf("%q to %q", current, requested)
			}
		}
	}
}
