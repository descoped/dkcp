package compose

import (
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
)

func hexOf(sum []byte) string { return hex.EncodeToString(sum) }

func sha256Of(s string) string { sum := sha256.Sum256([]byte(s)); return hexOf(sum[:]) }
func sha384Of(s string) string { sum := sha512.Sum384([]byte(s)); return hexOf(sum[:]) }
func sha512Of(s string) string { sum := sha512.Sum512([]byte(s)); return hexOf(sum[:]) }

func pin(algorithm, value string) string {
	return "integrity:\n  manifest_hash:\n    algorithm: " + algorithm + "\n    value: \"" + value + "\""
}

// signedBy is a signer check that accepts one key id.
func signedBy(keyID string) SignerCheck {
	return func(_ context.Context, _ Identity, _ []byte, id string) (bool, error) { return id == keyID, nil }
}

// Rule: the state of an include is verified when every pin it declares
// matches the bytes read, unverified when it declares none or one could not
// be checked, and failed when a declared pin does not match or cannot be
// read (SPEC §3.11). A failed include fails the composition, and its bytes
// are not parsed.
func TestIncludeIntegrity(t *testing.T) {
	base := doc("", u("a"))
	other := doc("", u("b"))
	tests := []struct {
		name      string
		integrity string
		signer    SignerCheck
		want      Integrity
		codes     []diag.Code
		field     string
	}{
		{"no integrity block", "", nil, Unverified, []diag.Code{diag.CompositionIncludeUnverified}, ""},
		{"an empty integrity block", "integrity: {}", nil, Unverified, []diag.Code{diag.CompositionIncludeUnverified}, ""},
		{"sha256 matches", pin("sha256", sha256Of(base)), nil, Verified, nil, ""},
		{"sha384 matches", pin("sha384", sha384Of(base)), nil, Verified, nil, ""},
		{"sha512 matches", pin("sha512", sha512Of(base)), nil, Verified, nil, ""},
		{"upper-case hex matches", pin("sha256", strings.ToUpper(sha256Of(base))), nil, Verified, nil, ""},
		{"the hash of other bytes", pin("sha256", sha256Of(other)), nil, Failed, []diag.Code{diag.CompositionIntegrityFailed}, "manifest_hash"},
		{"the right digest under the wrong algorithm", pin("sha512", sha256Of(base)), nil, Failed, []diag.Code{diag.CompositionIntegrityFailed}, "manifest_hash"},
		{"an unknown algorithm", pin("md5", "d41d8cd98f00b204e9800998ecf8427e"), nil, Failed, []diag.Code{diag.CompositionIntegrityFailed}, "manifest_hash"},
		{"a digest that is too short", pin("sha256", "abc123"), nil, Failed, []diag.Code{diag.CompositionIntegrityFailed}, "manifest_hash"},
		{"a hash written as text", "integrity:\n  manifest_hash: \"sha256:" + sha256Of(base) + "\"", nil, Failed, []diag.Code{diag.CompositionIntegrityFailed}, "manifest_hash"},
		{"a hash with no value", "integrity:\n  manifest_hash:\n    algorithm: sha256", nil, Failed, []diag.Code{diag.CompositionIntegrityFailed}, "manifest_hash"},
		{"an integrity block that is not a mapping", "integrity: pinned", nil, Failed, []diag.Code{diag.CompositionIntegrityFailed}, "integrity"},
		{"a signer and no check", "integrity:\n  expected_signer: key-1", nil, Unverified, []diag.Code{diag.CompositionSignerNotChecked}, ""},
		{"a signer that signed", "integrity:\n  expected_signer: key-1", signedBy("key-1"), Verified, nil, ""},
		{"a signer that did not", "integrity:\n  expected_signer: key-2", signedBy("key-1"), Failed, []diag.Code{diag.CompositionIntegrityFailed}, "expected_signer"},
		{"a signer check that fails", "integrity:\n  expected_signer: key-1",
			func(context.Context, Identity, []byte, string) (bool, error) {
				return true, errors.New("no signature file")
			},
			Failed, []diag.Code{diag.CompositionIntegrityFailed}, "expected_signer"},
		{"a signer that is a list", "integrity:\n  expected_signer: [key-1]", signedBy("key-1"), Failed, []diag.Code{diag.CompositionIntegrityFailed}, "expected_signer"},
		{"both pins hold", pin("sha256", sha256Of(base)) + "\n  expected_signer: key-1", signedBy("key-1"), Verified, nil, ""},
		// The two sentences of the specification disagree here; every
		// declared pin must hold.
		{"the hash holds and the signer does not", pin("sha256", sha256Of(base)) + "\n  expected_signer: key-2", signedBy("key-1"),
			Failed, []diag.Code{diag.CompositionIntegrityFailed}, "expected_signer"},
		{"the signer holds and the hash does not", pin("sha256", sha256Of(other)) + "\n  expected_signer: key-1", signedBy("key-1"),
			Failed, []diag.Code{diag.CompositionIntegrityFailed}, "manifest_hash"},
		{"the hash holds and the signer is not checked", pin("sha256", sha256Of(base)) + "\n  expected_signer: key-1", nil,
			Unverified, []diag.Code{diag.CompositionSignerNotChecked}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entry := "source: base.yaml"
			if tt.integrity != "" {
				entry += "\n" + tt.integrity
			}
			loader := newMem(map[string]string{"knowledge.yaml": doc(includes(entry)), "base.yaml": base})
			res := Compose(bg, loader, "knowledge.yaml", Options{Signer: tt.signer})
			checkInvariants(t, res)
			wantCodes(t, res, tt.codes...)
			if len(res.Includes) != 1 || res.Includes[0].Integrity != tt.want || res.Sources[1].Integrity != tt.want {
				t.Fatalf("include = %+v, source state %s, want %s", res.Includes, res.Sources[1].Integrity, tt.want)
			}
			// One read, and the digest of what was read.
			if loader.reads["base.yaml"] != 1 || res.Sources[1].Digest.String() != "sha256:"+sha256Of(base) || res.Sources[1].Size != len(base) {
				t.Errorf("reads = %d, source = %+v", loader.reads["base.yaml"], res.Sources[1])
			}
			if tt.want == Failed {
				inc := res.Includes[0]
				if res.Manifest != nil || res.Sources[1].Manifest != nil || inc.Field != tt.field {
					t.Errorf("a failed include: manifest %v, parsed %v, field %q", res.Manifest != nil, res.Sources[1].Manifest != nil, inc.Field)
				}
				d := res.Diagnostics[0]
				if d.Severity != diag.SeverityError || d.Source != "knowledge.yaml" || !strings.HasSuffix(d.Path, tt.field) {
					t.Errorf("diagnostic = %+v", d)
				}
				return
			}
			wantIDs(t, res, "a")
			if _, p := unitOf(t, res, "a"); p.Integrity != tt.want {
				t.Errorf("unit state = %s, want %s", p.Integrity, tt.want)
			}
		})
	}
}

// Rule: a failed pin records the field, the expected value and the observed
// value (SPEC §3.11).
func TestFailedPinRecordsExpectedAndObserved(t *testing.T) {
	base, other := doc("", u("a")), doc("", u("b"))
	res := run(t, map[string]string{
		"knowledge.yaml": doc(includes("source: base.yaml\n" + pin("sha256", sha256Of(other)))),
		"base.yaml":      base,
	})
	inc := res.Includes[0]
	if inc.Field != "manifest_hash" || inc.Expected != "sha256:"+sha256Of(other) || inc.Observed != "sha256:"+sha256Of(base) {
		t.Errorf("include = %+v", inc)
	}
	message := res.Diagnostics[0].Message
	for _, part := range []string{"manifest_hash", sha256Of(other)[:20], sha256Of(base)[:20]} {
		if !strings.Contains(message, part) {
			t.Errorf("the message does not hold %q: %s", part, message)
		}
	}
}

// Rule: the pin covers the bytes of the included file before its own
// composition is resolved (SPEC §3.11).
func TestPinCoversBytesBeforeResolution(t *testing.T) {
	middle := doc(includes("source: leaf.yaml"), u("m"))
	files := map[string]string{
		"knowledge.yaml": doc(includes("source: middle.yaml\n" + pin("sha256", sha256Of(middle)))),
		"middle.yaml":    middle,
		"leaf.yaml":      doc("", u("leaf")),
	}
	res := ok(t, files)
	wantIDs(t, res, "leaf", "m")
	// The unit of middle.yaml is pinned. The unit of leaf.yaml passed
	// through an include that pins nothing, so it is unverified.
	if _, p := unitOf(t, res, "m"); p.Integrity != Verified {
		t.Errorf("m = %s", p.Integrity)
	}
	if _, p := unitOf(t, res, "leaf"); p.Integrity != Unverified {
		t.Errorf("leaf = %s", p.Integrity)
	}
	// Pinned at both levels, the leaf is verified too.
	leaf := files["leaf.yaml"]
	middle = doc(includes("source: leaf.yaml\n"+pin("sha256", sha256Of(leaf))), u("m"))
	files["middle.yaml"] = middle
	files["knowledge.yaml"] = doc(includes("source: middle.yaml\n" + pin("sha256", sha256Of(middle))))
	res = ok(t, files)
	if _, p := unitOf(t, res, "leaf"); p.Integrity != Verified {
		t.Errorf("leaf = %s", p.Integrity)
	}
	wantCodes(t, res)
	// A pin above does not make up for a missing pin below.
	files["knowledge.yaml"] = doc(includes("source: middle.yaml"))
	res = ok(t, files)
	if _, p := unitOf(t, res, "leaf"); p.Integrity != Unverified {
		t.Errorf("leaf through an unpinned include = %s", p.Integrity)
	}
}

// Rule: one manifest named by two include entries is read once, each entry
// is judged by its own pin, and the source takes the weakest state.
func TestPinsOfTwoEntriesForOneSource(t *testing.T) {
	base := doc("", u("a"))
	loader := newMem(map[string]string{
		"knowledge.yaml": doc(includes("source: base.yaml\nas: pinned\n"+pin("sha256", sha256Of(base)), "source: base.yaml\nas: loose")),
		"base.yaml":      base,
	})
	res := Compose(bg, loader, "knowledge.yaml", Options{})
	checkInvariants(t, res)
	if loader.reads["base.yaml"] != 1 || len(res.Sources) != 2 {
		t.Errorf("reads = %d, sources = %d", loader.reads["base.yaml"], len(res.Sources))
	}
	if _, p := unitOf(t, res, "pinned:a"); p.Integrity != Verified {
		t.Errorf("pinned:a = %s", p.Integrity)
	}
	if _, p := unitOf(t, res, "loose:a"); p.Integrity != Unverified {
		t.Errorf("loose:a = %s", p.Integrity)
	}
	if res.Sources[1].Integrity != Unverified || res.Includes[0].Integrity != Verified || res.Includes[1].Integrity != Unverified {
		t.Errorf("source %s, includes %+v", res.Sources[1].Integrity, res.Includes)
	}
	// A failed entry fails the composition even when another entry for
	// the same source holds.
	loader = newMem(map[string]string{
		"knowledge.yaml": doc(includes("source: base.yaml\nas: one", "source: base.yaml\nas: two\n"+pin("sha256", sha256Of("x")))),
		"base.yaml":      base,
	})
	res = Compose(bg, loader, "knowledge.yaml", Options{})
	checkInvariants(t, res)
	if res.Manifest != nil || res.Sources[1].Integrity != Failed || !diag.Has(res.Diagnostics, diag.CompositionIntegrityFailed) {
		t.Errorf("source %s, diagnostics %v", res.Sources[1].Integrity, res.Diagnostics)
	}
}

// Rule: the bytes of a source that failed a pin are never parsed, also when
// a later entry names the same source without a pin.
func TestFailedSourceIsNotParsedByALaterEntry(t *testing.T) {
	res := run(t, map[string]string{
		"knowledge.yaml": doc(includes("source: base.yaml\nas: one\n"+pin("sha256", sha256Of("x")), "source: base.yaml\nas: two")),
		"base.yaml":      doc("", u("a")),
	})
	if res.Manifest != nil || res.Sources[1].Integrity != Failed || res.Sources[1].Manifest != nil {
		t.Errorf("source state %s, parsed %v", res.Sources[1].Integrity, res.Sources[1].Manifest != nil)
	}
}

func TestIntegrityNames(t *testing.T) {
	for state, want := range map[Integrity]string{Unverified: "unverified", Verified: "verified", Failed: "failed", Integrity(9): "unverified"} {
		if state.String() != want {
			t.Errorf("String() = %q, want %q", state.String(), want)
		}
		if text, _ := state.MarshalText(); string(text) != want {
			t.Errorf("MarshalText() = %q, want %q", text, want)
		}
	}
	var zero Integrity
	if zero != Unverified {
		t.Error("the zero value is not unverified")
	}
	if weakest(Verified, Verified) != Verified || weakest(Verified, Unverified) != Unverified || weakest(Failed, Verified) != Failed {
		t.Error("weakest is wrong")
	}
}
