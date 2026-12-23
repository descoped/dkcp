package governance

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
}

// Source is one entry of grant_ceiling.sources. Exactly one of Level,
// UnitRef, TaskTypeRef and AgentRef must be set; an empty reference string
// is an absent reference.
type Source struct {
	// ID names the source in the trace and in mandatory_sources.
	ID string
	// Level is an inline authority_level.
	Level OptLevel
	// UnitRef, TaskTypeRef and AgentRef name the entity whose level the
	// source takes.
	UnitRef, TaskTypeRef, AgentRef string
}

// Declarations is what a manifest declares about authority.
type Declarations struct {
	// Scale is the manifest's authority_level_scale.
	Scale Scale
	// Units, TaskTypes and Agents are the entities a reference can name.
	Units, TaskTypes, Agents []Entity
	// Ceiling is the root grant_ceiling, nil when the manifest has none.
	Ceiling *Ceiling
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
// or a Status reads it as no authority. Level and Rank mean something only
// when Status is StatusLevel; a zero Rank beside another Status is not the
// lowest level.
type Result struct {
	// Status is the kind of answer.
	Status Status
	// Level is the effective level when Status is StatusLevel, else "".
	Level string
	// Rank is the rank of Level, RankNone when Status is not StatusLevel.
	Rank int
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
}

// Evaluate computes the effective authority level for a request: the minimum
// over every source that resolves to a level (SPEC §3.13), with the sources
// that hold that minimum.
//
// The sources are the request's subjects, its inline levels and every source
// of the root grant_ceiling. A source with no level is excluded. A source
// that cannot be read or resolved, a reference cycle, a missing or
// non-binding mandatory source and a declared grant_ceiling with no binding
// source each make the result StatusNone.
func Evaluate(d Declarations, r Request) Result {
	return EvaluateWithGrants(d, r, nil)
}

// EvaluateWithGrants is Evaluate after the given grants have raised the
// sources they name. This is the recomputation SPEC §3.14 requires: the
// minimum is taken again over all sources, so raising a subset of the tied
// binding sources changes nothing, and a source that becomes binding stays
// binding until a grant names it.
//
// A grant applies to sources of the root grant_ceiling that resolved to a
// level. It cannot repair an invalid source. A grant with an unknown level,
// and a source id the grant_ceiling does not have, are ignored with a
// warning.
func EvaluateWithGrants(d Declarations, r Request, grants []Grant) Result {
	res := Result{Rank: RankNone}
	fail := func(code Code, subject string) {
		res.Diagnostics = append(res.Diagnostics, Diagnostic{Code: code, Severity: SeverityError, Subject: subject})
	}
	if len(r.Subjects)+len(r.Levels) > MaxSources || len(grants) > MaxSources {
		fail(CodeTooManySources, "")
		res.Status = StatusNone
		return res
	}

	e := newEvaluator(d)
	sawCeiling := d.Ceiling != nil
	for _, s := range r.Subjects {
		sr := SourceResult{Origin: OriginSubject, ID: s.ID, Ref: s, Rank: RankNone}
		e.ref(&sr)
		if ent := e.index[entityKey(s)]; ent != nil && ent.Ceiling != nil {
			sawCeiling = true
		}
		if sr.State == SourceInvalid {
			fail(sr.Code, sr.ID)
		}
		res.Sources = append(res.Sources, sr)
	}
	for _, l := range r.Levels {
		sr := SourceResult{Origin: OriginInline, ID: l.Label, Rank: RankNone}
		e.level(&sr, l.Level)
		if sr.State == SourceInvalid {
			fail(sr.Code, sr.ID)
		}
		res.Sources = append(res.Sources, sr)
	}
	if d.Ceiling != nil {
		b := e.block(d.Ceiling)
		res.Diagnostics = append(res.Diagnostics, b.diags...)
		res.Diagnostics = append(res.Diagnostics, e.applyGrants(b.sources, grants)...)
		res.Sources = append(res.Sources, b.sources...)
	}

	for _, dg := range res.Diagnostics {
		if dg.Severity == SeverityError {
			res.Status = StatusNone
		}
	}
	if res.Status == StatusNone {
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
		if sawCeiling {
			// SPEC.md:1465-1467: absence is not a grant. A declared
			// ceiling that binds nothing must not read as the top level.
			fail(CodeNoBindingSource, "")
			res.Status = StatusNone
			return res
		}
		res.Status = StatusUnconstrained
		return res
	}
	res.Status, res.Rank, res.Level = StatusLevel, low, e.scale.Name(low)
	for _, sr := range res.Sources {
		if sr.State == SourceResolved && sr.Rank == low {
			res.Binding = append(res.Binding, SourceRef{Origin: sr.Origin, ID: sr.ID})
		}
	}
	return res
}

// Check returns what a validator reports about the authority declarations
// of a whole manifest: the scale, every entity's own authority_level, every
// grant_ceiling block (the root's and each entity's), and a task type left
// without a ceiling. Block is set on a diagnostic that belongs to an
// entity's block.
func Check(d Declarations) []Finding {
	var out []Finding
	for _, dg := range d.Scale.Check() {
		out = append(out, Finding{Diagnostic: dg})
	}
	e := newEvaluator(d)
	if d.Ceiling != nil {
		for _, dg := range e.block(d.Ceiling).diags {
			out = append(out, Finding{Diagnostic: dg})
		}
	}
	scaleDeclared := d.Scale.Problem() != CodeScaleUndeclared
	for _, c := range []struct {
		kind RefKind
		list []Entity
	}{{RefUnit, d.Units}, {RefTaskType, d.TaskTypes}, {RefAgent, d.Agents}} {
		for i := range c.list {
			ent := &c.list[i]
			at := Subject{Kind: c.kind, ID: ent.ID}
			if ent.Level.Set && e.scale.Rank(ent.Level.Name) == RankNone {
				out = append(out, Finding{Diagnostic: Diagnostic{Code: e.unknownLevel(), Severity: SeverityError, Subject: ent.ID}, Entity: at})
			}
			if ent.Ceiling != nil {
				// Resolving the entity first puts every entity its block
				// reaches in its final state, so a cycle is reported on
				// each block that takes part in it.
				e.ensure(entityKey(at))
				for _, dg := range e.block(ent.Ceiling).diags {
					out = append(out, Finding{Diagnostic: dg, Entity: at, InBlock: true})
				}
			}
			if c.kind == RefTaskType && scaleDeclared && !ent.Level.Set && ent.Ceiling == nil {
				out = append(out, Finding{Diagnostic: Diagnostic{Code: CodeCeilingUndeclared, Severity: SeverityWarning, Subject: ent.ID}, Entity: at})
			}
		}
	}
	return out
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
// has, in the order of mandatory.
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

type evaluator struct {
	scale     Scale
	index     map[entityKey]*Entity
	count     map[entityKey]int
	visit     map[entityKey]visitState
	memo      map[entityKey]resolved
	mandatory []string
	overflow  bool // a mandatory_sources list is over MaxSources
}

func newEvaluator(d Declarations) *evaluator {
	e := &evaluator{
		scale: d.Scale,
		index: make(map[entityKey]*Entity),
		count: make(map[entityKey]int),
		visit: make(map[entityKey]visitState),
		memo:  make(map[entityKey]resolved),
	}
	seen := make(map[string]bool)
	mandatory := func(c *Ceiling) {
		if c == nil {
			return
		}
		if len(c.Mandatory) > MaxSources {
			e.overflow = true
			return
		}
		for _, id := range c.Mandatory {
			if !seen[id] {
				seen[id] = true
				e.mandatory = append(e.mandatory, id)
			}
		}
	}
	mandatory(d.Ceiling)
	for _, c := range []struct {
		kind RefKind
		list []Entity
	}{{RefUnit, d.Units}, {RefTaskType, d.TaskTypes}, {RefAgent, d.Agents}} {
		for i := range c.list {
			k := entityKey{Kind: c.kind, ID: c.list[i].ID}
			if e.count[k] == 0 {
				e.index[k] = &c.list[i]
			}
			e.count[k]++
			mandatory(c.list[i].Ceiling)
		}
	}
	return e
}

// unknownLevel is the code for a level that has no rank: the scale's own
// problem when it has one, since then no level can be known.
func (e *evaluator) unknownLevel() Code {
	if p := e.scale.Problem(); p != "" {
		return p
	}
	return CodeLevelUnknown
}

// level resolves a declared level into sr.
func (e *evaluator) level(sr *SourceResult, l OptLevel) {
	if !l.Set {
		sr.State = SourceNonBinding
		return
	}
	rank := e.scale.Rank(l.Name)
	if rank == RankNone {
		sr.State, sr.Code = SourceInvalid, e.unknownLevel()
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

// target returns the one entity a well-formed reference source names.
func (e *evaluator) target(s Source) (entityKey, bool) {
	var k entityKey
	n := 0
	if s.Level.Set {
		n++
	}
	for _, r := range []struct {
		kind RefKind
		id   string
	}{{RefUnit, s.UnitRef}, {RefTaskType, s.TaskTypeRef}, {RefAgent, s.AgentRef}} {
		if r.id != "" {
			n++
			k = entityKey{Kind: r.kind, ID: r.id}
		}
	}
	return k, n == 1 && !s.Level.Set
}

// source resolves one grant_ceiling source and returns the length of its
// reference chain.
func (e *evaluator) source(s Source) (SourceResult, int) {
	sr := SourceResult{Origin: OriginCeiling, ID: s.ID, Rank: RankNone}
	k, isRef := e.target(s)
	refs := 0
	for _, id := range []string{s.UnitRef, s.TaskTypeRef, s.AgentRef} {
		if id != "" {
			refs++
		}
	}
	switch {
	case isRef:
		sr.Ref = Subject(k)
		return sr, e.ref(&sr)
	case s.Level.Set && refs == 0:
		e.level(&sr, s.Level)
	case refs == 0:
		sr.State, sr.Code = SourceInvalid, CodeSourceEmpty
	default:
		sr.State, sr.Code = SourceInvalid, CodeSourceAmbiguous
	}
	return sr, 0
}

type blockResult struct {
	sources []SourceResult
	diags   []Diagnostic
	height  int
	fatal   Code // an error of the block that is not one source's
}

// outcome reduces a block to the level it contributes.
func (b blockResult) outcome() resolved {
	out := resolved{state: SourceNonBinding, rank: RankNone, height: b.height}
	for _, sr := range b.sources {
		switch {
		case sr.State == SourceInvalid:
			// The first invalid source names the cause, before an error
			// of the block as a whole: a cycle is then reported as a
			// cycle on every block that takes part in it.
			out.state, out.rank, out.code = SourceInvalid, RankNone, sr.Code
			return out
		case sr.State == SourceResolved && (out.state != SourceResolved || sr.Rank < out.rank):
			out.state, out.rank = SourceResolved, sr.Rank
		}
	}
	if b.fatal != "" {
		out.state, out.rank, out.code = SourceInvalid, RankNone, b.fatal
	}
	return out
}

// block resolves every source of one grant_ceiling block and checks the
// mandatory sources.
func (e *evaluator) block(c *Ceiling) blockResult {
	var b blockResult
	fatal := func(code Code, subject string) {
		if b.fatal == "" {
			b.fatal = code
		}
		b.diags = append(b.diags, Diagnostic{Code: code, Severity: SeverityError, Subject: subject})
	}
	if len(c.Sources) > MaxSources || e.overflow {
		fatal(CodeTooManySources, "")
		return b
	}
	seen := make(map[string]int, len(c.Sources))
	binds := make(map[string]bool, len(c.Sources))
	for _, s := range c.Sources {
		sr, h := e.source(s)
		b.sources = append(b.sources, sr)
		b.height = max(b.height, h)
		seen[s.ID]++
		if seen[s.ID] == 2 {
			b.diags = append(b.diags, Diagnostic{Code: CodeSourceDuplicate, Severity: SeverityWarning, Subject: s.ID})
		}
		if sr.State != SourceNonBinding {
			binds[s.ID] = true
		}
		if sr.State == SourceInvalid {
			b.diags = append(b.diags, Diagnostic{Code: sr.Code, Severity: SeverityError, Subject: s.ID})
		}
	}
	for _, id := range e.mandatory {
		switch {
		case seen[id] == 0:
			fatal(CodeMandatoryMissing, id)
		case !binds[id]:
			// The source is cited and sets no ceiling, which drops the
			// policy as surely as leaving it out (SPEC.md:1480-1481).
			fatal(CodeMandatoryNonBinding, id)
		}
	}
	return b
}

// refsOf lists the entities the own block of an entity references, the
// edges of the reference graph.
func (e *evaluator) refsOf(k entityKey) []entityKey {
	ent := e.index[k]
	if ent == nil || ent.Ceiling == nil || len(ent.Ceiling.Sources) > MaxSources || e.overflow {
		return nil
	}
	var out []entityKey
	for _, s := range ent.Ceiling.Sources {
		if t, ok := e.target(s); ok && e.count[t] == 1 {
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
	if e.visit[root] != unvisited || e.index[root] == nil {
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
		f := &stack[len(stack)-1]
		if f.next < len(f.refs) {
			t := f.refs[f.next]
			f.next++
			if e.visit[t] == unvisited {
				e.visit[t] = inProgress
				stack = append(stack, frame{key: t, refs: e.refsOf(t)})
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
	out := resolved{state: SourceNonBinding, rank: RankNone}
	if ent.Level.Set {
		rank := e.scale.Rank(ent.Level.Name)
		if rank == RankNone {
			return resolved{state: SourceInvalid, rank: RankNone, code: e.unknownLevel()}
		}
		out.state, out.rank = SourceResolved, rank
	}
	if ent.Ceiling == nil {
		return out
	}
	b := e.block(ent.Ceiling).outcome()
	out.height = b.height
	switch {
	case b.state == SourceInvalid:
		return resolved{state: SourceInvalid, rank: RankNone, code: b.code, height: b.height}
	case b.state == SourceResolved && (out.state != SourceResolved || b.rank < out.rank):
		out.state, out.rank = SourceResolved, b.rank
	}
	return out
}

// applyGrants raises the sources the grants name.
func (e *evaluator) applyGrants(sources []SourceResult, grants []Grant) []Diagnostic {
	var diags []Diagnostic
	for _, g := range grants {
		rank := e.scale.Rank(g.Level)
		if rank == RankNone {
			diags = append(diags, Diagnostic{Code: CodeGrantUnknownLevel, Severity: SeverityWarning, Subject: g.Level})
			continue
		}
		if len(g.Sources) > MaxSources {
			diags = append(diags, Diagnostic{Code: CodeTooManySources, Severity: SeverityWarning})
			continue
		}
		for _, id := range g.Sources {
			found := false
			for i := range sources {
				sr := &sources[i]
				if sr.ID != id {
					continue
				}
				found = true
				if sr.State == SourceResolved && rank > sr.Rank {
					sr.Rank, sr.Level, sr.Raised = rank, g.Level, true
				}
			}
			if !found {
				diags = append(diags, Diagnostic{Code: CodeGrantUnknownSource, Severity: SeverityWarning, Subject: id})
			}
		}
	}
	return diags
}
