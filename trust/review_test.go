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

// TestOriginIsTheHostThatWasContacted: a URL that reaches another place than a scope names never gives an origin
// inside the scope. A manifest signed by Acme's scoped key and fetched from elsewhere is known at the other
// place, or failed when the URL is one that two clients read as two places. It is never trusted. Each URL here
// was found by a review: a host that ends before a "?" or "#", dot segments, a ".git" that leaves a dot segment,
// a port that git reads as a path, and the places where git takes another host than a URL parser.
func TestOriginIsTheHostThatWasContacted(t *testing.T) {
	m := []byte(plain)
	k := newKey(t, signature.EdDSA, "acme")
	envelope := EnvelopeBytes(sign(t, m, k))
	for _, tc := range []struct {
		scope, url string
		want       Tier
	}{
		{"github.com/Acme", "https://evil.example/Acme/lib", TierKnown},
		{"github.com/Acme", "https://evil.example?@github.com/Acme/lib", TierKnown},
		{"github.com/Acme", "https://evil.example#@github.com/Acme/lib", TierKnown},
		{"github.com/Acme", "https://github.com/Acme.git/x", TierKnown},
		{"github.com/Acme", "https://evil.example\\@github.com/Acme/lib", TierFailed},
		{"github.com/Acme", "evil.example?@github.com/Acme/lib", TierFailed},
		{"github.com/Acme", "git@evil.example:x?@github.com/Acme/lib", TierFailed},
		// Dot segments: resolved by some clients, sent by others, and merged with slashes by some servers.
		{"github.com/Acme", "https://github.com/Acme/../Evil/lib", TierFailed},
		{"github.com/Acme", "https://github.com/Acme/%2e%2e/Evil/lib", TierFailed},
		{"github.com/Acme", "https://github.com/Acme/x\\..\\..\\Evil/lib", TierFailed},
		{"github.com/Acme", "https://github.com/Acme/x/.\t./../Evil/lib", TierFailed},
		{"github.com/Acme", "https://github.com/Acme//../Evil/lib", TierFailed},
		{"github.com/Acme", "https://github.com/Acme.git/x/...git", TierFailed},
		// git reads the path 8443/Acme/lib.git on the ssh service, not port 8443.
		{"git.corp:8443/Acme", "git.corp:8443/Acme/lib.git", TierFailed},
		{"git.corp:8443/Acme", "git.corp:8443/Acme/lib", TierFailed},
		// git takes another host than a URL parser.
		{"github.com/Acme", "ssh://[evil.example]:@github.com/Acme/lib.git", TierFailed},
		{"github.com/Acme", "ssh://x@[evil.example]:@github.com/Acme/lib.git", TierFailed},
		{"github.com/Acme", "ssh://evil.example%2Fx@github.com/Acme/lib.git", TierFailed},
		{"github.com/Acme", "git://evil.example%2F@github.com/Acme/lib.git", TierFailed},
		{"github.com/Acme", "ssh://git@github.com/Acme/x@[evil.example]/repo.git", TierFailed},
		{"github.com/Acme", "git@github.com:Acme/x@[evil.example]:repo.git", TierFailed},
		{"github.com/Acme", "ssh://git@github.com/Acme#evil.git", TierFailed},
		{"github.com/Acme", "ssh://git@github.com/Acme?/../Evil/repo.git", TierFailed},
		// A local path to git.
		{"github.com/Acme", "file://github.com/Acme/lib", TierFailed},
		{"github.com/Acme", "github.com/Acme/lib", TierFailed},
	} {
		origin := OriginOf(tc.url, EvidenceFetched)
		d := Decide(Input{Manifest: m, Envelope: envelope, Allowlist: allow(t, Policy{}, k.entry(tc.scope)), Origin: origin})
		switch {
		case d.Tier != tc.want:
			t.Errorf("%s: the origin %q is tier %s with %v, want %s", tc.url, origin.Value, d.Tier, d.Reasons, tc.want)
		case tc.want == TierKnown && (!d.HasReason(ReasonKeyOutOfScope) || d.Pinned):
			t.Errorf("%s: reasons %v, pinned %v", tc.url, d.Reasons, d.Pinned)
		case tc.want == TierFailed && !d.HasReason(ReasonOriginNotNormalized):
			t.Errorf("%s: reasons %v", tc.url, d.Reasons)
		}
	}
	// The spellings of the real place are all inside the scope.
	a := allow(t, Policy{}, k.entry("github.com/Acme"))
	for _, url := range []string{"https://github.com/Acme/lib", "https://github.com./Acme/lib.git", "https://user:token@github.com:443/Acme/lib/",
		"https://GitHub.com/Acme/lib?ref=main#top", "git@github.com:Acme/lib.git", "ssh://git@github.com:22/Acme/lib.git", "https://github.com/%41cme/lib/.git"} {
		d := Decide(Input{Manifest: m, Envelope: envelope, Allowlist: a, Origin: OriginOf(url, EvidenceFetched)})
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

// TestAllowlistDiagnosticsAreBounded: an allowlist gives at most MaxAllowlistDiagnostics diagnostics and a note
// that the list was cut, and an error that comes after the list is full still refuses the allowlist.
func TestAllowlistDiagnosticsAreBounded(t *testing.T) {
	bounded := func(what string, ds []diag.Diagnostic) {
		t.Helper()
		if len(ds) > MaxAllowlistDiagnostics+1 || !diag.Has(ds, diag.DiagnosticsTruncated) {
			t.Errorf("%s: %d diagnostics, truncated note: %v", what, len(ds), diag.Has(ds, diag.DiagnosticsTruncated))
		}
	}

	// A small file whose entries share one long list of refused domains through an alias: 40,000 errors.
	var b strings.Builder
	b.WriteString("policy: {note: &d [")
	for i := 0; i < 200; i++ {
		fmt.Fprintf(&b, "\"A%d/\", ", i)
	}
	b.WriteString("]}\nkeys:\n")
	for i := 0; i < 200; i++ {
		fmt.Fprintf(&b, "  - {key_id: k%d, public_key: x, scope: {domains: *d}}\n", i)
	}
	start := time.Now()
	a, ds := ParseAllowlist([]byte(b.String()))
	if a.Valid() {
		t.Error("domains that no origin has did not refuse the allowlist")
	}
	bounded("aliased domains", ds)
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("parsing took %s", elapsed)
	}

	// More warnings than the limit: two for each entry, a key in the wrong encoding and a scope with no domains.
	b.Reset()
	b.WriteString("keys:\n")
	for i := 0; i < MaxAllowlistDiagnostics*3/4; i++ {
		fmt.Fprintf(&b, "  - {key_id: k%d, public_key: x, scope: {domains: []}}\n", i)
	}
	a, ds = ParseAllowlist([]byte(b.String()))
	if !a.Valid() {
		t.Fatalf("refused: %v", codes(ds)[:3])
	}
	bounded("warnings", ds)

	// The same file with a duplicate key id as its last entry: the error arrives when the list is full.
	a, ds = ParseAllowlist([]byte(b.String() + "  - {key_id: k0, public_key: y}\n"))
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
			data, got := of(trusted, unit).Load(context.Background(), root, unit, ServeOptions{MaxContentSize: limit})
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
	if got := of(unsigned, u).ForUnit(context.Background(), root, u, ServeOptions{}); got.Outcome != Refused || got.Code != integrity.CodeUnreadable {
		t.Errorf("ForUnit: %+v", got)
	}
	if data, got := of(unsigned, u).Load(context.Background(), root, u, ServeOptions{}); data != nil || got.Code != integrity.CodeUnreadable {
		t.Errorf("Load: %+v", got)
	}
}
