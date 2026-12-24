package trust

// An independent review of the trust package: a second statement of its rules (a model), written from SPEC.md
// §16.2, §16.2a, §16.2b, §16.3, §3.12 and §4.21 at tag v0.34.0 and, where the specification is silent, from the
// decisions TR1 to TR17 of docs/spec-findings.md. It is compared with the package on generated input.
//
// The model shares no code with the package. It works on the values the generator chose, not on what the package
// read from them: an allowlist entry is known to have an unreadable scope because the generator wrote one.
//
// It holds the rules as they are after the findings of docs/findings-inbox/trust-review.md were fixed.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/signature"
)

// chooser turns bytes into choices, so that one generator serves the seeded tests and the fuzz targets. When the
// bytes run out every choice is 0.
type chooser struct {
	data []byte
	pos  int
}

func (c *chooser) n(k int) int {
	if k <= 1 || c.pos >= len(c.data) {
		return 0
	}
	b := c.data[c.pos]
	c.pos++
	return int(b) % k
}

func (c *chooser) one(in int) bool { return c.n(in) == in-1 }

func reviewBytes(r *rand.Rand, n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.UintN(256))
	}
	return b
}

// ---------------------------------------------------------------------
// The world: keys, manifests, origins
// ---------------------------------------------------------------------

// reviewWorld holds what is expensive to make: the keys, the manifests and one signature of each key over each
// manifest.
type reviewWorld struct {
	keys      []testKey
	manifests []reviewManifest
	// signed[m][k] is the signature of key k over manifest m, under the key's own id.
	signed [][]envelopeEntry
}

type reviewManifest struct {
	text  string
	model *manifest.Manifest
	// declared is the serving.manifest list as the generator wrote it; asserts is false when there is none.
	declared []string
	asserts  bool
	// lapsed says valid_until is before reviewNow or cannot be read.
	lapsed bool
}

var reviewNow = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

const (
	reviewGoodURL = "https://docs.acme.example/k.yaml"
	reviewBadURL  = "https://mirror.example/k.yaml"
)

func newReviewWorld(t testing.TB) *reviewWorld {
	w := &reviewWorld{}
	for i := range 4 {
		w.keys = append(w.keys, newKey(t, signature.EdDSA, "ed"+strconv.Itoa(i)))
	}
	for i := range 3 {
		w.keys = append(w.keys, newKey(t, signature.MLDSA65Ed25519, "pq"+strconv.Itoa(i)))
	}
	for _, m := range []reviewManifest{
		{text: plain},
		{text: plain + "serving:\n  manifest: [\"" + reviewGoodURL + "\"]\n", asserts: true, declared: []string{reviewGoodURL}},
		{text: plain + "serving:\n  manifest: []\n", asserts: true},
		{text: plain + "serving:\n  manifest: \"" + reviewGoodURL + "\"\n", asserts: true},
		{text: plain + "serving: [1]\n", asserts: true},
		{text: plain + "serving:\n  mcp: [\"https://mcp.acme.example/\"]\n"},
		{text: plain + "temporal:\n  valid_until: \"2026-12-22\"\n", lapsed: true},
		{text: plain + "temporal:\n  valid_until: \"2026-12-23\"\n"},
		{text: plain + "temporal:\n  valid_until: [2030]\n", lapsed: true},
		{text: plain + "temporal:\n  valid_until: \"\"\n", lapsed: true},
	} {
		m.model, _ = parseLenient(t, m.text)
		w.manifests = append(w.manifests, m)
		var row []envelopeEntry
		for _, k := range w.keys {
			row = append(row, signedBy(t, []byte(m.text), k))
		}
		w.signed = append(w.signed, row)
	}
	return w
}

// ---------------------------------------------------------------------
// The model of the tier
// ---------------------------------------------------------------------

// modelEntry is an allowlist entry as the generator chose it.
type modelEntry struct {
	yaml      string
	id        string // "" when it cannot be read as text
	algorithm string // the algorithm in force
	publicKey string // "" when it cannot be read as text
	scoped    bool
	domains   []string
	refuses   bool // the entry refuses the whole file
}

type modelAllowlist struct {
	yaml     string
	entries  []modelEntry
	requires bool
	refused  bool
}

func quantumSafe(algorithm string) bool { return algorithm == "ML-DSA-65-Ed25519" }

// segments is scope matching by whole segments (SPEC.md:4538).
func segments(domain, origin string) bool {
	d, o := strings.Split(domain, "/"), strings.Split(origin, "/")
	return len(d) <= len(o) && slices.Equal(d, o[:len(d)])
}

func (e modelEntry) covers(origin string) bool {
	return origin != "" && e.scoped && slices.ContainsFunc(e.domains, func(d string) bool { return segments(d, origin) })
}

// reviewOrigin is an origin as a caller gives it, with what the model knows of it.
type reviewOrigin struct {
	given Origin
	// value is the place in normal form, "" for the unknown origin; refused says no comparison is possible.
	value    string
	refused  bool
	strong   bool // asserted or fetched evidence
	rechecks bool // fetched by corroboration
}

func reviewOrigins() []reviewOrigin {
	return []reviewOrigin{
		{},
		{given: asserted("github.com/Acme/lib"), value: "github.com/Acme/lib", strong: true},
		{given: Origin{Value: "github.com/Acme", Evidence: EvidenceFetched}, value: "github.com/Acme", strong: true},
		{given: Origin{Value: "github.com/Acme/lib", Evidence: EvidenceFetched, Corroborated: true}, value: "github.com/Acme/lib", strong: true, rechecks: true},
		{given: Origin{Value: "github.com/Acme/lib", Evidence: EvidenceDerived}, value: "github.com/Acme/lib"},
		{given: Origin{Value: "github.com/Acme/lib", Evidence: "Fetched"}, value: "github.com/Acme/lib"},
		{given: Origin{Value: "github.com/Acme/lib", Corroborated: true}, value: "github.com/Acme/lib"},
		{given: asserted("github.com/AcmeEvil/lib"), value: "github.com/AcmeEvil/lib", strong: true},
		{given: asserted("gitlab.com/x"), value: "gitlab.com/x", strong: true},
		{given: asserted("GitHub.com/Acme/lib"), refused: true},
		{given: asserted("github.com/Acme/"), refused: true},
		{given: asserted("github.com:443/Acme"), refused: true},
		{given: asserted("https://github.com/Acme/lib"), refused: true},
		{given: OriginOf("git@github.com:Acme/lib.git", EvidenceDerived), value: "github.com/Acme/lib"},
		{given: OriginOf("https://github.com/Acme/../Acme/lib", EvidenceFetched), refused: true},
		{given: OriginOf("  ", EvidenceFetched)},
		{given: asserted("unknown")},
		{given: Origin{Value: "github.com/Acme/lib", Evidence: EvidenceNone}},
	}
}

// modelCandidate is one signature of the envelope as the generator chose it.
type modelCandidate struct {
	entry     envelopeEntry
	broken    bool // registered, and does not verify
	unchecked bool // in an algorithm that is not registered
}

type modelCase struct {
	allowlist  modelAllowlist
	origin     reviewOrigin
	manifest   reviewManifest
	enveloped  bool
	candidates []modelCandidate
	retrieved  string
	options    Options
	noModel    bool
	// badRevocation says an entry of the revoked keys names no key.
	badRevocation bool
}

// noURL says the evidence speaks of a fetch and no retrieval URL was given.
func (c modelCase) noURL() bool {
	return c.retrieved == "" && c.origin.given.Evidence == EvidenceFetched && !c.origin.rechecks && c.origin.value != ""
}

// undeclared is C22: the retrieval URL is outside the list.
func (c modelCase) undeclared() bool {
	return !c.noModel && c.retrieved != "" && c.manifest.asserts && !slices.Contains(c.manifest.declared, c.retrieved)
}

type modelResult struct {
	tier    string
	reasons []string
	pinned  bool
	pqPin   bool
	hashes  bool
}

var modelRank = map[string]int{"failed": 0, "unsigned": 1, "known": 2, "trusted": 3}

func (c modelCase) capsOf(viaScope bool, algorithm string) []string {
	var caps []string
	if viaScope && !c.origin.strong && !c.options.AllowDerivedOrigin {
		caps = append(caps, "origin_evidence_derived") // C13
	}
	if c.undeclared() {
		caps = append(caps, "serving_url_not_declared") // C22
	}
	if c.noModel && (c.retrieved != "" || c.noURL()) {
		caps = append(caps, "serving_binding_unchecked")
	}
	if c.allowlist.requires && !quantumSafe(algorithm) {
		caps = append(caps, "signature_not_quantum_safe") // C28
	}
	if c.options.CapExpired && c.manifest.lapsed {
		caps = append(caps, "manifest_expired") // finding T3
	}
	return caps
}

func (c modelCase) isRevoked(e envelopeEntry) bool {
	return slices.ContainsFunc(c.options.RevokedKeys, func(r RevokedKey) bool {
		return (r.KeyID == "" || r.KeyID == e.KeyID) && (r.PublicKey == "" || r.PublicKey == e.PublicKey)
	})
}

// standing is the binding rule (SPEC.md:4634-4639).
func (c modelCase) standing(e envelopeEntry) (standing, viaScope, outOfScope bool) {
	for _, a := range c.allowlist.entries {
		if a.id == "" || a.publicKey == "" || a.id != e.KeyID || a.algorithm != e.Algorithm || a.publicKey != e.PublicKey {
			continue
		}
		if !a.scoped {
			return true, false, false
		}
		if a.covers(c.origin.value) {
			return true, true, false
		}
		outOfScope = true
	}
	return false, false, outOfScope
}

// decide is the model: SPEC.md §16.2 to §16.2b, with the rule of TR3 for several signatures.
func (c modelCase) decide() modelResult {
	if c.allowlist.refused {
		return modelResult{tier: "failed", reasons: []string{"allowlist_invalid"}}
	}
	if c.badRevocation {
		return modelResult{tier: "failed", reasons: []string{"revoked_key_invalid"}}
	}
	if c.noModel && (c.options.CapExpired || c.options.RequireDeclaredSignature) {
		return modelResult{tier: "failed", reasons: []string{"manifest_model_missing"}}
	}
	if c.origin.refused {
		return modelResult{tier: "failed", reasons: []string{"origin_not_normalized"}}
	}
	if c.noURL() && !c.noModel && c.manifest.asserts {
		return modelResult{tier: "failed", reasons: []string{"retrieval_url_missing"}}
	}
	var r modelResult
	scopes := false
	for _, a := range c.allowlist.entries {
		scopes = scopes || a.scoped && len(a.domains) > 0
		if a.covers(c.origin.value) {
			r.pinned = true
			r.pqPin = r.pqPin || quantumSafe(a.algorithm)
		}
	}
	fail := func(reason string) modelResult {
		r.tier, r.reasons, r.hashes = "failed", []string{reason}, false
		return r
	}
	if c.origin.value == "" && scopes && c.options.RefuseUnknownOrigin {
		return fail("origin_unknown")
	}
	if !c.enveloped {
		switch {
		case r.pqPin:
			return fail("quantum_safe_signature_required")
		case r.pinned:
			return fail("pinned_origin_unsigned")
		}
		r.tier = "unsigned"
		return r
	}
	for i, s := range c.candidates {
		if s.broken {
			return fail("signature_invalid")
		}
		if s.unchecked && i == 0 {
			return fail("signature_algorithm_unregistered")
		}
	}
	type single struct {
		tier    string
		reasons []string
		rank    [4]int
		hashes  bool
	}
	var best *single
	for _, s := range c.candidates {
		if s.unchecked {
			continue
		}
		standing, viaScope, outOfScope := c.standing(s.entry)
		one := single{}
		near := 2
		switch {
		case c.isRevoked(s.entry):
			one.tier, one.reasons, near = "failed", []string{"key_revoked"}, 3
		case r.pqPin && !(standing && quantumSafe(s.entry.Algorithm)):
			one.tier, one.reasons = "failed", []string{"quantum_safe_signature_required"}
		case !standing && r.pinned && outOfScope:
			one.tier, one.reasons = "failed", []string{"pinned_origin_key_out_of_scope"}
		case !standing && r.pinned:
			one.tier, one.reasons = "failed", []string{"pinned_origin_key_not_allowlisted"}
		case !standing && outOfScope:
			one.tier, one.reasons = "known", []string{"key_out_of_scope"}
		case !standing:
			one.tier, one.reasons = "known", []string{"key_not_allowlisted"}
		default:
			one.tier, one.reasons = "trusted", c.capsOf(viaScope, s.entry.Algorithm)
			if len(one.reasons) > 0 {
				one.tier = "known"
			}
			one.hashes = one.tier == "trusted" && viaScope && c.origin.rechecks // C14
		}
		if near != 3 && standing {
			near = 0
		} else if near != 3 && outOfScope {
			near = 1
		}
		classical := 1
		if quantumSafe(s.entry.Algorithm) {
			classical = 0
		}
		via := 0
		if viaScope {
			via = 1
		}
		one.rank = [4]int{near, classical, len(one.reasons), via}
		better := best == nil || modelRank[one.tier] > modelRank[best.tier]
		if !better && one.tier == best.tier {
			if k := slices.Compare(one.rank[:], best.rank[:]); k != 0 {
				better = k < 0
			} else {
				better = slices.Compare(one.reasons, best.reasons) < 0
			}
		}
		if better {
			best = &one
		}
	}
	r.tier, r.reasons, r.hashes = best.tier, best.reasons, best.hashes
	return r
}

// literal is the tier by the text as it stands: the determining candidate is the first quantum-safe one with
// standing, or the first with standing, or the top level (SPEC.md:4639-4645, RFC-0033 §6.3). It has no revoked
// keys and no expiry, which are not in the specification.
func (c modelCase) literal() string {
	var r modelResult
	for _, a := range c.allowlist.entries {
		if a.covers(c.origin.value) {
			r.pinned = true
			r.pqPin = r.pqPin || quantumSafe(a.algorithm)
		}
	}
	first := func(pq bool) *envelopeEntry {
		for i := range c.candidates {
			e := &c.candidates[i].entry
			if ok, _, _ := c.standing(*e); ok && !c.candidates[i].unchecked && (!pq || quantumSafe(e.Algorithm)) {
				return e
			}
		}
		return nil
	}
	d := first(true)
	if d == nil && r.pqPin {
		return "failed"
	}
	if d == nil {
		d = first(false)
	}
	if d == nil {
		if r.pinned {
			return "failed"
		}
		return "known"
	}
	_, viaScope, _ := c.standing(*d)
	if len(c.capsOf(viaScope, d.Algorithm)) > 0 {
		return "known"
	}
	return "trusted"
}

// ---------------------------------------------------------------------
// The generator
// ---------------------------------------------------------------------

func (w *reviewWorld) entry(c *chooser, n int) modelEntry {
	k := w.keys[c.n(len(w.keys))]
	e := modelEntry{id: k.id, algorithm: k.key.Algorithm(), publicKey: k.key.PublicKey()}
	id, algorithm, public := strconv.Quote(e.id), e.algorithm, strconv.Quote(e.publicKey)
	switch c.n(16) {
	case 1:
		id, e.id = "[a]", ""
	case 2:
		id, e.id = "~", ""
	case 3:
		id, e.id = "2026", "2026"
	case 4:
		// Another key under this id.
		other := w.keys[c.n(len(w.keys))]
		algorithm, e.algorithm = other.key.Algorithm(), other.key.Algorithm()
		e.publicKey = other.key.PublicKey()
		public = strconv.Quote(e.publicKey)
	}
	line := "algorithm: " + algorithm + ", "
	switch c.n(14) {
	case 1:
		line, e.algorithm = "", "EdDSA"
	case 2:
		line, e.algorithm = "algorithm: ~, ", "EdDSA"
	case 3:
		line, e.algorithm = "algorithm: eddsa, ", "eddsa"
	case 4:
		line, e.algorithm = "algorithm: [EdDSA], ", "?"
	case 5:
		line, e.algorithm = "algorithm: \"\", ", "?"
	}
	switch c.n(14) {
	case 1:
		public, e.publicKey = "{a: b}", ""
	case 2:
		public, e.publicKey = strconv.Quote(e.publicKey+"\n"), "?"
	case 3:
		public, e.publicKey = strconv.Quote(strings.TrimRight(e.publicKey, "=")+"===="), "?"
	}
	scope := ""
	domains := [][]string{{"github.com/Acme"}, {"github.com/Acme/lib"}, {"github.com"}, {"gitlab.com", "github.com/Acme"}, {"github.com/Other"}, {"github.com/Acme/lib/x"}, {"github.com/acme"}}
	switch pick := c.n(24); {
	case pick < 7:
		// No scope: standing at every origin, no pin.
	case pick < 20:
		e.scoped, e.domains = true, domains[c.n(len(domains))]
		scope = ", scope: {domains: [\"" + strings.Join(e.domains, "\", \"") + "\"]}"
	case pick == 20:
		e.scoped, scope = true, ", scope: {domains: []}"
	case pick == 21:
		e.scoped, scope = true, ", scope: {}"
	case !c.one(3):
	default:
		bad := []string{", scope: ~", ", scope: [github.com/Acme]", ", scope: github.com/Acme", ", scope: {domain: [github.com/Acme]}",
			", scope: {domains: github.com/Acme}", ", scope: {domains: ~}", ", scope: {domains: [\"\"]}", ", scope: {domains: [~]}",
			", scope: {domains: [github.com/Acme, [x]]}", ", scope: {domains: [GitHub.com/Acme]}", ", scope: {domains: [\"https://github.com/Acme\"]}",
			", scope: {domains: [github.com/Acme/]}", ", scope: {domains: [github.com/Acme.git]}", ", scope: {domains: [\"github.com:443/Acme\"]}",
			", scopes: {domains: [github.com/Acme]}", ", expires: 2020-01-01", ", revoked: true", ", scope: {domains: [github.com], paths: [x]}"}
		scope, e.refuses = bad[c.n(len(bad))], true
	}
	e.yaml = fmt.Sprintf("  - {key_id: %s, %spublic_key: %s%s}\n", id, line, public, scope)
	return e
}

func (w *reviewWorld) allowlist(c *chooser) modelAllowlist {
	var a modelAllowlist
	if c.one(10) {
		// A key with a scope and one without: the pair that TR3 is about.
		a.yaml = "keys:\n"
		for i, domains := range [][]string{{"github.com/Acme"}, nil} {
			k := w.keys[i]
			e := modelEntry{id: k.id, algorithm: k.key.Algorithm(), publicKey: k.key.PublicKey(), scoped: domains != nil, domains: domains}
			scope := ""
			if e.scoped {
				scope = ", scope: {domains: [\"" + domains[0] + "\"]}"
			}
			a.entries = append(a.entries, e)
			a.yaml += fmt.Sprintf("  - {key_id: %q, algorithm: %s, public_key: %q%s}\n", e.id, e.algorithm, e.publicKey, scope)
		}
		return a
	}
	switch c.n(12) {
	case 1, 2:
		a.yaml, a.requires = "policy: {require_quantum_safe: true}\n", true
	case 3:
		a.yaml = "policy: {require_quantum_safe: false, other: 1}\n"
	case 4:
		bad := []string{"yes", "~", "1", "\"true\"", "[true]", "{}"}
		a.yaml, a.refused = "policy: {require_quantum_safe: "+bad[c.n(len(bad))]+"}\n", true
	}
	a.yaml += "keys:\n"
	n := c.n(5)
	if n == 0 {
		a.yaml = strings.TrimSuffix(a.yaml, "keys:\n") + "keys: []\n"
	}
	ids := map[string]bool{}
	for i := range n {
		e := w.entry(c, i)
		if e.id != "" && ids[e.id] {
			if !c.one(8) {
				continue // two entries for one key id refuse the file; kept rare
			}
			a.refused = true
		}
		ids[e.id] = true
		a.refused = a.refused || e.refuses
		a.entries = append(a.entries, e)
		a.yaml += e.yaml
	}
	if len(a.entries) == 0 && n > 0 {
		a.yaml = strings.TrimSuffix(a.yaml, "keys:\n") + "keys: []\n"
	}
	return a
}

func (w *reviewWorld) generate(c *chooser) (modelCase, Input) {
	var mc modelCase
	mc.allowlist = w.allowlist(c)
	origins := reviewOrigins()
	// Most origins are readable: a refused one ends the decision before any other rule.
	if mc.origin = origins[c.n(len(origins))]; mc.origin.refused && c.n(4) > 0 {
		mc.origin = origins[1+c.n(8)]
	}
	m := c.n(len(w.manifests))
	mc.manifest = w.manifests[m]
	mc.retrieved = []string{"", reviewGoodURL, reviewBadURL}[c.n(3)]
	mc.options = Options{AllowDerivedOrigin: c.one(4), RefuseUnknownOrigin: c.one(4), CapExpired: c.one(2),
		RequireDeclaredSignature: c.one(8)}
	mc.noModel = c.one(8)
	switch k := w.keys[c.n(len(w.keys))]; c.n(8) {
	case 1:
		mc.options.RevokedKeys = []RevokedKey{{KeyID: k.id}}
	case 2:
		mc.options.RevokedKeys = []RevokedKey{{PublicKey: k.key.PublicKey()}}
	case 3:
		mc.options.RevokedKeys = []RevokedKey{{KeyID: "nobody"}, {KeyID: k.id, PublicKey: k.key.PublicKey()}}
	case 4:
		if mc.badRevocation = c.one(3); mc.badRevocation {
			bad := []RevokedKey{{}, {PublicKey: k.key.PublicKey() + "="}, {KeyID: k.id, PublicKey: " " + k.key.PublicKey()}}
			mc.options.RevokedKeys = []RevokedKey{{KeyID: "nobody"}, bad[c.n(len(bad))]}
		}
	}
	in := Input{Manifest: []byte(mc.manifest.text), Envelope: NoEnvelope(), Origin: mc.origin.given, Model: mc.manifest.model,
		RetrievedFrom: mc.retrieved, Now: reviewNow, Options: mc.options}
	if mc.noModel {
		in.Model = nil
	}
	in.Allowlist, _ = ParseAllowlist([]byte(mc.allowlist.yaml))

	if mc.enveloped = !c.one(7); mc.enveloped {
		count := 1 + c.n(5)
		for i := range count {
			k := c.n(len(w.keys))
			// Most signatures are by a key of the allowlist.
			if n := len(mc.allowlist.entries); n > 0 && c.n(4) > 0 {
				id := mc.allowlist.entries[c.n(n)].id
				if j := slices.IndexFunc(w.keys, func(x testKey) bool { return x.id == id }); j >= 0 {
					k = j
				}
			}
			s := modelCandidate{entry: w.signed[m][k]}
			// A hybrid signature at the top level stands alone (SPEC.md:4646-4648).
			if i == 0 && count > 1 && quantumSafe(s.entry.Algorithm) {
				s.entry = w.signed[m][k%4]
			}
			switch c.n(24) {
			case 1:
				s.entry.KeyID = "2026" // the id is not signed
			case 2:
				s.entry.KeyID = w.keys[c.n(len(w.keys))].id
			case 3:
				// The signature of another manifest.
				s.entry.Signature, s.broken = w.signed[(m+1)%len(w.signed)][slices.IndexFunc(w.keys, func(x testKey) bool {
					return x.key.PublicKey() == s.entry.PublicKey
				})].Signature, true
			case 4, 5:
				if i > 0 {
					s.entry.Algorithm, s.unchecked = "eddsa", true
				}
			case 6:
				if count == 1 {
					s.entry.Algorithm, s.unchecked = "Ed25519", true
				}
			}
			mc.candidates = append(mc.candidates, s)
		}
		f := envelopeFile{envelopeEntry: mc.candidates[0].entry}
		for _, s := range mc.candidates[1:] {
			f.Additional = append(f.Additional, s.entry)
		}
		data, err := json.Marshal(f)
		if err != nil {
			panic(err)
		}
		in.Envelope = EnvelopeBytes(data)
	}
	return mc, in
}

func (mc modelCase) String() string {
	ids := make([]string, len(mc.candidates))
	for i, s := range mc.candidates {
		ids[i] = fmt.Sprintf("%s/%s broken=%v unchecked=%v", s.entry.KeyID, s.entry.Algorithm, s.broken, s.unchecked)
	}
	yaml := regexp.MustCompile(`M[CI][A-Za-z0-9+/=]{20,}`).ReplaceAllString(mc.allowlist.yaml, "KEY")
	return fmt.Sprintf("allowlist:\n%sorigin %+v\nmanifest %q\nsignatures %q\nretrieved %q options %+v", yaml, mc.origin.given,
		strings.TrimPrefix(mc.manifest.text, plain), ids, mc.retrieved, mc.options)
}

// compare checks one generated case and returns the tier of the package.
func (w *reviewWorld) compare(t testing.TB, data []byte) (modelCase, Decision) {
	t.Helper()
	mc, in := w.generate(&chooser{data: data})
	want := mc.decide()
	d := Decide(in)
	var got []string
	for _, r := range d.Reasons {
		got = append(got, string(r))
	}
	if len(got) > 0 && len(want.reasons) > 0 && got[0] == "allowlist_invalid" {
		got = got[:1] // the second reason is the code of the allowlist error
	}
	if string(d.Tier) != want.tier || !slices.Equal(got, want.reasons) || d.Pinned != want.pinned ||
		d.QuantumSafePinned != want.pqPin || d.RequireUnitHashes != want.hashes {
		t.Fatalf("package: %s %v pinned=%v pq=%v hashes=%v\nmodel:   %+v\n%s", d.Tier, got, d.Pinned, d.QuantumSafePinned,
			d.RequireUnitHashes, want, mc)
	}
	// C22 asks for the warning whenever the rules get as far as the manifest.
	early := []string{"allowlist_invalid", "revoked_key_invalid", "manifest_model_missing", "origin_not_normalized"}
	if warned := d.HasWarning(WarningServingURLNotDeclared); warned != mc.undeclared() && !(len(got) > 0 && slices.Contains(early, got[0])) {
		t.Fatalf("the C22 warning: %v\n%s", warned, mc)
	}
	if (d.Determining != nil) != (d.Tier == TierTrusted || d.Tier == TierKnown) {
		t.Fatalf("tier %s with the determining candidate %v\n%s", d.Tier, d.Determining, mc)
	}
	return mc, d
}

// TestReviewModelTier compares Decide with the model on generated allowlist files, origins, envelopes with real
// signatures, retrieval URLs and settings.
func TestReviewModelTier(t *testing.T) {
	w := newReviewWorld(t)
	r := rand.New(rand.NewPCG(1, 2))
	cases := 5000
	if testing.Short() {
		cases = 2000
	}
	seen := map[string]int{}
	higher := 0
	for range cases {
		mc, d := w.compare(t, reviewBytes(r, 90))
		seen[string(d.Tier)]++
		for _, reason := range d.Reasons {
			seen[string(reason)]++
		}
		// The text as it stands reads the first candidate with standing. dkcp's answer differs only by TR3, and
		// it is never above what the text gives for one of the signatures alone, which whoever delivers the
		// envelope can arrange.
		if len(mc.options.RevokedKeys) > 0 || mc.noURL() || mc.noModel || mc.options.CapExpired || !mc.enveloped || mc.allowlist.refused || mc.origin.refused ||
			slices.ContainsFunc(mc.candidates, func(s modelCandidate) bool { return s.broken }) || mc.candidates[0].unchecked || d.HasReason(ReasonOriginUnknown) {
			continue
		}
		most := 0
		for _, s := range mc.candidates {
			if !s.unchecked {
				alone := mc
				alone.candidates = []modelCandidate{s}
				most = max(most, modelRank[alone.literal()])
			}
		}
		if got := modelRank[string(d.Tier)]; got != most || got < modelRank[mc.literal()] {
			t.Fatalf("tier %s; the text gives %s, and at most rank %d for one signature\n%s", d.Tier, mc.literal(), most, mc)
		} else if got > modelRank[mc.literal()] {
			higher++
		}
	}
	for _, want := range []string{"trusted", "known", "unsigned", "failed", "allowlist_invalid", "origin_not_normalized", "origin_unknown",
		"signature_invalid", "signature_algorithm_unregistered", "key_revoked", "quantum_safe_signature_required", "pinned_origin_unsigned",
		"pinned_origin_key_out_of_scope", "pinned_origin_key_not_allowlisted", "key_out_of_scope", "key_not_allowlisted",
		"origin_evidence_derived", "serving_url_not_declared", "signature_not_quantum_safe", "manifest_expired",
		"revoked_key_invalid", "manifest_model_missing", "retrieval_url_missing", "serving_binding_unchecked"} {
		if seen[want] == 0 {
			t.Errorf("no generated case gave %s", want)
		}
	}
	if seen["trusted"] < cases/20 || higher == 0 {
		t.Errorf("%d trusted, %d decided by TR3", seen["trusted"], higher)
	}
	t.Logf("%d cases: %v; above the literal text by TR3: %d", cases, seen, higher)
}

// FuzzReviewTier is TestReviewModelTier for a fuzzer.
func FuzzReviewTier(f *testing.F) {
	w := newReviewWorld(f)
	r := rand.New(rand.NewPCG(3, 4))
	for range 40 {
		f.Add(reviewBytes(r, 90))
	}
	f.Fuzz(func(t *testing.T, data []byte) { w.compare(t, data) })
}

// ---------------------------------------------------------------------
// The origin
// ---------------------------------------------------------------------

// The second reader of a remote. It is written as patterns, from the list of forms in TR6.
var (
	reviewURL   = regexp.MustCompile(`^(?i:(https?|ssh|git|git\+ssh|ssh\+git))://(?:[\w.~-]*(?::[\w.~-]*)?@)?(\[[0-9a-fA-F:.]+\]|[\w.-]+)(?::([0-9]*))?(/[^?#]*)?([?#].*)?$`)
	reviewSCP   = regexp.MustCompile(`^(?:([\w.~-]*)@)?([\w.-]+):([^?#%]*)$`)
	reviewV4    = regexp.MustCompile(`^(?:(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(?:\.|$)){4}$`)
	reviewNum   = regexp.MustCompile(`^(?:\d+|0[xX][0-9a-fA-F]*)$`)
	reviewPlain = regexp.MustCompile(`^[\w.~-]$`)
)

const reviewPathBytes = "!$&'()*+,;=:@/"

// modelOrigin returns the origin of a remote, or "" for none. It does not read an IPv6 host; skip is true then.
func modelOrigin(remote string) (origin string, skip bool) {
	s := strings.Trim(remote, " \t\r\n")
	for _, c := range []byte(s) {
		if c < 0x20 || c == 0x7f || c == '\\' {
			return "", false
		}
	}
	var host, port, path, scheme, login string
	if m := reviewURL.FindStringSubmatch(s); m != nil {
		scheme, host, port, path = strings.ToLower(m[1]), m[2], m[3], strings.TrimPrefix(m[4], "/")
		if at := strings.Index(s, "@"); at >= 0 && at < strings.Index(s, "://")+3+strings.IndexAny(s[strings.Index(s, "://")+3:]+"/", "/?#") {
			login, _, _ = strings.Cut(s[strings.Index(s, "://")+3:at], ":")
		}
		if m[5] != "" && !strings.HasPrefix(scheme, "http") {
			return "", false
		}
	} else if regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://`).MatchString(s) {
		return "", false
	} else if m := reviewSCP.FindStringSubmatch(s); m != nil {
		host, path = m[2], m[3]
		user := strings.Contains(s[:len(s)-len(path)], "@")
		first, _, _ := strings.Cut(path, "/")
		if strings.Contains(first, "@") || !user && (regexp.MustCompile(`^\d+$`).MatchString(first) ||
			slices.Contains([]string{"http", "https", "ssh", "git", "file", "ftp", "ftps", "ws", "wss"}, strings.ToLower(host))) {
			return "", false
		}
		path = strings.TrimLeft(path, "/")
		scheme, login = "ssh", m[1]
	} else {
		return "", false
	}
	if strings.HasPrefix(host, "[") {
		return "", true
	}
	host = strings.ToLower(strings.TrimRight(host, "."))
	labels := strings.Split(host, ".")
	if host == "" || reviewNum.MatchString(labels[len(labels)-1]) && !reviewV4.MatchString(host) {
		return "", false
	}
	if port != "" {
		n, err := strconv.ParseUint(port, 10, 64)
		if err != nil && strings.TrimLeft(port, "0") == "" || err == nil && (n == 0 || n > 65535) || err != nil {
			return "", false
		}
		if def := map[string]uint64{"https": 443, "http": 80, "git": 9418}[scheme]; n != def && (def != 0 || n != 22) {
			host += ":" + strconv.FormatUint(n, 10)
		}
	}
	out := ""
	for i := 0; i < len(path); i++ {
		c, escaped := path[i], false
		if c == '%' {
			b, err := hex.DecodeString(path[i+1 : min(len(path), i+3)])
			if err != nil || len(b) != 1 {
				return "", false
			}
			c, escaped, i = b[0], true, i+2
		}
		switch {
		case c < 0x20 || c == 0x7f || strings.IndexByte(`\[]`, c) >= 0:
			return "", false
		case c < 0x80 && reviewPlain.Match([]byte{c}):
			out += string(rune(c))
		case strings.IndexByte(reviewPathBytes, c) >= 0:
			if escaped {
				return "", false
			}
			out += string(rune(c))
		default:
			out += fmt.Sprintf("%%%02X", c)
		}
	}
	dots := regexp.MustCompile(`(^|/)\.\.?(/|$)`)
	if dots.MatchString(out) {
		return "", false
	}
	out = strings.TrimRight(out, "/")
	if m := regexp.MustCompile(`(?i)\.git$`); m.MatchString(out) {
		out = strings.TrimRight(out[:len(out)-4], "/")
		if m.MatchString(out) || dots.MatchString(out) {
			return "", false
		}
	}
	if out == "" {
		return host, false
	}
	// The home directory of the login user (TR6).
	if m := regexp.MustCompile(`^/*~([^/]*)`).FindStringSubmatch(out); m != nil && strings.Contains(scheme, "ssh") && (m[1] == "" || login == "" || m[1] == login) {
		return "", false
	}
	return host + "/" + out, false
}

var reviewPieces = []string{"https://", "http://", "ssh://", "git://", "git+ssh://", "HTTPS://", "ftp://", "https:", "git@", "u:p@", "@", ":", "/", "//", "github.com",
	"GitHub.COM", "github.com.", "evil.example", "192.0.2.1", "127.1", "0x7f.1", "h", ":443", ":22", ":80", ":9418", ":0443", ":8443", ":0", ":65536", ":99999999999999999999", "Acme", "acme", "lib", ".git",
	".GIT", "..", ".", "...", "%41", "%2e", "%2F", "%40", "%7e", "%c3%A9", "%", "%4", "é", " ", "?x", "#y", "[", "]", "\\", "\t", "~", "~git", "~/", "a b", "8443", "-", "_", "unknown"}

func compareOrigin(t testing.TB, remote string) string {
	t.Helper()
	want, skip := modelOrigin(remote)
	got := NormalizeOrigin(remote)
	if !skip && got != want {
		t.Fatalf("%q: the package gives %q, the model %q", remote, got, want)
	}
	return got
}

// TestReviewModelOrigin compares NormalizeOrigin with the second reader on remotes put together from pieces, and
// checks that every spelling of one place gives one origin and that two places give two.
func TestReviewModelOrigin(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	read := 0
	for range 50000 {
		var b strings.Builder
		if r.IntN(3) > 0 {
			b.WriteString(reviewPieces[r.IntN(9)] + reviewPieces[14+r.IntN(5)] + reviewPieces[11+r.IntN(2)])
		}
		for range r.IntN(7) {
			b.WriteString(reviewPieces[r.IntN(len(reviewPieces))])
		}
		if compareOrigin(t, b.String()) != "" {
			read++
		}
	}
	if read < 5000 {
		t.Errorf("only %d remotes gave an origin", read)
	}

	places := map[string]string{}
	pick := func(s ...string) string { return s[r.IntN(len(s))] }
	for range 20000 {
		host := pick("github.com", "gitlab.com", "a.b-c.example", "192.0.2.7")
		port := pick("", "", "", "8443", "2222")
		segments := []string{pick("Acme", "acme", "Acme-x", "%C3%A9q"), pick("lib", "Lib", "l.b", "a@b", "x~y")}[:1+r.IntN(2)]
		place := host
		if port != "" {
			place += ":" + port
		}
		place += "/" + strings.Join(segments, "/")

		// One of its spellings.
		written := strings.Join(segments, "/")
		if r.IntN(3) == 0 {
			written = strings.Replace(written, "l", "%6"+pick("c", "C"), 1)
		}
		if r.IntN(3) == 0 {
			written = strings.Replace(written, "%C3%A9", pick("é", "%c3%a9"), 1)
		}
		written += pick("", ".git", "/", ".git/", "//")
		if r.IntN(2) == 0 {
			host = strings.ToUpper(host)
		}
		host += pick("", "", ".")
		remote := ""
		switch scheme := pick("https", "http", "ssh", "git", "HTTPS", "ssh+git", "scp"); {
		case scheme == "scp" && port == "" && !strings.Contains(written, "%"):
			remote = "git@" + host + ":" + pick("", "/") + written
		default:
			if scheme == "scp" {
				scheme = "https"
			}
			p := map[string]string{"https": "443", "http": "80", "git": "9418"}[strings.ToLower(scheme)]
			if p == "" {
				p = "22"
			}
			at := pick("", "git@", "u:p.w~x@")
			if port != "" {
				p = pick("", "0") + port
			} else {
				p = pick("", p, "0"+p)
			}
			if p != "" || r.IntN(4) == 0 {
				p = ":" + p
			}
			remote = scheme + "://" + at + host + p + "/" + written
			if strings.HasPrefix(strings.ToLower(scheme), "http") {
				remote += pick("", "?a=/../b", "#c@d")
			}
		}
		if got := NormalizeOrigin(remote); got != place {
			t.Fatalf("%q is a spelling of %q and gives %q", remote, place, got)
		}
		places[place] = remote
	}
	if len(places) < 200 {
		t.Errorf("only %d places", len(places))
	}
}

// FuzzReviewOrigin compares the two readers on any text.
func FuzzReviewOrigin(f *testing.F) {
	r := rand.New(rand.NewPCG(7, 8))
	for range 200 {
		var b strings.Builder
		for range 1 + r.IntN(7) {
			b.WriteString(reviewPieces[r.IntN(len(reviewPieces))])
		}
		f.Add(b.String())
	}
	f.Fuzz(func(t *testing.T, remote string) { compareOrigin(t, remote) })
}

// ---------------------------------------------------------------------
// Serving
// ---------------------------------------------------------------------

// TestReviewModelServe compares ForUnit and Load with a table of the rules of SPEC.md §16.3, §4.3c and §4.21 on
// every combination of tier, kind, grant, scope, path and declared hash. Whatever Load returns is hashed again
// here: a declared hash is the hash of exactly those bytes.
func TestReviewModelServe(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{"doc.md": "# Document\n", "empty.md": "", "sub/a.md": "a\n", "big.md": strings.Repeat("x", 300)}
	for name, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{"out.md": outside, "in.md": "doc.md", "dangling.md": "nothing"} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	root := openRoot(t, dir)
	content := func(path string) (string, bool) {
		if path == "in.md" {
			path = "doc.md"
		}
		s, ok := files[strings.TrimPrefix(path, "./")]
		return s, ok
	}
	sumOf := func(s string) string { x := sha256.Sum256([]byte(s)); return hex.EncodeToString(x[:]) }

	kinds := []string{"", "kind: knowledge", "kind: schema", "kind: policy", "kind: service", "kind: executable", "kind: skill",
		"kind: playbook", "kind: Knowledge", "kind: future", "kind: [skill]", "kind: \"\"", "kind: ~"}
	grants := []string{"", "load_eligible: true", "load_eligible: false", "load_eligible: \"true\"", "load_eligible: yes", "load_eligible: ~"}
	scopes := []string{"", "action_scope: {tools: [git]}", "action_scope: git", "action_scope: ~"}
	paths := []string{"doc.md", "./sub/a.md", "empty.md", "big.md", "in.md", "sub", "out.md", "dangling.md", "none.md", "../x", "/etc/hosts", "", "a%2fb", "[doc.md]"}
	hashes := []string{"", "good", "upper", "wrong", "short", "algorithm: md5", "no-algorithm", "algorithm: [sha256]", "text", "empty", "null"}
	served, total := 0, 0
	for _, kind := range kinds {
		for _, grant := range grants {
			for _, scope := range scopes {
				if kind != "kind: skill" && kind != "kind: playbook" && (grant != "" && grant != "load_eligible: true" || scope != "") {
					continue
				}
				for _, path := range paths {
					for _, hash := range hashes {
						raw, readable := content(path)
						written := path
						if path != "[doc.md]" {
							written = strconv.Quote(path)
						}
						text := head + "  - id: u\n    intent: \"A unit.\"\n    path: " + written + "\n"
						for _, line := range []string{kind, grant, scope} {
							if line != "" {
								text += "    " + line + "\n"
							}
						}
						sum, hashOK := sumOf(raw), hash == "" || hash == "null"
						switch hash {
						case "good", "upper":
							hashOK = true
							if hash == "upper" {
								sum = strings.ToUpper(sum)
							}
							text += "    content_hash: {algorithm: sha256, value: \"" + sum + "\"}\n"
						case "wrong":
							text += "    content_hash: {algorithm: sha256, value: \"" + sumOf(raw+"x") + "\"}\n"
						case "short":
							text += "    content_hash: {algorithm: sha256, value: \"" + sum[:62] + "\"}\n"
						case "no-algorithm":
							text += "    content_hash: {value: \"" + sum + "\"}\n"
						case "text":
							text += "    content_hash: \"sha256:" + sum + "\"\n"
						case "empty":
							text += "    content_hash: {}\n"
						case "null":
							text += "    content_hash: ~\n"
						case "":
						default:
							text += "    content_hash: {" + hash + ", value: \"" + sum + "\"}\n"
						}
						model, _ := manifest.Parse([]byte(text), document.Limits{})
						if model == nil || model.UnitByID("u") == nil {
							t.Fatalf("not readable:\n%s", text)
						}
						for _, tier := range []Tier{TierTrusted, TierKnown, TierUnsigned, TierFailed, ""} {
							total++
							var kindOK bool
							switch kind {
							case "", "kind: knowledge", "kind: schema", "kind: policy", "kind: ~":
								kindOK = true
							case "kind: skill":
								kindOK = grant == "load_eligible: true" && scope == "action_scope: {tools: [git]}" && tier == TierTrusted
							case "kind: playbook":
								kindOK = grant == "load_eligible: true" && tier == TierTrusted
							}
							want := kindOK && hashOK && readable && (tier == TierTrusted || tier == TierKnown || tier == TierUnsigned)
							d := Decision{Tier: tier, model: model}
							data, got := d.Load(context.Background(), root, model.UnitByID("u"), ServeOptions{MaxContentSize: 300})
							one := d.ForUnit(context.Background(), root, model.UnitByID("u"), ServeOptions{})
							if (got.Outcome == Served) != want || (data != nil) != want || (got.Code == "") != want {
								t.Fatalf("tier %q: Load gives %s %q, want served %v\n%s", tier, got.Outcome, got.Code, want, text)
							}
							// A directory with no declared hash is served by ForUnit as a unit, and has no bytes.
							directory := path == "sub" && kindOK && hashOK && hash != "good" && hash != "upper" && d.ServingAllowed()
							if (one.Outcome == Served) != (want || directory) {
								t.Fatalf("tier %q: ForUnit gives %s %q, want served %v\n%s", tier, one.Outcome, one.Code, want || directory, text)
							}
							if want {
								served++
								if string(data) != raw || (hash == "good" || hash == "upper") != (got.ContentVerified == ContentVerifiedTrue) {
									t.Fatalf("%q with %s\n%s", data, got.ContentVerified, text)
								}
								if got.StandingContext != (tier == TierTrusted) {
									t.Fatalf("tier %q: standing context %v", tier, got.StandingContext)
								}
							} else if got.StandingContext || got.ContentVerified == ContentVerifiedTrue {
								t.Fatalf("a refused unit is %+v", got)
							}
						}
					}
				}
			}
		}
	}
	t.Logf("%d combinations, %d served", total, served)
}

// TestReviewModelServingURL compares MatchServingURL with a second reader of §3.12.
func TestReviewModelServingURL(t *testing.T) {
	pattern := regexp.MustCompile(`^(?i:https)://([^/?#@]+)(/[^?#]*)?(?:[?#]|$)`)
	key := func(s string) string {
		m := pattern.FindStringSubmatch(s)
		if m == nil {
			return ""
		}
		host := regexp.MustCompile(`:443$`).ReplaceAllString(strings.ToLower(m[1]), "")
		if host == "" {
			return ""
		}
		return host + "|" + m[2]
	}
	r := rand.New(rand.NewPCG(9, 10))
	pieces := []string{"https://", "HTTPS://", "http://", "a.example", "A.example", ":443", ":8443", "u@", "/", "/k.yaml", "/K.yaml", "/k%2Eyaml", "?q", "#f", ""}
	matches := 0
	build := func() string {
		s := pieces[r.IntN(3)] + pieces[3+r.IntN(2)]
		for range r.IntN(4) {
			s += pieces[5+r.IntN(len(pieces)-5)]
		}
		return s
	}
	for range 50000 {
		a, b := build(), build()
		want := key(a) != "" && key(a) == key(b)
		if got := MatchServingURL(a, []string{"https://other.example/", b}); got != want {
			t.Fatalf("%q against %q: %v, want %v", a, b, got, want)
		}
		if want {
			matches++
		}
	}
	if matches < 250 {
		t.Errorf("only %d matches", matches)
	}
}

// TestReviewSecretsAreNotRepeated: a password at any place before the host, with any character in or after it, is
// in no text about a refused remote or origin. The generated texts are broken in many ways, so that where the
// credentials end is often a guess. A retrieval URL is read as the client that fetched it reads it, so there the
// password is hidden when the credentials are in the authority.
func TestReviewSecretsAreNotRepeated(t *testing.T) {
	r := rand.New(rand.NewPCG(11, 12))
	pick := func(s ...string) string { return s[r.IntN(len(s))] }
	refused := 0
	for range 40000 {
		scheme := pick("https://", "http://", "ssh://", "git://", "https:/", "https:", "ftp://", "")
		text := scheme + pick("bot:", "", "a@b:") + "s3cr" + pick("", "%40", "/", "?", "#", "@", ":", "[", "\\", " ") + "s3cr" + "@" +
			pick("github.com", "GitHub.com", "127.1", "[::1]", "h:x") + pick("/Acme/lib", "/Acme/../lib", "/Acme/", ":Acme/lib", "/a@b", "/%zz", "?x", "")
		for _, o := range []Origin{OriginOf(text, EvidenceDerived), asserted(text)} {
			if d := Decide(Input{Manifest: []byte(plain), Envelope: NoEnvelope(), Origin: o}); d.HasReason(ReasonOriginNotNormalized) {
				refused++
				if shown := fmt.Sprintf("%+v", d); strings.Contains(strings.ToLower(shown), "s3cr") {
					t.Fatalf("%q: %s", text, shown)
				}
			}
		}
		_, rest, _ := strings.Cut(text, "://")
		if end := strings.IndexAny(rest, "/?#"); end >= 0 {
			rest = rest[:end]
		}
		if shown := shownURL(text); strings.Contains(rest, "@") && strings.Contains(strings.ToLower(shown), "s3cr") {
			t.Fatalf("the retrieval URL %q is shown as %s", text, shown)
		}
	}
	if refused < 20000 {
		t.Errorf("only %d refused texts", refused)
	}
}
