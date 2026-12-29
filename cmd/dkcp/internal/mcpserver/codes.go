package mcpserver

// Refusal and error codes. A client may match on them: a message can change,
// a code cannot. Where the reference server already names a code, the same
// word is used.
const (
	// CodeUnitNotFound: the id or URI matches no unit, or matches a hidden unit.
	// The response is the same in both cases.
	CodeUnitNotFound = "unit_not_found"
	// CodeTemporallyUnavailable: the unit, or its federation source, is outside
	// its validity window (C18).
	CodeTemporallyUnavailable = "temporally_unavailable"
	// CodeUnitDeprecated: a warning: the returned unit is deprecated, or its
	// discovery.verification_status is deprecated.
	CodeUnitDeprecated = "unit_deprecated"
	// CodeKindNotServable: the unit is a pointer without content, because its
	// kind is skill, service, executable or unknown. The content is not served.
	CodeKindNotServable = "kind_not_servable"
	// CodeRestrictedNotServed: the unit has access: restricted, and the server
	// has no credential check configured. The content is not served.
	CodeRestrictedNotServed = "restricted_not_served"
	// CodeAttestationRequired: the unit has access: restricted, and the client
	// presented no credential, or one that the credential check did not accept
	// (C20).
	CodeAttestationRequired = "attestation_required"
	// CodeContentHashMismatch: the digest of the content differs from the
	// declared content_hash. The content is not served (C12).
	CodeContentHashMismatch = "content_hash_mismatch"
	// CodeContentHashUnsupported: the declared content_hash uses an algorithm
	// that the server does not implement, or is malformed. The content is not
	// served.
	CodeContentHashUnsupported = "content_hash_unsupported"
	// CodeContentTooLarge: the content exceeds the size limit (default 1 MiB).
	CodeContentTooLarge = "content_too_large"
	// CodePathOutsideRoot: the path of the unit leaves the manifest directory.
	CodePathOutsideRoot = "path_outside_root"
	// CodeFileOfPrimary: the file of a unit from a federation source is also the
	// file of a unit of the served manifest. The limits of the served manifest
	// apply to the file, so the content is not served through the federated
	// unit.
	CodeFileOfPrimary = "file_of_primary_unit"
	// CodeContentUnavailable: the file of the unit cannot be read.
	CodeContentUnavailable = "content_unavailable"
	// CodeManifestRefused: the trust tier of a manifest is failed, and the
	// manifest is not served. If it is the primary manifest, the server does not
	// start.
	CodeManifestRefused = "manifest_refused"
	// CodeManifestUntrusted: the server requires the tier trusted, and the tier
	// of the manifest is lower.
	CodeManifestUntrusted = "manifest_untrusted"
	// CodeTemporalQueryConflict: the query combines include_all_temporal with an
	// as_of other than today (SPEC §15.13).
	CodeTemporalQueryConflict = "temporal_query_conflict"
	// CodeInvalidAsOf: the as_of value is not a date or a datetime.
	CodeInvalidAsOf = "invalid_as_of"
	// CodeInvalidArguments: the tool arguments have the wrong type or size.
	CodeInvalidArguments = "invalid_arguments"
	// CodeFiltered: the search has no result, because a filter of the request or
	// a rule of the manifest excludes every unit that can match. It is the code of
	// a hint, not of an error.
	CodeFiltered = "filtered"
	// CodeExcluded: the unit was excluded, and the query engine returned no code
	// that the server can show.
	CodeExcluded = "excluded"
	// CodeInternalError: the request failed inside the server. The details are
	// in the server log and are never sent to the client.
	CodeInternalError = "internal_error"
)

// Codes in the data of a JSON-RPC error, under "code". They are about the
// message or the server and not about a unit.
const (
	// CodeParseError: the message is not JSON in UTF-8.
	CodeParseError = "parse_error"
	// CodeInvalidRequest: the message is JSON but not a JSON-RPC 2.0 message, or
	// is a batch in which two requests have the same id.
	CodeInvalidRequest = "invalid_request"
	// CodeDuplicateKey: the message contains a key twice in one object.
	CodeDuplicateKey = "duplicate_key"
	// CodeMessageTooDeep: the nesting depth of the message exceeds 64 levels.
	CodeMessageTooDeep = "message_too_deep"
	// CodeBatchTooLarge: the batch has more than 16 messages. None of its
	// requests ran.
	CodeBatchTooLarge = "batch_too_large"
	// CodeRequestTooLarge: the message exceeds 1 MiB.
	CodeRequestTooLarge = "request_too_large"
	// CodeCallTimeout: the request exceeded Config.CallTimeout (default 20
	// seconds).
	CodeCallTimeout = "call_timeout"
	// CodeCallCancelled: the request was cancelled: the client disconnected or
	// cancelled it, or the server is stopping.
	CodeCallCancelled = "call_cancelled"
	// CodeServerBusy: the request was rejected, because the limits for running
	// and queued requests are reached.
	CodeServerBusy = "server_busy"
	// CodeAnswerTooLarge: the response exceeded the limit of 16 MiB and was
	// replaced by this error.
	CodeAnswerTooLarge = "answer_too_large"
)

// Codes of a StartError, besides CodeManifestRefused and
// CodeManifestUntrusted. The last three are also the code of a federation
// source that is not served while the server runs.
const (
	// CodeConfigInvalid: the Config contains an invalid value.
	CodeConfigInvalid = "config_invalid"
	// CodeCatalogFailed: the catalog returned an error, timed out or panicked
	// while the server read the manifests and the units.
	CodeCatalogFailed = "catalog_failed"
	// CodeCatalogInvalid: the catalog has no manifest, or its first manifest is
	// not the primary manifest.
	CodeCatalogInvalid = "catalog_invalid"
	// CodeCatalogTooLarge: the catalog has more than 51 manifests or more than
	// 20,000 units.
	CodeCatalogTooLarge = "catalog_too_large"
	// CodeDuplicateUnitID means two units of one manifest have the same id.
	CodeDuplicateUnitID = "duplicate_unit_id"
	// CodeDuplicateManifestID means two manifests, or two entries of the
	// manifests block, have the same id.
	CodeDuplicateManifestID = "duplicate_manifest_id"
	// CodeManifestUndeclared: the manifests block of the primary manifest has no
	// entry for a federation source.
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
	// CodeBearerTokenWeak: the configured bearer token is not 32 to 4,096
	// visible ASCII characters.
	CodeBearerTokenWeak = "bearer_token_weak"
	// CodeOriginInvalid: a configured allowed origin is not scheme://host or
	// scheme://host:port with the scheme http or https.
	CodeOriginInvalid = "origin_invalid"
	// CodeHostInvalid: a configured allowed host is not host or host:port.
	CodeHostInvalid = "host_invalid"
	// CodeHostNotAllowed: status 403: the Host header of the request does not
	// name this server.
	CodeHostNotAllowed = "host_not_allowed"
	// CodeOriginNotAllowed: status 403: the Origin header of the request is not
	// an allowed origin.
	CodeOriginNotAllowed = "origin_not_allowed"
	// CodeUnauthorized: status 401: the request has no valid bearer token.
	CodeUnauthorized = "unauthorized"
	// CodeRequestUnreadable: status 400: the request body ended before it was
	// complete.
	CodeRequestUnreadable = "request_unreadable"
	// CodeMethodNotAllowed: status 405: the request method is not POST.
	CodeMethodNotAllowed = "method_not_allowed"
	// CodeContentTypeUnsupported: status 415: the content type of the request is
	// not application/json.
	CodeContentTypeUnsupported = "content_type_unsupported"
	// CodeBadRequest: status 400: the transport does not accept the request
	// headers, such as Accept or MCP-Protocol-Version.
	CodeBadRequest = "bad_request"
)

// Warning codes. A warning accompanies a result; it never replaces one.
const (
	// WarnAttestationNotVerified: the client presented a credential, and the
	// server did not verify it. The check is a protocol step, not access
	// control.
	WarnAttestationNotVerified = "attestation_not_verified"
	// WarnRestrictionsApply: the unit has processing restrictions, such as
	// no-ai-training, that the consumer of the content must respect.
	WarnRestrictionsApply = "restrictions_apply"
	// WarnTemporalFilterBypassed: a unit was returned under
	// include_all_temporal, although it is outside its validity window. Its
	// content is not served.
	WarnTemporalFilterBypassed = "temporal_filter_bypassed"
	// WarnUnknownArgument: the client sent an argument that the tool does not
	// declare. The argument was ignored.
	WarnUnknownArgument = "unknown_argument"
	// WarnSourceTrustLower: the unit is from a manifest with a lower trust tier
	// than the primary manifest.
	WarnSourceTrustLower = "source_trust_lower"
)
