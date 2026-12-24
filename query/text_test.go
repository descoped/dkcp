package query

import (
	"strings"
	"testing"

	"github.com/descoped/dkcp/internal/textform"
	"github.com/descoped/dkcp/manifest"
)

// TestNormalizeIsTheSharedNormalForm: the normal form of the query is the
// one of internal/textform, where its rules are tested, and not a second
// implementation.
func TestNormalizeIsTheSharedNormalForm(t *testing.T) {
	for _, text := range []string{"", "deploy", "DePloY", "CAFE\u0301", "J\u030C", "STRA\u1E9EE", "\u212A", "a\xffB"} {
		if got, want := Normalize(text), textform.Normalize(text); got != want {
			t.Errorf("Normalize(%+q) = %+q, textform gives %+q", text, got, want)
		}
	}
}

// TestContainsEmptyTerm pins that the empty term is contained in nothing.
// Read literally it is a substring of every text.
func TestContainsEmptyTerm(t *testing.T) {
	if contains("deploy", "") || contains("", "") || containsWord("deploy", "") {
		t.Error("the empty term matched")
	}
}

// TestContainsWord checks whole-word matching, the rule of not_for.
func TestContainsWord(t *testing.T) {
	cases := []struct {
		field, term string
		want        bool
	}{
		{"end-user login and session management", "login", true},
		{"end-user login and session management", "end-user login", true},
		{"end-user login and session management", "user", true},
		{"end-user login and session management", "session management", true},
		{"end-user login and session management", "i", false},
		{"end-user login and session management", "in", false},
		{"end-user login and session management", "log", false},
		{"end-user login and session management", "end", true},
		{"frontend login flows", "end", false},
		{"frontend login flows", "flow", false},
		{"frontend login flows", "flows", true},
		{"login", "login", true},
		{"login", "end-user login", false},
		{"migration from v2 to v3", "v2", true},
		{"migration from v2 to v3", "v", false},
		{"c++ compilers", "c++", true},
		{"c++ compilers", "c", true},
		{"the abc of abcd", "abc", true},
		{"abcd abc", "abc", true},
		{"abcabc", "abc", false},
		// The match that counts overlaps one that starts inside a word.
		{"ba a a", "a a", true},
		{"kundeservice og innlogging", "kunde", false},
		{"kundeservice og innlogging", "og", true},
		{"cafe\u0301 menu", "cafe", false},
		{"åpningstider for butikk", "åpningstider", true},
		// Scripts without spaces: every character is a word.
		{"前端登录流程", "登录", true},
		{"前端登录流程", "录流", true},
		{"ระบบเข้าสู่ระบบ", "เข้าสู่", true},
		// Katakana runs are words, as in the default word boundaries of
		// Unicode.
		{"ログイン画面", "ログ", false},
		{"ログイン画面", "ログイン", true},
	}
	for _, tc := range cases {
		if got := containsWord(tc.field, tc.term); got != tc.want {
			t.Errorf("containsWord(%q, %q) = %v, want %v", tc.field, tc.term, got, tc.want)
		}
	}
}

// TestTriggersWithOneKeyMatchTheSameTerms ties the two rules that compare
// triggers: "two triggers of a unit are the same" (manifest.TriggerKey) and
// "a term matches a trigger" (this package). Both use one normal form, so
//
//   - two triggers with one key match exactly the same terms, and
//   - two triggers with different keys are told apart by one of them used
//     as the term.
//
// Without the first, a unit could list one word twice and no query could
// see the difference; without the second, a trigger would be left out of a
// unit although a query could have matched it alone.
func TestTriggersWithOneKeyMatchTheSameTerms(t *testing.T) {
	spellings := []string{
		"OAuth2", "oauth2", "OAUTH2", "oauth", "o-auth2",
		"caf\u00E9", "cafe\u0301", "CAFE\u0301", "CAF\u00C9", "cafe", "caf\u00E8",
		"J\u030C", "\u01F0", "j",
		"stra\u00DFe", "strasse", "STRA\u1E9EE",
		"\u0130stanbul", "istanbul", "Istanbul", "\u0131stanbul",
		"\u212A9", "k9", "K9",
		"\u03BF\u03B4\u03BF\u03C2", "\u039F\u0394\u039F\u03A3", "\u03BF\u03B4\u03BF\u03C3",
		"\uFB01le", "file", "\uFF21", "a",
		"a\u0301\u0323", "a\u0323\u0301", "\u1EA1\u0301",
		strings.Repeat("x", 60) + "a", strings.Repeat("X", 60) + "b", strings.Repeat("x", 59),
		strings.Repeat("e\u0301", 31), strings.Repeat("\u00E9", 30), strings.Repeat("\u00E9", 31),
	}
	// What a term is matched against: the trigger as a consumer reads it,
	// in normal form.
	field := func(trigger string) string {
		u := manifest.Unit{Triggers: manifest.Some([]string{trigger})}
		effective := u.EffectiveTriggers()
		if len(effective) != 1 {
			t.Fatalf("%+q is not one trigger: %+q", trigger, effective)
		}
		return Normalize(effective[0])
	}
	same, different := 0, 0
	for _, a := range spellings {
		for _, b := range spellings {
			fa, fb := field(a), field(b)
			if manifest.TriggerKey(a) == manifest.TriggerKey(b) {
				same++
				if fa != fb {
					t.Errorf("%+q and %+q have one key and are matched as %+q and %+q", a, b, fa, fb)
				}
				// The two are also one trigger of a unit that lists both.
				u := manifest.Unit{Triggers: manifest.Some([]string{a, b})}
				if got := u.EffectiveTriggers(); len(got) != 1 {
					t.Errorf("%+q and %+q have one key and are %d triggers", a, b, len(got))
				}
				continue
			}
			different++
			// One of the two, used as the term, matches only itself.
			if contains(fb, fa) && contains(fa, fb) {
				t.Errorf("%+q and %+q have two keys and no term tells them apart", a, b)
			}
			u := manifest.Unit{Triggers: manifest.Some([]string{a, b})}
			if got := u.EffectiveTriggers(); len(got) != 2 {
				t.Errorf("%+q and %+q have two keys and are %d triggers", a, b, len(got))
			}
		}
	}
	if same <= len(spellings) || different == 0 {
		t.Errorf("%d pairs with one key and %d with two: the table tests nothing", same, different)
	}
}
