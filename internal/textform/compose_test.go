package textform

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// caseFoldingDigest is the SHA-256 of the mappings of status C and S in
// CaseFolding.txt of Unicode 17.0.0, computed from the file and not from
// this package: 1512 lines "XXXX;YYYY" with a line feed, ordered by code
// point, in upper-case hexadecimal with at least four digits.
const caseFoldingDigest = "d51a3116370e8abd340b9a8430489b5d89dd555c105bc32e2859f1aa23da194e"

// TestFoldRuneIsCaseFolding compares the folding of every code point with
// the Unicode file. The standard library has no table of it, and one mapping
// (U+FB05 to U+FB06) cannot be computed from the tables it has.
func TestFoldRuneIsCaseFolding(t *testing.T) {
	if unicode.Version != "17.0.0" {
		t.Fatalf("Unicode %s: compute the digest again from its CaseFolding.txt", unicode.Version)
	}
	digest := sha256.New()
	mappings := 0
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if f := foldRune(r); f != r {
			mappings++
			fmt.Fprintf(digest, "%04X;%04X\n", r, f)
		}
	}
	if mappings != 1512 {
		t.Errorf("%d code points fold, want 1512", mappings)
	}
	if got := hex.EncodeToString(digest.Sum(nil)); got != caseFoldingDigest {
		t.Errorf("the foldings have the digest %s, want %s", got, caseFoldingDigest)
	}
	for _, in := range []string{"\uFB05", "\uFB06"} {
		if got := Normalize(in); got != "\uFB06" {
			t.Errorf("Normalize(%+q) = %+q, want %+q", in, got, "\uFB06")
		}
	}
}

// TestNormalizeManyMarks checks that Form C holds for any number of
// combining marks in a row. norm.NFC inserts U+034F after 30, and a field
// that contains a term would then not contain it in normal form.
func TestNormalizeManyMarks(t *testing.T) {
	below, left, dot, acute := "\u0316", "\u0317", "\u0323", "\u0301"
	cases := []struct {
		name, in, want string
	}{
		{"one class keeps its order", "X" + strings.Repeat(below, 5) + strings.Repeat(left, 35), "x" + strings.Repeat(below, 5) + strings.Repeat(left, 35)},
		{"marks without a starter", strings.Repeat(left, 35), strings.Repeat(left, 35)},
		{"two classes are ordered", "x" + strings.Repeat(acute+dot, 40), "x" + strings.Repeat(dot, 40) + strings.Repeat(acute, 40)},
		{"the last mark composes with the starter", "e" + strings.Repeat("\u0334", 40) + acute, "\u00E9" + strings.Repeat("\u0334", 40)},
		{"a mark of the same class blocks", "x" + strings.Repeat("\u0315", 40) + "e" + acute, "x" + strings.Repeat("\u0315", 40) + "\u00E9"},
		{"composition after folding", "J\u030C" + strings.Repeat(acute, 40), "\u01F0" + strings.Repeat(acute, 40)},
		{"a written joiner stays", "x\u034F" + strings.Repeat(left, 40), "x\u034F" + strings.Repeat(left, 40)},
		{"Hangul after the run", "x" + strings.Repeat(left, 40) + "\u1112\u1161\u11AB", "x" + strings.Repeat(left, 40) + "\uD55C"},
		{"bytes that are not UTF-8", "\xff" + strings.Repeat(left, 40), "\uFFFD" + strings.Repeat(left, 40)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Normalize(tc.in)
			if got != tc.want {
				t.Errorf("Normalize(%+q)\n got %+q\nwant %+q", tc.in, got, tc.want)
			}
			if again := Normalize(got); again != got {
				t.Errorf("not idempotent: %+q, then %+q", got, again)
			}
		})
	}
}

// TestComposeAllIsFormC compares composeAll with norm.NFC on texts to which
// norm.NFC adds nothing: every code point, alone and among marks, and random
// texts of the characters that decompose and compose.
func TestComposeAllIsFormC(t *testing.T) {
	check := func(text string) {
		if got, want := composeAll(text), norm.NFC.String(text); got != want {
			t.Fatalf("composeAll(%+q) = %+q, want %+q", text, got, want)
		}
	}
	var pool []rune
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if !utf8.ValidRune(r) {
			continue
		}
		c := string(r)
		check(c)
		p := norm.NFC.PropertiesString(c)
		if p.Decomposition() != nil || p.CCC() != 0 || !p.BoundaryBefore() {
			check("a" + c + "\u0301")
			check("\u00E2" + c + "\u0323")
			check(c + "\u0338" + c)
			pool = append(pool, r)
		}
	}
	pool = append(pool, 'a', 'e', 'o', 'u', 'A', 'x', 0x1100, 0x1161, 0x11A8, 0xAC00, 0x0B47, 0x0DD9, 0x09C7, 0x110B9)
	random := rand.New(rand.NewPCG(17, 0))
	for range 200_000 {
		text := make([]rune, 1+random.IntN(7))
		for i := range text {
			text[i] = pool[random.IntN(len(pool))]
			if random.IntN(3) == 0 {
				text[i] = rune(0x300 + random.IntN(0x50))
			}
			if random.IntN(3) == 0 {
				text[i] = pool[len(pool)-1-random.IntN(14)]
			}
		}
		check(string(text))
	}
}

// TestNormalizeWorkIsBounded puts a mebibyte of marks in two classes on one
// letter. Ordering or composition that compared each mark with every other
// would not end within the time limit of a test run.
func TestNormalizeWorkIsBounded(t *testing.T) {
	in := "e" + strings.Repeat("\u0301\u0323", 1<<18)
	got := Normalize(in)
	if !strings.HasPrefix(got, "\u1EB9\u0323") || !strings.HasSuffix(got, "\u0301") || strings.Contains(got, norm.GraphemeJoiner) {
		t.Error("the marks are not in canonical order")
	}
}
