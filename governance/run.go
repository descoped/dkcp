package governance

// StepPhase is what a runtime recorded about the enactment of one step. The
// spec requires the record (SPEC.md:2020-2021, 2043-2044) and names no values;
// these are the distinctions its rules need.
type StepPhase string

// The phases of a step.
const (
	// PhaseNotBegun: the step has not been enacted. The empty string means
	// the same.
	PhaseNotBegun StepPhase = "not_begun"
	// PhaseRunning: the step is being enacted.
	PhaseRunning StepPhase = "running"
	// PhaseTerminated: the enactment terminated normally and did not time
	// out. Whether the step completed successfully depends on its
	// success_condition.
	PhaseTerminated StepPhase = "terminated_normally"
	// PhaseAbnormal: the enactment terminated abnormally. The step failed.
	PhaseAbnormal StepPhase = "terminated_abnormally"
	// PhaseTimedOut: the step's timeout elapsed. The step failed.
	PhaseTimedOut StepPhase = "timed_out"
	// PhaseCancelled: the step was in flight when the run aborted, and was
	// cancelled.
	PhaseCancelled StepPhase = "cancelled"
	// PhaseSuperseded: the step was in flight when the run aborted, and was
	// left to finish. Its result is superseded by the abort.
	PhaseSuperseded StepPhase = "superseded"
)

// ConditionOutcome is the recorded outcome of a step's success_condition
// (SPEC.md:2028). The empty string means that none was recorded.
type ConditionOutcome string

// The three outcomes.
const (
	ConditionConfirmed    ConditionOutcome = "confirmed"
	ConditionNotConfirmed ConditionOutcome = "not_confirmed"
	ConditionNotEvaluated ConditionOutcome = "not_evaluated"
)

// GrantOutcome is the status of a grant request (SPEC.md:1564). The empty
// string means that no request was raised.
type GrantOutcome string

// The statuses of a grant request.
const (
	GrantPending GrantOutcome = "pending"
	GrantGranted GrantOutcome = "granted"
	GrantDenied  GrantOutcome = "denied"
	GrantExpired GrantOutcome = "expired"
)

// StepRecord is what a runtime knows about one step of a run. A step with
// no record has not begun.
type StepRecord struct {
	// Step is the step's id.
	Step string
	// Phase is how far the enactment got.
	Phase StepPhase
	// Condition is the outcome of the step's success_condition. It is read
	// only when Phase is PhaseTerminated.
	Condition ConditionOutcome
	// Approval is the grant request raised before the step is enacted,
	// when one of its escalation triggers fired. It is the request in force
	// for the next enactment: a runtime that issued a single-use grant
	// clears it once the step has been enacted.
	Approval GrantOutcome
	// FailureGrant is the grant request raised after the step failed with
	// on_failure: escalate. A runtime clears it when it enacts the step
	// again.
	FailureGrant GrantOutcome
}

// FailureKind says which of the three failures of SPEC.md:2020-2021 a step
// had.
type FailureKind string

// The failures of a step.
const (
	FailureAbnormal  FailureKind = "abnormal_termination"
	FailureCondition FailureKind = "success_condition_not_confirmed"
	FailureTimeout   FailureKind = "timeout"
)

// StepStatus is the state of one step in a run, derived from the records
// and the graph.
type StepStatus string

// The statuses of a step.
const (
	// StepCompleted: the step completed successfully. It terminated
	// normally, did not time out, and its success_condition is confirmed or
	// absent (SPEC.md:2029-2031). Only this status satisfies a depends_on.
	StepCompleted StepStatus = "completed"
	// StepReady: the step may begin now, as far as the graph and the run
	// decide. Every step it depends on, directly or through others,
	// completed successfully.
	StepReady StepStatus = "ready"
	// StepPending: the step has not begun and cannot begin yet. What it
	// waits for can still happen.
	StepPending StepStatus = "pending"
	// StepRunning: the step is being enacted.
	StepRunning StepStatus = "running"
	// StepSuspended: the step waits for a grant, before its enactment or
	// after a failure with on_failure: escalate.
	StepSuspended StepStatus = "suspended"
	// StepUnverified: the step terminated normally and its declared
	// success_condition was not evaluated. It did not fail and it did not
	// complete successfully, so it satisfies no dependency
	// (SPEC.md:2031-2033).
	StepUnverified StepStatus = "unverified"
	// StepFailed: the step failed and will not be enacted again in this
	// run.
	StepFailed StepStatus = "failed"
	// StepBlocked: the step has not begun and can no longer be enacted in
	// this run: a step it depends on failed or is itself blocked, or the
	// run aborted.
	StepBlocked StepStatus = "blocked"
	// StepCancelled and StepSuperseded: the step was in flight when the
	// run aborted (SPEC.md:2043-2044).
	StepCancelled  StepStatus = "cancelled"
	StepSuperseded StepStatus = "superseded"
)

// RunStatus is the state of a run as a whole. The spec has no vocabulary
// for it; these are the states its rules distinguish.
type RunStatus string

// The statuses of a run.
const (
	// RunRefused: the graph is not usable, or the records cannot be read
	// or contradict the rules. Nothing may be enacted.
	RunRefused RunStatus = "refused"
	// RunAborted: a step failed with on_failure: abort, or a grant request
	// of a step was denied or expired. No further step may begin
	// (SPEC.md:2043-2044).
	RunAborted RunStatus = "aborted"
	// RunActive: a step may begin now, or one is being enacted.
	RunActive RunStatus = "active"
	// RunWaiting: nothing may begin and nothing is being enacted, and the
	// run is not over: a step waits for a grant, or a success_condition
	// waits to be evaluated.
	RunWaiting RunStatus = "waiting"
	// RunCompleted: every step completed successfully.
	RunCompleted RunStatus = "completed"
	// RunIncomplete: nothing more can happen and not every step completed
	// successfully: a step failed with on_failure: continue, and the steps
	// that depend on it were never enacted. It is not a success.
	RunIncomplete RunStatus = "incomplete"
)

// Blocker names one step that holds another back, and why.
type Blocker struct {
	// Step is the step that holds.
	Step string
	// Code says how.
	Code Code
}

// StepState is the state of one step in a run.
type StepState struct {
	// ID is the step's id.
	ID string
	// Status is the step's state.
	Status StepStatus
	// Failure says how a step failed. It is set for StepFailed, and for a
	// failed step that is suspended or ready to be enacted again.
	Failure FailureKind
	// Code refines Status where it has more than one cause; see the Code
	// constants for a run.
	Code Code
	// BlockedBy lists what holds a step that is pending or blocked: for
	// each direct dependency that has not completed successfully, the
	// dependency and its state; after an abort, the step that aborted the
	// run; without concurrency, the step that goes first.
	BlockedBy []Blocker
}

// RunState is the state of a run of a playbook.
type RunState struct {
	// Status is the state of the run.
	Status RunStatus
	// Code says why the run is refused, and is CodeRunAborted for an
	// aborted run.
	Code Code
	// Subject is the step the Code is about: the step that aborted the
	// run, or the step whose record is refused.
	Subject string
	// Steps holds the state of every step, in declaration order. It is nil
	// for a refused run.
	Steps []StepState
	// Enactable lists the steps that may begin now, in the order of
	// [StepGraph.Order]. Without concurrency it holds at most one step.
	// What else must hold before a step is enacted (eligibility, authority,
	// escalation, scope) is decided by [Plan.Enactment].
	Enactable []string
	// WaitingOn lists the steps the run waits on: those running, suspended
	// or unverified, in the order of enactment. Without concurrency it
	// holds at most one step, the one the run has reached, and it is empty
	// when Enactable is not.
	WaitingOn []string
}

// stepBase is what a record alone says about a step.
type stepBase uint8

const (
	baseNotBegun stepBase = iota
	baseRunning
	baseCompleted
	baseUnverified
	baseFailed
	baseCancelled
	baseSuperseded
)

// Progress derives the state of a run from the records of its steps.
//
// concurrent says whether the implementation enacts independent steps
// concurrently. If it does, every step whose dependencies completed
// successfully may begin (SPEC.md:2014-2015). If it does not, steps are
// enacted one at a time in the order of [StepGraph.Order]
// (SPEC.md:2015-2016), and the run does not go past a step that is running,
// suspended or unverified. That step is then the only one in Enactable or
// WaitingOn: every later step is pending behind it, also one whose own
// grant request is pending.
//
// The rules, each from SPEC §4.3b:
//
//   - A step completed successfully only when it terminated normally, did
//     not time out, and its success_condition is confirmed or absent. A
//     declared condition that was not evaluated, or has no recorded
//     outcome, leaves the step unverified.
//   - A step may begin only when every step it depends on, directly or
//     through others, completed successfully. A failed, blocked, unverified
//     or suspended step satisfies nothing, whatever its on_failure.
//   - A failure with on_failure: abort ends the run: nothing more may
//     begin. So does a denied or expired grant request, before enactment or
//     after a failure.
//   - A failure with on_failure: continue leaves the rest of the run going
//     and blocks every step that depends on the failed one.
//   - A failure with on_failure: escalate suspends the step until its grant
//     request is resolved. A granted request lets the step be enacted
//     again; it does not make the failed enactment a success.
//
// The run is refused when the graph is not usable, a record names an
// unknown step or a step twice, a record holds a value that is not in the
// vocabulary, or the records show a step enacted against the rules: begun
// before its dependencies completed, begun while its grant request was
// pending, denied or expired, or cancelled or superseded with no abort.
// Without concurrency the run is also refused when a step has begun while
// an earlier step in the order of enactment is not settled.
func (g StepGraph) Progress(run []StepRecord, concurrent bool) RunState {
	refuse := func(code Code, subject string) RunState {
		return RunState{Status: RunRefused, Code: code, Subject: subject}
	}
	if !g.Usable() {
		return refuse(g.Problem(), "")
	}
	n := len(g.ids)
	if len(run) > n {
		// More records than steps: one is unknown or repeated. Find which,
		// reading no more than one record past the number of steps.
		run = run[:n+1]
	}
	records := make([]*StepRecord, n)
	for k := range run {
		r := &run[k]
		i, ok := g.index[r.Step]
		switch {
		case !ok:
			return refuse(CodeRunUnknownStep, r.Step)
		case records[i] != nil:
			return refuse(CodeRunDuplicateRecord, r.Step)
		}
		records[i] = r
	}

	base := make([]stepBase, n)
	failure := make([]FailureKind, n)
	approval := make([]GrantOutcome, n)
	retry := make([]GrantOutcome, n)
	for i, r := range records {
		if r == nil {
			continue
		}
		if !validGrant(r.Approval) || !validGrant(r.FailureGrant) {
			return refuse(CodeRunRecordInvalid, r.Step)
		}
		approval[i], retry[i] = r.Approval, r.FailureGrant
		switch r.Phase {
		case "", PhaseNotBegun:
		case PhaseRunning:
			base[i] = baseRunning
		case PhaseAbnormal:
			base[i], failure[i] = baseFailed, FailureAbnormal
		case PhaseTimedOut:
			base[i], failure[i] = baseFailed, FailureTimeout
		case PhaseCancelled:
			base[i] = baseCancelled
		case PhaseSuperseded:
			base[i] = baseSuperseded
		case PhaseTerminated:
			switch r.Condition {
			case ConditionNotConfirmed:
				// An evaluation that says no is a failure, also where the
				// manifest declares no condition.
				base[i], failure[i] = baseFailed, FailureCondition
			case ConditionConfirmed:
				base[i] = baseCompleted
			case ConditionNotEvaluated, "":
				if base[i] = baseCompleted; g.condition[i] {
					base[i] = baseUnverified
				}
			default:
				return refuse(CodeRunRecordInvalid, r.Step)
			}
		default:
			return refuse(CodeRunRecordInvalid, r.Step)
		}
		begun := base[i] != baseNotBegun
		if begun && (approval[i] == GrantPending || approval[i] == GrantDenied || approval[i] == GrantExpired) {
			return refuse(CodeRunEnactedWithoutGrant, r.Step)
		}
		if retry[i] != "" && (base[i] != baseFailed || g.failure[i] != OnFailureEscalate) {
			return refuse(CodeRunRecordInvalid, r.Step)
		}
	}

	// A step that began had every dependency completed, and a completed
	// step keeps its dependents satisfied only if that holds all the way
	// down.
	satisfied := make([]bool, n)
	for _, i := range g.order {
		open := false
		for _, j := range g.deps[i] {
			if !satisfied[j] {
				open = true
			}
		}
		if base[i] != baseNotBegun && open {
			return refuse(CodeRunDependencyViolated, g.ids[i])
		}
		satisfied[i] = base[i] == baseCompleted
	}

	st := RunState{Steps: make([]StepState, n)}
	for i := range st.Steps {
		st.Steps[i] = StepState{ID: g.ids[i], Failure: failure[i]}
	}

	// The step that aborts the run. When several do, it is the first in
	// the order of enactment; the records carry no times.
	aborter, grantRefused := -1, false
	for _, i := range g.order {
		denied := func(o GrantOutcome) bool { return o == GrantDenied || o == GrantExpired }
		failed := base[i] == baseFailed
		if failed && g.failure[i] == OnFailureAbort || failed && denied(retry[i]) || denied(approval[i]) {
			aborter, grantRefused = i, denied(retry[i]) || denied(approval[i])
			break
		}
	}
	if aborter < 0 {
		for i, b := range base {
			if b == baseCancelled || b == baseSuperseded {
				return refuse(CodeRunRecordInvalid, g.ids[i])
			}
		}
	}

	if aborter >= 0 {
		st.Status, st.Code, st.Subject = RunAborted, CodeRunAborted, g.ids[aborter]
		for i := range st.Steps {
			s := &st.Steps[i]
			switch base[i] {
			case baseNotBegun:
				s.Status = StepBlocked
				if i != aborter {
					s.BlockedBy = []Blocker{{Step: g.ids[aborter], Code: CodeRunAborted}}
				}
			case baseRunning:
				s.Status, s.Code = StepRunning, CodeStepInFlightAtAbort
			case baseCompleted:
				s.Status = StepCompleted
			case baseUnverified:
				s.Status = StepUnverified
			case baseFailed:
				s.Status = StepFailed
			case baseCancelled:
				s.Status = StepCancelled
			case baseSuperseded:
				s.Status = StepSuperseded
			}
		}
		if grantRefused {
			st.Steps[aborter].Code = CodeStepGrantRefused
		}
		return st
	}

	// dead marks a step that can no longer complete in this run.
	dead := make([]bool, n)
	for _, i := range g.order {
		s := &st.Steps[i]
		switch base[i] {
		case baseRunning:
			s.Status = StepRunning
		case baseCompleted:
			s.Status = StepCompleted
		case baseUnverified:
			s.Status, s.Code = StepUnverified, CodeStepNotEvaluated
		case baseFailed:
			switch {
			case g.failure[i] == OnFailureContinue:
				s.Status, dead[i] = StepFailed, true
			case retry[i] == GrantGranted:
				s.Status, s.Code = StepReady, CodeStepReenactGranted
			case retry[i] == GrantPending:
				s.Status, s.Code = StepSuspended, CodeStepGrantPending
			default:
				s.Status, s.Code = StepSuspended, CodeStepGrantRequired
			}
		case baseNotBegun:
			for _, j := range g.deps[i] {
				switch {
				case satisfied[j]:
				case dead[j] && st.Steps[j].Status == StepFailed:
					s.BlockedBy = append(s.BlockedBy, Blocker{Step: g.ids[j], Code: CodeStepDependencyFailed})
				case dead[j]:
					s.BlockedBy = append(s.BlockedBy, Blocker{Step: g.ids[j], Code: CodeStepDependencyBlocked})
				}
			}
			if len(s.BlockedBy) > 0 {
				s.Status, dead[i] = StepBlocked, true
				continue
			}
			for _, j := range g.deps[i] {
				if satisfied[j] {
					continue
				}
				code := CodeStepDependencyNotComplete
				switch st.Steps[j].Status {
				case StepSuspended:
					code = CodeStepDependencySuspended
				case StepUnverified:
					code = CodeStepDependencyNotEvaluated
				}
				s.BlockedBy = append(s.BlockedBy, Blocker{Step: g.ids[j], Code: code})
			}
			switch {
			case len(s.BlockedBy) > 0:
				s.Status = StepPending
			case approval[i] == GrantPending:
				s.Status, s.Code = StepSuspended, CodeStepGrantPending
			default:
				s.Status = StepReady
			}
		}
	}

	// Without concurrency the run takes one step at a time, in the order of
	// enactment (SPEC.md:2015-2016), and does not go past a step that is not
	// settled. The first such step is the head, and it is the only step the
	// run acts on or waits on. Every step after it has not begun, and waits
	// for the head whatever else holds for it: a step that would be ready,
	// and a step whose grant request is already pending, are both pending.
	// A step after the head that has begun was enacted out of turn, and the
	// records are not those of a run without concurrency.
	if !concurrent {
		head := -1
		for _, i := range g.order {
			s := &st.Steps[i]
			settled := s.Status == StepCompleted || s.Status == StepFailed || s.Status == StepBlocked
			switch {
			case head < 0 && settled:
			case head < 0:
				head = i
			case base[i] != baseNotBegun:
				return refuse(CodeRunNotSequential, g.ids[i])
			case s.Status == StepReady || s.Status == StepSuspended:
				if s.Status == StepSuspended {
					// The steps that depend on it wait for a step that has
					// not completed, not for a suspended one.
					for _, j := range g.dependents[i] {
						for k, b := range st.Steps[j].BlockedBy {
							if b.Step == s.ID && b.Code == CodeStepDependencySuspended {
								st.Steps[j].BlockedBy[k].Code = CodeStepDependencyNotComplete
							}
						}
					}
				}
				s.Status, s.Code = StepPending, ""
				s.BlockedBy = []Blocker{{Step: g.ids[head], Code: CodeStepNotNext}}
			}
		}
	}

	completed, running := 0, false
	for _, i := range g.order {
		switch s := st.Steps[i]; s.Status {
		case StepReady:
			st.Enactable = append(st.Enactable, s.ID)
		case StepRunning:
			running = true
			st.WaitingOn = append(st.WaitingOn, s.ID)
		case StepSuspended, StepUnverified:
			st.WaitingOn = append(st.WaitingOn, s.ID)
		case StepCompleted:
			completed++
		}
	}
	switch {
	case len(st.Enactable) > 0 || running:
		st.Status = RunActive
	case len(st.WaitingOn) > 0:
		st.Status = RunWaiting
	case completed == n:
		st.Status = RunCompleted
	default:
		st.Status = RunIncomplete
	}
	return st
}

func validGrant(o GrantOutcome) bool {
	switch o {
	case "", GrantPending, GrantGranted, GrantDenied, GrantExpired:
		return true
	}
	return false
}
