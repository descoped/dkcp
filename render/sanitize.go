package render

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/lint"
)

// MaxTextLength is the longest text rendered, in Unicode code points. A longer value is dropped and not cut: a text
// that ends in the middle can say something else than its author wrote. The specification gives no limit.
const MaxTextLength = 2000

// maxKeyLength is the longest key of a manifest that a recorded path repeats.
const maxKeyLength = 64

// The reasons of sanitization.dropped. The first three are the specification's (SPEC.md §16.3, §4.21.2, RFC-0018
// §5.2); it has no word for the other causes.
const (
	// ReasonNotInSchema: the render schema has no such field.
	ReasonNotInSchema = "not_in_schema"
	// ReasonUnknownKind: the specification does not define the kind.
	ReasonUnknownKind = "unknown_kind"
	// ReasonContentHashMismatch: the digest of the content differs from the
	// declared content_hash, or the content could not be hashed.
	ReasonContentHashMismatch = "content_hash_mismatch"
	// ReasonInvalidValue: the value does not have the type or the format of its
	// field.
	ReasonInvalidValue = "invalid_value"
	// ReasonValueTooLong: the text exceeds 2,000 Unicode code points
	// (MaxTextLength).
	ReasonValueTooLong = "value_too_long"
	// ReasonOverLimit: the list of triggers was truncated to the consumer limits
	// (SPEC §4.9).
	ReasonOverLimit = "over_limit"
	// ReasonDuplicateUnitID: the unit has the same id as an earlier unit.
	ReasonDuplicateUnitID = "unit_duplicate_id"
	// ReasonSensitivityAboveMax: the sensitivity of the unit exceeds the
	// configured ceiling, or the value refers to such a unit.
	ReasonSensitivityAboveMax = "sensitivity_above_max"
	// ReasonCompositionResolved: the composition block was resolved, and the
	// output contains its result.
	ReasonCompositionResolved = "composition_resolved"
)

// The reasons of sanitization.quarantined.
const (
	// ReasonImperativeMood: the imperative lint flagged the text (SPEC.md §16.3).
	ReasonImperativeMood = "imperative_mood"
	// ReasonUnsafeCharacters: the text contains a control character, a
	// bidirectional control or an invisible character, so a reviewer and an
	// agent could read different text.
	ReasonUnsafeCharacters = "unsafe_characters"
)

// Drop is one entry of sanitization.dropped.
type Drop struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
	// Algorithm, Expected and Observed are set for a content hash that could be read and does not hold. Observed is
	// "unreadable" when the content gave no digest.
	Algorithm string `json:"algorithm,omitempty"`
	Expected  string `json:"expected,omitempty"`
	Observed  string `json:"observed,omitempty"`
}

// Quarantine is one entry of sanitization.quarantined.
type Quarantine struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
	// OriginalSHA256 is the digest of the withheld value: of the UTF-8 text of a string, and of the JSON array of
	// a list of strings.
	OriginalSHA256 string `json:"original_sha256"`
}

// Stats counts leaf fields: In is always Rendered + Dropped + Quarantined (SPEC.md §16.3). A scalar is one leaf, and
// so is a list of scalars, and an empty mapping or list. A field written as null counts as not written, except below
// a field that is dropped as a whole.
type Stats struct {
	In          int `json:"fields_in"`
	Rendered    int `json:"fields_rendered"`
	Dropped     int `json:"fields_dropped"`
	Quarantined int `json:"fields_quarantined"`
}

// sanitizer takes the values of the manifest and gives out what may be rendered, keeping the records.
type sanitizer struct {
	stats       Stats
	drops       []Drop
	quarantines []Quarantine
}

func (s *sanitizer) drop(path, reason string, leaves int) {
	s.dropAs(Drop{Path: path, Reason: reason}, leaves)
}

func (s *sanitizer) dropAs(d Drop, leaves int) {
	s.stats.In += leaves
	s.stats.Dropped += leaves
	s.drops = append(s.drops, d)
}

func (s *sanitizer) quarantine(path, reason string, original []byte) {
	sum := sha256.Sum256(original)
	s.stats.In++
	s.stats.Quarantined++
	s.quarantines = append(s.quarantines, Quarantine{Path: path, Reason: reason, OriginalSHA256: hex.EncodeToString(sum[:])})
}

func (s *sanitizer) rendered() {
	s.stats.In++
	s.stats.Rendered++
}

// field is a field of the model, whatever its type: every manifest.Opt is one.
type field interface {
	IsAbsent() bool
	IsInvalid() bool
	IsSet() bool
	Dropped() int
}

// form is a check on the text of one kind of field.
type form func(string) bool

var token = regexp.MustCompile(`^[\pL\pN][\pL\pN\pM._:/+@#-]{0,127}$`)

// isToken holds for an identifier or a word of a vocabulary. It has no white space, so it cannot be a sentence. The
// vocabularies themselves are not applied: a consumer ignores a word it does not know (SPEC.md §4.4a, §4.6).
func isToken(s string) bool { return token.MatchString(s) }

// isURL holds for an absolute HTTP(S) URL with no white space.
func isURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" &&
		!strings.ContainsFunc(s, unicode.IsSpace)
}

// forms gives the form of the fields that have one, by the last name of their path. A field that is not here is free
// text, which every rule but the form applies to.
var forms = map[string]form{
	"id": isToken, "aliases": isToken, "from": isToken, "to": isToken, "type": isToken,
	"format": isToken, "language": isToken, "scope": isToken, "audience": isToken, "relationship": isToken,
	"update_frequency": isToken, "context": isToken, "primary": isToken, "contains": isToken, "density": isToken,
	"validated": isToken, "updated": isToken, "kcp_version": isToken, "currency": isToken,
	"default_tier": isToken, "credential_hint": isToken, "networks": isToken, "publisher_did": isToken,
	"url": isURL, "publisher_url": isURL, "attestation_url": isURL, "attestation_jwks": isURL, "docs_url": isURL,
	"plans_url": isURL, "upgrade_url": isURL,
}

// text judges one text. reason is empty when it may be rendered; review says a person has to look at it.
func text(name, s string) (reason string, review bool) {
	// The length comes first, so that the other checks run on a bounded text.
	if len(s) > utf8.UTFMax*MaxTextLength || utf8.RuneCountInString(s) > MaxTextLength {
		return ReasonValueTooLong, false
	}
	if strings.ContainsFunc(s, unsafe) {
		return ReasonUnsafeCharacters, true
	}
	if ok := forms[name]; ok != nil && !ok(s) {
		return ReasonInvalidValue, false
	}
	if len(lint.Check(s)) > 0 {
		return ReasonImperativeMood, true
	}
	return "", false
}

// unsafe reports whether a character makes a text read other than it is: a control character except the line feed
// and the tab, a bidirectional control, a character that is not shown, or a code point with no agreed meaning. The
// two joiners and the two presentation selectors are let through, because words of several scripts and emoji need
// them.
func unsafe(r rune) bool {
	switch {
	case r == '\n' || r == '\t' || r == ' ':
		return false
	case r == 0x200C || r == 0x200D || r == 0xFE0E || r == 0xFE0F:
		return false
	case unicode.In(r, unicode.Cc, unicode.Cf, unicode.Co, unicode.Cs, unicode.Zl, unicode.Zp, unicode.Variation_Selector):
		return true
	case r == 0x034F, r == 0x115F, r == 0x1160, r == 0x17B4, r == 0x17B5, r == 0x3164, r == 0xFFA0, r == 0x2800, r == utf8.RuneError:
		return true
	}
	return !unicode.IsGraphic(r)
}

// scalarText returns the text when it may be rendered, and records it when it may not.
func (s *sanitizer) scalarText(path, name, value string) (string, bool) {
	reason, review := text(name, value)
	switch {
	case reason == "":
		s.rendered()
		return value, true
	case review:
		s.quarantine(path, reason, []byte(value))
	default:
		s.drop(path, reason, 1)
	}
	return "", false
}

// texts is scalarText for a list. A list is one leaf, so one entry that may not be rendered withholds all of it: a
// list with an entry missing would say something its author did not.
func (s *sanitizer) texts(path, name string, values []string) ([]string, bool) {
	dropped := ""
	for _, value := range values {
		reason, review := text(name, value)
		if review {
			s.quarantine(path, reason, jsonList(values))
			return nil, false
		}
		if dropped == "" {
			dropped = reason
		}
	}
	if dropped != "" {
		s.drop(path, dropped, 1)
		return nil, false
	}
	s.rendered()
	return slices.Clip(values), true
}

// jsonList is the byte form of a list that its digest is taken of: JSON with no white space and no HTML escaping.
func jsonList(values []string) []byte {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(values); err != nil {
		return nil
	}
	return []byte(strings.TrimSuffix(b.String(), "\n"))
}

// value renders one field of the model with every typed field below it. ok is false when there is nothing to
// render: the field was not written, or it is on record as withheld.
func (s *sanitizer) value(path, name string, f field) (out any, ok bool) {
	if f.IsAbsent() {
		return nil, false
	}
	if f.IsInvalid() {
		s.drop(path, ReasonInvalidValue, 1)
		return nil, false
	}
	if n := f.Dropped(); n > 0 {
		s.drop(path, ReasonInvalidValue, n)
	}
	v := valueOf(f)
	switch v.Kind() {
	case reflect.String:
		return unpack(s.scalarText(path, name, v.String()))
	case reflect.Bool:
		s.rendered()
		return v.Bool(), true
	case reflect.Int64, reflect.Int:
		s.rendered()
		return v.Int(), true
	case reflect.Float64:
		s.rendered()
		return v.Float(), true
	case reflect.Struct:
		if short, is := shortForm(v); is {
			return s.value(path, name, short)
		}
		o := s.object(path, v, nil)
		if len(o) == 0 && leavesOf(v) == 0 {
			s.rendered()
		}
		return o, true
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.String {
			items := make([]string, v.Len())
			for i := range items {
				items[i] = v.Index(i).String()
			}
			return unpack(s.texts(path, name, items))
		}
		if v.Type().Elem().Kind() != reflect.Struct {
			break
		}
		if v.Len() == 0 {
			s.rendered()
		}
		items := make(list, v.Len())
		for i := range items {
			items[i] = s.object(fmt.Sprintf("%s[%d]", path, i), v.Index(i), nil)
			if len(items[i]) == 0 && leavesOf(v.Index(i)) == 0 {
				s.rendered()
			}
		}
		return items, true
	}
	// A type of the model that this package does not know how to render is never rendered.
	s.drop(path, ReasonInvalidValue, max(1, leavesOf(v)))
	return nil, false
}

func unpack[T any](v T, ok bool) (any, bool) {
	if !ok {
		return nil, false
	}
	return v, true
}

// object renders the fields of a struct of the model that are in the whitelist, in the order of the model, and
// records every other field that was written. A nil whitelist renders every field the model knows. A field outside
// the model is never rendered.
func (s *sanitizer) object(path string, v reflect.Value, whitelist []string) object {
	var o object
	for name, f := range fields(v) {
		if whitelist != nil && !slices.Contains(whitelist, name) {
			s.dropField(join(path, name), f)
			continue
		}
		if value, ok := s.value(join(path, name), name, f); ok {
			o = append(o, member{name, value})
		}
	}
	s.extra(path, v)
	return o
}

// dropField records a field that the schema does not have, when it was written.
func (s *sanitizer) dropField(path string, f field) {
	if !f.IsAbsent() {
		s.drop(path, ReasonNotInSchema, leaves(f))
	}
}

// extra records the keys of a mapping that the model does not know, sorted, so that the order of the keys in the
// file changes nothing.
func (s *sanitizer) extra(path string, v reflect.Value) {
	extra := extraOf(v)
	for _, key := range slices.Sorted(maps.Keys(extra)) {
		s.drop(join(path, safeKey(key)), ReasonNotInSchema, nodeLeaves(extra[key]))
	}
}

func join(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

var plainKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

// safeKey is the form of an unknown key in a recorded path. The key is text of the manifest like any other, and the
// record is read by the same agent, so a key that is not a plain name, or that reads as an instruction when its
// separators are spaces, is replaced by the start of its digest.
func safeKey(key string) string {
	if len(key) <= maxKeyLength && plainKey.MatchString(key) &&
		len(lint.Check(strings.NewReplacer("_", " ", "-", " ").Replace(key))) == 0 {
		return key
	}
	sum := sha256.Sum256([]byte(key))
	return "(key sha256 " + hex.EncodeToString(sum[:8]) + ")"
}

// nodeLeaves counts the leaves of a part of the document.
func nodeLeaves(n *document.Node) int {
	if n == nil {
		return 1
	}
	count := 0
	switch n.Kind {
	case document.MappingKind:
		for _, e := range n.Entries {
			count += nodeLeaves(e.Value)
		}
	case document.SequenceKind:
		scalars := true
		for _, item := range n.Items {
			scalars = scalars && item.Kind == document.ScalarKind
		}
		if scalars {
			return 1
		}
		for _, item := range n.Items {
			count += nodeLeaves(item)
		}
	}
	return max(1, count)
}
