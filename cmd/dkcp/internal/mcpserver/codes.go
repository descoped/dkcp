package mcpserver

// Refusal and error codes. A client may match on them: a message can change,
// a code cannot. Where the reference server already names a code, the same
// word is used.
const (
	// CodeUnitNotFound answers an id or URI that names no unit, and equally
	// one that names a hidden unit.
	CodeUnitNotFound = "unit_not_found"
	// CodeTemporallyUnavailable refuses a unit outside its validity window,
	// or from a federation source outside its window (C18).
	CodeTemporallyUnavailable = "temporally_unavailable"
	// CodeUnitDeprecated is the warning on a deprecated unit that is
	// returned.
	CodeUnitDeprecated = "unit_deprecated"
	// CodeKindNotServable refuses the content of a unit whose kind is a
	// pointer and not content: skill, service, executable or an unknown kind.
	CodeKindNotServable = "kind_not_servable"
	// CodeRestrictedNotServed refuses an access: restricted unit when the
	// server has no credential check configured.
	CodeRestrictedNotServed = "restricted_not_served"
	// CodeAttestationRequired refuses an access: restricted unit when the
	// client presented no credential, or one the check did not accept (C20).
	CodeAttestationRequired = "attestation_required"
	// CodeContentHashMismatch refuses content whose bytes do not match the
	// declared content_hash (C12).
	CodeContentHashMismatch = "content_hash_mismatch"
	// CodeContentHashUnsupported refuses content whose declared content_hash
	// names an algorithm the server does not implement, or is malformed.
	CodeContentHashUnsupported = "content_hash_unsupported"
	// CodeContentTooLarge refuses content above the size limit.
	CodeContentTooLarge = "content_too_large"
	// CodePathOutsideRoot refuses a unit whose path leaves the manifest's
	// directory.
	CodePathOutsideRoot = "path_outside_root"
	// CodeContentUnavailable refuses a unit whose file cannot be read.
	CodeContentUnavailable = "content_unavailable"
	// CodeManifestRefused means a manifest has trust tier failed and is not
	// served. For the primary manifest the server does not start.
	CodeManifestRefused = "manifest_refused"
	// CodeManifestUntrusted means the server requires the tier trusted and
	// the manifest has a lower one.
	CodeManifestUntrusted = "manifest_untrusted"
	// CodeTemporalQueryConflict answers a query with both include_all_temporal
	// and an as_of other than today (SPEC.md §15.13).
	CodeTemporalQueryConflict = "temporal_query_conflict"
	// CodeInvalidAsOf answers an as_of that is not a date or a datetime.
	CodeInvalidAsOf = "invalid_as_of"
	// CodeInvalidArguments answers tool arguments of the wrong type or size.
	CodeInvalidArguments = "invalid_arguments"
	// CodeInternalError answers a failure inside the server. The detail goes
	// to the server's log, never to the client.
	CodeInternalError = "internal_error"
)

// Codes of a StartError, besides CodeManifestRefused and
// CodeManifestUntrusted. The last three are also the code of a federation
// source that is not served while the server runs.
const (
	// CodeCatalogNotAvailable means the build has no catalog to serve: no
	// manifest parser and no query engine.
	CodeCatalogNotAvailable = "catalog_not_available"
	// CodeConfigInvalid means a value of the Config is not usable.
	CodeConfigInvalid = "config_invalid"
	// CodeCatalogFailed means the catalog returned an error, gave no answer
	// in time or panicked while the server read the manifests and the units.
	CodeCatalogFailed = "catalog_failed"
	// CodeCatalogInvalid means the catalog has no manifest, or its first
	// manifest is not the primary one.
	CodeCatalogInvalid = "catalog_invalid"
	// CodeCatalogTooLarge means the catalog has more manifests or more units
	// than the server holds.
	CodeCatalogTooLarge = "catalog_too_large"
	// CodeDuplicateUnitID means two units of one manifest have the same id.
	CodeDuplicateUnitID = "duplicate_unit_id"
	// CodeDuplicateManifestID means two manifests, or two entries of the
	// manifests block, have the same id.
	CodeDuplicateManifestID = "duplicate_manifest_id"
	// CodeManifestUndeclared means a federation source has no entry in the
	// primary manifest's manifests block.
	CodeManifestUndeclared = "manifest_undeclared"
)

// Codes of the HTTP transport. The first six are in a StartError; the last
// three are in the body of an HTTP response.
const (
	// CodeListenInvalid means the listen address is not host:port.
	CodeListenInvalid = "listen_invalid"
	// CodeListenFailed means the listen address could not be bound.
	CodeListenFailed = "listen_failed"
	// CodeBearerTokenRequired means the listen address is not loopback and
	// no bearer token is configured.
	CodeBearerTokenRequired = "bearer_token_required"
	// CodeBearerTokenWeak means the configured bearer token is too short,
	// too long or not visible ASCII.
	CodeBearerTokenWeak = "bearer_token_weak"
	// CodeOriginInvalid means a configured allowed origin is not an origin.
	CodeOriginInvalid = "origin_invalid"
	// CodeHostInvalid means a configured allowed host is not a host.
	CodeHostInvalid = "host_invalid"
	// CodeHostNotAllowed answers, with status 403, a request whose Host
	// header does not name this server.
	CodeHostNotAllowed = "host_not_allowed"
	// CodeOriginNotAllowed answers, with status 403, a request whose Origin
	// header is not an allowed origin.
	CodeOriginNotAllowed = "origin_not_allowed"
	// CodeUnauthorized answers, with status 401, a request without the
	// bearer token.
	CodeUnauthorized = "unauthorized"
)

// Warning codes. A warning accompanies a result; it never replaces one.
const (
	// WarnAttestationNotVerified says the server saw that a credential was
	// presented and did not verify it: a protocol step, not access control.
	WarnAttestationNotVerified = "attestation_not_verified"
	// WarnTemporalFilterBypassed says include_all_temporal returned units
	// that may be outside their validity window.
	WarnTemporalFilterBypassed = "temporal_filter_bypassed"
	// WarnUnknownArgument says the client sent an argument the tool does not
	// declare; it was ignored.
	WarnUnknownArgument = "unknown_argument"
	// WarnBudgetInexact says a token budget was applied to at least one unit
	// without a token estimate.
	WarnBudgetInexact = "budget_inexact"
	// WarnSourceTrustLower says a unit is from a manifest whose trust tier is
	// below that of the primary manifest.
	WarnSourceTrustLower = "source_trust_lower"
)
