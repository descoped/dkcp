package yamledit

import (
	"testing"

	yaml "go.yaml.in/yaml/v4"
)

// fuzzSeeds are small documents that between them hold every construct the
// engine treats specially.
var fuzzSeeds = []string{
	"a: 1\nb: two # c\nc: \"three\"\nd: 'four'\n",
	"units:\n  - id: a\n    path: a.md\n    triggers: [x, y]\n\n  - id: b\n    hints: {size: 1}\n",
	"text: |\n  one\n  two\nfold: >-\n  a\n  b\n\nkeep: |+\n  x\n\nind: |2\n    y\nlast: 1\n",
	"plain: one\n  two\n\n  three\nquoted: \"a\n  b\"\nsingle: 'c\n  d'\n",
	"base: &b\n  x: 1\nuse: *b\nm:\n  <<: *b\n  y: 2\ns: &s str\nt: !!str 12\n",
	"---\na: 1\n...\n",
	"%YAML 1.1\n---\na: [1, {b: 2}, [c]]\ne: []\nf: {}\n",
	"a:\tone\t# c\r\nb:\r\n  - x\r\n  - y\r\n",
	"? a\n: b\n? [c]\n: d\n",
	"a: [\n  one,\n  two, # c\n]\nb: {x: 1,\n    y: 2}\nc: [p: 1, q]\n",
	"n\u00e6: [\u00fc, \U0001F600]\n\u65e5: \"\u672c\" # \u00e6\n",
	"a:\nb: ~\nc:\n  -\n  - x\n  - # c\n    k: v\nd: {x: , y}\n",
	"a: 1\na: 2\n",
	"- a\n- - b\n  - c\n- k: v\n  l: w\n",
	"# head\n\n# above\na: 1 # line\n# foot\n\nb:\n  # in b\n  c: 2\n  # end of b\n",
	"a: |\n  x",
	"{}",
	"[]",
	"hello",
	"a: \"\\\n  b\"\nc: 'd''e'\n",
}

// FuzzApply parses arbitrary input and applies one edit to an arbitrary
// node. Nothing may panic. Whatever Apply returns, Parse must accept, and the
// edit must be visible in it: Apply never returns output that fails the
// re-parse check without an error. Three of the edits reach for the depth
// limit, with a value, with missing parents and with both.
const fuzzOps = 10

func FuzzApply(f *testing.F) {
	for i, seed := range fuzzSeeds {
		for op := range fuzzOps {
			f.Add([]byte(seed), uint8(op), uint16(i*7+op), "value: #"+seed[:min(len(seed), 6)])
		}
	}
	// Seeds at the depth limit: a document that is as deep as Parse reads.
	for op := 7; op < fuzzOps; op++ {
		f.Add(deepFlow(maxDepth), uint8(op), uint16(maxDepth), "x")
		f.Add(deepMapping(maxDepth-2), uint8(op), uint16(maxDepth), "x")
	}
	f.Fuzz(func(t *testing.T, src []byte, op uint8, pick uint16, text string) {
		file, err := Parse(src)
		if err != nil {
			if CodeOf(err) == "" {
				t.Fatalf("Parse returned an error without a code: %v", err)
			}
			return
		}
		n := file.order[int(pick)%len(file.order)]
		p, ok := pathTo(file, n)
		if !ok {
			return
		}
		var edit Edit
		expect := func(*testing.T, *File) {}
		hasValue := func(want string) func(*testing.T, *File) {
			return func(t *testing.T, g *File) {
				r, rerr := g.resolve(p)
				if rerr != nil || r.node == nil || r.node.Kind != yaml.ScalarNode || r.node.Value != want {
					t.Fatalf("the edit is not in the output (%v)", rerr)
				}
			}
		}
		// A height or a number of missing keys around the depth limit, so
		// that the sum with the node's own depth lands on both sides of it.
		reach := (maxDepth - 8 + int(pick)%16) - file.depthOf(n)
		switch op % fuzzOps {
		case 0:
			edit, expect = Set(p, String(text)), hasValue(text)
		case 1:
			edit, expect = Set(p, Plain(text)), hasValue(text)
		case 2:
			p = append(p, Key(text))
			edit, expect = Set(p, String(text)), hasValue(text)
		case 3:
			edit = Delete(p)
			expect = func(t *testing.T, g *File) {
				// After a deleted sequence item the next one has its index.
				if p[len(p)-1].kind == stepKey && g.Has(p) {
					t.Fatal("the deleted key is still there")
				}
			}
		case 4:
			edit = Append(p, Map(F("id", String(text)), F(text, Strings(text, "b"))))
		case 5:
			edit = Set(p, Strings(text, "two", text))
		case 6:
			p = append(p, Key("probe"), Key("nested"))
			edit = Set(p, Map(F("a", Int(1)), F("b", String(text))))
		case 7:
			edit = Set(p, nest(reach))
		case 8:
			edit = Set(append(p, newKeys(reach)...), String(text))
		case 9:
			edit = Set(append(p, newKeys(reach/2)...), nest(reach-reach/2))
		}
		out, err := file.Apply(edit)
		if err != nil {
			if CodeOf(err) == "" {
				t.Fatalf("Apply returned an error without a code: %v", err)
			}
			if out != nil {
				t.Fatal("Apply returned bytes with an error")
			}
			return
		}
		g, err := Parse(out)
		if err != nil {
			t.Fatalf("Apply returned bytes that do not parse: %v\n%q", err, out)
		}
		expect(t, g)
		// The same edit on the result must not fail in a new way: it is
		// either a no-op, a further valid edit, or a coded refusal.
		if _, err := g.Apply(edit); err != nil && CodeOf(err) == "" {
			t.Fatalf("second Apply returned an error without a code: %v", err)
		}
	})
}

// pathTo builds the path of n from the keys and indexes above it. ok is false
// for a node no path can name: a key, or a value under a key that is not a
// scalar.
func pathTo(f *File, n *yaml.Node) (Path, bool) {
	var rev []Step
	for {
		in := f.info[n]
		parent := in.parent
		if parent == nil {
			break
		}
		switch parent.Kind {
		case yaml.SequenceNode:
			rev = append(rev, Index(in.index))
		case yaml.MappingNode:
			if in.index%2 == 0 || parent.Content[in.index-1].Kind != yaml.ScalarNode {
				return nil, false
			}
			rev = append(rev, Key(parent.Content[in.index-1].Value))
		default:
			return nil, false
		}
		n = parent
	}
	if len(rev) == 0 {
		return nil, false
	}
	p := make(Path, len(rev))
	for i, s := range rev {
		p[len(rev)-1-i] = s
	}
	return p, true
}
