package author

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/sync"
)

// Limits on the facts about the manifest that one request carries.
const (
	// maxOthers is how many other units are listed for the model.
	maxOthers = 300
	// maxFactsBytes bounds the list of other units.
	maxFactsBytes = 32000
	// maxFactChars bounds one name, path, id or text from the manifest.
	maxFactChars = 400
	// maxFactEntries bounds one list of the current fields.
	maxFactEntries = 40
)

// Unit is the unit an operation is about: its id in the manifest, the path
// of its file, the bytes of that file and what the manifest declares about
// who may read it. The caller reads the file (through an os.Root, with a
// size limit).
type Unit struct {
	// ID is the unit's id; "" when it has none yet.
	ID string
	// Path is the unit's path as the manifest writes it.
	Path string
	// Content is the file.
	Content []byte
	// Policy is what the manifest says against sending the content, from
	// PolicyOf. Every operation asks MaySend before it sends anything, so a
	// unit that its policy holds back, and one without a policy, is refused
	// here and cannot be sent by oversight.
	Policy Policy
}

// Other is another unit of the same manifest, as far as a model needs it to
// tell the units apart and to name dependencies.
type Other struct {
	// ID is the unit's id.
	ID string
	// Intent is the unit's intent, "" when it has none.
	Intent string
	// DependsOn is what the unit depends on. It is not sent to the model;
	// the validator reads it to see whether a drafted dependency closes a
	// cycle.
	DependsOn []string
}

// Fields are the fields of a unit that take judgement. A model drafts them
// and a review judges them. The type has no field that grants authority, so
// no answer can carry one into the manifest.
type Fields struct {
	// Intent is the question the document answers (SPEC.md §4.4).
	Intent string `json:"intent"`
	// Triggers are keywords for retrieval (SPEC.md §4.9).
	Triggers []string `json:"triggers"`
	// NotFor names what the unit does not address (SPEC.md §4.20).
	NotFor []string `json:"not_for"`
	// Kind is knowledge, schema or policy (SPEC.md §4.3a).
	Kind string `json:"kind"`
	// Audience is who the document is for (SPEC.md §4.6).
	Audience []string `json:"audience"`
	// Scope is global, project or module (SPEC.md §4.5).
	Scope string `json:"scope"`
	// DependsOn are ids of units to understand first (SPEC.md §4.7).
	DependsOn []string `json:"depends_on"`
}

// Source says what of a document a model was shown for an answer.
type Source struct {
	// SHA256 is the hex SHA-256 of the whole file.
	SHA256 string
	// TotalBytes is the size of the file and ShownBytes how much of it was
	// sent.
	TotalBytes, ShownBytes int
	// Truncated says that the file was longer than MaxContentBytes.
	Truncated bool
	// Removed is how many control and invisible characters were left out.
	Removed int
}

func sourceOf(f Framed) Source {
	return Source{SHA256: f.SHA256, TotalBytes: f.TotalBytes, ShownBytes: f.ShownBytes, Truncated: f.Truncated, Removed: f.Removed}
}

// The values that mark a unit a model has drafted (SPEC.md §4.18). The
// command that writes a draft into the manifest sets them, so that any KCP
// tool reads the unit as a claim and not as verified. They are declared in
// package sync, which takes this block out again when a person accepts the
// unit.
const (
	// DiscoveryStatus is discovery.verification_status of a drafted unit.
	DiscoveryStatus = sync.DraftVerificationStatus
	// DiscoverySource is discovery.source of a drafted unit.
	DiscoverySource = sync.DraftSource
	// DiscoveryConfidence is discovery.confidence of a drafted unit.
	DiscoveryConfidence = sync.DraftConfidence
)

// facts is the JSON of the context block.
type facts struct {
	Project      string      `json:"project"`
	Unit         unitFact    `json:"unit"`
	Current      *Fields     `json:"current,omitempty"`
	Units        []otherFact `json:"units,omitempty"`
	UnitsOmitted int         `json:"units_omitted,omitempty"`
}

type unitFact struct {
	ID   string `json:"id"`
	Path string `json:"path"`
}

type otherFact struct {
	ID     string `json:"id"`
	Intent string `json:"intent,omitempty"`
}

// newFacts bounds and cleans what the manifest says before it is shown to a
// model: the manifest may be hostile too.
func newFacts(project string, unit Unit, current *Fields, others []Other) facts {
	f := facts{
		Project: visibleLine(project, maxFactChars),
		Unit:    unitFact{ID: visibleLine(unit.ID, maxFactChars), Path: visibleLine(unit.Path, maxFactChars)},
	}
	if current != nil {
		cleaned := Fields{
			Intent:    visibleLine(current.Intent, maxFactChars),
			Triggers:  visibleLines(current.Triggers),
			NotFor:    visibleLines(current.NotFor),
			Kind:      visibleLine(current.Kind, maxFactChars),
			Audience:  visibleLines(current.Audience),
			Scope:     visibleLine(current.Scope, maxFactChars),
			DependsOn: visibleLines(current.DependsOn),
		}
		f.Current = &cleaned
	}
	size := 0
	for i, other := range others {
		fact := otherFact{ID: visibleLine(other.ID, maxFactChars), Intent: visibleLine(other.Intent, maxFactChars)}
		size += len(fact.ID) + len(fact.Intent) + 24
		if i == maxOthers || size > maxFactsBytes {
			f.UnitsOmitted = len(others) - i
			break
		}
		f.Units = append(f.Units, fact)
	}
	return f
}

func visibleLines(items []string) []string {
	out := make([]string, 0, min(len(items), maxFactEntries))
	for i, item := range items {
		if i == maxFactEntries {
			break
		}
		out = append(out, visibleLine(item, maxFactChars))
	}
	return out
}

var (
	draftShape = shape{
		"rationale": nil, "intent": nil, "triggers": nil, "not_for": nil, "kind": nil, "audience": nil,
		"scope": nil, "depends_on": nil,
	}
	reviewShape        = shape{"reason": nil, "accurate": nil, "draft": draftShape}
	summaryShape       = shape{"summary": nil}
	evalQuestionsShape = shape{"should_answer": nil, "should_not_answer": nil}
)

// DraftInput is what Draft needs.
type DraftInput struct {
	// Project is the manifest's project name.
	Project string
	// Unit is the unit to draft.
	Unit Unit
	// Others are the other units of the manifest.
	Others []Other
}

// Draft is a model's draft of a unit's fields. It has passed every check,
// the manifest validator among them; it is still a draft, marked for review
// and to be confirmed by a person.
type Draft struct {
	// Rationale is the model's reason for the fields, for the reviewer. It
	// is not written to the manifest.
	Rationale string `json:"rationale"`
	Fields
	// Source says what of the document the model was shown.
	Source Source `json:"-"`
	// YAML is the drafted unit as an entry of a manifest's units list: its
	// id and path, the drafted fields, the discovery block that says a
	// model wrote them, and the review marker (ReviewMarker). These are the
	// bytes that were read and validated as part of a manifest. The unit
	// has no other field, so nothing in it grants: a command that writes a
	// draft replaces these entries of the unit and leaves its access,
	// sensitivity, indexing and authority as the manifest has them.
	YAML string `json:"-"`
	// Parsed is the manifest model of YAML.
	Parsed manifest.Unit `json:"-"`
}

// Draft asks the model for the fields of a unit. An answer that fails a
// check is not returned: the error is a *RefusedError that names the check
// and the field.
//
// The drafted unit is read as a manifest file is read: it is written as
// YAML into a manifest with the other units, parsed under the normal limits
// and validated, and a diagnostic it adds refuses the draft with the
// validator's code. The unit needs an id and a path for that; without them,
// or when the manifest around it cannot be read or is over a limit, nothing
// is sent and the error is a *NotSentError with CodeManifestUnreadable.
func (c *Client) Draft(ctx context.Context, in DraftInput) (*Draft, error) {
	frame := Frame(in.Unit.Path, in.Unit.Content)
	var around *surround
	var out Draft
	m := material{policy: in.Unit.Policy, frame: frame, facts: newFacts(in.Project, in.Unit, nil, in.Others)}
	m.ready = func() (err error) {
		around, err = newSurround(in.Project, in.Unit, in.Others)
		return err
	}
	err := c.run(ctx, prompts[OpDraft], m,
		func(raw []byte) []Violation {
			var draft Draft
			if violations := decodeStrict(raw, draftShape, &draft); violations != nil {
				return violations
			}
			var check checker
			check.draft("", &draft, around)
			if len(check.violations) == 0 {
				out = draft
			}
			return check.violations
		})
	if err != nil {
		return nil, err
	}
	out.Source = sourceOf(frame)
	return &out, nil
}

// draft checks a draft: its rationale, which is shown and not stored and so
// is not linted, its fields by the rules of this package, and the unit they
// make by the manifest validator. A draft that passes carries the unit.
func (c *checker) draft(prefix string, d *Draft, around *surround) {
	c.line(prefix+"rationale", d.Rationale, MaxRationaleChars, false, false)
	c.fields(prefix, d.Fields)
	offered, violations := around.check(prefix, d.Fields)
	c.violations = append(c.violations, violations...)
	if offered != nil {
		d.YAML, d.Parsed = offered.yaml, offered.unit
	}
}

// ReviewInput is what Review needs.
type ReviewInput struct {
	// Project is the manifest's project name.
	Project string
	// Unit is the unit to review, with its file as it is now.
	Unit Unit
	// Current are the unit's fields as the manifest has them.
	Current Fields
	// Others are the other units of the manifest.
	Others []Other
}

// Review is a model's judgement of a unit's current fields.
type Review struct {
	// Reason says what still fits or what no longer fits, for the reviewer.
	Reason string `json:"reason"`
	// Accurate says that the current fields still describe the document.
	Accurate bool `json:"accurate"`
	// Draft is the new draft when Accurate is false, else nil.
	Draft *Draft `json:"draft"`
	// Source says what of the document the model was shown.
	Source Source `json:"-"`
}

// Review asks the model whether a unit's fields still describe its document,
// and for a new draft when they do not. The new draft is checked as Draft
// checks one, the manifest validator included.
//
// The manifest around the unit is read before the model is asked, because
// the answer may hold a draft. When it cannot be read, is over a limit, or
// the unit has no id or no path, nothing is sent and the error is a
// *NotSentError with CodeManifestUnreadable, also for a unit whose fields
// the model would have called accurate.
func (c *Client) Review(ctx context.Context, in ReviewInput) (*Review, error) {
	frame := Frame(in.Unit.Path, in.Unit.Content)
	var around *surround
	var out Review
	m := material{policy: in.Unit.Policy, frame: frame, facts: newFacts(in.Project, in.Unit, &in.Current, in.Others)}
	m.ready = func() (err error) {
		around, err = newSurround(in.Project, in.Unit, in.Others)
		return err
	}
	err := c.run(ctx, prompts[OpReview], m,
		func(raw []byte) []Violation {
			var review Review
			if violations := decodeStrict(raw, reviewShape, &review); violations != nil {
				return violations
			}
			var check checker
			check.line("reason", review.Reason, MaxRationaleChars, true, false)
			switch {
			case review.Accurate && review.Draft != nil:
				check.add(CodeInconsistent, "draft", "the fields are called accurate and a new draft is given")
			case !review.Accurate && review.Draft == nil:
				check.add(CodeInconsistent, "draft", "the fields are called inaccurate and no new draft is given")
			case review.Draft != nil:
				check.draft("draft.", review.Draft, around)
			}
			if len(check.violations) == 0 {
				out = review
			}
			return check.violations
		})
	if err != nil {
		return nil, err
	}
	out.Source = sourceOf(frame)
	if out.Draft != nil {
		out.Draft.Source = out.Source
	}
	return &out, nil
}

// SummarizeInput is what Summarize needs.
type SummarizeInput struct {
	// Project is the manifest's project name.
	Project string
	// Unit is the unit to summarize.
	Unit Unit
}

// Summary is a model's summary of a document.
type Summary struct {
	// Text is the summary as Markdown. LF is its only line break.
	Text string `json:"summary"`
	// Source says what of the document the model was shown. A summary of a
	// truncated document covers the part that was shown and the headings of
	// the rest.
	Source Source `json:"-"`
}

// Summarize asks the model for a summary of a unit's document.
func (c *Client) Summarize(ctx context.Context, in SummarizeInput) (*Summary, error) {
	frame := Frame(in.Unit.Path, in.Unit.Content)
	var out Summary
	err := c.run(ctx, prompts[OpSummarize], material{policy: in.Unit.Policy.forSummary(), frame: frame, facts: newFacts(in.Project, in.Unit, nil, nil)},
		func(raw []byte) []Violation {
			var summary Summary
			if violations := decodeStrict(raw, summaryShape, &summary); violations != nil {
				return violations
			}
			var check checker
			// Models often end a text of several lines with a line feed. It
			// says nothing, and a refusal would cost the whole answer. Any
			// other character around the text is judged as one inside it.
			summary.Text = strings.Trim(summary.Text, " \n")
			check.text("summary", summary.Text, MaxSummaryChars)
			if len(check.violations) == 0 {
				out = summary
			}
			return check.violations
		})
	if err != nil {
		return nil, err
	}
	out.Source = sourceOf(frame)
	return &out, nil
}

// EvalInput is what GenerateEval needs.
type EvalInput struct {
	// Project is the manifest's project name.
	Project string
	// Unit is the unit to write questions for.
	Unit Unit
	// Current are the unit's fields as the manifest has them.
	Current Fields
	// Others are the other units of the manifest.
	Others []Other
}

// EvalQuestions are the questions that test the retrieval of one unit.
type EvalQuestions struct {
	// ShouldAnswer are questions the unit answers.
	ShouldAnswer []string `json:"should_answer"`
	// ShouldNotAnswer are questions on nearby topics that it does not.
	ShouldNotAnswer []string `json:"should_not_answer"`
	// Source says what of the document the model was shown.
	Source Source `json:"-"`
}

// GenerateEval asks the model for questions a unit should answer and
// questions it should not.
func (c *Client) GenerateEval(ctx context.Context, in EvalInput) (*EvalQuestions, error) {
	frame := Frame(in.Unit.Path, in.Unit.Content)
	f := newFacts(in.Project, in.Unit, &in.Current, in.Others)
	var out EvalQuestions
	err := c.run(ctx, prompts[OpEvalGenerate], material{policy: in.Unit.Policy, frame: frame, facts: f},
		func(raw []byte) []Violation {
			var questions EvalQuestions
			if violations := decodeStrict(raw, evalQuestionsShape, &questions); violations != nil {
				return violations
			}
			var check checker
			check.list("should_answer", questions.ShouldAnswer, 1, MaxEvalQuestions, MaxQuestionChars, true)
			check.list("should_not_answer", questions.ShouldNotAnswer, 0, MaxEvalQuestions, MaxQuestionChars, true)
			asked := questions.ShouldAnswer[:min(len(questions.ShouldAnswer), MaxEvalQuestions)]
			for i, q := range questions.ShouldNotAnswer[:min(len(questions.ShouldNotAnswer), MaxEvalQuestions)] {
				if slices.ContainsFunc(asked, func(other string) bool { return sameText(other, q) }) {
					check.add(CodeDuplicate, fmt.Sprintf("should_not_answer[%d]", i), "the question is in both lists")
				}
			}
			if len(check.violations) == 0 {
				out = questions
			}
			return check.violations
		})
	if err != nil {
		return nil, err
	}
	out.Source = sourceOf(frame)
	return &out, nil
}
