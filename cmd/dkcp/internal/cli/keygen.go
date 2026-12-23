package cli

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/descoped/dkcp/signature"
)

const keygenHelp = `The private key is written to --out as one unencrypted PKCS#8 PEM block, the
form "dkcp sign --key" reads. The file is created with mode 0600 and is
never overwritten: the command refuses when a file is already there. The
private key is written to that file and nowhere else, never to standard
output and never to a log.

On Windows a file mode says nothing about who can read a file. Protect the
private key file with an ACL, for example:
  icacls <file> /inheritance:r /grant:r "%USERNAME%:R"

Standard output is the public half, as the three fields of an allowlist
entry (key_id, algorithm, public_key). The public key is the string a
signature envelope carries. --public-out also writes it as one PEM block of
type PUBLIC KEY, the form "dkcp verify --key" reads.

Without --key-id the key id is "key-" and the first 16 hex digits of the
SHA-256 of the public key; "dkcp sign" computes the same id from the
private key. A key id is a lookup hint that a signature does not cover.

`

func keygenCommand() *Command {
	return &Command{
		Name:    "keygen",
		Summary: "Generate a signing key pair.",
		Usage:   "--algorithm <name> --out <private key file> [--public-out <file>] [--key-id <id>]",
		Run:     runKeygen,
	}
}

func runKeygen(app *App, fs *flag.FlagSet, args []string) int {
	algorithm := fs.String("algorithm", "", "the signature algorithm, a `name` of the KCP Signature Algorithm Registry: "+strings.Join(implementedAlgorithms(), " or "))
	out := fs.String("out", "", "the `file` the private key is written to, created with mode 0600 and never overwritten. On Windows protect it with an ACL: the mode means nothing there")
	publicOut := fs.String("public-out", "", "a `file` the public key is written to as a PEM block; never overwritten")
	keyID := fs.String("key-id", "", "the key `id` consumers will allowlist the key under (default: derived from the public key)")
	withHelp(fs, keygenHelp+exitCodesHelp("the key pair was generated and written", ""))
	positional, exit, stop := app.parseInterleaved(fs, args)
	if stop {
		return exit
	}
	fail := func(r *refusal) int { return app.fail("keygen", false, r) }
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })

	switch {
	case len(positional) > 0:
		return fail(refuse(ExitUsage, CodeUsage, "unexpected argument %q", positional[0]))
	case *algorithm == "":
		return fail(refuse(ExitUsage, CodeUsage, "--algorithm is required: %s", strings.Join(implementedAlgorithms(), " or ")))
	case *out == "":
		return fail(refuse(ExitUsage, CodeUsage, "--out is required: the file the private key is written to"))
	case set["key-id"] && !validKeyID(*keyID):
		return fail(refuse(ExitUsage, string(signature.ReasonKeyIDInvalid), "--key-id must not be empty and must not hold control characters"))
	case *publicOut != "" && filepath.Clean(*publicOut) == filepath.Clean(*out):
		return fail(refuse(ExitUsage, CodeUsage, "--out and --public-out name the same file"))
	}
	// The registry decides which names exist, and the self-test of this
	// build decides which of them it can use.
	if _, registered := signature.Lookup(*algorithm); !registered {
		return fail(refuse(ExitUsage, string(signature.ReasonAlgorithmUnregistered),
			"unknown algorithm %q: %s", *algorithm, strings.Join(implementedAlgorithms(), " or ")))
	}
	// Both files are looked at before a key exists, so that the usual
	// mistake, a second run with the same names, costs nothing. The check
	// that counts is O_EXCL at creation.
	for _, path := range []string{*out, *publicOut} {
		if path == "" {
			continue
		}
		if _, err := os.Lstat(path); err == nil {
			return fail(refuse(ExitUsage, CodeFileExists, "%s exists already and is not overwritten", path))
		}
	}

	key, err := signature.GenerateKey(*algorithm)
	if err != nil {
		return fail(signatureRefusal(err))
	}
	public := key.PublicKey()
	id := *keyID
	if id == "" {
		id = defaultKeyID(public)
	}
	publicPEM, ok := marshalPublicKeyPEM(public)
	if !ok || id == "" {
		return fail(refuse(ExitUsage, string(signature.ReasonSignFailed), "the generated key has no public key"))
	}
	private, err := key.MarshalPEM()
	if err != nil {
		return fail(signatureRefusal(err))
	}
	r := createExclusive(*out, private, 0o600)
	// The bytes of the private key are needed no longer.
	clear(private)
	if r != nil {
		return fail(r)
	}
	if *publicOut != "" {
		if r := createExclusive(*publicOut, publicPEM, 0o644); r != nil {
			// A private key whose public half was not written as asked is
			// half a result. The file is this run's own, so it is removed.
			os.Remove(*out)
			return fail(r)
		}
	}

	fmt.Fprintf(app.Stdout, "key_id: %s\nalgorithm: %s\npublic_key: %s\n", quoted(id), key.Algorithm(), quoted(public))
	fmt.Fprintf(app.Stderr, "dkcp keygen: wrote the private key to %s\n", safeText(*out))
	if info, err := os.Stat(*out); err == nil {
		switch private, known := tokenFileIsPrivate(info); {
		case !known:
			// The same point as for the bearer token file of the mcp
			// command: on this system the mode 0600 protects nothing.
			fmt.Fprintf(app.Stderr, "dkcp keygen: file modes do not restrict access on this system: protect %s with an ACL\n", safeText(*out))
		case !private:
			// A file system without permissions, such as FAT, gives every
			// file the same mode whatever was asked for.
			app.warn("keygen", CodeKeyFilePermissive, "the private key file %s can be read by other users (mode %04o)", *out, info.Mode().Perm())
		}
	}
	return ExitOK
}

// signatureRefusal turns an error of package signature into a refusal with
// the package's reason as its code. The detail of such an error never holds
// key material.
func signatureRefusal(err error) *refusal {
	var e *signature.Error
	if errors.As(err, &e) {
		return refuse(ExitUsage, string(e.Reason), "%s", e.Detail)
	}
	return refuse(ExitUsage, string(signature.ReasonSignFailed), "the signature library failed")
}
