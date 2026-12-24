package signature

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Reasons a public key file or a key id is refused. ReasonPublicKeyEncoding and ReasonKeyIDInvalid, declared with
// the other reasons, are used here too.
const (
	// ReasonPublicKeyFileTooLarge: the public key file exceeds 16 KiB
	// ([MaxPublicKeyFileSize]).
	ReasonPublicKeyFileTooLarge Reason = "public_key_file_too_large"
	// ReasonPublicKeyMalformed: the public key file is neither one PEM block of
	// type PUBLIC KEY nor one line of canonical base64. Only surrounding white
	// space is allowed.
	ReasonPublicKeyMalformed Reason = "public_key_malformed"
)

// MaxPublicKeyFileSize bounds the input of ParsePublicKeyFile. The largest public key of the registry, in PEM, is
// under 3,000 bytes. A caller that reads the file reads at most one byte more than this.
const MaxPublicKeyFileSize = 16384

// MaxKeyIDLength is the longest key id CheckKeyID accepts, in bytes.
const MaxKeyIDLength = 256

// pemTypePublicKey is the PEM label of a DER SubjectPublicKeyInfo (RFC 7468 §13).
const pemTypePublicKey = "PUBLIC KEY"

// ParsePublicKeyFile reads a public key file in one of two forms of the same bytes:
//
//   - one PEM block of type PUBLIC KEY that holds the DER SubjectPublicKeyInfo, which is what MarshalPublicKeyPEM
//     and "openssl pkey -pubout" write;
//   - the canonical base64 of that DER on a line of its own, which is the public_key string of an envelope and of
//     an allowlist entry.
//
// Like a private key file it is the key and white space, and nothing else. The specification does not define the
// file (finding CL4 in docs/spec-findings.md); these are the two forms a key already has elsewhere in it.
//
// It returns the key as an envelope carries it, and the registry row whose encoding the key has. The rows have
// different prefixes and lengths, so at most one fits. The algorithm names the kind of the key in the file; it never
// decides the algorithm of a signature, which is the one its envelope declares (SPEC.md §16.2a). The encoding is
// checked, not the key: see ValidPublicKey.
//
// The error is an *Error with ReasonPublicKeyFileTooLarge, ReasonPublicKeyMalformed, or ReasonPublicKeyEncoding
// when the file is well formed and its key has the encoding of no registered algorithm.
func ParsePublicKeyFile(data []byte) (algorithm, publicKey string, err error) {
	bad := func(reason Reason, detail string) (string, string, error) {
		return "", "", &Error{Reason: reason, Detail: detail}
	}
	if len(data) > MaxPublicKeyFileSize {
		return bad(ReasonPublicKeyFileTooLarge, "the public key file is too large")
	}
	data = bytes.TrimSpace(data)
	if bytes.HasPrefix(data, []byte("-----BEGIN ")) {
		// pem.Decode skips a block it cannot decode and returns the next one, so a file with more than one block
		// start is refused, as ParsePrivateKey refuses it.
		if bytes.Count(data, []byte("-----BEGIN")) != 1 {
			return bad(ReasonPublicKeyMalformed, "the file does not contain exactly one PEM block")
		}
		block, rest := pem.Decode(data)
		switch {
		case block == nil:
			return bad(ReasonPublicKeyMalformed, "the file has no PEM block")
		case block.Type != pemTypePublicKey || len(block.Headers) != 0:
			return bad(ReasonPublicKeyMalformed, "the PEM block is not of type PUBLIC KEY")
		case len(bytes.TrimSpace(rest)) != 0:
			return bad(ReasonPublicKeyMalformed, "the file has content after the PEM block")
		}
		publicKey = base64.StdEncoding.EncodeToString(block.Bytes)
	} else {
		publicKey = string(data)
		if _, ok := decodeCanonicalBase64(publicKey); !ok || publicKey == "" {
			return bad(ReasonPublicKeyMalformed, "the file is neither a PEM block nor one line of canonical base64")
		}
	}
	algorithm, ok := publicKeyAlgorithm(publicKey)
	if !ok {
		return bad(ReasonPublicKeyEncoding, "the key does not match the encoding of a registered algorithm")
	}
	return algorithm, publicKey, nil
}

// MarshalPublicKeyPEM returns a public key file for the key: one PEM block of type PUBLIC KEY. publicKey is the
// key as an envelope carries it and as PrivateKey.PublicKey returns it. A string that is not the encoding of a
// key of a registered algorithm is refused with ReasonPublicKeyEncoding, so that no file is written that
// ParsePublicKeyFile would not read.
func MarshalPublicKeyPEM(publicKey string) ([]byte, error) {
	der, ok := decodeCanonicalBase64(publicKey)
	if _, registered := publicKeyAlgorithm(publicKey); !ok || !registered {
		return nil, &Error{Reason: ReasonPublicKeyEncoding, Detail: "the key does not match the encoding of a registered algorithm"}
	}
	return pem.EncodeToMemory(&pem.Block{Type: pemTypePublicKey, Bytes: der}), nil
}

// Fingerprint returns the SHA-256 of the key's DER SubjectPublicKeyInfo in lower-case hex: a short name for a
// public key that a person can compare, and the same value "openssl pkey -pubin -outform DER | sha256sum" prints.
// publicKey is the key as an envelope carries it. The result is empty when it is not canonical base64. The key
// need not be of a registered algorithm, so the key of an unsupported signature has a fingerprint too.
//
// A fingerprint identifies a key; it is not a key id. A key id is whatever its owner chose and the signature does
// not cover it (SPEC.md §16.2a).
func Fingerprint(publicKey string) string {
	der, ok := decodeCanonicalBase64(publicKey)
	if !ok || len(der) == 0 {
		return ""
	}
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

// CheckKeyID applies the rule for a key id that a signer writes into an envelope or a tool writes into an
// allowlist: 1 to [MaxKeyIDLength] bytes of valid UTF-8, with no control character, no line or paragraph
// separator, no character that is not shown (a zero width space, a soft hyphen, a bidirectional control, a
// variation selector) and no white space at either end. A key id is shown to people and typed into allowlists,
// so one that cannot be read or typed back, or that looks like another one, is refused where it would be
// created. The error is an *Error with ReasonKeyIDInvalid.
//
// This is the rule for writing. For reading, the strict parsing rules accept every non-empty string of Unicode
// scalar values as key_id (SPEC.md §16.2a, rule 5), and ParseEnvelope follows them: an envelope another tool
// wrote with a key id this function refuses is still a well-formed envelope, and refusing it would turn a valid
// signature into a failed one that every other verifier accepts (finding CL10 in docs/spec-findings.md). Sign
// applies this rule, so dkcp never writes such a key id.
func CheckKeyID(id string) error {
	bad := func(detail string) error { return &Error{Reason: ReasonKeyIDInvalid, Detail: detail} }
	switch {
	case id == "":
		return bad("a key id is empty")
	case len(id) > MaxKeyIDLength:
		return bad("a key id is longer than 256 bytes")
	case !utf8.ValidString(id):
		return bad("a key id is not valid UTF-8")
	case strings.TrimSpace(id) != id:
		return bad("a key id starts or ends with white space")
	}
	for _, r := range id {
		switch {
		case unicode.IsControl(r) || r == 0x2028 || r == 0x2029:
			return bad("a key id contains a control character")
		case unicode.In(r, unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point):
			// Cf has the bidirectional controls as well.
			return bad("a key id contains an invisible character")
		}
	}
	return nil
}

// publicKeyAlgorithm returns the registry row whose key encoding the string has.
func publicKeyAlgorithm(publicKey string) (string, bool) {
	for _, row := range Registry() {
		if ValidPublicKey(row.Name, publicKey) {
			return row.Name, true
		}
	}
	return "", false
}

// decodeCanonicalBase64 decodes standard base64 with padding and refuses every other spelling of the same bytes:
// white space, a missing or surplus "=", and non-zero bits after the last byte.
func decodeCanonicalBase64(s string) ([]byte, bool) {
	raw, err := base64.StdEncoding.Strict().DecodeString(s)
	if err != nil || base64.StdEncoding.EncodeToString(raw) != s {
		return nil, false
	}
	return raw, true
}
