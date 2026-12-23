package governance_test

// An independent review of the governance package: a second statement of
// its rules (a model), written from SPEC.md at tag v0.34.0 and from the
// package's documented decisions where the spec is silent, and compared
// with the package on generated input.
//
// The model has no exception: a generated input on which the package and the
// model differ fails the test. When it was written the package differed in two
// places, the findings R1 and R5 of docs/findings-inbox/governance-review.md;
// the tests of the findings are in review_test.go.
//
// The model shares no code with the package. It uses the package's plain
// input structs and its exported limits, nothing more.

import (
	"fmt"
	"math"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	g "github.com/descoped/dkcp/governance"
)

// ---------------------------------------------------------------------
// Generated input
// ---------------------------------------------------------------------

// chooser turns bytes into choices, so that one generator serves the seeded
// property tests and the fuzz targets. When the bytes run out every choice
// is 0, which each generator maps to its plainest value.
type chooser struct {
	data []byte
	pos  int
}

func (c *chooser) n(k int) int {
	if k <= 1 || c.pos >= len(c.data) {
		return 0
	}
	b := c.data[c.pos]
	c.pos++
	return int(b) % k
}

func (c *chooser) pick(s []string) string { return s[c.n(len(s))] }

func randomBytes(r *rand.Rand, n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.UintN(256))
	}
	return b
}

// fixedScale is the scale of SPEC.md:1402-1407, lowest first.
var fixedScale = []string{"observe", "explain", "suggest", "prepare", "commit"}

// manifest is the authority part of a manifest as the model reads it. The
// scale is kept as declared: nil is "no authority_level_scale".
type manifest struct {
	scale                    []string
	units, taskTypes, agents []g.Entity
	ceiling                  *g.Ceiling
}

func (m manifest) declarations() g.Declarations {
	return g.Declarations{
		Scale: g.NewScale(m.scale), Units: m.units, TaskTypes: m.taskTypes, Agents: m.agents, Ceiling: m.ceiling,
	}
}

func (m manifest) checked() g.Checked { return g.Check(m.declarations()) }

var (
	genScales = [][]string{
		fixedScale, fixedScale, fixedScale, fixedScale, fixedScale, fixedScale, fixedScale, fixedScale,
		fixedScale, fixedScale, fixedScale, fixedScale, fixedScale, fixedScale,
		nil, {}, {"commit", "prepare", "suggest", "explain", "observe"}, {"low", "high"},
		{"observe", "suggest", "observe", "commit"}, {"observe", ""}, {"observe", "commit"},
	}
	genOddLevels = []string{"bogus", "", "Commit", "low", "high", "commit "}
	genEntityIDs = []string{"a", "b", "c", "d"}
	genRefIDs    = []string{"a", "b", "c", "d", "a", "b", "c", "d", "a", "b", "c", "zz"}
	genSourceIDs = []string{"s0", "s1", "s2", "s3", "s4", "s5"}
	genGrantIDs  = []string{"s0", "s1", "s2", "s3", "s4", "s5", "nope"}
	genKinds     = []g.RefKind{g.RefUnit, g.RefTaskType, g.RefAgent, g.RefUnit, g.RefTaskType, g.RefAgent,
		g.RefUnit, g.RefTaskType, g.RefAgent, g.RefUnit, g.RefTaskType, g.RefAgent, "bogus"}
)

// gen builds one manifest and one request. An error anywhere in a manifest
// decides every request on it, so three manifests of four are built to have
// none most of the time (careful), and the fourth takes any value anywhere.
type gen struct {
	*chooser
	careful   bool
	bare      bool     // a careful manifest that declares no ceiling at all
	levels    []string // the levels a careful manifest declares
	mandatory []string // the mandatory ids of a careful manifest
}

func newGen(data []byte) *gen {
	c := &gen{chooser: &chooser{data: data}, levels: fixedScale}
	c.careful = c.n(4) != 3
	c.bare = c.careful && c.n(12) == 11
	return c
}

// level is a level of the scale most of the time, and now and then a value
// that is not on it.
func (c *gen) level() string {
	if c.n(32) == 31 && (!c.careful || c.n(16) == 15) {
		return c.pick(genOddLevels)
	}
	return c.pick(c.levels)
}

func (c *gen) optLevel() g.OptLevel {
	if c.bare || c.n(10) < 3 {
		return g.OptLevel{}
	}
	return g.Level(c.level())
}

// ref is the id of a referenced entity. In a careful manifest an entity
// refers to ids after its own only, so no reference closes a cycle; from is
// the position of the first id it may name.
func (c *gen) ref(from int) g.OptString {
	if c.careful {
		return g.String(c.pick(genEntityIDs[from:]))
	}
	return g.String(c.pick(genRefIDs))
}

func (c *gen) source(from int) g.Source {
	s := g.Source{ID: c.pick(genSourceIDs)}
	shape := c.n(24)
	if c.careful && (from >= len(genEntityIDs) || shape > 21) {
		shape = 0
	}
	switch shape {
	default:
		s.Level = g.Level(c.level())
	case 10, 11, 12, 13:
		s.UnitRef = c.ref(from)
	case 14, 15, 16, 17:
		s.TaskTypeRef = c.ref(from)
	case 18, 19, 20, 21:
		s.AgentRef = c.ref(from)
	case 22:
		// neither a level nor a reference
	case 23:
		switch c.n(4) {
		case 0:
			s.Level, s.UnitRef = g.Level(c.level()), c.ref(from)
		case 1:
			s.TaskTypeRef, s.AgentRef = c.ref(from), c.ref(from)
		case 2:
			s.Level, s.UnitRef = g.Level(c.level()), g.String("") // declared, and empty
		case 3:
			s.AgentRef = g.String("")
		}
	}
	return s
}

func (c *gen) block(from, maxSources, mandatoryOneIn int) *g.Ceiling {
	b := &g.Ceiling{}
	for range c.n(maxSources + 1) {
		b.Sources = append(b.Sources, c.source(from))
	}
	if c.careful {
		for _, id := range c.mandatory {
			b.Sources = append(b.Sources, g.Source{ID: id, Level: g.Level(c.level())})
		}
		if len(b.Sources) == 0 && c.n(16) != 15 {
			b.Sources = []g.Source{{ID: "s0", Level: g.Level(c.level())}}
		}
	}
	if c.n(mandatoryOneIn) == 1 {
		if c.careful {
			b.Mandatory = c.mandatory
			return b
		}
		for range 1 + c.n(2) {
			b.Mandatory = append(b.Mandatory, c.pick(genSourceIDs))
		}
	}
	return b
}

func (c *gen) entities() []g.Entity {
	var out []g.Entity
	for i, id := range genEntityIDs {
		if !c.careful && c.n(12) == 11 {
			continue
		}
		e := g.Entity{ID: id, Level: c.optLevel()}
		if c.n(3) == 1 && !c.bare {
			e.Ceiling = c.block(i+1, 3, 24)
		}
		out = append(out, e)
		if c.n(24) == 23 && (!c.careful || c.n(16) == 15) {
			out = append(out, g.Entity{ID: id, Level: c.optLevel()}) // a repeated id
		}
	}
	return out
}

func (c *gen) manifest() manifest {
	m := manifest{scale: genScales[c.n(len(genScales))]}
	if c.careful {
		if !g.NewScale(m.scale).Usable() {
			m.scale = fixedScale
		}
		c.levels = m.scale
		if c.n(4) == 3 {
			c.mandatory = []string{c.pick(genSourceIDs)}
		}
	}
	m.units, m.taskTypes, m.agents = c.entities(), c.entities(), c.entities()
	if c.n(5) != 4 && !c.bare {
		m.ceiling = c.block(0, 5, 8)
	}
	return m
}

func (c *gen) request() (g.Request, []g.Grant) {
	var r g.Request
	for range c.n(4) {
		s := g.Subject{Kind: genKinds[c.n(len(genKinds))], ID: c.pick(genRefIDs)}
		if c.careful {
			s = g.Subject{Kind: genKinds[c.n(3)], ID: c.pick(genEntityIDs)}
		}
		r.Subjects = append(r.Subjects, s)
	}
	for i := range c.n(3) {
		r.Levels = append(r.Levels, g.InlineLevel{Label: fmt.Sprint("l", i), Level: c.optLevel()})
	}
	var grants []g.Grant
	for range c.n(3) {
		gr := g.Grant{Level: c.level()}
		for range 1 + c.n(3) {
			gr.Sources = append(gr.Sources, c.pick(genGrantIDs))
		}
		grants = append(grants, gr)
	}
	return r, grants
}

// ---------------------------------------------------------------------
// The model of the effective authority level (SPEC §3.13, §3.14)
// ---------------------------------------------------------------------

type mState int

const (
	mExcluded mState = iota // no level: excluded from the minimum (SPEC.md:1465-1467)
	mLevel                  // resolved to a level on the scale
	mBad                    // unreadable or unresolvable: below every level
)

type mKey struct {
	kind g.RefKind
	id   string
}

type mSource struct {
	ref   g.SourceRef
	state mState
	rank  int
}

type model struct {
	m         manifest
	rank      map[string]int // nil when no level can be ranked
	mandatory []string       // every mandatory_sources id in the manifest (SPEC.md:1478-1479)
	rejected  bool           // the manifest has an error somewhere
}

func newModel(m manifest) *model {
	md := &model{m: m}
	// SPEC.md:1410: the scale is a total order. A scale that is absent,
	// empty, too long, or that names a level twice or not at all orders
	// nothing, so no level is known on it. All but the first are errors.
	if len(m.scale) > 0 && len(m.scale) <= g.MaxScaleLevels {
		rank := map[string]int{}
		ok := true
		for i, name := range m.scale {
			if _, dup := rank[name]; dup || name == "" {
				ok = false
			}
			rank[name] = i
		}
		if ok {
			md.rank = rank
		}
	}
	md.rejected = m.scale != nil && md.rank == nil
	lists := map[g.RefKind][]g.Entity{g.RefUnit: m.units, g.RefTaskType: m.taskTypes, g.RefAgent: m.agents}
	blocks := []*g.Ceiling{m.ceiling}
	entities := 0
	for _, list := range lists {
		for i := range list {
			entities++
			blocks = append(blocks, list[i].Ceiling)
		}
	}
	distinct := map[string]bool{}
	for _, c := range blocks {
		if c == nil {
			continue
		}
		md.rejected = md.rejected || len(c.Mandatory) > g.MaxSources
		for _, id := range c.Mandatory {
			distinct[id] = true
		}
		md.mandatory = append(md.mandatory, c.Mandatory...)
	}
	if md.rejected = md.rejected || entities > g.MaxEntities || len(distinct) > g.MaxSources; md.rejected {
		return md
	}
	// An error on any entity or in any block rejects the manifest, whatever
	// a request reaches (SPEC.md:3702-3704). A repeated id is one for a task
	// type and an agent, and for a unit only when something names it
	// (SPEC.md:3678).
	if m.ceiling != nil {
		st, _, _, _ := md.block(m.ceiling, nil)
		md.rejected = st == mBad
	}
	for kind, list := range lists {
		for _, e := range list {
			st, _ := md.level(e.Level)
			bad := st == mBad
			if e.Ceiling != nil {
				st, _, _, _ = md.block(e.Ceiling, nil)
				bad = bad || st == mBad
			}
			repeated := 0
			for _, other := range list {
				if other.ID == e.ID {
					repeated++
				}
			}
			md.rejected = md.rejected || bad || repeated > 1 && kind != g.RefUnit
		}
	}
	return md
}

func (md *model) collection(kind g.RefKind) []g.Entity {
	switch kind {
	case g.RefUnit:
		return md.m.units
	case g.RefTaskType:
		return md.m.taskTypes
	case g.RefAgent:
		return md.m.agents
	}
	return nil
}

func (md *model) level(l g.OptLevel) (mState, int) {
	if !l.Set {
		return mExcluded, 0 // an omitted level is dropped (SPEC.md:1998)
	}
	if r, ok := md.rank[l.Name]; ok {
		return mLevel, r
	}
	return mBad, 0 // RFC-0029:48: off the scale ranks below everything
}

// entity resolves one entity: the lower of its own level and of its own
// grant_ceiling. chain is the longest chain of references below it.
func (md *model) entity(k mKey, visiting []mKey) (state mState, rank, chain int) {
	var found []g.Entity
	for _, e := range md.collection(k.kind) {
		if e.ID == k.id {
			found = append(found, e)
		}
	}
	if len(found) != 1 || slices.Contains(visiting, k) {
		return mBad, 0, 0 // undeclared, declared twice, or a cycle (SPEC.md:1474-1477)
	}
	e := found[0]
	state, rank = md.level(e.Level)
	if state == mBad || e.Ceiling == nil {
		return state, rank, 0
	}
	bs, br, chain, _ := md.block(e.Ceiling, append(slices.Clone(visiting), k))
	switch {
	case bs == mBad:
		return mBad, 0, chain
	case bs == mLevel && (state != mLevel || br < rank):
		state, rank = mLevel, br
	}
	return state, rank, chain
}

func (md *model) source(s g.Source, visiting []mKey) (state mState, rank, chain int) {
	refs := []mKey{}
	for _, r := range []struct {
		kind g.RefKind
		id   g.OptString
	}{{g.RefUnit, s.UnitRef}, {g.RefTaskType, s.TaskTypeRef}, {g.RefAgent, s.AgentRef}} {
		if r.id.Set {
			refs = append(refs, mKey{r.kind, r.id.Value})
		}
	}
	switch {
	case s.Level.Set && len(refs) == 0:
		state, rank = md.level(s.Level)
		return state, rank, 0
	case !s.Level.Set && len(refs) == 1 && refs[0].id != "":
		state, rank, below := md.entity(refs[0], visiting)
		if 1+below > g.MaxRefDepth {
			state = mBad
		}
		return state, rank, 1 + below
	}
	return mBad, 0, 0 // no field, more than one (RFC-0025:232), or a reference to nothing
}

// block resolves one grant_ceiling: the minimum over its sources, bad when
// a source is bad, a mandatory source is missing or sets no ceiling, or no
// source sets one (GA-3).
func (md *model) block(c *g.Ceiling, visiting []mKey) (state mState, rank, chain int, sources []mSource) {
	if len(c.Sources) > g.MaxSources {
		return mBad, 0, 0, nil
	}
	bad := false
	for _, s := range c.Sources {
		st, rk, ch := md.source(s, visiting)
		sources = append(sources, mSource{ref: g.SourceRef{Origin: g.OriginCeiling, ID: s.ID}, state: st, rank: rk})
		chain = max(chain, ch)
		bad = bad || st == mBad
	}
	for _, id := range md.mandatory {
		if !slices.ContainsFunc(sources, func(s mSource) bool { return s.ref.ID == id && s.state == mLevel }) {
			bad = true // SPEC.md:1479-1481
		}
	}
	if bad {
		return mBad, 0, chain, sources
	}
	state = mExcluded
	for _, s := range sources {
		if s.state == mLevel && (state != mLevel || s.rank < rank) {
			state, rank = mLevel, s.rank
		}
	}
	if state == mExcluded {
		state = mBad
	}
	return state, rank, chain, sources
}

type mResult struct {
	status  g.Status
	level   string
	binding []g.SourceRef
}

func (r mResult) String() string { return fmt.Sprintf("%s %q %v", r.status, r.level, r.binding) }

func modelEvaluate(m manifest, r g.Request, grants []g.Grant) mResult {
	none := mResult{status: g.StatusNone}
	if len(r.Subjects)+len(r.Levels) > g.MaxSources || len(grants) > g.MaxSources {
		return none
	}
	md := newModel(m)
	if md.rejected {
		return none
	}
	var all []mSource
	bad := false
	for _, s := range r.Subjects {
		st, rk, _ := md.entity(mKey{s.Kind, s.ID}, nil)
		all = append(all, mSource{ref: g.SourceRef{Origin: g.OriginSubject, ID: s.ID}, state: st, rank: rk})
	}
	for _, l := range r.Levels {
		st, rk := md.level(l.Level)
		all = append(all, mSource{ref: g.SourceRef{Origin: g.OriginInline, ID: l.Label}, state: st, rank: rk})
	}
	if m.ceiling != nil {
		_, _, _, sources := md.block(m.ceiling, nil)
		// SPEC.md:1589-1591: a grant raises the sources it names, and the
		// minimum is taken again over all of them.
		for _, gr := range grants {
			to, known := md.rank[gr.Level]
			if !known || len(gr.Sources) > g.MaxSources {
				continue
			}
			for i := range sources {
				if slices.Contains(gr.Sources, sources[i].ref.ID) && sources[i].state == mLevel && sources[i].rank < to {
					sources[i].rank = to
				}
			}
		}
		all = append(all, sources...)
	}
	for _, s := range all {
		bad = bad || s.state == mBad
	}
	if bad {
		return none
	}
	low, found := 0, false
	for _, s := range all {
		if s.state == mLevel && (!found || s.rank < low) {
			low, found = s.rank, true
		}
	}
	if !found {
		return mResult{status: g.StatusUnconstrained}
	}
	res := mResult{status: g.StatusLevel, level: m.scale[low]}
	for _, s := range all {
		if s.state == mLevel && s.rank == low {
			res.binding = append(res.binding, s.ref) // every tied source (SPEC.md:1471)
		}
	}
	return res
}

func packageResult(got g.Result) mResult {
	r := mResult{status: got.Status, level: got.Level}
	if got.Status == g.StatusLevel {
		r.binding = got.Binding
	}
	return r
}

func sameResult(a, b mResult) bool {
	return a.status == b.status && a.level == b.level && slices.Equal(a.binding, b.binding)
}

// compareEvaluate checks one input against the model. Any difference fails.
func compareEvaluate(t *testing.T, m manifest, r g.Request, grants []g.Grant) g.Result {
	t.Helper()
	checked := m.checked()
	got := g.EvaluateWithGrants(checked, r, grants)
	if want := modelEvaluate(m, r, grants); !sameResult(want, packageResult(got)) {
		t.Fatalf("the package and the model disagree\n manifest %+v\n request  %+v\n grants   %+v\n package  %s (%v)\n model    %s",
			m, r, grants, packageResult(got), got.Diagnostics, want)
	}
	// Check and Evaluate agree: an error in the manifest is an error in
	// every request, with its code.
	for _, f := range checked.Findings() {
		if f.Severity == g.SeverityError && !slices.Contains(errorCodes(got.Diagnostics), f.Code) {
			t.Fatalf("Check reports %+v and Evaluate gives %s %v\n manifest %+v", f, got.Status, got.Diagnostics, m)
		}
	}
	hasError := slices.ContainsFunc(got.Diagnostics, func(d g.Diagnostic) bool { return d.Severity == g.SeverityError })
	if hasError != (got.Status == g.StatusNone) {
		t.Fatalf("status %s with diagnostics %v", got.Status, got.Diagnostics)
	}
	for _, d := range got.Diagnostics {
		if d.Code == "" {
			t.Fatalf("a diagnostic without a code: %+v", got.Diagnostics)
		}
	}
	// A permission is never above the unit's own value, and none blocks
	// every action (RFC-0029:48).
	for _, action := range []string{g.ActionRead, g.ActionExecute, "export_to_pdf"} {
		p := g.EffectivePermission(g.NewScale(m.scale), action, g.String("initiative"), got.Status, got.Level)
		if got.Status == g.StatusNone && p.Effective != g.PermissionDenied {
			t.Fatalf("no authority, and %s is %s", action, p.Effective)
		}
	}
	// SPEC.md:1555, 1585-1591: a request above the ceiling names every tied
	// grant_ceiling source, and a grant that raises them all raises the
	// level. A request that names anything else could never be granted.
	d := m.declarations()
	for _, want := range m.scale {
		lc := g.CheckLevel(d.Scale, got, want)
		if lc.Outcome != g.LevelEscalate {
			continue
		}
		grant := g.Grant{Sources: lc.BindingSourceRefs, Level: want}
		if after := g.EvaluateWithGrants(checked, r, append(slices.Clone(grants), grant)); after.Status != g.StatusLevel || after.Rank() <= got.Rank() {
			t.Fatalf("a request for %q names %v, and granting it leaves the level at %s %q (was %q)\n manifest %+v\n request %+v",
				want, lc.BindingSourceRefs, after.Status, after.Level, got.Level, m, r)
		}
	}
	return got
}

// TestModelEvaluate compares Evaluate and EvaluateWithGrants with the model
// on generated manifests, with a fixed seed.
func TestModelEvaluate(t *testing.T) {
	r := rand.New(rand.NewPCG(20261223, 1))
	status := map[g.Status]int{}
	const rounds = 60_000
	for range rounds {
		c := newGen(randomBytes(r, 200))
		m := c.manifest()
		req, grants := c.request()
		status[compareEvaluate(t, m, req, grants).Status]++
	}
	for _, s := range []g.Status{g.StatusLevel, g.StatusNone, g.StatusUnconstrained} {
		if status[s] < rounds/50 {
			t.Errorf("the generator reached %s %d times", s, status[s])
		}
	}
	t.Logf("results: %v", status)
}

// chainManifest declares task types t1 to t(n+1), each citing the next from
// its own grant_ceiling: n references below t1. The last one has a level.
func chainManifest(n int, last string) manifest {
	m := manifest{scale: fixedScale}
	for i := 1; i <= n; i++ {
		m.taskTypes = append(m.taskTypes, g.Entity{ID: fmt.Sprint("t", i),
			Ceiling: &g.Ceiling{Sources: []g.Source{{ID: "next", TaskTypeRef: g.String(fmt.Sprint("t", i+1))}}}})
	}
	m.taskTypes = append(m.taskTypes, g.Entity{ID: fmt.Sprint("t", n+1), Level: g.Level(last)})
	return m
}

// TestModelEvaluateChains walks the depth limit: a root source that cites
// the head of a chain, for every chain length around MaxRefDepth, and a
// reference into a cycle of every small size. The generator above rarely
// builds a chain that long.
func TestModelEvaluateChains(t *testing.T) {
	for n := 0; n <= g.MaxRefDepth+4; n++ {
		m := chainManifest(n, "explain")
		m.ceiling = &g.Ceiling{Sources: []g.Source{{ID: "root", TaskTypeRef: g.String("t1")}, {ID: "org", Level: g.Level("commit")}}}
		compareEvaluate(t, m, g.Request{}, nil)
		got := g.Evaluate(m.checked(), g.Request{})
		if within := n+1 <= g.MaxRefDepth; within != (got.Status == g.StatusLevel && got.Level == "explain") {
			t.Errorf("%d references from a root source: %s %s", n+1, got.Status, got.Level)
		}
		// The same chain below a subject: n references. Naming the subject
		// is not one (finding R5).
		m.ceiling = nil
		got = compareEvaluate(t, m, g.Request{Subjects: []g.Subject{{Kind: g.RefTaskType, ID: "t1"}}}, nil)
		if within := n <= g.MaxRefDepth; within != (got.Status == g.StatusLevel && got.Level == "explain") {
			t.Errorf("%d references below a subject: %s %s", n, got.Status, got.Level)
		}
	}
	for size := 1; size <= 6; size++ {
		m := manifest{scale: fixedScale}
		for i := range size {
			m.agents = append(m.agents, g.Entity{ID: fmt.Sprint("g", i), Level: g.Level("commit"),
				Ceiling: &g.Ceiling{Sources: []g.Source{{ID: "next", AgentRef: g.String(fmt.Sprint("g", (i+1)%size))}}}})
		}
		m.units = []g.Entity{{ID: "entry", Level: g.Level("observe"), Ceiling: &g.Ceiling{Sources: []g.Source{{ID: "in", AgentRef: g.String("g0")}}}}}
		m.ceiling = &g.Ceiling{Sources: []g.Source{{ID: "root", UnitRef: g.String("entry")}, {ID: "org", Level: g.Level("observe")}}}
		compareEvaluate(t, m, g.Request{}, nil)
		if got := g.Evaluate(m.checked(), g.Request{}); got.Status != g.StatusNone {
			t.Errorf("a reference into a cycle of %d: %s %s", size, got.Status, got.Level)
		}
		// The cycle is found from a subject as well, whatever the entry.
		for i := range size {
			compareEvaluate(t, m, g.Request{Subjects: []g.Subject{{Kind: g.RefAgent, ID: fmt.Sprint("g", i)}}}, nil)
		}
	}
}

// FuzzModelEvaluate is TestModelEvaluate with the fuzzer choosing the input.
func FuzzModelEvaluate(f *testing.F) {
	r := rand.New(rand.NewPCG(7, 7))
	f.Add([]byte{})
	for range 16 {
		f.Add(randomBytes(r, 96))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		c := newGen(data)
		m := c.manifest()
		req, grants := c.request()
		res := compareEvaluate(t, m, req, grants)
		d := m.declarations()
		for _, fd := range g.Check(d).Findings() {
			if fd.Code == "" || fd.Severity == "" {
				t.Fatalf("a finding without a code or a severity: %+v", fd)
			}
		}
		for _, want := range append([]string{"", "bogus"}, fixedScale...) {
			lc := g.CheckLevel(d.Scale, res, want)
			switch {
			case lc.Outcome == "":
				t.Fatalf("a level check without an outcome: %+v", lc)
			case lc.Outcome == g.LevelRefused && lc.Code == "":
				t.Fatalf("a refusal without a code: %+v", lc)
			case lc.Outcome != g.LevelRefused && d.Scale.Rank(want) == g.RankNone:
				t.Fatalf("level %q is not on the scale and is %s", want, lc.Outcome)
			case lc.Outcome != g.LevelRefused && res.Status == g.StatusNone:
				t.Fatalf("no authority, and a level check answers %s", lc.Outcome)
			case lc.Outcome == g.LevelWithinCeiling && res.Status == g.StatusUnconstrained && !lc.NoCeiling():
				t.Fatalf("no ceiling, and the answer is not marked: %+v", lc)
			case lc.Outcome == g.LevelWithinCeiling && res.Status == g.StatusLevel && d.Scale.Rank(want) > res.Rank():
				t.Fatalf("%q is above %q and within the ceiling", want, res.Level)
			}
		}
	})
}

// ---------------------------------------------------------------------
// The model of action_scope (SPEC §4.3a, §4.3b)
// ---------------------------------------------------------------------

// modelGlob is SPEC.md:1872-1873 and nothing else: "**" matches across
// segment boundaries, "*" within one segment, every other character itself.
func modelGlob(pattern, path string) bool {
	switch {
	case pattern == "":
		return path == ""
	case strings.HasPrefix(pattern, "**"):
		for i := 0; i <= len(path); i++ {
			if modelGlob(pattern[2:], path[i:]) {
				return true
			}
		}
		return false
	case pattern[0] == '*':
		for i := 0; ; i++ {
			if modelGlob(pattern[1:], path[i:]) {
				return true
			}
			if i == len(path) || path[i] == '/' {
				return false
			}
		}
	}
	return path != "" && path[0] == pattern[0] && modelGlob(pattern[1:], path[1:])
}

var percentEncoded = regexp.MustCompile(`%[0-9A-Fa-f]{2}`)

// modelPathForm is the one accepted spelling of a path that the package
// documents on DecideStep: relative, no empty, "." or ".." segment, no
// backslash, NUL or percent-encoded byte, no ":" in the first segment. For a
// paths entry the ":" is accepted after "**".
func modelPathForm(p string, entry bool) bool {
	if p == "" || strings.ContainsRune(p, '\\') || strings.ContainsRune(p, 0) || percentEncoded.MatchString(p) {
		return false
	}
	segments := strings.Split(p, "/")
	for _, s := range segments {
		if s == "" || s == "." || s == ".." {
			return false
		}
	}
	if i := strings.IndexByte(segments[0], ':'); i >= 0 {
		return entry && strings.Contains(segments[0][:i], "**")
	}
	return true
}

func dimensionList(t *g.Tokens, d g.Dimension) []string {
	if t == nil {
		return nil
	}
	switch d {
	case g.DimensionTools:
		return t.Tools
	case g.DimensionPaths:
		return t.Paths
	case g.DimensionCapabilities:
		return t.Capabilities
	}
	return nil
}

type mDecision struct {
	verdict    g.Verdict
	prohibited bool
	source     g.DenySource
	pattern    string // the first matching entry of the list that decided
	fault      bool   // a list that applies cannot be read in full
}

func modelDecide(s g.Step, a g.Attempt) mDecision {
	denied := mDecision{verdict: g.VerdictDenied}
	if a.Dimension != g.DimensionTools && a.Dimension != g.DimensionPaths && a.Dimension != g.DimensionCapabilities {
		return denied
	}
	paths := a.Dimension == g.DimensionPaths
	if a.Token == "" || len(a.Token) > g.MaxTokenLength || paths && !modelPathForm(a.Token, false) {
		return denied
	}
	// A step that has a skill's scope is bounded by it, also when it is
	// marked inline (finding R7).
	var allow, skillDeny []string
	if s.Skill != nil {
		allow, skillDeny = dimensionList(&s.Skill.Allow, a.Dimension), dimensionList(&s.Skill.Deny, a.Dimension)
	}
	playbookDeny := dimensionList(s.PlaybookDeny, a.Dimension)
	readable := func(e string) bool { return len(e) <= g.MaxPatternLength && (!paths || modelPathForm(e, true)) }
	faulty := false
	for _, list := range [][]string{playbookDeny, skillDeny, allow} {
		faulty = faulty || len(list) > g.MaxPatterns || slices.ContainsFunc(list, func(e string) bool { return !readable(e) })
	}
	first := func(list []string) (string, bool) {
		if len(list) > g.MaxPatterns {
			return "", false
		}
		for _, e := range list {
			if readable(e) && (paths && modelGlob(e, a.Token) || !paths && e == a.Token) {
				return e, true
			}
		}
		return "", false
	}
	// SPEC.md:2105-2110: the union of the two deny lists, deny first.
	pp, byPlaybook := first(playbookDeny)
	sp, bySkill := first(skillDeny)
	switch {
	case byPlaybook && bySkill:
		return mDecision{verdict: g.VerdictDenied, prohibited: true, source: g.DenyBoth, pattern: pp, fault: faulty}
	case byPlaybook:
		return mDecision{verdict: g.VerdictDenied, prohibited: true, source: g.DenyPlaybook, pattern: pp, fault: faulty}
	case bySkill:
		return mDecision{verdict: g.VerdictDenied, prohibited: true, source: g.DenySkill, pattern: sp, fault: faulty}
	case faulty:
		return mDecision{verdict: g.VerdictDenied, fault: true} // no deny match hides behind it (finding R4)
	case s.Skill == nil && s.Inline:
		return mDecision{verdict: g.VerdictUnbounded} // SPEC.md:2057-2059
	case s.Skill == nil:
		return denied
	}
	if p, ok := first(allow); ok {
		return mDecision{verdict: g.VerdictAllowed, pattern: p}
	}
	return denied
}

var genPieces = []string{"a", "b", "/", "*", "**", ".", "..", ":", "%41", "%", "4", "\\", "\x00", "é", "e\u0301", "A", " ", "secrets"}

func genText(c *chooser, maxPieces int) string {
	var b strings.Builder
	for range c.n(maxPieces + 1) {
		b.WriteString(c.pick(genPieces))
	}
	return b.String()
}

var (
	genEntries  = []string{"**", "a/**", "secrets/**", "*", "a/*", "**/a", "a", "secrets", "a/b", "*/b", "**b", "a**", "é/*", "**:b", "a/*/b"}
	genSegments = []string{"a", "b", "secrets", "é", "e\u0301", "a.b", "x:y", "A", "*", "..b"}
)

func genList(c *chooser) []string {
	var out []string
	for range c.n(4) {
		if c.n(8) != 7 {
			out = append(out, c.pick(genEntries))
		} else {
			out = append(out, genText(c, 5))
		}
	}
	return out
}

// genToken is a path in the accepted form most of the time.
func genToken(c *chooser) string {
	if c.n(5) == 4 {
		return genText(c, 6)
	}
	segments := []string{c.pick(genSegments)}
	for range c.n(3) {
		segments = append(segments, c.pick(genSegments))
	}
	return strings.Join(segments, "/")
}

func genStep(c *chooser) (g.Step, g.Attempt) {
	dims := []g.Dimension{g.DimensionPaths, g.DimensionPaths, g.DimensionPaths, g.DimensionPaths,
		g.DimensionTools, g.DimensionTools, g.DimensionCapabilities, "vendors"}
	a := g.Attempt{Dimension: dims[c.n(len(dims))]}
	// Each list goes into the attempt's dimension; the other two dimensions
	// hold an entry that would allow or deny everything if it were read.
	tokens := func(list []string) g.Tokens {
		all := []string{"**", "a", "b", "secrets"}
		t := g.Tokens{Tools: all, Paths: all, Capabilities: all}
		switch a.Dimension {
		case g.DimensionTools:
			t.Tools = list
		case g.DimensionCapabilities:
			t.Capabilities = list
		default:
			t.Paths = list
		}
		return t
	}
	var s g.Step
	if c.n(3) != 2 {
		pd := tokens(genList(c))
		s.PlaybookDeny = &pd
	}
	if c.n(6) != 5 {
		s.Skill = &g.Scope{Allow: tokens(genList(c)), Deny: tokens(genList(c))}
	}
	if s.Inline = c.n(6) == 5; s.Inline && c.n(4) != 3 {
		s.Skill = nil // as documented; the rest say two things (finding R7)
	}
	a.Token = genToken(c)
	return s, a
}

func compareDecide(t *testing.T, s g.Step, a g.Attempt) g.Verdict {
	t.Helper()
	got, want := g.DecideStep(s, a), modelDecide(s, a)
	fail := func(why string) {
		t.Helper()
		t.Fatalf("%s\n step    %+v (skill %+v, playbook deny %+v)\n attempt %q %q\n package %+v\n model   %+v",
			why, s, s.Skill, s.PlaybookDeny, a.Dimension, a.Token, got, want)
	}
	switch {
	case got.Code == "":
		fail("a decision without a code")
	case got.Verdict != want.verdict:
		fail("the verdicts differ")
	case got.Prohibited() != want.prohibited || got.Source != want.source:
		fail("the deny match differs")
	case (want.prohibited || want.verdict == g.VerdictAllowed) && got.Pattern != want.pattern:
		fail("the deciding entry differs")
	case (got.Fault != "") != want.fault:
		fail("the error of a list is not reported beside the decision")
	case got.Fault != "" && !got.Prohibited() && got.Code != got.Fault:
		fail("a list in error, and another reason")
	case want.prohibited && len(got.Matches) == 0:
		fail("a deny match that lists no entry")
	}
	if s.Skill != nil && !s.Inline && s.PlaybookDeny == nil {
		if alone := g.Decide(s.Skill, a); alone.Verdict != got.Verdict || alone.Code != got.Code {
			fail("Decide and DecideStep differ for a skill on its own")
		}
	}
	return got.Verdict
}

// TestModelDecide compares DecideStep with the model on generated steps and
// attempts, with a fixed seed.
func TestModelDecide(t *testing.T) {
	r := rand.New(rand.NewPCG(20261223, 2))
	verdicts := map[g.Verdict]int{}
	const rounds = 300_000
	for range rounds {
		c := &chooser{data: randomBytes(r, 96)}
		s, a := genStep(c)
		verdicts[compareDecide(t, s, a)]++
	}
	for _, v := range []g.Verdict{g.VerdictAllowed, g.VerdictDenied, g.VerdictUnbounded} {
		if verdicts[v] < rounds/50 {
			t.Errorf("the generator reached %s %d times", v, verdicts[v])
		}
	}
	t.Logf("verdicts: %v", verdicts)
}

// TestModelMatchPath compares MatchPath with the model for every pattern
// and path over a small alphabet, up to five and six characters.
func TestModelMatchPath(t *testing.T) {
	alphabet := []byte("a/*.")
	var words func(n int) []string
	words = func(n int) []string {
		if n == 0 {
			return []string{""}
		}
		out := []string{""}
		for _, w := range words(n - 1) {
			for _, ch := range alphabet {
				out = append(out, w+string(ch))
			}
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	patterns, paths := words(5), words(6)
	for _, p := range patterns {
		for _, s := range paths {
			if got, want := g.MatchPath(p, s), modelGlob(p, s); got != want {
				t.Fatalf("MatchPath(%q, %q) = %v, the rule of SPEC.md:1872-1873 gives %v", p, s, got, want)
			}
		}
	}
	t.Logf("%d patterns against %d paths", len(patterns), len(paths))
}

// TestModelPathFormCannotBeSidestepped: a paths entry that the package
// reports as unusable matches no path that a decision accepts, and a path
// that a decision accepts is its own cleaned form, so a deny entry cannot be
// passed by a second spelling that path rules alone resolve.
func TestModelPathFormCannotBeSidestepped(t *testing.T) {
	r := rand.New(rand.NewPCG(20261223, 3))
	open := &g.Scope{Allow: g.Tokens{Paths: []string{"**"}}}
	accepted := 0
	for range 200_000 {
		c := &chooser{data: randomBytes(r, 24)}
		entry, path := genText(c, 6), genText(c, 6)
		if c.n(2) == 1 {
			entry, path = c.pick(genEntries), genToken(c)
		}
		ok := g.Decide(open, g.Attempt{Dimension: g.DimensionPaths, Token: path}).Verdict == g.VerdictAllowed
		if ok != modelPathForm(path, false) {
			t.Fatalf("path %q: accepted %v, the documented form says %v", path, ok, !ok)
		}
		if (g.CheckPathPattern(entry) == "") != modelPathForm(entry, true) {
			t.Fatalf("entry %q: CheckPathPattern gives %q", entry, g.CheckPathPattern(entry))
		}
		if !ok {
			continue
		}
		accepted++
		if g.CheckPathPattern(entry) != "" && modelGlob(entry, path) {
			t.Fatalf("entry %q is refused as unusable and matches the accepted path %q", entry, path)
		}
		if strings.HasPrefix(path, "/") || strings.Contains("/"+path+"/", "/../") || strings.Contains("/"+path+"/", "/./") ||
			strings.Contains(path, "//") || strings.HasSuffix(path, "/") {
			t.Fatalf("accepted path %q has a second spelling", path)
		}
	}
	if accepted < 1000 {
		t.Errorf("only %d accepted paths", accepted)
	}
}

// FuzzModelDecide is TestModelDecide with the fuzzer choosing the input.
func FuzzModelDecide(f *testing.F) {
	r := rand.New(rand.NewPCG(9, 9))
	f.Add([]byte{})
	for range 16 {
		f.Add(randomBytes(r, 64))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		c := &chooser{data: data}
		s, a := genStep(c)
		compareDecide(t, s, a)
	})
}

// ---------------------------------------------------------------------
// Exhaustive tables, written from the spec text
// ---------------------------------------------------------------------

// specCap is the table of SPEC.md:1492-1498, typed in from the spec: the
// cap on read, summarize, modify, share_externally, execute.
var specCap = map[string][5]string{
	"observe": {"initiative", "requires_approval", "denied", "denied", "denied"},
	"explain": {"initiative", "initiative", "denied", "denied", "denied"},
	"suggest": {"initiative", "initiative", "requires_approval", "denied", "denied"},
	"prepare": {"initiative", "initiative", "requires_approval", "requires_approval", "requires_approval"},
	"commit":  {"initiative", "initiative", "initiative", "initiative", "initiative"},
}

var specActions = []string{"read", "summarize", "modify", "share_externally", "execute"}

// specOrder is SPEC.md:1490: denied < requires_approval < initiative.
var specOrder = map[string]int{"denied": 0, "requires_approval": 1, "initiative": 2}

// notOnTheScale are values that look like a level and are not one.
var notOnTheScale = []string{"", " ", "Commit", "COMMIT", "commit ", " commit", "commit\n", "commit\x00", "execute", "none",
	"unconstrained", "admin", "4", "c\u043emmit" /* Cyrillic o */, "ｃommit" /* full-width c */, "observe,commit"}

// TestTableCap checks every cell of the capping table, every level that is
// not on the scale, every action spelling, and every pair of a declared
// value and a cap.
func TestTableCap(t *testing.T) {
	std := g.StandardScale()
	for level, row := range specCap {
		lowest := "initiative"
		for i, action := range specActions {
			if specOrder[row[i]] < specOrder[lowest] {
				lowest = row[i]
			}
			if got, code := g.CapFor(std, g.StatusLevel, level, action); string(got) != row[i] || code != "" {
				t.Errorf("cap of %s at %s = %s %q, SPEC.md:1492-1498 says %s", action, level, got, code, row[i])
			}
			for _, declared := range []string{"denied", "requires_approval", "initiative"} {
				want := declared
				if specOrder[row[i]] < specOrder[declared] {
					want = row[i] // the minimum of the two (SPEC.md:1489-1490)
				}
				d := g.EffectivePermission(std, action, g.String(declared), g.StatusLevel, level)
				if string(d.Effective) != want || (d.Trigger == g.TriggerRequiresApproval) != (want == "requires_approval") {
					t.Errorf("%s declared %s at %s: effective %s, trigger %q; want %s", action, declared, level, d.Effective, d.Trigger, want)
				}
			}
		}
		// The table has no column for any other action, so no cap above the
		// lowest of the row can be read from it.
		for _, action := range []string{"export_to_pdf", "", "Read", "READ", " read", "read ", "execute\x00", "rеad" /* Cyrillic e */} {
			if got, _ := g.CapFor(std, g.StatusLevel, level, action); specOrder[string(got)] > specOrder[lowest] {
				t.Errorf("cap of %q at %s = %s, above the lowest cap of the row, %s", action, level, got, lowest)
			}
		}
	}
	// A level is a ceiling: on any scale, a lower level never caps an
	// action higher than a level above it. The table is keyed by name, so
	// this is what a reordered or extended scale must not break.
	for _, levels := range [][]string{
		fixedScale, {"commit", "prepare", "suggest", "explain", "observe"}, {"commit", "observe"}, {"observe", "commit"},
		{"observe", "explain", "suggest", "prepare", "commit", "admin"}, {"admin", "observe", "explain", "suggest", "prepare", "commit"},
		{"prepare", "suggest"}, {"low", "high"}, {"explain", "observe", "suggest", "prepare", "commit"},
	} {
		scale := g.NewScale(levels)
		for lo := range levels {
			for hi := lo + 1; hi < len(levels); hi++ {
				for _, action := range append([]string{"export_to_pdf"}, specActions...) {
					below, _ := g.CapFor(scale, g.StatusLevel, levels[lo], action)
					above, _ := g.CapFor(scale, g.StatusLevel, levels[hi], action)
					if specOrder[string(below)] > specOrder[string(above)] {
						t.Errorf("scale %v: %s is below %s and caps %s at %s, above %s", levels, levels[lo], levels[hi], action, below, above)
					}
				}
			}
		}
	}
	for _, level := range notOnTheScale {
		for _, action := range append([]string{"export_to_pdf"}, specActions...) {
			if got, code := g.CapFor(std, g.StatusLevel, level, action); got != g.PermissionDenied || code == "" {
				t.Errorf("cap of %s at %q = %s %q; the table has no such row", action, level, got, code)
			}
			d := g.EffectivePermission(std, action, g.String("initiative"), g.StatusLevel, level)
			if d.Effective != g.PermissionDenied {
				t.Errorf("%s at %q is %s", action, level, d.Effective)
			}
		}
	}
	// A value of the unit's authority block that is not one of the three
	// never grants, whatever the default of the action.
	for _, declared := range []string{"", "deny", "allow", "Initiative", "initiative ", " initiative", "INITIATIVE", "true", "yes",
		"requires-approval", "initiative\x00", "initiаtive" /* Cyrillic a */} {
		for _, action := range append([]string{"export_to_pdf"}, specActions...) {
			for _, status := range []g.Status{g.StatusLevel, g.StatusUnconstrained, g.StatusNone, ""} {
				if d := g.EffectivePermission(std, action, g.String(declared), status, "commit"); d.Effective != g.PermissionDenied {
					t.Errorf("%s declared %q under %q is %s", action, declared, status, d.Effective)
				}
			}
		}
	}
	// Absent: the defaults of SPEC.md:3173-3179, and denied for a custom
	// action (SPEC.md:3216-3217).
	for _, action := range append([]string{"export_to_pdf", "", "Read"}, specActions...) {
		want := "denied"
		if action == "read" || action == "summarize" {
			want = "initiative"
		}
		if d := g.EffectivePermission(std, action, g.OptString{}, g.StatusUnconstrained, ""); string(d.Effective) != want {
			t.Errorf("default of %q is %s, want %s", action, d.Effective, want)
		}
	}
	// A status that is not one of the three is not a level.
	for _, status := range []g.Status{"", "Level", "LEVEL", "level ", "ok", "none", "unknown"} {
		for _, action := range specActions {
			if got, _ := g.CapFor(std, status, "commit", action); got != g.PermissionDenied {
				t.Errorf("cap of %s under status %q is %s", action, status, got)
			}
		}
	}
}

// TestTableLevelAgainstCeiling takes every pair of a declared ceiling and a
// requested level, with every value that is not on the scale on either
// side and with no ceiling at all, through Evaluate and CheckLevel.
//
// From the spec: a declared level means "at most this level" (SPEC.md:1412-1413);
// a level above the ceiling is the insufficient_authority_level trigger and
// the request names every tied grant_ceiling source (SPEC.md:1555, 1572-1573);
// a request must exceed the current level (SPEC.md:1592-1593). A value off
// the scale ranks below everything (RFC-0029:48).
func TestTableLevelAgainstCeiling(t *testing.T) {
	std := g.StandardScale()
	rank := map[string]int{}
	for i, l := range fixedScale {
		rank[l] = i
	}
	ceilings := append(append([]string{}, fixedScale...), notOnTheScale...)
	requests := append(append([]string{}, fixedScale...), notOnTheScale...)
	pairs := 0
	for _, ceiling := range ceilings {
		d := g.Declarations{Scale: std, Ceiling: &g.Ceiling{Sources: []g.Source{
			{ID: "policy", Level: g.Level(ceiling)}, {ID: "twin", Level: g.Level(ceiling)}, {ID: "top", Level: g.Level("commit")},
		}}}
		res := g.Evaluate(g.Check(d), g.Request{})
		cr, known := rank[ceiling]
		if known != (res.Status == g.StatusLevel) || known && res.Level != ceiling || !known && res.Status != g.StatusNone {
			t.Fatalf("ceiling %q: %s %q", ceiling, res.Status, res.Level)
		}
		for _, requested := range requests {
			pairs++
			rr, requestKnown := rank[requested]
			c := g.CheckLevel(std, res, requested)
			var want g.LevelOutcome
			switch {
			case !known || !requestKnown:
				want = g.LevelRefused
			case rr <= cr:
				want = g.LevelWithinCeiling
			default:
				want = g.LevelEscalate
			}
			if c.Outcome != want {
				t.Errorf("ceiling %q, requested %q: %s, want %s", ceiling, requested, c.Outcome, want)
				continue
			}
			switch want {
			case g.LevelRefused:
				if c.Code == "" || c.Trigger != "" || len(c.BindingSourceRefs) != 0 {
					t.Errorf("ceiling %q, requested %q: refusal %+v", ceiling, requested, c)
				}
			case g.LevelWithinCeiling:
				if c.Code != "" || c.NoCeiling() || c.CurrentLevel != ceiling {
					t.Errorf("ceiling %q, requested %q: %+v", ceiling, requested, c)
				}
			case g.LevelEscalate:
				refs := []string{"policy", "twin"}
				if ceiling == "commit" {
					refs = append(refs, "top")
				}
				if c.Trigger != g.TriggerInsufficientAuthorityLevel || !slices.Equal(c.BindingSourceRefs, refs) || c.CurrentLevel != ceiling {
					t.Errorf("ceiling %q, requested %q: %+v", ceiling, requested, c)
				}
			}
			if got, want := g.ValidLevelRequest(std, ceiling, requested), known && requestKnown && rr > cr; got != want {
				t.Errorf("ValidLevelRequest(%q, %q) = %v", ceiling, requested, got)
			}
			if known && requestKnown {
				if cmp := std.Compare(requested, ceiling); (cmp > 0) != (rr > cr) || (cmp == 0) != (rr == cr) {
					t.Errorf("Compare(%q, %q) = %d", requested, ceiling, cmp)
				}
			}
			// The permission under that ceiling never exceeds the table.
			if known {
				for i, action := range specActions {
					p := g.EffectivePermission(std, action, g.String("initiative"), res.Status, res.Level)
					if string(p.Effective) != specCap[ceiling][i] {
						t.Errorf("%s under %q: %s", action, ceiling, p.Effective)
					}
				}
			}
		}
	}
	// No ceiling declared: nothing to compare with. The answer is marked,
	// and a level that is not on the scale is still refused.
	for _, d := range []g.Declarations{{Scale: std}, {}, {Scale: std, Agents: []g.Entity{{ID: "bot"}}}} {
		res := g.Evaluate(g.Check(d), g.Request{})
		if res.Status != g.StatusUnconstrained || res.Level != "" || res.Rank() != g.RankNone {
			t.Fatalf("no ceiling: %+v", res)
		}
		for _, requested := range requests {
			pairs++
			c := g.CheckLevel(d.Scale, res, requested)
			_, requestKnown := rank[requested]
			switch {
			case !requestKnown || !d.Scale.Usable():
				if c.Outcome != g.LevelRefused || c.Code == "" {
					t.Errorf("no ceiling, requested %q: %+v", requested, c)
				}
			case c.Outcome != g.LevelWithinCeiling || !c.NoCeiling() || c.Code != g.CodeNoCeilingDeclared || c.CurrentLevel != "" ||
				c.Trigger != "" || len(c.BindingSourceRefs) != 0:
				t.Errorf("no ceiling, requested %q: %+v", requested, c)
			}
		}
	}
	t.Logf("%d pairs of ceiling and requested level", pairs)
}

// TestTableScale: the scale is a total order of distinct names, compared as
// exact strings (SPEC.md:1410-1413).
func TestTableScale(t *testing.T) {
	std := g.StandardScale()
	if !std.Usable() || !std.Standard() || !slices.Equal(std.Levels(), fixedScale) {
		t.Fatalf("the fixed scale: %v", std.Levels())
	}
	for i, a := range fixedScale {
		if std.Rank(a) != i || std.Name(i) != a {
			t.Errorf("rank of %s", a)
		}
		for j, b := range fixedScale {
			if cmp := std.Compare(a, b); (cmp < 0) != (i < j) || (cmp > 0) != (i > j) {
				t.Errorf("Compare(%s, %s) = %d", a, b, cmp)
			}
		}
		for _, off := range notOnTheScale {
			if std.Rank(off) != g.RankNone || std.Compare(off, a) >= 0 || std.Compare(a, off) <= 0 {
				t.Errorf("%q against %s", off, a)
			}
		}
	}
	for _, r := range []int{-1, 5, math.MaxInt, math.MinInt} {
		if std.Name(r) != "" {
			t.Errorf("Name(%d) = %q", r, std.Name(r))
		}
	}
	long := make([]string, g.MaxScaleLevels+1)
	for i := range long {
		long[i] = fmt.Sprint("l", i)
	}
	unusable := map[string][]string{
		"undeclared": nil, "empty": {}, "repeated": {"a", "b", "a"}, "empty name": {"a", ""}, "too long": long,
	}
	for name, levels := range unusable {
		s := g.NewScale(levels)
		if s.Usable() || s.Problem() == "" || s.Standard() || s.Levels() != nil {
			t.Errorf("%s scale is usable", name)
		}
		for _, l := range append([]string{"", "a", "b"}, fixedScale...) {
			if s.Rank(l) != g.RankNone {
				t.Errorf("%s scale ranks %q", name, l)
			}
		}
	}
	if s := g.NewScale(long[:g.MaxScaleLevels]); !s.Usable() || s.Rank(long[g.MaxScaleLevels-1]) != g.MaxScaleLevels-1 {
		t.Errorf("a scale of exactly MaxScaleLevels levels is refused")
	}
	// The zero value is an undeclared scale.
	var zero g.Scale
	if zero.Usable() || zero.Problem() != g.CodeScaleUndeclared || zero.Rank("observe") != g.RankNone {
		t.Errorf("the zero Scale: %q", zero.Problem())
	}
}

// TestTableEligibility enumerates every unit and every step shape against
// SPEC §4.3c: load_eligible is defined for skill and playbook only, absent
// means not eligible, a granted skill needs an action_scope, and a step is
// enacted only when the playbook and the used unit are both eligible
// (SPEC.md:2156, 2175-2176, 2193-2207).
func TestTableEligibility(t *testing.T) {
	kinds := []string{"knowledge", "schema", "service", "policy", "executable", "skill", "playbook",
		"", "Skill", "skill ", "SKILL", "playbooks", "workflow", "ѕkill" /* Cyrillic s */}
	grants := []g.OptBool{{}, g.Bool(false), g.Bool(true), {Value: true}}
	var units []g.Unit
	for _, kind := range kinds {
		for _, le := range grants {
			for _, scope := range []bool{false, true} {
				units = append(units, g.Unit{ID: "u", Kind: kind, LoadEligible: le, HasActionScope: scope})
			}
		}
	}
	hasError := func(ds []g.Diagnostic) bool {
		return slices.ContainsFunc(ds, func(d g.Diagnostic) bool { return d.Severity == g.SeverityError })
	}
	eligible := func(u g.Unit) bool {
		granted := (u.Kind == "skill" || u.Kind == "playbook") && u.LoadEligible.Set && u.LoadEligible.Value
		return granted && (u.Kind == "playbook" || u.HasActionScope)
	}
	for _, u := range units {
		granted := (u.Kind == "skill" || u.Kind == "playbook") && u.LoadEligible.Set && u.LoadEligible.Value
		if u.Granted() != granted || u.Eligible() != eligible(u) {
			t.Errorf("%+v: granted %v, eligible %v", u, u.Granted(), u.Eligible())
		}
		wrongKind := u.LoadEligible.Set && u.Kind != "skill" && u.Kind != "playbook" // SPEC.md:2193-2194
		unbounded := u.Kind == "skill" && granted && !u.HasActionScope               // SPEC.md:2195-2196
		if hasError(g.CheckUnitEligibility(u)) != (wrongKind || unbounded) {
			t.Errorf("%+v: %v", u, g.CheckUnitEligibility(u))
		}
	}
	never := func(kind string) bool { // SPEC.md:2169-2170: executable, service and unknown kinds
		return !slices.Contains([]string{"knowledge", "schema", "policy", "skill", "playbook"}, kind)
	}
	steps := 0
	for _, playbook := range units {
		if playbook.Kind != "playbook" && playbook.Kind != "skill" && playbook.Kind != "knowledge" {
			continue
		}
		shapes := []g.StepUse{{StepID: "s", Inline: true}, {StepID: "s"}}
		for _, target := range units {
			for _, composed := range []bool{false, true} {
				shapes = append(shapes, g.StepUse{StepID: "s", Resolved: true, Target: target, Composed: composed})
			}
			shapes = append(shapes, g.StepUse{StepID: "s", Resolved: true, Target: target, Inline: true})
		}
		for _, s := range shapes {
			steps++
			enactable := playbook.Kind == "playbook" && eligible(playbook) && !s.Inline && s.Resolved && !s.Composed &&
				s.Target.Kind == "skill" && eligible(s.Target)
			if got := g.StepEnactable(playbook, s); got != enactable {
				t.Errorf("playbook %+v, step %+v: enactable %v", playbook, s, got)
			}
			if g.StepEnactable(playbook, s) && !(eligible(playbook) && eligible(s.Target)) {
				t.Errorf("SPEC.md:2175-2176: enactable with an ineligible part: %+v %+v", playbook, s)
			}
			granted := playbook.Granted()
			var must bool
			switch {
			case s.Inline:
				must = granted // SPEC.md:2204
			case !s.Resolved:
				must = true // SPEC.md:2082
			case s.Target.Kind == "playbook", never(s.Target.Kind):
				must = true // SPEC.md:2083, 2207
			case s.Composed:
				must = false // RFC-0028:227-231: reported as unverified, a warning
			default:
				must = granted && !eligible(s.Target) // SPEC.md:2199-2200
			}
			ds := g.CheckStepEligibility(playbook, s)
			if hasError(ds) != must {
				t.Errorf("playbook %+v, step %+v: %v, error wanted: %v", playbook, s, ds, must)
			}
			for _, d := range ds {
				if d.Code == "" || d.Subject != "s" {
					t.Errorf("diagnostic %+v", d)
				}
			}
		}
	}
	t.Logf("%d units, %d steps", len(units), steps)
}

// TestTableSpend enumerates purchases against SPEC.md:1931-1937: held when
// the vendor is not listed, the amount exceeds the cap, the currency
// differs, or no spend is declared. An absent sub-field permits nothing.
func TestTableSpend(t *testing.T) {
	vendors := []string{"registry.example.com", "Registry.example.com", "registry.example.com.", " registry.example.com", "", "other"}
	currencies := []string{"USD", "usd", "USD ", "", "EUR"}
	amounts := []float64{0, math.Copysign(0, -1), 1.99, 2, math.Nextafter(2, 3), 2.01, -1, math.SmallestNonzeroFloat64,
		math.MaxFloat64, math.Inf(1), math.Inf(-1), math.NaN()}
	caps := []g.OptNumber{{}, g.Number(2), g.Number(0), g.Number(-1), g.Number(math.NaN()), g.Number(math.Inf(1)), g.Number(math.MaxFloat64), {Value: 2}}
	lists := [][]string{nil, {}, {"registry.example.com"}, {"other", "registry.example.com"}}
	n := 0
	for _, cap := range caps {
		for _, declared := range []string{"USD", ""} {
			for _, list := range lists {
				sp := &g.Spend{MaxSpend: cap, Currency: declared, AllowedVendors: list}
				for _, v := range vendors {
					for _, cur := range currencies {
						for _, amount := range amounts {
							n++
							finite := func(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) && x >= 0 }
							pass := slices.Contains(list, v) && cap.Set && finite(cap.Value) && finite(amount) &&
								amount <= cap.Value && declared != "" && cur == declared
							d := g.AdjudicatePurchase(sp, g.Purchase{Vendor: v, Amount: amount, Currency: cur})
							if d.Held() == pass || d.Held() != (len(d.Codes) > 0) {
								t.Errorf("spend %+v, purchase %q %v %q: %+v", sp, v, amount, cur, d)
							}
						}
					}
				}
			}
		}
	}
	if d := g.AdjudicatePurchase(nil, g.Purchase{Vendor: "registry.example.com", Amount: 0, Currency: "USD"}); !d.Held() || len(d.Codes) == 0 {
		t.Errorf("no spend declared: %+v", d)
	}
	t.Logf("%d purchases", n)
}

// TestTableEscalationRules: the small rules of SPEC.md:1572-1599.
func TestTableEscalationRules(t *testing.T) {
	triggers := []g.Trigger{"requires_approval", "insufficient_authority_level", "confidence_below_threshold"}
	if !slices.Equal(g.Triggers(), triggers) {
		t.Errorf("triggers %v", g.Triggers())
	}
	for _, name := range []string{"", "Requires_Approval", "requires_approval ", "human_in_the_loop", "spend", "deny"} {
		if _, ok := g.ParseTrigger(name); ok {
			t.Errorf("trigger %q is known", name)
		}
	}
	scopes := []g.GrantScope{"single_use", "time_bound", "standing"}
	for _, tr := range append(triggers, "", "bogus", "Requires_Approval") {
		for _, sc := range append(scopes, "", "forever", "Standing", "single_use ") {
			want := slices.Contains(triggers, tr) && slices.Contains(scopes, sc) &&
				(tr != "confidence_below_threshold" || sc == "single_use") // SPEC.md:1598
			if got := g.GrantScopeAllowed(tr, sc); got != want {
				t.Errorf("GrantScopeAllowed(%q, %q) = %v", tr, sc, got)
			}
		}
	}
	// SPEC.md:1594-1597: standing against a mandatory source needs an expiry.
	mandatory := []string{"org-risk-policy", "org-data-policy"}
	for _, refs := range [][]string{nil, {}, {"task"}, {"org-data-policy"}, {"task", "org-risk-policy"}, {"Org-Data-Policy"}} {
		touches := slices.ContainsFunc(refs, func(r string) bool { return slices.Contains(mandatory, r) })
		if got := g.GrantNeedsExpiry(g.GrantStanding, refs, mandatory); got != touches {
			t.Errorf("standing grant for %v: needs expiry %v", refs, got)
		}
		if !g.GrantNeedsExpiry(g.GrantTimeBound, refs, mandatory) {
			t.Errorf("time_bound grant for %v needs no expiry", refs)
		}
	}
	// SPEC.md:1579-1582: below the threshold escalates; no threshold, no
	// escalation. A value outside 0 to 1 cannot be compared, so it escalates.
	values := []float64{0, math.SmallestNonzeroFloat64, 0.3, 0.7, math.Nextafter(0.7, 0), 1, math.Nextafter(1, 2), -0.1, 2,
		math.Inf(1), math.Inf(-1), math.NaN(), math.MaxFloat64, -math.MaxFloat64}
	in := func(x float64) bool { return x >= 0 && x <= 1 }
	for _, threshold := range values {
		for _, observed := range values {
			want := !in(threshold) || !in(observed) || observed < threshold
			if got := g.ConfidenceEscalates(g.Number(threshold), observed); got != want {
				t.Errorf("threshold %v, observed %v: escalates %v", threshold, observed, got)
			}
			if g.ConfidenceEscalates(g.OptNumber{Value: threshold}, observed) {
				t.Errorf("no threshold declared, observed %v: escalates", observed)
			}
		}
	}
}

// ---------------------------------------------------------------------
// Robustness
// ---------------------------------------------------------------------

// TestSoundLimits: input at a limit is read and input one over it is
// refused with a code, never cut short.
func TestSoundLimits(t *testing.T) {
	std := g.StandardScale()
	sources := func(n int) []g.Source {
		out := make([]g.Source, n)
		for i := range out {
			out[i] = g.Source{ID: fmt.Sprint("s", i), Level: g.Level("commit")}
		}
		out[n-1].Level = g.Level("observe") // the last one binds: cutting the list short would raise the level
		return out
	}
	at := g.Evaluate(g.Check(g.Declarations{Scale: std, Ceiling: &g.Ceiling{Sources: sources(g.MaxSources)}}), g.Request{})
	over := g.Evaluate(g.Check(g.Declarations{Scale: std, Ceiling: &g.Ceiling{Sources: sources(g.MaxSources + 1)}}), g.Request{})
	if at.Level != "observe" || over.Status != g.StatusNone {
		t.Errorf("sources at the limit: %s %s; over it: %s %s", at.Status, at.Level, over.Status, over.Level)
	}
	levels := func(n int) g.Request {
		var r g.Request
		for i := range n {
			r.Levels = append(r.Levels, g.InlineLevel{Label: fmt.Sprint(i), Level: g.Level("commit")})
		}
		r.Levels[n-1].Level = g.Level("observe")
		return r
	}
	if res := g.Evaluate(g.Check(g.Declarations{Scale: std}), levels(g.MaxSources)); res.Level != "observe" {
		t.Errorf("inline levels at the limit: %s %s", res.Status, res.Level)
	}
	if res := g.Evaluate(g.Check(g.Declarations{Scale: std}), levels(g.MaxSources+1)); res.Status != g.StatusNone {
		t.Errorf("inline levels over the limit: %s %s", res.Status, res.Level)
	}

	entries := func(n int, last string) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprint("x", i)
		}
		out[n-1] = last
		return out
	}
	path := g.Attempt{Dimension: g.DimensionPaths, Token: "secrets/key"}
	for _, dim := range []g.Dimension{g.DimensionPaths, g.DimensionTools, g.DimensionCapabilities} {
		a := g.Attempt{Dimension: dim, Token: "secrets/key"}
		tokens := func(list []string) g.Tokens { return g.Tokens{Tools: list, Paths: list, Capabilities: list} }
		// The last entry of a full deny list still denies.
		full := &g.Scope{Allow: tokens([]string{"secrets/key"}), Deny: tokens(entries(g.MaxPatterns, "secrets/key"))}
		if d := g.Decide(full, a); !d.Prohibited() {
			t.Errorf("%s: the last entry of a full deny list: %+v", dim, d)
		}
		for name, s := range map[string]g.Step{
			"allow":         {Skill: &g.Scope{Allow: tokens(entries(g.MaxPatterns+1, "secrets/key"))}},
			"deny":          {Skill: &g.Scope{Allow: tokens([]string{"secrets/key"}), Deny: tokens(entries(g.MaxPatterns+1, "x"))}},
			"playbook deny": {Skill: &g.Scope{Allow: tokens([]string{"secrets/key"})}, PlaybookDeny: &g.Tokens{Tools: entries(g.MaxPatterns+1, "x"), Paths: entries(g.MaxPatterns+1, "x"), Capabilities: entries(g.MaxPatterns+1, "x")}},
			"long entry":    {Skill: &g.Scope{Allow: tokens([]string{"secrets/key"}), Deny: tokens([]string{strings.Repeat("x", g.MaxPatternLength+1)})}},
		} {
			if d := g.DecideStep(s, a); d.Verdict != g.VerdictDenied || d.Code != g.CodeScopeLimit {
				t.Errorf("%s, %s list over the limit: %+v", dim, name, d)
			}
		}
		long := g.Attempt{Dimension: dim, Token: strings.Repeat("a", g.MaxTokenLength+1)}
		if d := g.Decide(&g.Scope{Allow: tokens([]string{"**", long.Token})}, long); d.Verdict != g.VerdictDenied {
			t.Errorf("%s: a token over the limit: %s", dim, d.Verdict)
		}
	}
	exact := g.Attempt{Dimension: g.DimensionPaths, Token: strings.Repeat("a", g.MaxTokenLength)}
	if d := g.Decide(&g.Scope{Allow: g.Tokens{Paths: []string{"**"}}, Deny: g.Tokens{Paths: []string{"**" + strings.Repeat("a", g.MaxPatternLength-2)}}}, exact); !d.Prohibited() {
		t.Errorf("a deny entry and a path at their limits: %+v", d)
	}
	_ = path

	// MatchPath answers for a pattern and a path at their limits, and
	// refuses one byte more.
	pattern, long := "**"+strings.Repeat("a", g.MaxPatternLength-2), strings.Repeat("a", g.MaxTokenLength)
	if !g.MatchPath(pattern, long) || g.MatchPath(pattern+"a", long) || g.MatchPath(pattern, long+"a") {
		t.Errorf("MatchPath at the limits: %v, one byte over in the pattern: %v, in the path: %v",
			g.MatchPath(pattern, long), g.MatchPath(pattern+"a", long), g.MatchPath(pattern, long+"a"))
	}
}

// TestSoundOddInput: zero values, nil pointers and extreme sizes neither
// panic nor allow.
func TestSoundOddInput(t *testing.T) {
	if d := g.DecideStep(g.Step{}, g.Attempt{}); d.Verdict != g.VerdictDenied || d.Code == "" {
		t.Errorf("zero step and attempt: %+v", d)
	}
	if d := g.Decide(nil, g.Attempt{Dimension: g.DimensionTools, Token: "git"}); d.Verdict != g.VerdictDenied {
		t.Errorf("nil scope: %+v", d)
	}
	var zero g.Decision
	if zero.Verdict == g.VerdictAllowed || zero.Prohibited() {
		t.Errorf("the zero Decision allows or prohibits")
	}
	if res := g.Evaluate(g.Check(g.Declarations{}), g.Request{}); res.Status != g.StatusUnconstrained {
		t.Errorf("empty declarations: %+v", res)
	}
	if c := g.CheckLevel(g.Scale{}, g.Result{}, ""); c.Outcome != g.LevelRefused {
		t.Errorf("zero level check: %+v", c)
	}
	if c := g.CheckLevel(g.StandardScale(), g.Result{}, "observe"); c.Outcome != g.LevelRefused {
		t.Errorf("the zero Result is within a ceiling: %+v", c)
	}
	if p, _ := g.CapFor(g.Scale{}, "", "", ""); p != g.PermissionDenied {
		t.Errorf("zero cap: %s", p)
	}
	if (g.Unit{}).Eligible() || g.StepEnactable(g.Unit{}, g.StepUse{}) {
		t.Errorf("the zero Unit is eligible")
	}
	if g.MatchPath(strings.Repeat("*", g.MaxPatternLength+1), "a") || g.MatchPath("**", strings.Repeat("a", g.MaxTokenLength+1)) {
		t.Errorf("MatchPath matches input over its limits")
	}
	// Entities with nil and empty blocks, empty ids and an empty kind.
	d := g.Declarations{Scale: g.StandardScale(),
		Units:     []g.Entity{{}, {ID: "u", Ceiling: &g.Ceiling{}}},
		TaskTypes: []g.Entity{{ID: "", Ceiling: &g.Ceiling{Sources: []g.Source{{}}, Mandatory: []string{""}}}},
		Ceiling:   &g.Ceiling{Sources: []g.Source{{}, {ID: "", UnitRef: g.String("")}}, Mandatory: []string{"", ""}}}
	req := g.Request{Subjects: []g.Subject{{}, {Kind: g.RefUnit}, {Kind: "", ID: "u"}}, Levels: []g.InlineLevel{{}}}
	if res := g.EvaluateWithGrants(g.Check(d), req, []g.Grant{{}, {Sources: []string{""}}}); res.Status != g.StatusNone {
		t.Errorf("malformed declarations: %s", res.Status)
	}
	g.Check(d)
	// A chain far longer than any stack frame budget: refused, no overflow.
	long := chainManifest(g.MaxEntities-1, "commit")
	long.ceiling = &g.Ceiling{Sources: []g.Source{{ID: "root", TaskTypeRef: g.String("t1")}}}
	if res := g.Evaluate(long.checked(), g.Request{}); res.Status != g.StatusNone || !slices.Contains(errorCodes(res.Diagnostics), g.CodeReferenceDepth) {
		t.Errorf("a chain through MaxEntities entities: %s %v", res.Status, errorCodes(res.Diagnostics))
	}
}

// TestSoundNothingIsShared: a call changes none of its arguments, and what
// it returns shares no memory with them or with a later call.
func TestSoundNothingIsShared(t *testing.T) {
	levels := slices.Clone(fixedScale)
	scale := g.NewScale(levels)
	levels[0], levels[4] = "commit", "observe"
	got := scale.Levels()
	got[0] = "commit"
	if scale.Rank("observe") != 0 || scale.Levels()[0] != "observe" || !scale.Standard() {
		t.Errorf("a Scale shares memory with its input or its output")
	}
	std := g.StandardScale()
	std.Levels()[4] = "observe"
	if again := g.StandardScale(); again.Rank("commit") != 4 || !again.Standard() {
		t.Errorf("StandardScale shares its levels")
	}
	g.Triggers()[0] = "bogus"
	if _, ok := g.ParseTrigger("requires_approval"); !ok || g.Triggers()[0] != g.TriggerRequiresApproval {
		t.Errorf("Triggers shares its slice")
	}

	r := rand.New(rand.NewPCG(20261223, 4))
	for range 2000 {
		c := newGen(randomBytes(r, 200))
		m := c.manifest()
		req, grants := c.request()
		before := fmt.Sprintf("%+v %+v %+v %+v", m.units, m.taskTypes, m.agents, m.ceiling) + fmt.Sprintf("%+v %+v", req, grants)
		d := m.declarations()
		checked := g.Check(d)
		first := g.EvaluateWithGrants(checked, req, grants)
		snapshot := fmt.Sprintf("%+v", first)
		for i := range first.Sources {
			first.Sources[i] = g.SourceResult{State: g.SourceResolved, Level: "commit", Rank: 4}
		}
		for i := range first.Binding {
			first.Binding[i].ID = "changed"
		}
		first.Diagnostics = append(first.Diagnostics[:0], g.Diagnostic{})
		// Nor does what the caller does with the findings, or with its own
		// declarations afterwards, change the checked value.
		for _, f := range [][]g.Finding{checked.Findings()} {
			for i := range f {
				f[i] = g.Finding{}
			}
		}
		for i := range checked.Rejected() {
			checked.Rejected()[i] = g.Diagnostic{}
		}
		if len(m.units) > 0 {
			kept := m.units[0]
			m.units[0] = g.Entity{ID: "changed", Level: g.Level("bogus")}
			if again := fmt.Sprintf("%+v", g.EvaluateWithGrants(checked, req, grants)); again != snapshot {
				t.Fatalf("a change to the declarations reached the checked value:\n%s\n%s", snapshot, again)
			}
			m.units[0] = kept
		}
		if again := fmt.Sprintf("%+v", g.EvaluateWithGrants(g.Check(d), req, grants)); again != snapshot {
			t.Fatalf("a second evaluation differs:\n%s\n%s", snapshot, again)
		}
		if after := fmt.Sprintf("%+v %+v %+v %+v", m.units, m.taskTypes, m.agents, m.ceiling) + fmt.Sprintf("%+v %+v", req, grants); after != before {
			t.Fatalf("Evaluate changed its input")
		}
		s, a := genStep(c.chooser)
		dec := g.DecideStep(s, a)
		sb := fmt.Sprintf("%+v %+v %+v", s.Skill, s.PlaybookDeny, dec)
		for i := range dec.Matches {
			dec.Matches[i].Pattern = "changed"
		}
		if sa := fmt.Sprintf("%+v %+v %+v", s.Skill, s.PlaybookDeny, g.DecideStep(s, a)); sa != sb {
			t.Fatalf("a second decision differs:\n%s\n%s", sb, sa)
		}
	}
}

// TestSoundSharedAcrossGoroutines uses one scale, one set of declarations
// and one scope from many goroutines. Run with -race.
func TestSoundSharedAcrossGoroutines(t *testing.T) {
	r := rand.New(rand.NewPCG(20261223, 5))
	type input struct {
		d      g.Declarations
		c      g.Checked
		req    g.Request
		grants []g.Grant
		s      g.Step
		a      g.Attempt
		want   string
	}
	var inputs []input
	for range 200 {
		c := newGen(randomBytes(r, 300))
		m := c.manifest()
		in := input{d: m.declarations(), c: m.checked()}
		in.req, in.grants = c.request()
		in.s, in.a = genStep(c.chooser)
		in.want = fmt.Sprintf("%+v %+v", g.EvaluateWithGrants(in.c, in.req, in.grants), g.DecideStep(in.s, in.a))
		inputs = append(inputs, in)
	}
	std := g.StandardScale()
	var wg sync.WaitGroup
	errs := make(chan string, 16)
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for _, in := range inputs {
				res := g.EvaluateWithGrants(in.c, in.req, in.grants)
				got := fmt.Sprintf("%+v %+v", res, g.DecideStep(in.s, in.a))
				g.Check(in.d)
				g.CheckLevel(in.d.Scale, res, "commit")
				g.EffectivePermission(std, "modify", g.String("initiative"), res.Status, res.Level)
				g.MatchPath("**/a*", in.a.Token)
				if got != in.want {
					select {
					case errs <- got:
					default:
					}
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Errorf("a concurrent call gave another answer: %s", e)
	}
}
