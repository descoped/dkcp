package manifest

import (
	"slices"

	"github.com/descoped/dkcp/diag"
)

// The processing restrictions the specification defines (SPEC §3.5).
const (
	RestrictionNoExternalLLM = "no-external-llm"
	RestrictionNoLogging     = "no-logging"
	RestrictionNoCrossBorder = "no-cross-border"
	RestrictionNoAITraining  = "no-ai-training"
	RestrictionAuditRequired = "audit-required"
	RestrictionHumanApproval = "human-approval-required"
)

var restrictions = []string{RestrictionNoExternalLLM, RestrictionNoLogging, RestrictionNoCrossBorder,
	RestrictionNoAITraining, RestrictionAuditRequired, RestrictionHumanApproval}

// Restrictions returns the processing restrictions the specification
// defines, in its order.
func Restrictions() []string { return slices.Clone(restrictions) }

// IsRestriction reports whether the specification defines the processing
// restriction.
func IsRestriction(name string) bool { return slices.Contains(restrictions, name) }

// maxLoadRestrictions bounds the different restrictions of one unit that
// LoadLimits keeps. The specification defines six.
const maxLoadRestrictions = 32

// LoadLimits is what the author of a unit says against an agent that loads
// its content. The zero value says nothing against it.
type LoadLimits struct {
	// Denied says that no agent may load the content.
	Denied bool
	// NeedsApproval says that a person must approve before an agent loads it.
	NeedsApproval bool
	// Restrictions are the processing restrictions of the unit, each once, in
	// the order written. human-approval-required is not among them: it sets
	// NeedsApproval. A name the specification does not define is kept, because
	// it limits something.
	Restrictions []string
}

// LoadLimits says whether an agent may load the content of the unit, and if
// not, why. It is the one place where the fields that decide this are read:
//
//   - Denied: authority.read is denied (SPEC §4.17), indexing is none or
//     denies read (§4.6c), or delegation.max_depth is 0, which leaves the
//     unit to the resource owner (§3.4).
//   - NeedsApproval: authority.read is requires_approval,
//     delegation.human_in_the_loop.required is true, or the restriction
//     human-approval-required is there (§3.5).
//   - Restrictions: the other processing restrictions (§3.5).
//
// The values are those of the Effective methods, so a root default counts,
// and a value that is written and cannot be read counts as the strictest.
// Neither the trust tier nor the access level nor the sensitivity is part of
// the answer: they are limits of their own, and all of them hold.
func (m *Manifest) LoadLimits(u *Unit) LoadLimits {
	var l LoadLimits
	read := m.EffectiveAuthority(u).Value().Permission("read")
	indexing := m.EffectiveIndexing(u).Value()
	delegation := m.EffectiveDelegation(u)
	depth, limited := delegation.MaxDepth.Get()
	l.Denied = read == PermissionDenied || indexing.Mode.Value() == IndexingNone ||
		slices.Contains(indexing.Deny.Value(), "read") || limited && depth <= 0
	l.NeedsApproval = read == PermissionRequiresApproval || delegation.HumanInTheLoop.Value().Required.Or(false)
	for _, name := range m.EffectiveCompliance(u).Restrictions.Value() {
		switch {
		case name == RestrictionHumanApproval:
			l.NeedsApproval = true
		case slices.Contains(l.Restrictions, name):
		case len(l.Restrictions) == maxLoadRestrictions:
			// Too many to judge one by one, and one that is left out would be
			// a limit that nobody hears of.
			l.Denied = true
			return l
		default:
			l.Restrictions = append(l.Restrictions, name)
		}
	}
	return l
}

// Refusals returns the codes of what still speaks against loading, the
// strictest first: unit_read_denied, unit_approval_required and
// unit_restriction_not_cleared. It is empty when an agent may load the
// content.
//
// approved says that the operator states that a person approved the loading
// of this unit. respected are the restrictions that the operator states the
// environment of the agent respects. Nothing lifts a denial.
func (l LoadLimits) Refusals(approved bool, respected []string) []diag.Code {
	var codes []diag.Code
	if l.Denied {
		codes = append(codes, diag.UnitReadDenied)
	}
	if l.NeedsApproval && !approved {
		codes = append(codes, diag.UnitApprovalRequired)
	}
	if len(l.Uncleared(respected)) > 0 {
		codes = append(codes, diag.UnitRestrictionNotCleared)
	}
	return codes
}

// Uncleared returns the restrictions that keep the content from being
// loaded unless the operator states that the environment respects them:
//
//   - no-external-llm, no-logging and no-cross-border limit where the content
//     goes once it is loaded: to which model, into which logs, to which
//     region. Only the operator knows that.
//   - audit-required asks for a log of every access that is good enough for an
//     audit. Only the operator knows whether there is one.
//   - no-ai-training is not among them. It limits what is done with content
//     that may be loaded, as indexing: no-train does.
//   - a name the specification does not define is among them, because nobody
//     can say what it limits.
func (l LoadLimits) Uncleared(respected []string) []string {
	var names []string
	for _, name := range l.Restrictions {
		if name != RestrictionNoAITraining && !slices.Contains(respected, name) {
			names = append(names, name)
		}
	}
	return names
}

// MayLog reports whether a program may write about the use of the unit to a
// persistent log. It is false for the restriction no-logging, and for a
// restriction the specification does not define, which may be a misspelling
// of it.
func (l LoadLimits) MayLog() bool {
	return !slices.ContainsFunc(l.Restrictions, func(name string) bool {
		return name == RestrictionNoLogging || !IsRestriction(name)
	})
}
