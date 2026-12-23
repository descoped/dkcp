package query

import (
	"testing"

	"github.com/descoped/dkcp/internal/textform"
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
