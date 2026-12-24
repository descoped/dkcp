package signature

import (
	"bytes"
	"crypto/ed25519"
	"crypto/mldsa"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
)

// pemTypePrivateKey is the PEM label of an unencrypted PKCS#8 private key (RFC 7468 §10).
const pemTypePrivateKey = "PRIVATE KEY"

// maxPrivateKeyFileSize bounds the input of ParsePrivateKey. A key file of either algorithm is under 300 bytes.
const maxPrivateKeyFileSize = 16384

// A private key of either algorithm has a fixed length, so its PKCS#8 encoding is written and recognised by a
// constant prefix and an exact length, as the registry does for public keys. No general DER parser runs over a
// secret.
const (
	// ed25519PKCS8PrefixHex is the start of the PKCS#8 encoding of an Ed25519 private key (RFC 8410 §7): version 0,
	// the algorithm identifier 1.3.101.112, and the headers of an OCTET STRING that holds the CurvePrivateKey, an
	// OCTET STRING of the 32-byte seed. It is what OpenSSL, Node and Go write.
	ed25519PKCS8PrefixHex = "302e020100300506032b657004220420"
	// compositePKCS8PrefixHex is the start of the PKCS#8 encoding of an ML-DSA-65-Ed25519 private key (RFC 10073
	// §5.3): version 0, the algorithm identifier 1.3.6.1.5.5.7.6.48 without parameters, and the header of a
	// 64-byte OCTET STRING. The 64 bytes are the 32-byte ML-DSA seed and then the 32-byte Ed25519 seed, with no
	// further wrapping (RFC 10073 §4.2).
	compositePKCS8PrefixHex = "3051020100300a06082b060105050706300440"
)

// PrivateKey is a signing key of one registered algorithm. It holds the seed of each component.
type PrivateKey struct {
	algorithm string
	ed        ed25519.PrivateKey
	mldsa     *mldsa.PrivateKey // nil for EdDSA
}

// GenerateKey generates a new random private key of a registered algorithm. For ML-DSA-65-Ed25519 the two
// components are generated independently, and neither may be used in any other key (RFC-0033 §5.3).
func GenerateKey(algorithm string) (*PrivateKey, error) {
	if _, registered := Lookup(algorithm); !registered {
		return nil, &Error{Reason: ReasonAlgorithmUnregistered, Detail: "no registered algorithm has this name"}
	}
	if !Implemented(algorithm) {
		return nil, &Error{Reason: ReasonAlgorithmUnimplemented, Detail: "the self-test of " + algorithm + " failed"}
	}
	_, ed, err := ed25519.GenerateKey(nil)
	if err != nil {
		return nil, &Error{Reason: ReasonSignFailed, Detail: "Ed25519 key generation failed"}
	}
	key := &PrivateKey{algorithm: algorithm, ed: ed}
	if algorithm == MLDSA65Ed25519 {
		key.mldsa, err = mldsa.GenerateKey(mldsa.MLDSA65())
		if err != nil {
			return nil, &Error{Reason: ReasonSignFailed, Detail: "ML-DSA-65 key generation failed"}
		}
	}
	return key, nil
}

// ParsePrivateKey reads a private key file: exactly one unencrypted PKCS#8 PEM block, with nothing but white space
// before and after it. An Ed25519 key (RFC 8410) is an EdDSA key. A composite key with the algorithm identifier
// id-MLDSA65-Ed25519-SHA512 (RFC 10073 §5.3) is an ML-DSA-65-Ed25519 key. Every other key type is refused, and so
// is a version 2 structure that also carries the public key: only the fixed-length version 1 encoding is read.
func ParsePrivateKey(pemData []byte) (*PrivateKey, error) {
	bad := func(detail string) (*PrivateKey, error) {
		return nil, &Error{Reason: ReasonKeyMalformed, Detail: detail}
	}
	if len(pemData) > maxPrivateKeyFileSize {
		return bad("the key file is too large")
	}
	// pem.Decode skips whatever precedes the first block. Content after the block is refused below, and content
	// before it is refused here, so that the file is the block and white space, and nothing else.
	pemData = bytes.TrimSpace(pemData)
	if !bytes.HasPrefix(pemData, []byte("-----BEGIN ")) {
		return bad("the file does not start with a PEM block")
	}
	// pem.Decode also skips a block it cannot decode and returns the next one. A file with a damaged block and
	// then a second key would load the second key without a word, so more than one block start is refused.
	if bytes.Count(pemData, []byte("-----BEGIN")) != 1 {
		return bad("the file does not contain exactly one PEM block")
	}
	block, rest := pem.Decode(pemData)
	if block == nil {
		return bad("the file has no PEM block")
	}
	if block.Type != pemTypePrivateKey || len(block.Headers) != 0 {
		return bad("the PEM block is not an unencrypted PKCS#8 private key")
	}
	if len(bytes.TrimSpace(rest)) != 0 {
		return bad("the file has content after the PEM block")
	}
	der := block.Bytes
	if seeds, ok := afterPrefix(der, compositePKCS8PrefixHex); ok {
		if len(seeds) != mldsa.PrivateKeySize+ed25519.SeedSize {
			return bad("the composite private key does not have two 32-byte seeds")
		}
		mldsaKey, err := mldsa.NewPrivateKey(mldsa.MLDSA65(), seeds[:mldsa.PrivateKeySize])
		if err != nil {
			return bad("the ML-DSA-65 seed is invalid")
		}
		ed := ed25519.NewKeyFromSeed(seeds[mldsa.PrivateKeySize:])
		return &PrivateKey{algorithm: MLDSA65Ed25519, ed: ed, mldsa: mldsaKey}, nil
	}
	if seed, ok := afterPrefix(der, ed25519PKCS8PrefixHex); ok {
		if len(seed) != ed25519.SeedSize {
			return bad("the Ed25519 private key does not have a 32-byte seed")
		}
		return &PrivateKey{algorithm: EdDSA, ed: ed25519.NewKeyFromSeed(seed)}, nil
	}
	return bad("the key is not an Ed25519 or an ML-DSA-65-Ed25519 key in its PKCS#8 version 1 encoding")
}

// afterPrefix returns what follows the prefix in der, when der starts with it.
func afterPrefix(der []byte, prefixHex string) ([]byte, bool) {
	prefix, err := hex.DecodeString(prefixHex)
	if err != nil || !bytes.HasPrefix(der, prefix) {
		return nil, false
	}
	return der[len(prefix):], true
}

// Algorithm returns the registered name of the key's algorithm.
func (k *PrivateKey) Algorithm() string {
	return k.algorithm
}

// PublicKey returns the public key as an envelope and an allowlist carry it: the canonical base64 of the DER
// SubjectPublicKeyInfo, in the encoding the registry gives for the algorithm. A key that was not made by
// [GenerateKey] or [ParsePrivateKey] has no public key, and the result is empty.
func (k *PrivateKey) PublicKey() string {
	if !k.usable() {
		return ""
	}
	return base64.StdEncoding.EncodeToString(k.publicKeyDER())
}

// usable reports whether the key holds the seeds its algorithm needs. The zero value does not.
func (k *PrivateKey) usable() bool {
	if k == nil || len(k.ed) != ed25519.PrivateKeySize {
		return false
	}
	switch k.algorithm {
	case EdDSA:
		return k.mldsa == nil
	case MLDSA65Ed25519:
		return k.mldsa != nil
	default:
		return false
	}
}

// Format writes the algorithm name and nothing else, for every verb. Without it, fmt prints the fields of the
// struct, and the Ed25519 seed with them: in a "%v", in an error that wraps the key, in a text log line.
func (k PrivateKey) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, "signature.PrivateKey("+k.algorithm+")")
}

// LogValue keeps the seeds out of structured logs, whatever the handler does with a struct.
func (k PrivateKey) LogValue() slog.Value {
	return slog.StringValue("signature.PrivateKey(" + k.algorithm + ")")
}

func (k *PrivateKey) publicKeyDER() []byte {
	row, _ := Lookup(k.algorithm)
	der, _ := row.spkiPrefix()
	if k.mldsa != nil {
		der = append(der, k.mldsa.PublicKey().Bytes()...)
	}
	return append(der, k.edPublic()...)
}

func (k *PrivateKey) edPublic() []byte {
	if len(k.ed) != ed25519.PrivateKeySize {
		return nil
	}
	public, _ := k.ed.Public().(ed25519.PublicKey)
	return public
}

// MarshalPEM returns the key as one PKCS#8 PEM block, the form [ParsePrivateKey] reads. The result is a secret: a
// caller that writes it to a file gives the file mode 0600.
func (k *PrivateKey) MarshalPEM() ([]byte, error) {
	prefixHex := ed25519PKCS8PrefixHex
	if k.mldsa != nil {
		prefixHex = compositePKCS8PrefixHex
	}
	der, err := hex.DecodeString(prefixHex)
	if err != nil || !k.usable() {
		return nil, &Error{Reason: ReasonKeyMalformed, Detail: "the key was not created by this package"}
	}
	if k.mldsa != nil {
		der = append(der, k.mldsa.Bytes()...)
	}
	der = append(der, k.ed.Seed()...)
	return pem.EncodeToMemory(&pem.Block{Type: pemTypePrivateKey, Bytes: der}), nil
}

// sign returns the signature bytes of message in the key's algorithm.
func (k *PrivateKey) sign(message []byte) ([]byte, error) {
	row, registered := Lookup(k.algorithm)
	if !registered || !k.usable() {
		return nil, &Error{Reason: ReasonKeyMalformed, Detail: "the key was not created by this package"}
	}
	switch row.Construction {
	case ConstructionEd25519Pure:
		return ed25519.Sign(k.ed, message), nil
	case ConstructionRFC10073MLDSAEd25519:
		if k.mldsa == nil {
			return nil, &Error{Reason: ReasonKeyMalformed, Detail: "the key has no ML-DSA component"}
		}
		// RFC 10073 §3.2: both components sign the message representative, and the ML-DSA primitive takes the Label
		// as its context.
		representative, ok := messageRepresentative(row.Params.Label, row.Params.Context, message)
		if !ok {
			return nil, &Error{Reason: ReasonSignFailed, Detail: "the message representative cannot be built"}
		}
		mldsaSig, err := k.mldsa.Sign(nil, representative, &mldsa.Options{Context: row.Params.Label})
		if err != nil {
			return nil, &Error{Reason: ReasonSignFailed, Detail: "ML-DSA signing failed"}
		}
		return append(mldsaSig, ed25519.Sign(k.ed, representative)...), nil
	default:
		return nil, &Error{Reason: ReasonAlgorithmUnimplemented, Detail: "no signer for " + row.Construction}
	}
}
