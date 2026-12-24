// Package conformance_test runs the upstream KCP conformance suite, vendored
// unchanged in conformance/upstream, against this implementation.
package conformance_test

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/validate"
)

// The totals for the validation runner at spec tag v0.34.0. 67 fixtures have
// an .expected.json beside them. The other 62 YAML files are skipped, as
// upstream's runners skip them: 10 in the validation families have no
// expected file, and the 52 under serving/ belong to the serving runner.
//
// A change in these numbers means the corpus or the implementation changed.
// Find out which; never adjust the numbers to make the test pass.
const (
	wantPassed  = 67
	wantSkipped = 62
	wantFailed  = 0
)

const fixturesDir = "upstream/fixtures"

// expected is an .expected.json file. Errors and warnings are compared only
// for being empty or not, and their entries are strings in most fixtures and
// objects in a few, so they are kept as raw JSON.
type expected struct {
	Valid                    *bool          `json:"valid"`
	ParseError               bool           `json:"parse_error"`
	ParseErrorAlsoAcceptable bool           `json:"parse_error_also_acceptable"`
	Warnings                 *[]any         `json:"warnings"`
	UnitCount                *int           `json:"unit_count"`
	RelationshipCount        *int           `json:"relationship_count"`
	Values                   map[string]any `json:"values"`
	Note                     string         `json:"_note"`
	// WarningCount, Effective and Open are the additions of the proposed
	// pairs (conformance/proposed/fixtures/README.md). Upstream's files
	// have none of them, and upstream's runners ignore all three.
	WarningCount *int           `json:"warning_count"`
	Effective    map[string]any `json:"effective"`
	Open         bool           `json:"_open"`
}

// outcome is the judgement of one fixture.
type outcome struct {
	skipped  bool
	failures []string
	// waived lists the checks that failed but are excused by upstream's
	// cross-implementation waiver. The fixture passes; the list is reported
	// so that the waiver never hides a difference without a trace.
	waived []string
	detail string
	// departs is the _departs key of a composition case.
	departs bool
	// open is the _open key of the expected file.
	open bool
}

// TestConformanceUpstream applies the judging steps of upstream's three
// validation runners (Java, Python, TypeScript) to every YAML file under the
// fixtures directory and asserts the totals.
//
// The steps, in upstream's order:
//
//  1. A YAML file with no <name>.expected.json beside it is skipped.
//  2. A parse error passes when the expected file has parse_error or
//     parse_error_also_acceptable set to true, and fails otherwise.
//  3. A successful parse fails when parse_error is true.
//  4. valid must match exactly, and when valid is false there must be at
//     least one error. Both checks are waived when _note contains
//     "cross-impl".
//  5. unit_count and relationship_count must match exactly.
//  6. Each entry of values is a dotted path into the parsed manifest. The
//     path must resolve, and the value must be equal in value and in type;
//     JSON null means the field reads as undeclared.
//  7. A non-empty warnings list requires at least one warning. The texts are
//     never compared.
//
// Where the three runners differ, the strictest is followed: the file-name
// exceptions and the warnings waiver of the TypeScript runner are not
// applied.
func TestConformanceUpstream(t *testing.T) {
	files := fixtureFiles(t, fixturesDir)

	var passed, failed, skipped int
	var waived []string
	for _, path := range files {
		name := filepath.ToSlash(strings.TrimPrefix(path, fixturesDir+string(filepath.Separator)))
		o := runFixture(path)
		switch {
		case o.skipped:
			skipped++
		case len(o.failures) > 0:
			failed++
			t.Errorf("FAIL %s\n        - %s", name, strings.Join(o.failures, "\n        - "))
		default:
			passed++
			t.Logf("PASS %s%s", name, o.detail)
		}
		for _, w := range o.waived {
			waived = append(waived, name+": "+w)
		}
	}

	t.Logf("Results: %d passed, %d failed, %d skipped", passed, failed, skipped)
	if passed != wantPassed || skipped != wantSkipped || failed != wantFailed {
		t.Errorf("totals: %d passed, %d skipped, %d failed; want %d passed, %d skipped, %d failed",
			passed, skipped, failed, wantPassed, wantSkipped, wantFailed)
	}
	// The waiver exists for differences between upstream's implementations.
	// This implementation agrees with every fixture, so it must not need it.
	for _, w := range waived {
		t.Errorf("passed only through the cross-impl waiver: %s", w)
	}
}

// fixtureFiles returns the YAML files under dir, sorted.
func fixtureFiles(t *testing.T, dir string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(path, ".yaml") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	return files
}

func runFixture(yamlPath string) outcome {
	expectedPath := strings.TrimSuffix(yamlPath, ".yaml") + ".expected.json"
	raw, err := os.ReadFile(expectedPath)
	if os.IsNotExist(err) {
		return outcome{skipped: true}
	}
	if err != nil {
		return outcome{failures: []string{"cannot read expected: " + err.Error()}}
	}
	var exp expected
	if err := json.Unmarshal(raw, &exp); err != nil {
		return outcome{failures: []string{"cannot read expected: " + err.Error()}}
	}
	data, err := os.ReadFile(yamlPath)
	if err != nil {
		return outcome{failures: []string{"cannot read fixture: " + err.Error()}}
	}

	// Parse. Any diagnostic of error severity from reading the file or
	// building the model is this implementation's "parse error".
	m, parseDiags := manifest.Parse(data, document.Limits{})
	if diag.HasErrors(parseDiags) {
		first := diag.WithSeverity(parseDiags, diag.SeverityError)[0]
		if exp.ParseError || exp.ParseErrorAlsoAcceptable {
			return outcome{open: exp.Open, detail: fmt.Sprintf(" (parse error as expected: %s)", first.Code)}
		}
		return outcome{open: exp.Open, failures: []string{"unexpected parse error: " + first.String()}}
	}
	if exp.ParseError {
		return outcome{open: exp.Open, failures: []string{"expected parse error but parsing succeeded"}}
	}

	// Validate. The warnings of the parse stage count as warnings of the
	// result, as they do upstream since the diagnostics fixture was added.
	all := append(append([]diag.Diagnostic{}, parseDiags...), validate.Validate(m, validate.Options{})...)
	errs := diag.WithSeverity(all, diag.SeverityError)
	warnings := diag.WithSeverity(all, diag.SeverityWarning)
	valid := len(errs) == 0

	o := outcome{open: exp.Open}
	crossImpl := strings.Contains(exp.Note, "cross-impl")
	check := func(waivable bool, format string, args ...any) {
		msg := fmt.Sprintf(format, args...)
		if waivable && crossImpl {
			o.waived = append(o.waived, msg)
			return
		}
		o.failures = append(o.failures, msg)
	}

	if exp.Valid != nil {
		if valid != *exp.Valid {
			check(true, "valid: expected %v, got %v (errors: %v)", *exp.Valid, valid, errs)
		}
		if !*exp.Valid && len(errs) == 0 {
			check(true, "expected errors to be non-empty")
		}
	}

	root := m.Map()
	if exp.UnitCount != nil {
		if got := listLen(root["units"]); got != *exp.UnitCount {
			check(false, "unit_count: expected %d, got %d", *exp.UnitCount, got)
		}
	}
	if exp.RelationshipCount != nil {
		if got := listLen(root["relationships"]); got != *exp.RelationshipCount {
			check(false, "relationship_count: expected %d, got %d", *exp.RelationshipCount, got)
		}
	}

	for _, p := range sortedKeys(exp.Values) {
		want := exp.Values[p]
		got, ok := resolvePath(root, p)
		switch {
		case !ok:
			check(false, "values[%s]: path does not resolve", p)
		case !sameValue(got, want):
			check(false, "values[%s]: expected %#v (%T), got %#v (%T)", p, want, want, got, got)
		}
	}

	if exp.Warnings != nil && len(*exp.Warnings) > 0 && len(warnings) == 0 {
		check(false, "expected warnings to be non-empty")
	}
	if exp.WarningCount != nil && len(warnings) != *exp.WarningCount {
		check(false, "warning_count: expected %d, got %d (%v)", *exp.WarningCount, len(warnings), warnings)
	}
	if len(exp.Effective) > 0 {
		view := effectiveView(m)
		for _, p := range sortedKeys(exp.Effective) {
			want := exp.Effective[p]
			got, ok := resolvePath(view, p)
			switch {
			case !ok:
				check(false, "effective[%s]: path does not resolve", p)
			case !sameValue(got, want):
				check(false, "effective[%s]: expected %#v (%T), got %#v (%T)", p, want, want, got, got)
			}
		}
	}
	return o
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// effectiveView is what the `effective` key of a proposed pair is resolved
// against: for each unit a consumer reads, the values that apply to it once
// the root defaults are merged in and the fail-safe reading of the limiting
// fields is applied. `values` cannot show these, because the parsed manifest
// holds what each unit wrote.
func effectiveView(m *manifest.Manifest) map[string]any {
	units := m.EffectiveUnits()
	out := make([]any, len(units))
	for i := range units {
		u := &units[i]
		authority := m.EffectiveAuthority(u).Value()
		delegation := m.EffectiveDelegation(u)
		hitl := delegation.HumanInTheLoop.Value()
		compliance := m.EffectiveCompliance(u)
		window := m.EffectiveTemporal(u)

		var indexing any
		if x, ok := m.EffectiveIndexing(u).Get(); ok {
			if mode, short := x.Mode.Get(); short {
				indexing = mode
			} else {
				indexing = map[string]any{"allow": plain(x.Allow), "deny": plain(x.Deny)}
			}
		}
		out[i] = map[string]any{
			"id":          plain(u.ID),
			"access":      u.EffectiveAccess(),
			"sensitivity": plain(m.EffectiveSensitivity(u)),
			"indexing":    indexing,
			"language":    plain(m.EffectiveLanguage(u)),
			"triggers":    texts(u.EffectiveTriggers()),
			"authority": map[string]any{
				"read":             authority.Permission("read"),
				"summarize":        authority.Permission("summarize"),
				"modify":           authority.Permission("modify"),
				"share_externally": authority.Permission("share_externally"),
				"execute":          authority.Permission("execute"),
			},
			"delegation": map[string]any{
				"max_depth":                      plain(delegation.MaxDepth),
				"require_capability_attenuation": plain(delegation.RequireCapabilityAttenuation),
				"require_delegation_proof":       plain(delegation.RequireDelegationProof),
				"audit_chain":                    plain(delegation.AuditChain),
				"human_in_the_loop": map[string]any{
					"required":           plain(hitl.Required),
					"approval_mechanism": plain(hitl.ApprovalMechanism),
					"docs_url":           plain(hitl.DocsURL),
				},
			},
			"compliance": map[string]any{
				"sensitivity": plain(compliance.Sensitivity),
				"regulations": plain(compliance.Regulations),
			},
			"temporal": map[string]any{
				"valid_from":    plain(window.ValidFrom),
				"valid_until":   plain(window.ValidUntil),
				"superseded_by": plain(window.SupersededBy),
			},
		}
	}
	return map[string]any{"units": out}
}

// plain returns the value of a set field in the types sameValue compares,
// and nil for a field that is not set.
func plain[T any](o manifest.Opt[T]) any {
	v, ok := o.Get()
	if !ok {
		return nil
	}
	switch value := any(v).(type) {
	case []string:
		return texts(value)
	default:
		return value
	}
}

func texts(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}

func listLen(v any) int {
	list, _ := v.([]any)
	return len(list)
}

// resolvePath follows a dotted path such as "units.0.deprecated". A hop that
// is all digits indexes a list; any other hop is a map key. It reports false
// when a hop does not exist, which is different from a field that exists and
// is nil: the first is a mistake in the fixture, the second is an undeclared
// field.
func resolvePath(root any, path string) (any, bool) {
	current := root
	for _, hop := range strings.Split(path, ".") {
		if index, err := strconv.Atoi(hop); err == nil && index >= 0 && allDigits(hop) {
			list, ok := current.([]any)
			if !ok || index >= len(list) {
				return nil, false
			}
			current = list[index]
			continue
		}
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		next, ok := object[hop]
		if !ok {
			return nil, false
		}
		current = next
	}
	return current, true
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// sameValue compares a value of the manifest with a JSON value from a
// fixture, by value and by type: the text "true" is not the boolean true, and
// 1 is not true. Integers and floats are both JSON numbers.
func sameValue(got, want any) bool {
	switch w := want.(type) {
	case nil:
		return got == nil
	case bool:
		g, ok := got.(bool)
		return ok && g == w
	case string:
		g, ok := got.(string)
		return ok && g == w
	case float64:
		switch g := got.(type) {
		case int64:
			return float64(g) == w
		case float64:
			return g == w
		}
		return false
	case []any:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			return false
		}
		for i := range w {
			if !sameValue(g[i], w[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok || len(g) != len(w) {
			return false
		}
		for k, wv := range w {
			gv, ok := g[k]
			if !ok || !sameValue(gv, wv) {
				return false
			}
		}
		return true
	}
	return false
}
