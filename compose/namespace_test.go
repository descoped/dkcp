package compose

import (
	"math/rand"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
)

// The rules by which a reference in a composed manifest may name a unit
// (finding K20). A reference that names a unit by none of them is captured.
const (
	// The unit comes from the manifest that wrote the reference, or from
	// one that manifest includes.
	ruleOwn = "own closure"
	// An include without a prefix shares the ids of the manifest that
	// includes it, so the reference may name a unit there.
	ruleFlat = "include without a prefix"
	// The unit is declared by a manifest further up, in the place of a unit
	// the reference could name by one of the rules above.
	ruleReplacement = "local replacement"
	// The reference names no unit.
	ruleDangling = "still dangling"
)

// ruleFor returns the rule by which ref names the unit target, or "" when
// there is none.
func ruleFor(ref modelRef, target modelUnit) string {
	writer := ref.chain[0]
	if slices.Contains(target.chain, writer) {
		return ruleOwn
	}
	// The outermost manifest that the reference reached without passing a
	// prefix. Its ids are the ones the reference can name.
	home := writer
	for _, s := range ref.chain {
		if s.prefix == writer.prefix {
			home = s
		}
	}
	if slices.Contains(target.chain, home) {
		// The manifest that declares the unit may itself be the home.
		return ruleFlat
	}
	for _, chain := range target.replaced {
		if slices.Contains(chain, writer) || slices.Contains(chain, home) {
			return ruleReplacement
		}
	}
	return ""
}

// checkNamespaces checks every reference of the composed world. seen counts
// the rules, and for a reference that named no unit in the closure of the
// manifest that wrote it, the rule with "dangling: " in front.
func checkNamespaces(t *testing.T, w world, seen map[string]int) {
	t.Helper()
	if w.cyclic(0, nil) || !w[0].composes() {
		return
	}
	composed := w.model(0, true)
	res := Compose(bg, newMem(w.files()), "knowledge.yaml", Options{})
	if composed.refused {
		if res.Manifest != nil {
			t.Fatalf("a composition with an unsafe prefix was made\n%v", w.files())
		}
		return
	}
	check := func(ref modelRef) {
		rule := ruleDangling
		// The ids of the package decide what the reference names; the model
		// says where that unit came from.
		if at := slices.Index(ids(res), ref.text); at >= 0 {
			if at >= len(composed.units) || w.keyOf(res, at) != composed.units[at].modelKey {
				t.Fatalf("unit %d is not the unit of the model\n%v", at, w.files())
			}
			rule = ruleFor(ref, composed.units[at])
			if rule == "" {
				t.Fatalf("the reference %q, written as %q in %s, names the unit of %s: captured\n%v",
					ref.text, ref.raw, worldName(ref.chain[0].file), worldName(composed.units[at].file), w.files())
			}
		}
		seen[rule]++
		closure := w.model(ref.chain[0].file, ref.chain[0].file == 0)
		if !slices.ContainsFunc(closure.units, func(un modelUnit) bool { return un.id == ref.raw }) {
			seen["dangling: "+rule]++
		}
	}
	for _, un := range composed.units {
		for _, ref := range un.refs {
			check(ref)
		}
	}
	for _, rel := range composed.rels {
		check(rel[0])
		check(rel[1])
	}
}

// Rule: a reference that names no unit in the closure of the manifest that
// wrote it still names no unit in the composed manifest, or names one by a
// rule above. The seed is fixed. TestResolutionAgreesWithModel holds the
// model to the package on the same kind of worlds.
func TestNoReferenceIsCaptured(t *testing.T) {
	rng := rand.New(rand.NewSource(20261225))
	seen := map[string]int{}
	// A replacement that a dangling reference names needs four files that
	// random worlds seldom give: f2 refers to the unit a of f3, both are
	// included by f1 without a prefix, and the composing manifest replaces
	// that unit.
	checkNamespaces(t, world{
		{units: []worldUnit{{id: "p:a"}}, includes: []worldInclude{{1, "p"}}},
		{includes: []worldInclude{{2, ""}, {3, ""}}},
		{units: []worldUnit{{id: "b", refs: []string{"a"}}}},
		{units: []worldUnit{{id: "a"}}},
	}, seen)
	if seen["dangling: "+ruleReplacement] != 1 {
		t.Errorf("the fixed world does not show the rule %q: %v", ruleReplacement, seen)
	}
	for range 12000 {
		checkNamespaces(t, randomWorld(rng, true), seen)
		if t.Failed() {
			return
		}
	}
	// The property says nothing unless every rule occurs, for references
	// that were dangling as well.
	for _, rule := range []string{ruleOwn, ruleFlat, ruleReplacement, ruleDangling,
		"dangling: " + ruleFlat, "dangling: " + ruleDangling} {
		if seen[rule] < 10 {
			t.Errorf("the rule %q occurs %d times; the test does not cover it: %v", rule, seen[rule], seen)
		}
	}
	t.Logf("references by rule: %v", seen)
}

// Rule: a prefix belongs to one manifest (finding K20). Each case is one
// route by which a reference under a prefix could come to name a unit of
// another manifest.
func TestPrefixBelongsToOneManifest(t *testing.T) {
	// The unit x of a.yaml refers to y and newer, which a.yaml does not have.
	a := doc("relationships:\n  - from: x\n    to: y\n    type: enables\n",
		u("x", "depends_on: [y]", "temporal:\n  superseded_by: newer"))
	tests := []struct {
		name  string
		files map[string]string
		want  diag.Code // "" when the composition is made
		unit  string    // the unit or the source the diagnostic is about
		ids   []string
	}{
		{"an include declares ids under the prefix of another include", map[string]string{
			"knowledge.yaml": doc(includes("source: a.yaml\nas: core", "source: b.yaml")),
			"b.yaml":         doc("", u("core:newer"), u("core:y")),
		}, diag.CompositionIDInvalid, "core:newer", nil},
		{"the same, with the includes in the other order", map[string]string{
			"knowledge.yaml": doc(includes("source: b.yaml", "source: a.yaml\nas: core")),
			"b.yaml":         doc("", u("core:y")),
		}, diag.CompositionIDInvalid, "core:y", nil},
		{"an include under a prefix declares an id with the separator", map[string]string{
			"knowledge.yaml": doc(includes("source: b.yaml\nas: b")),
			"b.yaml":         doc("", u("core:y")),
		}, diag.CompositionIDInvalid, "core:y", nil},
		{"the composing manifest adds a unit to the prefix", map[string]string{
			"knowledge.yaml": doc(includes("source: a.yaml\nas: core"), u("core:y")),
		}, diag.CompositionIDInvalid, "core:y", nil},
		{"the composing manifest replaces a unit under the prefix", map[string]string{
			"knowledge.yaml": doc(includes("source: a.yaml\nas: core"), u("core:x")),
		}, "", "", []string{"core:x"}},
		{"the composing manifest excludes a unit and declares its own under the id", map[string]string{
			"knowledge.yaml": doc(includes("source: a.yaml\nas: core")+"  excludes:\n    - id: core:x\n", u("core:x")),
		}, "", "", []string{"core:x"}},
		{"a manifest below excluded the unit that the composing manifest declares", map[string]string{
			"knowledge.yaml": doc(includes("source: b.yaml"), u("core:x")),
			"b.yaml":         doc(includes("source: a.yaml\nas: core") + "  excludes:\n    - id: core:x\n"),
		}, diag.CompositionIDInvalid, "core:x", nil},
		{"an include without a prefix uses the prefix itself", map[string]string{
			"knowledge.yaml": doc(includes("source: a.yaml\nas: core", "source: b.yaml")),
			"b.yaml":         doc(includes("source: c.yaml\nas: core")),
			"c.yaml":         doc("", u("y"), u("newer")),
		}, diag.CompositionPrefixConflict, "composition.includes[1]", nil},
		{"the same, with the includes in the other order", map[string]string{
			"knowledge.yaml": doc(includes("source: b.yaml", "source: a.yaml\nas: core")),
			"b.yaml":         doc(includes("source: c.yaml\nas: core")),
			"c.yaml":         doc("", u("y")),
		}, diag.CompositionPrefixConflict, "composition.includes[1]", nil},
		{"two includes without a prefix use one prefix for two manifests", map[string]string{
			"knowledge.yaml": doc(includes("source: b.yaml", "source: d.yaml")),
			"b.yaml":         doc(includes("source: a.yaml\nas: core")),
			"d.yaml":         doc(includes("source: c.yaml\nas: core")),
			"c.yaml":         doc("", u("y")),
		}, diag.CompositionPrefixConflict, "composition.includes[1]", nil},
		{"two includes have the same prefix", map[string]string{
			"knowledge.yaml": doc(includes("source: a.yaml\nas: core", "source: c.yaml\nas: core")),
			"c.yaml":         doc("", u("y")),
		}, diag.CompositionPrefixConflict, "composition.includes[1]", nil},
		{"a prefix is held when no unit is left under it", map[string]string{
			"knowledge.yaml": doc(includes("source: b.yaml", "source: c.yaml\nas: core")),
			"b.yaml":         doc(includes("source: a.yaml\nas: core") + "  excludes:\n    - id: core:x\n"),
			"c.yaml":         doc("", u("y")),
		}, diag.CompositionPrefixConflict, "composition.includes[1]", nil},
		{"one manifest twice under one prefix", map[string]string{
			"knowledge.yaml": doc(includes("source: a.yaml\nas: core", "source: a.yaml\nas: core")),
		}, "", "", []string{"core:x"}},
		{"a diamond: one manifest under one prefix by two paths", map[string]string{
			"knowledge.yaml": doc(includes("source: b.yaml", "source: d.yaml")),
			"b.yaml":         doc(includes("source: a.yaml\nas: core"), u("b")),
			"d.yaml":         doc(includes("source: a.yaml\nas: core"), u("d")),
		}, "", "", []string{"b", "core:x", "d"}},
		{"nested prefixes a and b:c cannot meet a:b and c: the second is no prefix", map[string]string{
			"knowledge.yaml": doc(includes("source: b.yaml\nas: a", "source: c.yaml\nas: \"a:b\"")),
			"b.yaml":         doc(includes("source: a.yaml\nas: b")),
			"c.yaml":         doc("", u("y")),
		}, diag.CompositionPrefixInvalid, "", nil},
		{"nested prefixes that spell one string from two parents", map[string]string{
			"knowledge.yaml": doc(includes("source: b.yaml\nas: a", "source: d.yaml")),
			"b.yaml":         doc(includes("source: a.yaml\nas: b")),
			"d.yaml":         doc(includes("source: e.yaml\nas: a")),
			"e.yaml":         doc(includes("source: c.yaml\nas: b")),
			"c.yaml":         doc("", u("y")),
		}, diag.CompositionPrefixConflict, "composition.includes[1]", nil},
		{"the same inner prefix under two outer prefixes", map[string]string{
			"knowledge.yaml": doc(includes("source: b.yaml\nas: one", "source: d.yaml\nas: two")),
			"b.yaml":         doc(includes("source: a.yaml\nas: core")),
			"d.yaml":         doc(includes("source: c.yaml\nas: core")),
			"c.yaml":         doc("", u("y")),
		}, "", "", []string{"one:core:x", "two:core:y"}},
		{"a prefix equal to an id", map[string]string{
			"knowledge.yaml": doc(includes("source: a.yaml\nas: core", "source: c.yaml"), u("y")),
			"c.yaml":         doc("", u("core"), u("newer")),
		}, "", "", []string{"core:x", "core", "newer", "y"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.files["a.yaml"] = a
			res := run(t, tt.files)
			if tt.want != "" {
				found := find(res.Diagnostics, tt.want)
				if res.Manifest != nil || len(found) == 0 {
					t.Fatalf("composed = %v, diagnostics %v; want %s", res.Manifest != nil, codesOf(res.Diagnostics), tt.want)
				}
				if tt.unit != "" && found[0].Unit != tt.unit && found[0].Path != tt.unit {
					t.Errorf("the first diagnostic is about unit %q at %q, want %q", found[0].Unit, found[0].Path, tt.unit)
				}
				if found[0].Line == 0 {
					t.Error("the diagnostic has no position")
				}
				return
			}
			if res.Manifest == nil {
				t.Fatalf("the composition failed: %v", res.Diagnostics)
			}
			wantIDs(t, res, tt.ids...)
			// What x refers to is not in the result.
			for _, id := range ids(res) {
				if strings.HasSuffix(id, "core:y") && !strings.HasPrefix(id, "two:") || strings.HasSuffix(id, "core:newer") {
					t.Errorf("the unit %q is there to be captured", id)
				}
			}
		})
	}
}

// Rule: a manifest that takes no part in a composition of files is not
// judged here: a colon in an id is then the validator's finding
// (unit_id_pattern), a warning.
func TestSeparatorInAnIDWithoutIncludes(t *testing.T) {
	for name, head := range map[string]string{
		"no composition block": "",
		"no includes":          "composition:\n  excludes:\n    - id: z\n",
	} {
		res := ok(t, map[string]string{"knowledge.yaml": doc(head, u("core:y"))})
		if diag.Has(res.Diagnostics, diag.CompositionIDInvalid) {
			t.Errorf("%s: %v", name, res.Diagnostics)
		}
	}
}

// Rule: every bad id of a manifest is reported, at its own position.
func TestEveryQualifiedIDIsReported(t *testing.T) {
	res := run(t, map[string]string{
		"knowledge.yaml": doc(includes("source: b.yaml")),
		"b.yaml":         doc("", u("core:newer"), u("ok"), u("core:y")),
	})
	found := find(res.Diagnostics, diag.CompositionIDInvalid)
	if len(found) != 2 || found[0].Unit != "core:newer" || found[1].Unit != "core:y" ||
		found[0].Source != "b.yaml" || found[0].Line >= found[1].Line {
		t.Errorf("diagnostics = %v", found)
	}
}
