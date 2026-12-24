package compose

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/rand"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/validate"
)

// This file is the independent model of the review of this package
// (docs/findings-inbox/compose-review.md). It was written from SPEC §3.11,
// the fields of §3.1 and §4.1 and the entries K1 to K20, on plain maps, and
// shares no code with the package. Where fuzz_test.go models ids and
// depends_on, this model carries whole units: every root default, every
// field that holds a unit id, paths over directories, unknown fields and
// the origin of each unit.

type rvMap = map[string]any

type rvInclude struct {
	target int
	prefix string
}

type rvFile struct {
	name      string
	root      rvMap // root defaults and other root fields
	units     []rvMap
	includes  []rvInclude
	overrides []rvMap
	excludes  []string
	rels      [][3]string
}

type rvWorld []rvFile

// rvUnit is a unit of the model's result.
type rvUnit struct {
	fields rvMap
	// file declares the unit, base is the file its path is relative to and
	// written the path as that file wrote it.
	file, base        int
	declared, written string
	overridden        bool
	// rootVisibility and rootLevel are true while the visibility block and
	// compliance.sensitivity are defaults of the declaring root (K21).
	rootVisibility, rootLevel bool
}

type rvResult struct {
	units   []rvUnit
	rels    [][3]string
	claims  map[string]int
	refused bool
	// wider holds "file/index" of every override that must be reported.
	wider map[string]bool
}

func rvClone(m rvMap) rvMap {
	data, err := json.Marshal(m)
	if err != nil {
		panic(err)
	}
	var out rvMap
	if err := json.Unmarshal(data, &out); err != nil {
		panic(err)
	}
	return out
}

// The fields a unit takes from the root as a whole (§3.1, §3.7, §3.8, §4.4c,
// §4.6a, §4.6c) and field by field (§3.9, §4.22; §3.4 and §3.5 by V10).
var (
	rvWhole  = []string{"language", "license", "indexing", "freshness_policy", "visibility", "authority"}
	rvMerged = []string{"discovery", "temporal", "delegation", "compliance"}
	rvSource = []string{"auth", "payment", "rate_limits"}
)

func rvFill(unit, root any) any {
	u, uok := unit.(rvMap)
	r, rok := root.(rvMap)
	if unit == nil {
		return root
	}
	if !uok || !rok {
		return unit
	}
	out := maps.Clone(u)
	for key, value := range r {
		out[key] = rvFill(out[key], value)
	}
	return out
}

func rvSeal(root, unit rvMap, included bool) rvMap {
	out := rvClone(unit)
	whole := slices.Clone(rvWhole)
	if included {
		whole = append(whole, rvSource...)
	}
	for _, key := range whole {
		if out[key] == nil && root[key] != nil {
			out[key] = root[key]
		}
	}
	for _, key := range rvMerged {
		if v := rvFill(out[key], root[key]); v != nil {
			out[key] = v
		}
	}
	return rvClone(out)
}

// rvPrefix puts a prefix on the id and on every field that names a unit.
func rvPrefix(u rvMap, p string) {
	if p == "" {
		return
	}
	one := func(m rvMap, key string) {
		if s, ok := m[key].(string); ok {
			m[key] = p + ":" + s
		}
	}
	one(u, "id")
	one(u, "supersedes")
	for block, keys := range map[string][]string{
		"temporal": {"superseded_by"}, "discovery": {"contradicted_by"}, "hints": {"summary_unit", "summary_of", "chunk_of"},
	} {
		if m, ok := u[block].(rvMap); ok {
			for _, key := range keys {
				one(m, key)
			}
		}
	}
	if deps, ok := u["depends_on"].([]any); ok {
		for i := range deps {
			deps[i] = p + ":" + deps[i].(string)
		}
	}
	if steps, ok := u["steps"].([]any); ok {
		for _, step := range steps {
			one(step.(rvMap), "uses")
		}
	}
}

var (
	rvAccess      = []string{"public", "authenticated", "restricted"}
	rvSensitivity = []string{"public", "internal", "confidential", "restricted"}
	rvPermission  = []string{"initiative", "requires_approval", "denied"}
)

func rvAt(u rvMap, keys ...string) any {
	var v any = u
	for _, key := range keys {
		m, ok := v.(rvMap)
		if !ok {
			return nil
		}
		v = m[key]
	}
	return v
}

func rvRank(order []string, v any, absent int) int {
	if v == nil {
		return absent
	}
	return slices.Index(order, v.(string))
}

// ceiling is what a sensitivity ceiling is compared with, by the order of
// §4.16: the unit's visibility default; the higher of what the unit states
// and the default of the root; the root's compliance. 9 is unknown.
func (un *rvUnit) ceiling() int {
	visibility := rvRank(rvSensitivity, rvAt(un.fields, "visibility", "default"), 9)
	level := rvRank(rvSensitivity, rvAt(un.fields, "compliance", "sensitivity"), 9)
	if visibility < 9 && !un.rootVisibility {
		return visibility
	}
	var stated []int
	if s := rvRank(rvSensitivity, un.fields["sensitivity"], 9); s < 9 {
		stated = append(stated, s)
	}
	if level < 9 && !un.rootLevel {
		stated = append(stated, level)
	}
	if visibility < 9 {
		stated = append(stated, visibility)
	}
	if len(stated) == 0 {
		return level
	}
	return slices.Max(stated)
}

// rvWider says whether an override that changed before into after must be
// reported by K8 and K23, apart from the ceiling. Only readable values are
// generated.
func rvWider(before, after, override rvMap) bool {
	for _, reader := range rvList(after["audience"]) {
		if !slices.Contains(rvList(before["audience"]), reader) {
			return true
		}
	}
	read := func(kind any) bool { return kind == nil || kind == "knowledge" || kind == "policy" }
	if read(after["kind"]) && !read(before["kind"]) || before["deprecated"] == true && after["deprecated"] != true {
		return true
	}
	if by := rvAt(before, "temporal", "superseded_by"); by != nil && by != rvAt(after, "temporal", "superseded_by") {
		return true
	}
	if stale := []string{"warn", "degrade", "block"}; rvRank(stale, rvAt(after, "freshness_policy", "on_stale"), 0) <
		rvRank(stale, rvAt(before, "freshness_policy", "on_stale"), 0) {
		return true
	}
	if rvRank(rvAccess, after["access"], 0) < rvRank(rvAccess, before["access"], 0) {
		return true
	}
	label := func(u rvMap) int {
		if u["sensitivity"] != nil {
			return rvRank(rvSensitivity, u["sensitivity"], 9)
		}
		return rvRank(rvSensitivity, rvAt(u, "compliance", "sensitivity"), 9)
	}
	if label(after) < label(before) {
		return true
	}
	for action, absent := range map[string]int{"read": 0, "summarize": 0, "modify": 2, "execute": 2, "deploy": 2} {
		if rvRank(rvPermission, rvAt(after, "authority", action), absent) < rvRank(rvPermission, rvAt(before, "authority", action), absent) {
			return true
		}
	}
	number := func(u rvMap, keys ...string) float64 {
		if n, ok := rvAt(u, keys...).(float64); ok {
			return n
		}
		return 1e9
	}
	if number(after, "delegation", "max_depth") > number(before, "delegation", "max_depth") ||
		number(after, "freshness_policy", "max_age_days") > number(before, "freshness_policy", "max_age_days") ||
		(rvAt(before, "delegation", "audit_chain") == true && rvAt(after, "delegation", "audit_chain") != true) ||
		(rvAt(before, "delegation", "human_in_the_loop", "required") == true && rvAt(after, "delegation", "human_in_the_loop", "required") != true) {
		return true
	}
	for _, list := range []string{"regulations", "restrictions"} {
		for _, entry := range rvList(rvAt(before, "compliance", list)) {
			if !slices.Contains(rvList(rvAt(after, "compliance", list)), entry) {
				return true
			}
		}
	}
	from, until := rvAt(before, "temporal", "valid_from"), rvAt(before, "temporal", "valid_until")
	if now := rvAt(after, "temporal", "valid_from"); from != nil && (now == nil || now.(string) < from.(string)) {
		return true
	}
	if now := rvAt(after, "temporal", "valid_until"); until != nil && (now == nil || now.(string) > until.(string)) {
		return true
	}
	if before["indexing"] == nil && after["indexing"] != nil && after["indexing"] != "none" {
		return true
	}
	if before["indexing"] != nil && before["indexing"] != "open" && after["indexing"] != before["indexing"] && after["indexing"] != "none" {
		return true
	}
	if before["not_for_strict"] == true {
		if after["not_for_strict"] != true {
			return true
		}
		for _, entry := range rvList(before["not_for"]) {
			if !slices.Contains(rvList(after["not_for"]), entry) {
				return true
			}
		}
	}
	if override["action_scope"] != nil || override["steps"] != nil {
		return true // a unit without one may do nothing
	}
	for _, key := range []string{"authority_level", "charter", "visibility", "auth", "auth_scope",
		"requires_capabilities", "content_hash", "validated"} {
		if override[key] != nil && before[key] != nil {
			return true
		}
	}
	return false
}

func rvList(v any) []any {
	list, _ := v.([]any)
	return list
}

// compose is the model of the resolution order of SPEC §3.11.
func (w rvWorld) compose(i int, entry bool) rvResult {
	f := &w[i]
	res := rvResult{claims: map[string]int{}, wider: map[string]bool{}}
	drop := func(id string) (gone []rvUnit) {
		var kept []rvUnit
		for _, un := range res.units {
			if un.fields["id"] == id {
				gone = append(gone, un)
			} else {
				kept = append(kept, un)
			}
		}
		res.units = kept
		return gone
	}
	for _, inc := range f.includes {
		child := w.compose(inc.target, false)
		res.refused = res.refused || child.refused
		maps.Copy(res.wider, child.wider)
		claims := child.claims
		if inc.prefix != "" {
			claims = map[string]int{inc.prefix: inc.target}
		}
		for prefix, owner := range claims {
			if held, ok := res.claims[prefix]; ok && held != owner {
				res.refused = true
			}
			res.claims[prefix] = owner
		}
		for _, un := range child.units {
			un.fields = rvClone(un.fields)
			rvPrefix(un.fields, inc.prefix)
			drop(un.fields["id"].(string))
			res.units = append(res.units, un)
		}
		for _, rel := range child.rels {
			if inc.prefix != "" {
				rel[0], rel[1] = inc.prefix+":"+rel[0], inc.prefix+":"+rel[1]
			}
			res.rels = append(res.rels, rel)
		}
	}
	for k, override := range f.overrides {
		for at := range res.units {
			un := &res.units[at]
			if un.fields["id"] != override["id"] {
				continue
			}
			before, ceiling := rvClone(un.fields), un.ceiling()
			for key, value := range rvClone(override) {
				un.fields[key] = value
				if key == "path" {
					un.base, un.written = i, value.(string)
				}
			}
			un.overridden = un.overridden || len(override) > 1
			un.rootVisibility = un.rootVisibility && override["visibility"] == nil
			un.rootLevel = un.rootLevel && override["compliance"] == nil
			if rvWider(before, un.fields, override) || un.ceiling() < ceiling {
				res.wider[fmt.Sprintf("%s#%d", f.name, k)] = true
			}
		}
	}
	replaceable := map[string]bool{}
	for _, id := range f.excludes {
		if len(drop(id)) > 0 {
			replaceable[id] = true
		}
	}
	for _, un := range res.units {
		replaceable[un.fields["id"].(string)] = true
	}
	for _, un := range f.units {
		id := un["id"].(string)
		drop(id)
		if strings.Contains(id, ":") && !replaceable[id] {
			res.refused = true
		}
		res.units = append(res.units, rvUnit{fields: rvSeal(f.root, un, !entry), file: i, base: i, declared: id,
			written: un["path"].(string),

			rootVisibility: un["visibility"] == nil, rootLevel: rvAt(un, "compliance", "sensitivity") == nil})
	}
	res.rels = append(res.rels, f.rels...)
	return res
}

func (w rvWorld) files() map[string]string {
	out := map[string]string{}
	for i := range w {
		f := &w[i]
		m := rvClone(f.root)
		m["project"] = "p"
		m["kcp_version"] = "0.20"
		if len(f.units) > 0 {
			m["units"] = f.units
		}
		comp := rvMap{}
		if len(f.includes) > 0 {
			var list []rvMap
			for _, inc := range f.includes {
				entry := rvMap{"source": rvRelative(path.Dir(f.name), w[inc.target].name)}
				if inc.prefix != "" {
					entry["as"] = inc.prefix
				}
				list = append(list, entry)
			}
			comp["includes"] = list
		}
		if len(f.overrides) > 0 {
			comp["overrides"] = f.overrides
		}
		if len(f.excludes) > 0 {
			var list []rvMap
			for _, id := range f.excludes {
				list = append(list, rvMap{"id": id})
			}
			comp["excludes"] = list
		}
		if len(comp) > 0 {
			m["composition"] = comp
		}
		if len(f.rels) > 0 {
			var list []rvMap
			for _, rel := range f.rels {
				list = append(list, rvMap{"from": rel[0], "to": rel[1], "type": rel[2]})
			}
			m["relationships"] = list
		}
		data, err := json.Marshal(m) // JSON is YAML 1.2
		if err != nil {
			panic(err)
		}
		out[f.name] = string(data)
	}
	return out
}

// rvRelative names a file from a directory. Every name of the model lies at
// most one directory deep.
func rvRelative(dir, name string) string {
	switch {
	case dir == ".":
		return name
	case strings.HasPrefix(name, dir+"/"):
		return strings.TrimPrefix(name, dir+"/")
	}
	return "../" + name
}

// rvRandom draws a world of n files in which a file includes only later
// ones.
func rvRandom(rng *rand.Rand, n int) rvWorld {
	some := func(p int) bool { return rng.Intn(100) < p }
	pick := func(list ...string) string { return list[rng.Intn(len(list))] }
	date := func() string { return fmt.Sprintf("202%d-0%d-01", rng.Intn(9), 1+rng.Intn(9)) }
	ref := func() string { return pick("a", "b", "c", "d", "e", "gone", "p:a", "q:b", "p:q:c", "q:p:a") }
	defaults := func(p int) rvMap {
		m := rvMap{}
		put := func(key string, value func() any) {
			if some(p) {
				m[key] = value()
			}
		}
		put("language", func() any { return pick("en", "no") })
		put("license", func() any { return pick("MIT", "CC0-1.0") })
		put("indexing", func() any { return pick("open", "none", "no-train") })
		put("freshness_policy", func() any {
			d := rvMap{"max_age_days": 1 + rng.Intn(90)}
			if some(50) {
				d["on_stale"] = pick("warn", "degrade", "block")
			}
			return d
		})
		put("visibility", func() any { return rvMap{"default": pick(rvSensitivity...)} })
		put("authority", func() any {
			a := rvMap{}
			for _, action := range []string{"read", "summarize", "modify", "execute", "deploy"} {
				if some(40) {
					a[action] = pick(rvPermission...)
				}
			}
			return a
		})
		put("discovery", func() any {
			d := rvMap{}
			if some(50) {
				d["source"] = pick("manual", "llm_inference")
			}
			if some(50) {
				d["contradicted_by"] = ref()
			}
			return d
		})
		put("temporal", func() any {
			d := rvMap{}
			for _, key := range []string{"valid_from", "valid_until", "recorded_at"} {
				if some(50) {
					d[key] = date()
				}
			}
			if some(30) {
				d["superseded_by"] = ref()
			}
			return d
		})
		put("delegation", func() any {
			d := rvMap{}
			if some(50) {
				d["max_depth"] = rng.Intn(4)
			}
			if some(50) {
				d["audit_chain"] = some(50)
			}
			if some(50) {
				h := rvMap{}
				if some(50) {
					h["required"] = true
				}
				if some(50) {
					h["approval_mechanism"] = pick("uma", "custom")
				}
				d["human_in_the_loop"] = h
			}
			return d
		})
		put("compliance", func() any {
			d := rvMap{}
			if some(50) {
				d["sensitivity"] = pick(rvSensitivity...)
			}
			if some(50) {
				d["regulations"] = []string{pick("GDPR", "HIPAA")}
			}
			if some(50) {
				d["restrictions"] = []string{pick("no_ai_training", "no_cross_border")}
			}
			return d
		})
		put("auth", func() any { return rvMap{"methods": []rvMap{{"type": pick("none", "api_key")}}} })
		put("payment", func() any { return rvMap{"default_tier": pick("free", "premium")} })
		put("rate_limits", func() any { return rvMap{"backoff": pick("linear", "exponential")} })
		return m
	}
	fields := func(p int) rvMap {
		m := defaults(p)
		put := func(key string, value any) {
			if some(p) {
				m[key] = value
			}
		}
		put("path", pick("x.md", "docs/y.md", "./z.md", "s/t/u.md"))
		put("access", pick(rvAccess...))
		put("sensitivity", pick(rvSensitivity...))
		put("depends_on", []string{ref(), ref()})
		put("supersedes", ref())
		put("hints", rvMap{"summary_unit": ref(), "summary_of": ref(), "chunk_of": ref(), "token_estimate": rng.Intn(100)})
		put("steps", []rvMap{{"id": "one", "uses": ref()}, {"id": "two", "action": "do", "depends_on": []string{"one"}}})
		put("not_for", []string{pick("x", "y")})
		put("not_for_strict", some(60))
		put("requires_capabilities", []string{pick("x", "y")})
		put("aliases", []string{pick("one", "two", "three")})
		put("triggers", []string{pick("one", "two", "three")})
		put("auth_scope", pick("r", "w"))
		put("validated", date())
		put("action_scope", rvMap{"tools": []string{pick("git", "sh")}})
		put("x_note", pick("one", "two"))
		put("deprecated", some(50))
		put("audience", []string{pick("agent", "human"), "operator"})
		put("kind", pick("knowledge", "policy", "service", "executable"))
		return m
	}
	names := []string{"knowledge.yaml", "b.yaml", "one/c.yaml", "two/d.yaml", "one/e.yaml"}
	if rng.Intn(2) == 0 {
		names[0] = "one/knowledge.yaml"
	}
	w := make(rvWorld, n)
	for i := range w {
		f := &w[i]
		f.name, f.root = names[i], defaults(35)
		ids := []string{"a", "b", "c", "d", "e"}
		rng.Shuffle(len(ids), func(a, b int) { ids[a], ids[b] = ids[b], ids[a] })
		if some(4) {
			ids[0] = pick("p:a", "q:b")
		}
		for _, id := range ids[:1+rng.Intn(3)] {
			un := fields(25)
			un["id"], un["intent"] = id, fmt.Sprintf("%s in %s", id, f.name)
			if un["path"] == nil {
				un["path"] = "own.md"
			}
			f.units = append(f.units, un)
		}
		for t := i + 1; t < n; t++ {
			for range 1 + rng.Intn(2) {
				if some(45) {
					f.includes = append(f.includes, rvInclude{t, pick("", "", "p", "q")})
				}
			}
		}
		rng.Shuffle(len(f.includes), func(a, b int) { f.includes[a], f.includes[b] = f.includes[b], f.includes[a] })
		if len(f.includes) > 0 {
			for range rng.Intn(4) {
				o := fields(15)
				o["id"] = ref()
				f.overrides = append(f.overrides, o)
			}
			for range rng.Intn(3) {
				f.excludes = append(f.excludes, ref())
			}
		}
		for range rng.Intn(3) {
			f.rels = append(f.rels, [3]string{ref(), ref(), pick("enables", "context")})
		}
	}
	return w
}

// rvGot is a unit of the composed manifest as plain data, with the root of
// the composed manifest applied the way a consumer applies it. The values
// come from the consumer view of the model, not from this package.
func rvGot(m *manifest.Manifest, u *manifest.Unit) rvMap {
	single := manifest.Manifest{Units: manifest.Some([]manifest.Unit{*u})}
	data, err := json.Marshal(single.MapCompact())
	if err != nil {
		panic(err)
	}
	var out rvMap
	if err := json.Unmarshal(data, &out); err != nil {
		panic(err)
	}
	list := rvList(out["units"])
	if len(list) != 1 {
		return nil
	}
	return list[0].(rvMap)
}

// rvPrune removes empty blocks: a root block with no field that the unit
// can take may be written onto the unit as an empty block, which says
// nothing.
func rvPrune(v any) any {
	switch x := v.(type) {
	case rvMap:
		out := rvMap{}
		for key, value := range x {
			if p := rvPrune(value); p != nil {
				out[key] = p
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case []any:
		out := make([]any, 0, len(x))
		for _, value := range x {
			out = append(out, rvPrune(value))
		}
		return out
	}
	return v
}

// rvCompare composes a world and compares it with the model.
func rvCompare(t *testing.T, w rvWorld) (refused, wider int) {
	t.Helper()
	files := w.files()
	res := Compose(bg, newMem(files), w[0].name, Options{})
	checkInvariants(t, res)
	if len(w[0].includes) == 0 {
		return 0, 0
	}
	want := w.compose(0, true)
	if want.refused {
		if res.Manifest != nil {
			t.Fatalf("the model refuses the composition\n%v", files)
		}
		return 1, 0
	}
	if res.Manifest == nil {
		t.Fatalf("the composition failed: %v\n%v", res.Diagnostics, files)
	}
	units := res.Manifest.Units.Value()
	if len(units) != len(want.units) {
		t.Fatalf("units = %v, the model has %d\n%v", ids(res), len(want.units), files)
	}
	dir := path.Dir(w[0].name)
	for i := range units {
		un := want.units[i]
		p := res.Units[i]
		from := path.Dir(w[un.base].name)
		location := path.Join(from, un.written)
		if at, ok := res.Location(i); !ok || at.Name != location || at.Remote {
			t.Fatalf("location of %v = %v, the model has %s\n%v", un.fields["id"], at, location, files)
		}
		if res.Sources[p.Source].ID.Name != w[un.file].name || p.DeclaredID != un.declared || p.Included != (un.file != 0) {
			t.Fatalf("origin of %v = %+v, the model has %+v\n%v", un.fields["id"], p, un, files)
		}
		if (len(p.Overridden) > 0) != un.overridden {
			t.Fatalf("overridden of %v = %v, the model has %v\n%v", un.fields["id"], p.Overridden, un.overridden, files)
		}
		// The path in the result names the same file from the directory of
		// the composing manifest.
		if joined := path.Join(dir, units[i].Path.Value()); joined != location {
			t.Fatalf("path of %v = %q, which is %s; the model has %s\n%v", un.fields["id"], units[i].Path.Value(), joined, location, files)
		}
		got, expected := rvPrune(rvGot(res.Manifest, &units[i])).(rvMap), rvPrune(rvClone(un.fields)).(rvMap)
		delete(got, "path")
		delete(expected, "path")
		ceiling := 9
		if level, known := res.Manifest.SensitivityForCeiling(&units[i]); known {
			ceiling = slices.Index(rvSensitivity, level)
		}
		if ceiling != un.ceiling() {
			t.Fatalf("the ceiling of %v = %d, the model has %d\n%v", un.fields["id"], ceiling, un.ceiling(), files)
		}
		for key, value := range expected {
			if !reflect.DeepEqual(got[key], value) {
				t.Fatalf("%v.%s = %v, the model has %v\n%v", un.fields["id"], key, got[key], value, files)
			}
		}
		for key, value := range got {
			// The consumer view writes the defaults of the specification.
			if expected[key] == nil && !slices.Contains([]string{"kind", "access", "deprecated", "not_for_strict", "load_eligible", "scope"}, key) {
				t.Fatalf("%v.%s = %v, the model has nothing\n%v", un.fields["id"], key, value, files)
			}
		}
	}
	for _, key := range append(slices.Clone(rvWhole), rvMerged...) {
		if field := reflect.ValueOf(res.Manifest.MapCompact()[key]); field.IsValid() {
			t.Fatalf("the composed root still has %s\n%v", key, files)
		}
	}
	var rels [][3]string
	for _, rel := range want.rels {
		if !slices.Contains(rels, rel) {
			rels = append(rels, rel)
		}
	}
	var gotRels [][3]string
	for _, rel := range res.Manifest.Relationships.Value() {
		gotRels = append(gotRels, [3]string{rel.From.Value(), rel.To.Value(), rel.Type.Value()})
	}
	if !slices.Equal(rels, gotRels) {
		t.Fatalf("relationships = %v, the model has %v\n%v", gotRels, rels, files)
	}
	reported := map[string]bool{}
	for _, d := range find(res.Diagnostics, diag.CompositionOverrideWidens) {
		index := strings.TrimSuffix(strings.TrimPrefix(d.Path, "composition.overrides["), "]")
		reported[d.Source+"#"+index] = true
	}
	for at := range want.wider {
		if !reported[at] {
			t.Fatalf("the override %s makes a unit wider and is not reported: %v\n%v", at, res.Diagnostics, files)
		}
	}
	for at := range reported {
		if !want.wider[at] {
			t.Fatalf("the override %s is reported and makes nothing wider: %v\n%v", at, res.Diagnostics, files)
		}
	}
	return 0, len(reported)
}

func TestModelAgreesOnWholeUnits(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	refused, wider, composed := 0, 0, 0
	for range 1500 {
		w := rvRandom(rng, 2+rng.Intn(4))
		r, n := rvCompare(t, w)
		refused, wider = refused+r, wider+n
		composed += 1 - r
	}
	t.Logf("%d composed, %d refused, %d overrides reported as wider", composed, refused, wider)
	if composed < 700 || refused < 100 || wider < 100 {
		t.Errorf("%d composed, %d refused, %d wider: the worlds do not cover the rules", composed, refused, wider)
	}
}

func FuzzModelAgreesOnWholeUnits(f *testing.F) {
	for seed := range int64(20) {
		f.Add(seed, uint8(seed))
	}
	f.Fuzz(func(t *testing.T, seed int64, n uint8) {
		rvCompare(t, rvRandom(rand.New(rand.NewSource(seed)), 2+int(n%4)))
	})
}

// Rule: whether a composition fails depends only on the graph of includes:
// a cycle that can be reached, a chain longer than the limit, or more
// entries than the limit. The order of the entries changes neither the
// verdict nor the set of units when no id is shared.
func TestModelGraphVerdict(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	seen := map[string]int{}
	for range 6000 {
		n := 2 + rng.Intn(6)
		edges := make([][]int, n)
		for i := range edges {
			for range rng.Intn(3) {
				to := rng.Intn(n)
				if rng.Intn(4) > 0 && i+1 < n {
					to = i + 1 + rng.Intn(n-i-1)
				}
				edges[i] = append(edges[i], to)
			}
		}
		limit := 1 + rng.Intn(6)
		build := func(edges [][]int) map[string]string {
			files := map[string]string{}
			for i := range edges {
				var list []string
				for _, to := range edges[i] {
					list = append(list, "source: "+worldName(to))
				}
				head := ""
				if len(list) > 0 {
					head = includes(list...)
				}
				files[worldName(i)] = doc(head, u(fmt.Sprintf("u%d", i)))
			}
			return files
		}
		// longest is the longest chain below i, or -1 on a cycle.
		var longest func(i int, active []int) int
		longest = func(i int, active []int) int {
			if slices.Contains(active, i) {
				return -1
			}
			best := 0
			for _, to := range edges[i] {
				below := longest(to, append(slices.Clone(active), i))
				if below < 0 {
					return -1
				}
				best = max(best, below+1)
			}
			return best
		}
		depth := longest(0, nil)
		opts := Options{Limits: Limits{MaxDepth: limit}}
		res := Compose(bg, newMem(build(edges)), "knowledge.yaml", opts)
		checkInvariants(t, res)
		kind := "composed"
		if depth < 0 {
			kind = "cycle"
		} else if depth > limit {
			kind = "deep"
		}
		seen[kind]++
		if (res.Manifest != nil) != (kind == "composed") {
			t.Fatalf("%s, limit %d, longest %d: %v\n%v", kind, limit, depth, res.Diagnostics, edges)
		}
		if kind == "deep" && !diag.Has(res.Diagnostics, diag.CompositionTooDeep) {
			t.Fatalf("the chain is not reported: %v\n%v", res.Diagnostics, edges)
		}
		if kind == "cycle" && limit >= n && !diag.Has(res.Diagnostics, diag.CompositionCycle) {
			t.Fatalf("the cycle is not reported: %v\n%v", res.Diagnostics, edges)
		}
		for i := range edges {
			slices.Reverse(edges[i])
		}
		back := Compose(bg, newMem(build(edges)), "knowledge.yaml", opts)
		a, b := ids(res), ids(back)
		slices.Sort(a)
		slices.Sort(b)
		if !slices.Equal(a, b) {
			t.Fatalf("the order of the entries changes the units: %v and %v\n%v", a, b, edges)
		}
	}
	if seen["cycle"] < 300 || seen["deep"] < 100 || seen["composed"] < 1000 {
		t.Errorf("the graphs do not cover the rule: %v", seen)
	}
}

// Rule: a composition changes nothing it read. The manifest of every source
// is afterwards what parsing its bytes again gives.
func TestModelSourcesAreNotChanged(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	for range 200 {
		w := rvRandom(rng, 4)
		files := w.files()
		res := Compose(bg, newMem(files), w[0].name, Options{})
		for _, src := range res.Sources {
			again, _ := manifest.Parse([]byte(files[src.ID.Name]), Options{}.Document)
			a, _ := json.Marshal(src.Manifest.MapCompact())
			b, _ := json.Marshal(again.MapCompact())
			if string(a) != string(b) {
				t.Fatalf("the manifest of %s was changed:\n%s\n%s", src.ID.Name, a, b)
			}
		}
	}
}

// Rule: when every file of a composition is sound on its own, so is the
// composed manifest, but for what only the composition can bring about: a
// cycle of superseded_by over two files.
func TestModelSoundPartsGiveASoundWhole(t *testing.T) {
	rng := rand.New(rand.NewSource(4))
	sound, errors := 0, map[diag.Code]int{}
	for range 1500 {
		w := rvRandom(rng, 3)
		for i := range w {
			// References that name no unit are warnings; the fields that the
			// validator ties to a kind are left out.
			for _, un := range append(slices.Clone(w[i].units), w[i].overrides...) {
				for _, key := range []string{"steps", "action_scope"} {
					delete(un, key)
				}
			}
			for _, un := range w[i].units {
				un["scope"], un["audience"] = "global", []string{"agent"}
			}
		}
		files := w.files()
		ok := true
		for i := range w {
			m, ds := manifest.Parse([]byte(files[w[i].name]), Options{}.Document)
			ok = ok && m != nil && !diag.HasErrors(ds) && !diag.HasErrors(validate.Validate(m, validate.Options{QualifiedIDs: true}))
		}
		res := Compose(bg, newMem(files), w[0].name, Options{})
		if !ok || res.Manifest == nil {
			continue
		}
		sound++
		for _, d := range diag.WithSeverity(validate.Validate(res.Manifest, validate.Options{QualifiedIDs: true}), diag.SeverityError) {
			errors[d.Code]++
		}
	}
	delete(errors, diag.TemporalSupersededCycle)
	if sound < 200 || len(errors) > 0 {
		t.Errorf("%d compositions of sound files; errors of the composed manifests: %v", sound, errors)
	}
}

// The tests below hold rules that the package follows and that none of its
// own tests held: a defect planted in each was not seen (finding R16).

// Rule: the height of a manifest is its longest chain, whatever the order
// of its includes. A manifest reached first near the top and again further
// down is judged by it.
func TestModelHeightIsTheLongestChain(t *testing.T) {
	inc := func(sources ...string) string {
		for i := range sources {
			sources[i] = "source: " + sources[i]
		}
		return doc(includes(sources...))
	}
	leaf := doc("", u("leaf"))
	files := map[string]string{
		"knowledge.yaml": inc("x.yaml", "down.yaml"),
		"down.yaml":      inc("x.yaml"),
		"x.yaml":         inc("one.yaml", "leaf.yaml"),
		"one.yaml":       inc("leaf.yaml"),
		"leaf.yaml":      leaf,
	}
	for limit, composes := range map[int]bool{3: false, 4: true} {
		res := run(t, files, Options{Limits: Limits{MaxDepth: limit}})
		if (res.Manifest != nil) != composes {
			t.Errorf("limit %d: composed = %v: %v", limit, res.Manifest != nil, res.Diagnostics)
		}
	}
}

// Rule: the list of overridden fields belongs to one unit of the result,
// also when one manifest is included twice.
func TestModelOverriddenFieldsAreNotShared(t *testing.T) {
	res := ok(t, map[string]string{
		"knowledge.yaml": doc(includes("source: middle.yaml\nas: p", "source: middle.yaml\nas: q") +
			"  overrides:\n    - {id: \"p:a\", language: en}\n    - {id: \"q:a\", license: MIT}\n"),
		"middle.yaml": doc(includes("source: base.yaml") + "  overrides:\n    - {id: a, intent: x}\n    - {id: a, scope: project}\n    - {id: a, format: text}\n"),
		"base.yaml":   doc("", u("a")),
	})
	for id, last := range map[string]string{"p:a": "language", "q:a": "license"} {
		if _, p := unitOf(t, res, id); !slices.Equal(p.Overridden, []string{"intent", "scope", "format", last}) {
			t.Errorf("overridden of %s = %v", id, p.Overridden)
		}
	}
}

// Rule: an override that writes an unknown field keeps the other unknown
// fields of the unit.
func TestModelUnknownFieldsAreKept(t *testing.T) {
	res := ok(t, map[string]string{
		"knowledge.yaml": doc(includes("source: base.yaml") + "  overrides:\n    - {id: a, x_two: new}\n"),
		"base.yaml":      doc("", u("a", "x_one: old", "x_two: old")),
	})
	un, _ := unitOf(t, res, "a")
	if one, two := un.Extra["x_one"], un.Extra["x_two"]; one == nil || one.Text != "old" || two == nil || two.Text != "new" {
		t.Errorf("unknown fields = %v", un.Extra)
	}
}

// Rule: a bound that is a date covers the whole day (SPEC §4.22), and a
// bound that cannot be read is the narrowest there is.
func TestModelBoundsThatMoveOutwards(t *testing.T) {
	for _, tc := range []struct {
		was, now string
		wider    bool
	}{
		{`"2026-01-01T12:00:00Z"`, `"2026-01-01"`, true},
		{`"2026-01-01"`, `"2026-01-01T12:00:00Z"`, false},
		{`[x]`, `"2026-01-01"`, true},
		{`"soon"`, `"2026-01-01"`, true},
	} {
		res := ok(t, map[string]string{
			"knowledge.yaml": doc(includes("source: base.yaml") + "  overrides:\n    - id: a\n      temporal: {valid_until: " + tc.now + "}\n"),
			"base.yaml":      doc("", u("a", "temporal: {valid_until: "+tc.was+"}")),
		})
		if got := diag.Has(res.Diagnostics, diag.CompositionOverrideWidens); got != tc.wider {
			t.Errorf("%s to %s: reported = %v, want %v", tc.was, tc.now, got, tc.wider)
		}
	}
}

// Rule (K7, R3): a requirement that cannot be read binds, and a composing
// manifest whose own list cannot be read keeps nothing.
func TestModelAttestationThatCannotBeRead(t *testing.T) {
	const requires = "trust:\n  agent_requirements:\n    require_attestation: true\n"
	for name, heads := range map[string][2]string{
		"the trust block of the include":      {"", "trust: [x]\n"},
		"the requirements of the include":     {"", "trust:\n  agent_requirements: 5\n"},
		"the providers of the composer":       {requires + "    trusted_providers: 5\n", requires},
		"the providers of the include":        {requires, requires + "    trusted_providers: 5\n"},
		"the attestation URL of the composer": {requires + "    attestation_url: [x]\n", requires},
	} {
		res := run(t, map[string]string{
			"knowledge.yaml": doc(heads[0] + includes("source: base.yaml")),
			"base.yaml":      doc(heads[1], u("a", "access: restricted")),
		})
		if !diag.Has(res.Diagnostics, diag.CompositionAttestationLost) {
			t.Errorf("%s cannot be read and the composition goes on: %v", name, res.Diagnostics)
		}
	}
}
