package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"strings"
	"unicode/utf8"

	"github.com/descoped/dkcp/signature"
)

// maxKeyFileBytes bounds the read of a key file. A private key is under 300
// bytes and the largest public key, in PEM, under 3000.
const maxKeyFileBytes = 16 << 10

// pemTypePublicKey is the PEM label of a DER SubjectPublicKeyInfo
// (RFC 7468 §13).
const pemTypePublicKey = "PUBLIC KEY"

// publicKey is a public key as an envelope and an allowlist carry it.
type publicKey struct {
	// algorithm is the registry row whose encoding the key has.
	algorithm string
	// encoded is the canonical base64 of the DER SubjectPublicKeyInfo.
	encoded string
}

// implementedAlgorithms returns the names of the signature algorithms this
// build can use, in registry order. The list is asked from the signature
// package every time, so a new row of the registry appears here without a
// change to this command.
func implementedAlgorithms() []string {
	var names []string
	for _, row := range signature.Registry() {
		if signature.Implemented(row.Name) {
			names = append(names, row.Name)
		}
	}
	return names
}

// algorithmOfPublicKey returns the registry row whose key encoding the
// string has. The rows have different prefixes and lengths, so at most one
// fits. This names the kind of a key file; it never decides the algorithm
// of a signature, which is the one its envelope declares (SPEC §16.2a).
func algorithmOfPublicKey(encoded string) (string, bool) {
	for _, row := range signature.Registry() {
		if signature.ValidPublicKey(row.Name, encoded) {
			return row.Name, true
		}
	}
	return "", false
}

// parsePublicKeyFile reads a public key file in one of two forms: one PEM
// block of type PUBLIC KEY, which is what "dkcp keygen --public-out" and
// "openssl pkey -pubout" write, or the canonical base64 string of an
// envelope's public_key on a line of its own. Like a private key file it is
// the key and white space, and nothing else. The key must have the encoding
// of a registered algorithm.
func parsePublicKeyFile(data []byte) (publicKey, bool) {
	data = bytes.TrimSpace(data)
	var encoded string
	if bytes.HasPrefix(data, []byte("-----BEGIN ")) {
		// pem.Decode skips a block it cannot decode and returns the next
		// one, so a file with more than one block start is refused.
		if bytes.Count(data, []byte("-----BEGIN")) != 1 {
			return publicKey{}, false
		}
		block, rest := pem.Decode(data)
		if block == nil || block.Type != pemTypePublicKey || len(block.Headers) != 0 || len(bytes.TrimSpace(rest)) != 0 {
			return publicKey{}, false
		}
		encoded = base64.StdEncoding.EncodeToString(block.Bytes)
	} else {
		encoded = string(data)
	}
	algorithm, ok := algorithmOfPublicKey(encoded)
	if !ok {
		return publicKey{}, false
	}
	return publicKey{algorithm: algorithm, encoded: encoded}, true
}

// marshalPublicKeyPEM returns the public key as one PEM block of type
// PUBLIC KEY. ok is false when encoded is not canonical base64.
func marshalPublicKeyPEM(encoded string) ([]byte, bool) {
	der, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil {
		return nil, false
	}
	return pem.EncodeToMemory(&pem.Block{Type: pemTypePublicKey, Bytes: der}), true
}

// fingerprint returns the SHA-256 of the key's DER SubjectPublicKeyInfo in
// lower-case hex: a short name for a key that a person can compare. It is
// empty when encoded is not base64.
func fingerprint(encoded string) string {
	der, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

// defaultKeyID returns the key id a key has when its owner names none:
// "key-" and the first 16 digits of the key's fingerprint. keygen prints it
// and sign computes it again from the private key, so the two agree without
// a file that records it. A key id is a lookup hint and is not covered by
// the signature (SPEC §16.2a), so a short one is enough: the public key
// itself is what a consumer compares.
func defaultKeyID(encoded string) string {
	fp := fingerprint(encoded)
	if len(fp) < 16 {
		return ""
	}
	return "key-" + fp[:16]
}

// validKeyID reports whether a key id given on the command line can be
// written to an envelope: not empty, valid UTF-8, and free of characters
// that are unsafe on a terminal. The envelope format itself allows any
// non-empty string; a key id is shown to people and typed into allowlists,
// so this command writes none that needs escaping.
func validKeyID(id string) bool {
	return id != "" && utf8.ValidString(id) && !strings.ContainsFunc(id, unsafeRune)
}

// quoted returns s as a JSON string. A JSON string is also a YAML
// double-quoted scalar, so a line "key_id: <quoted>" can be pasted into an
// allowlist.
func quoted(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		return `""`
	}
	return strings.TrimSuffix(buf.String(), "\n")
}
