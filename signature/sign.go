package signature

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"unicode/utf8"
)

// Signer is one signature to put in an envelope: a private key and the key id consumers allowlist it under.
type Signer struct {
	// KeyID is the envelope's key_id. It is not covered by the signature.
	KeyID string
	// Key is the signing key. Its algorithm is the envelope's algorithm.
	Key *PrivateKey
}

// entryJSON and envelopeJSON fix the member order of a written envelope.
type entryJSON struct {
	KeyID     string `json:"key_id"`
	Algorithm string `json:"algorithm"`
	PublicKey string `json:"public_key"`
	Signature string `json:"signature"`
}

type envelopeJSON struct {
	entryJSON
	Additional []entryJSON `json:"additional_signatures,omitempty"`
}

// Sign signs the exact bytes of a manifest and returns the content of its <manifest>.sig file: JSON with two-space
// indentation and a final newline. top is the top-level signature; each additional signer becomes an element of
// additional_signatures, in order.
//
// Sign refuses a request whose envelope a verifier would refuse: an empty key id, additional signatures under a
// top-level algorithm other than EdDSA, or more than four of them. It also refuses key reuse: two signatures with
// the same public key, or a hybrid key whose component is also another key of the envelope (RFC-0033 §5.3). Before
// it returns, it verifies the envelope it wrote with [Verify].
//
// ML-DSA signing is randomised, so signing the same manifest twice with a hybrid key gives two different envelopes
// that are both valid.
func Sign(manifest []byte, top Signer, additional ...Signer) ([]byte, error) {
	signers := append([]Signer{top}, additional...)
	if len(additional) > MaxAdditionalSignatures {
		return nil, &Error{Reason: ReasonSignShape, Detail: "an envelope carries at most four additional signatures"}
	}
	for _, signer := range signers {
		if signer.Key == nil {
			return nil, &Error{Reason: ReasonKeyMalformed, Detail: "a signer has no key"}
		}
		if signer.KeyID == "" || !utf8.ValidString(signer.KeyID) {
			return nil, &Error{Reason: ReasonKeyIDInvalid, Detail: "a key id is empty or is not valid UTF-8"}
		}
		if !Implemented(signer.Key.algorithm) {
			return nil, &Error{Reason: ReasonAlgorithmUnimplemented,
				Detail: "this build does not implement " + signer.Key.algorithm}
		}
	}
	if len(additional) > 0 && top.Key.algorithm != EdDSA {
		return nil, &Error{Reason: ReasonSignShape,
			Detail: "additional signatures are allowed only under a top-level EdDSA signature"}
	}
	if reusesKey(signers) {
		return nil, &Error{Reason: ReasonKeyReuse, Detail: "two signatures of one envelope share a key or a component key"}
	}

	var out envelopeJSON
	for i, signer := range signers {
		sig, err := signer.Key.sign(manifest)
		if err != nil {
			return nil, err
		}
		entry := entryJSON{
			KeyID:     signer.KeyID,
			Algorithm: signer.Key.algorithm,
			PublicKey: signer.Key.PublicKey(),
			Signature: base64.StdEncoding.EncodeToString(sig),
		}
		if i == 0 {
			out.entryJSON = entry
		} else {
			out.Additional = append(out.Additional, entry)
		}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		return nil, &Error{Reason: ReasonSignFailed, Detail: "the envelope does not encode"}
	}
	// A signer must never hand out an envelope its own verifier refuses.
	if result := Verify(manifest, buf.Bytes()); !result.Verified || len(result.Unsupported()) != 0 {
		return nil, &Error{Reason: ReasonSignFailed, Detail: "the written envelope does not verify: " + result.Detail}
	}
	return buf.Bytes(), nil
}

// reusesKey reports whether two signers share an Ed25519 key or an ML-DSA key, as whole keys or as components.
// That covers two signatures with the same public key, and a hybrid key whose Ed25519 component is also an EdDSA
// key of the envelope.
func reusesKey(signers []Signer) bool {
	for i, a := range signers {
		for _, b := range signers[i+1:] {
			if bytes.Equal(a.Key.edPublic(), b.Key.edPublic()) {
				return true
			}
			if a.Key.mldsa != nil && b.Key.mldsa != nil && a.Key.mldsa.PublicKey().Equal(b.Key.mldsa.PublicKey()) {
				return true
			}
		}
	}
	return false
}
