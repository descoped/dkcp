package governance

import "slices"

// OptLevel is an authority_level as a manifest declares it. The zero value
// is an absent field. An absent level sets no ceiling; a declared level that
// is not on the scale is the most restrictive ceiling. The two must not be
// confused, so absence is explicit.
type OptLevel struct {
	// Name is the declared value.
	Name string
	// Set is false when the field is absent.
	Set bool
}

// Level returns a declared authority_level.
func Level(name string) OptLevel { return OptLevel{Name: name, Set: true} }

// RefKind names the collection a reference points into.
type RefKind string

// The three collections a grant_ceiling source can reference.
const (
	RefUnit     RefKind = "unit"
	RefTaskType RefKind = "task_type"
	RefAgent    RefKind = "agent"
)

// Entity is a unit, a task type or an agent, reduced to what the authority
// computation reads.
type Entity struct {
	// ID is the entity's id within its collection.
	ID string
	// Level is the entity's own authority_level.
	Level OptLevel
	// Ceiling is a grant_ceiling the entity itself declares, nil when it
	// declares none. SPEC §3.13 defines the root block only and mentions
	// blocks on entities; see the findings.
	Ceiling *Ceiling
}

// Ceiling is one grant_ceiling block.
type Ceiling struct {
	// Sources are the block's sources in declaration order.
	Sources []Source
	// Mandatory is the block's mandatory_sources. Every such list in the
	// manifest binds every block (SPEC.md:1478-1479).
	Mandatory []string
	// Unreadable is true when a part of the block is written and could not
	// be read, and no other field here can say so: the block itself, the list
	// of sources, one source, its id, or mandatory_sources. The block is then
	// in error. An unreadable level or reference has its own expression, a
	// field that is set and names nothing.
	Unreadable bool
}

// Source is one entry of grant_ceiling.sources. Exactly one of Level,
// UnitRef, TaskTypeRef and AgentRef must be set. A reference that is declared
// and empty is set: beside a level it is a second field, and alone it names
// no entity.
type Source struct {
	// ID names the source in the trace and in mandatory_sources.
	ID string
	// Level is an inline authority_level.
	Level OptLevel
	// UnitRef, TaskTypeRef and AgentRef name the entity whose level the
	// source takes.
	UnitRef, TaskTypeRef, AgentRef OptString
}

// Declarations is what a manifest declares about authority.
type Declarations struct {
	// Scale is the manifest's authority_level_scale.
	Scale Scale
	// Units, TaskTypes and Agents are the entities a reference can name.
	Units, TaskTypes, Agents []Entity
	// Ceiling is the root grant_ceiling, nil when the manifest has none.
	Ceiling *Ceiling
	// Unreadable names the collections that have an entry, or the id of one,
	// that is written and could not be read. What the entry declared is lost,
	// a ceiling, a mandatory source or the repeated id of another entry, so
	// the declarations are in error.
	Unreadable []RefKind
}

// Subject names an entity that a request involves: the unit it touches, the
// task type it performs, the agent that acts, the skill a step uses.
type Subject struct {
	// Kind is the collection the entity is declared in.
	Kind RefKind
	// ID is the entity's id in that collection.
	ID string
}

// InlineLevel is a ceiling that applies to a request and belongs to no
// entity of the three collections: a playbook step's authority_level, a
// tenant's ceiling, the authority a runtime granted the agent.
type InlineLevel struct {
	// Label names the level in the trace.
	Label string
	// Level is the ceiling. An absent level is dropped from the minimum
	// (SPEC.md:1998).
	Level OptLevel
}

// Request is one question: what is the effective authority level for this
// combination of entities and levels?
type Request struct {
	// Subjects are the entities involved. Each one's own authority_level,
	// and its own grant_ceiling when it has one, is a source.
	Subjects []Subject
	// Levels are further ceilings that apply.
	Levels []InlineLevel
}

// Grant is a granted escalation (SPEC §3.14): it raises the named sources of
// the root grant_ceiling to at most Level. It never lowers a source and
// never touches a source it does not name.
type Grant struct {
	// Sources are grant_ceiling source ids (binding_source_refs).
	Sources []string
	// Level is the granted level (requested_level).
	Level string
}

// Status is the kind of answer an evaluation gives.
type Status string

const (
	// StatusLevel: the effective level is Result.Level.
	StatusLevel Status = "level"
	// StatusNone: no authority. A source could not be read, a reference
	// could not be resolved, or the grant_ceiling is in error. The result
	// is below every level of the scale and blocks every action.
	StatusNone Status = "none"
	// StatusUnconstrained: nothing that applies declares a ceiling, so this
	// mechanism sets none. It is not a grant of the top level.
	StatusUnconstrained Status = "unconstrained"
)

// Origin says where a source of the minimum comes from.
type Origin string

const (
	// OriginCeiling: a source of the root grant_ceiling.
	OriginCeiling Origin = "grant_ceiling"
	// OriginSubject: a subject of the request.
	OriginSubject Origin = "subject"
	// OriginInline: an inline level of the request.
	OriginInline Origin = "inline"
)

// SourceState is how one source resolved.
type SourceState string

const (
	// SourceResolved: the source resolved to a level on the scale.
	SourceResolved SourceState = "resolved"
	// SourceNonBinding: the source declares no level, or references an
	// entity that declares none. It is excluded from the minimum
	// (SPEC.md:1465-1467).
	SourceNonBinding SourceState = "non_binding"
	// SourceInvalid: the source could not be read or resolved. It ranks
	// below every level.
	SourceInvalid SourceState = "invalid"
)

// SourceResult is the trace of one source.
type SourceResult struct {
	// Origin and ID identify the source: a grant_ceiling source id, a
	// subject's entity id or an inline level's label.
	Origin Origin
	ID     string
	// Ref is the entity the source takes its level from. It is zero for an
	// inline level.
	Ref Subject
	// State is how the source resolved.
	State SourceState
	// Level and Rank are the resolved level. Rank is RankNone unless State
	// is SourceResolved.
	Level string
	Rank  int
	// Code says why the source is invalid.
	Code Code
	// Raised is true when a grant raised the source.
	Raised bool
}

// SourceRef identifies a source in Result.Binding.
type SourceRef struct {
	Origin Origin
	ID     string
}

// Result is the effective authority level and how it was reached.
//
// The zero value is no answer: its Status is "", which is not a level and
// not unconstrained, and every function of this package that takes a Result
// or a Status reads it as no authority. Its Rank is RankNone.
//
// A Result carries the scale it was evaluated on, unexported, so that a rank
// on one scale is never compared with a rank on another ([CheckLevel]).
type Result struct {
	// Status is the kind of answer.
	Status Status
	// Level is the effective level when Status is StatusLevel, else "".
	Level string
	// Binding lists every source that holds the result down, in the order
	// subjects, inline levels, grant_ceiling sources, each in declaration
	// order. For StatusLevel these are all sources tied for the minimum
	// (SPEC.md:1471). For StatusNone they are the invalid sources; it is
	// empty when the cause is not a source, and Diagnostics names it.
	Binding []SourceRef
	// Sources is the trace of every source considered.
	Sources []SourceResult
	// Diagnostics lists what was found. Status is StatusNone exactly when
	// one of them has SeverityError.
	Diagnostics []Diagnostic

	scale Scale
	rank  int // of Level on scale; see Rank
}

// Rank returns the rank of Level on the scale the result was evaluated on.
// It is RankNone when Status is not StatusLevel, for the zero value, and for
// a value whose Level is not the one [Evaluate] put there.
func (r Result) Rank() int {
	if r.Status != StatusLevel || r.scale.Rank(r.Level) != r.rank {
		return RankNone
	}
	return r.rank
}

// Checked is the authority declarations of a manifest after [Check] read
// all of them: every entity resolved, every grant_ceiling block examined.
// It is the only value [Evaluate] answers for, so the check of the whole
// manifest runs once and cannot be left out.
//
// Only [Check] makes a value that can give a level. Every field is
// unexported, and the zero value is declarations that were not checked:
// Evaluate answers StatusNone with CodeNotChecked for every request on it.
// A Checked value keeps no reference to the Declarations it was made from
// and is never changed after Check returns, so it may be shared between
// goroutines.
type Checked struct {
	// checked is set by Check alone.
	checked bool
	// unread is set when the declarations are over a limit: they were
	// refused before any entity was resolved.
	unread bool
	scale  Scale
	// entities holds every declared entity: the level it contributes, or
	// why it contributes none. An id declared more than once is invalid.
	entities map[entityKey]resolved
	// root is the root grant_ceiling, nil when the manifest has none.
	root *blockResult
	// rejected holds the errors among the findings, one a code.
	rejected []Diagnostic
	findings []Finding
}

// Scale returns the scale of the declarations. It is the undeclared scale
// for the zero value.
func (c Checked) Scale() Scale { return c.scale }

// Findings returns what a validator reports about the authority
// declarations of the whole manifest: the scale, every entity's own
// authority_level and a repeated id, every grant_ceiling block (the root's
// and each entity's), and a task type left without a ceiling.
func (c Checked) Findings() []Finding { return slices.Clone(c.findings) }

// Rejected returns the errors among the findings, one for each code, with
// the first place it was found. While the list is not empty [Evaluate]
// answers StatusNone for every request, also for one that reaches none of
// the places in error.
//
// SPEC.md:3702-3704 makes a reference cycle, a missing mandatory source and a
// repeated id of a task type or an agent reasons to reject the manifest, and a
// rejected manifest gives no authority. The package treats every error in the
// declarations alike: a ceiling that cannot be read is a ceiling somebody set.
func (c Checked) Rejected() []Diagnostic { return slices.Clone(c.rejected) }

// Evaluate computes the effective authority level for a request: the minimum
// over every source that resolves to a level (SPEC §3.13), with the sources
// that hold that minimum.
//
// The sources are the request's subjects, its inline levels and every source
// of the root grant_ceiling. A source with no level is excluded. The result
// is StatusNone when a subject or an inline level cannot be read or resolved,
// and when the declarations hold an error anywhere ([Checked.Rejected]): an
// unknown level, a reference that does not resolve or closes a cycle, a
// missing or non-binding mandatory source, a grant_ceiling with no binding
// source. Adding a subject or an inline level to a request therefore never
// raises its result.
//
// c is the result of [Check] on the manifest's declarations. Evaluate reads
// the request against it and walks no reference again, so one call costs
// the size of the request and of the root grant_ceiling, whatever the size
// of the manifest.
func Evaluate(c Checked, r Request) Result {
	return EvaluateWithGrants(c, r, nil)
}

// EvaluateWithGrants is Evaluate after the given grants have raised the
// sources they name. This is the recomputation SPEC §3.14 requires: the
// minimum is taken again over all sources, so raising a subset of the tied
// binding sources changes nothing, and a source that becomes binding stays
// binding until a grant names it.
//
// A grant applies to sources of the root grant_ceiling that resolved to a
// level. It cannot repair an error. What a grant names in vain is ignored
// with a warning: an unknown level, a source id the root grant_ceiling does
// not have (every id, when the manifest has no root grant_ceiling), and no
// source at all.
func EvaluateWithGrants(c Checked, r Request, grants []Grant) Result {
	res := Result{Status: StatusNone, scale: c.scale, rank: RankNone}
	add := func(dg Diagnostic) {
		if !slices.Contains(res.Diagnostics, dg) {
			res.Diagnostics = append(res.Diagnostics, dg)
		}
	}
	fail := func(code Code, subject string) {
		add(Diagnostic{Code: code, Severity: SeverityError, Subject: subject})
	}
	if !c.checked {
		fail(CodeNotChecked, "")
		return res
	}
	if len(r.Subjects)+len(r.Levels) > MaxSources || len(grants) > MaxSources {
		fail(CodeTooManySources, "")
		return res
	}
	res.Diagnostics = slices.Clone(c.rejected)
	if c.unread {
		return res
	}

	for _, s := range r.Subjects {
		sr := SourceResult{Origin: OriginSubject, ID: s.ID, Ref: s, State: SourceInvalid, Rank: RankNone, Code: CodeReferenceUnknown}
		if m, declared := c.entities[entityKey(s)]; declared {
			// The depth of the chain below a subject needs no test here:
			// the subject's own block is checked, and is in error when a
			// chain that starts at one of its sources is too long.
			sr.State, sr.Rank, sr.Level, sr.Code = m.state, m.rank, c.scale.Name(m.rank), m.code
		}
		if sr.State == SourceInvalid {
			fail(sr.Code, sr.ID)
		}
		res.Sources = append(res.Sources, sr)
	}
	for _, l := range r.Levels {
		sr := SourceResult{Origin: OriginInline, ID: l.Label, Rank: RankNone}
		resolveLevel(c.scale, &sr, l.Level)
		if sr.State == SourceInvalid {
			fail(sr.Code, sr.ID)
		}
		res.Sources = append(res.Sources, sr)
	}
	var ceiling []SourceResult
	if c.root != nil {
		// The trace is the caller's to change, and a grant raises sources
		// in it, so each call works on its own copy.
		ceiling = slices.Clone(c.root.sources)
		// Check left no repeats in the list, so each is compared only with
		// what is there already, and not with the others of the block.
		known := res.Diagnostics
		for _, dg := range c.root.diags {
			if !slices.Contains(known, dg) {
				res.Diagnostics = append(res.Diagnostics, dg)
			}
		}
	}
	res.Diagnostics = append(res.Diagnostics, applyGrants(c.scale, ceiling, grants)...)
	res.Sources = append(res.Sources, ceiling...)

	for _, dg := range res.Diagnostics {
		if dg.Severity != SeverityError {
			continue
		}
		for _, sr := range res.Sources {
			if sr.State == SourceInvalid {
				res.Binding = append(res.Binding, SourceRef{Origin: sr.Origin, ID: sr.ID})
			}
		}
		return res
	}

	low := RankNone
	for _, sr := range res.Sources {
		if sr.State == SourceResolved && (low == RankNone || sr.Rank < low) {
			low = sr.Rank
		}
	}
	if low == RankNone {
		// No grant_ceiling is declared: one that binds nothing is an error
		// of Check, whatever else the request holds.
		res.Status = StatusUnconstrained
		return res
	}
	res.Status, res.rank, res.Level = StatusLevel, low, c.scale.Name(low)
	for _, sr := range res.Sources {
		if sr.State == SourceResolved && sr.Rank == low {
			res.Binding = append(res.Binding, SourceRef{Origin: sr.Origin, ID: sr.ID})
		}
	}
	return res
}

// Check reads the authority declarations of a whole manifest: it resolves
// every entity and examines every grant_ceiling block, the root's and each
// entity's, also those that no request will reach. The value it returns is
// what [Evaluate] answers for; its Findings are what a validator reports.
//
// Declarations with more than MaxEntities entities, or with more than
// MaxSources distinct ids in their mandatory_sources lists together, are
// refused before anything is resolved, with one finding. A block over
// MaxSources is refused unread. For the rest, the work and the number of
// findings are linear in the number of entities, sources and mandatory
// ids: a block reports the first mandatory source it lacks and the first
// that sets no ceiling, not each of them ([MissingMandatory] lists them).
func Check(d Declarations) Checked { return check(d, nil) }

// check is Check with an operation counter for a test, nil when nothing
// counts.
func check(d Declarations, ops *int) Checked {
	c := Checked{checked: true, scale: d.Scale}
	add := func(f Finding) {
		c.findings = append(c.findings, f)
		if f.Severity == SeverityError &&
			!slices.ContainsFunc(c.rejected, func(r Diagnostic) bool { return r.Code == f.Code }) {
			c.rejected = append(c.rejected, f.Diagnostic)
		}
	}
	for _, dg := range d.Scale.Check() {
		add(Finding{Diagnostic: dg})
	}
	e, problem := newEvaluator(d, ops)
	if problem != "" {
		c.unread = true
		add(Finding{Diagnostic: Diagnostic{Code: problem, Severity: SeverityError}})
		return c
	}
	if d.Ceiling != nil {
		b := e.block(d.Ceiling)
		c.root = &b
		for _, dg := range b.diags {
			add(Finding{Diagnostic: dg})
		}
		c.root.diags = distinct(b.diags)
	}
	for _, list := range d.collections() {
		if slices.Contains(d.Unreadable, list.kind) {
			add(Finding{Diagnostic: Diagnostic{Code: CodeEntityUnreadable, Severity: SeverityError, Subject: string(list.kind)}})
		}
	}
	scaleDeclared := d.Scale.Problem() != CodeScaleUndeclared
	for _, list := range d.collections() {
		for i := range list.entities {
			ent := &list.entities[i]
			at := Subject{Kind: list.kind, ID: ent.ID}
			if e.index[entityKey(at)] != ent {
				// SPEC.md:1431, 1434, 1681: an id is unique in its
				// collection. Reported whether or not a source cites it. It
				// rejects the manifest for a task type and an agent
				// (SPEC.md:3704) and is a warning for a unit (SPEC.md:3678);
				// what names a repeated id is refused for all three.
				sev := SeverityError
				if list.kind == RefUnit {
					sev = SeverityWarning
				}
				add(Finding{Diagnostic: Diagnostic{Code: CodeReferenceAmbiguous, Severity: sev, Subject: ent.ID}, Entity: at})
			}
			// Resolving the entity first puts every entity its block
			// reaches in its final state, so a cycle is reported on each
			// block that takes part in it.
			e.ensure(entityKey(at))
			if ent.Level.Set && e.scale.Rank(ent.Level.Name) == RankNone {
				add(Finding{Diagnostic: Diagnostic{Code: unknownLevel(e.scale), Severity: SeverityError, Subject: ent.ID}, Entity: at})
			}
			if ent.Ceiling != nil {
				for _, dg := range e.blockOf(ent).diags {
					add(Finding{Diagnostic: dg, Entity: at, InBlock: true})
				}
			}
			if list.kind == RefTaskType && scaleDeclared && !ent.Level.Set && ent.Ceiling == nil {
				add(Finding{Diagnostic: Diagnostic{Code: CodeCeilingUndeclared, Severity: SeverityWarning, Subject: ent.ID}, Entity: at})
			}
		}
	}
	if e.cycle != nil && !slices.ContainsFunc(c.rejected, func(r Diagnostic) bool { return r.Code == CodeReferenceCycle }) {
		// A cycle is a property of the reference graph. It is found there,
		// so that it is reported also when an entity on it is invalid for
		// another reason and its sources carry that code instead.
		add(Finding{Diagnostic: Diagnostic{Code: CodeReferenceCycle, Severity: SeverityError, Subject: e.cycle.ID}, Entity: Subject(*e.cycle)})
	}

	c.entities = make(map[entityKey]resolved, len(e.count))
	for k, n := range e.count {
		if n > 1 {
			c.entities[k] = resolved{state: SourceInvalid, rank: RankNone, code: CodeReferenceAmbiguous}
			continue
		}
		c.entities[k] = e.memo[k]
	}
	return c
}

// distinct returns the diagnostics without repeats, in their order.
func distinct(ds []Diagnostic) []Diagnostic {
	seen := make(map[Diagnostic]bool, len(ds))
	var out []Diagnostic
	for _, d := range ds {
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
}

// collection is one of the three lists of entities with its kind.
type collection struct {
	kind     RefKind
	entities []Entity
}

func (d Declarations) collections() [3]collection {
	return [3]collection{{RefUnit, d.Units}, {RefTaskType, d.TaskTypes}, {RefAgent, d.Agents}}
}

// Finding is a diagnostic of Check with its place in the manifest.
type Finding struct {
	Diagnostic
	// Entity is the entity the finding is on. It is zero for the scale and
	// for the root grant_ceiling.
	Entity Subject
	// InBlock is true when the finding is in the entity's own grant_ceiling
	// and Subject is a source id of that block.
	InBlock bool
}

// MissingMandatory returns the ids of mandatory that no source of the block
// has, in the order of mandatory. It lists them for an author; whether a block
// is in error is decided by [Check]. The work is linear in both lists.
func MissingMandatory(c Ceiling, mandatory []string) []string {
	have := make(map[string]bool, len(c.Sources))
	for _, s := range c.Sources {
		have[s.ID] = true
	}
	var missing []string
	for _, id := range mandatory {
		if !have[id] {
			have[id] = true // report a repeated id once
			missing = append(missing, id)
		}
	}
	return missing
}

type entityKey Subject

type visitState uint8

const (
	unvisited visitState = iota
	inProgress
	done
)

// resolved is the level an entity contributes: the minimum of its own
// authority_level and its own grant_ceiling.
type resolved struct {
	state  SourceState
	rank   int
	code   Code
	height int // longest reference chain below the entity
}

// evaluator resolves the entities of one manifest. It lives for one call of
// Check.
type evaluator struct {
	scale Scale
	index map[entityKey]*Entity // the first entity with the id
	count map[entityKey]int
	visit map[entityKey]visitState
	memo  map[entityKey]resolved
	// blocks holds each entity's grant_ceiling once it is resolved.
	blocks map[*Entity]*blockResult
	// mandatory is the union of every mandatory_sources list, in
	// declaration order, and isMandatory the same as a set.
	mandatory   []string
	isMandatory map[string]bool
	cycle       *entityKey // an entity that a reference chain revisits
	ops         *int       // see StepGraph
}

// newEvaluator indexes the entities and unites the mandatory_sources lists.
// It returns a code, and no evaluator, for declarations over a limit.
func newEvaluator(d Declarations, ops *int) (*evaluator, Code) {
	n := 0
	for _, list := range d.collections() {
		n += len(list.entities)
	}
	if n > MaxEntities {
		return nil, CodeTooManyEntities
	}
	e := &evaluator{
		scale:       d.Scale,
		index:       make(map[entityKey]*Entity, n),
		count:       make(map[entityKey]int, n),
		visit:       make(map[entityKey]visitState, n),
		memo:        make(map[entityKey]resolved, n),
		blocks:      make(map[*Entity]*blockResult),
		isMandatory: make(map[string]bool),
		ops:         ops,
	}
	// unite adds one list to the union. It reports false when the list or
	// the union is over the limit: a block holds at most MaxSources
	// sources, so no block could hold them all.
	unite := func(c *Ceiling) bool {
		if c == nil {
			return true
		}
		if len(c.Mandatory) > MaxSources {
			return false
		}
		count(ops, len(c.Mandatory))
		for _, id := range c.Mandatory {
			if !e.isMandatory[id] {
				e.isMandatory[id] = true
				e.mandatory = append(e.mandatory, id)
			}
		}
		return len(e.mandatory) <= MaxSources
	}
	if !unite(d.Ceiling) {
		return nil, CodeTooManySources
	}
	count(ops, n)
	for _, list := range d.collections() {
		for i := range list.entities {
			k := entityKey{Kind: list.kind, ID: list.entities[i].ID}
			if e.count[k] == 0 {
				e.index[k] = &list.entities[i]
			}
			e.count[k]++
			if !unite(list.entities[i].Ceiling) {
				return nil, CodeTooManySources
			}
		}
	}
	return e, ""
}

// unknownLevel is the code for a level that has no rank: the scale's own
// problem when it has one, since then no level can be known.
func unknownLevel(scale Scale) Code {
	if p := scale.Problem(); p != "" {
		return p
	}
	return CodeLevelUnknown
}

// resolveLevel resolves a declared level into sr.
func resolveLevel(scale Scale, sr *SourceResult, l OptLevel) {
	if !l.Set {
		sr.State = SourceNonBinding
		return
	}
	rank := scale.Rank(l.Name)
	if rank == RankNone {
		sr.State, sr.Code = SourceInvalid, unknownLevel(scale)
		return
	}
	sr.State, sr.Rank, sr.Level = SourceResolved, rank, l.Name
}

// ref resolves sr.Ref into sr and returns the length of the longest
// reference chain that starts at the source.
func (e *evaluator) ref(sr *SourceResult) int {
	k := entityKey(sr.Ref)
	switch n := e.count[k]; {
	case n == 0:
		sr.State, sr.Code = SourceInvalid, CodeReferenceUnknown
		return 0
	case n > 1:
		sr.State, sr.Code = SourceInvalid, CodeReferenceAmbiguous
		return 0
	}
	e.ensure(k)
	if e.visit[k] != done {
		// The entity is still being resolved: it is an ancestor in this
		// chain (SPEC.md:1474-1477).
		sr.State, sr.Code = SourceInvalid, CodeReferenceCycle
		return 0
	}
	m := e.memo[k]
	switch {
	case m.state == SourceInvalid:
		sr.State, sr.Code = SourceInvalid, m.code
	case 1+m.height > MaxRefDepth:
		sr.State, sr.Code = SourceInvalid, CodeReferenceDepth
	case m.state == SourceNonBinding:
		sr.State = SourceNonBinding
	default:
		sr.State, sr.Rank, sr.Level = SourceResolved, m.rank, e.scale.Name(m.rank)
	}
	return 1 + m.height
}

// target returns the entity a source names, and how many of the four fields
// the source declares. The entity means something only when that is one and
// the field is a reference.
func (s Source) target() (k entityKey, isRef bool, fields int) {
	if s.Level.Set {
		fields++
	}
	for _, r := range []struct {
		kind RefKind
		id   OptString
	}{{RefUnit, s.UnitRef}, {RefTaskType, s.TaskTypeRef}, {RefAgent, s.AgentRef}} {
		if r.id.Set {
			fields++
			k, isRef = entityKey{Kind: r.kind, ID: r.id.Value}, true
		}
	}
	return k, isRef, fields
}

// source resolves one grant_ceiling source and returns the length of its
// reference chain.
func (e *evaluator) source(s Source) (SourceResult, int) {
	sr := SourceResult{Origin: OriginCeiling, ID: s.ID, Rank: RankNone}
	k, isRef, fields := s.target()
	switch {
	case fields == 0:
		sr.State, sr.Code = SourceInvalid, CodeSourceEmpty
	case fields > 1:
		sr.State, sr.Code = SourceInvalid, CodeSourceAmbiguous
	case isRef:
		sr.Ref = Subject(k)
		if k.ID == "" {
			// An empty reference names nothing, also when an entity was
			// declared with an empty id.
			sr.State, sr.Code = SourceInvalid, CodeReferenceUnknown
			return sr, 0
		}
		return sr, e.ref(&sr)
	default:
		resolveLevel(e.scale, &sr, s.Level)
	}
	return sr, 0
}

// blockResult is one grant_ceiling block after it was resolved.
type blockResult struct {
	sources []SourceResult
	diags   []Diagnostic
	// out is the level the block contributes: the minimum over its
	// sources, or invalid with the code of its first error.
	out resolved
}

// blockOf returns the resolved grant_ceiling of an entity, which is resolved
// once. The trace of its sources is not kept: a result shows the sources of
// the root block only.
func (e *evaluator) blockOf(ent *Entity) *blockResult {
	if b := e.blocks[ent]; b != nil {
		return b
	}
	b := e.block(ent.Ceiling)
	b.sources = nil
	e.blocks[ent] = &b
	return &b
}

// block resolves every source of one grant_ceiling block and checks the
// mandatory sources. A block is in error when one of its sources is, when it
// lacks a mandatory source or cites one that sets no ceiling, and when none
// of its sources binds.
func (e *evaluator) block(c *Ceiling) blockResult {
	b := blockResult{out: resolved{state: SourceNonBinding, rank: RankNone}}
	// The first error names the cause. Errors of a source come before those
	// of the block as a whole, so a cycle is reported as a cycle on every
	// block that takes part in it.
	fail := func(code Code, subject string) {
		if b.out.state != SourceInvalid {
			b.out.state, b.out.rank, b.out.code = SourceInvalid, RankNone, code
		}
		b.diags = append(b.diags, Diagnostic{Code: code, Severity: SeverityError, Subject: subject})
	}
	if len(c.Sources) > MaxSources {
		fail(CodeTooManySources, "")
		return b
	}
	if c.Unreadable {
		fail(CodeCeilingUnreadable, "")
	}
	count(e.ops, 1+len(c.Sources))
	seen := make(map[string]int, len(c.Sources))
	binds := make(map[string]bool, len(c.Sources))
	cited, binding := 0, 0 // of the mandatory ids
	for _, s := range c.Sources {
		sr, h := e.source(s)
		b.sources = append(b.sources, sr)
		b.out.height = max(b.out.height, h)
		seen[s.ID]++
		switch seen[s.ID] {
		case 1:
			if e.isMandatory[s.ID] {
				cited++
			}
		case 2:
			b.diags = append(b.diags, Diagnostic{Code: CodeSourceDuplicate, Severity: SeverityWarning, Subject: s.ID})
		}
		if sr.State != SourceNonBinding && !binds[s.ID] {
			binds[s.ID] = true
			if e.isMandatory[s.ID] {
				binding++
			}
		}
		switch {
		case sr.State == SourceInvalid:
			fail(sr.Code, s.ID)
		case sr.State == SourceResolved && b.out.state != SourceInvalid && (b.out.state != SourceResolved || sr.Rank < b.out.rank):
			b.out.state, b.out.rank = SourceResolved, sr.Rank
		}
	}
	// The counts say whether a mandatory id is missing or sets no ceiling, so
	// a block that has them all costs nothing more. The walk to the first
	// missing id passes only ids that the block cites, and the walk to the
	// first non-binding one is over the block, so neither depends on how
	// many ids the manifest makes mandatory.
	if cited < len(e.mandatory) {
		i := slices.IndexFunc(e.mandatory, func(id string) bool { return seen[id] == 0 })
		count(e.ops, 1+i)
		fail(CodeMandatoryMissing, e.mandatory[i])
	}
	if binding < cited {
		// The source is cited and sets no ceiling, which drops the policy as
		// surely as leaving it out (SPEC.md:1480-1481).
		i := slices.IndexFunc(c.Sources, func(s Source) bool { return e.isMandatory[s.ID] && !binds[s.ID] })
		count(e.ops, 1+i)
		fail(CodeMandatoryNonBinding, c.Sources[i].ID)
	}
	if b.out.state == SourceNonBinding {
		// SPEC.md:1465-1467: absence is not a grant. A declared ceiling that
		// binds nothing must not read as no ceiling.
		fail(CodeNoBindingSource, "")
	}
	return b
}

// refsOf lists the entities the own block of an entity references, the
// edges of the reference graph.
func (e *evaluator) refsOf(k entityKey) []entityKey {
	ent := e.index[k]
	if ent.Ceiling == nil || len(ent.Ceiling.Sources) > MaxSources {
		return nil
	}
	var out []entityKey
	for _, s := range ent.Ceiling.Sources {
		if t, isRef, fields := s.target(); isRef && fields == 1 && e.count[t] == 1 {
			out = append(out, t)
		}
	}
	return out
}

// ensure resolves an entity and everything it references, depth first with
// an explicit stack, so that a long chain cannot exhaust the goroutine
// stack. Each entity is resolved once. An entity found on the stack again
// is a cycle; compute sees it as still in progress.
func (e *evaluator) ensure(root entityKey) {
	if e.visit[root] != unvisited || e.count[root] != 1 {
		return
	}
	type frame struct {
		key  entityKey
		refs []entityKey
		next int
	}
	stack := []frame{{key: root, refs: e.refsOf(root)}}
	e.visit[root] = inProgress
	for len(stack) > 0 {
		count(e.ops, 1)
		f := &stack[len(stack)-1]
		if f.next < len(f.refs) {
			t := f.refs[f.next]
			f.next++
			switch e.visit[t] {
			case unvisited:
				e.visit[t] = inProgress
				stack = append(stack, frame{key: t, refs: e.refsOf(t)})
			case inProgress:
				if e.cycle == nil {
					e.cycle = &t
				}
			}
			continue
		}
		e.memo[f.key] = e.compute(f.key)
		e.visit[f.key] = done
		stack = stack[:len(stack)-1]
	}
}

// compute resolves one entity whose references are all resolved or in
// progress.
func (e *evaluator) compute(k entityKey) resolved {
	ent := e.index[k]
	own := SourceResult{Rank: RankNone}
	resolveLevel(e.scale, &own, ent.Level)
	out := resolved{state: own.State, rank: own.Rank, code: own.Code}
	if out.state == SourceInvalid || ent.Ceiling == nil {
		return out
	}
	b := e.blockOf(ent).out
	if b.state == SourceInvalid || out.state != SourceResolved || b.rank < out.rank {
		return b
	}
	out.height = b.height
	return out
}

// applyGrants raises the sources the grants name, and returns a warning for
// each grant, and each id in one, that raises nothing.
func applyGrants(scale Scale, sources []SourceResult, grants []Grant) []Diagnostic {
	var diags []Diagnostic
	warn := func(code Code, subject string) {
		diags = append(diags, Diagnostic{Code: code, Severity: SeverityWarning, Subject: subject})
	}
	if len(grants) == 0 {
		return nil
	}
	byID := make(map[string][]int, len(sources))
	for i, sr := range sources {
		byID[sr.ID] = append(byID[sr.ID], i)
	}
	for _, g := range grants {
		rank := scale.Rank(g.Level)
		switch {
		case rank == RankNone:
			warn(CodeGrantUnknownLevel, g.Level)
			continue
		case len(g.Sources) > MaxSources:
			warn(CodeTooManySources, "")
			continue
		case len(g.Sources) == 0:
			warn(CodeGrantNoSource, "")
			continue
		}
		for _, id := range g.Sources {
			at := byID[id]
			if len(at) == 0 {
				warn(CodeGrantUnknownSource, id)
			}
			for _, i := range at {
				if sr := &sources[i]; sr.State == SourceResolved && rank > sr.Rank {
					sr.Rank, sr.Level, sr.Raised = rank, g.Level, true
				}
			}
		}
	}
	return diags
}
