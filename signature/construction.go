package signature

import (
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/sha512"
)

// compositePrefix is the Prefix of RFC 10073 §2.2: the first bytes of every message representative.
const compositePrefix = "CompositeAlgorithmSignatures2025"

// runConstruction runs the verification procedure the row names over the decoded key and signature. known is false
// when the row names a construction this package does not have; the set of constructions is closed. A panic in the
// cryptographic library is a failed verification, like every error it returns (RFC-0032 §5.2).
func runConstruction(row Row, publicKey, message, sig []byte) (valid, known bool) {
	defer func() {
		if recover() != nil {
			valid = false
		}
	}()
	switch row.Construction {
	case ConstructionEd25519Pure:
		return verifyEd25519Pure(row, publicKey, message, sig), true
	case ConstructionRFC10073MLDSAEd25519:
		return verifyComposite(row, publicKey, message, sig), true
	default:
		return false, false
	}
}

func hasConstruction(name string) bool {
	return name == ConstructionEd25519Pure || name == ConstructionRFC10073MLDSAEd25519
}

// verifyEd25519Pure is the construction ed25519-pure: RFC 8032 §5.1.7 over the message itself, with the bytes after
// the prefix as the key. The encoding is checked here as well as by the caller, because tests call a construction
// directly (RFC-0033 §4.2 says the same of the composite).
func verifyEd25519Pure(row Row, publicKey, message, sig []byte) bool {
	if row.checkEncoding(publicKey, sig) != "" {
		return false
	}
	prefix, _ := row.spkiPrefix()
	key := publicKey[len(prefix):]
	// ed25519.Verify panics on a key of another length, so a row whose lengths do not add up is refused first.
	if len(key) != ed25519.PublicKeySize || len(sig) != ed25519.SignatureSize {
		return false
	}
	return ed25519.Verify(key, message, sig)
}

// verifyComposite is the construction rfc10073-mldsa-ed25519 (RFC-0033 §4.2, RFC 10073 §3.3). It is two separate
// verifications over one message representative, joined by AND. There is no input under which one component is
// enough.
func verifyComposite(row Row, publicKey, message, sig []byte) bool {
	if row.checkEncoding(publicKey, sig) != "" {
		return false
	}
	p := row.Params
	params, ok := mldsaParameters(p.MLDSAParameterSet)
	if !ok || params.PublicKeySize() != p.MLDSAPublicKeyLen || params.SignatureSize() != p.MLDSASignatureLen {
		return false
	}
	prefix, _ := row.spkiPrefix()
	raw := publicKey[len(prefix):]
	// The row's lengths must add up: what follows each ML-DSA part is exactly one Ed25519 part (RFC-0033 §3.1).
	if len(raw) != p.MLDSAPublicKeyLen+ed25519.PublicKeySize || len(sig) != p.MLDSASignatureLen+ed25519.SignatureSize {
		return false
	}
	representative, ok := messageRepresentative(p.Label, p.Context, message)
	if !ok {
		return false
	}
	mldsaKey, err := mldsa.NewPublicKey(params, raw[:p.MLDSAPublicKeyLen])
	if err != nil {
		return false
	}
	// Call 1. FIPS 204 ML-DSA.Verify in pure mode. Its context is the Label, never the application context.
	mldsaValid := mldsa.Verify(mldsaKey, representative, sig[:p.MLDSASignatureLen], &mldsa.Options{Context: p.Label}) == nil
	// Call 2. Ed25519 in pure mode. It has no context; the application context reaches it inside the representative.
	edValid := ed25519.Verify(raw[p.MLDSAPublicKeyLen:], representative, sig[p.MLDSASignatureLen:])
	return mldsaValid && edValid
}

// messageRepresentative builds M' = Prefix || Label || len(ctx) || ctx || SHA-512(M) (RFC 10073 §3.2 step 2). Both
// components sign it, so both bind the application context. It fails when the context does not fit the one length
// byte, or the label does not fit the context of the ML-DSA primitive.
func messageRepresentative(label, context string, message []byte) ([]byte, bool) {
	if len(context) > 255 || len(label) > 255 {
		return nil, false
	}
	digest := sha512.Sum512(message)
	representative := make([]byte, 0, len(compositePrefix)+len(label)+1+len(context)+len(digest))
	representative = append(representative, compositePrefix...)
	representative = append(representative, label...)
	representative = append(representative, byte(len(context)))
	representative = append(representative, context...)
	return append(representative, digest[:]...), true
}

// mldsaParameters maps a registry parameter set name to the library's parameter set. Only the sets a registered
// row uses are known.
func mldsaParameters(name string) (mldsa.Parameters, bool) {
	if name == "ML-DSA-65" {
		return mldsa.MLDSA65(), true
	}
	return mldsa.Parameters{}, false
}
