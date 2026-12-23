package signature

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

// canonicalBase64Pattern is canonical base64 written as a grammar: groups of four alphabet characters, then at most
// one padded group whose last character leaves the unused bits zero. It is an oracle for canonicalBase64 that does
// not share its code.
var canonicalBase64Pattern = regexp.MustCompile(`^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}[AEIMQUYcgkosw048]=|[A-Za-z0-9+/][AQgw]==)?$`)

// TestCanonicalBase64AgainstGrammar compares the decode-and-encode test with the grammar on every string of up to
// four characters over a small alphabet that has every kind of character, and on every encoding of short inputs.
func TestCanonicalBase64AgainstGrammar(t *testing.T) {
	alphabet := []byte("AQRg/+=-_\n !")
	var walk func(prefix []byte, depth int)
	walk = func(prefix []byte, depth int) {
		s := string(prefix)
		if got, want := canonicalBase64(s), canonicalBase64Pattern.MatchString(s); got != want {
			t.Errorf("canonicalBase64(%q) = %v, the grammar says %v", s, got, want)
		}
		if depth == 4 {
			return
		}
		for _, c := range alphabet {
			walk(append(append([]byte{}, prefix...), c), depth+1)
		}
	}
	walk(nil, 0)
	for n := 0; n < 70; n++ {
		b := bytes.Repeat([]byte{0xA5, 0x3C, 0xFF}, n)[:n]
		if s := base64.StdEncoding.EncodeToString(b); !canonicalBase64(s) || !canonicalBase64Pattern.MatchString(s) {
			t.Errorf("the encoding of %d bytes is not canonical: %q", n, s)
		}
	}
}

var fuzzManifest = []byte("kcp_version: \"0.34\"\nproject: fuzz\n")

// checkEntry holds a parsed entry to the rules, with checks that do not share code with the parser.
func checkEntry(t *testing.T, entry Entry, raw map[string]json.RawMessage) {
	t.Helper()
	for name, got := range map[string]string{"key_id": entry.KeyID, "algorithm": entry.Algorithm,
		"public_key": entry.PublicKey, "signature": entry.Signature} {
		var want string
		if err := json.Unmarshal(raw[name], &want); err != nil {
			t.Fatalf("%s: encoding/json does not read a string: %v", name, err)
		}
		if got != want {
			t.Fatalf("%s: parsed %q, encoding/json reads %q", name, got, want)
		}
		if !utf8.ValidString(got) {
			t.Fatalf("%s is not valid UTF-8: %q", name, got)
		}
	}
	if entry.KeyID == "" {
		t.Fatal("an empty key_id was accepted")
	}
	if !canonicalBase64Pattern.MatchString(entry.PublicKey) || !canonicalBase64Pattern.MatchString(entry.Signature) {
		t.Fatalf("base64 that is not canonical was accepted: %q %q", entry.PublicKey, entry.Signature)
	}
}

// FuzzParseEnvelope feeds arbitrary bytes to the parser and the verifier. Neither may panic. A refusal must carry a
// reason and a rule. An accepted envelope must satisfy every strict rule, checked here by other means than the
// parser's: encoding/json reads the same values, and a grammar checks the base64.
func FuzzParseEnvelope(f *testing.F) {
	var file struct {
		Vectors []struct {
			SigFileBase64 string `json:"sig_file_base64"`
		} `json:"vectors"`
	}
	data := readFile(f, upstream+"/vectors/envelope/strict-parsing.json")
	if err := json.Unmarshal(data, &file); err != nil {
		f.Fatal(err)
	}
	for _, v := range file.Vectors {
		raw, err := base64.StdEncoding.DecodeString(v.SigFileBase64)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(raw)
	}
	f.Add(readFile(f, "testdata/upstream-resigned/knowledge.yaml.sig"))
	for _, seed := range []string{
		goodEnvelope,
		"{" + goodMembers + `,"additional_signatures":[` + secondElement + "," + secondElement + "]}",
		"{" + goodMembers + `,"additional_signatures":[],"x":{"a":1,"a":2},"y":"\ud800"}`,
		"{" + members(`k\u00e9\ud83d\udd11`, "FOOBAR", "", "QQ==") + "}",
		"{" + goodMembers + `,"key_\u0069d":"k"}`,
		`{"key_id":"\ud800","algorithm":7,"public_key":null,"signature":[]}`,
		" \n{\"a\":[1,2.5e-3,true,false,null,{\"b\":\"\\\"\\\\\\/\\b\\f\\n\\r\\t\"}]}\t",
	} {
		f.Add([]byte(seed))
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		env, err := ParseEnvelope(data)
		result := Verify(fuzzManifest, data)
		if again := Verify(fuzzManifest, data); !reflect.DeepEqual(result, again) {
			t.Fatalf("Verify is not deterministic:\n%+v\n%+v", result, again)
		}
		if err != nil {
			var perr *Error
			if !errors.As(err, &perr) || perr.Reason == "" || perr.Rule < 1 || perr.Rule > 7 {
				t.Fatalf("a refusal without a reason or a rule: %#v", err)
			}
			if result.Verified || result.Reason != perr.Reason || result.Rule != perr.Rule || len(result.Candidates) != 0 {
				t.Fatalf("ParseEnvelope refuses with %s, Verify gives %+v", perr.Reason, result)
			}
			if !reflect.DeepEqual(env, Envelope{}) {
				t.Fatal("an envelope was returned with an error")
			}
			return
		}

		// Rules 1 to 4.
		if len(data) > MaxEnvelopeSize || !utf8.Valid(data) || bytes.HasPrefix(data, []byte("\xEF\xBB\xBF")) {
			t.Fatal("an envelope that is too large, not UTF-8 or has a byte order mark was accepted")
		}
		if !json.Valid(data) {
			t.Fatal("an envelope that encoding/json does not accept was accepted")
		}
		var top map[string]json.RawMessage
		if err := json.Unmarshal(data, &top); err != nil || top == nil {
			t.Fatalf("encoding/json does not read an object: %v", err)
		}
		// Rules 5 and 6.
		checkEntry(t, env.Entry, top)
		// Rule 7.
		rawAdditional, present := top["additional_signatures"]
		if !present {
			if len(env.Additional) != 0 {
				t.Fatal("additional signatures came from nowhere")
			}
		} else {
			var elements []map[string]json.RawMessage
			if err := json.Unmarshal(rawAdditional, &elements); err != nil {
				t.Fatalf("additional_signatures is not an array of objects: %v", err)
			}
			if (len(elements) > 0 && env.Algorithm != EdDSA) || len(elements) > MaxAdditionalSignatures ||
				len(elements) != len(env.Additional) {
				t.Fatalf("additional_signatures breaks a shape rule: top-level %q, %d elements, %d parsed",
					env.Algorithm, len(elements), len(env.Additional))
			}
			for i, element := range elements {
				if element == nil || len(element) != 4 {
					t.Fatalf("element %d does not have exactly four members", i)
				}
				checkEntry(t, env.Additional[i], element)
			}
		}

		// The verifier reports every signature, in order, and its verdict follows from the candidates.
		entries := env.Entries()
		if len(result.Candidates) != len(entries) || result.Rule != 0 {
			t.Fatalf("%d candidates for %d entries", len(result.Candidates), len(entries))
		}
		verified := true
		for i, c := range result.Candidates {
			if c.Position != i || c.KeyID != entries[i].KeyID || c.Algorithm != entries[i].Algorithm || c.PublicKey != entries[i].PublicKey {
				t.Fatalf("candidate %d does not match its entry: %+v", i, c)
			}
			row, registered := Lookup(c.Algorithm)
			if c.Registered != registered || c.QuantumSafe != row.QuantumSafe || (c.Implemented && !registered) {
				t.Fatalf("candidate %d has the wrong registry facts: %+v", i, c)
			}
			switch c.Status {
			case StatusVerified:
				if c.Reason != "" || !c.Implemented {
					t.Fatalf("candidate %d: %+v", i, c)
				}
			case StatusFailed:
				verified = false
				if c.Reason == "" || !c.Implemented {
					t.Fatalf("candidate %d: %+v", i, c)
				}
			case StatusUnsupported:
				if i == 0 {
					verified = false
				}
				if c.Reason == "" || c.Implemented {
					t.Fatalf("candidate %d: %+v", i, c)
				}
			default:
				t.Fatalf("candidate %d has the status %q", i, c.Status)
			}
		}
		if result.Verified != verified || (result.Reason == "") != verified {
			t.Fatalf("the verdict does not follow from the candidates: %+v", result)
		}
	})
}

// FuzzDecodeString compares the string decoder with encoding/json on every valid JSON string. Where the string has
// no unpaired surrogate the two must agree. Where it has one, encoding/json writes U+FFFD, and the decoder's result
// must be invalid UTF-8 so that the parser can refuse it.
func FuzzDecodeString(f *testing.F) {
	for _, seed := range []string{`""`, `"a"`, `"\u00e9"`, `"\ud83d\udd11"`, `"\ud800"`, `"\udc00\ud800"`, `"\"\\\/\b\f\n\r\t"`,
		`"\ud800\ud800\udc00"`, `"é🔑"`, `"\uFFFD"`, `"\uD800\u0041"`, `"\u0000"`} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		got := decodeString(raw) // must not panic on anything
		// The decoder's input is one string literal, as the JSON reader hands it over: nothing around the quotes.
		if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' || !utf8.Valid(raw) || !json.Valid(raw) {
			return
		}
		var want string
		if err := json.Unmarshal(raw, &want); err != nil {
			t.Fatal(err)
		}
		if utf8.ValidString(got) {
			if got != want {
				t.Fatalf("decodeString(%s) = %q, encoding/json reads %q", raw, got, want)
			}
			return
		}
		if !strings.ContainsRune(want, utf8.RuneError) {
			t.Fatalf("decodeString(%s) = %q is not UTF-8, and encoding/json found no unpaired surrogate: %q", raw, got, want)
		}
	})
}
