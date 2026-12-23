package query

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Normalize returns text in the form every comparison of this package is made
// in: Unicode Normalization Form C, then simple case folding, then Form C
// again. Two texts match without regard to case exactly when their normal
// forms are equal, and "a field contains a term" means that the normal form of
// the field contains the normal form of the term.
//
// The form does not depend on a locale. Simple case folding maps one code
// point to one code point, so the sharp s stays a sharp s and never becomes
// "ss", and the dotted capital I and the dotless small i of Turkish fold to
// nothing else (finding Q2 in docs/spec-findings.md).
//
// The second pass of Form C is needed because folding can produce a sequence
// that composes: a capital J followed by a combining caron has no composed
// form, the small j with a caron does (U+01F0), and without the second pass
// the two would not match.
//
// Normalize is idempotent. Bytes that are not valid UTF-8 become U+FFFD.
func Normalize(text string) string {
	if isLowerASCII(text) {
		return text
	}
	composed := norm.NFC.String(text)
	var b strings.Builder
	b.Grow(len(composed))
	changed := false
	for _, r := range composed {
		f := foldRune(r)
		if f != r {
			changed = true
		}
		b.WriteRune(f)
	}
	if !changed && utf8.ValidString(composed) {
		return composed
	}
	return norm.NFC.String(b.String())
}

// isLowerASCII reports whether text is ASCII with no capital letter. Such
// text is its own normal form, which is the common case for ids, paths and
// triggers.
func isLowerASCII(text string) bool {
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c >= utf8.RuneSelf || ('A' <= c && c <= 'Z') {
			return false
		}
	}
	return true
}

// foldRune returns the simple case folding of r: the mapping of status C and
// S in the Unicode file CaseFolding.txt.
//
// The standard library does not give that mapping directly. It gives the set
// of code points that fold together (unicode.SimpleFold walks it), and the
// folding is one member of that set: the lower case of the upper case of any
// member, except for Cherokee, where Unicode folds to the capital letter.
// The result is computed from the smallest member, so every member of a set
// has the same folding whatever the case tables say about each of them.
func foldRune(r rune) rune {
	if r < utf8.RuneSelf {
		if 'A' <= r && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return r
	}
	smallest := r
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		if f < smallest {
			smallest = f
		}
	}
	if unicode.Is(unicode.Cherokee, smallest) {
		return smallest
	}
	candidate := unicode.ToLower(unicode.ToUpper(smallest))
	if candidate == smallest {
		return smallest
	}
	// The case tables also hold mappings that are not foldings, such as the
	// dotted capital I to "i". Such a result is outside the set and is not
	// used.
	for f := unicode.SimpleFold(smallest); f != smallest; f = unicode.SimpleFold(f) {
		if f == candidate {
			return candidate
		}
	}
	return smallest
}

// contains reports whether field contains term. Both are in normal form.
// An empty term is contained in nothing: read literally it is a substring of
// every text, and would give every unit the full score.
func contains(field, term string) bool {
	return term != "" && strings.Contains(field, term)
}

// containsWord reports whether field contains term as whole words: the
// match starts at the start of a word and ends at the end of one. Both
// arguments are in normal form.
func containsWord(field, term string) bool {
	if term == "" {
		return false
	}
	for from := 0; ; {
		i := strings.Index(field[from:], term)
		if i < 0 {
			return false
		}
		start := from + i
		end := start + len(term)
		if wordBoundary(field, start) && wordBoundary(field, end) {
			return true
		}
		_, size := utf8.DecodeRuneInString(field[start:])
		from = start + size
	}
}

// wordBoundary reports whether position i of text lies between two words:
// at an end of the text, or where the characters on the two sides do not
// belong to one word.
func wordBoundary(text string, i int) bool {
	if i <= 0 || i >= len(text) {
		return true
	}
	before, _ := utf8.DecodeLastRuneInString(text[:i])
	after, _ := utf8.DecodeRuneInString(text[i:])
	return !joinsWord(before) || !joinsWord(after)
}

// unspaced holds the scripts that are written without spaces between words.
// Finding their words needs a dictionary, so each of their characters counts
// as a word of its own, which is also what the default word boundaries of
// Unicode (UAX #29) do. Whole-word matching is then substring matching for
// text in these scripts.
var unspaced = []*unicode.RangeTable{
	unicode.Han, unicode.Hiragana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar,
}

// joinsWord reports whether r continues a word with a neighbour of the same
// kind: a letter, a digit or a combining mark, outside the unspaced scripts.
func joinsWord(r rune) bool {
	if r < utf8.RuneSelf {
		return 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9'
	}
	if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) {
		return false
	}
	return !unicode.In(r, unspaced...)
}
