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
	{"compliance", "sensitivity: " + SensitivityRestricted, "Manifest.EffectiveCompliance"},
	{"compliance.sensitivity", SensitivityRestricted, "Manifest.EffectiveCompliance"},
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
	{"temporal.valid_from", "stays invalid: the unit is never active", "Manifest.EffectiveTemporal"},
	{"temporal.valid_until", "stays invalid: the unit is never active", "Manifest.EffectiveTemporal"},
}

// LimitingFields returns the fields that grant or limit, with the reading of
// each when it is written but cannot be read. Every other field describes,
// and counts as not declared in that case.
//
// load_eligible is not in the list because its ordinary rule is already the
// restrictive one: anything but the boolean true is no grant. rate_limits is
// not in the list because the specification makes it advisory (SPEC §4.15).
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

func restrictCompliance(o Opt[Compliance]) Opt[Compliance] {
	if o.IsAbsent() {
		return o
	}
	c, ok := o.Get()
	if !ok {
		line, column := o.Pos()
		return o.with(Compliance{Block: Block{Line: line, Column: column}, Sensitivity: Some(SensitivityRestricted)})
	}
	restricted := restrictText(c.Sensitivity, isSensitivity, SensitivityRestricted)
	if restricted == c.Sensitivity {
		return o
	}
	c.Sensitivity = restricted
	return o.with(c)
}
