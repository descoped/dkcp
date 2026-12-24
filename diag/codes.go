package diag

// Codes of the document package: reasons a file is refused before any KCP
// rule is applied. All are errors.
const (
	// TooLarge: the file exceeds the size limit.
	TooLarge Code = "too_large"
	// NotUTF8: the file is not valid UTF-8 (SPEC §2).
	NotUTF8 Code = "not_utf8"
	// BOMPresent: the file starts with a byte order mark (SPEC §2).
	BOMPresent Code = "bom_present"
	// InvalidYAML: the file is not well-formed YAML (SPEC §7).
	InvalidYAML Code = "invalid_yaml"
	// EmptyDocument: the file contains no YAML document.
	EmptyDocument Code = "empty_document"
	// MultipleDocuments: the file contains more than one YAML document.
	MultipleDocuments Code = "multiple_documents"
	// UnsupportedTag: a node has a tag outside the YAML 1.2 core schema, such as
	// !!python/object (SPEC §14.2).
	UnsupportedTag Code = "unsupported_tag"
	// DuplicateKey: a mapping has the same key twice.
	DuplicateKey Code = "duplicate_key"
	// NonScalarKey: a mapping key is a mapping or a sequence.
	NonScalarKey Code = "non_scalar_key"
	// MergeKey: a mapping uses the YAML 1.1 merge key "<<".
	MergeKey Code = "merge_key"
	// AliasCycle: an alias refers to a node that contains it.
	AliasCycle Code = "alias_cycle"
	// TooManyNodes: the document exceeds the node limit after alias expansion.
	TooManyNodes Code = "too_many_nodes"
	// TooDeep: the nesting depth of the document exceeds the limit.
	TooDeep Code = "too_deep"
	// ExpandedTooLarge: the scalar text of the document exceeds the size limit
	// after alias expansion.
	ExpandedTooLarge Code = "expanded_too_large"
	// UnsupportedLineBreak: the file contains NEL (U+0085), LS (U+2028) or PS
	// (U+2029). YAML 1.1 treats them as line breaks and YAML 1.2 does not, so
	// parsers of the two versions would produce different documents.
	UnsupportedLineBreak Code = "unsupported_line_break"
	// YAMLVersionUnsupported: the file has a %YAML directive for a version other
	// than 1.2. A manifest is YAML 1.2 (SPEC §2).
	YAMLVersionUnsupported Code = "yaml_version_unsupported"
	// TagDirectiveUnsupported: the file has a %TAG directive. The directive only
	// abbreviates tags outside the YAML 1.2 core schema, and those are rejected
	// (unsupported_tag).
	TagDirectiveUnsupported Code = "tag_directive_unsupported"
)

// Codes of the manifest package: findings made while the typed model is
// built from the document.
const (
	// RootNotMapping (error): the top level of the file is not a mapping.
	RootNotMapping Code = "root_not_mapping"
	// WrongType (warning): a field value has the wrong type, such as "yes" in a
	// boolean field. A field that limits takes its most restrictive value. Any
	// other field is treated as not declared (SPEC §2.1, applied to every type).
	WrongType Code = "wrong_type"
	// NearMissField (warning): an unknown field name differs from a known name
	// by one or two edits and is probably a misspelling. The field is ignored.
	NearMissField Code = "near_miss_field"
	// PathAbsolute (error): a path starts with "/".
	PathAbsolute Code = "path_absolute"
	// PathEscapesRoot (error): a path leaves the manifest directory through ".."
	// (SPEC §14).
	PathEscapesRoot Code = "path_escapes_root"
	// PathBackslash (error): a path contains a backslash.
	PathBackslash Code = "path_backslash"
	// PathHasScheme (error): a path starts with a URI scheme or a drive
	// letter.
	PathHasScheme Code = "path_has_scheme"
	// PathPercentEncoded: a path contains a percent-encoded separator or dot
	// segment: %2F, %5C, or a segment that decodes to "." or "..".
	PathPercentEncoded Code = "path_percent_encoded"
	// PathControlCharacter (error): a path contains a control character.
	PathControlCharacter Code = "path_control_character"
	// TooManyUnits (error): the manifest declares more than 100,000 units
	// (manifest.MaxUnits) and is rejected.
	TooManyUnits Code = "too_many_units"
	// DiagnosticsTruncated (info): the number of diagnostics exceeds the limit,
	// and the rest are not listed. The verdict is not affected: if any
	// diagnostic is an error, the list contains an error. The validate package
	// also reports this code.
	DiagnosticsTruncated Code = "diagnostics_truncated"
)

// Codes of the validate package. The severity given is the default; a rule
// marked "strict" becomes an error when the caller asks for strict
// validation.
const (
	// The root (SPEC §3.1, §6).

	// ProjectMissing (error): the project field is absent, is not a string or
	// contains only white space.
	ProjectMissing Code = "project_missing"
	// UnitsMissing (error): the units field is absent or is not a list.
	UnitsMissing Code = "units_missing"
	// UnitsEmpty (error): the units list is empty.
	UnitsEmpty Code = "units_empty"
	// KCPVersionMissing (warning): kcp_version is not declared.
	KCPVersionMissing Code = "kcp_version_missing"
	// KCPVersionUnknown (warning): kcp_version is not a known version. The
	// manifest is still processed (SPEC §6.1).
	KCPVersionUnknown Code = "kcp_version_unknown"
	// VersionNotSemver (warning): the version field is not a Semantic Versioning
	// version.
	VersionNotSemver Code = "version_not_semver"
	// InvalidDate (warning): a date or datetime field has an invalid value.
	InvalidDate Code = "invalid_date"

	// Units (SPEC §4).

	// UnitIDMissing (error): a unit has no id, or the id contains only white
	// space.
	UnitIDMissing Code = "unit_id_missing"
	// UnitPathMissing (error): a unit has no path, or the path contains only
	// white space.
	UnitPathMissing Code = "unit_path_missing"
	// UnitIntentMissing (error): a unit has no intent, or the intent contains
	// only white space.
	UnitIntentMissing Code = "unit_intent_missing"
	// UnitAudienceMissing (error): a unit has no audience list.
	UnitAudienceMissing Code = "unit_audience_missing"
	// UnitAudienceEmpty (warning): the audience list of a unit is empty.
	UnitAudienceEmpty Code = "unit_audience_empty"
	// UnitScopeInvalid (error): the declared scope is not global, project or
	// module.
	UnitScopeInvalid Code = "unit_scope_invalid"
	// ValidatedInFuture (warning): the validated date is more than one day in
	// the future, so the unit would count as fresh for longer than its freshness
	// policy allows (SPEC §15.7). The rule requires an evaluation time. One day
	// is tolerated, because a date has no time zone.
	ValidatedInFuture Code = "validated_in_future"
	// UnitScopeDefaulted (info): a unit declares no scope. The default is
	// global.
	UnitScopeDefaulted Code = "unit_scope_defaulted"
	// UnitIDPattern (warning, strict): an id has characters outside
	// lowercase letters, digits, dots and hyphens.
	UnitIDPattern Code = "unit_id_pattern"
	// DuplicateUnitID (warning, strict): two units share an id. The first
	// wins.
	DuplicateUnitID Code = "duplicate_unit_id"
	// AliasPattern (warning, strict): an alias does not start with a lowercase
	// letter or digit, or contains characters outside lowercase letters, digits,
	// dots, underscores and hyphens.
	AliasPattern Code = "alias_pattern"
	// AliasCollision (warning, strict): an alias equals a unit id or an
	// alias declared earlier.
	AliasCollision Code = "alias_collision"
	// TooManyAliases (warning): a unit declares more than 100 aliases.
	TooManyAliases Code = "too_many_aliases"
	// TriggerTooLong (warning, strict): a trigger exceeds 60 Unicode code
	// points. A consumer truncates it.
	TriggerTooLong Code = "trigger_too_long"
	// TooManyTriggers (warning, strict): a unit declares more than 20 triggers.
	// A consumer reads the first 20, not counting empty and duplicate triggers.
	TooManyTriggers Code = "too_many_triggers"
	// TriggerEmpty (warning): a trigger is empty or contains only white space
	// (the Unicode White_Space property, which includes U+00A0 and U+3000). A
	// consumer ignores it.
	TriggerEmpty Code = "trigger_empty"
	// TriggerDuplicate (warning): a trigger equals an earlier trigger of the
	// same unit, ignoring letter case and Unicode normalization form, as in
	// query matching (manifest.TriggerKey). A consumer reads the first.
	TriggerDuplicate Code = "trigger_duplicate"
	// NotForStrictWithoutNotFor (warning): not_for_strict is set on a unit
	// without not_for entries.
	NotForStrictWithoutNotFor Code = "not_for_strict_without_not_for"
	// DeprecatedWithoutSuccessor (warning): a unit is deprecated and no unit
	// supersedes it.
	DeprecatedWithoutSuccessor Code = "deprecated_without_successor"
	// ContentHashMalformed (error): a hash is not a mapping with an algorithm
	// and a hexadecimal value. The code also applies to an include pin with a
	// digest of the wrong length, which composition always rejects.
	ContentHashMalformed Code = "content_hash_malformed"
	// ContentHashAlgorithm (error): the algorithm of a hash is not sha256,
	// sha384 or sha512.
	ContentHashAlgorithm Code = "content_hash_algorithm"
	// ContentHashLength (warning): a digest has the wrong number of digits
	// for its algorithm.
	ContentHashLength Code = "content_hash_length"
	// SummaryUnitMissing (warning): summary_available is true and summary_unit
	// is not set.
	SummaryUnitMissing Code = "summary_unit_missing"
	// SummaryNotAnnounced (warning): summary_of refers to a unit that does not
	// set summary_available: true.
	SummaryNotAnnounced Code = "summary_not_announced"
	// ChunkIndexOutOfRange (warning): chunk_index is greater than
	// total_chunks.
	ChunkIndexOutOfRange Code = "chunk_index_out_of_range"
	// NegativeValue (warning): a count or a limit is below its minimum.
	NegativeValue Code = "negative_value"
	// RequiredFieldMissing (warning): a required field of an optional block is
	// absent or contains only white space. The entry is unusable; the manifest
	// stays valid.
	RequiredFieldMissing Code = "required_field_missing"
	// HTTPSRequired (warning): a URL that requires HTTPS uses another scheme.
	HTTPSRequired Code = "https_required"

	// Unknown values of a vocabulary (all warnings).

	// UnknownKind: the kind is unknown. The unit is never load-eligible.
	UnknownKind Code = "unknown_kind"
	// UnknownAudience: an audience value is unknown.
	UnknownAudience Code = "unknown_audience"
	// UnknownFormat: the format is unknown.
	UnknownFormat Code = "unknown_format"
	// UnknownUpdateFrequency: the update_frequency is unknown.
	UnknownUpdateFrequency Code = "unknown_update_frequency"
	// UnknownIndexingMode: the indexing shorthand is unknown, or the deny list
	// of indexing contains an unknown permission. The indexing value is treated
	// as none.
	UnknownIndexingMode Code = "unknown_indexing_mode"
	// UnknownAccess: the access level is unknown. A consumer treats it as
	// restricted.
	UnknownAccess Code = "unknown_access"
	// UnknownSensitivity: the sensitivity of a unit or of a visibility block is
	// unknown.
	UnknownSensitivity Code = "unknown_sensitivity"
	// UnknownHintValue: a hints field has an unknown value.
	UnknownHintValue Code = "unknown_hint_value"
	// UnknownContentStructureValue: a content_structure field has an unknown
	// value.
	UnknownContentStructureValue Code = "unknown_content_structure_value"
	// UnknownRelationshipType: the type of a relationship is unknown. The
	// relationship is ignored.
	UnknownRelationshipType Code = "unknown_relationship_type"
	// UnknownAuthorityValue: the value of an authority action is not initiative,
	// requires_approval or denied. A consumer treats it as denied.
	UnknownAuthorityValue Code = "unknown_authority_value"
	// UnknownAuthorityLevel: an authority_level is not in the authority scale.
	UnknownAuthorityLevel Code = "unknown_authority_level"
	// UnknownVerificationStatus: discovery.verification_status has an unknown
	// value.
	UnknownVerificationStatus Code = "unknown_verification_status"
	// UnknownDiscoverySource: discovery.source has an unknown value.
	UnknownDiscoverySource Code = "unknown_discovery_source"
	// UnknownStepValue: on_failure or escalation of a playbook step has an
	// unknown value.
	UnknownStepValue Code = "unknown_step_value"
	// UnknownValue: a field with any other closed vocabulary has an unknown
	// value.
	UnknownValue Code = "unknown_value"

	// References between units (SPEC §4.7, §4.10, §5).

	// DanglingDependsOn (warning): a depends_on entry refers to an undeclared
	// unit. The entry is ignored.
	DanglingDependsOn Code = "dangling_depends_on"
	// DependsOnCycle (info): a depends_on entry closes a cycle and is
	// dropped.
	DependsOnCycle Code = "depends_on_cycle"
	// DanglingRelationship (warning): a relationship refers to an undeclared
	// unit.
	DanglingRelationship Code = "dangling_relationship"
	// DanglingReference (warning): another unit reference (summary_unit,
	// summary_of, chunk_of, superseded_by, contradicted_by,
	// recommended_entry_point) refers to an undeclared unit.
	DanglingReference Code = "dangling_reference"
	// IncludedReferenceUnchecked (info): a unit reference, the uses field of a
	// playbook step or the unit_ref of a grant_ceiling source refers to a unit
	// that this manifest does not declare. An included manifest may supply the
	// unit, which only the composed manifest shows.
	IncludedReferenceUnchecked Code = "included_reference_unchecked"

	// Temporal validity (SPEC §4.22).

	// TemporalSupersededCycle (error): the superseded_by references form a
	// cycle.
	TemporalSupersededCycle Code = "temporal_superseded_cycle"
	// TemporalWindowEmpty (warning): valid_until is earlier than valid_from.
	TemporalWindowEmpty Code = "temporal_window_empty"
	// TemporalExpired (warning): valid_until is in the past and superseded_by is
	// not set. The rule requires an evaluation time.
	TemporalExpired Code = "temporal_expired"
	// TemporalExpiryNotChecked (info): the rule for temporal_expired did not
	// run, although the manifest has a valid_until that the rule covers. The
	// caller set no evaluation time, or one outside the years 0000 to 9999.
	TemporalExpiryNotChecked Code = "temporal_expiry_not_checked"

	// Discovery (SPEC §4.18).

	// RumoredConfidenceCeiling (error): a rumored unit does not declare a
	// confidence below 0.5. The upstream project defines the code, including the
	// hyphens.
	RumoredConfidenceCeiling Code = "rumored-confidence-ceiling"
	// ConfidenceOutsideBand (warning): the confidence is outside the range of
	// the verification_status: 0.5 to below 0.8 for declared, 0.8 or more for
	// verified.
	ConfidenceOutsideBand Code = "confidence_outside_band"
	// ConfidenceOutOfRange (warning): a confidence or confidence_threshold is
	// outside 0.0 to 1.0.
	ConfidenceOutOfRange Code = "confidence_out_of_range"
	// VerifiedWithoutVerifiedBy (warning): a verified unit does not set
	// verified_by.
	VerifiedWithoutVerifiedBy Code = "verified_without_verified_by"
	// VerifiedAtUnexpected (warning): verified_at is set on a unit that is
	// not verified.
	VerifiedAtUnexpected Code = "verified_at_unexpected"

	// Access, visibility and authority (SPEC §4.11, §4.16, §4.17).

	// AuthScopeWithoutRestricted (warning): auth_scope is set on a unit whose
	// access is not restricted.
	AuthScopeWithoutRestricted Code = "auth_scope_without_restricted"
	// AuthBlockMissing (warning): units require authentication, and the manifest
	// declares no auth block.
	AuthBlockMissing Code = "auth_block_missing"
	// AuthOnlyNone (warning): units require authentication, and the only auth
	// method is "none".
	AuthOnlyNone Code = "auth_only_none"
	// AuthNoRecognisedMethod (warning): an auth block declares no method of
	// a known type.
	AuthNoRecognisedMethod Code = "auth_no_recognised_method"
	// VisibilityConditionIncomplete (warning): a visibility condition lacks
	// when or then.
	VisibilityConditionIncomplete Code = "visibility_condition_incomplete"
	// AttestationNotRequired (warning): attestation_url is set and
	// require_attestation is not true.
	AttestationNotRequired Code = "attestation_not_required"

	// Skills, playbooks and charters (SPEC §4.3a to §4.3d).

	// LoadEligibleWrongKind (error): load_eligible is set on a unit that is not
	// a skill or a playbook.
	LoadEligibleWrongKind Code = "load_eligible_wrong_kind"
	// EligibleSkillWithoutActionScope (error): a skill with load_eligible: true
	// declares no action_scope.
	EligibleSkillWithoutActionScope Code = "eligible_skill_without_action_scope"
	// DenyEmpty (warning): an action_scope.deny block denies nothing.
	DenyEmpty Code = "deny_empty"
	// DenyOverlapsAllow (warning): a token is both allowed and denied. The deny
	// takes precedence.
	DenyOverlapsAllow Code = "deny_overlaps_allow"
	// ListEntryMalformed (error): an entry has the wrong type in a list where a
	// missing entry would widen access or an empty entry is already an error:
	// units, steps, manifests, the sources and mandatory_sources of a
	// grant_ceiling, the never list of a charter, task_types, agents, and the
	// includes, overrides and excludes of a composition, where an entry without
	// its source or id counts too. The code also applies when the whole value
	// has the wrong type, in one of these lists without its own code for that,
	// or in grant_ceiling, serving, composition, or the integrity block or
	// expected_signer of an include.
	ListEntryMalformed Code = "list_entry_malformed"
	// DenyMalformed (error): the deny block of an action_scope on a unit that is
	// not a playbook is not a mapping of string lists. A partly parsed deny
	// block would forbid less than declared.
	DenyMalformed Code = "deny_malformed"
	// LintBudgetExceeded (info): the step_self_nullified check reached its
	// comparison limit before it had covered every step.
	LintBudgetExceeded Code = "lint_budget_exceeded"
	// PlaybookDenyMalformed (error): the deny block of a playbook is not a
	// mapping of lists.
	PlaybookDenyMalformed Code = "playbook_deny_malformed"
	// PlaybookWithoutSteps (error): a playbook declares no steps.
	PlaybookWithoutSteps Code = "playbook_without_steps"
	// StepWithoutUsesOrAction (error): a step declares neither uses nor
	// action.
	StepWithoutUsesOrAction Code = "step_without_uses_or_action"
	// DuplicateStepID (error): two steps of a playbook share an id.
	DuplicateStepID Code = "duplicate_step_id"
	// StepDependsOnUnknown (error): a step depends on an undeclared step.
	StepDependsOnUnknown Code = "step_depends_on_unknown"
	// StepDependsOnCycle (error): the dependencies of the steps form a cycle.
	// The default dependency on the previous step counts.
	StepDependsOnCycle Code = "step_depends_on_cycle"
	// StepUsesUnknownUnit (error): the uses field of a step refers to an
	// undeclared unit.
	StepUsesUnknownUnit Code = "step_uses_unknown_unit"
	// StepUsesPlaybook (error): the uses field of a step refers to a playbook.
	StepUsesPlaybook Code = "step_uses_playbook"
	// StepUsesNeverEligible (error): the uses field of a step refers to a unit
	// whose kind can never be eligible: executable, service or an unknown kind.
	StepUsesNeverEligible Code = "step_uses_never_eligible"
	// StepUsesNotSkill (warning): the uses field of a step refers to a unit that
	// is not a skill.
	StepUsesNotSkill Code = "step_uses_not_skill"
	// StepSelfNullified (warning): every entry that the used unit allows on one
	// action_scope dimension is denied for the step.
	StepSelfNullified Code = "step_self_nullified"
	// EligiblePlaybookInlineStep (error): an eligible playbook has an inline
	// step.
	EligiblePlaybookInlineStep Code = "eligible_playbook_inline_step"
	// EligiblePlaybookIneligibleStep (error): an eligible playbook uses an
	// ineligible unit.
	EligiblePlaybookIneligibleStep Code = "eligible_playbook_ineligible_step"
	// PlaybookIneligibleStep (warning): an ineligible playbook uses an
	// ineligible unit.
	PlaybookIneligibleStep Code = "playbook_ineligible_step"
	// PlaybookInlineSteps (info): the playbook has inline steps. The message
	// gives the number.
	PlaybookInlineSteps Code = "playbook_inline_steps"
	// PlaybookScopeUnverified (info): the action_scope of a playbook cannot be
	// checked against its steps, because not every step uses a unit that
	// declares one.
	PlaybookScopeUnverified Code = "playbook_scope_unverified"
	// CharterWrongKind (error): a charter is set on a unit that is not of kind
	// knowledge.
	CharterWrongKind Code = "charter_wrong_kind"
	// CharterIncomplete (error): a charter is not a mapping, or lacks scope or
	// authority.
	CharterIncomplete Code = "charter_incomplete"
	// CharterNeverEmpty (error): the never list of a charter is absent or
	// empty.
	CharterNeverEmpty Code = "charter_never_empty"
	// CharterProposeNeverOverlap (error): an entry is under both propose and
	// never.
	CharterProposeNeverOverlap Code = "charter_propose_never_overlap"
	// DuplicateCharterRuleID (error): two rules of a charter share an id.
	DuplicateCharterRuleID Code = "duplicate_charter_rule_id"
	// CharterPersonaInText (warning): the persona of a charter appears word for
	// word in a rule or in the intent.
	CharterPersonaInText Code = "charter_persona_in_text"

	// Authority levels and grants (SPEC §3.13).

	// DuplicateTaskTypeID (error): two task types share an id.
	DuplicateTaskTypeID Code = "duplicate_task_type_id"
	// DuplicateAgentID (error): two agents share an id.
	DuplicateAgentID Code = "duplicate_agent_id"
	// AuthorityCeilingUndeclared (warning): the manifest declares an authority
	// scale, and a task type declares neither authority_level nor grant_ceiling.
	// The upstream project defines the code.
	AuthorityCeilingUndeclared Code = "authority_ceiling_undeclared"
	// GrantCeilingMandatorySourceMissing (error): a source in mandatory_sources
	// is not in sources.
	GrantCeilingMandatorySourceMissing Code = "grant_ceiling_mandatory_source_missing"
	// GrantSourceNotExactlyOne (error): a source does not declare exactly
	// one of authority_level, unit_ref, task_type_ref and agent_ref.
	GrantSourceNotExactlyOne Code = "grant_source_not_exactly_one"
	// GrantSourceUnknownRef (error): a source refers to an undeclared unit, task
	// type or agent.
	GrantSourceUnknownRef Code = "grant_source_unknown_ref"
	// GrantCeilingCycle (error): the grant_ceiling references form a cycle.
	GrantCeilingCycle Code = "grant_ceiling_cycle"

	// Delegation and compliance (SPEC §3.4, §3.5).

	// DelegationDepthExceedsRoot (error): the max_depth of a unit exceeds the
	// root max_depth. An unreadable root value counts as 0.
	DelegationDepthExceedsRoot Code = "delegation_depth_exceeds_root"
	// DelegationRelaxed (warning): a unit disables a delegation constraint that
	// the root enables. An unreadable root value counts as enabled.
	DelegationRelaxed Code = "delegation_relaxed"
	// ApprovalMechanismInvalid (error): approval_mechanism is not
	// oauth_consent, uma or custom.
	ApprovalMechanismInvalid Code = "approval_mechanism_invalid"
	// ComplianceSensitivityInvalid (error): compliance.sensitivity is not
	// one of the four sensitivity levels.
	ComplianceSensitivityInvalid Code = "compliance_sensitivity_invalid"

	// Federation, composition and serving (SPEC §3.6, §3.11, §3.12).

	// ManifestRefIDInvalid (error): a manifests entry has no id, or the id
	// contains characters outside lowercase letters, digits, dots and hyphens.
	ManifestRefIDInvalid Code = "manifest_ref_id_invalid"
	// ManifestRefIDDuplicate (error): two manifests entries share an id.
	ManifestRefIDDuplicate Code = "manifest_ref_id_duplicate"
	// ManifestRefURLInvalid (error): a manifests entry has no url, or the url
	// does not use HTTPS or cannot be parsed.
	ManifestRefURLInvalid Code = "manifest_ref_url_invalid"
	// ManifestRefSupersededCycle (error): the superseded_by references of the
	// manifests entries form a cycle.
	ManifestRefSupersededCycle Code = "manifest_ref_superseded_cycle"
	// UnknownManifestRef (warning): a reference contains a manifest id that the
	// manifests block does not declare.
	UnknownManifestRef Code = "unknown_manifest_ref"
	// PrivateAddress (warning): the host of a URL is a loopback, private or
	// link-local address.
	PrivateAddress Code = "private_address"
	// ContextEmpty (warning): the context list of a manifests entry is empty.
	ContextEmpty Code = "context_empty"
	// AgentIdentityIncomplete (warning): agent_identity is required without a
	// credential_hint, or issuer_hint is set and credential_hint is not oauth2.
	AgentIdentityIncomplete Code = "agent_identity_incomplete"
	// ExternalRelationshipLocal (warning): an external relationship sets neither
	// from_manifest nor to_manifest.
	ExternalRelationshipLocal Code = "external_relationship_local"
	// DuplicateIncludePrefix (warning): two includes use the same prefix.
	DuplicateIncludePrefix Code = "duplicate_include_prefix"
	// CompositionTargetUnknown (warning): an override or an exclude refers to a
	// unit that no include supplies.
	CompositionTargetUnknown Code = "composition_target_unknown"
	// ServingNotHTTPS (error): an entry of serving.manifest or serving.mcp
	// is not an HTTPS URL, or the value is not a list.
	ServingNotHTTPS Code = "serving_not_https"
)

// Codes of the file system rules. Package validate reports them only when
// it is given the directory of the manifest (Options.Root); with no
// directory none of them can appear.
const (
	// Unit paths (SPEC §4.3, §7, §14).

	// PathNotFound (warning): no file or directory exists at a unit path. The
	// manifest may describe a file that is not written yet (SPEC §4.3).
	PathNotFound Code = "path_not_found"
	// PathIsDirectory (warning): a unit path is a directory, the path has no
	// trailing slash and the unit declares no content_hash.
	PathIsDirectory Code = "path_is_directory"
	// PathNotDirectory (warning): a unit path ends in "/" and refers to a file.
	PathNotDirectory Code = "path_not_directory"
	// PathSymlink (warning): a unit path is, or passes through, a symbolic link
	// with a target inside the manifest directory. The link is followed.
	PathSymlink Code = "path_symlink"
	// PathSymlinkEscapesRoot (error): a unit path is, or passes through, a
	// symbolic link with a target outside the manifest directory. The content is
	// not read.
	PathSymlinkEscapesRoot Code = "path_symlink_escapes_root"
	// PathNotRegular (error): a unit path is neither a regular file nor a
	// directory, for example a named pipe or a device. It is never opened.
	PathNotRegular Code = "path_not_regular"
	// PathUnreadable (warning): a unit path exists but cannot be examined or
	// opened for reading, its directory cannot be listed, or it changed during
	// the check.
	PathUnreadable Code = "path_unreadable"
	// PathCaseMismatch (warning): a unit path differs from the name on disk only
	// in letter case. It resolves only on a case-insensitive file system.
	PathCaseMismatch Code = "path_case_mismatch"
	// PathNameMismatch (warning): the file system resolves a unit path to an
	// entry with another name, and the difference is not letter case: another
	// Unicode normalization form, or a short name.
	PathNameMismatch Code = "path_name_mismatch"
	// PathAmbiguous (warning): a unit path contains ".." after a symbolic link,
	// a file or a name that does not exist. The file system and lexical path
	// cleaning then resolve to different files, and so do two platforms. The
	// path is not examined further.
	PathAmbiguous Code = "path_ambiguous"
	// PathNotPortable (warning): a unit path contains a segment that is not a
	// valid file name on every platform: a reserved character, a reserved device
	// name, or a trailing dot or space. The path is not looked up in the file
	// system.
	PathNotPortable Code = "path_not_portable"
	// DuplicateUnitPath (warning): two units refer to the same file or
	// directory, by equal cleaned paths or by two paths to one file. The
	// diagnostic is on every unit after the first, in declaration order.
	DuplicateUnitPath Code = "duplicate_unit_path"
	// UnitNamesManifest (warning): a unit path refers to the manifest or its
	// signature envelope, and the unit declares no content_hash. The content is
	// never served, because the raw manifest contains the entries of every unit.
	UnitNamesManifest Code = "unit_names_manifest"

	// Content hashes (SPEC §4.21).

	// ContentHashMismatch (error): the digest of the content at a unit path
	// differs from the declared content_hash. The specification defines the
	// code.
	ContentHashMismatch Code = "content_hash_mismatch"
	// HashCoversManifest (error): the content of a unit with a declared
	// content_hash includes the manifest or its signature file. The hash would
	// cover itself and could never be stable.
	HashCoversManifest Code = "hash_covers_manifest"
	// ContentHashNotVerified (error): a declared content_hash was not compared
	// with the content: the path is not a readable file or directory, the value
	// is not a digest of the algorithm, or the content exceeds a limit for one
	// unit. The result does not depend on the limits of the run or on the
	// position of the unit in the manifest.
	ContentHashNotVerified Code = "content_hash_not_verified"
	// HashCoversVCSMetadata (warning): a directory unit with a declared
	// content_hash contains version control metadata (.git, .hg or .svn) at its
	// top level. A directory digest has no exclusions, so it changes with every
	// commit.
	HashCoversVCSMetadata Code = "hash_covers_vcs_metadata"

	// Hints (SPEC §4.10).

	// SizeBytesMismatch (warning): hints.size_bytes differs from the size of the
	// file at the unit path.
	SizeBytesMismatch Code = "size_bytes_mismatch"

	// The signature file beside the manifest (SPEC §3.2, §16.2a).

	// SignatureFileMissing (warning): the manifest declares a detached signature
	// envelope, and no signature file exists beside it.
	SignatureFileMissing Code = "signature_file_missing"
	// SignatureNotDeclared (warning): a signature file exists beside the
	// manifest, and the manifest does not declare
	// trust.content_integrity.signing with enabled true and method jws.
	SignatureNotDeclared Code = "signature_not_declared"
	// SignatureEnvelopeMalformed (error): the signature file is not a regular
	// file, exceeds the size limit or violates the strict parsing rules of SPEC
	// §16.2a. Every verifier assigns such a manifest the tier failed.
	SignatureEnvelopeMalformed Code = "signature_envelope_malformed"
	// SignatureKeyIDMismatch (warning): signing.key_id does not match the key_id
	// of any signature in the envelope.
	SignatureKeyIDMismatch Code = "signature_key_id_mismatch"

	// The run itself.

	// RootUnusable (error): the file system rules were requested and cannot run:
	// the root directory cannot be read, or the manifest path is not a relative
	// path inside it.
	RootUnusable Code = "root_unusable"
	// FileChecksSkipped (info): the file system rules did not cover every unit,
	// because a limit of the run was reached or the context ended. The commands
	// sync, accept and check also report the code when they could not read one
	// file: it exceeds the limit for one unit or is unreadable. The check
	// command also reports it for an included manifest that it could not read.
	// The message counts the skipped units and hashes. Units are checked in
	// declaration order, so a limit skips the last ones; a skipped check gives
	// no other diagnostic.
	FileChecksSkipped Code = "file_checks_skipped"
)

// Codes of the query package: the warnings of a query response that no
// other package reports. A response also carries UnitIDMissing,
// DuplicateUnitID, TemporalSupersededCycle and WrongType, with the meaning
// they have in validation. The codes of a refused request are not diagnostics; they
// are declared in the query package, on its Error type.
const (
	// FederationScopeLocal (warning): the request set federation_scope:
	// declared, and only the local manifest was queried (SPEC §15.8): the engine
	// does not support federation, or no declared manifest was usable. The
	// results do not include federated units.
	FederationScopeLocal Code = "federation_scope_local"
	// FederationScopePartial (warning): the request set federation_scope:
	// declared, and one or more declared manifests were not fetched, unreadable
	// or refused (SPEC §15.8, finding FD30). The results do not include their
	// units. The message lists the manifests with the reason. Superseded entries
	// and entries outside their validity window are not counted.
	FederationScopePartial Code = "federation_scope_partial"
	// ManifestNotForMatch (warning): a not_for entry of the manifest matches a
	// query term, so the whole manifest may be out of scope for the query. No
	// unit is demoted or excluded for it (SPEC §15.11).
	ManifestNotForMatch Code = "manifest_not_for_match"
	// NotForUnreadable (warning): the not_for value of a returned unit or of the
	// manifest, or one of its entries, cannot be read, so it is unknown whether
	// it matches the query terms. A unit with not_for_strict: true is excluded
	// instead.
	NotForUnreadable Code = "not_for_unreadable"
	// BudgetEstimateMissing (warning): a unit was returned under a token budget
	// at cost 0, because it declares no hints.token_estimate (SPEC §15.5) or an
	// unreadable one. The results may exceed the budget.
	BudgetEstimateMissing Code = "budget_estimate_missing"
	// ValidityUnreadable (warning): a unit was returned under
	// include_all_temporal, and its validity window cannot be read. Such a unit
	// is never active, so no other request returns it.
	ValidityUnreadable Code = "validity_unreadable"
	// IndexUnitUnknown (warning): the embedding index of the hybrid scorer
	// contains embeddings for units that are not in the manifest. They are
	// ignored.
	IndexUnitUnknown Code = "index_unit_unknown"
	// IndexVectorStale (warning): the intent, the triggers or the summary of
	// units changed after their embeddings were computed. The embeddings are
	// ignored, and the units are ranked by keyword search only.
	IndexVectorStale Code = "index_vector_stale"
	// IndexVectorDenied (warning): the embedding index contains embeddings of
	// units that the manifest now excludes from indexing, by a denial that
	// cannot be overridden or by an unreadable value. The embeddings are
	// ignored, and the units are ranked by keyword search only.
	IndexVectorDenied Code = "index_vector_denied"
	// QuestionHeldBack (warning): questions of an evaluation with the hybrid
	// scorer were not sent to the provider, because the manifest denies sending
	// a unit that a test case with the question names. They were evaluated with
	// keyword search only.
	QuestionHeldBack Code = "question_held_back"
)
