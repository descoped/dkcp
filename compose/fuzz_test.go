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
// order, on lists of ids only. It shares no code with the package: no maps,
// no tombstones, no cache. The fuzz target and the random test build small
// worlds of manifests that include each other and compare the two.

const worldFiles = 4

var (
	worldIDs      = []string{"a", "b", "c", "d"}
	worldPrefixes = []string{"", "p", "q"}
	// Targets of overrides and excludes: plain and prefixed ids, also at
	// two levels.
	worldTargets = []string{"a", "b", "c", "d", "p:a", "p:b", "q:a", "q:c", "p:q:a", "q:p:b", "p:p:a"}
)

type worldInclude struct {
	target int
	prefix string
}

type worldFile struct {
	units     []string
	includes  []worldInclude
	overrides []string
	excludes  []string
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
	var w world
	for i := range w {
		f := &w[i]
		for range next(4) {
			f.units = append(f.units, worldIDs[next(len(worldIDs))])
		}
		for range next(4) {
			f.includes = append(f.includes, worldInclude{target: next(worldFiles), prefix: worldPrefixes[next(len(worldPrefixes))]})
		}
		for range next(3) {
			f.overrides = append(f.overrides, worldTargets[next(len(worldTargets))])
		}
		for range next(3) {
			f.excludes = append(f.excludes, worldTargets[next(len(worldTargets))])
		}
	}
	return w
}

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
			for k, id := range f.overrides {
				fmt.Fprintf(&b, "    - id: \"%s\"\n      intent: \"over-%d-%d\"\n", id, i, k)
			}
		}
		if len(f.excludes) > 0 {
			b.WriteString("  excludes:\n")
			for _, id := range f.excludes {
				fmt.Fprintf(&b, "    - id: \"%s\"\n", id)
			}
		}
		if len(f.units) > 0 {
			b.WriteString("units:\n")
			for k, id := range f.units {
				fmt.Fprintf(&b, "  - id: %s\n    path: %s.md\n    intent: \"unit-%d-%d\"\n", id, id, i, k)
			}
		}
		out[worldName(i)] = b.String()
	}
	return out
}

// modelUnit is what the model knows of a unit.
type modelUnit struct {
	id, declared, intent string
	file                 int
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
func (w *world) model(i int, entry bool) []modelUnit {
	f := &w[i]
	if entry && !f.composes() {
		// A manifest without a composition block is returned as written.
		var written []modelUnit
		for k, id := range f.units {
			written = append(written, modelUnit{id: id, declared: id, intent: fmt.Sprintf("unit-%d-%d", i, k), file: i})
		}
		return written
	}
	var merged []modelUnit
	for _, inc := range f.includes {
		for _, un := range w.model(inc.target, false) {
			if inc.prefix != "" {
				un.id = inc.prefix + ":" + un.id
			}
			merged = append(without(merged, un.id), un) // the later include wins
		}
	}
	for k, id := range f.overrides {
		for at := range merged {
			if merged[at].id == id {
				merged[at].intent = fmt.Sprintf("over-%d-%d", i, k)
			}
		}
	}
	for _, id := range f.excludes {
		merged = without(merged, id)
	}
	var local []modelUnit
	for k, id := range f.units {
		if slices.ContainsFunc(local, func(un modelUnit) bool { return un.id == id }) {
			continue // the first unit of an id is the unit
		}
		merged = without(merged, id)
		local = append(local, modelUnit{id: id, declared: id, intent: fmt.Sprintf("unit-%d-%d", i, k), file: i})
	}
	return append(merged, local...)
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
	if res.Manifest == nil {
		t.Fatalf("the composition failed: %v\n%v", res.Diagnostics, files)
	}
	want := w.model(0, true)
	got := res.Manifest.Units.Value()
	if len(got) != len(want) {
		t.Fatalf("units = %v, the model has %v\n%v", ids(res), want, files)
	}
	for k := range want {
		p := res.Units[k]
		have := modelUnit{id: got[k].ID.Value(), declared: p.DeclaredID, intent: got[k].Intent.Value(), file: -1}
		for i := range w {
			if worldName(i) == res.Sources[p.Source].ID.Name {
				have.file = i
			}
		}
		if have != want[k] {
			t.Fatalf("unit %d = %+v, the model has %+v\n%v", k, have, want[k], files)
		}
	}
	// The same input gives the same bytes.
	if a, b := snapshot(t, res), snapshot(t, Compose(bg, newMem(files), "knowledge.yaml", Options{})); a != b {
		t.Fatalf("two runs differ:\n%s\n%s", a, b)
	}
}

// FuzzCompose compares the resolution with the model on small worlds.
func FuzzCompose(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{2, 0, 1, 1, 1, 0, 0, 0, 2, 0, 1, 0, 0, 0})
	f.Add([]byte{1, 0, 2, 1, 1, 2, 2, 1, 4, 1, 0, 2, 0, 1, 0, 0, 0, 1, 0, 0, 0, 0})
	f.Add([]byte{0, 1, 0, 0, 0, 0}) // includes itself
	f.Add([]byte{3, 0, 0, 1, 3, 1, 1, 2, 2, 3, 0, 2, 4, 5, 2, 0, 6, 3, 0, 1, 2, 2, 2, 1, 3, 0, 2, 1, 0, 1, 1, 0, 2, 3, 1, 0, 0, 0})
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 256 {
			return
		}
		checkWorld(t, decodeWorld(data))
	})
}

// Rule: the resolution agrees with the model on many random worlds. The
// seed is fixed, so the worlds are the same on every run.
func TestResolutionAgreesWithModel(t *testing.T) {
	rng := rand.New(rand.NewSource(20261223))
	cyclic, composed := 0, 0
	for range 3000 {
		data := make([]byte, 64)
		for i := range data {
			data[i] = byte(rng.Intn(256))
		}
		// Most random worlds have a cycle; clear the include targets that
		// point backwards in half of them so that both kinds are covered.
		w := decodeWorld(data)
		if rng.Intn(2) == 0 {
			for i := range w {
				var forward []worldInclude
				for _, inc := range w[i].includes {
					if inc.target > i {
						forward = append(forward, inc)
					}
				}
				w[i].includes = forward
			}
		}
		if w.cyclic(0, nil) {
			cyclic++
		} else {
			composed++
		}
		checkWorld(t, w)
		if t.Failed() {
			return
		}
	}
	if cyclic < 100 || composed < 1000 {
		t.Errorf("%d worlds with a cycle and %d without: the test does not cover both", cyclic, composed)
	}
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
		data := make([]byte, 64)
		for i := range data {
			data[i] = byte(rng.Intn(256))
		}
		w := decodeWorld(data)
		for i := range w {
			var forward []worldInclude
			for _, inc := range w[i].includes {
				if inc.target > i {
					forward = append(forward, inc)
				}
			}
			w[i].includes = forward
		}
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
			if !diag.Has(res.Diagnostics, diag.CompositionIntegrityFailed) {
				t.Fatalf("the composition failed for another reason: %v\n%v", res.Diagnostics, files)
			}
			refused++
			continue
		}
		kept++
		full := w.model(0, true)
		got := res.Manifest.Units.Value()
		for k := range got {
			p := res.Units[k]
			have := modelUnit{id: got[k].ID.Value(), declared: p.DeclaredID, intent: got[k].Intent.Value(), file: -1}
			for i := range w {
				if worldName(i) == res.Sources[p.Source].ID.Name {
					have.file = i
				}
			}
			if have.file == failing {
				t.Fatalf("the unit %+v comes from the failed manifest\n%v", have, files)
			}
			if !slices.Contains(full, have) {
				t.Fatalf("the unit %+v is not a unit of the full composition %v\n%v", have, full, files)
			}
		}
	}
	if kept < 200 || refused < 200 {
		t.Errorf("%d compositions went on and %d were refused; the test needs both", kept, refused)
	}
}
