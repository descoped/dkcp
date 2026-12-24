package diag

// Codes of the sync package, which writes the computed fields of a manifest.
//
// The first group is on the error of a run that gives no plan or no result.
// The rest are diagnostics of a plan: what was left as it is, and why.
const (
	// SyncManifestInvalid (error): the manifest has an error of the reading or the
	// static rules, so nothing in it is synced. The diagnostics that say so
	// are on the error.
	SyncManifestInvalid Code = "sync_manifest_invalid"
	// SyncClockInvalid (error): the time given is the zero time or lies outside
	// the years 0000 to 9999, so it cannot be a value of "updated".
	SyncClockInvalid Code = "sync_clock_invalid"
	// SyncResultInvalid (error): the edited bytes are not the manifest the plan
	// describes, or the validator refuses them. No bytes are returned.
	SyncResultInvalid Code = "sync_result_invalid"

	// SyncNotEditable (error): the file, or as a warning one unit or one root
	// field, is written in a way that cannot be edited exactly, such as
	// behind a YAML alias. The unit or the field is left as it is.
	SyncNotEditable Code = "sync_not_editable"
	// SyncUnitSkipped (warning): the unit got no computed field and keeps
	// the values it has. Every such unit has this diagnostic; the message
	// gives the reason, and a diagnostic of the file system rules about
	// the same unit names the cause where there is one. It is also on a unit
	// whose summary was not described, because the unit of the summary could
	// not be refreshed.
	SyncUnitSkipped Code = "sync_unit_skipped"
	// SyncEstimateKept (info): hints.token_estimate was not computed,
	// because token_estimate_method says that it was measured or counted
	// in a way other than the one sync uses.
	SyncEstimateKept Code = "sync_estimate_kept"
	// SyncEstimateStale (warning): as SyncEstimateKept, and the declared
	// hash, the declared size or the marker x-dkcp-review: changed shows
	// that the content changed. The estimate has to be measured again.
	SyncEstimateStale Code = "sync_estimate_stale"
	// SyncReviewMarkerUnknown (warning): the content of the unit changed,
	// and x-dkcp-review has a value that is not one of scaffold, draft and
	// changed. The value was not replaced and the hash or the size was not
	// refreshed: the difference is then the only sign that the content
	// changed.
	SyncReviewMarkerUnknown Code = "sync_review_marker_unknown"
	// SyncContentCRLF (warning): a hash was computed over a text file with
	// CRLF line endings. If version control wrote them, the hash does not
	// match on any other checkout.
	SyncContentCRLF Code = "sync_content_crlf"
	// SyncTotalIncomplete (info): hints.total_token_estimate is the sum of
	// the estimates there are, and at least one unit has none.
	SyncTotalIncomplete Code = "sync_total_incomplete"
	// SyncTotalNotComputed (warning): hints.total_token_estimate was left
	// as it is, because no unit has an estimate or the sum is out of
	// range.
	SyncTotalNotComputed Code = "sync_total_not_computed"
	// SyncCompositionNotSynced (info): the manifest has a composition
	// block. Only the units it declares itself were synced and counted,
	// not the included units nor the overrides.
	SyncCompositionNotSynced Code = "sync_composition_not_synced"

	// AcceptRefused (error): at least one of the units a person confirmed
	// cannot be accepted, so none is. The diagnostics that say why are on
	// the error.
	AcceptRefused Code = "accept_refused"
	// AcceptUnitUnknown (error): a unit to accept is named by an id that no
	// unit of the manifest has.
	AcceptUnitUnknown Code = "accept_unit_unknown"
	// AcceptUnitRepeated (error): a unit to accept is named by an id that
	// more than one unit has, so which one was confirmed is not known.
	AcceptUnitRepeated Code = "accept_unit_repeated"
	// AcceptContentMissing (error): a unit to accept declares no hash and
	// there is no content at its path that a person could have confirmed.
	AcceptContentMissing Code = "accept_content_missing"
	// AcceptDigestMismatch (error): the person gave the digest of the content
	// they read, and the content of the unit has another one now, or none.
	AcceptDigestMismatch Code = "accept_digest_mismatch"
	// AcceptDiscoveryKept (info): the discovery block of a drafted unit is
	// not the one a draft is written with, so accepting the unit left it as
	// it is.
	AcceptDiscoveryKept Code = "accept_discovery_kept"

	// DraftFieldKept (info): a drafted field was not written, because the
	// value would open the unit to more readers or uses before a person has
	// confirmed it. The field is as it was.
	DraftFieldKept Code = "draft_field_kept"
	// DraftDiscoveryKept (warning): the unit declares in discovery how far it
	// can be trusted, in a block that is not that of a draft. No draft was
	// written to the unit, and no summary when it is the unit of one.
	DraftDiscoveryKept Code = "draft_discovery_kept"

	// SummaryNotSupported (error): the unit cannot have a summary: of its
	// kind there is none, it is a summary itself, its discovery says that it
	// is withdrawn (verification_status: deprecated), or its id is no file
	// name.
	SummaryNotSupported Code = "summary_not_supported"
	// SummaryUnitConflict (error): the unit names another summary, or
	// another unit has the id or the path of the summary.
	SummaryUnitConflict Code = "summary_unit_conflict"
	// SummaryLimitsDiffer (error): the summary that is there does not have
	// the limits of the unit it summarizes, so it was not refreshed.
	SummaryLimitsDiffer Code = "summary_limits_differ"
)
