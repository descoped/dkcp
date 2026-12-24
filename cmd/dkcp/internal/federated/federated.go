// Package federated reads the manifests that a manifest declares in its
// manifests block (SPEC.md §3.6) for the commands that report on them or
// answer from them: dkcp federation, dkcp query and dkcp mcp. What they must do
// alike is here once: which declaring manifest may name what is fetched, which trust
// tier a federated manifest has, when one is not used although it was read, and
// what a governing manifest requires of the one it governs.
//
// Package federation reads the manifests and makes no trust decision. The
// decisions are:
//
//   - A url is requested only for a declaring manifest whose own tier is
//     trusted and that has no validation error (SPEC.md §16.4, finding FD27). A
//     local mirror is a file of the project and is read at any tier.
//   - Every federated manifest is tiered by itself, by its own signature. The
//     tier of the manifest that declares it is no part of that (§16.4).
//   - The origin of a fetched manifest is the URL its bytes came from. That of a
//     mirror is the url of its entry, as derived evidence: the project says that
//     the file is a copy of it. So a pin on that origin holds for the mirror, and
//     a key with a scope does not make the mirror trusted (finding FD28).
//   - A federated manifest whose tier is failed, or that has a validation
//     error, is not used, as the same manifest would not be served or queried
//     by itself (finding FD29).
//   - A declared manifest that governs the declaring one can set a floor on its
//     attestation requirements (C21). Weaker ones give a warning
//     (diag.GovernedAttestationWeaker, finding FD36).
package federated

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/descoped/dkcp/cmd/dkcp/internal/composed"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/federation"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
	"github.com/descoped/dkcp/temporal"
	"github.com/descoped/dkcp/trust"
	"github.com/descoped/dkcp/validate"
)

// Input is the manifest whose declarations are read, and how.
type Input struct {
	// Manifest is the manifest as written, without its composition: the
	// manifests block of an included manifest is not carried.
	Manifest *manifest.Manifest
	// Root and Name are the directory tree that mirrors are read from and the
	// path of the manifest in it, as composed.OpenRoot returns them.
	Root *os.Root
	Name string
	// Decision is the trust decision about Manifest, and Invalid says that it
	// has a validation error.
	Decision trust.Decision
	Invalid  bool
	// Allowlist is what the federated manifests are tiered with.
	Allowlist trust.Allowlist
	// RollbackCheck says that the operator asked for the rollback check. It is
	// not made for a declared manifest: a history is that of an origin, a key and
	// a project (package truststate), and two entries can name two editions of
	// one manifest, of which the older one is no rollback. So such a manifest is
	// at most known, and its decision says why (finding T3).
	RollbackCheck bool

	// At is the effective date of the declarations, and Now the time the
	// manifests are validated at.
	At                 temporal.Bound
	Now                time.Time
	IncludeAllTemporal bool
	// Depth is the number of hops that are read; zero means one.
	Depth int
	// Fetcher opens the network. Nil reads local mirrors only.
	Fetcher federation.Fetcher
}

// Source is one declared manifest: what package federation found, and what a
// command may do with it.
type Source struct {
	*federation.Source
	// Decision is the trust decision about the manifest of a resolved source.
	Decision trust.Decision
	// Refusal is the code of why a resolved source is not used:
	// trust.CodeManifestFailed or composed.CodeInvalid. It is "" for one that
	// is used, and for one that did not resolve, whose State says why.
	Refusal string
	// Errors are the validation errors of a source refused as invalid.
	Errors []diag.Diagnostic
}

// Usable reports whether the source has a manifest that may be used.
func (s *Source) Usable() bool { return s.State.Resolved() && s.Refusal == "" }

// Reason is the code of why the source is not usable: the refusal, the cause
// where the state alone does not tell, or the state.
func (s *Source) Reason() string {
	switch {
	case s.Refusal != "":
		return s.Refusal
	case s.Cause == federation.CauseFetchNotAllowed || s.Cause == federation.CauseLimitRequests:
		return s.Cause
	}
	return string(s.State)
}

// Resolution is the outcome for all declared manifests.
type Resolution struct {
	*federation.Result
	// Sources are those of the Result, at the same indexes.
	Sources []Source
	// declared is the block of the first manifest alone, read by the filter of
	// the effective date also when the session did not apply it.
	declared federation.Declared
	// primary is the first manifest.
	primary *manifest.Manifest
}

// Resolve reads the declared manifests. The error is that of
// federation.Resolve and is about the arguments only.
func Resolve(ctx context.Context, in Input) (*Resolution, error) {
	declared, err := federation.Declare(in.Manifest, federation.DeclareOptions{At: in.At})
	if err != nil {
		return nil, err
	}
	depth := max(in.Depth, 1)
	// A source is judged when its entries are considered and again for the
	// answer. The manifest of a resolved source is its own, so it is the key.
	judged := map[*manifest.Manifest]Source{}
	judge := func(s *federation.Source) Source {
		if !s.State.Resolved() {
			return Source{Source: s}
		}
		known, ok := judged[s.Manifest]
		if !ok {
			known = judge(s, in)
			judged[s.Manifest] = known
		}
		known.Source = s
		return known
	}
	result, err := federation.Resolve(ctx, federation.Primary{Manifest: in.Manifest, Path: in.Name}, federation.Options{
		At: in.At, IncludeAllTemporal: in.IncludeAllTemporal, Root: in.Root, Fetcher: in.Fetcher,
		// A manifest that is not used names nothing that is read.
		Follow: func(s federation.Source) bool {
			if s.Depth >= depth {
				return false
			}
			source := judge(&s)
			return source.Usable()
		},
		MayFetch: func(s *federation.Source) bool {
			if s == nil {
				return MayFetch(in.Decision, in.Invalid)
			}
			source := judge(s)
			return MayFetch(source.Decision, !source.Usable())
		},
	})
	if err != nil {
		return nil, err
	}
	r := &Resolution{Result: result, Sources: make([]Source, len(result.Sources)), declared: declared, primary: in.Manifest}
	for i := range result.Sources {
		r.Sources[i] = judge(&result.Sources[i])
	}
	return r, nil
}

// ResolveEach reads the local mirror of each entry for itself and returns one
// source for each, in the order written. It is for a server, which reads the
// mirrors once and answers for any date afterwards. So no entry is left out for
// its validity window, and an entry with the url of an earlier one is read too:
// which of the two has the manifest depends on the date (Source.Entry.Identity
// is equal). Everything else is decided as Resolve decides it.
//
// It never opens a connection, reads one hop, and reads
// federation.DefaultMaxManifests entries at most: a later one has the state
// limit_count.
func ResolveEach(ctx context.Context, in Input) ([]Source, error) {
	in.Fetcher, in.Depth, in.IncludeAllTemporal = nil, 1, true
	refs := in.Manifest.Manifests.Value()
	declared, err := federation.Declare(in.Manifest, federation.DeclareOptions{IncludeAllTemporal: true, MaxEntries: max(1, len(refs))})
	if err != nil {
		return nil, err
	}
	out := make([]Source, 0, len(declared.Entries))
	for i, entry := range declared.Entries {
		if i >= federation.DefaultMaxManifests {
			out = append(out, Source{Source: &federation.Source{Entry: entry, Parent: federation.PrimaryIndex, Depth: 1,
				State: federation.StateLimitCount, SameAs: federation.PrimaryIndex}})
			continue
		}
		one := *in.Manifest
		one.Manifests = manifest.Some(refs[i : i+1])
		in := in
		in.Manifest = &one
		r, err := Resolve(ctx, in)
		if err != nil {
			return nil, err
		}
		out = append(out, r.Sources[0])
	}
	return out, ctx.Err()
}

// MayFetch reports whether a manifest may name what is fetched: only one with
// the tier trusted and without a validation error.
func MayFetch(d trust.Decision, invalid bool) bool { return d.Tier == trust.TierTrusted && !invalid }

// judge makes the trust decision about a resolved source and validates it.
func judge(s *federation.Source, in Input) Source {
	out := Source{Source: s}
	if !s.State.Resolved() {
		return out
	}
	evidence, retrieved := trust.EvidenceFetched, s.RetrievedFrom
	origin := retrieved
	if s.State == federation.StateResolvedMirror {
		evidence, origin = trust.EvidenceDerived, s.Entry.Identity
	}
	// The zero EnvelopeFile, for a signature file that could not be asked for,
	// is refused: it is not known that the manifest is unsigned.
	var envelope trust.EnvelopeFile
	switch {
	case s.State == federation.StateResolvedMirror:
		// By the rules for the envelope of a local manifest: a link to nothing
		// is an envelope that cannot be read, not the absence of one.
		envelope = trust.ReadEnvelope(in.Root, filepath.FromSlash(s.MirrorPath))
	case s.SignatureState == federation.SignatureFound:
		envelope = trust.EnvelopeBytes(s.Signature)
	case s.SignatureState == federation.SignatureAbsent:
		envelope = trust.NoEnvelope()
	}
	out.Decision = trust.Decide(trust.Input{
		Manifest: s.Bytes(), Envelope: envelope, Allowlist: in.Allowlist,
		Origin: trust.OriginOf(origin, evidence), Model: s.Manifest, RetrievedFrom: retrieved, Now: in.Now,
	})
	if !out.Decision.ServingAllowed() {
		out.Refusal = trust.CodeManifestFailed
		return out
	}
	if in.RollbackCheck {
		notChecked(&out.Decision)
	}
	found := append(append([]diag.Diagnostic(nil), s.Diagnostics...), validate.Validate(s.Manifest, validate.Options{Now: in.Now})...)
	if diag.HasErrors(found) {
		out.Refusal, out.Errors = composed.CodeInvalid, diag.WithSeverity(found, diag.SeverityError)
	}
	return out
}

// notChecked is what trust.Decide does with a manifest for which the rollback
// check was asked for and cannot be made.
func notChecked(d *trust.Decision) {
	const detail = "the rollback check is not made for a declared manifest, so it cannot be told whether it is older than one seen before"
	d.Rollback = trust.RecencyNotChecked
	d.Warnings = append(d.Warnings, trust.Warning{Code: trust.WarningRollbackNotChecked, Detail: detail})
	if d.Tier == trust.TierTrusted {
		d.Tier, d.Detail = trust.TierKnown, detail
		d.Reasons = append(d.Reasons, trust.ReasonRollbackNotChecked)
	}
}

// Location is where the manifest of a source was read from: the path of its
// mirror in the root, or the URL its bytes came from. It is "" when nothing
// was read.
func (s *Source) Location() string {
	if s.MirrorPath != "" {
		return s.MirrorPath
	}
	return s.RetrievedFrom
}

// Query returns the manifests that take part in a query of one hop
// (SPEC.md §15.8), and those that should and do not. used holds, for each of
// the first, the index of its source.
//
// An entry that is not active at the effective date is in neither: "a skipped
// sub-manifest simply produces no results" (§3.6). Nor is an entry whose
// manifest takes part already, under the id of another entry or as the local
// manifest itself.
func (r *Resolution) Query() (f query.Federation, used []int) {
	f.Unlisted = r.declared.Omitted + r.declared.Unreadable
	from := map[string]bool{}
	for i := range r.Sources {
		s := &r.Sources[i]
		if s.Depth != 1 {
			continue
		}
		switch s.State {
		case federation.StateInactiveWindow, federation.StateInactiveSuperseded:
			continue
		}
		holder, _ := r.Holder(i)
		if holder == federation.PrimaryIndex {
			continue
		}
		switch held := &r.Sources[holder]; {
		case !held.Usable():
			f.Missing = append(f.Missing, query.Missing{ID: s.Entry.ID, Reason: held.Reason()})
		case holder != i, held.RetrievedFrom != "" && from[held.RetrievedFrom]:
			// Two entries of one level that redirect to one URL both have the
			// manifest (finding FD3). Its units are counted once.
		default:
			from[held.RetrievedFrom] = true
			f.Sources = append(f.Sources, query.Source{ID: s.Entry.ID, Manifest: s.Manifest, Caution: r.bypassed(s)})
			used = append(used, i)
		}
	}
	return f, used
}

// bypassed is the caution for a source that takes part only because
// include_all_temporal switched the filter off: "query results returned
// through the bypass SHOULD carry a caution marker" (SPEC.md:825-827).
func (r *Resolution) bypassed(s *Source) string {
	if s.Entry.Index >= len(r.declared.Entries) {
		return ""
	}
	switch state := r.declared.Entries[s.Entry.Index].State; state {
	case federation.StateInactiveWindow, federation.StateInactiveSuperseded:
		return "source_manifest " + string(state)
	}
	return ""
}
