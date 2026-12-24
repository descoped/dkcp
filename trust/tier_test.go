package trust

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/signature"
)

// plain is a manifest with nothing about trust in it.
const plain = `kcp_version: "0.6"
project: trust-test
version: 1.0.0
units:
  - id: doc
    path: doc.md
    intent: "A document."
`

const acme = "github.com/Acme/lib"

func asserted(origin string) Origin { return Origin{Value: origin, Evidence: EvidenceAsserted} }

// wantDecision checks the tier and the exact list of reasons.
func wantDecision(t *testing.T, d Decision, tier Tier, reasons ...Reason) {
	t.Helper()
	if d.Tier != tier || !reflect.DeepEqual(append([]Reason(nil), d.Reasons...), append([]Reason(nil), reasons...)) {
		t.Errorf("tier %s with reasons %v, want %s with %v (%s)", d.Tier, d.Reasons, tier, reasons, d.Detail)
	}
	if d.ServingAllowed() != (tier != TierFailed) {
		t.Errorf("ServingAllowed is %v for tier %s", d.ServingAllowed(), d.Tier)
	}
	if tier == TierFailed && (d.Determining != nil || d.RequireUnitHashes) {
		t.Errorf("a failed decision has a determining candidate or a unit hash rule")
	}
}

// TestDecideFailsClosedOnMissingInput: an Input that does not say whether an envelope exists is refused, and the
// zero Decision allows nothing.
func TestDecideFailsClosedOnMissingInput(t *testing.T) {
	d := Decide(Input{})
	wantDecision(t, d, TierFailed, ReasonEnvelopeNotProvided)
	if d.SignatureStatus != StatusUnchecked {
		t.Errorf("signature status %s", d.SignatureStatus)
	}
	d = Decide(Input{Manifest: []byte(plain)})
	wantDecision(t, d, TierFailed, ReasonEnvelopeNotProvided)
	if (Decision{}).ServingAllowed() {
		t.Error("the zero Decision allows serving")
	}
	if (Decision{Tier: "TRUSTED"}).ServingAllowed() {
		t.Error("a Decision with a tier that is not one of the four allows serving")
	}
}

// TestDecideInvalidAllowlistFails: with an allowlist that was refused, no tier can be computed, and the decision
// names the error (SPEC.md §16.2b: assign failed and do not guess).
func TestDecideInvalidAllowlistFails(t *testing.T) {
	k := newKey(t, signature.EdDSA, "k")
	m := []byte(plain)
	cases := map[string]string{
		"allowlist_duplicate_key_id":                 "keys:\n  - {key_id: k, public_key: x}\n  - {key_id: k, public_key: y}\n",
		"allowlist_require_quantum_safe_not_boolean": "policy: {require_quantum_safe: \"yes\"}\nkeys: []\n",
		"allowlist_unknown_member":                   "keys: []\nextra: 1\n",
		"invalid_yaml":                               "keys: [\n",
	}
	for code, text := range cases {
		a, _ := ParseAllowlist([]byte(text))
		for name, envelope := range map[string]EnvelopeFile{"signed": EnvelopeBytes(sign(t, m, k)), "unsigned": NoEnvelope()} {
			d := Decide(Input{Manifest: m, Envelope: envelope, Allowlist: a})
			wantDecision(t, d, TierFailed, ReasonAllowlistInvalid, Reason(code))
			if len(d.Candidates) != 0 {
				t.Errorf("%s, %s: the envelope was looked at", code, name)
			}
		}
	}
}

// TestDecideUnsigned: with no envelope and no pin, the tier is unsigned, with no reason, whatever the allowlist
// holds for other origins.
func TestDecideUnsigned(t *testing.T) {
	k := newKey(t, signature.EdDSA, "k")
	cases := map[string]Input{
		"no allowlist":                 {},
		"no allowlist, known origin":   {Origin: asserted(acme)},
		"allowlist with unscoped key":  {Allowlist: allow(t, Policy{}, k.entry()), Origin: asserted(acme)},
		"allowlist scoped elsewhere":   {Allowlist: allow(t, Policy{}, k.entry("github.com/Other")), Origin: asserted(acme)},
		"policy require_quantum_safe":  {Allowlist: allow(t, Policy{RequireQuantumSafe: true}, k.entry())},
		"scope is a longer path":       {Allowlist: allow(t, Policy{}, k.entry(acme+"/sub")), Origin: asserted(acme)},
		"scope differs in a character": {Allowlist: allow(t, Policy{}, k.entry("github.com/Acm")), Origin: asserted(acme)},
	}
	for name, in := range cases {
		in.Manifest, in.Envelope = []byte(plain), NoEnvelope()
		d := Decide(in)
		wantDecision(t, d, TierUnsigned)
		if d.SignatureStatus != StatusAbsent || d.Pinned || d.QuantumSafePinned || len(d.Candidates) != 0 {
			t.Errorf("%s: %+v", name, d)
		}
	}
}

// TestDecidePinnedOriginUnsigned: an origin covered by any allowlist scope must carry a signature. Without an
// envelope the tier is failed (SPEC.md §16.2, RFC-0018 §4.1).
func TestDecidePinnedOriginUnsigned(t *testing.T) {
	k := newKey(t, signature.EdDSA, "acme-key")
	a := allow(t, Policy{}, k.entry("github.com/Acme"))
	for _, evidence := range []Evidence{EvidenceAsserted, EvidenceFetched, EvidenceDerived, "something-new"} {
		d := Decide(Input{Manifest: []byte(plain), Envelope: NoEnvelope(), Allowlist: a,
			Origin: Origin{Value: acme, Evidence: evidence}})
		wantDecision(t, d, TierFailed, ReasonPinnedOriginUnsigned)
		if !d.Pinned || d.PinnedBy != "acme-key" || d.QuantumSafePinned {
			t.Errorf("evidence %s: pinned %v by %q", evidence, d.Pinned, d.PinnedBy)
		}
	}
}

// TestDecideTrusted: a verified signature from an allowlisted key gives trusted: an entry without a scope at
// any origin, and an entry with a scope at an origin it covers with asserted or fetched evidence.
func TestDecideTrusted(t *testing.T) {
	m := []byte(plain)
	for _, algorithm := range []string{signature.EdDSA, signature.MLDSA65Ed25519} {
		k := newKey(t, algorithm, "k")
		envelope := EnvelopeBytes(sign(t, m, k))
		cases := map[string]Input{
			"unscoped, unknown origin":   {Allowlist: allow(t, Policy{}, k.entry())},
			"unscoped, asserted origin":  {Allowlist: allow(t, Policy{}, k.entry()), Origin: asserted(acme)},
			"unscoped, derived origin":   {Allowlist: allow(t, Policy{}, k.entry()), Origin: Origin{Value: acme, Evidence: EvidenceDerived}},
			"scoped, asserted origin":    {Allowlist: allow(t, Policy{}, k.entry("github.com/Acme")), Origin: asserted(acme)},
			"scoped, fetched origin":     {Allowlist: allow(t, Policy{}, k.entry("github.com/Acme")), Origin: Origin{Value: acme, Evidence: EvidenceFetched}},
			"scoped to the exact origin": {Allowlist: allow(t, Policy{}, k.entry(acme)), Origin: asserted(acme)},
			"second domain of the scope": {Allowlist: allow(t, Policy{}, k.entry("acme.example", "github.com/Acme")), Origin: asserted(acme)},
		}
		for name, in := range cases {
			in.Manifest, in.Envelope, in.Model = m, envelope, parseManifest(t, plain)
			d := Decide(in)
			wantDecision(t, d, TierTrusted)
			if d.SignatureStatus != StatusValid || d.Determining == nil || d.Determining.KeyID != "k" ||
				!d.Determining.Standing || !d.Determining.Determining || d.Determining.Status != StatusValid ||
				d.Determining.Algorithm != algorithm || len(d.Warnings) != 0 {
				t.Errorf("%s, %s: %+v", algorithm, name, d)
			}
		}
	}
}

// TestDecideKnown: a verified signature without allowlist standing, at an origin that is not pinned, gives
// known, and the reason says whether the key is unlisted or out of its scope.
func TestDecideKnown(t *testing.T) {
	m := []byte(plain)
	k := newKey(t, signature.EdDSA, "k")
	other := newKey(t, signature.EdDSA, "other")
	envelope := EnvelopeBytes(sign(t, m, k))
	cases := []struct {
		name string
		in   Input
		want Reason
	}{
		{"no allowlist", Input{}, ReasonKeyNotAllowlisted},
		{"another key is allowlisted", Input{Allowlist: allow(t, Policy{}, other.entry())}, ReasonKeyNotAllowlisted},
		{"same key id, another key", Input{Allowlist: allow(t, Policy{}, Key{KeyID: "k", PublicKey: other.key.PublicKey()})}, ReasonKeyNotAllowlisted},
		{"same key, another key id", Input{Allowlist: allow(t, Policy{}, Key{KeyID: "k2", PublicKey: k.key.PublicKey()})}, ReasonKeyNotAllowlisted},
		{"entry names another algorithm", Input{Allowlist: allow(t, Policy{}, Key{KeyID: "k", Algorithm: "RSA-PSS", PublicKey: k.key.PublicKey()})}, ReasonKeyNotAllowlisted},
		{"entry names the hybrid algorithm", Input{Allowlist: allow(t, Policy{}, Key{KeyID: "k", Algorithm: signature.MLDSA65Ed25519, PublicKey: k.key.PublicKey()})}, ReasonKeyNotAllowlisted},
		{"scoped elsewhere", Input{Allowlist: allow(t, Policy{}, k.entry("github.com/Other")), Origin: asserted(acme)}, ReasonKeyOutOfScope},
		{"scope is a prefix of a segment", Input{Allowlist: allow(t, Policy{}, k.entry("github.com/Acm")), Origin: asserted(acme)}, ReasonKeyOutOfScope},
		{"scope differs in case", Input{Allowlist: allow(t, Policy{}, k.entry("github.com/acme")), Origin: asserted(acme)}, ReasonKeyOutOfScope},
		{"scoped, unknown origin", Input{Allowlist: allow(t, Policy{}, k.entry("github.com/Acme"))}, ReasonKeyOutOfScope},
		{"scope with no domains", Input{Allowlist: parseAllow(t, "keys:\n  - key_id: k\n    public_key: "+k.key.PublicKey()+"\n    scope: {domains: []}\n"), Origin: asserted(acme)}, ReasonKeyOutOfScope},
	}
	for _, tc := range cases {
		tc.in.Manifest, tc.in.Envelope = m, envelope
		d := Decide(tc.in)
		wantDecision(t, d, TierKnown, tc.want)
		if d.SignatureStatus != StatusUnknownKey || d.Determining == nil || d.Determining.Position != 0 ||
			d.Determining.Standing || d.Determining.Status != StatusUnknownKey {
			t.Errorf("%s: %+v", tc.name, d)
		}
		if out := tc.want == ReasonKeyOutOfScope; d.Determining != nil && d.Determining.OutOfScope != out {
			t.Errorf("%s: OutOfScope is %v", tc.name, d.Determining.OutOfScope)
		}
	}
}

// TestDecidePinnedOriginWithoutStanding: at a pinned origin, a verified signature without standing is failed,
// not known: a valid signature from the wrong key is what scope pinning exists to refuse (SPEC.md §16.2).
func TestDecidePinnedOriginWithoutStanding(t *testing.T) {
	m := []byte(plain)
	owner := newKey(t, signature.EdDSA, "owner")
	attacker := newKey(t, signature.EdDSA, "attacker")
	elsewhere := newKey(t, signature.EdDSA, "elsewhere")
	a := allow(t, Policy{}, owner.entry("github.com/Acme"), elsewhere.entry("github.com/Other"))

	d := Decide(Input{Manifest: m, Envelope: EnvelopeBytes(sign(t, m, attacker)), Allowlist: a, Origin: asserted(acme)})
	wantDecision(t, d, TierFailed, ReasonPinnedOriginKeyNotAllowlisted)
	if d.SignatureStatus != StatusUnknownKey || !d.Pinned || d.PinnedBy != "owner" {
		t.Errorf("unlisted key: %+v", d)
	}

	d = Decide(Input{Manifest: m, Envelope: EnvelopeBytes(sign(t, m, elsewhere)), Allowlist: a, Origin: asserted(acme)})
	wantDecision(t, d, TierFailed, ReasonPinnedOriginKeyOutOfScope)

	// The same two signatures at an origin no scope covers are known.
	d = Decide(Input{Manifest: m, Envelope: EnvelopeBytes(sign(t, m, attacker)), Allowlist: a, Origin: asserted("github.com/Third/x")})
	wantDecision(t, d, TierKnown, ReasonKeyNotAllowlisted)

	// A pin is applied on derived evidence too: it only ever lowers a result.
	d = Decide(Input{Manifest: m, Envelope: EnvelopeBytes(sign(t, m, attacker)), Allowlist: a,
		Origin: Origin{Value: acme, Evidence: EvidenceDerived}})
	wantDecision(t, d, TierFailed, ReasonPinnedOriginKeyNotAllowlisted)
}

// TestDecideUnscopedKeyAtPinnedOrigin: at an origin pinned by another entry, a signature from an allowlisted key
// with no scope has standing (RFC-0033 §6.3, RFC-0032 §5.4). Recorded as a finding: SPEC.md §16.2 words the pin
// as "a key scoped to that origin".
func TestDecideUnscopedKeyAtPinnedOrigin(t *testing.T) {
	m := []byte(plain)
	owner := newKey(t, signature.EdDSA, "owner")
	anywhere := newKey(t, signature.EdDSA, "anywhere")
	a := allow(t, Policy{}, owner.entry("github.com/Acme"), anywhere.entry())
	d := Decide(Input{Manifest: m, Envelope: EnvelopeBytes(sign(t, m, anywhere)), Allowlist: a, Origin: asserted(acme)})
	wantDecision(t, d, TierTrusted)
	if !d.Pinned || d.Determining.ViaScope {
		t.Errorf("%+v", d)
	}
}

// TestDecideFailedEnvelope: a malformed envelope, an algorithm outside the registry, a key that is not in the
// algorithm's encoding and a signature that does not verify each give failed, with the signature package's
// reason, also when nothing is pinned and the key is allowlisted (SPEC.md §16.2a).
func TestDecideFailedEnvelope(t *testing.T) {
	m := []byte(plain)
	k := newKey(t, signature.EdDSA, "k")
	good := sign(t, m, k)
	entry := topEntry(t, good)
	withAlgorithm := func(algorithm string) []byte {
		e := entry
		e.Algorithm = algorithm
		return assemble(t, e)
	}
	hybrid := newKey(t, signature.MLDSA65Ed25519, "pq")
	mislabelled := entry
	mislabelled.PublicKey = hybrid.key.PublicKey()
	cases := []struct {
		name     string
		manifest []byte
		envelope []byte
		want     signature.Reason
	}{
		{"empty file", m, nil, signature.ReasonEnvelopeNotJSON},
		{"not JSON", m, []byte("key_id: k\n"), signature.ReasonEnvelopeNotJSON},
		{"JSON null", m, []byte("null"), signature.ReasonEnvelopeNotObject},
		{"member twice", m, bytes.Replace(good, []byte(`"algorithm"`), []byte(`"key_id": "x", "algorithm"`), 1), signature.ReasonEnvelopeDuplicateMember},
		{"too large", m, append(bytes.Repeat([]byte(" "), signature.MaxEnvelopeSize), good...), signature.ReasonEnvelopeTooLarge},
		{"manifest changed", append([]byte(plain), '#'), good, signature.ReasonSignatureInvalid},
		{"algorithm not registered", m, withAlgorithm("RSA-PSS"), signature.ReasonAlgorithmUnregistered},
		{"algorithm in lower case", m, withAlgorithm("eddsa"), signature.ReasonAlgorithmUnregistered},
		{"key of another algorithm", m, assemble(t, mislabelled), signature.ReasonPublicKeyEncoding},
	}
	for _, tc := range cases {
		for _, a := range []Allowlist{{}, allow(t, Policy{}, k.entry())} {
			d := Decide(Input{Manifest: tc.manifest, Envelope: EnvelopeBytes(tc.envelope), Allowlist: a})
			wantDecision(t, d, TierFailed, Reason(tc.want))
			if d.SignatureStatus != StatusInvalid {
				t.Errorf("%s: signature status %s", tc.name, d.SignatureStatus)
			}
			for _, c := range d.Candidates {
				if c.Standing || c.Determining || c.Status == StatusValid {
					t.Errorf("%s: a candidate of a failed envelope has standing: %+v", tc.name, c)
				}
			}
		}
	}
}

// TestDecideAdditionalSignatureGivesStanding: an additional signature from an allowlisted key gives trusted when
// the top-level key is not allowlisted, and it is the determining candidate (RFC-0032 §5.4).
func TestDecideAdditionalSignatureGivesStanding(t *testing.T) {
	m := []byte(plain)
	top := newKey(t, signature.EdDSA, "top")
	second := newKey(t, signature.EdDSA, "second")
	third := newKey(t, signature.EdDSA, "third")
	d := Decide(Input{Manifest: m, Envelope: EnvelopeBytes(sign(t, m, top, second, third)),
		Allowlist: allow(t, Policy{}, third.entry())})
	wantDecision(t, d, TierTrusted)
	if d.Determining == nil || d.Determining.KeyID != "third" || d.Determining.Position != 2 || len(d.Candidates) != 3 {
		t.Fatalf("%+v", d)
	}
	for _, c := range d.Candidates {
		want := StatusUnknownKey
		if c.KeyID == "third" {
			want = StatusValid
		}
		if c.Status != want || c.Checked != signature.StatusVerified || c.Determining != (c.KeyID == "third") {
			t.Errorf("candidate %q: %+v", c.KeyID, c)
		}
	}
}

// TestDecideAdditionalSignatureFailurePoisons: one additional signature that does not verify fails the whole
// envelope, also when the top-level signature verifies and its key is allowlisted (RFC-0032 §5.4).
func TestDecideAdditionalSignatureFailurePoisons(t *testing.T) {
	m := []byte(plain)
	top := newKey(t, signature.EdDSA, "top")
	second := newKey(t, signature.EdDSA, "second")
	bad := signedBy(t, []byte("another manifest\n"), second)
	d := Decide(Input{Manifest: m, Envelope: EnvelopeBytes(assemble(t, signedBy(t, m, top), bad)),
		Allowlist: allow(t, Policy{}, top.entry(), second.entry())})
	wantDecision(t, d, TierFailed, Reason(signature.ReasonSignatureInvalid))
	if len(d.Candidates) != 2 || d.Candidates[0].Checked != signature.StatusVerified || d.Candidates[0].Standing {
		t.Errorf("the verified top level beside a failed signature: %+v", d.Candidates)
	}
}

// TestDecideUnsupportedAdditionalIsRecorded: an additional signature in an algorithm that is not registered is
// not checked, does not fail the envelope, has no part in the tier, and is shown with a warning (SPEC.md §16.2a,
// C25).
func TestDecideUnsupportedAdditionalIsRecorded(t *testing.T) {
	m := []byte(plain)
	top := newKey(t, signature.EdDSA, "top")
	other := newKey(t, signature.EdDSA, "future")
	unsupported := signedBy(t, m, other)
	unsupported.Algorithm = "SLH-DSA-128s"
	d := Decide(Input{Manifest: m, Envelope: EnvelopeBytes(assemble(t, signedBy(t, m, top), unsupported)),
		Allowlist: allow(t, Policy{}, top.entry())})
	wantDecision(t, d, TierTrusted)
	if !d.HasWarning(WarningCandidateUnsupported) || len(d.Unsupported()) != 1 || d.Unsupported()[0].KeyID != "future" ||
		d.Unsupported()[0].Status != StatusUnsupported {
		t.Errorf("warnings %v, unsupported %v", d.Warnings, d.Unsupported())
	}
	if w := d.Warnings[0]; w.KeyID != "future" {
		t.Errorf("the warning names %q", w.KeyID)
	}
}

// TestDecideUncheckedCandidateNeverGainsStanding: an additional signature that was not checked carries whatever
// key id and public key its author wrote. Copying an allowlist entry into it, in all three fields, gives nothing:
// only a verified candidate is matched against the allowlist.
func TestDecideUncheckedCandidateNeverGainsStanding(t *testing.T) {
	m := []byte(plain)
	attacker := newKey(t, signature.EdDSA, "attacker")
	victim := newKey(t, signature.EdDSA, "victim")

	// The allowlist entry names an unregistered algorithm, so the copied entry equals it as three strings.
	copied := envelopeEntry{KeyID: "victim", Algorithm: "RSA-PSS", PublicKey: victim.key.PublicKey(),
		Signature: signedBy(t, m, attacker).Signature}
	a := allow(t, Policy{}, Key{KeyID: "victim", Algorithm: "RSA-PSS", PublicKey: victim.key.PublicKey()})
	d := Decide(Input{Manifest: m, Envelope: EnvelopeBytes(assemble(t, signedBy(t, m, attacker), copied)), Allowlist: a})
	wantDecision(t, d, TierKnown, ReasonKeyNotAllowlisted)
	if d.Determining.KeyID != "attacker" || !d.HasWarning(WarningCandidateUnsupported) || d.Candidates[1].Standing {
		t.Errorf("%+v", d)
	}

	// At an origin the victim's entry pins, the same envelope is failed.
	pinned := allow(t, Policy{}, Key{KeyID: "victim", Algorithm: "RSA-PSS", PublicKey: victim.key.PublicKey(), Domains: []string{"github.com/Acme"}})
	d = Decide(Input{Manifest: m, Envelope: EnvelopeBytes(assemble(t, signedBy(t, m, attacker), copied)), Allowlist: pinned,
		Origin: asserted(acme)})
	wantDecision(t, d, TierFailed, ReasonPinnedOriginKeyNotAllowlisted)

	// A build that does not implement the hybrid algorithm reports a hybrid additional signature as unsupported.
	// The entry copies a valid allowlisted hybrid key; it still has no standing, and the quantum-safe pin it
	// was meant to satisfy refuses the manifest.
	hybrid := newKey(t, signature.MLDSA65Ed25519, "pq")
	without := func(manifestBytes, envelope []byte) signature.Result {
		return signature.Result{Verified: true, Candidates: []signature.Candidate{
			{Position: 0, KeyID: "attacker", Algorithm: signature.EdDSA, PublicKey: attacker.key.PublicKey(),
				Registered: true, Implemented: true, Status: signature.StatusVerified},
			{Position: 1, KeyID: "pq", Algorithm: signature.MLDSA65Ed25519, PublicKey: hybrid.key.PublicKey(),
				Registered: true, QuantumSafe: true, Status: signature.StatusUnsupported,
				Reason: signature.ReasonAlgorithmUnimplemented},
		}}
	}
	in := Input{Manifest: m, Envelope: EnvelopeBytes([]byte("{}")), Allowlist: allow(t, Policy{}, hybrid.entry())}
	d = decide(in, without)
	wantDecision(t, d, TierKnown, ReasonKeyNotAllowlisted)
	if d.Candidates[1].Standing || d.Candidates[1].Status != StatusUnsupported || !d.HasWarning(WarningCandidateUnsupported) {
		t.Errorf("%+v", d.Candidates[1])
	}
	in.Allowlist, in.Origin = allow(t, Policy{}, hybrid.entry("github.com/Acme")), asserted(acme)
	d = decide(in, without)
	wantDecision(t, d, TierFailed, ReasonQuantumSafeSignatureRequired)
	if d.QuantumSafePinnedBy != "pq" {
		t.Errorf("the pin is by %q", d.QuantumSafePinnedBy)
	}
}

// TestDecideNoStandingBesideAFailedCandidate: when the result as a whole did not verify, a candidate that did
// verify is not matched against the allowlist.
func TestDecideNoStandingBesideAFailedCandidate(t *testing.T) {
	k := newKey(t, signature.EdDSA, "k")
	failed := func(manifestBytes, envelope []byte) signature.Result {
		return signature.Result{Verified: false, Reason: signature.ReasonSignatureLength, Candidates: []signature.Candidate{
			{Position: 0, KeyID: "k", Algorithm: signature.EdDSA, PublicKey: k.key.PublicKey(), Registered: true,
				Implemented: true, Status: signature.StatusVerified},
			{Position: 1, KeyID: "x", Algorithm: signature.EdDSA, PublicKey: fixtureKey, Registered: true,
				Implemented: true, Status: signature.StatusFailed, Reason: signature.ReasonSignatureLength},
		}}
	}
	d := decide(Input{Manifest: []byte(plain), Envelope: EnvelopeBytes([]byte("{}")), Allowlist: allow(t, Policy{}, k.entry())}, failed)
	wantDecision(t, d, TierFailed, Reason(signature.ReasonSignatureLength))
	if d.Candidates[0].Standing || d.Candidates[0].Status != StatusInvalid {
		t.Errorf("%+v", d.Candidates[0])
	}
	// A result that claims to be verified with a top level that is not: nothing determines the tier.
	odd := func(manifestBytes, envelope []byte) signature.Result {
		return signature.Result{Verified: true, Candidates: []signature.Candidate{
			{Position: 0, KeyID: "k", Algorithm: signature.EdDSA, PublicKey: k.key.PublicKey(), Status: signature.StatusUnsupported},
		}}
	}
	d = decide(Input{Manifest: []byte(plain), Envelope: EnvelopeBytes([]byte("{}")), Allowlist: allow(t, Policy{}, k.entry())}, odd)
	wantDecision(t, d, TierFailed, ReasonNoVerifiedCandidate)
}

// TestDecideUnimplementedTopLevelFails: a top-level signature in a registered algorithm that this build cannot
// verify gives failed, also when its key is allowlisted (RFC-0033 §4.5: never trusted on the label).
func TestDecideUnimplementedTopLevelFails(t *testing.T) {
	hybrid := newKey(t, signature.MLDSA65Ed25519, "pq")
	without := func(manifestBytes, envelope []byte) signature.Result {
		return signature.Result{Verified: false, Reason: signature.ReasonAlgorithmUnimplemented, Candidates: []signature.Candidate{
			{Position: 0, KeyID: "pq", Algorithm: signature.MLDSA65Ed25519, PublicKey: hybrid.key.PublicKey(),
				Registered: true, QuantumSafe: true, Status: signature.StatusUnsupported,
				Reason: signature.ReasonAlgorithmUnimplemented},
		}}
	}
	d := decide(Input{Manifest: []byte(plain), Envelope: EnvelopeBytes([]byte("{}")), Allowlist: allow(t, Policy{}, hybrid.entry())}, without)
	wantDecision(t, d, TierFailed, Reason(signature.ReasonAlgorithmUnimplemented))
	if !d.HasWarning(WarningCandidateUnsupported) || d.HasWarning(HintStaleEnvelopeSuspected) {
		t.Errorf("warnings %v", d.Warnings)
	}
}

// TestDecideDeterminingCandidate: the determining candidate is the one that by itself gives the highest tier.
// Among equals a quantum-safe algorithm comes first (SPEC.md §16.2a), then the key id in byte order. The position
// in the envelope decides nothing: two orders of the same four signatures give the same answer.
func TestDecideDeterminingCandidate(t *testing.T) {
	m := []byte(plain)
	ed1 := newKey(t, signature.EdDSA, "ed1")
	ed2 := newKey(t, signature.EdDSA, "ed2")
	pq1 := newKey(t, signature.MLDSA65Ed25519, "pq1")
	pq2 := newKey(t, signature.MLDSA65Ed25519, "pq2")
	envelopes := []EnvelopeFile{
		EnvelopeBytes(sign(t, m, ed1, ed2, pq1, pq2)),
		EnvelopeBytes(sign(t, m, ed2, pq2, pq1, ed1)),
	}
	cases := []struct {
		name      string
		allowlist []Key
		want      string
		tier      Tier
	}{
		{"nothing allowlisted", nil, "pq1", TierKnown},
		{"first EdDSA only", []Key{ed1.entry()}, "ed1", TierTrusted},
		{"second EdDSA only", []Key{ed2.entry()}, "ed2", TierTrusted},
		{"both EdDSA", []Key{ed2.entry(), ed1.entry()}, "ed1", TierTrusted},
		{"EdDSA and a hybrid", []Key{ed1.entry(), pq2.entry()}, "pq2", TierTrusted},
		{"all four", []Key{ed1.entry(), ed2.entry(), pq2.entry(), pq1.entry()}, "pq1", TierTrusted},
	}
	for _, tc := range cases {
		for order, envelope := range envelopes {
			d := Decide(Input{Manifest: m, Envelope: envelope, Allowlist: allow(t, Policy{}, tc.allowlist...)})
			if d.Tier != tc.tier || d.Determining == nil || d.Determining.KeyID != tc.want {
				t.Errorf("%s, order %d: tier %s, determining %+v, want %s by %s", tc.name, order, d.Tier, d.Determining, tc.tier, tc.want)
				continue
			}
			marked := 0
			for i := range d.Candidates {
				if d.Candidates[i].Determining {
					marked++
					if &d.Candidates[i] != d.Determining {
						t.Errorf("%s, order %d: the marked candidate is not Decision.Determining", tc.name, order)
					}
				}
			}
			if marked != 1 {
				t.Errorf("%s, order %d: %d candidates are marked as determining", tc.name, order, marked)
			}
		}
	}
}

// TestDecideQuantumSafePin: an origin in the scope of an entry with a quantum-safe algorithm requires a verified
// quantum-safe signature with allowlist standing. Anything else is failed, and the decision names the key id of
// the entry that created the pin (SPEC.md §16.2b, C27).
func TestDecideQuantumSafePin(t *testing.T) {
	m := []byte(plain)
	ed := newKey(t, signature.EdDSA, "ed")
	pq := newKey(t, signature.MLDSA65Ed25519, "pq")
	strangerPQ := newKey(t, signature.MLDSA65Ed25519, "stranger")
	a := allow(t, Policy{}, ed.entry("github.com/Acme"), pq.entry("github.com/Acme"))
	cases := []struct {
		name     string
		envelope EnvelopeFile
		tier     Tier
		reason   []Reason
		by       string
	}{
		{"unsigned", NoEnvelope(), TierFailed, []Reason{ReasonQuantumSafeSignatureRequired}, ""},
		{"EdDSA only, from the allowlisted key", EnvelopeBytes(sign(t, m, ed)), TierFailed, []Reason{ReasonQuantumSafeSignatureRequired}, ""},
		{"hybrid from an unlisted key", EnvelopeBytes(sign(t, m, strangerPQ)), TierFailed, []Reason{ReasonQuantumSafeSignatureRequired}, ""},
		{"EdDSA allowlisted and hybrid unlisted", EnvelopeBytes(sign(t, m, ed, strangerPQ)), TierFailed, []Reason{ReasonQuantumSafeSignatureRequired}, ""},
		{"hybrid from the allowlisted key", EnvelopeBytes(sign(t, m, pq)), TierTrusted, nil, "pq"},
		{"EdDSA and hybrid, both allowlisted", EnvelopeBytes(sign(t, m, ed, pq)), TierTrusted, nil, "pq"},
	}
	for _, tc := range cases {
		d := Decide(Input{Manifest: m, Envelope: tc.envelope, Allowlist: a, Origin: asserted(acme)})
		wantDecision(t, d, tc.tier, tc.reason...)
		if !d.Pinned || !d.QuantumSafePinned || d.QuantumSafePinnedBy != "pq" {
			t.Errorf("%s: pinned %v, quantum-safe pinned %v by %q", tc.name, d.Pinned, d.QuantumSafePinned, d.QuantumSafePinnedBy)
		}
		if tc.by != "" && (d.Determining == nil || d.Determining.KeyID != tc.by) {
			t.Errorf("%s: determining %+v", tc.name, d.Determining)
		}
		if tc.tier == TierFailed && !strings.Contains(d.Detail, `"pq"`) {
			t.Errorf("%s: the detail does not name the pinning key id: %s", tc.name, d.Detail)
		}
	}

	// The pin holds for the scope only. Elsewhere the EdDSA signature is judged by the ordinary rules.
	d := Decide(Input{Manifest: m, Envelope: EnvelopeBytes(sign(t, m, ed)), Allowlist: a, Origin: asserted("github.com/Other/x")})
	wantDecision(t, d, TierKnown, ReasonKeyOutOfScope)
	if d.QuantumSafePinned || d.QuantumSafePinnedBy != "" {
		t.Error("an origin outside the scope is quantum-safe pinned")
	}

	// A quantum-safe signature from an allowlisted key with no scope satisfies the pin: it has standing.
	anywherePQ := newKey(t, signature.MLDSA65Ed25519, "anywhere")
	d = Decide(Input{Manifest: m, Envelope: EnvelopeBytes(sign(t, m, anywherePQ)),
		Allowlist: allow(t, Policy{}, pq.entry("github.com/Acme"), anywherePQ.entry()), Origin: asserted(acme)})
	wantDecision(t, d, TierTrusted)
}

// TestDecideQuantumSafePinNeedsNoCapability: the pin exists whether or not this build can verify the algorithm.
// A build without it refuses the origin; it never skips the pin (SPEC.md §16.2b).
func TestDecideQuantumSafePinNeedsNoCapability(t *testing.T) {
	m := []byte(plain)
	ed := newKey(t, signature.EdDSA, "ed")
	pq := newKey(t, signature.MLDSA65Ed25519, "pq")
	a := allow(t, Policy{}, ed.entry("github.com/Acme"), pq.entry("github.com/Acme"))
	without := func(manifestBytes, envelope []byte) signature.Result {
		return signature.Result{Verified: true, Candidates: []signature.Candidate{
			{Position: 0, KeyID: "ed", Algorithm: signature.EdDSA, PublicKey: ed.key.PublicKey(), Registered: true,
				Implemented: true, Status: signature.StatusVerified},
			{Position: 1, KeyID: "pq", Algorithm: signature.MLDSA65Ed25519, PublicKey: pq.key.PublicKey(),
				Registered: true, QuantumSafe: true, Status: signature.StatusUnsupported,
				Reason: signature.ReasonAlgorithmUnimplemented},
		}}
	}
	d := decide(Input{Manifest: m, Envelope: EnvelopeBytes([]byte("{}")), Allowlist: a, Origin: asserted(acme)}, without)
	wantDecision(t, d, TierFailed, ReasonQuantumSafeSignatureRequired)
	if !d.QuantumSafePinned || d.QuantumSafePinnedBy != "pq" || !d.HasWarning(WarningCandidateUnsupported) {
		t.Errorf("%+v", d)
	}
}

// TestDecideOriginEvidence: a scoped key gives trusted only on asserted or fetched evidence. On derived evidence
// the tier is known with the reason origin_evidence_derived, unless the consumer allows derived origins (C13).
// A key with no scope does not rest on the origin, so no cap applies to it.
func TestDecideOriginEvidence(t *testing.T) {
	m := []byte(plain)
	k := newKey(t, signature.EdDSA, "k")
	envelope := EnvelopeBytes(sign(t, m, k))
	scoped := allow(t, Policy{}, k.entry("github.com/Acme"))
	cases := []struct {
		name      string
		allowlist Allowlist
		origin    Origin
		options   Options
		tier      Tier
		reasons   []Reason
	}{
		{"asserted", scoped, Origin{Value: acme, Evidence: EvidenceAsserted}, Options{}, TierTrusted, nil},
		{"fetched", scoped, Origin{Value: acme, Evidence: EvidenceFetched}, Options{}, TierTrusted, nil},
		{"derived", scoped, Origin{Value: acme, Evidence: EvidenceDerived}, Options{}, TierKnown, []Reason{ReasonOriginEvidenceDerived}},
		{"derived, allowed", scoped, Origin{Value: acme, Evidence: EvidenceDerived}, Options{AllowDerivedOrigin: true}, TierTrusted, nil},
		{"unrecognised class", scoped, Origin{Value: acme, Evidence: "attested"}, Options{}, TierKnown, []Reason{ReasonOriginEvidenceDerived}},
		{"no class", scoped, Origin{Value: acme}, Options{}, TierKnown, []Reason{ReasonOriginEvidenceDerived}},
		{"none", scoped, Origin{Value: acme, Evidence: EvidenceNone}, Options{}, TierKnown, []Reason{ReasonKeyOutOfScope}},
		{"none, allowed", scoped, Origin{Value: acme, Evidence: EvidenceNone}, Options{AllowDerivedOrigin: true}, TierKnown, []Reason{ReasonKeyOutOfScope}},
		{"unscoped key, derived", allow(t, Policy{}, k.entry()), Origin{Value: acme, Evidence: EvidenceDerived}, Options{}, TierTrusted, nil},
	}
	for _, tc := range cases {
		d := Decide(Input{Manifest: m, Envelope: envelope, Model: parseManifest(t, plain), Allowlist: tc.allowlist, Origin: tc.origin, Options: tc.options})
		wantDecision(t, d, tc.tier, tc.reasons...)
		if d.HasReason(ReasonOriginEvidenceDerived) && d.SignatureStatus != StatusValid {
			t.Errorf("%s: a cap changed the signature status to %s", tc.name, d.SignatureStatus)
		}
	}
}

// TestDecideTierIsTheBestOfTheCandidates: one signature has standing through a scope and one through an entry
// with no scope, and the origin evidence is derived. By itself the first gives known (C13) and the second gives
// trusted. The manifest is trusted, determined by the second, in both orders of the envelope: whoever delivers
// the files chooses the order, so the order decides nothing, and a valid signature more never lowers the tier
// (finding TR3).
func TestDecideTierIsTheBestOfTheCandidates(t *testing.T) {
	m := []byte(plain)
	scoped := newKey(t, signature.EdDSA, "scoped")
	anywhere := newKey(t, signature.EdDSA, "anywhere")
	a := allow(t, Policy{}, scoped.entry("github.com/Acme"), anywhere.entry())
	derived := Origin{Value: acme, Evidence: EvidenceDerived}

	first := Decide(Input{Manifest: m, Envelope: EnvelopeBytes(sign(t, m, scoped, anywhere)), Allowlist: a, Origin: derived})
	second := Decide(Input{Manifest: m, Envelope: EnvelopeBytes(sign(t, m, anywhere, scoped)), Allowlist: a, Origin: derived})
	for order, d := range []Decision{first, second} {
		wantDecision(t, d, TierTrusted)
		if d.Determining == nil || d.Determining.KeyID != "anywhere" || d.Determining.ViaScope {
			t.Errorf("order %d: determining %+v, want the key with no scope", order, d.Determining)
		}
		if d.SignatureStatus != StatusValid || d.RequireUnitHashes || len(d.Warnings) != 0 {
			t.Errorf("order %d: status %s, unit hashes %v, warnings %v", order, d.SignatureStatus, d.RequireUnitHashes, d.Warnings)
		}
	}
	if first.Determining.Position != 1 || second.Determining.Position != 0 {
		t.Errorf("positions %d and %d: the same key determines wherever it stands", first.Determining.Position, second.Determining.Position)
	}

	// Each signature by itself, to show what the two orders are the best of.
	alone := Decide(Input{Manifest: m, Envelope: EnvelopeBytes(sign(t, m, scoped)), Allowlist: a, Origin: derived})
	wantDecision(t, alone, TierKnown, ReasonOriginEvidenceDerived)
	alone = Decide(Input{Manifest: m, Envelope: EnvelopeBytes(sign(t, m, anywhere)), Allowlist: a, Origin: derived})
	wantDecision(t, alone, TierTrusted)
}

// TestDecideTrustedWithoutTheOriginBeforeTrustedThroughIt: two signatures both give trusted, one through a scope
// on a corroborated origin and one through an entry with no scope. The second determines, in both orders, so a
// signature more never adds the unit hash rule that rests on the origin (C14).
func TestDecideTrustedWithoutTheOriginBeforeTrustedThroughIt(t *testing.T) {
	m := []byte(plain)
	scoped := newKey(t, signature.EdDSA, "a-scoped")
	anywhere := newKey(t, signature.EdDSA, "b-anywhere")
	a := allow(t, Policy{}, scoped.entry("github.com/Acme"), anywhere.entry())
	fetched := Origin{Value: acme, Evidence: EvidenceFetched, Corroborated: true}
	for _, envelope := range [][]byte{sign(t, m, scoped, anywhere), sign(t, m, anywhere, scoped)} {
		d := Decide(Input{Manifest: m, Envelope: EnvelopeBytes(envelope), Allowlist: a, Origin: fetched})
		wantDecision(t, d, TierTrusted)
		if d.Determining.KeyID != "b-anywhere" || d.RequireUnitHashes {
			t.Errorf("determining %q, unit hashes %v", d.Determining.KeyID, d.RequireUnitHashes)
		}
	}
	d := Decide(Input{Manifest: m, Envelope: EnvelopeBytes(sign(t, m, scoped)), Allowlist: a, Origin: fetched})
	wantDecision(t, d, TierTrusted)
	if !d.RequireUnitHashes {
		t.Error("trusted through a scope on a corroborated origin does not require unit hashes")
	}
}

// TestDecideOriginNotNormalized: an origin that is not in the form NormalizeOrigin gives, or that names port 443,
// is refused with its own reason and a text that says what is wrong. Compared as it is, such an origin is
// outside every scope: a signed manifest would be known and an unsigned one unsigned at an origin the consumer
// pinned, with nothing to say why. The refusal does not depend on the envelope or on the allowlist.
func TestDecideOriginNotNormalized(t *testing.T) {
	m := []byte(plain)
	k := newKey(t, signature.EdDSA, "acme")
	pinning := allow(t, Policy{}, k.entry("github.com/Acme"))
	signed := EnvelopeBytes(sign(t, m, k))
	for value, want := range map[string]string{
		"GitHub.com/Acme/lib":         `"github.com" is not in normal form`,
		"github.com./Acme/lib":        `"github.com" is not in normal form`,
		"https://github.com/Acme/lib": `"github.com" is not in normal form`,
		"github.com/Acme/lib.git":     `"github.com" is not in normal form`,
		"github.com:443/Acme/lib":     `port 443`,
		"github.com/Acme/lib?x":       `no origin can be read`,
	} {
		for _, evidence := range []Evidence{EvidenceAsserted, EvidenceFetched, EvidenceDerived} {
			origin := Origin{Value: value, Evidence: evidence}
			for _, in := range []Input{
				{Manifest: m, Envelope: signed, Allowlist: pinning, Origin: origin},
				{Manifest: m, Envelope: NoEnvelope(), Allowlist: pinning, Origin: origin},
				{Manifest: m, Envelope: NoEnvelope(), Origin: origin},
			} {
				d := Decide(in)
				wantDecision(t, d, TierFailed, ReasonOriginNotNormalized)
				if !strings.Contains(d.Detail, want) || d.Pinned {
					t.Errorf("%q: detail %q, pinned %v", value, d.Detail, d.Pinned)
				}
			}
		}
	}
	// The same place in normal form is pinned and trusted, another port is another origin, and a value that
	// says there is no origin is not judged.
	d := Decide(Input{Manifest: m, Envelope: signed, Allowlist: pinning, Origin: asserted("github.com/Acme/lib")})
	wantDecision(t, d, TierTrusted)
	d = Decide(Input{Manifest: m, Envelope: signed, Allowlist: pinning, Origin: asserted("github.com:8443/Acme/lib")})
	wantDecision(t, d, TierKnown, ReasonKeyOutOfScope)
	if d.Pinned {
		t.Error("an origin with another port is pinned by a scope without it")
	}
	for _, origin := range []Origin{{}, {Value: UnknownOrigin}, {Value: "GitHub.com/Acme", Evidence: EvidenceNone}} {
		if d := Decide(Input{Manifest: m, Envelope: NoEnvelope(), Origin: origin}); d.Tier != TierUnsigned {
			t.Errorf("%+v: tier %s with %v", origin, d.Tier, d.Reasons)
		}
	}
}

// TestDecideUnknownOrigin: a manifest with no derivable origin is never pinned. When the allowlist has scopes
// the consumer is warned, or the manifest is refused in strict mode (SPEC.md §16.2).
func TestDecideUnknownOrigin(t *testing.T) {
	m := []byte(plain)
	k := newKey(t, signature.EdDSA, "k")
	scoped := allow(t, Policy{}, k.entry("github.com/Acme"), Key{KeyID: "odd", PublicKey: fixtureKey, Domains: []string{"unknown"}})
	unknowns := []Origin{{}, {Value: acme, Evidence: EvidenceNone}, {Evidence: EvidenceAsserted}, {Value: UnknownOrigin, Evidence: EvidenceAsserted}}
	for _, origin := range unknowns {
		d := Decide(Input{Manifest: m, Envelope: NoEnvelope(), Allowlist: scoped, Origin: origin})
		wantDecision(t, d, TierUnsigned)
		if d.Pinned || !d.HasWarning(WarningOriginUnknown) || d.Origin.Value != UnknownOrigin || d.Origin.Evidence != EvidenceNone {
			t.Errorf("origin %+v: %+v", origin, d)
		}
		d = Decide(Input{Manifest: m, Envelope: NoEnvelope(), Allowlist: scoped, Origin: origin, Options: Options{RefuseUnknownOrigin: true}})
		wantDecision(t, d, TierFailed, ReasonOriginUnknown)
	}
	// Without scopes there is nothing an unknown origin could evade.
	d := Decide(Input{Manifest: m, Envelope: NoEnvelope(), Allowlist: allow(t, Policy{}, k.entry()), Options: Options{RefuseUnknownOrigin: true}})
	wantDecision(t, d, TierUnsigned)
	if len(d.Warnings) != 0 {
		t.Errorf("warnings %v", d.Warnings)
	}
}

// TestDecidePolicyRequireQuantumSafe: with the policy set, a manifest whose determining signature is not
// quantum-safe is capped at known with the reason signature_not_quantum_safe. The policy lowers trusted only
// (SPEC.md §16.2b, C28).
func TestDecidePolicyRequireQuantumSafe(t *testing.T) {
	m := []byte(plain)
	ed := newKey(t, signature.EdDSA, "ed")
	pq := newKey(t, signature.MLDSA65Ed25519, "pq")
	stranger := newKey(t, signature.EdDSA, "stranger")
	a := allow(t, Policy{RequireQuantumSafe: true}, ed.entry(), pq.entry())
	cases := []struct {
		name     string
		envelope EnvelopeFile
		tier     Tier
		reasons  []Reason
	}{
		{"EdDSA with standing", EnvelopeBytes(sign(t, m, ed)), TierKnown, []Reason{ReasonSignatureNotQuantumSafe}},
		{"hybrid with standing", EnvelopeBytes(sign(t, m, pq)), TierTrusted, nil},
		{"EdDSA and hybrid", EnvelopeBytes(sign(t, m, ed, pq)), TierTrusted, nil},
		{"EdDSA without standing", EnvelopeBytes(sign(t, m, stranger)), TierKnown, []Reason{ReasonKeyNotAllowlisted}},
		{"unsigned", NoEnvelope(), TierUnsigned, nil},
	}
	for _, tc := range cases {
		d := Decide(Input{Manifest: m, Envelope: tc.envelope, Allowlist: a})
		wantDecision(t, d, tc.tier, tc.reasons...)
		if d.QuantumSafePinned {
			t.Errorf("%s: the policy created a pin", tc.name)
		}
	}
}

// TestDecideServingBinding: a manifest retrieved over HTTP(S) from a URL outside its own serving.manifest list
// is capped at known, and the warning names the URL and the list. An absent list asserts nothing; an empty list
// asserts that no URL is authoritative (SPEC.md §3.12, C22).
func TestDecideServingBinding(t *testing.T) {
	k := newKey(t, signature.EdDSA, "k")
	a := allow(t, Policy{}, k.entry())
	const url = "https://docs.acme.example/knowledge.yaml"
	cases := []struct {
		name      string
		serving   string
		retrieved string
		tier      Tier
		reasons   []Reason
	}{
		{"no serving block", "", url, TierTrusted, nil},
		{"serving without manifest", "serving:\n  mcp: [\"https://mcp.acme.example/\"]\n", url, TierTrusted, nil},
		{"declared", "serving:\n  manifest: [\"https://other.example/k.yaml\", \"" + url + "\"]\n", url, TierTrusted, nil},
		{"declared, other case and port", "serving:\n  manifest: [\"HTTPS://Docs.Acme.Example:443/knowledge.yaml\"]\n", url + "?ref=main#top", TierTrusted, nil},
		{"not declared", "serving:\n  manifest: [\"https://other.example/k.yaml\"]\n", url, TierKnown, []Reason{ReasonServingURLNotDeclared}},
		{"same host, other path", "serving:\n  manifest: [\"https://docs.acme.example/Knowledge.yaml\"]\n", url, TierKnown, []Reason{ReasonServingURLNotDeclared}},
		{"empty list", "serving:\n  manifest: []\n", url, TierKnown, []Reason{ReasonServingURLNotDeclared}},
		{"list of the wrong type", "serving:\n  manifest: \"" + url + "\"\n", url, TierKnown, []Reason{ReasonServingURLNotDeclared}},
		{"serving of the wrong type", "serving: [\"" + url + "\"]\n", url, TierKnown, []Reason{ReasonServingURLNotDeclared}},
		{"not retrieved over HTTP", "serving:\n  manifest: []\n", "", TierTrusted, nil},
	}
	for _, tc := range cases {
		text := plain + tc.serving
		model, _ := parseLenient(t, text)
		m := []byte(text)
		d := Decide(Input{Manifest: m, Envelope: EnvelopeBytes(sign(t, m, k)), Allowlist: a, Model: model, RetrievedFrom: tc.retrieved})
		wantDecision(t, d, tc.tier, tc.reasons...)
		if warned := d.HasWarning(WarningServingURLNotDeclared); warned != (tc.tier == TierKnown) {
			t.Errorf("%s: warning %v", tc.name, warned)
		}
		if tc.tier == TierKnown && !strings.Contains(d.Warnings[0].Detail, tc.retrieved) {
			t.Errorf("%s: the warning does not name the retrieval URL: %s", tc.name, d.Warnings[0].Detail)
		}
	}

	// Without the parsed manifest the list cannot be read, so a retrieved manifest is not tiered above known.
	m := []byte(plain)
	d := Decide(Input{Manifest: m, Envelope: EnvelopeBytes(sign(t, m, k)), Allowlist: a, RetrievedFrom: url})
	wantDecision(t, d, TierKnown, ReasonServingBindingUnchecked)

	// The rule caps trusted only. A known manifest stays known for its own reason.
	text := plain + "serving:\n  manifest: []\n"
	d = Decide(Input{Manifest: []byte(text), Envelope: EnvelopeBytes(sign(t, []byte(text), k)), Model: parseManifest(t, text), RetrievedFrom: url})
	wantDecision(t, d, TierKnown, ReasonKeyNotAllowlisted)
}

// TestDecideEveryCapIsNamed: the caps are independent. When several apply, each one's reason is given.
func TestDecideEveryCapIsNamed(t *testing.T) {
	text := plain + "serving:\n  manifest: []\ntemporal:\n  valid_until: \"2026-01-01\"\n"
	m := []byte(text)
	k := newKey(t, signature.EdDSA, "k")
	d := Decide(Input{
		Manifest: m, Envelope: EnvelopeBytes(sign(t, m, k)), Model: parseManifest(t, text),
		Allowlist:     allow(t, Policy{RequireQuantumSafe: true}, k.entry("github.com/Acme")),
		Origin:        Origin{Value: acme, Evidence: EvidenceDerived},
		RetrievedFrom: "https://docs.acme.example/knowledge.yaml",
		Options:       Options{CapExpired: true},
		Now:           time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC),
	})
	wantDecision(t, d, TierKnown, ReasonOriginEvidenceDerived, ReasonServingURLNotDeclared, ReasonSignatureNotQuantumSafe, ReasonManifestExpired)
	if d.SignatureStatus != StatusValid || d.Determining == nil || !d.Determining.Standing {
		t.Errorf("%+v", d)
	}
}

// TestDecideCorroboratedOriginRequiresUnitHashes: a trusted tier that rests on a corroborated origin limits
// standing-context eligibility to units with a verified content hash (SPEC.md §16.2, C14).
func TestDecideCorroboratedOriginRequiresUnitHashes(t *testing.T) {
	m := []byte(plain)
	k := newKey(t, signature.EdDSA, "k")
	envelope := EnvelopeBytes(sign(t, m, k))
	cases := []struct {
		name   string
		keys   Key
		origin Origin
		want   bool
	}{
		{"corroborated, scoped key", k.entry("github.com/Acme"), Origin{Value: acme, Evidence: EvidenceFetched, Corroborated: true}, true},
		{"fetched directly", k.entry("github.com/Acme"), Origin{Value: acme, Evidence: EvidenceFetched}, false},
		{"corroborated, unscoped key", k.entry(), Origin{Value: acme, Evidence: EvidenceFetched, Corroborated: true}, false},
		{"corroborated is ignored with asserted evidence", k.entry("github.com/Acme"), Origin{Value: acme, Evidence: EvidenceAsserted, Corroborated: true}, false},
	}
	for _, tc := range cases {
		d := Decide(Input{Manifest: m, Envelope: envelope, Model: parseManifest(t, plain), Allowlist: allow(t, Policy{}, tc.keys), Origin: tc.origin})
		wantDecision(t, d, TierTrusted)
		if d.RequireUnitHashes != tc.want {
			t.Errorf("%s: RequireUnitHashes is %v", tc.name, d.RequireUnitHashes)
		}
	}
}

// TestDecideHints: a well-formed envelope whose signature is not valid over the manifest bytes gets one hint:
// crlf_suspected when the signature is valid over the text with the other line endings, stale_envelope_suspected
// otherwise. The tier is failed either way: the bytes are the bytes (findings T2 and SG1).
func TestDecideHints(t *testing.T) {
	k := newKey(t, signature.EdDSA, "k")
	a := allow(t, Policy{}, k.entry())
	lf := []byte(plain)
	crlf := bytes.ReplaceAll(lf, []byte("\n"), []byte("\r\n"))
	cases := []struct {
		name     string
		signed   []byte
		manifest []byte
		hint     string
	}{
		{"signed with LF, read with CRLF", lf, crlf, HintCRLFSuspected},
		{"signed with CRLF, read with LF", crlf, lf, HintCRLFSuspected},
		{"another version", lf, append([]byte(plain), "# edited\n"...), HintStaleEnvelopeSuspected},
		{"no line ending at all", lf, []byte("kcp_version: \"0.6\""), HintStaleEnvelopeSuspected},
	}
	for _, tc := range cases {
		d := Decide(Input{Manifest: tc.manifest, Envelope: EnvelopeBytes(sign(t, tc.signed, k)), Allowlist: a})
		wantDecision(t, d, TierFailed, Reason(signature.ReasonSignatureInvalid))
		if len(d.Warnings) != 1 || d.Warnings[0].Code != tc.hint {
			t.Errorf("%s: warnings %v, want %s", tc.name, d.Warnings, tc.hint)
		}
	}
	// A failure that is not the cryptographic check gets no hint.
	d := Decide(Input{Manifest: lf, Envelope: EnvelopeBytes([]byte("{}")), Allowlist: a})
	if d.Tier != TierFailed || len(d.Warnings) != 0 {
		t.Errorf("a malformed envelope: tier %s, warnings %v", d.Tier, d.Warnings)
	}
}

// TestDecideUpstreamCorpusEnvelopeIsStale: the upstream repository's own knowledge.yaml.sig does not verify
// against its knowledge.yaml (finding SG1). The files are read where they are.
func TestDecideUpstreamCorpusEnvelopeIsStale(t *testing.T) {
	root := openRoot(t, filepath.Join("..", "testdata", "corpus", "upstream"))
	m, err := root.ReadFile("knowledge.yaml")
	if err != nil {
		t.Fatal(err)
	}
	envelope := ReadEnvelope(root, "knowledge.yaml")
	if !envelope.Present() {
		t.Fatal("the corpus has no knowledge.yaml.sig")
	}
	d := Decide(Input{Manifest: m, Envelope: envelope})
	wantDecision(t, d, TierFailed, Reason(signature.ReasonSignatureInvalid))
	if !d.HasWarning(HintStaleEnvelopeSuspected) || d.HasWarning(HintCRLFSuspected) {
		t.Errorf("warnings %v", d.Warnings)
	}
}

// TestDecideSharedComponentKey: an envelope whose signatures share a component key verifies, and the decision
// warns (RFC-0033 §5.3: a verifier that sees the reuse SHOULD warn).
func TestDecideSharedComponentKey(t *testing.T) {
	m := []byte(plain)
	ed := newKey(t, signature.EdDSA, "ed")
	pq := newKey(t, signature.MLDSA65Ed25519, "pq")
	inside := ed25519KeyOf(t, pq, "ed-of-pq")
	again := testKey{id: "ed-again", key: ed.key}
	cases := []struct {
		name     string
		envelope []byte
		want     bool
	}{
		{"hybrid and its Ed25519 component", assemble(t, signedBy(t, m, inside), signedBy(t, m, pq)), true},
		{"one EdDSA key under two ids", assemble(t, signedBy(t, m, ed), signedBy(t, m, again)), true},
		{"independent keys", sign(t, m, ed, pq), false},
	}
	for _, tc := range cases {
		d := Decide(Input{Manifest: m, Envelope: EnvelopeBytes(tc.envelope), Allowlist: allow(t, Policy{}, ed.entry(), pq.entry())})
		wantDecision(t, d, TierTrusted)
		if d.HasWarning(WarningSharedComponentKey) != tc.want {
			t.Errorf("%s: warnings %v", tc.name, d.Warnings)
		}
	}
}

// TestDecideDeclaredSigning: a manifest that declares it is signed and has no envelope is unsigned with a
// warning, and failed when the consumer requires declared signatures. A declared key id that no verified
// signature has is a warning: the declaration is inside the signed bytes, the envelope's key id is not.
func TestDecideDeclaredSigning(t *testing.T) {
	text := plain + "trust:\n  content_integrity:\n    signing:\n      enabled: true\n      key_id: \"acme-2026\"\n"
	m := []byte(text)
	model := parseManifest(t, text)
	d := Decide(Input{Manifest: m, Envelope: NoEnvelope(), Model: model})
	wantDecision(t, d, TierUnsigned)
	if !d.HasWarning(WarningSigningDeclaredEnvelopeAbsent) {
		t.Errorf("warnings %v", d.Warnings)
	}
	d = Decide(Input{Manifest: m, Envelope: NoEnvelope(), Model: model, Options: Options{RequireDeclaredSignature: true}})
	wantDecision(t, d, TierFailed, ReasonDeclaredSignatureMissing)

	// Without the declaration the option changes nothing.
	d = Decide(Input{Manifest: []byte(plain), Envelope: NoEnvelope(), Model: parseManifest(t, plain), Options: Options{RequireDeclaredSignature: true}})
	wantDecision(t, d, TierUnsigned)
	if len(d.Warnings) != 0 {
		t.Errorf("warnings %v", d.Warnings)
	}

	right := newKey(t, signature.EdDSA, "acme-2026")
	wrong := newKey(t, signature.EdDSA, "acme-2027")
	for _, k := range []testKey{right, wrong} {
		d = Decide(Input{Manifest: m, Envelope: EnvelopeBytes(sign(t, m, k)), Model: model, Allowlist: allow(t, Policy{}, k.entry())})
		wantDecision(t, d, TierTrusted)
		if got := d.HasWarning(WarningDeclaredKeyIDMismatch); got != (k.id == "acme-2027") {
			t.Errorf("key %s: mismatch warning %v", k.id, got)
		}
	}
}

// TestDecideModelMustBeOfTheSameBytes: a parsed manifest that was not parsed from the bytes being verified is
// refused. What is judged is what was parsed (finding T1).
func TestDecideModelMustBeOfTheSameBytes(t *testing.T) {
	k := newKey(t, signature.EdDSA, "k")
	m := []byte(plain)
	other := parseManifest(t, plain+"serving:\n  manifest: []\n")
	d := Decide(Input{Manifest: m, Envelope: EnvelopeBytes(sign(t, m, k)), Allowlist: allow(t, Policy{}, k.entry()), Model: other})
	wantDecision(t, d, TierFailed, ReasonManifestModelMismatch)
	d = Decide(Input{Manifest: m, Envelope: EnvelopeBytes(sign(t, m, k)), Allowlist: allow(t, Policy{}, k.entry()), Model: parseManifest(t, plain)})
	wantDecision(t, d, TierTrusted)
}

// TestDecideRevokedKey: a verified signature from a key the consumer revoked gives no standing, whatever the
// allowlist says. By itself it makes the manifest failed.
func TestDecideRevokedKey(t *testing.T) {
	m := []byte(plain)
	k := newKey(t, signature.EdDSA, "k")
	other := newKey(t, signature.EdDSA, "other")
	a := allow(t, Policy{}, k.entry())
	envelope := EnvelopeBytes(sign(t, m, k))
	cases := []struct {
		name    string
		revoked []RevokedKey
		tier    Tier
	}{
		{"none", nil, TierTrusted},
		{"another key id", []RevokedKey{{KeyID: "other"}}, TierTrusted},
		{"by key id", []RevokedKey{{KeyID: "k"}}, TierFailed},
		{"by public key", []RevokedKey{{PublicKey: k.key.PublicKey()}}, TierFailed},
		{"by both", []RevokedKey{{KeyID: "k", PublicKey: k.key.PublicKey()}}, TierFailed},
		{"key id of one, key of another", []RevokedKey{{KeyID: "k", PublicKey: other.key.PublicKey()}}, TierTrusted},
	}
	for _, tc := range cases {
		d := Decide(Input{Manifest: m, Envelope: envelope, Allowlist: a, Options: Options{RevokedKeys: tc.revoked}})
		if tc.tier == TierFailed {
			wantDecision(t, d, TierFailed, ReasonKeyRevoked)
			if d.SignatureStatus != StatusInvalid || !d.Candidates[0].Revoked || d.Candidates[0].Standing || d.HasWarning(WarningRevokedKeySignature) {
				t.Errorf("%s: status %s, candidate %+v, warnings %v", tc.name, d.SignatureStatus, d.Candidates[0], d.Warnings)
			}
		} else {
			wantDecision(t, d, tc.tier)
		}
	}
	// An entry that names no key is a revocation that cannot be read: nothing is judged, whatever stands beside it.
	for _, r := range []RevokedKey{{}, {PublicKey: "not a key"}, {KeyID: "other", PublicKey: k.key.PublicKey() + "\n"}} {
		for _, envelope := range []EnvelopeFile{envelope, NoEnvelope()} {
			d := Decide(Input{Manifest: m, Envelope: envelope, Allowlist: a, Options: Options{RevokedKeys: []RevokedKey{{KeyID: "other"}, r}}})
			wantDecision(t, d, TierFailed, ReasonRevokedKeyInvalid)
			if !strings.Contains(d.Detail, "entry 2 ") {
				t.Errorf("%q: %s", r, d.Detail)
			}
		}
	}
}

// TestDecideRevokedKeyBesideAnotherSignature: a revoked key's signature beside another one gives nothing and
// takes nothing away. The other signature decides, in both orders, and the revoked one is reported. This is the
// key rotation case: a publisher signs with the old key and the new one, and a consumer who has revoked the old
// key still trusts the manifest through the new one.
func TestDecideRevokedKeyBesideAnotherSignature(t *testing.T) {
	m := []byte(plain)
	old := newKey(t, signature.EdDSA, "old")
	current := newKey(t, signature.EdDSA, "current")
	stranger := newKey(t, signature.EdDSA, "stranger")
	revoked := Options{RevokedKeys: []RevokedKey{{KeyID: "old"}}}
	a := allow(t, Policy{}, old.entry(), current.entry())
	pinning := allow(t, Policy{}, old.entry(), current.entry("github.com/Acme"))

	for _, envelope := range [][]byte{sign(t, m, old, current), sign(t, m, current, old)} {
		d := Decide(Input{Manifest: m, Envelope: EnvelopeBytes(envelope), Allowlist: a, Options: revoked})
		wantDecision(t, d, TierTrusted)
		if d.Determining.KeyID != "current" || !d.HasWarning(WarningRevokedKeySignature) || len(d.Warnings) != 1 || d.Warnings[0].KeyID != "old" {
			t.Errorf("determining %q, warnings %v", d.Determining.KeyID, d.Warnings)
		}
	}
	for _, envelope := range [][]byte{sign(t, m, old, stranger), sign(t, m, stranger, old)} {
		// A stranger's signature gives known by itself, so that is the tier: the same as with the revoked
		// signature removed, which whoever delivers the files can always do.
		d := Decide(Input{Manifest: m, Envelope: EnvelopeBytes(envelope), Allowlist: a, Options: revoked})
		wantDecision(t, d, TierKnown, ReasonKeyNotAllowlisted)
		if d.Determining.KeyID != "stranger" || !d.HasWarning(WarningRevokedKeySignature) {
			t.Errorf("determining %q, warnings %v", d.Determining.KeyID, d.Warnings)
		}
		// At a pinned origin neither signature is enough, and the nearer miss is named.
		d = Decide(Input{Manifest: m, Envelope: EnvelopeBytes(envelope), Allowlist: pinning, Origin: asserted(acme), Options: revoked})
		wantDecision(t, d, TierFailed, ReasonPinnedOriginKeyNotAllowlisted)
		if !d.HasWarning(WarningRevokedKeySignature) {
			t.Errorf("warnings %v", d.Warnings)
		}
	}
}

// TestDecideCapExpired: with the option set, a trusted manifest whose root valid_until is in the past, or cannot
// be read, is capped at known. The time is the Input's; the package reads no clock.
func TestDecideCapExpired(t *testing.T) {
	k := newKey(t, signature.EdDSA, "k")
	a := allow(t, Policy{}, k.entry())
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name     string
		temporal string
		now      time.Time
		on       bool
		tier     Tier
	}{
		{"no temporal block", "", now, true, TierTrusted},
		{"valid until a later day", "temporal:\n  valid_until: \"2027-01-01\"\n", now, true, TierTrusted},
		{"valid until today", "temporal:\n  valid_until: \"2026-12-23\"\n", now, true, TierTrusted},
		{"valid until yesterday", "temporal:\n  valid_until: \"2026-12-22\"\n", now, true, TierKnown},
		{"valid until yesterday, option off", "temporal:\n  valid_until: \"2026-12-22\"\n", now, false, TierTrusted},
		{"not a date", "temporal:\n  valid_until: \"soon\"\n", now, true, TierKnown},
		{"no time given", "temporal:\n  valid_until: \"2027-01-01\"\n", time.Time{}, true, TierKnown},
	}
	for _, tc := range cases {
		text := plain + tc.temporal
		model, _ := parseLenient(t, text)
		m := []byte(text)
		d := Decide(Input{Manifest: m, Envelope: EnvelopeBytes(sign(t, m, k)), Allowlist: a, Model: model, Now: tc.now,
			Options: Options{CapExpired: tc.on}})
		if tc.tier == TierKnown {
			wantDecision(t, d, TierKnown, ReasonManifestExpired)
		} else {
			wantDecision(t, d, TierTrusted)
		}
	}
}

// TestDecideIsAFunctionOfItsInput: the same input gives the same decision, and the input is not changed.
func TestDecideIsAFunctionOfItsInput(t *testing.T) {
	m := []byte(plain)
	ed := newKey(t, signature.EdDSA, "ed")
	pq := newKey(t, signature.MLDSA65Ed25519, "pq")
	envelope := sign(t, m, ed, pq)
	in := Input{Manifest: m, Envelope: EnvelopeBytes(envelope), Allowlist: allow(t, Policy{}, pq.entry("github.com/Acme")),
		Origin: asserted(acme), Model: parseManifest(t, plain)}
	manifestCopy, envelopeCopy := bytes.Clone(m), bytes.Clone(envelope)
	first, second := Decide(in), Decide(in)
	if !reflect.DeepEqual(first, second) {
		t.Errorf("two decisions on one input differ:\n%+v\n%+v", first, second)
	}
	if !bytes.Equal(m, manifestCopy) || !bytes.Equal(envelope, envelopeCopy) {
		t.Error("the input was changed")
	}
	if first.Determining != &first.Candidates[1] {
		t.Error("Determining does not point into the decision's own candidates")
	}
}

// TestReadEnvelope: the envelope is the file beside the manifest with ".sig" added. A missing file is no
// envelope; a file that cannot be read, and one that is too large, never give unsigned.
func TestReadEnvelope(t *testing.T) {
	dir := t.TempDir()
	k := newKey(t, signature.EdDSA, "k")
	m := []byte(plain)
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("knowledge.yaml", m)
	write("knowledge.yaml.sig", sign(t, m, k))
	write("empty.yaml.sig", nil)
	write("large.yaml.sig", bytes.Repeat([]byte(" "), signature.MaxEnvelopeSize+1))
	if err := os.Mkdir(filepath.Join(dir, "directory.yaml.sig"), 0o700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.sig")
	if err := os.WriteFile(outside, sign(t, m, k), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link.yaml.sig")); err != nil {
		t.Fatal(err)
	}
	root := openRoot(t, dir)
	a := allow(t, Policy{}, k.entry())
	cases := []struct {
		manifest string
		tier     Tier
		reason   Reason
	}{
		{"knowledge.yaml", TierTrusted, ""},
		{"missing.yaml", TierUnsigned, ""},
		{"empty.yaml", TierFailed, Reason(signature.ReasonEnvelopeNotJSON)},
		{"large.yaml", TierFailed, Reason(signature.ReasonEnvelopeTooLarge)},
		{"directory.yaml", TierFailed, ReasonEnvelopeUnreadable},
		{"link.yaml", TierFailed, ReasonEnvelopeUnreadable},
	}
	for _, tc := range cases {
		d := Decide(Input{Manifest: m, Envelope: ReadEnvelope(root, tc.manifest), Allowlist: a})
		if d.Tier != tc.tier || (tc.reason != "" && !d.HasReason(tc.reason)) {
			t.Errorf("%s: tier %s with reasons %v, want %s %s", tc.manifest, d.Tier, d.Reasons, tc.tier, tc.reason)
		}
	}
	if d := Decide(Input{Manifest: m, Envelope: ReadEnvelope(nil, "knowledge.yaml"), Allowlist: a}); d.Tier != TierFailed {
		t.Errorf("a nil root: tier %s", d.Tier)
	}
}

// TestDecideNeverPanics: odd inputs give a decision.
func TestDecideNeverPanics(t *testing.T) {
	k := newKey(t, signature.EdDSA, "k")
	inputs := []Input{
		{Envelope: EnvelopeBytes(nil)},
		{Envelope: NoEnvelope()},
		{Manifest: nil, Envelope: EnvelopeBytes(sign(t, nil, k))},
		{Envelope: EnvelopeBytes([]byte("{}")), Origin: Origin{Value: strings.Repeat("a/", 1<<12), Evidence: "?"}},
		{Envelope: EnvelopeBytes(bytes.Repeat([]byte("["), 1<<16))},
		{Envelope: NoEnvelope(), RetrievedFrom: "://", Options: Options{CapExpired: true, RevokedKeys: []RevokedKey{{}}}},
	}
	for i, in := range inputs {
		d := Decide(in)
		switch d.Tier {
		case TierTrusted, TierKnown, TierUnsigned, TierFailed:
		default:
			t.Errorf("input %d: tier %q", i, d.Tier)
		}
	}
	// An empty manifest signed by an allowlisted key is still a verified signature.
	d := Decide(Input{Envelope: EnvelopeBytes(sign(t, nil, k)), Allowlist: allow(t, Policy{}, k.entry())})
	wantDecision(t, d, TierTrusted)
}
