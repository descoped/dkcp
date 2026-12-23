package yamledit

import (
	"testing"

	yaml "go.yaml.in/yaml/v4"
)

// TestParserAssumptions pins the behaviour of go.yaml.in/yaml/v4 that the
// scanner is built on. If an upgrade of the library changes one of these,
// this test says so before the property tests do.
func TestParserAssumptions(t *testing.T) {
	root := func(t *testing.T, src string) *yaml.Node {
		t.Helper()
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		return doc.Content[0]
	}

	t.Run("columns count characters, not bytes", func(t *testing.T) {
		// "n\u00e9: [\u00fc, x]": x is the 9th character and the 11th byte.
		m := root(t, "n\u00e9: [\u00fc, x]\n")
		x := m.Content[1].Content[1]
		if x.Line != 1 || x.Column != 9 {
			t.Errorf("x is reported at %d:%d, expected 1:9", x.Line, x.Column)
		}
		// One character outside the basic plane is one column.
		m = root(t, "a: [\U0001F600, x]\n")
		if x := m.Content[1].Content[1]; x.Column != 8 {
			t.Errorf("after an emoji x is reported at column %d, expected 8", x.Column)
		}
	})

	t.Run("a tab is one column", func(t *testing.T) {
		m := root(t, "a:\tone\n")
		if v := m.Content[1]; v.Column != 4 {
			t.Errorf("the value is reported at column %d, expected 4", v.Column)
		}
	})

	t.Run("a node with an anchor or tag is reported where that starts", func(t *testing.T) {
		m := root(t, "a: &x !!str value\n")
		if v := m.Content[1]; v.Column != 4 || v.Anchor != "x" || v.Style&yaml.TaggedStyle == 0 {
			t.Errorf("got column %d, anchor %q, style %d", v.Column, v.Anchor, v.Style)
		}
	})

	t.Run("an absent value is reported after the colon, in flow context at the next token", func(t *testing.T) {
		m := root(t, "a:\nb: {x: , y}\n")
		if v := m.Content[1]; v.Line != 1 || v.Column != 3 || v.Tag != "!!null" {
			t.Errorf("block: %d:%d %s", v.Line, v.Column, v.Tag)
		}
		if v := m.Content[3].Content[1]; v.Column != 8 {
			t.Errorf("flow: column %d, expected 8 (the comma)", v.Column)
		}
	})

	t.Run("NEL, LS and PS count as line breaks", func(t *testing.T) {
		m := root(t, "a: \"x\u0085y\"\nb: \"p\u2028q\"\nc: 1\n")
		if b, c := m.Content[2], m.Content[4]; b.Line != 3 || c.Line != 5 {
			t.Errorf("b on line %d and c on line %d, expected 3 and 5", b.Line, c.Line)
		}
	})

	t.Run("a byte order mark is accepted and not counted", func(t *testing.T) {
		m := root(t, "\ufeffa: 1\n")
		if k := m.Content[0]; k.Column != 1 || k.Value != "a" {
			t.Errorf("got %q at column %d", k.Value, k.Column)
		}
	})

	t.Run("a %YAML 1.2 directive is refused", func(t *testing.T) {
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte("%YAML 1.2\n---\na: 1\n"), &doc); err == nil {
			t.Error("the parser now accepts %YAML 1.2: update TestDocumentMarkersAndDirectives and the findings")
		}
	})

	t.Run("a repeated key is not an error for nodes", func(t *testing.T) {
		if m := root(t, "a: 1\na: 2\n"); len(m.Content) != 4 {
			t.Errorf("got %d nodes, expected both entries", len(m.Content))
		}
	})

	t.Run("strings that YAML 1.1 reads as booleans resolve to strings", func(t *testing.T) {
		// This is why the engine has its own list of what to quote: the
		// parser's answer is not what other readers answer.
		for _, s := range []string{"yes", "no", "on", "off", "y", "n"} {
			if v := root(t, "a: "+s+"\n").Content[1]; v.Tag != "!!str" {
				t.Errorf("%s resolves to %s", s, v.Tag)
			}
		}
	})
}
