package governance

// The unit kinds of SPEC §4.3a.
const (
	KindKnowledge  = "knowledge"
	KindSchema     = "schema"
	KindService    = "service"
	KindPolicy     = "policy"
	KindExecutable = "executable"
	KindSkill      = "skill"
	KindPlaybook   = "playbook"
)

// GovernedKind reports whether a kind may carry load_eligible: skill and
// playbook, the kinds that act (SPEC.md:2156, 2169).
func GovernedKind(kind string) bool { return kind == KindSkill || kind == KindPlaybook }

// NeverEligibleKind reports whether a kind can never be enacted whatever the
// manifest declares: executable, service and every unknown kind
// (SPEC.md:2169-2171). An absent kind is knowledge and must be passed as
// such.
func NeverEligibleKind(kind string) bool {
	switch kind {
	case KindKnowledge, KindSchema, KindPolicy, KindSkill, KindPlaybook:
		return false
	}
	return true
}

// OptBool is a boolean field that may be absent. The zero value is absent.
// A value that is not a boolean is absent (SPEC §2.1).
type OptBool struct {
	Value bool
	Set   bool
}

// Bool returns a declared boolean field.
func Bool(v bool) OptBool { return OptBool{Value: v, Set: true} }

// Unit is a unit reduced to what the eligibility rules read.
type Unit struct {
	// ID is the unit's id.
	ID string
	// Kind is the unit's kind, "knowledge" when the manifest omits it.
	Kind string
	// LoadEligible is the unit's load_eligible.
	LoadEligible OptBool
	// HasActionScope is true when the unit declares an action_scope, even
	// an empty one.
	HasActionScope bool
}

// Granted reports whether a unit carries the eligibility grant: a governed
// kind with load_eligible: true. Absent is not eligible.
func (u Unit) Granted() bool {
	return GovernedKind(u.Kind) && u.LoadEligible.Set && u.LoadEligible.Value
}

// Eligible reports whether a unit may be enacted on its own declarations:
// it is granted, and a skill also declares an action_scope. An enactor that
// reads a manifest without a validator must apply the same rule
// (SPEC.md:2208-2210). For a playbook the steps decide too; see
// [StepEnactable].
func (u Unit) Eligible() bool {
	return u.Granted() && (u.Kind != KindSkill || u.HasActionScope)
}

// CheckUnitEligibility returns the §4.3c errors of one unit: load_eligible
// on a kind that cannot carry it, whatever its value, and a granted skill
// with no action_scope.
func CheckUnitEligibility(u Unit) []Diagnostic {
	var out []Diagnostic
	if u.LoadEligible.Set && !GovernedKind(u.Kind) {
		out = append(out, Diagnostic{Code: CodeEligibleWrongKind, Severity: SeverityError, Subject: u.ID})
	}
	if u.Kind == KindSkill && u.Granted() && !u.HasActionScope {
		out = append(out, Diagnostic{Code: CodeEligibleSkillNoScope, Severity: SeverityError, Subject: u.ID})
	}
	return out
}

// StepUse is what one playbook step enacts.
type StepUse struct {
	// StepID is the step's id.
	StepID string
	// Inline is true when the step declares action and no uses.
	Inline bool
	// Resolved is true when uses names a declared unit; then Target is it.
	Resolved bool
	Target   Unit
	// Composed is true when the target comes from a composed manifest
	// (§3.11). Whose grant governs it is undefined, so it is never
	// enactable.
	Composed bool
}

// CheckStepEligibility returns what a validator reports about one step of a
// playbook under §4.3b and §4.3c. The severities are the spec's: an error
// for a MUST, a warning for a SHOULD.
func CheckStepEligibility(playbook Unit, s StepUse) []Diagnostic {
	diag := func(code Code, sev Severity) []Diagnostic {
		return []Diagnostic{{Code: code, Severity: sev, Subject: s.StepID}}
	}
	if s.Inline {
		if playbook.Granted() {
			return diag(CodeEligibleInlineStep, SeverityError)
		}
		return nil
	}
	if !s.Resolved {
		return diag(CodeStepTargetUnresolved, SeverityError)
	}
	var out []Diagnostic
	switch {
	case s.Target.Kind == KindPlaybook:
		return diag(CodeStepTargetPlaybook, SeverityError)
	case NeverEligibleKind(s.Target.Kind):
		return diag(CodeStepTargetNeverEligible, SeverityError)
	case s.Target.Kind != KindSkill:
		out = diag(CodeStepTargetNotSkill, SeverityWarning)
	}
	switch {
	case s.Composed:
		out = append(out, diag(CodeStepTargetComposed, SeverityWarning)...)
	case s.Target.Eligible():
	case playbook.Granted():
		out = append(out, diag(CodeStepTargetIneligible, SeverityError)...)
	default:
		out = append(out, diag(CodeStepTargetIneligibleUnreachable, SeverityWarning)...)
	}
	return out
}

// StepEnactable reports whether a step may be enacted as far as eligibility
// goes: the playbook is granted, the step uses a skill that is itself
// eligible, and the skill is not from a composed manifest. A grant on the
// playbook does not reach the units it names (SPEC.md:2175-2176). An inline
// step is never enactable this way: a granted playbook may not have one,
// and an ungranted playbook is not enacted.
func StepEnactable(playbook Unit, s StepUse) bool {
	return playbook.Kind == KindPlaybook && playbook.Granted() &&
		!s.Inline && s.Resolved && !s.Composed &&
		s.Target.Kind == KindSkill && s.Target.Eligible()
}
