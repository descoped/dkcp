package federation

import (
	"context"
	"errors"
	"math"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/internal/rootfs"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/temporal"
)

// The limits of a session. The first five are the specification's; the
// others are this implementation's, because the specification has none.
const (
	// DefaultMaxDepth is the deepest entry that is read, counted in hops
	// from the primary manifest: an entry of the primary manifest is at
	// depth 1. SPEC §14.3: "Parsers SHOULD enforce a maximum remote fetch
	// depth. The RECOMMENDED default is 5."
	DefaultMaxDepth = 5
	// DefaultMaxManifests is the largest number of manifests a session
	// reads, the primary manifest not counted. SPEC §3.6: "Parsers MUST
	// enforce a maximum of unique manifests per session. RECOMMENDED
	// default: 50."
	DefaultMaxManifests = 50
	// DefaultMaxBytes is the largest manifest read, 1 MiB. SPEC §3.6:
	// "Remote manifests larger than 1 MB SHOULD be rejected".
	DefaultMaxBytes int64 = 1 << 20
	// DefaultMaxUnits is the largest number of units in a manifest that is
	// read. SPEC §3.6: "Remote manifests containing more than 10,000 units
	// SHOULD be rejected".
	DefaultMaxUnits = 10_000
	// DefaultFetchTimeout bounds one fetch. SPEC §3.6: "Parsers MUST
	// enforce a timeout on remote manifest fetches. RECOMMENDED default:
	// 10 seconds."
	DefaultFetchTimeout = 10 * time.Second

	// DefaultMaxRequests is the largest number of requests a session makes
	// through its Fetcher, signature envelopes included: two for each of
	// DefaultMaxManifests manifests, the manifest and its envelope (SPEC
	// §16.2a). The specification counts manifests only; the number is
	// dkcp's.
	DefaultMaxRequests = 2 * DefaultMaxManifests
	// DefaultMaxEntries is the largest number of sources a session lists.
	// It is dkcp's: a manifest of 1 MiB can declare tens of thousands of
	// entries, and each would take a record.
	DefaultMaxEntries = 1000
	// DefaultConcurrency is the number of sources read at the same time.
	// It is dkcp's.
	DefaultConcurrency = 4
	// MaxSignatureBytes is the largest signature file read, the size limit
	// of a signature envelope (SPEC §16.2a, strict parsing rule 1).
	MaxSignatureBytes int64 = 65536
	// DefaultPrimaryPath is the path of the primary manifest inside the
	// root directory when the caller names none.
	DefaultPrimaryPath = "knowledge.yaml"
)

// Limits bound a session. A zero field takes its default. There is no
// total time limit here: the context of Resolve carries the deadline of the
// session.
//
// The network cost of a session is bounded by one number, MaxRequests. With
// the defaults a session reads at most 50 manifests and asks for at most 50
// signature envelopes, 100 requests in all. A request is one call to the
// Fetcher. HTTPFetcher follows at most five redirects in one call, so that
// is at most 600 HTTP requests on the wire.
type Limits struct {
	// MaxDepth is the deepest entry read; see DefaultMaxDepth.
	MaxDepth int
	// MaxManifests is the largest number of manifests read. A source that
	// fails counts: the attempt was made.
	MaxManifests int
	// MaxRequests is the largest number of requests made through the
	// Fetcher in the session, for manifests and for signature envelopes
	// together. Zero means twice MaxManifests: one request for each
	// manifest and one for its envelope, which is the most a session can
	// use, so the default never refuses an entry that MaxManifests allows.
	//
	// A lower value is kept by planning: an entry is read only when two
	// requests are left for it, and otherwise ends in StateLimitCount with
	// the cause CauseLimitRequests. What a source did not use (it was read
	// from a mirror, or it failed before its envelope was asked for) is
	// given back when its level has been read. Result.Requests is the
	// number that were made.
	MaxRequests int
	// MaxBytes is the largest manifest, from a mirror or from a URL.
	MaxBytes int64
	// MaxUnits is the largest number of units in a manifest that is read,
	// from a mirror or from a URL.
	MaxUnits int
	// FetchTimeout bounds each fetch: the manifest, and separately its
	// signature file. It runs to the last byte of the body: a response
	// that is complete after it is not used.
	FetchTimeout time.Duration
	// MaxEntries is the largest number of sources listed. Entries past it
	// are counted in Result.Omitted.
	MaxEntries int
	// Concurrency is the number of sources read at the same time.
	Concurrency int
}

// requestsPerSource is the most requests one source makes: one for its
// manifest and one for its signature envelope.
const requestsPerSource = 2

// CauseLimitRequests is the cause of a source in StateLimitCount that was
// not read because fewer than two requests were left of Limits.MaxRequests.
const CauseLimitRequests = "limit_requests"

// CauseFetchNotAllowed is the cause of a source in StateNotFetched whose url
// was not requested because Options.MayFetch refused its declaring manifest.
const CauseFetchNotAllowed = "fetch_not_allowed"

func (l Limits) withDefaults() Limits {
	if l.MaxDepth <= 0 {
		l.MaxDepth = DefaultMaxDepth
	}
	if l.MaxManifests <= 0 {
		l.MaxManifests = DefaultMaxManifests
	}
	if l.MaxRequests <= 0 {
		l.MaxRequests = math.MaxInt
		if l.MaxManifests <= math.MaxInt/requestsPerSource {
			l.MaxRequests = requestsPerSource * l.MaxManifests
		}
	}
	if l.MaxBytes <= 0 {
		l.MaxBytes = DefaultMaxBytes
	}
	if l.MaxUnits <= 0 {
		l.MaxUnits = DefaultMaxUnits
	}
	if l.FetchTimeout <= 0 {
		l.FetchTimeout = DefaultFetchTimeout
	}
	if l.MaxEntries <= 0 {
		l.MaxEntries = DefaultMaxEntries
	}
	if l.Concurrency <= 0 {
		l.Concurrency = DefaultConcurrency
	}
	return l
}

// Primary is the manifest a session starts from.
type Primary struct {
	// Manifest is the parsed manifest. Required. Resolve never changes it.
	Manifest *manifest.Manifest
	// URL is where the manifest is served, when the caller knows it. An
	// entry anywhere in the graph that names it is a cycle.
	URL string
	// Path is the path of the manifest file inside Options.Root, with
	// forward slashes. A local_mirror is relative to its directory. Empty
	// means DefaultPrimaryPath.
	Path string
}

// Options are the inputs of Resolve beside the primary manifest.
type Options struct {
	// At, IncludeAllTemporal, Environment and SkipArchive are as in
	// DeclareOptions. They apply to every manifest of the session.
	At                 temporal.Bound
	IncludeAllTemporal bool
	Environment        string
	SkipArchive        bool

	// Root is the directory local mirrors are read in: the directory of
	// the primary manifest or one above it. With no Root, no mirror is
	// consulted.
	Root *os.Root
	// Fetcher fetches URLs. With no Fetcher, a source without a local
	// mirror ends in StateNotFetched and no connection is opened.
	Fetcher Fetcher

	// Follow decides, for one resolved source, whether the entries of its
	// own manifests block are read too. It is where a caller applies its
	// trust decision: the source carries the digest, the signature bytes
	// and the URL for it. Follow is called on the goroutine that called
	// Resolve, one source at a time, in the order of Result.Sources.
	//
	// With no Follow, only the entries of the primary manifest are read.
	// That is the reading of SPEC §16.4 for a caller that has made no
	// trust decision: "Renderers MUST NOT auto-traverse federation edges
	// from manifests below trusted tier." A caller that wants the "full
	// transitive graph" of §3.6 passes FollowAll.
	Follow func(Source) bool

	// MayFetch decides, for one declaring manifest, whether the urls of its
	// entries may be requested. declaring is nil for the primary manifest and
	// otherwise a resolved source, which the function must not change. An
	// entry whose url may not be requested is still read from its local
	// mirror; without one it ends in StateNotFetched with the cause
	// CauseFetchNotAllowed. MayFetch is called as Follow is, once for each
	// manifest whose entries are read, after Follow.
	//
	// It is where a caller applies the rule of SPEC §16.4 to the network
	// alone: a manifest below the trusted tier does not choose which hosts
	// are contacted, and its mirrors, which are files of the project, can be
	// read all the same (finding FD27). With no MayFetch every entry that is
	// read may be fetched. It has no effect without a Fetcher.
	MayFetch func(declaring *Source) bool

	// EnforcePins makes a version pin that is not satisfied end the source
	// in StatePinNotSatisfied, with its manifest withheld. The default is
	// the specification's: the source resolves and Source.Pin carries the
	// warning.
	//
	// The pins of all entries that name one manifest count, whichever of
	// them it was read for: one pin that does not hold withholds the
	// manifest from every entry that names it, also when that entry comes
	// later or further down. An entry the session does not act on (not
	// active, not followed, past a limit) has no say. Only the manifest is
	// withheld. When the pin stands further down than the manifest, the
	// manifest's own entries have been read by then, and those sources keep
	// their state; Source.Parent leads to the withheld one.
	//
	// Under EnforcePins a version_policy that was written and is not one
	// of the three values is read as exact (Pin.Enforced). Without it such
	// a value is compatible, as SPEC §3.6 says.
	EnforcePins bool

	// Limits bound the session.
	Limits Limits
}

// FollowAll is a Follow that reads the manifests block of every resolved
// source, within the limits.
func FollowAll(Source) bool { return true }

// SignatureState says what is known about the signature file of a source.
type SignatureState string

// The states of a signature file.
const (
	// SignatureNotChecked: the source did not resolve, so no signature
	// file was looked for.
	SignatureNotChecked SignatureState = ""
	// SignatureFound: Source.Signature holds the bytes of the file.
	SignatureFound SignatureState = "signature_found"
	// SignatureAbsent: there is no signature file: no file beside the
	// mirror, or a 404 or 410 at the signature URL.
	SignatureAbsent SignatureState = "signature_absent"
	// SignatureUnavailable: whether there is a signature file could not be
	// found out. It is not the same as absent: a caller must not tier such
	// a source as unsigned on this evidence.
	SignatureUnavailable SignatureState = "signature_unavailable"
)

// Source is one declared entry and what became of it.
type Source struct {
	// Entry is the declaration.
	Entry Entry
	// Parent is the index in Result.Sources of the source whose manifest
	// declares this entry, and PrimaryIndex for an entry of the primary
	// manifest.
	Parent int
	// Depth is the number of hops from the primary manifest, from 1.
	Depth int
	// State is the one state the source ended in.
	State State
	// Cause is the code from the layer below, when there is one: a reason
	// code of package netguard, "http_503", a path code, a PinCode, the code
	// of the first error in Diagnostics.
	Cause string
	// Detail says more for a person. It is never matched by tests.
	Detail string
	// SameAs is, for StateAlreadyResolved and StateCycle, the index of the
	// source that was given the read of the same manifest, and PrimaryIndex
	// when that is the primary manifest. It is PrimaryIndex in every other
	// state. The source it names may have failed; see Result.Holder.
	SameAs int

	// MirrorPath is the path inside the root the bytes were read from,
	// when they came from a local mirror.
	MirrorPath string
	// MirrorIgnored is true when the entry declares a local_mirror that
	// was not consulted: the declaring manifest was itself fetched, or the
	// caller gave no root directory.
	MirrorIgnored bool
	// RetrievedFrom is the URL the bytes came from, after redirects, when
	// they were fetched. It is the origin a trust decision uses.
	RetrievedFrom string
	// ContentType is the Content-Type header of a fetched manifest. It is
	// recorded and not judged.
	ContentType string
	// Digest is the SHA-256 digest of the bytes that were read, also when
	// they turned out not to be a manifest.
	Digest integrity.Digest
	// Manifest is the parsed manifest of a resolved source, and nil in
	// every other state. Its units are this source's own.
	Manifest *manifest.Manifest
	// Diagnostics are the findings of parsing the bytes, the error for a
	// project or units that are not there, and the warning
	// diag.FederationCompositionNotRead for a resolved manifest whose
	// includes were not read; see Units.
	Diagnostics []diag.Diagnostic
	// Pin is the outcome of the entry's own version pin. It is compared
	// too when the manifest was read for another entry (StateAlreadyResolved,
	// StateCycle), with the version that was read there.
	Pin PinResult

	// Signature holds the bytes of the signature file when SignatureState
	// is SignatureFound. They are not parsed or verified here.
	Signature []byte
	// SignatureState says whether a signature file was found.
	SignatureState SignatureState
	// SignatureFrom is the URL, or the path inside the root, where the
	// signature file was looked for.
	SignatureFrom string
	// SignatureCause says why the signature is unavailable.
	SignatureCause string

	data []byte
	// requests is the number of requests made for this source.
	requests int
}

// Bytes returns the bytes that were read for the source: exactly what a
// signature covers. It is nil when nothing was read for this entry. In
// StateAlreadyResolved and StateCycle that is the usual case, and the bytes
// are with the source Result.Holder names; it is not nil when only the read
// itself showed that the manifest is held already: the bytes were the
// primary manifest's, or a redirect led to a URL the session had read. The
// caller must not change them.
func (s *Source) Bytes() []byte { return s.data }

// Units returns the units of a resolved source as a consumer reads them,
// and nil in every other state. They belong to this source: an id here
// says nothing about a unit with the same id in another source.
//
// They are the units the file itself declares. A composition block is not
// resolved here: when the manifest has includes, the units they supply are
// missing from the list, and Source.Diagnostics has the warning
// diag.FederationCompositionNotRead.
//
// A source in StateAlreadyResolved has none of its own, so that the units
// of one manifest are not counted twice. There is one exception: two
// entries of the same level whose different urls lead to one manifest
// through a redirect are both read, and both have its units. Their
// RetrievedFrom is then the same (finding FD3).
func (s *Source) Units() []manifest.Unit {
	if s.Manifest == nil || !s.State.Resolved() {
		return nil
	}
	return s.Manifest.EffectiveUnits()
}

// Result is the outcome of a session.
type Result struct {
	// Sources holds one record per declared entry: the entries of the
	// primary manifest in the order written, then the entries of each
	// resolved source of that level, in the order of those sources, and
	// so on level by level. The order does not depend on timing.
	Sources []Source
	// Omitted is the number of entries not listed because the session
	// already held Limits.MaxEntries sources (code CodeLimitEntries).
	Omitted int
	// Unreadable is the number of declarations that have no source because
	// they could not be read: entries that are not mappings, and manifests
	// values that are not a list, in the primary manifest and in every
	// resolved source (code CodeEntryUnreadable). When it is not zero, the
	// graph is not all that was declared.
	Unreadable int
	// Read is the number of manifests the session read or tried to read:
	// what Limits.MaxManifests counts.
	Read int
	// Requests is the number of requests made through the Fetcher, for
	// manifests and for signature envelopes: what Limits.MaxRequests
	// bounds. It is never larger than that limit.
	Requests int
}

// Counts returns the number of sources in each state.
func (r *Result) Counts() map[State]int {
	counts := map[State]int{}
	for i := range r.Sources {
		counts[r.Sources[i].State]++
	}
	return counts
}

// Children returns the indexes of the sources declared by the source at
// parent, in the order written. A parent of PrimaryIndex gives the entries
// of the primary manifest.
func (r *Result) Children(parent int) []int {
	var out []int
	for i := range r.Sources {
		if r.Sources[i].Parent == parent {
			out = append(out, i)
		}
	}
	return out
}

// Holder follows Source.SameAs from the source at index to the source that
// was given the read of its manifest, and reports whether that read gave a
// manifest.
//
// For a source that was read itself, holder is index. For a source in
// StateAlreadyResolved or StateCycle it is the source SameAs leads to, and
// PrimaryIndex when that is the primary manifest, which the caller holds.
// resolved is true for the primary manifest and for a holder in a resolved
// state. It is false when the one read of the manifest failed: then no
// entry of the session has it, and the state of the holder says why.
//
// An index outside Result.Sources gives PrimaryIndex and false.
func (r *Result) Holder(index int) (holder int, resolved bool) {
	if index < 0 || index >= len(r.Sources) {
		return PrimaryIndex, false
	}
	// A pointer leads to a source that was planned earlier, so the walk
	// ends; the count is a second guard.
	for range r.Sources {
		s := &r.Sources[index]
		if s.State != StateAlreadyResolved && s.State != StateCycle {
			break
		}
		if s.SameAs == PrimaryIndex {
			return PrimaryIndex, true
		}
		index = s.SameAs
	}
	return index, r.Sources[index].State.Resolved()
}

// CodePrimaryPathInvalid: Primary.Path breaks the path rule.
const CodePrimaryPathInvalid = "primary_path_invalid"

// Resolve reads the manifests the primary manifest declares.
//
// For each active entry, in this order: when the entry has a local_mirror,
// a root directory was given and the file exists, the manifest is read from
// it and the url is not fetched, whatever the file turns out to hold.
// Otherwise the url is fetched through the Fetcher. Then, where the
// manifest was fetched, the signature file is looked for at the URL the
// bytes came from with ".sig" added to its path, and for a mirror in the
// file beside it.
//
// The walk goes level by level. Which entry reads a URL, which entries are
// a cycle or already resolved, and which fall outside the limits is decided
// in declaration order before any of the level is read, so the result does
// not depend on which fetch finishes first. The sources of a level are read
// at the same time, at most Limits.Concurrency of them.
//
// When ctx is done, nothing more is started; every source that was not
// finished ends in StateCancelled, and Resolve returns once the fetches
// that were running have stopped. No goroutine outlives the call.
//
// The error is an *Error and is about the arguments only. A source that
// fails is never an error of the session.
func Resolve(ctx context.Context, p Primary, o Options) (*Result, error) {
	if p.Manifest == nil {
		return nil, &Error{Code: CodePrimaryMissing}
	}
	lim := o.Limits.withDefaults()
	primaryPath := p.Path
	if primaryPath == "" {
		primaryPath = DefaultPrimaryPath
	}
	if code, problem := manifest.CheckPath(primaryPath); code != "" {
		return nil, &Error{Code: CodePrimaryPathInvalid, Detail: problem}
	}
	w := &walk{
		lim:      lim,
		opts:     o,
		res:      &Result{},
		visited:  map[string]int{},
		withheld: map[string]bool{},
		escape:   rootfs.EscapeError(o.Root),
		version:  p.Manifest.Version.Value(),
	}
	declared, err := Declare(p.Manifest, w.declareOptions(p.URL, lim.MaxEntries))
	if err != nil {
		return nil, err
	}
	if p.URL != "" {
		identity, _, _ := Identity(p.URL)
		w.visited[identity] = primaryIndex
	}
	if doc := p.Manifest.Document(); doc != nil {
		w.primaryDigest, _ = integrity.Sum(integrity.SHA256, doc.Bytes())
	}
	w.res.Omitted, w.res.Unreadable = declared.Omitted, declared.Unreadable

	level := []batch{{
		parent: primaryIndex, depth: 1, entries: declared.Entries,
		local: true, dir: path.Dir(path.Clean(primaryPath)), follow: true, fetch: w.mayFetch(nil),
	}}
	for len(level) > 0 {
		tasks := w.plan(ctx, level)
		w.run(ctx, tasks)
		level = w.next(ctx, tasks)
	}
	return w.res, nil
}

// PrimaryIndex stands for the primary manifest where the index of a source
// is expected: in Source.Parent, in Source.SameAs and in Result.Holder.
const PrimaryIndex = -1

// primaryIndex is PrimaryIndex under the name the walk uses.
const primaryIndex = PrimaryIndex

// batch is the manifests block of one manifest, waiting to be read.
type batch struct {
	// parent is the source that declares the entries.
	parent  int
	depth   int
	entries []Entry
	// local is true when the declaring manifest was read from the file
	// system: only then are its local mirrors consulted. dir is its
	// directory inside the root.
	local bool
	dir   string
	// follow is false when the caller did not ask to read these entries.
	follow bool
	// fetch is false when Options.MayFetch refused the declaring manifest.
	fetch bool
}

// mayFetch reports whether the urls that a manifest declares may be
// requested.
func (w *walk) mayFetch(declaring *Source) bool {
	return w.opts.Fetcher == nil || w.opts.MayFetch == nil || w.opts.MayFetch(declaring)
}

// task is one source that the plan gave a read.
type task struct {
	index int
	local bool
	dir   string
	fetch bool
}

type walk struct {
	lim  Limits
	opts Options
	res  *Result
	// visited maps the Identity of every URL the session gave a read to
	// the source that holds it.
	visited map[string]int
	// start is the index of the first source of the level being read.
	start int
	// pins holds, by the source that reads a manifest, the pins of the
	// other entries of its level with the same URL. They are known before
	// the read, so the manifest is judged once by all of them.
	pins map[int][]Pin
	// withheld holds the manifests that a pin withholds, by manifestKey.
	withheld map[string]bool
	// version is the version of the primary manifest, for the pin of an
	// entry that names it.
	version string
	// primaryDigest is the digest of the primary manifest's bytes, when
	// they are known.
	primaryDigest integrity.Digest
	// escape is the error the root gives for a path that leaves it.
	escape error
	// reserved is the number of requests the plan has given out and not
	// had back. It never passes Limits.MaxRequests.
	reserved int
}

func (w *walk) declareOptions(primaryURL string, maxEntries int) DeclareOptions {
	return DeclareOptions{
		At: w.opts.At, IncludeAllTemporal: w.opts.IncludeAllTemporal,
		Environment: w.opts.Environment, SkipArchive: w.opts.SkipArchive,
		PrimaryURL: primaryURL, MaxEntries: maxEntries,
	}
}

// plan lists the entries of a level as sources and decides, in declaration
// order, which of them are read. It is the only place where the visited set
// and the count are changed before a read, so both are the same for the
// same input.
func (w *walk) plan(ctx context.Context, level []batch) []task {
	var tasks []task
	w.start, w.pins = len(w.res.Sources), map[int][]Pin{}
	for _, b := range level {
		for _, e := range b.entries {
			if len(w.res.Sources) >= w.lim.MaxEntries {
				w.res.Omitted++
				continue
			}
			index := len(w.res.Sources)
			w.res.Sources = append(w.res.Sources, Source{
				Entry: e, Parent: b.parent, Depth: b.depth,
				State: e.State, Cause: e.Cause, Detail: e.Detail, SameAs: primaryIndex,
			})
			s := &w.res.Sources[index]
			if e.State != StateActive {
				continue
			}
			held, seen := w.visited[e.Identity]
			switch {
			case b.depth > w.lim.MaxDepth:
				s.State, s.Detail = StateLimitDepth, "deeper than the depth limit"
			case ctx.Err() != nil:
				w.cancel(ctx, s)
			case !b.follow:
				s.State, s.Detail = StateNotFollowed, "the declaring manifest's entries are not followed"
			case seen && w.onPath(held, b.parent):
				s.State, s.SameAs = StateCycle, held
				s.Detail = "the url is that of a manifest on the path to this entry"
			case seen:
				s.State, s.SameAs = StateAlreadyResolved, held
				s.Detail = "another entry of the session has the same url"
				if held >= w.start {
					w.pins[held] = append(w.pins[held], e.Pin)
				}
			case !b.fetch && !w.hasMirror(b, e):
				// Decided here and not when it is read, so that the entry does
				// not hold its url: a manifest that may name what is fetched
				// can name the same one.
				s.MirrorIgnored = (!b.local || w.opts.Root == nil) && (e.LocalMirror != "" || e.MirrorUnreadable)
				notAllowed(s)
			case w.res.Read >= w.lim.MaxManifests:
				s.State, s.Detail = StateLimitCount, "the session has read its limit of manifests"
			case w.reserved > w.lim.MaxRequests-requestsPerSource:
				s.State, s.Cause = StateLimitCount, CauseLimitRequests
				s.Detail = "the session has no requests left for a manifest and its signature envelope"
			default:
				w.visited[e.Identity] = index
				w.res.Read++
				w.reserved += requestsPerSource
				tasks = append(tasks, task{index: index, local: b.local, dir: b.dir, fetch: b.fetch})
			}
		}
	}
	return tasks
}

// hasMirror reports whether an entry has a local mirror to read, or one that
// is refused with a state of its own. It is false when no file is there: the
// url would be fetched instead.
func (w *walk) hasMirror(b batch, e Entry) bool {
	if !b.local || w.opts.Root == nil {
		return false
	}
	if e.LocalMirror == "" {
		return e.MirrorUnreadable
	}
	if code, _ := manifest.CheckPath(e.LocalMirror); code != "" {
		return true
	}
	return existsLocal(w.opts.Root, path.Join(b.dir, e.LocalMirror))
}

// onPath reports whether the source at held is the primary manifest, or is
// the source at from or one of the sources that lead to it. Such a URL is
// in the entry's own fetch chain, which is what SPEC §14.3 calls a cycle;
// any other visited URL is the second side of a diamond.
func (w *walk) onPath(held, from int) bool {
	if held == primaryIndex {
		return true
	}
	for i := from; i != primaryIndex; i = w.res.Sources[i].Parent {
		if i == held {
			return true
		}
	}
	return false
}

// run reads the sources of a level, at most Limits.Concurrency at a time,
// and returns when every one of them has a state. A source is started when
// a slot is free, in declaration order, so the sources that a session with
// a deadline gets to are the first ones. Each goroutine writes to its own
// source and to nothing else.
func (w *walk) run(ctx context.Context, tasks []task) {
	slots := make(chan struct{}, w.lim.Concurrency)
	var wg sync.WaitGroup
	for _, t := range tasks {
		s := &w.res.Sources[t.index]
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			w.cancel(ctx, s)
			continue
		}
		wg.Go(func() {
			defer func() { <-slots }()
			if ctx.Err() != nil {
				w.cancel(ctx, s)
				return
			}
			w.resolve(ctx, s, t)
		})
	}
	wg.Wait()
}

// next builds the level below from the sources that resolved, in order.
func (w *walk) next(ctx context.Context, tasks []task) []batch {
	// The requests of the level are counted, and what a source was given
	// and did not use goes back to the session. This is done here, when
	// the level has been read, so that it does not depend on timing.
	for _, t := range tasks {
		used := w.res.Sources[t.index].requests
		w.res.Requests += used
		w.reserved -= requestsPerSource - used
	}

	w.redirected(tasks)
	w.judgePins()

	var level []batch
	queued := 0
	for _, t := range tasks {
		s := w.res.Sources[t.index]
		if !s.State.Resolved() {
			continue
		}
		w.res.Unreadable += unreadableEntries(s.Manifest)
		refs := len(s.Manifest.Manifests.Value())
		if refs == 0 {
			continue
		}
		room := w.lim.MaxEntries - len(w.res.Sources) - queued
		if room <= 0 {
			w.res.Omitted += refs
			continue
		}
		declared, err := Declare(s.Manifest, w.declareOptions("", room))
		if err != nil {
			// The options were accepted for the primary manifest, so this
			// cannot happen; if it does, nothing below this source is read.
			continue
		}
		w.res.Omitted += declared.Omitted
		queued += len(declared.Entries)
		b := batch{
			parent: t.index, depth: s.Depth + 1, entries: declared.Entries,
			local: s.State == StateResolvedMirror, dir: path.Dir(s.MirrorPath),
		}
		// Follow is asked only where its answer matters: entries past the
		// depth limit, and entries of a cancelled session, get their state
		// whatever it would say.
		wanted := b.depth <= w.lim.MaxDepth && ctx.Err() == nil && len(declared.Active()) > 0
		if wanted && w.opts.Follow != nil {
			b.follow = w.opts.Follow(s)
		}
		if b.follow {
			b.fetch = w.mayFetch(&s)
		}
		level = append(level, b)
	}
	return level
}

// redirected enters the final URLs of a level in the visited set. A manifest
// that was reached through a redirect is also visited under the URL its
// bytes came from.
//
// When an earlier level holds the manifest at that URL, the source has read
// it a second time. It is a cycle or already resolved, as an entry with that
// url would be, and has no manifest of its own. A read that failed holds
// nothing: then this source has the only copy and keeps it. Two redirects of
// one level to one URL both keep theirs (finding FD3).
func (w *walk) redirected(tasks []task) {
	for _, t := range tasks {
		s := &w.res.Sources[t.index]
		if s.RetrievedFrom == "" || s.RetrievedFrom == s.Entry.Identity {
			continue
		}
		held, seen := w.visited[s.RetrievedFrom]
		if !seen {
			w.visited[s.RetrievedFrom] = t.index
			continue
		}
		if held >= w.start || !s.State.Resolved() {
			continue
		}
		holder, resolved := w.res.Holder(held)
		if held == primaryIndex {
			holder, resolved = primaryIndex, true
		}
		if !resolved && w.res.Sources[holder].State != StatePinNotSatisfied {
			continue
		}
		s.State, s.SameAs, s.Manifest = StateAlreadyResolved, holder, nil
		s.Detail = "the url redirects to a manifest the session holds"
		if w.onPath(holder, s.Parent) {
			s.State = StateCycle
			s.Detail = "the url redirects to a manifest on the path to this entry"
		}
		w.visited[s.Entry.Identity] = holder
	}
}

// judgePins compares the pins of the entries of a level for which nothing
// was read, and then, under Options.EnforcePins, withholds every manifest
// that has a pin that does not hold from every source that has it. It runs
// when a level has been read and before the next one is built, so the
// entries of a manifest withheld here are not read.
func (w *walk) judgePins() {
	for i := w.start; i < len(w.res.Sources); i++ {
		s := &w.res.Sources[i]
		pointer := s.State == StateAlreadyResolved || s.State == StateCycle
		if pointer && s.Digest.IsZero() {
			if version, ok := w.heldVersion(i); ok {
				s.Pin = CheckPin(w.pinOf(s.Entry.Pin), version)
			}
		}
		if w.opts.EnforcePins && !s.Pin.Satisfied() {
			// The primary manifest has no key: it is the caller's, and is
			// not withheld.
			if key := w.manifestKey(i); key != "" {
				w.withheld[key] = true
			}
		}
	}
	if len(w.withheld) == 0 {
		return
	}
	for i := range w.res.Sources {
		s := &w.res.Sources[i]
		if (s.State.Resolved() || s.State == StateAlreadyResolved) && w.withheld[w.manifestKey(i)] {
			withhold(s)
		}
	}
}

// pinOf returns a pin as this session reads it.
func (w *walk) pinOf(p Pin) Pin {
	if w.opts.EnforcePins {
		return p.Enforced()
	}
	return p
}

// heldVersion returns the version of the manifest that the source at index
// points to, and false when no read gave that manifest.
func (w *walk) heldVersion(index int) (string, bool) {
	holder, resolved := w.res.Holder(index)
	if holder == primaryIndex {
		return w.version, true
	}
	h := &w.res.Sources[holder]
	return h.Pin.Version, resolved || h.State == StatePinNotSatisfied
}

// manifestKey names the manifest that the source at index has or points to:
// by the URL its bytes came from, and for a mirror by the url of the entry.
// It is "" for the primary manifest.
func (w *walk) manifestKey(index int) string {
	holder, _ := w.res.Holder(index)
	if holder == primaryIndex {
		return ""
	}
	if h := &w.res.Sources[holder]; h.RetrievedFrom != "" {
		return h.RetrievedFrom
	}
	return w.res.Sources[holder].Entry.Identity
}

// withhold takes the manifest from a source because a version pin does not
// hold: its own, or that of another entry with the same manifest.
func withhold(s *Source) {
	s.State, s.SameAs, s.Manifest = StatePinNotSatisfied, primaryIndex, nil
	s.Cause, s.Detail = string(s.Pin.Code), "the version pin is not satisfied and pins are enforced"
	if s.Pin.Satisfied() {
		s.Cause = CausePinElsewhere
		s.Detail = "the version pin of another entry that names this manifest is not satisfied and pins are enforced"
	}
}

// unreadableEntries is the number of declarations of a manifests block that
// Declare has no entry for; see Declared.Unreadable.
func unreadableEntries(m *manifest.Manifest) int {
	if m.Manifests.IsInvalid() {
		return 1
	}
	return m.Manifests.Dropped()
}

// resolve reads one source: from its local mirror when there is one to
// read, otherwise from its URL.
func (w *walk) resolve(ctx context.Context, s *Source, t task) {
	if s.Entry.LocalMirror != "" || s.Entry.MirrorUnreadable {
		switch {
		case !t.local || w.opts.Root == nil:
			s.MirrorIgnored = true
		case s.Entry.MirrorUnreadable:
			s.State, s.Cause, s.Detail = StateMirrorRefused, CauseMirrorNotText, "local_mirror is not text"
			if s.Entry.Ref.LocalMirror.IsSet() {
				s.Cause, s.Detail = CauseMirrorEmpty, "local_mirror is empty"
			}
			return
		case w.fromMirror(s, t.index, t.dir):
			return
		}
	}
	if w.opts.Fetcher == nil {
		s.State, s.Detail = StateNotFetched, "no fetcher was given"
		return
	}
	if !t.fetch {
		notAllowed(s)
		return
	}
	w.fromURL(ctx, s, t.index)
}

// notAllowed gives a source the state of a url that Options.MayFetch keeps
// from being requested.
func notAllowed(s *Source) {
	s.State, s.Cause = StateNotFetched, CauseFetchNotAllowed
	s.Detail = "the declaring manifest may not name what is fetched"
}

// fromMirror reads the source from its local mirror. It reports false when
// no file is there, which is the one case where the url is fetched instead
// (SPEC §3.6: "If local_mirror is absent or the file does not exist, the
// parser SHOULD fetch url").
func (w *walk) fromMirror(s *Source, index int, dir string) bool {
	mirror := s.Entry.LocalMirror
	if code, problem := manifest.CheckPath(mirror); code != "" {
		s.State, s.Cause, s.Detail = StateMirrorRefused, string(code), problem
		return true
	}
	name := path.Join(dir, mirror)
	if name == ".." || strings.HasPrefix(name, "../") {
		s.State, s.Cause, s.Detail = StateMirrorRefused, CauseEscapesRoot, "the path leaves the root directory"
		return true
	}
	file := readLocal(w.opts.Root, name, w.lim.MaxBytes, w.escape)
	if !file.exists {
		return false
	}
	s.MirrorPath = name
	if file.state != "" {
		s.State, s.Cause, s.Detail = file.state, file.cause, file.detail
		return true
	}
	w.accept(s, index, file.data, StateResolvedMirror)
	if !s.State.Resolved() {
		return true
	}
	// "A file named <manifest>.sig beside the manifest" (SPEC §16.2a).
	s.SignatureFrom = name + ".sig"
	switch sig := readLocal(w.opts.Root, s.SignatureFrom, MaxSignatureBytes, w.escape); {
	case !sig.exists:
		s.SignatureState = SignatureAbsent
	case sig.state != "":
		s.SignatureState, s.SignatureCause = SignatureUnavailable, string(sig.state)
	default:
		s.SignatureState, s.Signature = SignatureFound, sig.data
	}
	return true
}

// fromURL fetches the source, and then its signature file.
func (w *walk) fromURL(ctx context.Context, s *Source, index int) {
	// A source makes two requests at most, this one and the one for its
	// signature envelope below: that is what the plan reserved for it.
	s.requests++
	resp, err := w.fetch(ctx, Request{URL: s.Entry.Identity, MaxBytes: w.lim.MaxBytes})
	if err != nil {
		w.fail(ctx, s, err)
		return
	}
	// The limit and the final URL are checked here too: the walk does not
	// rest on a Fetcher keeping its contract.
	if int64(len(resp.Body)) > w.lim.MaxBytes {
		s.State, s.Detail = StateTooLarge, "the body is larger than the limit"
		return
	}
	final := resp.URL
	if final == "" {
		final = s.Entry.Identity
	}
	origin, state, _ := Identity(final)
	if state != "" {
		s.State, s.Cause, s.Detail = StateFetchFailed, CauseFinalURL, "the fetcher reported a final URL that is not https"
		return
	}
	s.RetrievedFrom, s.ContentType = origin, resp.ContentType
	w.accept(s, index, resp.Body, StateResolvedURL)
	if !s.State.Resolved() {
		return
	}

	// "For an HTTP(S) manifest, at the manifest URL with .sig appended"
	// (SPEC §16.2a). The URL is the one the bytes came from.
	s.SignatureFrom = SignatureURL(origin)
	s.requests++
	sig, err := w.fetch(ctx, Request{URL: s.SignatureFrom, MaxBytes: MaxSignatureBytes})
	var fetchErr *FetchError
	switch {
	case err == nil && int64(len(sig.Body)) <= MaxSignatureBytes:
		s.SignatureState, s.Signature = SignatureFound, sig.Body
	case err == nil:
		s.SignatureState, s.SignatureCause = SignatureUnavailable, string(StateTooLarge)
	case ctx.Err() != nil:
		// The session ended before the source was complete. A manifest
		// without its signature evidence is not handed over as resolved.
		s.Manifest = nil
		w.cancel(ctx, s)
	case errors.As(err, &fetchErr) && fetchErr.State == StateNotFound:
		s.SignatureState = SignatureAbsent
	default:
		s.SignatureState, s.SignatureCause = SignatureUnavailable, string(failure(err).State)
	}
}

// fetch runs one fetch under the per-fetch timeout.
//
// The deadline is judged here, after the Fetcher has returned, and not left
// to the Fetcher: a response that is complete when its time has passed is
// not a response in time, and a Fetcher can come back with one. A cancelled
// session wins over a response that arrived at the same moment, and a
// passed deadline over a response. An error that is due to the timeout
// comes back as StateTimedOut whatever the Fetcher made of it; an error
// that says more than that (a refusal, a status) is kept.
func (w *walk) fetch(ctx context.Context, req Request) (*Response, error) {
	fctx, stop := context.WithTimeout(ctx, w.lim.FetchTimeout)
	defer stop()
	resp, err := w.opts.Fetcher.Fetch(fctx, req)
	late := errors.Is(fctx.Err(), context.DeadlineExceeded)
	switch {
	case err == nil && ctx.Err() != nil:
		// The session ended. The caller reports the source as cancelled.
		return nil, &FetchError{State: StateCancelled, Err: ctx.Err()}
	case err == nil && late:
		return nil, &FetchError{State: StateTimedOut, Cause: CauseTimeout, Err: errors.New("the response was complete after the deadline")}
	case err == nil && resp == nil:
		return nil, &FetchError{State: StateFetchFailed, Err: errors.New("the fetcher returned nothing")}
	case err == nil:
		return resp, nil
	}
	f := failure(err)
	generic := f.State == StateFetchFailed || f.State == StateCancelled
	if generic && ctx.Err() == nil && late {
		return nil, &FetchError{State: StateTimedOut, Cause: CauseTimeout, Err: err}
	}
	return nil, f
}

// fetchStates are the states a Fetcher may put a source in.
var fetchStates = map[State]bool{
	StateRefusedAddress: true, StateRefusedScheme: true, StateRefusedRedirects: true, StateRefusedTLS: true,
	StateTooLarge: true, StateTimedOut: true, StateNotFound: true, StateUnauthorized: true,
	StateFetchFailed: true, StateCancelled: true, StateURLInvalid: true, StateURLNotHTTPS: true,
}

// failure reads the error of a Fetcher. Anything that is not a FetchError
// with a fetch state is StateFetchFailed.
func failure(err error) *FetchError {
	var f *FetchError
	if errors.As(err, &f) {
		if f == nil {
			// An error that holds a nil pointer says that the fetch failed
			// and nothing more. It is not looked into: its methods read
			// fields it does not have.
			return &FetchError{State: StateFetchFailed}
		}
		if fetchStates[f.State] {
			return f
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &FetchError{State: StateTimedOut, Cause: CauseTimeout, Err: err}
	}
	return &FetchError{State: StateFetchFailed, Err: err}
}

// fail gives a source the state of a failed fetch.
func (w *walk) fail(ctx context.Context, s *Source, err error) {
	if ctx.Err() != nil {
		w.cancel(ctx, s)
		return
	}
	f := failure(err)
	s.State, s.Cause = f.State, f.Cause
	s.Detail = diag.Clip(err.Error(), 2*diag.MaxValueLength)
}

// cancel gives a source StateCancelled with the reason the context ended.
func (w *walk) cancel(ctx context.Context, s *Source) {
	s.State, s.Cause = StateCancelled, CauseContextCanceled
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		s.Cause = CauseContextDeadline
	}
	s.Detail = "the session ended before the source was read"
}

// accept takes the bytes of a source and gives it its state. The bytes are
// parsed by manifest.Parse with the session's size limit and every other
// limit at its default: the rules for a manifest that was fetched are the
// rules for a local one. index is the position of the source, for the pins
// of the other entries that name its URL.
func (w *walk) accept(s *Source, index int, data []byte, resolved State) {
	s.data = data
	s.Digest, _ = integrity.Sum(integrity.SHA256, data)
	if !w.primaryDigest.IsZero() && s.Digest == w.primaryDigest {
		s.State, s.SameAs = StateCycle, primaryIndex
		s.Detail = "the bytes are the primary manifest's own"
		s.Pin = CheckPin(w.pinOf(s.Entry.Pin), w.version)
		return
	}
	m, ds := manifest.Parse(data, document.Limits{MaxBytes: int(w.lim.MaxBytes)})
	s.Diagnostics = ds
	if m == nil || diag.HasErrors(ds) {
		s.State, s.Detail = StateMalformed, "the bytes are not a manifest"
		if errs := diag.WithSeverity(ds, diag.SeverityError); len(errs) > 0 {
			s.Cause = string(errs[0].Code)
		}
		return
	}
	if d, lacks := lacking(m); lacks {
		s.State, s.Cause, s.Detail = StateMalformed, string(d.Code), d.Message
		s.Diagnostics = append(s.Diagnostics, d)
		return
	}
	if len(m.Units.Value()) > w.lim.MaxUnits {
		s.State, s.Detail = StateTooManyUnits, "more units than the limit"
		return
	}
	s.Pin = CheckPin(w.pinOf(s.Entry.Pin), m.Version.Value())
	if w.opts.EnforcePins {
		holds := s.Pin.Satisfied()
		for _, pin := range w.pins[index] {
			holds = holds && CheckPin(w.pinOf(pin), m.Version.Value()).Satisfied()
		}
		if !holds {
			withhold(s)
			return
		}
	}
	if includes(m) {
		line, column := m.Composition.Pos()
		s.Diagnostics = append(s.Diagnostics, diag.Diagnostic{
			Code: diag.FederationCompositionNotRead, Severity: diag.SeverityWarning,
			Message: "the manifest includes others, which were not read; its units are only those it declares itself",
			Path:    "composition", Line: line, Column: column,
		})
	}
	s.Manifest, s.State, s.Detail = m, resolved, ""
}

// lacking reports what a parsed document lacks to be a manifest: a project,
// and at least one unit unless it includes other manifests (finding K18).
// SPEC §7 has a parser reject a file without them. A server that answers
// with some other document must not read as a manifest that has nothing to
// say. The rules and the codes are those of package validate; the other
// errors of validation are left to the caller.
func lacking(m *manifest.Manifest) (diag.Diagnostic, bool) {
	d := diag.Diagnostic{Severity: diag.SeverityError}
	units := m.Units.Value()
	switch {
	case strings.TrimSpace(m.Project.Value()) == "":
		d.Code, d.Path, d.Message = diag.ProjectMissing, "project", "the project field is absent or empty"
		d.Line, d.Column = m.Project.Pos()
	case len(units) > 0:
		return diag.Diagnostic{}, false
	case m.Units.Dropped() > 0:
		d.Code, d.Path, d.Message = diag.ListEntryMalformed, "units", "no entry of the units list can be read"
	case !m.Units.IsInvalid() && len(m.Composition.Value().Includes.Value()) > 0:
		return diag.Diagnostic{}, false
	case !m.Units.IsSet():
		d.Code, d.Path, d.Message = diag.UnitsMissing, "units", "the units field is absent or is not a list"
	default:
		d.Code, d.Path, d.Message = diag.UnitsEmpty, "units", "the units list is empty"
	}
	if d.Path == "units" {
		d.Line, d.Column = m.Units.Pos()
	}
	return d, true
}

// includes reports whether the manifest takes units from others: it has a
// composition block with includes, or one that cannot be read.
func includes(m *manifest.Manifest) bool {
	list := m.Composition.Value().Includes
	return m.Composition.IsInvalid() || list.IsInvalid() || list.Dropped() > 0 || len(list.Value()) > 0
}
