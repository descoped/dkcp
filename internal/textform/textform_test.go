package textform

import (
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// TestPackageIsALeaf: the package imports the standard library and the
// normalisation tables, and nothing else. manifest imports it, so anything
// it imported would become an import of the model.
func TestPackageIsALeaf(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		checked++
		for _, spec := range file.Imports {
			path, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			// A path of the standard library has no dot in its first
			// element.
			first, _, _ := strings.Cut(path, "/")
			if strings.Contains(first, ".") && path != "golang.org/x/text/unicode/norm" {
				t.Errorf("%s imports %s", name, path)
			}
		}
	}
	if checked == 0 {
		t.Error("no source file was checked")
	}
}

// TestUnicodeVersionsAgree pins that the case tables of the standard library
// and the normalisation tables of golang.org/x/text describe the same
// version of Unicode. The normal form uses both, and text matched with
// tables of two versions could differ for the characters added in between.
func TestUnicodeVersionsAgree(t *testing.T) {
	if unicode.Version != norm.Version {
		t.Errorf("unicode %s, norm %s: the normal form mixes two versions of Unicode", unicode.Version, norm.Version)
	}
}

// TestNormalizeFoldsCase checks simple case folding against the mappings of
// status C and S in CaseFolding.txt, for the characters where a lower-casing
// function gives another answer.
func TestNormalizeFoldsCase(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"ASCII", "DePloY", "deploy"},
		{"already folded", "deploy-guide/v2.md", "deploy-guide/v2.md"},
		{"Latin-1", "ÅPNINGSTIDER", "åpningstider"},
		{"Kelvin sign folds to k", "\u212A", "k"},
		{"long s folds to s", "\u017F", "s"},
		{"micro sign folds to Greek mu", "\u00B5", "\u03BC"},
		{"capital sigma", "ΟΔΟΣ", "οδοσ"},
		{"final sigma folds to sigma", "οδός", "οδόσ"},
		{"sharp s has no simple folding", "straße", "straße"},
		{"capital sharp s folds to sharp s, not to ss", "STRA\u1E9EE", "straße"},
		{"dotted capital I has no simple folding", "\u0130", "\u0130"},
		{"dotless small i has no simple folding", "\u0131", "\u0131"},
		{"capital I folds to i in every locale", "TITLE", "title"},
		{"titlecase digraph", "\u01C5", "\u01C6"},
		{"Cherokee folds to the capital letter", "\uAB70", "\u13A0"},
		{"Cherokee small letter", "\u13F8", "\u13F0"},
		{"Georgian Mtavruli folds to Mkhedruli", "\u1C90", "\u10D0"},
		{"Cyrillic", "ПРИВЕТ", "привет"},
		{"ohm sign folds to omega", "\u2126", "\u03C9"},
		{"combining ypogegrammeni folds to iota", "\u0345", "\u03B9"},
		{"no case", "日本語 123", "日本語 123"},
		{"empty", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Normalize(tc.in); got != tc.want {
				t.Errorf("Normalize(%+q) = %+q, want %+q", tc.in, got, tc.want)
			}
		})
	}
}

// TestNormalizeComposes checks Normalization Form C: a base letter and a
// combining mark equal the composed letter.
func TestNormalizeComposes(t *testing.T) {
	if got, want := Normalize("cafe\u0301"), "caf\u00e9"; got != want {
		t.Errorf("got %+q, want %+q", got, want)
	}
	if Normalize("CAFE\u0301") != Normalize("caf\u00e9") {
		t.Error("a decomposed capital and a composed small letter must match")
	}
}

// TestNormalizeComposesAfterFolding pins the second pass of Form C. A capital
// J with a combining caron has no composed form; the small j with a caron
// does (U+01F0). Form C followed by folding alone leaves the first as two
// code points and the second as one, and the two would not match.
func TestNormalizeComposesAfterFolding(t *testing.T) {
	upper, lower := "J\u030C", "\u01F0"
	if norm.NFC.String(upper) != upper {
		t.Fatalf("the premise does not hold: %+q composes", upper)
	}
	if got := Normalize(upper); got != lower {
		t.Errorf("Normalize(%+q) = %+q, want %+q", upper, got, lower)
	}
	if got := Normalize(lower); got != lower {
		t.Errorf("Normalize(%+q) = %+q, want %+q", lower, got, lower)
	}
}

// assigned calls visit for every code point that is a letter, a mark, a
// number, a symbol or punctuation: every code point with a case mapping or a
// decomposition is among them.
func assigned(visit func(r rune)) {
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if unicode.In(r, unicode.L, unicode.M, unicode.N, unicode.S, unicode.P) {
			visit(r)
		}
	}
}

// TestFoldRuneIsOneFoldingPerSet checks, for every code point, that all the
// code points that fold together have the same folding, that the folding is
// one of them, and that folding twice changes nothing. Without the first
// property two spellings of a word would not match.
func TestFoldRuneIsOneFoldingPerSet(t *testing.T) {
	sets := 0
	assigned(func(r rune) {
		f := foldRune(r)
		if foldRune(f) != f {
			t.Fatalf("%U folds to %U, which folds to %U", r, f, foldRune(f))
		}
		next := unicode.SimpleFold(r)
		if next != r {
			sets++
		}
		if foldRune(next) != f {
			t.Fatalf("%U and %U fold together but to %U and %U", r, next, f, foldRune(next))
		}
		inSet := f == r
		for m := next; m != r; m = unicode.SimpleFold(m) {
			if m == f {
				inSet = true
			}
		}
		if !inSet {
			t.Fatalf("%U folds to %U, which is not among the code points it folds with", r, f)
		}
	})
	if sets < 2000 {
		t.Errorf("only %d code points with a case folding were visited", sets)
	}
}

// TestNormalizeIdempotent checks that the normal form of a normal form is
// itself, for every code point alone and for every cased letter followed by
// each of a few combining marks. The callers rely on it: the query puts a
// term in normal form a second time, and a trigger key is compared with the
// key of text that may be in normal form already.
func TestNormalizeIdempotent(t *testing.T) {
	check := func(s string) {
		once := Normalize(s)
		if twice := Normalize(once); twice != once {
			t.Fatalf("Normalize(%+q) = %+q, and again %+q", s, once, twice)
		}
	}
	marks := []rune{0x0301, 0x0308, 0x030C, 0x0323, 0x0345}
	assigned(func(r rune) {
		check(string(r))
		if unicode.SimpleFold(r) == r {
			return
		}
		for _, mark := range marks {
			check(string([]rune{r, mark}))
			check(string([]rune{r, mark, 0x0301}))
		}
	})
}

// TestNormalizeInvalidUTF8 checks that bytes that are not UTF-8 give valid
// text and no panic.
func TestNormalizeInvalidUTF8(t *testing.T) {
	for _, in := range []string{"\xff", "a\xc3", "\xed\xa0\x80", "A\xffB"} {
		got := Normalize(in)
		if !utf8.ValidString(got) {
			t.Errorf("Normalize(%+q) = %+q, which is not valid UTF-8", in, got)
		}
		if Normalize(got) != got {
			t.Errorf("Normalize(%+q) is not idempotent", in)
		}
	}
}

// TestNormalizeLongText checks a text longer than any buffer inside the
// normaliser, with many combining marks on one base letter.
func TestNormalizeLongText(t *testing.T) {
	in := strings.Repeat("É", 5000) + "e" + strings.Repeat("\u0301", 100)
	got := Normalize(in)
	if !strings.HasPrefix(got, strings.Repeat("é", 5000)) {
		t.Error("the long prefix was not folded")
	}
	if Normalize(got) != got {
		t.Error("not idempotent")
	}
}
