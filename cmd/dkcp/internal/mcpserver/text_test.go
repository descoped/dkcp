package mcpserver

import (
	"strings"
	"testing"
	"unicode"
)

// TestClean pins which characters are removed, which become a space and
// which are kept.
func TestClean(t *testing.T) {
	for _, tt := range []struct{ name, in, want string }{
		{"plain text", "How do I deploy?", "How do I deploy?"},
		{"text beyond ASCII", "blåbær 日本語 עברית", "blåbær 日本語 עברית"},
		{"C0 and C1 controls", "a\nb\x1bc\u0085d\x7fe", "a b c d e"},
		{"line and paragraph separator", "a\u2028b\u2029c", "a b c"},
		{"bytes that are not UTF-8", "a\xffb\ufffdc", "a b c"},
		{"directional marks", "a\u200e\u200f\u061c\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069b", "ab"},
		{"zero width", "a\u200b\u200c\u200d\u2060\ufeffb", "ab"},
		{"soft hyphen", "a\u00adb", "ab"},
		{"the tag block, assigned or not", "a\U000e0000\U000e0001\U000e0002\U000e0020\U000e0041\U000e007fb", "ab"},
		{"shown as nothing", "a\u034f\u115f\u1160\u17b4\u3164\uffa0b", "ab"},
		{"variation selectors", "a\ufe0f\U000e0100b", "ab"},
		{"only invisible characters", "\u202e\u200b", ""},
		{"space at the ends", " \n a \t", "a"},
	} {
		if got := clean(tt.in, 100); got != tt.want {
			t.Errorf("%s: clean(%+q) = %+q, want %+q", tt.name, tt.in, got, tt.want)
		}
	}
	// A cut counts what is shown, not what is removed.
	if got := clean("ab\u200bc", 3); got != "abc" {
		t.Errorf("at the limit: %q", got)
	}
	if got := clean("abcd", 3); got != "abc..." {
		t.Errorf("one over the limit: %q", got)
	}
	// Every character of the categories the rule names is gone.
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) && strings.ContainsRune(clean("a"+string(r)+"b", 9), r) {
			t.Errorf("clean keeps %U", r)
		}
	}
}

// TestMIMEType pins the grammar of a MIME type and its length limit.
func TestMIMEType(t *testing.T) {
	atLimit := "a/" + strings.Repeat("b", maxMIMETypeBytes-2)
	for in, want := range map[string]string{
		"":                             "text/plain",
		"text/markdown":                "text/markdown",
		"Text/HTML":                    "text/html",
		"text/plain; charset=utf-8":    "text/plain",
		"text/plain;\nanything at all": "text/plain",
		"application/vnd.a+json":       "application/vnd.a+json",
		atLimit:                        atLimit,
		atLimit + "b":                  unknownMIMEType,
		"text":                         unknownMIMEType,
		"text/":                        unknownMIMEType,
		"/plain":                       unknownMIMEType,
		"a/b/c":                        unknownMIMEType,
		"image/png]":                   unknownMIMEType,
		"image/png\n":                  unknownMIMEType,
		"image /png":                   unknownMIMEType,
		"image/p\u00f8":                unknownMIMEType,
		";":                            unknownMIMEType,
	} {
		if got := mimeOf(Unit{MIMEType: in}); got != want {
			t.Errorf("mimeOf(%.60q) = %.60q, want %.60q", in, got, want)
		}
	}
}

// TestTrustReasonsAreCleaned checks the reasons of a verdict on every path
// that returns them: the verifier may quote a refused manifest.
func TestTrustReasonsAreCleaned(t *testing.T) {
	f := newFake("p")
	reason := "bad key \u202e\x1b[31m\U000e0041" + strings.Repeat("x", 5000)
	f.manifests[0].Trust.Reasons = []string{reason}
	f.manifests[0].Federation = []FederationEntry{{ID: "bad"}}
	f.manifests = append(f.manifests, Manifest{ID: "bad", Trust: Trust{Tier: TierFailed, Reasons: []string{reason}}})
	f.add("", agentUnit("u"), "c")
	cs := connect(t, f, testConfig())
	var out ManifestsOutput
	call(t, cs, ToolListManifests, nil, &out)
	all := append([]string{}, out.Trust.Reasons...)
	for _, m := range out.Served {
		all = append(all, m.Trust.Reasons...)
	}
	if len(all) != 3 {
		t.Fatalf("reasons: %q", all)
	}
	for _, r := range all {
		if clean(r, 1000) != r || len([]rune(r)) > maxReasonRunes+3 {
			t.Errorf("reason %+q", r)
		}
	}
}
