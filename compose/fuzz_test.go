package compose

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
)

// The model below is a second, much simpler statement of the resolution
// order, on lists of ids and references only. It shares no code with the
// package: no maps, no tombstones, no cache. The fuzz target and the random
// test build small worlds of manifests that include each other and compare
// the two. The model also knows where every reference was written, which the
// test of the namespaces uses (namespace_test.go).

const worldFiles = 4

var (
	worldIDs = []string{"a", "b", "c", "d"}
	// Ids that only a replacement of an included unit may have.
	worldQualified = []string{"p:a", "q:b"}
	worldPrefixes  = []string{"", "p", "q"}
	// Targets of overrides and excludes: plain and prefixed ids, also at
	// two levels. References name the same ids.
	worldTargets = []string{"a", "b", "c", "d", "p:a", "p:b", "q:a", "q:c", "p:q:a", "q:p:b", "p:p:a"}
)

type worldInclude struct {
	target int
	prefix string
}

type worldUnit struct {
	id   string
	refs []string // depends_on
}

type worldOverride struct {
	id  string
	ref string // depends_on, when not empty
}

type worldFile struct {
	units     []worldUnit
	includes  []worldInclude
	overrides []worldOverride
	excludes  []string
	rels      [][2]string
}

type world [worldFiles]worldFile

func worldName(i int) string {
	if i == 0 {
		return "knowledge.yaml"
	}
	return fmt.Sprintf("f%d.yaml", i)
}

// decodeWorld reads a world from fuzz input. Missing bytes read as zero.
func decodeWorld(data []byte) world {
	next := func(n int) int {
		if len(data) == 0 {
			return 0
		}
		b := int(data[0])
		data = data[1:]
		return b % n
	}
	target := func() string { return worldTargets[next(len(worldTargets))] }
	var w world
	for i := range w {
		f := &w[i]
		for range next(4) {
			var un worldUnit
			// One declared id in twelve is a qualified one.
			if at := next(24); at < 2 {
				un.id = worldQualified[at]
			} else {
				un.id = worldIDs[at%len(worldIDs)]
			}
			for range next(3) {
				un.refs = append(un.refs, target())
			}
			f.units = append(f.units, un)
		}
		for range next(4) {
			f.includes = append(f.includes, worldInclude{target: next(worldFiles), prefix: worldPrefixes[next(len(worldPrefixes))]})
		}
		for range next(3) {
			o := worldOverride{id: target()}
			if next(2) == 1 {
				o.ref = target()
			}
			f.overrides = append(f.overrides, o)
		}
		for range next(3) {
			f.excludes = append(f.excludes, target())
		}
		for range next(2) {
			f.rels = append(f.rels, [2]string{target(), target()})
		}
	}
	return w
}

// randomWorld draws a world in which every file is a manifest: one that has
// neither units nor includes is given a unit. With forward set, a file
// includes only files after it, so the world has no cycle.
func randomWorld(rng *rand.Rand, forward bool) world {
	data := make([]byte, 192)
	for i := range data {
		data[i] = byte(rng.Intn(256))
	}
	w := decodeWorld(data)
	if forward {
		for i := range w {
			var kept []worldInclude
			for _, inc := range w[i].includes {
				if inc.target > i {
					kept = append(kept, inc)
				}
			}
			w[i].includes = kept
		}
	}
	for i := range w {
		if w[i].empty() {
			w[i].units = []worldUnit{{id: worldIDs[i]}}
		}
	}
	return w
}

// empty reports whether the file has neither units nor includes. Such a file
// is no manifest (SPEC §7), so no other may include it.
func (f *worldFile) empty() bool { return len(f.units)+len(f.includes) == 0 }

func (f *worldFile) composes() bool {
	return len(f.includes)+len(f.overrides)+len(f.excludes) > 0
}

// files writes the world as manifests.
func (w *world) files() map[string]string { return w.render(-1) }

// render writes the world as manifests. Every include of the file failing
// declares a pin that its bytes do not match; -1 pins nothing.
func (w *world) render(failing int) map[string]string {
	out := map[string]string{}
	for i := range w {
		f := &w[i]
		var b strings.Builder
		fmt.Fprintf(&b, "kcp_version: \"0.34\"\nproject: f%d\n", i)
		if f.composes() {
			b.WriteString("composition:\n")
		}
		if len(f.includes) > 0 {
			b.WriteString("  includes:\n")
			for _, inc := range f.includes {
				fmt.Fprintf(&b, "    - source: %s\n", worldName(inc.target))
				if inc.prefix != "" {
					fmt.Fprintf(&b, "      as: %s\n", inc.prefix)
				}
				if inc.target == failing {
					b.WriteString("      " + strings.ReplaceAll(wrong, "\n", "\n      ") + "\n")
				}
			}
		}
		if len(f.overrides) > 0 {
			b.WriteString("  overrides:\n")
			for k, o := range f.overrides {
				fmt.Fprintf(&b, "    - id: \"%s\"\n      intent: \"over-%d-%d\"\n", o.id, i, k)
				if o.ref != "" {
					fmt.Fprintf(&b, "      depends_on: [\"%s\"]\n", o.ref)
				}
			}
		}
		if len(f.excludes) > 0 {
			b.WriteString("  excludes:\n")
			for _, id := range f.excludes {
				fmt.Fprintf(&b, "    - id: \"%s\"\n", id)
			}
		}
		if len(f.rels) > 0 {
			b.WriteString("relationships:\n")
			for _, rel := range f.rels {
				fmt.Fprintf(&b, "  - from: \"%s\"\n    to: \"%s\"\n    type: enables\n", rel[0], rel[1])
			}
		}
		if len(f.units) > 0 {
			b.WriteString("units:\n")
			for k, un := range f.units {
				fmt.Fprintf(&b, "  - id: \"%s\"\n    path: x.md\n    intent: \"unit-%d-%d\"\n", un.id, i, k)
				if len(un.refs) > 0 {
					fmt.Fprintf(&b, "    depends_on: [\"%s\"]\n", strings.Join(un.refs, "\", \""))
				}
			}
		}
		out[worldName(i)] = b.String()
	}
	return out
}

// scope is one manifest a unit or a reference passed through, and the
// prefix that the ids of that manifest have in the composition so far.
type scope struct {
	file   int
	prefix string
}

// under puts a prefix in front of every scope and adds the including
// manifest as the outermost one.
func under(chain []scope, prefix string, file int) []scope {
	out := make([]scope, 0, len(chain)+1)
	for _, s := range chain {
		if prefix != "" {
			s.prefix = prefix + ":" + s.prefix
		}
		out = append(out, s)
	}
	return append(out, scope{file: file})
}

// modelRef is a reference: as written, as it reads in the composition so
// far, and the manifests it passed through, the one that wrote it first.
type modelRef struct {
	raw, text string
	chain     []scope
}

func (r modelRef) under(prefix string, file int) modelRef {
	if prefix != "" {
		r.text = prefix + ":" + r.text
	}
	r.chain = under(r.chain, prefix, file)
	return r
}

// modelKey is what identifies a unit of the model.
type modelKey struct {
	id, declared, intent string
	file                 int
}

// modelUnit is what the model knows of a unit.
type modelUnit struct {
	modelKey
	refs  []modelRef
	chain []scope
	// replaced are the chains of the included units that this unit took the
	// place of, when it is a local unit that did.
	replaced [][]scope
}

type modelClaim struct {
	prefix string
	file   int
}

// modelResult is the composition of one file. refused is set when two
// manifests would share a prefix, when a unit declares an id with a colon and
// replaces nothing, or when an included file is empty.
type modelResult struct {
	units   []modelUnit
	rels    [][2]modelRef
	claims  []modelClaim
	refused bool
}

// cyclic reports whether an include chain from file i leads back into
// itself.
func (w *world) cyclic(i int, active []int) bool {
	if slices.Contains(active, i) {
		return true
	}
	active = append(active, i)
	for _, inc := range w[i].includes {
		if w.cyclic(inc.target, active) {
			return true
		}
	}
	return false
}

func without(units []modelUnit, id string) []modelUnit {
	var kept []modelUnit
	for _, un := range units {
		if un.id != id {
			kept = append(kept, un)
		}
	}
	return kept
}

// model composes file i of a world that has no cycle.
func (w *world) model(i int, entry bool) modelResult {
	f := &w[i]
	written := func(refs ...string) []modelRef {
		var out []modelRef
		for _, ref := range refs {
			out = append(out, modelRef{raw: ref, text: ref, chain: []scope{{file: i}}})
		}
		return out
	}
	res := modelResult{refused: !entry && f.empty()}
	declare := func(k int) modelUnit {
		un := f.units[k]
		return modelUnit{
			modelKey: modelKey{id: un.id, declared: un.id, intent: fmt.Sprintf("unit-%d-%d", i, k), file: i},
			refs:     written(un.refs...), chain: []scope{{file: i}},
		}
	}
	for _, rel := range f.rels {
		refs := written(rel[0], rel[1])
		res.rels = append(res.rels, [2]modelRef{refs[0], refs[1]})
	}
	if entry && !f.composes() {
		// A manifest without a composition block is returned as written.
		for k := range f.units {
			res.units = append(res.units, declare(k))
		}
		return res
	}

	own := res.rels
	res.rels = nil
	merged := []modelUnit(nil)
	for _, inc := range f.includes {
		child := w.model(inc.target, false)
		res.refused = res.refused || child.refused
		claims := child.claims
		if inc.prefix != "" {
			claims = []modelClaim{{inc.prefix, inc.target}}
		}
		for _, cl := range claims {
			for _, held := range res.claims {
				if held.prefix == cl.prefix && held.file != cl.file {
					res.refused = true
				}
			}
			res.claims = append(res.claims, cl)
		}
		for _, un := range child.units {
			if inc.prefix != "" {
				un.id = inc.prefix + ":" + un.id
			}
			un.chain = under(un.chain, inc.prefix, i)
			refs := make([]modelRef, len(un.refs))
			for k := range un.refs {
				refs[k] = un.refs[k].under(inc.prefix, i)
			}
			un.refs = refs
			replaced := make([][]scope, len(un.replaced))
			for k := range un.replaced {
				replaced[k] = under(un.replaced[k], inc.prefix, i)
			}
			un.replaced = replaced
			merged = append(without(merged, un.id), un) // the later include wins
		}
		for _, rel := range child.rels {
			res.rels = append(res.rels, [2]modelRef{rel[0].under(inc.prefix, i), rel[1].under(inc.prefix, i)})
		}
	}
	for k, o := range f.overrides {
		for at := range merged {
			if merged[at].id == o.id {
				merged[at].intent = fmt.Sprintf("over-%d-%d", i, k)
				if o.ref != "" {
					merged[at].refs = written(o.ref)
				}
			}
		}
	}
	var gone []modelUnit
	for _, id := range f.excludes {
		for _, un := range merged {
			if un.id == id {
				gone = append(gone, un)
			}
		}
		merged = without(merged, id)
	}
	var local []modelUnit
	for k := range f.units {
		un := declare(k)
		if slices.ContainsFunc(local, func(have modelUnit) bool { return have.id == un.id }) {
			continue // the first unit of an id is the unit
		}
		for _, old := range append(slices.Clone(gone), merged...) {
			if old.id == un.id {
				un.replaced = append(append(un.replaced, old.chain), old.replaced...)
			}
		}
		composed := !entry || len(f.includes) > 0
		if composed && strings.Contains(un.id, ":") && len(un.replaced) == 0 {
			res.refused = true
		}
		merged = without(merged, un.id)
		local = append(local, un)
	}
	res.units = append(merged, local...)
	res.rels = append(res.rels, own...)
	return res
}

// edges are the relationships as text, each once.
func (r *modelResult) edges() []string {
	var out []string
	for _, rel := range r.rels {
		if edge := rel[0].text + " " + rel[1].text; !slices.Contains(out, edge) {
			out = append(out, edge)
		}
	}
	return out
}

// checkWorld composes the world and compares the result with the model.
func checkWorld(t *testing.T, w world) {
	t.Helper()
	files := w.files()
	res := Compose(bg, newMem(files), "knowledge.yaml", Options{})
	checkInvariants(t, res)

	if w.cyclic(0, nil) {
		if res.Manifest != nil || !diag.Has(res.Diagnostics, diag.CompositionCycle) || len(res.Cycle) == 0 {
			t.Fatalf("a cycle was not reported: %v\n%v", codesOf(res.Diagnostics), files)
		}
		return
	}
	want := w.model(0, true)
	if want.refused {
		if !diag.Has(res.Diagnostics, diag.CompositionPrefixConflict) && !diag.Has(res.Diagnostics, diag.CompositionIDInvalid) &&
			!diag.Has(res.Diagnostics, diag.CompositionSourceInvalid) {
			t.Fatalf("the model refuses the composition: %v\n%v", codesOf(res.Diagnostics), files)
		}
		return
	}
	if res.Manifest == nil {
		t.Fatalf("the composition failed: %v\n%v", res.Diagnostics, files)
	}
	got := res.Manifest.Units.Value()
	if len(got) != len(want.units) {
		t.Fatalf("units = %v, the model has %v\n%v", ids(res), want.units, files)
	}
	for k := range want.units {
		if have := w.keyOf(res, k); have != want.units[k].modelKey {
			t.Fatalf("unit %d = %+v, the model has %+v\n%v", k, have, want.units[k].modelKey, files)
		}
		var refs []string
		for _, ref := range want.units[k].refs {
			refs = append(refs, ref.text)
		}
		if have := got[k].DependsOn.Value(); !slices.Equal(have, refs) {
			t.Fatalf("depends_on of unit %d = %v, the model has %v\n%v", k, have, refs, files)
		}
	}
	var edges []string
	for _, rel := range res.Manifest.Relationships.Value() {
		edges = append(edges, rel.From.Value()+" "+rel.To.Value())
	}
	if w[0].composes() && !slices.Equal(edges, want.edges()) {
		t.Fatalf("relationships = %v, the model has %v\n%v", edges, want.edges(), files)
	}
	// The same input gives the same bytes.
	if a, b := snapshot(t, res), snapshot(t, Compose(bg, newMem(files), "knowledge.yaml", Options{})); a != b {
		t.Fatalf("two runs differ:\n%s\n%s", a, b)
	}
}

// keyOf is unit k of a result in the terms of the model.
func (w *world) keyOf(res *Result, k int) modelKey {
	un, p := res.Manifest.Units.Value()[k], res.Units[k]
	key := modelKey{id: un.ID.Value(), declared: p.DeclaredID, intent: un.Intent.Value(), file: -1}
	for i := range w {
		if worldName(i) == res.Sources[p.Source].ID.Name {
			key.file = i
		}
	}
	return key
}

// FuzzCompose compares the resolution with the model on small worlds, and
// checks that no reference is captured.
func FuzzCompose(f *testing.F) {
	f.Add([]byte{})
	rng := rand.New(rand.NewSource(1))
	for i := range 16 {
		data := make([]byte, 192)
		for k := range data {
			data[k] = byte(rng.Intn(256))
		}
		f.Add(data[:12*(i+1)])
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 512 {
			return
		}
		w := decodeWorld(data)
		checkWorld(t, w)
		checkNamespaces(t, w, map[string]int{})
	})
}

// Rule: the resolution agrees with the model on many random worlds. The
// seed is fixed, so the worlds are the same on every run.
func TestResolutionAgreesWithModel(t *testing.T) {
	rng := rand.New(rand.NewSource(20261223))
	cyclic, refused, composed := 0, 0, 0
	for range 4000 {
		// Most random worlds have a cycle; three in four are drawn without
		// one so that every kind is covered.
		w := randomWorld(rng, rng.Intn(4) != 0)
		switch {
		case w.cyclic(0, nil):
			cyclic++
		case w.refuses():
			refused++
		default:
			composed++
		}
		checkWorld(t, w)
		if t.Failed() {
			return
		}
	}
	if cyclic < 100 || refused < 300 || composed < 1000 {
		t.Errorf("%d worlds with a cycle, %d refused and %d composed: the test does not cover all three", cyclic, refused, composed)
	}
}

func (w *world) refuses() bool {
	res := w.model(0, true)
	return res.refused
}

// Rule: a composition that goes on past a failed include
// (KeepFailedIncludesAsPointers) holds no unit that the full composition
// would not hold. Every unit of it is, with the same id, the same origin
// and the same overrides, a unit of the composition in which the failed
// manifest was read. So leaving the units of a failed include out never
// brings back a unit that one of them would have replaced.
func TestKeptPointerBringsNoUnitBack(t *testing.T) {
	rng := rand.New(rand.NewSource(20261224))
	kept, refused := 0, 0
	for range 6000 {
		w := randomWorld(rng, true)
		failing := 1 + rng.Intn(worldFiles-1)
		files := w.render(failing)
		res := Compose(bg, newMem(files), "knowledge.yaml", keep)
		checkInvariants(t, res)
		pinned := false
		for _, entry := range res.Includes {
			pinned = pinned || entry.Integrity == Failed
		}
		if !pinned {
			continue // the failing file is not reached
		}
		if res.Manifest == nil {
			switch {
			case diag.Has(res.Diagnostics, diag.CompositionIntegrityFailed):
				refused++
			case !diag.Has(res.Diagnostics, diag.CompositionPrefixConflict) && !diag.Has(res.Diagnostics, diag.CompositionIDInvalid):
				t.Fatalf("the composition failed for another reason: %v\n%v", res.Diagnostics, files)
			}
			continue
		}
		full := w.model(0, true)
		if full.refused {
			// The manifest that was not read is what the full composition
			// is refused for: there is nothing to compare with.
			continue
		}
		kept++
		var keys []modelKey
		for _, un := range full.units {
			keys = append(keys, un.modelKey)
		}
		for k := range res.Units {
			have := w.keyOf(res, k)
			if have.file == failing {
				t.Fatalf("the unit %+v comes from the failed manifest\n%v", have, files)
			}
			if !slices.Contains(keys, have) {
				t.Fatalf("the unit %+v is not a unit of the full composition %v\n%v", have, keys, files)
			}
		}
	}
	if kept < 200 || refused < 200 {
		t.Errorf("%d compositions went on and %d were refused; the test needs both", kept, refused)
	}
}
