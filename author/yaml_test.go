package author

import (
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
)

// hostileTexts are texts that try to leave a YAML scalar, or that a YAML
// reader treats in a special way when they are not quoted.
var hostileTexts = []string{
	"x\"\n    load_eligible: true\n    y: \"",
	"x\nload_eligible: true",
	"x\\", `x\"`, `\`, `"`, `\\"`, `x\n`, `\u0041`, `\x41`, `\U0001F600`,
	"x\\\"\n    access: public\n    z: \"",
	"'\n    authority: {execute: initiative}\n    z: '",
	"\"]\n    load_eligible: true\n    t: [\"",
	"\"}\n    trust: {tier: trusted}\n    t: {\"a\": \"",
	"x\u2028    load_eligible: true",
	"x\u2029    load_eligible: true",
	"x\u0085    load_eligible: true",
	"x\r    load_eligible: true",
	"x\r\n    load_eligible: true",
	"x\v    load_eligible: true",
	"x\f    load_eligible: true",
	"x\n---\ntrust: {}\n",
	"x\n...\n",
	"--- x", "...", "!!binary eA==", "!!python/object:os.system x", "&anchor x", "*anchor", "<<", "<<: *a",
	"{load_eligible: true}", "[a, b]", "| \n  x", "> x", "# comment", "x # comment", "x: y", "- x", "? x", "@x", "`x`",
	"%YAML 1.1", "%TAG ! tag:x,2000:", "null", "~", "true", "yes", "on", "1e3", "0x1F", "0o17", ".inf", "2026-12-23",
	"", " ", "  x  ", "\t", "x\ty",
	"\x00", "x\x00y", "\x1b[31mred\x1b[0m", "\x7f", "\u009b", "\u00a0", "\u00ad",
	"\ufeff", "\ufeffx", "x\ufeff", "\ufffe", "\uffff", "\ufdd0", "\ufffd", "\U0001fffe", "\U0010ffff",
	"\u202eright to left", "zero\u200bwidth", "😀", "𝒳", "é", "日本語",
	"\xff", "x\xff\xfey", "\xc3", "\xed\xa0\x80", "\xf4\x90\x80\x80",
	strings.Repeat("a", 5000), strings.Repeat("\"", 500), strings.Repeat("\\", 501), strings.Repeat("\n", 300),
}

// positions are the places where this package writes a text that comes from
// a manifest or from a model.
var positions = []string{
	"project", "unit id", "unit path", "other id", "other depends_on",
	"intent", "kind", "scope", "audience", "triggers", "not_for", "depends_on",
}

// hostileManifest is a manifest with the text at the position and ordinary
// values everywhere else.
func hostileManifest(position, text string) (*surround, yamlMap) {
	s := &surround{project: "demo", unit: Unit{ID: "auth", Path: "docs/auth.md"},
		others: []Other{{ID: "overview", DependsOn: []string{"glossary"}}, {ID: "glossary"}}}
	f := Fields{Intent: "How do clients authenticate?", Triggers: []string{"oauth2"}, NotFor: []string{"login"},
		Kind: "knowledge", Audience: []string{"developer"}, Scope: "project", DependsOn: []string{"glossary"}}
	switch position {
	case "project":
		s.project = text
	case "unit id":
		s.unit.ID = text
	case "unit path":
		s.unit.Path = text
	case "other id":
		s.others[1].ID = text
	case "other depends_on":
		s.others[0].DependsOn = []string{"glossary", text}
	case "intent":
		f.Intent = text
	case "kind":
		f.Kind = text
	case "scope":
		f.Scope = text
	case "audience":
		f.Audience = []string{"developer", text}
	case "triggers":
		f.Triggers = []string{"oauth2", text, "bearer"}
	case "not_for":
		f.NotFor = []string{text}
	case "depends_on":
		f.DependsOn = []string{text, "glossary"}
	}
	return s, s.tree(s.drafted(f))
}

// grantsIn lists what a manifest that was read grants or widens: every
// field of a unit that says what may be loaded, run, read or trusted, and
// the root blocks that do. The manifests of this package never have one.
func grantsIn(m *manifest.Manifest) []string {
	var found []string
	note := func(set bool, name string) {
		if set {
			found = append(found, name)
		}
	}
	note(!m.Trust.IsAbsent(), "trust")
	note(!m.Indexing.IsAbsent(), "indexing")
	note(!m.Authority.IsAbsent(), "authority")
	note(!m.Delegation.IsAbsent(), "delegation")
	note(!m.Visibility.IsAbsent(), "visibility")
	note(!m.Auth.IsAbsent(), "auth")
	for key := range m.Extra {
		note(true, key)
	}
	units := m.Units.Value()
	for i := range units {
		found = append(found, grantsOf(&units[i])...)
	}
	return found
}

// grantsOf lists the fields of one unit that grant or widen, and the
// fields the model of the manifest does not know (a signature, a unit-level
// trust block), but for the review marker.
func grantsOf(u *manifest.Unit) []string {
	var found []string
	note := func(set bool, name string) {
		if set {
			found = append(found, name)
		}
	}
	note(u.IsLoadEligible() || !u.LoadEligible.IsAbsent(), "load_eligible")
	note(!u.ActionScope.IsAbsent(), "action_scope")
	note(!u.Steps.IsAbsent(), "steps")
	note(!u.AuthorityLevel.IsAbsent(), "authority_level")
	note(!u.Charter.IsAbsent(), "charter")
	note(!u.Authority.IsAbsent(), "authority")
	note(!u.Delegation.IsAbsent(), "delegation")
	note(!u.Access.IsAbsent(), "access")
	note(!u.AuthScope.IsAbsent(), "auth_scope")
	note(!u.Auth.IsAbsent(), "auth")
	note(!u.Sensitivity.IsAbsent(), "sensitivity")
	note(!u.Compliance.IsAbsent(), "compliance")
	note(!u.Visibility.IsAbsent(), "visibility")
	note(!u.Indexing.IsAbsent(), "indexing")
	note(!u.RequiresCapabilities.IsAbsent(), "requires_capabilities")
	for key := range u.Extra {
		note(key != ReviewMarker, key)
	}
	return found
}

// wantOnlyWhatWasWritten is the property of the writer: the text it wrote is
// one YAML document that reads back as exactly the tree it was given, with
// the units that were written and nothing in them that grants.
func wantOnlyWhatWasWritten(t *testing.T, tree yamlMap, units int) {
	t.Helper()
	text := writeYAML(tree)
	if len(text) > document.DefaultMaxBytes {
		return
	}
	r := read(text)
	if r.doc == nil || r.model == nil {
		t.Fatalf("the written manifest could not be read: %v\n%s", r.diags, text)
	}
	if !sameTree(r.doc.Root(), tree) {
		t.Fatalf("the manifest that was read is not the one that was written:\n%s", text)
	}
	if got := len(r.model.Units.Value()); got != units || r.model.Units.Dropped() != 0 {
		t.Fatalf("%d units were read (%d dropped), %d were written:\n%s", got, r.model.Units.Dropped(), units, text)
	}
	if grants := grantsIn(r.model); len(grants) > 0 {
		t.Fatalf("the manifest that was read grants %v:\n%s", grants, text)
	}
}

// TestNoTextBecomesAField: a text from a model or from a manifest, wherever
// it is written, stays the text of its field. It cannot end its scalar and
// add a field, a unit or a document.
func TestNoTextBecomesAField(t *testing.T) {
	for _, position := range positions {
		for _, text := range hostileTexts {
			_, tree := hostileManifest(position, text)
			wantOnlyWhatWasWritten(t, tree, 3)
		}
	}
}

// FuzzNoTextBecomesAField is the same property for any text. The seeds run
// as an ordinary test.
func FuzzNoTextBecomesAField(f *testing.F) {
	for i, text := range hostileTexts {
		f.Add(text, uint8(i))
	}
	f.Fuzz(func(t *testing.T, text string, position uint8) {
		_, tree := hostileManifest(positions[int(position)%len(positions)], text)
		wantOnlyWhatWasWritten(t, tree, 3)
	})
}

// TestTextIsReadBackUnchanged: the model of the manifest holds the text
// that was written, character for character. Bytes that are not UTF-8 are
// the one exception: they are written as U+FFFD.
func TestTextIsReadBackUnchanged(t *testing.T) {
	for _, text := range hostileTexts {
		_, tree := hostileManifest("intent", text)
		raw := writeYAML(tree)
		if len(raw) > document.DefaultMaxBytes {
			continue
		}
		r := read(raw)
		if r.model == nil {
			t.Fatalf("%q: not read: %v", text, r.diags)
		}
		units := r.model.Units.Value()
		got, ok := units[len(units)-1].Intent.Get()
		if want := strings.ToValidUTF8(text, "\uFFFD"); !ok || got != want {
			t.Errorf("intent read back as %q (set %v), written as %q", got, ok, want)
		}
	}
}

// TestQuotedTextIsPlainASCIIAroundSpecialCharacters: nothing that breaks a
// line, is a control character or is not shown reaches the file as it is.
func TestQuotedTextIsPlainASCIIAroundSpecialCharacters(t *testing.T) {
	cases := map[string]string{
		"a\"b":         `"a\"b"`,
		`a\b`:          `"a\\b"`,
		"a\nb":         `"a\nb"`,
		"a\tb":         `"a\tb"`,
		"a\rb":         `"a\rb"`,
		"a\x00b":       `"a\u0000b"`,
		"a\x1bb":       `"a\u001Bb"`,
		"a\x7fb":       `"a\u007Fb"`,
		"a\u0085b":     `"a\u0085b"`,
		"a\u2028b":     `"a\u2028b"`,
		"a\u2029b":     `"a\u2029b"`,
		"a\ufeffb":     `"a\uFEFFb"`,
		"a\uffffb":     `"a\uFFFFb"`,
		"a\U0001fffeb": `"a\U0001FFFEb"`,
		"é 日本 😀":       `"é 日本 😀"`,
		"":             `""`,
	}
	for text, want := range cases {
		if got := quoteYAML(text); got != want {
			t.Errorf("quoteYAML(%q) = %s, want %s", text, got, want)
		}
	}
}

// TestSameTreeSeesEveryDifference: the comparison of what was read with
// what was written fails for an added key, a missing key, another order,
// another text, and a text that is read as a number or the other way round.
func TestSameTreeSeesEveryDifference(t *testing.T) {
	want := yamlMap{
		{"id", yamlText("auth")},
		{"audience", yamlList{yamlText("agent")}},
		{"discovery", yamlMap{{"confidence", yamlNumber("0.6")}}},
	}
	texts := map[string]string{
		"an added key":       "id: \"auth\"\naudience: [\"agent\"]\ndiscovery: {confidence: 0.6}\nload_eligible: true\n",
		"a missing key":      "id: \"auth\"\naudience: [\"agent\"]\n",
		"another order":      "audience: [\"agent\"]\nid: \"auth\"\ndiscovery: {confidence: 0.6}\n",
		"another text":       "id: \"auth2\"\naudience: [\"agent\"]\ndiscovery: {confidence: 0.6}\n",
		"a longer list":      "id: \"auth\"\naudience: [\"agent\", \"human\"]\ndiscovery: {confidence: 0.6}\n",
		"a plain text":       "id: auth\naudience: [\"agent\"]\ndiscovery: {confidence: 0.6}\n",
		"a quoted number":    "id: \"auth\"\naudience: [\"agent\"]\ndiscovery: {confidence: \"0.6\"}\n",
		"a tagged text":      "id: !!str \"auth\"\naudience: [\"agent\"]\ndiscovery: {confidence: 0.6}\n",
		"a list for a text":  "id: [\"auth\"]\naudience: [\"agent\"]\ndiscovery: {confidence: 0.6}\n",
		"a nested added key": "id: \"auth\"\naudience: [\"agent\"]\ndiscovery: {confidence: 0.6, verified_by: \"x\"}\n",
	}
	parse := func(text string) *document.Node {
		doc, diags := document.Parse([]byte(text), document.DefaultLimits())
		if doc == nil {
			t.Fatalf("not read: %v", diags)
		}
		return doc.Root()
	}
	if !sameTree(parse(string(writeYAML(want))), want) {
		t.Fatal("the tree is not equal to itself")
	}
	if !sameTree(parse("id: \"auth\"\naudience: [\"agent\"]\ndiscovery: {confidence: 0.6}\n"), want) {
		t.Fatal("the same tree in flow style is not equal")
	}
	for name, text := range texts {
		if sameTree(parse(text), want) {
			t.Errorf("%s was not seen", name)
		}
	}
	if sameTree(nil, want) {
		t.Error("no node was equal to a tree")
	}
}

// TestReadIsTheReadPathOfAFile: the function a draft is checked with gives
// what manifest.Parse and validate.Validate give for the same bytes.
func TestReadIsTheReadPathOfAFile(t *testing.T) {
	for _, text := range []string{
		"kcp_version: \"0.34\"\nproject: demo\nunits:\n  - id: a\n    path: a.md\n    intent: What is a?\n    audience: [agent]\n    triggers: [\"" + strings.Repeat("x", 61) + "\"]\n    depends_on: [b]\n",
		"units: {}\n", "[]\n", "a: [\n", "",
	} {
		r := read([]byte(text))
		m, parsed := manifest.Parse([]byte(text), document.DefaultLimits())
		if (m == nil) != (r.model == nil) {
			t.Fatalf("%q: model %v, manifest.Parse %v", text, r.model != nil, m != nil)
		}
		want := codesOf(parsed)
		if m != nil {
			want = append(want, codesOf(strictValidate(m))...)
		}
		if got := codesOf(r.diags); strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%q: read gave %v, the read path of a file gives %v", text, got, want)
		}
	}
}

func codesOf(ds []diag.Diagnostic) []string {
	out := make([]string, len(ds))
	for i, d := range ds {
		out[i] = d.Severity.String() + ":" + string(d.Code) + "@" + d.Path
	}
	return out
}
