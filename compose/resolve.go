package compose

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
)

// The states of a source during the resolution.
const (
	stateNew uint8 = iota
	// stateActive: the manifest is being resolved, so an include that
	// names it closes a cycle.
	stateActive
	stateDone
)

// resolved is the composition of one manifest: its included units after
// overrides and excludes, then its own units.
type resolved struct {
	units []manifest.Unit
	prov  []Provenance
	rels  []manifest.Relationship
	// height is the longest chain of includes below this manifest.
	height int
	// claims are the prefixes in the ids of its units, each with the
	// manifest it belongs to.
	claims []claim
}

// claim says which manifest a prefix belongs to. Every id and every
// reference that begins with the prefix comes from that manifest.
type claim struct {
	prefix string
	source int
}

// composer holds the state of one run.
type composer struct {
	ctx    context.Context
	loader Loader
	opts   Options
	lim    Limits
	res    *Result
	diags  *diag.Collector

	index map[Identity]int
	state []uint8
	done  []*resolved
	// stack holds the manifests being resolved, the entry manifest first.
	stack []int

	includes   int
	units      int
	references int
	bytes      int64
	// hints is the root hints block of the composed manifest: the entry
	// manifest's, without the computed values that composition made wrong.
	hints manifest.Opt[manifest.ManifestHints]
	// halted is set when a limit is reached or the run is cancelled. No
	// further work is done; the error that set it is already reported.
	halted bool
}

func newComposer(ctx context.Context, loader Loader, opts Options) *composer {
	return &composer{
		ctx: ctx, loader: loader, opts: opts, lim: opts.Limits.withDefaults(),
		res:   &Result{},
		diags: diag.NewCollector(manifest.MaxDiagnostics),
		index: map[Identity]int{},
	}
}

// where says what a diagnostic is about: a field of one source file.
type where struct {
	source       int
	path         string
	unit         string
	line, column int
}

// fixed is text of this package, such as a list of field names, that a
// message repeats in full. Text that an author wrote is passed as a string
// and is cut to a bounded length.
type fixed string

func (c *composer) report(sev diag.Severity, code diag.Code, at where, format string, args ...any) {
	// Nothing is built for a diagnostic that would not be listed: a hostile
	// manifest can provoke one per entry.
	if !c.diags.Accepts(sev) {
		c.diags.Omit(1)
		return
	}
	for i, arg := range args {
		if text, ok := arg.(string); ok {
			args[i] = diag.Clip(text, diag.MaxValueLength)
		}
	}
	d := diag.Diagnostic{
		Code: code, Severity: sev, Message: fmt.Sprintf(format, args...),
		Path: at.path, Unit: diag.Clip(at.unit, diag.MaxValueLength), Line: at.line, Column: at.column,
	}
	if at.source >= 0 && at.source < len(c.res.Sources) {
		d.Source = c.res.Sources[at.source].ID.Name
	}
	c.diags.Add(d)
}

func (c *composer) errorf(code diag.Code, at where, format string, args ...any) {
	c.report(diag.SeverityError, code, at, format, args...)
}

func (c *composer) warnf(code diag.Code, at where, format string, args ...any) {
	c.report(diag.SeverityWarning, code, at, format, args...)
}

func (c *composer) infof(code diag.Code, at where, format string, args ...any) {
	c.report(diag.SeverityInfo, code, at, format, args...)
}

// loadFailure reports the refusal of the loader. at carries the position of
// the include entry; its source is the manifest that declares the entry.
func (c *composer) loadFailure(id Identity, at diag.Diagnostic, err error) {
	code, detail := diag.CompositionSourceUnreadable, "the source cannot be read"
	var le *LoadError
	if errors.As(err, &le) && le.Code != "" {
		code, detail = le.Code, le.Detail
	}
	if code == diag.CompositionCancelled {
		c.halted = true
	}
	at.Code, at.Severity = code, diag.SeverityError
	at.Message = fmt.Sprintf("the source %q: %s", diag.Clip(id.Name, diag.MaxValueLength), detail)
	c.diags.Add(at)
}

// addSource records a manifest that was read.
func (c *composer) addSource(id Identity, data []byte, entry bool) int {
	// SHA-256 is always a supported algorithm, so Sum cannot fail.
	digest, _ := integrity.Sum(integrity.SHA256, data)
	c.res.Sources = append(c.res.Sources, Source{
		ID: id, Entry: entry, Size: len(data), Digest: digest, data: data,
		// A source starts as verified and is lowered by each include entry
		// that names it; the entry manifest is named by none.
		Integrity: Verified,
	})
	if entry {
		c.res.Sources[0].Integrity = Unverified
	}
	c.state = append(c.state, stateNew)
	c.done = append(c.done, nil)
	idx := len(c.res.Sources) - 1
	c.index[id] = idx
	return idx
}

// parse builds the manifest of a source from the bytes that were read, once.
// It reports false, after an error, when they are not a manifest.
func (c *composer) parse(idx int, at where) bool {
	src := &c.res.Sources[idx]
	if !src.parsed {
		src.parsed = true
		src.Manifest, src.Diagnostics = manifest.Parse(src.data, c.opts.Document)
		if src.Manifest != nil && !src.Entry {
			src.Diagnostics = append(src.Diagnostics, missing(src.Manifest)...)
		}
		if diag.HasErrors(src.Diagnostics) {
			src.Manifest = nil
		}
	}
	if src.Manifest != nil {
		return true
	}
	first := "it is not a manifest"
	if errs := diag.WithSeverity(src.Diagnostics, diag.SeverityError); len(errs) > 0 {
		first = string(errs[0].Code) + ": " + errs[0].Message
	}
	c.errorf(diag.CompositionSourceInvalid, at, "the manifest %q cannot be read: %s", src.ID.Name, first)
	return false
}

// missing returns what an included file lacks to be a manifest. The unit
// entries that cannot be read are left to checkList, which reports them for
// every manifest of the composition alike (K25).
func missing(m *manifest.Manifest) []diag.Diagnostic {
	return slices.DeleteFunc(m.Missing(), func(d diag.Diagnostic) bool {
		return d.Path == "units" && (m.Units.IsInvalid() || m.Units.Dropped() > 0)
	})
}

// run resolves the composition that starts at the manifest id with the
// given bytes.
func (c *composer) run(id Identity, data []byte) *Result {
	if int64(len(data)) > c.lim.MaxBytes {
		c.diags.Add(diag.Diagnostic{
			Code: diag.CompositionTooLarge, Severity: diag.SeverityError, Source: id.Name,
			Message: fmt.Sprintf("the manifest is %d bytes; the limit for a composition is %d", len(data), c.lim.MaxBytes),
		})
		return c.finish(nil)
	}
	c.bytes = int64(len(data))
	idx := c.addSource(id, data, true)
	if !c.parse(idx, where{source: idx}) {
		return c.finish(nil)
	}
	return c.finish(c.resolve(idx, 0))
}

// finish builds the Result. r is nil when the entry manifest could not be
// resolved.
func (c *composer) finish(r *resolved) *Result {
	res := c.res
	if r != nil && !c.halted {
		c.checkRootStatements(r)
		c.checkRootHints(r)
		c.checkAliases(r)
	}
	res.Diagnostics = c.diags.Diagnostics()
	if r == nil || c.halted || diag.HasErrors(res.Diagnostics) {
		return res
	}
	entry := res.Sources[0].Manifest
	if entry.Composition.IsAbsent() {
		// Nothing to resolve: the manifest is the result, as written.
		res.Manifest = entry
		written := entry.Units.Value()
		res.Units = make([]Provenance, len(written))
		for i := range written {
			res.Units[i] = Provenance{DeclaredID: written[i].ID.Value(), DeclaredPath: written[i].Path.Value()}
		}
		return res
	}

	out := *entry
	out.Composition = manifest.Opt[manifest.Composition]{}
	if hasIncludes(entry) {
		clearContentDefaults(&out)
	}
	out.Hints = c.hints
	if len(r.units) > 0 || !entry.Units.IsAbsent() {
		out.Units = entry.Units.With(r.units[:len(r.units):len(r.units)])
	}
	if len(r.rels) > 0 || !entry.Relationships.IsAbsent() {
		out.Relationships = entry.Relationships.With(r.rels[:len(r.rels):len(r.rels)])
	}
	res.Manifest = &out
	res.Units = r.prov
	return res
}

func hasIncludes(m *manifest.Manifest) bool {
	return len(m.Composition.Value().Includes.Value()) > 0
}

// spend counts n units against the budget and reports whether the run may
// go on.
func (c *composer) spend(n int, at where) bool {
	if c.cancelled(at) {
		return false
	}
	c.units += n
	if c.units > c.lim.MaxUnits {
		c.halted = true
		c.errorf(diag.CompositionTooManyUnits, at,
			"the composition handles more than %d units", c.lim.MaxUnits)
		return false
	}
	return true
}

// spendReferences counts n relationships, references between units or
// aliases against their budget. Units alone do not bound the work: a unit
// can hold a long list of them and a manifest many relationships, and each
// is handled every time it is merged.
func (c *composer) spendReferences(n int, at where) bool {
	if c.halted {
		return false
	}
	c.references += n
	if c.references > c.lim.MaxReferences {
		c.halted = true
		c.errorf(diag.CompositionTooManyReferences, at,
			"the composition handles more than %d relationships, references between units and aliases", c.lim.MaxReferences)
		return false
	}
	return true
}

// cancelled reports, once, that the context of the run is done.
func (c *composer) cancelled(at where) bool {
	if c.halted {
		return true
	}
	if err := c.ctx.Err(); err != nil {
		c.halted = true
		c.errorf(diag.CompositionCancelled, at, "the run was cancelled: %v", err)
		return true
	}
	return false
}

// resolve composes the manifest of source idx, which is depth includes
// below the entry manifest.
func (c *composer) resolve(idx, depth int) *resolved {
	c.state[idx] = stateActive
	c.stack = append(c.stack, idx)
	m := c.res.Sources[idx].Manifest
	isEntry := c.res.Sources[idx].Entry
	r := &resolved{}
	mg := newMerge()

	comp := m.Composition.Value()
	if m.Composition.IsInvalid() {
		line, column := m.Composition.Pos()
		c.errorf(diag.CompositionEntryMalformed, where{source: idx, path: "composition", line: line, column: column},
			"the composition block is not a mapping; nothing of it can be applied")
	}
	c.checkList(idx, "composition.includes", comp.Includes.IsInvalid(), comp.Includes.Dropped(), posOf(comp.Includes))
	c.checkList(idx, "composition.overrides", comp.Overrides.IsInvalid(), comp.Overrides.Dropped(), posOf(comp.Overrides))
	c.checkList(idx, "composition.excludes", comp.Excludes.IsInvalid(), comp.Excludes.Dropped(), posOf(comp.Excludes))

	includes := comp.Includes.Value()
	for i := range includes {
		if c.halted {
			break
		}
		child, state, prefix, ok := c.include(mg, idx, i, &includes[i], depth)
		if !ok {
			continue
		}
		cr := c.done[child]
		r.height = max(r.height, cr.height+1)
		c.mergeInclude(mg, idx, child, cr, prefix, state, i)
	}
	if !c.halted {
		c.applyOverrides(mg, idx, comp.Overrides.Value())
		excluded := c.applyExcludes(mg, idx, comp.Excludes.Value())
		c.mergeLocal(mg, idx, m, isEntry, excluded)
		c.checkExcluded(mg, idx, comp.Excludes.Value(), excluded)
	}

	r.units, r.prov = mg.compact()
	r.rels = mg.rels
	r.claims = mg.claims
	c.stack = c.stack[:len(c.stack)-1]
	c.state[idx] = stateDone
	c.done[idx] = r
	return r
}

type position struct{ line, column int }

func posOf[T any](o manifest.Opt[T]) position {
	line, column := o.Pos()
	return position{line, column}
}

// checkList reports a list of the composition block that is not the list
// its author wrote: it has the wrong type, or it lost an entry of the wrong
// type. What the missing entry would have done is unknown. For an exclude
// or an override it may have been a limit, so the composition fails.
func (c *composer) checkList(idx int, path string, invalid bool, dropped int, pos position) {
	at := where{source: idx, path: path, line: pos.line, column: pos.column}
	switch {
	case invalid:
		c.errorf(diag.CompositionEntryMalformed, at, "%s is not a list", path)
	case dropped > 0:
		c.errorf(diag.CompositionEntryMalformed, at, "%d entries of %s are not mappings and cannot be applied", dropped, path)
	}
}

// include resolves one include entry of source parent: it finds the
// manifest, reads it if it is new, checks the pins of the entry on the bytes
// that were read, and composes the manifest. It reports false, after a
// diagnostic, when the entry contributes nothing.
func (c *composer) include(mg *merge, parent, i int, inc *manifest.Include, depth int) (child int, state Integrity, prefix string, ok bool) {
	path := fmt.Sprintf("composition.includes[%d]", i)
	at := where{source: parent, path: path + ".source", line: inc.Line, column: inc.Column}
	if line, column := inc.Source.Pos(); line > 0 {
		at.line, at.column = line, column
	}
	if c.cancelled(at) {
		return 0, 0, "", false
	}
	c.includes++
	if c.includes > c.lim.MaxIncludes {
		c.halted = true
		c.errorf(diag.CompositionTooManyIncludes, at,
			"the composition has more than %d include entries", c.lim.MaxIncludes)
		return 0, 0, "", false
	}
	c.res.Includes = append(c.res.Includes, Include{From: parent, Index: i, Source: -1})
	record := len(c.res.Includes) - 1

	ref, set := inc.Source.Get()
	if !set || ref == "" {
		c.errorf(diag.CompositionEntryMalformed, at, "the include has no source")
		return 0, 0, "", false
	}
	c.res.Includes[record].Ref = ref

	if !inc.As.IsAbsent() {
		prefix, set = inc.As.Get()
		if !set || !manifest.IsIncludePrefix(prefix) {
			line, column := inc.As.Pos()
			c.errorf(diag.CompositionPrefixInvalid, where{source: parent, path: path + ".as", line: line, column: column},
				"the prefix %q is not usable: it must be 1 to 64 lowercase letters, digits, dots and hyphens",
				inc.As.Or(inc.As.Raw()))
			return 0, 0, "", false
		}
		c.res.Includes[record].As = prefix
	}

	parentID := c.res.Sources[parent].ID
	id, err := c.loader.Resolve(parentID, ref)
	if err != nil {
		c.loadFailure(Identity{Name: ref}, c.entryDiagnostic(at), err)
		return 0, 0, "", false
	}

	if parentID.Remote && !id.Remote {
		// Whatever the loader allows, a manifest that was fetched does not
		// get to name a file of this machine.
		c.loadFailure(Identity{Name: ref}, c.entryDiagnostic(at), &LoadError{Code: diag.PathEscapesRoot, Ref: ref,
			Detail: "a remote manifest cannot include a local file"})
		return 0, 0, "", false
	}

	if id.Remote {
		if _, err := url.Parse(id.Name); err != nil {
			c.loadFailure(Identity{Name: ref}, c.entryDiagnostic(at), &LoadError{Code: diag.CompositionSourceUnreadable, Ref: ref,
				Detail: "the name of the remote manifest is not a URL"})
			return 0, 0, "", false
		}
	}

	child, known := c.index[id]
	if known && c.state[child] == stateActive {
		c.reportCycle(at, child)
		return 0, 0, "", false
	}
	if depth+1 > c.lim.MaxDepth {
		c.errorf(diag.CompositionTooDeep, at,
			"the include of %q is %d levels below the manifest the composition starts at; the limit is %d",
			id.Name, depth+1, c.lim.MaxDepth)
		return 0, 0, "", false
	}
	if !known {
		data, err := c.loader.Read(c.ctx, id)
		if err != nil {
			c.loadFailure(id, c.entryDiagnostic(at), err)
			return 0, 0, "", false
		}
		c.bytes += int64(len(data))
		if c.bytes > c.lim.MaxBytes {
			c.halted = true
			c.errorf(diag.CompositionTooLarge, at,
				"the manifests of the composition are together larger than %d bytes", c.lim.MaxBytes)
			return 0, 0, "", false
		}
		child = c.addSource(id, data, false)
	}
	c.res.Includes[record].Source = child

	// The pins are judged on the bytes that were read, before anything is
	// parsed, and the same bytes are parsed afterwards.
	keep, why := c.keepable(child, prefix)
	if c.res.Sources[child].Integrity == Failed && c.opts.KeepFailedIncludesAsPointers {
		// The bytes failed the pin of an earlier entry, which was kept as
		// a pointer. They are not what an author pinned, whatever this
		// entry declares, so this entry is a pointer too, or an error.
		rec := &c.res.Includes[record]
		rec.Integrity = Failed
		if !keep {
			c.errorf(diag.CompositionIntegrityFailed, at,
				"the bytes of %q fail the pin of another include; the manifest is not read%s", id.Name, fixed(why))
			return 0, 0, "", false
		}
		rec.Pointer = true
		c.warnf(diag.CompositionIncludeFailed, at,
			"the bytes of %q fail the pin of another include; the manifest is not read, and the include is kept as a pointer with no units",
			id.Name)
		c.claimPrefix(mg, at, parent, i, child, claim{prefix, child})
		return 0, 0, "", false
	}
	state = c.checkPins(parent, i, inc, child, record, keep, why)
	c.res.Includes[record].Integrity = state
	c.res.Sources[child].Integrity = weakest(c.res.Sources[child].Integrity, state)
	if c.res.Sources[child].Integrity == Failed {
		// Failed by this entry or by an earlier one: the bytes are not
		// what an author pinned, and they are not parsed.
		if c.res.Includes[record].Pointer {
			c.claimPrefix(mg, at, parent, i, child, claim{prefix, child})
		}
		return 0, 0, "", false
	}
	if !c.parse(child, at) {
		return 0, 0, "", false
	}

	switch c.state[child] {
	case stateDone:
		// Reached before by another path: composed once, used again. The
		// chain below it must still fit under this entry.
		if depth+1+c.done[child].height > c.lim.MaxDepth {
			c.errorf(diag.CompositionTooDeep, at,
				"the includes below %q reach %d levels below the manifest the composition starts at; the limit is %d",
				id.Name, depth+1+c.done[child].height, c.lim.MaxDepth)
			return 0, 0, "", false
		}
	default:
		c.resolve(child, depth+1)
	}
	if c.halted {
		return 0, 0, "", false
	}
	return child, state, prefix, true
}

// keepable reports whether an include of source child under prefix may be
// kept as a pointer if its pin fails (Options.KeepFailedIncludesAsPointers).
// When the option is set and the include may not be kept, why says so, for
// the end of the error message.
//
// The units of a failed include are left out without being read, so their
// ids are unknown. Leaving them out must not change what another unit is.
// Within one list a later include replaces a unit of an earlier one with
// the same id, so the units left out could have replaced any earlier unit
// whose id they could have had. With a prefix their ids all begin with it,
// and a prefix belongs to one manifest (claimPrefix), so no unit of another
// manifest has such an id. Without a prefix they could have had any id, and
// the include is not kept.
func (c *composer) keepable(child int, prefix string) (keep bool, why string) {
	switch {
	case !c.opts.KeepFailedIncludesAsPointers:
		return false, ""
	case c.res.Sources[child].parsed:
		return false, "; it cannot be kept as a pointer: another include has already read these bytes into the composition"
	case prefix == "":
		return false, "; it cannot be kept as a pointer: it has no \"as\" prefix, so its units could have replaced units of earlier includes"
	}
	return true, ""
}

// claimPrefix records that a prefix belongs to a manifest in the merge of
// source parent, for include entry i, which names source child. It reports
// false, after an error, when the prefix already belongs to another
// manifest.
//
// The prefix is what keeps a reference inside its own manifest. A reference
// that names no unit there takes the prefix and still names no unit, but
// only while no other manifest can supply an id under the same prefix. So a
// prefix belongs to one manifest: a second include with the same "as" value
// and another source is refused, and so is an include without a prefix that
// brings units of another manifest under it. The same manifest reached by
// two paths has the same units and the same references, and is no conflict.
//
// The claim is made for the prefix and not for the units: an include that
// is kept as a pointer, or whose units are all excluded, holds its prefix.
func (c *composer) claimPrefix(mg *merge, at where, parent, i, child int, cl claim) bool {
	for _, held := range mg.claims {
		if held.prefix != cl.prefix {
			continue
		}
		if held.source == cl.source {
			return true
		}
		at.path = fmt.Sprintf("composition.includes[%d]", i)
		via := ""
		if child != cl.source {
			via = fmt.Sprintf(", which %q includes,", diag.Clip(c.res.Sources[child].ID.Name, diag.MaxValueLength))
		}
		c.errorf(diag.CompositionPrefixConflict, at,
			"the prefix %q belongs to %q in this manifest; %q%s cannot use it too, because a reference in one of them could then name a unit of the other",
			cl.prefix, c.res.Sources[held.source].ID.Name, c.res.Sources[cl.source].ID.Name, fixed(via))
		return false
	}
	mg.claims = append(mg.claims, cl)
	return true
}

// entryDiagnostic is the frame of a diagnostic about an include entry.
func (c *composer) entryDiagnostic(at where) diag.Diagnostic {
	return diag.Diagnostic{Path: at.path, Line: at.line, Column: at.column, Source: c.res.Sources[at.source].ID.Name}
}

// reportCycle reports the cycle that an include of source target closes.
// The members are the manifests being resolved, from target down to the
// manifest that declares the include. They are named in the order they
// include each other, starting with the name that sorts first, so the same
// cycle reads the same whichever of its manifests the composition starts at.
func (c *composer) reportCycle(at where, target int) {
	var names []string
	for i, idx := range c.stack {
		if idx == target {
			for _, member := range c.stack[i:] {
				names = append(names, c.res.Sources[member].ID.Name)
			}
			break
		}
	}
	if len(names) == 0 {
		// Cannot happen: an active manifest is on the stack.
		names = []string{c.res.Sources[target].ID.Name}
	}
	first := 0
	for i := range names {
		if names[i] < names[first] {
			first = i
		}
	}
	names = append(names[first:], names[:first]...)
	if c.res.Cycle == nil {
		c.res.Cycle = names
	}
	shown := names
	if len(shown) > 8 {
		shown = append(append([]string{}, shown[:8]...), "...")
	}
	c.errorf(diag.CompositionCycle, at, "the includes form a cycle: %s",
		strings.Join(append(shown, names[0]), " -> "))
}

// merge is the list of units under construction for one manifest.
type merge struct {
	units []manifest.Unit
	prov  []Provenance
	// dead marks a unit that was replaced or excluded.
	dead  []bool
	index map[string]int
	rels  []manifest.Relationship
	// claims are the prefixes in use in this list, each with the manifest
	// it belongs to.
	claims []claim
	// owned marks the units whose Overridden list this merge has copied,
	// and ownExtra those whose map of unknown fields it has.
	owned, ownExtra map[int]bool
	// relSeen keeps a relationship that arrives twice, through two paths to
	// one manifest, from being listed twice.
	relSeen map[relationshipKey]bool
}

// relationshipKey says when two relationships are one: from, to and type are
// the same text, and neither has a field outside the model or both have the
// fields of the same declaration. Two declarations that write such fields
// are both kept, also when the fields are equal: comparing them would cost
// their size at every merge, and a consumer that reads the three fields
// loses nothing by seeing an edge twice. The same holds for two
// declarations in which one of the three fields is written and is not text.
type relationshipKey struct {
	from, to, kind string
	// odd holds the fields that are not text, compared by the declaration
	// they come from and not by their value.
	odd [3]manifest.Opt[string]
	// extra identifies the map of the fields outside the model.
	extra uintptr
}

func keyOfRelationship(r *manifest.Relationship) relationshipKey {
	var key relationshipKey
	for i, field := range []struct {
		value manifest.Opt[string]
		text  *string
	}{{r.From, &key.from}, {r.To, &key.to}, {r.Type, &key.kind}} {
		if text, ok := field.value.Get(); ok {
			*field.text = text
		} else {
			key.odd[i] = field.value
		}
	}
	if len(r.Extra) > 0 {
		// The map stays in use through the source manifest, and a copy of
		// the relationship shares it, so its address is the declaration.
		key.extra = reflect.ValueOf(r.Extra).Pointer()
	}
	return key
}

func newMerge() *merge {
	return &merge{index: map[string]int{}, relSeen: map[relationshipKey]bool{}}
}

func (m *merge) add(u manifest.Unit, p Provenance) {
	if id := u.ID.Value(); id != "" {
		m.index[id] = len(m.units)
	}
	m.units = append(m.units, u)
	m.prov = append(m.prov, p)
	m.dead = append(m.dead, false)
}

func (m *merge) kill(at int) { m.dead[at] = true }

func (m *merge) addRelationship(r manifest.Relationship) {
	key := keyOfRelationship(&r)
	if m.relSeen[key] {
		return
	}
	m.relSeen[key] = true
	m.rels = append(m.rels, r)
}

// compact returns the units that remain, in order.
func (m *merge) compact() ([]manifest.Unit, []Provenance) {
	units := make([]manifest.Unit, 0, len(m.units))
	prov := make([]Provenance, 0, len(m.units))
	for i := range m.units {
		if !m.dead[i] {
			units = append(units, m.units[i])
			prov = append(prov, m.prov[i])
		}
	}
	return units, prov
}

// mergeInclude adds the units of the composed manifest child to the units
// of parent, as include entry i with the given prefix and state.
func (c *composer) mergeInclude(mg *merge, parent, child int, cr *resolved, prefix string, state Integrity, i int) {
	entry := &c.res.Sources[parent].Manifest.Composition.Value().Includes.Value()[i]
	at := where{source: parent, path: fmt.Sprintf("composition.includes[%d]", i), line: entry.Line, column: entry.Column}
	// Under a prefix, the prefixes of the included manifest stand behind
	// it and belong to it. Without one they become prefixes of this list.
	claims := cr.claims
	if prefix != "" {
		claims = []claim{{prefix, child}}
	}
	for _, cl := range claims {
		if !c.claimPrefix(mg, at, parent, i, child, cl) {
			return
		}
	}
	through := newThroughLists()
	for k := range cr.units {
		if !c.spend(1, at) || !c.spendReferences(references(&cr.units[k]), at) {
			return
		}
		u, p := cr.units[k], cr.prov[k]
		if p.Included {
			p.Integrity = weakest(state, p.Integrity)
			p.Through = through.with(p.Through, child)
		} else {
			p.Included, p.Integrity = true, state
		}
		u = c.rebase(parent, u, p)
		if prefix != "" {
			u = prefixUnit(u, prefix)
		}
		id := u.ID.Value()
		if earlier, taken := mg.index[id]; taken && id != "" {
			// The later include wins (SPEC §3.11). The same unit arriving
			// twice, unchanged, through two paths to one manifest is not a
			// collision.
			old := mg.prov[earlier]
			if old.Source != p.Source || old.DeclaredID != p.DeclaredID || len(old.Overridden) > 0 || len(p.Overridden) > 0 {
				here := at
				here.unit = id
				c.warnf(diag.CompositionIDCollision, here,
					"the unit %q is supplied by %q and again by %q; the later include wins",
					id, c.res.Sources[old.Source].ID.Name, c.res.Sources[p.Source].ID.Name)
			}
			if old.Source == p.Source && old.DeclaredID == p.DeclaredID {
				// One declaration by two paths: what the manifests of either
				// path state at their root was stated for this unit.
				p.Through = through.union(old.Through, p.Through)
			}
			mg.kill(earlier)
		}
		mg.add(u, p)
	}
	if !c.spendReferences(len(cr.rels), at) {
		return
	}
	for _, rel := range cr.rels {
		if prefix != "" {
			rel = prefixRelationship(rel, prefix)
		}
		mg.addRelationship(rel)
	}
}

// throughLists builds the Provenance.Through lists of one merge. Most units
// of a manifest have the same few lists, so each new list is made once and
// shared; the lists of a large composition would otherwise be larger than
// its units.
type throughLists struct {
	made map[[2]*int][]int
	one  map[int][]int
}

func newThroughLists() *throughLists {
	return &throughLists{made: map[[2]*int][]int{}, one: map[int][]int{}}
}

// with returns list with source added.
func (l *throughLists) with(list []int, source int) []int {
	if l.one[source] == nil {
		l.one[source] = []int{source}
	}
	return l.union(list, l.one[source])
}

// union returns the sources of both lists, in ascending order.
func (l *throughLists) union(a, b []int) []int {
	if len(a) == 0 {
		return b
	}
	if len(b) == 0 || &a[0] == &b[0] {
		return a
	}
	key := [2]*int{&a[0], &b[0]}
	if l.made[key] == nil {
		both := slices.Concat(a, b)
		slices.Sort(both)
		l.made[key] = slices.Compact(both)
	}
	return l.made[key]
}

// applyOverrides applies the overrides of source idx, in order, to the
// included units.
//
// Its work is the size of the overrides and of the units they name, not
// their product: a file can hold very many overrides of one large unit.
func (c *composer) applyOverrides(mg *merge, idx int, overrides []manifest.Unit) {
	for i := range overrides {
		o := &overrides[i]
		at := where{source: idx, path: fmt.Sprintf("composition.overrides[%d].id", i), line: o.Line, column: o.Column}
		if line, column := o.ID.Pos(); line > 0 {
			at.line, at.column = line, column
		}
		if c.cancelled(at) {
			return
		}
		id, set := o.ID.Get()
		if !set || id == "" {
			c.errorf(diag.CompositionEntryMalformed, at, "the override has no id")
			continue
		}
		at.unit = id
		target, found := mg.index[id]
		if !found {
			c.warnf(diag.CompositionTargetUnknown, at, "the override names unit %q, which no include supplies", id)
			continue
		}
		if unreadable := unreadableLimits(o); len(unreadable) > 0 {
			// Neither reading is right: without the field the unit keeps a
			// wider value than the author may have meant, and its most
			// restrictive value is not what the author wrote.
			at.path = fmt.Sprintf("composition.overrides[%d]", i)
			c.errorf(diag.CompositionEntryMalformed, at, "the override of unit %q writes a limit that cannot be read: %s",
				id, fixed(strings.Join(unreadable, ", ")))
			continue
		}
		if !c.res.Sources[idx].Entry && !o.ExternalDependsOn.IsAbsent() {
			// As for a declared unit (mergeLocal).
			here := at
			here.path = fmt.Sprintf("composition.overrides[%d].external_depends_on", i)
			c.warnf(diag.CompositionExternalDropped, here,
				"the override of unit %q writes external_depends_on, which refers to the manifests block of this file; "+
					"that block is not carried into a composing manifest, so the entries are dropped", id)
			without := *o
			without.ExternalDependsOn = manifest.Opt[[]manifest.ExternalDependency]{}
			o = &without
		}
		// The map of unknown fields is shared with after once a unit has its own copy: before.Extra is not the
		// state before this override.
		before := mg.units[target]
		after, fields := applyOverride(before, o, mg.ownExtra[target])
		if len(fields) == 0 {
			continue
		}
		mg.units[target] = after
		if len(o.Extra) > 0 {
			if mg.ownExtra == nil {
				mg.ownExtra = map[int]bool{}
			}
			mg.ownExtra[target] = true
		}
		p := &mg.prov[target]
		// The list is shared with every other use of the included manifest,
		// so it is copied before the first field is added, once.
		if !mg.owned[target] {
			if mg.owned == nil {
				mg.owned = map[int]bool{}
			}
			mg.owned[target] = true
			p.Overridden = slices.Clone(p.Overridden)
		}
		p.Overridden = append(p.Overridden, fields...)
		for _, field := range fields {
			if field == "path" {
				// A path is relative to the file it is written in.
				p.PathBase, p.DeclaredPath = idx, after.Path.Value()
			}
		}
		written := func(names ...string) bool {
			return slices.ContainsFunc(names, func(name string) bool { return slices.Contains(fields, name) })
		}
		wider, bounds := widened(&before, &after, written), replacedBounds(&before, &after, written)
		if len(wider)+len(bounds) > 0 {
			at.path = fmt.Sprintf("composition.overrides[%d]", i)
			var what []string
			if len(wider) > 0 {
				what = append(what, "makes it more permissive in: "+strings.Join(wider, ", "))
			}
			if len(bounds) > 0 {
				what = append(what, "writes a bound that is not compared here: "+strings.Join(bounds, ", "))
			}
			c.warnf(diag.CompositionOverrideWidens, at,
				"the override of unit %q changes what %q declares for it: it %s",
				id, c.res.Sources[p.Source].ID.Name, strings.Join(what, "; and it "))
		}
	}
}

// applyExcludes removes the units the excludes of source idx name. It
// returns the ids that were removed, with the index of the first exclude
// that names each.
func (c *composer) applyExcludes(mg *merge, idx int, excludes []manifest.Exclude) map[string]int {
	excluded := map[string]int{}
	for i := range excludes {
		e := &excludes[i]
		at := where{source: idx, path: fmt.Sprintf("composition.excludes[%d].id", i), line: e.Line, column: e.Column}
		if line, column := e.ID.Pos(); line > 0 {
			at.line, at.column = line, column
		}
		id, set := e.ID.Get()
		if !set || id == "" {
			c.errorf(diag.CompositionEntryMalformed, at, "the exclude has no id")
			continue
		}
		at.unit = id
		target, found := mg.index[id]
		switch _, again := excluded[id]; {
		case found:
			mg.kill(target)
			delete(mg.index, id)
			excluded[id] = i
		case !again:
			c.warnf(diag.CompositionTargetUnknown, at, "the exclude names unit %q, which no include supplies", id)
		}
	}
	return excluded
}

// mergeLocal adds the units and relationships that source idx declares
// itself. A unit with the id of an included unit replaces it as a whole.
//
// An id that contains the separator is an id under a prefix. It is allowed
// on a declared unit for one purpose: to replace the unit that an include of
// this manifest supplies under that id, also when an exclude of this
// manifest has removed it (excluded). References that name the id were
// written for that unit, and the replacement is what the author of this
// manifest chose. With no such unit the declaration adds a name to a
// namespace that belongs to another manifest, where a reference that names
// no unit would come to name this one; that is an error.
func (c *composer) mergeLocal(mg *merge, idx int, m *manifest.Manifest, isEntry bool, excluded map[string]int) {
	at := where{source: idx, path: "units"}
	seal := !isEntry || hasIncludes(m)
	if !isEntry || !m.Composition.IsAbsent() {
		// A unit that is missing may have been a limit too: the replacement
		// of an included unit.
		c.checkList(idx, "units", m.Units.IsInvalid(), m.Units.Dropped(), posOf(m.Units))
		c.checkRelationships(idx, m)
	}
	dropped, firstDropped := 0, ""
	for _, u := range m.EffectiveUnits() {
		if !c.spend(1, at) || !c.spendReferences(references(&u), at) {
			return
		}
		p := Provenance{Source: idx, PathBase: idx, DeclaredID: u.ID.Value(), DeclaredPath: u.Path.Value()}
		if seal {
			u = m.WithRootDefaults(u, !isEntry)
		}
		if !isEntry && !u.ExternalDependsOn.IsAbsent() {
			// The manifests block the entries refer to is not carried, and
			// an id in it could name another manifest in the composing file.
			u.ExternalDependsOn = manifest.Opt[[]manifest.ExternalDependency]{}
			if dropped == 0 {
				firstDropped = p.DeclaredID
			}
			dropped++
		}
		if id := u.ID.Value(); id != "" {
			here := where{source: idx, path: "units", unit: id, line: u.Line, column: u.Column}
			earlier, taken := mg.index[id]
			if _, removed := excluded[id]; seal && !taken && !removed && strings.Contains(id, separator) {
				c.errorf(diag.CompositionIDInvalid, here,
					"the unit id %q contains %q, which joins a prefix and an id; a unit may be declared under such an id only to replace the unit that an include of this manifest supplies, and none does",
					id, separator)
				continue
			}
			if taken {
				c.infof(diag.CompositionLocalReplaces, here,
					"the unit %q replaces the unit of that id included from %q",
					id, c.res.Sources[mg.prov[earlier].Source].ID.Name)
				mg.kill(earlier)
			}
		}
		mg.add(u, p)
	}
	if dropped > 0 {
		c.warnf(diag.CompositionExternalDropped, where{source: idx, path: "units", unit: firstDropped},
			"%d units declare external_depends_on, which refers to the manifests block of this file; "+
				"that block is not carried into a composing manifest, so the entries are dropped", dropped)
	}
	if !c.spendReferences(len(m.Relationships.Value()), where{source: idx, path: "relationships"}) {
		return
	}
	for _, rel := range m.Relationships.Value() {
		mg.addRelationship(rel)
	}
}

// checkRelationships reports relationships that cannot be read, and so are
// not carried. A relationship limits nothing, so the composition goes on.
func (c *composer) checkRelationships(idx int, m *manifest.Manifest) {
	at := where{source: idx, path: "relationships"}
	at.line, at.column = m.Relationships.Pos()
	switch {
	case m.Relationships.IsInvalid():
		c.warnf(diag.CompositionRootNotCarried, at, "relationships is not a list; none is carried")
	case m.Relationships.Dropped() > 0:
		c.warnf(diag.CompositionRootNotCarried, at, "%d entries of relationships are not mappings and are not carried",
			m.Relationships.Dropped())
	}
}

// checkExcluded warns for each excluded unit that something in the composed
// manifest still names. The reference is left as written: it names no unit,
// and the recovery the specification gives for a dangling reference applies.
func (c *composer) checkExcluded(mg *merge, idx int, excludes []manifest.Exclude, excluded map[string]int) {
	if len(excluded) == 0 {
		return
	}
	// A unit of this manifest with the same id takes the place of the
	// excluded one, so the references still name a unit.
	dangling := map[string][]string{}
	for id := range excluded {
		if _, replaced := mg.index[id]; !replaced {
			dangling[id] = nil
		}
	}
	if len(dangling) == 0 {
		return
	}
	// Up to four referrers are kept for each id, each named once.
	note := func(target, by string) {
		if refs, ok := dangling[target]; ok && len(refs) < 4 && !slices.Contains(refs, by) {
			dangling[target] = append(refs, by)
		}
	}
	for i := range mg.units {
		if mg.dead[i] {
			continue
		}
		by := "unit " + mg.units[i].ID.Value()
		eachReference(&mg.units[i], func(target string) { note(target, by) })
	}
	for _, rel := range mg.rels {
		by := "a relationship"
		note(rel.From.Value(), by)
		note(rel.To.Value(), by)
	}
	ids := make([]string, 0, len(dangling))
	for id, refs := range dangling {
		if len(refs) > 0 {
			ids = append(ids, id)
		}
	}
	// In the order of the exclude entries, so the result does not depend on
	// the order of a map.
	sort.Slice(ids, func(a, b int) bool { return excluded[ids[a]] < excluded[ids[b]] })
	for _, id := range ids {
		i := excluded[id]
		e := &excludes[i]
		line, column := e.ID.Pos()
		refs := dangling[id]
		more := ""
		if len(refs) == 4 {
			refs, more = refs[:3], " and more"
		}
		c.warnf(diag.CompositionExcludeReferenced,
			where{source: idx, path: fmt.Sprintf("composition.excludes[%d].id", i), unit: id, line: line, column: column},
			"the excluded unit %q is still named by %s%s; those references now name no unit",
			id, strings.Join(refs, ", "), more)
	}
}

// checkRootStatements reports what the root of an included manifest states
// that binds an agent, or relates its units to other manifests, and that
// the composed manifest cannot carry, because the field exists at the root
// only. A manifest speaks for the units it declares and for the units it
// passes on: composed on its own, its root applies to both. It looks at the
// sources that still have a unit in the result.
func (c *composer) checkRootStatements(r *resolved) {
	entry := c.res.Sources[0].Manifest
	entryMustLog, entryTrace := auditFlags(entry)
	type contribution struct {
		units      int
		restricted []string
	}
	by := make([]contribution, len(c.res.Sources))
	for i := range r.units {
		p := r.prov[i]
		if !p.Included {
			continue
		}
		restricted := r.units[i].EffectiveAccess() == manifest.AccessRestricted
		count := func(source int) {
			by[source].units++
			if restricted && len(by[source].restricted) < 4 {
				by[source].restricted = append(by[source].restricted, r.units[i].ID.Value())
			}
		}
		count(p.Source)
		for _, source := range p.Through {
			count(source)
		}
	}
	for idx := 1; idx < len(c.res.Sources); idx++ {
		m := c.res.Sources[idx].Manifest
		if m == nil || by[idx].units == 0 {
			continue
		}
		if statesAttestation(m) && len(by[idx].restricted) > 0 {
			if why := attestationKept(entry, m); why != "" {
				line, column := m.Trust.Pos()
				ids, more := by[idx].restricted, ""
				if len(ids) == 4 {
					ids, more = ids[:3], " and more"
				}
				c.errorf(diag.CompositionAttestationLost,
					where{source: idx, path: "trust.agent_requirements", unit: ids[0], line: line, column: column},
					"this manifest states who may read its restricted units (%s%s) and %s; "+
						"state the same in the composing manifest or exclude the units",
					strings.Join(ids, ", "), more, fixed(why))
			}
		}
		var lost []string
		mustLog, trace := auditFlags(m)
		if mustLog && !entryMustLog {
			lost = append(lost, "trust.audit.agent_must_log")
		}
		if trace && !entryTrace {
			lost = append(lost, "trust.audit.require_trace_context")
		}
		// A unit's authority_level is a place on the scale of its own
		// manifest; under another scale it is another level.
		if !m.AuthorityLevelScale.IsAbsent() &&
			!slices.Equal(m.AuthorityLevelScale.Value(), entry.AuthorityLevelScale.Value()) {
			lost = append(lost, "authority_level_scale")
		}
		if !m.GrantCeiling.IsAbsent() {
			lost = append(lost, "grant_ceiling")
		}
		if !m.TaskTypes.IsAbsent() {
			lost = append(lost, "task_types")
		}
		if !m.Agents.IsAbsent() {
			lost = append(lost, "agents")
		}
		// The other relationships say where related knowledge is, and bind
		// nothing.
		if m.Manifests.IsInvalid() || m.Manifests.Dropped() > 0 ||
			slices.ContainsFunc(m.Manifests.Value(), manifest.ManifestRef.MayGovern) {
			lost = append(lost, "manifests")
		}
		if !m.ExternalRelationships.IsAbsent() {
			lost = append(lost, "external_relationships")
		}
		if len(lost) > 0 {
			c.warnf(diag.CompositionRootNotCarried, where{source: idx, path: lost[0]},
				"this manifest declares %s at its root; the composed manifest does not carry it, "+
					"because the field has no place on a unit", fixed(strings.Join(lost, ", ")))
		}
	}
}

// checkRootHints drops from the root hints of the composing manifest the
// computed values that do not hold for the composed manifest, and names
// them in a warning. unit_count, total_token_estimate, has_summaries and
// has_chunks are statements about the units of the manifest (SPEC §4.10);
// the author computed them for the file as written, and a composed
// manifest must not carry a number that is wrong. A value that equals what
// the composed units give is kept.
func (c *composer) checkRootHints(r *resolved) {
	entry := c.res.Sources[0].Manifest
	c.hints = entry.Hints
	hints, ok := entry.Hints.Get()
	if !ok || entry.Composition.IsAbsent() {
		return
	}
	var tokens int64
	summaries, chunks := false, false
	for i := range r.units {
		unit := r.units[i].Hints.Value()
		if n := unit.TokenEstimate.Value(); n > 0 {
			// Saturate: a sum of author-written numbers can overflow.
			if tokens > math.MaxInt64-n {
				tokens = math.MaxInt64
			} else {
				tokens += n
			}
		}
		summaries = summaries || unit.SummaryAvailable.Or(false)
		chunks = chunks || unit.Chunked.Or(false)
	}
	var stale []string
	if n, set := hints.UnitCount.Get(); set && n != int64(len(r.units)) {
		hints.UnitCount = manifest.Opt[int64]{}
		stale = append(stale, "hints.unit_count")
	}
	if n, set := hints.TotalTokenEstimate.Get(); set && n != tokens {
		hints.TotalTokenEstimate = manifest.Opt[int64]{}
		stale = append(stale, "hints.total_token_estimate")
	}
	if has, set := hints.HasSummaries.Get(); set && has != summaries {
		hints.HasSummaries = manifest.Opt[bool]{}
		stale = append(stale, "hints.has_summaries")
	}
	if has, set := hints.HasChunks.Get(); set && has != chunks {
		hints.HasChunks = manifest.Opt[bool]{}
		stale = append(stale, "hints.has_chunks")
	}
	if len(stale) == 0 {
		return
	}
	c.hints = entry.Hints.With(hints)
	line, column := entry.Hints.Pos()
	c.warnf(diag.CompositionRootNotCarried, where{source: 0, path: stale[0], line: line, column: column},
		"this manifest declares %s at its root; the value does not hold for the composed units, "+
			"so the composed manifest does not carry it", fixed(strings.Join(stale, ", ")))
}

// auditFlags returns the two audit flags of the manifest that bind an agent
// (SPEC §3.2). A block that is written and cannot be read binds in both.
func auditFlags(m *manifest.Manifest) (mustLog, trace bool) {
	audit := m.Trust.Value().Audit
	if m.Trust.IsInvalid() || audit.IsInvalid() {
		return true, true
	}
	return flagOn(audit.Value().AgentMustLog), flagOn(audit.Value().RequireTraceContext)
}

// requiresAttestation reports whether the manifest requires attestation for
// its restricted units (SPEC §3.2). The field limits, so a value that is
// written and cannot be read counts as a requirement.
func requiresAttestation(m *manifest.Manifest) bool {
	requirements := m.Trust.Value().AgentRequirements
	return m.Trust.IsInvalid() || requirements.IsInvalid() || flagOn(requirements.Value().RequireAttestation)
}

// statesAttestation reports whether the manifest says anything about who may
// read its restricted units: the requirement, or one of the three fields
// that name who may attest and how the answer is verified. A field that
// cannot be read is a statement too.
func statesAttestation(m *manifest.Manifest) bool {
	r := m.Trust.Value().AgentRequirements.Value()
	return requiresAttestation(m) || !r.TrustedProviders.IsAbsent() || !r.AttestationURL.IsAbsent() || !r.AttestationJWKS.IsAbsent()
}

// attestationKept judges whether the composing manifest says the same about
// attestation as an included manifest. It returns "" when it does, and
// otherwise what is wrong.
//
// The composed manifest carries the composing manifest's trust block and no
// other. So that block must require attestation when the included manifest
// does, readably: a flag that cannot be read binds in the manifest that
// wrote it and promises nothing for another. And the three fields that a
// consumer rests its trust on must be the same in both: trusted_providers,
// attestation_url and attestation_jwks (SPEC §3.2). Which of two different
// values admits less is not judged: a shorter list of providers is another
// decision about who is trusted, and only one of the two can be carried.
func attestationKept(entry, included *manifest.Manifest) string {
	ours, theirs := entry.Trust.Value().AgentRequirements.Value(), included.Trust.Value().AgentRequirements.Value()
	unreadable := func(m *manifest.Manifest, r manifest.AgentRequirements) bool {
		return m.Trust.IsInvalid() || m.Trust.Value().AgentRequirements.IsInvalid() ||
			r.TrustedProviders.IsInvalid() || r.TrustedProviders.Dropped() > 0 ||
			r.AttestationURL.IsInvalid() || r.AttestationJWKS.IsInvalid()
	}
	switch {
	case requiresAttestation(included) && !ours.RequireAttestation.Or(false):
		return "the composing manifest does not require attestation"
	case unreadable(entry, ours):
		return "what the composing manifest accepts as attestation cannot be read"
	case unreadable(included, theirs):
		return "what it accepts as attestation cannot be read"
	case ours.TrustedProviders.IsAbsent() != theirs.TrustedProviders.IsAbsent() ||
		lacks(ours.TrustedProviders.Value(), theirs.TrustedProviders.Value()) ||
		lacks(theirs.TrustedProviders.Value(), ours.TrustedProviders.Value()):
		return "the composing manifest has another trusted_providers"
	case !sameText(ours.AttestationURL, theirs.AttestationURL):
		return "the composing manifest has another attestation_url"
	case !sameText(ours.AttestationJWKS, theirs.AttestationJWKS):
		return "the composing manifest has another attestation_jwks"
	}
	return ""
}

// sameText reports whether two readable fields are both absent or hold the
// same text.
func sameText(a, b manifest.Opt[string]) bool {
	return a.IsAbsent() == b.IsAbsent() && a.Value() == b.Value()
}

// flagOn reads a flag that binds when true: a value that is not a boolean
// binds.
func flagOn(o manifest.Opt[bool]) bool { return o.IsInvalid() || o.Or(false) }
