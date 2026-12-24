package federation

import (
	"slices"
	"strings"

	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/temporal"
)

// Relation is the relationship of a declared manifest to the manifest that
// declares it (SPEC §3.6, manifests[].relationship).
type Relation string

// The relationships of the specification, and the two readings of a field
// that names none of them.
const (
	// RelationNone: the entry declares no relationship.
	RelationNone Relation = ""
	// RelationChild: the sub-manifest depends on the declaring manifest's
	// context.
	RelationChild Relation = "child"
	// RelationFoundation: the sub-manifest provides knowledge the declaring
	// manifest builds on.
	RelationFoundation Relation = "foundation"
	// RelationGoverns: the sub-manifest holds policies that govern the
	// declaring manifest.
	RelationGoverns Relation = "governs"
	// RelationPeer: the two are at the same level.
	RelationPeer Relation = "peer"
	// RelationArchive: the sub-manifest is historical.
	RelationArchive Relation = "archive"
	// RelationUnknown: the entry writes a value outside the vocabulary, or
	// one that is not text. Entry.RelationText holds what was written.
	RelationUnknown Relation = "unknown"
)

// Governs reports whether the relationship is exactly governs. It is the
// reading for anything the relationship grants: a value that cannot be read
// gives the sub-manifest no authority over the declaring one.
func (r Relation) Governs() bool { return r == RelationGoverns }

// MayGovern reports whether the relationship is governs or cannot be read.
// It is the reading for anything the relationship limits: a governing
// manifest can set a floor on the requirements of the one it governs (C21),
// and a misspelt "governs" must not remove that floor. An unknown value is
// read as the most restrictive one in each direction (rule R3 of
// docs/spec-findings.md).
func (r Relation) MayGovern() bool { return r == RelationGoverns || r == RelationUnknown }

func relationOf(o manifest.Opt[string]) (Relation, string) {
	if o.IsAbsent() {
		return RelationNone, ""
	}
	text, ok := o.Get()
	if !ok {
		return RelationUnknown, o.Raw()
	}
	switch r := Relation(text); r {
	case RelationChild, RelationFoundation, RelationGoverns, RelationPeer, RelationArchive:
		return r, text
	}
	return RelationUnknown, text
}

// Entry is one entry of a manifests block with everything that can be
// decided about it without reading another file.
type Entry struct {
	// Index is the position of the entry among the entries of the manifests
	// list that could be read. An entry that is not a mapping has no Entry
	// and no index (Declared.Unreadable), so after such an entry Index is
	// smaller than the position in the file; Line and Column are exact.
	Index int
	// Line and Column are the source position of the entry, zero when the
	// manifest was built in code.
	Line, Column int
	// ID is the id as written. It is the name units of this source are
	// grouped under; it is local to the declaring manifest.
	ID string
	// URL is the url as written.
	URL string
	// Identity is the URL in the form the visited set compares; see
	// Identity. It is "" when the URL cannot be fetched.
	Identity string
	// Label is the label as written.
	Label string
	// Relation is the relationship, read fail-safe; RelationText is what
	// was written.
	Relation     Relation
	RelationText string
	// UpdateFrequency is update_frequency as written. This package does
	// not act on it: the specification defines no cache.
	UpdateFrequency string
	// LocalMirror is local_mirror as written: a path relative to the
	// declaring manifest, with forward slashes on every system. A value the
	// parser refused by the path rule is kept here as written, so that
	// Resolve refuses it too and does not fetch the url in its place.
	LocalMirror string
	// MirrorUnreadable is true when local_mirror was written with a value
	// that is not text, or with an empty text. Which file was meant is not
	// known.
	MirrorUnreadable bool
	// Pin is the version expectation.
	Pin Pin
	// Window is the validity window of the entry. HasWindow is false when
	// the entry has no temporal block, which makes it valid at any time.
	Window    temporal.Window
	HasWindow bool
	// SupersededBy is temporal.superseded_by as written. A value that is
	// empty or is not text is StateEntryMalformed.
	SupersededBy string
	// Context is the context list, and nil when the entry has none.
	Context []string
	// Ref is the entry as the model holds it, for the fields this package
	// passes on and does not use: auth and agent_identity.
	Ref manifest.ManifestRef
	// State is StateActive, or the state that rules the entry out.
	State State
	// Cause is the code of the field that cannot be read, for
	// StateEntryMalformed, and "" for every other state.
	Cause string
	// Detail says more about State for a person. It is never matched by
	// tests.
	Detail string
}

// DeclareOptions are the inputs of Declare beside the manifest.
type DeclareOptions struct {
	// At is the effective date: as_of when a request has one, otherwise
	// today in UTC (C18), as temporal.Day(now). It is required unless
	// IncludeAllTemporal is set; an absent or invalid value is an error and
	// is never read as "now".
	At temporal.Bound
	// IncludeAllTemporal switches the window and supersession filter off
	// (SPEC §15.13, C18 c).
	IncludeAllTemporal bool
	// Environment is the environment the caller runs in, such as "prod".
	// When it is set, an entry whose context list does not hold it is
	// skipped; an entry with no context always qualifies. Empty selects
	// every entry (SPEC §3.6 manifests[].context).
	Environment string
	// SkipArchive skips entries with relationship archive.
	SkipArchive bool
	// PrimaryURL is the URL the declaring manifest is served at, when the
	// caller knows it. An entry with the same Identity names the manifest
	// itself and gets StateCycle.
	PrimaryURL string
	// MaxEntries is the largest number of entries returned. Zero means
	// DefaultMaxEntries. Entries past it are counted in Declared.Omitted.
	MaxEntries int
}

// Declared is the result of Declare.
type Declared struct {
	// Entries are the entries of the manifests block, in the order written.
	Entries []Entry
	// Omitted is the number of entries past MaxEntries (code
	// CodeLimitEntries). They are read, and the states of the entries
	// returned take account of them: a limit of this package on the length
	// of a list does not make a superseded entry current.
	Omitted int
	// Unreadable is the number of declarations that are in neither count
	// (code CodeEntryUnreadable): the entries that are not mappings, or 1
	// when manifests was written and is not a list. What they declare is not
	// known.
	Unreadable int
}

// Active returns the entries with StateActive, in the order written.
func (d Declared) Active() []Entry {
	var out []Entry
	for _, e := range d.Entries {
		if e.State == StateActive {
			out = append(out, e)
		}
	}
	return out
}

// Declare reads the manifests block of m and decides, for each entry, what
// can be decided without reading another file. The first rule that applies
// gives the state:
//
//  1. An id that is missing or outside ^[a-z0-9.\-]+$ is StateIDInvalid.
//  2. A url that is missing, is not https or cannot be requested is
//     StateURLInvalid or StateURLNotHTTPS.
//  3. An id used by an earlier entry is StateDuplicateID: the first wins.
//  4. An entry whose version_pin or version_policy was written and is empty
//     or not text is StateEntryMalformed: what its author expects of the
//     manifest is not known. A text that is not a version, or not one of the
//     three policies, can be read, and CheckPin says what it means.
//  5. An entry whose window does not hold the effective date is
//     StateInactiveWindow. A bound that cannot be read never holds it.
//  6. An entry whose superseded_by was written and is empty or not text is
//     StateEntryMalformed: which entry replaces it cannot be found out.
//  7. An entry whose superseded_by names an entry whose own window holds the
//     effective date is StateInactiveSuperseded. Only the successor's window
//     is asked, as the specification defines "temporally included"; a chain
//     a -> b -> c with every window open therefore leaves only c. A
//     superseded_by that names no entry supersedes nothing.
//  8. With an Environment, an entry whose context does not hold it is
//     StateSkippedContext.
//  9. With SkipArchive, an archive entry is StateSkippedArchive.
//  10. An entry whose url is the PrimaryURL is StateCycle.
//
// Every other entry is StateActive. IncludeAllTemporal switches rules 5, 6
// and 7 off.
//
// The error is an *Error: CodePrimaryMissing, CodeInstantInvalid or
// CodePrimaryURLInvalid.
func Declare(m *manifest.Manifest, o DeclareOptions) (Declared, error) {
	if m == nil {
		return Declared{}, &Error{Code: CodePrimaryMissing}
	}
	if !o.IncludeAllTemporal && !o.At.Valid() {
		return Declared{}, &Error{Code: CodeInstantInvalid, Detail: "the effective date is absent or cannot be read"}
	}
	primary := ""
	if o.PrimaryURL != "" {
		identity, state, detail := Identity(o.PrimaryURL)
		if state != "" {
			return Declared{}, &Error{Code: CodePrimaryURLInvalid, Detail: detail}
		}
		primary = identity
	}
	limit := o.MaxEntries
	if limit <= 0 {
		limit = DefaultMaxEntries
	}

	refs := m.Manifests.Value()
	d := Declared{Entries: make([]Entry, len(refs)), Unreadable: unreadableEntries(m)}
	first := make(map[string]int, len(refs))
	for i, ref := range refs {
		e := &d.Entries[i]
		*e = Entry{
			Index: i, Line: ref.Line, Column: ref.Column,
			ID: ref.ID.Value(), URL: ref.URL.Value(), Label: ref.Label.Value(),
			UpdateFrequency: ref.UpdateFrequency.Value(), LocalMirror: ref.LocalMirror.Value(),
			Ref: ref, State: StateActive,
		}
		if ref.LocalMirror.IsInvalid() {
			// Written and not usable. The parser reports it; here it must
			// not read as "no mirror", or the url would be fetched where
			// the author asked for a local file.
			raw := ref.LocalMirror.Raw()
			if code, _ := manifest.CheckPath(raw); code != "" {
				e.LocalMirror = raw
			} else {
				e.MirrorUnreadable = true
			}
		}
		if emptyText(ref.LocalMirror) {
			e.LocalMirror, e.MirrorUnreadable = "", true
		}
		e.Relation, e.RelationText = relationOf(ref.Relationship)
		if pin, ok := ref.VersionPin.Get(); ok {
			declared := ref.VersionPolicy.Value()
			if ref.VersionPolicy.IsInvalid() {
				declared = ref.VersionPolicy.Raw()
			}
			e.Pin = Pin{Version: pin, Policy: policyOf(declared), Declared: declared}
		}
		if !ref.Temporal.IsAbsent() {
			e.HasWindow = true
			window := ref.Temporal.Value()
			e.Window = temporal.Window{From: boundOf(window.ValidFrom), Until: boundOf(window.ValidUntil)}
			if ref.Temporal.IsInvalid() {
				// The block is written and is not a mapping: nothing in
				// it can be read, so it never holds any date.
				e.Window.From = unreadable()
			}
			e.SupersededBy = window.SupersededBy.Value()
		}
		if !ref.Context.IsAbsent() {
			e.Context = append([]string{}, ref.Context.Value()...)
		}
		if e.ID != "" {
			if _, seen := first[e.ID]; !seen {
				first[e.ID] = i
			}
		}
	}

	for i := range d.Entries {
		e := &d.Entries[i]
		identity, urlState, urlDetail := Identity(e.URL)
		e.Identity = identity
		switch {
		case !isLocalID(e.ID):
			e.State, e.Detail = StateIDInvalid, "the id must match ^[a-z0-9.\\-]+$"
		case urlState != "":
			e.State, e.Detail = urlState, urlDetail
		case first[e.ID] != i:
			e.State, e.Detail = StateDuplicateID, "the id is used by an earlier entry"
		case unreadableText(e.Ref.VersionPin):
			e.State, e.Cause, e.Detail = StateEntryMalformed, CausePinUnreadable, "version_pin is empty or is not text"
		case unreadableText(e.Ref.VersionPolicy):
			e.State, e.Cause, e.Detail = StateEntryMalformed, CausePolicyUnreadable, "version_policy is empty or is not text"
		case !o.IncludeAllTemporal && e.HasWindow && !e.Window.ActiveOn(o.At):
			e.State, e.Detail = StateInactiveWindow, "the effective date is outside the validity window"
		case !o.IncludeAllTemporal && unreadableText(e.Ref.Temporal.Value().SupersededBy):
			e.State, e.Cause, e.Detail = StateEntryMalformed, CauseSuccessorUnreadable, "superseded_by is empty or is not text"
		case !o.IncludeAllTemporal && supersededAt(d.Entries, first, e, o.At):
			e.State, e.Detail = StateInactiveSuperseded, "the successor "+e.SupersededBy+" is valid on the effective date"
		case o.Environment != "" && e.Context != nil && !slices.Contains(e.Context, o.Environment):
			e.State, e.Detail = StateSkippedContext, "the context list does not hold "+o.Environment
		case o.SkipArchive && e.Relation == RelationArchive:
			e.State, e.Detail = StateSkippedArchive, "an archive, and archives are skipped"
		case primary != "" && identity == primary:
			e.State, e.Detail = StateCycle, "the url is the declaring manifest's own"
		}
	}
	// The list is cut last: an entry past the limit can be the successor of
	// one before it. The copy lets go of the entries that are not returned.
	if len(d.Entries) > limit {
		d.Omitted = len(d.Entries) - limit
		d.Entries = append([]Entry(nil), d.Entries[:limit]...)
	}
	return d, nil
}

// emptyText reports whether a field was written as a text with nothing in
// it but white space.
func emptyText(o manifest.Opt[string]) bool {
	text, ok := o.Get()
	return ok && strings.TrimSpace(text) == ""
}

// unreadableText reports whether a field was written and says nothing: its
// value is not text, or is empty. That is never the same as a field that
// was not written, which has a default.
func unreadableText(o manifest.Opt[string]) bool { return o.IsInvalid() || emptyText(o) }

// supersededAt reports whether e names a successor whose own window holds
// the date. The successor is the first entry with that id. Whether the
// successor is itself superseded, or can be fetched at all, is not asked:
// the specification defines the exclusion by the successor being
// "temporally included", which is a statement about its window only.
func supersededAt(entries []Entry, first map[string]int, e *Entry, at temporal.Bound) bool {
	if e.SupersededBy == "" {
		return false
	}
	i, ok := first[e.SupersededBy]
	if !ok {
		return false
	}
	successor := &entries[i]
	return !successor.HasWindow || successor.Window.ActiveOn(at)
}

// boundOf reads one end of a window. An end that is not written is open.
// An end that is written and cannot be read is kept as invalid, so the
// window never holds any date (rule R3).
func boundOf(o manifest.Opt[string]) temporal.Bound {
	if o.IsAbsent() {
		return temporal.Bound{}
	}
	text, ok := o.Get()
	if !ok || text == "" {
		return unreadable()
	}
	b, _ := temporal.ParseBound(text)
	return b
}

// unreadable returns an invalid Bound: one that is present and holds no
// date.
func unreadable() temporal.Bound {
	b, _ := temporal.ParseBound("unreadable")
	return b
}

// isLocalID reports whether id matches ^[a-z0-9.\-]+$ (SPEC §3.6).
func isLocalID(id string) bool {
	if id == "" {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !(c >= 'a' && c <= 'z') && !(c >= '0' && c <= '9') && c != '.' && c != '-' {
			return false
		}
	}
	return true
}
