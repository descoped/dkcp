package manifest

import "github.com/descoped/dkcp/document"

// A field of a manifest either describes the content or limits what may be
// done with it. The two kinds fail in opposite directions.
//
// A describing field that is written with a value of the wrong type counts
// as not declared and takes its default or the root value (SPEC §2.1). A
// limiting field must not: `access: [restricted]` would read as public and
// `authority: denied` as the root's grant, so a slip of the author's hand
// would widen what an agent may do. A limiting field that is written and
// cannot be read, because its type is wrong or its value is outside the
// vocabulary, therefore reads as its most restrictive value. Only a field
// that is not written at all takes the default or the root value. This is
// the fail-safe default of Saltzer and Schroeder, rule R3 of
// docs/spec-findings.md.
//
// limitingFields is the one list of these fields. The Effective methods
// apply it; nothing else in the package decides what a limiting field is.

// LimitingField names one field that grants or limits and says how it reads
// when it is written but cannot be read.
type LimitingField struct {
	// Field is the path of the field under a unit or under the root.
	Field string
	// Unreadable is the reading of a value of the wrong type or outside the
	// vocabulary.
	Unreadable string
	// Applied names what applies the rule.
	Applied string
}

var limitingFields = []LimitingField{
	{"access", AccessRestricted, "Unit.EffectiveAccess"},
	{"sensitivity", SensitivityRestricted, "Manifest.EffectiveSensitivity"},
	{"compliance", "sensitivity: " + SensitivityRestricted + ", every restriction", "Manifest.EffectiveCompliance"},
	{"compliance.sensitivity", SensitivityRestricted, "Manifest.EffectiveCompliance"},
	{"compliance.restrictions", "every restriction", "Manifest.EffectiveCompliance"},
	{"authority", "every action " + PermissionDenied, "Manifest.EffectiveAuthority"},
	{"authority.<action>", PermissionDenied, "Manifest.EffectiveAuthority, Authority.Permission"},
	{"indexing", IndexingNone, "Manifest.EffectiveIndexing"},
	{"indexing.allow", IndexingNone, "Manifest.EffectiveIndexing"},
	{"indexing.deny", IndexingNone, "Manifest.EffectiveIndexing"},
	{"delegation", "every constraint at its strictest", "Manifest.EffectiveDelegation"},
	{"delegation.max_depth", "0", "Manifest.EffectiveDelegation"},
	{"delegation.require_capability_attenuation", "true", "Manifest.EffectiveDelegation"},
	{"delegation.require_delegation_proof", "true", "Manifest.EffectiveDelegation"},
	{"delegation.audit_chain", "true", "Manifest.EffectiveDelegation"},
	{"delegation.human_in_the_loop", "required: true", "Manifest.EffectiveDelegation"},
	{"delegation.human_in_the_loop.required", "true", "Manifest.EffectiveDelegation"},
	{"temporal", "both bounds invalid: the unit is never active", "Manifest.EffectiveTemporal"},
	{"temporal.valid_from", "stays invalid: the unit is never active", "Manifest.EffectiveTemporal"},
	{"temporal.valid_until", "stays invalid: the unit is never active", "Manifest.EffectiveTemporal"},
	{"validated", "stays invalid: the unit is stale under any max_age_days", "temporal.Stale; the field has no root value"},
	{"freshness_policy", "max_age_days: 0", "Manifest.EffectiveFreshnessPolicy"},
	{"freshness_policy.max_age_days", "0", "Manifest.EffectiveFreshnessPolicy"},
	{"visibility", "default: " + SensitivityRestricted, "Manifest.EffectiveVisibility"},
	{"visibility.default", SensitivityRestricted, "Manifest.EffectiveVisibility"},
}

// LimitingFields returns the fields that grant or limit, with the reading of
// each when it is written but cannot be read. Every other field describes,
// and counts as not declared in that case.
//
// load_eligible is not in the list because its ordinary rule is already the
// restrictive one: anything but the boolean true is no grant. rate_limits is
// not in the list because the specification makes it advisory (SPEC §4.15).
//
// Under a sensitivity ceiling the reading is stricter still than restricted:
// see Manifest.SensitivityForCeiling.
func LimitingFields() []LimitingField {
	return append([]LimitingField(nil), limitingFields...)
}

// The values of the vocabularies that limit.
const (
	SensitivityPublic       = "public"
	SensitivityInternal     = "internal"
	SensitivityConfidential = "confidential"
	SensitivityRestricted   = "restricted"

	PermissionInitiative       = "initiative"
	PermissionRequiresApproval = "requires_approval"
	PermissionDenied           = "denied"

	IndexingOpen     = "open"
	IndexingReadOnly = "read-only"
	IndexingNoTrain  = "no-train"
	IndexingNone     = "none"
)

func isSensitivity(v string) bool {
	switch v {
	case SensitivityPublic, SensitivityInternal, SensitivityConfidential, SensitivityRestricted:
		return true
	}
	return false
}

func isPermission(v string) bool {
	switch v {
	case PermissionInitiative, PermissionRequiresApproval, PermissionDenied:
		return true
	}
	return false
}

func isIndexingMode(v string) bool {
	switch v {
	case IndexingOpen, IndexingReadOnly, IndexingNoTrain, IndexingNone:
		return true
	}
	return false
}

// IsIndexingPermission reports whether v is one of the permissions of the
// structured form of indexing (SPEC §4.6c).
func IsIndexingPermission(v string) bool {
	switch v {
	case "read", "index", "reproduce-in-response", "train", "cache-permanently", "share-externally", "summarise":
		return true
	}
	return false
}

// restrictText returns the field as it limits: unchanged when it is absent
// or holds a known value, and holding the strictest value otherwise.
func restrictText(o Opt[string], known func(string) bool, strictest string) Opt[string] {
	if o.IsAbsent() {
		return o
	}
	if v, ok := o.Get(); ok && known(v) {
		return o
	}
	return o.with(strictest)
}

// restrictFlag reads a constraint that is switched on by true: a value that
// is not a boolean switches it on.
func restrictFlag(o Opt[bool]) Opt[bool] {
	if o.IsInvalid() {
		return o.with(true)
	}
	return o
}

func restrictAuthority(o Opt[Authority]) Opt[Authority] {
	if o.IsAbsent() {
		return o
	}
	a, ok := o.Get()
	if !ok {
		// Not a mapping: nothing can be said about any action.
		line, column := o.Pos()
		denied := Some(PermissionDenied)
		return o.with(Authority{
			Block: Block{Line: line, Column: column},
			Read:  denied, Summarize: denied, Modify: denied, ShareExternally: denied, Execute: denied,
		})
	}
	before := a
	a.Read = restrictText(a.Read, isPermission, PermissionDenied)
	a.Summarize = restrictText(a.Summarize, isPermission, PermissionDenied)
	a.Modify = restrictText(a.Modify, isPermission, PermissionDenied)
	a.ShareExternally = restrictText(a.ShareExternally, isPermission, PermissionDenied)
	a.Execute = restrictText(a.Execute, isPermission, PermissionDenied)
	if a.Read == before.Read && a.Summarize == before.Summarize && a.Modify == before.Modify &&
		a.ShareExternally == before.ShareExternally && a.Execute == before.Execute {
		return o
	}
	return o.with(a)
}

// Permission returns the permission that applies to an action under this
// block: initiative, requires_approval or denied.
//
// An action the block does not name takes the safe default of the
// specification: read and summarize are initiative, every other action is
// denied, a custom action included (SPEC §4.17). An action that is named
// with a value that cannot be read is denied.
//
// The zero Authority gives the defaults, so
// m.EffectiveAuthority(u).Value().Permission(action) is the permission of
// any unit.
func (a Authority) Permission(action string) string {
	var declared Opt[string]
	fallback := PermissionDenied
	switch action {
	case "read":
		declared, fallback = a.Read, PermissionInitiative
	case "summarize":
		declared, fallback = a.Summarize, PermissionInitiative
	case "modify":
		declared = a.Modify
	case "share_externally":
		declared = a.ShareExternally
	case "execute":
		declared = a.Execute
	default:
		// A custom action is an unknown field of the block.
		if node, ok := a.Extra[action]; ok && node != nil && node.Kind == document.ScalarKind && isPermission(node.Text) {
			return node.Text
		}
		return PermissionDenied
	}
	if declared.IsAbsent() {
		return fallback
	}
	if v, ok := declared.Get(); ok && isPermission(v) {
		return v
	}
	return PermissionDenied
}

func restrictIndexing(o Opt[Indexing]) Opt[Indexing] {
	if o.IsAbsent() {
		return o
	}
	if x, ok := o.Get(); ok && indexingReadable(x) {
		return o
	}
	line, column := o.Pos()
	return o.with(Indexing{Block: Block{Line: line, Column: column}, Mode: Some(IndexingNone)})
}

// indexingReadable reports whether every part of the block that limits can
// be read. An allow list that lost an entry is only narrower and stays
// readable; a deny list that lost one, or that names a permission outside
// the vocabulary, may forbid less than its author meant.
func indexingReadable(x Indexing) bool {
	if mode, ok := x.Mode.Get(); ok {
		return isIndexingMode(mode)
	}
	if x.Allow.IsInvalid() || x.Deny.IsInvalid() || x.Deny.Dropped() > 0 {
		return false
	}
	for _, permission := range x.Deny.Value() {
		if !IsIndexingPermission(permission) {
			return false
		}
	}
	return true
}

func restrictDelegation(o Opt[Delegation]) Opt[Delegation] {
	if o.IsAbsent() {
		return o
	}
	d, ok := o.Get()
	if !ok {
		line, column := o.Pos()
		on := Some(true)
		return o.with(Delegation{
			Block:                        Block{Line: line, Column: column},
			MaxDepth:                     Some(int64(0)),
			RequireCapabilityAttenuation: on,
			RequireDelegationProof:       on,
			AuditChain:                   on,
			HumanInTheLoop:               Some(HumanInTheLoop{Block: Block{Line: line, Column: column}, Required: on}),
		})
	}
	before := d
	if d.MaxDepth.IsInvalid() {
		d.MaxDepth = d.MaxDepth.with(0)
	}
	d.RequireCapabilityAttenuation = restrictFlag(d.RequireCapabilityAttenuation)
	d.RequireDelegationProof = restrictFlag(d.RequireDelegationProof)
	d.AuditChain = restrictFlag(d.AuditChain)
	d.HumanInTheLoop = restrictHumanInTheLoop(d.HumanInTheLoop)
	if d.MaxDepth == before.MaxDepth && d.RequireCapabilityAttenuation == before.RequireCapabilityAttenuation &&
		d.RequireDelegationProof == before.RequireDelegationProof && d.AuditChain == before.AuditChain &&
		d.HumanInTheLoop == before.HumanInTheLoop {
		return o
	}
	return o.with(d)
}

func restrictHumanInTheLoop(o Opt[HumanInTheLoop]) Opt[HumanInTheLoop] {
	if o.IsAbsent() {
		return o
	}
	h, ok := o.Get()
	if !ok {
		line, column := o.Pos()
		return o.with(HumanInTheLoop{Block: Block{Line: line, Column: column}, Required: Some(true)})
	}
	if !h.Required.IsInvalid() {
		return o
	}
	h.Required = h.Required.with(true)
	return o.with(h)
}

// restrictCompliance reads a sensitivity that cannot be read as restricted,
// and a list of restrictions that cannot be read in full as every restriction
// the specification defines: the author restricted the processing, and what
// was meant is not known. A name outside the vocabulary stays as written; see
// LoadLimits for what it limits.
func restrictCompliance(o Opt[Compliance]) Opt[Compliance] {
	if o.IsAbsent() {
		return o
	}
	c, ok := o.Get()
	if !ok {
		line, column := o.Pos()
		return o.with(Compliance{Block: Block{Line: line, Column: column},
			Sensitivity: Some(SensitivityRestricted), Restrictions: Some(Restrictions())})
	}
	before := c
	c.Sensitivity = restrictText(c.Sensitivity, isSensitivity, SensitivityRestricted)
	if c.Restrictions.IsInvalid() || c.Restrictions.Dropped() > 0 {
		c.Restrictions = c.Restrictions.with(Restrictions())
	}
	if c.Sensitivity == before.Sensitivity && c.Restrictions == before.Restrictions {
		return o
	}
	return o.with(c)
}

// unreadable returns a field in the invalid state at the source position of
// o, which is a block that was written and is not a mapping.
func unreadable[T, B any](o Opt[B]) Opt[T] {
	line, column := o.Pos()
	return Opt[T]{box: &optBox[T]{invalid: true, raw: o.Raw(), line: line, column: column}}
}

// restrictTemporal reads a temporal block that is not a mapping as a block
// whose two bounds cannot be read. The bounds stay invalid, and a consumer
// treats a unit with an invalid bound as never active.
func restrictTemporal(o Opt[Temporal]) Opt[Temporal] {
	if !o.IsInvalid() {
		return o
	}
	line, column := o.Pos()
	return o.with(Temporal{
		Block:      Block{Line: line, Column: column},
		ValidFrom:  unreadable[string](o),
		ValidUntil: unreadable[string](o),
	})
}

// restrictFreshnessPolicy reads an age limit that cannot be read as 0 days:
// a unit validated before the evaluation date is then stale. With no
// readable limit nothing could be called stale, and a filter on staleness
// would let every unit under the policy through.
func restrictFreshnessPolicy(o Opt[FreshnessPolicy]) Opt[FreshnessPolicy] {
	if o.IsAbsent() {
		return o
	}
	p, ok := o.Get()
	if !ok {
		line, column := o.Pos()
		return o.with(FreshnessPolicy{Block: Block{Line: line, Column: column}, MaxAgeDays: Some(int64(0))})
	}
	if !p.MaxAgeDays.IsInvalid() {
		return o
	}
	p.MaxAgeDays = p.MaxAgeDays.with(0)
	return o.with(p)
}

// restrictVisibility reads a visibility default that cannot be read as
// restricted. The conditions are left as written: a condition has no most
// restrictive value, and SensitivityForCeiling does not read them.
func restrictVisibility(o Opt[Visibility]) Opt[Visibility] {
	if o.IsAbsent() {
		return o
	}
	v, ok := o.Get()
	if !ok {
		line, column := o.Pos()
		return o.with(Visibility{Block: Block{Line: line, Column: column}, Default: Some(SensitivityRestricted)})
	}
	restricted := restrictText(v.Default, isSensitivity, SensitivityRestricted)
	if restricted == v.Default {
		return o
	}
	v.Default = restricted
	return o.with(v)
}

// SensitivityRank orders the sensitivity levels: public 0, internal 1,
// confidential 2, restricted 3 (SPEC §4.12). ok is false for any other
// text.
func SensitivityRank(level string) (rank int, ok bool) {
	switch level {
	case SensitivityPublic:
		return 0, true
	case SensitivityInternal:
		return 1, true
	case SensitivityConfidential:
		return 2, true
	case SensitivityRestricted:
		return 3, true
	}
	return 0, false
}

// SensitivityForCeiling returns the sensitivity of a unit that a ceiling
// ("return nothing above internal") is compared with. known is false when
// the sensitivity is not declared or cannot be read, and such a unit is
// above every ceiling, restricted included: a ceiling admits what is
// classified at or below it, and nothing says where this unit is
// classified. SPEC §4.12 says undeclared is unknown and never public.
//
// The caller is taken to know neither its environment nor its role, so no
// visibility condition can match and visibility.default stands for the
// block: an agent that cannot determine them "MUST treat
// visibility.default as the effective visibility" (SPEC.md:3099). The
// levels of the conditions are not read. The order is the precedence of
// SPEC §4.16:
//
//  1. visibility.default of the unit's own visibility block ("When both
//     visibility and sensitivity are declared on a unit, visibility takes
//     precedence", SPEC.md:3114);
//  2. the unit's sensitivity and the sensitivity of its compliance block,
//     which SPEC §3.5 calls equivalent (SPEC.md:641): the higher when both
//     are written;
//  3. visibility.default of the root block, when the unit has no
//     visibility block of its own, then the root compliance.sensitivity.
//
// Three readings follow rule R3, that a mistake in a field that limits must
// deny. A value that is written and is not a level, by its type or by its
// text, makes the sensitivity unknown, and nothing lower in the order
// stands in for it. A unit that states its own sensitivity under a root
// visibility default gets the higher of the two, because the specification
// orders them both ways: the precedence list puts visibility.default
// first, SPEC.md:3114 speaks only of both "declared on a unit", and every
// other root default yields to the unit's own value. And this reading is
// stricter than EffectiveSensitivity, which gives an unreadable value as
// restricted: under a ceiling of restricted that would return the unit.
//
// A root default that WithRootDefaults wrote onto the unit is read as the
// root default it is, not as a statement of the unit.
//
// The two functions answer two questions and both are right for theirs.
// EffectiveSensitivity is the label of the unit: what to show, and what to
// gate one unit on, where restricted is the strictest answer there is.
// SensitivityForCeiling is the rank under a ceiling, where the strictest
// answer is "above every ceiling". Use this function for a ceiling and
// never the label.
func (m *Manifest) SensitivityForCeiling(u *Unit) (level string, known bool) {
	rank := m.ceilingRank(u)
	if rank < 0 {
		return "", false
	}
	return sensitivityLevels[rank], true
}

var sensitivityLevels = [...]string{SensitivityPublic, SensitivityInternal, SensitivityConfidential, SensitivityRestricted}

// unknownRank is the rank of a sensitivity that is not declared or cannot
// be read.
const unknownRank = -1

func (m *Manifest) ceilingRank(u *Unit) int {
	// The root blocks, which a unit that was moved to another manifest
	// carries with it (WithRootDefaults).
	rootVisibility, underRoot := m.Visibility, u.Visibility.IsAbsent()
	if u.inheritsVisibility() {
		rootVisibility, underRoot = u.Visibility, true
	}
	if !underRoot {
		if rank, written := visibilityDefaultRank(u.Visibility); written {
			return rank
		}
	}

	flat, flatWritten := levelRank(u.Sensitivity)
	if !u.Compliance.IsAbsent() {
		block, ok := u.Compliance.Get()
		if !ok {
			return unknownRank
		}
		if rank, written := levelRank(block.Sensitivity); written && !u.inheritsSensitivity() {
			if flatWritten {
				rank = stricterRank(flat, rank)
			}
			flat, flatWritten = rank, true
		}
	}

	if underRoot {
		if root, written := visibilityDefaultRank(rootVisibility); written {
			if flatWritten {
				return stricterRank(flat, root)
			}
			return root
		}
	}
	if flatWritten {
		return flat
	}
	if u.inheritsSensitivity() {
		rank, _ := levelRank(u.Compliance.Value().Sensitivity)
		return rank
	}
	if m.Compliance.IsInvalid() {
		return unknownRank
	}
	if block, ok := m.Compliance.Get(); ok {
		if rank, written := levelRank(block.Sensitivity); written {
			return rank
		}
	}
	return unknownRank
}

// levelRank reads one sensitivity field. written is false when the field is
// absent; a field that is written but is not a level has the unknown rank.
func levelRank(field Opt[string]) (rank int, written bool) {
	if field.IsAbsent() {
		return 0, false
	}
	if value, ok := field.Get(); ok {
		if rank, ok := SensitivityRank(value); ok {
			return rank, true
		}
	}
	return unknownRank, true
}

// visibilityDefaultRank reads visibility.default of a block. A block that
// is not a mapping counts as written and unknown: it was meant to limit.
func visibilityDefaultRank(block Opt[Visibility]) (rank int, written bool) {
	if block.IsAbsent() {
		return 0, false
	}
	visibility, ok := block.Get()
	if !ok {
		return unknownRank, true
	}
	return levelRank(visibility.Default)
}

// stricterRank is the higher of two ranks, and unknown when either is
// unknown.
func stricterRank(a, b int) int {
	if a == unknownRank || b == unknownRank {
		return unknownRank
	}
	return max(a, b)
}
