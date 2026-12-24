package signature

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

// reasonOf returns the code of an error of this package.
func reasonOf(t *testing.T, err error) Reason {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("the error is not an *Error: %v", err)
	}
	return e.Reason
}

// Rule: a public key file is read in both of its forms, for every algorithm, and gives back the key as an
// envelope carries it and the registry row it belongs to.
func TestPublicKeyFileRoundTrip(t *testing.T) {
	for _, row := range Registry() {
		t.Run(row.Name, func(t *testing.T) {
			key, err := GenerateKey(row.Name)
			if err != nil {
				t.Fatal(err)
			}
			public := key.PublicKey()
			pemFile, err := MarshalPublicKeyPEM(public)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.HasPrefix(pemFile, []byte("-----BEGIN PUBLIC KEY-----\n")) || !bytes.HasSuffix(pemFile, []byte("-----END PUBLIC KEY-----\n")) {
				t.Errorf("not one PEM block of type PUBLIC KEY:\n%s", pemFile)
			}
			forms := map[string][]byte{
				"PEM":                       pemFile,
				"PEM with CRLF line ends":   bytes.ReplaceAll(pemFile, []byte("\n"), []byte("\r\n")),
				"PEM with white space":      append([]byte("\n\n  "), append(pemFile, " \n\t\n"...)...),
				"base64":                    []byte(public),
				"base64 with a line end":    []byte(public + "\n"),
				"base64 with CRLF":          []byte(public + "\r\n"),
				"base64 with white space":   []byte("  " + public + " \n\n"),
				"PEM without the last line": bytes.TrimRight(pemFile, "\n"),
			}
			for name, data := range forms {
				algorithm, got, err := ParsePublicKeyFile(data)
				if err != nil || algorithm != row.Name || got != public {
					t.Errorf("%s: algorithm %q, key equal %v, error %v", name, algorithm, got == public, err)
				}
			}
			if len(pemFile) > MaxPublicKeyFileSize/4 {
				t.Errorf("a %s public key file is %d bytes; the limit of %d leaves too little room", row.Name, len(pemFile), MaxPublicKeyFileSize)
			}
		})
	}
}

// Rule: a public key file is the key and white space, and nothing else. Every other file has a reason.
func TestPublicKeyFileRefusals(t *testing.T) {
	key, err := GenerateKey(EdDSA)
	if err != nil {
		t.Fatal(err)
	}
	public := key.PublicKey()
	good, err := MarshalPublicKeyPEM(public)
	if err != nil {
		t.Fatal(err)
	}
	private, err := key.MarshalPEM()
	if err != nil {
		t.Fatal(err)
	}
	relabel := func(label string) []byte {
		return bytes.ReplaceAll(good, []byte("PUBLIC KEY"), []byte(label))
	}
	// A key that is well-formed base64 of DER, of an algorithm the registry does not have (ECDSA P-256).
	const p256 = "MFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAEFOoqDy/Au9ALC7jtcUfrhMs+NWkHo005VxpZwrORKXkRLHCLpnsEEzlcHixcceBO8VN6NAbyYDX078KeI69EaQ=="
	p256DER, _ := base64.StdEncoding.DecodeString(p256)
	for _, tc := range []struct {
		name string
		data []byte
		want Reason
	}{
		{"empty", nil, ReasonPublicKeyMalformed},
		{"white space only", []byte(" \n\t"), ReasonPublicKeyMalformed},
		{"text", []byte("not a key\n"), ReasonPublicKeyMalformed},
		{"a private key", private, ReasonPublicKeyMalformed},
		{"a certificate label", relabel("CERTIFICATE"), ReasonPublicKeyMalformed},
		{"an RSA label", relabel("RSA PUBLIC KEY"), ReasonPublicKeyMalformed},
		{"two blocks", append(append([]byte{}, good...), good...), ReasonPublicKeyMalformed},
		{"a damaged block and a second one", append([]byte("-----BEGIN PUBLIC KEY-----\n!!\n-----END PUBLIC KEY-----\n"), good...), ReasonPublicKeyMalformed},
		{"text before the block", append([]byte("key:\n"), good...), ReasonPublicKeyMalformed},
		{"text after the block", append(append([]byte{}, good...), "trailing\n"...), ReasonPublicKeyMalformed},
		{"a PEM header", bytes.Replace(good, []byte("KEY-----\n"), []byte("KEY-----\nComment: x\n\n"), 1), ReasonPublicKeyMalformed},
		{"a block that does not end", good[:len(good)-30], ReasonPublicKeyMalformed},
		{"base64 without padding", []byte(strings.TrimRight(public, "=")), ReasonPublicKeyMalformed},
		{"base64url", []byte(strings.NewReplacer("+", "-", "/", "_").Replace(public) + "-_"), ReasonPublicKeyMalformed},
		{"base64 on two lines", []byte(public[:20] + "\n" + public[20:]), ReasonPublicKeyMalformed},
		{"two keys on two lines", []byte(public + "\n" + public), ReasonPublicKeyMalformed},
		{"base64 with a trailing bit set", []byte(public[:len(public)-2] + "9="), ReasonPublicKeyMalformed},
		{"a JSON Web Key", []byte(`{"kty":"OKP","crv":"Ed25519","x":"` + public + `"}`), ReasonPublicKeyMalformed},
		{"a key of an algorithm that is not registered, base64", []byte(p256), ReasonPublicKeyEncoding},
		{"a key of an algorithm that is not registered, PEM", []byte("-----BEGIN PUBLIC KEY-----\n" + p256 + "\n-----END PUBLIC KEY-----\n"), ReasonPublicKeyEncoding},
		{"a key cut short", []byte(base64.StdEncoding.EncodeToString(p256DER[:20])), ReasonPublicKeyEncoding},
		{"an empty PEM block", []byte("-----BEGIN PUBLIC KEY-----\n-----END PUBLIC KEY-----\n"), ReasonPublicKeyEncoding},
		{"larger than the limit", append(append([]byte{}, good...), bytes.Repeat([]byte(" "), MaxPublicKeyFileSize)...), ReasonPublicKeyFileTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			algorithm, got, err := ParsePublicKeyFile(tc.data)
			if err == nil || algorithm != "" || got != "" {
				t.Fatalf("read as algorithm %q, key %q", algorithm, got)
			}
			if reason := reasonOf(t, err); reason != tc.want {
				t.Errorf("reason %q, want %q (%v)", reason, tc.want, err)
			}
		})
	}
	// The writer refuses what the reader would not read.
	for _, bad := range []string{"", "not base64", p256, strings.TrimRight(public, "="), public + "\n"} {
		if out, err := MarshalPublicKeyPEM(bad); err == nil || out != nil || reasonOf(t, err) != ReasonPublicKeyEncoding {
			t.Errorf("MarshalPublicKeyPEM(%q) = %q, %v", bad, out, err)
		}
	}
}

// Rule: a private key never comes out of the public key functions, and a private key file is not read as a
// public one, whatever its label says.
func TestPublicKeyFileNeverHoldsThePrivateKey(t *testing.T) {
	for _, row := range Registry() {
		key, err := GenerateKey(row.Name)
		if err != nil {
			t.Fatal(err)
		}
		private, err := key.MarshalPEM()
		if err != nil {
			t.Fatal(err)
		}
		pemFile, err := MarshalPublicKeyPEM(key.PublicKey())
		if err != nil {
			t.Fatal(err)
		}
		body := strings.Join(strings.Split(strings.TrimSpace(string(private)), "\n")[1:len(strings.Split(strings.TrimSpace(string(private)), "\n"))-1], "")
		if strings.Contains(strings.ReplaceAll(string(pemFile), "\n", ""), body) {
			t.Errorf("%s: the public key file holds the private key", row.Name)
		}
		relabelled := bytes.ReplaceAll(private, []byte("PRIVATE KEY"), []byte("PUBLIC KEY"))
		if _, _, err := ParsePublicKeyFile(relabelled); err == nil || reasonOf(t, err) != ReasonPublicKeyEncoding {
			t.Errorf("%s: a private key with a public label was read: %v", row.Name, err)
		} else if strings.Contains(err.Error(), body[:16]) {
			t.Errorf("%s: the error repeats key material", row.Name)
		}
	}
}

// Rule: the fingerprint is the SHA-256 of the DER SubjectPublicKeyInfo, in lower-case hex.
func TestFingerprint(t *testing.T) {
	// The Ed25519 public key of the upstream conformance fixtures.
	const public = "MCowBQYDK2VwAyEA1owoXph9a83snWq/yEKQu8tM8WkD9tgy6qVzFUC1wOM="
	der, err := base64.StdEncoding.DecodeString(public)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(der)
	want := hex.EncodeToString(sum[:])
	if got := Fingerprint(public); got != want || len(got) != 64 || got != strings.ToLower(got) {
		t.Errorf("Fingerprint = %q, want %q", got, want)
	}
	// A key of an algorithm the registry does not have still has a fingerprint: verify shows it for an
	// unsupported signature.
	if got := Fingerprint("AAAA"); len(got) != 64 {
		t.Errorf("the fingerprint of an unregistered key is %q", got)
	}
	for _, bad := range []string{"", "not base64", strings.TrimRight(public, "="), public + "\n", " " + public, "AAA"} {
		if got := Fingerprint(bad); got != "" {
			t.Errorf("Fingerprint(%q) = %q, want none", bad, got)
		}
	}
	other, err := GenerateKey(EdDSA)
	if err != nil {
		t.Fatal(err)
	}
	if Fingerprint(other.PublicKey()) == want {
		t.Error("two keys have one fingerprint")
	}
}

// Rule: one rule for a key id that is written, used by Sign and by every tool that writes one.
func TestCheckKeyID(t *testing.T) {
	for _, id := range []string{
		"k", "acme-org-2026", "key-0123456789abcdef", "release key 2026", "nøkkel-2026", "鍵", "a/b:c@d.example#1",
		strings.Repeat("k", MaxKeyIDLength),
	} {
		if err := CheckKeyID(id); err != nil {
			t.Errorf("CheckKeyID(%q) = %v", id, err)
		}
	}
	for name, id := range map[string]string{
		"empty":                        "",
		"too long":                     strings.Repeat("k", MaxKeyIDLength+1),
		"not UTF-8":                    "k\xff",
		"a line feed":                  "a\nb",
		"a tab":                        "a\tb",
		"NUL":                          "a\x00b",
		"escape":                       "a\x1b[2Jb",
		"DEL":                          "a\x7fb",
		"a C1 control":                 "a\u009bb",
		"a right-to-left override":     "a\u202eb",
		"a right-to-left mark":         "a\u200fb",
		"an isolate":                   "a\u2066b",
		"a zero width space":           "a\u200bb",
		"a zero width joiner":          "a\u200db",
		"a word joiner":                "a\u2060b",
		"a byte order mark":            "a\ufeffb",
		"a soft hyphen":                "a\u00adb",
		"a tag character":              "a\U000e0041b",
		"a variation selector":         "a\ufe0fb",
		"a Hangul filler":              "a\u3164b",
		"a line separator":             "a\u2028b",
		"a paragraph separator":        "a\u2029b",
		"a leading space":              " k",
		"a trailing space":             "k ",
		"a trailing no-break space":    "k\u00a0",
		"white space only":             "   ",
		"a trailing ideographic space": "k\u3000",
	} {
		err := CheckKeyID(id)
		if err == nil {
			t.Errorf("%s: CheckKeyID(%q) accepted it", name, id)
			continue
		}
		if reasonOf(t, err) != ReasonKeyIDInvalid {
			t.Errorf("%s: reason %q", name, reasonOf(t, err))
		}
		// The error never repeats the key id: it may hold what must not be printed.
		if strings.ContainsFunc(err.Error(), func(r rune) bool { return r < 0x20 || r > 0x7e }) {
			t.Errorf("%s: the error holds a character of the key id: %q", name, err.Error())
		}
	}
}

// Rule: Sign writes no key id that CheckKeyID refuses, and ParseEnvelope still reads every non-empty key id, as
// strict parsing rule 5 of SPEC.md §16.2a has it.
func TestSignAppliesTheKeyIDRuleAndTheParserDoesNot(t *testing.T) {
	key, err := GenerateKey(EdDSA)
	if err != nil {
		t.Fatal(err)
	}
	manifest := []byte("project: x\n")
	for _, id := range []string{"", " k", "a\nb", "a\u202eb", strings.Repeat("k", MaxKeyIDLength+1)} {
		if _, err := Sign(manifest, Signer{KeyID: id, Key: key}); err == nil || reasonOf(t, err) != ReasonKeyIDInvalid {
			t.Errorf("Sign with key id %q: %v", id, err)
		}
	}
	envelope, err := Sign(manifest, Signer{KeyID: "release", Key: key})
	if err != nil {
		t.Fatal(err)
	}
	// The same envelope under a key id another tool may have written. The signature does not cover the key id,
	// so the envelope is well formed and verifies.
	for _, id := range []string{` k`, `a\nb`, `a\u202eb`, `\u0000`, strings.Repeat("k", MaxKeyIDLength+1)} {
		other := bytes.Replace(envelope, []byte(`"release"`), []byte(`"`+id+`"`), 1)
		if result := Verify(manifest, other); !result.Verified {
			t.Errorf("an envelope with key_id %s does not verify: %s", id, result.Reason)
		}
	}
}
