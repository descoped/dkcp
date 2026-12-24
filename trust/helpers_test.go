package trust

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"os"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/signature"
)

// testKey is a throwaway signing key with the key id it is allowlisted under.
type testKey struct {
	id  string
	key *signature.PrivateKey
}

func newKey(t testing.TB, algorithm, id string) testKey {
	t.Helper()
	key, err := signature.GenerateKey(algorithm)
	if err != nil {
		t.Fatal(err)
	}
	return testKey{id: id, key: key}
}

// entry is the allowlist entry of the key, with a scope when domains are given.
func (k testKey) entry(domains ...string) Key {
	return Key{KeyID: k.id, Algorithm: k.key.Algorithm(), PublicKey: k.key.PublicKey(), Domains: domains}
}

// sign returns the content of the envelope file for the manifest.
func sign(t testing.TB, manifestBytes []byte, top testKey, additional ...testKey) []byte {
	t.Helper()
	more := make([]signature.Signer, len(additional))
	for i, k := range additional {
		more[i] = signature.Signer{KeyID: k.id, Key: k.key}
	}
	envelope, err := signature.Sign(manifestBytes, signature.Signer{KeyID: top.id, Key: top.key}, more...)
	if err != nil {
		t.Fatal(err)
	}
	return envelope
}

// allow builds a valid allowlist from entries.
func allow(t testing.TB, policy Policy, keys ...Key) Allowlist {
	t.Helper()
	a, ds := NewAllowlist(keys, policy)
	if !a.Valid() {
		t.Fatalf("the allowlist is refused: %v", ds)
	}
	return a
}

// parseAllow parses allowlist text that must be valid.
func parseAllow(t testing.TB, text string) Allowlist {
	t.Helper()
	a, ds := ParseAllowlist([]byte(text))
	if !a.Valid() {
		t.Fatalf("the allowlist is refused: %v", ds)
	}
	return a
}

// ed25519Component returns the EdDSA public key that holds the Ed25519 component of a hybrid public key.
func ed25519Component(t testing.TB, hybridPublicKey string) string {
	t.Helper()
	der, err := base64.StdEncoding.DecodeString(hybridPublicKey)
	if err != nil || len(der) < 32 {
		t.Fatalf("not a hybrid key: %v", err)
	}
	row, _ := signature.Lookup(signature.EdDSA)
	prefix, err := hex.DecodeString(row.SPKIPrefixHex)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(append(prefix, der[len(der)-32:]...))
}

// parseManifest parses manifest text that must be readable.
func parseManifest(t testing.TB, text string) *manifest.Manifest {
	t.Helper()
	m, ds := manifest.Parse([]byte(text), document.Limits{})
	if m == nil || diag.HasErrors(ds) {
		t.Fatalf("the manifest is refused: %v", ds)
	}
	return m
}

// codes returns the codes of the diagnostics that are not notes.
func codes(ds []diag.Diagnostic) []diag.Code {
	var out []diag.Code
	for _, d := range ds {
		if d.Severity != diag.SeverityInfo {
			out = append(out, d.Code)
		}
	}
	return out
}

// openRoot opens a directory as a root that is closed when the test ends.
func openRoot(t testing.TB, dir string) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root
}

// A valid EdDSA public key, the one of the upstream serving fixtures.
const fixtureKey = "MCowBQYDK2VwAyEA1owoXph9a83snWq/yEKQu8tM8WkD9tgy6qVzFUC1wOM="

// envelopeEntry is one signature of an envelope, for a test that assembles an envelope the signer refuses to
// write.
type envelopeEntry struct {
	KeyID     string `json:"key_id"`
	Algorithm string `json:"algorithm"`
	PublicKey string `json:"public_key"`
	Signature string `json:"signature"`
}

type envelopeFile struct {
	envelopeEntry
	Additional []envelopeEntry `json:"additional_signatures,omitempty"`
}

// topEntry returns the top-level signature of an envelope.
func topEntry(t testing.TB, envelope []byte) envelopeEntry {
	t.Helper()
	var f envelopeFile
	if err := json.Unmarshal(envelope, &f); err != nil {
		t.Fatal(err)
	}
	return f.envelopeEntry
}

// assemble writes an envelope from entries, with no check that the signer would make.
func assemble(t testing.TB, top envelopeEntry, additional ...envelopeEntry) []byte {
	t.Helper()
	out, err := json.Marshal(envelopeFile{envelopeEntry: top, Additional: additional})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// signedBy returns the entry a key makes for the manifest, under a key id.
func signedBy(t testing.TB, manifestBytes []byte, k testKey) envelopeEntry {
	t.Helper()
	return topEntry(t, sign(t, manifestBytes, k))
}

// ed25519KeyOf returns the EdDSA signing key that is the Ed25519 component of a hybrid key: the reuse that
// RFC-0033 §5.3 forbids.
func ed25519KeyOf(t testing.TB, hybrid testKey, id string) testKey {
	t.Helper()
	pemData, err := hybrid.key.MarshalPEM()
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(pemData)
	if block == nil || len(block.Bytes) < 32 {
		t.Fatal("the hybrid key has no PEM block")
	}
	// A composite private key ends with the 32-byte Ed25519 seed. An Ed25519 PKCS#8 key is a fixed prefix and
	// the seed (RFC 8410).
	prefix, _ := hex.DecodeString("302e020100300506032b657004220420")
	der := append(prefix, block.Bytes[len(block.Bytes)-32:]...)
	key, err := signature.ParsePrivateKey(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	if err != nil {
		t.Fatal(err)
	}
	if key.PublicKey() != ed25519Component(t, hybrid.key.PublicKey()) {
		t.Fatal("the derived key is not the component of the hybrid key")
	}
	return testKey{id: id, key: key}
}

// parseLenient parses manifest text that may carry diagnostics, for a test of a field of the wrong type.
func parseLenient(t testing.TB, text string) (*manifest.Manifest, []diag.Diagnostic) {
	t.Helper()
	m, ds := manifest.Parse([]byte(text), document.Limits{})
	if m == nil {
		t.Fatalf("the manifest cannot be read: %v", ds)
	}
	return m, ds
}

// of returns the decision d as Decide would have made it for a manifest whose one unit is u. The tests of the
// rules for a unit start from a tier, not from a manifest; a decision without a model serves no unit.
func of(d Decision, u *manifest.Unit) Decision {
	if d.model == nil && u != nil {
		d.model = &manifest.Manifest{Units: manifest.Some([]manifest.Unit{*u})}
	}
	return d
}
