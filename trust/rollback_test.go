package trust

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"github.com/descoped/dkcp/signature"
)

// rollbackManifest is a manifest with the version and the updated date as written; an empty one is left out.
func rollbackManifest(project, version, updated string) string {
	text := "kcp_version: \"0.34\"\nproject: " + project + "\n"
	if version != "" {
		text += fmt.Sprintf("version: %q\n", version)
	}
	if updated != "" {
		text += fmt.Sprintf("updated: %q\n", updated)
	}
	return text + "units: []\n"
}

const rollbackOrigin = "github.com/acme/handbook"

// rollbackInput is the input of a decision with the check on and nothing said about what was seen.
func rollbackInput(t testing.TB, text string, list Allowlist, top testKey, more ...testKey) Input {
	t.Helper()
	return Input{Manifest: []byte(text), Envelope: EnvelopeBytes(sign(t, []byte(text), top, more...)), Allowlist: list,
		Origin: Origin{Value: rollbackOrigin, Evidence: EvidenceAsserted}, Model: parseManifest(t, text),
		Options: Options{CheckRollback: true}}
}

// historiesOf are the histories of the input, from a decision without the check.
func historiesOf(in Input) []History {
	in.Options.CheckRollback = false
	return Decide(in).Histories()
}

// remember gives every history of the input the same memory.
func remember(in Input, last Seen) Input {
	in.Seen = map[string]Seen{}
	for _, h := range historiesOf(in) {
		in.Seen[h.ID] = last
	}
	return in
}

const wantRollbackVectors = 38

// TestConformanceProposedRollbackVectors: the recency, the tier, the reasons and what is remembered are those of
// every vector, through a signed manifest and Decide.
func TestConformanceProposedRollbackVectors(t *testing.T) {
	type values struct {
		Version string `json:"version"`
		Updated string `json:"updated"`
	}
	type vector struct {
		Name       string   `json:"name"`
		Seen       *values  `json:"seen"`
		Presented  values   `json:"presented"`
		Recency    Recency  `json:"recency"`
		Tier       Tier     `json:"tier"`
		Reasons    []Reason `json:"reasons"`
		Remembered *values  `json:"remembered"`
		Basis      string   `json:"basis"`
		Note       string   `json:"note"`
	}
	seen := func(v *values) Seen {
		if v == nil {
			return Seen{}
		}
		return Seen(*v)
	}
	key := newKey(t, signature.EdDSA, "acme-2026")
	list := allow(t, Policy{}, key.entry())
	for _, v := range readVectors(t, "rollback.json", wantRollbackVectors, func(v vector) (string, string, string) { return v.Name, v.Basis, v.Note }) {
		in := remember(rollbackInput(t, rollbackManifest("p", v.Presented.Version, v.Presented.Updated), list, key), seen(v.Seen))
		d := Decide(in)
		if d.Tier != v.Tier || d.Rollback != v.Recency || len(d.Reasons)+len(v.Reasons) > 0 && !reflect.DeepEqual(d.Reasons, v.Reasons) {
			t.Errorf("%s: tier %s, recency %s, reasons %v; want %s, %s, %v", v.Name, d.Tier, d.Rollback, d.Reasons, v.Tier, v.Recency, v.Reasons)
		}
		if got := seen(v.Seen).Next(SeenOf(in.Model)); got != seen(v.Remembered) {
			t.Errorf("%s: remembered %+v, want %+v", v.Name, got, v.Remembered)
		}
	}
}

// TestDecideRollbackIsOffByDefault: without the option nothing is compared, whatever Seen holds, and the decision says
// so.
func TestDecideRollbackIsOffByDefault(t *testing.T) {
	key := newKey(t, signature.EdDSA, "k")
	in := remember(rollbackInput(t, rollbackManifest("p", "1.0.0", ""), allow(t, Policy{}, key.entry()), key), Seen{Version: "2.0.0"})
	in.Options.CheckRollback = false
	d := Decide(in)
	if d.Tier != TierTrusted || d.Rollback != RecencyOff || len(d.Warnings) != 0 || d.Candidates[0].Recency != RecencyOff {
		t.Errorf("tier %s, rollback %s, warnings %v", d.Tier, d.Rollback, d.Warnings)
	}
}

// TestDecideRollbackRefuses: the decision has no determining signature and serves nothing, the signature status is
// still that of a valid signature, and the detail names what was seen and what is presented.
func TestDecideRollbackRefuses(t *testing.T) {
	key := newKey(t, signature.EdDSA, "k")
	for name, list := range map[string]Allowlist{"trusted": allow(t, Policy{}, key.entry()), "known": {}} {
		in := remember(rollbackInput(t, rollbackManifest("p", "1.0.0", "2025-01-01"), list, key), Seen{Version: "2.0.0", Updated: "2026-01-01"})
		d := Decide(in)
		status := StatusValid
		if name == "known" {
			status = StatusUnknownKey
		}
		if d.Tier != TierFailed || d.ServingAllowed() || d.Determining != nil || d.SignatureStatus != status || !d.HasReason(ReasonRollbackSuspected) {
			t.Errorf("%s: %+v", name, d)
		}
		for _, want := range []string{"version 2.0.0, updated 2026-01-01", "version 1.0.0, updated 2025-01-01"} {
			if !strings.Contains(d.Detail, want) {
				t.Errorf("%s: the detail lacks %q: %s", name, want, d.Detail)
			}
		}
	}
}

// TestDecideRollbackKeepsAnotherReason: a manifest that is failed without the check has the reason it had.
func TestDecideRollbackKeepsAnotherReason(t *testing.T) {
	key, pinned := newKey(t, signature.EdDSA, "k"), newKey(t, signature.EdDSA, "acme")
	in := remember(rollbackInput(t, rollbackManifest("p", "1.0.0", ""), allow(t, Policy{}, pinned.entry("github.com/acme")), key), Seen{Version: "2.0.0"})
	if d := Decide(in); !reflect.DeepEqual(d.Reasons, []Reason{ReasonPinnedOriginKeyNotAllowlisted}) {
		t.Errorf("reasons %v", d.Reasons)
	}
}

// TestDecideRollbackNeedsAnAnswer: a caller that did not look a history up, or looked up something that cannot be
// compared, gets failed and never "first seen".
func TestDecideRollbackNeedsAnAnswer(t *testing.T) {
	key := newKey(t, signature.EdDSA, "k")
	in := rollbackInput(t, rollbackManifest("p", "1.0.0", ""), allow(t, Policy{}, key.entry()), key)
	for name, seen := range map[string]map[string]Seen{
		"no map":             nil,
		"another history":    {"0": {}},
		"a broken version":   {historiesOf(in)[0].ID: {Version: "two"}},
		"a broken date":      {historiesOf(in)[0].ID: {Version: "0.1.0", Updated: "soon"}},
		"a version too long": {historiesOf(in)[0].ID: {Version: "0.1.0-" + strings.Repeat("a", MaxVersionLength)}},
	} {
		in.Seen = seen
		if d := Decide(in); d.Tier != TierFailed || !reflect.DeepEqual(d.Reasons, []Reason{ReasonRollbackHistoryMissing}) {
			t.Errorf("%s: tier %s, reasons %v", name, d.Tier, d.Reasons)
		}
	}
	in.Model = nil
	if d := Decide(in); d.Tier != TierFailed || !d.HasReason(ReasonManifestModelMissing) {
		t.Errorf("no model: tier %s, reasons %v", d.Tier, d.Reasons)
	}
}

// TestDecideRollbackNotChecked: where the check cannot be made the decision says so, and does not reach trusted.
func TestDecideRollbackNotChecked(t *testing.T) {
	key := newKey(t, signature.EdDSA, "k")
	list := allow(t, Policy{}, key.entry())
	base := rollbackInput(t, rollbackManifest("p", "1.0.0", ""), list, key)

	unknown := base
	unknown.Origin = Origin{}
	unsigned := base
	unsigned.Envelope = NoEnvelope()
	stranger := unknown
	stranger.Allowlist = Allowlist{}
	for name, c := range map[string]struct {
		in      Input
		tier    Tier
		reasons []Reason
	}{
		"an unknown origin":                 {unknown, TierKnown, []Reason{ReasonRollbackNotChecked}},
		"an unknown origin, an unknown key": {stranger, TierKnown, []Reason{ReasonKeyNotAllowlisted}},
		"unsigned":                          {unsigned, TierUnsigned, nil},
	} {
		if len(historiesOf(c.in)) != 0 {
			t.Errorf("%s: there is no history", name)
		}
		d := Decide(c.in)
		if d.Tier != c.tier || !reflect.DeepEqual(d.Reasons, c.reasons) || d.Rollback != RecencyNotChecked || !d.HasWarning(WarningRollbackNotChecked) {
			t.Errorf("%s: tier %s, reasons %v, rollback %s, warnings %v", name, d.Tier, d.Reasons, d.Rollback, d.Warnings)
		}
	}
}

// TestHistoryIdentity: what makes two manifests members of one history. The key id does not, because the signature
// does not cover it (finding TR24), and the project does, because an origin can hold several manifests (finding TR27).
func TestHistoryIdentity(t *testing.T) {
	key, other := newKey(t, signature.EdDSA, "k"), newKey(t, signature.EdDSA, "k")
	renamed := testKey{id: "another-name", key: key.key}
	id := func(origin, project, version string, k testKey) string {
		in := rollbackInput(t, rollbackManifest(project, version, ""), Allowlist{}, k)
		in.Origin.Value = origin
		hs := historiesOf(in)
		if len(hs) != 1 || len(hs[0].ID) != 64 || hs[0].KeyID != k.id || hs[0].Presented.Version != version || hs[0].Recency != RecencyOff {
			t.Fatalf("histories %+v", hs)
		}
		return hs[0].ID
	}
	base := id(rollbackOrigin, "p", "1.0.0", key)
	for name, same := range map[string]string{
		"another version": id(rollbackOrigin, "p", "2.0.0", key),
		"another key id":  id(rollbackOrigin, "p", "1.0.0", renamed),
	} {
		if same != base {
			t.Errorf("%s must be the same history", name)
		}
	}
	for name, differs := range map[string]string{
		"another origin":  id("github.com/acme/other", "p", "1.0.0", key),
		"another key":     id(rollbackOrigin, "p", "1.0.0", other),
		"another project": id(rollbackOrigin, "q", "1.0.0", key),
	} {
		if differs == base {
			t.Errorf("%s must be another history", name)
		}
	}
	// The evidence is no part of it: a manifest that was seen under --origin is seen in the checkout too.
	in := rollbackInput(t, rollbackManifest("p", "1.0.0", ""), Allowlist{}, key)
	in.Origin.Evidence = EvidenceDerived
	if historiesOf(in)[0].ID != base {
		t.Error("another evidence class must be the same history")
	}
}

// TestDecideRollbackPerSignature: every verified signature has its own history, a newer one under one key does not
// lower the tier that another key gives, and the decision warns (findings TR3 and TR26). A revoked key has none.
func TestDecideRollbackPerSignature(t *testing.T) {
	a, b, revoked := newKey(t, signature.EdDSA, "a"), newKey(t, signature.EdDSA, "b"), newKey(t, signature.EdDSA, "gone")
	list := allow(t, Policy{}, a.entry(), b.entry(), revoked.entry())
	for name, keys := range map[string][]testKey{"a first": {a, b, revoked}, "b first": {b, revoked, a}} {
		in := rollbackInput(t, rollbackManifest("p", "1.5.0", ""), list, keys[0], keys[1:]...)
		in.Options.RevokedKeys = []RevokedKey{{KeyID: "gone"}}
		in.Seen = map[string]Seen{}
		hs := historiesOf(in)
		if len(hs) != 2 {
			t.Fatalf("%s: %d histories, want those of a and b", name, len(hs))
		}
		for _, h := range hs {
			in.Seen[h.ID] = map[string]Seen{"a": {Version: "2.0.0"}, "b": {Version: "1.0.0"}}[h.KeyID]
		}
		d := Decide(in)
		if d.Tier != TierTrusted || d.Determining.KeyID != "b" || d.Rollback != RecencyNotOlder || !d.HasWarning(WarningRollbackSuspected) {
			t.Errorf("%s: tier %s, rollback %s, warnings %v", name, d.Tier, d.Rollback, d.Warnings)
		}
		for _, h := range d.Histories() {
			if want := map[string]Recency{"a": RecencyOlder, "b": RecencyNotOlder}[h.KeyID]; h.Recency != want {
				t.Errorf("%s: %s is %s, want %s", name, h.KeyID, h.Recency, want)
			}
		}
		if d := Decide(remember(in, Seen{Version: "2.0.0"})); d.Tier != TierFailed || d.Rollback != RecencyOlder {
			t.Errorf("%s, older under both: tier %s, rollback %s", name, d.Tier, d.Rollback)
		}
	}
}

// TestSeenNeverGoesBack: once a history has a version, and through any sequence of manifests, a manifest that was once
// older than what is remembered stays older. A replay has no detour.
func TestSeenNeverGoesBack(t *testing.T) {
	versions := []string{"", "1.0.0-rc.1", "1.0.0", "1.0.0+b", "1.1.0", "2.0.0"}
	dates := []string{"", "2026-01-01", "2026-01-02", "2026-01-02T08:00:00Z", "2026-01-02T09:00:00Z", "2026-01-03"}
	var all []Seen
	for _, version := range versions {
		for _, date := range dates {
			all = append(all, Seen{Version: version, Updated: date})
		}
	}
	r := rand.New(rand.NewPCG(1, 2))
	for range 5000 {
		var s Seen
		older := map[Seen]bool{}
		for range 12 {
			next := s.Next(all[r.IntN(len(all))])
			if next != s && s != (Seen{}) && s.Compare(next) != RecencyNotOlder {
				t.Fatalf("%v was replaced by %v", s, next)
			}
			s = next
			for _, m := range all {
				switch {
				case s.Compare(m) == RecencyOlder:
					older[m] = s.Version != ""
				case older[m]:
					t.Fatalf("%v was older and is accepted after %v", m, s)
				}
			}
			if s != (Seen{}) && s.Compare(s) != RecencyNotOlder {
				t.Fatalf("%v is not accepted twice", s)
			}
		}
	}
}
