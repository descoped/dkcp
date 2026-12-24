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
	return r.Rank()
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
		Ceiling: ceiling(inline("policy", "prepare"), Source{ID: "agent", AgentRef: String("bot")},
			Source{ID: "unit", UnitRef: String("u")}, inline("bad", "nope")),
	}
	res := Evaluate(Check(d), Request{Levels: []InlineLevel{{Label: "step"}}})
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
	if res.Status != StatusNone || res.Rank() != RankNone || res.Level != "" {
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
		"block":     Evaluate(Check(Declarations{Scale: std, Ceiling: ceiling(many...)}), Request{}),
		"request":   Evaluate(Check(ok), Request{Levels: levels}),
		"grants":    EvaluateWithGrants(Check(ok), Request{}, make([]Grant, MaxSources+1)),
		"mandatory": Evaluate(Check(Declarations{Scale: std, Ceiling: &Ceiling{Sources: many[:1], Mandatory: ids}}), Request{}),
		"nested mandatory": Evaluate(Check(Declarations{Scale: std, Ceiling: ceiling(inline("p", "commit")),
			Agents: []Entity{{ID: "a", Ceiling: &Ceiling{Mandatory: ids}}}}), Request{}),
	} {
		if res.Status != StatusNone || !slices.Contains(diagCodes(res.Diagnostics), CodeTooManySources) {
			t.Errorf("%s: %+v", name, res)
		}
	}
	if res := Evaluate(Check(Declarations{Scale: std, Ceiling: ceiling(many[1:]...)}), Request{}); res.Status != StatusLevel || len(res.Binding) != MaxSources {
		t.Errorf("a block of MaxSources sources: %v", res.Status)
	}
	// A grant that names too many sources is ignored, with a warning.
	res := EvaluateWithGrants(Check(ok), Request{}, []Grant{{Sources: ids, Level: "commit"}})
	if res.Status != StatusLevel || !slices.Contains(diagCodes(res.Diagnostics), CodeTooManySources) {
		t.Errorf("oversized grant: %+v", res)
	}
}

// chain declares task types t0..tn-1, each with a block that references the
// next, and the last with a level.
func chain(n int) Declarations {
	d := Declarations{Scale: std, Ceiling: ceiling(Source{ID: "root", TaskTypeRef: String("t0")})}
	for i := range n {
		e := Entity{ID: fmt.Sprint("t", i)}
		if i == n-1 {
			e.Level = Level("observe")
		} else {
			e.Ceiling = ceiling(Source{ID: "next", TaskTypeRef: String(fmt.Sprint("t", i+1))})
		}
		d.TaskTypes = append(d.TaskTypes, e)
	}
	return d
}

// Rule: a problem of the root ceiling is in the result once, however many of
// its sources have it.
func TestEvaluateNamesAProblemOnce(t *testing.T) {
	first := Source{ID: "org", Level: OptLevel{Set: true, Name: "no"}}
	repeated := Source{ID: "law", Level: OptLevel{Set: true, Name: "no"}}
	c := Check(Declarations{Scale: NewScale([]string{"observe", "commit"}), Ceiling: &Ceiling{Sources: []Source{first, repeated, repeated, repeated}}})
	r := Evaluate(c, Request{Levels: []InlineLevel{{Label: "org", Level: OptLevel{Set: true, Name: "no"}}}})
	want := []Diagnostic{
		{Code: CodeLevelUnknown, Severity: SeverityError, Subject: "org"},
		{Code: CodeLevelUnknown, Severity: SeverityError, Subject: "law"},
		{Code: CodeSourceDuplicate, Severity: SeverityWarning, Subject: "law"},
	}
	if len(r.Diagnostics) != len(want) {
		t.Errorf("diagnostics %v, want %v in any order", r.Diagnostics, want)
	}
	for _, d := range want {
		if !slices.Contains(r.Diagnostics, d) {
			t.Errorf("diagnostics %v, without %v", r.Diagnostics, d)
		}
	}
}

// TestEvaluateLongChain: a chain far over the depth limit is refused, and
// resolving it does not recurse.
func TestEvaluateLongChain(t *testing.T) {
	res := Evaluate(Check(chain(MaxEntities)), Request{})
	if res.Status != StatusNone || !slices.Equal(codeSet(diagCodes(res.Diagnostics)), []string{string(CodeReferenceDepth)}) {
		t.Errorf("%v %v", res.Status, res.Diagnostics)
	}
	if res := Evaluate(Check(chain(MaxRefDepth)), Request{}); res.Status != StatusLevel || res.Level != "observe" {
		t.Errorf("chain of MaxRefDepth: %+v", res)
	}
	if res := Evaluate(Check(chain(MaxRefDepth+1)), Request{}); res.Status != StatusNone {
		t.Errorf("chain of MaxRefDepth+1: %+v", res)
	}
}

// TestEvaluateDepthDoesNotDependOnOrder: an entity is refused for depth by
// the chain below it, whichever source reaches it first.
func TestEvaluateDepthDoesNotDependOnOrder(t *testing.T) {
	d := chain(MaxRefDepth + 1)
	// t1 heads a chain of exactly MaxRefDepth references when cited
	// directly; t0 is one too long.
	direct, long := Source{ID: "direct", TaskTypeRef: String("t1")}, Source{ID: "long", TaskTypeRef: String("t0")}
	for _, sources := range [][]Source{{direct, long}, {long, direct}} {
		d.Ceiling = ceiling(sources...)
		res := Evaluate(Check(d), Request{})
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
					e.Ceiling.Sources = append(e.Ceiling.Sources, Source{ID: fmt.Sprint(n), AgentRef: String(fmt.Sprint(l+1, "-", n))})
				}
			}
			d.Agents = append(d.Agents, e)
		}
	}
	d.Ceiling = ceiling(Source{ID: "root", AgentRef: String("0-0")})
	if res := Evaluate(Check(d), Request{}); res.Status != StatusLevel || res.Level != "suggest" {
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
	// An error anywhere decides every request, so half of the manifests are
	// built with few: every level on the scale, every reference declared, and
	// blocks on one entity in six. One in ten declares no ceiling at all.
	blocks, bare := 3, r.IntN(10) == 0
	if bare || r.IntN(2) == 0 {
		levels, ids, blocks = levels[:5], ids[:3], 6
	}
	if bare {
		level = func() OptLevel { return OptLevel{} }
	}
	var source func(depth int) Source
	block := func(depth int) *Ceiling {
		if bare || depth > 2 || r.IntN(blocks) > 0 {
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
			s.UnitRef = String(ids[r.IntN(len(ids))])
		case 1:
			s.TaskTypeRef = String(ids[r.IntN(len(ids))])
		case 2:
			s.AgentRef = String(ids[r.IntN(len(ids))])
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
	if !bare && r.IntN(5) > 0 {
		d.Ceiling = &Ceiling{}
		for range 1 + r.IntN(4) {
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
		res := Evaluate(Check(d), req)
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
			case res.Status == StatusLevel && sr.State == SourceResolved && sr.Rank < res.Rank():
				t.Fatalf("source %+v below the result %s", sr, res.Level)
			case res.Status == StatusLevel && sr.State == SourceResolved && sr.Rank == res.Rank() && !binds:
				t.Fatalf("source %+v holds the minimum and is not binding", sr)
			case res.Status == StatusNone && sr.State == SourceInvalid && !binds:
				t.Fatalf("invalid source %+v is not binding", sr)
			case res.Status == StatusUnconstrained && sr.State != SourceNonBinding:
				t.Fatalf("unconstrained with source %+v", sr)
			}
		}
		if res.Status == StatusLevel && (len(res.Binding) == 0 || res.Level != std.Name(res.Rank())) {
			t.Fatalf("level without a binding source: %+v", res)
		}
		if res.Status != StatusLevel && (res.Level != "" || res.Rank() != RankNone) {
			t.Fatalf("%s with a level: %+v", res.Status, res)
		}
	}
	for _, s := range []Status{StatusLevel, StatusNone, StatusUnconstrained} {
		if seen[s] < 100 {
			t.Errorf("the generator reached %s %d times", s, seen[s])
		}
	}
}

// TestEvaluateASourceNeverRaises: SPEC.md:1468-1470. Adding a subject or an
// inline level to a request, or a source to the grant_ceiling, never gives a
// higher result, and the order of the sources does not change the level.
//
// For a request there is no exception. For the grant_ceiling there is one, and
// it is a repair of the manifest: a block in which nothing binds is an error,
// and its first binding source removes the error.
func TestEvaluateASourceNeverRaises(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	noBinding, repaired := 0, 0
	for range 20_000 {
		d, req := randomDeclarations(r)
		if d.Ceiling == nil {
			continue
		}
		c := Check(d)
		before := Evaluate(c, req)

		shuffled := d
		shuffled.Ceiling = &Ceiling{Sources: slices.Clone(d.Ceiling.Sources), Mandatory: d.Ceiling.Mandatory}
		r.Shuffle(len(shuffled.Ceiling.Sources), func(i, j int) {
			s := shuffled.Ceiling.Sources
			s[i], s[j] = s[j], s[i]
		})
		if got := Evaluate(Check(shuffled), req); got.Status != before.Status || got.Level != before.Level {
			t.Fatalf("order changed the result: %s %s, then %s %s", before.Status, before.Level, got.Status, got.Level)
		}

		level := Level(std.Name(r.IntN(5)))
		moreReq := req
		moreReq.Levels = append(slices.Clone(req.Levels), InlineLevel{Label: "extra", Level: level})
		if got := Evaluate(c, moreReq); order(got) > order(before) {
			t.Fatalf("an inline level raised the result from %s %s to %s %s", before.Status, before.Level, got.Status, got.Level)
		}
		moreReq = req
		moreReq.Subjects = append(slices.Clone(req.Subjects), Subject{RefAgent, d.Agents[r.IntN(len(d.Agents))].ID})
		if got := Evaluate(c, moreReq); order(got) > order(before) {
			t.Fatalf("a subject raised the result from %s %s to %s %s", before.Status, before.Level, got.Status, got.Level)
		}

		more := d
		more.Ceiling = &Ceiling{Sources: append(slices.Clone(d.Ceiling.Sources), Source{ID: "extra", Level: level}), Mandatory: d.Ceiling.Mandatory}
		got := Evaluate(Check(more), req)
		rootBindsNothing := slices.Contains(c.Rejected(), Diagnostic{Code: CodeNoBindingSource, Severity: SeverityError})
		if rootBindsNothing {
			noBinding++
		}
		if order(got) > order(before) {
			if !rootBindsNothing {
				t.Fatalf("a source raised the result from %s %s to %s %s", before.Status, before.Level, got.Status, got.Level)
			}
			repaired++
		}
	}
	if noBinding < 100 || repaired == 0 {
		t.Errorf("%d manifests with a root block that binds nothing, %d of them repaired: the walk is too small to mean anything", noBinding, repaired)
	}
}

// TestEvaluateGrantNeverLowers: a grant leaves the result where it was or
// raises it, and never past the granted level unless it was there already.
func TestEvaluateGrantNeverLowers(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	for range 20_000 {
		d, req := randomDeclarations(r)
		before := Evaluate(Check(d), req)
		g := Grant{Sources: []string{fmt.Sprint("s", r.IntN(6)), fmt.Sprint("s", r.IntN(6))}, Level: std.Name(r.IntN(5))}
		after := EvaluateWithGrants(Check(d), req, []Grant{g})
		switch {
		case before.Status != after.Status:
			t.Fatalf("a grant changed the status from %s to %s", before.Status, after.Status)
		case after.Rank() < before.Rank():
			t.Fatalf("a grant lowered %s to %s", before.Level, after.Level)
		case after.Rank() > before.Rank() && after.Rank() > std.Rank(g.Level):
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
			{ID: "a", Ceiling: ceiling(Source{ID: "s", TaskTypeRef: String("b")})},
			{ID: "b", Ceiling: ceiling(Source{ID: "s", TaskTypeRef: String("a")})},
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
	for _, f := range Check(d).Findings() {
		got = append(got, row{f.Code, f.Severity, f.Subject, f.Entity, f.InBlock})
	}
	a, b, g := Subject{RefTaskType, "a"}, Subject{RefTaskType, "b"}, Subject{RefAgent, "g"}
	want := []row{
		{CodeScaleNonStandard, SeverityWarning, "", Subject{}, false},
		{CodeMandatoryMissing, SeverityError, "risk", Subject{}, false},
		{CodeLevelUnknown, SeverityError, "u", Subject{RefUnit, "u"}, false},
		{CodeReferenceCycle, SeverityError, "s", a, true},
		{CodeMandatoryMissing, SeverityError, "policy", a, true},
		{CodeReferenceCycle, SeverityError, "s", b, true},
		{CodeMandatoryMissing, SeverityError, "policy", b, true},
		{CodeCeilingUndeclared, SeverityWarning, "bare", Subject{RefTaskType, "bare"}, false},
		{CodeSourceDuplicate, SeverityWarning, "policy", g, true},
		{CodeMandatoryMissing, SeverityError, "risk", g, true},
	}
	if !slices.Equal(got, want) {
		t.Errorf("Check\n got %v\nwant %v", got, want)
	}
	// No scale, no warning about a task type: the manifest did not opt in.
	if f := Check(Declarations{TaskTypes: []Entity{{ID: "bare"}}}).Findings(); f != nil {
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

// TestCheckReportsWhatNoSourceCites: an id that is declared twice is reported
// whether or not a source names it, once for each repetition, and it is one id
// only within its collection. It rejects the manifest for a task type and an
// agent (SPEC.md:3704). For a unit it is a warning (SPEC.md:3678), and only a
// request or a source that names the id is refused.
func TestCheckReportsWhatNoSourceCites(t *testing.T) {
	for _, kind := range []RefKind{RefUnit, RefTaskType, RefAgent} {
		list := []Entity{{ID: "x", Level: Level("observe")}, {ID: "y", Level: Level("observe")}, {ID: "x", Level: Level("commit")}}
		d := Declarations{Scale: std, Units: []Entity{{ID: "u"}, {ID: "z"}}, Agents: []Entity{{ID: "u"}}}
		switch kind {
		case RefUnit:
			d.Units = list
		case RefTaskType:
			d.TaskTypes = list
		case RefAgent:
			d.Agents = list
		}
		c := Check(d)
		sev, status := SeverityError, StatusNone
		if kind == RefUnit {
			sev, status = SeverityWarning, StatusUnconstrained
		}
		want := Finding{Diagnostic: Diagnostic{Code: CodeReferenceAmbiguous, Severity: sev, Subject: "x"}, Entity: Subject{kind, "x"}}
		if got := c.Findings(); !slices.Equal(got, []Finding{want}) {
			t.Errorf("%s: %+v", kind, got)
		}
		if res := Evaluate(c, Request{}); res.Status != status {
			t.Errorf("%s: a request that names neither: %s %s", kind, res.Status, res.Level)
		}
		if res := Evaluate(c, Request{Subjects: []Subject{{kind, "x"}}}); res.Status != StatusNone {
			t.Errorf("%s: a request that names the id: %s %s", kind, res.Status, res.Level)
		}
	}
}

// TestEvaluateRefusesEveryErrorItDoesNotReach: an error in a part of the
// manifest that the request does not touch gives none, with its code. The
// request alone would be level commit.
func TestEvaluateRefusesEveryErrorItDoesNotReach(t *testing.T) {
	block := func(c *Ceiling) func(d *Declarations) {
		return func(d *Declarations) { d.TaskTypes = append(d.TaskTypes, Entity{ID: "far", Ceiling: c}) }
	}
	many := make([]Source, MaxSources+1)
	for i := range many {
		many[i] = inline(fmt.Sprint("s", i), "commit")
	}
	rows := []struct {
		name   string
		want   Code
		change func(d *Declarations)
	}{
		{"an unknown level", CodeLevelUnknown, func(d *Declarations) { d.Units = append(d.Units, Entity{ID: "far", Level: Level("bogus")}) }},
		{"a repeated id", CodeReferenceAmbiguous, func(d *Declarations) { d.Agents = append(d.Agents, Entity{ID: "bot"}) }},
		{"an unknown reference", CodeReferenceUnknown, block(ceiling(Source{ID: "s", AgentRef: String("nope")}))},
		{"an empty reference", CodeReferenceUnknown, block(ceiling(Source{ID: "s", AgentRef: String("")}))},
		{"a source with nothing", CodeSourceEmpty, block(ceiling(Source{ID: "s"}))},
		{"a source with two fields", CodeSourceAmbiguous, block(ceiling(Source{ID: "s", Level: Level("commit"), AgentRef: String("bot")}))},
		{"a level beside an empty reference", CodeSourceAmbiguous, block(ceiling(Source{ID: "s", Level: Level("commit"), UnitRef: String("")}))},
		{"a cycle", CodeReferenceCycle, block(ceiling(Source{ID: "s", TaskTypeRef: String("far")}))},
		{"a cycle through an entity with an unknown level", CodeReferenceCycle, func(d *Declarations) {
			d.Agents = append(d.Agents, Entity{ID: "far", Level: Level("bogus"), Ceiling: ceiling(Source{ID: "s", AgentRef: String("far")})})
		}},
		{"a chain that is too long", CodeReferenceDepth, func(d *Declarations) { d.TaskTypes = chain(MaxRefDepth + 2).TaskTypes }},
		{"a block that binds nothing", CodeNoBindingSource, block(&Ceiling{})},
		{"a block whose one source sets no ceiling", CodeNoBindingSource, block(ceiling(Source{ID: "s", AgentRef: String("bot")}))},
		{"a block that lacks a mandatory source", CodeMandatoryMissing, func(d *Declarations) {
			d.Ceiling.Mandatory = []string{"policy"}
			block(ceiling(inline("local", "commit")))(d)
		}},
		{"a mandatory source that sets no ceiling", CodeMandatoryNonBinding, func(d *Declarations) {
			d.Ceiling.Mandatory = []string{"policy"}
			block(ceiling(inline("local", "commit"), Source{ID: "policy", AgentRef: String("bot")}))(d)
		}},
		{"a block over MaxSources", CodeTooManySources, block(ceiling(many...))},
	}
	for _, row := range rows {
		d := Declarations{Scale: std, Agents: []Entity{{ID: "bot"}}, Ceiling: ceiling(inline("policy", "commit"))}
		if res := Evaluate(Check(d), Request{}); res.Level != "commit" {
			t.Fatalf("before the change: %+v", res)
		}
		row.change(&d)
		c := Check(d)
		res := Evaluate(c, Request{})
		if res.Status != StatusNone || !slices.Contains(diagCodes(res.Diagnostics), row.want) || !slices.Contains(diagCodes(c.Rejected()), row.want) {
			t.Errorf("%s: %s %q, codes %v, want none with %s", row.name, res.Status, res.Level, diagCodes(res.Diagnostics), row.want)
		}
	}
	// A warning rejects nothing.
	d := Declarations{Scale: NewScale([]string{"low", "high"}), TaskTypes: []Entity{{ID: "bare"}}, Ceiling: ceiling(inline("p", "high"), inline("p", "low"))}
	if c := Check(d); len(c.Findings()) != 3 || len(c.Rejected()) != 0 || Evaluate(c, Request{}).Level != "low" {
		t.Errorf("warnings: %+v", c.Findings())
	}
}

// TestEvaluateGrantRaisesEverySourceWithTheID: two sources may have one id
// (GA-14), and a grant names both. Raising the first alone would leave the
// level where it was.
func TestEvaluateGrantRaisesEverySourceWithTheID(t *testing.T) {
	c := Check(Declarations{Scale: std, Ceiling: ceiling(inline("policy", "suggest"), inline("other", "commit"), inline("policy", "observe"))})
	res := EvaluateWithGrants(c, Request{}, []Grant{{Sources: []string{"policy"}, Level: "prepare"}})
	if res.Level != "prepare" || !slices.Equal(res.Binding, []SourceRef{{OriginCeiling, "policy"}, {OriginCeiling, "policy"}}) {
		t.Errorf("%s %s %v", res.Status, res.Level, res.Binding)
	}
	if !res.Sources[0].Raised || res.Sources[1].Raised || !res.Sources[2].Raised {
		t.Errorf("trace %+v", res.Sources)
	}
}

// TestEvaluateGrantThatRaisesNothingWarns: what a grant names in vain is
// reported, with a root grant_ceiling and without one.
func TestEvaluateGrantThatRaisesNothingWarns(t *testing.T) {
	grants := []Grant{
		{Sources: []string{"nope", "also-nope"}, Level: "commit"}, {Sources: []string{"nope"}, Level: "execute"}, {Level: "commit"},
	}
	warn := func(code Code, subject string) Diagnostic { return Diagnostic{code, SeverityWarning, subject} }
	want := []Diagnostic{warn(CodeGrantUnknownSource, "nope"), warn(CodeGrantUnknownSource, "also-nope"), warn(CodeGrantUnknownLevel, "execute"), warn(CodeGrantNoSource, "")}
	for name, d := range map[string]Declarations{
		"no root grant_ceiling": {Scale: std},
		"with a grant_ceiling":  {Scale: std, Ceiling: ceiling(inline("p", "suggest"))},
	} {
		res := EvaluateWithGrants(Check(d), Request{Levels: []InlineLevel{{Label: "l", Level: Level("observe")}}}, grants)
		if res.Level != "observe" || !slices.Equal(res.Diagnostics, want) {
			t.Errorf("%s: %s %v", name, res.Level, res.Diagnostics)
		}
	}
}

// TestCheckLimits: declarations at a limit are read, and one over it is
// refused once, before anything is resolved.
func TestCheckLimits(t *testing.T) {
	entities := make([]Entity, MaxEntities)
	for i := range entities {
		entities[i] = Entity{ID: fmt.Sprint("e", i), Level: Level("commit")}
	}
	at := Declarations{Scale: std, Units: entities[:MaxEntities-2], TaskTypes: entities[:1], Agents: entities[:1]}
	if c := Check(at); len(c.Findings()) != 0 || Evaluate(c, Request{Subjects: []Subject{{RefAgent, "e0"}}}).Level != "commit" {
		t.Errorf("MaxEntities entities: %d findings", len(c.Findings()))
	}
	over := at
	over.Units = entities[:MaxEntities-1]

	// Every block cites every mandatory id, as far as it can.
	union := func(n int) Declarations {
		d := Declarations{Scale: std}
		var all []Source
		for i := range min(n, MaxSources) {
			all = append(all, inline(fmt.Sprint("m", i), "commit"))
		}
		for i := range n {
			c := &Ceiling{Sources: all, Mandatory: []string{fmt.Sprint("m", i)}}
			d.TaskTypes = append(d.TaskTypes, Entity{ID: fmt.Sprint("t", i), Ceiling: c})
		}
		return d
	}
	if c := Check(union(MaxSources)); len(c.Findings()) != 0 {
		t.Errorf("a union of MaxSources ids: %v", c.Findings()[0])
	}
	for name, row := range map[string]struct {
		d    Declarations
		want Code
	}{
		"entities":      {over, CodeTooManyEntities},
		"mandatory ids": {union(MaxSources + 1), CodeTooManySources},
	} {
		c := Check(row.d)
		want := Diagnostic{Code: row.want, Severity: SeverityError}
		if got := c.Findings(); !slices.Equal(got, []Finding{{Diagnostic: want}}) {
			t.Errorf("%s over the limit: %d findings", name, len(got))
		}
		res := Evaluate(c, Request{Subjects: []Subject{{RefTaskType, "t0"}}})
		if res.Status != StatusNone || !slices.Equal(res.Diagnostics, []Diagnostic{want}) {
			t.Errorf("%s over the limit: %+v", name, res)
		}
	}
}

// TestCheckStaysLinear counts the work of Check, not its time: the steps over
// entities, sources and mandatory ids. Each shape is measured at a size and
// at four times the size, and the count and the number of findings must grow
// with the input, not with the product of two parts of it.
func TestCheckStaysLinear(t *testing.T) {
	names := func(prefix string, n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprint(prefix, i)
		}
		return out
	}
	sources := func(ids []string) []Source {
		var out []Source
		for _, id := range ids {
			out = append(out, inline(id, "commit"))
		}
		return out
	}
	policies := names("policy", MaxSources)
	shapes := map[string]func(n int) Declarations{
		// The mandatory union is as large as it may be and no block has any of
		// it: the shape of finding R2, inside the limits.
		"blocks that lack every mandatory id": func(n int) Declarations {
			d := Declarations{Scale: std, Ceiling: &Ceiling{Sources: sources(policies), Mandatory: policies}}
			for _, id := range names("t", n) {
				d.TaskTypes = append(d.TaskTypes, Entity{ID: id, Ceiling: ceiling(inline("local", "commit"))})
			}
			return d
		},
		"blocks that repeat the mandatory list": func(n int) Declarations {
			d := Declarations{Scale: std}
			for _, id := range names("t", n) {
				d.TaskTypes = append(d.TaskTypes, Entity{ID: id, Ceiling: &Ceiling{Sources: sources(policies[:8]), Mandatory: policies[:8]}})
			}
			return d
		},
		"mandatory sources that set no ceiling": func(n int) Declarations {
			d := Declarations{Scale: std, Agents: []Entity{{ID: "bot"}}, Ceiling: &Ceiling{Sources: sources(policies[:8]), Mandatory: policies[:8]}}
			for _, id := range names("t", n) {
				c := &Ceiling{Sources: sources(policies[:7])}
				c.Sources = append(c.Sources, Source{ID: policies[7], AgentRef: String("bot")})
				d.TaskTypes = append(d.TaskTypes, Entity{ID: id, Ceiling: c})
			}
			return d
		},
		"one chain": func(n int) Declarations { return chain(n) },
		"every entity cites the same hub": func(n int) Declarations {
			d := Declarations{Scale: std, Agents: []Entity{{ID: "hub", Ceiling: ceiling(sources(names("s", 64))...)}}}
			for _, id := range names("t", n) {
				d.TaskTypes = append(d.TaskTypes, Entity{ID: id, Ceiling: ceiling(Source{ID: "hub", AgentRef: String("hub")})})
			}
			return d
		},
		"one cycle": func(n int) Declarations {
			d := chain(n)
			last := &d.TaskTypes[n-1]
			last.Level, last.Ceiling = OptLevel{}, ceiling(Source{ID: "back", TaskTypeRef: String("t0")})
			return d
		},
	}
	size := func(d Declarations) int {
		total := 0
		block := func(c *Ceiling) {
			if c != nil {
				total += 1 + len(c.Sources) + len(c.Mandatory)
			}
		}
		block(d.Ceiling)
		for _, list := range d.collections() {
			for _, e := range list.entities {
				total++
				block(e.Ceiling)
			}
		}
		return total
	}
	for name, shape := range shapes {
		for _, n := range []int{2_000, 8_000} {
			d := shape(n)
			ops, in := 0, size(d)
			c := check(d, &ops)
			if ops > 6*in {
				t.Errorf("%s, n = %d: %d steps for %d things declared", name, n, ops, in)
			}
			if ops < n {
				t.Errorf("%s, n = %d: %d steps; the count sees nothing", name, n, ops)
			}
			if len(c.Findings()) > 2*in {
				t.Errorf("%s, n = %d: %d findings for %d things declared", name, n, len(c.Findings()), in)
			}
		}
	}
}
