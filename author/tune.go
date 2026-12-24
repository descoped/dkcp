package author

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
)

// Limits on the questions that one request carries. A question is somebody's
// text, so its number and its length are bounded like the rest of the material.
const (
	// MaxTuneQuestions bounds each of the two lists of questions.
	MaxTuneQuestions = 20
	// maxTuneQuestionChars bounds one question that is sent.
	maxTuneQuestionChars = 400
	// maxRivals bounds the units that are described because they came first.
	maxRivals = 10
	// minCopiedWords is how many different words a question has at least before
	// an entry can copy it. Fewer words are a search term.
	minCopiedWords = 4
)

// Rival is a unit that a question reached in place of the right one.
type Rival struct {
	// ID is the unit's id.
	ID string
	// Fields are what the unit declares, or nil when its policy does not let
	// them be sent: the id goes alone then. Only Intent, Triggers and NotFor
	// are sent.
	Fields *Fields
}

// Missed is a question that the unit should answer and that did not reach it
// first.
type Missed struct {
	// Question is the question.
	Question string
	// First is the unit that came first, or nil when none matched.
	First *Rival
}

// TuneInput is what Tune needs.
type TuneInput struct {
	// Project is the manifest's project name.
	Project string
	// Unit is the unit to tune.
	Unit Unit
	// Current are the unit's fields as the manifest has them.
	Current Fields
	// Others are the other units of the manifest.
	Others []Other
	// Missed are the questions the unit should answer and did not.
	Missed []Missed
	// Wrong are the questions the unit was found for and does not answer.
	Wrong []string
}

// Tuned are the two fields that lead a question to a unit, as a model proposes
// them. They are the complete new lists.
type Tuned struct {
	// Triggers are the keywords for retrieval (SPEC.md §4.9).
	Triggers []string `json:"triggers"`
	// NotFor names what the unit does not address (SPEC.md §4.20).
	NotFor []string `json:"not_for"`
	// Source says what of the document the model was shown.
	Source Source `json:"-"`
	// Parsed is a manifest unit with these two lists, as the manifest was read
	// that they were checked in. Its other fields are placeholders.
	Parsed manifest.Unit `json:"-"`
}

var tuneShape = shape{"triggers": nil, "not_for": nil}

// tuneFacts is the JSON of the context block of Tune.
type tuneFacts struct {
	facts
	Missed []missedFact `json:"missed"`
	Wrong  []string     `json:"wrong"`
	Rivals []rivalFact  `json:"rivals,omitempty"`
}

type missedFact struct {
	Question string `json:"question"`
	First    string `json:"first,omitempty"`
}

type rivalFact struct {
	ID       string   `json:"id"`
	Intent   string   `json:"intent"`
	Triggers []string `json:"triggers"`
	NotFor   []string `json:"not_for"`
}

func newTuneFacts(in TuneInput) tuneFacts {
	f := tuneFacts{facts: newFacts(in.Project, in.Unit, &in.Current, in.Others), Missed: []missedFact{}, Wrong: []string{}}
	for _, m := range in.Missed[:min(len(in.Missed), MaxTuneQuestions)] {
		fact := missedFact{Question: visibleLine(m.Question, maxTuneQuestionChars)}
		if m.First != nil {
			fact.First = visibleLine(m.First.ID, maxFactChars)
			described := slices.ContainsFunc(f.Rivals, func(r rivalFact) bool { return r.ID == fact.First })
			if fields := m.First.Fields; fields != nil && !described && len(f.Rivals) < maxRivals {
				f.Rivals = append(f.Rivals, rivalFact{ID: fact.First, Intent: visibleLine(fields.Intent, maxFactChars),
					Triggers: visibleLines(fields.Triggers), NotFor: visibleLines(fields.NotFor)})
			}
		}
		f.Missed = append(f.Missed, fact)
	}
	for _, question := range in.Wrong[:min(len(in.Wrong), MaxTuneQuestions)] {
		f.Wrong = append(f.Wrong, visibleLine(question, maxTuneQuestionChars))
	}
	return f
}

// Tune asks the model for other triggers and another not_for, so that the
// questions of the input reach the right unit. Nothing says that they do: the
// caller measures the answer and drops what does not help.
//
// The answer has these two lists and nothing else. They pass the checks of a
// draft, the manifest validator included, and one more: an entry that copies a
// question of the input is refused with CodeQuestionCopied, unless the unit has
// it already. Such an entry fits the one question it was measured with and
// describes nothing.
func (c *Client) Tune(ctx context.Context, in TuneInput) (*Tuned, error) {
	frame := Frame(in.Unit.Path, in.Unit.Content)
	var around *surround
	var out Tuned
	m := material{policy: in.Unit.Policy, frame: frame, facts: newTuneFacts(in)}
	m.ready = func() (err error) {
		around, err = newSurround(in.Project, in.Unit, in.Others)
		return err
	}
	err := c.run(ctx, prompts[OpTune], m, func(raw []byte) []Violation {
		var tuned Tuned
		if violations := decodeStrict(raw, tuneShape, &tuned); violations != nil {
			return violations
		}
		var check checker
		check.tuned(&tuned, in, around)
		if len(check.violations) == 0 {
			out = tuned
		}
		return check.violations
	})
	if err != nil {
		return nil, err
	}
	out.Source = sourceOf(frame)
	return &out, nil
}

func (c *checker) tuned(t *Tuned, in TuneInput, around *surround) {
	c.triggers("", t.Triggers)
	c.notFor("", t.NotFor)
	c.copied("triggers", t.Triggers, in.Current.Triggers, in)
	c.copied("not_for", t.NotFor, in.Current.NotFor, in)
	// The validator judges a whole unit, so the fields that the answer does not
	// have get a value it has nothing to say about.
	offered, violations := around.check("", Fields{Triggers: t.Triggers, NotFor: t.NotFor, Intent: placeholder,
		Kind: AllowedKinds[0], Audience: []string{"agent"}, Scope: manifest.ScopeGlobal})
	c.violations = append(c.violations, violations...)
	if offered != nil {
		t.Parsed = offered.unit
	}
}

// copied reports every new entry that copies a question of the input.
func (c *checker) copied(field string, items, current []string, in TuneInput) {
	for i, item := range items[:min(len(items), manifest.MaxTriggers)] {
		if slices.ContainsFunc(current, func(old string) bool { return sameText(old, item) }) {
			continue
		}
		words := wordsOf(item)
		if slices.ContainsFunc(in.Missed, func(m Missed) bool { return copies(words, m.Question) }) ||
			slices.ContainsFunc(in.Wrong, func(question string) bool { return copies(words, question) }) {
			c.add(CodeQuestionCopied, fmt.Sprintf("%s[%d]", field, i), "the entry copies a test query; expected a term from the document")
		}
	}
}

// copies reports whether an entry with these words copies the question: it has
// at least three quarters of the question's different words, and the question
// has at least minCopiedWords. Letter case, punctuation and order do not count,
// and neither do words that the entry adds. The share catches a question that
// was cut to the length of a trigger or lost its question word.
func copies(words []string, question string) bool {
	asked := wordsOf(question)
	shared := 0
	for _, word := range asked {
		if slices.Contains(words, word) {
			shared++
		}
	}
	return len(asked) >= minCopiedWords && 4*shared >= 3*len(asked)
}

// wordsOf returns the different words of a text, as a query reads them.
func wordsOf(text string) []string {
	words, refused := query.SplitQuestion(text)
	if refused != nil {
		words = strings.Fields(query.Normalize(text))
	}
	return words
}
