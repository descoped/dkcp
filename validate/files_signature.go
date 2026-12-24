package validate

import (
	"errors"
	"io"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/internal/rootfs"
	"github.com/descoped/dkcp/signature"
)

// checkSignatureFile compares what the manifest declares about its
// signature with the signature file beside it. It reads the facts that need
// no key: whether the file is there, whether it is an envelope a verifier
// would parse, and whether the declared key id is in it. Whether a
// signature verifies, and what tier that gives, is decided by the signature
// and trust packages. It returns the content of the file when it is a
// well-formed envelope, and nil otherwise.
//
// SPEC.md:278: content_integrity "Declares that the manifest is
// cryptographically signed and how to verify it." SPEC.md:4579: the
// signature is "in a file named <manifest>.sig beside the manifest". The
// specification does not say what a declaration without a file, or a file
// without a declaration, means; both are warnings here (finding F9).
func (f *fileChecker) checkSignatureFile() []byte {
	c := f.c
	trust := c.m.Trust.Value()
	signing := trust.ContentIntegrity.Value().Signing
	block := signing.Value()
	here := at(signing).or(at(c.m.Trust)).or(atBlock(c.m.Block))
	where := field("trust.content_integrity.signing")

	// "method: jws denotes this envelope" (SPEC.md:306); http_signature
	// signs a transfer and leaves no file. A missing method is reported by
	// the static rules and read here as the envelope, the one signature of
	// a manifest file the specification defines.
	method, hasMethod := block.Method.Get()
	declared := block.Enabled.Or(false) && (!hasMethod || method == "jws")

	name := f.manifest + signature.EnvelopeSuffix
	data, state := f.readEnvelope(name)
	switch state {
	case envelopeAbsent:
		if declared {
			c.warnf(diag.SignatureFileMissing, at(block.Enabled).or(here), where.field("enabled"),
				"the manifest declares a signature, but the file %q does not exist", name)
		}
		return nil
	case envelopeUnusable:
		// SPEC.md:4531: "an unsupported or malformed signature envelope"
		// gives the tier failed, "Render refused; nothing emitted". That is
		// worse than no signature, so it is an error.
		c.errorf(diag.SignatureEnvelopeMalformed, here, where,
			"the signature file %q cannot be used: %s", name, ownText(data))
		return nil
	}
	if !declared {
		c.warnf(diag.SignatureNotDeclared, here, where,
			"%q is beside the manifest, and the manifest does not declare signing with enabled: true and method: jws", name)
	}
	envelope, err := signature.ParseEnvelope([]byte(data))
	if err != nil {
		reason := err.Error()
		var e *signature.Error
		if errors.As(err, &e) {
			reason = string(e.Reason)
		}
		c.errorf(diag.SignatureEnvelopeMalformed, here, where,
			"the signature file %q violates the strict parsing rules of the specification: %s", name, ownText(reason))
		return nil
	}
	// SPEC.md:302: signing.key_id is the "Identifier for the specific key
	// used." A key id that no signature carries names another key.
	if keyID, ok := block.KeyID.Get(); ok {
		found := false
		for _, entry := range envelope.Entries() {
			found = found || entry.KeyID == keyID
		}
		if !found {
			c.warnf(diag.SignatureKeyIDMismatch, at(block.KeyID), where.field("key_id"),
				"no signature in %q has the declared key id %q", name, keyID)
		}
	}
	return []byte(data)
}

type envelopeState uint8

const (
	envelopeAbsent envelopeState = iota
	envelopeRead
	envelopeUnusable
)

// readEnvelope reads the signature file. For envelopeUnusable the text
// returned says why.
func (f *fileChecker) readEnvelope(name string) (string, envelopeState) {
	file, err := rootfs.OpenRead(f.root, name)
	switch {
	case err == nil:
	case notExist(err):
		return "", envelopeAbsent
	case f.escapes(err):
		return "it is a symbolic link to a target outside the directory of the manifest", envelopeUnusable
	default:
		return "it cannot be opened: " + cause(err), envelopeUnusable
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "it cannot be examined: " + cause(err), envelopeUnusable
	}
	if !info.Mode().IsRegular() {
		return "it is not a regular file", envelopeUnusable
	}
	// One byte more than the limit, so that the parser sees a file that is
	// too large as too large (rule 1 of SPEC §16.2a).
	data, err := io.ReadAll(io.LimitReader(file, signature.MaxEnvelopeSize+1))
	if err != nil {
		return "it cannot be read: " + cause(err), envelopeUnusable
	}
	return string(data), envelopeRead
}
