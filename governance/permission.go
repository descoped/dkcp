package governance

// Permission is a value of the §4.17 authority block. The order is
// denied < requires_approval < initiative (SPEC.md:1490).
type Permission string

// The three permission values of SPEC §4.17.
const (
	PermissionDenied           Permission = "denied"
	PermissionRequiresApproval Permission = "requires_approval"
	PermissionInitiative       Permission = "initiative"
)

func (p Permission) rank() int {
	switch p {
	case PermissionInitiative:
		return 2
	case PermissionRequiresApproval:
		return 1
	}
	return 0
}

// The five standard actions of SPEC §4.17.
const (
	ActionRead            = "read"
	ActionSummarize       = "summarize"
	ActionModify          = "modify"
	ActionShareExternally = "share_externally"
	ActionExecute         = "execute"
)

// capTable is the normative table of SPEC.md:1492-1498: for each standard
// level, the cap on read, summarize, modify, share_externally, execute.
var capTable = map[string][5]Permission{
	"observe": {PermissionInitiative, PermissionRequiresApproval, PermissionDenied, PermissionDenied, PermissionDenied},
	"explain": {PermissionInitiative, PermissionInitiative, PermissionDenied, PermissionDenied, PermissionDenied},
	"suggest": {PermissionInitiative, PermissionInitiative, PermissionRequiresApproval, PermissionDenied, PermissionDenied},
	"prepare": {PermissionInitiative, PermissionInitiative, PermissionRequiresApproval, PermissionRequiresApproval, PermissionRequiresApproval},
	"commit":  {PermissionInitiative, PermissionInitiative, PermissionInitiative, PermissionInitiative, PermissionInitiative},
}

var actionColumn = map[string]int{
	ActionRead: 0, ActionSummarize: 1, ActionModify: 2, ActionShareExternally: 3, ActionExecute: 4,
}

// StandardAction reports whether an action is one of the five of §4.17.
func StandardAction(action string) bool {
	_, ok := actionColumn[action]
	return ok
}

// DefaultPermission returns the permission of an action that the authority
// block does not declare: initiative for read and summarize, denied for
// every other action, a custom one included (SPEC.md:3173-3179, 3216-3217).
func DefaultPermission(action string) Permission {
	if action == ActionRead || action == ActionSummarize {
		return PermissionInitiative
	}
	return PermissionDenied
}

// OptString is a string field that may be absent. The zero value is absent.
type OptString struct {
	Value string
	Set   bool
}

// String returns a declared string field.
func String(v string) OptString { return OptString{Value: v, Set: true} }

// PermissionDecision is the effective §4.17 permission of one action on one
// unit under an effective authority level.
type PermissionDecision struct {
	// Declared is the unit's own value after defaults.
	Declared Permission
	// Cap is the most the effective authority level allows. It is
	// initiative when no ceiling applies.
	Cap Permission
	// Effective is the lower of Declared and Cap (SPEC.md:1489-1490).
	Effective Permission
	// Trigger is TriggerRequiresApproval when Effective is
	// requires_approval, else "".
	Trigger Trigger
	// Codes says why Declared or Cap fell back to denied.
	Codes []Code
}

// CapFor returns the cap an effective authority level puts on an action,
// and a code when the cap is denied for want of a defined value.
//
//   - StatusUnconstrained: no cap, initiative.
//   - StatusNone: denied for every action.
//   - A standard level and a standard action: the table of SPEC §3.13.
//   - A standard level and a custom action: the lowest cap of that level's
//     row. The table has no column for custom actions.
//   - A level that is not one of the five standard names: denied. The table
//     has no row for it.
func CapFor(status Status, level, action string) (Permission, Code) {
	switch status {
	case StatusUnconstrained:
		return PermissionInitiative, ""
	case StatusLevel:
	default:
		return PermissionDenied, CodeNoAuthority
	}
	row, ok := capTable[level]
	if !ok {
		return PermissionDenied, CodeCapUndefined
	}
	if col, ok := actionColumn[action]; ok {
		return row[col], ""
	}
	low := PermissionInitiative
	for _, p := range row {
		if p.rank() < low.rank() {
			low = p
		}
	}
	return low, ""
}

// EffectivePermission combines a unit's declared §4.17 value for an action
// with the cap of the effective authority level.
//
// declared is the value the unit's authority block gives the action, absent
// when the block or the action is not declared; then the default applies. A
// declared value that is not one of the three permissions is read as
// denied.
func EffectivePermission(action string, declared OptString, status Status, level string) PermissionDecision {
	var d PermissionDecision
	switch {
	case !declared.Set:
		d.Declared = DefaultPermission(action)
		if !StandardAction(action) {
			d.Codes = append(d.Codes, CodeActionUndeclared)
		}
	case declared.Value == string(PermissionInitiative),
		declared.Value == string(PermissionRequiresApproval),
		declared.Value == string(PermissionDenied):
		d.Declared = Permission(declared.Value)
	default:
		d.Declared = PermissionDenied
		d.Codes = append(d.Codes, CodePermissionUnknown)
	}
	var code Code
	d.Cap, code = CapFor(status, level, action)
	if code != "" {
		d.Codes = append(d.Codes, code)
	}
	d.Effective = d.Declared
	if d.Cap.rank() < d.Effective.rank() {
		d.Effective = d.Cap
	}
	if d.Effective == PermissionRequiresApproval {
		d.Trigger = TriggerRequiresApproval
	}
	return d
}
