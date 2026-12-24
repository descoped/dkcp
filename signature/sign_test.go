package signature

import (
	"bytes"
	"encoding/pem"
	"errors"
	"strings"
	"testing"
)

func mustGenerate(t testing.TB, algorithm string) *PrivateKey {
	t.Helper()
	key, err := GenerateKey(algorithm)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func wantReason(t *testing.T, err error, reason Reason) {
	t.Helper()
	var serr *Error
	if !errors.As(err, &serr) || serr.Reason != reason {
		t.Fatalf("got %v, want the reason %s", err, reason)
	}
}

var testManifest = []byte("kcp_version: \"0.34\"\nproject: signed\nunits: []\n")

// TestSignThenVerify: for each algorithm, a signed manifest verifies, the written envelope has the documented
// form, and a one-byte change to the manifest fails.
func TestSignThenVerify(t *testing.T) {
	for _, algorithm := range []string{EdDSA, MLDSA65Ed25519} {
		t.Run(algorithm, func(t *testing.T) {
			row, _ := Lookup(algorithm)
			key := mustGenerate(t, algorithm)
			if key.Algorithm() != algorithm {
				t.Fatalf("Algorithm() = %q", key.Algorithm())
			}
			sigFile, err := Sign(testManifest, Signer{KeyID: "producer-2026", Key: key})
			if err != nil {
				t.Fatal(err)
			}
			// Two-space JSON with a final newline, members in the order of the spec's table.
			text := string(sigFile)
			wantStart := "{\n  \"key_id\": \"producer-2026\",\n  \"algorithm\": \"" + algorithm + "\",\n  \"public_key\": \"" +
				key.PublicKey() + "\",\n  \"signature\": \""
			if !strings.HasPrefix(text, wantStart) || !strings.HasSuffix(text, "\"\n}\n") || strings.Contains(text, "additional") {
				t.Fatalf("unexpected envelope text:\n%s", text)
			}
			env, err := ParseEnvelope(sigFile)
			if err != nil {
				t.Fatalf("the parser refuses the signer's envelope: %v", err)
			}
			if len(decodeBase64(t, "public_key", env.PublicKey)) != row.PublicKeyLen ||
				len(decodeBase64(t, "signature", env.Signature)) != row.SignatureLen {
				t.Fatal("the key or the signature does not have the registry's length")
			}
			result := Verify(testManifest, sigFile)
			want := Candidate{Position: 0, KeyID: "producer-2026", Algorithm: algorithm, PublicKey: key.PublicKey(),
				Registered: true, Implemented: true, QuantumSafe: row.QuantumSafe, Status: StatusVerified}
			if !result.Verified || len(result.Candidates) != 1 || result.Candidates[0] != want {
				t.Fatalf("got %+v", result)
			}
			for at := range testManifest {
				if changed := Verify(flipBit(testManifest, at), sigFile); changed.Verified || changed.Reason != ReasonSignatureInvalid {
					t.Fatalf("the manifest with byte %d changed: %+v", at, changed)
				}
			}
			if longer := Verify(append(append([]byte{}, testManifest...), '\n'), sigFile); longer.Verified {
				t.Fatal("the manifest with one byte added verifies")
			}
			// A signature from another key of the same algorithm does not verify under this key.
			otherFile, err := Sign(testManifest, Signer{KeyID: "producer-2026", Key: mustGenerate(t, algorithm)})
			if err != nil {
				t.Fatal(err)
			}
			other, _ := ParseEnvelope(otherFile)
			swapped := Envelope{Entry: Entry{KeyID: env.KeyID, Algorithm: algorithm, PublicKey: env.PublicKey, Signature: other.Signature}}
			if result := VerifyEnvelope(testManifest, swapped); result.Verified || result.Reason != ReasonSignatureInvalid {
				t.Fatalf("another key's signature: %+v", result)
			}
		})
	}
}

// TestSignDual: EdDSA at the top and the hybrid as an additional signature, the migration form of RFC-0033 §5.2.
func TestSignDual(t *testing.T) {
	ed, pq, ed2 := mustGenerate(t, EdDSA), mustGenerate(t, MLDSA65Ed25519), mustGenerate(t, EdDSA)
	sigFile, err := Sign(testManifest, Signer{"ed-2026", ed}, Signer{"pq-2027", pq}, Signer{"ed-2027", ed2})
	if err != nil {
		t.Fatal(err)
	}
	if len(sigFile) > MaxEnvelopeSize {
		t.Fatalf("the envelope is %d bytes", len(sigFile))
	}
	if !strings.Contains(string(sigFile), "\n  \"additional_signatures\": [\n    {\n      \"key_id\": \"pq-2027\",\n") {
		t.Fatalf("unexpected envelope text:\n%s", sigFile)
	}
	result := Verify(testManifest, sigFile)
	if !result.Verified || len(result.Candidates) != 3 {
		t.Fatalf("got %+v", result)
	}
	for i, want := range []struct {
		keyID, algorithm string
		quantumSafe      bool
	}{{"ed-2026", EdDSA, false}, {"pq-2027", MLDSA65Ed25519, true}, {"ed-2027", EdDSA, false}} {
		c := result.Candidates[i]
		if c.Position != i || c.KeyID != want.keyID || c.Algorithm != want.algorithm || c.QuantumSafe != want.quantumSafe ||
			c.Status != StatusVerified {
			t.Errorf("candidate %d: %+v", i, c)
		}
	}
	if changed := Verify(flipBit(testManifest, 3), sigFile); changed.Verified {
		t.Fatal("the changed manifest verifies")
	} else {
		for _, c := range changed.Candidates {
			if c.Status != StatusFailed {
				t.Errorf("candidate %d of the changed manifest: %+v", c.Position, c)
			}
		}
	}
	// The largest envelope the rules allow, an EdDSA top level with four hybrid entries, fits the size limit.
	largest, err := Sign(testManifest, Signer{"ed", ed}, Signer{"pq1", pq}, Signer{"pq2", mustGenerate(t, MLDSA65Ed25519)},
		Signer{"pq3", mustGenerate(t, MLDSA65Ed25519)}, Signer{"pq4", mustGenerate(t, MLDSA65Ed25519)})
	if err != nil || len(largest) > MaxEnvelopeSize {
		t.Fatalf("largest envelope: %d bytes, %v", len(largest), err)
	}
	t.Logf("envelope sizes: dual with three signatures %d bytes, EdDSA with four hybrid entries %d bytes", len(sigFile), len(largest))
}

// TestSignRefusals: Sign never writes an envelope a verifier refuses, and never reuses a key in one envelope.
func TestSignRefusals(t *testing.T) {
	ed, pq := mustGenerate(t, EdDSA), mustGenerate(t, MLDSA65Ed25519)
	sameComponent := &PrivateKey{algorithm: EdDSA, ed: pq.ed}
	sameMLDSA := &PrivateKey{algorithm: MLDSA65Ed25519, ed: mustGenerate(t, EdDSA).ed, mldsa: pq.mldsa}
	five := make([]Signer, 5)
	for i := range five {
		five[i] = Signer{KeyID: "k", Key: mustGenerate(t, EdDSA)}
	}
	cases := []struct {
		name       string
		top        Signer
		additional []Signer
		reason     Reason
	}{
		{"no key", Signer{KeyID: "k"}, nil, ReasonKeyMalformed},
		{"empty key id", Signer{Key: ed}, nil, ReasonKeyIDInvalid},
		{"key id that is not UTF-8", Signer{"k\xff", ed}, nil, ReasonKeyIDInvalid},
		{"empty key id of an additional signer", Signer{"k", ed}, []Signer{{"", pq}}, ReasonKeyIDInvalid},
		{"additional signature under a hybrid top level", Signer{"pq", pq}, []Signer{{"ed", ed}}, ReasonSignShape},
		{"five additional signatures", Signer{"k", ed}, five, ReasonSignShape},
		{"the same key twice", Signer{"a", ed}, []Signer{{"b", ed}}, ReasonKeyReuse},
		{"hybrid key whose Ed25519 component is the top-level key", Signer{"ed", sameComponent}, []Signer{{"pq", pq}}, ReasonKeyReuse},
		{"two hybrid keys sharing the ML-DSA component", Signer{"ed", ed}, []Signer{{"pq1", pq}, {"pq2", sameMLDSA}}, ReasonKeyReuse},
		{"key of an unregistered algorithm", Signer{"k", &PrivateKey{algorithm: "FOOBAR", ed: ed.ed}}, nil, ReasonAlgorithmUnimplemented},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sigFile, err := Sign(testManifest, tc.top, tc.additional...)
			if sigFile != nil {
				t.Fatal("an envelope was returned with the error")
			}
			wantReason(t, err, tc.reason)
		})
	}
}

// TestSignedKeyIDSurvives: a key id with characters that need escaping in JSON comes back exactly. A key id with a
// control character or white space at an end is not written at all (CheckKeyID); how the parser reads one that
// another tool wrote is in the envelope tests.
func TestSignedKeyIDSurvives(t *testing.T) {
	key := mustGenerate(t, EdDSA)
	for _, keyID := range []string{`a"b\c`, "<org>&co", "nøkkel-鍵-🔑", "spaced inside", "a/b\u00e9"} {
		sigFile, err := Sign(testManifest, Signer{keyID, key})
		if err != nil {
			t.Fatalf("%q: %v", keyID, err)
		}
		env, err := ParseEnvelope(sigFile)
		if err != nil || env.KeyID != keyID {
			t.Fatalf("%q came back as %q (%v)", keyID, env.KeyID, err)
		}
	}
}

// TestGenerateKey: only registered algorithms, and every key is new.
func TestGenerateKey(t *testing.T) {
	for _, name := range []string{"", "eddsa", "Ed25519", "ML-DSA-65", "X-KCP-TEST"} {
		key, err := GenerateKey(name)
		if key != nil {
			t.Errorf("GenerateKey(%q) returned a key", name)
		}
		wantReason(t, err, ReasonAlgorithmUnregistered)
	}
	seen := map[string]bool{}
	for _, algorithm := range []string{EdDSA, MLDSA65Ed25519, EdDSA, MLDSA65Ed25519} {
		public := mustGenerate(t, algorithm).PublicKey()
		if seen[public] {
			t.Fatal("two generated keys are equal")
		}
		seen[public] = true
		if !canonicalBase64(public) {
			t.Fatalf("the public key is not canonical base64: %q", public)
		}
	}
	// The Ed25519 component of a hybrid key is its own key, not shared with any EdDSA key (RFC-0033 §5.3).
	pq := mustGenerate(t, MLDSA65Ed25519)
	if !strings.HasPrefix(pq.PublicKey(), "MIIH0TAKBggrBgEFBQcGMAOCB8EA") || len(pq.PublicKey()) != 2676 {
		t.Fatalf("the hybrid public key does not have the form RFC-0033 §3.3 gives: %d characters", len(pq.PublicKey()))
	}
}

// TestPrivateKeyPEMRoundTrip: a key written as PKCS#8 PEM and read back is the same key, for each algorithm.
func TestPrivateKeyPEMRoundTrip(t *testing.T) {
	for algorithm, derLen := range map[string]int{EdDSA: 48, MLDSA65Ed25519: 83} {
		key := mustGenerate(t, algorithm)
		pemData, err := key.MarshalPEM()
		if err != nil {
			t.Fatal(err)
		}
		block, rest := pem.Decode(pemData)
		if block == nil || block.Type != "PRIVATE KEY" || len(rest) != 0 || len(block.Bytes) != derLen {
			t.Fatalf("%s: unexpected PEM:\n%s", algorithm, pemData)
		}
		back, err := ParsePrivateKey(pemData)
		if err != nil {
			t.Fatalf("%s: %v", algorithm, err)
		}
		if back.Algorithm() != algorithm || back.PublicKey() != key.PublicKey() {
			t.Fatalf("%s: the key read back is another key", algorithm)
		}
		sigFile, err := Sign(testManifest, Signer{"k", back})
		if err != nil || !Verify(testManifest, sigFile).Verified {
			t.Fatalf("%s: the key read back does not sign: %v", algorithm, err)
		}
		if env, _ := ParseEnvelope(sigFile); env.PublicKey != key.PublicKey() {
			t.Fatalf("%s: the envelope carries another public key", algorithm)
		}
	}
}

// A throwaway Ed25519 key made with OpenSSL 4.1.1 for this test only (openssl genpkey -algorithm ed25519), its
// public key (openssl pkey -pubout -outform DER), and OpenSSL's signature of opensslMessage
// (openssl pkeyutl -sign -rawin).
const (
	opensslPrivateKey = "-----BEGIN PRIVATE KEY-----\n" +
		"MC4CAQAwBQYDK2VwBCIEIO9tWgS4M/jIJhf9gd48oh8C7zSwd92a1hQTERAgqIjy\n" +
		"-----END PRIVATE KEY-----\n"
	opensslPublicKey = "MCowBQYDK2VwAyEAp4nraB3euU5Otv+iI36FwywGQ6m6N8jVzuSqtCEKIxE="
	opensslMessage   = "kcp_version: \"0.34\"\nproject: interop\n"
	opensslSignature = "z9w3JaeU/9f7k1uJmtOFjs3Cwunpmt2uiTEBk2CoPHY82s5KWDuzN4Uu2M9jybik5SYuIwyyGrVDaX31peYDCw=="
)

// TestEd25519KeyFromOpenSSL: a key file another tool wrote is read, gives the public key that tool gives, and
// produces the same signature, since Ed25519 is deterministic.
func TestEd25519KeyFromOpenSSL(t *testing.T) {
	key, err := ParsePrivateKey([]byte(opensslPrivateKey))
	if err != nil {
		t.Fatal(err)
	}
	if key.Algorithm() != EdDSA || key.PublicKey() != opensslPublicKey {
		t.Fatalf("algorithm %q, public key %q", key.Algorithm(), key.PublicKey())
	}
	sigFile, err := Sign([]byte(opensslMessage), Signer{"openssl", key})
	if err != nil {
		t.Fatal(err)
	}
	env, _ := ParseEnvelope(sigFile)
	if env.Signature != opensslSignature {
		t.Fatalf("signature %q, OpenSSL gives %q", env.Signature, opensslSignature)
	}
	pemData, _ := key.MarshalPEM()
	if string(pemData) != opensslPrivateKey {
		t.Fatalf("the key is written differently from OpenSSL:\n%s", pemData)
	}
}

// The private key of the test case id-MLDSA65-Ed25519-SHA512 in RFC 10073 Appendix E, member sk_pkcs8. The
// matching public key and two signatures are the upstream vectors rfc10073-empty-context and
// rfc10073-with-context.
const rfc10073PrivateKeyPKCS8 = "MFECAQAwCgYIKwYBBQUHBjAEQCOleCBSiVVeZd31Z2ActHFftZOneWqPcdZow7yodtk3YOl0H1+4pos8SQuT5KoOXYIgbvO44iQuG89HKfLhRqo="

// TestCompositeKeyFromRFC10073: the PKCS#8 encoding of a hybrid private key is the one RFC 10073 §5.3 defines. The
// RFC's own test key is read, gives the RFC's public key, and signs a message that verifies under it.
func TestCompositeKeyFromRFC10073(t *testing.T) {
	var oracle signatureVector
	for _, v := range readHybridVectors(t).Vectors {
		if v.Name == "rfc10073-empty-context" {
			oracle = v
		}
	}
	if oracle.Name == "" {
		t.Fatal("the vector rfc10073-empty-context is missing")
	}
	der := decodeBase64(t, "sk_pkcs8", rfc10073PrivateKeyPKCS8)
	pemData := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	key, err := ParsePrivateKey(pemData)
	if err != nil {
		t.Fatal(err)
	}
	if key.Algorithm() != MLDSA65Ed25519 {
		t.Fatalf("algorithm %q", key.Algorithm())
	}
	if key.PublicKey() != oracle.PublicKey {
		t.Fatal("the public key derived from the RFC's private key is not the RFC's public key")
	}
	back, err := key.MarshalPEM()
	if err != nil || !bytes.Equal(back, pemData) {
		t.Fatalf("the key is not written back as the RFC encodes it: %v", err)
	}
	sigFile, err := Sign(testManifest, Signer{"rfc10073", key})
	if err != nil {
		t.Fatal(err)
	}
	env, _ := ParseEnvelope(sigFile)
	if env.PublicKey != oracle.PublicKey || !Verify(testManifest, sigFile).Verified {
		t.Fatal("a signature made with the RFC's key does not verify under the RFC's public key")
	}
	// The same key signs under the RFC's empty context when the row says so, and the RFC's own signature of the
	// RFC's message verifies under that row: signer and verifier agree with the RFC, not only with each other.
	row, _ := Lookup(MLDSA65Ed25519)
	row.Params.Context = ""
	message := decodeBase64(t, "message", oracle.MessageB64)
	if valid, _ := runConstruction(row, decodeBase64(t, "pk", oracle.PublicKey), message, decodeBase64(t, "s", oracle.Signature)); !valid {
		t.Fatal("the RFC's signature does not verify")
	}
}

// TestParsePrivateKeyRefusals: anything other than one unencrypted PKCS#8 block of a registered algorithm.
func TestParsePrivateKeyRefusals(t *testing.T) {
	block := func(typ string, der []byte) string {
		return string(pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: der}))
	}
	edDER := mustHex(t, "302e020100300506032b657004220420"+strings.Repeat("11", 32))
	compositeDER := decodeBase64(t, "sk_pkcs8", rfc10073PrivateKeyPKCS8)
	for name, input := range map[string]string{
		"empty":                         "",
		"not PEM":                       "MC4CAQAwBQYDK2VwBCIEIO9tWgS4M/jIJhf9gd48oh8C7zSwd92a1hQTERAgqIjy",
		"public key block":              block("PUBLIC KEY", decodeBase64(t, "pk", opensslPublicKey)),
		"encrypted private key block":   block("ENCRYPTED PRIVATE KEY", edDER),
		"OpenSSH private key block":     block("OPENSSH PRIVATE KEY", edDER),
		"two blocks":                    opensslPrivateKey + opensslPrivateKey,
		"text after the block":          opensslPrivateKey + "trailing",
		"text before the block":         "leading\n" + opensslPrivateKey,
		"comment line before the block": "# signing key\n" + opensslPrivateKey,
		"block inside other text":       "Bag Attributes\n    friendlyName: k\n" + opensslPrivateKey + "end\n",
		"block with a header":           "-----BEGIN PRIVATE KEY-----\nProc-Type: 4,ENCRYPTED\n\nMC4CAQAwBQYDK2VwBCIEIO9tWgS4M/jIJhf9gd48oh8C7zSwd92a1hQTERAgqIjy\n-----END PRIVATE KEY-----\n",
		"empty block":                   block("PRIVATE KEY", nil),
		"Ed25519 seed one byte short":   block("PRIVATE KEY", edDER[:len(edDER)-1]),
		"Ed25519 seed one byte long":    block("PRIVATE KEY", append(append([]byte{}, edDER...), 0)),
		"composite one byte short":      block("PRIVATE KEY", compositeDER[:len(compositeDER)-1]),
		"composite one byte long":       block("PRIVATE KEY", append(append([]byte{}, compositeDER...), 0)),
		"Ed448 key":                     block("PRIVATE KEY", mustHex(t, "3047020100300506032b6571043b0439"+strings.Repeat("11", 57))),
		"X25519 key":                    block("PRIVATE KEY", mustHex(t, "302e020100300506032b656e04220420"+strings.Repeat("11", 32))),
		"another composite's OID":       block("PRIVATE KEY", append(mustHex(t, "3051020100300a06082b060105050706270440"), compositeDER[19:]...)),
		"upstream's JSON key container": `{"algorithm":"ML-DSA-65-Ed25519","mldsa_private_key":"AA==","ed25519_private_key":"AA=="}`,
		"too large":                     strings.Repeat("\n", 20000) + opensslPrivateKey,
	} {
		key, err := ParsePrivateKey([]byte(input))
		if key != nil {
			t.Errorf("%s: a key was returned", name)
		}
		var serr *Error
		if !errors.As(err, &serr) || serr.Reason != ReasonKeyMalformed {
			t.Errorf("%s: got %v, want %s", name, err, ReasonKeyMalformed)
		}
	}
	// Surrounding white space is fine.
	if _, err := ParsePrivateKey([]byte("\n\n" + opensslPrivateKey + "\n \n")); err != nil {
		t.Errorf("white space around the block: %v", err)
	}
}

// TestErrorText: an error names its code and its place.
func TestErrorText(t *testing.T) {
	_, err := ParseEnvelope([]byte("{" + goodMembers + `,"additional_signatures":[{}]}`))
	if err == nil || err.Error() != "signature: envelope_member_missing at additional_signatures[0].key_id: the member is missing" {
		t.Fatalf("got %v", err)
	}
	if text := (&Error{Reason: ReasonKeyReuse}).Error(); text != "signature: key_reuse" {
		t.Fatalf("got %q", text)
	}
}

// TestSharesComponentKey: the key-independence check of RFC-0033 §5.3, on public key strings.
func TestSharesComponentKey(t *testing.T) {
	ed, ed2 := mustGenerate(t, EdDSA), mustGenerate(t, EdDSA)
	pq, pq2 := mustGenerate(t, MLDSA65Ed25519), mustGenerate(t, MLDSA65Ed25519)
	edOfPQ := &PrivateKey{algorithm: EdDSA, ed: pq.ed}
	mldsaOfPQ := &PrivateKey{algorithm: MLDSA65Ed25519, ed: ed2.ed, mldsa: pq.mldsa}
	for _, tc := range []struct {
		name string
		a, b *PrivateKey
		want bool
	}{
		{"two EdDSA keys", ed, ed2, false},
		{"the same EdDSA key", ed, ed, true},
		{"EdDSA key and hybrid key", ed, pq, false},
		{"two hybrid keys", pq, pq2, false},
		{"the same hybrid key", pq, pq, true},
		{"EdDSA key that is a hybrid key's component", edOfPQ, pq, true},
		{"hybrid keys sharing the ML-DSA component", pq, mldsaOfPQ, true},
		{"hybrid key whose Ed25519 component is an EdDSA key", mldsaOfPQ, ed2, true},
	} {
		got := SharesComponentKey(tc.a.Algorithm(), tc.a.PublicKey(), tc.b.Algorithm(), tc.b.PublicKey())
		reverse := SharesComponentKey(tc.b.Algorithm(), tc.b.PublicKey(), tc.a.Algorithm(), tc.a.PublicKey())
		if got != tc.want || reverse != tc.want {
			t.Errorf("%s: %v and %v, want %v", tc.name, got, reverse, tc.want)
		}
	}
	// A key under the wrong algorithm name, or a string that is not a key, shares nothing.
	if SharesComponentKey(MLDSA65Ed25519, ed.PublicKey(), EdDSA, ed.PublicKey()) ||
		SharesComponentKey("FOOBAR", ed.PublicKey(), "FOOBAR", ed.PublicKey()) ||
		SharesComponentKey(EdDSA, "", EdDSA, "") {
		t.Error("keys without their algorithm's encoding are reported as shared")
	}
}
