package trust

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/signature"
)

// TestParseAllowlistFormat: the file of RFC-0018 §9, with every member the format has, is read in full.
func TestParseAllowlistFormat(t *testing.T) {
	hybrid := newKey(t, signature.MLDSA65Ed25519, "acme-2027-pq")
	text := `# ~/.kcp/trusted-keys.yaml
version: 1
policy:
  require_quantum_safe: true
keys:
  - key_id: "acme-2026"
    algorithm: EdDSA
    public_key: "` + fixtureKey + `"
    source_url: "https://acme.example/.well-known/kcp-signing-key"
    added: "2026-06-11"
    method: jws
    scope:
      domains: ["acme.example", "github.com/Acme"]
  - key_id: acme-2027-pq
    algorithm: ML-DSA-65-Ed25519
    public_key: ` + hybrid.key.PublicKey() + `
    scope:
      domains: ["github.com/Acme"]
  - key_id: anywhere
    public_key: ` + newKey(t, signature.EdDSA, "anywhere").key.PublicKey() + `
`
	a, ds := ParseAllowlist([]byte(text))
	if !a.Valid() || len(codes(ds)) != 0 {
		t.Fatalf("diagnostics: %v", ds)
	}
	if !a.Policy().RequireQuantumSafe {
		t.Error("policy.require_quantum_safe was not read")
	}
	keys := a.Keys()
	if len(keys) != 3 {
		t.Fatalf("%d keys, want 3", len(keys))
	}
	first := keys[0]
	if first.KeyID != "acme-2026" || first.Algorithm != signature.EdDSA || first.PublicKey != fixtureKey ||
		!first.HasScope || !reflect.DeepEqual(first.Domains, []string{"acme.example", "github.com/Acme"}) ||
		first.SourceURL != "https://acme.example/.well-known/kcp-signing-key" || first.Added != "2026-06-11" ||
		!first.Usable() || first.QuantumSafe() || first.Line != 6 {
		t.Errorf("first key: %+v", first)
	}
	if second := keys[1]; second.Algorithm != signature.MLDSA65Ed25519 || !second.Usable() || !second.QuantumSafe() {
		t.Errorf("second key: %+v", second)
	}
	if third := keys[2]; third.HasScope || third.Algorithm != signature.EdDSA || !third.Usable() {
		t.Errorf("third key: %+v", third)
	}
	if !a.HasScopes() {
		t.Error("HasScopes is false")
	}
}

// TestParseAllowlistUpstreamFixtures: every allowlist file of the upstream serving fixtures is valid here, and
// only the one written to hold an unregistered algorithm gives a warning.
func TestParseAllowlistUpstreamFixtures(t *testing.T) {
	files, err := filepath.Glob("../conformance/upstream/fixtures/serving/*/" + AllowlistFileName)
	if err != nil || len(files) != 24 {
		t.Fatalf("%d allowlist files, want 24 (%v)", len(files), err)
	}
	for _, file := range files {
		name := filepath.Base(filepath.Dir(file))
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		a, ds := ParseAllowlist(data)
		if !a.Valid() {
			t.Errorf("%s: refused: %v", name, ds)
			continue
		}
		var want []diag.Code
		if name == "allowlist-algorithm-mismatch" {
			want = []diag.Code{CodeAllowlistAlgorithmUnregistered}
		}
		if got := codes(ds); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: diagnostics %v, want %v", name, got, want)
		}
		if len(a.Keys()) == 0 {
			t.Errorf("%s: no keys", name)
		}
	}
}

// TestAllowlistMissingIsADefinedState: a consumer with no allowlist file has the zero Allowlist. It is valid,
// holds nothing and gives no diagnostic.
func TestAllowlistMissingIsADefinedState(t *testing.T) {
	var zero Allowlist
	if !zero.Valid() || len(zero.Keys()) != 0 || zero.HasScopes() || zero.Policy().RequireQuantumSafe ||
		len(zero.Diagnostics()) != 0 || zero.InvalidCode() != "" {
		t.Errorf("the zero allowlist: %+v", zero)
	}
	a, ds := ReadAllowlist(openRoot(t, t.TempDir()), AllowlistFileName)
	if !a.Valid() || len(a.Keys()) != 0 || len(ds) != 0 {
		t.Errorf("a missing file: valid %v, keys %d, diagnostics %v", a.Valid(), len(a.Keys()), ds)
	}
	if pin, qs := a.pins("github.com/Acme"); pin != nil || qs != nil {
		t.Error("an empty allowlist pins an origin")
	}
	if a.match("k", signature.EdDSA, fixtureKey) != nil {
		t.Error("an empty allowlist matches a key")
	}
}

// TestAllowlistRefusals: each thing that makes the file unreadable as a trust root refuses it as a whole, with
// its code, and a refused allowlist holds no key and no policy.
func TestAllowlistRefusals(t *testing.T) {
	entry := "  - key_id: k\n    public_key: " + fixtureKey + "\n"
	var many strings.Builder
	many.WriteString("keys:\n")
	for i := 0; i <= MaxAllowlistKeys; i++ {
		fmt.Fprintf(&many, "  - {key_id: k%d, public_key: x}\n", i)
	}
	cases := []struct {
		name string
		text string
		want diag.Code
	}{
		{"empty file", "", diag.EmptyDocument},
		{"only a comment", "# nothing\n", diag.EmptyDocument},
		{"byte order mark", "\ufeffkeys: []\n", diag.BOMPresent},
		{"not UTF-8", "keys: [\xff]\n", diag.NotUTF8},
		{"not YAML", "keys: [unclosed\n", diag.InvalidYAML},
		{"two documents", "keys: []\n---\nkeys: []\n", diag.MultipleDocuments},
		{"YAML key twice", "keys: []\nkeys: []\n", diag.DuplicateKey},
		{"too large", "keys: []\n#" + strings.Repeat("x", MaxAllowlistSize), diag.TooLarge},
		{"top level is a list", "- key_id: k\n", CodeAllowlistNotMapping},
		{"top level is a scalar", "null\n", CodeAllowlistNotMapping},
		{"unknown top-level member", "keys: []\nrevoked_keys: []\n", CodeAllowlistUnknownMember},
		{"unknown entry member", "keys:\n" + entry + "    scopes: {domains: [github.com/Acme]}\n", CodeAllowlistUnknownMember},
		{"unknown scope member", "keys:\n" + entry + "    scope: {domain: [github.com/Acme]}\n", CodeAllowlistUnknownMember},
		{"version 2", "version: 2\nkeys: []\n", CodeAllowlistVersionUnsupported},
		{"version is a list", "version: [1]\nkeys: []\n", CodeAllowlistVersionUnsupported},
		{"keys is a mapping", "keys: {key_id: k}\n", CodeAllowlistKeysNotList},
		{"keys is a scalar", "keys: none\n", CodeAllowlistKeysNotList},
		{"too many keys", many.String(), CodeAllowlistTooManyKeys},
		{"entry is a scalar", "keys:\n  - just-a-key\n", CodeAllowlistEntryNotMapping},
		{"duplicate key id", "keys:\n" + entry + entry, CodeAllowlistDuplicateKeyID},
		{"duplicate key id, other key", "keys:\n" + entry + "  - key_id: k\n    public_key: MCowBQYDK2VwAyEAOrNgoqFTklCvyJ/rtqHxZ0zqhRHIWcxP2W+gHKTgO78=\n", CodeAllowlistDuplicateKeyID},
		{"scope is a list", "keys:\n" + entry + "    scope: [github.com/Acme]\n", CodeAllowlistScopeInvalid},
		{"scope has no value", "keys:\n" + entry + "    scope:\n", CodeAllowlistScopeInvalid},
		{"scope is text", "keys:\n" + entry + "    scope: github.com/Acme\n", CodeAllowlistScopeInvalid},
		{"domains is text", "keys:\n" + entry + "    scope: {domains: github.com/Acme}\n", CodeAllowlistScopeInvalid},
		{"domains has no value", "keys:\n" + entry + "    scope: {domains: }\n", CodeAllowlistScopeInvalid},
		{"a domain is empty", "keys:\n" + entry + "    scope: {domains: [\"\"]}\n", CodeAllowlistScopeInvalid},
		{"a domain is a list", "keys:\n" + entry + "    scope: {domains: [[a]]}\n", CodeAllowlistScopeInvalid},
		{"policy is a list", "policy: [require_quantum_safe]\nkeys: []\n", CodeAllowlistPolicyInvalid},
		{"require_quantum_safe is yes", "policy: {require_quantum_safe: yes}\n", CodeAllowlistRequireQuantumSafeNotBoolean},
		{"require_quantum_safe is quoted", "policy: {require_quantum_safe: \"true\"}\n", CodeAllowlistRequireQuantumSafeNotBoolean},
		{"require_quantum_safe is 1", "policy: {require_quantum_safe: 1}\n", CodeAllowlistRequireQuantumSafeNotBoolean},
		{"require_quantum_safe has no value", "policy:\n  require_quantum_safe:\n", CodeAllowlistRequireQuantumSafeNotBoolean},
		{"require_quantum_safe is a list", "policy: {require_quantum_safe: [true]}\n", CodeAllowlistRequireQuantumSafeNotBoolean},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, ds := ParseAllowlist([]byte(tc.text))
			if a.Valid() || a.InvalidCode() != tc.want {
				t.Fatalf("valid %v with code %q, want refused with %q (%v)", a.Valid(), a.InvalidCode(), tc.want, ds)
			}
			if !diag.HasErrors(ds) || !diag.Has(ds, tc.want) {
				t.Errorf("diagnostics %v do not hold the error %s", ds, tc.want)
			}
			if len(a.Keys()) != 0 || a.Policy() != (Policy{}) || a.HasScopes() {
				t.Errorf("a refused allowlist holds keys or a policy: %+v", a)
			}
			if tc.want == CodeAllowlistScopeInvalid && diag.Has(ds, CodeAllowlistScopeEmpty) {
				t.Errorf("a refused scope is also reported as empty: %v", ds)
			}
		})
	}
}

// TestAllowlistEntriesThatMatchNothing: an entry the specification says matches nothing is reported with a
// warning, stays out of every match, and still pins the origins of its scope (SPEC.md §16.2a, RFC-0033 §8).
func TestAllowlistEntriesThatMatchNothing(t *testing.T) {
	hybrid := newKey(t, signature.MLDSA65Ed25519, "pq").key.PublicKey()
	scope := "\n    scope: {domains: [github.com/Acme]}\n"
	cases := []struct {
		name  string
		entry string
		want  diag.Code
		// keyID, algorithm and publicKey are what a signature would carry to match the entry if it could.
		keyID, algorithm, publicKey string
	}{
		{"no key_id", "public_key: " + fixtureKey, CodeAllowlistEntryIncomplete, "", signature.EdDSA, fixtureKey},
		{"empty key_id", "key_id: \"\"\n    public_key: " + fixtureKey, CodeAllowlistEntryIncomplete, "", signature.EdDSA, fixtureKey},
		{"key_id is a mapping", "key_id: {a: b}\n    public_key: " + fixtureKey, CodeAllowlistEntryIncomplete, "", signature.EdDSA, fixtureKey},
		{"no public_key", "key_id: k", CodeAllowlistEntryIncomplete, "k", signature.EdDSA, ""},
		{"public_key is a list", "key_id: k\n    public_key: [" + fixtureKey + "]", CodeAllowlistEntryIncomplete, "k", signature.EdDSA, fixtureKey},
		{"unregistered algorithm", "key_id: k\n    algorithm: RSA-PSS\n    public_key: " + fixtureKey, CodeAllowlistAlgorithmUnregistered, "k", "RSA-PSS", fixtureKey},
		{"algorithm in lower case", "key_id: k\n    algorithm: eddsa\n    public_key: " + fixtureKey, CodeAllowlistAlgorithmUnregistered, "k", "eddsa", fixtureKey},
		{"algorithm is a list", "key_id: k\n    algorithm: [EdDSA]\n    public_key: " + fixtureKey, CodeAllowlistAlgorithmUnregistered, "k", signature.EdDSA, fixtureKey},
		{"key not canonical base64", "key_id: k\n    public_key: " + strings.TrimRight(fixtureKey, "="), CodeAllowlistPublicKeyEncoding, "k", signature.EdDSA, strings.TrimRight(fixtureKey, "=")},
		{"hybrid key with no algorithm", "key_id: k\n    public_key: " + hybrid, CodeAllowlistPublicKeyEncoding, "k", signature.EdDSA, hybrid},
		{"EdDSA key labelled hybrid", "key_id: k\n    algorithm: ML-DSA-65-Ed25519\n    public_key: " + fixtureKey, CodeAllowlistPublicKeyEncoding, "k", signature.MLDSA65Ed25519, fixtureKey},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, ds := ParseAllowlist([]byte("keys:\n  - " + tc.entry + scope))
			if !a.Valid() {
				t.Fatalf("refused: %v", ds)
			}
			if got := codes(ds); !reflect.DeepEqual(got, []diag.Code{tc.want}) {
				t.Errorf("diagnostics %v, want %s", got, tc.want)
			}
			keys := a.Keys()
			if len(keys) != 1 || keys[0].Usable() {
				t.Fatalf("keys: %+v", keys)
			}
			if a.match(tc.keyID, tc.algorithm, tc.publicKey) != nil {
				t.Error("the entry matches a signature")
			}
			if pin, _ := a.pins("github.com/Acme/lib"); pin == nil {
				t.Error("the entry's scope does not pin")
			}
		})
	}
}

// TestAllowlistQuantumSafePinNeedsNoUsableKey: the quantum-safe pin comes from the entry's algorithm and scope,
// not from its key (SPEC.md §16.2b). An entry that names the hybrid algorithm with a key that is not one still
// pins quantum-safely; a hybrid key written without algorithm is an EdDSA entry and pins only ordinarily.
func TestAllowlistQuantumSafePinNeedsNoUsableKey(t *testing.T) {
	hybrid := newKey(t, signature.MLDSA65Ed25519, "pq").key.PublicKey()
	scope := "\n    scope: {domains: [github.com/Acme]}\n"
	labelled := parseAllow(t, "keys:\n  - key_id: k\n    algorithm: ML-DSA-65-Ed25519\n    public_key: "+fixtureKey+scope)
	if pin, qs := labelled.pins("github.com/Acme"); pin == nil || qs == nil {
		t.Errorf("an entry that names the hybrid algorithm: pin %v, quantum-safe pin %v", pin, qs)
	}
	unlabelled := parseAllow(t, "keys:\n  - key_id: k\n    public_key: "+hybrid+scope)
	if pin, qs := unlabelled.pins("github.com/Acme"); pin == nil || qs != nil {
		t.Errorf("a hybrid key with no algorithm: pin %v, quantum-safe pin %v", pin, qs)
	}
}

// TestAllowlistAlgorithmDefaultsToEdDSA: an entry without algorithm, or with a null one, is an EdDSA entry
// (SPEC.md §16.2a).
func TestAllowlistAlgorithmDefaultsToEdDSA(t *testing.T) {
	for _, line := range []string{"", "    algorithm:\n", "    algorithm: ~\n"} {
		a := parseAllow(t, "keys:\n  - key_id: k\n    public_key: "+fixtureKey+"\n"+line)
		if k := a.Keys()[0]; k.Algorithm != signature.EdDSA || !k.Usable() {
			t.Errorf("with %q: %+v", line, k)
		}
		if a.match("k", signature.EdDSA, fixtureKey) == nil {
			t.Errorf("with %q: the entry does not match an EdDSA signature", line)
		}
	}
}

// TestAllowlistTextFromAnyScalar: a text member takes the source text of the scalar, so a key id that looks like
// a number is the key id a signature carries as a JSON string (rule R2 of the findings).
func TestAllowlistTextFromAnyScalar(t *testing.T) {
	a := parseAllow(t, "keys:\n  - key_id: 2026\n    public_key: "+fixtureKey+"\n  - key_id: true\n    public_key: "+
		newKey(t, signature.EdDSA, "x").key.PublicKey()+"\n")
	if a.match("2026", signature.EdDSA, fixtureKey) == nil {
		t.Error("key_id: 2026 does not match the key id \"2026\"")
	}
	if got := a.Keys()[1].KeyID; got != "true" {
		t.Errorf("key_id: true is %q", got)
	}
}

// TestAllowlistMatchIsOnThreeFields: an entry matches only a signature equal to it in key id, algorithm and
// public key together (SPEC.md §16.2a, C24).
func TestAllowlistMatchIsOnThreeFields(t *testing.T) {
	other := newKey(t, signature.EdDSA, "other").key.PublicKey()
	a := parseAllow(t, "keys:\n  - key_id: k\n    public_key: "+fixtureKey+"\n")
	cases := []struct {
		name                        string
		keyID, algorithm, publicKey string
		want                        bool
	}{
		{"all equal", "k", signature.EdDSA, fixtureKey, true},
		{"other key id", "K", signature.EdDSA, fixtureKey, false},
		{"key id with a space", "k ", signature.EdDSA, fixtureKey, false},
		{"other algorithm", "k", signature.MLDSA65Ed25519, fixtureKey, false},
		{"algorithm in lower case", "k", "eddsa", fixtureKey, false},
		{"other public key", "k", signature.EdDSA, other, false},
		{"empty key id", "", signature.EdDSA, fixtureKey, false},
	}
	for _, tc := range cases {
		if got := a.match(tc.keyID, tc.algorithm, tc.publicKey) != nil; got != tc.want {
			t.Errorf("%s: match %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestAllowlistSharedComponentKey: two entries that hold the same component key are reported, and both stay
// usable: the specification asks for a warning and leaves refusal open (RFC-0033 §5.3).
func TestAllowlistSharedComponentKey(t *testing.T) {
	hybrid := newKey(t, signature.MLDSA65Ed25519, "pq")
	inside := ed25519Component(t, hybrid.key.PublicKey())
	other := newKey(t, signature.EdDSA, "other").key.PublicKey()
	cases := []struct {
		name string
		keys []Key
		want bool
	}{
		{"hybrid and its Ed25519 component as an EdDSA key", []Key{hybrid.entry(), {KeyID: "ed", PublicKey: inside}}, true},
		{"the same EdDSA key under two ids", []Key{{KeyID: "a", PublicKey: other}, {KeyID: "b", PublicKey: other}}, true},
		{"the same hybrid key under two ids", []Key{hybrid.entry(), {KeyID: "pq2", Algorithm: signature.MLDSA65Ed25519, PublicKey: hybrid.key.PublicKey()}}, true},
		{"independent keys", []Key{hybrid.entry(), {KeyID: "ed", PublicKey: other}, {KeyID: "fx", PublicKey: fixtureKey}}, false},
	}
	for _, tc := range cases {
		a, ds := NewAllowlist(tc.keys, Policy{})
		if !a.Valid() {
			t.Errorf("%s: refused: %v", tc.name, ds)
			continue
		}
		if got := diag.Has(ds, CodeAllowlistSharedComponentKey); got != tc.want {
			t.Errorf("%s: warning %v, want %v", tc.name, got, tc.want)
		}
		for _, k := range a.Keys() {
			if !k.Usable() {
				t.Errorf("%s: the entry %q is not usable", tc.name, k.KeyID)
			}
		}
	}
}

// TestComponentKeysAgreeWithSignaturePackage: the linear check of this package gives the answer of
// signature.SharesComponentKey for every pair of a set of keys.
func TestComponentKeysAgreeWithSignaturePackage(t *testing.T) {
	type key struct{ algorithm, publicKey string }
	h1 := newKey(t, signature.MLDSA65Ed25519, "h1").key.PublicKey()
	h2 := newKey(t, signature.MLDSA65Ed25519, "h2").key.PublicKey()
	keys := []key{
		{signature.MLDSA65Ed25519, h1}, {signature.MLDSA65Ed25519, h2},
		{signature.EdDSA, ed25519Component(t, h1)}, {signature.EdDSA, ed25519Component(t, h2)},
		{signature.EdDSA, fixtureKey}, {signature.EdDSA, h1}, {signature.MLDSA65Ed25519, fixtureKey},
		{"RSA-PSS", fixtureKey}, {signature.EdDSA, "not base64"}, {signature.EdDSA, ""},
	}
	shares := func(a, b []string) bool {
		for _, x := range a {
			for _, y := range b {
				if x == y {
					return true
				}
			}
		}
		return false
	}
	for i, a := range keys {
		for j, b := range keys {
			want := signature.SharesComponentKey(a.algorithm, a.publicKey, b.algorithm, b.publicKey)
			got := shares(componentIndexKeys(a.algorithm, a.publicKey), componentIndexKeys(b.algorithm, b.publicKey))
			if got != want {
				t.Errorf("keys %d and %d: %v, and signature.SharesComponentKey says %v", i, j, got, want)
			}
		}
	}
}

// TestAllowlistScopeWithoutDomains: a scope that is written and names no origin covers nothing. The entry has
// standing nowhere and pins nothing; it is not read as an entry without a scope.
func TestAllowlistScopeWithoutDomains(t *testing.T) {
	for _, scope := range []string{"scope: {}", "scope: {domains: []}"} {
		a, ds := ParseAllowlist([]byte("keys:\n  - key_id: k\n    public_key: " + fixtureKey + "\n    " + scope + "\n"))
		if !a.Valid() || !diag.Has(ds, CodeAllowlistScopeEmpty) {
			t.Fatalf("%s: valid %v, diagnostics %v", scope, a.Valid(), ds)
		}
		k := a.Keys()[0]
		if !k.HasScope || k.Covers("github.com/Acme") || k.Covers("") {
			t.Errorf("%s: %+v covers an origin", scope, k)
		}
		if pin, _ := a.pins("github.com/Acme"); pin != nil || a.HasScopes() {
			t.Errorf("%s: pins an origin", scope)
		}
	}
}

// TestAllowlistScopeNotNormalized: a scope domain in a form no derived origin has is reported. It is compared
// exactly all the same.
func TestAllowlistScopeNotNormalized(t *testing.T) {
	cases := map[string]bool{
		"github.com/Acme":               true,
		"acme.example":                  true,
		"git.acme.example:8443/team":    true,
		"github.com/Acme/lib.v2":        true,
		"https://github.com/Acme":       false,
		"git@github.com/Acme":           false,
		"GitHub.com/Acme":               false,
		"github.com/Acme/":              false,
		"github.com/Acme/lib.git":       false,
		"github.com/Acme/lib.GIT":       false,
		"github.com/ Acme":              false,
		"github.com/Acme\n":             false,
		"github.com/acme/UPPER-is-fine": true,
		"github.com:443/Acme":           false,
		"github.com./Acme":              false,
		"github.com/Acme/../Other":      false,
		"github.com/Acme?ref=main":      false,
	}
	for domain, normalized := range cases {
		a, ds := NewAllowlist([]Key{{KeyID: "k", PublicKey: fixtureKey, Domains: []string{domain}}}, Policy{})
		if a.Valid() != normalized {
			t.Errorf("%q: valid %v, want %v: %v", domain, a.Valid(), normalized, ds)
		}
		if got := !diag.Has(ds, CodeAllowlistScopeNotNormalized); got != normalized {
			t.Errorf("%q: normalized %v, want %v", domain, got, normalized)
		}
	}
}

// TestAllowlistPolicy: require_quantum_safe is a YAML 1.2 boolean, false when absent, and any other member of
// policy is ignored with a warning (SPEC.md §16.2b).
func TestAllowlistPolicy(t *testing.T) {
	cases := []struct {
		text    string
		want    bool
		warning bool
	}{
		{"keys: []\n", false, false},
		{"policy:\nkeys: []\n", false, false},
		{"policy: {}\n", false, false},
		{"policy: {require_quantum_safe: false}\n", false, false},
		{"policy: {require_quantum_safe: true}\n", true, false},
		{"policy: {require_quantum_safe: True}\n", true, false},
		{"policy: {require_quantum_safe: true, require_signature: any}\n", true, true},
		{"policy: {future: [1, 2]}\n", false, true},
	}
	for _, tc := range cases {
		a, ds := ParseAllowlist([]byte(tc.text))
		if !a.Valid() || a.Policy().RequireQuantumSafe != tc.want {
			t.Errorf("%q: valid %v, require_quantum_safe %v, want %v", tc.text, a.Valid(), a.Policy().RequireQuantumSafe, tc.want)
		}
		if got := diag.Has(ds, CodeAllowlistPolicyUnknownMember); got != tc.warning {
			t.Errorf("%q: warning %v, want %v", tc.text, got, tc.warning)
		}
	}
}

// TestAllowlistUnscopedEntryIsNoted: an entry with no scope is a grant for every origin, and is noted as such
// (finding T5). The note is not a warning: every upstream fixture has such an entry.
func TestAllowlistUnscopedEntryIsNoted(t *testing.T) {
	_, ds := ParseAllowlist([]byte("keys:\n  - key_id: k\n    public_key: " + fixtureKey + "\n"))
	if len(ds) != 1 || ds[0].Code != CodeAllowlistEntryUnscoped || ds[0].Severity != diag.SeverityInfo {
		t.Errorf("diagnostics: %v", ds)
	}
	_, ds = ParseAllowlist([]byte("keys:\n  - key_id: k\n    public_key: " + fixtureKey + "\n    scope: {domains: [a.example]}\n"))
	if len(ds) != 0 {
		t.Errorf("diagnostics for a scoped entry: %v", ds)
	}
}

// TestAllowlistNotesAreNotChecked: source_url, added and method never affect an entry. A note of the wrong type
// is reported and left out.
func TestAllowlistNotesAreNotChecked(t *testing.T) {
	a, ds := ParseAllowlist([]byte("keys:\n  - key_id: k\n    public_key: " + fixtureKey +
		"\n    source_url: [a, b]\n    added: {year: 2026}\n    method: [anything]\n    scope: {domains: [a.example]}\n"))
	if !a.Valid() || !a.Keys()[0].Usable() {
		t.Fatalf("diagnostics: %v", ds)
	}
	if got := codes(ds); !reflect.DeepEqual(got, []diag.Code{diag.WrongType, diag.WrongType}) {
		t.Errorf("diagnostics %v, want two wrong_type warnings", got)
	}
}

// TestScopeCovers: scope matching is exact for each path segment (SPEC.md §16.2).
func TestScopeCovers(t *testing.T) {
	cases := []struct {
		domain, origin string
		want           bool
	}{
		{"github.com/Acme", "github.com/Acme", true},
		{"github.com/Acme", "github.com/Acme/lib", true},
		{"github.com/Acme", "github.com/Acme/lib/sub", true},
		{"github.com/Acme", "github.com/AcmeEvil", false},
		{"github.com/Acme", "github.com/AcmeEvil/lib", false},
		{"github.com/Acme", "github.com/acme", false},
		{"github.com/Acme", "github.com", false},
		{"github.com/Acme", "evil.example/github.com/Acme", false},
		{"github.com/Acme/lib", "github.com/Acme", false},
		{"acme.example", "acme.example", true},
		{"acme.example", "acme.example/docs", true},
		{"acme.example", "acme.example.evil.example", false},
		{"acme.example", "sub.acme.example", false},
		{"github.com/Acme/", "github.com/Acme/lib", false},
		{"", "github.com/Acme", false},
		{"", "/x", false},
		{"github.com/Acme", "", false},
		{"unknown", "unknown", true},
	}
	for _, tc := range cases {
		if got := ScopeCovers(tc.domain, tc.origin); got != tc.want {
			t.Errorf("ScopeCovers(%q, %q) = %v, want %v", tc.domain, tc.origin, got, tc.want)
		}
	}
}

// TestNewAllowlist: keys given in code go through the checks of a file.
func TestNewAllowlist(t *testing.T) {
	a, ds := NewAllowlist([]Key{{KeyID: "k", PublicKey: fixtureKey, Domains: []string{"github.com/Acme"}}}, Policy{RequireQuantumSafe: true})
	if !a.Valid() || len(codes(ds)) != 0 {
		t.Fatalf("diagnostics: %v", ds)
	}
	if k := a.Keys()[0]; !k.HasScope || k.Algorithm != signature.EdDSA || !k.Usable() || !a.Policy().RequireQuantumSafe {
		t.Errorf("key %+v, policy %+v", k, a.Policy())
	}
	for name, keys := range map[string][]Key{
		"duplicate key id": {{KeyID: "k", PublicKey: fixtureKey}, {KeyID: "k", PublicKey: fixtureKey}},
		"empty domain":     {{KeyID: "k", PublicKey: fixtureKey, Domains: []string{""}}},
		"too many keys":    make([]Key, MaxAllowlistKeys+1),
	} {
		if a, _ := NewAllowlist(keys, Policy{RequireQuantumSafe: true}); a.Valid() || len(a.Keys()) != 0 || a.Policy().RequireQuantumSafe {
			t.Errorf("%s: not refused", name)
		}
	}
}

// TestAllowlistKeysIsACopy: what Keys returns can be changed without changing the allowlist.
func TestAllowlistKeysIsACopy(t *testing.T) {
	a := allow(t, Policy{}, Key{KeyID: "k", PublicKey: fixtureKey, Domains: []string{"github.com/Acme"}})
	keys := a.Keys()
	keys[0].KeyID, keys[0].Domains[0] = "changed", "evil.example"
	if k := a.Keys()[0]; k.KeyID != "k" || k.Domains[0] != "github.com/Acme" {
		t.Errorf("the allowlist changed: %+v", k)
	}
	if pin, _ := a.pins("evil.example"); pin != nil {
		t.Error("the allowlist pins the changed domain")
	}
}

// TestReadAllowlist: the file is read through the root with a size limit, and a file that exists and cannot be
// read as an allowlist refuses it.
func TestReadAllowlist(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("good.yaml", "keys:\n  - key_id: k\n    public_key: "+fixtureKey+"\n")
	write("large.yaml", "keys: []\n#"+strings.Repeat("x", MaxAllowlistSize))
	if err := os.Mkdir(filepath.Join(dir, "directory.yaml"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/hosts", filepath.Join(dir, "outside.yaml")); err != nil {
		t.Fatal(err)
	}
	root := openRoot(t, dir)
	if a, _ := ReadAllowlist(root, "good.yaml"); !a.Valid() || len(a.Keys()) != 1 {
		t.Errorf("good.yaml: valid %v, %d keys", a.Valid(), len(a.Keys()))
	}
	for name, want := range map[string]diag.Code{
		"large.yaml":     diag.TooLarge,
		"directory.yaml": CodeAllowlistUnreadable,
		"outside.yaml":   CodeAllowlistUnreadable,
	} {
		if a, _ := ReadAllowlist(root, name); a.Valid() || a.InvalidCode() != want {
			t.Errorf("%s: valid %v with code %q, want %q", name, a.Valid(), a.InvalidCode(), want)
		}
	}
	if a, _ := ReadAllowlist(nil, "good.yaml"); a.Valid() {
		t.Error("a nil root gives a valid allowlist")
	}
}
