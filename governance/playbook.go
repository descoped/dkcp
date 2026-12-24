package governance

import (
	"maps"
	"slices"
	"strings"
)

// StepTarget is a unit that a step names with uses.
type StepTarget struct {
	// Unit is the unit as the eligibility rules read it. HasActionScope is
	// taken from Scope, whatever the field holds.
	Unit Unit
	// Scope is the unit's action_scope, nil when it declares none.
	Scope *Scope
	// Composed is true when the unit comes from a composed manifest
	// (§3.11).
	Composed bool
}

// Playbook is a playbook unit with everything the static rules about its
// steps read.
type Playbook struct {
	// Unit is the playbook itself: its id, its kind and its eligibility
	// grant. HasActionScope is taken from Scope, whatever the field holds.
	Unit Unit
	// Scope is the playbook's action_scope, nil when it declares none. Its
	// Deny holds for every step (SPEC.md:2098-2105). Its Allow is a
	// declaration for review and grants nothing (SPEC.md:2055-2056).
	Scope *Scope
	// Steps are the playbook's steps in declaration order.
	Steps []StepDecl
	// Targets holds the units the steps name with uses, by unit id. A uses
	// with no entry does not resolve.
	Targets map[string]StepTarget
}

// Effect is what one reason does to the question "may this step be enacted
// now?".
type Effect string

// The effects of a reason.
const (
	// EffectRefuse: the step may not be enacted.
	EffectRefuse Effect = "refuse"
	// EffectSuspend: the step may not be enacted until a grant request is
	// granted.
	EffectSuspend Effect = "suspend"
	// EffectWait: the step may not be enacted yet; no request is needed.
	EffectWait Effect = "wait"
)

// Reason is one reason why a step is not enactable.
type Reason struct {
	// Code identifies the reason.
	Code Code
	// Effect is what the reason does.
	Effect Effect
	// Final is true for a refusal that no grant, approval or later state
	// of the run lifts: a deny match (SPEC.md:2123-2128) or an error in the
	// manifest. Such a reason is repaired in the manifest only.
	Final bool
	// Step names another step the reason points at: the dependency that
	// holds this step, the step that aborted the run, the step that makes
	// the playbook not enactable.
	Step string
	// Binding names the sources that hold the authority level down, for a
	// reason about authority.
	Binding []SourceRef
	// Trigger is the escalation trigger, for a reason with EffectSuspend
	// that a trigger caused.
	Trigger Trigger
	// Attempt, Source and Pattern describe a refused attempt: what was
	// tried, which deny list refused it (the binding_source of
	// prohibited_attempt_events) and the entry that decided.
	Attempt Attempt
	Source  DenySource
	Pattern string
}

// Plan is a playbook after the static checks. It is the value the questions
// about a run are asked of.
//
// Only [CheckPlaybook] makes a plan that can allow anything. Every field is
// unexported, so a plan cannot be put together by hand with some of the
// checks left out, and the zero value is a plan that was not checked: it is
// not enactable, and [Plan.Enactment] refuses every step of it with
// CodePlanNotChecked.
type Plan struct {
	// checked is set by CheckPlaybook alone.
	checked         bool
	graph           StepGraph
	diags           []StepDiagnostic
	inline          int
	scopeVerifiable bool
	playbook        Playbook
	decl            Checked
	// static holds, for each step, the reasons that block it whatever the
	// state of a run. It has one entry a step when the graph is usable.
	static [][]Reason
}

// Checked reports whether the plan was made by [CheckPlaybook]. It is false
// for the zero value.
func (pl Plan) Checked() bool { return pl.checked }

// Graph returns the depends_on graph of the steps. For a plan that was not
// checked it is the zero graph, which is not usable.
func (pl Plan) Graph() StepGraph { return pl.graph }

// Diagnostics returns what a validator reports: the findings of the graph,
// then those on what each step uses, then those on the playbook as a whole
// (Index -1).
func (pl Plan) Diagnostics() []StepDiagnostic { return slices.Clone(pl.diags) }

// InlineSteps returns the number of inline steps, which a validator MUST
// report (SPEC.md:2086).
func (pl Plan) InlineSteps() int { return pl.inline }

// ScopeVerifiable reports whether the union of the steps' scopes can be
// computed: every step uses a unit that resolves and declares an
// action_scope (SPEC.md:2056-2059). When it is false and the playbook
// declares an action_scope, that declaration is unverified.
func (pl Plan) ScopeVerifiable() bool { return pl.scopeVerifiable }

// CheckPlaybook applies every rule about a playbook's steps that the
// manifest alone decides, and returns the plan that runs are evaluated
// against.
//
// d holds the authority declarations of the manifest, checked once for all
// its playbooks by [Check]. They must list the playbook and every unit a step
// uses among their Units, also those that declare no authority_level: a unit
// that is not listed cannot be resolved, and the step has no authority.
//
// A step is statically blocked, and the playbook with it, when it declares
// neither uses nor action, its timeout is not a duration, it is not
// enactable under the eligibility rules ([StepRefusals]), or its authority
// is none whoever enacts it. An error anywhere in the authority declarations
// blocks every step ([Checked.Rejected]).
//
// The plan keeps its own copy of the lists of p. The values those lists
// point to (a scope, a list of triggers) are shared with the caller and must
// not be changed while the plan is in use.
func CheckPlaybook(p Playbook, d Checked) Plan {
	p.Steps, p.Targets = slices.Clone(p.Steps), maps.Clone(p.Targets)
	p.Unit.HasActionScope = p.Scope != nil
	pl := Plan{checked: true, graph: NewStepGraph(p.Steps), playbook: p, decl: d}
	pl.diags = pl.graph.Diagnostics()
	if len(p.Steps) > MaxSteps {
		// The graph refuses the list unread; no step of it can be asked
		// about.
		pl.playbook.Steps = nil
		return pl
	}
	pl.static = make([][]Reason, len(p.Steps))
	pl.scopeVerifiable = len(p.Steps) > 0
	// union collects, per dimension, the allowlists of the units the steps
	// use, for the check of the playbook's declared scope.
	union, lintUnion := map[Dimension][][]string{}, true
	playbookOverLimit := scopeOverLimit(p.Scope)
	block := func(i int, code Code) {
		pl.static[i] = append(pl.static[i], Reason{Code: code, Effect: EffectRefuse, Final: true})
	}
	report := func(i int, d Diagnostic, ref string) {
		pl.diags = append(pl.diags, StepDiagnostic{Diagnostic: d, Index: i, Ref: ref})
	}
	for _, sd := range pl.graph.diags {
		if sd.Index >= 0 && (sd.Code == CodeStepNoUsesNoAction || sd.Code == CodeStepTimeoutInvalid) {
			block(sd.Index, sd.Code)
		}
	}

	for i, s := range p.Steps {
		if s.Inline() {
			pl.inline++
		}
		use, target, declared := pl.use(i)
		if !declared || target.Scope == nil {
			pl.scopeVerifiable = false
		}
		if !declared && !s.Inline() {
			// Neither uses nor action: reported by the graph.
			continue
		}
		for _, dg := range CheckStepEligibility(p.Unit, use) {
			report(i, dg, s.Uses.Value)
		}
		for _, code := range StepRefusals(p.Unit, use) {
			block(i, code)
		}
		if res := Evaluate(d, pl.request(i, nil, nil)); res.Status == StatusNone {
			for _, code := range errorCodes(res.Diagnostics) {
				pl.static[i] = append(pl.static[i], Reason{Code: code, Effect: EffectRefuse, Final: true, Binding: res.Binding})
				report(i, Diagnostic{Code: code, Severity: SeverityError, Subject: s.ID}, "")
			}
		}
		if !use.Resolved || target.Scope == nil {
			continue
		}
		if len(target.Scope.Deny.Unreadable)+len(target.Scope.Allow.Unreadable) > 0 {
			report(i, Diagnostic{Code: CodeScopeUnreadable, Severity: SeverityError, Subject: s.ID}, s.Uses.Value)
		}
		if !s.Level.Set && (len(target.Scope.Allow.Tools)+len(target.Scope.Allow.Paths)+len(target.Scope.Allow.Capabilities)) > 0 {
			report(i, Diagnostic{Code: CodeStepLevelOmitted, Severity: SeverityWarning, Subject: s.ID}, s.Uses.Value)
		}
		if playbookOverLimit || scopeOverLimit(target.Scope) {
			// Every attempt on a list over its limit is refused by
			// DecideStep; the lints below do not read such a list.
			report(i, Diagnostic{Code: CodeScopeLimit, Severity: SeverityError, Subject: s.ID}, s.Uses.Value)
			lintUnion = false
			continue
		}
		for _, dim := range dimensions {
			if selfNullified(dim, target.Scope.Allow.list(dim), pl.deny().list(dim), target.Scope.Deny.list(dim)) {
				report(i, Diagnostic{Code: CodeStepSelfNullified, Severity: SeverityWarning, Subject: s.ID}, string(dim))
			}
			union[dim] = append(union[dim], target.Scope.Allow.list(dim))
		}
	}

	for _, dg := range CheckUnitEligibility(p.Unit) {
		report(-1, dg, "")
	}
	if p.Unit.Kind != KindPlaybook {
		report(-1, Diagnostic{Code: CodeStepsOnOtherKind, Severity: SeverityWarning, Subject: p.Unit.ID}, p.Unit.Kind)
	}
	if deny := pl.deny(); deny != nil && len(deny.Unreadable) > 0 {
		// SPEC.md:2143: a validator MUST error on a malformed playbook deny.
		report(-1, Diagnostic{Code: CodeScopeUnreadable, Severity: SeverityError, Subject: p.Unit.ID}, "")
	}
	switch {
	case p.Scope == nil:
	case !pl.scopeVerifiable:
		report(-1, Diagnostic{Code: CodePlaybookScopeUnverified, Severity: SeverityWarning, Subject: p.Unit.ID}, "")
	case lintUnion && p.Unit.Kind == KindPlaybook:
		// The declared scope "is expected to be the union of its steps'
		// scopes" (SPEC.md:2055-2056). An entry that no step's unit allows
		// asks a reviewer to approve more than the playbook can do.
		for _, dim := range dimensions {
			for _, entry := range p.Scope.Allow.list(dim) {
				if !held(dim, entry, union[dim]...) {
					report(-1, Diagnostic{Code: CodePlaybookScopeExceedsUnion, Severity: SeverityWarning, Subject: p.Unit.ID}, string(dim)+":"+entry)
				}
			}
		}
	}
	return pl
}

var dimensions = []Dimension{DimensionTools, DimensionPaths, DimensionCapabilities}

// deny returns the playbook's action_scope.deny, nil when it declares no
// action_scope.
func (pl Plan) deny() *Tokens {
	if pl.playbook.Scope == nil {
		return nil
	}
	return &pl.playbook.Scope.Deny
}

// scopeOverLimit reports whether a list of the scope has more than
// MaxPatterns entries or an entry over MaxPatternLength.
func scopeOverLimit(s *Scope) bool {
	if s == nil {
		return false
	}
	for _, t := range []*Tokens{&s.Allow, &s.Deny} {
		for _, dim := range dimensions {
			list := t.list(dim)
			if len(list) > MaxPatterns {
				return true
			}
			for _, entry := range list {
				if len(entry) > MaxPatternLength {
					return true
				}
			}
		}
	}
	return false
}

// use returns what step i enacts. declared is false when the step declares
// no uses.
func (pl Plan) use(i int) (use StepUse, target StepTarget, declared bool) {
	s := pl.playbook.Steps[i]
	use = StepUse{StepID: s.ID, Inline: s.Inline()}
	if !s.Uses.Set {
		return use, target, false
	}
	if t, ok := pl.playbook.Targets[s.Uses.Value]; ok {
		target = t
		target.Unit.HasActionScope = t.Scope != nil
		use.Resolved, use.Target, use.Composed = true, target.Unit, t.Composed
	}
	return use, target, true
}

// request builds the authority question for step i: the playbook's own
// level and the used unit's as subjects, the step's level as an inline
// ceiling, then what the caller adds (SPEC.md:1991-1993).
func (pl Plan) request(i int, subjects []Subject, levels []InlineLevel) Request {
	s := pl.playbook.Steps[i]
	r := Request{Subjects: []Subject{{Kind: RefUnit, ID: pl.playbook.Unit.ID}}}
	if use, _, _ := pl.use(i); use.Resolved {
		r.Subjects = append(r.Subjects, Subject{Kind: RefUnit, ID: s.Uses.Value})
	}
	r.Subjects = append(r.Subjects, subjects...)
	r.Levels = append([]InlineLevel{{Label: StepLevelLabel(s.ID), Level: s.Level}}, levels...)
	return r
}

// StepLevelLabel is the name a step's own authority_level has in the trace
// of an authority result: "step:" and the step's id.
func StepLevelLabel(step string) string { return "step:" + step }

// errorCodes returns the distinct codes of the error diagnostics, in order.
func errorCodes(ds []Diagnostic) []Code {
	var out []Code
	for _, d := range ds {
		if d.Severity == SeverityError && !slices.Contains(out, d.Code) {
			out = append(out, d.Code)
		}
	}
	return out
}

// held reports whether an entry of one list is contained in one of the
// other lists. For tools and capabilities that is the same string. For
// paths the spec does not define when one pattern contains another, so only
// the cases that need no pattern algebra count: the same entry, or an entry
// that ends in "**" and whose text before it, free of wildcards, starts the
// entry asked about. The answer true is always right; false can be wrong.
func held(dim Dimension, entry string, lists ...[]string) bool {
	for _, list := range lists {
		for _, e := range list {
			if e == entry {
				return true
			}
			if dim != DimensionPaths {
				continue
			}
			if prefix, ok := strings.CutSuffix(e, "**"); ok && !strings.Contains(prefix, "*") && strings.HasPrefix(entry, prefix) {
				return true
			}
		}
	}
	return false
}

// selfNullified reports whether a dimension's allowlist is not empty and
// every entry of it is held by one of the deny lists (SPEC.md:2144-2145).
func selfNullified(dim Dimension, allow []string, denies ...[]string) bool {
	for _, entry := range allow {
		if !held(dim, entry, denies...) {
			return false
		}
	}
	return len(allow) > 0
}

// Enactable reports whether the playbook can be enacted as written: the
// plan was made by [CheckPlaybook], the graph is usable and no step is
// statically blocked. A playbook that fails this is refused before its first
// step, so that the defect is not found at the step that has it, after
// earlier steps have acted. It is false for the zero value.
func (pl Plan) Enactable() bool {
	if !pl.sound() {
		return false
	}
	for _, rs := range pl.static {
		if len(rs) > 0 {
			return false
		}
	}
	return true
}

// sound reports whether the plan holds the result of every static check for
// every step: it was checked, its graph is usable, and each step of the
// graph has its declaration and its static reasons. A plan that is not
// sound allows nothing.
func (pl Plan) sound() bool {
	n := len(pl.graph.ids)
	return pl.checked && pl.graph.Usable() && len(pl.static) == n && len(pl.playbook.Steps) == n
}

// StaticReasons returns, for every step in declaration order, the reasons
// that block it whatever the state of a run. It is empty when the playbook
// has more than MaxSteps steps, and for a plan that was not checked.
func (pl Plan) StaticReasons() [][]Reason {
	out := make([][]Reason, len(pl.static))
	for i, rs := range pl.static {
		out[i] = slices.Clone(rs)
	}
	return out
}

// StepQuery asks whether one step may be enacted now.
type StepQuery struct {
	// Step is the step's id.
	Step string
	// Run holds the records of the run so far.
	Run []StepRecord
	// Concurrent says whether the implementation enacts independent steps
	// concurrently; see [StepGraph.Progress].
	Concurrent bool
	// Subjects are the further entities whose authority bounds the step:
	// the task type performed and the agent that enacts. The playbook and
	// the used unit are added by the plan.
	Subjects []Subject
	// Levels are further ceilings: a tenant's, or the authority a runtime
	// granted the agent. The step's own authority_level is added by the
	// plan.
	Levels []InlineLevel
	// Grants are the granted escalations in force (§3.14).
	Grants []Grant
	// Required is the level the step's work needs, when the caller knows
	// it. A step's own authority_level is a cap and does not say what the
	// step needs (SPEC.md:2005-2006).
	Required OptString
	// Confidence is the confidence the agent reported for what the step
	// is about to surface, and Threshold the confidence_threshold of the
	// task type. Both are read only when the step declares the
	// confidence_below_threshold trigger.
	Confidence, Threshold OptNumber
	// Attempts are the tools, paths and capabilities the step is about to
	// touch. Each is adjudicated against the step's scope.
	Attempts []Attempt
}

// EnactVerdict is the answer to a StepQuery.
type EnactVerdict string

// The verdicts.
const (
	// EnactNow: the step may be enacted now.
	EnactNow EnactVerdict = "enact"
	// EnactSuspend: the step's turn has come and a grant request must be
	// granted first. The reasons name the triggers.
	EnactSuspend EnactVerdict = "suspend"
	// EnactWait: not yet, and nothing is asked of anyone. The reasons name
	// what the step waits for.
	EnactWait EnactVerdict = "wait"
	// EnactRefused: the step may not be enacted.
	EnactRefused EnactVerdict = "refused"
	// EnactDone: the step completed successfully and is not enacted again.
	// It is a kind of refusal and never a permission: the reasons hold
	// CodeStepCompleted with EffectRefuse, and may hold other refusals
	// beside it (a run that aborted later, an attempt that is denied). It
	// is the one verdict that does not name the strictest effect among the
	// reasons: "refused" would hide that the step's work is done.
	EnactDone EnactVerdict = "done"
)

// Enactment is the decision about one step in one state of a run.
type Enactment struct {
	// Step is the step asked about.
	Step string
	// Verdict is the answer. It is EnactNow only when Reasons is empty. The
	// zero value "" is no verdict and allows nothing.
	Verdict EnactVerdict
	// Reasons lists every reason found, not only the first: the static
	// ones, then the state of the run, then authority, escalation triggers
	// and the attempts.
	Reasons []Reason
	// Run and Status are the state of the run and of the step in it.
	// Status is "" when the run is refused.
	Run    RunStatus
	Status StepStatus
	// Authority is the effective authority level of the step and its
	// binding sources.
	Authority Result
	// Level is the check of Required against Authority. It is the zero
	// value when no level was given or the authority is none.
	Level LevelCheck
	// Scope holds the decision for each attempt, in the order given.
	Scope []Decision
}

// Enactable reports whether the step may be enacted now. It is true for the
// verdict EnactNow alone and with no reason recorded: not for EnactDone, and
// not for the zero value.
func (e Enactment) Enactable() bool { return e.Verdict == EnactNow && len(e.Reasons) == 0 }

// Enactment decides whether one step may be enacted in one state of a run,
// and gives every reason when it may not.
//
// It composes the rules that each bound a step on their own, and none of
// them substitutes for another (SPEC.md:2003-2006):
//
//   - the playbook can be enacted as written ([Plan.Enactable]);
//   - the run allows the step now ([StepGraph.Progress]);
//   - the step's effective authority is not none ([EvaluateWithGrants]),
//     and covers the level the work needs when the caller names one
//     ([CheckLevel]);
//   - no escalation trigger of the step fires without a granted request;
//   - every attempt is inside the scope of the used unit and outside both
//     deny lists ([DecideStep]).
//
// The verdict is the strictest effect among the reasons: a refusal, else a
// wait, else a suspension. A step that waits for another step is not yet
// asked for a grant. There is one exception: a step that completed
// successfully gets the verdict EnactDone whatever other reasons are found.
// EnactDone is not a permission; the step is not enacted again, and
// [Enactment.Enactable] is false for it.
//
// A plan that was not made by [CheckPlaybook], the zero value included, is
// refused with CodePlanNotChecked for every step.
//
// The escalation triggers a step declares are evaluated before it is
// enacted, which is when the run lets it begin, and any one that fires
// suspends it (SPEC.md:2046-2048). requires_approval always fires. insufficient_authority_level fires when
// the level check says so, and when no required level is given.
// confidence_below_threshold fires when the reported confidence is below
// the threshold, and when either is not given. A trigger outside the
// vocabulary always fires. A trigger that cannot be evaluated fires: a gate
// the author wrote must not open because the runtime has nothing to test
// it with.
//
// A fired trigger is lifted by the step's recorded Approval being granted,
// except for an insufficient level that the level check found: that is
// lifted only by a grant in Grants that raises the binding sources, since
// the level is computed again (SPEC.md:1589-1591).
func (pl Plan) Enactment(q StepQuery) Enactment {
	e := Enactment{Step: q.Step}
	add := func(r Reason) { e.Reasons = append(e.Reasons, r) }
	i, ok := pl.graph.lookup(q.Step)
	switch {
	case !pl.checked:
		add(Reason{Code: CodePlanNotChecked, Effect: EffectRefuse})
	case !pl.graph.Usable():
		add(Reason{Code: pl.graph.Problem(), Effect: EffectRefuse, Final: true})
	case !pl.sound():
		// CheckPlaybook never returns such a plan. The case is kept so that
		// a plan with a check missing is refused and not read.
		add(Reason{Code: CodePlanNotChecked, Effect: EffectRefuse})
	case !ok:
		add(Reason{Code: CodeRunUnknownStep, Effect: EffectRefuse})
	}
	if len(e.Reasons) > 0 {
		e.Run, e.Verdict = RunRefused, EnactRefused
		return e
	}

	// The manifest.
	e.Reasons = append(e.Reasons, pl.static[i]...)
	for j, rs := range pl.static {
		if j != i && len(rs) > 0 {
			add(Reason{Code: CodePlaybookNotEnactable, Effect: EffectRefuse, Final: true, Step: pl.playbook.Steps[j].ID})
		}
	}

	// The run.
	st := pl.graph.Progress(q.Run, q.Concurrent)
	e.Run = st.Status
	approval := GrantOutcome("")
	awaitsApproval, beforeEnactment := false, false
	if st.Status == RunRefused {
		add(Reason{Code: st.Code, Effect: EffectRefuse, Step: st.Subject})
	} else {
		for _, r := range q.Run {
			if r.Step == q.Step {
				approval = r.Approval
			}
		}
		s := st.Steps[i]
		e.Status = s.Status
		blockers := func(effect Effect) {
			for _, b := range s.BlockedBy {
				add(Reason{Code: b.Code, Effect: effect, Step: b.Step})
			}
		}
		switch s.Status {
		case StepReady:
			beforeEnactment = true
		case StepCompleted:
			add(Reason{Code: CodeStepCompleted, Effect: EffectRefuse})
		case StepRunning:
			if s.Code == CodeStepInFlightAtAbort {
				add(Reason{Code: s.Code, Effect: EffectRefuse, Step: st.Subject})
			} else {
				add(Reason{Code: CodeStepRunning, Effect: EffectWait})
			}
		case StepUnverified:
			add(Reason{Code: CodeStepNotEvaluated, Effect: EffectWait})
		case StepPending:
			blockers(EffectWait)
		case StepSuspended:
			if s.Failure == "" {
				awaitsApproval, beforeEnactment = true, true
			} else {
				add(Reason{Code: s.Code, Effect: EffectSuspend})
			}
		case StepBlocked:
			blockers(EffectRefuse)
			if len(s.BlockedBy) == 0 {
				add(Reason{Code: s.Code, Effect: EffectRefuse})
			}
		case StepFailed:
			code := CodeStepFailed
			if s.Code != "" {
				code = s.Code
			}
			add(Reason{Code: code, Effect: EffectRefuse})
		default:
			add(Reason{Code: CodeStepBlocked, Effect: EffectRefuse, Step: st.Subject})
		}
		if st.Status == RunAborted && !slices.ContainsFunc(e.Reasons, func(r Reason) bool { return r.Code == CodeRunAborted }) {
			add(Reason{Code: CodeRunAborted, Effect: EffectRefuse, Step: st.Subject})
		}
	}

	// Authority.
	step := pl.playbook.Steps[i]
	e.Authority = EvaluateWithGrants(pl.decl, pl.request(i, q.Subjects, q.Levels), q.Grants)
	levelEscalates := false
	switch {
	case e.Authority.Status == StatusNone:
		for _, code := range errorCodes(e.Authority.Diagnostics) {
			if !slices.ContainsFunc(pl.static[i], func(r Reason) bool { return r.Code == code }) {
				add(Reason{Code: code, Effect: EffectRefuse, Binding: e.Authority.Binding})
			}
		}
	case q.Required.Set:
		e.Level = CheckLevel(pl.decl.scale, e.Authority, q.Required.Value)
		switch e.Level.Outcome {
		case LevelEscalate:
			levelEscalates = true
			refs := make([]SourceRef, len(e.Level.BindingSourceRefs))
			for k, id := range e.Level.BindingSourceRefs {
				refs[k] = SourceRef{Origin: OriginCeiling, ID: id}
			}
			add(Reason{Code: CodeStepEscalation, Effect: EffectSuspend, Trigger: e.Level.Trigger, Binding: refs})
		case LevelRefused:
			add(Reason{Code: e.Level.Code, Effect: EffectRefuse, Binding: e.Authority.Binding})
		}
	}

	// The step's own escalation triggers. They are evaluated when the run
	// lets the step begin: not while it waits for another step, and not
	// for a step that ran, is running or can no longer run.
	fired := false
	var seen []string
	for _, name := range step.Escalation {
		if !beforeEnactment || slices.Contains(seen, name) {
			continue
		}
		seen = append(seen, name)
		fires := true
		switch t, _ := ParseTrigger(name); t {
		case TriggerInsufficientAuthorityLevel:
			// With a required level the level check above has decided.
			fires = !q.Required.Set
		case TriggerConfidenceBelowThreshold:
			fires = !q.Confidence.Set || !q.Threshold.Set || ConfidenceEscalates(q.Threshold, q.Confidence.Value)
		}
		if !fires || approval == GrantGranted {
			continue
		}
		fired = true
		code := CodeStepEscalation
		if approval == GrantPending {
			code = CodeStepGrantPending
		}
		add(Reason{Code: code, Effect: EffectSuspend, Trigger: Trigger(name)})
	}
	if awaitsApproval && !fired && !levelEscalates {
		add(Reason{Code: CodeStepGrantPending, Effect: EffectSuspend})
	}

	// The attempts.
	if len(q.Attempts) > MaxAttempts {
		add(Reason{Code: CodeStepAttemptsLimit, Effect: EffectRefuse})
	} else {
		use, target, _ := pl.use(i)
		ctx := Step{PlaybookDeny: pl.deny(), Inline: use.Inline, Skill: target.Scope}
		for _, a := range q.Attempts {
			dec := DecideStep(ctx, a)
			e.Scope = append(e.Scope, dec)
			if dec.Verdict == VerdictDenied {
				add(Reason{
					Code: dec.Code, Effect: EffectRefuse, Final: dec.Prohibited(),
					Attempt: a, Source: dec.Source, Pattern: dec.Pattern,
				})
			}
		}
	}

	e.Verdict = verdict(e.Reasons)
	if e.Status == StepCompleted && e.Run != RunRefused {
		// The one verdict that is not the strictest effect: see EnactDone.
		e.Verdict = EnactDone
	}
	return e
}

// verdict returns the strictest effect among the reasons. A refusal decides
// before a wait, and a wait before a suspension: a grant request is raised
// when the step's turn has come. Only an empty list allows the step, and a
// reason with an effect outside the vocabulary refuses.
func verdict(reasons []Reason) EnactVerdict {
	const (
		none = iota
		suspend
		wait
		refuse
	)
	worst := none
	for _, r := range reasons {
		switch r.Effect {
		case EffectSuspend:
			worst = max(worst, suspend)
		case EffectWait:
			worst = max(worst, wait)
		default:
			worst = refuse
		}
	}
	switch worst {
	case none:
		return EnactNow
	case suspend:
		return EnactSuspend
	case wait:
		return EnactWait
	}
	return EnactRefused
}

// PlaybookUses is one playbook and the unit ids its steps name with uses.
type PlaybookUses struct {
	// ID is the playbook's unit id.
	ID string
	// Uses holds the unit ids its steps name, in any order.
	Uses []string
}

// NestingCycles returns the cycles among playbooks that use each other, in
// the form of [StepGraph.Cycles]: a playbook that uses itself is a cycle of
// one. The code is CodeNestingCycle when there is one, and "" when there is
// none.
//
// A step that uses a playbook is an error whether or not it closes a cycle
// (SPEC.md:2083-2085, reported by [CheckStepEligibility]): nesting is not
// specified, so the depth allowed is none. The spec gives the reason, that a
// combined depends_on graph would escape the cycle check of each playbook.
// This function shows that worse case to an author.
//
// Only a use of an id that the list declares is an edge; the first
// declaration of an id counts. More than MaxPlaybooks playbooks, or a
// playbook with more than MaxSteps uses, is refused with a limit code.
func NestingCycles(playbooks []PlaybookUses) ([][]string, Code) {
	if len(playbooks) > MaxPlaybooks {
		return nil, CodeNestingLimit
	}
	index := make(map[string]int, len(playbooks))
	for i, p := range playbooks {
		if len(p.Uses) > MaxSteps {
			return nil, CodeStepsLimit
		}
		if _, dup := index[p.ID]; !dup {
			index[p.ID] = i
		}
	}
	adj := make([][]int, len(playbooks))
	for i, p := range playbooks {
		for _, u := range p.Uses {
			if j, ok := index[u]; ok {
				adj[i] = append(adj[i], j)
			}
		}
	}
	var out [][]string
	for _, comp := range cyclicComponents(adj, nil) {
		members := make([]string, len(comp))
		for k, i := range comp {
			members[k] = playbooks[i].ID
		}
		out = append(out, members)
	}
	if len(out) > 0 {
		return out, CodeNestingCycle
	}
	return nil, ""
}
