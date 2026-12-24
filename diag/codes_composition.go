package diag

// Codes of the compose package: findings made while the includes, overrides
// and excludes of a manifest are resolved (SPEC §3.11). An override or an
// exclude that names no unit is reported with composition_target_unknown,
// and a source that is not a usable reference with one of the path codes.
const (
	// CompositionCycle (error): the includes form a cycle (SPEC §3.11).
	CompositionCycle Code = "composition_cycle"
	// CompositionTooDeep (error): the include depth exceeds the limit (default
	// 5).
	CompositionTooDeep Code = "composition_too_deep"
	// CompositionTooManyIncludes (error): the manifests of the composition
	// declare more include entries than the limit (default 50).
	CompositionTooManyIncludes Code = "composition_too_many_includes"
	// CompositionTooManyUnits (error): the number of units processed for the
	// composition exceeds the limit (default 100,000).
	CompositionTooManyUnits Code = "composition_too_many_units"
	// CompositionTooManyReferences (error): the number of relationships, unit
	// references and aliases processed for the composition exceeds the limit
	// (default 1,000,000).
	CompositionTooManyReferences Code = "composition_too_many_references"
	// CompositionTooLarge (error): the total size of the manifests exceeds the
	// limit (default 16 MiB).
	CompositionTooLarge Code = "composition_too_large"
	// CompositionCancelled (error): the context of the run was cancelled.
	CompositionCancelled Code = "composition_cancelled"
	// CompositionRemoteUnsupported (error): a source is a URL and the loader
	// does not fetch remote manifests.
	CompositionRemoteUnsupported Code = "composition_remote_unsupported"
	// CompositionSourceNotFound (error): no file exists at the source path.
	CompositionSourceNotFound Code = "composition_source_not_found"
	// CompositionSourceUnreadable (error): the source exists and cannot be
	// read, or is not a regular file.
	CompositionSourceUnreadable Code = "composition_source_unreadable"
	// CompositionSourceInvalid (error): a source cannot be parsed as a manifest,
	// or an included file has no project, or neither units nor includes (SPEC
	// §7).
	CompositionSourceInvalid Code = "composition_source_invalid"
	// CompositionEntryMalformed (error): an include has no source, an override
	// or an exclude has no id, an entry of units, includes, overrides or
	// excludes has the wrong type, or an override sets a limiting field to a
	// value that cannot be read in full.
	CompositionEntryMalformed Code = "composition_entry_malformed"
	// CompositionPrefixInvalid (error): the "as" prefix of an include is not a
	// string of 1 to 64 lowercase letters, digits, dots and hyphens.
	CompositionPrefixInvalid Code = "composition_prefix_invalid"
	// CompositionPrefixConflict (error): two manifests use the same prefix,
	// through equal "as" values on two includes or through an include without a
	// prefix that uses the prefix itself. A reference in one of them could
	// resolve to a unit of the other.
	CompositionPrefixConflict Code = "composition_prefix_conflict"
	// CompositionIDInvalid (error): a manifest of the composition declares a
	// unit id with a colon, the separator between prefix and id, and the unit
	// does not replace a unit that an include of the same manifest supplies.
	CompositionIDInvalid Code = "composition_id_invalid"
	// CompositionIntegrityFailed (error): a declared pin of an include does not
	// match the bytes read, or the pin cannot be read (SPEC §3.11, "failed").
	CompositionIntegrityFailed Code = "composition_integrity_failed"
	// CompositionIncludeUnverified (info): an include declares no pin
	// (SPEC §3.11, "unverified").
	CompositionIncludeUnverified Code = "composition_include_unverified"
	// CompositionIncludeFailed (warning): the pin of an include failed, and
	// compose.Options.KeepFailedIncludesAsPointers is set. The included manifest
	// is not parsed and supplies no units. The composed manifest keeps only the
	// include entry.
	CompositionIncludeFailed Code = "composition_include_failed"
	// CompositionSignerNotChecked (warning): an include declares
	// expected_signer, and no signer check is configured. The include stays
	// unverified.
	CompositionSignerNotChecked Code = "composition_signer_not_checked"
	// CompositionIDCollision (warning): two includes supply a unit with the same
	// id. The later include wins (SPEC §3.11).
	CompositionIDCollision Code = "composition_id_collision"
	// CompositionAliasCollision (warning): an alias of a unit equals the id or
	// an alias of a unit from another manifest of the composition, or from the
	// same manifest under another prefix. A lookup matches ids first, then
	// aliases in the order of the composed manifest (SPEC §4.2a). The validator
	// reports a collision within one file as alias_collision.
	CompositionAliasCollision Code = "composition_alias_collision"
	// CompositionLocalReplaces (info): a unit of the composing manifest replaces
	// the included unit with the same id (SPEC §3.11).
	CompositionLocalReplaces Code = "composition_local_replaces"
	// CompositionOverrideWidens (warning): an override makes a limiting field
	// more permissive than the included unit declares. The code also applies
	// when an override replaces a bound whose values cannot be ordered
	// (action_scope, authority_level, charter, steps, visibility, auth,
	// auth_scope, requires_capabilities, content_hash, validated), or adds an
	// action_scope, steps or visibility conditions to a unit without them.
	// Replacing a limiting list that could not be read in full counts as more
	// permissive.
	CompositionOverrideWidens Code = "composition_override_widens"
	// CompositionExcludeReferenced (warning): a unit or a relationship of the
	// composed manifest refers to an excluded unit.
	CompositionExcludeReferenced Code = "composition_exclude_referenced"
	// CompositionAttestationLost (error): an included manifest that declares or
	// passes on restricted units sets attestation requirements
	// (require_attestation, trusted_providers, attestation_url, attestation_jwks
	// of trust.agent_requirements). The composing manifest does not require
	// attestation, or its other three fields differ or cannot be read. Units
	// have no field for these requirements.
	CompositionAttestationLost Code = "composition_attestation_lost"
	// CompositionRootNotCarried (warning): the composed manifest omits a root
	// block of an included manifest that declares or passes on a unit of the
	// result: a block that binds an agent, or one that relates units to other
	// manifests. Units have no field for it. The manifests block is reported
	// when it cannot be read, or when an entry has the relationship governs, or
	// an unknown or unreadable one. Relationships that cannot be read are
	// omitted too. The code also applies when a computed root hint of the
	// composing manifest (unit_count, total_token_estimate, has_summaries,
	// has_chunks) is wrong for the composed manifest; the value is dropped.
	CompositionRootNotCarried Code = "composition_root_not_carried"
	// CompositionExternalDropped (warning): units or overrides of an included
	// manifest declare external_depends_on. The composed manifest omits the
	// manifests block that the entries refer to, so the entries are dropped.
	CompositionExternalDropped Code = "composition_external_dropped"
)
