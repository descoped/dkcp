package query

import (
	"strings"
	"unicode"
)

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
// What keeps a one-letter word from firing a not_for entry is the rule of
// not_for matching, not this function.
//
// A text without white space between its words, as in Chinese or Japanese,
// gives one term. Matching is by substring, so that term still matches a
// field that contains it.
//
// The result has no limit of its own; Run refuses more than MaxTerms terms.
func SplitQuestion(text string) []string {
	words := strings.FieldsFunc(Normalize(text), unicode.IsSpace)
	terms := make([]string, 0, len(words))
	seen := make(map[string]struct{}, len(words))
	for _, word := range words {
		term := strings.TrimFunc(word, isPunctuation)
		if term == "" {
			continue
		}
		if _, repeated := seen[term]; repeated {
			continue
		}
		seen[term] = struct{}{}
		terms = append(terms, term)
	}
	return terms
}

// isPunctuation reports whether r is trimmed from the ends of a word:
// Unicode general category P (punctuation) or S (symbol). The symbols are
// included because the ASCII characters that C and POSIX call punctuation
// are split between the two categories: "?" and "(" are P, while "`", "<",
// "$" and "+" are S.
func isPunctuation(r rune) bool {
	return unicode.IsPunct(r) || unicode.IsSymbol(r)
}
