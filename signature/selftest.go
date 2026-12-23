package signature

import (
	"encoding/base64"
	"encoding/hex"
	"sync"
)

// Implemented reports whether this build can verify the algorithm. An algorithm is implemented only if it is
// registered and its known-answer self-test passes in the running program, so a build whose cryptographic library
// is missing, or gives a wrong answer, fails closed: [Verify] treats the algorithm as one it does not have. The
// self-test of an algorithm runs once, at the first call that needs it.
func Implemented(algorithm string) bool {
	row, registered := Lookup(algorithm)
	return registered && selfTested(row)
}

var (
	selfTestEdDSA  = sync.OnceValue(func() bool { return runSelfTest(selfTestEd25519) })
	selfTestHybrid = sync.OnceValue(func() bool { return runSelfTest(selfTestComposite) })
)

// selfTested returns the cached self-test result of a production row. A name without a self-test is not
// implemented, whatever its construction: a new row is switched on by writing its self-test.
func selfTested(row Row) bool {
	switch row.Name {
	case EdDSA:
		return selfTestEdDSA()
	case MLDSA65Ed25519:
		return selfTestHybrid()
	default:
		return false
	}
}

// runSelfTest turns a panic into a failed self-test: any outcome other than the expected answers means the
// algorithm is not implemented (RFC-0033 §4.5).
func runSelfTest(test func() bool) (passed bool) {
	defer func() {
		if recover() != nil {
			passed = false
		}
	}()
	return test()
}

// The Ed25519 known answer is TEST 2 of RFC 8032 §7.1: a one-byte message.
const (
	selfTestEd25519PublicKey = "3d4017c3e843895a92b70aa74d1b7ebc9c982ccf2ec4968cc0cd55f12af4660c"
	selfTestEd25519Message   = "72"
	selfTestEd25519Signature = "92a009a9f0d4cab8720e820b5f642540a2b27b5416503f8fb3762223ebdb69da" +
		"085ac1e43e15996e458f3613d0f11d8c387b2eaeb4302aeeb00d291612bb0c00"
)

// selfTestEd25519 checks that the EdDSA row verifies a published signature and refuses it with one bit changed.
func selfTestEd25519() bool {
	row, ok := Lookup(EdDSA)
	if !ok {
		return false
	}
	prefix, ok := row.spkiPrefix()
	if !ok {
		return false
	}
	key, err1 := hex.DecodeString(selfTestEd25519PublicKey)
	message, err2 := hex.DecodeString(selfTestEd25519Message)
	sig, err3 := hex.DecodeString(selfTestEd25519Signature)
	if err1 != nil || err2 != nil || err3 != nil {
		return false
	}
	publicKey := append(prefix, key...)
	if valid, _ := runConstruction(row, publicKey, message, sig); !valid {
		return false
	}
	if valid, _ := runConstruction(row, publicKey, message, flipBit(sig, len(sig)-1)); valid {
		return false
	}
	return true
}

// selfTestComposite runs the three checks of RFC-0033 §4.5 against the ML-DSA-65-Ed25519 row.
func selfTestComposite() bool {
	row, ok := Lookup(MLDSA65Ed25519)
	if !ok {
		return false
	}
	message, err1 := base64.StdEncoding.DecodeString(selfTestHybridMessage)
	publicKey, err2 := base64.StdEncoding.DecodeString(selfTestHybridPublicKey)
	sig, err3 := base64.StdEncoding.DecodeString(selfTestHybridSignature)
	emptyContext, err4 := base64.StdEncoding.DecodeString(selfTestHybridEmptyPrimitiveContext)
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		return false
	}
	// 1. The positive vector verifies.
	if valid, _ := runConstruction(row, publicKey, message, sig); !valid {
		return false
	}
	// 2. The same key and message with the ML-DSA component made under an empty primitive context does not. This
	// is the check that catches a library that ignores the context.
	if valid, _ := runConstruction(row, publicKey, message, emptyContext); valid {
		return false
	}
	// 3. The positive vector with one bit of the Ed25519 component changed does not. This is the check that
	// catches a combiner that accepts on the ML-DSA component alone.
	if valid, _ := runConstruction(row, publicKey, message, flipBit(sig, len(sig)-1)); valid {
		return false
	}
	return true
}

// flipBit returns a copy of b with the lowest bit of byte i changed.
func flipBit(b []byte, i int) []byte {
	c := append([]byte(nil), b...)
	if i >= 0 && i < len(c) {
		c[i] ^= 1
	}
	return c
}
