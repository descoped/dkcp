package conformance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/descoped/dkcp/compose"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/validate"
)

// The totals for manifest composition (SPEC §3.11) in the upstream suite at
// spec tag v0.34.0: it has no fixture for it. No YAML file under
// conformance/upstream/fixtures has a root composition block. The one file
// with the word in its name, eligibility/composition.yaml, is about how the
// eligibility rules of a playbook compose (RFC-0028); it is a validation
// pair and TestConformanceUpstream runs it.
//
// A change in these numbers means upstream added composition fixtures.
// Give them a runner; never adjust the numbers to make the test pass.
const (
	wantCompositionPassed  = 0
	wantCompositionFailed  = 0
	wantCompositionSkipped = 0
)

// rootComposition matches a composition key at the root of a manifest.
var rootComposition = regexp.MustCompile(`(?m)^composition[ \t]*:`)

// TestConformanceUpstreamComposition finds every upstream fixture whose
// manifest has a root composition block and runs it. A fixture with an
// expected file is judged by the code that judges the proposed composition
// cases; one without is skipped, by name, with the reason. The totals are
// asserted, so the day upstream adds such a fixture this test says so.
func TestConformanceUpstreamComposition(t *testing.T) {
	var passed, failed, skipped int
	for _, path := range fixtureFiles(t, fixturesDir) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !rootComposition.Match(data) {
			continue
		}
		name := filepath.ToSlash(strings.TrimPrefix(path, fixturesDir+string(filepath.Separator)))
		expectedPath := strings.TrimSuffix(path, ".yaml") + ".expected.json"
		if _, err := os.Stat(expectedPath); err != nil {
			skipped++
			t.Logf("SKIP %s: it has a composition block and no expected file to judge it by", name)
			continue
		}
		o := runComposition(filepath.Dir(path), filepath.Base(path), expectedPath, false)
		if len(o.failures) > 0 {
			failed++
			t.Errorf("FAIL %s\n        - %s", name, strings.Join(o.failures, "\n        - "))
			continue
		}
		passed++
		t.Logf("PASS %s%s", name, o.detail)
	}

	t.Logf("Results: %d passed, %d failed, %d skipped", passed, failed, skipped)
	if passed != wantCompositionPassed || failed != wantCompositionFailed || skipped != wantCompositionSkipped {
		t.Errorf("totals: %d passed, %d failed, %d skipped; want %d passed, %d failed, %d skipped",
			passed, failed, skipped, wantCompositionPassed, wantCompositionFailed, wantCompositionSkipped)
	}

	// The statement above about the one file with the word in its name.
	data, err := os.ReadFile(filepath.Join(fixturesDir, "eligibility", "composition.yaml"))
	if err != nil {
		t.Fatalf("the fixture that the note above names is gone: %v", err)
	}
	if rootComposition.Match(data) {
		t.Error("eligibility/composition.yaml now has a composition block; the note above is out of date")
	}
}

const proposedCompositionDir = "proposed/composition"

// The totals for the proposed composition cases, with the meaning of the
// totals for the proposed validation pairs: an open case is run and
// reported and never fails the test, and its count is asserted so that a
// change in what this implementation does with an open question is seen.
//
// A case that departs is different: the text settles the question, and the
// case proposes another answer on purpose and says why in its _note. It is
// counted apart, so that the number of open questions holds only questions.
//
// A change in these numbers means a case or the implementation changed.
// Find out which; never adjust the numbers, or a case, to make the test
// pass.
const (
	wantProposedCompositionPassed        = 9
	wantProposedCompositionOpenAgreeing  = 62
	wantProposedCompositionDeparting     = 2
	wantProposedCompositionOpenDiffering = 0
	wantProposedCompositionFailed        = 0
)

// TestConformanceProposedComposition runs every case under
// conformance/proposed/composition. A case is a directory with the
// composing manifest, the manifests it includes and expected.json; the
// format is in the README of that directory.
func TestConformanceProposedComposition(t *testing.T) {
	entries, err := os.ReadDir(proposedCompositionDir)
	if err != nil {
		t.Fatal(err)
	}
	var passed, openAgreeing, openDiffering, departing, failed int
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		dir := filepath.Join(proposedCompositionDir, name)
		o := runComposition(dir, "knowledge.yaml", filepath.Join(dir, "expected.json"), true)
		switch {
		case o.open && len(o.failures) == 0:
			openAgreeing++
			t.Logf("OPEN, agrees  %s%s", name, o.detail)
		case o.open:
			openDiffering++
			t.Logf("OPEN, differs %s\n        - %s", name, strings.Join(o.failures, "\n        - "))
		case len(o.failures) > 0:
			failed++
			t.Errorf("FAIL %s\n        - %s", name, strings.Join(o.failures, "\n        - "))
		case o.departs:
			departing++
			t.Logf("DEPARTS, agrees %s%s", name, o.detail)
		default:
			passed++
			t.Logf("PASS %s%s", name, o.detail)
		}
	}

	t.Logf("Results: %d passed, %d open and agreeing, %d open and differing, %d departing from the text, %d failed",
		passed, openAgreeing, openDiffering, departing, failed)
	if departing != wantProposedCompositionDeparting {
		t.Errorf("%d cases depart from the text, want %d", departing, wantProposedCompositionDeparting)
	}
	if failed != wantProposedCompositionFailed {
		t.Errorf("%d cases failed, want %d", failed, wantProposedCompositionFailed)
	}
	if passed != wantProposedCompositionPassed || openAgreeing != wantProposedCompositionOpenAgreeing ||
		openDiffering != wantProposedCompositionOpenDiffering {
		t.Errorf("totals: %d passed, %d open and agreeing, %d open and differing; want %d, %d and %d",
			passed, openAgreeing, openDiffering,
			wantProposedCompositionPassed, wantProposedCompositionOpenAgreeing, wantProposedCompositionOpenDiffering)
	}
}

// compositionExpected is the expected.json of a composition case. The keys
// valid, unit_count, relationship_count, values, warnings and _note are
// upstream's; warning_count, effective and _open are those of the proposed
// validation pairs; the rest are defined in
// conformance/proposed/composition/README.md.
type compositionExpected struct {
	Entry   string `json:"entry"`
	Options struct {
		KeepFailedIncludesAsPointers bool `json:"keep_failed_includes_as_pointers"`
	} `json:"options"`
	Error             string         `json:"error"`
	Valid             *bool          `json:"valid"`
	UnitCount         *int           `json:"unit_count"`
	RelationshipCount *int           `json:"relationship_count"`
	Values            map[string]any `json:"values"`
	Warnings          *[]any         `json:"warnings"`
	WarningCount      *int           `json:"warning_count"`
	Effective         map[string]any `json:"effective"`
	// Ceiling has null for a unit whose sensitivity is unknown.
	Ceiling map[string]*string `json:"ceiling"`
	Units   *[]struct {
		ID        string  `json:"id"`
		From      string  `json:"from"`
		Integrity string  `json:"integrity"`
		Path      *string `json:"path"`
		Location  *string `json:"location"`
	} `json:"units"`
	Includes *[]struct {
		Source    string `json:"source"`
		Integrity string `json:"integrity"`
		Pointer   bool   `json:"pointer"`
	} `json:"includes"`
	Codes   *[]string `json:"codes"`
	Cycle   *[]string `json:"cycle"`
	Finding []string  `json:"_finding"`
	Open    bool      `json:"_open"`
	Departs bool      `json:"_departs"`
}

// findingName is the form of a finding a case may name: K1 to K99 of
// section 16 of docs/spec-findings.md, or a finding of an earlier section.
var findingName = regexp.MustCompile(`^[A-Z]{1,2}[0-9]{1,2}$`)

// runComposition judges one composition case: the manifest entry in dir,
// against the expected file. The directory is the root that no include may
// leave. With proposed set, the case must name the finding it pins.
//
// The steps:
//
//  1. The composition is resolved with the default limits, with no signer
//     check and with a loader that reads files under dir only, so a remote
//     source is refused. options.keep_failed_includes_as_pointers sets the
//     option of that name; no other option is set.
//  2. If error is present, the composition must fail with that code among
//     its errors. Only includes, codes and cycle are compared besides.
//  3. Otherwise the composition must succeed. The composed manifest is
//     validated, with prefixed unit ids accepted.
//  4. valid, unit_count, relationship_count, values, warnings,
//     warning_count and effective are judged as in a validation pair, on
//     the composed manifest.
//  5. units is the list of units in order: id, the manifest it comes from,
//     and, when given, its integrity state, its path and its location.
//  6. includes is the list of include entries in the order of the
//     resolution: the source as written, its integrity state, and whether
//     the entry was kept as a pointer.
//  7. codes is the code of every error and every warning, of the
//     composition and of the validation, sorted.
//  8. ceiling is, by unit id, the sensitivity that a ceiling is compared
//     with (SPEC §4.12, §4.16), or null when it is unknown.
//  9. cycle is the list of the members of the include cycle.
func runComposition(dir, entry, expectedPath string, proposed bool) outcome {
	raw, err := os.ReadFile(expectedPath)
	if err != nil {
		return outcome{failures: []string{"cannot read expected: " + err.Error()}}
	}
	var exp compositionExpected
	if err := json.Unmarshal(raw, &exp); err != nil {
		return outcome{failures: []string{"cannot read expected: " + err.Error()}}
	}
	o := outcome{open: exp.Open, departs: exp.Departs}
	fail := func(format string, args ...any) { o.failures = append(o.failures, fmt.Sprintf(format, args...)) }
	if proposed {
		if exp.Open && exp.Departs {
			fail("_departs: a case is open or departs from the text, and not both")
		}
		if len(exp.Finding) == 0 {
			fail("_finding: the case names no finding")
		}
		for _, name := range exp.Finding {
			if !findingName.MatchString(name) {
				fail("_finding: %q is not the name of a finding", name)
			}
		}
	}
	if exp.Entry != "" {
		entry = exp.Entry
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return outcome{open: exp.Open, failures: []string{"cannot open the case: " + err.Error()}}
	}
	defer root.Close()
	res := compose.Compose(context.Background(), compose.NewRootLoader(root, document.Limits{}), entry,
		compose.Options{KeepFailedIncludesAsPointers: exp.Options.KeepFailedIncludesAsPointers})

	all := append([]diag.Diagnostic{}, res.Diagnostics...)
	if res.Manifest != nil {
		all = append(all, validate.Validate(res.Manifest, validate.Options{QualifiedIDs: true})...)
	}
	errs := diag.WithSeverity(all, diag.SeverityError)
	warnings := diag.WithSeverity(all, diag.SeverityWarning)

	if exp.Includes != nil {
		if len(res.Includes) != len(*exp.Includes) {
			fail("includes: expected %d entries, got %d", len(*exp.Includes), len(res.Includes))
		} else {
			for i, want := range *exp.Includes {
				got := res.Includes[i]
				if got.Ref != want.Source || got.Integrity.String() != want.Integrity || got.Pointer != want.Pointer {
					fail("includes[%d]: expected %s (%s, pointer %v), got %s (%s, pointer %v)",
						i, want.Source, want.Integrity, want.Pointer, got.Ref, got.Integrity, got.Pointer)
				}
			}
		}
	}
	if exp.Codes != nil {
		var got []string
		for _, d := range append(append([]diag.Diagnostic{}, errs...), warnings...) {
			got = append(got, string(d.Code))
		}
		sort.Strings(got)
		want := append([]string{}, *exp.Codes...)
		sort.Strings(want)
		if strings.Join(got, " ") != strings.Join(want, " ") {
			fail("codes: expected %v, got %v", want, got)
		}
	}
	if exp.Cycle != nil && strings.Join(res.Cycle, " ") != strings.Join(*exp.Cycle, " ") {
		fail("cycle: expected %v, got %v", *exp.Cycle, res.Cycle)
	}

	if exp.Error != "" {
		switch {
		case res.Manifest != nil:
			fail("error: expected %s, and the composition succeeded", exp.Error)
		case !diag.Has(errs, diag.Code(exp.Error)):
			fail("error: expected %s, got %v", exp.Error, errs)
		default:
			o.detail = fmt.Sprintf(" (refused as expected: %s)", exp.Error)
		}
		return o
	}
	if res.Manifest == nil {
		fail("the composition failed: %v", errs)
		return o
	}

	if exp.Valid != nil {
		if valid := len(errs) == 0; valid != *exp.Valid {
			fail("valid: expected %v, got %v (errors: %v)", *exp.Valid, valid, errs)
		}
	}
	composed := res.Manifest.Map()
	if exp.UnitCount != nil {
		if got := listLen(composed["units"]); got != *exp.UnitCount {
			fail("unit_count: expected %d, got %d", *exp.UnitCount, got)
		}
	}
	if exp.RelationshipCount != nil {
		if got := listLen(composed["relationships"]); got != *exp.RelationshipCount {
			fail("relationship_count: expected %d, got %d", *exp.RelationshipCount, got)
		}
	}
	for _, p := range sortedKeys(exp.Values) {
		want := exp.Values[p]
		got, ok := resolvePath(composed, p)
		switch {
		case !ok:
			fail("values[%s]: path does not resolve", p)
		case !sameValue(got, want):
			fail("values[%s]: expected %#v (%T), got %#v (%T)", p, want, want, got, got)
		}
	}
	if exp.Warnings != nil && len(*exp.Warnings) > 0 && len(warnings) == 0 {
		fail("expected warnings to be non-empty")
	}
	if exp.WarningCount != nil && len(warnings) != *exp.WarningCount {
		fail("warning_count: expected %d, got %d (%v)", *exp.WarningCount, len(warnings), warnings)
	}
	if len(exp.Effective) > 0 {
		view := effectiveView(res.Manifest)
		for _, p := range sortedKeys(exp.Effective) {
			want := exp.Effective[p]
			got, ok := resolvePath(view, p)
			switch {
			case !ok:
				fail("effective[%s]: path does not resolve", p)
			case !sameValue(got, want):
				fail("effective[%s]: expected %#v (%T), got %#v (%T)", p, want, want, got, got)
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(exp.Ceiling)) {
		units := res.Manifest.Units.Value()
		i := slices.IndexFunc(units, func(u manifest.Unit) bool { return u.ID.Value() == id })
		if i < 0 {
			fail("ceiling[%s]: no such unit", id)
			continue
		}
		got, want := "unknown", "unknown"
		if level, known := res.Manifest.SensitivityForCeiling(&units[i]); known {
			got = level
		}
		if exp.Ceiling[id] != nil {
			want = *exp.Ceiling[id]
		}
		if got != want {
			fail("ceiling[%s]: expected %s, got %s", id, want, got)
		}
	}
	if exp.Units != nil {
		units := res.Manifest.Units.Value()
		if len(units) != len(*exp.Units) {
			ids := make([]string, len(units))
			for i := range units {
				ids[i] = units[i].ID.Value()
			}
			fail("units: expected %d units, got %v", len(*exp.Units), ids)
		} else {
			for i, want := range *exp.Units {
				p := res.Units[i]
				if got := units[i].ID.Value(); got != want.ID {
					fail("units[%d].id: expected %s, got %s", i, want.ID, got)
				}
				if got := res.Sources[p.Source].ID.Name; got != want.From {
					fail("units[%d].from: expected %s, got %s", i, want.From, got)
				}
				if want.Integrity != "" && p.Integrity.String() != want.Integrity {
					fail("units[%d].integrity: expected %s, got %s", i, want.Integrity, p.Integrity)
				}
				if want.Path != nil && units[i].Path.Value() != *want.Path {
					fail("units[%d].path: expected %s, got %s", i, *want.Path, units[i].Path.Value())
				}
				if want.Location != nil {
					if where, _ := res.Location(i); where.Name != *want.Location {
						fail("units[%d].location: expected %s, got %s", i, *want.Location, where.Name)
					}
				}
			}
		}
	}
	return o
}

// TestCompositionRunnerSeesDifferences holds the runner to its own steps:
// a case whose expected file is wrong in one key fails on that key, and the
// same case with the right values passes. Without it, a runner that
// compared nothing would report every case as passed.
func TestCompositionRunnerSeesDifferences(t *testing.T) {
	const base = "kcp_version: \"0.34\"\nproject: base\nunits:\n" +
		"  - id: alpha\n    path: alpha.md\n    intent: \"What is alpha?\"\n    scope: global\n    audience: [agent]\n"
	const entry = "kcp_version: \"0.34\"\nproject: entry\ncomposition:\n  includes:\n    - source: base.yaml\n" +
		"  excludes:\n    - id: nothing\n"
	const right = `"valid": true, "unit_count": 1, "relationship_count": 0, "warning_count": 1,
		"values": {"units.0.id": "alpha"}, "effective": {"units.0.access": "public"},
		"ceiling": {"alpha": null},
		"units": [{"id": "alpha", "from": "base.yaml", "integrity": "unverified", "path": "alpha.md", "location": "alpha.md"}],
		"includes": [{"source": "base.yaml", "integrity": "unverified"}],
		"codes": ["composition_target_unknown"], "_finding": ["K1"]`
	tests := []struct {
		name     string
		expected string // one key that replaces its value in right; "" keeps right
		key      string // the failure names this key
	}{
		{"the right values", "", ""},
		{"valid", `"valid": false`, "valid"},
		{"unit_count", `"unit_count": 2`, "unit_count"},
		{"relationship_count", `"relationship_count": 1`, "relationship_count"},
		{"warning_count", `"warning_count": 0`, "warning_count"},
		{"values", `"values": {"units.0.id": "bravo"}`, "values[units.0.id]"},
		{"values path", `"values": {"units.3.id": "alpha"}`, "values[units.3.id]"},
		{"effective", `"effective": {"units.0.access": "restricted"}`, "effective[units.0.access]"},
		{"ceiling", `"ceiling": {"alpha": "public"}`, "ceiling[alpha]"},
		{"ceiling of no unit", `"ceiling": {"bravo": null}`, "ceiling"},
		{"open and departing", `"_open": true, "_departs": true`, "_departs"},
		{"unit id", `"units": [{"id": "bravo", "from": "base.yaml"}]`, "units[0].id"},
		{"unit source", `"units": [{"id": "alpha", "from": "knowledge.yaml"}]`, "units[0].from"},
		{"unit integrity", `"units": [{"id": "alpha", "from": "base.yaml", "integrity": "verified"}]`, "units[0].integrity"},
		{"unit path", `"units": [{"id": "alpha", "from": "base.yaml", "path": "x.md"}]`, "units[0].path"},
		{"unit location", `"units": [{"id": "alpha", "from": "base.yaml", "location": "x.md"}]`, "units[0].location"},
		{"unit list length", `"units": []`, "units:"},
		{"include state", `"includes": [{"source": "base.yaml", "integrity": "verified"}]`, "includes[0]"},
		{"include list length", `"includes": []`, "includes:"},
		{"codes", `"codes": []`, "codes:"},
		{"cycle", `"cycle": ["base.yaml"]`, "cycle:"},
		{"error", `"error": "composition_cycle"`, "error:"},
		{"no finding", `"_finding": []`, "_finding"},
		{"a finding that is not one", `"_finding": ["see the notes"]`, "_finding"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			expected := map[string]any{}
			for _, part := range []string{right, tt.expected} {
				if err := json.Unmarshal([]byte("{"+part+"}"), &expected); err != nil {
					t.Fatal(err)
				}
			}
			body, err := json.Marshal(expected)
			if err != nil {
				t.Fatal(err)
			}
			files := map[string]string{"knowledge.yaml": entry, "base.yaml": base, "expected.json": string(body)}
			for name, content := range files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			o := runComposition(dir, "knowledge.yaml", filepath.Join(dir, "expected.json"), true)
			if tt.key == "" {
				if len(o.failures) != 0 {
					t.Errorf("the right values fail: %v", o.failures)
				}
				return
			}
			if len(o.failures) != 1 || !strings.HasPrefix(o.failures[0], tt.key) {
				t.Errorf("failures = %q, want one that starts with %q", o.failures, tt.key)
			}
		})
	}
}
