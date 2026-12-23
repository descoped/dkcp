package trust

import (
	"strings"
	"testing"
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
		"github.com/Acme/lib":                          "github.com/Acme/lib",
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
		"https://github.com/evil/x/../../Acme/lib":     "github.com/Acme/lib",
		"https://github.com/Acme/../Evil/lib":          "github.com/Evil/lib",
		"https://github.com/Acme/%2e%2E/Evil/lib":      "github.com/Evil/lib",
		"https://github.com/Acme/./lib/.":              "github.com/Acme/lib",
		"https://github.com/../../Acme":                "github.com/Acme",
		"https://github.com/Acme/..git":                "github.com/Acme",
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
		"https://github.com/Acme/lib.git.git/":         "github.com/Acme/lib",
		"https://acme.git":                             "acme.git",
		"https://K\u212aS\u017f.example/Path":          "k\u212as\u017f.example/Path",
	}
	for remote, want := range cases {
		if got := NormalizeOrigin(remote); got != want {
			t.Errorf("NormalizeOrigin(%q) = %q, want %q", remote, got, want)
		}
	}
}

// TestNormalizeOriginIsStable: normalising an origin again changes nothing.
func TestNormalizeOriginIsStable(t *testing.T) {
	for _, remote := range []string{"https://GitHub.com/Acme/lib.git/", "git@github.com:Acme/lib.git", "acme.example",
		"https://git.acme.example:8443/team/lib.git"} {
		once := NormalizeOrigin(remote)
		if twice := NormalizeOrigin(once); twice != once {
			t.Errorf("%q: %q, then %q", remote, once, twice)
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
// with port 443. Every other value has a text that says what is wrong and, where there is one, the form to use.
func TestOriginProblem(t *testing.T) {
	for _, value := range []string{"github.com/Acme/lib", "github.com", "git.acme.example:8443/team/lib", "git.acme.example:22/team",
		"[2001:db8::1]:8443/Acme", "[2001:db8::443]/Acme", "github.com/Acme/port:443", "github.com//Acme", "github.com/ACME"} {
		if problem := originProblem(value); problem != "" {
			t.Errorf("%q is refused: %s", value, problem)
		}
		if again := NormalizeOrigin(value); again != value {
			t.Errorf("%q is accepted and is not what NormalizeOrigin gives (%q)", value, again)
		}
	}
	for value, want := range map[string]string{
		"GitHub.com/Acme/lib":         `"github.com/Acme/lib"`,
		"github.com./Acme/lib":        `"github.com/Acme/lib"`,
		"https://github.com/Acme/lib": `"github.com/Acme/lib"`,
		"git@github.com:Acme/lib.git": `"github.com/Acme/lib"`,
		"github.com/Acme/lib.git":     `"github.com/Acme/lib"`,
		"github.com/Acme/lib/":        `"github.com/Acme/lib"`,
		"github.com/Acme/../Evil":     `"github.com/Evil"`,
		" github.com/Acme":            `"github.com/Acme"`,
		"github.com:443/Acme/lib":     `give the origin as "github.com/Acme/lib"`,
		"github.com:443":              `give the origin as "github.com"`,
		"[2001:db8::443:1]:443/Acme":  `give the origin as "[2001:db8::443:1]/Acme"`,
		"github.com/Acme?ref=main":    "no origin can be read",
		"git hub.com/Acme":            "no origin can be read",
		"github.com\\Acme":            "no origin can be read",
		"/Acme/lib":                   "no origin can be read",
		"github.com:ssh/Acme":         `"github.com/ssh/Acme"`, // the scp-like form
	} {
		if problem := originProblem(value); !strings.Contains(problem, want) {
			t.Errorf("%q: %q, want a text with %s", value, problem, want)
		}
	}
	// What NormalizeOrigin gives for a URL with the default port written out is kept as its own origin, and is
	// the one result of NormalizeOrigin that Decide refuses.
	if got := NormalizeOrigin("https://github.com:443/Acme/lib.git"); got != "github.com:443/Acme/lib" || originProblem(got) == "" {
		t.Errorf("%q, problem %q", got, originProblem(got))
	}
}
