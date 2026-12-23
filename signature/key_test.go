package signature

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

// Rule: a private key never prints its seeds, through any fmt verb, a wrapped error or a log line.
func TestPrivateKeyDoesNotPrintItsSeeds(t *testing.T) {
	for _, algorithm := range []string{EdDSA, MLDSA65Ed25519} {
		key, err := GenerateKey(algorithm)
		if err != nil {
			t.Fatal(err)
		}
		// Every way the seed bytes could show: hex in both cases, and the decimal byte list of a %v. The hybrid
		// key has a second seed, that of its ML-DSA part.
		seeds := [][]byte{key.ed.Seed()}
		if key.mldsa != nil {
			seeds = append(seeds, key.mldsa.Bytes())
		}
		var secrets []string
		for _, seed := range seeds {
			if len(seed) != 32 {
				t.Fatalf("%s: a seed of %d bytes", algorithm, len(seed))
			}
			secrets = append(secrets, hex.EncodeToString(seed), strings.ToUpper(hex.EncodeToString(seed)),
				strings.Trim(fmt.Sprint(seed), "[]"))
		}
		var text, structured bytes.Buffer
		slog.New(slog.NewTextHandler(&text, nil)).Info("loaded", "key", key, "value", *key)
		slog.New(slog.NewJSONHandler(&structured, nil)).Info("loaded", "key", key, "value", *key)
		outputs := map[string]string{
			"%v pointer":  fmt.Sprintf("%v", key),
			"%+v pointer": fmt.Sprintf("%+v", key),
			"%#v pointer": fmt.Sprintf("%#v", key),
			"%x pointer":  fmt.Sprintf("%x", key),
			"%s pointer":  fmt.Sprintf("%s", key),
			"%v value":    fmt.Sprintf("%v", *key),
			"%+v value":   fmt.Sprintf("%+v", *key),
			"%#v value":   fmt.Sprintf("%#v", *key),
			"%x value":    fmt.Sprintf("%x", *key),
			"in a slice":  fmt.Sprintf("%v", []*PrivateKey{key}),
			"in a map":    fmt.Sprintf("%+v", map[string]PrivateKey{"k": *key}),
			"in a signer": fmt.Sprintf("%+v", Signer{KeyID: "k", Key: key}),
			"in an error": fmt.Errorf("cannot sign with %v: %w", key, errors.New("x")).Error(),
			"text log":    text.String(),
			"JSON log":    structured.String(),
		}
		for name, output := range outputs {
			for _, secret := range secrets {
				if strings.Contains(output, secret) {
					t.Errorf("%s, %s: the output holds a seed", algorithm, name)
				}
			}
		}
		if got, want := fmt.Sprintf("%v", key), "signature.PrivateKey("+algorithm+")"; got != want {
			t.Errorf("%%v = %q, want %q", got, want)
		}
	}
	// A nil key prints without a panic.
	var none *PrivateKey
	if got := fmt.Sprintf("%v", none); got != "<nil>" {
		t.Errorf("nil key prints %q", got)
	}
}

// Rule: a key file holds exactly one PEM block. A block that does not decode is not skipped in favour of a later
// one, so a damaged file never loads another key than the one its first block names.
func TestParsePrivateKeyRefusesASecondBlock(t *testing.T) {
	first, err := GenerateKey(EdDSA)
	if err != nil {
		t.Fatal(err)
	}
	firstPEM, err := first.MarshalPEM()
	if err != nil {
		t.Fatal(err)
	}
	damaged := strings.Replace(string(firstPEM), "-----END PRIVATE KEY-----", "-----END PRIVATE KEY----", 1)
	for name, input := range map[string]string{
		"a block that is not base64, then a key":    "-----BEGIN GARBAGE-----\nthis is not base64 !!!\n" + opensslPrivateKey,
		"a block with text for a body, then a key":  "-----BEGIN PRIVATE KEY-----\n*** revoked, do not use ***\n" + opensslPrivateKey,
		"a key with a damaged end line, then a key": damaged + opensslPrivateKey,
	} {
		key, err := ParsePrivateKey([]byte(input))
		var serr *Error
		if key != nil || !errors.As(err, &serr) || serr.Reason != ReasonKeyMalformed {
			t.Errorf("%s: got key %v and error %v, want %s", name, key != nil, err, ReasonKeyMalformed)
		}
	}
}

// Rule: a key that this package did not make has no public key and signs nothing; no method panics on it.
func TestZeroValuePrivateKeyIsRefused(t *testing.T) {
	for name, key := range map[string]*PrivateKey{
		"zero value":             new(PrivateKey),
		"algorithm and no seeds": {algorithm: EdDSA},
		"hybrid without ML-DSA":  {algorithm: MLDSA65Ed25519, ed: make([]byte, 64)},
	} {
		if got := key.PublicKey(); got != "" {
			t.Errorf("%s: PublicKey = %q, want empty", name, got)
		}
		if _, err := key.MarshalPEM(); err == nil {
			t.Errorf("%s: MarshalPEM returned no error", name)
		}
		if _, err := Sign([]byte("manifest"), Signer{KeyID: "k", Key: key}); err == nil {
			t.Errorf("%s: Sign returned no error", name)
		}
	}
	var none *PrivateKey
	if got := none.PublicKey(); got != "" {
		t.Errorf("nil key: PublicKey = %q, want empty", got)
	}
}

// Rule: only candidates whose signature verified are offered for the allowlist match, and none when the envelope
// failed. An entry that was not checked still carries whatever key id and public key its author wrote.
func TestVerifiedCandidatesLeavesOutWhatWasNotChecked(t *testing.T) {
	manifest := []byte("kcp_version: \"0.34\"\n")
	key, err := GenerateKey(EdDSA)
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := Sign(manifest, Signer{KeyID: "release", Key: key})
	if err != nil {
		t.Fatal(err)
	}
	// An additional entry in an algorithm no build knows, claiming someone else's key id and key.
	claimed := `,"additional_signatures":[{"key_id":"victim","algorithm":"NOT-REGISTERED","public_key":"AAAA","signature":"AAAA"}]}`
	withClaim := append(bytes.TrimSuffix(bytes.TrimSpace(envelope), []byte("}")), claimed...)
	result := Verify(manifest, withClaim)
	if !result.Verified || len(result.Candidates) != 2 || len(result.Unsupported()) != 1 {
		t.Fatalf("setup: verified %v, %d candidates, %d unsupported, reason %q", result.Verified, len(result.Candidates), len(result.Unsupported()), result.Reason)
	}
	verified := result.VerifiedCandidates()
	if len(verified) != 1 || verified[0].KeyID != "release" {
		t.Errorf("VerifiedCandidates = %+v, want only the release key", verified)
	}
	// A failed envelope offers nothing, even though its candidates are listed.
	failed := Verify(append(manifest, '\n'), envelope)
	if failed.Verified || len(failed.Candidates) == 0 || failed.VerifiedCandidates() != nil {
		t.Errorf("failed envelope: verified %v, %d candidates, %d offered", failed.Verified, len(failed.Candidates), len(failed.VerifiedCandidates()))
	}
}

// Rule: an envelope whose candidates share a component key verifies, and says so (RFC-0033 §5.3).
func TestResultReportsASharedComponentKey(t *testing.T) {
	manifest := []byte("kcp_version: \"0.34\"\n")
	classical, err := GenerateKey(EdDSA)
	if err != nil {
		t.Fatal(err)
	}
	other, err := GenerateKey(EdDSA)
	if err != nil {
		t.Fatal(err)
	}
	hybrid, err := GenerateKey(MLDSA65Ed25519)
	if err != nil {
		t.Fatal(err)
	}
	separate, err := Sign(manifest, Signer{KeyID: "a", Key: classical}, Signer{KeyID: "b", Key: hybrid})
	if err != nil {
		t.Fatal(err)
	}
	if r := Verify(manifest, separate); !r.Verified || r.SharedComponentKey() {
		t.Errorf("separate keys: verified %v, shared %v", r.Verified, r.SharedComponentKey())
	}
	// Sign refuses to make such an envelope, so build the hybrid key around the classical key's seed by hand.
	reused := &PrivateKey{algorithm: MLDSA65Ed25519, ed: classical.ed, mldsa: hybrid.mldsa}
	if _, err := Sign(manifest, Signer{KeyID: "a", Key: classical}, Signer{KeyID: "b", Key: reused}); err == nil {
		t.Fatal("Sign made an envelope with a reused component key")
	}
	first, err := Sign(manifest, Signer{KeyID: "a", Key: classical})
	if err != nil {
		t.Fatal(err)
	}
	second, err := Sign(manifest, Signer{KeyID: "x", Key: other}, Signer{KeyID: "b", Key: reused})
	if err != nil {
		t.Fatal(err)
	}
	// Take the additional entry of the second envelope and put it into the first.
	start := bytes.Index(second, []byte(`"additional_signatures"`))
	if start < 0 {
		t.Fatal("no additional_signatures in the second envelope")
	}
	tail := bytes.TrimSuffix(bytes.TrimSpace(second[start:]), []byte("}"))
	joined := append(bytes.TrimSuffix(bytes.TrimSpace(first), []byte("}")), ","...)
	joined = append(append(joined, tail...), '}')
	r := Verify(manifest, joined)
	if !r.Verified || !r.SharedComponentKey() {
		t.Errorf("reused component key: verified %v (%s %s), shared %v", r.Verified, r.Reason, r.Detail, r.SharedComponentKey())
	}
	// A result that is not verified reports nothing, as VerifiedCandidates does.
	if failed := Verify(append(manifest, '\n'), joined); failed.Verified || failed.SharedComponentKey() {
		t.Errorf("failed envelope: verified %v, shared %v", failed.Verified, failed.SharedComponentKey())
	}
}
