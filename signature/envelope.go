package signature

import (
	"bytes"
	"encoding/base64"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"
)

// EnvelopeSuffix is appended to the file name of a manifest, or to its URL, to name its signature envelope:
// knowledge.yaml has the envelope knowledge.yaml.sig.
const EnvelopeSuffix = ".sig"

const (
	// MaxEnvelopeSize is the largest envelope file a verifier accepts, in bytes (strict parsing rule 1).
	MaxEnvelopeSize = 65536
	// MaxAdditionalSignatures is the largest number of elements of additional_signatures (strict parsing rule 7).
	MaxAdditionalSignatures = 4
)

// The member names of an envelope and of an element of additional_signatures.
const (
	memberKeyID      = "key_id"
	memberAlgorithm  = "algorithm"
	memberPublicKey  = "public_key"
	memberSignature  = "signature"
	memberAdditional = "additional_signatures"
)

// Entry is one signature of an envelope: the top level, or one element of additional_signatures. The strings are
// the member values exactly as written, after JSON string decoding. PublicKey and Signature are canonical base64.
type Entry struct {
	// KeyID is the allowlist join key. The signature does not cover it.
	KeyID string
	// Algorithm is the declared algorithm. It may be a name that is not registered.
	Algorithm string
	// PublicKey is the canonical base64 of the key's DER SubjectPublicKeyInfo.
	PublicKey string
	// Signature is the canonical base64 of the signature bytes.
	Signature string
}

// Envelope is a parsed signature envelope. The embedded Entry is the top-level signature.
type Envelope struct {
	Entry
	// Additional holds the elements of additional_signatures, in order. It is empty when the member is absent or is
	// an empty array: the two mean the same, under any top-level algorithm.
	Additional []Entry
}

// Entries returns every signature of the envelope in envelope order: the top level first, then each additional
// signature.
func (e Envelope) Entries() []Entry {
	entries := make([]Entry, 0, 1+len(e.Additional))
	entries = append(entries, e.Entry)
	return append(entries, e.Additional...)
}

// ParseEnvelope parses the content of a <manifest>.sig file under the strict rules of SPEC.md §16.2a. A returned
// error is always an *Error that carries the reason and the number of the rule; the verifier's result for such an
// envelope is failed. ParseEnvelope checks the form of the envelope only: an algorithm that is not registered, or a
// key of the wrong length, is found by [Verify].
func ParseEnvelope(data []byte) (Envelope, error) {
	env, perr := parseEnvelope(data)
	if perr != nil {
		return Envelope{}, perr
	}
	return env, nil
}

func parseEnvelope(data []byte) (Envelope, *Error) {
	// Rule 1.
	if len(data) > MaxEnvelopeSize {
		return Envelope{}, malformed(ReasonEnvelopeTooLarge, 1, "",
			fmt.Sprintf("%d bytes, the limit is %d", len(data), MaxEnvelopeSize))
	}
	// Rule 2. The byte order mark is three valid UTF-8 bytes, so it is tested first and named for what it is.
	if bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}) {
		return Envelope{}, malformed(ReasonEnvelopeBOM, 2, "", "the file starts with a byte order mark")
	}
	if !utf8.Valid(data) {
		return Envelope{}, malformed(ReasonEnvelopeNotUTF8, 2, "", "the file is not valid UTF-8")
	}
	// Rule 3. The whole file is checked as JSON before any member is looked at, so a syntax error anywhere wins
	// over every later rule, and the reason does not depend on where in the file the error is.
	value, perr := singleValue(data)
	if perr != nil {
		return Envelope{}, perr
	}
	// Rule 4.
	if value.Kind() != '{' {
		return Envelope{}, malformed(ReasonEnvelopeNotObject, 4, "", "the JSON value is not an object")
	}
	top, perr := readObject(value, "", 4)
	if perr != nil {
		return Envelope{}, perr
	}
	// Rules 5 and 6.
	entry, perr := readEntry(top, "", 5, 6)
	if perr != nil {
		return Envelope{}, perr
	}
	env := Envelope{Entry: entry}
	// Rule 7.
	additional, present := top.values[memberAdditional]
	if !present {
		return env, nil
	}
	// An empty array is the same as an absent member (RFC-0032 §6.2), so it is taken out before the shape rules,
	// the rule about the top-level algorithm included.
	var elements []jsontext.Value
	if additional.Kind() == '[' {
		if elements, perr = readArray(additional, memberAdditional); perr != nil {
			return Envelope{}, perr
		}
		if len(elements) == 0 {
			return env, nil
		}
	}
	if entry.Algorithm != EdDSA {
		return Envelope{}, malformed(ReasonEnvelopeAdditionalTopLevel, 7, memberAdditional,
			"additional_signatures is allowed only under a top-level EdDSA signature")
	}
	if additional.Kind() != '[' {
		return Envelope{}, malformed(ReasonEnvelopeAdditionalNotArray, 7, memberAdditional, "the value is not an array")
	}
	if len(elements) > MaxAdditionalSignatures {
		return Envelope{}, malformed(ReasonEnvelopeAdditionalTooMany, 7, memberAdditional,
			fmt.Sprintf("more than %d elements", MaxAdditionalSignatures))
	}
	for i, element := range elements {
		path := fmt.Sprintf("%s[%d]", memberAdditional, i)
		if element.Kind() != '{' {
			return Envelope{}, malformed(ReasonEnvelopeAdditionalNotObject, 7, path, "the element is not an object")
		}
		members, perr := readObject(element, path, 7)
		if perr != nil {
			return Envelope{}, perr
		}
		// An element is stricter than the top level: it has the four members and nothing else.
		for _, name := range members.names {
			switch name {
			case memberKeyID, memberAlgorithm, memberPublicKey, memberSignature:
			default:
				return Envelope{}, malformed(ReasonEnvelopeAdditionalUnknownMember, 7, path,
					"unknown member; an element has only key_id, algorithm, public_key and signature")
			}
		}
		entry, perr := readEntry(members, path+".", 7, 7)
		if perr != nil {
			return Envelope{}, perr
		}
		env.Additional = append(env.Additional, entry)
	}
	return env, nil
}

func malformed(reason Reason, rule int, path, detail string) *Error {
	return &Error{Reason: reason, Rule: rule, Path: path, Detail: detail}
}

// newDecoder returns a JSON reader that accepts everything RFC 8259 accepts. The reader's defaults are stricter
// (RFC 7493): they refuse a repeated member name and an unpaired surrogate anywhere in the document. The envelope
// rules refuse those only in the places they name, and a member the verifier ignores must not change the result,
// so both checks are made in this file, where the rules apply, and not by the reader.
func newDecoder(data []byte) *jsontext.Decoder {
	return jsontext.NewDecoder(bytes.NewReader(data),
		jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
}

// singleValue checks that data is exactly one JSON value with only JSON whitespace around it, and returns the value.
func singleValue(data []byte) (jsontext.Value, *Error) {
	dec := newDecoder(data)
	value, err := dec.ReadValue()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, malformed(ReasonEnvelopeNotJSON, 3, "", "the file contains no JSON value")
		}
		return nil, malformed(ReasonEnvelopeNotJSON, 3, "", "the file is not valid JSON")
	}
	// ReadValue returns a slice of the decoder's buffer, which the next read may overwrite.
	value = bytes.Clone(value)
	if _, err := dec.ReadToken(); !errors.Is(err, io.EOF) {
		return nil, malformed(ReasonEnvelopeNotJSON, 3, "", "unexpected content after the JSON value")
	}
	return value, nil
}

// object is the members of one JSON object: the raw value of each, and the names in document order. A name is kept
// as its exact sequence of code points (see decodeString).
type object struct {
	values map[string]jsontext.Value
	names  []string
}

// readObject reads the members of an object. It refuses a name that appears twice in this object, and it does not
// look inside the member values: a repeated name in a nested value of an ignored member changes nothing. Names are
// compared after JSON string decoding, so "key_id" and "key_\u0069d" are the same name.
func readObject(value jsontext.Value, path string, rule int) (object, *Error) {
	// The value was validated by singleValue, so a read error here cannot happen; it is still refused.
	broken := malformed(ReasonEnvelopeNotJSON, 3, path, "the file is not valid JSON")
	dec := newDecoder(value)
	if tok, err := dec.ReadToken(); err != nil || tok.Kind() != '{' {
		return object{}, broken
	}
	obj := object{values: map[string]jsontext.Value{}}
	for dec.PeekKind() != '}' {
		rawName, err := dec.ReadValue()
		if err != nil || rawName.Kind() != '"' {
			return object{}, broken
		}
		name := decodeString(rawName)
		rawValue, err := dec.ReadValue()
		if err != nil {
			return object{}, broken
		}
		if _, seen := obj.values[name]; seen {
			return object{}, malformed(ReasonEnvelopeDuplicateMember, rule, path,
				fmt.Sprintf("the member %q appears twice", name))
		}
		obj.values[name] = bytes.Clone(rawValue)
		obj.names = append(obj.names, name)
	}
	return obj, nil
}

// readArray returns the raw elements of an array, and at most one more than the limit of additional_signatures:
// that is enough to refuse the array, and a long array is not copied.
func readArray(value jsontext.Value, path string) ([]jsontext.Value, *Error) {
	broken := malformed(ReasonEnvelopeNotJSON, 3, path, "the file is not valid JSON")
	dec := newDecoder(value)
	if tok, err := dec.ReadToken(); err != nil || tok.Kind() != '[' {
		return nil, broken
	}
	var elements []jsontext.Value
	for dec.PeekKind() != ']' && len(elements) <= MaxAdditionalSignatures {
		element, err := dec.ReadValue()
		if err != nil {
			return nil, broken
		}
		elements = append(elements, bytes.Clone(element))
	}
	return elements, nil
}

// readEntry takes the four string members out of an object. prefix is put before a member name in the error path.
// memberRule is the rule a missing, non-string or empty member breaks, base64Rule the rule a non-canonical
// encoding breaks; for an element of additional_signatures both are rule 7.
func readEntry(obj object, prefix string, memberRule, base64Rule int) (Entry, *Error) {
	var entry Entry
	fields := [...]struct {
		name string
		dst  *string
	}{
		{memberKeyID, &entry.KeyID},
		{memberAlgorithm, &entry.Algorithm},
		{memberPublicKey, &entry.PublicKey},
		{memberSignature, &entry.Signature},
	}
	for _, field := range fields {
		raw, present := obj.values[field.name]
		if !present {
			return Entry{}, malformed(ReasonEnvelopeMemberMissing, memberRule, prefix+field.name, "the member is missing")
		}
		if raw.Kind() != '"' {
			return Entry{}, malformed(ReasonEnvelopeMemberNotString, memberRule, prefix+field.name,
				"the member is not a string")
		}
		text := decodeString(raw)
		// A value is compared as a sequence of code points, with the allowlist and with the registry. An unpaired
		// surrogate cannot be written in UTF-8, and replacing it would make two different values equal.
		if !utf8.ValidString(text) {
			return Entry{}, malformed(ReasonEnvelopeLoneSurrogate, memberRule, prefix+field.name,
				"the string has an escaped surrogate that is not half of a pair")
		}
		*field.dst = text
	}
	if entry.KeyID == "" {
		return Entry{}, malformed(ReasonEnvelopeKeyIDEmpty, memberRule, prefix+memberKeyID, "key_id is empty")
	}
	if !canonicalBase64(entry.PublicKey) {
		return Entry{}, malformed(ReasonEnvelopeBase64NotCanonical, base64Rule, prefix+memberPublicKey,
			"public_key is not canonical base64")
	}
	if !canonicalBase64(entry.Signature) {
		return Entry{}, malformed(ReasonEnvelopeBase64NotCanonical, base64Rule, prefix+memberSignature,
			"signature is not canonical base64")
	}
	return entry, nil
}

// canonicalBase64 reports whether s is canonical base64: the standard alphabet of RFC 4648 §4, padded, with no
// other character. The test is the one the spec gives: decoding and encoding again yields the identical string.
// The comparison is what refuses a line break, which the decoder skips.
func canonicalBase64(s string) bool {
	decoded, err := base64.StdEncoding.Strict().DecodeString(s)
	if err != nil {
		return false
	}
	return base64.StdEncoding.EncodeToString(decoded) == s
}

// decodeString returns the value of a JSON string literal, quotes included in raw, as its exact sequence of code
// points. The result is UTF-8, except that an escaped surrogate that is not half of a pair is kept as its own
// three-byte sequence (the generalised UTF-8 form) instead of being replaced by U+FFFD. Two literals therefore
// give equal results only if they denote the same code points, and utf8.ValidString tells whether a result has
// such a surrogate. raw must be a valid JSON string; on anything else the function returns what it can and never
// panics.
func decodeString(raw []byte) string {
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		raw = raw[1 : len(raw)-1]
	}
	if bytes.IndexByte(raw, '\\') < 0 {
		return string(raw)
	}
	out := make([]byte, 0, len(raw))
	for i := 0; i < len(raw); {
		c := raw[i]
		if c != '\\' || i+1 >= len(raw) {
			out = append(out, c)
			i++
			continue
		}
		i++
		switch raw[i] {
		case 'b':
			out = append(out, '\b')
		case 'f':
			out = append(out, '\f')
		case 'n':
			out = append(out, '\n')
		case 'r':
			out = append(out, '\r')
		case 't':
			out = append(out, '\t')
		case 'u':
			unit, ok := hex4(raw[i+1:])
			if !ok {
				out = append(out, raw[i])
				break
			}
			i += 4
			if isHighSurrogate(unit) && i+2 < len(raw) && raw[i+1] == '\\' && raw[i+2] == 'u' {
				if low, ok := hex4(raw[i+3:]); ok && isLowSurrogate(low) {
					out = utf8.AppendRune(out, 0x10000+(rune(unit)-0xD800)<<10+(rune(low)-0xDC00))
					i += 6
					break
				}
			}
			if isHighSurrogate(unit) || isLowSurrogate(unit) {
				out = append(out, 0xE0|byte(unit>>12), 0x80|byte(unit>>6)&0x3F, 0x80|byte(unit)&0x3F)
				break
			}
			out = utf8.AppendRune(out, rune(unit))
		default:
			// The quotation mark, the reverse solidus and the solidus stand for themselves.
			out = append(out, raw[i])
		}
		i++
	}
	return string(out)
}

func isHighSurrogate(unit uint16) bool { return unit >= 0xD800 && unit <= 0xDBFF }

func isLowSurrogate(unit uint16) bool { return unit >= 0xDC00 && unit <= 0xDFFF }

// hex4 reads four hexadecimal digits.
func hex4(b []byte) (uint16, bool) {
	if len(b) < 4 {
		return 0, false
	}
	var unit uint16
	for _, c := range b[:4] {
		var digit byte
		switch {
		case c >= '0' && c <= '9':
			digit = c - '0'
		case c >= 'a' && c <= 'f':
			digit = c - 'a' + 10
		case c >= 'A' && c <= 'F':
			digit = c - 'A' + 10
		default:
			return 0, false
		}
		unit = unit<<4 | uint16(digit)
	}
	return unit, true
}
