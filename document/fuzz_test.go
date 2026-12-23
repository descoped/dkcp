package document_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
)

// FuzzParse proves the contract of Parse on arbitrary bytes: it never panics,
// it returns either a document or an error diagnostic, and an accepted
// document stays within the limits and can be walked and converted.
func FuzzParse(f *testing.F) {
	seeds := []string{
		"", "a: 1\n", "project: x\nunits:\n  - id: a\n    path: a.md\n", "a: &x [1, 2]\nb: *x\n",
		"c: &y {k: *y}\n", "a: !!python/object:os.system x\n", "\xEF\xBB\xBFa: 1\n", "a: 1\n---\nb: 2\n",
		"? [a]\n: 1\n", "<<: {a: 1}\n", "a: |\n  x\n", "a: >-\n  x\n", "{a: [1, {b: ~}]}", "a: \"\\u00e9\\x41\"\n",
		"%YAML 1.1\n---\na: yes\n", "- a\n- b\n", "a:\n\tb: 1\n", "&a [*a]\n", "a: 'it''s'\n", "\x00",
		"a: [[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[1]]]]]]]",
		// Directives (YAML 1.2.2 §6.8) and files with nothing in them.
		"%YAML 1.2\n---\na: 1\n", "# c\n\n%YAML 1.2 # d\n---\na: 1\n", "%YAML 1.2\r\n---\r\na: 1\r\n", "%YAML 1.3\n---\na: 1\n",
		"%TAG !e! tag:example.com,2000:\n---\na: !e!x 1\n", "%YAML 1.2\n%YAML 1.2\n---\na: 1\n", "...\n%YAML 1.1\n---\na: 1\n",
		"--- |\n%YAML 1.2\n", "a: \"x\n%YAML 1.2\n  y\"\n", "%YAML 1.2\n", "%YAML 1.2\n---\n", "---\n", "---", "# c\n", "...\n", "%FOO bar\n---\n",
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	// Real manifests give the fuzzer the shapes that matter.
	for _, pattern := range []string{
		"../conformance/upstream/fixtures/*/*.yaml",
		"../testdata/corpus/upstream/examples/*/knowledge.yaml",
	} {
		paths, _ := filepath.Glob(pattern)
		for _, p := range paths {
			if data, err := os.ReadFile(p); err == nil && len(data) < 16<<10 {
				f.Add(data)
			}
		}
	}

	lim := document.Limits{MaxBytes: 64 << 10, MaxNodes: 20_000, MaxDepth: 32}
	f.Fuzz(func(t *testing.T, data []byte) {
		kept := bytes.Clone(data)
		doc, ds := document.Parse(data, lim)
		// A signature covers the bytes of the file, so Parse never writes
		// to them, also when it reads a "%YAML 1.2" directive.
		if !bytes.Equal(data, kept) {
			t.Fatalf("Parse changed its input")
		}
		if (doc == nil) == (len(ds) == 0) {
			t.Fatalf("want a document or diagnostics, got doc=%v diagnostics=%v", doc != nil, ds)
		}
		if doc == nil {
			for _, d := range ds {
				if d.Severity != diag.SeverityError || d.Code == "" {
					t.Fatalf("a refusal must be an error with a code: %v", d)
				}
			}
			return
		}
		if !bytes.Equal(doc.Bytes(), kept) {
			t.Fatalf("Bytes is not the input")
		}
		nodes, depth := measure(doc.Root(), 0)
		if nodes > lim.MaxNodes || depth > lim.MaxDepth {
			t.Fatalf("accepted %d nodes at depth %d, limits are %d and %d", nodes, depth, lim.MaxNodes, lim.MaxDepth)
		}
		_ = doc.Root().Value()
	})
}

// measure walks the expanded tree and reads every scalar through each typed
// accessor.
func measure(n *document.Node, level int) (nodes, depth int) {
	if n == nil {
		panic("nil node in an accepted document")
	}
	nodes = 1
	switch n.Kind {
	case document.ScalarKind:
		n.Bool()
		n.Int()
		n.Float()
		n.IsNull()
		n.Quoted()
		return 1, 0
	case document.MappingKind:
		for _, e := range n.Entries {
			if e.Key.Kind != document.ScalarKind {
				panic("non-scalar key in an accepted document")
			}
			c, d := measure(e.Value, level+1)
			nodes += 1 + c
			depth = max(depth, d)
		}
	case document.SequenceKind:
		for _, it := range n.Items {
			c, d := measure(it, level+1)
			nodes += c
			depth = max(depth, d)
		}
	default:
		panic("node without a kind")
	}
	return nodes, depth + 1
}
