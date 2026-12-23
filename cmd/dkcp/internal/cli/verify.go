package cli

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/signature"
)

const verifyHelp = `The envelope is checked against the exact bytes of the manifest file. For
each signature in it the command prints the key id, the algorithm, the
SHA-256 of the public key and whether the signature verified, with a stable
reason code when it did not.

A signature counts as verified only when it is valid and its public key is
one of the keys given with --key. A key file is one PEM block of type
PUBLIC KEY ("dkcp keygen --public-out", "openssl pkey -pubout") or the
base64 public_key string of an envelope on a line of its own. Get the key
from its owner by a channel other than the envelope: the envelope carries
the public key too, and a signature that is valid for the key beside it
proves nothing about who signed.

The manifest is verified when the envelope is well formed, its top-level
signature and every additional signature in an algorithm this build has are
valid, and at least one of them is by a key given with --key. A key id is
shown as the envelope claims it; a signature does not cover it.

Without --key the command reports the structure of the envelope and gives
no verdict. It never reports a trust tier: that depends on an allowlist and
on the origin of the manifest, which this command does not read.

With --json the output is one JSON document:

  {"file": ..., "envelope": ..., "verdict": "verified", "not_verified" or "no_verdict",
   "reason": code, "rule": n, "message": ..., "keys_given": n, "hints": [...],
   "signatures": [{"position", "key_id", "algorithm", "public_key", "public_key_sha256",
                   "quantum_safe", "status", "reason", "valid_for_envelope_key"}]}

"status" is "verified", "not_verified", "failed" or "unsupported".

`

func verifyCommand() *Command {
	return &Command{
		Name:    "verify",
		Summary: "Verify the signature envelope of a manifest against public keys.",
		Usage:   "[--sig <file>] [--key <public key file>]... [--json] [knowledge.yaml]",
		Run:     runVerify,
	}
}

// Verdicts of verify. None of them is the name of a trust tier.
const (
	verdictVerified    = "verified"
	verdictNotVerified = "not_verified"
	verdictNone        = "no_verdict"
)

// verifyJSON is the --json output of verify.
type verifyJSON struct {
	// File and Envelope are the two files as named or derived.
	File     string `json:"file"`
	Envelope string `json:"envelope"`
	// Verdict is "verified", "not_verified" or "no_verdict". Only
	// "verified" gives exit code 0.
	Verdict string `json:"verdict"`
	// Reason is the stable code of why the verdict is not "verified".
	Reason string `json:"reason,omitempty"`
	// Rule is the number of the strict parsing rule of SPEC §16.2a that a
	// malformed envelope breaks.
	Rule    int    `json:"rule,omitempty"`
	Message string `json:"message,omitempty"`
	// KeysGiven is the number of --key files.
	KeysGiven int `json:"keys_given"`
	// Hints name a likely cause of a signature that is not valid.
	Hints []string `json:"hints,omitempty"`
	// Signatures has one entry for each signature of the envelope, the top
	// level first. It is empty when there is no envelope or it is malformed.
	Signatures []signatureJSON `json:"signatures"`
}

// signatureJSON is one signature of an envelope and what verify found.
type signatureJSON struct {
	// Position is 0 for the top level and 1 to 4 for additional_signatures.
	Position int `json:"position"`
	// KeyID is the key id the envelope claims. The signature does not
	// cover it.
	KeyID     string `json:"key_id"`
	Algorithm string `json:"algorithm"`
	PublicKey string `json:"public_key"`
	// PublicKeySHA256 is the SHA-256 of the decoded public key, in hex.
	PublicKeySHA256 string `json:"public_key_sha256,omitempty"`
	QuantumSafe     bool   `json:"quantum_safe"`
	// Status is "verified" (valid, and by a key given with --key),
	// "not_verified" (valid for the key in the envelope and no more),
	// "failed" (not valid) or "unsupported" (not checked).
	Status string `json:"status"`
	// Reason is the stable code for every status but "verified".
	Reason string `json:"reason,omitempty"`
	// ValidForEnvelopeKey says the signature is valid for the public key
	// the envelope itself carries. Alone it says nothing about the signer.
	ValidForEnvelopeKey bool `json:"valid_for_envelope_key"`
}

func runVerify(app *App, fs *flag.FlagSet, args []string) int {
	sig := fs.String("sig", "", "the envelope `file` (default: the manifest's name with \""+signature.EnvelopeSuffix+"\" added)")
	asJSON := fs.Bool("json", false, "print one JSON document")
	var keyFiles listFlag
	fs.Var(&keyFiles, "key", "a public key `file` a signature may be by; may be repeated")
	withHelp(fs, verifyHelp+exitCodesHelp(
		"verified: the envelope is valid and a signature is by a key given with --key",
		"not verified (also: no envelope, a manifest or an envelope over its size limit), or no verdict because no --key was given"))
	positional, exit, stop := app.parseInterleaved(fs, args)
	if stop {
		return exit
	}
	fail := func(r *refusal) int { return app.fail("verify", *asJSON, r) }

	path := defaultManifest
	switch {
	case len(positional) > 1:
		return fail(refuse(ExitUsage, CodeUsage, "one manifest at most, got %d", len(positional)))
	case len(positional) == 1:
		path = positional[0]
	}
	sigPath := *sig
	if sigPath == "" {
		sigPath = path + signature.EnvelopeSuffix
	}

	var keys []publicKey
	for _, file := range keyFiles {
		data, over, r := readBounded(file, maxKeyFileBytes)
		if r != nil {
			return fail(r)
		}
		if over {
			return fail(refuse(ExitUsage, CodeFileTooLarge, "%s is larger than %d bytes, the limit for a key file", file, maxKeyFileBytes))
		}
		algorithm, encoded, err := signature.ParsePublicKeyFile(data)
		if err != nil {
			r := signatureRefusal(err)
			r.message = file + " is not a public key file (one PEM block of type PUBLIC KEY, or one line of base64): " + r.message
			return fail(r)
		}
		keys = append(keys, publicKey{algorithm: algorithm, encoded: encoded})
	}

	out := verifyJSON{File: path, Envelope: sigPath, KeysGiven: len(keys), Signatures: []signatureJSON{}}
	manifestBytes, r := readManifest(path)
	if r != nil {
		if r.exit != ExitFindings {
			return fail(r)
		}
		// A manifest over the limit: only part of it was read, and a
		// signature covers all of it. That is an answer about the manifest,
		// so it is given as every other "not verified" is.
		out.Verdict, out.Reason, out.Message = verdictNotVerified, r.code, r.message
		return writeVerify(app, *asJSON, out)
	}

	// Lstat, not Stat: a symbolic link to a file that is gone is something
	// at the envelope's place that cannot be read, and must not be answered
	// as "this manifest has no envelope".
	if _, err := os.Lstat(sigPath); errors.Is(err, os.ErrNotExist) {
		// No envelope is another answer than a bad one, and it is not an
		// error of the command: the manifest is not signed.
		out.Verdict, out.Reason = verdictNotVerified, CodeEnvelopeMissing
		out.Message = "there is no signature envelope at " + sigPath
		return writeVerify(app, *asJSON, out)
	}
	// An envelope over the limit is passed on one byte too long, and the
	// verifier refuses it under strict parsing rule 1.
	envelope, _, r := readBounded(sigPath, signature.MaxEnvelopeSize)
	if r != nil {
		return fail(r)
	}

	result := signature.Verify(manifestBytes, envelope)
	// Only a candidate this list holds may be called verified. It is empty
	// when any signature of the envelope failed, and it never holds an
	// entry that was not checked.
	valid := map[int]bool{}
	for _, c := range result.VerifiedCandidates() {
		valid[c.Position] = true
	}
	matched := 0
	for _, c := range result.Candidates {
		s := signatureJSON{
			Position: c.Position, KeyID: c.KeyID, Algorithm: c.Algorithm, PublicKey: c.PublicKey,
			PublicKeySHA256: signature.Fingerprint(c.PublicKey), QuantumSafe: c.QuantumSafe,
			ValidForEnvelopeKey: c.Status == signature.StatusVerified,
		}
		switch {
		case c.Status == signature.StatusUnsupported:
			s.Status, s.Reason = string(signature.StatusUnsupported), string(c.Reason)
		case c.Status != signature.StatusVerified:
			s.Status, s.Reason = string(signature.StatusFailed), string(c.Reason)
		case !valid[c.Position]:
			s.Status, s.Reason = verdictNotVerified, CodeEnvelopeNotVerified
		case len(keys) == 0:
			s.Status, s.Reason = verdictNotVerified, CodeNoKeyGiven
		case givenKey(keys, c):
			s.Status = verdictVerified
			matched++
		default:
			s.Status, s.Reason = verdictNotVerified, CodeKeyNotMatched
		}
		out.Signatures = append(out.Signatures, s)
	}

	switch {
	case !result.Verified:
		out.Verdict, out.Reason, out.Rule = verdictNotVerified, string(result.Reason), result.Rule
		out.Message = withoutReason(result.Detail, result.Reason)
		if result.Reason == signature.ReasonSignatureInvalid {
			out.Message = "a signature is not valid for these manifest bytes: the manifest or the envelope changed after signing"
			// Version control with end-of-line conversion rewrites the
			// signed bytes on checkout; nothing else in the result would
			// name that cause.
			if bytes.Contains(manifestBytes, []byte("\r\n")) {
				out.Hints = append(out.Hints, integrity.HintCRLFSuspected)
			}
		}
	case len(keys) == 0:
		out.Verdict, out.Reason = verdictNone, CodeNoKeyGiven
		out.Message = "no --key was given; a signature that is valid for the key in its own envelope says nothing about who signed"
	case matched == 0:
		out.Verdict, out.Reason = verdictNotVerified, CodeKeyNotMatched
		out.Message = "the envelope is valid, and none of its signatures is by a key given with --key"
	default:
		out.Verdict = verdictVerified
		out.Message = fmt.Sprintf("%d of %s is by a key given with --key", matched, plural(len(out.Signatures), "signature"))
	}
	if result.SharedComponentKey() {
		app.warn("verify", CodeSharedComponentKey, "two signatures of %s share a key or a component key, so one key counts twice", sigPath)
	}
	return writeVerify(app, *asJSON, out)
}

// withoutReason returns the detail of a result without the package name
// and the reason code it may start with: the command prints the code in its
// own place.
func withoutReason(detail string, reason signature.Reason) string {
	rest, found := strings.CutPrefix(detail, "signature: "+string(reason))
	if !found {
		return detail
	}
	rest = strings.TrimPrefix(rest, " at ")
	return strings.TrimPrefix(rest, ": ")
}

// givenKey reports whether the candidate's key is one of the keys given
// with --key: the same algorithm and the same public key string, the two
// members of the allowlist binding that a key file can carry (SPEC §16.2a).
func givenKey(keys []publicKey, c signature.Candidate) bool {
	for _, k := range keys {
		if k.algorithm == c.Algorithm && k.encoded == c.PublicKey {
			return true
		}
	}
	return false
}

func writeVerify(app *App, asJSON bool, out verifyJSON) int {
	exit := ExitFindings
	if out.Verdict == verdictVerified {
		exit = ExitOK
	}
	if asJSON {
		if err := writeJSON(app.Stdout, out); err != nil {
			return app.fail("verify", false, refuse(ExitUsage, CodeWriteFailed, "%v", err))
		}
		return exit
	}
	for _, s := range out.Signatures {
		fmt.Fprintf(app.Stdout, "%s: signature %d: key_id %s algorithm %s", safeText(out.Envelope), s.Position,
			safeText(quoted(s.KeyID)), safeText(s.Algorithm))
		if s.PublicKeySHA256 != "" {
			fmt.Fprintf(app.Stdout, " key sha256:%s", s.PublicKeySHA256)
		}
		switch s.Status {
		case verdictVerified:
			fmt.Fprintln(app.Stdout, ": verified")
		case verdictNotVerified:
			fmt.Fprintf(app.Stdout, ": not verified [%s]\n", s.Reason)
		default:
			fmt.Fprintf(app.Stdout, ": %s [%s]\n", s.Status, s.Reason)
		}
	}
	verdict := map[string]string{
		verdictVerified: "verified", verdictNotVerified: "not verified", verdictNone: "no verdict",
	}[out.Verdict]
	fmt.Fprintf(app.Stdout, "%s: %s: %s", safeText(out.File), verdict, safeText(out.Message))
	if out.Reason != "" {
		fmt.Fprintf(app.Stdout, " [%s]", out.Reason)
	}
	fmt.Fprintln(app.Stdout)
	for _, hint := range out.Hints {
		if hint == integrity.HintCRLFSuspected {
			fmt.Fprintf(app.Stdout, "%s: hint: the manifest has CRLF line endings; a checkout with end-of-line conversion changes the signed bytes [%s]\n",
				safeText(out.File), hint)
		}
	}
	return exit
}
