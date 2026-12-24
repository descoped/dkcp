package governance

import "slices"

// Dimension is one of the three lists of an action_scope.
type Dimension string

// The dimensions of SPEC §4.3a.
const (
	DimensionTools        Dimension = "tools"
	DimensionPaths        Dimension = "paths"
	DimensionCapabilities Dimension = "capabilities"
)

// Tokens is the {tools, paths, capabilities} shape that an action_scope and
// its deny object share.
type Tokens struct {
	// Tools and Capabilities are names, compared as exact strings.
	Tools, Capabilities []string
	// Paths are patterns, matched by MatchPath.
	Paths []string
	// Unreadable names the lists that the manifest writes and that could not
	// be read in full: the value is not a list, or an entry is not text. Every
	// attempt on such a dimension that no deny entry matches is refused with
	// CodeScopeUnreadable. In a deny object the entry that was lost may be
	// the one that forbids the attempt. In an allowlist it may be the one
	// that makes the whole list an error, by its form or as one entry too
	// many, and losing it must not repair the list.
	Unreadable []Dimension
}

func (t *Tokens) unreadable(d Dimension) bool {
	return t != nil && slices.Contains(t.Unreadable, d)
}

func (t *Tokens) list(d Dimension) []string {
	if t == nil {
		return nil
	}
	switch d {
	case DimensionTools:
		return t.Tools
	case DimensionPaths:
		return t.Paths
	case DimensionCapabilities:
		return t.Capabilities
	}
	return nil
}

// Scope is a declared action_scope: the allowlist and the deny object.
type Scope struct {
	// Allow is action_scope.tools, .paths and .capabilities.
	Allow Tokens
	// Deny is action_scope.deny.
	Deny Tokens
}

// Attempt is one thing a procedure tries to touch.
type Attempt struct {
	// Dimension says which list adjudicates the token.
	Dimension Dimension
	// Token is the tool name, the path or the capability.
	Token string
}

// Verdict is the outcome of an action_scope decision.
type Verdict string

const (
	// VerdictAllowed: an allowlist entry matched and no deny entry did.
	VerdictAllowed Verdict = "allowed"
	// VerdictDenied: a deny entry matched, nothing matched, or the input
	// could not be adjudicated.
	VerdictDenied Verdict = "denied"
	// VerdictUnbounded: the step is inline, so no allowlist exists, and no
	// deny entry matched (SPEC.md:2057-2059). It is not a grant: the scope
	// gate has no answer, and only the step's authority level bounds it.
	VerdictUnbounded Verdict = "unbounded"
)

// DenySource says which deny list refused an attempt. The values are those
// of binding_source in prohibited_attempt_events (SPEC.md:4899-4900).
type DenySource string

// The deny sources.
const (
	DenySkill    DenySource = "skill"
	DenyPlaybook DenySource = "playbook"
	DenyBoth     DenySource = "both"
)

// Match is one deny entry that matched.
type Match struct {
	// Source is DenySkill or DenyPlaybook.
	Source DenySource
	// Pattern is the entry as declared.
	Pattern string
}

// Decision is the outcome of adjudicating one attempt.
type Decision struct {
	// Verdict is the outcome.
	Verdict Verdict
	// Code is the reason.
	Code Code
	// Pattern is the entry that decided: the deny entry for a deny match,
	// the allowlist entry for an allow match, "" otherwise. It is the first
	// matching entry in declaration order; for a deny match by both
	// sources, the playbook's. With CodeScopePathNotCanonical it is the
	// paths entry that is not canonical, and "" when the attempted path is
	// the one that is not.
	Pattern string
	// Source says which deny list matched, "" unless Code is CodeScopeDeny.
	Source DenySource
	// Matches lists the first matching deny entry of each source, the
	// playbook's first.
	Matches []Match
	// Fault is the first error of a list that applies to the attempt:
	// CodeScopeUnreadable, CodeScopeLimit or CodeScopePathNotCanonical, ""
	// when the lists can be read. A deny entry that matches decides before
	// it, so Fault can stand beside CodeScopeDeny; with no deny match it is
	// also Code. FaultPattern
	// is the paths entry that is not canonical.
	Fault        Code
	FaultPattern string
}

// Prohibited reports whether a deny entry refused the attempt. Such a
// refusal is final: no grant, approval or escalation outcome may enact the
// action, and what a runtime raises is a prohibited-attempt notification,
// never a grant request (SPEC.md:2123-2128).
func (d Decision) Prohibited() bool { return d.Code == CodeScopeDeny }

// Step is the scope context of one attempt.
type Step struct {
	// PlaybookDeny is the action_scope.deny of the playbook the step
	// belongs to, nil when there is no playbook or it declares no deny.
	PlaybookDeny *Tokens
	// Inline is true for a playbook step that declares action and no uses.
	// Such a step has no allowlist. It is read only when Skill is nil: a
	// step that has a skill's scope is bounded by it, whatever Inline says.
	Inline bool
	// Skill is the action_scope of the unit that acts, nil when the unit
	// declares none and for an inline step.
	Skill *Scope
}

// Decide adjudicates an attempt against the action_scope of a skill that is
// invoked on its own. A nil scope is a unit with no action_scope: nothing is
// allowed.
func Decide(scope *Scope, a Attempt) Decision {
	return DecideStep(Step{Skill: scope}, a)
}

// DecideStep adjudicates an attempt of a playbook step.
//
// Deny is checked first and wins over any allow. The deny list of a step is
// the union of the playbook's and the used unit's (SPEC.md:2104-2111). Then
// the unit's allowlist decides; a playbook's own allowlist is a declaration
// for review and is never read (SPEC.md:2055). No match is denied. A step
// that is inline and has a skill's scope as well says two things, and the
// stricter one holds: the skill's allowlist and deny list both apply.
//
// Tools and capabilities match by exact string. Paths match by [MatchPath].
// An attempt is denied without matching when its dimension is unknown or its
// token is empty or over MaxTokenLength.
//
// An attempt that no deny entry matches is denied with CodeScopeUnreadable
// when a list that applies could not be read in full
// ([Tokens.Unreadable]), and with CodeScopeLimit when a list that applies is
// over MaxPatterns or holds an entry over MaxPatternLength. The error does not hide a prohibition: the deny entries
// that can be read are matched first, and a match is reported as one, with
// the error beside it in Decision.Fault. A list over MaxPatterns is not read.
//
// A path is matched as text, so only one spelling of it is accepted. A
// path attempt is denied with CodeScopePathNotCanonical when the path is not
// relative to the manifest's directory in canonical form: it is empty, has
// a leading "/", has an empty, "." or ".." segment (so "//" or a trailing
// "/"), a backslash, a NUL byte, a percent-encoded byte, or a ":" in its
// first segment. The same code, with the entry in Decision.Pattern, refuses
// every path attempt that no deny entry matches when a paths entry that
// applies has one of these forms
// ([CheckPathPattern]): such an entry can match no accepted path, and in a
// deny list that is a prohibition the author wrote and nobody enforces.
//
// What the text cannot show stays with the caller: the path must be the one
// of the file that is really opened, after links, and on a file system that
// folds case or Unicode normal forms the caller folds the path and the
// entries alike before the call.
func DecideStep(s Step, a Attempt) Decision {
	deny := func(code Code) Decision { return Decision{Verdict: VerdictDenied, Code: code} }
	switch a.Dimension {
	case DimensionTools, DimensionPaths, DimensionCapabilities:
	default:
		return deny(CodeScopeDimensionUnknown)
	}
	if a.Token == "" || len(a.Token) > MaxTokenLength {
		return deny(CodeScopeTokenInvalid)
	}
	if a.Dimension == DimensionPaths && !canonicalPath(a.Token) {
		return deny(CodeScopePathNotCanonical)
	}

	var skillAllow, skillDeny []string
	if s.Skill != nil {
		skillAllow, skillDeny = s.Skill.Allow.list(a.Dimension), s.Skill.Deny.list(a.Dimension)
	}
	playbookDeny := s.PlaybookDeny.list(a.Dimension)

	var m matcher
	first := func(list []string) (string, bool) {
		if len(list) > MaxPatterns {
			return "", false
		}
		for _, entry := range list {
			if a.Dimension == DimensionPaths && CheckPathPattern(entry) == "" && m.match(entry, a.Token) ||
				a.Dimension != DimensionPaths && len(entry) <= MaxPatternLength && entry == a.Token {
				return entry, true
			}
		}
		return "", false
	}

	d := Decision{Verdict: VerdictDenied}
	d.Fault, d.FaultPattern = listFault(a.Dimension, playbookDeny, skillDeny, skillAllow)
	if s.PlaybookDeny.unreadable(a.Dimension) ||
		s.Skill != nil && (s.Skill.Deny.unreadable(a.Dimension) || s.Skill.Allow.unreadable(a.Dimension)) {
		d.Fault, d.FaultPattern = CodeScopeUnreadable, ""
	}
	if p, ok := first(playbookDeny); ok {
		d.Matches = append(d.Matches, Match{Source: DenyPlaybook, Pattern: p})
		d.Source = DenyPlaybook
	}
	if p, ok := first(skillDeny); ok {
		d.Matches = append(d.Matches, Match{Source: DenySkill, Pattern: p})
		d.Source = DenySkill
	}
	if len(d.Matches) == 2 {
		d.Source = DenyBoth
	}
	switch {
	case len(d.Matches) > 0:
		d.Code, d.Pattern = CodeScopeDeny, d.Matches[0].Pattern
		return d
	case d.Fault != "":
		d.Code, d.Pattern = d.Fault, d.FaultPattern
		return d
	case s.Skill == nil && s.Inline:
		return Decision{Verdict: VerdictUnbounded, Code: CodeScopeUnbounded}
	case s.Skill == nil:
		return deny(CodeScopeAbsent)
	}
	if p, ok := first(skillAllow); ok {
		return Decision{Verdict: VerdictAllowed, Code: CodeScopeAllow, Pattern: p}
	}
	return deny(CodeScopeNoMatch)
}

// listFault returns the first error of the lists that apply to an attempt: a
// limit before a form, and each in the order given. entry is the paths entry
// that is not canonical.
func listFault(dim Dimension, lists ...[]string) (code Code, entry string) {
	for _, list := range lists {
		if len(list) > MaxPatterns || slices.ContainsFunc(list, func(e string) bool { return len(e) > MaxPatternLength }) {
			return CodeScopeLimit, ""
		}
	}
	if dim != DimensionPaths {
		return "", ""
	}
	for _, list := range lists {
		if i := slices.IndexFunc(list, func(e string) bool { return !canonicalPattern(e) }); i >= 0 {
			return CodeScopePathNotCanonical, list[i]
		}
	}
	return "", ""
}
