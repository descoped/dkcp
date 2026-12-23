package cli

import (
	"strings"

	"github.com/descoped/dkcp/signature"
)

// maxKeyFileBytes bounds the read of a key file, private or public. It is
// the limit the signature package has for a public key file, and its limit
// for a private key file is the same number.
const maxKeyFileBytes = signature.MaxPublicKeyFileSize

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

// defaultKeyID returns the key id a key has when its owner names none:
// "key-" and the first 16 digits of the key's fingerprint. keygen prints it
// and sign computes it again from the private key, so the two agree without
// a file that records it. A key id is a lookup hint and is not covered by
// the signature (SPEC §16.2a), so a short one is enough: the public key
// itself is what a consumer compares.
func defaultKeyID(encoded string) string {
	fp := signature.Fingerprint(encoded)
	if len(fp) < 16 {
		return ""
	}
	return "key-" + fp[:16]
}

// keyIDRule is the message for a key id that signature.CheckKeyID refuses;
// its one verb is where the key id came from. The key id itself is not
// repeated: it is refused for what it holds.
const keyIDRule = "%s must be 1 to 256 bytes of text with no control character, no character that is not shown and no white space at either end"

// quoted returns s as a JSON string, with the characters that act on a
// terminal as JSON escapes: a key id is shown the way an envelope writes
// it, and where it starts and ends can be seen. A JSON string is also a
// YAML double-quoted scalar, so a line "key_id: <quoted>" can be pasted
// into an allowlist.
func quoted(s string) string {
	text, err := marshalJSON(s, "")
	if err != nil {
		return `""`
	}
	return strings.TrimSuffix(string(text), "\n")
}
