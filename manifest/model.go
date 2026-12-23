package manifest

import "github.com/descoped/dkcp/document"

// Manifest is the root of a knowledge.yaml file (SPEC §3). Every field holds
// what was written; the Effective methods give the value that applies to a
// unit once the root defaults are taken into account.
type Manifest struct {
	Block

	// KCPVersion is the version of the specification the manifest follows.
	KCPVersion Opt[string] `kcp:"kcp_version"`
	// Project is the name of the project. Required.
	Project Opt[string] `kcp:"project"`
	// Version is the author's own version of the manifest.
	Version Opt[string] `kcp:"version"`
	// Updated is the date the manifest was last changed, as written.
	Updated Opt[string] `kcp:"updated"`
	// Language, License and Indexing are defaults for every unit.
	Language Opt[string]   `kcp:"language"`
	License  Opt[License]  `kcp:"license"`
	Indexing Opt[Indexing] `kcp:"indexing"`
	// Hints holds aggregate figures for the whole manifest. It is not a
	// default for the hints of a unit.
	Hints Opt[ManifestHints] `kcp:"hints"`

	Trust      Opt[Trust]      `kcp:"trust"`
	Auth       Opt[Auth]       `kcp:"auth"`
	Delegation Opt[Delegation] `kcp:"delegation"`
	Compliance Opt[Compliance] `kcp:"compliance"`
	Payment    Opt[Payment]    `kcp:"payment"`
	RateLimits Opt[RateLimits] `kcp:"rate_limits"`

	// Manifests and ExternalRelationships declare federation (SPEC §3.6).
	Manifests             Opt[[]ManifestRef]          `kcp:"manifests"`
	ExternalRelationships Opt[[]ExternalRelationship] `kcp:"external_relationships"`

	FreshnessPolicy Opt[FreshnessPolicy] `kcp:"freshness_policy"`
	Visibility      Opt[Visibility]      `kcp:"visibility"`
	Authority       Opt[Authority]       `kcp:"authority"`
	Discovery       Opt[Discovery]       `kcp:"discovery"`
	// NotFor lists what the whole manifest does not cover. It is not a
	// default for the not_for of a unit.
	NotFor      Opt[[]string]    `kcp:"not_for"`
	Temporal    Opt[Temporal]    `kcp:"temporal"`
	Composition Opt[Composition] `kcp:"composition"`
	Serving     Opt[Serving]     `kcp:"serving"`

	// AuthorityLevelScale, TaskTypes, Agents and GrantCeiling are the
	// authority ceiling of SPEC §3.13.
	AuthorityLevelScale Opt[[]string]     `kcp:"authority_level_scale"`
	TaskTypes           Opt[[]TaskType]   `kcp:"task_types"`
	Agents              Opt[[]Agent]      `kcp:"agents"`
	GrantCeiling        Opt[GrantCeiling] `kcp:"grant_ceiling"`

	// Units is the list of knowledge units as written, a later unit that
	// repeats an id included. Required and not empty. EffectiveUnits is
	// the list a consumer reads.
	Units Opt[[]Unit] `kcp:"units"`
	// Relationships are explicit relationships between units (SPEC §5).
	Relationships Opt[[]Relationship] `kcp:"relationships"`

	doc *document.Document
	// effective caches EffectiveUnits for the list effectiveOf holds; it is
	// only used while Units still is that list.
	effective   []Unit
	effectiveOf Opt[[]Unit]
}

// ManifestHints is the root hints block: aggregate figures for the manifest
// (SPEC §4.10).
type ManifestHints struct {
	Block
	TotalTokenEstimate    Opt[int64]  `kcp:"total_token_estimate"`
	UnitCount             Opt[int64]  `kcp:"unit_count"`
	RecommendedEntryPoint Opt[string] `kcp:"recommended_entry_point"`
	HasSummaries          Opt[bool]   `kcp:"has_summaries"`
	HasChunks             Opt[bool]   `kcp:"has_chunks"`
}

// Trust is the publisher's provenance and audit declaration (SPEC §3.2).
type Trust struct {
	Block
	Provenance        Opt[Provenance]        `kcp:"provenance"`
	Audit             Opt[Audit]             `kcp:"audit"`
	ContentIntegrity  Opt[ContentIntegrity]  `kcp:"content_integrity"`
	AgentRequirements Opt[AgentRequirements] `kcp:"agent_requirements"`
}

// Provenance names the publisher of a manifest. All of it is asserted text;
// none of it is verified identity.
type Provenance struct {
	Block
	Publisher    Opt[string] `kcp:"publisher"`
	PublisherURL Opt[string] `kcp:"publisher_url"`
	Contact      Opt[string] `kcp:"contact"`
	PublisherDID Opt[string] `kcp:"publisher_did"`
}

// Audit states what the publisher asks an agent to log.
type Audit struct {
	Block
	AgentMustLog           Opt[bool]   `kcp:"agent_must_log"`
	RequireTraceContext    Opt[bool]   `kcp:"require_trace_context"`
	ProvidesAccessReceipts Opt[bool]   `kcp:"provides_access_receipts"`
	ReceiptFormat          Opt[string] `kcp:"receipt_format"`
}

// ContentIntegrity declares the hash and signing of the manifest itself.
// The signature is not here: it is the detached envelope beside the file.
type ContentIntegrity struct {
	Block
	ManifestHash Opt[Hash]    `kcp:"manifest_hash"`
	Signing      Opt[Signing] `kcp:"signing"`
}

// Hash is a declared digest: the algorithm and the hexadecimal value. It is
// the shape of trust.content_integrity.manifest_hash, of a unit's
// content_hash and of the pin on a composition include.
type Hash struct {
	Block
	Algorithm Opt[string] `kcp:"algorithm"`
	Value     Opt[string] `kcp:"value"`
}

// Signing says whether and how the manifest is signed.
type Signing struct {
	Block
	Enabled         Opt[bool]   `kcp:"enabled"`
	Method          Opt[string] `kcp:"method"`
	VerificationURL Opt[string] `kcp:"verification_url"`
	KeyID           Opt[string] `kcp:"key_id"`
}

// AgentRequirements states what attestation the publisher asks of an agent.
type AgentRequirements struct {
	Block
	RequireAttestation  Opt[bool]     `kcp:"require_attestation"`
	TrustedProviders    Opt[[]string] `kcp:"trusted_providers"`
	AttestationURL      Opt[string]   `kcp:"attestation_url"`
	AttestationJWKS     Opt[string]   `kcp:"attestation_jwks"`
	PropagateToGoverned Opt[bool]     `kcp:"propagate_to_governed"`
}

// Auth lists the authentication methods of a knowledge source, in order of
// preference (SPEC §3.3). It appears at the root, on a unit and on a
// federation entry.
type Auth struct {
	Block
	Methods Opt[[]AuthMethod] `kcp:"methods"`
}

// AuthMethod is one authentication method. Which fields apply depends on
// Type.
type AuthMethod struct {
	Block
	Type             Opt[string]   `kcp:"type"`
	Issuer           Opt[string]   `kcp:"issuer"`
	Scopes           Opt[[]string] `kcp:"scopes"`
	RegistrationURL  Opt[string]   `kcp:"registration_url"`
	Header           Opt[string]   `kcp:"header"`
	TrustDomain      Opt[string]   `kcp:"trust_domain"`
	SupportedMethods Opt[[]string] `kcp:"supported_methods"`
	KeyID            Opt[string]   `kcp:"key_id"`
	Algorithm        Opt[string]   `kcp:"algorithm"`
}

// Delegation constrains how access may be passed from agent to agent
// (SPEC §3.4). It appears at the root and on a unit.
type Delegation struct {
	Block
	MaxDepth                     Opt[int64]          `kcp:"max_depth"`
	RequireCapabilityAttenuation Opt[bool]           `kcp:"require_capability_attenuation"`
	RequireDelegationProof       Opt[bool]           `kcp:"require_delegation_proof"`
	AuditChain                   Opt[bool]           `kcp:"audit_chain"`
	HumanInTheLoop               Opt[HumanInTheLoop] `kcp:"human_in_the_loop"`
}

// HumanInTheLoop says whether a person must approve, and by which mechanism.
type HumanInTheLoop struct {
	Block
	Required          Opt[bool]   `kcp:"required"`
	ApprovalMechanism Opt[string] `kcp:"approval_mechanism"`
	DocsURL           Opt[string] `kcp:"docs_url"`
}

// Compliance classifies content and restricts its processing (SPEC §3.5).
// It appears at the root and on a unit.
type Compliance struct {
	Block
	DataResidency Opt[[]string] `kcp:"data_residency"`
	Regulations   Opt[[]string] `kcp:"regulations"`
	Sensitivity   Opt[string]   `kcp:"sensitivity"`
	Restrictions  Opt[[]string] `kcp:"restrictions"`
}

// ManifestRef is one entry of the root manifests list: another manifest this
// one declares a relationship with (SPEC §3.6).
type ManifestRef struct {
	Block
	ID              Opt[string] `kcp:"id"`
	URL             Opt[string] `kcp:"url"`
	Label           Opt[string] `kcp:"label"`
	Relationship    Opt[string] `kcp:"relationship"`
	Auth            Opt[Auth]   `kcp:"auth"`
	UpdateFrequency Opt[string] `kcp:"update_frequency"`
	// LocalMirror is a path relative to this manifest and follows the same
	// lexical rule as a unit path.
	LocalMirror   Opt[string]           `kcp:"local_mirror,relpath"`
	VersionPin    Opt[string]           `kcp:"version_pin"`
	VersionPolicy Opt[string]           `kcp:"version_policy"`
	Temporal      Opt[ManifestTemporal] `kcp:"temporal"`
	Context       Opt[[]string]         `kcp:"context"`
	AgentIdentity Opt[AgentIdentity]    `kcp:"agent_identity"`
}

// ManifestTemporal is the validity window of a federation entry. Unlike the
// temporal block of a unit it has no recorded_at.
type ManifestTemporal struct {
	Block
	ValidFrom    Opt[string] `kcp:"valid_from"`
	ValidUntil   Opt[string] `kcp:"valid_until"`
	SupersededBy Opt[string] `kcp:"superseded_by"`
}

// AgentIdentity hints at the credential an agent needs to fetch a federated
// manifest.
type AgentIdentity struct {
	Block
	Required       Opt[bool]   `kcp:"required"`
	CredentialHint Opt[string] `kcp:"credential_hint"`
	IssuerHint     Opt[string] `kcp:"issuer_hint"`
	DocsURL        Opt[string] `kcp:"docs_url"`
}

// ExternalDependency is one entry of a unit's external_depends_on: a unit in
// another declared manifest that this unit depends on.
type ExternalDependency struct {
	Block
	Manifest  Opt[string] `kcp:"manifest"`
	Unit      Opt[string] `kcp:"unit"`
	OnFailure Opt[string] `kcp:"on_failure"`
}

// ExternalRelationship is a relationship where at least one end is a unit of
// another declared manifest.
type ExternalRelationship struct {
	Block
	FromManifest Opt[string] `kcp:"from_manifest"`
	FromUnit     Opt[string] `kcp:"from_unit"`
	ToManifest   Opt[string] `kcp:"to_manifest"`
	ToUnit       Opt[string] `kcp:"to_unit"`
	Type         Opt[string] `kcp:"type"`
}

// FreshnessPolicy says when a unit counts as stale (SPEC §3.7). It appears
// at the root and on a unit; the unit block replaces the root block.
type FreshnessPolicy struct {
	Block
	MaxAgeDays    Opt[int64]  `kcp:"max_age_days"`
	OnStale       Opt[string] `kcp:"on_stale"`
	ReviewContact Opt[string] `kcp:"review_contact"`
}

// Visibility makes the sensitivity of a unit depend on the environment and
// the role of the agent (SPEC §4.16). The unit block replaces the root block.
type Visibility struct {
	Block
	Default    Opt[string]                `kcp:"default"`
	Conditions Opt[[]VisibilityCondition] `kcp:"conditions"`
}

// VisibilityCondition is one rule of a visibility block. The first condition
// whose When matches applies its Then.
type VisibilityCondition struct {
	Block
	When Opt[VisibilityWhen] `kcp:"when"`
	Then Opt[VisibilityThen] `kcp:"then"`
}

// VisibilityWhen is the match of a visibility condition. Every key that is
// set must match; a list matches when any of its values does.
type VisibilityWhen struct {
	Block
	Environment Opt[StringList] `kcp:"environment"`
	AgentRole   Opt[StringList] `kcp:"agent_role"`
}

// VisibilityThen is what a matching visibility condition applies.
type VisibilityThen struct {
	Block
	Sensitivity  Opt[string]    `kcp:"sensitivity"`
	RequiresAuth Opt[bool]      `kcp:"requires_auth"`
	Authority    Opt[Authority] `kcp:"authority"`
}

// Authority says what an agent may do with a unit on its own initiative
// (SPEC §4.17). The five actions of the spec are fields; any other action is
// a custom action and is found in Extra. The unit block replaces the root
// block as a whole.
type Authority struct {
	Block
	Read            Opt[string] `kcp:"read"`
	Summarize       Opt[string] `kcp:"summarize"`
	Modify          Opt[string] `kcp:"modify"`
	ShareExternally Opt[string] `kcp:"share_externally"`
	Execute         Opt[string] `kcp:"execute"`
}

// Discovery records how a unit became known and how far it is verified
// (SPEC §4.18). A unit inherits the root block field by field.
type Discovery struct {
	Block
	VerificationStatus Opt[string]  `kcp:"verification_status"`
	Source             Opt[string]  `kcp:"source"`
	ObservedAt         Opt[string]  `kcp:"observed_at"`
	VerifiedAt         Opt[string]  `kcp:"verified_at"`
	Confidence         Opt[float64] `kcp:"confidence"`
	ContradictedBy     Opt[string]  `kcp:"contradicted_by"`
	VerifiedBy         Opt[string]  `kcp:"verified_by"`
	Evidence           Opt[string]  `kcp:"evidence"`
}

// Temporal is the validity window of a unit (SPEC §4.22). A unit inherits
// the root block field by field. The dates are kept as written.
type Temporal struct {
	Block
	ValidFrom    Opt[string] `kcp:"valid_from"`
	ValidUntil   Opt[string] `kcp:"valid_until"`
	RecordedAt   Opt[string] `kcp:"recorded_at"`
	SupersededBy Opt[string] `kcp:"superseded_by"`
}

// Composition declares how the manifest is assembled from others
// (SPEC §3.11).
type Composition struct {
	Block
	Includes Opt[[]Include] `kcp:"includes"`
	// Overrides are partial units: an id and the fields that replace the
	// fields of the included unit with that id.
	Overrides Opt[[]Unit]    `kcp:"overrides"`
	Excludes  Opt[[]Exclude] `kcp:"excludes"`
}

// Include is one manifest to compose in. Source is a relative path or a URL.
type Include struct {
	Block
	Source    Opt[string]           `kcp:"source"`
	As        Opt[string]           `kcp:"as"`
	Integrity Opt[IncludeIntegrity] `kcp:"integrity"`
}

// IncludeIntegrity pins an include to a hash and to an expected signer.
type IncludeIntegrity struct {
	Block
	ManifestHash   Opt[Hash]   `kcp:"manifest_hash"`
	ExpectedSigner Opt[string] `kcp:"expected_signer"`
}

// Exclude removes one unit from the composed result.
type Exclude struct {
	Block
	ID Opt[string] `kcp:"id"`
}

// Serving declares where the manifest is authoritatively served
// (SPEC §3.12). An absent list makes no assertion; a list that is set and
// empty asserts that no URL is authorised. Opt keeps the two apart.
type Serving struct {
	Block
	Manifest Opt[[]string] `kcp:"manifest"`
	MCP      Opt[[]string] `kcp:"mcp"`
}

// TaskType is a named kind of task with an authority ceiling (SPEC §3.13).
type TaskType struct {
	Block
	ID                  Opt[string]  `kcp:"id"`
	Intent              Opt[string]  `kcp:"intent"`
	AuthorityLevel      Opt[string]  `kcp:"authority_level"`
	ConfidenceThreshold Opt[float64] `kcp:"confidence_threshold"`
	// GrantCeiling is the block of this task type. The specification gives
	// no field table for it here, but its rules for mandatory sources, for
	// the undeclared ceiling and for reference cycles all name it
	// (SPEC §3.13).
	GrantCeiling Opt[GrantCeiling] `kcp:"grant_ceiling"`
}

// Agent is a named agent with an authority ceiling (SPEC §3.13).
type Agent struct {
	Block
	ID             Opt[string] `kcp:"id"`
	Name           Opt[string] `kcp:"name"`
	AuthorityLevel Opt[string] `kcp:"authority_level"`
}

// GrantCeiling combines several sources of authority; the effective level is
// the lowest of them (SPEC §3.13).
type GrantCeiling struct {
	Block
	Sources          Opt[[]GrantSource] `kcp:"sources"`
	MandatorySources Opt[[]string]      `kcp:"mandatory_sources"`
}

// GrantSource is one source of a grant ceiling. It gives its level inline in
// AuthorityLevel, or refers to a unit, a task type or an agent that declares
// one.
type GrantSource struct {
	Block
	ID             Opt[string] `kcp:"id"`
	AuthorityLevel Opt[string] `kcp:"authority_level"`
	UnitRef        Opt[string] `kcp:"unit_ref"`
	TaskTypeRef    Opt[string] `kcp:"task_type_ref"`
	AgentRef       Opt[string] `kcp:"agent_ref"`
}

// Payment is the monetisation of a unit (SPEC §4.14). The unit block
// replaces the root block.
type Payment struct {
	Block
	DefaultTier    Opt[string]          `kcp:"default_tier"`
	Methods        Opt[[]PaymentMethod] `kcp:"methods"`
	BillingContact Opt[string]          `kcp:"billing_contact"`
}

// PaymentMethod is one accepted way to pay. Which fields apply depends on
// Type. PricePerRequest is a decimal kept as text, so no rounding happens.
type PaymentMethod struct {
	Block
	Type               Opt[string]   `kcp:"type"`
	Currency           Opt[string]   `kcp:"currency"`
	PricePerRequest    Opt[string]   `kcp:"price_per_request"`
	Networks           Opt[[]string] `kcp:"networks"`
	Wallet             Opt[string]   `kcp:"wallet"`
	Provider           Opt[string]   `kcp:"provider"`
	PlansURL           Opt[string]   `kcp:"plans_url"`
	FreeTier           Opt[bool]     `kcp:"free_tier"`
	FreeRequestsPerDay Opt[int64]    `kcp:"free_requests_per_day"`
	UpgradeURL         Opt[string]   `kcp:"upgrade_url"`
}

// RateLimits declares request and token limits by access tier (SPEC §4.15).
type RateLimits struct {
	Block
	Default       Opt[RateTier]    `kcp:"default"`
	Authenticated Opt[RateTier]    `kcp:"authenticated"`
	Premium       Opt[RateTier]    `kcp:"premium"`
	Tokens        Opt[TokenLimits] `kcp:"tokens"`
	Headers       Opt[RateHeaders] `kcp:"headers"`
	Backoff       Opt[string]      `kcp:"backoff"`
}

// RateTier holds the request limits of one access tier.
type RateTier struct {
	Block
	RequestsPerMinute Opt[Count] `kcp:"requests_per_minute"`
	RequestsPerHour   Opt[Count] `kcp:"requests_per_hour"`
	RequestsPerDay    Opt[Count] `kcp:"requests_per_day"`
}

// TokenLimits holds the token limits by access tier.
type TokenLimits struct {
	Block
	Default       Opt[TokenTier] `kcp:"default"`
	Authenticated Opt[TokenTier] `kcp:"authenticated"`
	Premium       Opt[TokenTier] `kcp:"premium"`
}

// TokenTier holds the token limits of one access tier.
type TokenTier struct {
	Block
	TokensPerMinute Opt[Count] `kcp:"tokens_per_minute"`
	TokensPerDay    Opt[Count] `kcp:"tokens_per_day"`
}

// RateHeaders names the response headers that report the limits.
type RateHeaders struct {
	Block
	Remaining  Opt[string] `kcp:"remaining"`
	Reset      Opt[string] `kcp:"reset"`
	RetryAfter Opt[string] `kcp:"retry_after"`
}

// Relationship is an explicit, directed relationship between two units of
// the manifest (SPEC §5).
type Relationship struct {
	Block
	From Opt[string] `kcp:"from"`
	To   Opt[string] `kcp:"to"`
	Type Opt[string] `kcp:"type"`
}
