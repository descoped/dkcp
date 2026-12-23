package signature

import (
	"bytes"
	"crypto/ed25519"
	"testing"
)

// TestComponentKeys: the raw component keys of a public key string. An EdDSA key has an Ed25519 key and no ML-DSA
// key, a hybrid key has both, and a string that is not a key of its algorithm has neither.
func TestComponentKeys(t *testing.T) {
	ed, pq := mustGenerate(t, EdDSA), mustGenerate(t, MLDSA65Ed25519)
	edOfPQ := &PrivateKey{algorithm: EdDSA, ed: pq.ed}

	edKey, mldsaKey, ok := ComponentKeys(EdDSA, ed.PublicKey())
	if !ok || len(edKey) != ed25519.PublicKeySize || mldsaKey != nil {
		t.Fatalf("EdDSA key: ok %v, %d bytes of Ed25519, %d bytes of ML-DSA", ok, len(edKey), len(mldsaKey))
	}
	if !bytes.Equal(edKey, ed.ed.Public().(ed25519.PublicKey)) {
		t.Error("the Ed25519 key of an EdDSA key is not its public key")
	}

	row, _ := Lookup(MLDSA65Ed25519)
	pqEd, pqMLDSA, ok := ComponentKeys(MLDSA65Ed25519, pq.PublicKey())
	if !ok || len(pqEd) != ed25519.PublicKeySize || len(pqMLDSA) != row.Params.MLDSAPublicKeyLen {
		t.Fatalf("hybrid key: ok %v, %d bytes of Ed25519, %d bytes of ML-DSA", ok, len(pqEd), len(pqMLDSA))
	}
	if !bytes.Equal(pqEd, pq.ed.Public().(ed25519.PublicKey)) {
		t.Error("the Ed25519 key of a hybrid key is not its Ed25519 component")
	}
	// The EdDSA key made from the hybrid key's Ed25519 seed has the same Ed25519 key.
	shared, _, ok := ComponentKeys(EdDSA, edOfPQ.PublicKey())
	if !ok || !bytes.Equal(shared, pqEd) {
		t.Error("an EdDSA key and the hybrid key that holds it do not give the same Ed25519 key")
	}

	for _, tc := range []struct{ name, algorithm, publicKey string }{
		{"unregistered algorithm", "RSA-PSS", ed.PublicKey()},
		{"empty algorithm", "", ed.PublicKey()},
		{"EdDSA key labelled hybrid", MLDSA65Ed25519, ed.PublicKey()},
		{"hybrid key labelled EdDSA", EdDSA, pq.PublicKey()},
		{"empty key", EdDSA, ""},
		{"not base64", EdDSA, "not base64"},
		{"base64 with white space", EdDSA, ed.PublicKey() + "\n"},
		{"truncated key", EdDSA, ed.PublicKey()[:40]},
	} {
		if edKey, mldsaKey, ok := ComponentKeys(tc.algorithm, tc.publicKey); ok || edKey != nil || mldsaKey != nil {
			t.Errorf("%s: ok %v, %d and %d bytes", tc.name, ok, len(edKey), len(mldsaKey))
		}
	}
}

// TestComponentKeysAgreeWithSharesComponentKey: two keys share a component key exactly when their Ed25519 keys or
// their ML-DSA keys are equal. This is what lets a reader of many keys index the components.
func TestComponentKeysAgreeWithSharesComponentKey(t *testing.T) {
	ed, ed2 := mustGenerate(t, EdDSA), mustGenerate(t, EdDSA)
	pq, pq2 := mustGenerate(t, MLDSA65Ed25519), mustGenerate(t, MLDSA65Ed25519)
	type key struct{ algorithm, publicKey string }
	keys := []key{
		{EdDSA, ed.PublicKey()}, {EdDSA, ed2.PublicKey()},
		{MLDSA65Ed25519, pq.PublicKey()}, {MLDSA65Ed25519, pq2.PublicKey()},
		{EdDSA, (&PrivateKey{algorithm: EdDSA, ed: pq.ed}).PublicKey()},
		{MLDSA65Ed25519, (&PrivateKey{algorithm: MLDSA65Ed25519, ed: ed2.ed, mldsa: pq.mldsa}).PublicKey()},
		{MLDSA65Ed25519, ed.PublicKey()}, {"RSA-PSS", ed.PublicKey()}, {EdDSA, ""},
	}
	for i, a := range keys {
		for j, b := range keys {
			edA, mldsaA, okA := ComponentKeys(a.algorithm, a.publicKey)
			edB, mldsaB, okB := ComponentKeys(b.algorithm, b.publicKey)
			got := okA && okB && (bytes.Equal(edA, edB) || mldsaA != nil && bytes.Equal(mldsaA, mldsaB))
			if want := SharesComponentKey(a.algorithm, a.publicKey, b.algorithm, b.publicKey); got != want {
				t.Errorf("keys %d and %d: the components say %v, SharesComponentKey says %v", i, j, got, want)
			}
		}
	}
}
