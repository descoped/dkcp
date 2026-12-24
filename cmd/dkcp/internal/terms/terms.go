// Package terms holds the one rule for what a search looks for: which terms a
// question or a list of explicit terms gives, and which scorer is the default
// for them. "dkcp query" and the MCP server both use it, so the same words
// give the same answer in both.
package terms

import (
	"github.com/descoped/dkcp/query"
)

// CodeNoSearchTerm: a question or a list of terms was given and holds no
// search term: it is empty, or punctuation only. Without terms every unit
// matches, so such a query would answer a question that was lost with every
// unit.
const CodeNoSearchTerm = "no_search_term"

// ScorerAuto asks for the default scorer of the terms, see [Of].
const ScorerAuto = "auto"

// Of returns the search terms and their default scorer. Explicit terms are
// used as given, without the empty ones, and the question is then ignored. A
// nil question and no terms is a query without terms, which every unit
// matches.
//
// The default scorer depends on where the terms come from (finding Q1 in
// docs/spec-findings.md, measured on 30 questions): for the words of a
// question the guarded scorer puts an expected unit first for 28 and the
// baseline for 23, and by the baseline's substring rule 345 of 570 pairs of
// a question and a not_for entry fire, against 43 (finding Q9). Explicit
// terms get the baseline, the text of the specification, so that the answer
// can be compared with that of another implementation.
func Of(question *string, explicit []string) (words []string, scorer string, refused *query.Error) {
	scorer = query.ScorerBaseline
	switch {
	case len(explicit) > 0:
		for _, term := range explicit {
			if term != "" {
				words = append(words, term)
			}
		}
	case question != nil:
		scorer = query.ScorerGuarded
		if words, refused = query.SplitQuestion(*question); refused != nil {
			return nil, "", refused
		}
	default:
		return nil, scorer, nil
	}
	if len(words) == 0 {
		return nil, "", &query.Error{Code: CodeNoSearchTerm,
			Message: "there is no search term in what was given; leave it out to list every unit that passes the filters"}
	}
	return words, scorer, nil
}
