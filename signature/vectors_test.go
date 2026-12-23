package signature

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

// signatureVector is one entry of a file under conformance/upstream/vectors/signature/.
type signatureVector struct {
	Name         string `json:"name"`
	Algorithm    string `json:"algorithm"`
	Construction string `json:"construction"`
	ContextB64   string `json:"context_b64"`
	MessageB64   string `json:"message_b64"`
	PublicKey    string `json:"public_key"`
	Signature    string `json:"signature"`
	Expect       string `json:"expect"`
	Source       string `json:"source"`
}

func decodeBase64(t testing.TB, name, s string) []byte {
	t.Helper()
	b, err := base64.StdEncoding.Strict().DecodeString(s)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return b
}

// envelopeFor writes an envelope with one signature, as a signer would.
func envelopeFor(entry Entry) []byte {
	return []byte(`{"key_id":"` + entry.KeyID + `","algorithm":"` + entry.Algorithm + `","public_key":"` + entry.PublicKey +
		`","signature":"` + entry.Signature + `"}`)
}

// checkEdDSAVector runs one Ed25519 vector and reports whether the result is the expected one. The vector goes
// through the construction, as the vector files define, and through Verify with an envelope around it, which must
// agree.
func checkEdDSAVector(t *testing.T, v signatureVector) bool {
	t.Helper()
	row, registered := Lookup(v.Algorithm)
	if !registered || row.Construction != v.Construction || v.Algorithm != EdDSA {
		t.Errorf("%s: algorithm %q with construction %q is not the EdDSA row", v.Name, v.Algorithm, v.Construction)
		return false
	}
	message := decodeBase64(t, v.Name, v.MessageB64)
	want := v.Expect == "valid"
	if v.Expect != "valid" && v.Expect != "invalid" {
		t.Errorf("%s: unknown expectation %q", v.Name, v.Expect)
		return false
	}
	got, known := runConstruction(row, decodeBase64(t, v.Name, v.PublicKey), message, decodeBase64(t, v.Name, v.Signature))
	if !known || got != want {
		t.Errorf("%s: the construction returned %v, want %v", v.Name, got, want)
		return false
	}
	result := Verify(message, envelopeFor(Entry{KeyID: "k", Algorithm: v.Algorithm, PublicKey: v.PublicKey, Signature: v.Signature}))
	if result.Verified != want || len(result.Candidates) != 1 {
		t.Errorf("%s: Verify = %+v, want verified %v", v.Name, result, want)
		return false
	}
	return true
}

// TestConformanceEdDSAVectors runs the upstream Ed25519 vectors: 5 of 5.
func TestConformanceEdDSAVectors(t *testing.T) {
	var file struct {
		SchemaNote string            `json:"$schema_note"`
		Generated  string            `json:"generated"`
		RFC        string            `json:"rfc"`
		Vectors    []signatureVector `json:"vectors"`
	}
	readJSON(t, upstream+"/vectors/signature/eddsa.json", &file)
	const total = 5
	passed := 0
	for _, v := range file.Vectors {
		if checkEdDSAVector(t, v) {
			passed++
		}
	}
	t.Logf("EdDSA vectors: %d of %d passed", passed, len(file.Vectors))
	if len(file.Vectors) != total || passed != total {
		t.Fatalf("EdDSA vectors: %d of %d passed, want %d of %d", passed, len(file.Vectors), total, total)
	}
}

// TestConformanceDispatchSyntheticRow runs the upstream dispatch test: 3 of 3. It proves that the algorithm name
// selects the row, that a name outside the production table is refused, and that the lengths enforced are the
// row's and not constants of the code.
func TestConformanceDispatchSyntheticRow(t *testing.T) {
	var file struct {
		SchemaNote     string          `json:"$schema_note"`
		Generated      string          `json:"generated"`
		RFC            string          `json:"rfc"`
		TestRow        registryRowJSON `json:"test_only_registry_row"`
		ProductionFile string          `json:"production_registry_file"`
		Candidate      struct {
			KeyID     string `json:"key_id"`
			Algorithm string `json:"algorithm"`
			PublicKey string `json:"public_key"`
			Signature string `json:"signature"`
		} `json:"candidate"`
		MessageB64 string `json:"message_b64"`
		Cases      []struct {
			Name   string `json:"name"`
			Table  string `json:"table"`
			Expect string `json:"expect"`
			Note   string `json:"note"`
		} `json:"cases"`
	}
	readJSON(t, upstream+"/vectors/signature/dispatch-synthetic-row.json", &file)
	message := decodeBase64(t, "message", file.MessageB64)
	env := Envelope{Entry: Entry{KeyID: file.Candidate.KeyID, Algorithm: file.Candidate.Algorithm,
		PublicKey: file.Candidate.PublicKey, Signature: file.Candidate.Signature}}
	testRow := file.TestRow.row()
	if _, registered := Lookup(testRow.Name); registered {
		t.Fatalf("the test-only row %q is in the production table", testRow.Name)
	}
	shortRow := testRow
	shortRow.SignatureLen = 63
	// A test table has no self-test of its own; its rows count as implemented.
	always := func(Row) bool { return true }
	tables := map[string]verifier{
		"verifies-under-test-table":                  {table: []Row{testRow}, implemented: always},
		"refused-under-production-table":             production,
		"refused-on-length-under-mutated-test-table": {table: []Row{shortRow}, implemented: always},
	}
	wantReason := map[string]Reason{
		"verifies-under-test-table":                  "",
		"refused-under-production-table":             ReasonAlgorithmUnregistered,
		"refused-on-length-under-mutated-test-table": ReasonSignatureLength,
	}
	const total = 3
	passed := 0
	for _, c := range file.Cases {
		v, known := tables[c.Name]
		if !known {
			t.Errorf("%s: the case is not known to this test", c.Name)
			continue
		}
		result := v.verify(message, env)
		if want := c.Expect == "valid"; result.Verified != want || result.Reason != wantReason[c.Name] {
			t.Errorf("%s: got %+v, want verified %v with reason %q", c.Name, result, want, wantReason[c.Name])
			continue
		}
		passed++
	}
	t.Logf("dispatch vectors: %d of %d passed", passed, len(file.Cases))
	if len(file.Cases) != total || passed != total {
		t.Fatalf("dispatch vectors: %d of %d passed, want %d of %d", passed, len(file.Cases), total, total)
	}
}

// hybridVectorFile is conformance/upstream/vectors/signature/ml-dsa-65-ed25519.json.
type hybridVectorFile struct {
	SchemaNote  string          `json:"$schema_note"`
	Generated   string          `json:"generated"`
	RFC         string          `json:"rfc"`
	Status      string          `json:"status"`
	ProposedRow registryRowJSON `json:"proposed_registry_row"`
	Constants   struct {
		Prefix          string `json:"prefix"`
		PreHash         string `json:"pre_hash"`
		Traditional     string `json:"traditional_algorithm"`
		TraditionalKey  int    `json:"traditional_public_key_len"`
		TraditionalSign int    `json:"traditional_signature_len"`
	} `json:"construction_constants"`
	Keys         string            `json:"keys"`
	VerifiedWith string            `json:"verified_with"`
	Vectors      []signatureVector `json:"vectors"`
}

func readHybridVectors(t testing.TB) hybridVectorFile {
	t.Helper()
	var file hybridVectorFile
	readJSON(t, upstream+"/vectors/signature/ml-dsa-65-ed25519.json", &file)
	return file
}

// TestConformanceHybridVectors runs the upstream ML-DSA-65-Ed25519 vectors: 26 of 26.
//
// A vector carries the application context to run the construction with. That is a test input: the production
// verifier always uses the row's context and cannot be given another. So each vector runs through the construction
// with a copy of the row that has the vector's context, and the vectors under the row's own context also run
// through Verify, which must agree. The RFC 10073 Appendix E vectors, under other contexts, are the oracle for the
// message representative that this repository's authors did not write.
func TestConformanceHybridVectors(t *testing.T) {
	file := readHybridVectors(t)
	production, _ := Lookup(MLDSA65Ed25519)
	if file.ProposedRow.row() != production {
		t.Fatalf("the row in the vector file differs from the table:\n file  %+v\n table %+v", file.ProposedRow.row(), production)
	}
	if file.Constants.Prefix != compositePrefix || file.Constants.TraditionalKey != 32 || file.Constants.TraditionalSign != 64 {
		t.Fatalf("the construction constants in the vector file differ: %+v", file.Constants)
	}
	if !Implemented(MLDSA65Ed25519) {
		t.Fatal("ML-DSA-65-Ed25519 is not implemented in this build: the self-test failed")
	}
	const total = 26
	passed, underRowContext := 0, 0
	for _, v := range file.Vectors {
		if v.Algorithm != MLDSA65Ed25519 || v.Construction != production.Construction {
			t.Errorf("%s: algorithm %q with construction %q is not the hybrid row", v.Name, v.Algorithm, v.Construction)
			continue
		}
		if v.Expect != "valid" && v.Expect != "invalid" {
			t.Errorf("%s: unknown expectation %q", v.Name, v.Expect)
			continue
		}
		want := v.Expect == "valid"
		message := decodeBase64(t, v.Name, v.MessageB64)
		row := production
		row.Params.Context = string(decodeBase64(t, v.Name, v.ContextB64))
		got, known := runConstruction(row, decodeBase64(t, v.Name, v.PublicKey), message, decodeBase64(t, v.Name, v.Signature))
		if !known || got != want {
			t.Errorf("%s: the construction returned %v, want %v", v.Name, got, want)
			continue
		}
		if row.Params.Context == production.Params.Context {
			underRowContext++
			result := Verify(message, envelopeFor(Entry{KeyID: "k", Algorithm: v.Algorithm, PublicKey: v.PublicKey, Signature: v.Signature}))
			if result.Verified != want || len(result.Candidates) != 1 || !result.Candidates[0].QuantumSafe {
				t.Errorf("%s: Verify = %+v, want verified %v", v.Name, result, want)
				continue
			}
		} else if want {
			// A signature that is valid under another context must not verify in production.
			result := Verify(message, envelopeFor(Entry{KeyID: "k", Algorithm: v.Algorithm, PublicKey: v.PublicKey, Signature: v.Signature}))
			if result.Verified || result.Reason != ReasonSignatureInvalid {
				t.Errorf("%s: valid under the context %q, and Verify = %+v", v.Name, row.Params.Context, result)
				continue
			}
		}
		passed++
	}
	t.Logf("ML-DSA-65-Ed25519 vectors: %d of %d passed (%d under the KCP context)", passed, len(file.Vectors), underRowContext)
	if len(file.Vectors) != total || passed != total {
		t.Fatalf("ML-DSA-65-Ed25519 vectors: %d of %d passed, want %d of %d", passed, len(file.Vectors), total, total)
	}
}

// TestHybridVectorsTellANDFromOR names what each rejection in the vector file proves, so that a failure says which
// property broke (RFC-0033 §4.4, C26).
func TestHybridVectorsTellANDFromOR(t *testing.T) {
	file := readHybridVectors(t)
	byName := map[string]signatureVector{}
	for _, v := range file.Vectors {
		byName[v.Name] = v
	}
	row, _ := Lookup(MLDSA65Ed25519)
	positive := byName["kcp-valid"]
	message := decodeBase64(t, "kcp-valid", positive.MessageB64)
	publicKey := decodeBase64(t, "kcp-valid", positive.PublicKey)
	sig := decodeBase64(t, "kcp-valid", positive.Signature)
	if valid, _ := runConstruction(row, publicKey, message, sig); !valid {
		t.Fatal("the positive vector does not verify")
	}
	mldsaLen := row.Params.MLDSASignatureLen
	prefix, _ := row.spkiPrefix()

	// Every single-bit change in either half of the signature or of the key must be refused. A verifier that
	// checked one component only would accept one of the two signature cases.
	for name, at := range map[string]int{"first ML-DSA byte": 0, "last ML-DSA byte": mldsaLen - 1,
		"first Ed25519 byte": mldsaLen, "last Ed25519 byte": len(sig) - 1} {
		if valid, _ := runConstruction(row, publicKey, message, flipBit(sig, at)); valid {
			t.Errorf("signature with the %s changed verifies", name)
		}
	}
	for name, at := range map[string]int{"first ML-DSA key byte": len(prefix), "last Ed25519 key byte": len(publicKey) - 1} {
		if valid, _ := runConstruction(row, flipBit(publicKey, at), message, sig); valid {
			t.Errorf("key with the %s changed verifies", name)
		}
	}

	// A component presented alone, under either algorithm name, is refused.
	edKey := append(mustHex(t, "302a300506032b6570032100"), publicKey[len(publicKey)-32:]...)
	alone := Entry{KeyID: "k", Algorithm: EdDSA, PublicKey: base64.StdEncoding.EncodeToString(edKey),
		Signature: base64.StdEncoding.EncodeToString(sig[mldsaLen:])}
	if result := Verify(message, envelopeFor(alone)); result.Verified || result.Reason != ReasonSignatureInvalid {
		t.Errorf("the Ed25519 component presented as an EdDSA signature: %+v", result)
	}
	// The same signature labelled with the other algorithm fails on the encoding, before any cryptography.
	relabelled := Entry{KeyID: "k", Algorithm: EdDSA, PublicKey: positive.PublicKey, Signature: positive.Signature}
	if result := Verify(message, envelopeFor(relabelled)); result.Verified || result.Reason != ReasonPublicKeyEncoding {
		t.Errorf("a hybrid signature labelled EdDSA: %+v", result)
	}
	eddsa := Entry{KeyID: "k", Algorithm: MLDSA65Ed25519, PublicKey: goodKey, Signature: goodSig}
	if result := Verify(message, envelopeFor(eddsa)); result.Verified || result.Reason != ReasonPublicKeyEncoding {
		t.Errorf("an EdDSA signature labelled ML-DSA-65-Ed25519: %+v", result)
	}
}

func mustHex(t testing.TB, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestMessageRepresentative checks the builder of M' against the worked examples of RFC 10073 Appendix D, which
// use another composite's label, and against the layout RFC-0033 §4.1 gives for the KCP row.
func TestMessageRepresentative(t *testing.T) {
	message := mustHex(t, "00010203040506070809")
	const label = "COMPSIG-MLDSA65-ECDSA-P256-SHA512"
	const prefixAndLabel = "436f6d706f73697465416c676f726974686d5369676e61747572657332303235" +
		"434f4d505349472d4d4c44534136352d45434453412d503235362d534841353132"
	const digest = "0f89ee1fcb7b0a4f7809d1267a029719004c5a5e5ec323a7c3523a20974f9a3f" +
		"202f56fadba4cd9e8d654ab9f2e96dc5c795ea176fa20ede8d854c342f903533"
	for _, tc := range []struct{ context, want string }{
		{"", prefixAndLabel + "00" + digest},
		{string(mustHex(t, "0813061205162623")), prefixAndLabel + "08" + "0813061205162623" + digest},
	} {
		got, ok := messageRepresentative(label, tc.context, message)
		if !ok || hex.EncodeToString(got) != tc.want {
			t.Errorf("context %x:\n got  %x\n want %s", tc.context, got, tc.want)
		}
	}
	row, _ := Lookup(MLDSA65Ed25519)
	got, ok := messageRepresentative(row.Params.Label, row.Params.Context, []byte("manifest"))
	if !ok || len(got) != 146 || got[62] != 0x13 || string(got[:32]) != "CompositeAlgorithmSignatures2025" ||
		string(got[32:62]) != "COMPSIG-MLDSA65-Ed25519-SHA512" || string(got[63:82]) != "KCP-MANIFEST-SIG-V1" {
		t.Errorf("the KCP representative has the wrong layout: %d bytes, %q", len(got), got)
	}
	if _, ok := messageRepresentative(row.Params.Label, strings.Repeat("x", 256), nil); ok {
		t.Error("a context of 256 bytes does not fit the length byte and must be refused")
	}
	if _, ok := messageRepresentative(row.Params.Label, strings.Repeat("x", 255), nil); !ok {
		t.Error("a context of 255 bytes must be accepted")
	}
}

// TestSelfTestVectorsEqualUpstream proves that the known-answer constants in the code are the upstream vectors
// they claim to be.
func TestSelfTestVectorsEqualUpstream(t *testing.T) {
	byName := map[string]signatureVector{}
	for _, v := range readHybridVectors(t).Vectors {
		byName[v.Name] = v
	}
	positive, emptyContext := byName["kcp-valid"], byName["mldsa-primitive-context-empty"]
	if positive.Expect != "valid" || emptyContext.Expect != "invalid" {
		t.Fatal("the upstream vectors do not have the expected results")
	}
	if selfTestHybridMessage != positive.MessageB64 || selfTestHybridPublicKey != positive.PublicKey ||
		selfTestHybridSignature != positive.Signature {
		t.Error("the positive self-test vector differs from upstream's kcp-valid")
	}
	if selfTestHybridMessage != emptyContext.MessageB64 || selfTestHybridPublicKey != emptyContext.PublicKey ||
		selfTestHybridEmptyPrimitiveContext != emptyContext.Signature {
		t.Error("the negative self-test vector differs from upstream's mldsa-primitive-context-empty")
	}
}

// TestImplemented: both registered algorithms pass their self-test in this build, and each self-test fails when
// its answer is wrong.
func TestImplemented(t *testing.T) {
	for _, name := range []string{EdDSA, MLDSA65Ed25519} {
		if !Implemented(name) {
			t.Errorf("Implemented(%q) is false", name)
		}
	}
	if !selfTestEd25519() || !selfTestComposite() {
		t.Fatal("a self-test fails when run directly")
	}
	if runSelfTest(func() bool { panic("library missing") }) {
		t.Error("a self-test that panics must count as failed")
	}
}

// upstreamManifestKey is the public key of upstream's own manifest signature, key id cantara-repos-2026.
const upstreamManifestKey = "MCowBQYDK2VwAyEAuipgusnqU9vjf3p2yPVLD/DmERT6tBbLOqEETdxAhMU="

func readFile(t testing.TB, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestCorpusUpstreamManifestVerifies: upstream's signature of its own knowledge.yaml is valid over the bytes of the
// copy in the corpus, with the key the envelope carries, and stops being valid when one byte changes.
//
// The envelope is the one upstream committed right after the tag v0.34.0 (testdata/upstream-resigned). The envelope
// at the tag is stale; TestCorpusUpstreamSignatureAtTagIsStale pins that.
func TestCorpusUpstreamManifestVerifies(t *testing.T) {
	manifest := readFile(t, "../testdata/corpus/upstream/knowledge.yaml")
	sigFile := readFile(t, "testdata/upstream-resigned/knowledge.yaml.sig")
	result := Verify(manifest, sigFile)
	if !result.Verified || len(result.Candidates) != 1 {
		t.Fatalf("upstream's manifest does not verify: %+v", result)
	}
	want := Candidate{Position: 0, KeyID: "cantara-repos-2026", Algorithm: EdDSA, PublicKey: upstreamManifestKey,
		Registered: true, Implemented: true, QuantumSafe: false, Status: StatusVerified}
	if result.Candidates[0] != want {
		t.Fatalf("candidate %+v, want %+v", result.Candidates[0], want)
	}
	for _, at := range []int{0, len(manifest) / 2, len(manifest) - 1} {
		if changed := Verify(flipBit(manifest, at), sigFile); changed.Verified || changed.Reason != ReasonSignatureInvalid {
			t.Errorf("the manifest with byte %d changed: %+v", at, changed)
		}
	}
	// R6, bytes are bytes: the same text with other line endings is another message.
	crlf := []byte(strings.ReplaceAll(string(manifest), "\n", "\r\n"))
	if changed := Verify(crlf, sigFile); changed.Verified {
		t.Error("the manifest with CRLF line endings verifies")
	}
}

// TestResignedEnvelopeIsTheFileOfItsProvenance recomputes the SHA-256 that
// testdata/upstream-resigned/PROVENANCE.md states for the copied envelope, so that an edit to the copy is seen.
func TestResignedEnvelopeIsTheFileOfItsProvenance(t *testing.T) {
	const want = "6f25e594ba10670cae7c7e03b1c26951764f3b098d175998f86a2b95e907afb1"
	sum := sha256.Sum256(readFile(t, "testdata/upstream-resigned/knowledge.yaml.sig"))
	if got := hex.EncodeToString(sum[:]); got != want {
		t.Fatalf("the copied envelope has the SHA-256 %s, its provenance says %s", got, want)
	}
	if provenance := string(readFile(t, "testdata/upstream-resigned/PROVENANCE.md")); !strings.Contains(provenance, want) {
		t.Fatal("PROVENANCE.md does not state the SHA-256 this test checks")
	}
}

// TestCorpusUpstreamSignatureAtTagIsStale pins a defect of the pinned upstream release, so that it is seen and not
// worked around: at the tag v0.34.0, knowledge.yaml.sig is a well-formed envelope from the right key whose
// signature is not valid over knowledge.yaml. It is the signature of the previous commit's manifest; upstream
// signs after the push and tagged the commit before the signing commit. OpenSSL gives the same answer.
//
// When the corpus is pinned to a release whose envelope verifies, this test fails: delete it, and point
// TestCorpusUpstreamManifestVerifies at the corpus envelope.
func TestCorpusUpstreamSignatureAtTagIsStale(t *testing.T) {
	manifest := readFile(t, "../testdata/corpus/upstream/knowledge.yaml")
	sigFile := readFile(t, "../testdata/corpus/upstream/knowledge.yaml.sig")
	env, err := ParseEnvelope(sigFile)
	if err != nil {
		t.Fatalf("the envelope at the tag is malformed: %v", err)
	}
	if env.KeyID != "cantara-repos-2026" || env.Algorithm != EdDSA || env.PublicKey != upstreamManifestKey {
		t.Fatalf("the envelope at the tag is not from upstream's key: %+v", env.Entry)
	}
	result := Verify(manifest, sigFile)
	if result.Verified || result.Reason != ReasonSignatureInvalid {
		t.Fatalf("the envelope at the tag: %+v, want not verified with %s", result, ReasonSignatureInvalid)
	}
}

func base64Std(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
