package interop

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
)

// Three findings explain what a reference tool returns for a question: how a question becomes terms (Q12), how a
// term is counted (Q1), and that the CLI has no filter for deprecated units (Q6). To say which of them causes a
// difference, and that there is no fourth, the test below computes the answer from the findings and compares it
// with what the tool returned.

// rules are the three choices.
type rules struct {
	terms []string
	// pairs: a term scores 5 for each trigger that contains it, and id and path score separately. Without, a term
	// scores once per field, as the table of §15.4 says.
	pairs bool
	// deprecated: deprecated units are returned.
	deprecated bool
}

// toolTerms is the step from a question to terms as Q12 describes it for a tool: both split at white space and
// keep punctuation, and only the CLI drops words of one and two characters.
func toolTerms(tool, question string) []string {
	terms := strings.Fields(strings.ToLower(question))
	if tool == "kcp-cli" {
		terms = slices.DeleteFunc(terms, func(t string) bool { return len(t) <= 2 })
	}
	return terms
}

// ranked returns the first five units for a question on a date.
func ranked(m *manifest.Manifest, date string, by rules) *QueryOutcome {
	type scored struct {
		id     string
		score  int
		reason []string
	}
	var all []scored
	for _, u := range m.Units.Or(nil) {
		window := u.Temporal.Or(manifest.Temporal{})
		if from, until := window.ValidFrom.Or(""), window.ValidUntil.Or(""); from > date || until != "" && until < date {
			continue
		}
		if u.Deprecated.Or(false) && !by.deprecated {
			continue
		}
		s := scored{id: u.ID.Or("")}
		reasons := map[string]bool{}
		for _, term := range by.terms {
			in := func(text string) bool { return strings.Contains(strings.ToLower(text), term) }
			triggers := 0
			for _, trigger := range u.Triggers.Or(nil) {
				if in(trigger) {
					triggers++
				}
			}
			id, path := in(s.id), in(u.Path.Or(""))
			names := 0
			for _, hit := range []bool{id, path} {
				if hit {
					names++
				}
			}
			if !by.pairs {
				triggers, names = min(triggers, 1), min(names, 1)
			}
			if in(u.Intent.Or("")) {
				s.score += 3
				reasons["intent"] = true
			}
			s.score += 5*triggers + names
			reasons["trigger"] = reasons["trigger"] || triggers > 0
			reasons["id"] = reasons["id"] || id
			reasons["path"] = reasons["path"] || path
		}
		for _, r := range []string{"id", "intent", "path", "trigger"} {
			if reasons[r] {
				s.reason = append(s.reason, r)
			}
		}
		if s.score > 0 {
			all = append(all, s)
		}
	}
	slices.SortStableFunc(all, func(a, b scored) int { return cmp.Compare(b.score, a.score) })
	out := &QueryOutcome{}
	for _, s := range all[:min(len(all), 5)] {
		out.Results = append(out.Results, Result{ID: s.id, Score: s.score, MatchReason: s.reason})
	}
	return out
}

// causeOf names the finding that explains one differing part of the answer to a question: the one of the three
// whose rule alone gives the tool's answer. Where it takes more than one, that is Q1, or Q6 when a deprecated unit
// is among the units. The second result is false when all three together do not give the tool's answer.
func causeOf(m *manifest.Manifest, tool, field string, theirs *QueryOutcome) (string, bool) {
	date := theirs.Request.AsOf
	agrees := func(by rules) bool {
		return !slices.ContainsFunc(compareQueries(ranked(m, date, by), theirs),
			func(f fieldDiff) bool { return f.name == field })
	}
	mine, _ := query.SplitQuestion(theirs.Request.Question)
	all := rules{toolTerms(tool, theirs.Request.Question), true, tool == "kcp-cli"}
	switch {
	case agrees(rules{terms: all.terms}):
		return "Q12", true
	case agrees(rules{terms: mine, pairs: true}):
		return "Q1", true
	case field == "units" && !agrees(rules{terms: all.terms, pairs: true}):
		return "Q6", agrees(all)
	}
	return "Q1", agrees(all)
}

// TestQuestionsDifferOnlyByThreeFindings: for each of the 30 questions, how the tool splits the question,
// how it counts and which units it leaves out give exactly the units, scores and reasons it returned, and every
// difference is classified under the finding that causes it.
func TestQuestionsDifferOnlyByThreeFindings(t *testing.T) {
	root, bySubject := committedRecords(t)
	c, err := ReadClassification(root)
	if err != nil {
		t.Fatal(err)
	}
	comparisons, _, err := Classify(bySubject, c)
	if err != nil {
		t.Fatal(err)
	}
	theirs := map[string]*QueryOutcome{}
	for subject, recs := range bySubject {
		for _, r := range recs {
			if r.Operation == OpQuery {
				theirs[subject+" "+r.Case] = r.Query
			}
		}
	}
	seen := 0
	for _, cmp := range comparisons {
		for _, d := range cmp.Differences {
			if d.Operation != OpQuery || d.Field == "refusal" || !strings.HasPrefix(d.Case, "corpus/") {
				continue
			}
			seen++
			data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(d.Input)))
			if err != nil {
				t.Fatal(err)
			}
			m, _ := manifest.Parse(data, document.Limits{})
			q := theirs[d.Tool+" "+d.Case]
			finding, explained := causeOf(m, d.Tool, d.Field, q)
			if !explained {
				t.Errorf("%s %s %s: Q1, Q6 and Q12 together do not give the tool's answer", d.Tool, d.Case, d.Field)
			}
			if d.Finding != finding {
				t.Errorf("%s %s %s is classified under %q; its cause is %s", d.Tool, d.Case, d.Field, d.Finding, finding)
			}
		}
	}
	if seen == 0 {
		t.Error("no question differs; the test checked nothing")
	}
}
