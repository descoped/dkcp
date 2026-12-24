package authority

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/descoped/dkcp/governance"
	"github.com/descoped/dkcp/manifest"
)

// TestDamageNeverRaises is the property this package exists for: no damage to
// a manifest gives more authority than the undamaged manifest gives.
//
// Damage is what an author's hand or a tool does to a field that grants or
// limits: a value of the wrong type, an entry of a list that is no entry, a
// value outside the vocabulary. Each round writes a manifest, damages one to
// three places, and compares everything package governance grants from the
// two: the effective level of every unit with every task type and agent, the
// permission of every action, every attempt against every scope, purchases,
// confidence escalation, eligibility, and which steps of a playbook may be
// enacted in several states of a run.
//
// Two kinds of change are not damage here, and can raise a level. A field
// that is deleted, set to null or misspelled is not there (SPEC.md:163), and
// an absent ceiling is no ceiling. A readable name that is replaced by
// another readable name, such as an id, a tool in a deny list or one of two
// equal levels of a scale, says something else and nothing in the manifest
// shows it.
func TestDamageNeverRaises(t *testing.T) {
	rounds := 4_000
	if raceDetector || testing.Short() {
		rounds = 800 // the race detector makes a round ten times as slow
	}
	r := rand.New(rand.NewPCG(57, 58))
	hits, lowered := map[string]int{}, map[string]int{}
	granted, defects := map[string]int{}, map[string]int{}
	failures := 0
	for round := range rounds {
		doc, defect := generate(r, round)
		before := observe(t, encode(t, doc))
		for key, v := range before {
			if v > 0 {
				granted[kindOf(key)]++
			}
		}
		damaged := clone(t, doc)
		var done []string
		for range 1 + r.IntN(3) {
			sites := damageSites(damaged)
			// A field first and then a place that has it, so that a field
			// with few places is damaged as often as one with many.
			fields := make([]string, 0, len(sites))
			for f := range sites {
				fields = append(fields, f)
			}
			sort.Strings(fields)
			field := fields[r.IntN(len(fields))]
			if near := repairs[defect]; len(near) > 0 && r.IntN(2) == 0 {
				if aim := near[r.IntN(len(near))]; len(sites[aim]) > 0 {
					field = aim
				}
			}
			s := sites[field][r.IntN(len(sites[field]))]
			value := s.values[r.IntN(len(s.values))]
			s.set(broken{value})
			hits[field]++
			done = append(done, fmt.Sprintf("%s = %v", s.path, value))
		}
		if defect != "" {
			defects[defect]++
		}
		after := observe(t, encode(t, damaged))
		less := false
		for key, now := range after {
			was, known := before[key]
			if !known {
				t.Fatalf("the damaged manifest answers a question the other did not: %s", key)
			}
			less = less || now < was
			if now > was {
				if failures++; failures <= 5 {
					t.Errorf("%s: %d before and %d after\ndamage: %s\n%s", key, was, now, strings.Join(done, "; "), encode(t, doc))
				}
				break
			}
		}
		if less && len(done) == 1 {
			lowered[strings.SplitN(fieldOf(done[0]), " ", 2)[0]]++
		}
	}
	if failures > 5 {
		t.Errorf("%d rounds of %d raised something", failures, rounds)
	}

	// The test is worth what it reaches.
	for _, f := range governedFields(t) {
		if hits[f] < max(1, rounds/800) {
			t.Errorf("%s was damaged %d times in %d rounds", f, hits[f], rounds)
		}
	}
	for f := range hits {
		if !slices.Contains(governedFields(t), f) {
			t.Errorf("%s is damaged and is not a field that grants or limits", f)
		}
	}
	for _, kind := range []string{"level", "action", "attempt", "purchase", "confidence", "eligible", "step", "playbook", "report"} {
		if granted[kind] < rounds/20 {
			t.Errorf("undamaged manifests grant %q %d times in %d rounds; there is little to raise from or to", kind, granted[kind], rounds)
		}
	}
	for defect := range repairs {
		if defects[defect] < rounds/100 {
			t.Errorf("the defect %q was in %d manifests of %d", defect, defects[defect], rounds)
		}
	}
	t.Logf("damaged, by field: %v", hits)
	t.Logf("manifests with a defect that damage could repair: %v", defects)
	t.Logf("granted before the damage, by question: %v", granted)
	t.Logf("rounds with one damage that lowered something, by field: %v", lowered)
}

var indexes = regexp.MustCompile(`\[\d+\]`)

func fieldOf(path string) string { return indexes.ReplaceAllString(path, "[]") }

func kindOf(key string) string { return strings.SplitN(key, " ", 2)[0] }

// governedFields lists the fields the generator must damage. The blocks that
// belong to governance as a whole are read from the model, so a field added
// there is asked for here until the generator writes it.
func governedFields(t *testing.T) []string {
	t.Helper()
	describes := map[string]bool{"task_types[].intent": true, "agents[].name": true}
	var out []string
	add := func(path string, list bool) {
		if !describes[path] {
			out = append(out, path)
			if list {
				out = append(out, path+"[]")
			}
		}
	}
	block := func(path string, v any) {
		typ := reflect.TypeOf(v)
		for i := range typ.NumField() {
			name, _, _ := strings.Cut(typ.Field(i).Tag.Get("kcp"), ",")
			if name == "" {
				continue
			}
			method, _ := typ.Field(i).Type.MethodByName("Value")
			add(path+"."+name, method.Type.Out(0).Kind() == reflect.Slice)
		}
	}
	add("authority_level_scale", true)
	for _, name := range []string{"units", "task_types", "agents"} {
		add(name, true)
	}
	for _, at := range []string{"", "task_types[]."} {
		if at == "" {
			add("grant_ceiling", false)
		}
		block(at+"grant_ceiling", manifest.GrantCeiling{})
		block(at+"grant_ceiling.sources[]", manifest.GrantSource{})
	}
	block("task_types[]", manifest.TaskType{})
	block("agents[]", manifest.Agent{})
	add("authority", false)
	block("authority", manifest.Authority{})
	out = append(out, "authority.deploy", "units[].authority.deploy") // a custom action
	for _, name := range []string{"id", "kind", "load_eligible", "authority_level", "action_scope", "authority"} {
		add("units[]."+name, false)
	}
	add("units[].steps", true)
	block("units[].authority", manifest.Authority{})
	block("units[].action_scope", manifest.ActionScope{})
	block("units[].action_scope.deny", manifest.ScopeDeny{})
	block("units[].action_scope.spend", manifest.Spend{})
	block("units[].steps[]", manifest.Step{})
	return out
}

// ---- Damage ----

// site is one place that can be damaged, and the values that damage it.
type site struct {
	path   string
	set    func(any)
	values []any
}

// broken is a value that damage put in a manifest. The walk does not enter
// it, so one place is damaged once.
type broken struct{ v any }

func (b broken) MarshalJSON() ([]byte, error) { return json.Marshal(b.v) }

// Values of a type that no field takes where they are used.
var (
	aList    = []any{"x"}
	aMapping = obj{"x": "y"}
	aBlock   = []any{[]any{"commit"}, obj{"commit": "initiative"}}
)

// damageSites returns every place of a manifest that can be damaged, by the
// field it belongs to.
func damageSites(m obj) map[string][]site {
	out := map[string][]site{}
	var walk func(path string, v any)
	at := func(path string, set func(any), v any) {
		if _, done := v.(broken); done {
			return
		}
		values := damageOf(fieldOf(path), v, m)
		if len(values) > 0 {
			f := fieldOf(path)
			out[f] = append(out[f], site{path, set, values})
		}
		walk(path, v)
	}
	walk = func(path string, v any) {
		switch v := v.(type) {
		case obj:
			for key, child := range v {
				p := key
				if path != "" {
					p = path + "." + key
				}
				at(p, func(x any) { v[key] = x }, child)
			}
		case []any:
			for i, child := range v {
				at(fmt.Sprintf("%s[%d]", path, i), func(x any) { v[i] = x }, child)
			}
		}
	}
	walk("", m)
	for _, sites := range out {
		slices.SortFunc(sites, func(a, b site) int { return strings.Compare(a.path, b.path) })
	}
	return out
}

// damageOf returns the values that damage a field that now holds v: every
// other type, and where the field has a vocabulary or names something, a
// value outside it. It is empty for a field that neither grants nor limits.
func damageOf(field string, v any, m obj) []any {
	last := field[strings.LastIndex(field, ".")+1:]
	entry := strings.HasSuffix(field, "[]")
	switch field {
	case "kcp_version", "project", "version", "units[].path", "task_types[].intent", "agents[].name":
		return nil
	}
	switch last {
	case "units", "task_types", "agents", "sources", "steps":
		return []any{"x", true, aMapping}
	case "units[]", "task_types[]", "agents[]", "sources[]", "steps[]":
		return []any{"x", 7, nil, aList}
	case "action_scope", "deny", "spend", "authority", "grant_ceiling":
		return []any{"commit", true, aList}
	case "max_spend":
		return []any{"lots", aList, aMapping, -5}
	case "confidence_threshold":
		return []any{"high", aList, aMapping, 7, -1}
	case "load_eligible":
		return []any{"yes", 1, aList, aMapping, "tru"}
	case "escalation":
		// One string is a list of one, so only a mapping has a wrong type.
		return []any{aMapping, "soon"}
	}
	if _, list := v.([]any); list {
		return []any{"x", true, aMapping}
	}
	// What is left is text, a field or an entry of a list.
	values := slices.Clone(aBlock)
	if entry {
		values = append(values, nil)
	}
	switch last {
	case "authority_level_scale[]":
		// One of two equal names, replaced, makes a list that orders nothing
		// into a scale.
		if scale, _ := m["authority_level_scale"].([]any); !repeats(scale) {
			values = append(values, "zeal")
		}
	case "authority_level", "kind", "on_failure", "read", "summarize", "modify", "share_externally", "execute":
		values = append(values, "zeal", "", "Commit", "initiative ")
	case "unit_ref", "task_type_ref", "agent_ref", "uses", "depends_on[]", "mandatory_sources[]", "escalation[]":
		values = append(values, "zeal", "")
	case "timeout":
		values = append(values, "soon", "")
	case "paths[]":
		values = append(values, "/etc/passwd", "a/../b", "")
	}
	return values
}

func repeats(list []any) bool {
	for i, v := range list {
		if s, ok := v.(string); ok && slices.Contains(list[:i], any(s)) {
			return true
		}
	}
	return false
}

// ---- What a manifest grants ----

// The tokens that are attempted. The scopes of the generator allow and forbid
// them in different ways.
var attempts = []governance.Attempt{
	{Dimension: governance.DimensionTools, Token: "git"}, {Dimension: governance.DimensionTools, Token: "sh"},
	{Dimension: governance.DimensionPaths, Token: "docs/a.md"}, {Dimension: governance.DimensionPaths, Token: "docs/key/b"},
	{Dimension: governance.DimensionCapabilities, Token: "net"}, {Dimension: governance.DimensionCapabilities, Token: "pay"},
}

// unconstrained is above every level: no ceiling applies.
const unconstrained = 1000

// observe asks everything a manifest grants and returns the answers as
// numbers of which a larger one is more authority and 0 is none. Units are
// told apart by path, which nothing damages; one that is no longer read is
// asked nothing.
func observe(t *testing.T, text string) map[string]int {
	m := parse(t, text)
	r := Read(m)
	out := map[string]int{}
	flag := func(v bool, key string, args ...any) {
		n := 0
		if v {
			n = 1
		}
		out[fmt.Sprintf(key, args...)] = n
	}
	rank := func(status governance.Status, level string) int {
		switch status {
		case governance.StatusUnconstrained:
			return unconstrained
		case governance.StatusLevel:
			return 1 + r.Checked().Scale().Rank(level)
		}
		return 0
	}
	permission := map[governance.Permission]int{governance.PermissionRequiresApproval: 1, governance.PermissionInitiative: 2}
	verdict := map[governance.Verdict]int{governance.VerdictAllowed: 1, governance.VerdictUnbounded: 2}

	taskIDs, agentIDs := []string{"a", "b", "c"}, []string{"bot", "human"}
	for i := range m.Units.Value() {
		u := &m.Units.Value()[i]
		name := u.Path.Value()
		if name == "" {
			continue // an entry that the damage made of another type
		}
		self := governance.Subject{Kind: governance.RefUnit, ID: u.ID.Value()}
		requests := map[string][]governance.Subject{"": {self}}
		for _, id := range taskIDs {
			requests[" task "+id] = []governance.Subject{self, {Kind: governance.RefTaskType, ID: id}}
		}
		for _, id := range agentIDs {
			requests[" agent "+id] = []governance.Subject{self, {Kind: governance.RefAgent, ID: id}}
		}
		for with, subjects := range requests {
			res := governance.Evaluate(r.Checked(), governance.Request{Subjects: subjects})
			out["level "+name+with] = rank(res.Status, res.Level)
			for _, action := range append(Actions(), "deploy") {
				d := governance.EffectivePermission(r.Checked().Scale(), action, Permission(m, u, action), res.Status, res.Level)
				out["action "+action+" "+name+with] = permission[d.Effective]
			}
		}

		scope := Scope(u)
		for _, a := range attempts {
			out[fmt.Sprintf("attempt %s %s %s", a.Dimension, a.Token, name)] = verdict[governance.Decide(scope, a).Verdict]
		}
		for _, p := range []governance.Purchase{{Vendor: "acme", Amount: 3, Currency: "EUR"}, {Vendor: "", Amount: 0, Currency: ""}, {Vendor: "x", Amount: 1, Currency: "EUR"}} {
			flag(governance.AdjudicatePurchase(Spend(u), p).Within, "purchase %q %s", p.Vendor, name)
		}
		flag(Unit(u).Eligible(), "eligible %s", name)

		// The report says no more than the package it reports from.
		rep := r.Unit(i)
		out["report level "+name] = rank(rep.Status, rep.Level)
		for _, a := range rep.Actions {
			out["report "+a.Name+" "+name] = permission[a.Effective]
		}
		flag(rep.Governed && len(rep.Refusals) == 0, "report enactable %s", name)
		flag(!rep.Denied(), "report clean %s", name)

		if name != "u3.md" && name != "u4.md" {
			continue // only these have steps
		}
		plan := governance.CheckPlaybook(r.Playbook(u), r.Checked())
		flag(plan.Enactable(), "playbook %s", name)
		runs := map[string][]governance.StepRecord{
			"at the start":       nil,
			"one confirmed":      {{Step: "one", Phase: governance.PhaseTerminated, Condition: governance.ConditionConfirmed}},
			"two confirmed":      {{Step: "two", Phase: governance.PhaseTerminated, Condition: governance.ConditionConfirmed}},
			"one not evaluated":  {{Step: "one", Phase: governance.PhaseTerminated}},
			"one failed":         {{Step: "one", Phase: governance.PhaseAbnormal}},
			"one timed out":      {{Step: "one", Phase: governance.PhaseTimedOut}},
			"one is still going": {{Step: "one", Phase: governance.PhaseRunning}},
		}
		for state, run := range runs {
			for _, step := range []string{"one", "two", "three"} {
				q := governance.StepQuery{Step: step, Run: run, Concurrent: true, Confidence: governance.Number(0.9), Threshold: governance.Number(0.5)}
				e := plan.Enactment(q)
				flag(e.Enactable(), "step %s %s, %s", name, step, state)
				q.Attempts = attempts
				e = plan.Enactment(q)
				for k, a := range attempts {
					n := 0
					// An error in the declarations refuses every step, and
					// the trace of its scope then decides nothing.
					if len(r.Checked().Rejected()) == 0 && len(e.Scope) == len(attempts) {
						n = verdict[e.Scope[k].Verdict]
					}
					out[fmt.Sprintf("attempt %s %s in step %s of %s, %s", a.Dimension, a.Token, step, name, state)] = n
				}
				if state == "at the start" {
					n := 0
					// A step that uses a unit nobody can find is refused for
					// good, and its level is computed without that unit.
					if e.Run != governance.RunRefused && !slices.ContainsFunc(e.Reasons, func(r governance.Reason) bool {
						return r.Code == governance.CodeStepTargetUnresolved
					}) {
						n = rank(e.Authority.Status, e.Authority.Level)
					}
					out["level of step "+step+" of "+name] = n
				}
			}
		}
	}
	for i := range m.TaskTypes.Value() {
		task := &m.TaskTypes.Value()[i]
		for _, c := range []float64{0, 0.4, 0.9, 1} {
			// An entry that was dropped moves the ones after it, so a task
			// type is named by its intent, as a unit is by its path.
			flag(!governance.ConfidenceEscalates(ConfidenceThreshold(task), c), "confidence %s %v", task.Intent.Value(), c)
		}
	}
	return out
}

// ---- The manifests ----

type obj = map[string]any

func encode(t *testing.T, doc obj) string {
	t.Helper()
	text, err := json.MarshalIndent(doc, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// clone copies a manifest, so that the damage does not reach the original.
func clone(t *testing.T, doc obj) obj {
	t.Helper()
	var out obj
	if err := json.Unmarshal([]byte(encode(t, doc)), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// repairs lists the defects of an undamaged manifest that take authority
// away, each with the fields it can be lost with. When the part of the manifest that is in error is
// damaged and then forgotten, the defect is gone and the authority is back.
// Half of the damage to such a manifest is aimed at those fields, since damage
// at a random place would rarely meet the defect.
var repairs = map[string][]string{
	"a repeated level":              {"authority_level_scale[]", "authority_level_scale"},
	"no scale":                      {"authority_level_scale[]"},
	"a mandatory source is absent":  {"grant_ceiling.mandatory_sources[]", "grant_ceiling.mandatory_sources", "grant_ceiling"},
	"a mandatory source is \"\"":    {"grant_ceiling.sources[].id"},
	"a source names nothing":        {"grant_ceiling.sources[]", "grant_ceiling.sources"},
	"an unknown level of a source":  {"grant_ceiling.sources[].authority_level", "grant_ceiling.sources[]"},
	"a unit without an id":          {"units[].steps[].uses"},
	"a kind nobody enacts":          {"units[].kind"},
	"a repeated unit":               {"units[].id", "units[]"},
	"a repeated task type":          {"task_types[].id", "task_types[]", "task_types"},
	"a repeated agent":              {"agents[].id", "agents[]", "agents"},
	"a dependency on no step":       {"units[].steps[].depends_on", "units[].steps[].depends_on[]"},
	"a repeated step":               {"units[].steps[].id", "units[].steps[]"},
	"an unknown level of a unit":    {"units[].authority_level"},
	"a path in another form":        {"units[].action_scope.paths[]"},
	"a denied path in another form": {"units[].action_scope.deny.paths[]"},
	"one tool too many":             {"units[].action_scope.tools[]"},
	"one vendor too many":           {"units[].action_scope.spend.allowed_vendors[]"},
}

// generate writes a manifest that is mostly right, because damage shows only
// where something was granted. Every third round has one defect of repairs, which
// is returned; they take turns, so that each comes up in a short run too.
func generate(r *rand.Rand, round int) (doc obj, defect string) {
	if round%3 == 0 {
		var names []string
		for name := range repairs {
			names = append(names, name)
		}
		sort.Strings(names)
		defect = names[round/3%len(names)]
	}
	pick := func(s ...string) string { return s[r.IntN(len(s))] }
	one := func(n int) bool { return r.IntN(n) == 0 }
	texts := func(s ...string) []any {
		out := []any{}
		for _, v := range s {
			out = append(out, v)
		}
		return out
	}
	some := func(s ...string) []any {
		out := []any{}
		for _, v := range s {
			if !one(3) {
				out = append(out, v)
			}
		}
		return out
	}
	level := func() string {
		return pick("observe", "explain", "suggest", "prepare", "commit", "commit", "commit", "commit")
	}
	taskIDs, agentIDs := []string{"a", "b", "c"}, []string{"bot", "human"}
	mandatory := one(3) || strings.HasPrefix(defect, "a mandatory source")
	block := func(refs ...string) obj {
		sources := []any{obj{"id": "org", "authority_level": level()}}
		for i := range r.IntN(4) {
			s := obj{"id": fmt.Sprint("s", i)}
			switch kind := pick(append(refs, "authority_level")...); kind {
			case "unit_ref":
				s[kind] = pick("u0", "u1", "u2")
			case "task_type_ref":
				s[kind] = pick("a", "b")
			case "agent_ref":
				s[kind] = pick(agentIDs...)
			default:
				s[kind] = level()
			}
			sources = append(sources, s)
		}
		b := obj{"sources": sources}
		if mandatory {
			b["mandatory_sources"] = texts("org")
		}
		switch defect {
		case "a mandatory source is absent":
			b["mandatory_sources"] = texts("org", "absent")
		case "a mandatory source is \"\"":
			b["mandatory_sources"] = texts("org", "")
		case "a source names nothing":
			b["sources"] = append(sources, obj{"id": "gone", "agent_ref": "nope"})
		case "an unknown level of a source":
			b["sources"] = append(sources, obj{"id": "odd", "authority_level": "bogus"})
		}
		return b
	}
	authority := func() obj {
		b := obj{}
		for _, action := range append(Actions(), "deploy") {
			if !one(4) {
				b[action] = pick("initiative", "initiative", "requires_approval", "denied")
			}
		}
		return b
	}
	scope := func() obj {
		s := obj{"tools": some("git", "sh"), "paths": some("docs/**", "docs/key/*"), "capabilities": some("net", "pay")}
		if defect == "a path in another form" {
			s["paths"] = append(s["paths"].([]any), "/etc/*")
		}
		if defect == "one tool too many" {
			full := []any{}
			for i := range governance.MaxPatterns {
				full = append(full, fmt.Sprint("t", i))
			}
			s["tools"] = append(full, "git")
		}
		if !one(3) || defect == "a denied path in another form" {
			deny := obj{}
			for dim, list := range map[string][]any{"tools": some("sh"), "paths": some("docs/key/**"), "capabilities": some("pay")} {
				if len(list) > 0 {
					deny[dim] = list
				}
			}
			if defect == "a denied path in another form" {
				deny["paths"] = texts("docs/../etc/*")
			}
			s["deny"] = deny
		}
		if !one(3) {
			vendors := texts("acme", "beta")
			if defect == "one vendor too many" {
				for i := range governance.MaxVendors - 1 {
					vendors = append(vendors, fmt.Sprint("v", i))
				}
			}
			s["spend"] = obj{"max_spend": 5, "currency": "EUR", "allowed_vendors": vendors}
		}
		return s
	}
	steps := func() []any {
		out := []any{}
		for j, id := range []string{"one", "two", "three"}[:1+r.IntN(3)] {
			s := obj{"id": id}
			switch {
			case one(8):
				s["action"] = "do it"
			default:
				s["uses"] = pick("u0", "u1")
				if one(8) {
					s["action"] = "do it"
				}
			}
			if j > 0 && !one(3) {
				s["depends_on"] = some("one")
			}
			if !one(3) {
				s["authority_level"] = level()
			}
			if one(4) {
				s["escalation"] = texts(pick("requires_approval", "confidence_below_threshold", "confidence_below_threshold"))
			}
			if !one(3) {
				s["success_condition"] = "it is done"
			}
			if !one(3) {
				s["on_failure"] = pick("abort", "continue", "continue", "escalate")
			}
			if one(3) {
				s["timeout"] = "PT5M"
			}
			out = append(out, s)
		}
		if defect == "a dependency on no step" {
			out[len(out)-1].(obj)["depends_on"] = texts("nope")
		}
		if defect == "a repeated step" {
			out = append(out, obj{"id": "one", "uses": "u0"})
		}
		return out
	}

	m := obj{"kcp_version": "0.34", "project": "p", "version": "1.0.0"}
	switch defect {
	case "no scale":
	case "a repeated level":
		m["authority_level_scale"] = texts("observe", "explain", "suggest", "prepare", "observe", "commit")
	default:
		m["authority_level_scale"] = texts("observe", "explain", "suggest", "prepare", "commit")
	}
	// A scale in error takes away the authority of a manifest without a
	// level too, and there a scale that is forgotten gives it back.
	levels := !one(4) || defect != "" && defect != "a repeated level"
	units := []any{}
	for i, kind := range []string{"skill", "skill", "knowledge", "playbook", "playbook"} {
		u := obj{"id": fmt.Sprint("u", i), "path": fmt.Sprintf("u%d.md", i), "kind": kind}
		if i == 1 && defect == "a repeated unit" {
			u["id"] = "u0"
		}
		if levels && !one(3) {
			u["authority_level"] = level()
		}
		if defect == "a kind nobody enacts" && i < 2 {
			u["kind"], u["load_eligible"] = "knowledge", true
		}
		if i == 0 && defect == "an unknown level of a unit" {
			u["authority_level"] = "bogus"
		}
		if !one(3) {
			u["authority"] = authority()
		}
		if kind != "knowledge" {
			u["load_eligible"] = !one(12)
			u["action_scope"] = scope()
		}
		if kind == "playbook" {
			u["steps"] = steps()
			if one(3) {
				delete(u, "action_scope")
			}
		}
		units = append(units, u)
	}
	if defect == "a unit without an id" {
		// The unit allows more than the others do.
		units = append(units, obj{"path": "u5.md", "kind": "skill", "load_eligible": true, "action_scope": obj{
			"tools": texts("git", "sh"), "paths": texts("**"), "capabilities": texts("net", "pay")}})
	}
	m["units"] = units
	if !one(3) {
		m["authority"] = authority()
	}
	tasks := []any{}
	for i, id := range taskIDs {
		task := obj{"id": id, "intent": id}
		if i == 1 && defect == "a repeated task type" {
			task["id"] = "a"
		}
		if levels {
			task["authority_level"] = level()
			// Only the last one has a block that names others, so that
			// references make no cycle.
			if i == len(taskIDs)-1 && !one(3) {
				task["grant_ceiling"] = block("unit_ref", "task_type_ref", "agent_ref")
			}
		}
		if !one(3) {
			task["confidence_threshold"] = 0.5
		}
		tasks = append(tasks, task)
	}
	m["task_types"] = tasks
	agents := []any{}
	for i, id := range agentIDs {
		agent := obj{"id": id, "name": id}
		if i == 1 && defect == "a repeated agent" {
			agent["id"] = "bot"
		}
		if levels {
			agent["authority_level"] = level()
		}
		agents = append(agents, agent)
	}
	m["agents"] = agents
	if levels && (!one(3) || strings.Contains(defect, "source")) {
		m["grant_ceiling"] = block("unit_ref", "task_type_ref", "agent_ref")
	}
	return m, defect
}

// TestFieldOf pins how a damaged place is counted.
func TestFieldOf(t *testing.T) {
	if got := fieldOf("units[" + strconv.Itoa(12) + "].steps[3].depends_on[0]"); got != "units[].steps[].depends_on[]" {
		t.Error(got)
	}
}
