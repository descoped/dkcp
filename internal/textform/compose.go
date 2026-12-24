package textform

import (
	"cmp"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// nfc returns text in Unicode Normalization Form C, for any number of
// combining marks in a row.
//
// norm.NFC does not do that. It writes stream-safe text (UAX #15, section
// 13): after 30 characters in a row that are not starters it inserts U+034F
// COMBINING GRAPHEME JOINER, so that a normaliser of a stream needs a small
// buffer only. The inserted character is not part of Form C, and where it
// stands depends on where the run begins. A field that contains a term would
// then not contain it in normal form, and a not_for entry could be written
// that no term matches.
//
// norm.NFC is used for every text it does not add a joiner to, which is all
// real text. Nothing else in Form C creates or removes that character, so
// the count tells.
func nfc(text string) string {
	composed := norm.NFC.String(text)
	if strings.Count(composed, norm.GraphemeJoiner) == strings.Count(text, norm.GraphemeJoiner) {
		return composed
	}
	return composeAll(text)
}

// character is a code point with its canonical combining class: 0 for a
// starter, and the order of a mark after its starter otherwise.
type character struct {
	r     rune
	class uint8
}

// composeAll is Form C by the three steps of its definition (UAX #15; the
// Unicode Standard, section 3.11), with no limit on a run of marks:
// canonical decomposition, canonical ordering, canonical composition. The
// decomposition of a code point and the pairs that compose come from the
// tables of the norm package.
//
// A decomposition is at most four code points, a run is sorted in n log n,
// and composition is one pass with at most one lookup per code point, so the
// work is bounded by the length of the text. A byte that is not valid UTF-8
// becomes U+FFFD.
func composeAll(text string) string {
	chars := make([]character, 0, len(text))
	for _, r := range text {
		if r < utf8.RuneSelf {
			chars = append(chars, character{r: r})
			continue
		}
		for _, d := range norm.NFD.String(string(r)) {
			chars = append(chars, character{d, norm.NFD.PropertiesString(string(d)).CCC()})
		}
	}

	for i := 0; i < len(chars); i++ {
		if chars[i].class == 0 {
			continue
		}
		end := i + 1
		for end < len(chars) && chars[end].class != 0 {
			end++
		}
		// Marks of one class keep their order: it is part of the text.
		slices.SortStableFunc(chars[i:end], func(a, b character) int { return cmp.Compare(a.class, b.class) })
		i = end
	}

	// Composition only makes the text shorter, so the result is written over
	// the decomposed text.
	out := chars[:0]
	starter := -1
	for _, c := range chars {
		// A character composes with the last starter unless something that
		// was kept between the two blocks it: a character of the same class
		// or a higher one, or of class 0.
		if starter >= 0 && (starter == len(out)-1 || out[len(out)-1].class < c.class) {
			if composed, ok := composePair(out[starter].r, c.r); ok {
				out[starter].r = composed
				continue
			}
		}
		if c.class == 0 {
			starter = len(out)
		}
		out = append(out, c)
	}

	var b strings.Builder
	b.Grow(len(text))
	for _, c := range out {
		b.WriteRune(c.r)
	}
	return b.String()
}

// composePair returns the code point that a and b compose to in Form C.
func composePair(a, b rune) (rune, bool) {
	// No code point below U+0300 composes with one before it.
	if b < 0x300 {
		return 0, false
	}
	pair := norm.NFC.String(string([]rune{a, b}))
	composed, size := utf8.DecodeRuneInString(pair)
	return composed, size == len(pair)
}
