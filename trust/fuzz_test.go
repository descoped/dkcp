package trust

import (
	"net/netip"
	"net/url"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/signature"
)

// FuzzParseAllowlist: for any bytes, the parser returns without a panic, and what it returns holds together: a
// refused allowlist has an error and holds nothing; a usable entry has a key id, a registered algorithm and a
// key in that algorithm's encoding; and no two entries share a key id.
func FuzzParseAllowlist(f *testing.F) {
	seeds := []string{
		"",
		"keys: []\n",
		"version: 1\npolicy:\n  require_quantum_safe: true\nkeys:\n  - key_id: k\n    algorithm: EdDSA\n    public_key: " + fixtureKey + "\n    scope:\n      domains: [\"github.com/Acme\"]\n",
		"keys:\n  - key_id: k\n    public_key: " + fixtureKey + "\n  - key_id: k\n    public_key: " + fixtureKey + "\n",
		"keys:\n  - key_id: 2026\n    algorithm: ML-DSA-65-Ed25519\n    public_key: x\n    scope: [a]\n",
		"policy: {require_quantum_safe: yes}\n",
		"keys: &a [*a]\n",
		"keys:\n  - <<: {key_id: k}\n    public_key: x\n",
		"- a\n- b\n",
		"\ufeffkeys: []\n",
		"keys:\n  - key_id: k\n    public_key: !!binary aGVsbG8=\n    scope: {domains: [\"\"]}\n",
		"keys: {a: {b: {c: {d: {e: {f: 1}}}}}}\n",
	}
	for _, seed := range seeds {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		a, ds := ParseAllowlist(data)
		if a.Valid() != (a.InvalidCode() == "") {
			t.Fatalf("Valid is %v with the code %q", a.Valid(), a.InvalidCode())
		}
		if a.Valid() == diag.HasErrors(ds) {
			t.Fatalf("Valid is %v and the diagnostics are %v", a.Valid(), ds)
		}
		keys := a.Keys()
		if !a.Valid() {
			if len(keys) != 0 || a.Policy() != (Policy{}) || a.HasScopes() || !diag.Has(ds, a.InvalidCode()) {
				t.Fatalf("a refused allowlist holds something, or its code is not in %v", ds)
			}
			if d := Decide(Input{Envelope: NoEnvelope(), Allowlist: a}); d.Tier != TierFailed {
				t.Fatalf("a refused allowlist gives the tier %s", d.Tier)
			}
			return
		}
		if len(keys) > MaxAllowlistKeys {
			t.Fatalf("%d keys", len(keys))
		}
		seen := map[string]bool{}
		for _, k := range keys {
			if k.KeyID != "" {
				if seen[k.KeyID] {
					t.Fatalf("the key id %q is on the list twice", k.KeyID)
				}
				seen[k.KeyID] = true
			}
			if k.Usable() {
				if k.KeyID == "" || !signature.ValidPublicKey(k.Algorithm, k.PublicKey) {
					t.Fatalf("a usable entry that can match nothing sound: %+v", k)
				}
				if got := a.match(k.KeyID, k.Algorithm, k.PublicKey); got == nil || got.KeyID != k.KeyID {
					t.Fatalf("a usable entry does not match itself: %+v", k)
				}
			} else if a.match(k.KeyID, k.Algorithm, k.PublicKey) != nil {
				t.Fatalf("an entry that is not usable matches: %+v", k)
			}
			if !k.HasScope && len(k.Domains) != 0 {
				t.Fatalf("domains without a scope: %+v", k)
			}
			for _, domain := range k.Domains {
				if domain == "" {
					t.Fatalf("an empty scope domain: %+v", k)
				}
			}
		}
		// The second parse of the same bytes gives the same answer.
		b, _ := ParseAllowlist(data)
		if b.Valid() != a.Valid() || len(b.Keys()) != len(keys) || b.Policy() != a.Policy() {
			t.Fatal("two parses of the same bytes differ")
		}
	})
}

// FuzzNormalizeOrigin: for any text the result is no longer than the input, has no trailing slash, and is
// stable under a second normalisation.
func FuzzNormalizeOrigin(f *testing.F) {
	for _, seed := range []string{"https://github.com/Acme/lib.git", "git@github.com:Acme/lib.git", "", "a:b", "://", "ssh://y@z:1/p/",
		"host:8443/p", "A.B/c.GIT/", "x://y://z", "https://https://github.com/Acme", "[::1]:8443/p", "https://a/b.git/.git", "\x99", "https://e?@h/p",
		"https://h/a/..git", "https://h/a/%2e%2E/b", "https://h./p", "https://h/a\\..\\b", "https://h:443/p", "[::1]:443", "h:0443/p", "ssh://g@h:22/p",
		"https://h:22/%41%2f", "g@h:%41/p", "https://\uff47ithub.com/A", "http://[::FFFF:1.2.3.4]:80/p", "https://1.2.3.4./p", "https://h/a b/caf\u00e9",
		"https:/h/p", "u:p@h/p", "ssh://[e]:@h/p", "ssh://e%2Fx@h/p", "git@h:a/x@[e]:r.git", "ssh://g@h/a#b", "https://h/%40a/...git", "https://h/a//../b",
		"file://h/p", "h/p", "H.:08443/%41/", "git+ssh://g@h/p.git/"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, remote string) {
		once := NormalizeOrigin(remote)
		// Encoding a byte of the path makes three of one, and nothing else grows.
		if len(once) > 3*len(remote) {
			t.Fatalf("%q grew to %q", remote, once)
		}
		authority, rest, _ := strings.Cut(once, "/")
		if once != "" {
			// An origin is a lower-case ASCII host and a path, in printable ASCII, with nothing a client could
			// read as another host or another path.
			for i := 0; i < len(once); i++ {
				if c := once[i]; c <= ' ' || c >= 0x7f || strings.IndexByte("\\?#[]", c) >= 0 && i >= len(authority) {
					t.Fatalf("%q gives %q, which has the byte %q", remote, once, c)
				}
			}
			if authority == "" || authority != asciiLower(authority) || strings.ContainsAny(authority, "@%?#\\") {
				t.Fatalf("%q gives %q, with the authority %q", remote, once, authority)
			}
			if strings.HasSuffix(once, "/") || hasDotGit(once) && rest != "" {
				t.Fatalf("%q gives %q, which ends with a slash or .git", remote, once)
			}
			for _, segment := range strings.Split(rest, "/") {
				if segment == "." || segment == ".." {
					t.Fatalf("%q gives %q, which has a dot segment", remote, once)
				}
			}
			// It is in normal form, and the normal form is stable.
			if again := canonicalOrigin(once); again != once {
				t.Fatalf("%q gives %q, whose normal form is %q", remote, once, again)
			}
			if !ScopeCovers(once, once) {
				t.Fatalf("%q does not cover itself", once)
			}
			// Decide accepts it as it is, with the one stated exception of a default port, and then the text
			// names a form that is accepted.
			hasDefault, host := false, authority
			if i := strings.LastIndex(authority, ":"); i >= 0 && !strings.HasSuffix(authority, "]") {
				if hasDefault = defaultPorts[authority[i+1:]] != ""; hasDefault {
					host = authority[:i]
				}
			}
			problem := originProblem(once)
			if (problem != "") != hasDefault {
				t.Fatalf("%q gives %q, and the origin check says %q", remote, once, problem)
			}
			if without := strings.TrimSuffix(host+"/"+rest, "/"); hasDefault && originProblem(without) != "" {
				t.Fatalf("%q gives %q; without the port it is %q, refused: %s", remote, once, without, originProblem(without))
			}
		}
		// The normal form of any text, read as an origin value, is stable too.
		if value := canonicalOrigin(remote); value != "" && canonicalOrigin(value) != value {
			t.Fatalf("the origin value %q has the normal form %q, and that has %q", remote, value, canonicalOrigin(value))
		}
		// The host is the host a client of the URL contacts: where net/url reads the URL, it reads the same
		// host. NormalizeOrigin refuses more than net/url does, never the other way round with another host.
		if parsed, err := url.Parse(remote); err == nil && once != "" && parsed.Host != "" && parsed.Opaque == "" &&
			strings.Contains(remote, "://") && strings.TrimSpace(remote) == remote {
			host := strings.TrimRight(strings.ToLower(parsed.Hostname()), ".")
			if addr, err := netip.ParseAddr(host); err == nil {
				host = addr.Unmap().String()
			}
			got := authority
			if strings.HasPrefix(got, "[") {
				got = got[1:strings.Index(got, "]")]
			} else {
				got, _, _ = strings.Cut(got, ":")
			}
			if got != host {
				t.Fatalf("%q: the origin %q has the host %q, and net/url reads the host %q", remote, once, got, host)
			}
			// And the path is the path net/url reads, when that path has nothing to resolve.
			if want := strings.TrimRight(parsed.Path, "/"); !strings.Contains(want, "/.") && !hasDotGit(want) && !strings.ContainsAny(want, "%") {
				if unescaped, err := url.PathUnescape(rest); err != nil || "/"+unescaped != want && unescaped != want {
					t.Fatalf("%q: the origin %q has the path %q, and net/url reads %q", remote, once, unescaped, want)
				}
			}
		}
		// A remote that is there never gives the unknown origin, and one that cannot be read is refused.
		o := OriginOf(remote, EvidenceFetched)
		if there := strings.Trim(remote, asciiSpace) != ""; there != o.Known() {
			t.Fatalf("%q: known %v", remote, o.Known())
		}
		if o.Known() && once == "" {
			if d := Decide(Input{Manifest: []byte("x"), Envelope: NoEnvelope(), Origin: o}); !d.HasReason(ReasonOriginNotNormalized) {
				t.Fatalf("%q gives no origin, and the decision is %s %v", remote, d.Tier, d.Reasons)
			}
		}
	})
}
