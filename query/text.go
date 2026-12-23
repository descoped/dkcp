package query

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/descoped/dkcp/internal/textform"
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
// It is the one normal form of the core, kept in internal/textform:
// manifest.TriggerKey compares the triggers of a unit in the same form, so
// two triggers that a term cannot tell apart are one trigger of the unit.
//
// Normalize is idempotent. Bytes that are not valid UTF-8 become U+FFFD.
func Normalize(text string) string { return textform.Normalize(text) }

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
