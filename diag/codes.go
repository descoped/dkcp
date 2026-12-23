package diag

// Codes of the document package: reasons a file is refused before any KCP
// rule is applied. All are errors.
const (
	// TooLarge: the file is larger than the size limit.
	TooLarge Code = "too_large"
	// NotUTF8: the file is not valid UTF-8 (SPEC §2).
	NotUTF8 Code = "not_utf8"
	// BOMPresent: the file starts with a byte order mark (SPEC §2).
	BOMPresent Code = "bom_present"
	// InvalidYAML: the file is not well-formed YAML (SPEC §7).
	InvalidYAML Code = "invalid_yaml"
	// EmptyDocument: the file holds no YAML document.
	EmptyDocument Code = "empty_document"
	// MultipleDocuments: the file holds more than one YAML document.
	MultipleDocuments Code = "multiple_documents"
	// UnsupportedTag: a node carries a tag outside the YAML 1.2 core schema,
	// such as !!python/object (SPEC §14.2).
	UnsupportedTag Code = "unsupported_tag"
	// DuplicateKey: a mapping has the same key twice.
	DuplicateKey Code = "duplicate_key"
	// NonScalarKey: a mapping key is a mapping or a sequence.
	NonScalarKey Code = "non_scalar_key"
	// MergeKey: a mapping uses the YAML 1.1 merge key "<<".
	MergeKey Code = "merge_key"
	// AliasCycle: an alias refers to a node that contains it.
	AliasCycle Code = "alias_cycle"
	// TooManyNodes: the document exceeds the node limit once its aliases are
	// expanded.
	TooManyNodes Code = "too_many_nodes"
	// TooDeep: the document nests deeper than the depth limit.
	TooDeep Code = "too_deep"
	// ExpandedTooLarge: the document holds more scalar text than the limit
	// once its aliases are expanded.
	ExpandedTooLarge Code = "expanded_too_large"
	// UnsupportedLineBreak: the file contains NEL (U+0085), LS (U+2028) or
	// PS (U+2029). YAML 1.1 reads them as line breaks and YAML 1.2 does not,
	// so loaders of the two versions would read different documents.
	UnsupportedLineBreak Code = "unsupported_line_break"
	// YAMLVersionUnsupported: the file has a %YAML directive that names a
	// version other than 1.2. A manifest is YAML 1.2 (SPEC §2); a file that
	// declares 1.1 asks to be read by other rules, and no later version
	// exists to read it by.
	YAMLVersionUnsupported Code = "yaml_version_unsupported"
	// TagDirectiveUnsupported: the file has a %TAG directive. Its only use
	// is to shorten tags outside the YAML 1.2 core schema, which are refused
	// themselves (UnsupportedTag).
	TagDirectiveUnsupported Code = "tag_directive_unsupported"
)

// Codes of the manifest package: findings made while the typed model is
// built from the document.
const (
	// RootNotMapping (error): the top level of the file is not a mapping.
	RootNotMapping Code = "root_not_mapping"
	// WrongType (warning): a field has a value of the wrong type, such as
	// "yes" in a boolean field. The field is treated as not declared
	// (SPEC §2.1, applied to every type).
	WrongType Code = "wrong_type"
	// NearMissField (warning): an unknown field name is one or two edits
	// from a known one and is probably a misspelling. The field is ignored.
	NearMissField Code = "near_miss_field"
	// PathAbsolute (error): a path starts with "/".
	PathAbsolute Code = "path_absolute"
	// PathEscapesRoot (error): a path leaves the directory of the manifest
	// through ".." (SPEC §14).
	PathEscapesRoot Code = "path_escapes_root"
	// PathBackslash (error): a path contains a backslash.
	PathBackslash Code = "path_backslash"
	// PathHasScheme (error): a path starts with a URI scheme or a drive
	// letter.
	PathHasScheme Code = "path_has_scheme"
	// PathPercentEncoded: a path writes a separator or a dot segment with
	// percent-encoding: %2F, %5C, or a segment that decodes to "." or "..".
	PathPercentEncoded Code = "path_percent_encoded"
	// PathControlCharacter (error): a path contains a control character.
	PathControlCharacter Code = "path_control_character"
	// TooManyUnits (error): the manifest declares more units than the
	// ceiling of this library. The file is refused.
	TooManyUnits Code = "too_many_units"
	// DiagnosticsTruncated (info): there were more diagnostics than the
	// limit, and the rest are not listed. The verdict is not affected: when
	// any diagnostic is an error, an error is among those listed. The
	// validate package reports it too.
	DiagnosticsTruncated Code = "diagnostics_truncated"
)

// Codes of the validate package. The severity given is the default; a rule
// marked "strict" becomes an error when the caller asks for strict
// validation.
const (
	// The root (SPEC §3.1, §6).

	// ProjectMissing (error): project is absent, not text, or holds nothing
	// but white space.
	ProjectMissing Code = "project_missing"
	// UnitsMissing (error): units is absent or is not a list.
	UnitsMissing Code = "units_missing"
	// UnitsEmpty (error): units is an empty list.
	UnitsEmpty Code = "units_empty"
	// KCPVersionMissing (warning): kcp_version is not declared.
	KCPVersionMissing Code = "kcp_version_missing"
	// KCPVersionUnknown (warning): kcp_version is not a version this
	// library knows. The manifest is still processed (SPEC §6.1).
	KCPVersionUnknown Code = "kcp_version_unknown"
	// VersionNotSemver (warning): version is not a Semantic Versioning
	// version.
	VersionNotSemver Code = "version_not_semver"
	// InvalidDate (warning): a date or datetime field does not hold one.
	InvalidDate Code = "invalid_date"

	// Units (SPEC §4).

	// UnitIDMissing (error): a unit has no id, or one that holds nothing but
	// white space. The same goes for its path and its intent.
	UnitIDMissing Code = "unit_id_missing"
	// UnitPathMissing (error): a unit has no path.
	UnitPathMissing Code = "unit_path_missing"
	// UnitIntentMissing (error): a unit has no intent.
	UnitIntentMissing Code = "unit_intent_missing"
	// UnitAudienceMissing (error): a unit has no audience list.
	UnitAudienceMissing Code = "unit_audience_missing"
	// UnitAudienceEmpty (warning): the audience list of a unit is empty.
	UnitAudienceEmpty Code = "unit_audience_empty"
	// UnitScopeInvalid (error): scope is written and is not global, project
	// or module.
	UnitScopeInvalid Code = "unit_scope_invalid"
	// UnitScopeDefaulted (info): a unit declares no scope; global applies.
	UnitScopeDefaulted Code = "unit_scope_defaulted"
	// UnitIDPattern (warning, strict): an id has characters outside
	// lowercase letters, digits, dots and hyphens.
	UnitIDPattern Code = "unit_id_pattern"
	// DuplicateUnitID (warning, strict): two units share an id. The first
	// wins.
	DuplicateUnitID Code = "duplicate_unit_id"
	// AliasPattern (warning, strict): an alias does not match its pattern.
	AliasPattern Code = "alias_pattern"
	// AliasCollision (warning, strict): an alias equals a unit id or an
	// alias declared earlier.
	AliasCollision Code = "alias_collision"
	// TooManyAliases (warning): a unit declares more than 100 aliases.
	TooManyAliases Code = "too_many_aliases"
	// TriggerTooLong (warning, strict): a trigger is longer than 60 Unicode
	// code points. A consumer cuts it.
	TriggerTooLong Code = "trigger_too_long"
	// TooManyTriggers (warning, strict): a unit declares more than 20
	// triggers. A consumer reads the first 20 that are not empty and not
	// repeated.
	TooManyTriggers Code = "too_many_triggers"
	// TriggerEmpty (warning): a trigger holds nothing but white space (the
	// Unicode White_Space property, so U+00A0 and U+3000 count). A consumer
	// leaves it out.
	TriggerEmpty Code = "trigger_empty"
	// TriggerDuplicate (warning): a trigger equals an earlier trigger of the
	// same unit in the normal form a query term is matched in, so without
	// regard to letter case and to the Unicode normalization form
	// (manifest.TriggerKey). A consumer reads the first.
	TriggerDuplicate Code = "trigger_duplicate"
	// NotForStrictWithoutNotFor (warning): not_for_strict is set on a unit
	// with no not_for entries.
	NotForStrictWithoutNotFor Code = "not_for_strict_without_not_for"
	// DeprecatedWithoutSuccessor (warning): a unit is deprecated and no unit
	// supersedes it.
	DeprecatedWithoutSuccessor Code = "deprecated_without_successor"
	// ContentHashMalformed (error): a hash is not a mapping of algorithm and
	// a hexadecimal value.
	ContentHashMalformed Code = "content_hash_malformed"
	// ContentHashAlgorithm (error): a hash names an algorithm other than
	// sha256, sha384 or sha512.
	ContentHashAlgorithm Code = "content_hash_algorithm"
	// ContentHashLength (warning): a digest has the wrong number of digits
	// for its algorithm.
	ContentHashLength Code = "content_hash_length"
	// SummaryUnitMissing (warning): summary_available is true and no
	// summary_unit is named.
	SummaryUnitMissing Code = "summary_unit_missing"
	// SummaryNotAnnounced (warning): summary_of names a unit that does not
	// declare summary_available.
	SummaryNotAnnounced Code = "summary_not_announced"
	// ChunkIndexOutOfRange (warning): chunk_index is greater than
	// total_chunks.
	ChunkIndexOutOfRange Code = "chunk_index_out_of_range"
	// NegativeValue (warning): a count or a limit is below its minimum.
	NegativeValue Code = "negative_value"
	// RequiredFieldMissing (warning): a field that is required inside an
	// optional block is absent or holds nothing but white space. The entry cannot be used; the manifest
	// stays valid.
	RequiredFieldMissing Code = "required_field_missing"
	// HTTPSRequired (warning): a URL that must use HTTPS does not.
	HTTPSRequired Code = "https_required"

	// Unknown values of a vocabulary (all warnings).

	// UnknownKind: an unknown kind. The unit is never load-eligible.
	UnknownKind Code = "unknown_kind"
	// UnknownAudience: an unknown audience value.
	UnknownAudience Code = "unknown_audience"
	// UnknownFormat: an unknown format.
	UnknownFormat Code = "unknown_format"
	// UnknownUpdateFrequency: an unknown update_frequency.
	UnknownUpdateFrequency Code = "unknown_update_frequency"
	// UnknownIndexingMode: an unknown indexing shorthand.
	UnknownIndexingMode Code = "unknown_indexing_mode"
	// UnknownAccess: an unknown access level. A consumer treats it as
	// restricted.
	UnknownAccess Code = "unknown_access"
	// UnknownSensitivity: an unknown sensitivity on a unit or in a
	// visibility block.
	UnknownSensitivity Code = "unknown_sensitivity"
	// UnknownHintValue: an unknown value in a hints field.
	UnknownHintValue Code = "unknown_hint_value"
	// UnknownContentStructureValue: an unknown value in content_structure.
	UnknownContentStructureValue Code = "unknown_content_structure_value"
	// UnknownRelationshipType: an unknown relationship type. The
	// relationship is ignored.
	UnknownRelationshipType Code = "unknown_relationship_type"
	// UnknownAuthorityValue: an authority action with a value other than
	// initiative, requires_approval or denied. A consumer treats it as
	// denied.
	UnknownAuthorityValue Code = "unknown_authority_value"
	// UnknownAuthorityLevel: an authority_level that is not in the scale.
	UnknownAuthorityLevel Code = "unknown_authority_level"
	// UnknownVerificationStatus: an unknown discovery.verification_status.
	UnknownVerificationStatus Code = "unknown_verification_status"
	// UnknownDiscoverySource: an unknown discovery.source.
	UnknownDiscoverySource Code = "unknown_discovery_source"
	// UnknownStepValue: an unknown on_failure or escalation value in a
	// playbook step.
	UnknownStepValue Code = "unknown_step_value"
	// UnknownValue: an unknown value in any other closed vocabulary.
	UnknownValue Code = "unknown_value"

	// References between units (SPEC §4.7, §4.10, §5).

	// DanglingDependsOn (warning): depends_on names no declared unit. The
	// entry is ignored.
	DanglingDependsOn Code = "dangling_depends_on"
	// DependsOnCycle (info): a depends_on entry closes a cycle and is
	// dropped.
	DependsOnCycle Code = "depends_on_cycle"
	// DanglingRelationship (warning): a relationship names no declared unit.
	DanglingRelationship Code = "dangling_relationship"
	// DanglingReference (warning): another reference to a unit
	// (summary_unit, chunk_of, superseded_by, contradicted_by,
	// recommended_entry_point) names no declared unit.
	DanglingReference Code = "dangling_reference"

	// Temporal validity (SPEC §4.22).

	// TemporalSupersededCycle (error): a superseded_by chain leads back to
	// its start.
	TemporalSupersededCycle Code = "temporal_superseded_cycle"
	// TemporalWindowEmpty (warning): valid_until is earlier than valid_from.
	TemporalWindowEmpty Code = "temporal_window_empty"
	// TemporalExpired (warning): valid_until is in the past and no
	// superseded_by is set. Reported only when the caller gives the time.
	TemporalExpired Code = "temporal_expired"
	// TemporalExpiryNotChecked (info): the rule for temporal_expired did
	// not run because the caller gave no evaluation time, or one outside
	// the years 0000 to 9999, and the manifest has a valid_until the rule
	// would have judged.
	TemporalExpiryNotChecked Code = "temporal_expiry_not_checked"

	// Discovery (SPEC §4.18).

	// RumoredConfidenceCeiling (error): a rumored unit does not declare a
	// confidence below 0.5. The code is upstream's, hyphens included.
	RumoredConfidenceCeiling Code = "rumored-confidence-ceiling"
	// ConfidenceOutsideBand (warning): the confidence does not fit the
	// verification_status.
	ConfidenceOutsideBand Code = "confidence_outside_band"
	// ConfidenceOutOfRange (warning): a confidence is outside 0.0 to 1.0.
	ConfidenceOutOfRange Code = "confidence_out_of_range"
	// VerifiedWithoutVerifiedBy (warning): a verified unit does not say who
	// verified it.
	VerifiedWithoutVerifiedBy Code = "verified_without_verified_by"
	// VerifiedAtUnexpected (warning): verified_at is set on a unit that is
	// not verified.
	VerifiedAtUnexpected Code = "verified_at_unexpected"

	// Access, visibility and authority (SPEC §4.11, §4.16, §4.17).

	// AuthScopeWithoutRestricted (warning): auth_scope on a unit whose
	// access is not restricted.
	AuthScopeWithoutRestricted Code = "auth_scope_without_restricted"
	// AuthBlockMissing (warning): units need authentication and the
	// manifest declares no auth block.
	AuthBlockMissing Code = "auth_block_missing"
	// AuthOnlyNone (warning): units need authentication and the only auth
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

	// LoadEligibleWrongKind (error): load_eligible on a unit that is not a
	// skill or a playbook.
	LoadEligibleWrongKind Code = "load_eligible_wrong_kind"
	// EligibleSkillWithoutActionScope (error): an eligible skill declares no
	// action_scope.
	EligibleSkillWithoutActionScope Code = "eligible_skill_without_action_scope"
	// DenyEmpty (warning): an action_scope.deny block forbids nothing.
	DenyEmpty Code = "deny_empty"
	// DenyOverlapsAllow (warning): a token is both allowed and denied.
	DenyOverlapsAllow Code = "deny_overlaps_allow"
	// ListEntryMalformed (error): an entry of a list is not of the type the
	// list holds, in a list where an empty entry is already an error or
	// where a missing entry would widen what is allowed: units, steps,
	// manifests, the sources and mandatory_sources of a grant_ceiling, and
	// the never list of a charter.
	ListEntryMalformed Code = "list_entry_malformed"
	// DenyMalformed (error): the deny block of an action_scope on a unit
	// that is not a playbook is not a mapping of lists of text. A deny that
	// cannot be read in full would forbid less than its author wrote.
	DenyMalformed Code = "deny_malformed"
	// LintBudgetExceeded (info): the step_self_nullified lint stopped
	// before it had judged every step, because the comparisons it needs
	// grew out of proportion to the manifest.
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
	// StepDependsOnUnknown (error): a step depends on a step that does not
	// exist.
	StepDependsOnUnknown Code = "step_depends_on_unknown"
	// StepDependsOnCycle (error): the depends_on of the steps form a cycle.
	StepDependsOnCycle Code = "step_depends_on_cycle"
	// StepUsesUnknownUnit (error): uses names no declared unit.
	StepUsesUnknownUnit Code = "step_uses_unknown_unit"
	// StepUsesPlaybook (error): uses names a playbook.
	StepUsesPlaybook Code = "step_uses_playbook"
	// StepUsesNeverEligible (error): uses names a unit whose kind can never
	// be eligible: executable, service or an unknown kind.
	StepUsesNeverEligible Code = "step_uses_never_eligible"
	// StepUsesNotSkill (warning): uses names a unit that is not a skill.
	StepUsesNotSkill Code = "step_uses_not_skill"
	// StepSelfNullified (warning): everything the used unit allows on one
	// dimension is denied for the step.
	StepSelfNullified Code = "step_self_nullified"
	// EligiblePlaybookInlineStep (error): an eligible playbook has an inline
	// step.
	EligiblePlaybookInlineStep Code = "eligible_playbook_inline_step"
	// EligiblePlaybookIneligibleStep (error): an eligible playbook uses a
	// unit that is not eligible.
	EligiblePlaybookIneligibleStep Code = "eligible_playbook_ineligible_step"
	// PlaybookIneligibleStep (warning): a playbook that is not eligible uses
	// a unit that is not eligible.
	PlaybookIneligibleStep Code = "playbook_ineligible_step"
	// PlaybookInlineSteps (info): the number of inline steps of a playbook.
	PlaybookInlineSteps Code = "playbook_inline_steps"
	// PlaybookScopeUnverified (info): the declared action_scope of a
	// playbook cannot be checked against its steps.
	PlaybookScopeUnverified Code = "playbook_scope_unverified"
	// CharterWrongKind (error): a charter on a unit that is not of kind
	// knowledge.
	CharterWrongKind Code = "charter_wrong_kind"
	// CharterIncomplete (error): a charter lacks scope or authority.
	CharterIncomplete Code = "charter_incomplete"
	// CharterNeverEmpty (error): the never list of a charter is absent or
	// empty.
	CharterNeverEmpty Code = "charter_never_empty"
	// CharterProposeNeverOverlap (error): an entry is under both propose and
	// never.
	CharterProposeNeverOverlap Code = "charter_propose_never_overlap"
	// DuplicateCharterRuleID (error): two rules of a charter share an id.
	DuplicateCharterRuleID Code = "duplicate_charter_rule_id"
	// CharterPersonaInText (warning): the persona appears in a rule or in
	// the intent.
	CharterPersonaInText Code = "charter_persona_in_text"

	// Authority levels and grants (SPEC §3.13).

	// DuplicateTaskTypeID (error): two task types share an id.
	DuplicateTaskTypeID Code = "duplicate_task_type_id"
	// DuplicateAgentID (error): two agents share an id.
	DuplicateAgentID Code = "duplicate_agent_id"
	// AuthorityCeilingUndeclared (warning): the manifest declares an
	// authority scale and a task type declares no ceiling. The code is
	// upstream's.
	AuthorityCeilingUndeclared Code = "authority_ceiling_undeclared"
	// GrantCeilingMandatorySourceMissing (error): a mandatory source is not
	// among the sources.
	GrantCeilingMandatorySourceMissing Code = "grant_ceiling_mandatory_source_missing"
	// GrantSourceNotExactlyOne (error): a source does not declare exactly
	// one of authority_level, unit_ref, task_type_ref and agent_ref.
	GrantSourceNotExactlyOne Code = "grant_source_not_exactly_one"
	// GrantSourceUnknownRef (error): a source refers to a unit, task type or
	// agent that does not exist.
	GrantSourceUnknownRef Code = "grant_source_unknown_ref"
	// GrantCeilingCycle (error): the grant_ceiling references form a cycle.
	GrantCeilingCycle Code = "grant_ceiling_cycle"

	// Delegation and compliance (SPEC §3.4, §3.5).

	// DelegationDepthExceedsRoot (error): a unit max_depth is greater than
	// the root max_depth.
	DelegationDepthExceedsRoot Code = "delegation_depth_exceeds_root"
	// DelegationRelaxed (warning): a unit switches off a delegation
	// constraint the root switches on.
	DelegationRelaxed Code = "delegation_relaxed"
	// ApprovalMechanismInvalid (error): approval_mechanism is not
	// oauth_consent, uma or custom.
	ApprovalMechanismInvalid Code = "approval_mechanism_invalid"
	// ComplianceSensitivityInvalid (error): compliance.sensitivity is not
	// one of the four sensitivity levels.
	ComplianceSensitivityInvalid Code = "compliance_sensitivity_invalid"

	// Federation, composition and serving (SPEC §3.6, §3.11, §3.12).

	// ManifestRefIDInvalid (error): a manifests entry has no id, or one
	// outside the pattern.
	ManifestRefIDInvalid Code = "manifest_ref_id_invalid"
	// ManifestRefIDDuplicate (error): two manifests entries share an id.
	ManifestRefIDDuplicate Code = "manifest_ref_id_duplicate"
	// ManifestRefURLInvalid (error): a manifests entry has no url, or one
	// that is not HTTPS.
	ManifestRefURLInvalid Code = "manifest_ref_url_invalid"
	// ManifestRefSupersededCycle (error): the superseded_by chain of the
	// manifests entries leads back to its start.
	ManifestRefSupersededCycle Code = "manifest_ref_superseded_cycle"
	// UnknownManifestRef (warning): a reference names a manifest id that the
	// manifests block does not declare.
	UnknownManifestRef Code = "unknown_manifest_ref"
	// PrivateAddress (warning): a URL names a loopback, private or
	// link-local address.
	PrivateAddress Code = "private_address"
	// ContextEmpty (warning): a manifests entry has an empty context list.
	ContextEmpty Code = "context_empty"
	// AgentIdentityIncomplete (warning): agent_identity is required without
	// a credential_hint, or has an issuer_hint that does not apply.
	AgentIdentityIncomplete Code = "agent_identity_incomplete"
	// ExternalRelationshipLocal (warning): an external relationship names no
	// other manifest.
	ExternalRelationshipLocal Code = "external_relationship_local"
	// DuplicateIncludePrefix (warning): two includes use the same prefix.
	DuplicateIncludePrefix Code = "duplicate_include_prefix"
	// CompositionTargetUnknown (warning): an override or an exclude names a
	// unit that no include supplies.
	CompositionTargetUnknown Code = "composition_target_unknown"
	// ServingNotHTTPS (error): an entry of serving.manifest or serving.mcp
	// is not an HTTPS URL.
	ServingNotHTTPS Code = "serving_not_https"
)

// Codes of the file system rules. Package validate reports them only when
// it is given the directory of the manifest (Options.Root); with no
// directory none of them can appear.
const (
	// Unit paths (SPEC §4.3, §7, §14).

	// PathNotFound (warning): nothing exists at a unit path. The manifest
	// may describe a file that is not written yet (SPEC §4.3).
	PathNotFound Code = "path_not_found"
	// PathIsDirectory (warning): a unit path names a directory, and the
	// unit says nowhere that a directory is meant: the path has no
	// trailing slash and no content_hash is declared.
	PathIsDirectory Code = "path_is_directory"
	// PathNotDirectory (warning): a unit path ends in "/" and names a
	// file.
	PathNotDirectory Code = "path_not_directory"
	// PathSymlink (warning): a unit path is, or passes through, a symbolic
	// link that stays inside the directory of the manifest. The link is
	// followed.
	PathSymlink Code = "path_symlink"
	// PathSymlinkEscapesRoot (error): a unit path is, or passes through, a
	// symbolic link that leaves the directory of the manifest. Nothing is
	// read through it.
	PathSymlinkEscapesRoot Code = "path_symlink_escapes_root"
	// PathNotRegular (error): a unit path names something that is neither
	// a regular file nor a directory, such as a named pipe or a device.
	// It is never opened.
	PathNotRegular Code = "path_not_regular"
	// PathUnreadable (warning): a unit path exists and cannot be examined
	// or opened for reading, its directory cannot be listed, or it changed
	// while it was examined.
	PathUnreadable Code = "path_unreadable"
	// PathCaseMismatch (warning): a unit path differs from the name on
	// disk only in letter case. It resolves on a file system that ignores
	// case and names nothing on one that does not.
	PathCaseMismatch Code = "path_case_mismatch"
	// PathNameMismatch (warning): the file system finds a unit path under
	// a name that is not the one written, and the difference is not letter
	// case: another Unicode normal form, or a short name.
	PathNameMismatch Code = "path_name_mismatch"
	// PathAmbiguous (warning): a unit path goes up ("..") from a symbolic
	// link, a file or a name that does not exist. The file system and a
	// reader that removes ".." as text then name different files, and so do
	// two platforms. The path is not examined further.
	PathAmbiguous Code = "path_ambiguous"
	// PathNotPortable (warning): a unit path has a segment that is not a
	// file name on every platform: a reserved character, a reserved device
	// name, or a trailing dot or space. The file system is not consulted
	// for it.
	PathNotPortable Code = "path_not_portable"
	// DuplicateUnitPath (warning): two units name the same file or
	// directory, by the same path once cleaned or by two paths to one
	// file. It is reported on every unit after the first, in the order
	// the manifest declares them.
	DuplicateUnitPath Code = "duplicate_unit_path"

	// Content hashes (SPEC §4.21).

	// ContentHashMismatch (error): the content at a unit path does not
	// have the declared digest. The word is the specification's.
	ContentHashMismatch Code = "content_hash_mismatch"
	// HashCoversManifest (error): the content of a unit with a declared
	// hash includes the manifest or its signature file, so the hash would
	// have to cover itself and can never be stable.
	HashCoversManifest Code = "hash_covers_manifest"
	// ContentHashNotVerified (error): a declared hash could not be
	// compared with the content: the path names no readable file or
	// directory, the value is not a digest of the algorithm, or the
	// content is beyond a limit for one unit. It is a fact about the unit
	// and does not depend on the limits of the run or on where the unit
	// stands in the manifest.
	ContentHashNotVerified Code = "content_hash_not_verified"
	// HashCoversVCSMetadata (warning): a directory unit with a declared
	// hash holds version control metadata (.git, .hg or .svn) at its top
	// level. A directory digest has no exclusions, so it changes with
	// every commit.
	HashCoversVCSMetadata Code = "hash_covers_vcs_metadata"

	// Hints (SPEC §4.10).

	// SizeBytesMismatch (warning): hints.size_bytes is not the size of the
	// file at the unit path.
	SizeBytesMismatch Code = "size_bytes_mismatch"

	// The signature file beside the manifest (SPEC §3.2, §16.2a).

	// SignatureFileMissing (warning): the manifest declares that it is
	// signed with the detached envelope, and no signature file is beside
	// it.
	SignatureFileMissing Code = "signature_file_missing"
	// SignatureNotDeclared (warning): a signature file is beside the
	// manifest, and the manifest does not declare
	// trust.content_integrity.signing with enabled true and method jws.
	SignatureNotDeclared Code = "signature_not_declared"
	// SignatureEnvelopeMalformed (error): the signature file is not a
	// regular file within the size limit that parses under the strict
	// rules of SPEC §16.2a. Every verifier gives such a manifest the tier
	// failed.
	SignatureEnvelopeMalformed Code = "signature_envelope_malformed"
	// SignatureKeyIDMismatch (warning): signing.key_id names a key that
	// no signature of the envelope carries.
	SignatureKeyIDMismatch Code = "signature_key_id_mismatch"

	// The run itself.

	// RootUnusable (error): the file system rules were asked for and could
	// not run: the root directory cannot be read, or the manifest path is
	// not a relative path inside it.
	RootUnusable Code = "root_unusable"
	// FileChecksSkipped (info): the file system rules stopped before they
	// had checked everything, because a limit of the run was reached or
	// the context ended. The message counts the units and the hashes that
	// were not checked. Units are checked in the order the manifest
	// declares them, so which ones a spent limit leaves out depends on
	// that order; a check that was skipped gives no other diagnostic.
	FileChecksSkipped Code = "file_checks_skipped"
)

// Codes of the query package: the warnings of a query response that no
// other package reports. A response also carries UnitIDMissing,
// DuplicateUnitID and TemporalSupersededCycle, with the meaning they have
// in validation. The codes of a refused request are not diagnostics; they
// are declared in the query package, on its Error type.
const (
	// FederationScopeLocal (warning): the request asked for
	// federation_scope: declared and was answered from the local manifest
	// only, because the engine that answered does not follow federation
	// (SPEC §15.8). The caller is told, so that an answer without the
	// federated units is not taken for the whole answer.
	FederationScopeLocal Code = "federation_scope_local"
	// ManifestNotForMatch (warning): an entry of the manifest's own not_for
	// matches a term of the request. The whole manifest may be the wrong
	// place to search; no unit is demoted or left out for it (SPEC §15.11).
	ManifestNotForMatch Code = "manifest_not_for_match"
)

// Codes of the compose package: findings made while the includes, overrides
// and excludes of a manifest are resolved (SPEC §3.11). An override or an
// exclude that names no unit is reported with composition_target_unknown,
// and a source that is not a usable reference with one of the path codes.
const (
	// CompositionCycle (error): the includes lead back to a manifest that is
	// being resolved (SPEC §3.11).
	CompositionCycle Code = "composition_cycle"
	// CompositionTooDeep (error): a chain of includes is longer than the
	// depth limit.
	CompositionTooDeep Code = "composition_too_deep"
	// CompositionTooManyIncludes (error): the manifests of the composition
	// declare more include entries than the limit.
	CompositionTooManyIncludes Code = "composition_too_many_includes"
	// CompositionTooManyUnits (error): resolving the composition handles
	// more units than the limit.
	CompositionTooManyUnits Code = "composition_too_many_units"
	// CompositionTooManyReferences (error): resolving the composition
	// handles more relationships and references between units than the
	// limit.
	CompositionTooManyReferences Code = "composition_too_many_references"
	// CompositionTooLarge (error): the manifests read are together larger
	// than the limit.
	CompositionTooLarge Code = "composition_too_large"
	// CompositionCancelled (error): the context of the run was cancelled.
	CompositionCancelled Code = "composition_cancelled"
	// CompositionRemoteUnsupported (error): a source is a URL and the loader
	// does not fetch remote manifests.
	CompositionRemoteUnsupported Code = "composition_remote_unsupported"
	// CompositionSourceNotFound (error): nothing exists at the source.
	CompositionSourceNotFound Code = "composition_source_not_found"
	// CompositionSourceUnreadable (error): the source exists and cannot be
	// read, or is not a regular file.
	CompositionSourceUnreadable Code = "composition_source_unreadable"
	// CompositionSourceInvalid (error): the bytes of a source cannot be read
	// as a manifest.
	CompositionSourceInvalid Code = "composition_source_invalid"
	// CompositionEntryMalformed (error): an include has no source, an
	// override or an exclude has no id, or an entry of one of the three
	// lists has the wrong type.
	CompositionEntryMalformed Code = "composition_entry_malformed"
	// CompositionPrefixInvalid (error): the "as" prefix of an include is
	// empty, is not text, is longer than 64 characters, or contains a
	// character outside lowercase letters, digits, dots and hyphens.
	CompositionPrefixInvalid Code = "composition_prefix_invalid"
	// CompositionIntegrityFailed (error): a declared pin of an include does
	// not match the bytes read, or cannot be read (SPEC §3.11, "failed").
	CompositionIntegrityFailed Code = "composition_integrity_failed"
	// CompositionIncludeUnverified (info): an include declares no pin
	// (SPEC §3.11, "unverified").
	CompositionIncludeUnverified Code = "composition_include_unverified"
	// CompositionSignerNotChecked (warning): an include declares
	// expected_signer and no signer check is configured; the include stays
	// unverified.
	CompositionSignerNotChecked Code = "composition_signer_not_checked"
	// CompositionIDCollision (warning): two includes supply a unit with the
	// same id; the later include wins (SPEC §3.11).
	CompositionIDCollision Code = "composition_id_collision"
	// CompositionLocalReplaces (info): a unit of the composing manifest has
	// the id of an included unit and replaces it (SPEC §3.11).
	CompositionLocalReplaces Code = "composition_local_replaces"
	// CompositionOverrideWidens (warning): an override makes a field that
	// limits more permissive than the included unit declared it, or
	// replaces a bound of the unit whose values have no order to compare
	// (action_scope, authority_level, charter, steps, visibility, auth,
	// auth_scope, requires_capabilities).
	CompositionOverrideWidens Code = "composition_override_widens"
	// CompositionExcludeReferenced (warning): an excluded unit is still
	// named by a unit or a relationship of the composed manifest.
	CompositionExcludeReferenced Code = "composition_exclude_referenced"
	// CompositionAttestationLost (error): an included manifest requires
	// attestation for its restricted units and the composing manifest does
	// not, or accepts an attester the included manifest does not; the
	// requirement has no place on a unit.
	CompositionAttestationLost Code = "composition_attestation_lost"
	// CompositionRootNotCarried (warning): an included manifest declares a
	// root block that binds an agent, or relates its units to other
	// manifests, and has no place on a unit; the composed manifest does not
	// carry it.
	CompositionRootNotCarried Code = "composition_root_not_carried"
	// CompositionExternalDropped (warning): units of an included manifest
	// declare external_depends_on; the manifests block it refers to is not
	// carried, so the entries are dropped.
	CompositionExternalDropped Code = "composition_external_dropped"
)
