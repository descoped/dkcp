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

// LevelOutcome is the answer to "may the task run at this level?".
type LevelOutcome string

const (
	// LevelWithinCeiling: the requested level does not exceed the
	// effective level. No escalation is needed.
	LevelWithinCeiling LevelOutcome = "within_ceiling"
	// LevelEscalate: the requested level exceeds the effective level and a
	// grant request naming BindingSourceRefs can raise it.
	LevelEscalate LevelOutcome = "escalate"
	// LevelRefused: the requested level cannot be reached by a grant.
	LevelRefused LevelOutcome = "refused"
)

// LevelCheck says whether a requested level needs escalation, and what a
// grant request for it must carry.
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
	// current_effective_level and requested_level.
	CurrentLevel, RequestedLevel string
	// Code says why Outcome is LevelRefused.
	Code Code
}

// CheckLevel compares the level a task needs with an effective authority
// level.
//
// The request is refused, not escalated, when the requested level is not on
// the scale, when the effective level is none (a grant cannot repair a
// manifest error), and when a source that holds the minimum is not a
// grant_ceiling source: a grant names grant_ceiling sources only
// (SPEC.md:1589-1591), so nothing can raise a subject's own level or an
// inline level.
func CheckLevel(scale Scale, effective Result, requested string) LevelCheck {
	c := LevelCheck{CurrentLevel: effective.Level, RequestedLevel: requested}
	want := scale.Rank(requested)
	switch {
	case want == RankNone:
		c.Outcome, c.Code = LevelRefused, CodeRequestedLevelUnknown
	case effective.Status == StatusUnconstrained:
		c.Outcome = LevelWithinCeiling
	case effective.Status != StatusLevel:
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
// mandatory_sources (SPEC.md:1594-1597).
func GrantNeedsExpiry(scope GrantScope, bindingSourceRefs, mandatory []string) bool {
	switch scope {
	case GrantTimeBound:
		return true
	case GrantStanding:
		for _, ref := range bindingSourceRefs {
			for _, m := range mandatory {
				if ref == m {
					return true
				}
			}
		}
	}
	return false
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
