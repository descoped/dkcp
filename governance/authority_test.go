package governance

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
)

var std = StandardScale()

func inline(id, level string) Source { return Source{ID: id, Level: Level(level)} }

func ceiling(sources ...Source) *Ceiling { return &Ceiling{Sources: sources} }

// order maps a result onto one line: none below every level, unconstrained
// above every level.
func order(r Result) int {
	switch r.Status {
	case StatusNone:
		return -1
	case StatusUnconstrained:
		return 1 << 20
	}
	return r.Rank
}

// TestScaleStandard: SPEC.md:1401-1408, lowest first.
func TestScaleStandard(t *testing.T) {
	want := []string{"observe", "explain", "suggest", "prepare", "commit"}
	if !slices.Equal(std.Levels(), want) || !std.Usable() || !std.Standard() || std.Check() != nil {
		t.Fatalf("%v", std.Levels())
	}
	for i, name := range want {
		if std.Rank(name) != i || std.Name(i) != name {
			t.Errorf("%s: rank %d", name, std.Rank(name))
		}
	}
	if std.Compare("observe", "commit") >= 0 || std.Compare("commit", "prepare") <= 0 || std.Compare("suggest", "suggest") != 0 {
		t.Error("Compare")
	}
	if std.Name(-1) != "" || std.Name(5) != "" {
		t.Error("Name outside the scale")
	}
}

// TestScaleUnknownLevelRanksBelowAll: a level that cannot be read never
// outranks one that can.
func TestScaleUnknownLevelRanksBelowAll(t *testing.T) {
	for _, name := range []string{"", "Commit", "commit ", "execute", "0"} {
		if std.Rank(name) != RankNone || std.Compare(name, "observe") >= 0 {
			t.Errorf("%q ranks %d", name, std.Rank(name))
		}
	}
	if std.Compare("nope", "neither") != 0 {
		t.Error("two unknown levels rank equal")
	}
}

// TestScaleUnusable: on a scale that is undeclared or malformed every level
// has RankNone, a standard name included.
func TestScaleUnusable(t *testing.T) {
	long := make([]string, MaxScaleLevels+1)
	for i := range long {
		long[i] = fmt.Sprint("l", i)
	}
	for want, s := range map[Code]Scale{
		CodeScaleUndeclared:     NewScale(nil),
		CodeScaleEmpty:          NewScale([]string{}),
		CodeScaleInvalidLevel:   NewScale([]string{"observe", ""}),
		CodeScaleDuplicateLevel: NewScale([]string{"observe", "commit", "observe"}),
		CodeScaleTooLong:        NewScale(long),
	} {
		if s.Usable() || s.Problem() != want || s.Rank("observe") != RankNone || s.Levels() != nil || s.Standard() {
			t.Errorf("%s: %+v", want, s)
		}
	}
	if (Scale{}).Problem() != CodeScaleUndeclared {
		t.Error("the zero Scale is undeclared")
	}
	if !NewScale(long[1:]).Usable() {
		t.Error("a scale of MaxScaleLevels levels is usable")
	}
}

// TestScaleCheck: what a validator reports about a scale.
func TestScaleCheck(t *testing.T) {
	if d := NewScale(nil).Check(); d != nil {
		t.Errorf("undeclared: %v", d)
	}
	if d := NewScale([]string{"low", "high"}).Check(); len(d) != 1 || d[0].Code != CodeScaleNonStandard || d[0].Severity != SeverityWarning {
		t.Errorf("nonstandard: %v", d)
	}
	if d := NewScale([]string{"commit", "prepare", "suggest", "explain", "observe"}).Check(); len(d) != 1 || d[0].Code != CodeScaleNonStandard {
		t.Errorf("reversed: %v", d)
	}
	if d := NewScale([]string{}).Check(); len(d) != 1 || d[0].Code != CodeScaleEmpty || d[0].Severity != SeverityError {
		t.Errorf("empty: %v", d)
	}
}

// TestScaleIsACopy: the caller's slice and the returned slice are not the
// scale's.
func TestScaleIsACopy(t *testing.T) {
	in := []string{"low", "high"}
	s := NewScale(in)
	in[0] = "high"
	s.Levels()[1] = "low"
	if s.Rank("low") != 0 || s.Rank("high") != 1 || !slices.Equal(s.Levels(), []string{"low", "high"}) {
		t.Error("the scale changed")
	}
}

// TestEvaluateTrace: every source is in the trace with its state.
func TestEvaluateTrace(t *testing.T) {
	d := Declarations{
		Scale:  std,
		Agents: []Entity{{ID: "bot"}},
		Units:  []Entity{{ID: "u", Level: Level("suggest")}},
		Ceiling: ceiling(inline("policy", "prepare"), Source{ID: "agent", AgentRef: "bot"},
			Source{ID: "unit", UnitRef: "u"}, inline("bad", "nope")),
	}
	res := Evaluate(d, Request{Levels: []InlineLevel{{Label: "step"}}})
	want := []SourceResult{
		{Origin: OriginInline, ID: "step", State: SourceNonBinding, Rank: RankNone},
		{Origin: OriginCeiling, ID: "policy", State: SourceResolved, Level: "prepare", Rank: 3},
		{Origin: OriginCeiling, ID: "agent", Ref: Subject{RefAgent, "bot"}, State: SourceNonBinding, Rank: RankNone},
		{Origin: OriginCeiling, ID: "unit", Ref: Subject{RefUnit, "u"}, State: SourceResolved, Level: "suggest", Rank: 2},
		{Origin: OriginCeiling, ID: "bad", State: SourceInvalid, Rank: RankNone, Code: CodeLevelUnknown},
	}
	if !slices.Equal(res.Sources, want) {
		t.Errorf("trace\n got %+v\nwant %+v", res.Sources, want)
	}
	if res.Status != StatusNone || res.Rank != RankNone || res.Level != "" {
		t.Errorf("%+v", res)
	}
}

// TestEvaluateTooManySources: input over MaxSources is refused, not cut.
func TestEvaluateTooManySources(t *testing.T) {
	many := make([]Source, MaxSources+1)
	for i := range many {
		many[i] = inline(fmt.Sprint("s", i), "commit")
	}
	levels := make([]InlineLevel, MaxSources+1)
	ids := slices.Repeat([]string{"x"}, MaxSources+1)
	ok := Declarations{Scale: std, Ceiling: ceiling(inline("p", "commit"))}
	for name, res := range map[string]Result{
		"block":     Evaluate(Declarations{Scale: std, Ceiling: ceiling(many...)}, Request{}),
		"request":   Evaluate(ok, Request{Levels: levels}),
		"grants":    EvaluateWithGrants(ok, Request{}, make([]Grant, MaxSources+1)),
		"mandatory": Evaluate(Declarations{Scale: std, Ceiling: &Ceiling{Sources: many[:1], Mandatory: ids}}, Request{}),
		"nested mandatory": Evaluate(Declarations{Scale: std, Ceiling: ceiling(inline("p", "commit")),
			Agents: []Entity{{ID: "a", Ceiling: &Ceiling{Mandatory: ids}}}}, Request{}),
	} {
		if res.Status != StatusNone || !slices.Contains(diagCodes(res.Diagnostics), CodeTooManySources) {
			t.Errorf("%s: %+v", name, res)
		}
	}
	if res := Evaluate(Declarations{Scale: std, Ceiling: ceiling(many[1:]...)}, Request{}); res.Status != StatusLevel || len(res.Binding) != MaxSources {
		t.Errorf("a block of MaxSources sources: %v", res.Status)
	}
	// A grant that names too many sources is ignored, with a warning.
	res := EvaluateWithGrants(ok, Request{}, []Grant{{Sources: ids, Level: "commit"}})
	if res.Status != StatusLevel || !slices.Contains(diagCodes(res.Diagnostics), CodeTooManySources) {
		t.Errorf("oversized grant: %+v", res)
	}
}

// chain declares task types t0..tn-1, each with a block that references the
// next, and the last with a level.
func chain(n int) Declarations {
	d := Declarations{Scale: std, Ceiling: ceiling(Source{ID: "root", TaskTypeRef: "t0"})}
	for i := range n {
		e := Entity{ID: fmt.Sprint("t", i)}
		if i == n-1 {
			e.Level = Level("observe")
		} else {
			e.Ceiling = ceiling(Source{ID: "next", TaskTypeRef: fmt.Sprint("t", i+1)})
		}
		d.TaskTypes = append(d.TaskTypes, e)
	}
	return d
}

// TestEvaluateLongChain: a chain far over the depth limit is refused, and
// resolving it does not recurse.
func TestEvaluateLongChain(t *testing.T) {
	res := Evaluate(chain(200_000), Request{})
	if res.Status != StatusNone || !slices.Equal(codeSet(diagCodes(res.Diagnostics)), []string{string(CodeReferenceDepth)}) {
		t.Errorf("%v %v", res.Status, res.Diagnostics)
	}
	if res := Evaluate(chain(MaxRefDepth), Request{}); res.Status != StatusLevel || res.Level != "observe" {
		t.Errorf("chain of MaxRefDepth: %+v", res)
	}
	if res := Evaluate(chain(MaxRefDepth+1), Request{}); res.Status != StatusNone {
		t.Errorf("chain of MaxRefDepth+1: %+v", res)
	}
}

// TestEvaluateDepthDoesNotDependOnOrder: an entity is refused for depth by
// the chain below it, whichever source reaches it first.
func TestEvaluateDepthDoesNotDependOnOrder(t *testing.T) {
	d := chain(MaxRefDepth + 1)
	// t1 heads a chain of exactly MaxRefDepth references when cited
	// directly; t0 is one too long.
	direct, long := Source{ID: "direct", TaskTypeRef: "t1"}, Source{ID: "long", TaskTypeRef: "t0"}
	for _, sources := range [][]Source{{direct, long}, {long, direct}} {
		d.Ceiling = ceiling(sources...)
		res := Evaluate(d, Request{})
		if len(res.Binding) != 1 || res.Binding[0].ID != "long" {
			t.Errorf("order %v: binding %v", sources, res.Binding)
		}
	}
}

// TestEvaluateSharedEntitiesResolveOnce: a lattice with an exponential
// number of paths is resolved in time linear in its edges.
func TestEvaluateSharedEntitiesResolveOnce(t *testing.T) {
	const layers, width = MaxRefDepth, 100
	d := Declarations{Scale: std}
	for l := range layers {
		for w := range width {
			e := Entity{ID: fmt.Sprint(l, "-", w)}
			if l == layers-1 {
				e.Level = Level("suggest")
			} else {
				e.Ceiling = &Ceiling{}
				for n := range width {
					e.Ceiling.Sources = append(e.Ceiling.Sources, Source{ID: fmt.Sprint(n), AgentRef: fmt.Sprint(l+1, "-", n)})
				}
			}
			d.Agents = append(d.Agents, e)
		}
	}
	d.Ceiling = ceiling(Source{ID: "root", AgentRef: "0-0"})
	if res := Evaluate(d, Request{}); res.Status != StatusLevel || res.Level != "suggest" {
		t.Errorf("%v %v", res.Status, res.Diagnostics)
	}
}

// randomDeclarations builds a small random manifest and request, with
// errors in it some of the time.
func randomDeclarations(r *rand.Rand) (Declarations, Request) {
	levels := []string{"observe", "explain", "suggest", "prepare", "commit", "bogus"}
	level := func() OptLevel {
		if r.IntN(4) == 0 {
			return OptLevel{}
		}
		return Level(levels[r.IntN(len(levels))])
	}
	ids := []string{"a", "b", "c", "missing"}
	var source func(depth int) Source
	block := func(depth int) *Ceiling {
		if depth > 2 || r.IntN(3) > 0 {
			return nil
		}
		c := &Ceiling{}
		for range r.IntN(3) {
			c.Sources = append(c.Sources, source(depth))
		}
		return c
	}
	source = func(depth int) Source {
		s := Source{ID: fmt.Sprint("s", r.IntN(6))}
		switch r.IntN(5) {
		case 0:
			s.UnitRef = ids[r.IntN(len(ids))]
		case 1:
			s.TaskTypeRef = ids[r.IntN(len(ids))]
		case 2:
			s.AgentRef = ids[r.IntN(len(ids))]
		default:
			s.Level = level()
		}
		return s
	}
	entities := func() []Entity {
		var out []Entity
		for _, id := range ids[:3] {
			out = append(out, Entity{ID: id, Level: level(), Ceiling: block(0)})
		}
		return out
	}
	d := Declarations{Scale: std, Units: entities(), TaskTypes: entities(), Agents: entities()}
	if r.IntN(5) > 0 {
		d.Ceiling = &Ceiling{}
		for range r.IntN(5) {
			d.Ceiling.Sources = append(d.Ceiling.Sources, source(0))
		}
		if r.IntN(4) == 0 {
			d.Ceiling.Mandatory = []string{fmt.Sprint("s", r.IntN(6))}
		}
	}
	var req Request
	for _, k := range []RefKind{RefUnit, RefTaskType, RefAgent} {
		if r.IntN(2) == 0 {
			req.Subjects = append(req.Subjects, Subject{k, ids[r.IntN(len(ids))]})
		}
	}
	if r.IntN(2) == 0 {
		req.Levels = append(req.Levels, InlineLevel{Label: "step", Level: level()})
	}
	return d, req
}

// TestEvaluateInvariants checks, over random manifests, what holds for every
// result: none exactly when an error is reported; the binding sources hold
// the minimum; and no resolved source is below it.
func TestEvaluateInvariants(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	seen := map[Status]int{}
	for range 20_000 {
		d, req := randomDeclarations(r)
		res := Evaluate(d, req)
		seen[res.Status]++
		hasError := slices.ContainsFunc(res.Diagnostics, func(dg Diagnostic) bool { return dg.Severity == SeverityError })
		if hasError != (res.Status == StatusNone) {
			t.Fatalf("status %s with diagnostics %v", res.Status, res.Diagnostics)
		}
		for _, sr := range res.Sources {
			binds := slices.Contains(res.Binding, SourceRef{sr.Origin, sr.ID})
			switch {
			case sr.State != SourceResolved && sr.Rank != RankNone:
				t.Fatalf("unresolved source with a rank: %+v", sr)
			case res.Status == StatusLevel && sr.State == SourceResolved && sr.Rank < res.Rank:
				t.Fatalf("source %+v below the result %s", sr, res.Level)
			case res.Status == StatusLevel && sr.State == SourceResolved && sr.Rank == res.Rank && !binds:
				t.Fatalf("source %+v holds the minimum and is not binding", sr)
			case res.Status == StatusNone && sr.State == SourceInvalid && !binds:
				t.Fatalf("invalid source %+v is not binding", sr)
			case res.Status == StatusUnconstrained && sr.State != SourceNonBinding:
				t.Fatalf("unconstrained with source %+v", sr)
			}
		}
		if res.Status == StatusLevel && (len(res.Binding) == 0 || res.Level != std.Name(res.Rank)) {
			t.Fatalf("level without a binding source: %+v", res)
		}
		if res.Status != StatusLevel && (res.Level != "" || res.Rank != RankNone) {
			t.Fatalf("%s with a level: %+v", res.Status, res)
		}
	}
	for _, s := range []Status{StatusLevel, StatusNone, StatusUnconstrained} {
		if seen[s] < 100 {
			t.Errorf("the generator reached %s %d times", s, seen[s])
		}
	}
}

// TestEvaluateASourceNeverRaises: SPEC.md:1468-1470. Adding a source to the
// grant_ceiling or an inline level never gives a higher result, and the
// order of the sources does not change the level.
//
// One case is outside the rule: a grant_ceiling in which no source binds is
// an error (none), and giving it its first binding source repairs it.
func TestEvaluateASourceNeverRaises(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for range 20_000 {
		d, req := randomDeclarations(r)
		if d.Ceiling == nil {
			continue
		}
		before := Evaluate(d, req)
		if slices.Contains(diagCodes(before.Diagnostics), CodeNoBindingSource) {
			continue
		}

		shuffled := d
		shuffled.Ceiling = &Ceiling{Sources: slices.Clone(d.Ceiling.Sources), Mandatory: d.Ceiling.Mandatory}
		r.Shuffle(len(shuffled.Ceiling.Sources), func(i, j int) {
			s := shuffled.Ceiling.Sources
			s[i], s[j] = s[j], s[i]
		})
		if got := Evaluate(shuffled, req); got.Status != before.Status || got.Level != before.Level {
			t.Fatalf("order changed the result: %s %s, then %s %s", before.Status, before.Level, got.Status, got.Level)
		}

		more := d
		extra := Source{ID: "extra", Level: Level(std.Name(r.IntN(5)))}
		more.Ceiling = &Ceiling{Sources: append(slices.Clone(d.Ceiling.Sources), extra), Mandatory: d.Ceiling.Mandatory}
		if got := Evaluate(more, req); order(got) > order(before) {
			t.Fatalf("a source raised the result from %s %s to %s %s", before.Status, before.Level, got.Status, got.Level)
		}
		moreReq := req
		moreReq.Levels = append(slices.Clone(req.Levels), InlineLevel{Label: "extra", Level: extra.Level})
		if got := Evaluate(d, moreReq); order(got) > order(before) {
			t.Fatalf("an inline level raised the result from %s %s to %s %s", before.Status, before.Level, got.Status, got.Level)
		}
	}
}

// TestEvaluateGrantNeverLowers: a grant leaves the result where it was or
// raises it, and never past the granted level unless it was there already.
func TestEvaluateGrantNeverLowers(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	for range 20_000 {
		d, req := randomDeclarations(r)
		before := Evaluate(d, req)
		g := Grant{Sources: []string{fmt.Sprint("s", r.IntN(6)), fmt.Sprint("s", r.IntN(6))}, Level: std.Name(r.IntN(5))}
		after := EvaluateWithGrants(d, req, []Grant{g})
		switch {
		case before.Status != after.Status:
			t.Fatalf("a grant changed the status from %s to %s", before.Status, after.Status)
		case after.Rank < before.Rank:
			t.Fatalf("a grant lowered %s to %s", before.Level, after.Level)
		case after.Rank > before.Rank && after.Rank > std.Rank(g.Level):
			t.Fatalf("a grant to %s raised %s to %s", g.Level, before.Level, after.Level)
		}
	}
}

// TestCheck: the validator view reports every block, also one no request
// reaches, and the task type the spec's warning is about.
func TestCheck(t *testing.T) {
	d := Declarations{
		Scale: NewScale([]string{"low", "high"}),
		Units: []Entity{{ID: "u", Level: Level("commit")}},
		TaskTypes: []Entity{
			{ID: "a", Ceiling: ceiling(Source{ID: "s", TaskTypeRef: "b"})},
			{ID: "b", Ceiling: ceiling(Source{ID: "s", TaskTypeRef: "a"})},
			{ID: "bare"},
			{ID: "levelled", Level: Level("low")},
		},
		Agents:  []Entity{{ID: "g", Ceiling: ceiling(inline("policy", "high"), inline("policy", "low"))}},
		Ceiling: &Ceiling{Sources: []Source{inline("policy", "high")}, Mandatory: []string{"policy", "risk"}},
	}
	type row struct {
		code    Code
		sev     Severity
		subject string
		entity  Subject
		inBlock bool
	}
	var got []row
	for _, f := range Check(d) {
		got = append(got, row{f.Code, f.Severity, f.Subject, f.Entity, f.InBlock})
	}
	a, b, g := Subject{RefTaskType, "a"}, Subject{RefTaskType, "b"}, Subject{RefAgent, "g"}
	want := []row{
		{CodeScaleNonStandard, SeverityWarning, "", Subject{}, false},
		{CodeMandatoryMissing, SeverityError, "risk", Subject{}, false},
		{CodeLevelUnknown, SeverityError, "u", Subject{RefUnit, "u"}, false},
		{CodeReferenceCycle, SeverityError, "s", a, true},
		{CodeMandatoryMissing, SeverityError, "policy", a, true},
		{CodeMandatoryMissing, SeverityError, "risk", a, true},
		{CodeReferenceCycle, SeverityError, "s", b, true},
		{CodeMandatoryMissing, SeverityError, "policy", b, true},
		{CodeMandatoryMissing, SeverityError, "risk", b, true},
		{CodeCeilingUndeclared, SeverityWarning, "bare", Subject{RefTaskType, "bare"}, false},
		{CodeSourceDuplicate, SeverityWarning, "policy", g, true},
		{CodeMandatoryMissing, SeverityError, "risk", g, true},
	}
	if !slices.Equal(got, want) {
		t.Errorf("Check\n got %v\nwant %v", got, want)
	}
	// No scale, no warning about a task type: the manifest did not opt in.
	if f := Check(Declarations{TaskTypes: []Entity{{ID: "bare"}}}); f != nil {
		t.Errorf("%v", f)
	}
}

// TestMissingMandatory: the ids a block omits, each once.
func TestMissingMandatory(t *testing.T) {
	c := Ceiling{Sources: []Source{inline("a", "observe"), {ID: "b"}}}
	if got := MissingMandatory(c, []string{"a", "x", "b", "y", "x"}); !slices.Equal(got, []string{"x", "y"}) {
		t.Errorf("%v", got)
	}
	if got := MissingMandatory(c, nil); got != nil {
		t.Errorf("%v", got)
	}
}
