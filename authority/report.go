package authority

import (
	"math"
	"slices"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/governance"
	"github.com/descoped/dkcp/manifest"
)

// Codes for what package governance cannot see, because it reads no manifest.
const (
	// CodeCeilingIgnored (warning): a unit or an agent declares a
	// grant_ceiling. The specification gives the block to the manifest and
	// to a task type only, and a parser must ignore a field it does not know
	// there (SPEC.md:163), so the block sets no ceiling.
	CodeCeilingIgnored governance.Code = "authority_ceiling_ignored"
	// CodeFieldUnreadable (error): a field that grants or limits is written
	// with a value of the wrong type, and package governance reads that as it
	// reads a field that permits nothing: load_eligible, kind, spend and its
	// parts, a step's action and success_condition, a confidence_threshold.
	// The refusal alone would not say that the author wrote something.
	CodeFieldUnreadable governance.Code = "authority_field_unreadable"
)

// Actions returns the standard actions of SPEC §4.17 in the order of the
// specification.
func Actions() []string {
	return []string{governance.ActionRead, governance.ActionSummarize, governance.ActionModify,
		governance.ActionShareExternally, governance.ActionExecute}
}

// Diagnostic is one finding on a unit.
type Diagnostic struct {
	// Code and Severity are those of package governance.
	Code     governance.Code
	Severity governance.Severity
	// Step is the index of the playbook step the finding is on, -1 when it
	// is on the unit.
	Step int
	// Subject is the value the finding is about: an action, an entry of a
	// list, a trigger, a unit id. It is "" when the unit or the step is.
	Subject string
}

// Action is the permission of one action on a unit.
type Action struct {
	// Name is the action.
	Name string
	// Written is true when the authority block that applies names the action,
	// also with a value that cannot be read.
	Written bool
	governance.PermissionDecision
}

// UnitReport is what the manifest gives one unit. It holds what bounds an
// agent that uses the unit, and enacts nothing.
type UnitReport struct {
	// Index is the position of the unit in the manifest and ID its id, ""
	// when it has none that can be read.
	Index int
	ID    string
	// Kind is the kind that applies, "" for one that cannot be read.
	Kind string
	// Declared is the unit's own authority_level. A level that is set and
	// has no name could not be read.
	Declared governance.OptLevel
	// Status and Level are the effective authority level: the lowest of the
	// unit's own level and every source of the root grant_ceiling. A task
	// type, an agent or a step can lower it further. Level is "" unless
	// Status is [governance.StatusLevel].
	Status governance.Status
	Level  string
	// BoundBy says what holds the level down, or cannot be read:
	// [governance.OriginSubject] for the unit's own level, and
	// [governance.OriginCeiling] for the root grant_ceiling. The sources of
	// the ceiling are the same for every unit it binds, so they are not
	// here: [Reading.CeilingBinding] names them once.
	BoundBy []governance.Origin
	// Reasons are the codes of the errors behind [governance.StatusNone],
	// each once.
	Reasons []governance.Code
	// Actions are the permissions of the standard actions under that level,
	// in the order of [Actions].
	Actions []Action
	// Scope is the action_scope and Spend its spend, nil when not declared.
	Scope *governance.Scope
	Spend *governance.Spend
	// Governed is true for a skill or a playbook, the kinds that can be
	// enacted. Refusals is then why the declarations do not allow that: the
	// missing grant, an error that takes the authority away, and for a
	// playbook also what blocks its steps. It is empty when they do. The code
	// for a unit of an included manifest is [diag.UnitIncludeGrant].
	Governed bool
	Refusals []governance.Code
	// Steps is the number of steps and InlineSteps of those that name no
	// unit, whose scope nothing bounds but the playbook's deny.
	Steps, InlineSteps int
	// StepsUnreadable says that steps is written and is not a list. The
	// playbook is refused, and there is nothing to count.
	StepsUnreadable bool
	// Diagnostics are the findings on the unit and its steps.
	Diagnostics []Diagnostic
}

// SpendLimit returns the most one purchase may cost, and false when no
// purchase can pass: the unit declares no spend, or no max_spend that is a
// number and not negative.
func (u UnitReport) SpendLimit() (float64, bool) {
	if u.Spend == nil || !u.Spend.MaxSpend.Set || badAmount(u.Spend.MaxSpend.Value) {
		return 0, false
	}
	return u.Spend.MaxSpend.Value, true
}

func badAmount(v float64) bool { return math.IsNaN(v) || math.IsInf(v, 0) || v < 0 }

// Denied reports whether an error took the unit's authority away: one in the
// authority declarations of the manifest, or one on the unit itself. A unit
// that was given little is not denied.
func (u UnitReport) Denied() bool {
	return u.Status == governance.StatusNone || slices.ContainsFunc(u.Diagnostics, func(d Diagnostic) bool {
		return d.Severity == governance.SeverityError
	})
}

// Findings returns the findings on the authority declarations of the whole
// manifest: those of [governance.Check], CodeCeilingIgnored for a block where
// the specification has none, and CodeFieldUnreadable for the
// confidence_threshold of a task type. Every error of [governance.Check] takes
// the authority of every unit away ([governance.Checked.Rejected]).
func (r *Reading) Findings() []governance.Finding {
	out := r.checked.Findings()
	ignored := func(kind governance.RefKind, id string, b manifest.Block) {
		if node := b.Extra["grant_ceiling"]; node != nil && !node.IsNull() {
			out = append(out, governance.Finding{
				Diagnostic: governance.Diagnostic{Code: CodeCeilingIgnored, Severity: governance.SeverityWarning, Subject: id},
				Entity:     governance.Subject{Kind: kind, ID: id},
			})
		}
	}
	for _, t := range r.m.TaskTypes.Value() {
		if t.ConfidenceThreshold.IsInvalid() {
			out = append(out, governance.Finding{
				Diagnostic: governance.Diagnostic{Code: CodeFieldUnreadable, Severity: governance.SeverityError, Subject: "confidence_threshold"},
				Entity:     governance.Subject{Kind: governance.RefTaskType, ID: t.ID.Value()},
			})
		}
	}
	for _, u := range r.m.Units.Value() {
		ignored(governance.RefUnit, u.ID.Value(), u.Block)
	}
	for _, a := range r.m.Agents.Value() {
		ignored(governance.RefAgent, a.ID.Value(), a.Block)
	}
	return out
}

// Governs reports whether a unit says something about authority itself: it is
// a skill or a playbook, it has a kind that cannot be read, or it writes
// authority_level, authority, action_scope, load_eligible or steps. The root
// blocks hold for every other unit in the same way.
func Governs(u *manifest.Unit) bool {
	return u.Kind.IsInvalid() || governance.GovernedKind(u.Kind.Value()) || !u.AuthorityLevel.IsAbsent() ||
		!u.Authority.IsAbsent() || !u.ActionScope.IsAbsent() || !u.LoadEligible.IsAbsent() || !u.Steps.IsAbsent()
}

// CeilingBinding returns the ids of the sources that hold the root
// grant_ceiling down, in declaration order: all sources tied for its lowest
// level, or all that cannot be read. They bind every unit whose BoundBy has
// [governance.OriginCeiling]: a unit adds only its own level to the minimum,
// so it changes whether the ceiling binds and never which of its sources do.
func (r *Reading) CeilingBinding() []string {
	var out []string
	for _, b := range governance.Evaluate(r.checked, governance.Request{}).Binding {
		out = append(out, b.ID)
	}
	return out
}

// Unit reports on the unit at an index of the manifest's list. The index must be one of that list: it panics
// otherwise, as the list itself does. The size of the report follows what the unit writes, not the number of sources of
// the root grant_ceiling.
func (r *Reading) Unit(index int) UnitReport {
	u := &r.m.Units.Value()[index]
	unit := Unit(u)
	out := UnitReport{
		Index: index, ID: unit.ID, Kind: unit.Kind, Declared: level(u.AuthorityLevel), Scope: Scope(u), Spend: Spend(u),
		Governed: governance.GovernedKind(unit.Kind),
	}
	out.effective(governance.Evaluate(r.checked, governance.Request{
		Subjects: []governance.Subject{{Kind: governance.RefUnit, ID: unit.ID}},
	}))
	seen := map[Diagnostic]bool{}
	report := func(code governance.Code, sev governance.Severity, step int, subject string) {
		d := Diagnostic{Code: code, Severity: sev, Step: step, Subject: subject}
		if !seen[d] {
			seen[d] = true
			out.Diagnostics = append(out.Diagnostics, d)
		}
	}
	for _, name := range Actions() {
		written := Permission(r.m, u, name)
		d := governance.EffectivePermission(r.checked.Scale(), name, written, out.Status, out.Level)
		if slices.Contains(d.Codes, governance.CodePermissionUnknown) {
			report(governance.CodePermissionUnknown, governance.SeverityError, -1, name)
		}
		out.Actions = append(out.Actions, Action{Name: name, Written: written.Set, PermissionDecision: d})
	}
	unreadable := func(step int, field string, lost bool) {
		if lost {
			report(CodeFieldUnreadable, governance.SeverityError, step, field)
		}
	}
	unreadable(-1, "kind", u.Kind.IsInvalid())
	unreadable(-1, "load_eligible", u.LoadEligible.IsInvalid())
	spend := u.ActionScope.Value().Spend
	unreadable(-1, "action_scope.spend", spend.IsInvalid())
	unreadable(-1, "action_scope.spend.currency", spend.Value().Currency.IsInvalid())
	unreadable(-1, "action_scope.spend.allowed_vendors", incomplete(spend.Value().AllowedVendors))
	for i, s := range u.Steps.Value() {
		unreadable(i, "action", s.Action.IsInvalid())
		unreadable(i, "success_condition", s.SuccessCondition.IsInvalid())
	}
	if out.Scope != nil {
		checkScope(out.Scope, report)
	}
	if out.Spend != nil {
		checkSpend(out.Spend, report)
	}

	refuse := func(code governance.Code) {
		if out.Governed && code != "" && !slices.Contains(out.Refusals, code) {
			out.Refusals = append(out.Refusals, code)
		}
	}
	if r.included[u] {
		// The code that the render and the server refuse such a unit with.
		refuse(governance.Code(diag.UnitIncludeGrant))
	}
	refuse(unit.Refusal())
	if unit.Kind == governance.KindSkill {
		// For a playbook the same codes are among the reasons of its steps.
		for _, code := range out.Reasons {
			refuse(code)
		}
	}
	if u.Steps.IsAbsent() && unit.Kind != governance.KindPlaybook {
		for _, d := range governance.CheckUnitEligibility(unit) {
			report(d.Code, d.Severity, -1, "")
		}
		return out
	}
	plan := governance.CheckPlaybook(r.Playbook(u), r.checked)
	out.StepsUnreadable = u.Steps.IsInvalid()
	out.Steps, out.InlineSteps = len(u.Steps.Value())+u.Steps.Dropped(), plan.InlineSteps()
	for _, d := range plan.Diagnostics() {
		subject := d.Ref
		if d.Index < 0 && d.Code == governance.CodeScopeUnreadable {
			continue // checkScope has named each list
		}
		report(d.Code, d.Severity, d.Index, subject)
	}
	if unit.Kind == governance.KindPlaybook {
		refuse(plan.Graph().Problem())
		for _, reasons := range plan.StaticReasons() {
			for _, reason := range reasons {
				refuse(reason.Code)
			}
		}
	}
	return out
}

// effective takes over the effective level. The result names every source of
// the root grant_ceiling and repeats what is wrong with each, which is the
// same for all units.
func (u *UnitReport) effective(r governance.Result) {
	u.Status, u.Level = r.Status, r.Level
	for _, b := range r.Binding {
		if !slices.Contains(u.BoundBy, b.Origin) {
			u.BoundBy = append(u.BoundBy, b.Origin)
		}
	}
	for _, d := range r.Diagnostics {
		if d.Severity == governance.SeverityError && !slices.Contains(u.Reasons, d.Code) {
			u.Reasons = append(u.Reasons, d.Code)
		}
	}
}

// checkScope reports the lists of an action_scope that package governance
// refuses attempts for, whatever is attempted.
func checkScope(s *governance.Scope, report func(governance.Code, governance.Severity, int, string)) {
	for _, side := range []struct {
		prefix string
		t      governance.Tokens
	}{{"", s.Allow}, {"deny.", s.Deny}} {
		for _, dim := range side.t.Unreadable {
			report(governance.CodeScopeUnreadable, governance.SeverityError, -1, side.prefix+string(dim))
		}
		for _, list := range []struct {
			dim     governance.Dimension
			entries []string
		}{{governance.DimensionTools, side.t.Tools}, {governance.DimensionPaths, side.t.Paths}, {governance.DimensionCapabilities, side.t.Capabilities}} {
			if len(list.entries) > governance.MaxPatterns ||
				slices.ContainsFunc(list.entries, func(e string) bool { return len(e) > governance.MaxPatternLength }) {
				report(governance.CodeScopeLimit, governance.SeverityError, -1, side.prefix+string(list.dim))
				continue
			}
			if list.dim != governance.DimensionPaths {
				continue
			}
			for _, entry := range list.entries {
				if code := governance.CheckPathPattern(entry); code != "" {
					report(code, governance.SeverityError, -1, side.prefix+"paths: "+entry)
				}
			}
		}
	}
}

// checkSpend reports a spend that holds every purchase because of an error.
func checkSpend(s *governance.Spend, report func(governance.Code, governance.Severity, int, string)) {
	if s.MaxSpend.Set && badAmount(s.MaxSpend.Value) {
		report(governance.CodeSpendAmountInvalid, governance.SeverityError, -1, "max_spend")
	}
	if len(s.AllowedVendors) > governance.MaxVendors {
		report(governance.CodeSpendLimit, governance.SeverityError, -1, "allowed_vendors")
	}
}
