package governance

import "math"

// Trigger is a reason to raise a grant request (SPEC §3.14).
type Trigger string

// The trigger vocabulary of SPEC.md:1572-1578.
const (
	// TriggerRequiresApproval: a §4.17 action is requires_approval.
	TriggerRequiresApproval Trigger = "requires_approval"
	// TriggerInsufficientAuthorityLevel: the effective authority level is
	// lower than the task needs.
	TriggerInsufficientAuthorityLevel Trigger = "insufficient_authority_level"
	// TriggerConfidenceBelowThreshold: the agent reported a confidence
	// below the task type's confidence_threshold. It is evaluated after
	// synthesis, by a runtime.
	TriggerConfidenceBelowThreshold Trigger = "confidence_below_threshold"
)

// Triggers returns the trigger vocabulary.
func Triggers() []Trigger {
	return []Trigger{TriggerRequiresApproval, TriggerInsufficientAuthorityLevel, TriggerConfidenceBelowThreshold}
}

// ParseTrigger reads a trigger name. It reports false for a name outside
// the vocabulary.
func ParseTrigger(s string) (Trigger, bool) {
	for _, t := range Triggers() {
		if s == string(t) {
			return t, true
		}
	}
	return "", false
}

// GrantScope is how long a grant holds (SPEC.md:1563).
type GrantScope string

// The grant scopes of SPEC §3.14.
const (
	GrantSingleUse GrantScope = "single_use"
	GrantTimeBound GrantScope = "time_bound"
	GrantStanding  GrantScope = "standing"
)

// LevelOutcome is the answer to "does the authority ceiling refuse this
// level?". It is the answer of one mechanism, the declared levels and
// grant_ceiling of SPEC §3.13, and never an authorisation to act.
type LevelOutcome string

const (
	// LevelWithinCeiling: this mechanism does not refuse the requested
	// level, and no grant request is needed for it. Either the level does
	// not exceed the effective level, or nothing that applies declares a
	// ceiling; LevelCheck.Code is CodeNoCeilingDeclared in the second case.
	//
	// It does not say the task may run. The §4.17 permission, the
	// action_scope, the eligibility grant and the runtime's own policy
	// decide that, each on its own. With no ceiling declared it says the
	// least: the manifest is silent, which is not a grant of any level.
	LevelWithinCeiling LevelOutcome = "within_ceiling"
	// LevelEscalate: the requested level exceeds the effective level and a
	// grant request naming BindingSourceRefs can raise it.
	LevelEscalate LevelOutcome = "escalate"
	// LevelRefused: the requested level cannot be reached by a grant.
	LevelRefused LevelOutcome = "refused"
)

// LevelCheck says whether a requested level needs escalation, and what a
// grant request for it must carry.
//
// An Outcome of LevelWithinCeiling means "this mechanism does not refuse",
// never "authorised". A caller that needs to know whether a ceiling was
// checked at all reads Code: it is CodeNoCeilingDeclared when there was none.
type LevelCheck struct {
	// Outcome is the answer.
	Outcome LevelOutcome
	// Trigger is TriggerInsufficientAuthorityLevel when Outcome is
	// LevelEscalate.
	Trigger Trigger
	// BindingSourceRefs are all grant_ceiling sources tied for the minimum.
	// A grant must raise them together (SPEC.md:1585-1588).
	BindingSourceRefs []string
	// CurrentLevel and RequestedLevel are the grant request's
	// current_effective_level and requested_level. CurrentLevel is "" when
	// there is no effective level: no authority, or no ceiling declared.
	CurrentLevel, RequestedLevel string
	// Code says why Outcome is LevelRefused. With LevelWithinCeiling it is
	// CodeNoCeilingDeclared when no ceiling applies, and "" when the level
	// was compared with a ceiling and is within it. With LevelEscalate it
	// is "".
	Code Code
}

// NoCeiling reports whether the check found no ceiling to compare with: the
// effective level was unconstrained. The outcome is then LevelWithinCeiling
// for want of a ceiling, which grants nothing.
func (c LevelCheck) NoCeiling() bool { return c.Code == CodeNoCeilingDeclared }

// CheckLevel compares the level a task needs with an effective authority
// level.
//
// The outcome LevelWithinCeiling means that this mechanism does not refuse
// the level. It is never an authorisation: CheckLevel knows the ceiling and
// nothing else. When the effective level is unconstrained there is no
// ceiling, so every level of the scale is "within" it; the outcome is still
// LevelWithinCeiling, and it carries CodeNoCeilingDeclared so that a caller
// can tell "checked and within" from "nothing to check" ([LevelCheck.NoCeiling]).
// [StatusUnconstrained] is not a grant of the top level, and neither is this.
//
// The request is refused, not escalated, when the requested level is not on
// the scale, when the effective level is none (a grant cannot repair a
// manifest error), and when a source that holds the minimum is not a
// grant_ceiling source: a grant names grant_ceiling sources only
// (SPEC.md:1589-1591), so nothing can raise a subject's own level or an
// inline level.
//
// effective is read only in the form [Evaluate] returns it on this scale: a
// level whose Rank is the rank of its Level, or an unconstrained result with
// no level and RankNone. Any other value is refused as no authority, the
// zero value and a Result with some fields left out included.
func CheckLevel(scale Scale, effective Result, requested string) LevelCheck {
	c := LevelCheck{CurrentLevel: effective.Level, RequestedLevel: requested}
	want := scale.Rank(requested)
	isLevel := effective.Status == StatusLevel && effective.Rank != RankNone && scale.Rank(effective.Level) == effective.Rank
	isUnconstrained := effective.Status == StatusUnconstrained && effective.Rank == RankNone && effective.Level == ""
	switch {
	case want == RankNone:
		c.Outcome, c.Code = LevelRefused, CodeRequestedLevelUnknown
	case isUnconstrained:
		c.Outcome, c.Code = LevelWithinCeiling, CodeNoCeilingDeclared
	case !isLevel:
		c.Outcome, c.Code = LevelRefused, CodeNotGrantable
	case want <= effective.Rank:
		c.Outcome = LevelWithinCeiling
	default:
		for _, b := range effective.Binding {
			if b.Origin != OriginCeiling {
				c.Outcome, c.Code, c.BindingSourceRefs = LevelRefused, CodeBindingNotGrantable, nil
				return c
			}
			c.BindingSourceRefs = append(c.BindingSourceRefs, b.ID)
		}
		c.Outcome, c.Trigger = LevelEscalate, TriggerInsufficientAuthorityLevel
	}
	return c
}

// ValidLevelRequest reports whether requested_level exceeds
// current_effective_level, both on the scale. A grant request that fails
// this is invalid and never reaches a grantor (SPEC.md:1592-1593).
func ValidLevelRequest(scale Scale, current, requested string) bool {
	c, r := scale.Rank(current), scale.Rank(requested)
	return c != RankNone && r > c
}

// GrantScopeAllowed reports whether a grant for a trigger may have a scope.
// A confidence_below_threshold grant is single_use only (SPEC.md:1598). An
// unknown trigger or scope is not allowed.
func GrantScopeAllowed(trigger Trigger, scope GrantScope) bool {
	if _, ok := ParseTrigger(string(trigger)); !ok {
		return false
	}
	switch scope {
	case GrantSingleUse:
		return true
	case GrantTimeBound, GrantStanding:
		return trigger != TriggerConfidenceBelowThreshold
	}
	return false
}

// GrantNeedsExpiry reports whether a grant must carry an expiry: always for
// time_bound, and for standing when it raises a source that is listed in a
// mandatory_sources (SPEC.md:1594-1597). A single_use grant needs none. A
// scope outside the vocabulary, the zero value included, needs one: such a
// grant is not valid ([GrantScopeAllowed]), and a check that asks only this
// question must not read it as a grant that may stand without an end.
func GrantNeedsExpiry(scope GrantScope, bindingSourceRefs, mandatory []string) bool {
	switch scope {
	case GrantSingleUse:
		return false
	case GrantStanding:
		for _, ref := range bindingSourceRefs {
			for _, m := range mandatory {
				if ref == m {
					return true
				}
			}
		}
		return false
	}
	return true
}

// OptNumber is a number field that may be absent. The zero value is absent.
type OptNumber struct {
	Value float64
	Set   bool
}

// Number returns a declared number field.
func Number(v float64) OptNumber { return OptNumber{Value: v, Set: true} }

// ConfidenceEscalates reports whether a reported confidence must raise a
// confidence_below_threshold request for a task type (SPEC.md:1579-1582).
// It is the comparison only; a runtime supplies the observed value after
// synthesis.
//
// An absent threshold never escalates. A threshold outside 0 to 1, and an
// observed value that is outside 0 to 1 or not a number, always escalate:
// a limit that cannot be read is the strictest limit.
func ConfidenceEscalates(threshold OptNumber, observed float64) bool {
	if !threshold.Set {
		return false
	}
	t := threshold.Value
	if math.IsNaN(t) || t < 0 || t > 1 {
		return true
	}
	if math.IsNaN(observed) || observed < 0 || observed > 1 {
		return true
	}
	return observed < t
}
