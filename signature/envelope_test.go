package signature

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

// A well-formed EdDSA entry: the key and signature of the upstream vector "eddsa-valid".
const (
	goodKey = "MCowBQYDK2VwAyEA1owoXph9a83snWq/yEKQu8tM8WkD9tgy6qVzFUC1wOM="
	goodSig = "bl78wtBvHqC5JLPwKdmpabbd/NMVaH5GXhkVfNOM4Ua0+8m7xPIxrCGdxLAhwv8MbtCISGnKEcVhZQn5wJXUBA=="
	// A second key and signature, of the upstream vector "additional-container-second-key".
	secondKey = "MCowBQYDK2VwAyEAsdIAtvO2n5W43u/cePmoVK/vYxzPFRVWZO4gKsk07oc="
	secondSig = "qifb+DiusvZgBX2/UMxxhvB6QJnMsbuIF8duPiTT/9tci2LnJ/FSn1AHo+xrVUVzCFbjRMNsgEItpQ41j4aRCw=="
)

// members builds the members of an entry, without the braces.
func members(keyID, algorithm, publicKey, sig string) string {
	return `"key_id":"` + keyID + `","algorithm":"` + algorithm + `","public_key":"` + publicKey + `","signature":"` + sig + `"`
}

var (
	goodMembers   = members("k1", EdDSA, goodKey, goodSig)
	secondElement = "{" + members("k2", EdDSA, secondKey, secondSig) + "}"
	goodEnvelope  = "{" + goodMembers + "}"
)

// parseCase is one input of a strict-parsing test. An empty reason means the envelope is well formed.
type parseCase struct {
	name   string
	input  string
	reason Reason
}

func runParseCases(t *testing.T, rule int, cases []parseCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseEnvelope([]byte(tc.input))
			if tc.reason == "" {
				if err != nil {
					t.Fatalf("well-formed envelope refused: %v", err)
				}
				return
			}
			var perr *Error
			if !errors.As(err, &perr) {
				t.Fatalf("got %v, want the reason %s", err, tc.reason)
			}
			if perr.Reason != tc.reason || perr.Rule != rule {
				t.Fatalf("got %s under rule %d, want %s under rule %d (%v)", perr.Reason, perr.Rule, tc.reason, rule, err)
			}
			// The same input through Verify is a result, never an error or a panic.
			if result := Verify([]byte("manifest"), []byte(tc.input)); result.Verified || result.Reason != tc.reason ||
				result.Rule != rule || len(result.Candidates) != 0 {
				t.Fatalf("Verify = %+v, want not verified with %s", result, tc.reason)
			}
		})
	}
}

// TestStrictRule1SizeLimit: the file is larger than 65,536 bytes.
func TestStrictRule1SizeLimit(t *testing.T) {
	// The padding is JSON whitespace, so each input is well formed apart from its size.
	sized := func(n int) string { return goodEnvelope + strings.Repeat(" ", n-len(goodEnvelope)) }
	runParseCases(t, 1, []parseCase{
		{"exactly the limit", sized(MaxEnvelopeSize), ""},
		{"one byte over", sized(MaxEnvelopeSize + 1), ReasonEnvelopeTooLarge},
		{"far over", sized(4 * MaxEnvelopeSize), ReasonEnvelopeTooLarge},
		// The size is checked first: an oversized file is not parsed at all.
		{"over and not JSON", strings.Repeat("x", MaxEnvelopeSize+1), ReasonEnvelopeTooLarge},
	})
}

// TestStrictRule2UTF8: the file is not valid UTF-8, or starts with a byte order mark.
func TestStrictRule2UTF8(t *testing.T) {
	runParseCases(t, 2, []parseCase{
		{"byte order mark", "\xEF\xBB\xBF" + goodEnvelope, ReasonEnvelopeBOM},
		{"byte order mark only", "\xEF\xBB\xBF", ReasonEnvelopeBOM},
		{"lone 0xFF in an ignored member", "{" + goodMembers + `,"x":"` + "\xFF" + `"}`, ReasonEnvelopeNotUTF8},
		{"truncated sequence in key_id", "{" + members("k\xC3", EdDSA, goodKey, goodSig) + "}", ReasonEnvelopeNotUTF8},
		{"overlong encoding", "{" + goodMembers + `,"x":"` + "\xC0\xAF" + `"}`, ReasonEnvelopeNotUTF8},
		{"encoded surrogate", "{" + goodMembers + `,"x":"` + "\xED\xA0\x80" + `"}`, ReasonEnvelopeNotUTF8},
		{"UTF-16 with byte order mark", "\xFF\xFE{\x00}\x00", ReasonEnvelopeNotUTF8},
		{"invalid byte after the value", goodEnvelope + "\xFF", ReasonEnvelopeNotUTF8},
		{"non-ASCII text is fine", "{" + members("nøkkel-鍵-🔑", EdDSA, goodKey, goodSig) + "}", ""},
	})
}

// TestStrictRule3OneJSONValue: the content is not exactly one JSON value with only JSON whitespace around it.
func TestStrictRule3OneJSONValue(t *testing.T) {
	runParseCases(t, 3, []parseCase{
		{"surrounded by JSON whitespace", " \t\r\n" + goodEnvelope + " \t\r\n", ""},
		{"whitespace inside", "{ \"key_id\" : \"k1\" ,\n\"algorithm\":\"EdDSA\",\"public_key\":\"" + goodKey +
			"\",\r\n\t\"signature\":\"" + goodSig + "\" }", ""},
		{"empty file", "", ReasonEnvelopeNotJSON},
		{"whitespace only", " \n\t ", ReasonEnvelopeNotJSON},
		{"content after the value", goodEnvelope + "\ntrailing garbage\n", ReasonEnvelopeNotJSON},
		{"second value", goodEnvelope + goodEnvelope, ReasonEnvelopeNotJSON},
		{"second value after a space", goodEnvelope + " {}", ReasonEnvelopeNotJSON},
		{"null after the value", goodEnvelope + "null", ReasonEnvelopeNotJSON},
		{"line comment", "// signed\n" + goodEnvelope, ReasonEnvelopeNotJSON},
		{"block comment", "/* signed */" + goodEnvelope, ReasonEnvelopeNotJSON},
		{"comment after the value", goodEnvelope + " // signed", ReasonEnvelopeNotJSON},
		{"YAML block syntax", "key_id: k1\nalgorithm: EdDSA\npublic_key: \"" + goodKey + "\"\nsignature: \"" + goodSig + "\"\n",
			ReasonEnvelopeNotJSON},
		{"YAML flow syntax with bare words", "{key_id: k1, algorithm: EdDSA}", ReasonEnvelopeNotJSON},
		{"YAML document marker", "---\n" + goodEnvelope, ReasonEnvelopeNotJSON},
		{"single quotes", strings.ReplaceAll(goodEnvelope, `"`, `'`), ReasonEnvelopeNotJSON},
		{"trailing comma", "{" + goodMembers + ",}", ReasonEnvelopeNotJSON},
		{"unclosed object", "{" + goodMembers, ReasonEnvelopeNotJSON},
		{"form feed is not JSON whitespace", "\f" + goodEnvelope, ReasonEnvelopeNotJSON},
		{"no-break space is not JSON whitespace", "\u00A0" + goodEnvelope, ReasonEnvelopeNotJSON},
		{"NUL after the value", goodEnvelope + "\x00", ReasonEnvelopeNotJSON},
		{"raw base64 profile", goodSig + "\n", ReasonEnvelopeNotJSON},
		{"JWS compact serialization", "eyJhbGciOiJFZERTQSJ9.." + strings.TrimRight(goodSig, "="), ReasonEnvelopeNotJSON},
		{"raw control character in a string", "{" + goodMembers + ",\"x\":\"a\tb\"}", ReasonEnvelopeNotJSON},
		{"invalid escape", "{" + goodMembers + `,"x":"\x41"}`, ReasonEnvelopeNotJSON},
		{"number with a leading zero", "{" + goodMembers + `,"x":01}`, ReasonEnvelopeNotJSON},
		{"NaN", "{" + goodMembers + `,"x":NaN}`, ReasonEnvelopeNotJSON},
		// A syntax error wins over every later rule, wherever it is in the file.
		{"duplicate member, then a syntax error", "{" + goodMembers + `,"key_id":"k1",}`, ReasonEnvelopeNotJSON},
		{"null, then garbage", "null garbage", ReasonEnvelopeNotJSON},
		{"nesting deeper than the JSON reader allows",
			"{" + goodMembers + `,"x":` + strings.Repeat("[", 20000) + strings.Repeat("]", 20000) + "}", ReasonEnvelopeNotJSON},
	})
}

// TestStrictRule4ObjectWithUniqueNames: the value is not an object, or the object has two members with the same
// name.
func TestStrictRule4ObjectWithUniqueNames(t *testing.T) {
	runParseCases(t, 4, []parseCase{
		{"null", "null", ReasonEnvelopeNotObject},
		{"array", "[]", ReasonEnvelopeNotObject},
		{"array of an envelope", "[" + goodEnvelope + "]", ReasonEnvelopeNotObject},
		{"string", `"` + goodSig + `"`, ReasonEnvelopeNotObject},
		{"number", "7", ReasonEnvelopeNotObject},
		{"true", "true", ReasonEnvelopeNotObject},
		{"algorithm twice, the last one valid", `{"key_id":"k1","algorithm":"none","algorithm":"EdDSA","public_key":"` +
			goodKey + `","signature":"` + goodSig + `"}`, ReasonEnvelopeDuplicateMember},
		{"signature twice with the same value", "{" + goodMembers + `,"signature":"` + goodSig + `"}`,
			ReasonEnvelopeDuplicateMember},
		{"key_id twice", "{" + goodMembers + `,"key_id":"k1"}`, ReasonEnvelopeDuplicateMember},
		{"additional_signatures twice", "{" + goodMembers + `,"additional_signatures":[],"additional_signatures":[]}`,
			ReasonEnvelopeDuplicateMember},
		{"ignored member twice", "{" + goodMembers + `,"x":1,"x":2}`, ReasonEnvelopeDuplicateMember},
		{"empty name twice", "{" + goodMembers + `,"":1,"":2}`, ReasonEnvelopeDuplicateMember},
		// Names are compared after JSON string decoding.
		{"same name through an escape", "{" + goodMembers + `,"key_\u0069d":"k1"}`, ReasonEnvelopeDuplicateMember},
		{"same name through a surrogate pair", "{" + goodMembers + `,"🔑":1,"\ud83d\udd11":2}`, ReasonEnvelopeDuplicateMember},
		{"same unpaired surrogate twice", "{" + goodMembers + `,"\ud800":1,"\uD800":2}`, ReasonEnvelopeDuplicateMember},
		// Not duplicates: names differ in case, in normalisation form, or in which surrogate they hold.
		{"names differing in case", "{" + goodMembers + `,"Key_ID":"other","KEY_ID":"other"}`, ""},
		{"names differing in normalisation", "{" + goodMembers + `,"\u00e9":1,"e\u0301":2}`, ""},
		{"two different unpaired surrogates", "{" + goodMembers + `,"\ud800":1,"\ud801":2}`, ""},
		{"unpaired surrogate and the replacement character", "{" + goodMembers + `,"\ud800":1,"\ufffd":2}`, ""},
		// The rule is about the envelope object. A member the verifier ignores must not change the result,
		// whatever is inside it.
		{"repeated name inside an ignored member", "{" + goodMembers + `,"x":{"a":1,"a":2}}`, ""},
		{"repeated name deep inside an ignored member", "{" + goodMembers + `,"x":[{"y":{"key_id":1,"key_id":2}}]}`, ""},
	})
}

// TestStrictRule5RequiredMembers: key_id, algorithm, public_key or signature is absent or is not a string, or key_id
// is empty.
func TestStrictRule5RequiredMembers(t *testing.T) {
	without := func(name string) string {
		parts := map[string]string{
			"key_id": `"key_id":"k1"`, "algorithm": `"algorithm":"EdDSA"`,
			"public_key": `"public_key":"` + goodKey + `"`, "signature": `"signature":"` + goodSig + `"`,
		}
		var kept []string
		for _, n := range []string{"key_id", "algorithm", "public_key", "signature"} {
			if n != name {
				kept = append(kept, parts[n])
			}
		}
		return "{" + strings.Join(kept, ",") + "}"
	}
	with := func(name, value string) string {
		return strings.TrimSuffix(without(name), "}") + `,"` + name + `":` + value + "}"
	}
	cases := []parseCase{
		{"empty object", "{}", ReasonEnvelopeMemberMissing},
		{"key_id is empty", with("key_id", `""`), ReasonEnvelopeKeyIDEmpty},
		// Only the empty string is refused. A key id of white space is a non-empty string; it matches an allowlist
		// entry only if that entry has the same white space.
		{"key_id is one space", with("key_id", `" "`), ""},
		{"key_id is an escaped NUL", with("key_id", `"\u0000"`), ""},
		// An unregistered algorithm is a well-formed envelope. Verify fails it; the parser does not.
		{"algorithm is not registered", with("algorithm", `"FOOBAR"`), ""},
		{"algorithm is empty", with("algorithm", `""`), ""},
		// A name of the wrong case is a different, ignored member, so the required one is absent.
		{"Key_ID instead of key_id", strings.Replace(goodEnvelope, `"key_id"`, `"Key_ID"`, 1), ReasonEnvelopeMemberMissing},
		// A string that is not a sequence of Unicode scalar values cannot be compared as one.
		{"unpaired high surrogate in key_id", with("key_id", `"k\ud800"`), ReasonEnvelopeLoneSurrogate},
		{"unpaired low surrogate in key_id", with("key_id", `"\udc00k"`), ReasonEnvelopeLoneSurrogate},
		{"reversed pair in key_id", with("key_id", `"\udc00\ud800"`), ReasonEnvelopeLoneSurrogate},
		{"unpaired surrogate in algorithm", with("algorithm", `"EdDSA\ud800"`), ReasonEnvelopeLoneSurrogate},
		{"surrogate pair in key_id", with("key_id", `"\ud83d\udd11"`), ""},
		{"unpaired surrogate in an ignored member", "{" + goodMembers + `,"x":"\ud800","y":["\udfff"]}`, ""},
	}
	for _, name := range []string{"key_id", "algorithm", "public_key", "signature"} {
		cases = append(cases, parseCase{name + " is absent", without(name), ReasonEnvelopeMemberMissing})
		for _, value := range []string{"null", "7", "true", "[]", "{}", `["EdDSA"]`, `{"value":"EdDSA"}`} {
			cases = append(cases, parseCase{name + " is " + value, with(name, value), ReasonEnvelopeMemberNotString})
		}
	}
	runParseCases(t, 5, cases)
}

// TestStrictRule6CanonicalBase64: public_key or signature is not canonical base64.
func TestStrictRule6CanonicalBase64(t *testing.T) {
	urlSafe := strings.NewReplacer("+", "-", "/", "_").Replace(goodSig)
	// "QQ==" is the canonical encoding of one byte. "QR==" decodes to the same byte in a lenient decoder: its
	// unused bits are not zero.
	variants := []struct {
		name, value string
		canonical   bool
	}{
		{"canonical", goodSig, true},
		{"empty", "", true},
		{"one byte", "QQ==", true},
		{"newline inside", goodSig[:40] + `\n` + goodSig[40:], false},
		{"carriage return and newline inside", goodSig[:40] + `\r\n` + goodSig[40:], false},
		{"newline at the end", goodSig + `\n`, false},
		{"space inside", goodSig[:40] + " " + goodSig[40:], false},
		{"leading space", " " + goodSig, false},
		{"URL-safe alphabet", urlSafe, false},
		{"URL-safe alphabet without padding", strings.TrimRight(urlSafe, "="), false},
		{"padding removed", strings.TrimRight(goodSig, "="), false},
		{"extra padding", goodSig + "=", false},
		{"four padding characters", "====", false},
		{"characters after the padding", goodSig + "!!", false},
		{"non-alphabet character", "!" + goodSig[1:], false},
		{"unused bits not zero", "QR==", false},
		{"hex instead of base64", "6e5efcc2d06f1ea0b924b3f029d9a969b", false},
		{"PEM armour", "-----BEGIN PUBLIC KEY-----" + goodKey + "-----END PUBLIC KEY-----", false},
	}
	var cases []parseCase
	for _, v := range variants {
		reason := ReasonEnvelopeBase64NotCanonical
		if v.canonical {
			reason = ""
		}
		cases = append(cases,
			parseCase{"signature: " + v.name, "{" + members("k1", EdDSA, goodKey, v.value) + "}", reason},
			parseCase{"public_key: " + v.name, "{" + members("k1", EdDSA, v.value, goodSig) + "}", reason})
	}
	runParseCases(t, 6, cases)
}

// TestStrictRule7AdditionalSignatures: additional_signatures is present and breaks a shape rule.
func TestStrictRule7AdditionalSignatures(t *testing.T) {
	withAdditional := func(value string) string { return "{" + goodMembers + `,"additional_signatures":` + value + "}" }
	element := func(m string) string { return withAdditional("[{" + m + "}]") }
	repeat := func(n int) string {
		elements := make([]string, n)
		for i := range elements {
			elements[i] = secondElement
		}
		return "[" + strings.Join(elements, ",") + "]"
	}
	hybridTop := "{" + members("k1", MLDSA65Ed25519, goodKey, goodSig)
	runParseCases(t, 7, []parseCase{
		{"one element", withAdditional(repeat(1)), ""},
		{"four elements", withAdditional(repeat(4)), ""},
		{"empty array", withAdditional("[]"), ""},
		// An element may name an algorithm that is not registered: the shape rules do not depend on the algorithm.
		{"element with an unregistered algorithm", element(members("k2", "FOOBAR", secondKey, secondSig)), ""},
		{"element with the hybrid algorithm", element(members("k2", MLDSA65Ed25519, secondKey, secondSig)), ""},

		{"top-level algorithm is not registered", "{" + members("k1", "FOOBAR", goodKey, goodSig) +
			`,"additional_signatures":` + repeat(1) + "}", ReasonEnvelopeAdditionalTopLevel},
		{"top-level algorithm is the hybrid", hybridTop + `,"additional_signatures":` + repeat(1) + "}",
			ReasonEnvelopeAdditionalTopLevel},
		// An empty array is the same as an absent member, also where a non-empty one is not allowed.
		{"top-level algorithm is the hybrid, empty array", hybridTop + `,"additional_signatures":[]}`, ""},
		{"top-level algorithm is not registered, empty array", "{" + members("k1", "eddsa", goodKey, goodSig) +
			`,"additional_signatures":[ ]}`, ""},
		{"top-level algorithm is the hybrid, value is not an array", hybridTop + `,"additional_signatures":null}`,
			ReasonEnvelopeAdditionalTopLevel},
		{"top-level algorithm is the hybrid, empty object", hybridTop + `,"additional_signatures":{}}`,
			ReasonEnvelopeAdditionalTopLevel},
		{"top-level algorithm is the hybrid, six elements", hybridTop + `,"additional_signatures":` + repeat(6) + "}",
			ReasonEnvelopeAdditionalTopLevel},

		{"value is a string", withAdditional(`"oops"`), ReasonEnvelopeAdditionalNotArray},
		{"value is null", withAdditional("null"), ReasonEnvelopeAdditionalNotArray},
		{"value is an object", withAdditional(secondElement), ReasonEnvelopeAdditionalNotArray},
		{"value is a number", withAdditional("4"), ReasonEnvelopeAdditionalNotArray},

		{"five elements", withAdditional(repeat(5)), ReasonEnvelopeAdditionalTooMany},
		{"six elements", withAdditional(repeat(6)), ReasonEnvelopeAdditionalTooMany},
		{"five elements, the fifth malformed", withAdditional("[" + strings.Repeat(secondElement+",", 4) + "7]"),
			ReasonEnvelopeAdditionalTooMany},
		{"a thousand elements", withAdditional("[" + strings.Repeat("0,", 999) + "0]"), ReasonEnvelopeAdditionalTooMany},

		{"element is a string", withAdditional(`["x"]`), ReasonEnvelopeAdditionalNotObject},
		{"element is null", withAdditional("[null]"), ReasonEnvelopeAdditionalNotObject},
		{"element is an array", withAdditional("[[" + secondElement + "]]"), ReasonEnvelopeAdditionalNotObject},
		{"second element is a number", withAdditional("[" + secondElement + ",1]"), ReasonEnvelopeAdditionalNotObject},

		{"nested additional_signatures", element(members("k2", EdDSA, secondKey, secondSig) + `,"additional_signatures":[]`),
			ReasonEnvelopeAdditionalUnknownMember},
		{"unknown member", element(members("k2", EdDSA, secondKey, secondSig) + `,"note":"x"`),
			ReasonEnvelopeAdditionalUnknownMember},
		{"unknown member and a missing one", element(`"key_id":"k2","note":"x"`), ReasonEnvelopeAdditionalUnknownMember},

		{"empty element", element(""), ReasonEnvelopeMemberMissing},
		{"signature is absent", element(`"key_id":"k2","algorithm":"EdDSA","public_key":"` + secondKey + `"`),
			ReasonEnvelopeMemberMissing},
		{"key_id is absent", element(`"algorithm":"EdDSA","public_key":"` + secondKey + `","signature":"` + secondSig + `"`),
			ReasonEnvelopeMemberMissing},
		{"algorithm is a number", element(`"key_id":"k2","algorithm":7,"public_key":"` + secondKey + `","signature":"` +
			secondSig + `"`), ReasonEnvelopeMemberNotString},
		{"signature is null", element(`"key_id":"k2","algorithm":"EdDSA","public_key":"` + secondKey + `","signature":null`),
			ReasonEnvelopeMemberNotString},

		{"member twice", element(members("k2", EdDSA, secondKey, secondSig) + `,"key_id":"k2"`), ReasonEnvelopeDuplicateMember},
		{"member twice through an escape", element(members("k2", EdDSA, secondKey, secondSig) + `,"signatur\u0065":"` +
			secondSig + `"`), ReasonEnvelopeDuplicateMember},
		{"empty key_id", element(members("", EdDSA, secondKey, secondSig)), ReasonEnvelopeKeyIDEmpty},
		{"unpaired surrogate in key_id", element(members(`\ud800`, EdDSA, secondKey, secondSig)), ReasonEnvelopeLoneSurrogate},
		{"public_key with a newline", element(members("k2", EdDSA, secondKey[:20]+`\n`+secondKey[20:], secondSig)),
			ReasonEnvelopeBase64NotCanonical},
		{"signature without padding", element(members("k2", EdDSA, secondKey, strings.TrimRight(secondSig, "="))),
			ReasonEnvelopeBase64NotCanonical},
	})
}

// TestUnknownTopLevelMembersAreIgnored: any other top-level member, whatever its JSON type, changes nothing.
func TestUnknownTopLevelMembersAreIgnored(t *testing.T) {
	want, err := ParseEnvelope([]byte(goodEnvelope))
	if err != nil {
		t.Fatal(err)
	}
	for _, extra := range []string{
		`"x":null`, `"x":true`, `"x":-1.5e300`, `"x":"text"`, `"x":[]`, `"x":{}`,
		`"x":{"key_id":"other","algorithm":"none","nested":[1,[2,[3,{"a":null}]]]}`,
		`"protected":"eyJhbGciOiJFZERTQSJ9","header":{"kid":"k"}`,
		`"signatures":[{"protected":"e30","signature":"AA"}]`,
		`"":""`, `"KEY_ID":"K","Algorithm":"none"`, `"key_id ":"k9"`, `"x":1e999999`,
		`"x":` + strings.Repeat("[", 1000) + strings.Repeat("]", 1000),
	} {
		for _, input := range []string{"{" + goodMembers + "," + extra + "}", "{" + extra + "," + goodMembers + "}"} {
			got, err := ParseEnvelope([]byte(input))
			if err != nil {
				t.Errorf("%s: %v", extra, err)
				continue
			}
			if got.Entry != want.Entry || len(got.Additional) != 0 {
				t.Errorf("%s: the member changed the result: %+v", extra, got)
			}
		}
	}
}

// TestParsedValuesAreExact: member values are taken as written after JSON string decoding, in any member order,
// with no trimming, no normalisation and no case folding.
func TestParsedValuesAreExact(t *testing.T) {
	input := `{"signature":"` + goodSig + `","additional_signatures":[{"signature":"` + secondSig +
		`","public_key":"` + strings.ReplaceAll(secondKey, "/", `\/`) + `","algorithm":"X","key_id":" k\u00e9\ud83d\udd11\t"}],` +
		`"public_key":"` + goodKey + `","algorithm":"EdDSA","key_id":"Caf\u00e9\u0301 \"A\"\\"}`
	env, err := ParseEnvelope([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	want := Envelope{
		Entry:      Entry{KeyID: "Café\u0301 \"A\"\\", Algorithm: EdDSA, PublicKey: goodKey, Signature: goodSig},
		Additional: []Entry{{KeyID: " ké🔑\t", Algorithm: "X", PublicKey: secondKey, Signature: secondSig}},
	}
	if env.Entry != want.Entry || len(env.Additional) != 1 || env.Additional[0] != want.Additional[0] {
		t.Fatalf("got  %+v\nwant %+v", env, want)
	}
	entries := env.Entries()
	if len(entries) != 2 || entries[0] != want.Entry || entries[1] != want.Additional[0] {
		t.Fatalf("Entries() = %+v", entries)
	}
}

// TestEmptyAdditionalEqualsAbsent: an empty array is the same as an absent member, under any top-level algorithm
// (RFC-0032 §6.2, last sentence).
func TestEmptyAdditionalEqualsAbsent(t *testing.T) {
	for _, algorithm := range []string{EdDSA, MLDSA65Ed25519, "FOOBAR"} {
		m := members("k1", algorithm, goodKey, goodSig)
		absent, err1 := ParseEnvelope([]byte("{" + m + "}"))
		empty, err2 := ParseEnvelope([]byte("{" + m + `,"additional_signatures":[]}`))
		if err1 != nil || err2 != nil {
			t.Fatal(algorithm, err1, err2)
		}
		if absent.Entry != empty.Entry || len(absent.Additional) != 0 || len(empty.Additional) != 0 {
			t.Fatalf("%s: absent %+v, empty %+v", algorithm, absent, empty)
		}
		message := []byte("manifest")
		withAbsent, withEmpty := VerifyEnvelope(message, absent), VerifyEnvelope(message, empty)
		if withAbsent.Reason != withEmpty.Reason || len(withAbsent.Candidates) != 1 || len(withEmpty.Candidates) != 1 ||
			withAbsent.Candidates[0] != withEmpty.Candidates[0] {
			t.Fatalf("%s: the results differ: %+v and %+v", algorithm, withAbsent, withEmpty)
		}
	}
}

// TestDecodeString checks the string decoder against every escape, and that it keeps apart what a decoder that
// replaces unpaired surrogates would merge.
func TestDecodeString(t *testing.T) {
	cases := []struct {
		raw, want string
	}{
		{`""`, ""},
		{`"plain"`, "plain"},
		{`"\"\\\/\b\f\n\r\t"`, "\"\\/\b\f\n\r\t"},
		{`"\u0041\u00e9\u20AC"`, "Aé€"},
		{`"\u0000"`, "\x00"},
		{`"\ud83d\udd11"`, "🔑"},
		{`"\uD83D\uDD11x"`, "🔑x"},
		{`"\ud800"`, "\xED\xA0\x80"},
		{`"\udfff"`, "\xED\xBF\xBF"},
		{`"\ud800x"`, "\xED\xA0\x80x"},
		{`"\ud800\u0041"`, "\xED\xA0\x80A"},
		{`"\ud800\ud800\udc00"`, "\xED\xA0\x80\U00010000"},
		{`"\udc00\ud800"`, "\xED\xB0\x80\xED\xA0\x80"},
		{`"\ufffd"`, "\uFFFD"},
		{`"é🔑"`, "é🔑"},
	}
	for _, tc := range cases {
		if got := decodeString([]byte(tc.raw)); got != tc.want {
			t.Errorf("decodeString(%s) = %q, want %q", tc.raw, got, tc.want)
		}
	}
	// Input that is not a JSON string must not panic.
	for _, raw := range []string{"", `"`, `\`, `"\`, `"\"`, `"\u"`, `"\u12"`, `"\ud800\u"`, `"\ud800\udc0"`, `"\uzzzz"`, "x"} {
		_ = decodeString([]byte(raw))
	}
	if utf8.ValidString(decodeString([]byte(`"\ud800"`))) {
		t.Error("an unpaired surrogate must leave the result invalid UTF-8, so that it can be detected")
	}
}

// envelopeVectorReasons names, for every upstream envelope vector, the reason this package gives. An empty reason
// is a well-formed envelope. The map is checked both ways against the file, so a vector upstream adds or renames
// fails the test.
var envelopeVectorReasons = map[string]Reason{
	"valid-baseline":                                      "",
	"malformed-duplicate-member":                          ReasonEnvelopeDuplicateMember,
	"malformed-bom":                                       ReasonEnvelopeBOM,
	"malformed-not-utf8":                                  ReasonEnvelopeNotUTF8,
	"malformed-yaml-syntax":                               ReasonEnvelopeNotJSON,
	"malformed-trailing-content":                          ReasonEnvelopeNotJSON,
	"malformed-empty-file":                                ReasonEnvelopeNotJSON,
	"malformed-null-value":                                ReasonEnvelopeNotObject,
	"malformed-array-value":                               ReasonEnvelopeNotObject,
	"malformed-absent-key-id":                             ReasonEnvelopeMemberMissing,
	"malformed-empty-key-id":                              ReasonEnvelopeKeyIDEmpty,
	"malformed-non-string-algorithm":                      ReasonEnvelopeMemberNotString,
	"malformed-base64-newline":                            ReasonEnvelopeBase64NotCanonical,
	"malformed-base64-urlsafe":                            ReasonEnvelopeBase64NotCanonical,
	"malformed-base64-trailing-chars":                     ReasonEnvelopeBase64NotCanonical,
	"malformed-oversize":                                  ReasonEnvelopeTooLarge,
	"malformed-raw-base64-profile":                        ReasonEnvelopeNotJSON,
	"valid-additional-signatures-clean":                   "",
	"malformed-additional-signatures-under-non-eddsa-top": ReasonEnvelopeAdditionalTopLevel,
	"malformed-additional-signatures-not-array":           ReasonEnvelopeAdditionalNotArray,
	"malformed-additional-signatures-too-many":            ReasonEnvelopeAdditionalTooMany,
	"malformed-additional-signatures-nested":              ReasonEnvelopeAdditionalUnknownMember,
	"malformed-additional-signatures-unknown-member":      ReasonEnvelopeAdditionalUnknownMember,
	"malformed-additional-signatures-missing-member":      ReasonEnvelopeMemberMissing,
	"malformed-additional-signatures-empty-key-id":        ReasonEnvelopeKeyIDEmpty,
}

// envelopeVector is one case of an envelope vector file: the bytes of a .sig file and the parse-time result.
type envelopeVector struct {
	Name          string  `json:"name"`
	Expect        string  `json:"expect"`
	Rule          *string `json:"rule"`
	Note          string  `json:"note"`
	SigFileBase64 string  `json:"sig_file_base64"`
}

// bytes returns the file content of the vector.
func (v envelopeVector) bytes(t testing.TB) []byte {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(v.SigFileBase64)
	if err != nil {
		t.Fatalf("%s: sig_file_base64 does not decode: %v", v.Name, err)
	}
	return raw
}

// checkEnvelopeVector runs one envelope vector and reports whether the result is the expected one: well formed, or
// malformed with wantReason, from ParseEnvelope and from Verify alike.
func checkEnvelopeVector(t *testing.T, v envelopeVector, wantReason Reason) bool {
	t.Helper()
	raw := v.bytes(t)
	_, err := ParseEnvelope(raw)
	var reason Reason
	var perr *Error
	if errors.As(err, &perr) {
		reason = perr.Reason
	} else if err != nil {
		t.Errorf("%s: the error is not an *Error: %v", v.Name, err)
		return false
	}
	wellFormed := err == nil
	switch v.Expect {
	case "valid":
		if !wellFormed {
			t.Errorf("%s: expected valid, got %v", v.Name, err)
			return false
		}
	case "malformed":
		if wellFormed {
			t.Errorf("%s: expected malformed, the envelope parsed", v.Name)
			return false
		}
		// "malformed" means the tier is failed without raising: Verify must say so too.
		if result := Verify([]byte("any manifest"), raw); result.Verified || result.Reason != reason {
			t.Errorf("%s: Verify = %+v", v.Name, result)
			return false
		}
	default:
		t.Errorf("%s: unknown expectation %q", v.Name, v.Expect)
		return false
	}
	if reason != wantReason {
		t.Errorf("%s: reason %q, want %q", v.Name, reason, wantReason)
		return false
	}
	return true
}

// TestConformanceEnvelopeVectors runs every upstream strict-parsing vector: 25 of 25.
func TestConformanceEnvelopeVectors(t *testing.T) {
	var file struct {
		SchemaNote string           `json:"$schema_note"`
		Generated  string           `json:"generated"`
		RFC        string           `json:"rfc"`
		Vectors    []envelopeVector `json:"vectors"`
	}
	readJSON(t, upstream+"/vectors/envelope/strict-parsing.json", &file)
	const total = 25
	passed, valid := 0, 0
	seen := map[string]bool{}
	for _, v := range file.Vectors {
		seen[v.Name] = true
		wantReason, known := envelopeVectorReasons[v.Name]
		if !known {
			t.Errorf("%s: the vector is not in envelopeVectorReasons", v.Name)
			continue
		}
		if v.Expect == "valid" {
			valid++
		}
		if checkEnvelopeVector(t, v, wantReason) {
			passed++
		}
	}
	for name := range envelopeVectorReasons {
		if !seen[name] {
			t.Errorf("%s is in envelopeVectorReasons and not in the vector file", name)
		}
	}
	t.Logf("envelope vectors: %d of %d passed (%d valid, %d malformed)", passed, len(file.Vectors), valid, len(file.Vectors)-valid)
	if len(file.Vectors) != total || passed != total {
		t.Fatalf("envelope vectors: %d of %d passed, want %d of %d", passed, len(file.Vectors), total, total)
	}
}
