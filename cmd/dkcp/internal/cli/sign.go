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
	"github.com/descoped/dkcp/sync"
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
    manifest: correct the hash, or the content, and sign again;
  - refuses a manifest with a unit that has a review marker (x-dkcp-review),
    unless --allow-unreviewed: a signature vouches for every unit, and no
    person has confirmed that one. "dkcp accept" confirms it.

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
		Usage:   "--key <private key file> [--key-id <id>] [--out <file>] [--allow-invalid] [--allow-unreviewed] [--max-file-bytes <n>] [--max-unit-entries <n>] [--max-hash-bytes <n>] [--max-hash-entries <n>] [knowledge.yaml]",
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
	allowUnreviewed := fs.Bool("allow-unreviewed", false, "sign a manifest with units that no person has confirmed")
	limit := maxFileFlag(fs, "")
	budget := budgetFlags(fs, "")
	withHelp(fs, signHelp+exitCodesHelp(
		"the envelope was written",
		"refused: the manifest is invalid or over its size limit, a declared content_hash does not verify,\n     or a unit has a review marker"))
	positional, exit, stop := app.parseInterleaved(fs, args)
	if stop {
		return exit
	}
	fail := func(r *refusal) int { return app.fail("sign", false, r) }
	hasher, r := limit()
	if r != nil {
		return fail(r)
	}
	if hasher.Budget, r = budget(); r != nil {
		return fail(r)
	}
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
	case set["key-id"] && signature.CheckKeyID(*keyID) != nil:
		return fail(refuse(ExitUsage, string(signature.ReasonKeyIDInvalid), keyIDRule, "--key-id"))
	}
	outPath := *out
	if outPath == "" {
		outPath = path + signature.EnvelopeSuffix
	}
	if sameTarget(outPath, path) || sameTarget(outPath, *keyPath) {
		return fail(refuse(ExitUsage, CodeUsage, "--out names the manifest or the key file; the envelope would replace it"))
	}

	key, r := readPrivateKey(app, "sign", *keyPath)
	if r != nil {
		return fail(r)
	}

	// A signature covers every byte of the file, and of a manifest over the
	// limit only the first megabyte is read. No flag lifts this: a manifest
	// above the limit is refused by every reader.
	data, r := readManifest(path)
	if r != nil {
		return fail(r)
	}

	c := checkManifest(data, validate.Options{Now: now()})
	if c.invalid() {
		errs := diag.WithSeverity(c.diags, diag.SeverityError)
		writeDiagnostics(app.err(), path, errs)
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
		// The hasher knows the manifest and <manifest>.sig and refuses a
		// unit that contains either. An envelope written anywhere else is
		// one more file to it, so the place is checked here, before a
		// hash is computed: a hash that verifies now and is wrong once the
		// envelope is written would be signed as correct.
		if unit, inside := hashedUnitAt(path, c.m, outPath); inside {
			return fail(refuse(ExitUsage, CodeOutputInHashedUnit,
				"the envelope file %s is in the content of unit %s, which declares a content_hash: writing it would make that hash wrong; give another place with --out",
				outPath, unit))
		}
		ctx, cancel := interruptContext()
		units, r := verifyContentHashes(ctx, path, c.m, hasher)
		cancel()
		if r != nil {
			return fail(r)
		}
		if verified := writeHashFailures(app.err(), path, units); verified != len(units) {
			return fail(refuse(ExitFindings, CodeContentHashNotFresh,
				"%d of %s did not verify and %s was not signed; correct the content_hash, or the content, and sign again",
				len(units)-verified, contentHashes(len(units)), path))
		}
		if marked := sync.Unreviewed(c.m); len(marked) > 0 {
			writeDiagnostics(app.err(), path, marked)
			if !*allowUnreviewed {
				return fail(refuse(ExitFindings, CodeUnitsNotReviewed,
					"%s has %s with a review marker and was not signed; confirm each with \"dkcp accept\", or sign it as it is with --allow-unreviewed", path, plural(len(marked), "unit")))
			}
			app.warn("sign", CodeUnitsNotReviewed, "%s has %s with a review marker; it is signed because --allow-unreviewed was given", path, plural(len(marked), "unit"))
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
	app.outf("%s: signature of %s by key_id %s, algorithm %s\n",
		outPath, path, quoted(id), key.Algorithm())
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
		if signature.CheckKeyID(declared) != nil {
			// The manifest is refused, not the command line: exit code 1.
			return "", refuse(ExitFindings, string(signature.ReasonKeyIDInvalid),
				keyIDRule+"; give a key id with --key-id", "the signing.key_id of the manifest")
		}
		return declared, nil
	}
	id := defaultKeyID(key.PublicKey())
	if id == "" {
		return "", refuse(ExitUsage, string(signature.ReasonKeyMalformed), "the key has no public key")
	}
	return id, nil
}

// hashedUnitAt reports whether a file written at out would change the
// content of a unit that declares a content_hash, and names the unit. That
// is so when out is the unit's content, or when the directory out is
// written into is a directory unit or lies under one.
//
// Nothing is decided on the text of a path. The unit's content is found
// through an os.Root at the manifest's directory, as the hasher finds it.
// The place of out is its directory with every symbolic link resolved, and
// each directory from there up to the top is compared with the unit's by
// file identity, so "docs/../docs/x.sig" and a link into the unit are seen
// for what they are. The hasher follows no symbolic link below a directory
// unit, so the directories above the real place of out are all of a unit's
// content that out can be in.
//
// A unit whose content cannot be found is passed over: verifying its hash
// fails next, with the reason.
func hashedUnitAt(manifestPath string, m *manifest.Manifest, out string) (unit string, inside bool) {
	units := m.Units.Value()
	declared := false
	for i := range units {
		declared = declared || !units[i].ContentHash.IsAbsent()
	}
	if !declared {
		return "", false
	}
	root, err := os.OpenRoot(filepath.Dir(manifestPath))
	if err != nil {
		return "", false
	}
	defer root.Close()

	// What a file at out is now. Writing the envelope replaces the entry at
	// out, so a unit whose content is reached through that entry changes.
	target, targetErr := os.Stat(out)
	var above []os.FileInfo
	if dir, err := filepath.Abs(filepath.Dir(out)); err == nil {
		if dir, err = filepath.EvalSymlinks(dir); err == nil {
			for {
				if info, err := os.Stat(dir); err == nil {
					above = append(above, info)
				}
				parent := filepath.Dir(dir)
				if parent == dir {
					break
				}
				dir = parent
			}
		}
	}

	for i := range units {
		u := &units[i]
		unitPath, hasPath := u.Path.Get()
		if u.ContentHash.IsAbsent() || !hasPath || unitPath == "" {
			continue
		}
		content, err := root.Stat(unitPath)
		if err != nil {
			continue
		}
		hit := targetErr == nil && os.SameFile(target, content)
		if content.IsDir() {
			for _, dir := range above {
				hit = hit || os.SameFile(dir, content)
			}
		}
		if hit {
			id := u.ID.Value()
			if id == "" {
				id = fmt.Sprintf("units[%d]", i)
			}
			return fmt.Sprintf("%s (%s)", id, unitPath), true
		}
	}
	return "", false
}
