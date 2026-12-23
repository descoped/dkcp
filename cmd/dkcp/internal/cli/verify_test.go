package cli

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/signature"
)

// verifyOutput is the --json output of verify as another program reads it.
type verifyOutput struct {
	File       string   `json:"file"`
	Envelope   string   `json:"envelope"`
	Verdict    string   `json:"verdict"`
	Reason     string   `json:"reason"`
	Rule       int      `json:"rule"`
	Message    string   `json:"message"`
	KeysGiven  int      `json:"keys_given"`
	Hints      []string `json:"hints"`
	Signatures []struct {
		Position            int    `json:"position"`
		KeyID               string `json:"key_id"`
		Algorithm           string `json:"algorithm"`
		PublicKey           string `json:"public_key"`
		PublicKeySHA256     string `json:"public_key_sha256"`
		QuantumSafe         bool   `json:"quantum_safe"`
		Status              string `json:"status"`
		Reason              string `json:"reason"`
		ValidForEnvelopeKey bool   `json:"valid_for_envelope_key"`
	} `json:"signatures"`
}

// verifyJSONOf runs verify --json and decodes its output.
func verifyJSONOf(t *testing.T, args ...string) (int, verifyOutput) {
	t.Helper()
	code, out, errOut := run(t, append([]string{"verify", "--json"}, args...)...)
	var doc verifyOutput
	dec := json.NewDecoder(strings.NewReader(out))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("%v\nstdout %q\nstderr %q", err, out, errOut)
	}
	return code, doc
}

// signed is a project whose manifest is signed with a new key of the
// algorithm, under the key id "acme-org-2026".
func signed(t *testing.T, algorithm string) {
	t.Helper()
	signedProject(t, algorithm)
	if code, _, errOut := run(t, "sign", "--key", "key.pem", "--key-id", "acme-org-2026"); code != ExitOK {
		t.Fatalf("sign: exit %d, stderr %q", code, errOut)
	}
}

// editEnvelope rewrites the envelope file through its JSON members.
func editEnvelope(t *testing.T, file string, edit func(envelope map[string]any)) {
	t.Helper()
	var envelope map[string]any
	if err := json.Unmarshal([]byte(readFile(t, file)), &envelope); err != nil {
		t.Fatal(err)
	}
	edit(envelope)
	data, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, file, string(data))
}

// TestVerifyFailsOnOneChangedByte flips one byte of the manifest, at the
// start, in the middle and at the end, for every algorithm.
func TestVerifyFailsOnOneChangedByte(t *testing.T) {
	for _, algorithm := range implementedAlgorithms() {
		t.Run(algorithm, func(t *testing.T) {
			signed(t, algorithm)
			original := readFile(t, "knowledge.yaml")
			for _, at := range []int{0, len(original) / 2, len(original) - 1} {
				changed := []byte(original)
				changed[at] ^= 0x01
				writeFile(t, "knowledge.yaml", string(changed))
				code, doc := verifyJSONOf(t, "--key", "key.pub")
				if code != ExitFindings || doc.Verdict != verdictNotVerified || doc.Reason != string(signature.ReasonSignatureInvalid) {
					t.Errorf("byte %d: exit %d, verdict %q, reason %q", at, code, doc.Verdict, doc.Reason)
				}
				if s := doc.Signatures[0]; s.Status != "failed" || s.Reason != string(signature.ReasonSignatureInvalid) || s.ValidForEnvelopeKey {
					t.Errorf("byte %d: signature %+v", at, s)
				}
			}
			// One more byte at the end, as an editor that adds a line end
			// would write it.
			writeFile(t, "knowledge.yaml", original+"\n")
			if code, _, _ := run(t, "verify", "--key", "key.pub"); code != ExitFindings {
				t.Errorf("an added line end: exit %d", code)
			}
			writeFile(t, "knowledge.yaml", original)
			if code, _, _ := run(t, "verify", "--key", "key.pub"); code != ExitOK {
				t.Errorf("the original bytes: exit %d", code)
			}
		})
	}
}

// TestVerifyFailsOnASwappedKey: the signature is valid, and it is by
// another key than the one given. Then the envelope is changed to carry the
// given key, and the signature is not valid for it.
func TestVerifyFailsOnASwappedKey(t *testing.T) {
	for _, algorithm := range implementedAlgorithms() {
		t.Run(algorithm, func(t *testing.T) {
			signed(t, algorithm)
			otherOut, _ := keygen(t, algorithm, "other")
			otherPublic := keygenOutput.FindStringSubmatch(otherOut)[3]

			code, doc := verifyJSONOf(t, "--key", "other.pub")
			if code != ExitFindings || doc.Verdict != verdictNotVerified || doc.Reason != CodeKeyNotMatched {
				t.Errorf("exit %d, verdict %q, reason %q", code, doc.Verdict, doc.Reason)
			}
			if s := doc.Signatures[0]; s.Status != verdictNotVerified || s.Reason != CodeKeyNotMatched || !s.ValidForEnvelopeKey {
				t.Errorf("signature %+v", s)
			}
			// The right key among several is enough.
			if code, _, _ := run(t, "verify", "--key", "other.pub", "--key", "key.pub"); code != ExitOK {
				t.Errorf("with both keys: exit %d", code)
			}

			editEnvelope(t, "knowledge.yaml.sig", func(e map[string]any) { e["public_key"] = otherPublic })
			code, doc = verifyJSONOf(t, "--key", "other.pub")
			if code != ExitFindings || doc.Reason != string(signature.ReasonSignatureInvalid) || doc.Signatures[0].Status != "failed" {
				t.Errorf("after the key in the envelope was replaced: exit %d, reason %q", code, doc.Reason)
			}
		})
	}
}

// TestVerifyFailsOnADamagedEnvelope cuts the envelope short and breaks its
// form in other ways. Each is exit 1 with the reason of the strict parsing
// rule, never a crash and never exit 2.
func TestVerifyFailsOnADamagedEnvelope(t *testing.T) {
	signed(t, signature.EdDSA)
	envelope := readFile(t, "knowledge.yaml.sig")
	for _, tc := range []struct {
		name, content string
		reason        signature.Reason
		rule          int
	}{
		{"cut in half", envelope[:len(envelope)/2], signature.ReasonEnvelopeNotJSON, 3},
		{"cut before the last brace", strings.TrimRight(envelope, "}\n"), signature.ReasonEnvelopeNotJSON, 3},
		{"empty", "", signature.ReasonEnvelopeNotJSON, 3},
		{"two envelopes", envelope + envelope, signature.ReasonEnvelopeNotJSON, 3},
		{"a byte order mark", "\ufeff" + envelope, signature.ReasonEnvelopeBOM, 2},
		{"a JSON array", "[" + envelope + "]", signature.ReasonEnvelopeNotObject, 4},
		{"larger than the limit", envelope + strings.Repeat(" ", signature.MaxEnvelopeSize), signature.ReasonEnvelopeTooLarge, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeFile(t, "knowledge.yaml.sig", tc.content)
			code, doc := verifyJSONOf(t, "--key", "key.pub")
			if code != ExitFindings || doc.Verdict != verdictNotVerified || doc.Reason != string(tc.reason) || doc.Rule != tc.rule || len(doc.Signatures) != 0 {
				t.Errorf("exit %d, verdict %q, reason %q, rule %d", code, doc.Verdict, doc.Reason, doc.Rule)
			}
			code, out, errOut := run(t, "verify", "--key", "key.pub")
			if code != ExitFindings || errOut != "" || !strings.HasSuffix(out, " ["+string(tc.reason)+"]\n") || !strings.HasPrefix(out, "knowledge.yaml: not verified: ") {
				t.Errorf("text: exit %d, stdout %q, stderr %q", code, out, errOut)
			}
		})
	}
}

func TestVerifyWithoutAnEnvelope(t *testing.T) {
	signedProject(t, signature.EdDSA)
	code, doc := verifyJSONOf(t, "--key", "key.pub")
	if code != ExitFindings || doc.Verdict != verdictNotVerified || doc.Reason != CodeEnvelopeMissing || doc.Envelope != "knowledge.yaml.sig" {
		t.Errorf("exit %d, %+v", code, doc)
	}
	code, out, errOut := run(t, "verify", "--key", "key.pub")
	if want := "knowledge.yaml: not verified: there is no signature envelope at knowledge.yaml.sig [envelope_missing]\n"; code != ExitFindings || out != want || errOut != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

// TestVerifyASymbolicLinkToNothingIsNotAMissingEnvelope: something is at
// the envelope's place and cannot be read. That is exit code 2 with
// file_unreadable; "there is no envelope" would be an answer about the
// manifest that nothing supports. The same holds for the manifest and for
// a key file.
func TestVerifyASymbolicLinkToNothingIsNotAMissingEnvelope(t *testing.T) {
	signed(t, signature.EdDSA)
	if !symlink(t, "nothing-here", "dangling") {
		t.Skip("no symbolic link on this system")
	}
	for _, args := range [][]string{
		{"verify", "--key", "key.pub", "--sig", "dangling"},
		{"verify", "--sig", "dangling"},
		{"verify", "--key", "key.pub", "dangling"},
		{"verify", "--key", "dangling"},
		{"sign", "--key", "dangling"},
		{"sign", "--key", "key.pem", "dangling"},
		{"validate", "dangling"},
		{"hash", "--check", "dangling"},
	} {
		code, out, errOut := run(t, args...)
		want := "dangling: a symbolic link to a file that does not exist [" + CodeFileUnreadable + "]\n"
		if code != ExitUsage || out != "" || !strings.HasSuffix(errOut, want) {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out, errOut)
		}
	}
	// The default place of the envelope, too.
	if err := os.Remove("knowledge.yaml.sig"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("nothing-here", "knowledge.yaml.sig"); err != nil {
		t.Fatal(err)
	}
	var doc refusalJSON
	code, out, _ := run(t, "verify", "--key", "key.pub", "--json")
	if err := json.Unmarshal([]byte(out), &doc); err != nil || code != ExitUsage || doc.Error != CodeFileUnreadable {
		t.Errorf("--json: exit %d, stdout %q", code, out)
	}
	// With no file and no link there, the answer is "no envelope".
	if err := os.Remove("knowledge.yaml.sig"); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := run(t, "verify", "--key", "key.pub"); code != ExitFindings || !strings.HasSuffix(out, " ["+CodeEnvelopeMissing+"]\n") {
		t.Errorf("no envelope: exit %d, stdout %q", code, out)
	}
}

// TestVerifyWithoutAKeyGivesNoVerdict: the structure is reported, nothing
// is called verified, and the exit code is 1.
func TestVerifyWithoutAKeyGivesNoVerdict(t *testing.T) {
	for _, algorithm := range implementedAlgorithms() {
		t.Run(algorithm, func(t *testing.T) {
			signed(t, algorithm)
			code, doc := verifyJSONOf(t)
			if code != ExitFindings || doc.Verdict != verdictNone || doc.Reason != CodeNoKeyGiven || doc.KeysGiven != 0 {
				t.Errorf("exit %d, verdict %q, reason %q", code, doc.Verdict, doc.Reason)
			}
			s := doc.Signatures[0]
			if s.KeyID != "acme-org-2026" || s.Algorithm != algorithm || s.Status != verdictNotVerified || s.Reason != CodeNoKeyGiven || !s.ValidForEnvelopeKey {
				t.Errorf("signature %+v", s)
			}
			if row, _ := signature.Lookup(algorithm); s.QuantumSafe != row.QuantumSafe || s.PublicKeySHA256 != signature.Fingerprint(s.PublicKey) {
				t.Errorf("quantum_safe %v, sha256 %q", s.QuantumSafe, s.PublicKeySHA256)
			}
			code, out, _ := run(t, "verify")
			if code != ExitFindings || strings.Contains(out, ": verified") || !strings.Contains(out, "knowledge.yaml: no verdict: ") || !strings.HasSuffix(out, " ["+CodeNoKeyGiven+"]\n") {
				t.Errorf("text: exit %d, stdout %q", code, out)
			}
		})
	}
}

// TestVerifyReportsAnUnsupportedSignature: an additional signature in an
// algorithm that is not registered is listed as unsupported, with its
// reason, and does not count either way (SPEC 16.2a).
func TestVerifyReportsAnUnsupportedSignature(t *testing.T) {
	signed(t, signature.EdDSA)
	editEnvelope(t, "knowledge.yaml.sig", func(e map[string]any) {
		e["additional_signatures"] = []any{map[string]any{
			"key_id": "acme-org-2030", "algorithm": "Future-Algorithm", "public_key": "AAAA", "signature": "AAAA",
		}}
	})
	code, doc := verifyJSONOf(t, "--key", "key.pub")
	if code != ExitOK || doc.Verdict != verdictVerified || len(doc.Signatures) != 2 {
		t.Fatalf("exit %d, %+v", code, doc)
	}
	if s := doc.Signatures[1]; s.Position != 1 || s.Status != "unsupported" || s.Reason != string(signature.ReasonAlgorithmUnregistered) || s.ValidForEnvelopeKey {
		t.Errorf("the additional signature: %+v", s)
	}
	_, out, _ := run(t, "verify", "--key", "key.pub")
	if !strings.Contains(out, "signature 1: key_id \"acme-org-2030\" algorithm Future-Algorithm key sha256:") ||
		!strings.Contains(out, ": unsupported ["+string(signature.ReasonAlgorithmUnregistered)+"]\n") {
		t.Errorf("text: %q", out)
	}
	// An unsupported signature alone verifies nothing: the key that would
	// match it is never tried.
	editEnvelope(t, "knowledge.yaml.sig", func(e map[string]any) { e["algorithm"] = "Future-Algorithm"; delete(e, "additional_signatures") })
	if code, doc := verifyJSONOf(t, "--key", "key.pub"); code != ExitFindings || doc.Verdict != verdictNotVerified || doc.Signatures[0].Status != "unsupported" {
		t.Errorf("an unsupported top level: exit %d, %+v", code, doc)
	}
}

// TestVerifyOneFailedSignatureFailsTheEnvelope: the top-level signature is
// valid and by the given key, and an additional signature is not valid.
// Nothing in the envelope may be called verified.
func TestVerifyOneFailedSignatureFailsTheEnvelope(t *testing.T) {
	signed(t, signature.EdDSA)
	// A second key signs other bytes; its signature goes into this envelope.
	keygen(t, signature.EdDSA, "second")
	writeFile(t, "other.yaml", projectManifest("kind: knowledge"))
	if code, _, errOut := run(t, "sign", "--key", "second.pem", "--key-id", "second", "other.yaml"); code != ExitOK {
		t.Fatalf("sign: exit %d, stderr %q", code, errOut)
	}
	var second map[string]any
	if err := json.Unmarshal([]byte(readFile(t, "other.yaml.sig")), &second); err != nil {
		t.Fatal(err)
	}
	editEnvelope(t, "knowledge.yaml.sig", func(e map[string]any) { e["additional_signatures"] = []any{second} })

	code, doc := verifyJSONOf(t, "--key", "key.pub", "--key", "second.pub")
	if code != ExitFindings || doc.Verdict != verdictNotVerified || doc.Reason != string(signature.ReasonSignatureInvalid) {
		t.Fatalf("exit %d, %+v", code, doc)
	}
	top, additional := doc.Signatures[0], doc.Signatures[1]
	if top.Status != verdictNotVerified || top.Reason != CodeEnvelopeNotVerified || !top.ValidForEnvelopeKey {
		t.Errorf("the top-level signature: %+v", top)
	}
	if additional.Status != "failed" || additional.Reason != string(signature.ReasonSignatureInvalid) {
		t.Errorf("the additional signature: %+v", additional)
	}
}

// TestVerifyNamesCRLFAsALikelyCause: a manifest checked out with CRLF line
// endings fails, and the command says what probably happened (finding T2).
func TestVerifyNamesCRLFAsALikelyCause(t *testing.T) {
	signed(t, signature.EdDSA)
	writeFile(t, "knowledge.yaml", strings.ReplaceAll(readFile(t, "knowledge.yaml"), "\n", "\r\n"))
	code, doc := verifyJSONOf(t, "--key", "key.pub")
	if code != ExitFindings || doc.Reason != string(signature.ReasonSignatureInvalid) || len(doc.Hints) != 1 || doc.Hints[0] != integrity.HintCRLFSuspected {
		t.Errorf("exit %d, reason %q, hints %v", code, doc.Reason, doc.Hints)
	}
	_, out, _ := run(t, "verify", "--key", "key.pub")
	if !strings.HasSuffix(out, " ["+integrity.HintCRLFSuspected+"]\n") {
		t.Errorf("text: %q", out)
	}
}

// TestVerifyExitCodes has one row for each way verify can end.
func TestVerifyExitCodes(t *testing.T) {
	signed(t, signature.EdDSA)
	keygen(t, signature.EdDSA, "other")
	writeFile(t, "garbage.pub", "not a key\n")
	writeFile(t, "large.yaml", "project: x\n"+strings.Repeat("# padding\n", maxManifestBytes/10+1))
	if err := os.Mkdir("dir.sig", 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args []string
		exit int
		code string
	}{
		{"0: verified against the given key", []string{"--key", "key.pub"}, ExitOK, ""},
		{"0: flags after the manifest", []string{"knowledge.yaml", "--sig", "knowledge.yaml.sig", "--key", "key.pub"}, ExitOK, ""},
		{"1: no key", nil, ExitFindings, CodeNoKeyGiven},
		{"1: another key", []string{"--key", "other.pub"}, ExitFindings, CodeKeyNotMatched},
		{"1: no envelope", []string{"--key", "key.pub", "--sig", "absent.sig"}, ExitFindings, CodeEnvelopeMissing},
		{"1: the envelope of another manifest", []string{"--key", "key.pub", "--sig", "knowledge.yaml"}, ExitFindings, string(signature.ReasonEnvelopeNotJSON)},
		{"2: a manifest that does not exist", []string{"--key", "key.pub", "absent.yaml"}, ExitUsage, CodeFileUnreadable},
		{"1: a manifest over the size limit", []string{"--key", "key.pub", "large.yaml"}, ExitFindings, string(diag.TooLarge)},
		{"2: a key file that does not exist", []string{"--key", "absent.pub"}, ExitUsage, CodeFileUnreadable},
		{"2: a key file that is not a key", []string{"--key", "garbage.pub"}, ExitUsage, string(signature.ReasonPublicKeyMalformed)},
		{"2: a private key given as the key", []string{"--key", "key.pem"}, ExitUsage, string(signature.ReasonPublicKeyMalformed)},
		{"2: an envelope that is a directory", []string{"--key", "key.pub", "--sig", "dir.sig"}, ExitUsage, CodeFileNotRegular},
		{"2: two manifests", []string{"a.yaml", "b.yaml"}, ExitUsage, CodeUsage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, errOut := run(t, append([]string{"verify"}, tc.args...)...)
			if code != tc.exit {
				t.Errorf("exit %d, want %d\nstdout %q\nstderr %q", code, tc.exit, out, errOut)
			}
			switch tc.exit {
			case ExitFindings:
				// A negative answer is a result: on standard output, with
				// its code.
				if errOut != "" || !strings.HasSuffix(out, " ["+tc.code+"]\n") {
					t.Errorf("stdout %q, stderr %q", out, errOut)
				}
			case ExitUsage:
				if out != "" || !strings.HasSuffix(errOut, " ["+tc.code+"]\n") {
					t.Errorf("stdout %q, stderr %q", out, errOut)
				}
				jcode, jout, jerr := run(t, append([]string{"verify", "--json"}, tc.args...)...)
				var doc refusalJSON
				if err := json.Unmarshal([]byte(jout), &doc); err != nil || doc.Error != tc.code || jcode != ExitUsage || jerr != "" {
					t.Errorf("--json: exit %d, stdout %q, stderr %q", jcode, jout, jerr)
				}
			}
		})
	}
}

// tierWords are the names of the trust tiers of SPEC 16.2 and the words
// around them. verify knows no allowlist and no origin, so its output must
// not use any of them: "known" would read as a tier, "trusted" as a
// promise.
var tierWords = regexp.MustCompile(`(?i)\b(trusted|untrusted|trust|tier|known|unsigned)\b`)

func TestVerifyNeverReportsATrustTier(t *testing.T) {
	for _, algorithm := range implementedAlgorithms() {
		signed(t, algorithm)
		keygen(t, algorithm, "other")
		var all strings.Builder
		for _, args := range [][]string{
			{"verify"}, {"verify", "--json"},
			{"verify", "--key", "key.pub"}, {"verify", "--key", "key.pub", "--json"},
			{"verify", "--key", "other.pub"}, {"verify", "--key", "other.pub", "--json"},
			{"verify", "--sig", "absent.sig"}, {"verify", "--sig", "absent.sig", "--json"},
			{"verify", "--sig", "knowledge.yaml", "--key", "key.pub"},
		} {
			_, out, errOut := run(t, args...)
			all.WriteString(out + errOut)
		}
		if word := tierWords.FindString(all.String()); word != "" {
			t.Errorf("%s: the output of verify uses the word %q", algorithm, word)
		}
	}
}

// placeholders replaces what differs from one run to the next, the key and
// the signature, so that the rest of the output can be compared with a
// golden file.
func placeholders(t *testing.T, out string) string {
	t.Helper()
	for _, file := range []string{"knowledge.yaml.sig"} {
		var envelope struct {
			PublicKey string `json:"public_key"`
			Signature string `json:"signature"`
		}
		if err := json.Unmarshal([]byte(readFile(t, file)), &envelope); err != nil {
			t.Fatal(err)
		}
		out = strings.ReplaceAll(out, signature.Fingerprint(envelope.PublicKey), "<sha256 of the public key>")
		out = strings.ReplaceAll(out, envelope.PublicKey, "<public key>")
		out = strings.ReplaceAll(out, envelope.Signature, "<signature>")
	}
	return out
}

// TestVerifyOutput pins the text and the JSON output of verify for each
// verdict.
func TestVerifyOutput(t *testing.T) {
	signed(t, signature.EdDSA)
	keygen(t, signature.EdDSA, "other")
	for _, tc := range []struct {
		golden string
		args   []string
		exit   int
	}{
		{"verified.txt", []string{"--key", "key.pub"}, ExitOK},
		{"verified.json", []string{"--key", "key.pub", "--json"}, ExitOK},
		{"no-key.txt", nil, ExitFindings},
		{"no-key.json", []string{"--json"}, ExitFindings},
		{"other-key.txt", []string{"--key", "other.pub"}, ExitFindings},
		{"other-key.json", []string{"--key", "other.pub", "--json"}, ExitFindings},
		{"no-envelope.json", []string{"--key", "key.pub", "--sig", "absent.sig", "--json"}, ExitFindings},
	} {
		code, out, errOut := run(t, append([]string{"verify"}, tc.args...)...)
		if code != tc.exit || errOut != "" {
			t.Errorf("%s: exit %d, want %d; stderr %q", tc.golden, code, tc.exit, errOut)
		}
		out = placeholders(t, out)
		t.Run(tc.golden, func(t *testing.T) { checkGoldenIn(t, "verify/"+tc.golden, out) })
	}
	// A changed manifest, last: it is the same for every later command.
	writeFile(t, "knowledge.yaml", readFile(t, "knowledge.yaml")+"# changed\n")
	for _, tc := range []struct {
		golden string
		args   []string
	}{
		{"changed.txt", []string{"--key", "key.pub"}},
		{"changed.json", []string{"--key", "key.pub", "--json"}},
	} {
		code, out, _ := run(t, append([]string{"verify"}, tc.args...)...)
		if code != ExitFindings {
			t.Errorf("%s: exit %d", tc.golden, code)
		}
		out = placeholders(t, out)
		t.Run(tc.golden, func(t *testing.T) { checkGoldenIn(t, "verify/"+tc.golden, out) })
	}
}
