package cli

// Codes of the commands validate, hash, keygen, sign, verify and explain. A
// command prints the code in square brackets at the end of a message, and
// as the "error" or "reason" member of its JSON output. A script matches the
// code; the message may change.
//
// A command also passes on the codes of the packages it calls: a diagnostic
// code of diag, a content hash code of integrity, a reason of signature.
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
	// CodeOutputInHashedUnit: the file the sign command would write lies
	// inside the content of a unit that declares a content_hash, or is that
	// content. Writing it would make the hash wrong straight after signing.
	CodeOutputInHashedUnit = "output_in_hashed_unit"
	// CodeTimeInvalid: the value of --now is not an RFC 3339 time.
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
	// CodePublicKeyMalformed: a public key file is neither one PEM block of
	// type PUBLIC KEY nor one line of canonical base64, or the key in it
	// does not have the encoding of a registered algorithm (SPEC §16.2a).
	CodePublicKeyMalformed = "public_key_malformed"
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
	// CodeUnknownCode: the explain command was asked for a code that no
	// package declares.
	CodeUnknownCode = "unknown_code"
	// CodePeriodInvalid: the --days or --since value of the stats command
	// names no usable period: not a time, a date or an age, a start in the
	// future or before the year 1, or both flags at once.
	CodePeriodInvalid = "stats_period_invalid"
)
