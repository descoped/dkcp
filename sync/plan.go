package sync

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/temporal"
	"github.com/descoped/dkcp/validate"
	"github.com/descoped/dkcp/yamledit"
)

// HashPolicy says which units get a content_hash.
type HashPolicy uint8

const (
	// HashAll gives every local unit a content_hash. It is the default.
	HashAll HashPolicy = iota
	// HashExisting refreshes the hashes that are declared and adds none.
	HashExisting
)

// Options configure NewPlan. Root and Now are required.
type Options struct {
	// Root is the directory tree the manifest sits in. Every file is read
	// through it. NewPlan does not close it.
	Root *os.Root
	// ManifestPath is the path of the manifest relative to Root, with
	// forward slashes; empty means "knowledge.yaml". Unit paths are
	// relative to its directory. The bytes to sync are given to NewPlan
	// and not read from here.
	ManifestPath string
	// Now is the clock: its UTC date is the value of "updated". The
	// package never reads the time itself.
	Now time.Time
	// Hashes says which units get a content_hash.
	Hashes HashPolicy
	// Files bounds the reading of the tree. The zero value applies the
	// defaults. The content of every unit is read, so MaxHashBytes counts
	// the units without a declared hash too.
	Files validate.FileLimits
	// MaxDiagnostics is the most diagnostics a plan lists, the notice of
	// truncation included; zero means validate.DefaultMaxDiagnostics. It
	// limits the list and nothing else: the changes, Complete and Settled
	// are worked out from everything that was found.
	MaxDiagnostics int
}

// maxFindings is the most diagnostics a run holds in memory while it works.
// It is far over what a manifest of 1 MiB gives, and it keeps a hostile one
// from turning into a list without a bound.
const maxFindings = 1 << 18

// Reason says why a field changes.
type Reason string

const (
	// ReasonAbsent: the field was not declared.
	ReasonAbsent Reason = "absent"
	// ReasonStale: the declared value differs from the computed value.
	ReasonStale Reason = "stale"
	// ReasonContentChanged: the content does not match the declared hash or, for
	// a file without one, the declared size. This is the reason for the new hash
	// and for the review marker.
	ReasonContentChanged Reason = "content_changed"
	// ReasonManifestChanged: another field of the manifest changes. This is the
	// reason for a new value of updated.
	ReasonManifestChanged Reason = "manifest_changed"
	// ReasonAccepted: the unit was reviewed. This is the reason for every change
	// that NewAcceptance plans for a unit.
	ReasonAccepted Reason = "accepted"
	// ReasonDrafted: an LLM drafted the field. This is the reason for every
	// change that NewDrafting plans for a unit.
	ReasonDrafted Reason = "drafted"
	// ReasonTuned: an LLM proposed other triggers or not_for entries to improve
	// retrieval. This is the reason for every change that NewTuning plans for a
	// unit.
	ReasonTuned Reason = "tuned"
	// ReasonSummarized: a summary of the unit was written. This is the reason
	// for the changes to the summary unit and to the hints that refer to it.
	ReasonSummarized Reason = "summarized"
)

// Change is one planned change of one field.
type Change struct {
	// Index is the position of the unit in units, counted from zero, and
	// -1 for a field of the root. A unit that NewSummaries adds has the
	// position after the last one.
	Index int `json:"index"`
	// Unit is the id of the unit, and empty for a field of the root.
	Unit string `json:"unit,omitempty"`
	// Field is the field that changes, relative to the unit or the root:
	// "content_hash", "hints.size_bytes", "updated".
	Field string `json:"field"`
	// Old is the declared value as text, empty when there is none. A hash
	// is written "sha256:4be1d6...".
	Old string `json:"old"`
	// New is the value that will be written, empty when the field is
	// removed, which NewAcceptance and NewDrafting plan.
	New string `json:"new"`
	// Reason says why.
	Reason Reason `json:"reason"`

	// path and value are the same change on the plain values of the
	// manifest. Apply uses them to check the result.
	path  []string
	value any
	// remove is true when the field is taken out, and value is not used.
	remove bool
}

// Plan is the changes of one run. It is immutable and safe for concurrent
// use.
type Plan struct {
	src     []byte
	doc     *document.Document
	file    *yamledit.File
	now     time.Time
	changes []Change
	edits   []yamledit.Edit
	diags   []diag.Diagnostic
	// digests holds what the content of each unit was, and unread the
	// units whose content is not known. An acceptance fills neither.
	digests []integrity.Digest
	unread  []int
	// limited is true when a limit of the whole run ended the reading.
	limited bool
	// skipped is true when a rule about the files did not run on every unit.
	skipped bool
	// left is true when a field that is not true was left as it is.
	left bool
	// kept holds the units that NewDrafting, NewTuning or NewSummaries left as they are.
	kept []int
}

// Complete reports whether every unit was compared with its files. It is
// false when content that is there was not read, because of a limit, the end
// of the context or an error of the file system. The diagnostics then have
// diag.FileChecksSkipped, and a plan without changes does not say that the
// manifest is in sync. A unit whose path names nothing was compared: there
// is no content, and a diagnostic says so.
func (p *Plan) Complete() bool { return len(p.unread) == 0 && !p.skipped }

// Limited reports whether a limit of the whole run, or the end of the
// context, kept units from being read, as opposed to a limit or an error of
// single units.
func (p *Plan) Limited() bool { return p.limited }

// Settled reports whether every declared computed field is true after the
// changes, for the units that were compared. It is false when one that is not
// true was left as it is: it cannot be edited exactly, the review marker has
// an unknown value, or there is no file a declared hash could be that of.
func (p *Plan) Settled() bool { return !p.left }

// Unread returns the indexes of the units whose content is there and was not
// read.
func (p *Plan) Unread() []int { return slices.Clone(p.unread) }

// Digest returns the digest of the content of unit i as NewPlan read it, with
// the algorithm the unit declares or SHA-256. It is the zero Digest when
// there is none. AcceptOptions.Digest takes it.
func (p *Plan) Digest(i int) integrity.Digest {
	if i < 0 || i >= len(p.digests) {
		return integrity.Digest{}
	}
	return p.digests[i]
}

// Changes returns the planned changes: those of the units in declaration
// order, then those of the root. It is empty when the manifest is in sync
// as far as the files could be read.
func (p *Plan) Changes() []Change { return slices.Clone(p.changes) }

// Diagnostics returns what the run left as it is and why, sorted by source
// position. A unit that got no computed field has diag.SyncUnitSkipped. The
// findings of the file system rules about unit paths are among them, with
// the codes and severities package validate gives them; one of severity
// error is about its unit and did not stop the run.
func (p *Plan) Diagnostics() []diag.Diagnostic { return slices.Clone(p.diags) }

// planner is the state of one NewPlan or one NewAcceptance.
type planner struct {
	*Plan
	opts  Options
	m     *manifest.Manifest
	found *diag.Collector
	// listed is the most diagnostics the plan lists.
	listed int
	// nodes holds the YAML node of each unit of m, by the same index.
	nodes []*document.Node
	// today is the UTC date of the clock.
	today string
	// omit is true for a manifest that omits the computed fields.
	omit bool
}

// NewPlan compares the manifest in src with the files it describes and
// returns the changes that make its computed fields true. It writes nothing.
//
// A manifest with an error of the reading or the static rules is refused
// whole, with diag.SyncManifestInvalid: its fields cannot be trusted to mean
// what they seem to. That includes a manifest with a path that is a URL or
// leaves its directory. A unit whose file cannot be used (missing, a link
// out of the directory, an ambiguous path, over a limit) keeps its values
// and is reported, and the other units are synced.
//
// ctx bounds the time spent on files: the units not read when it ends are
// reported like those a limit skipped. Every error is an *Error.
func NewPlan(ctx context.Context, src []byte, opts Options) (*Plan, error) {
	p, err := read(src, opts.Now)
	if err != nil {
		return nil, err
	}
	p.opts = opts
	m := p.m
	units := m.Units.Value()
	contents, found := validate.Contents(m, validate.Options{
		Root: opts.Root, ManifestPath: opts.ManifestPath, Context: ctx, Files: opts.Files, MaxDiagnostics: maxFindings,
	})
	if contents == nil && len(units) > 0 {
		return nil, &Error{Code: diag.RootUnusable, Diagnostics: found}
	}

	if opts.MaxDiagnostics > 0 {
		p.listed = opts.MaxDiagnostics
	}
	for _, d := range found {
		p.skipped = p.skipped || d.Code == diag.FileChecksSkipped
		p.found.Add(d)
	}
	p.digests = make([]integrity.Digest, len(units))
	for i, content := range contents {
		p.digests[i] = content.Digest
		p.limited = p.limited || content.Limited
		if content.Unread {
			p.unread = append(p.unread, i)
		}
	}
	for _, d := range found {
		// An error about a unit is a declared value that no file bears out,
		// such as the hash of a file that is gone. That a hash was not
		// verified because the content was not read is no such thing.
		if d.Severity == diag.SeverityError && !(d.Code == diag.ContentHashNotVerified && p.isUnread(d)) {
			p.left = true
		}
	}
	estimates := make([]manifest.Opt[int64], len(units))
	for i := range units {
		estimates[i], _ = p.unit(i, &units[i], p.nodes[i], contents[i])
	}
	p.rootHints(estimates)
	p.updated()
	return p.finish(), nil
}

// isUnread reports whether a diagnostic is about a unit whose content was not
// read.
func (p *planner) isUnread(d diag.Diagnostic) bool {
	return slices.ContainsFunc(p.unread, func(i int) bool { return strings.HasPrefix(d.Path, "units["+strconv.Itoa(i)+"]") })
}

// read reads a manifest that is to be changed. It refuses one with an error
// of the reading or the static rules, and one that cannot be edited.
func read(src []byte, now time.Time) (*planner, error) {
	today := temporal.Day(now)
	if !today.Valid() {
		return nil, &Error{Code: diag.SyncClockInvalid, Detail: "the evaluation time is missing, or is outside the years 0000 to 9999"}
	}
	src = bytes.Clone(src)
	m, ds := manifest.Parse(src, document.Limits{})
	if m != nil {
		ds = append(ds, validate.Validate(m, validate.Options{Now: now})...)
	}
	if m == nil || diag.HasErrors(ds) {
		return nil, &Error{Code: diag.SyncManifestInvalid, Diagnostics: ds}
	}
	doc := m.Document()
	units := m.Units.Value()
	// The index of a unit in the model addresses it in the file. They are
	// the same as long as the reader left no entry out, which is an error
	// above; an edit of the wrong unit would be worse than a refusal. So the
	// comparison of the lengths below is a second line of defence: no input
	// is known that reaches it, and no test does.
	// A manifest that only includes others may have no units field at all.
	var nodes []*document.Node
	if list := doc.Root().Get("units"); list != nil {
		nodes = list.Items
	}
	if len(nodes) != len(units) {
		return nil, &Error{Code: diag.SyncManifestInvalid, Detail: "the units list has an invalid entry"}
	}
	file, err := yamledit.Parse(doc.Directive11())
	if err != nil {
		return nil, &Error{Code: diag.SyncNotEditable, Err: err}
	}
	return &planner{
		Plan:   &Plan{src: src, doc: doc, file: file, now: now},
		m:      m,
		found:  diag.NewCollector(maxFindings),
		listed: validate.DefaultMaxDiagnostics,
		nodes:  nodes,
		omit:   OmitsComputed(m),
		today:  today.String(),
	}, nil
}

// finish returns the plan with its diagnostics in order.
func (p *planner) finish() *Plan {
	p.found.Sort()
	p.diags = p.found.Shortened(p.listed)
	return p.Plan
}

// report adds a diagnostic about a field of a unit, or of the root when u
// is nil.
func (p *planner) report(sev diag.Severity, code diag.Code, i int, u *manifest.Unit, field, format string, args ...any) {
	p.left = p.left || code == diag.SyncNotEditable || code == diag.SyncReviewMarkerUnknown
	d := diag.Diagnostic{Code: code, Severity: sev, Message: fmt.Sprintf(format, args...), Path: field}
	if u != nil {
		d.Path = "units[" + strconv.Itoa(i) + "]"
		if field != "" {
			d.Path += "." + field
		}
		d.Unit = diag.Clip(u.ID.Value(), diag.MaxValueLength)
		d.Line, d.Column = u.Line, u.Column
	}
	p.found.Add(d)
}

// accept adds changes and the edits that make them to the plan.
func (p *planner) accept(changes []Change, edits []yamledit.Edit) {
	p.changes = append(p.changes, changes...)
	p.edits = append(p.edits, edits...)
}

// rootHints plans the two sums. estimates holds the estimate each unit has
// after the run: those of the manifest, then those the plan adds.
//
// The specification defines the total as the "sum of all unit
// token_estimate values" (SPEC.md:2710), so a unit without an estimate adds
// nothing, and that is reported: a reader of the total alone cannot see it.
func (p *planner) rootHints(estimates []manifest.Opt[int64]) {
	if p.m.Composition.IsSet() {
		p.report(diag.SeverityInfo, diag.SyncCompositionNotSynced, -1, nil, "composition",
			"only the units of this manifest were synced and counted, not included units or overrides")
	}
	const field = "hints"
	if p.m.Hints.IsInvalid() {
		p.report(diag.SeverityWarning, diag.SyncNotEditable, -1, nil, field, "hints is not a mapping and was not changed")
		return
	}
	declared := p.m.Hints.Value()
	if p.omit && declared.TotalTokenEstimate.IsAbsent() && declared.UnitCount.IsAbsent() {
		return // no sum is wanted, so there is nothing to say about one
	}
	h := p.newHints(-1, "", p.doc.Root())

	units := p.m.Units.Value()
	seen := make(map[string]bool, len(units))
	var count, without int
	var sum int64
	overflow := false
	for i := range estimates {
		// A later unit that repeats an id is not a unit of the manifest
		// (SPEC §7), so it is not counted. A unit that the plan adds has an
		// id that no other has.
		if i < len(units) {
			id := units[i].ID.Value()
			if seen[id] {
				continue
			}
			seen[id] = true
		}
		count++
		n, ok := estimates[i].Get()
		switch {
		case !ok || n < 0:
			without++
		case n > math.MaxInt64-sum:
			overflow = true
		default:
			sum += n
		}
	}
	switch {
	case count == 0:
		// The manifest only includes others. Nothing is computed for it,
		// and a sum it declares cannot be the sum of units it does not have.
		if !declared.TotalTokenEstimate.IsAbsent() {
			p.report(diag.SeverityWarning, diag.SyncTotalNotComputed, -1, nil, "hints.total_token_estimate",
				"the manifest declares no units; the field was not changed")
		}
	case overflow:
		p.report(diag.SeverityWarning, diag.SyncTotalNotComputed, -1, nil, "hints.total_token_estimate",
			"the sum of the estimates is out of range; the field was not changed")
	case without == count:
		// A zero would tell an agent that the manifest costs nothing.
		p.report(diag.SeverityWarning, diag.SyncTotalNotComputed, -1, nil, "hints.total_token_estimate",
			"no unit has a token estimate; the field was not changed")
	default:
		h.integer("total_token_estimate", declared.TotalTokenEstimate, sum)
		if without > 0 {
			p.report(diag.SeverityInfo, diag.SyncTotalIncomplete, -1, nil, "hints.total_token_estimate",
				"%d of %d units have no token estimate and count as 0 in the sum", without, count)
		}
	}
	if count > 0 || !declared.UnitCount.IsAbsent() {
		h.integer("unit_count", declared.UnitCount, int64(count))
	}
	edits := h.edits()
	if err := p.file.Check(edits...); err != nil {
		p.report(diag.SeverityWarning, diag.SyncNotEditable, -1, nil, field, "hints cannot be edited and was not changed: %s", clip(err.Error()))
		return
	}
	p.accept(h.changes, edits)
}

// updated plans the root date, when the plan changes something else.
// SPEC.md:208 defines it as the date "when this manifest was last modified".
func (p *planner) updated() {
	today := p.today
	if len(p.changes) == 0 {
		return
	}
	if p.omit && p.m.Updated.IsAbsent() {
		return
	}
	old, ok := p.m.Updated.Get()
	if ok && old == today {
		return
	}
	if !ok {
		old = p.m.Updated.Raw()
	}
	edit := yamledit.Set(yamledit.Path{yamledit.Key("updated")}, yamledit.String(today))
	if err := p.file.Check(edit); err != nil {
		p.report(diag.SeverityWarning, diag.SyncNotEditable, -1, nil, "updated", "updated cannot be edited and was not changed: %s", clip(err.Error()))
		return
	}
	p.accept([]Change{{Index: -1, Field: "updated", Old: old, New: today, Reason: ReasonManifestChanged,
		path: []string{"updated"}, value: today}}, []yamledit.Edit{edit})
}

// clip cuts text that repeats something from the manifest.
func clip(text string) string { return diag.Clip(text, 2*diag.MaxValueLength) }
