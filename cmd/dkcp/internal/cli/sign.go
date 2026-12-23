package cli

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/signature"
	"github.com/descoped/dkcp/validate"
)

func signCommand() *Command { return newSignCommand(time.Now) }

const signHelp = `The signature covers the exact bytes of the manifest file. It is written as
the signature envelope of the specification (SPEC 16.2a), by default to
<manifest>.sig beside the manifest, through a temporary file and a rename.
The algorithm is that of the key.

Before it signs, the command
  - validates the manifest and refuses an invalid one, unless --allow-invalid;
  - verifies every content_hash the manifest declares against the content
    beside it and refuses when one does not verify. It does not rewrite the
    manifest: correct the hash, or the content, and sign again.

The key id is --key-id, or else trust.content_integrity.signing.key_id of
the manifest, or else the id "dkcp keygen" derives from the public key.

On Unix the command warns when the private key file can be read by other
users. On Windows it cannot tell: protect the file with an ACL.

`

// newSignCommand returns the sign command with its clock: the validation
// before signing judges validity windows against it.
func newSignCommand(now func() time.Time) *Command {
	return &Command{
		Name:    "sign",
		Summary: "Sign a manifest: write its signature envelope.",
		Usage:   "--key <private key file> [--key-id <id>] [--out <file>] [--allow-invalid] [knowledge.yaml]",
		Run: func(app *App, fs *flag.FlagSet, args []string) int {
			return runSign(app, fs, args, now)
		},
	}
}

func runSign(app *App, fs *flag.FlagSet, args []string, now func() time.Time) int {
	keyPath := fs.String("key", "", "the private key `file`: one unencrypted PKCS#8 PEM block, as \"dkcp keygen\" writes it")
	keyID := fs.String("key-id", "", "the key `id` written to the envelope (default: the manifest's signing.key_id, or else derived from the public key)")
	out := fs.String("out", "", "the envelope `file` (default: the manifest's name with \""+signature.EnvelopeSuffix+"\" added)")
	allowInvalid := fs.Bool("allow-invalid", false, "sign a manifest that has validation errors")
	withHelp(fs, signHelp+exitCodesHelp(
		"the envelope was written",
		"refused: the manifest is invalid, or a declared content_hash does not verify"))
	positional, exit, stop := app.parseInterleaved(fs, args)
	if stop {
		return exit
	}
	fail := func(r *refusal) int { return app.fail("sign", false, r) }
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })

	path := defaultManifest
	switch {
	case len(positional) > 1:
		return fail(refuse(ExitUsage, CodeUsage, "one manifest at most, got %d", len(positional)))
	case len(positional) == 1:
		path = positional[0]
	}
	switch {
	case *keyPath == "":
		return fail(refuse(ExitUsage, CodeUsage, "--key is required: the private key file"))
	case set["key-id"] && !validKeyID(*keyID):
		return fail(refuse(ExitUsage, string(signature.ReasonKeyIDInvalid), "--key-id must not be empty and must not hold control characters"))
	}
	outPath := *out
	if outPath == "" {
		outPath = path + signature.EnvelopeSuffix
	}
	if sameFile(outPath, path) || sameFile(outPath, *keyPath) {
		return fail(refuse(ExitUsage, CodeUsage, "--out names the manifest or the key file; the envelope would replace it"))
	}

	key, r := readPrivateKey(app, "sign", *keyPath)
	if r != nil {
		return fail(r)
	}

	data, over, r := readBounded(path, maxManifestBytes)
	if r != nil {
		return fail(r)
	}
	if over {
		// A signature covers every byte of the file, and only the first
		// megabyte was read. No flag lifts this: a manifest above the limit
		// is refused by every reader.
		return fail(refuse(ExitFindings, string(diag.TooLarge), "%s is larger than %d bytes, the limit for a manifest", path, maxManifestBytes))
	}

	c := checkManifest(data, validate.Options{Now: now()})
	if c.invalid() {
		errs := diag.WithSeverity(c.diags, diag.SeverityError)
		writeDiagnostics(app.Stderr, path, errs)
		if !*allowInvalid {
			return fail(refuse(ExitFindings, CodeManifestInvalid,
				"%s is invalid (%s) and was not signed; correct it, or sign it as it is with --allow-invalid", path, plural(len(errs), "error")))
		}
		app.warn("sign", CodeManifestInvalid, "%s is invalid (%s); it is signed because --allow-invalid was given", path, plural(len(errs), "error"))
	}

	// SPEC.md:3507 has "kcp sign" bring every content_hash up to date before
	// it signs. This command does not change the manifest; it refuses to
	// put a signature under a digest that is not the digest of the content.
	if c.m == nil {
		app.warn("sign", CodeManifestInvalid, "%s cannot be read as a manifest, so no content_hash was checked", path)
	} else {
		ctx, cancel := interruptContext()
		units, r := verifyContentHashes(ctx, path, c.m)
		cancel()
		if r != nil {
			return fail(r)
		}
		if verified := writeHashFailures(app.Stderr, path, units); verified != len(units) {
			return fail(refuse(ExitFindings, CodeContentHashNotFresh,
				"%d of %s did not verify and %s was not signed; correct the content_hash, or the content, and sign again",
				len(units)-verified, contentHashes(len(units)), path))
		}
	}

	id, r := signingKeyID(app, *keyID, c.m, key)
	if r != nil {
		return fail(r)
	}
	envelope, err := signature.Sign(data, signature.Signer{KeyID: id, Key: key})
	if err != nil {
		return fail(signatureRefusal(err))
	}
	// An envelope is public: it carries a public key and a signature.
	if r := writeAtomic(outPath, envelope, 0o644); r != nil {
		return fail(r)
	}
	fmt.Fprintf(app.Stdout, "%s: signature of %s by key_id %s, algorithm %s\n",
		safeText(outPath), safeText(path), safeText(quoted(id)), key.Algorithm())
	return ExitOK
}

// readPrivateKey reads and parses a private key file. It warns, on Unix,
// when the file can be read by other users. Nothing of the file's content
// goes into a message: the errors of the signature package name the problem
// and never the bytes.
func readPrivateKey(app *App, command, path string) (*signature.PrivateKey, *refusal) {
	data, over, r := readBounded(path, maxKeyFileBytes)
	if r != nil {
		return nil, r
	}
	defer clear(data)
	if over {
		return nil, refuse(ExitUsage, CodeFileTooLarge, "%s is larger than %d bytes, the limit for a key file", path, maxKeyFileBytes)
	}
	// The check is made only where the permission bits mean something; see
	// tokenFileIsPrivate.
	if info, err := os.Stat(path); err == nil {
		if private, known := tokenFileIsPrivate(info); known && !private {
			app.warn(command, CodeKeyFilePermissive, "the private key file %s can be read by other users (mode %04o)", path, info.Mode().Perm())
		}
	}
	key, err := signature.ParsePrivateKey(data)
	if err != nil {
		r := signatureRefusal(err)
		r.message = path + ": " + r.message
		return nil, r
	}
	return key, nil
}

// signingKeyID chooses the key id of the envelope: the one given on the
// command line, or the one the manifest declares for its signature, or the
// one derived from the public key. It warns when the first two disagree: a
// consumer that reads signing.key_id from the manifest would look for a key
// the envelope does not name.
func signingKeyID(app *App, given string, m *manifest.Manifest, key *signature.PrivateKey) (string, *refusal) {
	declared := ""
	if m != nil {
		declared = m.Trust.Value().ContentIntegrity.Value().Signing.Value().KeyID.Value()
	}
	switch {
	case given != "":
		if declared != "" && declared != given {
			app.warn("sign", CodeKeyIDDiffers, "the manifest declares signing.key_id %s and the envelope is written with key_id %s", quoted(declared), quoted(given))
		}
		return given, nil
	case declared != "":
		if !validKeyID(declared) {
			return "", refuse(ExitUsage, string(signature.ReasonKeyIDInvalid),
				"the signing.key_id of the manifest holds control characters; give a key id with --key-id")
		}
		return declared, nil
	}
	id := defaultKeyID(key.PublicKey())
	if id == "" {
		return "", refuse(ExitUsage, string(signature.ReasonKeyMalformed), "the key has no public key")
	}
	return id, nil
}

// sameFile reports whether two paths name the same file: the same path
// after cleaning, or the same file on disk when both exist.
func sameFile(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}
