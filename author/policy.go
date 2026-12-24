package author

import (
	"slices"

	"github.com/descoped/dkcp/manifest"
)

// Policy is what a manifest says against sending the content of one unit to a
// model. Only PolicyOf makes one that says nothing against it, so a caller
// cannot leave a limit out by oversight: the zero value holds the unit back
// with the code policy_missing.
type Policy struct {
	// read says that PolicyOf read the policy from a manifest.
	read    bool
	reasons []Code
	// summary holds what speaks against a summary and not against sending.
	summary []Code
	// index holds what speaks against an index of vectors and not against
	// sending.
	index []Code
	// uncached says that nothing derived from the unit is kept in a cache.
	uncached bool
}

// The codes of a unit that is not sent to a model.
const (
	// CodePolicyMissing: the policy was not read from a manifest, so the
	// restrictions of the unit are unknown.
	CodePolicyMissing Code = "policy_missing"
	// CodeReadDenied: the manifest denies agents access to the content:
	// authority.read is denied, indexing is none or denies read, or
	// delegation.max_depth is 0.
	CodeReadDenied Code = "read_denied"
	// CodeSummarizeDenied: the manifest denies summaries of the unit:
	// authority.summarize is denied, or indexing denies summarise.
	CodeSummarizeDenied Code = "summarize_denied"
	// CodeIndexDenied: the manifest denies adding the unit to a searchable
	// index: indexing is read-only or denies index. The code excludes the unit
	// only from an embedding index.
	CodeIndexDenied Code = "index_denied"
	// CodeCachePermanentlyDenied: the manifest denies storage of derived data
	// beyond the session: indexing denies cache-permanently. The unit is
	// excluded from the embedding index, which is a persistent file, and
	// responses about the unit are not cached.
	CodeCachePermanentlyDenied Code = "cache_permanently_denied"
	// CodeApprovalRequired: loading the content, or summarizing it, requires
	// human approval.
	CodeApprovalRequired Code = "approval_required"
	// CodeNoExternalLLM: the unit has the restriction no-external-llm. The tool
	// cannot determine where the LLM of a client runs.
	CodeNoExternalLLM Code = "restriction_no_external_llm"
	// CodeNoLogging: the unit has the restriction no-logging. The tool cannot
	// verify what a provider logs.
	CodeNoLogging Code = "restriction_no_logging"
	// CodeNoCrossBorder: the unit has the restriction no-cross-border. The tool
	// cannot determine the region in which a provider processes a request.
	CodeNoCrossBorder Code = "restriction_no_cross_border"
	// CodeNoAITraining: the unit has the restriction no-ai-training, which
	// forbids the same use as indexing: no-train.
	CodeNoAITraining Code = "restriction_no_ai_training"
	// CodeAuditRequired: the unit has the restriction audit-required. The author
	// package does not log access.
	CodeAuditRequired Code = "restriction_audit_required"
	// CodeRestrictionUnknown: the unit has a restriction that the specification
	// does not define.
	CodeRestrictionUnknown Code = "restriction_unknown"
	// CodeIndexingNone: the indexing value is none, which denies all AI access.
	CodeIndexingNone Code = "indexing_none"
	// CodeIndexingNoTrain: the indexing value is no-train. An LLM provider is a
	// third party, and the tool cannot verify how it uses a request.
	CodeIndexingNoTrain Code = "indexing_no_train"
	// CodeIndexingReadOnly: the indexing value is read-only, which forbids
	// training like no-train.
	CodeIndexingReadOnly Code = "indexing_read_only"
	// CodeIndexingDenied: the deny list of indexing contains read, train or
	// share-externally.
	CodeIndexingDenied Code = "indexing_denied"
	// CodeIndexingUnknown: the indexing value cannot be read, or the
	// specification does not define the value or an entry of its deny list.
	CodeIndexingUnknown Code = "indexing_unknown"
	// CodeAccessRestricted: the access level is restricted.
	CodeAccessRestricted Code = "access_restricted"
	// CodeAccessUnknown: the access level cannot be read, or the specification
	// does not define it.
	CodeAccessUnknown Code = "access_unknown"
	// CodeSensitivityConfidential: the sensitivity is confidential.
	CodeSensitivityConfidential Code = "sensitivity_confidential"
	// CodeSensitivityRestricted: the sensitivity is restricted.
	CodeSensitivityRestricted Code = "sensitivity_restricted"
	// CodeSensitivityUnknown: a field with the sensitivity cannot be read, or
	// the specification does not define its value.
	CodeSensitivityUnknown Code = "sensitivity_unknown"
)

// denials are the reasons that includeSensitive does not lift.
var denials = []Code{CodeReadDenied, CodeSummarizeDenied, CodeIndexDenied, CodeCachePermanentlyDenied}

// Decision is the answer of MaySend.
type Decision struct {
	// Send says whether the content may be sent to a model.
	Send bool
	// Reasons are the codes of everything the unit declares that speaks
	// against sending, in the order load, restrictions, indexing, access,
	// sensitivity, summary or index. They are set also when Overridden is true,
	// so a run can say what it overrode.
	Reasons []Code
	// Overridden says that Reasons is not empty and the content may be sent
	// only because the caller asked for it (--include-sensitive).
	Overridden bool
}

// restrictionCodes has the code of each restriction the spec defines, except
// human-approval-required, which has CodeApprovalRequired.
var restrictionCodes = map[string]Code{
	manifest.RestrictionNoExternalLLM: CodeNoExternalLLM,
	manifest.RestrictionNoLogging:     CodeNoLogging,
	manifest.RestrictionNoCrossBorder: CodeNoCrossBorder,
	manifest.RestrictionNoAITraining:  CodeNoAITraining,
	manifest.RestrictionAuditRequired: CodeAuditRequired,
}

// PolicyOf reads the policy of a unit from its manifest, root defaults
// included. For a unit that the manifest does not have yet, u is a
// manifest.Unit without fields: the root defaults apply to it. Without a
// manifest or a unit the result is the zero Policy.
//
// Each line below that applies gives the policy its code:
//
//   - load: what manifest.LoadLimits says, as in the trusted render and the
//     MCP server. No agent may load the content (read_denied), or a person
//     must approve first (approval_required).
//   - compliance.restrictions: every restriction, each with its own code.
//     All of them limit what a provider may do with a request, or ask for
//     something this package does not do. A name the spec does not define is
//     restriction_unknown.
//   - indexing, shorthand form: none (indexing_none), no-train
//     (indexing_no_train) or read-only (indexing_read_only). open says
//     nothing against it.
//   - indexing, structured form: the deny list names read, train or
//     share-externally (indexing_denied). The other permissions of the
//     spec (index, reproduce-in-response, cache-permanently, summarise) say
//     nothing against it; index and cache-permanently speak against an index and
//     summarise against a summary, see below. The allow list is not read: a unit
//     is held back for what it denies, never for what it leaves out of allow.
//   - access: restricted (access_restricted). public and authenticated say
//     nothing against it.
//   - sensitivity: confidential (sensitivity_confidential) or restricted
//     (sensitivity_restricted), from the field that decides for a ceiling
//     (manifest.SensitivityForCeiling). public and internal say nothing
//     against it.
//   - a value that cannot be read, or that the spec does not define: in
//     indexing (indexing_unknown), access (access_unknown) and a field that
//     states the sensitivity (sensitivity_unknown); in the fields of the
//     first two lines it counts as the strictest value. Values are compared
//     exactly, so a misspelling and another letter case are undefined values.
//     A typing error in a limit must not open what the author meant to close.
//
// Two declarations speak against Client.Summarize alone, which performs the
// action they are about: authority.summarize (SPEC.md §4.17), denied
// (summarize_denied) or requires_approval (approval_required), and summarise
// in the deny list of indexing (SPEC.md §4.6c), which is summarize_denied. A
// draft, a review and an eval set of such a unit are not a summary of it.
//
// In the same way index in the deny list of indexing, and read-only, which means
// "no indexing" (SPEC.md §4.6c), speak against Client.EmbedUnits alone
// (index_denied): the vectors are made for a searchable index. So does
// cache-permanently in that list (cache_permanently_denied): the index is a file
// that outlives the session, and to send a text for a vector that may not be kept
// serves nothing.
//
// The policy also says that no answer and no vector goes into the Cache, nor comes
// from it: for cache-permanently in the deny list, and for the restriction
// no-logging, because the cache is a log of what the unit says, on this machine.
//
// A field that is not declared says nothing. Not read, because each is denied
// for every unit that does not grant it: authority.share_externally.
func PolicyOf(m *manifest.Manifest, u *manifest.Unit) Policy {
	if m == nil || u == nil {
		return Policy{}
	}
	p := Policy{read: true}
	hold := func(when bool, code Code) {
		if when && !slices.Contains(p.reasons, code) {
			p.reasons = append(p.reasons, code)
		}
	}

	limits := m.LoadLimits(u)
	hold(limits.Denied, CodeReadDenied)
	hold(limits.NeedsApproval, CodeApprovalRequired)
	for _, name := range limits.Restrictions {
		code, known := restrictionCodes[name]
		if !known {
			code = CodeRestrictionUnknown
		}
		hold(true, code)
	}

	// The Effective methods give an unreadable value as the strictest one.
	// The names of the unreadable fields tell a typing error from a limit.
	carried := m.WithRootDefaults(*u, false)
	unreadable := carried.UnreadableFields()
	indexing := m.EffectiveIndexing(u).Value()
	if slices.Contains(unreadable, "indexing") {
		hold(true, CodeIndexingUnknown)
	} else {
		hold(indexing.Mode.Value() == manifest.IndexingNone, CodeIndexingNone)
		hold(indexing.Mode.Value() == manifest.IndexingNoTrain, CodeIndexingNoTrain)
		hold(indexing.Mode.Value() == manifest.IndexingReadOnly, CodeIndexingReadOnly)
		for _, permission := range indexing.Deny.Value() {
			hold(permission == "read" || permission == "train" || permission == "share-externally", CodeIndexingDenied)
		}
	}

	if slices.Contains(unreadable, "access") {
		hold(true, CodeAccessUnknown)
	} else {
		hold(u.EffectiveAccess() == manifest.AccessRestricted, CodeAccessRestricted)
	}

	level, known := m.SensitivityForCeiling(u)
	hold(level == manifest.SensitivityConfidential, CodeSensitivityConfidential)
	hold(level == manifest.SensitivityRestricted, CodeSensitivityRestricted)
	// Not known is also what a unit is that declares no sensitivity at all.
	hold(!known && (!m.EffectiveVisibility(u).IsAbsent() || !m.EffectiveSensitivity(u).IsAbsent()), CodeSensitivityUnknown)

	summarize := m.EffectiveAuthority(u).Value().Permission("summarize")
	if summarize == manifest.PermissionDenied || slices.Contains(indexing.Deny.Value(), "summarise") {
		p.summary = append(p.summary, CodeSummarizeDenied)
	}
	if summarize == manifest.PermissionRequiresApproval {
		p.summary = append(p.summary, CodeApprovalRequired)
	}
	if indexing.Mode.Value() == manifest.IndexingReadOnly || slices.Contains(indexing.Deny.Value(), "index") {
		p.index = append(p.index, CodeIndexDenied)
	}
	noCache := slices.Contains(indexing.Deny.Value(), "cache-permanently")
	if noCache {
		p.index = append(p.index, CodeCachePermanentlyDenied)
	}
	p.uncached = noCache || slices.Contains(limits.Restrictions, manifest.RestrictionNoLogging)
	return p
}

// forSummary is the policy of a summary of the unit: what speaks against
// sending it, and what speaks against the action summarize.
func (p Policy) forSummary() Policy { return p.with(p.summary) }

// forIndex is the policy of a vector of the unit in an index: what speaks
// against sending it, and what speaks against the index.
func (p Policy) forIndex() Policy { return p.with(p.index) }

// with is the policy with the reasons against one action among the others.
func (p Policy) with(action []Code) Policy {
	p.reasons = slices.Clone(p.reasons)
	for _, code := range action {
		if !slices.Contains(p.reasons, code) {
			p.reasons = append(p.reasons, code)
		}
	}
	return p
}

// MaySend decides from a unit's policy whether its content may be sent to a
// model: it is held back when anything speaks against it (see PolicyOf), and
// Reasons has the code of each. Every operation of a Client applies it to
// Unit.Policy; Summarize adds what speaks against a summary, and EmbedUnits what
// speaks against an index (see PolicyOf). A command calls it itself to report in
// advance which units a run skips.
//
// The rule covers what the manifest declares about the unit and nothing
// else. It does not look at the trust tier or the validity of the unit, at
// data_residency, whose regions this package cannot compare with those of a
// provider, or at the text of the document.
//
// includeSensitive is the explicit override: the content is sent, and
// Reasons still says what was overridden. It does not send a unit without a
// policy, because nobody would know what it overrides, nor one that no agent
// may load (read_denied), summarize (summarize_denied) or keep in an index
// (index_denied, cache_permanently_denied): nothing lifts a denial, in the
// trusted render and the MCP server either. Who wants to send such a unit
// changes its manifest.
func MaySend(p Policy, includeSensitive bool) Decision {
	switch {
	case !p.read:
		return Decision{Reasons: []Code{CodePolicyMissing}}
	case len(p.reasons) == 0:
		return Decision{Send: true}
	case slices.ContainsFunc(p.reasons, func(c Code) bool { return slices.Contains(denials, c) }):
		return Decision{Reasons: slices.Clone(p.reasons)}
	}
	return Decision{Send: includeSensitive, Reasons: slices.Clone(p.reasons), Overridden: includeSensitive}
}

// MaySummarize is MaySend for Client.Summarize: the reasons include what
// speaks against a summary alone (see PolicyOf). A command calls it to report
// in advance which units a run skips.
func MaySummarize(p Policy, includeSensitive bool) Decision {
	return MaySend(p.forSummary(), includeSensitive)
}

// MayIndex is MaySend for a text of Client.EmbedUnits, which may come from more
// than one unit: its own and that of its summary. It may be sent when each may,
// and Reasons has the codes of all, those that speak against an index alone
// included (see PolicyOf). Without a policy it may not.
func MayIndex(policies []Policy, includeSensitive bool) Decision {
	if len(policies) == 0 {
		policies = []Policy{{}}
	}
	all := Decision{Send: true}
	for _, p := range policies {
		d := MaySend(p.forIndex(), includeSensitive)
		all.Send = all.Send && d.Send
		for _, code := range d.Reasons {
			if !slices.Contains(all.Reasons, code) {
				all.Reasons = append(all.Reasons, code)
			}
		}
	}
	all.Overridden = all.Send && len(all.Reasons) > 0
	return all
}
