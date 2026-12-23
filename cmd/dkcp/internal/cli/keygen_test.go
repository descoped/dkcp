package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/descoped/dkcp/signature"
)

// secretNeedles returns every form in which the private key of a key file
// could leak into text: each seed in hex and in the four base64 alphabets,
// the whole PKCS#8 structure in hex and base64, and each line of the PEM
// body.
func secretNeedles(t *testing.T, keyFile string) []string {
	t.Helper()
	block, _ := pem.Decode([]byte(readFile(t, keyFile)))
	if block == nil || block.Type != "PRIVATE KEY" {
		t.Fatalf("%s is not a private key file", keyFile)
	}
	der := block.Bytes
	// The seeds are the last 32 bytes of an Ed25519 key, and the last two
	// runs of 32 bytes of a composite key (RFC 8410, RFC 10073 §5.3).
	secrets := [][]byte{der, der[len(der)-32:]}
	if len(der) >= 80 {
		secrets = append(secrets, der[len(der)-64:len(der)-32], der[len(der)-64:])
	}
	var needles []string
	for _, secret := range secrets {
		needles = append(needles,
			hex.EncodeToString(secret), strings.ToUpper(hex.EncodeToString(secret)),
			base64.StdEncoding.EncodeToString(secret), base64.RawStdEncoding.EncodeToString(secret),
			base64.URLEncoding.EncodeToString(secret), base64.RawURLEncoding.EncodeToString(secret))
	}
	for _, line := range strings.Split(string(pem.EncodeToMemory(block)), "\n") {
		if line != "" && !strings.HasPrefix(line, "-----") {
			needles = append(needles, line)
		}
	}
	return needles
}

// assertNoSecret fails when text holds any form of the private key.
func assertNoSecret(t *testing.T, keyFile, what, text string) {
	t.Helper()
	for _, needle := range secretNeedles(t, keyFile) {
		if strings.Contains(text, needle) {
			t.Errorf("%s holds private key material of %s", what, keyFile)
			return
		}
	}
}

// keygen generates a key pair in the working directory and returns the
// output of the command.
func keygen(t *testing.T, algorithm, name string, extra ...string) (stdout, stderr string) {
	t.Helper()
	args := append([]string{"keygen", "--algorithm", algorithm, "--out", name + ".pem", "--public-out", name + ".pub"}, extra...)
	code, out, errOut := run(t, args...)
	if code != ExitOK {
		t.Fatalf("keygen: exit %d, stderr %q", code, errOut)
	}
	return out, errOut
}

var keygenOutput = regexp.MustCompile(`^key_id: "([^"]+)"\nalgorithm: (\S+)\npublic_key: "([A-Za-z0-9+/=]+)"\n$`)

// TestKeygenEveryAlgorithm generates a key of every algorithm the signature
// package has and checks the two files and the printed public half.
func TestKeygenEveryAlgorithm(t *testing.T) {
	algorithms := implementedAlgorithms()
	if len(algorithms) < 2 {
		t.Fatalf("the signature package implements %v; EdDSA and the hybrid algorithm are expected", algorithms)
	}
	for _, algorithm := range algorithms {
		t.Run(algorithm, func(t *testing.T) {
			t.Chdir(t.TempDir())
			out, errOut := keygen(t, algorithm, "key")

			m := keygenOutput.FindStringSubmatch(out)
			if m == nil {
				t.Fatalf("stdout is not the three fields of an allowlist entry: %q", out)
			}
			keyID, printedAlgorithm, public := m[1], m[2], m[3]
			if printedAlgorithm != algorithm || !signature.ValidPublicKey(algorithm, public) {
				t.Errorf("algorithm %q, public key valid: %v", printedAlgorithm, signature.ValidPublicKey(algorithm, public))
			}
			// The default key id is derived from the public key.
			der, _ := base64.StdEncoding.DecodeString(public)
			sum := sha256.Sum256(der)
			if want := "key-" + hex.EncodeToString(sum[:])[:16]; keyID != want {
				t.Errorf("key id %q, want %q", keyID, want)
			}

			// The private key file is what the signature package reads, and
			// it is the private half of the printed public key.
			key, err := signature.ParsePrivateKey([]byte(readFile(t, "key.pem")))
			if err != nil || key.Algorithm() != algorithm || key.PublicKey() != public {
				t.Errorf("the private key file does not hold the generated key: %v", err)
			}
			// The public key file is the same key in PEM.
			parsed, ok := parsePublicKeyFile([]byte(readFile(t, "key.pub")))
			if !ok || parsed.algorithm != algorithm || parsed.encoded != public {
				t.Errorf("the public key file does not hold the printed key")
			}

			info, err := os.Stat("key.pem")
			if err != nil {
				t.Fatal(err)
			}
			if private, known := tokenFileIsPrivate(info); known {
				if !private {
					t.Errorf("the private key file has mode %04o", info.Mode().Perm())
				}
			} else if !strings.Contains(errOut, "ACL") {
				// Where a mode protects nothing, the command says so.
				t.Errorf("no word about an ACL on a system without file modes: %q", errOut)
			}
			assertNoSecret(t, "key.pem", "the output of keygen", out+errOut)
			assertNoSecret(t, "key.pem", "the public key file", readFile(t, "key.pub"))
		})
	}
}

func TestKeygenKeyID(t *testing.T) {
	t.Chdir(t.TempDir())
	out, _ := keygen(t, signature.EdDSA, "key", "--key-id", "acme-org-2026")
	if m := keygenOutput.FindStringSubmatch(out); m == nil || m[1] != "acme-org-2026" {
		t.Errorf("stdout %q", out)
	}
}

// TestKeygenNeverOverwrites: a file at --out or at --public-out stops the
// command, the file keeps its content, and no key is left behind.
func TestKeygenNeverOverwrites(t *testing.T) {
	for _, algorithm := range implementedAlgorithms() {
		t.Run(algorithm+", the private key file exists", func(t *testing.T) {
			t.Chdir(t.TempDir())
			keygen(t, algorithm, "key")
			before := readFile(t, "key.pem")
			code, out, errOut := run(t, "keygen", "--algorithm", algorithm, "--out", "key.pem")
			if code != ExitUsage || out != "" || !strings.HasSuffix(errOut, " ["+CodeFileExists+"]\n") {
				t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
			}
			if readFile(t, "key.pem") != before {
				t.Error("the private key file was changed")
			}
			assertNoSecret(t, "key.pem", "the refusal", out+errOut)
		})
		t.Run(algorithm+", the public key file exists", func(t *testing.T) {
			t.Chdir(t.TempDir())
			writeFile(t, "key.pub", "something else\n")
			code, out, errOut := run(t, "keygen", "--algorithm", algorithm, "--out", "key.pem", "--public-out", "key.pub")
			if code != ExitUsage || out != "" || !strings.HasSuffix(errOut, " ["+CodeFileExists+"]\n") {
				t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
			}
			if readFile(t, "key.pub") != "something else\n" || exists("key.pem") {
				t.Error("the public key file was changed, or a private key was left behind")
			}
		})
	}
}

func TestKeygenDoesNotWriteThroughASymlink(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Symlink("elsewhere.pem", "key.pem"); err != nil {
		t.Skipf("this system does not let the test make a symbolic link: %v", err)
	}
	code, _, errOut := run(t, "keygen", "--algorithm", signature.EdDSA, "--out", "key.pem")
	if code != ExitUsage || !strings.HasSuffix(errOut, " ["+CodeFileExists+"]\n") || exists("elsewhere.pem") {
		t.Errorf("exit %d, stderr %q, target written: %v", code, errOut, exists("elsewhere.pem"))
	}
}

func TestKeygenUsageErrors(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, tc := range []struct {
		name string
		args []string
		code string
	}{
		{"no algorithm", []string{"--out", "k.pem"}, CodeUsage},
		{"no output file", []string{"--algorithm", "EdDSA"}, CodeUsage},
		{"an algorithm that is not registered", []string{"--algorithm", "RSA", "--out", "k.pem"}, string(signature.ReasonAlgorithmUnregistered)},
		{"the name is matched exactly", []string{"--algorithm", "eddsa", "--out", "k.pem"}, string(signature.ReasonAlgorithmUnregistered)},
		{"an empty key id", []string{"--algorithm", "EdDSA", "--out", "k.pem", "--key-id", ""}, string(signature.ReasonKeyIDInvalid)},
		{"a key id with a control character", []string{"--algorithm", "EdDSA", "--out", "k.pem", "--key-id", "a\x1b[2Jb"}, string(signature.ReasonKeyIDInvalid)},
		{"the two files are one", []string{"--algorithm", "EdDSA", "--out", "k.pem", "--public-out", "./k.pem"}, CodeUsage},
		{"an argument that is not a flag", []string{"--algorithm", "EdDSA", "--out", "k.pem", "extra"}, CodeUsage},
		{"a directory that does not exist", []string{"--algorithm", "EdDSA", "--out", "absent/k.pem"}, CodeWriteFailed},
	} {
		code, out, errOut := run(t, append([]string{"keygen"}, tc.args...)...)
		if code != ExitUsage || out != "" || !strings.HasSuffix(errOut, " ["+tc.code+"]\n") {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", tc.name, code, out, errOut)
		}
		if exists("k.pem") {
			t.Errorf("%s: a key file was written", tc.name)
			os.Remove("k.pem")
		}
	}
}

// TestKeygenRefusesOneFileForBothKeys: --out and --public-out that name one
// place are refused before a key exists, however the place is spelled. The
// second file would otherwise fail at creation, after the private key was
// written.
func TestKeygenRefusesOneFileForBothKeys(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("sub", 0o755); err != nil {
		t.Fatal(err)
	}
	spellings := []string{"k.pem", "./k.pem", "sub/../k.pem", "K.PEM"}
	if symlink(t, ".", "here") {
		spellings = append(spellings, "here/k.pem", "here/here/k.pem")
	}
	for _, public := range spellings {
		code, out, errOut := run(t, "keygen", "--algorithm", signature.EdDSA, "--out", "k.pem", "--public-out", public)
		if code != ExitUsage || out != "" || !strings.HasSuffix(errOut, " ["+CodeUsage+"]\n") {
			t.Errorf("--public-out %s: exit %d, stdout %q, stderr %q", public, code, out, errOut)
		}
		if exists("k.pem") || exists("K.PEM") {
			t.Fatalf("--public-out %s: a key file was written", public)
		}
	}
}

// TestKeygenNeverWritesOverAProjectFile: neither key file can take the
// place of the manifest, its envelope or an existing key, because both are
// created with O_EXCL. When the public key file cannot be created, the
// private key of the run is not left behind.
func TestKeygenNeverWritesOverAProjectFile(t *testing.T) {
	signed(t, signature.EdDSA)
	before := map[string]string{}
	for _, file := range []string{"knowledge.yaml", "knowledge.yaml.sig", "key.pem", "key.pub", "docs/guide.md"} {
		before[file] = readFile(t, file)
	}
	for file := range before {
		for _, args := range [][]string{
			{"--out", file},
			{"--out", "new.pem", "--public-out", file},
		} {
			code, out, errOut := run(t, append([]string{"keygen", "--algorithm", signature.EdDSA}, args...)...)
			if code != ExitUsage || out != "" || !strings.HasSuffix(errOut, " ["+CodeFileExists+"]\n") {
				t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out, errOut)
			}
			if exists("new.pem") {
				t.Fatalf("%v: the private key was left behind", args)
			}
		}
	}
	for file, content := range before {
		if readFile(t, file) != content {
			t.Errorf("%s was changed", file)
		}
	}
}

// TestKeygenAsksThePackageForItsAlgorithms: the help and the error name
// exactly the algorithms the signature package reports, so a new row of the
// registry needs no change here.
func TestKeygenAsksThePackageForItsAlgorithms(t *testing.T) {
	_, help, _ := run(t, "help", "keygen")
	_, _, errOut := run(t, "keygen", "--out", "unused.pem")
	for _, row := range signature.Registry() {
		if signature.Implemented(row.Name) != strings.Contains(help, row.Name) || !strings.Contains(errOut, row.Name) {
			t.Errorf("%s: in the help %v, in the error %v", row.Name, strings.Contains(help, row.Name), strings.Contains(errOut, row.Name))
		}
	}
}

func TestKeygenHelpSaysHowTheKeyFileIsProtected(t *testing.T) {
	_, help, _ := run(t, "help", "keygen")
	for _, want := range []string{"0600", "never overwritten", "Windows", "ACL", "never to standard\noutput"} {
		if !strings.Contains(help, want) {
			t.Errorf("the help of keygen does not say %q", want)
		}
	}
}

func TestPublicKeyFileForms(t *testing.T) {
	t.Chdir(t.TempDir())
	out, _ := keygen(t, signature.EdDSA, "key")
	public := keygenOutput.FindStringSubmatch(out)[3]
	pemForm := readFile(t, "key.pub")

	for _, tc := range []struct {
		name, content string
		ok            bool
	}{
		{"one PEM block", pemForm, true},
		{"one PEM block with white space around it", "\n\n" + pemForm + "\n", true},
		{"the base64 string of an envelope", public + "\n", true},
		{"the base64 string without a line end", public, true},
		{"two PEM blocks", pemForm + pemForm, false},
		{"text before the block", "my key\n" + pemForm, false},
		{"text after the block", pemForm + "my key\n", false},
		{"a private key", readFile(t, "key.pem"), false},
		{"another PEM type", strings.ReplaceAll(pemForm, "PUBLIC KEY", "CERTIFICATE"), false},
		{"base64 that is not canonical", strings.TrimRight(public, "="), false},
		{"base64 of something that is not a key", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 44)), false},
		{"empty", "", false},
	} {
		key, ok := parsePublicKeyFile([]byte(tc.content))
		if ok != tc.ok || (ok && (key.encoded != public || key.algorithm != signature.EdDSA)) {
			t.Errorf("%s: ok %v, want %v", tc.name, ok, tc.ok)
		}
	}
}
