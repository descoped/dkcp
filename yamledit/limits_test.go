package yamledit

import (
	"strings"
	"testing"
)

// applyAndParse applies the edits and holds Apply to its rule: what it
// returns, Parse accepts. It returns the output, or the refusal's code.
func applyAndParse(t *testing.T, src []byte, edits ...Edit) ([]byte, *Error) {
	t.Helper()
	f, err := Parse(src)
	if err != nil {
		t.Fatalf("the input does not parse: %v", err)
	}
	out, aerr := f.Apply(edits...)
	if aerr != nil {
		if out != nil {
			t.Fatal("Apply returned bytes with an error")
		}
		refusal, ok := aerr.(*Error)
		if !ok || refusal.Code == "" {
			t.Fatalf("Apply returned an error without a code: %v", aerr)
		}
		return nil, refusal
	}
	if _, err := Parse(out); err != nil {
		t.Fatalf("Apply returned %d bytes that Parse refuses: %v", len(out), err)
	}
	return out, nil
}

// TestOutputSize: Apply never returns more than MaxBytes, the most Parse
// accepts, and refuses with too_large before the result is built.
func TestOutputSize(t *testing.T) {
	const src = "a: 1\n" // the result of Set(a, text) is "a: " + text + "\n"
	a := Path{Key("a")}
	fill := func(n int) string { return strings.Repeat("x", n) }

	t.Run("a result of exactly MaxBytes is returned", func(t *testing.T) {
		t.Parallel()
		out, err := applyAndParse(t, []byte(src), Set(a, String(fill(MaxBytes-4))))
		if err != nil || len(out) != MaxBytes {
			t.Fatalf("got %d bytes and %v, expected %d bytes", len(out), err, MaxBytes)
		}
	})
	t.Run("one byte over is refused", func(t *testing.T) {
		t.Parallel()
		_, err := applyAndParse(t, []byte(src), Set(a, String(fill(MaxBytes-3))))
		if err == nil || err.Code != CodeTooLarge || err.Path != "a" {
			t.Fatalf("got %v, expected too_large at a", err)
		}
	})
	t.Run("a string that alone is over MaxBytes", func(t *testing.T) {
		t.Parallel()
		_, err := applyAndParse(t, []byte(src), Set(a, String(fill(MaxBytes+1))))
		if err == nil || err.Code != CodeTooLarge {
			t.Fatalf("got %v, expected too_large", err)
		}
	})
	t.Run("a plain scalar that alone is over MaxBytes is refused before it is read as YAML", func(t *testing.T) {
		t.Parallel()
		_, err := applyAndParse(t, []byte(src), Set(a, Plain(fill(MaxBytes+1))))
		if err == nil || err.Code != CodeTooLarge {
			t.Fatalf("got %v, expected too_large", err)
		}
	})
	t.Run("keys and strings of one value that are over MaxBytes together", func(t *testing.T) {
		t.Parallel()
		half := fill(MaxBytes/2 + 1)
		for name, v := range map[string]Value{
			"two strings":    Strings(half, half),
			"key and string": Map(F(half, String(half))),
		} {
			if _, err := applyAndParse(t, []byte(src), Set(a, v)); err == nil || err.Code != CodeTooLarge {
				t.Errorf("%s: got %v, expected too_large", name, err)
			}
		}
	})
	t.Run("edits that are over MaxBytes together", func(t *testing.T) {
		t.Parallel()
		half := String(fill(MaxBytes / 2))
		_, err := applyAndParse(t, []byte("a: 1\nb: 2\n"), Set(a, half), Set(Path{Key("b")}, half))
		if err == nil || err.Code != CodeTooLarge || err.Path != "b" {
			t.Fatalf("got %v, expected too_large at b", err)
		}
	})
	t.Run("a value that is small until it is written", func(t *testing.T) {
		t.Parallel()
		// A million short lines under a new key, each indented ten columns
		// as a block scalar: 2 MiB of text, 12 MiB when written.
		lines := String(strings.Repeat("x\n", 1<<20))
		deep := "a:\n  b:\n    c:\n      d:\n        e: 1\n"
		p := Path{Key("a"), Key("b"), Key("c"), Key("d"), Key("new")}
		_, err := applyAndParse(t, []byte(deep), Set(p, lines))
		if err == nil || err.Code != CodeTooLarge {
			t.Fatalf("got %v, expected too_large", err)
		}
		// The same text under a key of the root is indented two columns
		// and fits.
		out, err := applyAndParse(t, []byte(src), Set(Path{Key("new")}, lines))
		if err != nil || !strings.HasPrefix(string(out), "a: 1\nnew: |\n  x\n  x\n") {
			t.Fatalf("got %v, expected the value to be written as a block scalar", err)
		}
	})
	t.Run("escapes count", func(t *testing.T) {
		t.Parallel()
		// A control character is four bytes when written: 3 MiB of them
		// is 12 MiB.
		_, err := applyAndParse(t, []byte(src), Set(a, String(strings.Repeat("\x01", 3<<20))))
		if err == nil || err.Code != CodeTooLarge {
			t.Fatalf("got %v, expected too_large", err)
		}
	})
	t.Run("a file of MaxBytes can still be made smaller, not larger", func(t *testing.T) {
		t.Parallel()
		full := []byte("a: " + fill(MaxBytes-9) + "\nb: 2\n")
		if len(full) != MaxBytes {
			t.Fatalf("the test file is %d bytes", len(full))
		}
		f, err := Parse(full)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			name string
			edit Edit
			code Code
		}{
			{"shrinking", Set(a, String("short")), ""},
			{"the same size", Set(Path{Key("b")}, Int(3)), ""},
			{"one byte more", Set(Path{Key("b")}, Int(33)), CodeTooLarge},
			{"a new key", Set(Path{Key("c")}, Int(3)), CodeTooLarge},
		} {
			out, err := f.Apply(c.edit)
			if CodeOf(err) != c.code {
				t.Errorf("%s: got %v, expected the code %q", c.name, err, c.code)
			}
			if err == nil {
				if _, err := Parse(out); err != nil {
					t.Errorf("%s: Parse refuses what Apply returned: %v", c.name, err)
				}
			}
		}
	})
}

// nest returns a scalar under height nested sequences: a value of that height.
func nest(height int) Value {
	v := String("x")
	for range max(0, height) {
		v = Seq(v)
	}
	return v
}

// deepFlow is a document whose scalar x stands depth levels below the root:
// that many nested flow sequences.
func deepFlow(depth int) []byte {
	return []byte(strings.Repeat("[", depth) + "x" + strings.Repeat("]", depth) + "\n")
}

// deepMapping is a document with the mapping {a: 1} depth levels below the
// root.
func deepMapping(depth int) []byte {
	return []byte(strings.Repeat("[", depth) + "{a: 1}" + strings.Repeat("]", depth) + "\n")
}

func firstItems(n int) Path {
	p := make(Path, n)
	for i := range p {
		p[i] = Index(0)
	}
	return p
}

func newKeys(n int) Path {
	p := make(Path, max(0, n))
	for i := range p {
		p[i] = Key("k")
	}
	return p
}

// TestDepthLimit: the depth of the place and the height of the value are
// counted together, against the depth Parse accepts. One level over is
// refused when the edit is planned, with too_deep and the edit's path.
func TestDepthLimit(t *testing.T) {
	cases := []struct {
		name string
		src  []byte
		edit Edit
		deep bool // the edit is one level over
	}{
		{"deep path, scalar value", deepFlow(maxDepth), Set(firstItems(maxDepth), String("y")), false},
		{"deep path, value one level high", deepFlow(maxDepth), Set(firstItems(maxDepth), nest(1)), true},
		{"deep path, empty collection", deepFlow(maxDepth), Set(firstItems(maxDepth), Seq()), false},
		{"shallow path, deep value at the limit", []byte("a: 1\n"), Set(Path{Key("a")}, nest(maxDepth-1)), false},
		{"shallow path, deep value one over", []byte("a: 1\n"), Set(Path{Key("a")}, nest(maxDepth)), true},
		{"half and half at the limit", deepFlow(maxDepth / 2), Set(firstItems(maxDepth/2), nest(maxDepth/2)), false},
		{"half and half one over", deepFlow(maxDepth / 2), Set(firstItems(maxDepth/2), nest(maxDepth/2+1)), true},
		{"append at the limit", deepFlow(maxDepth), Append(firstItems(maxDepth-1), String("y")), false},
		{"append one over", deepFlow(maxDepth), Append(firstItems(maxDepth-1), nest(1)), true},
		{"append to a shallow sequence, deep item at the limit", []byte("- a\n"), Append(nil, nest(maxDepth-1)), false},
		{"append to a shallow sequence, deep item one over", []byte("- a\n"), Append(nil, nest(maxDepth)), true},
		{"missing parents at the limit", []byte("a: 1\n"), Set(newKeys(maxDepth), String("y")), false},
		{"missing parents one over", []byte("a: 1\n"), Set(newKeys(maxDepth+1), String("y")), true},
		{"missing parents and a deep value at the limit", []byte("a: 1\n"), Set(newKeys(maxDepth/2), nest(maxDepth/2)), false},
		{"missing parents and a deep value one over", []byte("a: 1\n"), Set(newKeys(maxDepth/2), nest(maxDepth/2+1)), true},
		{"missing parents below a deep mapping at the limit", deepMapping(500), Set(append(firstItems(500), newKeys(maxDepth-500)...), String("y")), false},
		{"missing parents below a deep mapping one over", deepMapping(500), Set(append(firstItems(500), newKeys(maxDepth-500+1)...), String("y")), true},
		{"a value that alone is over the limit", []byte("a: 1\n"), Set(Path{Key("a")}, nest(maxDepth+1)), true},
		{"a path with far more missing keys than the limit", []byte("a: 1\n"), Set(newKeys(1<<20), String("y")), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, err := applyAndParse(t, c.src, c.edit)
			switch {
			case c.deep && (err == nil || err.Code != CodeTooDeep):
				t.Fatalf("got %v, expected too_deep", err)
			case c.deep && err.Path != c.edit.path.String():
				t.Fatalf("the refusal names the path %s, expected the edit's", clip(err.Path))
			case !c.deep && err != nil:
				t.Fatalf("got %v, expected the edit to be done", err)
			case !c.deep && len(out) == 0:
				t.Fatal("no output")
			}
		})
	}
}
