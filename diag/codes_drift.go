package diag

// Codes of the drift package, which reports where a manifest and the files
// it describes no longer agree. The package also reports codes of the file
// system rules and of the sync package. Some of them are more serious there:
// a unit path that names nothing is a warning for a validator and an error
// for a check of drift.
const (
	// ComputedFieldAbsent (error): a computed field (dkcp sync) is not declared.
	ComputedFieldAbsent Code = "computed_field_absent"
	// ComputedFieldStale (error): the declared value of a computed field (dkcp
	// sync) differs from the value computed from the files.
	ComputedFieldStale Code = "computed_field_stale"
	// UnlistedFile (error): a file matches the scan patterns, and no unit covers
	// it by its path or by a parent directory.
	UnlistedFile Code = "unlisted_file"
	// UnitStale (error): the validated date is older than the max_age_days of
	// the freshness policy that applies to the unit, or is not a valid date
	// (SPEC §3.7).
	UnitStale Code = "unit_stale"
	// UnitNotReviewed (warning): the unit is unreviewed: the review marker
	// x-dkcp-review is scaffold, draft or an unknown value. A tool or an LLM
	// wrote its fields.
	UnitNotReviewed Code = "unit_not_reviewed"
	// UnitContentChanged (warning): the review marker x-dkcp-review is changed:
	// the content of the unit changed after the last review.
	UnitContentChanged Code = "unit_content_changed"
	// SignatureStale (error): the signature file is not valid for the current
	// bytes of the manifest.
	SignatureStale Code = "signature_stale"
	// SignatureNotChecked (info): this build cannot verify the algorithm of the
	// signature file. It is unknown whether the signature covers the manifest,
	// and the check is incomplete.
	SignatureNotChecked Code = "signature_not_checked"
)
