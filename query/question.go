package query

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxQuestionBytes is the longest text SplitQuestion reads, in bytes of
// UTF-8. A question is a sentence or two; the limit is far above that and
// bounds the work done on text that comes straight from a client.
const MaxQuestionBytes = 8 << 10

// SplitQuestion turns a question in free text into search terms. It is the
// one way text becomes terms, so that a command-line tool and a server give
// the same answer to the same question (finding Q12 in
// docs/spec-findings.md).
//
// The steps:
//
//  1. The text is put in normal form (see Normalize), which folds case.
//  2. It is split on Unicode white space.
//  3. Punctuation and symbols are trimmed from both ends of each word:
//     every character of Unicode general category P or S. Characters inside
//     a word stay, so "end-user", "knowledge.yaml" and "don't" are one term
//     each, and "deploy?" is "deploy".
//  4. A word with nothing left is dropped, and so is a word that repeats an
//     earlier one. The order of first appearance is kept.
//
// No word is dropped for being short or common: a stop list belongs to one
// language, and a short word can be the whole question ("C", "Go", "CI").
// What keeps a one-letter word from firing a not_for entry is the not_for
// rule of ScorerGuarded, whole words, not this function.
//
// A text without white space between its words, as in Chinese or Japanese,
// gives one term. Matching is by substring, so that term still matches a
// field that contains it.
//
// The terms are meant for ScorerGuarded: a question has short words that
// are contained in almost every text, and under the baseline scorer they
// decide the ranking (finding Q1) and fire almost every not_for entry
// (finding Q9).
//
// SplitQuestion is the first code to touch text from a client, so it is
// bounded, and it refuses what is over a bound instead of cutting it: a
// question that is silently cut is another question. The refusals, each
// with its code:
//
//   - question_too_long: the text is longer than MaxQuestionBytes. Nothing
//     is read.
//   - question_invalid: the text is not valid UTF-8.
//   - too_many_terms: the text has more than MaxTerms different terms.
//   - term_too_long: a term is longer than MaxTermLength code points.
//
// Terms that are returned are always accepted by Run: at most MaxTerms, each
// valid UTF-8 of at most MaxTermLength code points. A text with no term in
// it, such as "?", gives no terms and no error, and a request without terms
// matches every unit with score 0.
func SplitQuestion(text string) ([]string, *Error) {
	if len(text) > MaxQuestionBytes {
		return nil, newError(CodeQuestionTooLong, "the question is %d bytes; the limit is %d", len(text), MaxQuestionBytes)
	}
	if !utf8.ValidString(text) {
		return nil, newError(CodeQuestionInvalid, "the question is not valid UTF-8")
	}
	var terms []string
	seen := make(map[string]struct{})
	for word := range strings.FieldsFuncSeq(Normalize(text), unicode.IsSpace) {
		term := strings.TrimFunc(word, isPunctuation)
		if term == "" {
			continue
		}
		if _, repeated := seen[term]; repeated {
			continue
		}
		if utf8.RuneCountInString(term) > MaxTermLength {
			return nil, newError(CodeTermTooLong, "a word of the question is longer than %d characters", MaxTermLength)
		}
		if len(terms) == MaxTerms {
			return nil, newError(CodeTooManyTerms, "the question has more than %d different terms", MaxTerms)
		}
		seen[term] = struct{}{}
		terms = append(terms, term)
	}
	return terms, nil
}

// isPunctuation reports whether r is trimmed from the ends of a word:
// Unicode general category P (punctuation) or S (symbol). The symbols are
// included because the ASCII characters that C and POSIX call punctuation
// are split between the two categories: "?" and "(" are P, while "`", "<",
// "$" and "+" are S.
func isPunctuation(r rune) bool {
	return unicode.IsPunct(r) || unicode.IsSymbol(r)
}
