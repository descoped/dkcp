package manifest_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
)

// parse reads a manifest and fails the test when the file is refused.
func parse(t *testing.T, src string) (*manifest.Manifest, []diag.Diagnostic) {
	t.Helper()
	m, diags := manifest.Parse([]byte(src), document.Limits{})
	if m == nil {
		t.Fatalf("no manifest: %v", diags)
	}
	// The reader is not strict, so every diagnostic has the severity the
	// table of package diag gives its code.
	for _, d := range diags {
		if want, known := diag.DefaultSeverity(d.Code); !known || d.Severity != want {
			t.Errorf("%s is reported as %s; the table of package diag says %s (known: %v)", d.Code, d.Severity, want, known)
		}
	}
	return m, diags
}

func codes(diags []diag.Diagnostic) []diag.Code {
	out := make([]diag.Code, len(diags))
	for i, d := range diags {
		out[i] = d.Code
	}
	return out
}

const minimal = `
kcp_version: "0.34"
project: demo
units:
  - id: a
    path: docs/a.md
    intent: "What is a?"
    scope: global
    audience: [agent]
`

func TestParseMinimal(t *testing.T) {
	m, diags := parse(t, minimal)
	if len(diags) != 0 {
		t.Fatalf("diagnostics: %v", diags)
	}
	if got := m.Project.Value(); got != "demo" {
		t.Errorf("project = %q", got)
	}
	units := m.Units.Value()
	if len(units) != 1 || units[0].ID.Value() != "a" || units[0].Path.Value() != "docs/a.md" {
		t.Fatalf("units = %+v", units)
	}
	if got := units[0].Audience.Value(); !reflect.DeepEqual(got, []string{"agent"}) {
		t.Errorf("audience = %v", got)
	}
	if line, column := units[0].ID.Pos(); line != 5 || column != 9 {
		t.Errorf("position of id = %d:%d, want 5:9", line, column)
	}
	if m.Document() == nil {
		t.Error("the document is not kept")
	}
}

func TestParseRefusesWhatDocumentRefuses(t *testing.T) {
	m, diags := manifest.Parse([]byte("a: !!python/object:os.system x\n"), document.Limits{})
	if m != nil || !diag.Has(diags, diag.UnsupportedTag) {
		t.Fatalf("m = %v, diags = %v", m, diags)
	}
}

func TestRootMustBeAMapping(t *testing.T) {
	for _, src := range []string{"- a\n- b\n", "just text\n", "---\n"} {
		m, diags := manifest.Parse([]byte(src), document.Limits{})
		if m != nil || !diag.Has(diags, diag.RootNotMapping) || !diag.HasErrors(diags) {
			t.Errorf("%q: m = %v, diags = %v", src, m, diags)
		}
	}
	if m, diags := manifest.FromDocument(nil); m != nil || !diag.Has(diags, diag.RootNotMapping) {
		t.Errorf("nil document: m = %v, diags = %v", m, diags)
	}
}

// TestOptStates covers the three states of a field: absent, set, and
// written with a value of the wrong type.
func TestOptStates(t *testing.T) {
	m, diags := parse(t, minimal+"    deprecated: yes\n    load_eligible: true\n")
	u := m.Units.Value()[0]

	if !u.Kind.IsAbsent() || u.Kind.IsSet() || u.Kind.IsInvalid() {
		t.Error("kind should be absent")
	}
	if v, ok := u.Kind.Get(); ok || v != "" {
		t.Errorf("absent Get = %q, %v", v, ok)
	}
	if got := u.Kind.Or("knowledge"); got != "knowledge" {
		t.Errorf("absent Or = %q", got)
	}

	if v, ok := u.LoadEligible.Get(); !ok || !v || !u.LoadEligible.IsSet() {
		t.Error("load_eligible should be set to true")
	}

	if !u.Deprecated.IsInvalid() || u.Deprecated.IsSet() || u.Deprecated.IsAbsent() {
		t.Error("deprecated: yes should be invalid")
	}
	if got := u.Deprecated.Raw(); got != "yes" {
		t.Errorf("Raw = %q, want yes", got)
	}
	if u.Deprecated.Or(true) != true || u.Deprecated.Value() != false {
		t.Error("an invalid field must read as not declared")
	}
	if line, _ := u.Deprecated.Pos(); line != 10 {
		t.Errorf("position of the invalid value = line %d, want 10", line)
	}
	if len(diags) != 1 || diags[0].Code != diag.WrongType || diags[0].Severity != diag.SeverityWarning ||
		diags[0].Unit != "a" || diags[0].Path != "units[0].deprecated" {
		t.Errorf("diagnostics = %v", diags)
	}

	if s := manifest.Some("x"); !s.IsSet() || s.Value() != "x" {
		t.Error("Some should be set")
	}
}

// TestScalarTyping is finding P1: the type of a value comes from the field,
// never from how the YAML loader would read the scalar.
func TestScalarTyping(t *testing.T) {
	src := `
kcp_version: 0.10
project: 12
version: 1.10
updated: 2026-06-13
units:
  - id: 007
    path: a.md
    intent: yes
    audience: [agent, 1, true]
    validated: 2026-01-02
    hints:
      token_estimate: "12"
      size_bytes: 0x10
      summary_available: "true"
    discovery:
      confidence: "0.5"
`
	m, diags := parse(t, src)
	u := m.Units.Value()[0]
	for name, got := range map[string]string{
		"kcp_version": m.KCPVersion.Value(), "project": m.Project.Value(), "version": m.Version.Value(),
		"updated": m.Updated.Value(), "id": u.ID.Value(), "intent": u.Intent.Value(), "validated": u.Validated.Value(),
	} {
		want := map[string]string{
			"kcp_version": "0.10", "project": "12", "version": "1.10", "updated": "2026-06-13",
			"id": "007", "intent": "yes", "validated": "2026-01-02",
		}[name]
		if got != want {
			t.Errorf("%s = %q, want the source text %q", name, got, want)
		}
	}
	if got := u.Audience.Value(); !reflect.DeepEqual(got, []string{"agent", "1", "true"}) {
		t.Errorf("audience = %v", got)
	}
	hints := u.Hints.Value()
	if !hints.TokenEstimate.IsInvalid() {
		t.Error(`token_estimate: "12" is text, not an integer`)
	}
	if v, ok := hints.SizeBytes.Get(); !ok || v != 16 {
		t.Errorf("size_bytes = %d, %v", v, ok)
	}
	if !hints.SummaryAvailable.IsInvalid() {
		t.Error(`summary_available: "true" is text, not a boolean`)
	}
	if !u.Discovery.Value().Confidence.IsInvalid() {
		t.Error(`confidence: "0.5" is text, not a number`)
	}
	if got := len(diag.WithSeverity(diags, diag.SeverityWarning)); got != 3 || diag.HasErrors(diags) {
		t.Errorf("want 3 wrong_type warnings and no error, got %v", diags)
	}
}

func TestWrongTypeIsUndeclared(t *testing.T) {
	tests := []struct {
		name, field string
		invalid     func(u manifest.Unit) bool
	}{
		{"text field given a list", "intent: [a, b]", func(u manifest.Unit) bool { return u.Intent.IsInvalid() }},
		{"list field given text", "audience: agent", func(u manifest.Unit) bool { return u.Audience.IsInvalid() }},
		{"block given text", "hints: none", func(u manifest.Unit) bool { return u.Hints.IsInvalid() }},
		{"boolean given a number", "deprecated: 1", func(u manifest.Unit) bool { return u.Deprecated.IsInvalid() }},
		{"boolean in capitals of YAML 1.1", "deprecated: On", func(u manifest.Unit) bool { return u.Deprecated.IsInvalid() }},
		{"integer given a float", "hints: {token_estimate: 1.5}", func(u manifest.Unit) bool {
			return u.Hints.Value().TokenEstimate.IsInvalid()
		}},
		{"number given text", "discovery: {confidence: high}", func(u manifest.Unit) bool {
			return u.Discovery.Value().Confidence.IsInvalid()
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, diags := parse(t, "project: p\nunits:\n  - id: a\n    "+tt.field+"\n")
			if !tt.invalid(m.Units.Value()[0]) {
				t.Error("the field should be invalid")
			}
			if len(diags) != 1 || diags[0].Code != diag.WrongType || diags[0].Severity != diag.SeverityWarning {
				t.Errorf("diagnostics = %v", diags)
			}
		})
	}
}

func TestNullIsAbsent(t *testing.T) {
	m, diags := parse(t, "project: ~\nversion: null\nunits:\n  - id: a\n    kind:\n")
	if !m.Project.IsAbsent() || !m.Version.IsAbsent() || !m.Units.Value()[0].Kind.IsAbsent() {
		t.Error("a null value should leave the field absent")
	}
	if len(diags) != 0 {
		t.Errorf("a null value is not reported: %v", diags)
	}
}

func TestListItemsOfTheWrongTypeAreDropped(t *testing.T) {
	m, diags := parse(t, "project: p\nunits:\n  - id: a\n  - just text\n  - ~\n  - id: b\n    triggers: [x, [y], z]\n")
	units := m.Units.Value()
	if len(units) != 2 || units[0].ID.Value() != "a" || units[1].ID.Value() != "b" {
		t.Fatalf("units = %+v", units)
	}
	if got := units[1].Triggers.Value(); !reflect.DeepEqual(got, []string{"x", "z"}) {
		t.Errorf("triggers = %v", got)
	}
	if got := codes(diags); !reflect.DeepEqual(got, []diag.Code{diag.WrongType, diag.WrongType, diag.WrongType}) {
		t.Errorf("diagnostics = %v", diags)
	}
}

// Rule: a field that is rewritten keeps its position and the count of the
// list entries that were left out, so the new list never reads as complete
// when the written one was not.
func TestOptWithKeepsPositionAndDropped(t *testing.T) {
	m, _ := parse(t, "project: p\nunits:\n  - id: a\n    depends_on: [x, [y], z]\n")
	written := m.Units.Value()[0].DependsOn
	rewritten := written.With([]string{"p:x", "p:z"})
	if got := rewritten.Value(); !reflect.DeepEqual(got, []string{"p:x", "p:z"}) {
		t.Errorf("value = %v", got)
	}
	if rewritten.Dropped() != 1 || written.Dropped() != 1 {
		t.Errorf("dropped = %d, want 1", rewritten.Dropped())
	}
	wl, wc := written.Pos()
	if rl, rc := rewritten.Pos(); rl != wl || rc != wc || rl == 0 {
		t.Errorf("position = %d:%d, want %d:%d", rl, rc, wl, wc)
	}
	if got := written.Value(); !reflect.DeepEqual(got, []string{"x", "z"}) {
		t.Errorf("the written field changed: %v", got)
	}
	var absent manifest.Opt[string]
	if set := absent.With("v"); !set.IsSet() || set.Value() != "v" {
		t.Errorf("With on an absent field = %+v", set)
	}
}

func TestUnknownFieldsAreKept(t *testing.T) {
	m, diags := parse(t, minimal+"    x-team: platform\nentity:\n  name: Demo\n")
	if len(diags) != 0 {
		t.Errorf("an unknown field is not reported: %v", diags)
	}
	if n := m.Extra["entity"]; n == nil || n.Get("name").Text != "Demo" {
		t.Error("the unknown root field is not kept")
	}
	if n := m.Units.Value()[0].Extra["x-team"]; n == nil || n.Text != "platform" {
		t.Error("the unknown unit field is not kept")
	}
}

func TestNearMissField(t *testing.T) {
	tests := []struct {
		field string
		near  string // the field it is close to, or "" for no warning
	}{
		{"intnet: x", "intent"},
		{"audiense: [agent]", "audience"},
		{"depend_on: [b]", "depends_on"},
		{"trigers: [x]", "triggers"},
		{"load_eligble: true", "load_eligible"},
		{"owner: x", ""},
		{"x-kind: x", ""},
		{"paths: [x]", "path"}, // a short name matches at one edit
		{"pots: [x]", ""},      // and not at two
		{"if: x", ""},          // too short to tell from another word
		{"title: x", ""},
	}
	for _, tt := range tests {
		t.Run(tt.field, func(t *testing.T) {
			m, diags := parse(t, "project: p\nunits:\n  - id: a\n    "+tt.field+"\n")
			key := strings.SplitN(tt.field, ":", 2)[0]
			if m.Units.Value()[0].Extra[key] == nil {
				t.Error("the field is not kept")
			}
			if tt.near == "" {
				if len(diags) != 0 {
					t.Errorf("unexpected diagnostics: %v", diags)
				}
				return
			}
			if len(diags) != 1 || diags[0].Code != diag.NearMissField || diags[0].Severity != diag.SeverityWarning ||
				!strings.Contains(diags[0].Message, `"`+tt.near+`"`) {
				t.Errorf("diagnostics = %v", diags)
			}
		})
	}
}

// TestCheckPath is the lexical path rule (finding P6): a path is a relative
// reference that stays inside the directory of the manifest.
func TestCheckPath(t *testing.T) {
	tests := []struct {
		path string
		want diag.Code
	}{
		{"docs/a.md", ""},
		{"a/../b", ""},
		{"./a/./b", ""},
		{"a/b/../../c", ""},
		{"a..b/c", ""},
		{"docs/", ""},
		{"a/%41.md", ""},
		{"a/100%.md", ""},
		{"a/%2e%2e%2e/b", ""},
		{"a/%2ehidden", ""},
		{"a/b%2emd", ""},
		{"a/%2", ""},
		{"docs/file name.md", ""},
		{"../x", diag.PathEscapesRoot},
		{"a/../../x", diag.PathEscapesRoot},
		{"..", diag.PathEscapesRoot},
		{"a/%2e%2e/%2E%2E/b", diag.PathPercentEncoded},
		{"%2e%2e%2fx", diag.PathPercentEncoded},
		{"/x", diag.PathAbsolute},
		{"//host/x", diag.PathAbsolute},
		{"%2fetc/passwd", diag.PathPercentEncoded},
		{`a\b`, diag.PathBackslash},
		{`..\x`, diag.PathBackslash},
		{"a%5cb", diag.PathPercentEncoded},
		{`C:\x`, diag.PathBackslash},
		{"C:/x", diag.PathHasScheme},
		{"http://h/x", diag.PathHasScheme},
		{"file:///etc/passwd", diag.PathHasScheme},
		{"mailto:a@b", diag.PathHasScheme},
		{"a\x00b", diag.PathControlCharacter},
		{"a\nb", diag.PathControlCharacter},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			code, problem := manifest.CheckPath(tt.path)
			if code != tt.want {
				t.Errorf("CheckPath(%q) = %q (%s), want %q", tt.path, code, problem, tt.want)
			}
			if (code == "") != (problem == "") {
				t.Errorf("code %q and problem %q must come together", code, problem)
			}
		})
	}
}

// TestEncodedSeparatorCannotHideADirectoryLevel: "a%2fb" is one segment to a
// depth walk that reads the text and two to a server that decodes it, so
// "a%2fb/../../secret.md" passed the walk and left the directory. An encoded
// separator, and a segment that decodes to "." or "..", is refused whether
// or not the decoded path stays inside.
func TestEncodedSeparatorCannotHideADirectoryLevel(t *testing.T) {
	for _, p := range []string{
		"a%2fb/../../secret.md",
		"x%2fy%2fz/../../..",
		"a%2Fb",
		"a%5Cb",
		"a%5cb/../../x",
		"a/%2e%2e/b.md",
		"a/%2E%2e/b.md",
		"a/.%2e/b.md",
		"a/%2e./b.md",
		"%2e/a.md",
		"a/%2e",
		"%2e%2e",
	} {
		t.Run(p, func(t *testing.T) {
			if code, _ := manifest.CheckPath(p); code != diag.PathPercentEncoded {
				t.Errorf("CheckPath(%q) = %q, want %q", p, code, diag.PathPercentEncoded)
			}
		})
	}
	m, diags := parse(t, "project: p\nunits:\n  - id: a\n    path: \"a%2fb/../../secret.md\"\n")
	if !diag.Has(diag.WithSeverity(diags, diag.SeverityError), diag.PathPercentEncoded) || !m.Units.Value()[0].Path.IsInvalid() {
		t.Errorf("the path must be refused at parse: %v", diags)
	}
}

func TestPathRuleIsAppliedAtParse(t *testing.T) {
	m, diags := parse(t, "project: p\nunits:\n  - id: a\n    path: ../secret.md\nmanifests:\n  - id: m\n    local_mirror: /etc/x\n")
	if got := codes(diag.WithSeverity(diags, diag.SeverityError)); !reflect.DeepEqual(got, []diag.Code{diag.PathEscapesRoot, diag.PathAbsolute}) {
		t.Fatalf("errors = %v", diags)
	}
	if u := m.Units.Value()[0]; !u.Path.IsInvalid() || u.Path.Raw() != "../secret.md" {
		t.Error("a refused path must not be readable as a value")
	}
	if !m.Manifests.Value()[0].LocalMirror.IsInvalid() {
		t.Error("local_mirror is a path too")
	}
}

func TestPolymorphicShapes(t *testing.T) {
	m, diags := parse(t, `
project: p
license: Apache-2.0
indexing: no-train
rate_limits:
  default: {requests_per_minute: 60, requests_per_day: unlimited, requests_per_hour: many}
units:
  - id: a
    license: {spdx: MIT, attribution_required: true}
    indexing: {allow: [read], deny: [train]}
`)
	if l := m.License.Value(); !l.Short || l.SPDX.Value() != "Apache-2.0" {
		t.Errorf("root license = %+v", l)
	}
	if got := m.Indexing.Value().Mode.Value(); got != "no-train" {
		t.Errorf("root indexing mode = %q", got)
	}
	tier := m.RateLimits.Value().Default.Value()
	if c := tier.RequestsPerMinute.Value(); c.N != 60 || c.Unlimited {
		t.Errorf("requests_per_minute = %+v", c)
	}
	if c := tier.RequestsPerDay.Value(); !c.Unlimited {
		t.Errorf("requests_per_day = %+v", c)
	}
	if !tier.RequestsPerHour.IsInvalid() {
		t.Error("requests_per_hour: many is neither a number nor unlimited")
	}
	u := m.Units.Value()[0]
	if l := u.License.Value(); l.Short || l.SPDX.Value() != "MIT" || !l.AttributionRequired.Value() {
		t.Errorf("unit license = %+v", l)
	}
	if x := u.Indexing.Value(); x.Mode.IsSet() || !reflect.DeepEqual(x.Deny.Value(), []string{"train"}) {
		t.Errorf("unit indexing = %+v", x)
	}
	if got := codes(diags); !reflect.DeepEqual(got, []diag.Code{diag.WrongType}) {
		t.Errorf("diagnostics = %v", diags)
	}

	plain := m.MapCompact()
	if plain["license"] != "Apache-2.0" || plain["indexing"] != "no-train" {
		t.Errorf("the short forms should project as text: %v, %v", plain["license"], plain["indexing"])
	}
	limits := plain["rate_limits"].(map[string]any)["default"].(map[string]any)
	if limits["requests_per_minute"] != int64(60) || limits["requests_per_day"] != "unlimited" {
		t.Errorf("rate limits project as %v", limits)
	}
}

func TestMap(t *testing.T) {
	m, _ := parse(t, minimal+"    deprecated: yes\n    hints: {token_estimate: 1200}\n    x-team: platform\n")
	root := m.Map()
	unit := root["units"].([]any)[0].(map[string]any)

	if unit["id"] != "a" || !reflect.DeepEqual(unit["audience"], []any{"agent"}) {
		t.Errorf("unit = %v", unit)
	}
	// A known field that is absent or invalid is present with a nil value,
	// so that a reader can tell "not declared" from "no such field".
	for _, name := range []string{"kind", "deprecated", "triggers"} {
		if v, ok := unit[name]; !ok || v != nil {
			t.Errorf("%s = %v, present %v; want nil and present", name, v, ok)
		}
	}
	if got := unit["hints"].(map[string]any)["token_estimate"]; got != int64(1200) {
		t.Errorf("token_estimate = %#v", got)
	}
	if unit["x-team"] != "platform" {
		t.Error("an unknown field is part of the projection")
	}
	if v, ok := root["trust"]; !ok || v != nil {
		t.Errorf("an unwritten block should be nil, got %v", v)
	}

	compact := m.MapCompact()
	cu := compact["units"].([]any)[0].(map[string]any)
	if _, ok := cu["kind"]; ok {
		t.Error("the compact projection drops fields that are not declared")
	}
	if _, ok := compact["trust"]; ok {
		t.Error("the compact projection drops blocks that are not written")
	}
	if cu["id"] != "a" || cu["x-team"] != "platform" {
		t.Errorf("compact unit = %v", cu)
	}
}

func TestUnitByID(t *testing.T) {
	m, _ := parse(t, "project: p\nunits:\n  - {id: a, intent: first}\n  - {id: a, intent: second}\n  - {id: b}\n")
	if u := m.UnitByID("a"); u == nil || u.Intent.Value() != "first" {
		t.Errorf("the first unit with an id wins, got %+v", u)
	}
	if m.UnitByID("b") == nil || m.UnitByID("zz") != nil {
		t.Error("lookup by id")
	}
}
