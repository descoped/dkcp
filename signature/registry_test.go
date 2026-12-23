package signature

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// upstream is the pinned copy of the upstream conformance suite.
const upstream = "../conformance/upstream"

// registryRowJSON is the shape of a row of conformance/registry/signature-algorithms.json. Unknown fields are an
// error when it is decoded, so a field upstream adds to a row cannot go unnoticed.
type registryRowJSON struct {
	Name          string `json:"name"`
	QuantumSafe   bool   `json:"quantum_safe"`
	SPKIPrefixHex string `json:"spki_prefix_hex"`
	PublicKeyLen  int    `json:"public_key_len"`
	SignatureLen  int    `json:"signature_len"`
	Construction  string `json:"construction"`
	Params        struct {
		MLDSAParameterSet string `json:"mldsa_parameter_set"`
		MLDSAPublicKeyLen int    `json:"mldsa_public_key_len"`
		MLDSASignatureLen int    `json:"mldsa_signature_len"`
		Label             string `json:"label"`
		Context           string `json:"context"`
	} `json:"params"`
}

func (r registryRowJSON) row() Row {
	return Row{
		Name:          r.Name,
		QuantumSafe:   r.QuantumSafe,
		SPKIPrefixHex: r.SPKIPrefixHex,
		PublicKeyLen:  r.PublicKeyLen,
		SignatureLen:  r.SignatureLen,
		Construction:  r.Construction,
		Params: Params{
			MLDSAParameterSet: r.Params.MLDSAParameterSet,
			MLDSAPublicKeyLen: r.Params.MLDSAPublicKeyLen,
			MLDSASignatureLen: r.Params.MLDSASignatureLen,
			Label:             r.Params.Label,
			Context:           r.Params.Context,
		},
	}
}

// readJSON decodes a JSON file strictly: an unknown field fails the test.
func readJSON(t testing.TB, path string, into any) {
	t.Helper()
	data, err := os.ReadFile(filepath.FromSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

// TestRegistryEqualsUpstreamFile proves the constant table equals the shared registry file, row by row and in both
// directions: the same rows, in the same order, with the same value in every field (RFC-0032 §4.5).
func TestRegistryEqualsUpstreamFile(t *testing.T) {
	var file []registryRowJSON
	readJSON(t, upstream+"/registry/signature-algorithms.json", &file)
	table := Registry()
	if len(file) != len(table) {
		t.Fatalf("the registry file has %d rows, the table has %d", len(file), len(table))
	}
	for i, fileRow := range file {
		if got, want := table[i], fileRow.row(); got != want {
			t.Errorf("row %d differs:\n table %+v\n file  %+v", i, got, want)
		}
	}
}

// TestRegistryRowsAreConsistent checks what a verifier relies on in every row: a prefix that decodes, a
// construction this package has, and lengths that add up (RFC-0033 §3.1).
func TestRegistryRowsAreConsistent(t *testing.T) {
	seen := map[string]bool{}
	for _, row := range Registry() {
		if seen[row.Name] {
			t.Errorf("%s is registered twice", row.Name)
		}
		seen[row.Name] = true
		prefix, err := hex.DecodeString(row.SPKIPrefixHex)
		if err != nil || len(prefix) == 0 {
			t.Errorf("%s: the prefix %q does not decode", row.Name, row.SPKIPrefixHex)
		}
		if !hasConstruction(row.Construction) {
			t.Errorf("%s: unknown construction %q", row.Name, row.Construction)
		}
		keyLen := row.PublicKeyLen - len(prefix) - row.Params.MLDSAPublicKeyLen
		sigLen := row.SignatureLen - row.Params.MLDSASignatureLen
		if keyLen != 32 || sigLen != 64 {
			t.Errorf("%s: the Ed25519 part is %d key bytes and %d signature bytes, want 32 and 64", row.Name, keyLen, sigLen)
		}
	}
}

// TestLookupIsByteForByte checks that a name is matched exactly: no case folding, no trimming, no alias.
func TestLookupIsByteForByte(t *testing.T) {
	for _, name := range []string{EdDSA, MLDSA65Ed25519} {
		row, ok := Lookup(name)
		if !ok || row.Name != name {
			t.Errorf("Lookup(%q) = %+v, %v", name, row, ok)
		}
	}
	for _, name := range []string{"", "eddsa", "EDDSA", "Ed25519", "ED25519", "EdDSA ", " EdDSA", "EdDSA\x00",
		"ML-DSA-65", "ml-dsa-65-ed25519", "ML-DSA-65-ED25519", "ML-DSA-44-Ed25519", "X-KCP-TEST", "none"} {
		if _, ok := Lookup(name); ok {
			t.Errorf("Lookup(%q) found a row", name)
		}
		if Implemented(name) {
			t.Errorf("Implemented(%q) is true", name)
		}
	}
}

// TestQuantumSafeIsARowProperty pins the two values the trust rules depend on (SPEC.md §16.2b).
func TestQuantumSafeIsARowProperty(t *testing.T) {
	if row, _ := Lookup(EdDSA); row.QuantumSafe {
		t.Error("EdDSA must not be quantum-safe")
	}
	if row, _ := Lookup(MLDSA65Ed25519); !row.QuantumSafe {
		t.Error("ML-DSA-65-Ed25519 must be quantum-safe")
	}
}

// TestRegistryReturnsACopy checks that a caller cannot change the production table.
func TestRegistryReturnsACopy(t *testing.T) {
	rows := Registry()
	rows[0].Name = "changed"
	rows[0].SignatureLen = 1
	if row, ok := Lookup(EdDSA); !ok || row.SignatureLen != 64 {
		t.Fatal("writing to the result of Registry changed the table")
	}
}
