package trust

import (
	"strings"
	"testing"

	"github.com/descoped/dkcp/signature"
)

// TestNormalizeOrigin: the scheme and the credentials go, the host is put in lower case, trailing slashes and a
// .git suffix go, and the path keeps its case (SPEC.md §16.2, RFC-0018 §4.1).
func TestNormalizeOrigin(t *testing.T) {
	cases := map[string]string{
		"https://github.com/Acme/lib.git":              "github.com/Acme/lib",
		"https://github.com/Acme/lib":                  "github.com/Acme/lib",
		"https://GitHub.com/Acme/lib/":                 "github.com/Acme/lib",
		"https://github.com/Acme/lib.git/":             "github.com/Acme/lib",
		"https://github.com/Acme/lib.GIT":              "github.com/Acme/lib",
		"https://user:token@github.com/Acme/lib.git":   "github.com/Acme/lib",
		"ssh://git@github.com/Acme/lib.git":            "github.com/Acme/lib",
		"git+ssh://git@github.com/Acme/lib":            "github.com/Acme/lib",
		"git@github.com:Acme/lib.git":                  "github.com/Acme/lib",
		"git@GitHub.com:Acme/lib":                      "github.com/Acme/lib",
		"github.com:Acme/lib.git":                      "github.com/Acme/lib",
		"github.com/Acme/lib":                          "",
		"  https://github.com/Acme/lib \n":             "github.com/Acme/lib",
		"https://git.acme.example:8443/team/lib.git":   "git.acme.example:8443/team/lib",
		"https://acme.example":                         "acme.example",
		"https://acme.example/":                        "acme.example",
		"https://github.com/Acme/lib.github.io":        "github.com/Acme/lib.github.io",
		"https://github.com/Acme/a@b":                  "github.com/Acme/a@b",
		"":                                             "",
		"https://":                                     "",
		"https:///path":                                "",
		"https://user@/path":                           "",
		"///":                                          "",
		"https://github.com/evil/x/../../Acme/lib":     "",
		"https://github.com/Acme/../Evil/lib":          "",
		"https://github.com/Acme/%2e%2E/Evil/lib":      "",
		"https://github.com/Acme/./lib/.":              "",
		"https://github.com/../../Acme":                "",
		"https://github.com/Acme/..git":                "",
		"https://github.com/Acme/...":                  "github.com/Acme/...",
		"https://github.com/Acme/lib?ref=main":         "github.com/Acme/lib",
		"https://github.com/Acme/lib#readme":           "github.com/Acme/lib",
		"https://evil.example?@github.com/Acme/lib":    "evil.example",
		"https://evil.example#@github.com/Acme/lib":    "evil.example",
		"evil.example?@github.com/Acme/lib":            "",
		"evil.example?@github.com:Acme/lib":            "",
		"git@github.com:Acme/lib#main":                 "",
		"https://evil.example\\@github.com/Acme/lib":   "",
		"https://github.com/Acme/x\\..\\..\\Evil":      "",
		"https://github.com/Acme/x/.\t./lib":           "",
		"https://github.com./Acme/lib":                 "github.com/Acme/lib",
		"https://github.com.:8443/Acme/lib":            "github.com:8443/Acme/lib",
		"https://git!hub.com/Acme":                     "",
		"https://[::1%25eth0]/Acme":                    "",
		"https://[]/Acme":                              "",
		"https://./Acme":                               "",
		"https://github.com//Acme/lib":                 "github.com//Acme/lib",
		"file:///home/user/checkout":                   "",
		"https://evil.example/https://github.com/Acme": "evil.example/https://github.com/Acme",
		"https://https://github.com/Acme":              "https//github.com/Acme",
		"https://github.com:/Acme/lib":                 "github.com/Acme/lib",
		"https://github.com:ssh/Acme/lib":              "",
		"https://git hub.com/Acme":                     "",
		"https://[2001:DB8::1]:8443/Acme/lib.git":      "[2001:db8::1]:8443/Acme/lib",
		"https://[2001:db8::1/Acme":                    "",
		"https://github.com/Acme/lib.git.git/":         "",
		"https://acme.git":                             "acme.git",
		"https://github.com/Acme/...git":               "",
		"https://github.com/Acme/lib/.git":             "github.com/Acme/lib",
		"https://github.com/Acme//../Evil":             "",
		"ftp://github.com/Acme/lib":                    "",
		"gopher://github.com:443/Acme/lib":             "",
		"https:/github.com/Acme/lib":                   "",
		"HTTPS:github.com/Acme/lib":                    "",
		"user:pass@github.com/Acme/lib":                "",
		"github.com:42/lib.git":                        "",
		"git@github.com:42/lib.git":                    "github.com/42/lib",
		"git@github.com:/Acme/lib.git":                 "github.com/Acme/lib",
		"a@b@github.com:Acme/lib":                      "",
		"[::1]:Acme/lib":                               "",
		"https://us%65r@github.com/Acme":               "",
		"https://a:b:c@github.com/Acme":                "",
		"https://npm.example/@acme/lib":                "npm.example/@acme/lib",
		"https://npm.example/%40acme/lib":              "",
		"https://github.com/Acme/a%5Bb":                "",
		"https://github.com/Acme/a[b]":                 "",
		"ssh://git@github.com/Acme?x":                  "",
		"git://github.com/Acme#x":                      "",
		"ssh://git@github.com:22/Acme/lib.git":         "github.com/Acme/lib",
		// A host outside ASCII gives no origin: a client maps it (here to kks.example) before it connects.
		"https://K\u212aS\u017f.example/Path": "",
	}
	for remote, want := range cases {
		if got := NormalizeOrigin(remote); got != want {
			t.Errorf("NormalizeOrigin(%q) = %q, want %q", remote, got, want)
		}
	}
}

// TestNormalizedOriginIsInNormalForm: what NormalizeOrigin gives is an origin in normal form, and the normal form
// of an origin is stable. An origin is not a remote, so NormalizeOrigin is not applied twice.
func TestNormalizedOriginIsInNormalForm(t *testing.T) {
	for _, remote := range []string{"https://GitHub.com/Acme/lib.git/", "git@github.com:Acme/lib.git", "https://acme.example",
		"https://git.acme.example:08443/team/lib.git", "https://[2001:DB8:0::1]/a%20b/caf\u00e9"} {
		once := NormalizeOrigin(remote)
		if once == "" || canonicalOrigin(once) != once {
			t.Errorf("%q: %q, in normal form %q", remote, once, canonicalOrigin(once))
		}
	}
	for value, want := range map[string]string{"GitHub.com./Acme/lib.git/": "github.com/Acme/lib", "github.com:0443/%41cme": "github.com:443/Acme",
		"github.com/Acme/../Evil": "", "git@github.com/Acme": "", "github.com/Acme?x": "", "https://github.com/Acme": "", "github.com:/Acme": ""} {
		got := canonicalOrigin(value)
		if got != want || canonicalOrigin(got) != got {
			t.Errorf("canonicalOrigin(%q) = %q, want %q; again %q", value, got, want, canonicalOrigin(got))
		}
	}
}

// TestOriginKnown: an origin is known when it has a value, the value is not the word unknown, and the evidence
// is not none.
func TestOriginKnown(t *testing.T) {
	cases := []struct {
		origin Origin
		want   bool
	}{
		{Origin{}, false},
		{Origin{Value: "github.com/Acme/lib"}, true},
		{Origin{Value: "github.com/Acme/lib", Evidence: EvidenceDerived}, true},
		{Origin{Value: "github.com/Acme/lib", Evidence: EvidenceNone}, false},
		{Origin{Evidence: EvidenceAsserted}, false},
		{Origin{Value: UnknownOrigin, Evidence: EvidenceAsserted}, false},
	}
	for _, tc := range cases {
		if got := tc.origin.Known(); got != tc.want {
			t.Errorf("%+v: Known is %v", tc.origin, got)
		}
	}
}

// TestOriginEffective: the rules see an unknown origin as the unknown origin whatever else the value holds, an
// unrecognised evidence class as derived, and corroboration only with fetched evidence.
func TestOriginEffective(t *testing.T) {
	cases := []struct {
		in, want Origin
	}{
		{Origin{}, Origin{Value: UnknownOrigin, Evidence: EvidenceNone}},
		{Origin{Value: "a.example", Evidence: EvidenceNone, Corroborated: true}, Origin{Value: UnknownOrigin, Evidence: EvidenceNone}},
		{Origin{Value: "a.example"}, Origin{Value: "a.example", Evidence: EvidenceDerived}},
		{Origin{Value: "a.example", Evidence: "attested"}, Origin{Value: "a.example", Evidence: EvidenceDerived}},
		{Origin{Value: "a.example", Evidence: EvidenceAsserted, Corroborated: true}, Origin{Value: "a.example", Evidence: EvidenceAsserted}},
		{Origin{Value: "a.example", Evidence: EvidenceFetched, Corroborated: true}, Origin{Value: "a.example", Evidence: EvidenceFetched, Corroborated: true}},
	}
	for _, tc := range cases {
		if got := tc.in.effective(); got != tc.want {
			t.Errorf("%+v: effective is %+v, want %+v", tc.in, got, tc.want)
		}
	}
}

// TestOriginEscalates: only asserted and fetched evidence satisfy a scope for the trusted tier; derived evidence
// does when the consumer allows it; none never does (C13).
func TestOriginEscalates(t *testing.T) {
	cases := []struct {
		evidence     Evidence
		plain, opted bool
	}{
		{EvidenceAsserted, true, true},
		{EvidenceFetched, true, true},
		{EvidenceDerived, false, true},
		{EvidenceNone, false, false},
		{"attested", false, false},
	}
	for _, tc := range cases {
		o := Origin{Value: "a.example", Evidence: tc.evidence}
		if o.escalates(false) != tc.plain || o.escalates(true) != tc.opted {
			t.Errorf("%s: escalates %v, and %v when derived is allowed", tc.evidence, o.escalates(false), o.escalates(true))
		}
	}
}

// TestOriginProblem: an origin value is compared with scopes only in the form NormalizeOrigin gives, and never
// with a default port. Every other value has a text that says what is wrong and names the host at most.
func TestOriginProblem(t *testing.T) {
	for _, value := range []string{"github.com/Acme/lib", "github.com", "git.acme.example:8443/team/lib", "git.acme.example:2222/team",
		"[2001:db8::1]:8443/Acme", "[2001:db8::443]/Acme", "github.com/Acme/port:443", "github.com//Acme", "github.com/ACME",
		"github.com/Acme/my%20lib", "github.com/Acme/a:b", "npm.example/@acme", "xn--bcher-kva.example/lib", "192.0.2.1/x"} {
		if problem := originProblem(value); problem != "" {
			t.Errorf("%q is refused: %s", value, problem)
		}
		if again := canonicalOrigin(value); again != value {
			t.Errorf("%q is accepted and is not in normal form (%q)", value, again)
		}
	}
	for value, want := range map[string]string{
		"GitHub.com/Acme/lib":         `on the host "github.com" is not in normal form`,
		"github.com./Acme/lib":        `on the host "github.com" is not in normal form`,
		"https://github.com/Acme/lib": `on the host "github.com" is not in normal form`,
		"git@github.com:Acme/lib.git": `on the host "github.com" is not in normal form`,
		"github.com/Acme/lib.git":     `on the host "github.com" is not in normal form`,
		"github.com/Acme/lib/":        `on the host "github.com" is not in normal form`,
		"github.com/Acme/../Evil":     "no origin can be read",
		"github.com/Acme/a%3Ab":       "no origin can be read",
		"github.com/Acme/lib.git.git": "no origin can be read",
		"github.com:/Acme":            `on the host "github.com" is not in normal form`,
		"https:/github.com/Acme":      "no origin can be read",
		" github.com/Acme":            `on the host "github.com" is not in normal form`,
		"github.com:443/Acme/lib":     `on the host "github.com" names port`,
		"github.com:443":              `on the host "github.com" names port`,
		"[2001:db8::443:1]:443/Acme":  `on the host "[2001:db8::443:1]" names port`,
		"github.com:80/Acme":          `port 80, the default port of http`,
		"git.acme.example:22/team":    `on the host "git.acme.example" names port`,
		"github.com:9418/Acme":        `port 9418, the default port of git`,
		"GitHub.com:443/Acme":         `on the host "github.com" names port`,
		"github.com:0443/Acme":        `on the host "github.com" names port`,
		"github.com/%41cme":           `on the host "github.com" is not in normal form`,
		"github.com/Acme/my lib":      `on the host "github.com" is not in normal form`,
		"github.com/Acme/caf\u00e9":   `on the host "github.com" is not in normal form`,
		"github.com/Acme/caf%c3%a9":   `on the host "github.com" is not in normal form`,
		"github.com/Acme%2flib":       "no origin can be read",
		"github.com/Acme%5C..%5CEvil": "no origin can be read",
		"github.com/Acme/a%00":        "no origin can be read",
		"github.com/Acme/100%":        "no origin can be read",
		"\uff47ithub.com/Acme":        "no origin can be read",
		"github\u3002com/Acme":        "no origin can be read",
		"127.1/x":                     "no origin can be read",
		"github.com:0/Acme":           "no origin can be read",
		"github.com/Acme?ref=main":    "no origin can be read",
		"git hub.com/Acme":            "no origin can be read",
		"github.com\\Acme":            "no origin can be read",
		"/Acme/lib":                   "no origin can be read",
		"github.com:ssh/Acme":         `on the host "github.com" is not in normal form`, // the scp-like form
	} {
		if problem := originProblem(value); !strings.Contains(problem, want) {
			t.Errorf("%q: %q, want a text with %s", value, problem, want)
		}
	}
	// The text holds nothing of the value but the host.
	for _, value := range []string{"https://github.com:22/Acme/lib.git", "GitHub.com:443/Acme", "github.com./%41cme/", "github.com/Acme/../x", "https://bot:Acme@github.com/x",
		"https://github.com/Acme?token=Acme", "bot:Acme@github.com/x", "https://bot:Acme/@github.com/x", "https://bot:Acme?@github.com/x"} {
		if problem := originProblem(value); problem == "" || strings.Contains(problem, "Acme") || strings.Contains(problem, "bot") {
			t.Errorf("%q: %s", value, problem)
		}
	}
	// NormalizeOrigin removes the default port of the URL's own scheme. The default port of another scheme
	// stays, and that origin is the one result of NormalizeOrigin that Decide refuses.
	for remote, want := range map[string]string{
		"https://github.com:443/Acme/lib.git":   "github.com/Acme/lib",
		"http://github.com:80/Acme/lib.git":     "github.com/Acme/lib",
		"ssh://git@github.com:22/Acme/lib.git":  "github.com/Acme/lib",
		"git://github.com:9418/Acme/lib.git":    "github.com/Acme/lib",
		"HTTPS://github.com:0443/Acme/lib.git":  "github.com/Acme/lib",
		"https://[2001:db8::1]:443/Acme":        "[2001:db8::1]/Acme",
		"https://github.com:8443/Acme/lib.git":  "github.com:8443/Acme/lib",
		"https://github.com:4430/Acme/lib.git":  "github.com:4430/Acme/lib",
		"git+ssh://github.com:443/Acme/lib.git": "github.com:443/Acme/lib",
		"https://github.com:22/Acme/lib.git":    "github.com:22/Acme/lib",
		"ssh://git@github.com:443/Acme/lib.git": "github.com:443/Acme/lib",
	} {
		got := NormalizeOrigin(remote)
		if got != want {
			t.Errorf("NormalizeOrigin(%q) = %q, want %q", remote, got, want)
		}
		if refused := originProblem(got) != ""; refused != (strings.Count(want, ":") == 1 && !strings.Contains(want, ":8443") && !strings.Contains(want, ":4430")) {
			t.Errorf("%q: refused %v: %s", got, refused, originProblem(got))
		}
	}
}

// TestPinSurvivesSpelling: every way to write the URL of a pinned place gives an origin the pin applies to, or
// an origin Decide refuses. An unsigned manifest there is failed, never unsigned: a second spelling that left the
// pin would let anyone serve unsigned content for a place the consumer pinned (found by review).
func TestPinSurvivesSpelling(t *testing.T) {
	k := newKey(t, signature.EdDSA, "acme")
	a := allow(t, Policy{}, k.entry("github.com/Acme"))
	for _, remote := range []string{
		"https://github.com/Acme/lib.git",
		"git@github.com:Acme/lib.git",
		"https://github.com/%41cme/lib.git",
		"https://github.com/Acme/%6Cib.git",
		"https://github.com/%41%63%6d%65/lib",
		"https://github.com/Acme%2f../Acme/lib",
		"https://\uff47ithub.com/Acme/lib.git",
		"https://github\u3002com/Acme/lib.git",
		"https://GITHUB.COM./Acme/lib.git",
		"https://github.com:443/Acme/lib.git",
		"https://github.com:0443/Acme/lib.git",
		"http://github.com:80/Acme/lib.git",
		"http://github.com:443/Acme/lib.git",
		"ssh://git@github.com:22/Acme/lib.git",
		"git://github.com:9418/Acme/lib.git",
		"https://git%68ub.com/Acme/lib.git",
		"git@github.com:%41cme/lib.git",
		"https://github.com/./Acme/x/%2e%2e/lib",
		"https:/github.com/Acme/lib.git",
		"https:github.com/Acme/lib.git",
		"git+ssh://git@github.com:22/Acme/lib.git",
		"ssh+git://git@github.com/Acme/lib.git",
		// The third review.
		"https://github.com/Acme/...git",
		"https://github.com/Acme/..%2Egit/",
		"HTTP:/github.com/Acme/lib.git",
		"https:/\uff47ithub.com/Acme/lib",
		"https:git@GitHub.com/Acme",
		"user:pass@github.com/Acme/lib",
		"x:1a@github.com/Acme/lib.git",
		"https://github.com/Evil//../Acme/lib",
		"https://github.com/Acme/a%3Ab",
		"github.com/Acme/lib",
		"github.com:Acme/lib.git",
	} {
		for _, evidence := range []Evidence{EvidenceFetched, EvidenceDerived, EvidenceAsserted} {
			origin := OriginOf(remote, evidence)
			d := Decide(Input{Manifest: []byte(plain), Envelope: NoEnvelope(), Allowlist: a, Origin: origin})
			if d.Tier != TierFailed {
				t.Errorf("%s (%s): the origin %q is tier %s, pinned %v; want failed", remote, evidence, origin.Value, d.Tier, d.Pinned)
			}
			// A spelling that is read gives the pinned origin; one that is not read is refused by name.
			if normal := NormalizeOrigin(remote); (normal == "") != d.HasReason(ReasonOriginNotNormalized) && !strings.Contains(normal, ":") {
				t.Errorf("%s (%s): normal form %q, reasons %v", remote, evidence, normal, d.Reasons)
			}
		}
	}
	// Away from the pinned place the manifest is unsigned, so the test above does not pass by refusing everything.
	if d := Decide(Input{Manifest: []byte(plain), Envelope: NoEnvelope(), Allowlist: a, Origin: OriginOf("https://github.com/Other/lib.git", EvidenceFetched)}); d.Tier != TierUnsigned {
		t.Errorf("another place: %s %v", d.Tier, d.Reasons)
	}
}

// TestOriginOf: a URL gives its origin, no URL gives the unknown origin, and a URL that cannot be read is
// marked, so that Decide refuses it instead of treating the manifest as one with no origin. The URL is not kept.
func TestOriginOf(t *testing.T) {
	if got := OriginOf(" https://GitHub.com/Acme/lib.git\n", EvidenceDerived); got != (Origin{Value: "github.com/Acme/lib", Evidence: EvidenceDerived}) {
		t.Errorf("a URL: %+v", got)
	}
	for _, remote := range []string{"", " \t", "\n"} {
		if got := OriginOf(remote, EvidenceFetched); got.Known() {
			t.Errorf("%q: %+v is a known origin", remote, got)
		}
	}
	for _, remote := range []string{"https://\uff47ithub.com/Acme", "https://github.com/Acme/100%", "git@github.com:%41cme/lib", "https://unknown", "https://127.1/x", "a\\b", "unknown",
		"github.com/Acme/lib", "git.corp:8443/Acme/lib", "https://github.com/Acme/../Evil"} {
		got := OriginOf(remote, EvidenceFetched)
		if !got.Known() || got.Value != RefusedOrigin || strings.Contains(got.unreadable, remote) && remote != "unknown" {
			t.Errorf("%q: %+v, want an origin that is refused and does not hold the URL", remote, got)
		}
		// The value alone is refused too, for a caller that copies it.
		if d := Decide(Input{Manifest: []byte(plain), Envelope: NoEnvelope(), Origin: asserted(got.Value)}); !d.HasReason(ReasonOriginNotNormalized) {
			t.Errorf("%q: the value %q gives %s %v", remote, got.Value, d.Tier, d.Reasons)
		}
		if d := Decide(Input{Manifest: []byte(plain), Envelope: NoEnvelope(), Origin: got}); !d.HasReason(ReasonOriginNotNormalized) {
			t.Errorf("%q: %s %v", remote, d.Tier, d.Reasons)
		}
		// The class none does not turn a remote that is there into the unknown origin.
		if none := OriginOf(remote, EvidenceNone); !none.Known() || none.Evidence != EvidenceDerived {
			t.Errorf("%q with evidence none: %+v", remote, none)
		}
	}
}
