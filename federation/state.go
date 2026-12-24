package federation

// State is where a declared source ended. Its text is the stable code: tests
// and other programs match it, and it never changes once released. Every
// entry of a manifests block ends in exactly one State.
type State string

// The states a source is read in.
const (
	// StateResolvedMirror: the manifest was read from the local_mirror of the
	// entry. The url was not fetched (SPEC §3.6).
	StateResolvedMirror State = "resolved_mirror"
	// StateResolvedURL: the manifest was fetched from the url of the entry.
	StateResolvedURL State = "resolved_url"
)

// The states Declare decides, without reading any other file.
const (
	// StateActive: no rule excludes the entry. Only Declare returns this state;
	// Resolve moves every active entry to another state.
	StateActive State = "active"
	// StateInactiveWindow: the evaluation time is outside the validity window of
	// the entry, or a bound of the window cannot be read. The entry is never
	// fetched (SPEC §3.6 manifests[].temporal, C18).
	StateInactiveWindow State = "inactive_window"
	// StateInactiveSuperseded: the entry names a successor in superseded_by, and
	// the evaluation time is in the validity window of the successor. The entry
	// is never fetched (C18).
	StateInactiveSuperseded State = "inactive_superseded"
	// StateSkippedContext: the caller set an environment, and the context list
	// of the entry does not contain it (SPEC §3.6 manifests[].context).
	StateSkippedContext State = "skipped_context"
	// StateSkippedArchive: the relationship of the entry is archive, and the
	// caller chose to skip archives (SPEC §3.6: "Agents MAY skip").
	StateSkippedArchive State = "skipped_archive"
	// StateDuplicateID: an earlier entry has the same id. The first wins.
	StateDuplicateID State = "duplicate_id"
	// StateIDInvalid: the entry has no id, or the id does not match
	// ^[a-z0-9.\-]+$.
	StateIDInvalid State = "id_invalid"
	// StateEntryMalformed: a limiting field of the entry is empty or not a
	// string, so the limit is unknown. The entry is never fetched. The cause
	// names the field: CausePinUnreadable, CausePolicyUnreadable or
	// CauseSuccessorUnreadable.
	StateEntryMalformed State = "entry_malformed"
	// StateURLInvalid: the entry has no url, or the url cannot be parsed, has no
	// host or contains user information.
	StateURLInvalid State = "url_invalid"
	// StateURLNotHTTPS: the url does not use HTTPS (SPEC §14.3).
	StateURLNotHTTPS State = "url_not_https"
)

// The states the walk decides before a source is read.
const (
	// StateCycle: the url, or its redirect target, is that of the primary
	// manifest or of a manifest on the path from the primary manifest to this
	// entry, or the bytes read are those of the primary manifest. The url is not
	// fetched again (SPEC §14.3).
	StateCycle State = "cycle"
	// StateAlreadyResolved: another entry of the session has the same url and
	// its single read (SPEC §3.6, the diamond), or the url redirects to a
	// manifest of an earlier level. Source.SameAs refers to that entry. Its read
	// may have failed: Result.Holder follows the reference and reports whether
	// the manifest was resolved.
	StateAlreadyResolved State = "already_resolved"
	// StateNotFollowed: the entry is declared by a fetched manifest, and the
	// caller did not request that its manifests block is followed. The entry is
	// only a pointer.
	StateNotFollowed State = "not_followed"
	// StateLimitDepth: the depth of the entry exceeds Limits.MaxDepth (default
	// 5).
	StateLimitDepth State = "limit_depth"
	// StateLimitCount: the session has read Limits.MaxManifests manifests
	// (default 50) or, with the cause CauseLimitRequests, has fewer than two
	// requests of Limits.MaxRequests left.
	StateLimitCount State = "limit_count"
	// StateNotFetched: the entry has no local mirror to read, and its url was
	// not requested: the caller gave no Fetcher or, with the cause
	// CauseFetchNotAllowed, does not allow fetches for the declaring manifest.
	StateNotFetched State = "not_fetched"
)

// The states of a source that could not be read.
const (
	// StateRefusedAddress: the target address is not public. No connection was
	// made. Source.Cause is the reason code of package netguard.
	StateRefusedAddress State = "refused_address"
	// StateRefusedScheme: a redirect target does not use HTTPS.
	StateRefusedScheme State = "refused_scheme"
	// StateRefusedRedirects: a redirect was not followed: the number of
	// redirects exceeds the limit of the fetcher, or the target URL contains
	// user information. The cause gives the reason.
	StateRefusedRedirects State = "refused_redirects"
	// StateRefusedTLS: the TLS handshake failed.
	StateRefusedTLS State = "refused_tls"
	// StateTooLarge: the manifest exceeds Limits.MaxBytes (default 1 MiB).
	StateTooLarge State = "too_large"
	// StateTimedOut: the fetch exceeded Limits.FetchTimeout. A response that was
	// complete only after the timeout has this state too.
	StateTimedOut State = "timed_out"
	// StateNotFound: the server returned status 404 or 410.
	StateNotFound State = "not_found"
	// StateUnauthorized: the server returned status 401 or 403. The federation
	// package sends no credentials.
	StateUnauthorized State = "unauthorized"
	// StateFetchFailed: the fetch failed for any other reason: a DNS failure, a
	// closed connection, an incomplete body, a status other than 200, or a body
	// with a content coding.
	StateFetchFailed State = "fetch_failed"
	// StateCancelled: the context was cancelled, or its deadline passed, before
	// the source was complete.
	StateCancelled State = "cancelled"
	// StateMirrorRefused: the local_mirror is empty or not a string, violates a
	// path rule, or leaves the root directory through a symbolic link. There is
	// no fallback to the url.
	StateMirrorRefused State = "mirror_refused"
	// StateMirrorUnreadable: the local_mirror path exists but cannot be read as
	// a file. There is no fallback to the url.
	StateMirrorUnreadable State = "mirror_unreadable"
)

// The states of a source that was read and is not used.
const (
	// StateMalformed: the bytes are not a manifest: they cannot be parsed, or
	// lack project or units, which a parser must reject (SPEC §7).
	// Source.Diagnostics contains the errors, and Source.Cause the code of the
	// first.
	StateMalformed State = "malformed"
	// StateTooManyUnits: the number of units in the manifest exceeds
	// Limits.MaxUnits (default 10,000).
	StateTooManyUnits State = "too_many_units"
	// StatePinNotSatisfied: Options.EnforcePins is set, and the version_pin of
	// this entry, or of another entry for the same manifest (CausePinElsewhere),
	// is not satisfied. Without that option the source resolves, and Source.Pin
	// contains the warning.
	StatePinNotSatisfied State = "version_pin_not_satisfied"
)

// CodeLimitEntries: entries are not listed, because the session has
// Limits.MaxEntries sources (default 1,000). They are counted in Result.Omitted
// and never read.
const CodeLimitEntries = "limit_entries"

// CodeEntryUnreadable: declarations have no source, because the parser could
// not read them: an entry that is not a mapping, or a manifests value that is
// not a list. They are counted in Declared.Unreadable and Result.Unreadable.
const CodeEntryUnreadable = "entry_unreadable"

// Causes of StateEntryMalformed.
const (
	// CausePinUnreadable: version_pin is empty or is not a string.
	CausePinUnreadable = "version_pin_unreadable"
	// CausePolicyUnreadable: version_policy is empty or is not a string.
	CausePolicyUnreadable = "version_policy_unreadable"
	// CauseSuccessorUnreadable: temporal.superseded_by is empty or is not a
	// string.
	CauseSuccessorUnreadable = "superseded_by_unreadable"
)

// CausePinElsewhere: the source has StatePinNotSatisfied, because the pin of
// another entry for the same manifest is not satisfied. Its own pin is
// satisfied or absent.
const CausePinElsewhere = "version_pin_of_another_entry"

// Resolved reports whether the source was read and its manifest is usable.
func (s State) Resolved() bool {
	return s == StateResolvedMirror || s == StateResolvedURL
}

// States returns every state a source can end in, in the order of the
// constants. StateActive is not among them.
func States() []State {
	return []State{
		StateResolvedMirror, StateResolvedURL,
		StateInactiveWindow, StateInactiveSuperseded, StateSkippedContext, StateSkippedArchive,
		StateDuplicateID, StateIDInvalid, StateEntryMalformed, StateURLInvalid, StateURLNotHTTPS,
		StateCycle, StateAlreadyResolved, StateNotFollowed, StateLimitDepth, StateLimitCount, StateNotFetched,
		StateRefusedAddress, StateRefusedScheme, StateRefusedRedirects, StateRefusedTLS,
		StateTooLarge, StateTimedOut, StateNotFound, StateUnauthorized, StateFetchFailed, StateCancelled,
		StateMirrorRefused, StateMirrorUnreadable,
		StateMalformed, StateTooManyUnits, StatePinNotSatisfied,
	}
}

// Error is a refusal of the arguments of Declare or Resolve. Code is
// stable; the message may change.
type Error struct {
	// Code is one of the Code constants below.
	Code string
	// Detail says more for a person. It is never matched by tests.
	Detail string
}

// Codes of an Error.
const (
	// CodePrimaryMissing: no primary manifest was given.
	CodePrimaryMissing = "primary_missing"
	// CodeInstantInvalid: the evaluation time is absent, or is not a date or a
	// datetime. A caller disables the temporal filter with IncludeAllTemporal. A
	// missing clock is never treated as the current time (C18).
	CodeInstantInvalid = "instant_invalid"
	// CodePrimaryURLInvalid: the URL of the primary manifest is not an HTTPS
	// URL.
	CodePrimaryURLInvalid = "primary_url_invalid"
)

// Error implements the error interface.
func (e *Error) Error() string {
	if e.Detail == "" {
		return e.Code
	}
	return e.Code + ": " + e.Detail
}
