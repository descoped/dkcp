package yamledit_test

// One failing test for each defect the review confirmed. See
// docs/findings-inbox/yamledit-review.md for the evidence and the fixes.

import (
	"testing"

	"github.com/descoped/dkcp/yamledit"
)

func rvApply(t *testing.T, src, want string, edits ...yamledit.Edit) {
	t.Helper()
	f, err := yamledit.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Check(edits...); err != nil {
		t.Fatalf("Check: %v", err)
	}
	if out, err := f.Apply(edits...); err != nil {
		t.Errorf("%q: %v", src, err)
	} else if string(out) != want {
		t.Errorf("%q gives\n%q, want\n%q", src, out, want)
	}
}

func rvKey(name string) yamledit.Path { return yamledit.Path{yamledit.Key(name)} }

// Finding R1. The last two entries of a file without a final line break are
// deleted together. Each delete takes a line break, and they take the same
// one: overlapping_edits.
func TestReviewDeleteTheLastTwoEntries(t *testing.T) {
	rvApply(t, "a: 1\nb: 2\nc: 3", "a: 1", yamledit.Delete(rvKey("b")), yamledit.Delete(rvKey("c")))
	rvApply(t, "a: 1\r\nb: 2\r\nc: 3", "a: 1", yamledit.Delete(rvKey("b")), yamledit.Delete(rvKey("c")))
}

// Finding R2. The only entry of a flow collection with a trailing comma: the
// comma stays, and {,} is no YAML. The check of the result catches it.
func TestReviewDeleteBeforeATrailingComma(t *testing.T) {
	rvApply(t, "a: {b: 1,}\n", "a: {}\n", yamledit.Delete(yamledit.Path{yamledit.Key("a"), yamledit.Key("b")}))
	rvApply(t, "a: [b, ]\n", "a: []\n", yamledit.Delete(yamledit.Path{yamledit.Key("a"), yamledit.Index(0)}))
}

// Finding R3. The file ends in "key:" without a line break. One edit gives
// the key a value and another adds an entry. The new entry is written before
// the value when it is asked for first, and in every nested mapping.
func TestReviewValueAndEntryAtTheEnd(t *testing.T) {
	value, entry := yamledit.String("x"), yamledit.String("z")
	rvApply(t, "a: 1\nb:", "a: 1\nb: x\nc: z", yamledit.Set(rvKey("c"), entry), yamledit.Set(rvKey("b"), value))
	in := func(key string) yamledit.Path { return yamledit.Path{yamledit.Key("m"), yamledit.Key(key)} }
	rvApply(t, "m:\n  b:", "m:\n  b: x\n  c: z", yamledit.Set(in("b"), value), yamledit.Set(in("c"), entry))
}
