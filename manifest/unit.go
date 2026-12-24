package manifest

// Unit is one knowledge unit (SPEC §4). The fields hold what was written on
// the unit; defaults from the root are applied by the Effective methods of
// Manifest.
type Unit struct {
	Block

	// ID, Path and Intent are required. Path is relative to the manifest;
	// a path that breaks the lexical path rule is invalid, with its text in
	// Raw.
	ID      Opt[string]   `kcp:"id"`
	Aliases Opt[[]string] `kcp:"aliases"`
	Path    Opt[string]   `kcp:"path,relpath"`
	Intent  Opt[string]   `kcp:"intent"`

	// Kind is the kind as written, known or not. Use KindOrDefault for the
	// kind that applies.
	Kind Opt[string] `kcp:"kind"`
	// LoadEligible, ActionScope, Steps and AuthorityLevel govern a skill or
	// a playbook (SPEC §4.3a to §4.3c, §4.23).
	LoadEligible   Opt[bool]        `kcp:"load_eligible"`
	ActionScope    Opt[ActionScope] `kcp:"action_scope"`
	Steps          Opt[[]Step]      `kcp:"steps"`
	AuthorityLevel Opt[string]      `kcp:"authority_level"`
	// Charter is the agent charter of SPEC §4.3d, which the spec marks as
	// proposed.
	Charter Opt[Charter] `kcp:"charter"`

	Format          Opt[string]   `kcp:"format"`
	ContentType     Opt[string]   `kcp:"content_type"`
	Language        Opt[string]   `kcp:"language"`
	Scope           Opt[string]   `kcp:"scope"`
	Audience        Opt[[]string] `kcp:"audience"`
	License         Opt[License]  `kcp:"license"`
	Validated       Opt[string]   `kcp:"validated"`
	UpdateFrequency Opt[string]   `kcp:"update_frequency"`
	Indexing        Opt[Indexing] `kcp:"indexing"`

	DependsOn  Opt[[]string] `kcp:"depends_on"`
	Supersedes Opt[string]   `kcp:"supersedes"`
	// Triggers holds the triggers as written. EffectiveTriggers is the
	// list a consumer matches against.
	Triggers Opt[[]string]  `kcp:"triggers"`
	Hints    Opt[UnitHints] `kcp:"hints"`

	Access      Opt[string] `kcp:"access"`
	AuthScope   Opt[string] `kcp:"auth_scope"`
	Sensitivity Opt[string] `kcp:"sensitivity"`
	Deprecated  Opt[bool]   `kcp:"deprecated"`

	Payment              Opt[Payment]          `kcp:"payment"`
	RateLimits           Opt[RateLimits]       `kcp:"rate_limits"`
	RequiresCapabilities Opt[[]string]         `kcp:"requires_capabilities"`
	FreshnessPolicy      Opt[FreshnessPolicy]  `kcp:"freshness_policy"`
	Visibility           Opt[Visibility]       `kcp:"visibility"`
	Authority            Opt[Authority]        `kcp:"authority"`
	Discovery            Opt[Discovery]        `kcp:"discovery"`
	ContentStructure     Opt[ContentStructure] `kcp:"content_structure"`

	NotFor       Opt[[]string] `kcp:"not_for"`
	NotForStrict Opt[bool]     `kcp:"not_for_strict"`

	// ContentHash is the declared digest of the file or directory at Path.
	ContentHash Opt[Hash]     `kcp:"content_hash"`
	Temporal    Opt[Temporal] `kcp:"temporal"`

	ExternalDependsOn Opt[[]ExternalDependency] `kcp:"external_depends_on"`
	Auth              Opt[Auth]                 `kcp:"auth"`
	Delegation        Opt[Delegation]           `kcp:"delegation"`
	Compliance        Opt[Compliance]           `kcp:"compliance"`

	// inherited is set by WithRootDefaults.
	inherited inherited
}

// ActionScope bounds what a skill or a playbook may do (SPEC §4.3a). Tools,
// Paths and Capabilities are allowlists; Deny lists what is forbidden even
// when allowed.
type ActionScope struct {
	Block
	Tools        Opt[[]string]  `kcp:"tools"`
	Paths        Opt[[]string]  `kcp:"paths"`
	Capabilities Opt[[]string]  `kcp:"capabilities"`
	Spend        Opt[Spend]     `kcp:"spend"`
	Deny         Opt[ScopeDeny] `kcp:"deny"`
}

// ScopeDeny is the deny side of an action scope.
type ScopeDeny struct {
	Block
	Tools        Opt[[]string] `kcp:"tools"`
	Paths        Opt[[]string] `kcp:"paths"`
	Capabilities Opt[[]string] `kcp:"capabilities"`
}

// Spend bounds the purchases a procedure may make (SPEC §4.3a.1).
type Spend struct {
	Block
	MaxSpend       Opt[float64]  `kcp:"max_spend"`
	AllowedVendors Opt[[]string] `kcp:"allowed_vendors"`
	Currency       Opt[string]   `kcp:"currency"`
}

// Step is one step of a playbook (SPEC §4.3b). It names a unit in Uses or
// describes an inline action in Action.
type Step struct {
	Block
	ID               Opt[string]     `kcp:"id"`
	Uses             Opt[string]     `kcp:"uses"`
	Action           Opt[string]     `kcp:"action"`
	DependsOn        Opt[[]string]   `kcp:"depends_on"`
	AuthorityLevel   Opt[string]     `kcp:"authority_level"`
	Escalation       Opt[StringList] `kcp:"escalation"`
	SuccessCondition Opt[string]     `kcp:"success_condition"`
	OnFailure        Opt[string]     `kcp:"on_failure"`
	Timeout          Opt[string]     `kcp:"timeout"`
}

// Charter is the agent charter of a knowledge unit (SPEC §4.3d, proposed).
type Charter struct {
	Block
	Scope             Opt[CharterScope]  `kcp:"scope"`
	Authority         Opt[string]        `kcp:"authority"`
	Rules             Opt[[]CharterRule] `kcp:"rules"`
	EscalateWhen      Opt[[]string]      `kcp:"escalate_when"`
	AuthorityRequired Opt[string]        `kcp:"authority_required"`
	Persona           Opt[string]        `kcp:"persona"`
}

// CharterScope lists what a chartered agent may read, may propose and must
// never do.
type CharterScope struct {
	Block
	Read    Opt[[]string] `kcp:"read"`
	Propose Opt[[]string] `kcp:"propose"`
	Never   Opt[[]string] `kcp:"never"`
}

// CharterRule is one rule of a charter.
type CharterRule struct {
	Block
	ID                Opt[string] `kcp:"id"`
	Text              Opt[string] `kcp:"text"`
	Decision          Opt[string] `kcp:"decision"`
	AuthorityRequired Opt[string] `kcp:"authority_required"`
}

// UnitHints are the advisory hints of a unit for planning a context window
// (SPEC §4.10).
type UnitHints struct {
	Block
	TokenEstimate        Opt[int64]  `kcp:"token_estimate"`
	TokenEstimateMethod  Opt[string] `kcp:"token_estimate_method"`
	SizeBytes            Opt[int64]  `kcp:"size_bytes"`
	LoadStrategy         Opt[string] `kcp:"load_strategy"`
	Priority             Opt[string] `kcp:"priority"`
	Density              Opt[string] `kcp:"density"`
	SummaryAvailable     Opt[bool]   `kcp:"summary_available"`
	SummaryUnit          Opt[string] `kcp:"summary_unit"`
	SummaryOf            Opt[string] `kcp:"summary_of"`
	PartialLoadSupported Opt[bool]   `kcp:"partial_load_supported"`
	Chunked              Opt[bool]   `kcp:"chunked"`
	ChunkCount           Opt[int64]  `kcp:"chunk_count"`
	ChunkOf              Opt[string] `kcp:"chunk_of"`
	ChunkIndex           Opt[int64]  `kcp:"chunk_index"`
	TotalChunks          Opt[int64]  `kcp:"total_chunks"`
	ChunkTopic           Opt[string] `kcp:"chunk_topic"`
}

// ContentStructure describes the modalities and density of a unit's content
// (SPEC §4.19).
type ContentStructure struct {
	Block
	Primary  Opt[string]   `kcp:"primary"`
	Contains Opt[[]string] `kcp:"contains"`
	Density  Opt[string]   `kcp:"density"`
}
