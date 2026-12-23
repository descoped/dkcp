package document_test

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
)

// TestExpandedTextIsBounded: the node limit counts a long scalar behind an
// anchor as one node per reference, so it does not bound the text a reader
// of the tree goes through. The byte limit does.
func TestExpandedTextIsBounded(t *testing.T) {
	// 100 KiB of text, referred to 50 times: 51 x 100 KiB is over 4 MiB,
	// with a few hundred nodes.
	long := strings.Repeat("x", 100<<10)
	src := "long: &long " + long + "\nrefs: [" + strings.Repeat("*long,", 50) + "]\n"
	d := wantRefusal(t, []byte(src), document.Limits{}, diag.ExpandedTooLarge)
	if d.Line == 0 {
		t.Errorf("the refusal has no position: %v", d)
	}

	// The same file with 30 references stays under the limit.
	ok := "long: &long " + long + "\nrefs: [" + strings.Repeat("*long,", 30) + "]\n"
	if _, diags := document.Parse([]byte(ok), document.Limits{}); diags != nil {
		t.Errorf("31 x 100 KiB is within the limit: %v", diags)
	}
}

func TestExpandedTextLimitIsConfigurable(t *testing.T) {
	src := []byte("a: &a 0123456789\nb: *a\nc: *a\n")
	// The keys are 4 bytes ("a", "b", "c" and the anchor's own key), the
	// value is 10 bytes three times.
	if _, diags := document.Parse(src, document.Limits{MaxExpandedBytes: 33}); diags != nil {
		t.Errorf("33 bytes of text fit a limit of 33: %v", diags)
	}
	wantRefusal(t, src, document.Limits{MaxExpandedBytes: 32}, diag.ExpandedTooLarge)
	// A single scalar over the limit is refused as well.
	wantRefusal(t, []byte("a: 0123456789\n"), document.Limits{MaxExpandedBytes: 5}, diag.ExpandedTooLarge)
}

// TestAFileWithoutAliasesNeverExceedsTheTextLimit: the default text limit
// must never refuse a file for its plain size.
func TestAFileWithoutAliasesNeverExceedsTheTextLimit(t *testing.T) {
	src := "a: " + strings.Repeat("x", document.DefaultMaxBytes-4) + "\n"
	if len(src) != document.DefaultMaxBytes {
		t.Fatalf("test input is %d bytes", len(src))
	}
	if _, diags := document.Parse([]byte(src), document.Limits{}); diags != nil {
		t.Errorf("a file of exactly the size limit: %v", diags)
	}
	if got := document.DefaultLimits().MaxExpandedBytes; got != 4*document.DefaultMaxBytes {
		t.Errorf("default text limit = %d", got)
	}
}

// TestRepeatedLongScalarIsRefusedFast is the review's input: a 690 KB path
// shared by 100,000 units through an alias. Reading it took minutes while
// every reference was scanned again.
func TestRepeatedLongScalarIsRefusedFast(t *testing.T) {
	src := "x-u: &u {path: '" + strings.Repeat("%41", 230_000) + "'}\nunits: [" + strings.Repeat("*u,", 100_000) + "]\n"
	start := time.Now()
	wantRefusal(t, []byte(src), document.Limits{}, diag.ExpandedTooLarge)
	if elapsed := time.Since(start); elapsed > slowdown*2*time.Second {
		t.Errorf("the refusal took %v", elapsed)
	}
}

// TestYAML11LineBreaksAreRefused: NEL, LS and PS break a line in YAML 1.1
// and are ordinary characters in YAML 1.2, so "a: 1<LS>b: 2" is two keys
// to one loader and one key to another.
func TestYAML11LineBreaksAreRefused(t *testing.T) {
	tests := map[string]string{
		"LS between two keys":  "a: 1\u2028b: 2\n",
		"PS between two keys":  "a: 1\u2029b: 2\n",
		"NEL between two keys": "a: 1\u0085b: 2\n",
		"in a quoted scalar":   "a: \"one\u2028two\"\n",
		"in a comment":         "a: 1 # note\u0085\n",
		"in a block scalar":    "a: |\n  one\u2029two\n",
	}
	for name, src := range tests {
		t.Run(name, func(t *testing.T) {
			wantRefusal(t, []byte(src), document.Limits{}, diag.UnsupportedLineBreak)
		})
	}
	d := wantRefusal(t, []byte("a: 1\nbc: x\u2028y\n"), document.Limits{}, diag.UnsupportedLineBreak)
	if d.Line != 2 || d.Column != 6 {
		t.Errorf("position = %d:%d, want 2:6", d.Line, d.Column)
	}
	// Other characters that start with the same bytes are not affected.
	for _, src := range []string{"a: ©\n", "a: \u2027 \u202a €\n", "a: \u0084\u0086\n"} {
		if _, diags := document.Parse([]byte(src), document.Limits{}); diags != nil {
			t.Errorf("%q: %v", src, diags)
		}
	}
}

// TestLongNamesAreCutInMessages: a refusal repeats a key, a tag or an anchor
// name, and each can be as long as the file.
func TestLongNamesAreCutInMessages(t *testing.T) {
	long := strings.Repeat("k", 100_000)
	tests := map[diag.Code]string{
		diag.DuplicateKey:   long + ": 1\n" + long + ": 2\n",
		diag.UnsupportedTag: "a: !" + long + " x\n",
		diag.AliasCycle:     "a: &" + long + " {b: *" + long + "}\n",
	}
	for code, src := range tests {
		t.Run(string(code), func(t *testing.T) {
			d := wantRefusal(t, []byte(src), document.Limits{}, code)
			if len(d.Message) > 400 {
				t.Errorf("message of %d bytes", len(d.Message))
			}
		})
	}
}

// TestLargestLimitsDoNotOverflow: a limit of the largest int means no limit,
// and a limit just below it is a limit like any other. The default of
// MaxExpandedBytes was four times MaxBytes, which for the largest int is a
// negative number that refused every file; and the counts of nodes and of
// text were plain sums, which wrap to a negative count that passes a limit
// larger than half the largest int.
func TestLargestLimitsDoNotOverflow(t *testing.T) {
	for _, max := range []int{math.MaxInt, math.MaxInt - 1, math.MaxInt/4 + 1} {
		if doc, ds := document.Parse([]byte("a: b\n"), document.Limits{MaxBytes: max}); doc == nil {
			t.Errorf("MaxBytes %d refuses a small file: %v", max, ds)
		}
	}

	// Forty levels that each refer nine times to the level below: 9^40
	// nodes, far more than an int holds. The leaves are scalars of one
	// byte, so the text grows the same way.
	bomb := billionLaughs(40)
	none := document.Limits{MaxNodes: math.MaxInt, MaxExpandedBytes: math.MaxInt}
	if doc, ds := document.Parse(bomb, none); doc == nil {
		t.Errorf("limits of the largest int are no limits: %v", ds)
	}
	wantRefusal(t, bomb, document.Limits{MaxNodes: math.MaxInt - 1, MaxExpandedBytes: math.MaxInt}, diag.TooManyNodes)
	wantRefusal(t, bomb, document.Limits{MaxNodes: math.MaxInt, MaxExpandedBytes: math.MaxInt - 1}, diag.ExpandedTooLarge)
	// Every limit between half the largest int and the largest int refuses
	// it too: a wrapped count is never below such a limit by accident.
	for _, shift := range []int{1, 2, 3} {
		limit := math.MaxInt - math.MaxInt>>shift
		wantRefusal(t, bomb, document.Limits{MaxNodes: limit, MaxExpandedBytes: math.MaxInt}, diag.TooManyNodes)
		wantRefusal(t, bomb, document.Limits{MaxNodes: math.MaxInt, MaxExpandedBytes: limit}, diag.ExpandedTooLarge)
	}
}
