package trust

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/signature"
)

// wantOrderConfigurations is the number of random configurations the order property is checked on. The generator
// has a fixed seed, so the run is the same every time.
const wantOrderConfigurations = 600

// orderKey is one key of the pool the property test draws its signatures from.
type orderKey struct {
	key      testKey
	scope    []string // the scope of its allowlist entry; nil for no scope
	listable bool     // false for a key that is never on the allowlist
}

// summary is what must be the same for every order of the same signatures.
type summary struct {
	Tier              Tier
	Reasons           string
	Determining       string
	Status            SignatureStatus
	RequireUnitHashes bool
	Pinned            bool
	QuantumSafePinned bool
	PinnedBy          string
	Warnings          string
}

func summarise(d Decision) summary {
	s := summary{Tier: d.Tier, Reasons: fmt.Sprint(d.Reasons), Status: d.SignatureStatus,
		RequireUnitHashes: d.RequireUnitHashes, Pinned: d.Pinned, QuantumSafePinned: d.QuantumSafePinned,
		PinnedBy: d.PinnedBy + "|" + d.QuantumSafePinnedBy}
	if d.Determining != nil {
		s.Determining = d.Determining.KeyID + "|" + d.Determining.Algorithm + "|" + d.Determining.PublicKey
	}
	// Warnings about single signatures follow the envelope, so they are compared as a set.
	warnings := make([]string, len(d.Warnings))
	for i, w := range d.Warnings {
		warnings[i] = w.Code + ":" + w.KeyID
	}
	sort.Strings(warnings)
	s.Warnings = strings.Join(warnings, ",")
	return s
}

// resultOf is the verification result of an envelope that holds the candidates in the given order, all verified,
// followed by the unchecked ones.
func resultOf(verified, unchecked []signature.Candidate) signature.Result {
	r := signature.Result{Verified: true}
	for _, c := range verified {
		c.Position, c.Status = len(r.Candidates), signature.StatusVerified
		r.Candidates = append(r.Candidates, c)
	}
	for _, c := range unchecked {
		c.Position, c.Status, c.Reason = len(r.Candidates), signature.StatusUnsupported, signature.ReasonAlgorithmUnimplemented
		r.Candidates = append(r.Candidates, c)
	}
	return r
}

// permutations calls visit with every order of the indexes 0 to n-1.
func permutations(n int, visit func([]int)) {
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	var walk func(int)
	walk = func(k int) {
		if k == n {
			visit(order)
			return
		}
		for i := k; i < n; i++ {
			order[k], order[i] = order[i], order[k]
			walk(k + 1)
			order[k], order[i] = order[i], order[k]
		}
	}
	walk(0)
}

// TestDecideDoesNotDependOnSignatureOrder is the property behind rule 8 of Decide. For random allowlists,
// origins, settings and sets of verified signatures:
//
//   - every order of the signatures gives the same tier, reasons, determining key, status and warnings;
//   - the tier is the highest tier that one of the signatures gives by itself, with that signature's reasons;
//   - removing a signature never raises the tier, so adding one never lowers it, and adding one never adds the
//     duty to check unit hashes;
//   - an entry that was not checked, copying an allowlisted key, changes nothing but a warning;
//   - the order of the entries of the allowlist changes nothing but the name of the pinning entry.
//
// The signature check is replaced by its result, so that any order can be given, also one that a real envelope
// cannot have because its top level must be EdDSA.
func TestDecideDoesNotDependOnSignatureOrder(t *testing.T) {
	const origin = "github.com/Acme/lib"
	pool := []orderKey{
		{newKey(t, signature.EdDSA, "ed-in-scope"), []string{"github.com/Acme"}, true},
		{newKey(t, signature.MLDSA65Ed25519, "pq-in-scope"), []string{"github.com/Acme"}, true},
		{newKey(t, signature.EdDSA, "ed-out-of-scope"), []string{"github.com/Other"}, true},
		{newKey(t, signature.MLDSA65Ed25519, "pq-out-of-scope"), []string{"github.com/Other"}, true},
		{newKey(t, signature.EdDSA, "ed-anywhere"), nil, true},
		{newKey(t, signature.EdDSA, "ed-anywhere-2"), nil, true},
		{newKey(t, signature.MLDSA65Ed25519, "pq-anywhere"), nil, true},
		{newKey(t, signature.EdDSA, "ed-stranger"), nil, false},
		{newKey(t, signature.MLDSA65Ed25519, "pq-stranger"), nil, false},
		{newKey(t, signature.EdDSA, "ed-revoked"), nil, true},
	}
	candidateOf := func(k orderKey) signature.Candidate {
		row, _ := signature.Lookup(k.key.key.Algorithm())
		return signature.Candidate{KeyID: k.key.id, Algorithm: k.key.key.Algorithm(), PublicKey: k.key.key.PublicKey(),
			Registered: true, Implemented: true, QuantumSafe: row.QuantumSafe}
	}
	served := plain + "serving:\n  manifest: [\"https://docs.acme.example/knowledge.yaml\"]\n"
	servedModel := parseManifest(t, served)
	// The same manifest, no longer valid on the day of the test.
	lapsed := served + "temporal:\n  valid_until: \"2026-01-01\"\n"
	lapsedModel := parseManifest(t, lapsed)
	origins := []Origin{
		{},
		{Value: origin, Evidence: EvidenceAsserted},
		{Value: origin, Evidence: EvidenceFetched},
		{Value: origin, Evidence: EvidenceFetched, Corroborated: true},
		{Value: origin, Evidence: EvidenceDerived},
		{Value: "github.com/Elsewhere/lib", Evidence: EvidenceAsserted},
	}

	rng := rand.New(rand.NewPCG(0x6b6370, 0x7472757374))
	seen := map[Tier]int{}
	orders, reordered := 0, 0
	for n := 0; n < wantOrderConfigurations; n++ {
		// The consumer's side.
		var entries []Key
		for _, k := range pool {
			if k.listable && rng.IntN(3) > 0 {
				entries = append(entries, k.key.entry(k.scope...))
			}
		}
		rng.Shuffle(len(entries), func(i, j int) { entries[i], entries[j] = entries[j], entries[i] })
		in := Input{
			Manifest:  []byte(served),
			Envelope:  EnvelopeBytes([]byte("{}")),
			Allowlist: allow(t, Policy{RequireQuantumSafe: rng.IntN(4) == 0}, entries...),
			Origin:    origins[rng.IntN(len(origins))],
			Model:     servedModel,
			Now:       time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC),
			Options:   Options{AllowDerivedOrigin: rng.IntN(3) == 0, CapExpired: rng.IntN(2) == 0},
		}
		if rng.IntN(3) == 0 {
			in.Manifest, in.Model = []byte(lapsed), lapsedModel
		}
		// A key is revoked by its id, by the key itself or by both.
		switch k := pool[rng.IntN(len(pool))].key; rng.IntN(6) {
		case 0, 1:
			in.Options.RevokedKeys = []RevokedKey{{KeyID: "ed-revoked"}}
		case 2:
			in.Options.RevokedKeys = []RevokedKey{{KeyID: k.id}}
		case 3:
			in.Options.RevokedKeys = []RevokedKey{{PublicKey: k.key.PublicKey()}}
		case 4:
			in.Options.RevokedKeys = []RevokedKey{{KeyID: k.id, PublicKey: k.key.PublicKey()}, {KeyID: "ed-revoked"}}
		}
		switch rng.IntN(4) {
		case 0:
			in.RetrievedFrom = "https://docs.acme.example/knowledge.yaml"
		case 1:
			in.RetrievedFrom = "https://mirror.example/knowledge.yaml"
		default:
			if in.Origin.Evidence == EvidenceFetched && !in.Origin.Corroborated {
				// A fetched manifest with a serving list and no retrieval URL is refused before any signature.
				in.RetrievedFrom = "https://docs.acme.example/knowledge.yaml"
			}
		}

		// The signatures: one to five keys of the pool, and sometimes an entry that was not checked and that
		// copies the key id and the key of a pool key.
		picked := rng.Perm(len(pool))[:1+rng.IntN(5)]
		verified := make([]signature.Candidate, len(picked))
		for i, p := range picked {
			verified[i] = candidateOf(pool[p])
		}
		// Sometimes a signature that shares something with another one, so that the choice among equals is
		// reached: the same signature twice, the key id of one key with the key of another, or no key id.
		if len(verified) < 5 {
			extra := candidateOf(pool[rng.IntN(len(pool))])
			switch rng.IntN(8) {
			case 0:
				verified = append(verified, verified[rng.IntN(len(verified))])
			case 1:
				extra.KeyID = verified[rng.IntN(len(verified))].KeyID
				verified = append(verified, extra)
			case 2:
				extra.KeyID = ""
				verified = append(verified, extra)
			}
		}
		var unchecked []signature.Candidate
		if rng.IntN(3) == 0 {
			unchecked = append(unchecked, candidateOf(pool[rng.IntN(len(pool))]))
		}
		run := func(candidates, unchecked []signature.Candidate) Decision {
			return decide(in, func([]byte, []byte) signature.Result { return resultOf(candidates, unchecked) })
		}
		describe := func() string {
			ids := make([]string, len(verified))
			for i, c := range verified {
				ids[i] = c.KeyID
			}
			return fmt.Sprintf("configuration %d: signatures %v, %d allowlist entries, origin %+v, options %+v, retrieved from %q",
				n, ids, len(entries), in.Origin, in.Options, in.RetrievedFrom)
		}

		base := run(verified, unchecked)
		want := summarise(base)
		seen[base.Tier]++

		// Every order gives the same decision.
		permutations(len(verified), func(order []int) {
			shuffled := make([]signature.Candidate, len(order))
			for i, o := range order {
				shuffled[i] = verified[o]
			}
			orders++
			if got := summarise(run(shuffled, unchecked)); got != want {
				reordered++
				if reordered <= 5 {
					t.Errorf("%s\n  order %v gives %+v\n  want     %+v", describe(), order, got, want)
				}
			}
		})

		// The order of the allowlist decides nothing either. It names the pinning entry, and no more.
		reversed := make([]Key, len(entries))
		for i, e := range entries {
			reversed[len(entries)-1-i] = e
		}
		other := in
		other.Allowlist = allow(t, in.Allowlist.Policy(), reversed...)
		got := summarise(decide(other, func([]byte, []byte) signature.Result { return resultOf(verified, unchecked) }))
		if got.PinnedBy = want.PinnedBy; got != want {
			t.Errorf("%s\n  the allowlist in reverse order gives %+v\n  want %+v", describe(), got, want)
		}

		// An entry that was not checked changes nothing but its warning.
		if len(unchecked) > 0 {
			bare := run(verified, nil)
			if bare.Tier != base.Tier || !reflect.DeepEqual(bare.Reasons, base.Reasons) || summarise(bare).Determining != want.Determining {
				t.Errorf("%s\n  the unchecked entry %q changed the decision from %+v to %+v", describe(), unchecked[0].KeyID, summarise(bare), want)
			}
			if last := base.Candidates[len(base.Candidates)-1]; last.Standing || last.Determining || !base.HasWarning(WarningCandidateUnsupported) {
				t.Errorf("%s\n  the unchecked entry: %+v", describe(), last)
			}
		}

		// The tier is the best of what each signature gives by itself.
		best := -1
		matched := false
		for _, c := range verified {
			alone := run([]signature.Candidate{c}, nil)
			if tierRank(alone.Tier) > best {
				best = tierRank(alone.Tier)
			}
			if alone.Tier == base.Tier && reflect.DeepEqual(alone.Reasons, base.Reasons) &&
				(base.Determining == nil || summarise(alone).Determining == want.Determining) {
				matched = true
			}
		}
		if tierRank(base.Tier) != best || !matched {
			t.Errorf("%s\n  tier %s with %v is not the best single signature (best rank %d, matched %v)", describe(), base.Tier, base.Reasons, best, matched)
		}

		// Removing a signature never raises the tier.
		for skip := 0; len(verified) > 1 && skip < len(verified); skip++ {
			fewer := append(append([]signature.Candidate(nil), verified[:skip]...), verified[skip+1:]...)
			without := run(fewer, unchecked)
			if tierRank(without.Tier) > tierRank(base.Tier) {
				t.Errorf("%s\n  without %q the tier rises from %s to %s", describe(), verified[skip].KeyID, base.Tier, without.Tier)
			}
			// Nor does it lift an obligation: a signature more never adds the duty to check unit hashes.
			if without.Tier == TierTrusted && !without.RequireUnitHashes && base.RequireUnitHashes {
				t.Errorf("%s\n  with %q unit hashes are required, and without it they are not", describe(), verified[skip].KeyID)
			}
		}
	}
	if reordered > 0 {
		t.Errorf("%d of %d orders gave another decision", reordered, orders)
	}
	// The property says nothing if the generator reaches one tier only.
	for _, tier := range []Tier{TierTrusted, TierKnown, TierFailed} {
		if seen[tier] < wantOrderConfigurations/20 {
			t.Errorf("only %d of %d configurations gave %s", seen[tier], wantOrderConfigurations, tier)
		}
	}
	t.Logf("%d configurations, %d orders: trusted %d, known %d, failed %d", wantOrderConfigurations, orders,
		seen[TierTrusted], seen[TierKnown], seen[TierFailed])
}

// TestPreferredIsAStrictOrder: the comparison that chooses the determining candidate never prefers a candidate
// to itself, never prefers each of two to the other, and ties only for the same key under the same id. That is
// what makes the choice independent of the order in which candidates are compared.
func TestPreferredIsAStrictOrder(t *testing.T) {
	var candidates []Candidate
	var outcomes []outcome
	for _, standing := range []int{0, 1, 2, 3} {
		for _, quantumSafe := range []bool{false, true} {
			for _, viaScope := range []bool{false, true} {
				for _, id := range []string{"a", "b", "", "a/other-algorithm", "a/other-key"} {
					// Two candidates may share a key id and differ in the algorithm or in the key.
					id, variant, _ := strings.Cut(id, "/")
					algorithm, key := signature.EdDSA, "key-"+id
					switch variant {
					case "other-algorithm":
						algorithm = signature.MLDSA65Ed25519
					case "other-key":
						key = "another-key"
					}
					c := Candidate{KeyID: id, Algorithm: algorithm, PublicKey: key, QuantumSafe: quantumSafe,
						Standing: standing == 0, OutOfScope: standing == 1, Revoked: standing == 3, ViaScope: standing == 0 && viaScope}
					for _, o := range []outcome{
						{tier: TierTrusted}, {tier: TierKnown, reasons: []Reason{ReasonOriginEvidenceDerived}},
						{tier: TierKnown, reasons: []Reason{ReasonOriginEvidenceDerived, ReasonManifestExpired}},
						{tier: TierKnown, reasons: []Reason{ReasonSignatureNotQuantumSafe}}, {tier: TierFailed, reasons: []Reason{ReasonKeyRevoked}},
					} {
						candidates, outcomes = append(candidates, c), append(outcomes, o)
					}
				}
			}
		}
	}
	for i := range candidates {
		for j := range candidates {
			ij := preferred(&candidates[i], outcomes[i], &candidates[j], outcomes[j])
			ji := preferred(&candidates[j], outcomes[j], &candidates[i], outcomes[i])
			same := reflect.DeepEqual(candidates[i], candidates[j]) && reflect.DeepEqual(outcomes[i], outcomes[j])
			switch {
			case ij && ji:
				t.Fatalf("%d and %d are each preferred to the other", i, j)
			case !ij && !ji && !same:
				t.Fatalf("%d and %d differ and neither is preferred:\n%+v %+v\n%+v %+v", i, j, candidates[i], outcomes[i], candidates[j], outcomes[j])
			case same && (ij || ji):
				t.Fatalf("%d is preferred to its equal", i)
			}
			for k := range candidates {
				if ij && preferred(&candidates[j], outcomes[j], &candidates[k], outcomes[k]) &&
					!preferred(&candidates[i], outcomes[i], &candidates[k], outcomes[k]) {
					t.Fatalf("the order is not transitive for %d, %d and %d", i, j, k)
				}
			}
		}
	}
}

// TestDecideDoesNotDependOnListOrders: the lists a decision reads besides the signatures are sets. The domains
// of a scope, the entries of serving.manifest and the revoked keys give the same decision in any order.
func TestDecideDoesNotDependOnListOrders(t *testing.T) {
	const url = "https://docs.acme.example/knowledge.yaml"
	k := newKey(t, signature.EdDSA, "k")
	old := newKey(t, signature.EdDSA, "old")
	lists := [][3][]string{
		{{"github.com/Acme", "github.com/Other", "gitlab.com/Acme"}, {url, "https://mirror.example/k.yaml", "https://a.example/k.yaml"}, {"old", "older", "oldest"}},
		{{"gitlab.com/Acme", "github.com/Other", "github.com/Acme"}, {"https://a.example/k.yaml", "https://mirror.example/k.yaml", url}, {"oldest", "older", "old"}},
		{{"github.com/Other", "github.com/Acme", "gitlab.com/Acme"}, {"https://mirror.example/k.yaml", url, "https://a.example/k.yaml"}, {"older", "old", "oldest"}},
	}
	var first summary
	for i, l := range lists {
		text := plain + "serving:\n  manifest: [\"" + strings.Join(l[1], "\", \"") + "\"]\n"
		var revoked []RevokedKey
		for _, id := range l[2] {
			revoked = append(revoked, RevokedKey{KeyID: id})
		}
		d := Decide(Input{
			Manifest: []byte(text), Envelope: EnvelopeBytes(sign(t, []byte(text), k, old)), Model: parseManifest(t, text),
			Allowlist: allow(t, Policy{}, k.entry(l[0]...), old.entry()), Origin: asserted(acme),
			RetrievedFrom: url, Options: Options{RevokedKeys: revoked},
		})
		wantDecision(t, d, TierTrusted)
		if !d.Pinned || !d.HasWarning(WarningRevokedKeySignature) {
			t.Errorf("order %d: pinned %v, warnings %v", i, d.Pinned, d.Warnings)
		}
		if got := summarise(d); i == 0 {
			first = got
		} else if got != first {
			t.Errorf("order %d gives %+v, want %+v", i, got, first)
		}
	}
}
