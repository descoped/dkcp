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
	for _, seed := range []string{"https://github.com/Acme/lib.git", "git@github.com:Acme/lib.git", "", "a:b", "://", "x://y@z:1/p/",
		"host:8443/p", "A.B/c.GIT/", "x://y://z", "https://https://github.com/Acme", "[::1]:8443/p", "a/b.git/.git", "\x99", "https://e?@h/p", "h/a/..git", "h/a/%2e%2E/b", "h./p", "h/a\\..\\b", "https://h:443/p", "[::1]:443", "h:0443/p", "ssh://g@h:22/p", "https://h:22/%41%2f", "g@h:%41/p", "https://\uff47ithub.com/A", "http://[::FFFF:1.2.3.4]:80/p", "https://1.2.3.4./p", "https://h/a b/caf\u00e9"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, remote string) {
		once := NormalizeOrigin(remote)
		// Encoding a byte of the path makes three of one, and nothing else grows.
		if len(once) > 3*len(remote) {
			t.Fatalf("%q grew to %q", remote, once)
		}
		for i := 0; i < len(once); i++ {
			if c := once[i]; c <= ' ' || c >= 0x7f || c >= 'A' && c <= 'Z' && !strings.Contains(once[:i], "/") {
				t.Fatalf("%q gives %q, which has the byte %q", remote, once, c)
			}
		}
		if once != "" && once[len(once)-1] == '/' {
			t.Fatalf("%q ends with a slash", once)
		}
		if strings.ContainsAny(once, "\\?#\t\r\n") || strings.HasPrefix(once, "/") {
			t.Fatalf("%q gives %q, which is not a host and a path", remote, once)
		}
		for _, segment := range strings.Split(once, "/")[1:] {
			if segment == "." || segment == ".." {
				t.Fatalf("%q gives %q, which has a dot segment", remote, once)
			}
		}
		if twice := NormalizeOrigin(once); twice != once {
			t.Fatalf("%q gives %q, and that gives %q", remote, once, twice)
		}
		// What NormalizeOrigin gives is an origin Decide accepts, with the one stated exception of a default
		// port, and then the text names a form that is accepted.
		if once != "" {
			authority, rest, _ := strings.Cut(once, "/")
			hasDefault := false
			if i := strings.LastIndex(authority, ":"); i >= 0 && !strings.HasSuffix(authority, "]") {
				hasDefault = defaultPorts[authority[i+1:]] != ""
				if hasDefault {
					authority = authority[:i]
				}
			}
			problem := originProblem(once)
			if (problem != "") != hasDefault {
				t.Fatalf("%q gives %q, and the origin check says %q", remote, once, problem)
			}
			if without := strings.TrimSuffix(authority+"/"+rest, "/"); hasDefault && originProblem(without) != "" {
				t.Fatalf("%q gives %q; without the port it is %q, refused: %s", remote, once, without, originProblem(without))
			}
		}
		// The host is the host a client of the URL contacts: where net/url reads the URL, it reads the same
		// host. NormalizeOrigin refuses more than net/url does, never the other way round with another host.
		if parsed, err := url.Parse(remote); err == nil && once != "" && parsed.Host != "" && parsed.Opaque == "" &&
			strings.Contains(remote, "://") && strings.TrimSpace(remote) == remote {
			host := strings.TrimRight(strings.ToLower(parsed.Hostname()), ".")
			if addr, err := netip.ParseAddr(host); err == nil {
				host = addr.String()
			}
			got, _, _ := strings.Cut(once, "/")
			if strings.HasPrefix(got, "[") {
				got = got[1:strings.Index(got, "]")]
			} else {
				got, _, _ = strings.Cut(got, ":")
			}
			if got != host {
				t.Fatalf("%q: the origin %q has the host %q, and net/url reads the host %q", remote, once, got, host)
			}
		}
		// A known origin from OriginOf is one Decide judges or refuses by name; it is never the unknown origin
		// for a remote that is there.
		if o := OriginOf(remote, EvidenceFetched); strings.Trim(remote, asciiSpace) != "" && !o.Known() && strings.Trim(remote, asciiSpace) != UnknownOrigin {
			t.Fatalf("%q is there and gives the unknown origin", remote)
		}
		if once != "" && !ScopeCovers(once, once) {
			t.Fatalf("%q does not cover itself", once)
		}
		if MatchServingURL(remote, []string{once}) && remote != once {
			t.Fatalf("the URL %q matches the serving entry %q", remote, once)
		}
	})
}
