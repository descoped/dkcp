package catalog

import (
	"testing"

	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/federation"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
	"github.com/descoped/dkcp/temporal"
)

// TestWindowAgreesWithQuery: a unit that dkcp query returns is served by the MCP server, whatever
// date its window starts at.
func TestWindowAgreesWithQuery(t *testing.T) {
	for _, from := range []string{"0000-01-01", "0001-01-01", "0001-01-01T00:00:00Z", "0001-01-02", "2020-01-01"} {
		t.Run(from, func(t *testing.T) {
			text := head + unitYAML("guide", "guide.md", `temporal: {valid_from: "`+from+`"}`)
			m, _ := manifest.Parse([]byte(text), document.Limits{})
			q := query.Run(m, query.Request{Terms: []string{"handbook"}, Now: testNow})
			dir := writeTree(t, map[string]string{"knowledge.yaml": text, "guide.md": "hello"})
			srv := newServer(t, open(t, dir, options()), mcpserver.Config{})
			cs := overMemory(t, srv)
			var s mcpserver.SearchOutput
			serr := callTool(cs, "search_knowledge", map[string]any{"query": "handbook"}, &s)
			var u mcpserver.UnitOutput
			uerr := callTool(cs, "get_unit", map[string]any{"unit_id": "guide"}, &u)
			if len(q.Results) != len(s.Results) || len(u.Results) != 1 {
				t.Errorf("query: %d results; search_knowledge: %d results, excluded %v (%v); get_unit: %d results, error %+v (%v)",
					len(q.Results), len(s.Results), s.Excluded, serr, len(u.Results), u.Error, uerr)
			}
		})
	}
}

// TestFederationWindowAgreesWithDeclare: list_manifests says of an entry what package federation decides.
func TestFederationWindowAgreesWithDeclare(t *testing.T) {
	for _, w := range []string{`{valid_from: "0001-01-01"}`, `{superseded_by: [b]}`, `{superseded_by: ""}`, `{superseded_by: 7}`, `{superseded_by: b}`, `{valid_until: "2020-01-01"}`, `x`, `[]`, `{valid_from: ""}`, `{valid_from: "2027-01-01", valid_until: "2020-01-01"}`} {
		t.Run(w, func(t *testing.T) {
			text := head + unitYAML("guide", "guide.md") + "manifests:\n  - {id: a, url: \"https://a.example/knowledge.yaml\", temporal: " + w + "}\n  - {id: b, url: \"https://b.example/knowledge.yaml\"}\n"
			m, _ := manifest.Parse([]byte(text), document.Limits{})
			d, err := federation.Declare(m, federation.DeclareOptions{At: temporal.Day(testNow)})
			if err != nil {
				t.Fatal(err)
			}
			dir := writeTree(t, map[string]string{"knowledge.yaml": text, "guide.md": "hello"})
			c, err := Open(t.Context(), dir+"/knowledge.yaml", options())
			if err != nil {
				t.Skipf("not served: %v", err)
			}
			defer c.Close()
			cs := overMemory(t, newServer(t, c, mcpserver.Config{}))
			var l mcpserver.ManifestsOutput
			if err := callTool(cs, "list_manifests", map[string]any{}, &l); err != nil {
				t.Fatal(err)
			}
			got, want := l.Results[0].TemporallyActive, d.Entries[0].State == federation.StateActive
			if got != want {
				t.Errorf("federation says %s, list_manifests active %t", d.Entries[0].State, got)
			}
		})
	}
}
