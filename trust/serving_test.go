package trust

import "testing"

// TestMatchServingURL: two URLs match when scheme, host and path are equal after the scheme and the host are put
// in lower case, a default port :443 is removed, and the query and the fragment are dropped. The path is compared
// exactly (SPEC.md §3.12).
func TestMatchServingURL(t *testing.T) {
	const declared = "https://docs.acme.example/kcp/knowledge.yaml"
	cases := []struct {
		name      string
		retrieved string
		declared  string
		want      bool
	}{
		{"equal", declared, declared, true},
		{"scheme in upper case", "HTTPS://docs.acme.example/kcp/knowledge.yaml", declared, true},
		{"host in upper case", "https://Docs.ACME.example/kcp/knowledge.yaml", declared, true},
		{"default port", "https://docs.acme.example:443/kcp/knowledge.yaml", declared, true},
		{"default port in the entry", declared, "https://docs.acme.example:443/kcp/knowledge.yaml", true},
		{"query", declared + "?ref=main", declared, true},
		{"fragment", declared + "#units", declared, true},
		{"query and fragment in the entry", declared, declared + "?a=b#c", true},
		{"query with a slash", declared + "?next=/other", declared, true},
		{"other port", "https://docs.acme.example:8443/kcp/knowledge.yaml", declared, false},
		{"http", "http://docs.acme.example/kcp/knowledge.yaml", declared, false},
		{"http on both sides", "http://docs.acme.example/k.yaml", "http://docs.acme.example/k.yaml", false},
		{"path in another case", "https://docs.acme.example/kcp/Knowledge.yaml", declared, false},
		{"trailing slash", declared + "/", declared, false},
		{"percent-encoded path", "https://docs.acme.example/kcp/knowledge%2Eyaml", declared, false},
		{"dot segment", "https://docs.acme.example/kcp/./knowledge.yaml", declared, false},
		{"prefix of the entry", "https://docs.acme.example/kcp/", declared, false},
		{"entry is a prefix", declared, "https://docs.acme.example/kcp/", false},
		{"other host", "https://docs.acme.example.evil.example/kcp/knowledge.yaml", declared, false},
		{"credentials", "https://user@docs.acme.example/kcp/knowledge.yaml", declared, false},
		{"host in the path of another", "https://evil.example/docs.acme.example/kcp/knowledge.yaml", declared, false},
		{"no path against a slash", "https://docs.acme.example", "https://docs.acme.example/", false},
		{"no path on both sides", "https://docs.acme.example?x=1", "https://docs.acme.example", true},
		{"wildcard entry", declared, "https://docs.acme.example/kcp/*", false},
		{"empty retrieval URL", "", declared, false},
		{"no scheme", "docs.acme.example/kcp/knowledge.yaml", "docs.acme.example/kcp/knowledge.yaml", false},
		{"no host", "https:///kcp/knowledge.yaml", "https:///kcp/knowledge.yaml", false},
		{"only the port", "https://:443/k", "https://:443/k", false},
		{"long s in the scheme", "http\u017f://docs.acme.example/kcp/knowledge.yaml", declared, false},
		{"Kelvin sign in the host", "https://docs.acme.e\u212aample/k", "https://docs.acme.ekample/k", false},
	}
	for _, tc := range cases {
		if got := MatchServingURL(tc.retrieved, []string{"https://unrelated.example/a", tc.declared}); got != tc.want {
			t.Errorf("%s: MatchServingURL(%q, %q) = %v, want %v", tc.name, tc.retrieved, tc.declared, got, tc.want)
		}
	}
	if MatchServingURL(declared, nil) || MatchServingURL(declared, []string{}) {
		t.Error("an empty list matches")
	}
}
