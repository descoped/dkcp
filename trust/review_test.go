package trust

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/signature"
)

// TestOriginIsTheHostThatWasContacted: a URL written so that another host's name appears after an "@", or so
// that its path leaves a scope through dot segments, never gives an origin that a scope of the other host or of
// the other path covers. A manifest signed by Acme and fetched from elsewhere stays out of Acme's scope.
func TestOriginIsTheHostThatWasContacted(t *testing.T) {
	m := []byte(plain)
	k := newKey(t, signature.EdDSA, "acme")
	a := allow(t, Policy{}, k.entry("github.com/Acme"))
	envelope := EnvelopeBytes(sign(t, m, k))
	for _, url := range []string{
		"https://evil.example/Acme/lib",
		"https://evil.example?@github.com/Acme/lib",
		"https://evil.example#@github.com/Acme/lib",
		"https://evil.example\\@github.com/Acme/lib",
		"evil.example?@github.com/Acme/lib",
		"git@evil.example:x?@github.com/Acme/lib",
		"https://github.com/Acme/../Evil/lib",
		"https://github.com/Acme/%2e%2e/Evil/lib",
		"https://github.com/Acme/x\\..\\..\\Evil/lib",
		"https://github.com/Acme/x/.\t./../Evil/lib",
	} {
		origin := NormalizeOrigin(url)
		d := Decide(Input{Manifest: m, Envelope: envelope, Allowlist: a, Origin: Origin{Value: origin, Evidence: EvidenceFetched}})
		wantDecision(t, d, TierKnown, ReasonKeyOutOfScope)
		if d.Pinned {
			t.Errorf("%s: the origin %q is pinned by Acme's scope", url, origin)
		}
	}
	// The spellings of the real place are all inside the scope.
	for _, url := range []string{"https://github.com/Acme/lib", "https://github.com./Acme/lib.git", "https://github.com/Evil/../Acme/lib",
		"https://GitHub.com/Acme/lib?ref=main#top", "git@github.com:Acme/lib.git"} {
		d := Decide(Input{Manifest: m, Envelope: envelope, Allowlist: a, Origin: Origin{Value: NormalizeOrigin(url), Evidence: EvidenceFetched}})
		wantDecision(t, d, TierTrusted)
	}
}

// TestDanglingLinkIsNotAMissingFile: an allowlist or an envelope that is a symbolic link to nothing exists and
// cannot be read. It is refused; it is not the state of having no allowlist or no envelope.
func TestDanglingLinkIsNotAMissingFile(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{AllowlistFileName, "knowledge.yaml.sig"} {
		if err := os.Symlink(filepath.Join(dir, "not-mounted", name), filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	root := openRoot(t, dir)
	a, ds := ReadAllowlist(root, AllowlistFileName)
	if a.Valid() || a.InvalidCode() != CodeAllowlistUnreadable {
		t.Errorf("allowlist: valid %v, code %q, diagnostics %v", a.Valid(), a.InvalidCode(), ds)
	}
	d := Decide(Input{Manifest: []byte(plain), Envelope: ReadEnvelope(root, "knowledge.yaml")})
	wantDecision(t, d, TierFailed, ReasonEnvelopeUnreadable)
}

// TestAllowlistDiagnosticsAreBounded: a small file whose entries share one long list of domains through an
// alias gives at most MaxAllowlistDiagnostics diagnostics and a note that the list was cut, and an error that
// comes after the list is full still refuses the allowlist.
func TestAllowlistDiagnosticsAreBounded(t *testing.T) {
	var b strings.Builder
	b.WriteString("x-domains: &d [")
	for i := 0; i < 200; i++ {
		fmt.Fprintf(&b, "\"A%d/\", ", i)
	}
	b.WriteString("]\nkeys:\n")
	for i := 0; i < 200; i++ {
		fmt.Fprintf(&b, "  - {key_id: k%d, public_key: x, scope: {domains: *d}}\n", i)
	}
	text := strings.Replace(b.String(), "x-domains: &d", "policy: {note: &d", 1)
	text = strings.Replace(text, "]\nkeys:", "]}\nkeys:", 1)

	start := time.Now()
	a, ds := ParseAllowlist([]byte(text))
	if !a.Valid() {
		t.Fatalf("refused: %v", codes(ds)[:3])
	}
	if len(ds) > MaxAllowlistDiagnostics+1 || !diag.Has(ds, diag.DiagnosticsTruncated) {
		t.Errorf("%d diagnostics, truncated note: %v", len(ds), diag.Has(ds, diag.DiagnosticsTruncated))
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("parsing took %s", elapsed)
	}

	// The same file with a duplicate key id as its last entry: the error arrives when the list is full.
	a, ds = ParseAllowlist([]byte(text + "  - {key_id: k0, public_key: y}\n"))
	if a.Valid() || !diag.HasErrors(ds) || len(a.Keys()) != 0 {
		t.Errorf("an error after %d diagnostics did not refuse the allowlist", len(ds))
	}
	if d := Decide(Input{Manifest: []byte(plain), Envelope: NoEnvelope(), Allowlist: a}); d.Tier != TierFailed {
		t.Errorf("tier %s", d.Tier)
	}
}

// TestNewAllowlistDecidesUsabilityAgain: a key taken from one allowlist and changed is judged again, so an
// entry whose key was replaced by text that is no key is not usable.
func TestNewAllowlistDecidesUsabilityAgain(t *testing.T) {
	keys := allow(t, Policy{}, Key{KeyID: "k", PublicKey: fixtureKey}).Keys()
	if !keys[0].Usable() {
		t.Fatal("the entry is not usable to begin with")
	}
	keys[0].PublicKey = "garbage"
	a, ds := NewAllowlist(keys, Policy{})
	if a.Keys()[0].Usable() || !diag.Has(ds, CodeAllowlistPublicKeyEncoding) || a.match("k", signature.EdDSA, "garbage") != nil {
		t.Errorf("usable %v, diagnostics %v", a.Keys()[0].Usable(), codes(ds))
	}
}

// TestLoadWithTheLargestLimit: a limit of the largest int64, the usual way to say "no limit", still returns the
// content.
func TestLoadWithTheLargestLimit(t *testing.T) {
	root, _ := contentDir(t)
	hashed := unitOf(t, "path: doc.md\ncontent_hash:\n  algorithm: sha256\n  value: \""+sha("# Document\n")+"\"")
	for _, unit := range []*manifest.Unit{unitOf(t, "path: doc.md"), hashed} {
		for _, limit := range []int64{math.MaxInt64, math.MaxInt64 - 1} {
			data, got := trusted.Load(context.Background(), root, unit, ServeOptions{MaxContentSize: limit})
			if string(data) != "# Document\n" || got.Outcome != Served {
				t.Errorf("limit %d: %q, %+v", limit, data, got)
			}
		}
	}
}

// TestCapExpiredWithUnreadableTemporal: with CapExpired set, a temporal block that is written and cannot be read
// caps the tier, as a valid_until that cannot be read does.
func TestCapExpiredWithUnreadableTemporal(t *testing.T) {
	k := newKey(t, signature.EdDSA, "k")
	for _, block := range []string{"temporal: [1]\n", "temporal: nonsense\n"} {
		text := plain + block
		model, _ := parseLenient(t, text)
		d := Decide(Input{Manifest: []byte(text), Envelope: EnvelopeBytes(sign(t, []byte(text), k)), Model: model,
			Allowlist: allow(t, Policy{}, k.entry()), Now: time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC), Options: Options{CapExpired: true}})
		wantDecision(t, d, TierKnown, ReasonManifestExpired)
	}
}

// TestClosedRootIsUnreadable: a root that was closed refuses every unit as unreadable, not as a path that
// leaves the root.
func TestClosedRootIsUnreadable(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root.Close()
	u := unitOf(t, "path: doc.md")
	if got := unsigned.ForUnit(context.Background(), root, u, ServeOptions{}); got.Outcome != Refused || got.Code != integrity.CodeUnreadable {
		t.Errorf("ForUnit: %+v", got)
	}
	if data, got := unsigned.Load(context.Background(), root, u, ServeOptions{}); data != nil || got.Code != integrity.CodeUnreadable {
		t.Errorf("Load: %+v", got)
	}
}
