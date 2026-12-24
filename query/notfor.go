package query

import "unicode/utf8"

// notForRule decides when a term fires a not_for entry. The direction is
// the one the fixtures pin: the entry contains the term, never the other
// way round (finding Q9).
//
// Each scorer has its rule (notForRuleOf):
//
//   - ScorerBaseline uses substring matching, which is the text of SPEC
//     §15.11 (SPEC.md:4372-4373: "case-insensitive substring, the same
//     matching basis as §15.4"). Read so, a term of one letter fires every
//     entry that has that letter in it: the word "I" of a question removes
//     every strict unit whose not_for has an "i" (finding Q12).
//   - ScorerGuarded asks for whole words: the term must start at the start
//     of a word of the entry and end at the end of one. "login" fires
//     "End-user login and session management"; "i", "in" and "log" do not.
//     This is a deviation from the text of the specification, and finding
//     Q9 in docs/spec-findings.md proposes it as the text. ScorerHybrid has
//     the same rule, because its lexical part is the guarded scorer.
//
// Whole words were chosen over a minimum term length after both were
// measured on the 30 questions of testdata/interop/questions.json (see
// TestNotForRuleMeasured). A minimum length needs a number, switches off
// short terms that are real subjects ("UI", "SSO", "v2"), and still lets a
// longer word fire by accident ("the" in "authentication", "end" in
// "Frontend"). What neither rule removes is a common word that the question
// and the entry share, such as "and" or "for"; that is finding Q9, and it
// is not a matter of length.
type notForRule struct {
	// wholeWords requires the term to start and end at word boundaries of
	// the entry.
	wholeWords bool
	// minLength is the least number of code points a term needs to fire an
	// entry. Zero means no minimum. Only the measurement sets it.
	minLength int
}

// notForRuleOf returns the not_for rule of a scorer: substring for the
// baseline, as SPEC.md:4372-4373 says, and whole words for the guarded and the
// hybrid scorer (finding Q9).
func notForRuleOf(scorer string) notForRule {
	return notForRule{wholeWords: scorer != ScorerBaseline}
}

// firstMatch returns the index of the first entry, in list order, that a
// term fires, or -1. Entries and terms are in normal form.
func (rule notForRule) firstMatch(entries, terms []string) int {
	if len(entries) == 0 {
		return -1
	}
	for i, entry := range entries {
		for _, term := range terms {
			if rule.fires(entry, term) {
				return i
			}
		}
	}
	return -1
}

func (rule notForRule) fires(entry, term string) bool {
	if rule.minLength > 0 && utf8.RuneCountInString(term) < rule.minLength {
		return false
	}
	if rule.wholeWords {
		return containsWord(entry, term)
	}
	return contains(entry, term)
}
