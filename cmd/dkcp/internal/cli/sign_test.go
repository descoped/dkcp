package cli

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/signature"
)

// signedProject is a project with a key pair of the algorithm.
func signedProject(t *testing.T, algorithm string) {
	t.Helper()
	project(t)
	keygen(t, algorithm, "key")
}

// envelopeVerifies checks the envelope file against the manifest file with
// the signature package itself.
func envelopeVerifies(t *testing.T, manifestFile, envelopeFile string) signature.Result {
	t.Helper()
	return signature.Verify([]byte(readFile(t, manifestFile)), []byte(readFile(t, envelopeFile)))
}

// TestRoundTripEveryAlgorithm is keygen, sign and verify for every algorithm
// the signature package has, with the public key in both of its file forms.
func TestRoundTripEveryAlgorithm(t *testing.T) {
	for _, algorithm := range implementedAlgorithms() {
		t.Run(algorithm, func(t *testing.T) {
			project(t)
			keyOut, _ := keygen(t, algorithm, "key")
			m := keygenOutput.FindStringSubmatch(keyOut)
			keyID, public := m[1], m[3]
			manifestBefore := readFile(t, "knowledge.yaml")

			code, out, errOut := run(t, "sign", "--key", "key.pem")
			if code != ExitOK || errOut != "" {
				t.Fatalf("sign: exit %d, stderr %q", code, errOut)
			}
			if want := "knowledge.yaml.sig: signature of knowledge.yaml by key_id \"" + keyID + "\", algorithm " + algorithm + "\n"; out != want {
				t.Errorf("sign: stdout %q, want %q", out, want)
			}
			if readFile(t, "knowledge.yaml") != manifestBefore {
				t.Error("sign changed the manifest")
			}
			// The envelope is the one the specification defines: the
			// signature package reads it and finds the signature valid.
			result := envelopeVerifies(t, "knowledge.yaml", "knowledge.yaml.sig")
			if !result.Verified || len(result.Candidates) != 1 {
				t.Fatalf("the envelope does not verify: %+v", result)
			}
			if c := result.Candidates[0]; c.KeyID != keyID || c.Algorithm != algorithm || c.PublicKey != public {
				t.Errorf("the envelope names key id %q, algorithm %q", c.KeyID, c.Algorithm)
			}

			writeFile(t, "key.b64", public+"\n")
			for _, keyFile := range []string{"key.pub", "key.b64"} {
				code, out, errOut := run(t, "verify", "--key", keyFile)
				if code != ExitOK || errOut != "" {
					t.Errorf("verify --key %s: exit %d, stderr %q\n%s", keyFile, code, errOut, out)
				}
				if !strings.Contains(out, " algorithm "+algorithm+" ") || !strings.HasSuffix(out, "knowledge.yaml: verified: 1 of 1 signature verified with a key from --key\n") {
					t.Errorf("verify --key %s: stdout %q", keyFile, out)
				}
			}
			assertNoSecret(t, "key.pem", "the envelope", readFile(t, "knowledge.yaml.sig"))
		})
	}
}

func TestSignWritesTheEnvelopeThroughATemporaryFile(t *testing.T) {
	signedProject(t, signature.EdDSA)
	// An envelope that is already there is replaced, whatever it holds.
	writeFile(t, "knowledge.yaml.sig", "an old envelope\n")
	if code, _, errOut := run(t, "sign", "--key", "key.pem"); code != ExitOK {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if !envelopeVerifies(t, "knowledge.yaml", "knowledge.yaml.sig").Verified {
		t.Error("the envelope was not replaced by a valid one")
	}
	if left := tempFiles(t, "."); len(left) != 0 {
		t.Errorf("temporary files left beside the manifest: %v", left)
	}
}

func TestSignOut(t *testing.T) {
	signedProject(t, signature.EdDSA)
	if err := os.Mkdir("out", 0o755); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := run(t, "sign", "knowledge.yaml", "--out", "out/manifest.sig", "--key", "key.pem")
	if code != ExitOK || !strings.HasPrefix(out, "out/manifest.sig: ") || exists("knowledge.yaml.sig") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	if !envelopeVerifies(t, "knowledge.yaml", "out/manifest.sig").Verified {
		t.Error("the envelope at --out does not verify")
	}
	// The envelope must never take the place of the manifest or the key.
	for _, target := range []string{"knowledge.yaml", "./knowledge.yaml", "key.pem"} {
		code, _, errOut := run(t, "sign", "--key", "key.pem", "--out", target)
		if code != ExitUsage || !strings.HasSuffix(errOut, " ["+CodeUsage+"]\n") {
			t.Errorf("--out %s: exit %d, stderr %q", target, code, errOut)
		}
	}
	if !strings.HasPrefix(readFile(t, "knowledge.yaml"), "kcp_version") {
		t.Error("the manifest was overwritten")
	}
}

// unitsProject is a project with a hashed file unit (docs/guide.md), a
// hashed directory unit (docs/api) and a directory unit with no hash
// (notes), and a key pair.
func unitsProject(t *testing.T) {
	t.Helper()
	signedProject(t, signature.EdDSA)
	writeFile(t, "docs/api/index.md", "# API\n")
	writeFile(t, "docs/api/v2/changes.md", "# Changes\n")
	writeFile(t, "notes/todo.md", "# To do\n")
	api := directoryDigest(map[string]string{"index.md": "# API\n", "v2/changes.md": "# Changes\n"})
	writeFile(t, "knowledge.yaml", projectManifest(contentHashLines(unitContent)...)+
		"  - id: api\n    path: docs/api\n    intent: \"What is the API?\"\n    scope: global\n    audience: [agent]\n"+
		"    content_hash:\n      algorithm: sha256\n      value: \""+api+"\"\n"+
		"  - id: notes\n    path: notes\n    intent: \"What is left to do?\"\n    scope: global\n    audience: [agent]\n")
}

// TestSignRefusesAnEnvelopeInsideAHashedUnit: an envelope written into the
// content of a unit with a content_hash would make that hash wrong straight
// after it was verified and signed. The place is refused before anything is
// written, however it is spelled and also through a symbolic link.
func TestSignRefusesAnEnvelopeInsideAHashedUnit(t *testing.T) {
	unitsProject(t)
	if code, out, errOut := run(t, "hash", "--check"); code != ExitOK {
		t.Fatalf("the project's hashes do not verify: %s%s", out, errOut)
	}
	type place struct{ name, out string }
	places := []place{
		{"in a directory unit", "docs/api/manifest.sig"},
		{"in a directory below a directory unit", "docs/api/v2/manifest.sig"},
		{"in a directory unit, spelled with ..", "notes/../docs/api/manifest.sig"},
		{"over a file of a directory unit", "docs/api/index.md"},
		{"over a file unit", "docs/guide.md"},
		{"over a file unit, spelled with ./", "./docs/../docs/guide.md"},
	}
	if symlink(t, "docs/api", "api-link") {
		places = append(places, place{"through a symbolic link to a directory unit", "api-link/manifest.sig"})
		if err := os.Symlink("api/v2", "docs/latest"); err != nil {
			t.Fatal(err)
		}
		places = append(places, place{"through a symbolic link into a directory unit", "docs/latest/manifest.sig"})
		if err := os.Symlink("docs/guide.md", "guide-link.md"); err != nil {
			t.Fatal(err)
		}
		places = append(places, place{"over a symbolic link to a file unit", "guide-link.md"})
	}
	manifest := readFile(t, "knowledge.yaml")
	for _, p := range places {
		t.Run(p.name, func(t *testing.T) {
			existed := exists(p.out)
			var before string
			if existed {
				before = readFile(t, p.out)
			}
			for _, args := range [][]string{
				{"sign", "--key", "key.pem", "--out", p.out},
				{"sign", "--key", "key.pem", "--out", p.out, "--allow-invalid"},
			} {
				code, out, errOut := run(t, args...)
				if code != ExitUsage || out != "" || !strings.HasSuffix(errOut, " ["+CodeOutputInHashedUnit+"]\n") {
					t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out, errOut)
				}
			}
			if exists(p.out) != existed || existed && readFile(t, p.out) != before {
				t.Errorf("%s was written", p.out)
			}
		})
	}
	// Nothing was written: no envelope, no temporary file, and the hashes
	// still verify.
	for _, dir := range []string{".", "docs", "docs/api", "docs/api/v2"} {
		if left := tempFiles(t, dir); len(left) != 0 {
			t.Errorf("temporary files left in %s: %v", dir, left)
		}
	}
	if code, out, errOut := run(t, "hash", "--check"); code != ExitOK || readFile(t, "knowledge.yaml") != manifest {
		t.Errorf("after the refusals the hashes do not verify: %s%s", out, errOut)
	}
}

// TestSignWritesAnEnvelopeBesideHashedUnits: a place that no hash covers is
// not refused: beside a file unit, above a directory unit, and inside a
// unit that declares no hash. After each signature the hashes still verify.
func TestSignWritesAnEnvelopeBesideHashedUnits(t *testing.T) {
	unitsProject(t)
	for _, out := range []string{"", "other.sig", "docs/manifest.sig", "docs/guide.md.sig", "notes/manifest.sig"} {
		args := []string{"sign", "--key", "key.pem"}
		file := "knowledge.yaml.sig"
		if out != "" {
			args, file = append(args, "--out", out), out
		}
		if code, _, errOut := run(t, args...); code != ExitOK || errOut != "" {
			t.Fatalf("%v: exit %d, stderr %q", args, code, errOut)
		}
		if !envelopeVerifies(t, "knowledge.yaml", file).Verified {
			t.Errorf("%s does not verify", file)
		}
		if code, text, errOut := run(t, "hash", "--check"); code != ExitOK {
			t.Errorf("after --out %q the hashes do not verify: %s%s", out, text, errOut)
		}
	}
}

// TestSignRefusesAfterAKeyWasWrittenIntoAHashedUnit: keygen reads no
// manifest, so it cannot know that its file lands in a unit. The file makes
// the unit's hash wrong, and sign refuses until it is moved out.
func TestSignRefusesAfterAKeyWasWrittenIntoAHashedUnit(t *testing.T) {
	unitsProject(t)
	keygen(t, signature.EdDSA, "docs/api/stray")
	code, out, errOut := run(t, "sign", "--key", "docs/api/stray.pem")
	if code != ExitFindings || out != "" || !strings.HasSuffix(errOut, " ["+CodeContentHashNotFresh+"]\n") || exists("knowledge.yaml.sig") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	assertNoSecret(t, "docs/api/stray.pem", "the refusal", out+errOut)
}

// TestSignNeverWritesOverTheManifestOrTheKey: --out that names the
// manifest or the key file, by any spelling, is refused.
func TestSignNeverWritesOverTheManifestOrTheKey(t *testing.T) {
	unitsProject(t)
	targets := []string{"knowledge.yaml", "./knowledge.yaml", "docs/../knowledge.yaml", "key.pem", "notes/../key.pem", "KEY.PEM"}
	if symlink(t, ".", "here") {
		targets = append(targets, "here/knowledge.yaml", "here/key.pem")
	}
	if symlink(t, "knowledge.yaml", "manifest-link") {
		targets = append(targets, "manifest-link")
	}
	manifest, key := readFile(t, "knowledge.yaml"), readFile(t, "key.pem")
	for _, target := range targets {
		code, out, errOut := run(t, "sign", "--key", "key.pem", "--out", target)
		if code != ExitUsage || out != "" || !strings.HasSuffix(errOut, " ["+CodeUsage+"]\n") {
			t.Errorf("--out %s: exit %d, stdout %q, stderr %q", target, code, out, errOut)
		}
	}
	if readFile(t, "knowledge.yaml") != manifest || readFile(t, "key.pem") != key {
		t.Error("the manifest or the key file was changed")
	}
}

// TestSignRefusesAnInvalidManifest: exit 1, the errors on standard error,
// no envelope; with --allow-invalid the same manifest is signed and the
// command says so.
func TestSignRefusesAnInvalidManifest(t *testing.T) {
	for _, tc := range []struct {
		name, manifest string
		code           diag.Code
	}{
		{"a validation error", "kcp_version: \"0.34\"\nunits:\n  - id: a\n    path: a.md\n    intent: i\n    scope: global\n    audience: [agent]\n", diag.ProjectMissing},
		{"a file the reader refuses", "project: a\nproject: b\n", diag.DuplicateKey},
		{"a file that is not YAML", "project: [unclosed\n", diag.InvalidYAML},
	} {
		t.Run(tc.name, func(t *testing.T) {
			signedProject(t, signature.EdDSA)
			writeFile(t, "knowledge.yaml", tc.manifest)

			code, out, errOut := run(t, "sign", "--key", "key.pem")
			if code != ExitFindings || out != "" || exists("knowledge.yaml.sig") {
				t.Errorf("exit %d, stdout %q, envelope written: %v", code, out, exists("knowledge.yaml.sig"))
			}
			if !strings.Contains(errOut, " error "+string(tc.code)+": ") || !strings.HasSuffix(errOut, " ["+CodeManifestInvalid+"]\n") {
				t.Errorf("stderr %q", errOut)
			}

			code, out, errOut = run(t, "sign", "--key", "key.pem", "--allow-invalid")
			if code != ExitOK || !strings.HasPrefix(out, "knowledge.yaml.sig: ") {
				t.Errorf("--allow-invalid: exit %d, stdout %q, stderr %q", code, out, errOut)
			}
			if !strings.Contains(errOut, "warning: ") || !strings.Contains(errOut, "["+CodeManifestInvalid+"]") {
				t.Errorf("--allow-invalid: no warning on stderr: %q", errOut)
			}
			if !envelopeVerifies(t, "knowledge.yaml", "knowledge.yaml.sig").Verified {
				t.Error("--allow-invalid: the envelope does not verify")
			}
		})
	}
}

// TestSignRefusesAStaleContentHash: a declared content_hash that does not
// verify stops the command, also with --allow-invalid, and the manifest is
// not rewritten.
func TestSignRefusesAStaleContentHash(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(t *testing.T)
		code   string
	}{
		{"the content changed", func(t *testing.T) { writeFile(t, "docs/guide.md", unitContent+"more\n") }, integrity.CodeMismatch},
		{"the content has CRLF line endings", func(t *testing.T) {
			writeFile(t, "docs/guide.md", strings.ReplaceAll(unitContent, "\n", "\r\n"))
		}, integrity.HintCRLFSuspected},
		{"the content is gone", func(t *testing.T) {
			if err := os.Remove("docs/guide.md"); err != nil {
				t.Fatal(err)
			}
		}, integrity.CodeNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			signedProject(t, signature.EdDSA)
			tc.change(t)
			before := readFile(t, "knowledge.yaml")
			for _, args := range [][]string{{"sign", "--key", "key.pem"}, {"sign", "--key", "key.pem", "--allow-invalid"}} {
				code, out, errOut := run(t, args...)
				if code != ExitFindings || out != "" || exists("knowledge.yaml.sig") {
					t.Errorf("%v: exit %d, stdout %q, envelope written: %v", args, code, out, exists("knowledge.yaml.sig"))
				}
				if !strings.Contains(errOut, tc.code) || !strings.HasSuffix(errOut, " ["+CodeContentHashNotFresh+"]\n") {
					t.Errorf("%v: stderr %q", args, errOut)
				}
			}
			if readFile(t, "knowledge.yaml") != before {
				t.Error("sign rewrote the manifest")
			}
		})
	}
}

// Rule: a unit with a review marker stops the command, whatever the marker
// says, and --allow-invalid does not lift that. --allow-unreviewed does, and
// the command says so. A unit that was accepted does not stop it.
func TestSignRefusesUnreviewedUnits(t *testing.T) {
	for _, marker := range []string{"scaffold", "draft", "changed", "someday", "[draft]"} {
		signedProject(t, signature.EdDSA)
		writeFile(t, "knowledge.yaml", projectManifest(append(contentHashLines(unitContent), "x-dkcp-review: "+marker)...))
		for _, args := range [][]string{{"sign", "--key", "key.pem"}, {"sign", "--key", "key.pem", "--allow-invalid"}} {
			code, out, errOut := run(t, args...)
			if code != ExitFindings || out != "" || exists("knowledge.yaml.sig") {
				t.Errorf("%s: %v: exit %d, stdout %q", marker, args, code, out)
			}
			if !strings.Contains(errOut, "unit guide") || !strings.HasSuffix(errOut, " ["+CodeUnitsNotReviewed+"]\n") {
				t.Errorf("%s: %v: stderr %q", marker, args, errOut)
			}
		}
		code, _, errOut := run(t, "sign", "--key", "key.pem", "--allow-unreviewed")
		if code != ExitOK || !strings.Contains(errOut, "["+CodeUnitsNotReviewed+"]") || !envelopeVerifies(t, "knowledge.yaml", "knowledge.yaml.sig").Verified {
			t.Errorf("%s: --allow-unreviewed: exit %d, stderr %q", marker, code, errOut)
		}
		if code, _, errOut := run(t, "accept", "guide"); code != ExitOK {
			t.Fatal(errOut)
		}
		if code, _, errOut := run(t, "sign", "--key", "key.pem"); code != ExitOK || errOut != "" {
			t.Errorf("%s: accepted: exit %d, stderr %q", marker, code, errOut)
		}
	}
}

func TestSignKeyID(t *testing.T) {
	withDeclared := strings.Replace(projectManifest(),
		"units:\n", "trust:\n  content_integrity:\n    signing:\n      enabled: true\n      method: jws\n      key_id: \"declared-2026\"\nunits:\n", 1)
	for _, tc := range []struct {
		name, manifest string
		args           []string
		want           string
		warning        bool
	}{
		{"--key-id", projectManifest(), []string{"--key-id", "acme-org-2026"}, "acme-org-2026", false},
		{"the manifest's signing.key_id", withDeclared, nil, "declared-2026", false},
		{"--key-id that is the declared one", withDeclared, []string{"--key-id", "declared-2026"}, "declared-2026", false},
		{"--key-id over the declared one, with a warning", withDeclared, []string{"--key-id", "other"}, "other", true},
		{"derived from the public key", projectManifest(), nil, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project(t)
			keyOut, _ := keygen(t, signature.EdDSA, "key")
			writeFile(t, "knowledge.yaml", tc.manifest)
			want := tc.want
			if want == "" {
				want = keygenOutput.FindStringSubmatch(keyOut)[1]
			}
			code, _, errOut := run(t, append([]string{"sign", "--key", "key.pem"}, tc.args...)...)
			if code != ExitOK {
				t.Fatalf("exit %d, stderr %q", code, errOut)
			}
			result := envelopeVerifies(t, "knowledge.yaml", "knowledge.yaml.sig")
			if !result.Verified || result.Candidates[0].KeyID != want {
				t.Errorf("key id %q, want %q", result.Candidates[0].KeyID, want)
			}
			if got := strings.Contains(errOut, "["+CodeKeyIDDiffers+"]"); got != tc.warning {
				t.Errorf("warning %v, want %v: %q", got, tc.warning, errOut)
			}
		})
	}
}

func TestSignWarnsWhenTheKeyFileIsReadableByOthers(t *testing.T) {
	signedProject(t, signature.EdDSA)
	if err := os.Chmod("key.pem", 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat("key.pem")
	if err != nil {
		t.Fatal(err)
	}
	if _, known := tokenFileIsPrivate(info); !known {
		t.Skip("file modes do not say who can read a file on this system")
	}
	code, _, errOut := run(t, "sign", "--key", "key.pem")
	if code != ExitOK || !strings.Contains(errOut, "warning: ") || !strings.HasSuffix(errOut, " ["+CodeKeyFilePermissive+"]\n") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
	// A key file with mode 0600 gives no warning.
	if err := os.Chmod("key.pem", 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, errOut := run(t, "sign", "--key", "key.pem"); errOut != "" {
		t.Errorf("stderr %q", errOut)
	}
}

// TestSignExitCodes has one row for each refusal that is not about the
// content of the manifest.
func TestSignExitCodes(t *testing.T) {
	signedProject(t, signature.EdDSA)
	writeFile(t, "not-a-key.pem", "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n")
	writeFile(t, "large.pem", strings.Repeat("A", maxKeyFileBytes+1))
	writeFile(t, "large.yaml", "project: x\n"+strings.Repeat("# padding\n", maxManifestBytes/10+1))
	for _, tc := range []struct {
		name string
		args []string
		exit int
		code string
	}{
		{"2: no key", nil, ExitUsage, CodeUsage},
		{"2: a key file that does not exist", []string{"--key", "absent.pem"}, ExitUsage, CodeFileUnreadable},
		{"2: a key file that is not a key", []string{"--key", "not-a-key.pem"}, ExitUsage, string(signature.ReasonKeyMalformed)},
		{"2: a public key given as the key", []string{"--key", "key.pub"}, ExitUsage, string(signature.ReasonKeyMalformed)},
		{"2: a key file over the limit", []string{"--key", "large.pem"}, ExitUsage, CodeFileTooLarge},
		{"2: a manifest that does not exist", []string{"--key", "key.pem", "absent.yaml"}, ExitUsage, CodeFileUnreadable},
		{"2: two manifests", []string{"--key", "key.pem", "a.yaml", "b.yaml"}, ExitUsage, CodeUsage},
		{"2: an empty key id", []string{"--key", "key.pem", "--key-id", ""}, ExitUsage, string(signature.ReasonKeyIDInvalid)},
		{"2: a key id with a line break", []string{"--key", "key.pem", "--key-id", "a\nb"}, ExitUsage, string(signature.ReasonKeyIDInvalid)},
		{"2: an output directory that does not exist", []string{"--key", "key.pem", "--out", "absent/x.sig"}, ExitUsage, CodeWriteFailed},
		{"1: a manifest over the size limit", []string{"--key", "key.pem", "large.yaml"}, ExitFindings, string(diag.TooLarge)},
		{"1: over the size limit, also with --allow-invalid", []string{"--key", "key.pem", "--allow-invalid", "large.yaml"}, ExitFindings, string(diag.TooLarge)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, errOut := run(t, append([]string{"sign"}, tc.args...)...)
			if code != tc.exit || out != "" || !strings.HasSuffix(errOut, " ["+tc.code+"]\n") {
				t.Errorf("exit %d, want %d; stdout %q, stderr %q", code, tc.exit, out, errOut)
			}
			if exists("knowledge.yaml.sig") || exists("large.yaml.sig") {
				t.Error("an envelope was written")
			}
		})
	}
}

// TestSignNeverPrintsThePrivateKey collects everything sign and verify
// write, when they succeed and in each refusal, and searches it for the
// private key in every encoding.
func TestSignNeverPrintsThePrivateKey(t *testing.T) {
	for _, algorithm := range implementedAlgorithms() {
		t.Run(algorithm, func(t *testing.T) {
			signedProject(t, algorithm)
			var all strings.Builder
			collect := func(args ...string) {
				_, out, errOut := run(t, args...)
				all.WriteString(out + errOut)
			}
			collect("sign", "--key", "key.pem")
			collect("sign", "--key", "key.pem", "--key-id", "x", "--out", "second.sig")
			// The private key where a public key is expected.
			collect("verify", "--key", "key.pem")
			collect("verify", "--key", "key.pem", "--json")
			collect("verify", "--sig", "key.pem", "--key", "key.pub")
			collect("validate", "key.pem")
			collect("hash", "--check", "key.pem")
			collect("hash", "--check", "--json", "key.pem")
			// The private key where a manifest is expected.
			collect("sign", "--key", "key.pem", "key.pem")
			collect("sign", "--key", "key.pem", "--allow-invalid", "--out", "third.sig", "key.pem")
			// Refusals with the key loaded.
			writeFile(t, "docs/guide.md", "changed\n")
			collect("sign", "--key", "key.pem")
			writeFile(t, "knowledge.yaml", "project: [unclosed\n")
			collect("sign", "--key", "key.pem")
			collect("sign", "--key", "key.pem", "--key-id", "\x00")
			// A damaged key file.
			writeFile(t, "damaged.pem", strings.Replace(readFile(t, "key.pem"), "PRIVATE KEY", "RSA PRIVATE KEY", 2))
			collect("sign", "--key", "damaged.pem")

			if all.Len() == 0 {
				t.Fatal("nothing was collected")
			}
			assertNoSecret(t, "key.pem", "the output of sign and verify", all.String())
			for _, envelope := range []string{"knowledge.yaml.sig", "second.sig"} {
				assertNoSecret(t, "key.pem", envelope, readFile(t, envelope))
			}
		})
	}
}

// TestSignUsesTheClockForValidation: the validation before signing judges
// validity windows against the command's clock. An expired unit is a
// warning and does not stop the signature.
func TestSignUsesTheClockForValidation(t *testing.T) {
	signedProject(t, signature.EdDSA)
	writeFile(t, "knowledge.yaml", projectManifest("temporal:", "  valid_until: \"2026-06-30\""))
	code, _, errOut := runWithClock(t, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), "sign", "--key", "key.pem")
	if code != ExitOK || errOut != "" {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}
