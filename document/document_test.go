package document_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/descoped/descoped-kcp/diag"
	"github.com/descoped/descoped-kcp/document"
)

func mustParse(t *testing.T, src string) *document.Node {
	t.Helper()
	doc, ds := document.Parse([]byte(src), document.Limits{})
	if doc == nil {
		t.Fatalf("Parse refused the input: %v", ds)
	}
	if len(ds) != 0 {
		t.Fatalf("Parse returned a document and diagnostics: %v", ds)
	}
	return doc.Root()
}

// wantRefusal asserts that the input is refused with exactly the given code.
func wantRefusal(t *testing.T, data []byte, lim document.Limits, code diag.Code) diag.Diagnostic {
	t.Helper()
	doc, ds := document.Parse(data, lim)
	if doc != nil {
		t.Fatalf("Parse accepted the input, want %s", code)
	}
	if len(ds) != 1 {
		t.Fatalf("want one diagnostic, got %v", ds)
	}
	if ds[0].Code != code || ds[0].Severity != diag.SeverityError {
		t.Fatalf("want error %s, got %v", code, ds[0])
	}
	return ds[0]
}

func TestSizeLimit(t *testing.T) {
	big := []byte("a: " + strings.Repeat("x", document.DefaultMaxBytes) + "\n")
	wantRefusal(t, big, document.Limits{}, diag.TooLarge)

	// The limit is the largest size that is accepted, and it is configurable.
	src := []byte("a: 1\n")
	wantRefusal(t, src, document.Limits{MaxBytes: len(src) - 1}, diag.TooLarge)
	if doc, ds := document.Parse(src, document.Limits{MaxBytes: len(src)}); doc == nil {
		t.Fatalf("a file of exactly MaxBytes was refused: %v", ds)
	}
	if doc, ds := document.Parse(big, document.Limits{MaxBytes: len(big)}); doc == nil {
		t.Fatalf("a raised limit was not applied: %v", ds)
	}
}

func TestByteOrderMarkIsRefused(t *testing.T) {
	for name, bom := range map[string]string{
		"utf-8":     "\xEF\xBB\xBF",
		"utf-16 le": "\xFF\xFE",
		"utf-16 be": "\xFE\xFF",
		"utf-32 be": "\x00\x00\xFE\xFF",
	} {
		t.Run(name, func(t *testing.T) {
			wantRefusal(t, []byte(bom+"project: x\n"), document.Limits{}, diag.BOMPresent)
		})
	}
}

func TestInvalidUTF8IsRefused(t *testing.T) {
	d := wantRefusal(t, []byte("project: x\nname: \xC3\x28\n"), document.Limits{}, diag.NotUTF8)
	if d.Line != 2 || d.Column != 7 {
		t.Errorf("position = %d:%d, want 2:7", d.Line, d.Column)
	}
	// Latin-1 text is the common real case.
	wantRefusal(t, []byte("project: caf\xE9\n"), document.Limits{}, diag.NotUTF8)
}

func TestExactlyOneDocument(t *testing.T) {
	wantRefusal(t, []byte("a: 1\n---\nb: 2\n"), document.Limits{}, diag.MultipleDocuments)
	wantRefusal(t, []byte("a: 1\n---\nb: 2\n---\nc: 3\n"), document.Limits{}, diag.MultipleDocuments)
	for _, empty := range []string{"", "\n", "# only a comment\n", "   \n\n"} {
		wantRefusal(t, []byte(empty), document.Limits{}, diag.EmptyDocument)
	}
	// One document with explicit markers is still one document.
	mustParse(t, "---\na: 1\n...\n")
}

func TestInvalidYAMLIsRefused(t *testing.T) {
	for name, src := range map[string]string{
		"unclosed flow":   "a: [1, 2\n",
		"tab indentation": "a:\n\tb: 1\n",
		"unknown anchor":  "a: *nope\n",
		"bad indentation": "a: 1\n  b: 2\n",
		"control char":    "a: \x01\n",
	} {
		t.Run(name, func(t *testing.T) {
			wantRefusal(t, []byte(src), document.Limits{}, diag.InvalidYAML)
		})
	}
}

func TestInvalidYAMLHasAPosition(t *testing.T) {
	d := wantRefusal(t, []byte("a: 1\nb: [1, 2\n"), document.Limits{}, diag.InvalidYAML)
	if d.Line == 0 {
		t.Errorf("no position on %v", d)
	}
}

func TestOnlyCoreTagsAreAccepted(t *testing.T) {
	refused := []string{
		"a: !!python/object:os.system x\n",
		"a: !!python/object/apply:os.system [echo]\n",
		"a: !!javax.script.ScriptEngineManager [x]\n",
		"a: !ruby/object:Gem::Installer {i: x}\n",
		"a: !custom {b: 1}\n",
		"a: !local text\n",
		"a: !!binary aGk=\n",
		"a: !!timestamp 2026-01-01\n",
		"a: !!set {x: ~}\n",
		"a: !!omap [x: 1]\n",
		"a: !<tag:example.com,2026:thing> x\n",
		"!!python/object:foo {a: 1}\n",
		// A core tag on the wrong kind of node is refused too.
		"a: !!map text\n",
		"a: !!str {b: 1}\n",
		"a: !!seq {b: 1}\n",
		"!!python/name:os.system a: 1\n",
	}
	for _, src := range refused {
		t.Run(src, func(t *testing.T) {
			wantRefusal(t, []byte(src), document.Limits{}, diag.UnsupportedTag)
		})
	}

	root := mustParse(t, "a: !!str 12\nb: !!int 12\nc: !!map {k: v}\nd: !!seq [1]\ne: ! 12\nf: !<tag:yaml.org,2002:str> 12\ng: !!null ''\nh: !!bool true\ni: !!float 1\n")
	for key, tag := range map[string]string{
		"a": document.TagString, "b": document.TagInt, "c": document.TagMapping, "d": document.TagSequence,
		"e": document.TagString, "f": document.TagString, "g": document.TagNull, "h": document.TagBool,
		"i": document.TagFloat,
	} {
		if got := root.Get(key).Tag; got != tag {
			t.Errorf("%s: tag = %q, want %q", key, got, tag)
		}
	}
	if _, ok := root.Get("a").Int(); ok {
		t.Error("!!str 12 read as an integer")
	}
	if v, ok := root.Get("b").Int(); !ok || v != 12 {
		t.Error("!!int 12 not read as an integer")
	}
}

func TestDuplicateKeysAreRefused(t *testing.T) {
	d := wantRefusal(t, []byte("a: 1\nb: 2\na: 3\n"), document.Limits{}, diag.DuplicateKey)
	if d.Line != 3 || d.Column != 1 {
		t.Errorf("position = %d:%d, want 3:1", d.Line, d.Column)
	}
	wantRefusal(t, []byte("x:\n  - k: 1\n    k: 2\n"), document.Limits{}, diag.DuplicateKey)
	wantRefusal(t, []byte("{a: 1, a: 2}\n"), document.Limits{}, diag.DuplicateKey)
	// Keys are compared as source text, so quoting does not make a new key.
	wantRefusal(t, []byte("a: 1\n\"a\": 2\n"), document.Limits{}, diag.DuplicateKey)
	// The same key in two different mappings is fine.
	mustParse(t, "x: {a: 1}\ny: {a: 2}\n")
}

func TestNonScalarKeyIsRefused(t *testing.T) {
	wantRefusal(t, []byte("? [a, b]\n: 1\n"), document.Limits{}, diag.NonScalarKey)
	wantRefusal(t, []byte("? {a: b}\n: 1\n"), document.Limits{}, diag.NonScalarKey)
	wantRefusal(t, []byte("m: &m {a: 1}\nx:\n  *m : 1\n"), document.Limits{}, diag.NonScalarKey)
	// An alias to a scalar is a scalar key.
	root := mustParse(t, "name: &n id\nx:\n  *n : 1\n")
	if root.Get("x").Get("id") == nil {
		t.Error("alias key was not resolved to its scalar")
	}
}

func TestMergeKeyIsRefused(t *testing.T) {
	wantRefusal(t, []byte("base: &b {x: 1}\nd:\n  <<: *b\n  y: 2\n"), document.Limits{}, diag.MergeKey)
	// Quoted, it is an ordinary key.
	mustParse(t, "d:\n  \"<<\": 1\n")
}

func TestAliasesShareTheTargetNode(t *testing.T) {
	root := mustParse(t, "a: &x [1, 2]\nb: *x\n")
	if root.Get("a") != root.Get("b") {
		t.Error("an alias did not resolve to its target node")
	}
}

func TestAliasCycleIsRefused(t *testing.T) {
	wantRefusal(t, []byte("c: &y {k: *y}\n"), document.Limits{}, diag.AliasCycle)
	wantRefusal(t, []byte("c: &y [1, [2, *y]]\n"), document.Limits{}, diag.AliasCycle)
	wantRefusal(t, []byte("&top\na: *top\n"), document.Limits{}, diag.AliasCycle)
}

// billionLaughs builds the classic alias bomb: each level holds the level
// below it nine times.
func billionLaughs(levels int) []byte {
	var b strings.Builder
	b.WriteString("a0: &a0 [x, x, x, x, x, x, x, x, x]\n")
	for i := 1; i < levels; i++ {
		fmt.Fprintf(&b, "a%d: &a%d [", i, i)
		for j := 0; j < 9; j++ {
			if j > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "*a%d", i-1)
		}
		b.WriteString("]\n")
	}
	return []byte(b.String())
}

func TestAliasExpansionIsBounded(t *testing.T) {
	// Nine levels expand to 9^9 scalars from under 600 bytes.
	bomb := billionLaughs(9)
	if len(bomb) > 1000 {
		t.Fatalf("the test input should be small, got %d bytes", len(bomb))
	}
	wantRefusal(t, bomb, document.Limits{}, diag.TooManyNodes)

	// A deeper bomb must not overflow the counter and slip through.
	wantRefusal(t, billionLaughs(40), document.Limits{}, diag.TooManyNodes)

	// Modest reuse is accepted.
	mustParse(t, string(billionLaughs(3)))

	// The count is of expanded nodes, and the limit is configurable.
	src := []byte("a: &x [1, 2, 3]\nb: *x\nc: *x\n") // 1 + 3 keys + 3*4 = 16 nodes
	wantRefusal(t, src, document.Limits{MaxNodes: 15}, diag.TooManyNodes)
	if doc, ds := document.Parse(src, document.Limits{MaxNodes: 16}); doc == nil {
		t.Fatalf("16 nodes refused at a limit of 16: %v", ds)
	}
}

func TestDepthIsBounded(t *testing.T) {
	flow := strings.Repeat("[", 100) + strings.Repeat("]", 100)
	wantRefusal(t, []byte("a: "+flow+"\n"), document.Limits{}, diag.TooDeep)

	var block strings.Builder
	for i := 0; i < 100; i++ {
		block.WriteString(strings.Repeat(" ", i) + "k:\n")
	}
	block.WriteString(strings.Repeat(" ", 100) + "v\n")
	wantRefusal(t, []byte(block.String()), document.Limits{}, diag.TooDeep)

	// Depth through aliases counts: each level is shallow in the source.
	var chain strings.Builder
	chain.WriteString("a0: &a0 [x]\n")
	for i := 1; i < 100; i++ {
		fmt.Fprintf(&chain, "a%d: &a%d [*a%d]\n", i, i, i-1)
	}
	wantRefusal(t, []byte(chain.String()), document.Limits{}, diag.TooDeep)

	// The limit is the deepest nesting that is accepted.
	src := []byte("a: [[1]]\n") // mapping, sequence, sequence
	wantRefusal(t, src, document.Limits{MaxDepth: 2}, diag.TooDeep)
	if doc, ds := document.Parse(src, document.Limits{MaxDepth: 3}); doc == nil {
		t.Fatalf("depth 3 refused at a limit of 3: %v", ds)
	}
}

func TestPositions(t *testing.T) {
	root := mustParse(t, "project: demo\nunits:\n  - id: a\n    path: x.md\n")
	if root.Line != 1 || root.Column != 1 {
		t.Errorf("root at %d:%d", root.Line, root.Column)
	}
	units := root.Get("units")
	if units.Line != 3 || units.Column != 3 {
		t.Errorf("units at %d:%d, want 3:3", units.Line, units.Column)
	}
	path := units.Items[0].Get("path")
	if path.Line != 4 || path.Column != 11 {
		t.Errorf("path at %d:%d, want 4:11", path.Line, path.Column)
	}
	if key := units.Items[0].Entries[1].Key; key.Line != 4 || key.Column != 5 {
		t.Errorf("path key at %d:%d, want 4:5", key.Line, key.Column)
	}
}

// Finding P1: a scalar is its source text. The loader's implicit typing must
// not reach the caller.
func TestScalarsKeepTheirSourceText(t *testing.T) {
	root := mustParse(t, `
version: 1.10
answer: yes
date: 2026-02-28
octal: 010
quoted: "true"
single: 'it''s'
escaped: "a\tb"
empty:
tilde: ~
literal: |
  two
  lines
folded: >
  one
  line
hex: 0x1F
`)
	for key, want := range map[string]struct {
		text   string
		quoted bool
	}{
		"version": {"1.10", false},
		"answer":  {"yes", false},
		"date":    {"2026-02-28", false},
		"octal":   {"010", false},
		"quoted":  {"true", true},
		"single":  {"it's", true},
		"escaped": {"a\tb", true},
		"empty":   {"", false},
		"tilde":   {"~", false},
		"literal": {"two\nlines\n", true},
		"folded":  {"one line\n", true},
		"hex":     {"0x1F", false},
	} {
		n := root.Get(key)
		if n == nil {
			t.Fatalf("%s: missing", key)
		}
		if n.Kind != document.ScalarKind || n.Text != want.text || n.Quoted() != want.quoted {
			t.Errorf("%s: kind=%v text=%q quoted=%v, want scalar %q quoted=%v", key, n.Kind, n.Text, n.Quoted(), want.text, want.quoted)
		}
	}
}

func TestBoolIsYAML12Only(t *testing.T) {
	cases := []struct {
		src       string
		value, ok bool
	}{
		{"true", true, true}, {"True", true, true}, {"TRUE", true, true},
		{"false", false, true}, {"False", false, true}, {"FALSE", false, true},
		{"yes", false, false}, {"no", false, false}, {"on", false, false}, {"off", false, false},
		{"Yes", false, false}, {"y", false, false}, {"n", false, false},
		{"tRue", false, false}, {"ture", false, false}, {"1", false, false}, {"0", false, false},
		{`"true"`, false, false}, {"'false'", false, false}, {"~", false, false},
		{"!!bool true", true, true}, {"!!str true", false, false}, {"!!bool yes", false, false},
		{"[true]", false, false},
	}
	for _, c := range cases {
		n := mustParse(t, "v: "+c.src+"\n").Get("v")
		if v, ok := n.Bool(); v != c.value || ok != c.ok {
			t.Errorf("Bool(%s) = %v, %v; want %v, %v", c.src, v, ok, c.value, c.ok)
		}
	}
}

func TestIntIsCoreSchema(t *testing.T) {
	cases := []struct {
		src   string
		value int64
		ok    bool
	}{
		{"0", 0, true}, {"12", 12, true}, {"-3", -3, true}, {"+7", 7, true},
		{"010", 10, true}, // decimal in YAML 1.2; a YAML 1.1 loader reads 8
		{"0o17", 15, true}, {"0x1F", 31, true},
		{"1_000", 0, false}, {"1.0", 0, false}, {"1e3", 0, false}, {"0b11", 0, false},
		{`"12"`, 0, false}, {"twelve", 0, false}, {"", 0, false}, {"-x", 0, false},
		{"0x", 0, false}, {"0o8", 0, false}, {"99999999999999999999", 0, false},
		{"12:30", 0, false}, // sexagesimal in YAML 1.1
	}
	for _, c := range cases {
		n := mustParse(t, "v: "+c.src+"\n").Get("v")
		if v, ok := n.Int(); v != c.value || ok != c.ok {
			t.Errorf("Int(%s) = %v, %v; want %v, %v", c.src, v, ok, c.value, c.ok)
		}
	}
}

func TestFloatIsFiniteCoreSchema(t *testing.T) {
	cases := []struct {
		src   string
		value float64
		ok    bool
	}{
		{"0.5", 0.5, true}, {"1", 1, true}, {"-0.25", -0.25, true}, {".5", 0.5, true},
		{"1.", 1, true}, {"1e3", 1000, true}, {"1.5E-1", 0.15, true}, {"+2.0", 2, true},
		{".inf", 0, false}, {"-.inf", 0, false}, {".nan", 0, false}, {"NaN", 0, false},
		{"Inf", 0, false}, {"1e999", 0, false}, {"1,5", 0, false}, {`"0.5"`, 0, false},
		{".", 0, false}, {"e3", 0, false}, {"1e", 0, false}, {"0x1p-2", 0, false},
		{"1_0.5", 0, false}, {"!!float 2", 2, true}, {"!!int 2", 2, true}, {"!!str 2", 0, false},
	}
	for _, c := range cases {
		n := mustParse(t, "v: "+c.src+"\n").Get("v")
		if v, ok := n.Float(); v != c.value || ok != c.ok {
			t.Errorf("Float(%s) = %v, %v; want %v, %v", c.src, v, ok, c.value, c.ok)
		}
	}
}

func TestIsNull(t *testing.T) {
	for src, want := range map[string]bool{
		"": true, "~": true, "null": true, "Null": true, "NULL": true, "!!null x": true,
		`""`: false, `"null"`: false, "nil": false, "none": false, "!!str null": false, "[]": false,
	} {
		n := mustParse(t, "v: "+src+"\n").Get("v")
		if got := n.IsNull(); got != want {
			t.Errorf("IsNull(%q) = %v, want %v", src, got, want)
		}
	}
}

func TestValueUsesTheCoreSchema(t *testing.T) {
	root := mustParse(t, "a: yes\nb: true\nc: 010\nd: 1.50\ne: 2026-02-28\nf: ~\ng: [1, x]\nh: {k: 'true'}\n")
	got := root.Value()
	want := map[string]any{
		"a": "yes", "b": true, "c": int64(10), "d": 1.5, "e": "2026-02-28", "f": nil,
		"g": []any{int64(1), "x"}, "h": map[string]any{"k": "true"},
	}
	if fmt.Sprintf("%#v", got) != fmt.Sprintf("%#v", want) {
		t.Errorf("Value() = %#v\nwant      %#v", got, want)
	}
}

func TestGetOnNonMapping(t *testing.T) {
	root := mustParse(t, "a: [1]\n")
	if root.Get("a").Get("x") != nil || root.Get("missing").Get("x") != nil {
		t.Error("Get on a non-mapping or nil node must return nil")
	}
	var n *document.Node
	if n.Quoted() || n.IsNull() {
		t.Error("nil node must be neither quoted nor null")
	}
	if _, ok := n.Bool(); ok {
		t.Error("nil node read as a boolean")
	}
}

func TestBytesAreKept(t *testing.T) {
	src := []byte("a: 1\r\n")
	doc, _ := document.Parse(src, document.Limits{})
	if doc == nil || string(doc.Bytes()) != string(src) {
		t.Error("Bytes() must return the input unchanged")
	}
}
