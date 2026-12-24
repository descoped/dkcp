package diag

// Codes of the drift package, which reports where a manifest and the files
// it describes no longer agree. The package also reports codes of the file
// system rules and of the sync package. Some of them are more serious there:
// a unit path that names nothing is a warning for a validator and an error
// for a check of drift.
const (
	// ComputedFieldAbsent (error): a field that sync computes is not
	// declared.
	ComputedFieldAbsent Code = "computed_field_absent"
	// ComputedFieldStale (error): a field that sync computes is declared
	// with another value than the files give.
	ComputedFieldStale Code = "computed_field_stale"
	// UnlistedFile (error): a file matches the scan patterns and no unit
	// covers it, by its path or by a directory above it.
	UnlistedFile Code = "unlisted_file"
	// UnitStale (error): validated is older than the max_age_days of the
	// freshness policy that applies to the unit (SPEC §3.7).
	UnitStale Code = "unit_stale"
	// UnitNotReviewed (warning): the unit has a review marker
	// (x-dkcp-review): a tool or a model wrote its fields, and no person has
	// confirmed them.
	UnitNotReviewed Code = "unit_not_reviewed"
	// UnitContentChanged (warning): the unit has the review marker
	// "changed": its content changed after a person confirmed it.
	UnitContentChanged Code = "unit_content_changed"
	// SignatureStale (error): the signature file beside the manifest does
	// not cover the bytes the manifest has now.
	SignatureStale Code = "signature_stale"
	// SignatureNotChecked (info): the signature file is in an algorithm
	// this build cannot verify, so whether it covers the manifest is not
	// known, and the check is not complete.
	SignatureNotChecked Code = "signature_not_checked"
)
