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
	// CodeUnitDeprecated is the warning on a unit that is returned and is
	// deprecated, or that discovery.verification_status calls deprecated.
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
	// CodeFileOfPrimary refuses a unit of a federation source whose file is
	// that of a unit of the served manifest, which has its own limits on it.
	CodeFileOfPrimary = "file_of_primary_unit"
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
	// CodeExcluded is the code of an excluded unit for which the query engine
	// gave no code the server can show.
	CodeExcluded = "excluded"
	// CodeInternalError answers a failure inside the server. The detail goes
	// to the server's log, never to the client.
	CodeInternalError = "internal_error"
)

// Codes in the data of a JSON-RPC error, under "code". They are about the
// message or the server and not about a unit.
const (
	// CodeParseError answers a message that is not JSON in UTF-8.
	CodeParseError = "parse_error"
	// CodeInvalidRequest answers JSON that is not a JSON-RPC 2.0 message, or
	// a batch with two requests of one id.
	CodeInvalidRequest = "invalid_request"
	// CodeDuplicateKey answers a message with a key twice in one object.
	CodeDuplicateKey = "duplicate_key"
	// CodeMessageTooDeep answers a message nested deeper than the limit.
	CodeMessageTooDeep = "message_too_deep"
	// CodeBatchTooLarge answers a batch of more messages than the limit. No
	// request of it has run.
	CodeBatchTooLarge = "batch_too_large"
	// CodeRequestTooLarge answers a message of more bytes than the limit.
	CodeRequestTooLarge = "request_too_large"
	// CodeCallTimeout answers a request that took longer than
	// Config.CallTimeout.
	CodeCallTimeout = "call_timeout"
	// CodeCallCancelled answers a request that ended because the client went
	// away, cancelled it or the server stops.
	CodeCallCancelled = "call_cancelled"
	// CodeServerBusy answers a request that found no place among the calls
	// in flight.
	CodeServerBusy = "server_busy"
	// CodeAnswerTooLarge replaces an answer that is over the size limit.
	CodeAnswerTooLarge = "answer_too_large"
)

// Codes of a StartError, besides CodeManifestRefused and
// CodeManifestUntrusted. The last three are also the code of a federation
// source that is not served while the server runs.
const (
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

// Codes of the HTTP transport. The first six are in a StartError; the others
// are in the body of an HTTP response.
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
	// CodeRequestUnreadable answers, with status 400, a request whose body
	// ended before it was complete.
	CodeRequestUnreadable = "request_unreadable"
	// CodeMethodNotAllowed answers, with status 405, a request that is not a
	// POST.
	CodeMethodNotAllowed = "method_not_allowed"
	// CodeContentTypeUnsupported answers, with status 415, a request whose
	// body is not application/json.
	CodeContentTypeUnsupported = "content_type_unsupported"
	// CodeBadRequest answers, with status 400, a request whose headers the
	// transport does not accept, such as Accept or MCP-Protocol-Version.
	CodeBadRequest = "bad_request"
)

// Warning codes. A warning accompanies a result; it never replaces one.
const (
	// WarnAttestationNotVerified says the server saw that a credential was
	// presented and did not verify it: a protocol step, not access control.
	WarnAttestationNotVerified = "attestation_not_verified"
	// WarnRestrictionsApply says that the unit has processing restrictions,
	// such as no-ai-training, which whoever loads its content has to respect.
	WarnRestrictionsApply = "restrictions_apply"
	// WarnTemporalFilterBypassed says include_all_temporal returned units
	// that may be outside their validity window.
	WarnTemporalFilterBypassed = "temporal_filter_bypassed"
	// WarnUnknownArgument says the client sent an argument the tool does not
	// declare; it was ignored.
	WarnUnknownArgument = "unknown_argument"
	// WarnSourceTrustLower says a unit is from a manifest whose trust tier is
	// below that of the primary manifest.
	WarnSourceTrustLower = "source_trust_lower"
)
