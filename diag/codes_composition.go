package diag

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
	// handles more relationships, references between units and aliases than
	// the limit.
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
	// as a manifest, or an included file has no project, or neither units nor
	// includes (SPEC §7).
	CompositionSourceInvalid Code = "composition_source_invalid"
	// CompositionEntryMalformed (error): an include has no source, an
	// override or an exclude has no id, an entry of one of the three lists
	// or of units has the wrong type, or an override writes a field that
	// limits with a value that cannot be read in full.
	CompositionEntryMalformed Code = "composition_entry_malformed"
	// CompositionPrefixInvalid (error): the "as" prefix of an include is
	// empty, is not text, is longer than 64 characters, or contains a
	// character outside lowercase letters, digits, dots and hyphens.
	CompositionPrefixInvalid Code = "composition_prefix_invalid"
	// CompositionPrefixConflict (error): two manifests would have units
	// under one prefix, by the same "as" value on two includes or through an
	// include without a prefix that uses the prefix itself. A reference in
	// one of them could then name a unit of the other.
	CompositionPrefixConflict Code = "composition_prefix_conflict"
	// CompositionIDInvalid (error): a manifest that takes part in a
	// composition declares a unit id that contains a colon, the separator
	// of a prefix and an id, and the unit does not replace a unit that an
	// include of the same manifest supplies.
	CompositionIDInvalid Code = "composition_id_invalid"
	// CompositionIntegrityFailed (error): a declared pin of an include does
	// not match the bytes read, or cannot be read (SPEC §3.11, "failed").
	CompositionIntegrityFailed Code = "composition_integrity_failed"
	// CompositionIncludeUnverified (info): an include declares no pin
	// (SPEC §3.11, "unverified").
	CompositionIncludeUnverified Code = "composition_include_unverified"
	// CompositionIncludeFailed (warning): a pin of an include does not
	// hold and the caller asked to go on
	// (compose.Options.KeepFailedIncludesAsPointers). The bytes are not
	// parsed and no unit of the include is in the composed manifest; the
	// include entry is what is carried.
	CompositionIncludeFailed Code = "composition_include_failed"
	// CompositionSignerNotChecked (warning): an include declares
	// expected_signer and no signer check is configured; the include stays
	// unverified.
	CompositionSignerNotChecked Code = "composition_signer_not_checked"
	// CompositionIDCollision (warning): two includes supply a unit with the
	// same id; the later include wins (SPEC §3.11).
	CompositionIDCollision Code = "composition_id_collision"
	// CompositionAliasCollision (warning): an alias of a unit is also the id
	// or an alias of a unit that another manifest of the composition
	// supplies, or the same manifest under another prefix. A lookup finds
	// the id first and then the alias that comes first in the composed
	// manifest (SPEC §4.2a). A collision inside one file is the finding
	// alias_collision of the validator.
	CompositionAliasCollision Code = "composition_alias_collision"
	// CompositionLocalReplaces (info): a unit of the composing manifest has
	// the id of an included unit and replaces it (SPEC §3.11).
	CompositionLocalReplaces Code = "composition_local_replaces"
	// CompositionOverrideWidens (warning): an override makes a field that
	// limits more permissive than the included unit declared it, or
	// writes a bound whose values have no order to compare
	// (action_scope, authority_level, charter, steps, visibility, auth,
	// auth_scope, requires_capabilities, content_hash, validated) where the
	// unit had one, or an action_scope, steps or conditions of visibility
	// where it had none. A list that limits and that could not be read in full
	// counts as more permissive once it is replaced.
	CompositionOverrideWidens Code = "composition_override_widens"
	// CompositionExcludeReferenced (warning): an excluded unit is still
	// named by a unit or a relationship of the composed manifest.
	CompositionExcludeReferenced Code = "composition_exclude_referenced"
	// CompositionAttestationLost (error): an included manifest that
	// declares or passes on restricted units says who may read them
	// (require_attestation, trusted_providers, attestation_url,
	// attestation_jwks of trust.agent_requirements), and the composing
	// manifest does not require attestation, or its other three fields are
	// not the same or cannot be read. The statement has no place on a unit.
	CompositionAttestationLost Code = "composition_attestation_lost"
	// CompositionRootNotCarried (warning): an included manifest that
	// declares or passes on a unit of the result has a root block that binds
	// an agent, or relates its units to other manifests, and has no place on
	// a unit; the composed manifest does not carry it. The manifests block is
	// named when an entry has the relationship governs, or one that is
	// misspelt or cannot be read, or when the block cannot be read. Also:
	// relationships that cannot be read are not carried. Also: the composing
	// manifest declares a computed root hint
	// (unit_count, total_token_estimate, has_summaries, has_chunks) that
	// does not hold for the composed manifest, and the value is dropped.
	CompositionRootNotCarried Code = "composition_root_not_carried"
	// CompositionExternalDropped (warning): units or overrides of an
	// included manifest declare external_depends_on; the manifests block it refers to is not
	// carried, so the entries are dropped.
	CompositionExternalDropped Code = "composition_external_dropped"
)
