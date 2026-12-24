package cli

// Codes of the commands. A command prints the code in square brackets at the
// end of a message, and as the "error" or "reason" member of its JSON output.
// A script matches the code; the message may change.
//
// A command also passes on the codes of the packages it calls: a diagnostic
// code of diag, a content hash code of integrity, a reason of signature, a code of
// mcpserver.
// docs/diagnostics.md lists them all.
const (
	// CodeUsage: the arguments of the command are wrong: an unknown value
	// of a flag, a flag that is missing, too many arguments.
	CodeUsage = "usage_error"
	// CodeFileUnreadable: a file the command was told to read does not
	// exist or cannot be opened or read.
	CodeFileUnreadable = "file_unreadable"
	// CodeFileNotRegular: a path the command was told to read names a
	// directory, a device or a pipe, not a regular file.
	CodeFileNotRegular = "file_not_regular"
	// CodeFileTooLarge: a key file is larger than 16 KiB, so it is not
	// read. A manifest over its limit has the code too_large of diag, and
	// an envelope over its limit envelope_too_large of signature.
	CodeFileTooLarge = "file_too_large"
	// CodeFileExists: a file the command must create exists already. A key
	// file is never overwritten.
	CodeFileExists = "file_exists"
	// CodeWriteFailed: a file could not be created, written or renamed.
	CodeWriteFailed = "write_failed"
	// CodeLinkLeavesDirectory: the manifest is a symbolic link to a file that
	// is not in the directory the manifest was named in. The commands that
	// compare a manifest with its files, or write it, do not take one.
	CodeLinkLeavesDirectory = "link_leaves_directory"
	// CodeFileChanged: the manifest was changed by something else between
	// the moment the command read it and the moment it would have replaced
	// it, so nothing was written.
	CodeFileChanged = "file_changed"
	// CodeOutputInHashedUnit: the file the sign or the render command would
	// write lies inside the content of a unit that declares a content_hash,
	// or is that content. Writing it would make the hash wrong.
	CodeOutputInHashedUnit = "output_in_hashed_unit"
	// CodeTimeInvalid: the value of --now is not an RFC 3339 time, or that of
	// render --as-of is neither one nor a date.
	CodeTimeInvalid = "time_invalid"
	// CodeManifestInvalid: the manifest has a diagnostic of error severity,
	// so the command refuses to work on it. The sign command refuses such a
	// manifest unless --allow-invalid is given; hash --check cannot read its
	// units.
	CodeManifestInvalid = "manifest_invalid"
	// CodeContentHashNotFresh: a content_hash the manifest declares does not
	// verify against the content on disk, so the sign command refuses
	// (SPEC.md:3507). Each unit that failed is listed with its own code.
	CodeContentHashNotFresh = "content_hash_not_fresh"
	// CodeUnitsNotReviewed: a unit of the manifest has a review marker
	// (x-dkcp-review), so no person has confirmed it as it is now. The sign
	// command refuses such a manifest unless --allow-unreviewed is given.
	CodeUnitsNotReviewed = "units_not_reviewed"
	// CodeUnitPathUnusable: a unit declares a content_hash and has no usable
	// path, so there is no content to verify the hash against.
	CodeUnitPathUnusable = "unit_path_unusable"
	// CodeKeyFilePermissive (warning): the private key file can be read by
	// other users. Checked on Unix only; on Windows the file mode says
	// nothing and the file is protected with an ACL.
	CodeKeyFilePermissive = "key_file_permissive"
	// CodeKeyIDDiffers (warning): the key id given to the sign command is
	// not the trust.content_integrity.signing.key_id the manifest declares
	// (SPEC.md:302).
	CodeKeyIDDiffers = "key_id_differs_from_manifest"
	// CodeEnvelopeMissing: there is no signature envelope beside the
	// manifest, so there is nothing to verify (SPEC §16.2a).
	CodeEnvelopeMissing = "envelope_missing"
	// CodeNoKeyGiven: the verify command was given no --key. It reports the
	// structure of the envelope and gives no verdict: a signature checked
	// against the key in its own envelope says nothing about who signed.
	CodeNoKeyGiven = "no_key_given"
	// CodeKeyNotMatched: a signature is valid for the public key in its
	// envelope, and that key is none of the keys given with --key.
	CodeKeyNotMatched = "key_not_matched"
	// CodeEnvelopeNotVerified: this signature is valid, and another
	// signature of the same envelope failed, so no signature of the
	// envelope counts (SPEC §16.2a, "Additional signatures").
	CodeEnvelopeNotVerified = "envelope_not_verified"
	// CodeSharedComponentKey (warning): two verified signatures of one
	// envelope share an Ed25519 key or an ML-DSA key, so one key counts
	// twice (RFC-0033 §5.3).
	CodeSharedComponentKey = "shared_component_key"
	// CodeNoResults: no unit of the manifest answers the query: no term
	// matched, or every unit that matched was left out. Each unit is listed
	// with the code of the step that removed it.
	CodeNoResults = "no_results"
	// CodeEvalFileInvalid: the file of cases for the eval command has an
	// error, or a case in it names a unit that the manifest does not have, so
	// nothing was measured. Each error is listed with its own code.
	CodeEvalFileInvalid = "eval_file_invalid"
	// CodeThresholdMissed: a number that the eval command measured does not
	// reach the threshold given for it.
	CodeThresholdMissed = "threshold_missed"
	// CodeThresholdNotMeasured: the eval command was given a threshold for a
	// hit rate, and no case names a unit that should answer its question.
	CodeThresholdNotMeasured = "threshold_not_measured"
	// CodeUnitUnknown: no unit of the manifest has an id that a command was
	// given: the authority command with --unit, or the commands that call a
	// model (draft, review, summarize, eval generate, tune, index).
	CodeUnitUnknown = "unit_unknown"
	// CodeAllowlistInManifestTree: the allowlist named for the render command
	// lies in the directory tree of the manifest it would judge. The tree is
	// written by the party that is judged.
	CodeAllowlistInManifestTree = "allowlist_in_manifest_tree"
	// CodeRollbackAcceptMismatch: --accept-rollback names the digest of
	// another manifest than the one there is now. Nothing was accepted.
	CodeRollbackAcceptMismatch = "rollback_accept_mismatch"
	// CodeRenderDiffers: the file given to render --check is not the render
	// of the manifest.
	CodeRenderDiffers = "render_differs"
	// CodeUnknownCode: the explain command was asked for a code that no
	// package declares.
	CodeUnknownCode = "unknown_code"
	// CodePeriodInvalid: the --days or --since value of the stats command
	// names no usable period: not a time, a date or an age, a start in the
	// future or before the year 1, or both flags at once.
	CodePeriodInvalid = "stats_period_invalid"
	// CodeSessionFailed: the MCP server ran and stopped with an error. A
	// server that does not start has a code of package mcpserver.
	CodeSessionFailed = "session_failed"
	// CodeTokenUnreadable: the file or the environment variable that holds
	// the bearer token cannot be read, is too large, or is empty.
	CodeTokenUnreadable = "bearer_token_unreadable"
	// CodeTokenFilePermissive (warning): the bearer token file can be read
	// by other users. Checked on Unix only, as for a private key file.
	CodeTokenFilePermissive = "bearer_token_file_permissive"

	// CodeUnitRepeated: more than one unit has the id of a unit that a model
	// was to read, so which one is meant is not known.
	CodeUnitRepeated = "unit_repeated"
	// CodeContentNotText: the content of a unit is not text, so it is not
	// sent to a model.
	CodeContentNotText = "content_not_text"
	// CodeContentUnreadable: there is no content of a unit to send to a
	// model: no file, a directory, a file over a limit, or one that changed
	// while it was read.
	CodeContentUnreadable = "content_unreadable"
	// CodeSummaryFileForeign: a file, a directory or a symbolic link that
	// "dkcp summarize" did not write is where a summary would go. It is never
	// replaced.
	CodeSummaryFileForeign = "summary_file_foreign"
	// CodeIndexMissing: there is no index of vectors for the provider and the
	// model of the scorer hybrid. "dkcp index --write" makes one. No other
	// scorer answers in its place.
	CodeIndexMissing = "index_missing"
	// CodeIndexFileForeign: a directory, a symbolic link or another thing that
	// is no regular file is where the index of vectors would be. It is neither
	// read nor replaced.
	CodeIndexFileForeign = "index_file_foreign"
	// CodeCacheUnusable: the directory of the cache of a model's answers
	// cannot be created or opened.
	CodeCacheUnusable = "cache_unusable"
	// CodeTuneTooFewCases: the file of cases leaves one of the two parts of
	// "dkcp tune" without a case that has expect: the part the model is shown or
	// the part that is held out. A manifest that is fitted to the questions it
	// is measured with proves nothing, so nothing was tuned.
	CodeTuneTooFewCases = "tune_too_few_cases"
	// CodeTuneNoChange: the model proposed no other term for a unit, or none
	// that may be written, so there was nothing to measure.
	CodeTuneNoChange = "tune_no_change"
	// CodeTuneNoGain: with the proposed terms no case of the tuning part went
	// better, so they were not kept.
	CodeTuneNoGain = "tune_no_gain"
	// CodeTuneCaseWorse: with the proposed terms the named case would get a
	// worse rank or lose it, so they were not kept.
	CodeTuneCaseWorse = "tune_case_worse"
	// CodeTuneUnwantedUnit: with the proposed terms the named case would find a
	// unit of its not_expect that it does not find now, so they were not kept.
	CodeTuneUnwantedUnit = "tune_unwanted_unit"
)
