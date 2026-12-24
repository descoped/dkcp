package sync

import (
	"context"
	"fmt"
	"math"
	"os"
	"strings"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/validate"
	"github.com/descoped/dkcp/yamledit"
)

// The discovery block of a unit whose fields a model drafted (SPEC.md §4.18).
// The author module writes it beside the marker ReviewDraft, and
// NewAcceptance removes exactly this block.
const (
	// DraftVerificationStatus is discovery.verification_status.
	DraftVerificationStatus = "declared"
	// DraftSource is discovery.source.
	DraftSource = "llm_inference"
	// DraftConfidence is discovery.confidence.
	DraftConfidence = 0.6
)

// AcceptOptions configure NewAcceptance. Root and Now are required, and so is
// one of Units and All: nothing is accepted by default.
type AcceptOptions struct {
	// Root and ManifestPath are those of Options.
	Root         *os.Root
	ManifestPath string
	// Now is the clock: its UTC date is the value of "validated" and
	// "updated".
	Now time.Time
	// Units are the ids of the units a person confirmed. A unit without a
	// review marker may be named: it is confirmed again.
	Units []string
	// All accepts every unit with a review marker, besides Units.
	All bool
	// Digest is the digest of the content the person read, or the zero
	// Digest when that is not known. When it is given, a unit is accepted
	// only if it is the digest of its content now: a file that changed after
	// the person read it is then refused, also when a sync has refreshed the
	// hash in between. It is for one unit; two units have the same digest
	// only when their content is the same.
	Digest integrity.Digest
	// Files bounds the reading of the content of the accepted units.
	Files validate.FileLimits
}

// NewAcceptance returns the changes that record that a person confirmed
// units: the review marker is removed, and with it the discovery block of a
// draft; "validated" and the root "updated" get the date of the clock. Only
// the content of these units is read, and nothing is written.
//
// It refuses the whole run, with diag.AcceptRefused and one diagnostic for
// each problem, when one of the units cannot be accepted:
//
//   - an id that no unit has (diag.AcceptUnitUnknown), or that more than one
//     has (diag.AcceptUnitRepeated): which one was meant is not known;
//   - content that is not the content of the declared hash
//     (diag.ContentHashMismatch), or whose hash cannot be verified
//     (diag.ContentHashNotVerified): what the person read may not be what
//     the manifest describes. NewPlan refreshes the hash first;
//   - a file without a declared hash whose declared size is another
//     (diag.SizeBytesMismatch), for the same reason;
//   - content that is not the content of AcceptOptions.Digest
//     (diag.AcceptDigestMismatch);
//   - content that is not there, for a unit without a hash
//     (diag.AcceptContentMissing): there was nothing to confirm;
//   - a unit that cannot be edited exactly (diag.SyncNotEditable);
//   - content that is there and was not read, because of a limit or an error
//     of the file system (diag.FileChecksSkipped). This one is no answer
//     about the unit; the others are.
//
// A discovery block of a draft that somebody changed is not the tool's any
// more: it stays, with the notice diag.AcceptDiscoveryKept.
func NewAcceptance(ctx context.Context, src []byte, opts AcceptOptions) (*Plan, error) {
	p, err := read(src, opts.Now)
	if err != nil {
		return nil, err
	}
	refused := diag.NewCollector(maxFindings)
	chosen := p.choose(opts, refused)

	// The content is read through a manifest that has the chosen units only:
	// to confirm one unit the others need not be read. The rules for a path
	// are then those of every other run.
	units := p.m.Units.Value()
	some := make([]manifest.Unit, len(chosen))
	for at, i := range chosen {
		some[at] = units[i]
	}
	reduced := *p.m
	reduced.Units = manifest.Some(some)
	contents, found := validate.Contents(&reduced, validate.Options{
		Root: opts.Root, ManifestPath: opts.ManifestPath, Context: ctx, Files: opts.Files,
	})
	if contents == nil && len(chosen) > 0 {
		return nil, &Error{Code: diag.RootUnusable, Diagnostics: found}
	}
	for at, i := range chosen {
		if d := p.checkContent(i, &units[i], contents[at], opts.Digest); d != nil {
			refused.Add(*d)
			continue
		}
		if d := p.acceptUnit(i, &units[i]); d != nil {
			refused.Add(*d)
		}
	}
	if ds := refused.Shortened(validate.DefaultMaxDiagnostics); len(ds) > 0 {
		return nil, &Error{Code: diag.AcceptRefused, Diagnostics: ds}
	}
	p.updated()
	return p.finish(), nil
}

// about returns a diagnostic of error severity about unit i.
func (p *planner) about(i int, u *manifest.Unit, code diag.Code, field, format string, args ...any) *diag.Diagnostic {
	d := diag.Diagnostic{Code: code, Severity: diag.SeverityError, Message: fmt.Sprintf(format, args...),
		Path: fmt.Sprintf("units[%d]", i), Unit: diag.Clip(u.ID.Value(), diag.MaxValueLength), Line: u.Line, Column: u.Column}
	if field != "" {
		d.Path += "." + field
	}
	return &d
}

// choose returns the indexes of the units to accept, in declaration order.
func (p *planner) choose(opts AcceptOptions, refused *diag.Collector) []int {
	named := make(map[string]int, len(opts.Units))
	for _, id := range opts.Units {
		named[id] = 0
	}
	units := p.m.Units.Value()
	count := make(map[string]int, len(units))
	for i := range units {
		count[units[i].ID.Value()]++
	}
	for _, id := range opts.Units {
		if count[id] == 0 && named[id] == 0 {
			named[id] = 1 // an id given twice is reported once
			refused.Add(diag.Diagnostic{Code: diag.AcceptUnitUnknown, Severity: diag.SeverityError,
				Message: fmt.Sprintf("no unit has the id %q", diag.Clip(id, diag.MaxValueLength)), Unit: diag.Clip(id, diag.MaxValueLength)})
		}
	}
	var chosen []int
	for i := range units {
		u := &units[i]
		id := u.ID.Value()
		_, wanted := named[id]
		if _, marked := Marker(u); opts.All && marked {
			wanted = true
		}
		switch {
		case !wanted:
		case count[id] > 1:
			refused.Add(*p.about(i, u, diag.AcceptUnitRepeated, "id", "%d units have the id %q; give each its own id first", count[id], diag.Clip(id, diag.MaxValueLength)))
		default:
			chosen = append(chosen, i)
		}
	}
	return chosen
}

// checkContent returns why the content of a unit does not let a person
// confirm it, or nil. read is the digest of what the person read, or zero.
func (p *planner) checkContent(i int, u *manifest.Unit, content validate.UnitContent, read integrity.Digest) *diag.Diagnostic {
	declared, hashed := u.ContentHash.Get()
	size, sized := u.Hints.Value().SizeBytes.Get()
	switch {
	case content.Unread:
		return p.about(i, u, diag.FileChecksSkipped, "", "the content was not read: %s", content.Reason)
	case !hashed && !content.Exists:
		return p.about(i, u, diag.AcceptContentMissing, "path", "there is no content to confirm: %s", content.Reason)
	case hashed && content.Digest.IsZero():
		return p.about(i, u, diag.ContentHashNotVerified, "content_hash", "the declared hash was not verified: %s", content.Reason)
	case hashed && !strings.EqualFold(declared.Value.Value(), content.Digest.Value):
		return p.about(i, u, diag.ContentHashMismatch, "content_hash",
			"the content is not the content the manifest declares; run a sync, read the content, and accept the unit then")
	case !hashed && sized && !content.Digest.IsZero() && !content.Directory && size != content.Size:
		return p.about(i, u, diag.SizeBytesMismatch, "hints.size_bytes",
			"the file has %d bytes and the manifest declares %d, so it is not the content the manifest describes; run a sync, read the content, and accept the unit then", content.Size, size)
	case read.IsZero():
	case content.Digest.IsZero():
		return p.about(i, u, diag.AcceptDigestMismatch, "", "the content has no digest to compare with the one given: %s", content.Reason)
	case content.Digest.Algorithm != read.Algorithm:
		return p.about(i, u, diag.AcceptDigestMismatch, "", "the digest given is a %s digest, and that of the unit is %s", read.Algorithm, content.Digest)
	case !strings.EqualFold(read.Value, content.Digest.Value):
		return p.about(i, u, diag.AcceptDigestMismatch, "", "the content has the digest %s, which is not the one given: it changed after it was read", content.Digest)
	}
	return nil
}

// acceptUnit plans the changes of one unit. It returns why they cannot be
// made, or nil.
func (p *planner) acceptUnit(i int, u *manifest.Unit) *diag.Diagnostic {
	id := u.ID.Value()
	at := func(key string) yamledit.Path {
		return yamledit.Path{yamledit.Key("units"), yamledit.Index(i), yamledit.Key(key)}
	}
	var changes []Change
	var edits []yamledit.Edit
	removeField := func(key, old string) {
		changes = append(changes, Change{Index: i, Unit: id, Field: key, Old: old, Reason: ReasonAccepted, path: []string{key}, remove: true})
		edits = append(edits, yamledit.Delete(at(key)))
	}
	marker, marked := Marker(u)
	if marked {
		removeField(ReviewField, marker)
	}
	if u.Discovery.IsSet() && marker == ReviewDraft {
		if p.draftedDiscovery(i) {
			removeField("discovery", DraftSource)
		} else {
			p.report(diag.SeverityInfo, diag.AcceptDiscoveryKept, i, u, "discovery",
				"the discovery block is not the one a draft is written with, so it was left as it is")
		}
	}
	if old, ok := u.Validated.Get(); !ok || old != p.today {
		if !ok {
			old = u.Validated.Raw()
		}
		changes = append(changes, Change{Index: i, Unit: id, Field: "validated", Old: old, New: p.today, Reason: ReasonAccepted,
			path: []string{"validated"}, value: p.today})
		edits = append(edits, yamledit.Set(at("validated"), yamledit.String(p.today)))
	}
	if err := p.file.Check(edits...); err != nil {
		return p.about(i, u, diag.SyncNotEditable, "", "the unit cannot be edited exactly: %s", clip(err.Error()))
	}
	p.accept(changes, edits)
	return nil
}

// draftedDiscovery reports whether the discovery block of unit i holds the
// three fields a draft is written with, with their values, and nothing else.
func (p *planner) draftedDiscovery(i int) bool {
	block := p.nodes[i].Get("discovery")
	if block == nil || len(block.Entries) != 3 {
		return false
	}
	confidence, ok := block.Get("confidence").Float()
	status, source := block.Get("verification_status"), block.Get("source")
	return ok && math.Abs(confidence-DraftConfidence) < 1e-9 &&
		status != nil && status.Text == DraftVerificationStatus && source != nil && source.Text == DraftSource
}
