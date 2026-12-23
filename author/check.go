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

	"github.com/descoped/dkcp/author/lint"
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
		return []Violation{{Code: CodeMalformedOutput, Message: fmt.Sprintf("the answer is larger than %d bytes", maxOutputBytes)}}
	}
	var tree any
	if err := json.Unmarshal(raw, &tree); err != nil {
		return []Violation{{Code: CodeMalformedOutput, Message: "the answer is not valid JSON"}}
	}
	if _, isObject := tree.(map[string]any); !isObject {
		return []Violation{{Code: CodeMalformedOutput, Message: "the answer is not a JSON object"}}
	}
	if violations := checkKeys("", tree, want); len(violations) > 0 {
		return violations
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return []Violation{{Code: CodeMalformedOutput, Message: "a value in the answer has the wrong type"}}
	}
	if _, err := dec.Token(); err != io.EOF {
		return []Violation{{Code: CodeMalformedOutput, Message: "text follows the JSON object"}}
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
					Message: "a model never writes a field that grants authority"})
			case !known:
				violations = append(violations, Violation{Code: CodeUnknownField, Field: field,
					Message: "the schema has no such field"})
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
					Message: "the schema requires this field"})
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
		c.add(CodeTooLong, field, fmt.Sprintf("%d characters, the limit is %d", n, max))
	}
}

func (c *checker) lint(field, s string) {
	for _, finding := range lint.Check(s) {
		c.violations = append(c.violations, Violation{Code: CodeImperative, Field: field, Rule: finding.Rule,
			Message: "the text reads as an instruction to an agent"})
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
			c.add(CodeControlCharacter, field, "the text holds a line break other than LF")
		} else {
			c.add(CodeMultiline, field, "the text must be one line")
		}
	}
	if control {
		c.add(CodeControlCharacter, field, "the text holds a control character")
	}
	if bidi {
		c.add(CodeBidiCharacter, field, "the text holds a Unicode bidirectional control")
	}
	if invisible {
		c.add(CodeInvisibleCharacter, field, "the text holds a character that is not shown")
	}
	if first, _ := utf8.DecodeRuneInString(s); unicode.IsSpace(first) {
		c.add(CodeSurroundingSpace, field, "the text starts with white space")
	} else if last, _ := utf8.DecodeLastRuneInString(s); unicode.IsSpace(last) {
		c.add(CodeSurroundingSpace, field, "the text ends with white space")
	}
}

// foldCase returns s under Unicode simple case folding: every code point is
// replaced by the smallest code point of its case orbit, the set that
// unicode.SimpleFold walks. Two texts are the same without letter case
// exactly when their folds are equal. It is the one definition of that in
// this package (finding A2: triggers are unique after case folding).
// Lower-casing is not the same relation: "ſ" (U+017F) is lower case already
// and would stay different from "s". Simple folding maps one code point to
// one, so "ß" and "ss" stay different.
func foldCase(s string) string {
	return strings.Map(func(r rune) rune {
		smallest := r
		for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
			smallest = min(smallest, next)
		}
		return smallest
	}, s)
}

// list checks a list of one-line texts: how many, and each entry.
func (c *checker) list(field string, items []string, min, max, maxChars int, linted bool) {
	if len(items) < min {
		c.add(CodeTooFew, field, fmt.Sprintf("%d entries, at least %d are needed", len(items), min))
	}
	if len(items) > max {
		c.add(CodeTooMany, field, fmt.Sprintf("%d entries, the limit is %d", len(items), max))
	}
	c.entries(field, items, max, maxChars, linted)
}

// entries checks the entries of a list of one-line texts: each entry, and
// that none is there twice (compared after foldCase, as triggers match
// without letter case). Only the first max entries are looked at: a longer
// list is refused as a whole, and a hostile list is not worth a violation
// per entry.
func (c *checker) entries(field string, items []string, max, maxChars int, linted bool) {
	items = items[:min(len(items), max)]
	seen := make(map[string]bool, len(items))
	for i, item := range items {
		at := fmt.Sprintf("%s[%d]", field, i)
		c.line(at, item, maxChars, true, linted)
		folded := foldCase(item)
		if seen[folded] {
			c.add(CodeDuplicate, at, "the entry is in the list twice")
		}
		seen[folded] = true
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
// does have is not repeated here (a missing intent, the limits on triggers,
// the vocabulary of audience and scope, a dependency that names no unit or
// closes a cycle): surround.check gives the drafted unit to the validator.
// prefix is "" for a draft and "draft." for the draft inside a review.
func (c *checker) fields(prefix string, f Fields) {
	// One line, visible characters, a length limit, the lint (findings A1
	// and A9).
	c.line(prefix+"intent", f.Intent, MaxIntentChars, false, true)
	// An empty trigger and two that differ only in letter case (finding
	// A2). The validator counts the triggers and their length.
	c.entries(prefix+"triggers", f.Triggers, manifest.MaxTriggers, 0, true)
	// The specification gives not_for no limit (finding A3).
	c.list(prefix+"not_for", f.NotFor, 0, MaxNotFor, MaxNotForChars, true)
	// A model never grants: the kinds that can be run are known to the
	// validator and refused here.
	c.vocabulary(CodeKindNotAllowed, prefix+"kind", f.Kind, AllowedKinds)
	c.repeats(prefix+"audience", f.Audience, len(AllowedAudiences))
	for i, audience := range f.Audience[:min(len(f.Audience), len(AllowedAudiences))] {
		// devops is a known audience, so the validator accepts it. The
		// specification defines it as another word for operator, and a
		// draft uses one word for one thing (finding A6).
		if audience == "devops" {
			c.add(CodeUnknownValue, fmt.Sprintf("%saudience[%d]", prefix, i), "a draft says operator, not devops")
		}
	}
	c.repeats(prefix+"depends_on", f.DependsOn, MaxDependsOn)
}

// repeats checks a list of names: that it is not longer than max, which
// bounds what a model can make this package and the validator read, and
// that no name is there twice. The specification says neither (finding
// A11). Names are compared exactly: an id and an audience are case
// sensitive.
func (c *checker) repeats(field string, items []string, max int) {
	if len(items) > max {
		c.add(CodeTooMany, field, fmt.Sprintf("%d entries, the limit is %d", len(items), max))
		items = items[:max]
	}
	seen := make(map[string]bool, len(items))
	for i, item := range items {
		if seen[item] {
			c.add(CodeDuplicate, fmt.Sprintf("%s[%d]", field, i), "the entry is in the list twice")
		}
		seen[item] = true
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
