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
)

// Limits on a model's answer. The limits on intent and triggers are the
// spec's (SPEC.md §4.4 gives none for intent, the design sets 200; §4.9 gives
// 60 and 20 for triggers). The others are this tool's, because the spec gives
// none. Lengths are counted in Unicode code points.
const (
	// MaxIntentChars bounds an intent.
	MaxIntentChars = 200
	// MaxTriggerChars bounds one trigger.
	MaxTriggerChars = 60
	// MaxTriggers bounds the trigger list.
	MaxTriggers = 20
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

// The vocabularies a model may choose from.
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

// authorityFields are manifest fields that grant or carry authority. An
// answer that has one of them as a key, at any depth, is refused with
// CodeAuthorityField. Every other key outside the schema is refused too, as
// CodeUnknownField; this list only gives the grant its own code.
var authorityFields = []string{
	"load_eligible", "action_scope", "authority", "authority_level", "access", "auth_scope", "trust", "charter",
	"steps", "skill", "playbook", "service", "executable",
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
			printed := key
			if !plainKey.MatchString(key) {
				printed = "<other>"
			}
			field := printed
			if at != "" {
				field = at + "." + printed
			}
			sub, known := want[key]
			switch {
			case slices.Contains(authorityFields, key):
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
// the imperative lint.
func (c *checker) line(field, s string, max int, required, linted bool) {
	if s == "" {
		if required {
			c.add(CodeEmpty, field, "the text is empty")
		}
		return
	}
	c.characters(field, s, false)
	c.length(field, s, max)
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

// list checks a list of one-line texts: how many, each entry, and that no
// entry is there twice (compared after foldCase, as triggers match without
// letter case).
func (c *checker) list(field string, items []string, min, max, maxChars int, linted bool) {
	if len(items) < min {
		c.add(CodeTooFew, field, fmt.Sprintf("%d entries, at least %d are needed", len(items), min))
	}
	if len(items) > max {
		c.add(CodeTooMany, field, fmt.Sprintf("%d entries, the limit is %d", len(items), max))
		// The entries past the limit are not looked at: the list is refused
		// as a whole, and a hostile list is not worth a violation per entry.
		items = items[:max]
	}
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

// fields checks the drafted fields of one unit. prefix is "" for a draft and
// "draft." for the draft inside a review.
func (c *checker) fields(prefix string, f Fields, self string, others []Other) {
	c.line(prefix+"intent", f.Intent, MaxIntentChars, true, true)
	c.list(prefix+"triggers", f.Triggers, 0, MaxTriggers, MaxTriggerChars, true)
	c.list(prefix+"not_for", f.NotFor, 0, MaxNotFor, MaxNotForChars, true)
	c.vocabulary(CodeKindNotAllowed, prefix+"kind", f.Kind, AllowedKinds)
	if len(f.Audience) == 0 {
		c.add(CodeTooFew, prefix+"audience", "at least one audience is needed")
	}
	if len(f.Audience) > len(AllowedAudiences) {
		c.add(CodeTooMany, prefix+"audience", fmt.Sprintf("%d entries, the limit is %d", len(f.Audience), len(AllowedAudiences)))
	}
	seen := map[string]bool{}
	for i, audience := range f.Audience {
		if i == len(AllowedAudiences) {
			break
		}
		at := fmt.Sprintf("%saudience[%d]", prefix, i)
		c.vocabulary(CodeUnknownValue, at, audience, AllowedAudiences)
		if seen[audience] {
			c.add(CodeDuplicate, at, "the entry is in the list twice")
		}
		seen[audience] = true
	}
	c.vocabulary(CodeUnknownValue, prefix+"scope", f.Scope, AllowedScopes)
	c.dependsOn(prefix+"depends_on", f.DependsOn, self, others)
}

// dependsOn checks that every dependency is an id that was given, that none
// is there twice, and that none closes a cycle through the dependencies the
// other units already have.
func (c *checker) dependsOn(field string, deps []string, self string, others []Other) {
	if len(deps) > MaxDependsOn {
		c.add(CodeTooMany, field, fmt.Sprintf("%d entries, the limit is %d", len(deps), MaxDependsOn))
		deps = deps[:MaxDependsOn]
	}
	edges := make(map[string][]string, len(others))
	for _, other := range others {
		edges[other.ID] = other.DependsOn
	}
	seen := map[string]bool{}
	for i, dep := range deps {
		at := fmt.Sprintf("%s[%d]", field, i)
		if seen[dep] {
			c.add(CodeDuplicate, at, "the entry is in the list twice")
			continue
		}
		seen[dep] = true
		// A unit with no id yet is not in the manifest: no unit can name it
		// in depends_on, so no dependency it gets can close a cycle. Both
		// cycle checks are skipped for it.
		if self != "" && dep == self {
			c.add(CodeDependencyCycle, at, "a unit cannot depend on itself")
			continue
		}
		if _, given := edges[dep]; !given {
			c.add(CodeUnknownDependency, at, "the id is not one of the units that were given")
			continue
		}
		if self != "" && reaches(edges, dep, self) {
			c.add(CodeDependencyCycle, at, "the dependency would close a cycle")
		}
	}
}

// reaches reports whether target can be reached from start along the edges.
// Every unit is visited once, so the walk is bounded by the units given.
func reaches(edges map[string][]string, start, target string) bool {
	visited := map[string]bool{start: true}
	queue := []string{start}
	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]
		for _, next := range edges[node] {
			if next == target {
				return true
			}
			if !visited[next] {
				visited[next] = true
				queue = append(queue, next)
			}
		}
	}
	return false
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
