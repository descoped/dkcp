package sync

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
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
	// MaxDiagnostics is the most diagnostics a plan holds, the notice of
	// truncation included; zero means validate.DefaultMaxDiagnostics.
	MaxDiagnostics int
}

// Reason says why a field changes.
type Reason string

const (
	// ReasonAbsent: the field was not declared.
	ReasonAbsent Reason = "absent"
	// ReasonStale: the declared value is not the computed one.
	ReasonStale Reason = "stale"
	// ReasonContentChanged: the declared hash does not match the content.
	// It is the reason for the new hash and for the review marker.
	ReasonContentChanged Reason = "content_changed"
	// ReasonManifestChanged: another field of the manifest changes. It is
	// the reason for "updated".
	ReasonManifestChanged Reason = "manifest_changed"
	// ReasonAccepted: a person confirmed the unit. It is the reason for
	// every change of a unit that NewAcceptance plans.
	ReasonAccepted Reason = "accepted"
)

// Change is one planned change of one field.
type Change struct {
	// Index is the position of the unit in units, counted from zero, and
	// -1 for a field of the root.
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
	// removed, which only NewAcceptance plans.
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
	// nodes holds the YAML node of each unit of m, by the same index.
	nodes []*document.Node
	// today is the UTC date of the clock.
	today string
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
		Root: opts.Root, ManifestPath: opts.ManifestPath, Context: ctx, Files: opts.Files, MaxDiagnostics: opts.MaxDiagnostics,
	})
	if contents == nil && len(units) > 0 {
		return nil, &Error{Code: diag.RootUnusable, Diagnostics: found}
	}

	if opts.MaxDiagnostics > 0 {
		p.found = diag.NewCollector(opts.MaxDiagnostics)
	}
	for _, d := range found {
		p.found.Add(d)
	}
	estimates := make([]manifest.Opt[int64], len(units))
	for i := range units {
		estimates[i] = p.unit(i, &units[i], p.nodes[i], contents[i])
	}
	p.rootHints(estimates)
	p.updated()
	return p.finish(), nil
}

// read reads a manifest that is to be changed. It refuses one with an error
// of the reading or the static rules, and one that cannot be edited.
func read(src []byte, now time.Time) (*planner, error) {
	today := temporal.Day(now)
	if !today.Valid() {
		return nil, &Error{Code: diag.SyncClockInvalid, Detail: "the clock is not set, or is outside the years 0000 to 9999"}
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
	// above; an edit of the wrong unit would be worse than a refusal.
	// A manifest that only includes others may have no units field at all.
	var nodes []*document.Node
	if list := doc.Root().Get("units"); list != nil {
		nodes = list.Items
	}
	if len(nodes) != len(units) {
		return nil, &Error{Code: diag.SyncManifestInvalid, Detail: "the list of units could not be read in full"}
	}
	file, err := yamledit.Parse(doc.Directive11())
	if err != nil {
		return nil, &Error{Code: diag.SyncNotEditable, Err: err}
	}
	return &planner{
		Plan:  &Plan{src: src, doc: doc, file: file, now: now},
		m:     m,
		found: diag.NewCollector(validate.DefaultMaxDiagnostics),
		nodes: nodes,
		today: today.String(),
	}, nil
}

// finish returns the plan with its diagnostics in order.
func (p *planner) finish() *Plan {
	p.found.Sort()
	p.diags = p.found.Diagnostics()
	return p.Plan
}

// report adds a diagnostic about a field of a unit, or of the root when u
// is nil.
func (p *planner) report(sev diag.Severity, code diag.Code, i int, u *manifest.Unit, field, format string, args ...any) {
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
// after the run.
//
// The specification defines the total as the "sum of all unit
// token_estimate values" (SPEC.md:2710), so a unit without an estimate adds
// nothing, and that is reported: a reader of the total alone cannot see it.
func (p *planner) rootHints(estimates []manifest.Opt[int64]) {
	if p.m.Composition.IsSet() {
		p.report(diag.SeverityInfo, diag.SyncCompositionNotSynced, -1, nil, "composition",
			"only the units this manifest declares were synced and counted, not the included units or the overrides")
	}
	const field = "hints"
	if p.m.Hints.IsInvalid() {
		p.report(diag.SeverityWarning, diag.SyncNotEditable, -1, nil, field, "hints is not a mapping; it was left as it is")
		return
	}
	declared := p.m.Hints.Value()
	h := newHints(-1, "", p.doc.Root())

	units := p.m.Units.Value()
	seen := make(map[string]bool, len(units))
	var count, without int
	var sum int64
	overflow := false
	for i := range units {
		// A later unit that repeats an id is not a unit of the manifest
		// (SPEC §7), so it is not counted.
		id := units[i].ID.Value()
		if seen[id] {
			continue
		}
		seen[id] = true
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
				"the manifest has no units of its own; the field was left as it is")
		}
	case overflow:
		p.report(diag.SeverityWarning, diag.SyncTotalNotComputed, -1, nil, "hints.total_token_estimate",
			"the sum of the estimates is out of range; the field was left as it is")
	case without == count:
		// A zero would tell an agent that the manifest costs nothing.
		p.report(diag.SeverityWarning, diag.SyncTotalNotComputed, -1, nil, "hints.total_token_estimate",
			"no unit has a token estimate; the field was left as it is")
	default:
		h.integer("total_token_estimate", declared.TotalTokenEstimate, sum)
		if without > 0 {
			p.report(diag.SeverityInfo, diag.SyncTotalIncomplete, -1, nil, "hints.total_token_estimate",
				"%d of %d units have no token estimate and add nothing to the sum", without, count)
		}
	}
	if count > 0 || !declared.UnitCount.IsAbsent() {
		h.integer("unit_count", declared.UnitCount, int64(count))
	}
	edits := h.edits()
	if err := p.file.Check(edits...); err != nil {
		p.report(diag.SeverityWarning, diag.SyncNotEditable, -1, nil, field, "hints cannot be edited and was left as it is: %s", clip(err.Error()))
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
	old, ok := p.m.Updated.Get()
	if ok && old == today {
		return
	}
	if !ok {
		old = p.m.Updated.Raw()
	}
	edit := yamledit.Set(yamledit.Path{yamledit.Key("updated")}, yamledit.String(today))
	if err := p.file.Check(edit); err != nil {
		p.report(diag.SeverityWarning, diag.SyncNotEditable, -1, nil, "updated", "updated cannot be edited and was left as it is: %s", clip(err.Error()))
		return
	}
	p.accept([]Change{{Index: -1, Field: "updated", Old: old, New: today, Reason: ReasonManifestChanged,
		path: []string{"updated"}, value: today}}, []yamledit.Edit{edit})
}

// clip cuts text that repeats something from the manifest.
func clip(text string) string { return diag.Clip(text, 2*diag.MaxValueLength) }
