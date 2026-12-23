package signature

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
)

// The registered algorithm names (SPEC.md §16.2a). A name is compared byte for byte: "eddsa" and "Ed25519" are not
// registered names.
const (
	// EdDSA is Ed25519 in pure mode (RFC 8032). Every verifier implements it.
	EdDSA = "EdDSA"
	// MLDSA65Ed25519 is the hybrid post-quantum algorithm: the RFC 10073 composite of ML-DSA-65 and Ed25519 with the
	// application context KCP-MANIFEST-SIG-V1 (RFC-0033).
	MLDSA65Ed25519 = "ML-DSA-65-Ed25519"
)

// The registered constructions (RFC-0032 §4.4). The set is closed, like the set of names.
const (
	// ConstructionEd25519Pure is Ed25519 verification of the signature over the message, with no context and no
	// pre-hash.
	ConstructionEd25519Pure = "ed25519-pure"
	// ConstructionRFC10073MLDSAEd25519 is Composite ML-DSA (RFC 10073 §3.3) with Ed25519 and SHA-512.
	ConstructionRFC10073MLDSAEd25519 = "rfc10073-mldsa-ed25519"
)

// Row is one row of the KCP Signature Algorithm Registry, with the fields of RFC-0032 §4.2.
type Row struct {
	// Name is the exact algorithm string of an envelope.
	Name string
	// QuantumSafe says that a valid signature under the row cannot be forged by breaking only its classical
	// component (SPEC.md §16.2b). It is a property of the row, the same in every implementation.
	QuantumSafe bool
	// SPKIPrefixHex is the constant bytes, in lower-case hex, that a decoded public key starts with.
	SPKIPrefixHex string
	// PublicKeyLen is the exact length in bytes of a decoded public key.
	PublicKeyLen int
	// SignatureLen is the exact length in bytes of a decoded signature.
	SignatureLen int
	// Construction names the verification procedure.
	Construction string
	// Params are the constants of the construction. They are zero for ed25519-pure.
	Params Params
}

// Params are the constants a construction takes from its row (RFC-0033 §3.1).
type Params struct {
	// MLDSAParameterSet is the FIPS 204 parameter set, such as "ML-DSA-65".
	MLDSAParameterSet string
	// MLDSAPublicKeyLen is the length in bytes of the ML-DSA public key inside the composite key.
	MLDSAPublicKeyLen int
	// MLDSASignatureLen is the length in bytes of the ML-DSA signature inside the composite signature.
	MLDSASignatureLen int
	// Label is the RFC 10073 signature label. It is part of the message representative and is the context of the
	// ML-DSA primitive.
	Label string
	// Context is the application context bound into the message representative.
	Context string
}

// registry is the production table. It is a constant of this package: nothing reads it from disk or from the
// network, and nothing writes to it. A test proves it equals conformance/upstream/registry/signature-algorithms.json.
var registry = [...]Row{
	{
		Name:          EdDSA,
		QuantumSafe:   false,
		SPKIPrefixHex: "302a300506032b6570032100",
		PublicKeyLen:  44,
		SignatureLen:  64,
		Construction:  ConstructionEd25519Pure,
	},
	{
		Name:          MLDSA65Ed25519,
		QuantumSafe:   true,
		SPKIPrefixHex: "308207d1300a06082b06010505070630038207c100",
		PublicKeyLen:  2005,
		SignatureLen:  3373,
		Construction:  ConstructionRFC10073MLDSAEd25519,
		Params: Params{
			MLDSAParameterSet: "ML-DSA-65",
			MLDSAPublicKeyLen: 1952,
			MLDSASignatureLen: 3309,
			Label:             "COMPSIG-MLDSA65-Ed25519-SHA512",
			Context:           "KCP-MANIFEST-SIG-V1",
		},
	},
}

// Registry returns a copy of the KCP Signature Algorithm Registry, in registration order.
func Registry() []Row {
	rows := make([]Row, len(registry))
	copy(rows, registry[:])
	return rows
}

// Lookup returns the registry row with exactly the given name. The comparison is byte for byte. Registration says
// nothing about whether this build can verify the algorithm; see [Implemented].
func Lookup(algorithm string) (Row, bool) {
	return lookupIn(registry[:], algorithm)
}

func lookupIn(table []Row, algorithm string) (Row, bool) {
	for _, row := range table {
		if row.Name == algorithm {
			return row, true
		}
	}
	return Row{}, false
}

// spkiPrefix returns the prefix bytes of the row.
func (r Row) spkiPrefix() ([]byte, bool) {
	prefix, err := hex.DecodeString(r.SPKIPrefixHex)
	if err != nil || len(prefix) == 0 {
		return nil, false
	}
	return prefix, true
}

// checkEncoding confirms that a decoded key and signature have exactly the encoding the row gives, before any
// cryptographic call (RFC-0032 §5.2). It returns the empty reason when both are right.
func (r Row) checkEncoding(publicKey, sig []byte) Reason {
	prefix, ok := r.spkiPrefix()
	if !ok || len(publicKey) != r.PublicKeyLen || !bytes.HasPrefix(publicKey, prefix) {
		return ReasonPublicKeyEncoding
	}
	if len(sig) != r.SignatureLen {
		return ReasonSignatureLength
	}
	return ""
}

// ValidPublicKey reports whether publicKey is the canonical base64 of a key in exactly the encoding the registry
// gives for the algorithm: the row's prefix and its exact length. It is false for an unregistered algorithm. It
// checks the encoding only, not the key. An allowlist reader uses it to warn about an entry that can match nothing
// (RFC-0032 §7, RFC-0033 §8).
func ValidPublicKey(algorithm, publicKey string) bool {
	_, _, ok := componentKeys(algorithm, publicKey)
	return ok
}

// SharesComponentKey reports whether two public keys hold the same Ed25519 key or the same ML-DSA key, as a whole
// key or as a component of a hybrid key. Each key is given as an envelope or an allowlist carries it, with its
// algorithm. Component keys of a hybrid key must not be used in any other key (RFC-0033 §5.3): a signer refuses
// such an envelope, and a verifier should warn when two candidates of one envelope, or two allowlist entries,
// share one. The result is false when either key does not have its algorithm's encoding.
func SharesComponentKey(algorithmA, publicKeyA, algorithmB, publicKeyB string) bool {
	edA, mldsaA, okA := componentKeys(algorithmA, publicKeyA)
	edB, mldsaB, okB := componentKeys(algorithmB, publicKeyB)
	if !okA || !okB {
		return false
	}
	return bytes.Equal(edA, edB) || (mldsaA != nil && bytes.Equal(mldsaA, mldsaB))
}

// ComponentKeys returns the raw component keys of a public key, given as an envelope or an allowlist carries it:
// the Ed25519 key, and for a hybrid key also the ML-DSA key, which is nil for an EdDSA key. ok is false, and both
// keys are nil, unless publicKey is the canonical base64 of a key in exactly the encoding the registry gives for
// the algorithm ([ValidPublicKey]).
//
// It is the list form of [SharesComponentKey]: two keys share a component key exactly when their Ed25519 keys are
// equal or their ML-DSA keys are equal. A reader of many keys, such as an allowlist, indexes the components once
// and finds a shared one in linear time. It checks the encoding only, not the key.
func ComponentKeys(algorithm, publicKey string) (ed25519Key, mldsaKey []byte, ok bool) {
	return componentKeys(algorithm, publicKey)
}

// componentKeys splits a public key string into its Ed25519 key and, for a hybrid key, its ML-DSA key. ok is false
// unless the string is canonical base64 of a key with the row's prefix and exact length.
func componentKeys(algorithm, publicKey string) (ed, mldsaKey []byte, ok bool) {
	row, registered := Lookup(algorithm)
	if !registered || !canonicalBase64(publicKey) {
		return nil, nil, false
	}
	decoded, err := base64.StdEncoding.Strict().DecodeString(publicKey)
	if err != nil {
		return nil, nil, false
	}
	prefix, hasPrefix := row.spkiPrefix()
	if !hasPrefix || len(decoded) != row.PublicKeyLen || !bytes.HasPrefix(decoded, prefix) {
		return nil, nil, false
	}
	raw := decoded[len(prefix):]
	split := row.Params.MLDSAPublicKeyLen
	if split < 0 || split > len(raw) {
		return nil, nil, false
	}
	if split == 0 {
		return raw, nil, true
	}
	return raw[split:], raw[:split], true
}
