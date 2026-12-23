package signature

import (
	"strings"
	"testing"
)

// The message the two upstream EdDSA test keys signed: goodSig is over goodMessage, secondSig over secondMessage.
// They are read from the vector file so that the tests below verify real signatures.
func eddsaVectorMessages(t testing.TB) (good, second []byte) {
	t.Helper()
	var file struct {
		SchemaNote string            `json:"$schema_note"`
		Generated  string            `json:"generated"`
		RFC        string            `json:"rfc"`
		Vectors    []signatureVector `json:"vectors"`
	}
	readJSON(t, upstream+"/vectors/signature/eddsa.json", &file)
	for _, v := range file.Vectors {
		switch v.Name {
		case "eddsa-valid":
			good = decodeBase64(t, v.Name, v.MessageB64)
		case "additional-container-second-key":
			second = decodeBase64(t, v.Name, v.MessageB64)
		}
	}
	if good == nil || second == nil {
		t.Fatal("the EdDSA vector file lacks a vector this test needs")
	}
	return good, second
}

// TestTopLevelIsNeverSkipped: a top-level algorithm that is not registered, or not implemented, fails the envelope,
// whatever the additional signatures are.
func TestTopLevelIsNeverSkipped(t *testing.T) {
	message, _ := eddsaVectorMessages(t)
	for _, algorithm := range []string{"FOOBAR", "eddsa", "Ed25519", "", "none", "X-KCP-TEST"} {
		result := Verify(message, []byte("{"+members("k1", algorithm, goodKey, goodSig)+"}"))
		if result.Verified || result.Reason != ReasonAlgorithmUnregistered || len(result.Candidates) != 1 {
			t.Errorf("algorithm %q: %+v", algorithm, result)
			continue
		}
		c := result.Candidates[0]
		if c.Status != StatusUnsupported || c.Registered || c.Implemented || c.QuantumSafe || c.Algorithm != algorithm {
			t.Errorf("algorithm %q: candidate %+v", algorithm, c)
		}
	}

	// A registered algorithm whose self-test fails in this build: the top level fails, and is still reported with
	// the row's quantum_safe value, which the quantum-safe pin needs.
	noHybrid := verifier{table: registry[:], implemented: func(row Row) bool { return row.Name == EdDSA }}
	env := Envelope{Entry: Entry{KeyID: "pq", Algorithm: MLDSA65Ed25519, PublicKey: goodKey, Signature: goodSig}}
	result := noHybrid.verify(message, env)
	if result.Verified || result.Reason != ReasonAlgorithmUnimplemented || len(result.Candidates) != 1 {
		t.Fatalf("unimplemented top level: %+v", result)
	}
	if c := result.Candidates[0]; c.Status != StatusUnsupported || !c.Registered || c.Implemented || !c.QuantumSafe {
		t.Fatalf("unimplemented top level: candidate %+v", c)
	}
}

// TestAdditionalSignatures covers the semantics of additional_signatures (SPEC.md §16.2a, C25): every implemented
// entry is verified, a failing one fails the envelope, and an unsupported one is recorded and counts for nothing.
func TestAdditionalSignatures(t *testing.T) {
	message, _ := eddsaVectorMessages(t)
	hybrid := readHybridVectors(t).Vectors[0]
	if hybrid.Name != "kcp-valid" || string(decodeBase64(t, hybrid.Name, hybrid.MessageB64)) != string(message) {
		t.Fatal("kcp-valid is expected to sign the same manifest as eddsa-valid")
	}
	hybridElement := "{" + members("pq", MLDSA65Ed25519, hybrid.PublicKey, hybrid.Signature) + "}"
	// goodSig is over the message; secondSig is over another message, so secondElement is a failing EdDSA entry.
	top := Candidate{Position: 0, KeyID: "k1", Algorithm: EdDSA, PublicKey: goodKey, Registered: true, Implemented: true,
		Status: StatusVerified}
	pq := Candidate{Position: 1, KeyID: "pq", Algorithm: MLDSA65Ed25519, PublicKey: hybrid.PublicKey, Registered: true,
		Implemented: true, QuantumSafe: true, Status: StatusVerified}

	cases := []struct {
		name       string
		additional string
		verified   bool
		reason     Reason
		candidates []Candidate
	}{
		{"dual: EdDSA at the top, hybrid as additional", hybridElement, true, "", []Candidate{top, pq}},
		{"entry with an unregistered algorithm is recorded", "{" + members("x", "FOOBAR", secondKey, secondSig) + "}", true, "",
			[]Candidate{top, {Position: 1, KeyID: "x", Algorithm: "FOOBAR", PublicKey: secondKey, Status: StatusUnsupported,
				Reason: ReasonAlgorithmUnregistered}}},
		{"implemented entry that fails is fatal", secondElement, false, ReasonSignatureInvalid,
			[]Candidate{top, {Position: 1, KeyID: "k2", Algorithm: EdDSA, PublicKey: secondKey, Registered: true,
				Implemented: true, Status: StatusFailed, Reason: ReasonSignatureInvalid}}},
		{"entry with the wrong key encoding is fatal", "{" + members("k2", EdDSA, hybrid.PublicKey, secondSig) + "}", false,
			ReasonPublicKeyEncoding,
			[]Candidate{top, {Position: 1, KeyID: "k2", Algorithm: EdDSA, PublicKey: hybrid.PublicKey, Registered: true,
				Implemented: true, Status: StatusFailed, Reason: ReasonPublicKeyEncoding}}},
		{"every entry is checked, also after a failure",
			secondElement + ",{" + members("x", "FOOBAR", secondKey, secondSig) + "}," + hybridElement, false, ReasonSignatureInvalid,
			[]Candidate{top,
				{Position: 1, KeyID: "k2", Algorithm: EdDSA, PublicKey: secondKey, Registered: true, Implemented: true,
					Status: StatusFailed, Reason: ReasonSignatureInvalid},
				{Position: 2, KeyID: "x", Algorithm: "FOOBAR", PublicKey: secondKey, Status: StatusUnsupported,
					Reason: ReasonAlgorithmUnregistered},
				{Position: 3, KeyID: "pq", Algorithm: MLDSA65Ed25519, PublicKey: hybrid.PublicKey, Registered: true,
					Implemented: true, QuantumSafe: true, Status: StatusVerified}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := Verify(message, []byte("{"+goodMembers+`,"additional_signatures":[`+tc.additional+"]}"))
			if result.Verified != tc.verified || result.Reason != tc.reason || len(result.Candidates) != len(tc.candidates) {
				t.Fatalf("got %+v", result)
			}
			for i, want := range tc.candidates {
				if result.Candidates[i] != want {
					t.Errorf("candidate %d:\n got  %+v\n want %+v", i, result.Candidates[i], want)
				}
			}
		})
	}

	t.Run("the top level failing is fatal whatever follows", func(t *testing.T) {
		result := Verify(append(message, '\n'), []byte("{"+goodMembers+`,"additional_signatures":[]}`))
		if result.Verified || result.Reason != ReasonSignatureInvalid || result.Candidates[0].Status != StatusFailed {
			t.Fatalf("got %+v", result)
		}
	})

	t.Run("hybrid entry in a build without the algorithm is recorded and not counted", func(t *testing.T) {
		noHybrid := verifier{table: registry[:], implemented: func(row Row) bool { return row.Name == EdDSA }}
		env, err := ParseEnvelope([]byte("{" + goodMembers + `,"additional_signatures":[` + hybridElement + "]}"))
		if err != nil {
			t.Fatal(err)
		}
		result := noHybrid.verify(message, env)
		if !result.Verified || result.Reason != "" || len(result.Candidates) != 2 {
			t.Fatalf("got %+v", result)
		}
		want := pq
		want.Implemented, want.Status, want.Reason = false, StatusUnsupported, ReasonAlgorithmUnimplemented
		if result.Candidates[1] != want {
			t.Fatalf("candidate %+v, want %+v", result.Candidates[1], want)
		}
		if unsupported := result.Unsupported(); len(unsupported) != 1 || unsupported[0] != want {
			t.Fatalf("Unsupported() = %+v", unsupported)
		}
	})
}

// TestEncodingIsCheckedBeforeCryptography: the registry's prefix and exact lengths decide before any signature
// check, and the algorithm is never taken from the key (C23).
func TestEncodingIsCheckedBeforeCryptography(t *testing.T) {
	message, _ := eddsaVectorMessages(t)
	key := decodeBase64(t, "key", goodKey)
	sig := decodeBase64(t, "sig", goodSig)
	b64 := func(b []byte) string { return base64Std(b) }
	// A P-256 key in a SubjectPublicKeyInfo, as the fixture wrong-algorithm-signature uses: 91 bytes.
	p256 := "MFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAE" + strings.Repeat("A", 86) + "=="
	cases := []struct {
		name      string
		publicKey string
		signature string
		reason    Reason
	}{
		{"control", goodKey, goodSig, ""},
		{"key one byte short", b64(key[:len(key)-1]), goodSig, ReasonPublicKeyEncoding},
		{"key one byte long", b64(append(append([]byte{}, key...), 0)), goodSig, ReasonPublicKeyEncoding},
		{"raw key without the prefix", b64(key[12:]), goodSig, ReasonPublicKeyEncoding},
		{"empty key", "", goodSig, ReasonPublicKeyEncoding},
		{"prefix of another OID, same length", b64(append(mustHex(t, "302a300506032b6571032100"), key[12:]...)), goodSig,
			ReasonPublicKeyEncoding},
		{"key of a foreign type labelled EdDSA", p256, goodSig, ReasonPublicKeyEncoding},
		{"signature one byte short", goodKey, b64(sig[:63]), ReasonSignatureLength},
		{"signature one byte long", goodKey, b64(append(append([]byte{}, sig...), 0)), ReasonSignatureLength},
		{"empty signature", goodKey, "", ReasonSignatureLength},
		{"signature changed", goodKey, b64(flipBit(sig, 0)), ReasonSignatureInvalid},
		{"key changed", b64(flipBit(key, 43)), goodSig, ReasonSignatureInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := Verify(message, []byte("{"+members("k1", EdDSA, tc.publicKey, tc.signature)+"}"))
			if result.Verified != (tc.reason == "") || result.Reason != tc.reason {
				t.Fatalf("got %+v, want reason %q", result, tc.reason)
			}
		})
	}
}

// TestVerifyEnvelopeHoldsHandBuiltEnvelopesToTheRules: an Envelope that did not come from the parser cannot go
// around the strict rules.
func TestVerifyEnvelopeHoldsHandBuiltEnvelopesToTheRules(t *testing.T) {
	message, _ := eddsaVectorMessages(t)
	good := Entry{KeyID: "k1", Algorithm: EdDSA, PublicKey: goodKey, Signature: goodSig}
	if result := VerifyEnvelope(message, Envelope{Entry: good}); !result.Verified {
		t.Fatalf("control: %+v", result)
	}
	with := func(change func(*Entry)) Entry {
		e := good
		change(&e)
		return e
	}
	cases := []struct {
		name   string
		env    Envelope
		reason Reason
		rule   int
	}{
		{"zero envelope", Envelope{}, ReasonEnvelopeKeyIDEmpty, 5},
		{"empty key id", Envelope{Entry: with(func(e *Entry) { e.KeyID = "" })}, ReasonEnvelopeKeyIDEmpty, 5},
		{"key id that is not UTF-8", Envelope{Entry: with(func(e *Entry) { e.KeyID = "k\xff" })}, ReasonEnvelopeLoneSurrogate, 5},
		{"signature with a newline", Envelope{Entry: with(func(e *Entry) { e.Signature = goodSig[:40] + "\n" + goodSig[40:] })},
			ReasonEnvelopeBase64NotCanonical, 6},
		{"URL-safe key", Envelope{Entry: with(func(e *Entry) { e.PublicKey = strings.ReplaceAll(goodKey, "/", "_") })},
			ReasonEnvelopeBase64NotCanonical, 6},
		{"five additional signatures", Envelope{Entry: good, Additional: []Entry{good, good, good, good, good}},
			ReasonEnvelopeAdditionalTooMany, 7},
		{"additional signatures under another top level",
			Envelope{Entry: with(func(e *Entry) { e.Algorithm = MLDSA65Ed25519 }), Additional: []Entry{good}},
			ReasonEnvelopeAdditionalTopLevel, 7},
		{"additional entry with an empty key id", Envelope{Entry: good, Additional: []Entry{with(func(e *Entry) { e.KeyID = "" })}},
			ReasonEnvelopeKeyIDEmpty, 7},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := VerifyEnvelope(message, tc.env)
			if result.Verified || result.Reason != tc.reason || result.Rule != tc.rule || len(result.Candidates) != 0 {
				t.Fatalf("got %+v, want %s under rule %d", result, tc.reason, tc.rule)
			}
		})
	}
}

// TestVerifyTakesTheManifestBytesAsTheyAre: there is no canonicalisation. Any change to the bytes, also one that
// leaves the YAML's meaning alone, is another message (R6).
func TestVerifyTakesTheManifestBytesAsTheyAre(t *testing.T) {
	message, _ := eddsaVectorMessages(t)
	envelope := []byte(goodEnvelope)
	if !Verify(message, envelope).Verified {
		t.Fatal("control does not verify")
	}
	text := string(message)
	for name, changed := range map[string]string{
		"trailing newline added":   text + "\n",
		"trailing newline removed": strings.TrimSuffix(text, "\n"),
		"CRLF line endings":        strings.ReplaceAll(text, "\n", "\r\n"),
		"byte order mark":          "\uFEFF" + text,
		"trailing space":           strings.Replace(text, "\n", " \n", 1),
		"empty":                    "",
	} {
		if result := Verify([]byte(changed), envelope); result.Verified || result.Reason != ReasonSignatureInvalid {
			t.Errorf("%s: %+v", name, result)
		}
	}
	if result := Verify(nil, envelope); result.Verified {
		t.Error("a nil manifest verifies")
	}
}

// TestConstructionsRefuseRowsThatDoNotAddUp: a construction called with a row whose lengths are inconsistent
// returns false and does not panic. Production rows are consistent; this guards the dispatch against a bad row.
func TestConstructionsRefuseRowsThatDoNotAddUp(t *testing.T) {
	message, _ := eddsaVectorMessages(t)
	key := decodeBase64(t, "key", goodKey)
	sig := decodeBase64(t, "sig", goodSig)
	eddsa, _ := Lookup(EdDSA)
	hybrid, _ := Lookup(MLDSA65Ed25519)
	long := eddsa
	long.PublicKeyLen, long.SignatureLen = 45, 65
	badPrefix := eddsa
	badPrefix.SPKIPrefixHex = "zz"
	unknown := eddsa
	unknown.Construction = "rsa-pss"
	otherSet := hybrid
	otherSet.Params.MLDSAParameterSet = "ML-DSA-44"
	shortParts := hybrid
	shortParts.Params.MLDSAPublicKeyLen, shortParts.Params.MLDSASignatureLen = 1951, 3308
	longLabel := hybrid
	longLabel.Params.Label = strings.Repeat("L", 256)
	for name, tc := range map[string]struct {
		row      Row
		key, sig []byte
		known    bool
	}{
		"Ed25519 row with a 33-byte key":   {long, append(append([]byte{}, key...), 0), append(append([]byte{}, sig...), 0), true},
		"prefix that is not hex":           {badPrefix, key, sig, true},
		"unknown construction":             {unknown, key, sig, false},
		"hybrid row with ML-DSA-44":        {otherSet, make([]byte, 2005), make([]byte, 3373), true},
		"hybrid row with short components": {shortParts, hybridKeyOfLength(t, 2005), make([]byte, 3373), true},
		"hybrid row with a long label":     {longLabel, hybridKeyOfLength(t, 2005), make([]byte, 3373), true},
		"hybrid row, all-zero key":         {hybrid, hybridKeyOfLength(t, 2005), make([]byte, 3373), true},
	} {
		valid, known := runConstruction(tc.row, tc.key, message, tc.sig)
		if valid || known != tc.known {
			t.Errorf("%s: valid %v, known %v", name, valid, known)
		}
	}
}

// hybridKeyOfLength returns the hybrid prefix followed by zero bytes, n bytes in all.
func hybridKeyOfLength(t testing.TB, n int) []byte {
	t.Helper()
	row, _ := Lookup(MLDSA65Ed25519)
	prefix, _ := row.spkiPrefix()
	return append(prefix, make([]byte, n-len(prefix))...)
}

// TestValidPublicKey: the encoding check an allowlist reader uses.
func TestValidPublicKey(t *testing.T) {
	hybrid := readHybridVectors(t).Vectors[0].PublicKey
	key := decodeBase64(t, "key", goodKey)
	for _, tc := range []struct {
		algorithm, publicKey string
		want                 bool
	}{
		{EdDSA, goodKey, true},
		{MLDSA65Ed25519, hybrid, true},
		{EdDSA, hybrid, false},
		{MLDSA65Ed25519, goodKey, false},
		{"eddsa", goodKey, false},
		{"", goodKey, false},
		{EdDSA, "", false},
		{EdDSA, strings.TrimRight(goodKey, "="), false},
		{EdDSA, strings.ReplaceAll(goodKey, "/", "_"), false},
		{EdDSA, goodKey + "\n", false},
		{EdDSA, base64Std(key[:43]), false},
		{EdDSA, base64Std(key[12:]), false},
	} {
		if got := ValidPublicKey(tc.algorithm, tc.publicKey); got != tc.want {
			t.Errorf("ValidPublicKey(%q, %.20q...) = %v, want %v", tc.algorithm, tc.publicKey, got, tc.want)
		}
	}
}

// TestEd25519EdgeCasesArePinned pins what this build does with the Ed25519 inputs on which libraries differ
// (RFC-0032 §13), so that a change in the library is seen. The spec gives no vectors for them; the proposed ones
// are in conformance/proposed/vectors/signature/eddsa-edge-cases.json.
func TestEd25519EdgeCasesArePinned(t *testing.T) {
	row, _ := Lookup(EdDSA)
	prefix, _ := row.spkiPrefix()
	message, _ := eddsaVectorMessages(t)
	key := decodeBase64(t, "key", goodKey)
	sig := decodeBase64(t, "sig", goodSig)

	// A signature whose S is not below the group order is refused: RFC 8032 §5.1.7 requires 0 <= S < L. Adding L
	// to S gives the same scalar modulo L, so a verifier without the range check would accept it.
	order := mustHex(t, "edd3f55c1a631258d69cf7a2def9de1400000000000000000000000000000010")
	nonCanonical := append([]byte{}, sig...)
	carry := 0
	for i := 0; i < 32; i++ {
		sum := int(nonCanonical[32+i]) + int(order[i]) + carry
		nonCanonical[32+i] = byte(sum)
		carry = sum >> 8
	}
	if carry != 0 {
		t.Fatal("the test signature's S plus L does not fit 32 bytes; choose another signature")
	}
	if valid, _ := runConstruction(row, key, message, nonCanonical); valid {
		t.Error("a signature with S >= L verifies")
	}

	// A small-order public key decodes as a point, and RFC 8032 §5.1.7 does not refuse it. With the identity as the
	// key and as R, and S = 0, the verification equation holds for every message. This build follows the RFC, as
	// OpenSSL does; Node refuses the key. The result is a signature that is valid and whose key nobody
	// allowlists, so it cannot raise a tier above known.
	identity := mustHex(t, "0100000000000000000000000000000000000000000000000000000000000000")
	weakKey := append(append([]byte{}, prefix...), identity...)
	weakSig := append(append([]byte{}, identity...), make([]byte, 32)...)
	for _, m := range [][]byte{message, []byte("any other manifest"), nil} {
		if valid, _ := runConstruction(row, weakKey, m, weakSig); !valid {
			t.Error("the library now refuses the identity key: update the finding on Ed25519 edge cases")
		}
	}

	// A non-canonical encoding of that key is where the library leaves RFC 8032. §5.1.3 says that decoding fails
	// when y is not below p = 2^255 - 19, and when x is 0 and the sign bit is 1. Go decodes both as the identity,
	// and so does the OpenSSL command line. Only small-order points have such an encoding and a known signature,
	// and no allowlist holds one, so the result cannot rise above known. It is pinned here so that a change in the
	// library is seen.
	for name, encoding := range map[string]string{
		"y = p + 1":                   "eeffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f",
		"x = 0 with the sign bit set": "0100000000000000000000000000000000000000000000000000000000000080",
	} {
		nonCanonicalKey := append(append([]byte{}, prefix...), mustHex(t, encoding)...)
		if valid, _ := runConstruction(row, nonCanonicalKey, message, weakSig); !valid {
			t.Errorf("the library now refuses the identity encoded as %s: update the finding on Ed25519 edge cases", name)
		}
	}
}
