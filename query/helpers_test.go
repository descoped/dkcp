package query

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
)

// parse reads a manifest for a test. The header every manifest needs is
// added, so a test writes only what it is about.
func parse(t testing.TB, body string) *manifest.Manifest {
	t.Helper()
	text := "kcp_version: \"0.34\"\nproject: test\nversion: \"1.0.0\"\n" + strings.TrimLeft(body, "\n")
	m, diags := manifest.Parse([]byte(text), document.Limits{})
	if m == nil || diag.HasErrors(diags) {
		t.Fatalf("the manifest does not parse: %v", diags)
	}
	return m
}

// ids returns the unit ids of the results, in order.
func ids(resp Response) []string {
	out := make([]string, len(resp.Results))
	for i, r := range resp.Results {
		out[i] = r.UnitID
	}
	return out
}

// excluded returns the exclusion code of each unit that is not a result.
func excluded(resp Response) map[string]string {
	out := make(map[string]string, len(resp.Excluded))
	for _, e := range resp.Excluded {
		out[e.UnitID] = e.Code
	}
	return out
}

// mustRun runs a query that must be answered.
func mustRun(t testing.TB, m *manifest.Manifest, req Request) Response {
	t.Helper()
	if req.Now.IsZero() {
		req.Now = testNow
	}
	resp := Run(m, req)
	if resp.Error != nil {
		t.Fatalf("refused: %v", resp.Error)
	}
	return resp
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func wantIDs(t testing.TB, resp Response, want ...string) {
	t.Helper()
	if got := ids(resp); !equal(got, want) {
		t.Errorf("results: got %v, want %v", got, want)
	}
}

func wantExcluded(t testing.TB, resp Response, id, code string) {
	t.Helper()
	if got := excluded(resp)[id]; got != code {
		t.Errorf("excluded[%s] = %q, want %q", id, got, code)
	}
}

func warningCodes(resp Response) []string {
	out := make([]string, len(resp.Warnings))
	for i, w := range resp.Warnings {
		out[i] = string(w.Code)
	}
	return out
}

// asJSON returns the response as JSON, for a comparison of two responses.
func asJSON(t testing.TB, resp Response) string {
	t.Helper()
	data, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// split turns a question into terms, and fails the test when the question
// is refused.
func split(t testing.TB, question string) []string {
	t.Helper()
	terms, err := SplitQuestion(question)
	if err != nil {
		t.Fatalf("SplitQuestion(%q): %v", question, err)
	}
	return terms
}
