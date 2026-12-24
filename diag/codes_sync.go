package diag

// Codes of the sync package, which writes the computed fields of a manifest.
//
// The first group is on the error of a run that gives no plan or no result.
// The rest are diagnostics of a plan: what was left as it is, and why.
const (
	// SyncManifestInvalid (error): the manifest has a parse error or violates a
	// static rule, so nothing is synced. The error contains the diagnostics.
	SyncManifestInvalid Code = "sync_manifest_invalid"
	// SyncClockInvalid (error): the evaluation time is the zero time or outside
	// the years 0000 to 9999, so it is not a valid value for the updated field.
	SyncClockInvalid Code = "sync_clock_invalid"
	// SyncResultInvalid (error): the edited bytes do not match the planned
	// manifest, or fail validation. No bytes are returned.
	SyncResultInvalid Code = "sync_result_invalid"

	// SyncNotEditable (error): the file cannot be edited byte-exactly, for
	// example because of a YAML alias. As a warning, the code applies to one
	// unit or one root field, which stays unchanged.
	SyncNotEditable Code = "sync_not_editable"
	// SyncUnitSkipped (warning): no computed field of the unit was updated. The
	// message gives the reason, and a file system diagnostic for the same unit
	// gives the cause where one exists. The code also applies to a unit whose
	// summary hints were not written, because the summary unit could not be
	// refreshed.
	SyncUnitSkipped Code = "sync_unit_skipped"
	// SyncEstimateKept (info): hints.token_estimate was not computed, because
	// token_estimate_method declares a measured value or another counting method
	// than the one of dkcp sync.
	SyncEstimateKept Code = "sync_estimate_kept"
	// SyncEstimateStale (warning): hints.token_estimate was not computed, as for
	// sync_estimate_kept, and the content changed according to the declared
	// hash, the declared size or the marker x-dkcp-review: changed. The estimate
	// must be measured again.
	SyncEstimateStale Code = "sync_estimate_stale"
	// SyncReviewMarkerUnknown (warning): the content of the unit changed, and
	// x-dkcp-review has a value other than scaffold, draft and changed. The
	// marker, the hash and the size were not updated, because the mismatch is
	// then the only record of the change.
	SyncReviewMarkerUnknown Code = "sync_review_marker_unknown"
	// SyncContentCRLF (warning): a hash was computed over a text file with CRLF
	// line endings. If version control converted the line endings, the hash does
	// not match in any other checkout.
	SyncContentCRLF Code = "sync_content_crlf"
	// SyncTotalIncomplete (info): hints.total_token_estimate is a partial sum,
	// because at least one unit has no token estimate.
	SyncTotalIncomplete Code = "sync_total_incomplete"
	// SyncTotalNotComputed (warning): hints.total_token_estimate was not
	// updated, because the manifest declares no units itself, no unit has an
	// estimate or the sum is out of range.
	SyncTotalNotComputed Code = "sync_total_not_computed"
	// SyncCompositionNotSynced (info): the manifest has a composition block.
	// Only the units that it declares itself were synced and counted, not the
	// included units or the overrides.
	SyncCompositionNotSynced Code = "sync_composition_not_synced"

	// AcceptRefused (error): at least one of the given units cannot be accepted,
	// so none was accepted. The error contains the diagnostics.
	AcceptRefused Code = "accept_refused"
	// AcceptUnitUnknown (error): no unit of the manifest has the id of a unit to
	// accept.
	AcceptUnitUnknown Code = "accept_unit_unknown"
	// AcceptUnitRepeated (error): more than one unit has the id of a unit to
	// accept, so the id is ambiguous.
	AcceptUnitRepeated Code = "accept_unit_repeated"
	// AcceptContentMissing (error): a unit to accept declares no hash, and no
	// content exists at its path.
	AcceptContentMissing Code = "accept_content_missing"
	// AcceptDigestMismatch (error): the given digest of the reviewed content
	// does not match the current content of the unit, uses another algorithm, or
	// the content has no digest.
	AcceptDigestMismatch Code = "accept_digest_mismatch"
	// AcceptDiscoveryKept (info): the discovery block of a drafted unit differs
	// from the one that a draft writes. It was not changed when the unit was
	// accepted.
	AcceptDiscoveryKept Code = "accept_discovery_kept"

	// DraftFieldKept (info): a drafted field was not written, because the value
	// would open the unit to more readers or uses before review. The field is
	// unchanged.
	DraftFieldKept Code = "draft_field_kept"
	// DraftDiscoveryKept (warning): the unit has a discovery block that was not
	// written by a draft and states its trustworthiness. No draft was written to
	// the unit, and no summary if it is a summary unit.
	DraftDiscoveryKept Code = "draft_discovery_kept"

	// SummaryNotSupported (error): the unit cannot have a summary: its kind is
	// not knowledge, schema or policy, it is a summary itself, its
	// discovery.verification_status is deprecated, or its id is not a valid file
	// name.
	SummaryNotSupported Code = "summary_not_supported"
	// SummaryUnitConflict (error): the unit declares another summary_unit, or
	// another unit has the id or the path of the summary.
	SummaryUnitConflict Code = "summary_unit_conflict"
	// SummaryLimitsDiffer (error): the existing summary unit does not declare
	// the limits of the unit that it summarizes, so it was not refreshed.
	SummaryLimitsDiffer Code = "summary_limits_differ"
)
