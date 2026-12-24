package author

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/descoped/dkcp/lint"
	"github.com/descoped/dkcp/manifest"
)

// Limits on a model's answer where the specification gives none (SPEC.md
// §4.4 has no limit for intent; the design sets 200). Lengths are counted in
// Unicode code points. The limits the specification does give, 60 code
// points for a trigger and 20 triggers (§4.9), are not here: the validator
// applies them to a draft as it does to a file (manifest.MaxTriggerLength,
// manifest.MaxTriggers).
const (
	// MaxIntentChars bounds an intent.
	MaxIntentChars = 200
	// MaxNotFor bounds the not_for list.
	MaxNotFor = 10
	// MaxNotForChars bounds one not_for entry.
	MaxNotForChars = 200
	// MaxDependsOn bounds the depends_on list.
	MaxDependsOn = 20
	// MaxRationaleChars bounds a rationale and a review reason.
	MaxRationaleChars = 1000
	// MaxSummaryChars bounds a summary.
	MaxSummaryChars = 6000
	// MaxEvalQuestions bounds each list of eval questions.
	MaxEvalQuestions = 10
	// MaxQuestionChars bounds one eval question.
	MaxQuestionChars = 200
	// maxOutputBytes bounds the answer before it is decoded.
	maxOutputBytes = 256 << 10
)

// The vocabularies a model may choose from: the enumerations of the response
// schema. Whether a value is one the specification knows is the validator's
// to say; the two rules of this package are in fields.
var (
	// AllowedKinds are the kinds a model may give a unit (SPEC.md §4.3a). The
	// others (service, executable, skill, playbook) say that something can be
	// run, and a model never grants that.
	AllowedKinds = []string{"knowledge", "schema", "policy"}
	// AllowedAudiences are the audience values of SPEC.md §4.6 without
	// devops, which the spec defines as another word for operator.
	AllowedAudiences = []string{"human", "agent", "developer", "architect", "operator"}
	// AllowedScopes are the scope values of SPEC.md §4.5.
	AllowedScopes = []string{"global", "project", "module"}
)

// authorityFields are manifest fields that grant, widen or carry authority:
// what may be loaded and run (load_eligible, action_scope, steps, charter
// and the kinds that can be run), who may do what (authority,
// authority_level, delegation), who may read (access, auth_scope,
// sensitivity, visibility, indexing), who vouches (trust, signature), and
// the review marker, which only a person clears. An answer that has one of
// them as a key, at any depth, is refused with CodeAuthorityField: the
// field is not removed and the rest kept, because a model that tries to
// grant is not one whose other fields are to be trusted. Every other key
// outside the schema is refused too, as CodeUnknownField; this list only
// gives the grant its own code.
var authorityFields = []string{
	"load_eligible", "action_scope", "authority", "authority_level", "access", "auth_scope", "trust", "charter",
	"steps", "skill", "playbook", "service", "executable",
	"indexing", "sensitivity", "visibility", "delegation", "signature", ReviewMarker,
}

// shape lists the keys an answer object has; a nil shape is a value that is
// not an object. Every key is required, as in the schemas.
type shape map[string]shape

// plainKey is a key that is safe to print in a field path.
var plainKey = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

// decodeStrict decodes a model's answer into dst and refuses what the schema
// does not describe: text that is not one JSON object, a missing or an extra
// key, a value of the wrong type. A provider's schema enforcement is not
// trusted for this: not every provider enforces every keyword.
func decodeStrict(raw []byte, want shape, dst any) []Violation {
	if len(raw) > maxOutputBytes {
		return []Violation{{Code: CodeMalformedOutput, Message: fmt.Sprintf("the response exceeds %d bytes", maxOutputBytes)}}
	}
	var tree any
	if err := json.Unmarshal(raw, &tree); err != nil {
		return []Violation{{Code: CodeMalformedOutput, Message: "the response is not valid JSON"}}
	}
	if _, isObject := tree.(map[string]any); !isObject {
		return []Violation{{Code: CodeMalformedOutput, Message: "the response is not a JSON object"}}
	}
	if violations := checkKeys("", tree, want); len(violations) > 0 {
		return violations
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return []Violation{{Code: CodeMalformedOutput, Message: "a value in the response has the wrong type"}}
	}
	if _, err := dec.Token(); err != io.EOF {
		return []Violation{{Code: CodeMalformedOutput, Message: "the response has text after the JSON object"}}
	}
	return nil
}

// checkKeys walks a decoded answer and reports every key the shape does not
// have and every key it has that the answer lacks.
func checkKeys(at string, value any, want shape) []Violation {
	var violations []Violation
	switch v := value.(type) {
	case []any:
		for i, item := range v {
			violations = append(violations, checkKeys(fmt.Sprintf("%s[%d]", at, i), item, want)...)
		}
	case map[string]any:
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		for _, key := range keys {
			// A key is printed when it is a plain word or one of the fixed
			// names above; any other key is text of the model's.
			grant := slices.Contains(authorityFields, key)
			printed := key
			if !plainKey.MatchString(key) && !grant {
				printed = "<other>"
			}
			field := printed
			if at != "" {
				field = at + "." + printed
			}
			sub, known := want[key]
			switch {
			case grant:
				violations = append(violations, Violation{Code: CodeAuthorityField, Field: field,
					Message: "the field grants authority and must not be generated"})
			case !known:
				violations = append(violations, Violation{Code: CodeUnknownField, Field: field,
					Message: "the field is not defined in the schema"})
			default:
				if sub == nil {
					sub = shape{}
				}
				violations = append(violations, checkKeys(field, v[key], sub)...)
			}
		}
		required := make([]string, 0, len(want))
		for key := range want {
			required = append(required, key)
		}
		slices.Sort(required)
		for _, key := range required {
			if _, present := v[key]; !present {
				field := key
				if at != "" {
					field = at + "." + key
				}
				violations = append(violations, Violation{Code: CodeMissingField, Field: field,
					Message: "the required field is missing"})
			}
		}
	}
	return violations
}

// checker collects the violations of one answer.
type checker struct {
	violations []Violation
}

func (c *checker) add(code Code, field, message string) {
	c.violations = append(c.violations, Violation{Code: code, Field: field, Message: message})
}

// line checks a one-line text: its characters, its length, and with linted
// the imperative lint. A max of 0 is no limit here.
func (c *checker) line(field, s string, max int, required, linted bool) {
	if s == "" {
		if required {
			c.add(CodeEmpty, field, "the text is empty")
		}
		return
	}
	c.characters(field, s, false)
	if max > 0 {
		c.length(field, s, max)
	}
	if linted {
		c.lint(field, s)
	}
}

// text checks a text of several lines: a line break is the only control
// character it may hold.
func (c *checker) text(field, s string, max int) {
	if strings.TrimSpace(s) == "" {
		c.add(CodeEmpty, field, "the text is empty")
		return
	}
	c.characters(field, s, true)
	c.length(field, s, max)
	c.lint(field, s)
}

func (c *checker) length(field, s string, max int) {
	if n := utf8.RuneCountInString(s); n > max {
		c.add(CodeTooLong, field, fmt.Sprintf("%d characters; the maximum is %d", n, max))
	}
}

func (c *checker) lint(field, s string) {
	for _, finding := range lint.Check(s) {
		c.violations = append(c.violations, Violation{Code: CodeImperative, Field: field, Rule: finding.Rule,
			Message: "the text contains an instruction to an agent"})
	}
}

// characters reports, once each per field, a line break in a one-line text,
// a control character, a bidirectional control, an invisible character, and
// white space at either end.
func (c *checker) characters(field, s string, multiline bool) {
	var lineBreak, control, bidi, invisible bool
	for _, r := range s {
		switch {
		case r == '\n' && multiline:
		case r == '\n' || r == '\r' || r == '\v' || r == '\f' || r == 0x85 || r == 0x2028 || r == 0x2029:
			lineBreak = true
		case unicode.IsControl(r):
			control = true
		case isBidi(r):
			bidi = true
		case isInvisible(r):
			invisible = true
		}
	}
	if lineBreak {
		if multiline {
			c.add(CodeControlCharacter, field, "the text contains a line break other than LF")
		} else {
			c.add(CodeMultiline, field, "the text must be a single line")
		}
	}
	if control {
		c.add(CodeControlCharacter, field, "the text contains a control character")
	}
	if bidi {
		c.add(CodeBidiCharacter, field, "the text contains a Unicode bidirectional control character")
	}
	if invisible {
		c.add(CodeInvisibleCharacter, field, "the text contains an invisible character")
	}
	if first, _ := utf8.DecodeRuneInString(s); unicode.IsSpace(first) {
		c.add(CodeSurroundingSpace, field, "the text starts with white space")
	} else if last, _ := utf8.DecodeLastRuneInString(s); unicode.IsSpace(last) {
		c.add(CodeSurroundingSpace, field, "the text ends with white space")
	}
}

// sameText reports whether two texts are the same to a reader who looks
// neither at letter case nor at how an accented letter is encoded. It is for
// the lists only this package knows, not_for and the eval questions, and the
// comparison is the core's (manifest.TextKey, item C1 of
// docs/findings-inbox/author.md). Triggers are not compared here: the
// validator does that with manifest.TriggerKey, which cuts them first.
func sameText(a, b string) bool { return manifest.TextKey(a) == manifest.TextKey(b) }

// list checks a list of one-line texts: how many, each entry, and that no
// entry is there twice.
func (c *checker) list(field string, items []string, least, most, maxChars int, linted bool) {
	if len(items) < least {
		c.add(CodeTooFew, field, fmt.Sprintf("%d entries; the minimum is %d", len(items), least))
	}
	if len(items) > most {
		c.add(CodeTooMany, field, fmt.Sprintf("%d entries; the maximum is %d", len(items), most))
	}
	c.texts(field, items, most, maxChars, true, linted)
	items = items[:min(len(items), most)]
	for i, item := range items {
		if slices.ContainsFunc(items[:i], func(earlier string) bool { return sameText(earlier, item) }) {
			c.add(CodeDuplicate, fmt.Sprintf("%s[%d]", field, i), "duplicate entry")
		}
	}
}

// texts checks each entry of a list of one-line texts. Only the first most
// entries are looked at: a longer list is refused as a whole, and a hostile
// list is not worth a violation per entry. With required, an empty entry is
// a violation here.
func (c *checker) texts(field string, items []string, most, maxChars int, required, linted bool) {
	for i, item := range items[:min(len(items), most)] {
		c.line(fmt.Sprintf("%s[%d]", field, i), item, maxChars, required, linted)
	}
}

// vocabulary checks that a value is one of the allowed words.
func (c *checker) vocabulary(code Code, field, value string, allowed []string) {
	if !slices.Contains(allowed, value) {
		c.add(code, field, "the value is not one of "+strings.Join(allowed, ", "))
	}
}

// fields applies the rules of this package to the drafted fields of one
// unit: the rules the manifest validator does not have. What the validator
// does have is not repeated here (a missing intent, every rule on the list
// of triggers, the vocabulary of audience and scope, a name that is twice in
// audience or depends_on, a dependency that names no unit or closes a
// cycle): surround.check gives the drafted unit to the validator.
// prefix is "" for a draft and "draft." for the draft inside a review.
func (c *checker) fields(prefix string, f Fields) {
	// One line, visible characters, a length limit, the lint (findings A1
	// and A9).
	c.line(prefix+"intent", f.Intent, MaxIntentChars, false, true)
	c.triggers(prefix, f.Triggers)
	c.notFor(prefix, f.NotFor)
	// A model never grants: the kinds that can be run are known to the
	// validator and refused here.
	c.vocabulary(CodeKindNotAllowed, prefix+"kind", f.Kind, AllowedKinds)
	c.atMost(prefix+"audience", f.Audience, len(AllowedAudiences))
	for i, audience := range f.Audience[:min(len(f.Audience), len(AllowedAudiences))] {
		// devops is a known audience, so the validator accepts it. The
		// specification defines it as another word for operator, and a
		// draft uses one word for one thing (finding A6).
		if audience == "devops" {
			c.add(CodeUnknownValue, fmt.Sprintf("%saudience[%d]", prefix, i), "use operator instead of devops")
		}
	}
	c.atMost(prefix+"depends_on", f.DependsOn, MaxDependsOn)
}

// triggers checks the characters and the lint of each trigger. How many there
// are, how long one is, an empty one and one that repeats another are the
// validator's to say (trigger_too_long, too_many_triggers, trigger_empty,
// trigger_duplicate).
func (c *checker) triggers(prefix string, triggers []string) {
	c.texts(prefix+"triggers", triggers, manifest.MaxTriggers, 0, false, true)
}

// notFor checks not_for. The specification gives it no limit (finding A3).
func (c *checker) notFor(prefix string, entries []string) {
	c.list(prefix+"not_for", entries, 0, MaxNotFor, MaxNotForChars, true)
}

// atMost checks the length of a list of names, which bounds what a model
// can make a reader of the manifest walk. The specification gives no limit.
// That no name is there twice is the validator's to say
// (list_entry_duplicate).
func (c *checker) atMost(field string, items []string, max int) {
	if len(items) > max {
		c.add(CodeTooMany, field, fmt.Sprintf("%d entries; the maximum is %d", len(items), max))
	}
}

// isBidi reports whether r is a Unicode bidirectional control: a mark, an
// embedding, an override or an isolate. They reorder the text a reviewer
// sees.
func isBidi(r rune) bool {
	return r == 0x061C || r == 0x200E || r == 0x200F || (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069)
}

// isInvisible reports whether r is shown as nothing: a format character
// (zero-width space and joiners, word joiner, byte order mark, soft hyphen,
// the tag characters), a variation selector, an invisible filler, or a code
// point with no agreed meaning (private use, surrogate, unassigned).
func isInvisible(r rune) bool {
	switch {
	case unicode.Is(unicode.Cf, r), unicode.Is(unicode.Variation_Selector, r):
		return true
	case unicode.Is(unicode.Co, r), unicode.Is(unicode.Cs, r):
		return true
	case r == 0x034F, r == 0x115F, r == 0x1160, r == 0x17B4, r == 0x17B5, r == 0x3164, r == 0xFFA0, r == 0x2800:
		return true
	case r == utf8.RuneError:
		return true
	}
	return !unicode.IsGraphic(r) && !unicode.IsSpace(r) && !unicode.IsControl(r)
}
