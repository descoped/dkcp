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
	// CodeUsage: the command arguments are invalid: an unknown flag value, a
	// missing flag or too many arguments.
	CodeUsage = "usage_error"
	// CodeFileUnreadable: an input file does not exist or cannot be opened or
	// read.
	CodeFileUnreadable = "file_unreadable"
	// CodeFileNotRegular: a path given to the command is a directory, a device
	// or a pipe, not a regular file.
	CodeFileNotRegular = "file_not_regular"
	// CodeFileTooLarge: a key file exceeds 16 KiB and is not read. A manifest
	// over its limit has the code too_large of diag, and an envelope over its
	// limit envelope_too_large of signature.
	CodeFileTooLarge = "file_too_large"
	// CodeFileExists: the output file of dkcp init or dkcp keygen already
	// exists. Neither command overwrites a file.
	CodeFileExists = "file_exists"
	// CodeWriteFailed: a file could not be created, written or renamed.
	CodeWriteFailed = "write_failed"
	// CodeLinkLeavesDirectory: the manifest path is a symbolic link to a file in
	// another directory. The commands that compare a manifest with its files, or
	// write it, reject such a link.
	CodeLinkLeavesDirectory = "link_leaves_directory"
	// CodeFileChanged: another process changed a file between the read and the
	// write of the command: the manifest, the file of test cases or the
	// embedding index. Nothing was written.
	CodeFileChanged = "file_changed"
	// CodeOutputInHashedUnit: the output file of dkcp sign or dkcp render is, or
	// is inside, the content of a unit that declares a content_hash. Writing it
	// would invalidate the hash.
	CodeOutputInHashedUnit = "output_in_hashed_unit"
	// CodeTimeInvalid: the value of --now is not an RFC 3339 time, or the value
	// of --as-of (dkcp render, dkcp federation) is neither an RFC 3339 time nor
	// a date.
	CodeTimeInvalid = "time_invalid"
	// CodeManifestInvalid: the manifest has a diagnostic of error severity, so
	// the command rejects it. The sign command accepts such a manifest only with
	// --allow-invalid; hash --check cannot read its units.
	CodeManifestInvalid = "manifest_invalid"
	// CodeContentHashNotFresh: a declared content_hash does not match the
	// content on disk, so dkcp sign refuses to sign (SPEC.md:3507). Each failed
	// unit is listed with its own code.
	CodeContentHashNotFresh = "content_hash_not_fresh"
	// CodeUnitsNotReviewed: a unit of the manifest has a review marker
	// (x-dkcp-review) and is unreviewed. The sign command refuses the manifest.
	// With --allow-unreviewed it signs and reports the code as a warning.
	CodeUnitsNotReviewed = "units_not_reviewed"
	// CodeUnitPathUnusable: a unit declares a content_hash and has no usable
	// path, so the hash cannot be verified.
	CodeUnitPathUnusable = "unit_path_unusable"
	// CodeKeyFilePermissive (warning): other users can read the private key
	// file. The mode is checked on Unix only; on Windows an ACL protects the
	// file and the file mode has no meaning.
	CodeKeyFilePermissive = "key_file_permissive"
	// CodeKeyIDDiffers (warning): the key id given to dkcp sign differs from the
	// trust.content_integrity.signing.key_id of the manifest (SPEC.md:302).
	CodeKeyIDDiffers = "key_id_differs_from_manifest"
	// CodeEnvelopeMissing: no signature envelope exists beside the manifest
	// (SPEC §16.2a).
	CodeEnvelopeMissing = "envelope_missing"
	// CodeNoKeyGiven: the verify command has no --key. It reports the structure
	// of the envelope and gives no verdict, because the key embedded in an
	// envelope does not authenticate the signer.
	CodeNoKeyGiven = "no_key_given"
	// CodeKeyNotMatched: a signature is valid for the public key in its
	// envelope, and no --key matches that key.
	CodeKeyNotMatched = "key_not_matched"
	// CodeEnvelopeNotVerified: this signature is valid, but another signature of
	// the same envelope failed, so no signature of the envelope counts (SPEC
	// §16.2a, "Additional signatures").
	CodeEnvelopeNotVerified = "envelope_not_verified"
	// CodeSharedComponentKey (warning): two verified signatures of one envelope
	// share an Ed25519 key or an ML-DSA key, so one key counts twice (RFC-0033
	// §5.3).
	CodeSharedComponentKey = "shared_component_key"
	// CodeNoResults: no unit matches the query: no term matched, or every
	// matching unit was excluded. Each unit is listed with its exclusion code.
	CodeNoResults = "no_results"
	// CodeEvalFileInvalid: the file of test cases has an error, or a test case
	// refers to a unit that is not in the manifest. No test case was evaluated.
	// Each error is listed with its own code.
	CodeEvalFileInvalid = "eval_file_invalid"
	// CodeThresholdMissed: a metric of dkcp eval does not meet its threshold: a
	// hit rate is below the minimum, or the number of unwanted units exceeds the
	// maximum.
	CodeThresholdMissed = "threshold_missed"
	// CodeThresholdNotMeasured: the eval command has a hit rate threshold, and
	// no test case has expect.
	CodeThresholdNotMeasured = "threshold_not_measured"
	// CodeUnitUnknown: no unit of the manifest has the given id. The code
	// applies to dkcp authority --unit and to the LLM commands (draft, review,
	// summarize, eval generate, tune, index).
	CodeUnitUnknown = "unit_unknown"
	// CodeAllowlistInManifestTree: the --allowlist file is inside the directory
	// tree of the manifest. The author of the manifest controls that tree and
	// could change the allowlist.
	CodeAllowlistInManifestTree = "allowlist_in_manifest_tree"
	// CodeRollbackAcceptMismatch: the digest given with --accept-rollback does
	// not match the current manifest. Nothing was accepted.
	CodeRollbackAcceptMismatch = "rollback_accept_mismatch"
	// CodeRenderDiffers: the file given to dkcp render --check differs from the
	// render of the manifest.
	CodeRenderDiffers = "render_differs"
	// CodeUnknownCode: no package declares the code given to dkcp explain.
	CodeUnknownCode = "unknown_code"
	// CodePeriodInvalid: the --days or --since value of dkcp stats is invalid:
	// it is not a time, a date or an age, or the start is in the future or
	// before the year 1. The code also applies when both flags are set.
	CodePeriodInvalid = "stats_period_invalid"
	// CodeSessionFailed: the MCP server stopped with an error after it had
	// started. A start error has a code of package mcpserver.
	CodeSessionFailed = "session_failed"
	// CodeTokenUnreadable: the file or the environment variable with the bearer
	// token cannot be read, is too large or is empty.
	CodeTokenUnreadable = "bearer_token_unreadable"
	// CodeTokenFilePermissive (warning): other users can read the bearer token
	// file. The mode is checked on Unix only, as for a private key file.
	CodeTokenFilePermissive = "bearer_token_file_permissive"

	// CodeUnitRepeated: more than one unit has the id of a unit to send to an
	// LLM, so the id is ambiguous.
	CodeUnitRepeated = "unit_repeated"
	// CodeContentNotText: the content of a unit is not text, so it is not sent
	// to an LLM.
	CodeContentNotText = "content_not_text"
	// CodeContentUnreadable: the unit has no content to send to an LLM: no file,
	// a directory, a file over a limit, or a file that changed during the read.
	// With dkcp index, the unit has no intent, trigger or summary to embed.
	CodeContentUnreadable = "content_unreadable"
	// CodeSummaryFileForeign: the path of a summary is a file, a directory or a
	// symbolic link that dkcp summarize did not write. It is never replaced.
	CodeSummaryFileForeign = "summary_file_foreign"
	// CodeIndexMissing: no embedding index exists for the configured provider
	// and model of the hybrid scorer. Create it with "dkcp index --write". There
	// is no fallback to another scorer.
	CodeIndexMissing = "index_missing"
	// CodeIndexFileForeign: the path of the embedding index is a directory, a
	// symbolic link or another file that is not regular. It is neither read nor
	// replaced.
	CodeIndexFileForeign = "index_file_foreign"
	// CodeCacheUnusable: the directory of the LLM response cache cannot be
	// created or opened.
	CodeCacheUnusable = "cache_unusable"
	// CodeTuneTooFewCases: one of the two parts of the test cases of dkcp tune,
	// the tuning part or the held-out part, has no case with expect. Without
	// held-out cases the effect of tuning cannot be measured, so nothing was
	// tuned.
	CodeTuneTooFewCases = "tune_too_few_cases"
	// CodeTuneNoChange: the LLM proposed no other term for a unit, or none that
	// may be written, so there was nothing to measure.
	CodeTuneNoChange = "tune_no_change"
	// CodeTuneNoGain: the proposed terms improve no test case of the tuning
	// part. They were discarded.
	CodeTuneNoGain = "tune_no_gain"
	// CodeTuneCaseWorse: the proposed terms lower the rank of the named test
	// case or remove its result. They were discarded.
	CodeTuneCaseWorse = "tune_case_worse"
	// CodeTuneUnwantedUnit: with the proposed terms, the named test case returns
	// a unit of its not_expect list that it does not return now. The terms were
	// discarded.
	CodeTuneUnwantedUnit = "tune_unwanted_unit"
)
