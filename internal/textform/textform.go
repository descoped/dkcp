// Package textform holds the one normal form in which the core compares
// text without regard to letter case: Unicode Normalization Form C, simple
// case folding, Form C again (finding Q2 in docs/spec-findings.md).
//
// Two rules of KCP compare text that way, and they must give one answer:
// "these two triggers of a unit are the same trigger" (manifest.TriggerKey)
// and "this query term matches that trigger" (the query package). Both call
// Normalize, so a pair of triggers that every query treats alike is never
// kept as two, and a pair that is kept as two can be told apart by a term.
//
// The package is a leaf. It imports the standard library and the
// normalisation tables of golang.org/x/text, and nothing of this module.
package textform

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Normalize returns text in the normal form: Unicode Normalization Form C,
// then simple case folding, then Form C again. Two texts are the same
// without regard to case exactly when their normal forms are equal, and
// "a field contains a term" means that the normal form of the field
// contains the normal form of the term.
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
// Form C is kept for any number of combining marks in a row: no U+034F is
// inserted, as the stream-safe text of golang.org/x/text has it (see nfc).
//
// Normalize is idempotent. Bytes that are not valid UTF-8 become U+FFFD.
func Normalize(text string) string {
	if isLowerASCII(text) {
		return text
	}
	composed := nfc(text)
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
	return nfc(b.String())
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

// The two ligatures of s and t: with a long s, and with a short one.
const (
	longST  = '\uFB05'
	shortST = '\uFB06'
)

// foldRune returns the simple case folding of r: the mapping of status C and
// S in the Unicode file CaseFolding.txt.
//
// The standard library does not give that mapping directly. It gives the set
// of code points that fold together (unicode.SimpleFold walks it), and the
// folding is one member of that set: the lower case of the upper case of any
// member, with two exceptions. Cherokee folds to the capital letter. The
// ligatures U+FB05 and U+FB06 have no upper case, and the file folds the
// first to the second ("FB05; S; FB06").
// The result is computed from the smallest member, so every member of a set
// has the same folding whatever the case tables say about each of them.
// TestFoldRuneIsCaseFolding compares every code point with the file.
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
	if smallest == longST {
		return shortST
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
