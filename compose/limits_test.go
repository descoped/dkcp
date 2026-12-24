package compose

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/diag"
)

// Rule: an include that leads back to a manifest being resolved is an error
// (SPEC §3.11: "MUST be detected and reported as a manifest error"), and
// its members are named in one order whichever manifest the composition
// starts at.
func TestCycle(t *testing.T) {
	files := map[string]string{
		"knowledge.yaml": doc(includes("source: ok.yaml", "source: c.yaml")),
		"ok.yaml":        doc("", u("fine")),
		"a.yaml":         doc(includes("source: sub/b.yaml"), u("a")),
		"sub/b.yaml":     doc(includes("source: ../c.yaml"), u("b")),
		"c.yaml":         doc(includes("source: a.yaml"), u("c")),
		"self.yaml":      doc(includes("source: ./self.yaml"), u("s")),
		"two.yaml":       doc(includes("source: one.yaml")),
		"one.yaml":       doc(includes("source: two.yaml")),
	}
	want := []string{"a.yaml", "sub/b.yaml", "c.yaml"}
	for _, entry := range []string{"knowledge.yaml", "a.yaml", "sub/b.yaml", "c.yaml"} {
		res := Compose(bg, newMem(files), entry, Options{})
		checkInvariants(t, res)
		cycles := find(res.Diagnostics, diag.CompositionCycle)
		if len(cycles) != 1 || cycles[0].Severity != diag.SeverityError || res.Manifest != nil {
			t.Fatalf("%s: diagnostics = %v", entry, res.Diagnostics)
		}
		if !slices.Equal(res.Cycle, want) {
			t.Errorf("%s: cycle = %v, want %v", entry, res.Cycle, want)
		}
		if !strings.Contains(cycles[0].Message, "a.yaml -> sub/b.yaml -> c.yaml -> a.yaml") {
			t.Errorf("%s: message = %s", entry, cycles[0].Message)
		}
	}
	res := Compose(bg, newMem(files), "self.yaml", Options{})
	if !slices.Equal(res.Cycle, []string{"self.yaml"}) || !diag.Has(res.Diagnostics, diag.CompositionCycle) {
		t.Errorf("self: cycle = %v, %v", res.Cycle, res.Diagnostics)
	}
	res = Compose(bg, newMem(files), "two.yaml", Options{})
	if !slices.Equal(res.Cycle, []string{"one.yaml", "two.yaml"}) {
		t.Errorf("two: cycle = %v", res.Cycle)
	}
}

// chain returns files n0.yaml to n<length>.yaml, each including the next.
func chain(length int) map[string]string {
	files := map[string]string{}
	for i := 0; i <= length; i++ {
		head := ""
		if i < length {
			head = includes(fmt.Sprintf("source: n%d.yaml", i+1))
		}
		files[fmt.Sprintf("n%d.yaml", i)] = doc(head, u(fmt.Sprintf("u%d", i)))
	}
	return files
}

// Rule: a chain of includes is at most MaxDepth long. The specification
// gives no limit; the default is 5.
func TestDepthLimit(t *testing.T) {
	res := Compose(bg, newMem(chain(5)), "n0.yaml", Options{})
	checkInvariants(t, res)
	wantIDs(t, res, "u5", "u4", "u3", "u2", "u1", "u0")

	res = Compose(bg, newMem(chain(6)), "n0.yaml", Options{})
	checkInvariants(t, res)
	deep := find(res.Diagnostics, diag.CompositionTooDeep)
	if len(deep) != 1 || deep[0].Severity != diag.SeverityError || deep[0].Source != "n5.yaml" {
		t.Errorf("diagnostics = %v", res.Diagnostics)
	}

	res = Compose(bg, newMem(chain(3)), "n0.yaml", Options{Limits: Limits{MaxDepth: 2}})
	if !diag.Has(res.Diagnostics, diag.CompositionTooDeep) {
		t.Errorf("diagnostics = %v", res.Diagnostics)
	}
	if res := Compose(bg, newMem(chain(2)), "n0.yaml", Options{Limits: Limits{MaxDepth: 2}}); res.Manifest == nil {
		t.Errorf("a chain of the limit was refused: %v", res.Diagnostics)
	}
}

// Rule: the depth limit holds also for a manifest that was composed before
// through a shorter path.
func TestDepthLimitOnAManifestReachedTwice(t *testing.T) {
	files := chain(4) // n0 -> n1 -> n2 -> n3 -> n4
	// n1 is reached directly from the top, at depth 1, with a chain of
	// three below it, and again at the end of another chain, at depth 3.
	files["top.yaml"] = doc(includes("source: n1.yaml\nas: short", "source: x1.yaml\nas: long"))
	files["x1.yaml"] = doc(includes("source: x2.yaml"))
	files["x2.yaml"] = doc(includes("source: n1.yaml"))
	res := Compose(bg, newMem(files), "top.yaml", Options{})
	checkInvariants(t, res)
	if got := find(res.Diagnostics, diag.CompositionTooDeep); len(got) != 1 || got[0].Source != "x2.yaml" {
		t.Errorf("diagnostics = %v", res.Diagnostics)
	}
	if res := Compose(bg, newMem(files), "top.yaml", Options{Limits: Limits{MaxDepth: 6}}); res.Manifest == nil {
		t.Errorf("refused under a limit of 6: %v", res.Diagnostics)
	}
}

// Rule: two paths to one manifest are not a cycle. The manifest is read and
// composed once, and its units arrive once for each path.
func TestDiamond(t *testing.T) {
	files := map[string]string{
		"knowledge.yaml": doc(includes("source: left.yaml", "source: right.yaml")),
		"left.yaml":      doc(includes("source: shared.yaml"), u("l")),
		"right.yaml":     doc(includes("source: ./shared.yaml"), u("r")),
		"shared.yaml":    doc("relationships:\n  - from: s\n    to: s2\n    type: context\n", u("s"), u("s2")),
	}
	loader := newMem(files)
	res := Compose(bg, loader, "knowledge.yaml", Options{})
	checkInvariants(t, res)
	if res.Manifest == nil || res.Cycle != nil {
		t.Fatalf("diagnostics = %v", res.Diagnostics)
	}
	if loader.reads["shared.yaml"] != 1 || len(res.Sources) != 4 {
		t.Errorf("reads of shared.yaml = %d, sources = %d", loader.reads["shared.yaml"], len(res.Sources))
	}
	// The same unit through both paths is one unit and no collision.
	wantIDs(t, res, "l", "s", "s2", "r")
	// One notice for each of the four unpinned entries, and nothing else.
	wantCodes(t, res, diag.CompositionIncludeUnverified, diag.CompositionIncludeUnverified,
		diag.CompositionIncludeUnverified, diag.CompositionIncludeUnverified)
	if rels := res.Manifest.Relationships.Value(); len(rels) != 1 {
		t.Errorf("relationships = %d, want the one relationship once", len(rels))
	}
	// With prefixes both copies stay.
	files["knowledge.yaml"] = doc(includes("source: left.yaml\nas: l", "source: right.yaml\nas: r"))
	res = ok(t, files)
	wantIDs(t, res, "l:s", "l:s2", "l:l", "r:s", "r:s2", "r:r")

	// A copy that one path changed is a collision with the other.
	files["knowledge.yaml"] = doc(includes("source: left.yaml", "source: right.yaml"))
	files["left.yaml"] = doc(includes("source: shared.yaml")+"  overrides:\n    - id: s\n      intent: \"Changed\"\n", u("l"))
	res = ok(t, files)
	if got := find(res.Diagnostics, diag.CompositionIDCollision); len(got) != 1 || got[0].Unit != "s" {
		t.Errorf("diagnostics = %v", res.Diagnostics)
	}
}

// Rule: the include entries of all manifests together are bounded.
func TestIncludeLimit(t *testing.T) {
	entries := make([]string, 4)
	for i := range entries {
		entries[i] = "source: base.yaml\nas: p" + fmt.Sprint(i)
	}
	files := map[string]string{"knowledge.yaml": doc(includes(entries...)), "base.yaml": doc(includes("source: leaf.yaml"), u("a")), "leaf.yaml": doc("", u("x"))}
	// Four entries at the top and one in base.yaml, which is composed once.
	if res := run(t, files, Options{Limits: Limits{MaxIncludes: 5}}); res.Manifest == nil || len(res.Includes) != 5 {
		t.Errorf("five entries under a limit of five: %v", res.Diagnostics)
	}
	res := run(t, files, Options{Limits: Limits{MaxIncludes: 4}})
	if got := find(res.Diagnostics, diag.CompositionTooManyIncludes); len(got) != 1 || got[0].Severity != diag.SeverityError {
		t.Errorf("diagnostics = %v", res.Diagnostics)
	}
}

// Rule: the units handled by the resolution are bounded, and with them the
// units of the composed manifest.
func TestUnitLimit(t *testing.T) {
	files := map[string]string{
		"knowledge.yaml": doc(includes("source: base.yaml\nas: one", "source: base.yaml\nas: two"), u("local")),
		"base.yaml":      doc("", u("a"), u("b")),
	}
	// base.yaml composes its two units once; they are merged twice at the
	// top, and the local unit is one more.
	if res := run(t, files, Options{Limits: Limits{MaxUnits: 7}}); res.Manifest == nil {
		t.Errorf("seven units under a limit of seven: %v", res.Diagnostics)
	}
	res := run(t, files, Options{Limits: Limits{MaxUnits: 6}})
	if got := find(res.Diagnostics, diag.CompositionTooManyUnits); len(got) != 1 || got[0].Severity != diag.SeverityError {
		t.Errorf("diagnostics = %v", res.Diagnostics)
	}
}

// Rule: the relationships and the references between units that the
// resolution handles are bounded, each counted every time it is merged.
func TestReferenceLimit(t *testing.T) {
	files := map[string]string{
		"knowledge.yaml": doc("relationships:\n  - from: local\n    to: one:a\n    type: context\n"+
			includes("source: base.yaml\nas: one", "source: base.yaml\nas: two"), u("local", "depends_on: [one:a]")),
		"base.yaml": doc("relationships:\n  - from: a\n    to: b\n    type: enables\n",
			u("a", "depends_on: [b]"), u("b", "kind: playbook", "steps:\n  - id: s\n    uses: a\n  - id: t\n    action: \"x\"")),
	}
	// base.yaml: one depends_on entry, two steps and one relationship,
	// handled once when it is composed and once for each of the two
	// includes; the composing manifest adds one of each.
	if res := run(t, files, Options{Limits: Limits{MaxReferences: 14}}); res.Manifest == nil {
		t.Errorf("fourteen references under a limit of fourteen: %v", res.Diagnostics)
	}
	res := run(t, files, Options{Limits: Limits{MaxReferences: 13}})
	if got := find(res.Diagnostics, diag.CompositionTooManyReferences); len(got) != 1 || got[0].Severity != diag.SeverityError {
		t.Errorf("diagnostics = %v", res.Diagnostics)
	}
}

// Rule: the bytes read over all manifests are bounded.
func TestByteLimit(t *testing.T) {
	files := map[string]string{
		"knowledge.yaml": doc(includes("source: a.yaml", "source: b.yaml")),
		"a.yaml":         doc("", u("a")),
		"b.yaml":         doc("", u("b")),
	}
	total := int64(len(files["knowledge.yaml"]) + len(files["a.yaml"]) + len(files["b.yaml"]))
	if res := run(t, files, Options{Limits: Limits{MaxBytes: total}}); res.Manifest == nil {
		t.Errorf("refused at the limit: %v", res.Diagnostics)
	}
	res := run(t, files, Options{Limits: Limits{MaxBytes: total - 1}})
	if got := find(res.Diagnostics, diag.CompositionTooLarge); len(got) != 1 || got[0].Severity != diag.SeverityError {
		t.Errorf("diagnostics = %v", res.Diagnostics)
	}
	res = run(t, files, Options{Limits: Limits{MaxBytes: 10}})
	wantCodes(t, res, diag.CompositionTooLarge)
}

// Rule: a cancelled run stops with a coded error.
func TestCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(bg)
	cancel()
	files := map[string]string{"knowledge.yaml": doc(includes("source: a.yaml")), "a.yaml": doc("", u("a"))}
	res := Compose(ctx, newMem(files), "knowledge.yaml", Options{})
	checkInvariants(t, res)
	wantCodes(t, res, diag.CompositionCancelled)
}

// Hostile input: one file included ten thousand times is refused before it
// is merged once more than the limit allows.
func TestHostileTenThousandIncludesOfOneFile(t *testing.T) {
	var b strings.Builder
	b.WriteString("kcp_version: \"0.34\"\nproject: p\ncomposition:\n  includes:\n")
	for i := 0; i < 10000; i++ {
		fmt.Fprintf(&b, "    - source: base.yaml\n      as: p%d\n", i)
	}
	loader := newMem(map[string]string{"knowledge.yaml": b.String(), "base.yaml": doc("", u("a"), u("b"))})
	start := time.Now()
	res := Compose(bg, loader, "knowledge.yaml", Options{})
	checkInvariants(t, res)
	if got := find(res.Diagnostics, diag.CompositionTooManyIncludes); len(got) != 1 {
		t.Errorf("diagnostics = %v", codesOf(res.Diagnostics))
	}
	if loader.reads["base.yaml"] != 1 || len(res.Includes) != DefaultMaxIncludes {
		t.Errorf("reads = %d, includes resolved = %d", loader.reads["base.yaml"], len(res.Includes))
	}
	if elapsed := time.Since(start); elapsed > 20*time.Second {
		t.Errorf("took %s", elapsed)
	}
}

// Hostile input: a chain far deeper than the limit stops at the limit.
func TestHostileDeepChain(t *testing.T) {
	loader := newMem(chain(500))
	res := Compose(bg, loader, "n0.yaml", Options{})
	checkInvariants(t, res)
	if got := find(res.Diagnostics, diag.CompositionTooDeep); len(got) != 1 || res.Manifest != nil {
		t.Errorf("diagnostics = %v", codesOf(res.Diagnostics))
	}
	if len(res.Sources) != DefaultMaxDepth+1 {
		t.Errorf("%d manifests were read, want %d", len(res.Sources), DefaultMaxDepth+1)
	}
}

// Hostile input: a wide diamond. Every branch reaches the same large
// manifest; it is read once, and the units it would multiply into are
// refused by the unit limit.
func TestHostileWideDiamond(t *testing.T) {
	const width = 20
	files := map[string]string{}
	entries := make([]string, width)
	for i := range entries {
		name := fmt.Sprintf("branch%d.yaml", i)
		entries[i] = fmt.Sprintf("source: %s\nas: b%d", name, i)
		files[name] = doc(includes("source: shared.yaml"))
	}
	units := make([]string, 300)
	for i := range units {
		units[i] = u(fmt.Sprintf("u%d", i))
	}
	files["knowledge.yaml"] = doc(includes(entries...))
	files["shared.yaml"] = doc("", units...)

	loader := newMem(files)
	res := Compose(bg, loader, "knowledge.yaml", Options{})
	checkInvariants(t, res)
	if res.Manifest == nil || len(res.Manifest.Units.Value()) != width*len(units) || loader.reads["shared.yaml"] != 1 {
		t.Fatalf("units = %d, reads = %d, %v", len(ids(res)), loader.reads["shared.yaml"], codesOf(res.Diagnostics))
	}
	// Under a limit below what the diamond multiplies into, it is refused.
	res = Compose(bg, newMem(files), "knowledge.yaml", Options{Limits: Limits{MaxUnits: 5000}})
	checkInvariants(t, res)
	if !diag.Has(res.Diagnostics, diag.CompositionTooManyUnits) {
		t.Errorf("diagnostics = %v", codesOf(res.Diagnostics))
	}
}

// Hostile input: a few kilobytes that multiply. Every level includes the
// next ten times under ten prefixes, over a leaf that has relationships and
// excludes its only unit, so the relationships grow tenfold per level while no
// unit is counted. The reference limit stops it.
func TestHostileRelationshipsMultiply(t *testing.T) {
	files := map[string]string{}
	for level := 0; level < 5; level++ {
		entries := make([]string, 10)
		for i := range entries {
			entries[i] = fmt.Sprintf("source: n%d.yaml\nas: p%d", level+1, i)
		}
		files[fmt.Sprintf("n%d.yaml", level)] = doc(includes(entries...))
	}
	var rels strings.Builder
	rels.WriteString("relationships:\n")
	for i := 0; i < 20; i++ {
		fmt.Fprintf(&rels, "  - from: a%d\n    to: b%d\n    type: context\n", i, i)
	}
	files["n5.yaml"] = doc(rels.String() + includes("source: unit.yaml") + "  excludes:\n    - id: a\n")
	files["unit.yaml"] = doc("", u("a"))
	res := Compose(bg, newMem(files), "n0.yaml", Options{})
	checkInvariants(t, res)
	if !diag.Has(res.Diagnostics, diag.CompositionTooManyReferences) {
		t.Errorf("diagnostics = %v", codesOf(res.Diagnostics))
	}
}

// Hostile input: one unit with a long depends_on list, multiplied through
// prefixed includes. Each merge copies the list, so the entries are counted.
func TestHostileReferenceListsMultiply(t *testing.T) {
	files := map[string]string{}
	for level := 0; level < 5; level++ {
		entries := make([]string, 6)
		for i := range entries {
			entries[i] = fmt.Sprintf("source: n%d.yaml\nas: p%d", level+1, i)
		}
		files[fmt.Sprintf("n%d.yaml", level)] = doc(includes(entries...))
	}
	deps := make([]string, 1000)
	for i := range deps {
		deps[i] = fmt.Sprintf("d%d", i)
	}
	files["n5.yaml"] = doc("", u("a", "depends_on: ["+strings.Join(deps, ", ")+"]"))
	res := Compose(bg, newMem(files), "n0.yaml", Options{})
	checkInvariants(t, res)
	if !diag.Has(res.Diagnostics, diag.CompositionTooManyReferences) {
		t.Errorf("diagnostics = %v", codesOf(res.Diagnostics))
	}
}

// Hostile input: thirty-five thousand overrides of one unit, about what
// fits in a file of the default size. The list of
// overridden fields grows by one entry for each, and is not copied for
// each.
func TestHostileManyOverridesOfOneUnit(t *testing.T) {
	const n = 35000
	var b strings.Builder
	b.WriteString("composition:\n  includes:\n    - source: base.yaml\n  overrides:\n")
	for i := 0; i < n; i++ {
		b.WriteString("    - {id: a, scope: global}\n")
	}
	files := map[string]string{"knowledge.yaml": doc(b.String()), "base.yaml": doc("", u("a"))}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	res := ok(t, files)
	runtime.ReadMemStats(&after)
	if _, p := unitOf(t, res, "a"); len(p.Overridden) != n {
		t.Errorf("%d overridden fields, want %d", len(p.Overridden), n)
	}
	// Copying the list for every override allocates n*n/2 strings, more
	// than 9 GiB here.
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 2<<30 {
		t.Errorf("%d MiB allocated", allocated>>20)
	}
}

// Hostile input: an included manifest writes an id with a colon, so that it
// equals the prefixed id of a unit of another include. The composition is
// refused (finding K20): later wins is a rule for ids that are the author's
// own, and this one lies in the namespace of another include.
func TestHostilePrefixCollision(t *testing.T) {
	files := map[string]string{
		"knowledge.yaml": doc(includes("source: platform.yaml\nas: platform", "source: other.yaml")),
		"platform.yaml":  doc("", u("deploy", "access: restricted")),
		"other.yaml":     doc("", "  - id: \"platform:deploy\"\n    path: d.md\n    intent: \"x\"\n    scope: global\n    audience: [agent]\n"),
	}
	refused := find(run(t, files).Diagnostics, diag.CompositionIDInvalid)
	if len(refused) != 1 || refused[0].Unit != "platform:deploy" || refused[0].Source != "other.yaml" {
		t.Errorf("diagnostics = %v", refused)
	}
	// Two valid prefixes can never collide: a prefix holds no colon.
	files["knowledge.yaml"] = doc(includes("source: platform.yaml\nas: \"a:b\""))
	if res := run(t, files); !diag.Has(res.Diagnostics, diag.CompositionPrefixInvalid) {
		t.Errorf("diagnostics = %v", res.Diagnostics)
	}
}

// Hostile input: thousands of overrides and excludes that name nothing give
// a bounded list of diagnostics.
func TestHostileManyUnknownTargets(t *testing.T) {
	var b strings.Builder
	b.WriteString("composition:\n  includes:\n    - source: base.yaml\n  overrides:\n")
	for i := 0; i < 3000; i++ {
		fmt.Fprintf(&b, "    - id: missing%d\n      intent: \"x\"\n", i)
	}
	b.WriteString("  excludes:\n")
	for i := 0; i < 3000; i++ {
		fmt.Fprintf(&b, "    - id: gone%d\n", i)
	}
	res := ok(t, map[string]string{"knowledge.yaml": doc(b.String()), "base.yaml": doc("", u("a"))})
	if len(res.Diagnostics) > 1000 || !diag.Has(res.Diagnostics, diag.DiagnosticsTruncated) {
		t.Errorf("%d diagnostics, truncated %v", len(res.Diagnostics), diag.Has(res.Diagnostics, diag.DiagnosticsTruncated))
	}
	wantIDs(t, res, "a")
}

// Hostile input: an exclude removes a unit that a playbook, a dependency
// and a supersession all rest on. The composition succeeds, the references
// are left naming no unit, and one warning names the excluded unit.
func TestHostileExcludeOfAUnitOthersDependOn(t *testing.T) {
	files := map[string]string{
		"knowledge.yaml": doc(includes("source: base.yaml\nas: p") + "  excludes:\n    - id: p:core\n"),
		"base.yaml": doc("", u("core", "kind: skill"),
			u("flow", "kind: playbook", "steps:\n  - id: s\n    uses: core"),
			u("needs", "depends_on: [core]"), u("old", "temporal:\n  superseded_by: core"),
			u("short", "hints:\n  summary_of: core")),
	}
	res := ok(t, files)
	wantIDs(t, res, "p:flow", "p:needs", "p:old", "p:short")
	got := find(res.Diagnostics, diag.CompositionExcludeReferenced)
	if len(got) != 1 || got[0].Unit != "p:core" || !strings.Contains(got[0].Message, "and more") {
		t.Errorf("diagnostics = %v", res.Diagnostics)
	}
	if flow, _ := unitOf(t, res, "p:flow"); flow.Steps.Value()[0].Uses.Value() != "p:core" {
		t.Error("the step was rewritten")
	}
}

// Rule (K10): the work of the overrides is linear in the bytes of the
// manifests. The files are near the size limit for one manifest and take
// minutes when each override costs the size of the unit; the memory a run
// allocates is measured, and not the time, so the answer is the same on
// every machine.
func TestManyOverridesOfOneLargeUnit(t *testing.T) {
	const n = 12_000
	var list, lines strings.Builder
	for i := range n {
		fmt.Fprintf(&list, "r%d,", i)
		fmt.Fprintf(&lines, "    - {id: a, intent: x, x%d: 1, not_for_strict: true}\n", i)
	}
	long := "[" + list.String() + "]"
	files := map[string]string{
		"knowledge.yaml": doc(includes("source: base.yaml") + "  overrides:\n" + lines.String()),
		"base.yaml": doc("", u("a", "not_for: "+long, "not_for_strict: true", "requires_capabilities: "+long,
			"compliance: {regulations: "+long+", data_residency: "+long+"}", "indexing: {allow: "+long+"}")),
	}
	size := len(files["knowledge.yaml"]) + len(files["base.yaml"])
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	res := ok(t, files)
	runtime.ReadMemStats(&after)
	if used := int(after.TotalAlloc - before.TotalAlloc); used > 400*size {
		t.Errorf("%d bytes allocated for %d bytes of input", used, size)
	}
	if a, _ := unitOf(t, res, "a"); len(a.Extra) != n {
		t.Errorf("%d unknown fields, want %d", len(a.Extra), n)
	}
}
