package compose

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
	"github.com/descoped/dkcp/validate"
)

// One test for each confirmed defect of the review of this package
// (docs/findings-inbox/compose-review.md). Each fails until the defect is
// fixed.

// reviewOverride is a composition of base.yaml with one override of unit a.
func reviewOverride(fields, unit string) map[string]string {
	return map[string]string{
		"knowledge.yaml": doc(includes("source: base.yaml") + "  overrides:\n    - id: a\n      " +
			strings.ReplaceAll(fields, "\n", "\n      ") + "\n"),
		"base.yaml": doc("", u("a", unit), u("b")),
	}
}

func reviewIDs(resp query.Response) []string {
	var out []string
	if resp.Error != nil {
		out = append(out, "error "+string(resp.Error.Code))
	}
	for _, r := range resp.Results {
		out = append(out, r.UnitID)
	}
	return out
}

// R1. A unit that states "restricted" under a root visibility default of
// "public" is restricted in its own manifest and public in the composed
// one, so a query with a ceiling returns it.
func TestReviewRootVisibilityLowersASensitivity(t *testing.T) {
	base := doc("visibility:\n  default: public\n", u("a", "sensitivity: restricted"))
	ask := query.Request{Now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Terms: []string{"what"}, SensitivityMax: "public"}

	alone, _ := manifest.Parse([]byte(base), document.Limits{})
	if got := reviewIDs(query.Run(alone, ask)); len(got) != 0 {
		t.Fatalf("the manifest on its own returns %v under a ceiling of public", got)
	}
	for name, files := range map[string]map[string]string{
		"an included unit": {"knowledge.yaml": doc(includes("source: base.yaml")), "base.yaml": base},
		"a unit of the composing manifest": {
			"knowledge.yaml": strings.Replace(base, "visibility:", includes("source: other.yaml")+"visibility:", 1),
			"other.yaml":     doc("", u("z", "sensitivity: restricted"))},
	} {
		res := ok(t, files)
		if got := reviewIDs(query.Run(res.Manifest, ask)); len(got) != 0 {
			t.Errorf("%s: the composed manifest returns %v under a ceiling of public", name, got)
		}
	}
}

// R2. A sensitivity that cannot be read is above every ceiling in the
// manifest that wrote it, and at "restricted" in the composed one.
func TestReviewUnreadableSensitivityBecomesKnown(t *testing.T) {
	for name, base := range map[string]string{
		"root compliance": doc("compliance:\n  sensitivity: secret\n", u("a")),
		"root visibility": doc("visibility:\n  default: secret\n", u("a")),
		"unit compliance": doc("", u("a", "compliance:\n  sensitivity: secret")),
	} {
		alone, _ := manifest.Parse([]byte(base), document.Limits{})
		if level, known := alone.SensitivityForCeiling(&alone.Units.Value()[0]); known {
			t.Fatalf("%s: known as %s in its own manifest", name, level)
		}
		res := ok(t, map[string]string{"knowledge.yaml": doc(includes("source: base.yaml")), "base.yaml": base})
		un, _ := unitOf(t, res, "a")
		if level, known := res.Manifest.SensitivityForCeiling(un); known {
			t.Errorf("%s: the composed manifest gives the sensitivity as %s", name, level)
		}
	}
}

// R3. A unit that states "public" under a root compliance.sensitivity of
// "restricted" is public in its own manifest and restricted in the composed
// one, so a query no longer finds it.
func TestReviewRootComplianceRaisesASensitivity(t *testing.T) {
	base := doc("compliance:\n  sensitivity: restricted\n", u("a", "sensitivity: public"))
	alone, _ := manifest.Parse([]byte(base), document.Limits{})
	want, _ := alone.SensitivityForCeiling(&alone.Units.Value()[0])
	res := ok(t, map[string]string{"knowledge.yaml": doc(includes("source: base.yaml")), "base.yaml": base})
	un, _ := unitOf(t, res, "a")
	if got, _ := res.Manifest.SensitivityForCeiling(un); got != want {
		t.Errorf("the ceiling of the unit is %q in the composed manifest and %q in its own", got, want)
	}
}

// reviewMiddle includes base.yaml, declares no unit and states head.
func reviewMiddle(head string) map[string]string {
	return map[string]string{
		"knowledge.yaml": doc(includes("source: middle.yaml")),
		"middle.yaml":    doc(head + includes("source: base.yaml")),
		"base.yaml":      doc("", u("a", "access: restricted")),
	}
}

// R4. The attestation requirement of an included manifest that itself only
// composes is lost without a word: only the manifest that declares a unit
// is asked.
func TestReviewAttestationOfAComposingIncludeIsLost(t *testing.T) {
	files := reviewMiddle("trust:\n  agent_requirements:\n    require_attestation: true\n")
	middle := Compose(bg, newMem(files), "middle.yaml", Options{})
	if middle.Manifest == nil || !requiresAttestation(middle.Manifest) {
		t.Fatal("middle.yaml composed on its own does not require attestation")
	}
	composing := files["middle.yaml"]
	for name, unit := range map[string]string{"with no unit of its own": "", "with a public unit of its own": "units:\n" + u("m")} {
		files["middle.yaml"] = composing + unit
		res := run(t, files)
		if !diag.Has(res.Diagnostics, diag.CompositionAttestationLost) {
			t.Errorf("the requirement of middle.yaml, %s, is gone: %v", name, res.Diagnostics)
		}
	}
}

// R4 as well: the root statements that are only reported.
func TestReviewRootStatementsOfAComposingIncludeAreLost(t *testing.T) {
	res := run(t, reviewMiddle("trust:\n  audit:\n    agent_must_log: true\n"+
		"grant_ceiling:\n  sources:\n    - id: s\n      authority_level: observe\n"))
	if !diag.Has(res.Diagnostics, diag.CompositionRootNotCarried) {
		t.Errorf("trust.audit and grant_ceiling of middle.yaml are gone: %v", res.Diagnostics)
	}
}

// R5. A composing manifest that requires attestation and names nobody who
// may give it is taken to keep the included manifest's list of providers or
// its attestation URL.
func TestReviewAttesterListIsLost(t *testing.T) {
	requires := "trust:\n  agent_requirements:\n    require_attestation: true\n"
	for _, narrows := range []string{"    trusted_providers: [x.example]\n", "    attestation_url: \"https://a.example/attest\"\n"} {
		res := run(t, map[string]string{
			"knowledge.yaml": doc(requires + includes("source: base.yaml")),
			"base.yaml":      doc(requires+narrows, u("a", "access: restricted")),
		})
		if !diag.Has(res.Diagnostics, diag.CompositionAttestationLost) {
			t.Errorf("%q is gone from the composed manifest: %v", strings.TrimSpace(narrows), res.Diagnostics)
		}
	}
}

// R6. The key set that verifies the answer of the attestation URL can be
// replaced by the composing manifest.
func TestReviewAttestationKeySetIsReplaced(t *testing.T) {
	requires := "trust:\n  agent_requirements:\n    require_attestation: true\n    attestation_url: \"https://a.example/attest\"\n"
	res := run(t, map[string]string{
		"knowledge.yaml": doc(requires + "    attestation_jwks: \"https://b.example/jwks\"\n" + includes("source: base.yaml")),
		"base.yaml":      doc(requires+"    attestation_jwks: \"https://a.example/jwks\"\n", u("a", "access: restricted")),
	})
	if !diag.Has(res.Diagnostics, diag.CompositionAttestationLost) {
		t.Errorf("another key set verifies the attestation: %v", res.Diagnostics)
	}
}

// R7. Overrides that make a unit more permissive and are not reported.
func TestReviewOverrideWidensWithoutAReport(t *testing.T) {
	for _, tc := range []struct{ name, unit, override string }{
		{"a visibility block lowers the ceiling", "sensitivity: restricted", "visibility:\n  default: public"},
		{"a visibility condition grants", "authority:\n  modify: denied",
			"visibility:\n  conditions:\n    - when:\n        agent_role: [any]\n      then:\n        authority:\n          modify: initiative"},
		{"the higher of two sensitivities is removed", "sensitivity: internal\ncompliance:\n  sensitivity: restricted",
			"compliance:\n  regulations: [GDPR]"},
		{"a superseded unit is active again", "temporal:\n  valid_from: \"2020-01-01\"\n  superseded_by: b",
			"temporal:\n  valid_from: \"2020-01-01\""},
		{"a stale unit is no longer blocked", "freshness_policy:\n  max_age_days: 5\n  on_stale: block",
			"freshness_policy:\n  max_age_days: 5"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := ok(t, reviewOverride(tc.override, tc.unit))
			if !diag.Has(res.Diagnostics, diag.CompositionOverrideWidens) {
				t.Errorf("not reported: %v", res.Diagnostics)
			}
		})
	}
}

// R8. A limit that an override writes and that cannot be read is left out,
// where the same value on a unit denies: a query serves no unit whose
// requires_capabilities cannot be read, and a content_hash that cannot be
// read is an error.
func TestReviewUnreadableLimitOnAnOverrideIsDropped(t *testing.T) {
	for field, invalid := range map[string]func(*manifest.Unit) bool{
		"requires_capabilities: admin": func(un *manifest.Unit) bool { return un.RequiresCapabilities.IsInvalid() },
		"content_hash: \"sha256:00\"":  func(un *manifest.Unit) bool { return un.ContentHash.IsInvalid() },
	} {
		res := run(t, reviewOverride(field, "license: MIT"))
		if diag.Has(res.Diagnostics, diag.CompositionEntryMalformed) {
			continue // refused, as an exclude that cannot be read is (K17)
		}
		if un, _ := unitOf(t, res, "a"); !invalid(un) {
			t.Errorf("%s: the unit has no such limit and the composition does not say so: %v", field, res.Diagnostics)
		}
	}
}

// R9. external_depends_on written by an override of an included manifest
// is carried, and its manifest id then names an entry of the composing
// manifest.
func TestReviewExternalDependencyOfAnOverrideIsCaptured(t *testing.T) {
	block := func(host string) string {
		return "manifests:\n  - id: peer\n    url: \"https://" + host + "/knowledge.yaml\"\n"
	}
	res := ok(t, map[string]string{
		"knowledge.yaml": doc(block("other.example") + includes("source: middle.yaml")),
		"middle.yaml": doc(block("meant.example") + includes("source: base.yaml") +
			"  overrides:\n    - id: a\n      external_depends_on:\n        - manifest: peer\n          unit: x\n"),
		"base.yaml": doc("", u("a")),
	})
	un, _ := unitOf(t, res, "a")
	if un.ExternalDependsOn.IsSet() {
		t.Errorf("the entry names the peer of knowledge.yaml, not the peer of middle.yaml that it was written for: %v", res.Diagnostics)
	}
	if !diag.Has(res.Diagnostics, diag.CompositionExternalDropped) {
		t.Errorf("nothing is reported: %v", res.Diagnostics)
	}
}

// R10. Units that cannot be read are left out of the composition, and the
// composed manifest is valid. One of them may have been the replacement of
// an included unit.
func TestReviewUnreadableUnitsAreLeftOut(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"the units of the composing manifest": {
			"knowledge.yaml": doc(includes("source: base.yaml") + "units:\n  id: a\n  access: restricted\n"),
			"base.yaml":      doc("", u("a"))},
		"the units of an included manifest": {
			"knowledge.yaml": doc(includes("source: base.yaml"), u("k")),
			"base.yaml":      doc("units:\n  id: a\n")},
		"one unit of an included manifest": {
			"knowledge.yaml": doc(includes("source: base.yaml")),
			"base.yaml":      doc("", u("a"), "  - b\n")},
	} {
		broken := "knowledge.yaml"
		if !strings.Contains(name, "composing") {
			broken = "base.yaml"
		}
		alone, _ := manifest.Parse([]byte(files[broken]), document.Limits{})
		if !diag.HasErrors(validate.Validate(alone, validate.Options{})) {
			t.Fatalf("%s: the file is valid on its own", name)
		}
		res := run(t, files)
		if res.Manifest != nil && !diag.HasErrors(validate.Validate(res.Manifest, validate.Options{QualifiedIDs: true})) {
			t.Errorf("%s: the composed manifest %v is valid: %v", name, ids(res), res.Diagnostics)
		}
	}
}

// R11. The work of the overrides grows with their number times the size of
// the unit, and a cancelled run is not noticed on the way.
func TestReviewOverridesCostQuadraticWork(t *testing.T) {
	for name, build := range map[string]func(n int) (overrides, unit string){
		"each override adds an unknown field": func(n int) (string, string) {
			var b strings.Builder
			for i := range n {
				fmt.Fprintf(&b, "    - {id: a, x%d: 1}\n", i)
			}
			return b.String(), "license: MIT"
		},
		"a long list that no override touches": func(n int) (string, string) {
			var list strings.Builder
			for i := range n {
				fmt.Fprintf(&list, "r%d,", i)
			}
			return strings.Repeat("    - {id: a, intent: x}\n", n), "compliance: {regulations: [" + list.String() + "]}"
		},
	} {
		// Memory allocated, and not time, so that the answer is the same on
		// every machine.
		cost := func(n int) uint64 {
			overrides, unit := build(n)
			files := map[string]string{
				"knowledge.yaml": doc(includes("source: base.yaml") + "  overrides:\n" + overrides), "base.yaml": doc("", u("a", unit))}
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			ok(t, files)
			runtime.ReadMemStats(&after)
			return after.TotalAlloc - before.TotalAlloc
		}
		if small, large := cost(500), cost(4000); large > 16*small {
			t.Errorf("%s: %d KiB for 500 overrides and %d KiB for 4000, %d times the work for 8 times the input",
				name, small>>10, large>>10, large/small)
		}
	}
}

// R12. "./a:b.md" is a file name (RFC 3986 §4.2). The composed manifest has
// "a:b.md", which begins with a scheme, and the validator refuses it.
func TestReviewPathWithAColonBecomesAScheme(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"knowledge.yaml": doc(includes("source: base.yaml")),
		"base.yaml":      strings.Replace(doc("", u("a")), "path: a.md", "path: \"./a:b.md\"", 1),
		"a:b.md":         "text",
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Skip("the file system has no such name: ", err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	alone, _ := manifest.Parse([]byte(files["base.yaml"]), document.Limits{})
	if ds := validate.Validate(alone, validate.Options{Root: root, ManifestPath: "base.yaml"}); diag.HasErrors(ds) {
		t.Fatalf("base.yaml is not valid on its own: %v", ds)
	}
	res := ok(t, files)
	if ds := validate.Validate(res.Manifest, validate.Options{Root: root, QualifiedIDs: true}); diag.HasErrors(ds) {
		t.Errorf("the composed manifest is refused: %v", diag.WithSeverity(ds, diag.SeverityError))
	}
}

// R13. The path of a remote unit that is not a URL reference is left as
// written, and then names a file of the composing manifest's own directory.
func TestReviewRemotePathNamesALocalFile(t *testing.T) {
	const remote = "https://x.example/k/knowledge.yaml"
	res := run(t, map[string]string{
		"knowledge.yaml": doc(includes("source: " + remote)),
		remote:           strings.Replace(doc("", u("a")), "path: a.md", "path: \"docs/100%.md\"", 1),
	})
	if res.Manifest == nil {
		return // refused is safe too
	}
	un, _ := unitOf(t, res, "a")
	if !strings.HasPrefix(un.Path.Value(), "https://x.example/k/docs/") {
		t.Errorf("the composed path is %q, a file beside knowledge.yaml", un.Path.Value())
	}
	if _, found := res.Location(0); !found {
		t.Error("the unit has no location")
	}
}

// Rule (K6): the composed manifest gives every unit that no override
// touched the sensitivity under a ceiling that its own manifest gives it.
// It fails for R1, R2 and R3 together. TestDefaultsAreResolvedWhereAUnitIsDeclared
// has no line for this value.
func TestReviewCeilingIsKeptByComposition(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	levels := append(slices.Clone(rvSensitivity), "secret")
	block := func(head string) string {
		if rng.Intn(2) == 0 {
			return ""
		}
		return fmt.Sprintf(head, levels[rng.Intn(len(levels))])
	}
	lower, higher, total := 0, 0, 0
	rank := func(level string, known bool) int {
		if !known {
			return 4
		}
		return slices.Index(rvSensitivity, level)
	}
	for range 2000 {
		base := doc(block("visibility:\n  default: %s\n")+block("compliance:\n  sensitivity: %s\n"),
			u("a", block("sensitivity: %s"), block("visibility:\n  default: %s"), block("compliance:\n  sensitivity: %s")))
		alone, _ := manifest.Parse([]byte(base), document.Limits{})
		want := rank(alone.SensitivityForCeiling(&alone.Units.Value()[0]))
		res := ok(t, map[string]string{"knowledge.yaml": doc(includes("source: base.yaml")), "base.yaml": base})
		got := rank(res.Manifest.SensitivityForCeiling(&res.Manifest.Units.Value()[0]))
		total++
		if got < want {
			lower++
		}
		if got > want {
			higher++
		}
	}
	if lower+higher > 0 {
		t.Errorf("of %d units, %d are below and %d above the ceiling their own manifest gives", total, lower, higher)
	}
}
