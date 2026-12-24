package federation

// State is where a declared source ended. Its text is the stable code: tests
// and other programs match it, and it never changes once released. Every
// entry of a manifests block ends in exactly one State.
type State string

// The states a source is read in.
const (
	// StateResolvedMirror: the manifest was read from the entry's
	// local_mirror. The url was not fetched (SPEC §3.6).
	StateResolvedMirror State = "resolved_mirror"
	// StateResolvedURL: the manifest was fetched from the entry's url.
	StateResolvedURL State = "resolved_url"
)

// The states Declare decides, without reading any other file.
const (
	// StateActive: nothing rules the entry out. Only Declare returns it;
	// Resolve moves every active entry to another state.
	StateActive State = "active"
	// StateInactiveWindow: the instant is outside the entry's validity
	// window, or a bound of the window cannot be read. Never fetched
	// (SPEC §3.6 manifests[].temporal, C18).
	StateInactiveWindow State = "inactive_window"
	// StateInactiveSuperseded: the entry names a successor in superseded_by
	// and the successor's window holds the instant. Never fetched (C18).
	StateInactiveSuperseded State = "inactive_superseded"
	// StateSkippedContext: the caller named an environment and the entry's
	// context list does not hold it (SPEC §3.6 manifests[].context).
	StateSkippedContext State = "skipped_context"
	// StateSkippedArchive: the entry's relationship is archive and the
	// caller asked to skip archives (SPEC §3.6: "Agents MAY skip").
	StateSkippedArchive State = "skipped_archive"
	// StateDuplicateID: an earlier entry has the same id. The first wins.
	StateDuplicateID State = "duplicate_id"
	// StateIDInvalid: the entry has no id, or one outside ^[a-z0-9.\-]+$.
	StateIDInvalid State = "id_invalid"
	// StateEntryMalformed: a field of the entry that limits what may be
	// loaded was written and is empty or not text, so its limit is not
	// known. Never fetched. The cause names the field: CausePinUnreadable,
	// CausePolicyUnreadable or CauseSuccessorUnreadable.
	StateEntryMalformed State = "entry_malformed"
	// StateURLInvalid: the entry has no url, or one that cannot be parsed,
	// has no host or carries user information.
	StateURLInvalid State = "url_invalid"
	// StateURLNotHTTPS: the url does not use https (SPEC §14.3).
	StateURLNotHTTPS State = "url_not_https"
)

// The states the walk decides before a source is read.
const (
	// StateCycle: the url is the primary manifest's, or that of a manifest
	// on the path from the primary manifest to this entry, or redirects to
	// one of them, or the bytes read are the primary manifest's own. Not
	// fetched again (SPEC §14.3).
	StateCycle State = "cycle"
	// StateAlreadyResolved: another entry of the session has the same url,
	// and that entry was given the one read of it (SPEC §3.6, the diamond),
	// or the url redirects to a manifest an earlier level holds.
	// Source.SameAs points at that entry. The state says that this entry
	// has no manifest of its own, not that the other one has it: the read it
	// points at may have failed. Result.Holder follows the pointer and says
	// which.
	StateAlreadyResolved State = "already_resolved"
	// StateNotFollowed: the entry is declared by a fetched manifest whose
	// manifests block the caller did not ask to follow. It is a pointer and
	// nothing more.
	StateNotFollowed State = "not_followed"
	// StateLimitDepth: the entry is deeper than Limits.MaxDepth.
	StateLimitDepth State = "limit_depth"
	// StateLimitCount: the session already read Limits.MaxManifests
	// manifests, or, with the cause CauseLimitRequests, has fewer than two
	// requests left of Limits.MaxRequests.
	StateLimitCount State = "limit_count"
	// StateNotFetched: the entry has no local mirror to read, and its url was
	// not requested: the caller gave no Fetcher, or, with the cause
	// CauseFetchNotAllowed, does not let the declaring manifest name what is
	// fetched.
	StateNotFetched State = "not_fetched"
)

// The states of a source that could not be read.
const (
	// StateRefusedAddress: the address the connection would go to is not a
	// public one. No connection was made. Source.Cause is the reason code
	// of package netguard.
	StateRefusedAddress State = "refused_address"
	// StateRefusedScheme: a redirect led to a URL that is not https.
	StateRefusedScheme State = "refused_scheme"
	// StateRefusedRedirects: a redirect that is not followed: more of them
	// than the fetcher follows, or one to a URL with user information. The
	// cause says which.
	StateRefusedRedirects State = "refused_redirects"
	// StateRefusedTLS: the TLS handshake failed.
	StateRefusedTLS State = "refused_tls"
	// StateTooLarge: the manifest is larger than Limits.MaxBytes.
	StateTooLarge State = "too_large"
	// StateTimedOut: the fetch took longer than Limits.FetchTimeout. A
	// response that was complete after it is in this state too.
	StateTimedOut State = "timed_out"
	// StateNotFound: the server answered 404 or 410.
	StateNotFound State = "not_found"
	// StateUnauthorized: the server answered 401 or 403. This package sends
	// no credentials.
	StateUnauthorized State = "unauthorized"
	// StateFetchFailed: any other failure of the fetch: a name that does
	// not resolve, a connection that is cut, a body that ends early, a
	// status other than 200, a body in a content coding.
	StateFetchFailed State = "fetch_failed"
	// StateCancelled: the context was cancelled, or its deadline passed,
	// before the source was finished.
	StateCancelled State = "cancelled"
	// StateMirrorRefused: the local_mirror is empty or not text, its path
	// breaks the path rule, or it leaves the root directory through a
	// symbolic link. The url is not fetched in its place.
	StateMirrorRefused State = "mirror_refused"
	// StateMirrorUnreadable: something exists at the local_mirror path and
	// cannot be read as a file. The url is not fetched in its place.
	StateMirrorUnreadable State = "mirror_unreadable"
)

// The states of a source that was read and is not used.
const (
	// StateMalformed: the bytes are not a manifest: they do not parse, or
	// they lack a project or units, without which SPEC §7 has a parser
	// reject a file. Source.Diagnostics holds the errors and Source.Cause
	// the code of the first.
	StateMalformed State = "malformed"
	// StateTooManyUnits: the manifest declares more units than
	// Limits.MaxUnits.
	StateTooManyUnits State = "too_many_units"
	// StatePinNotSatisfied: the caller set Options.EnforcePins, and the
	// version_pin of this entry, or of another entry that names the same
	// manifest (CausePinElsewhere), is not satisfied. Without that option
	// the source resolves and Source.Pin carries the warning.
	StatePinNotSatisfied State = "version_pin_not_satisfied"
)

// CodeLimitEntries is the code for entries that are not listed because the
// session already holds Limits.MaxEntries sources. They are counted in
// Result.Omitted and never read.
const CodeLimitEntries = "limit_entries"

// CodeEntryUnreadable is the code for declarations that have no source
// because the parser could not read them: an entry that is not a mapping, or
// a manifests value that is not a list. They are counted in
// Declared.Unreadable and Result.Unreadable.
const CodeEntryUnreadable = "entry_unreadable"

// Causes of StateEntryMalformed.
const (
	// CausePinUnreadable: version_pin is empty or is not text.
	CausePinUnreadable = "version_pin_unreadable"
	// CausePolicyUnreadable: version_policy is empty or is not text.
	CausePolicyUnreadable = "version_policy_unreadable"
	// CauseSuccessorUnreadable: temporal.superseded_by is empty or is not
	// text.
	CauseSuccessorUnreadable = "superseded_by_unreadable"
)

// CausePinElsewhere is the cause of a source in StatePinNotSatisfied whose
// own pin holds, or that has none: the pin of another entry that names the
// same manifest does not hold.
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
	// CodeInstantInvalid: the instant is absent or is not a date or a
	// datetime. A caller that wants no temporal filter says so with
	// IncludeAllTemporal; a missing clock is never read as "now" (C18).
	CodeInstantInvalid = "instant_invalid"
	// CodePrimaryURLInvalid: the URL given for the primary manifest is not
	// an https URL.
	CodePrimaryURLInvalid = "primary_url_invalid"
)

// Error implements the error interface.
func (e *Error) Error() string {
	if e.Detail == "" {
		return e.Code
	}
	return e.Code + ": " + e.Detail
}
