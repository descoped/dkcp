package mcpserver

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// docsFixture is a small catalog with ordinary units.
func docsFixture() *fakeCatalog {
	f := newFake("Acme Docs")
	estimate := 1200
	f.add("", Unit{
		ID: "deploy-guide", Aliases: []string{"deploy-howto", "ship-it"}, Path: "docs/deploy.md",
		Intent: "How do I deploy the service?", Scope: "project", Audience: []string{"agent", "operator"},
		Triggers: []string{"deploy", "release"}, TokenEstimate: &estimate, SummaryUnit: "deploy-tldr",
		MIMEType: "text/markdown", Hash: sha256Hex("# Deploy\n"),
	}, "# Deploy\n")
	f.add("", Unit{
		ID: "deploy-tldr", Path: "docs/deploy-tldr.md", Intent: "Deploy in three lines", Scope: "project",
		Audience: []string{"agent"}, Triggers: []string{"deploy"}, MIMEType: "text/markdown",
	}, "ship it\n")
	f.add("", Unit{
		ID: "logo", Path: "assets/logo.png", Intent: "The project logo", Scope: "global",
		Audience: []string{"human"}, MIMEType: "image/png",
	}, "\x89PNG\r\n\x1a\n")
	f.add("", Unit{
		ID: "old-guide", Path: "docs/old.md", Intent: "How we deployed before", Scope: "project",
		Audience: []string{"agent"}, Triggers: []string{"deploy"}, Deprecated: true, MIMEType: "text/markdown",
	}, "old\n")
	return f
}

func TestToolSurface(t *testing.T) {
	cs := connect(t, docsFixture(), testConfig())

	want := map[string][]string{
		ToolSearch: {"as_of", "attestation", "audience", "exclude_deprecated", "exclude_stale", "has_capabilities",
			"include_all_temporal", "include_summaries", "limit", "max_token_budget", "query", "scope",
			"sensitivity_max", "terms"},
		ToolGetUnit:       {"attestation", "unit_id"},
		ToolListManifests: {"as_of"},
	}
	got := map[string][]string{}
	for tool, err := range cs.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		schema, ok := tool.InputSchema.(map[string]any)
		if !ok || schema["type"] != "object" {
			t.Fatalf("%s: input schema %v", tool.Name, tool.InputSchema)
		}
		if _, closed := schema["additionalProperties"]; closed {
			t.Errorf("%s: the input schema refuses unknown arguments; the reference server ignores them", tool.Name)
		}
		props, _ := schema["properties"].(map[string]any)
		names := make([]string, 0, len(props))
		for name := range props {
			names = append(names, name)
		}
		sort.Strings(names)
		got[tool.Name] = names
		if tool.OutputSchema == nil {
			t.Errorf("%s: no output schema", tool.Name)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tools and arguments:\n got %v\nwant %v", got, want)
	}
}

// TestOutputMatchesSchema checks that what each tool returns, on success
// and on failure, is valid under the output schema the tool declares.
func TestOutputMatchesSchema(t *testing.T) {
	f := docsFixture()
	f.manifests[0].Federation = []FederationEntry{{ID: "platform", URL: "https://example.org/knowledge.yaml"}}
	cs := connect(t, f, testConfig())

	schemas := map[string]*jsonschema.Resolved{}
	for _, tool := range ToolDefinitions() {
		schema, ok := tool.OutputSchema.(*jsonschema.Schema)
		if !ok {
			t.Fatalf("%s: output schema is %T", tool.Name, tool.OutputSchema)
		}
		resolved, err := schema.Resolve(nil)
		if err != nil {
			t.Fatalf("%s: %v", tool.Name, err)
		}
		schemas[tool.Name] = resolved
	}

	calls := []struct {
		tool string
		args map[string]any
	}{
		{ToolSearch, map[string]any{"query": "deploy"}},
		{ToolSearch, map[string]any{"query": "nothing matches this"}},
		{ToolSearch, map[string]any{"query": "deploy", "max_token_budget": 5000, "include_all_temporal": true}},
		{ToolSearch, map[string]any{"as_of": "not a date"}},
		{ToolGetUnit, map[string]any{"unit_id": "deploy-guide"}},
		{ToolGetUnit, map[string]any{"unit_id": "deploy-howto"}},
		{ToolGetUnit, map[string]any{"unit_id": "logo"}},
		{ToolGetUnit, map[string]any{"unit_id": "no-such-unit"}},
		{ToolGetUnit, map[string]any{}},
		{ToolListManifests, map[string]any{}},
		{ToolListManifests, map[string]any{"as_of": "soon"}},
	}
	for _, c := range calls {
		res := call(t, cs, c.tool, c.args, nil)
		var instance any
		if err := json.Unmarshal([]byte(raw(t, res.StructuredContent)), &instance); err != nil {
			t.Fatal(err)
		}
		if err := schemas[c.tool].Validate(instance); err != nil {
			t.Errorf("%s %v: the structured content does not match the output schema: %v\n%s",
				c.tool, c.args, err, raw(t, res.StructuredContent))
		}
		env, _ := instance.(map[string]any)
		for _, key := range []string{"results", "warnings", "error"} {
			if _, ok := env[key]; !ok {
				t.Errorf("%s %v: the envelope has no %q", c.tool, c.args, key)
			}
		}
		if res.IsError != (env["error"] != nil) {
			t.Errorf("%s %v: isError = %v but error = %v", c.tool, c.args, res.IsError, env["error"])
		}
	}
}

func TestResourceList(t *testing.T) {
	cs := connect(t, docsFixture(), testConfig())
	res, err := cs.ListResources(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var uris []string
	byURI := map[string]*mcp.Resource{}
	for _, r := range res.Resources {
		uris = append(uris, r.URI)
		byURI[r.URI] = r
	}
	sort.Strings(uris)
	want := []string{
		"knowledge://acme-docs/deploy-guide",
		"knowledge://acme-docs/deploy-tldr",
		"knowledge://acme-docs/logo",
		"knowledge://acme-docs/manifest",
		"knowledge://acme-docs/old-guide",
	}
	if !reflect.DeepEqual(uris, want) {
		t.Fatalf("resources:\n got %v\nwant %v", uris, want)
	}

	r := byURI["knowledge://acme-docs/deploy-guide"]
	if r.Name != "deploy-guide" || r.Title != "How do I deploy the service?" || r.MIMEType != "text/markdown" {
		t.Errorf("unit resource: %+v", r)
	}
	for _, line := range []string{"How do I deploy the service?", "Audience: agent, operator", "Scope: project",
		"Kind: knowledge", "Triggers: deploy, release"} {
		if !strings.Contains(r.Description, line) {
			t.Errorf("description lacks %q:\n%s", line, r.Description)
		}
	}
	if r.Annotations == nil || !reflect.DeepEqual(r.Annotations.Audience, []mcp.Role{"assistant", "user"}) ||
		r.Annotations.Priority != 0.7 {
		t.Errorf("annotations: %+v", r.Annotations)
	}
	if idx := byURI["knowledge://acme-docs/manifest"]; idx.Name != "manifest" || idx.MIMEType != "application/json" {
		t.Errorf("index resource: %+v", idx)
	}
	if !strings.Contains(byURI["knowledge://acme-docs/old-guide"].Description, "Deprecated: true") {
		t.Error("a deprecated unit is not marked in the list")
	}
}

func TestManifestIndex(t *testing.T) {
	f := docsFixture()
	f.manifests[0].Relationships = []Relationship{{From: "deploy-tldr", To: "deploy-guide", Type: "summarizes"}}
	cs := connect(t, f, testConfig())
	res, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "knowledge://acme-docs/manifest"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Contents[0].MIMEType != "application/json" {
		t.Errorf("MIME type %q", res.Contents[0].MIMEType)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(res.Contents[0].Text), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["project"] != "Acme Docs" || doc["version"] != "1.0.0" || doc["kcp_version"] != "0.34" {
		t.Errorf("root fields: %v", doc)
	}
	if tier := doc["trust"].(map[string]any)["tier"]; tier != TierUnsigned {
		t.Errorf("trust tier %v", tier)
	}
	units := doc["units"].([]any)
	if len(units) != 4 {
		t.Fatalf("%d units", len(units))
	}
	first := units[0].(map[string]any)
	for key, want := range map[string]any{
		"id": "deploy-guide", "path": "docs/deploy.md", "intent": "How do I deploy the service?",
		"scope": "project", "uri": "knowledge://acme-docs/deploy-guide",
	} {
		if first[key] != want {
			t.Errorf("unit %s = %v, want %v", key, first[key], want)
		}
	}
	if hints := first["hints"].(map[string]any); hints["token_estimate"] != float64(1200) || hints["summary_unit"] != "deploy-tldr" {
		t.Errorf("hints: %v", hints)
	}
	if rels := doc["relationships"].([]any); len(rels) != 1 {
		t.Errorf("relationships: %v", rels)
	}
}

func TestSearchResultShape(t *testing.T) {
	f := docsFixture()
	cs := connect(t, f, testConfig())
	var out SearchOutput
	res := call(t, cs, ToolSearch, map[string]any{"query": "deploy"}, &out)
	if res.IsError {
		t.Fatalf("search failed: %s", raw(t, res))
	}

	// The text is a JSON array, as from the reference server, and every
	// result has the reference server's keys and the spec's.
	var list []map[string]any
	if err := json.Unmarshal([]byte(texts(res)[0]), &list); err != nil {
		t.Fatalf("the text content is not a JSON array: %v\n%s", err, texts(res)[0])
	}
	if len(list) != 2 {
		t.Fatalf("%d results, want deploy-guide and deploy-tldr (the deprecated unit is left out): %v", len(list), list)
	}
	for _, key := range []string{"id", "unit_id", "intent", "path", "audience", "uri", "score", "match_reason",
		"token_estimate", "summary_unit", "caution", "source_manifest"} {
		if _, ok := list[0][key]; !ok {
			t.Errorf("a result has no %q", key)
		}
	}
	first := out.Results[0]
	if first.ID != "deploy-guide" || first.UnitID != "deploy-guide" || first.URI != "knowledge://acme-docs/deploy-guide" ||
		first.Path != "docs/deploy.md" || first.Score != 5 || *first.TokenEstimate != 1200 ||
		*first.SummaryUnit != "deploy-tldr" || first.Caution != nil || first.SourceManifest != nil {
		t.Errorf("first result: %+v", first)
	}
	if out.Error != nil || out.Trust == nil || out.Trust.Tier != TierUnsigned || out.Scoring != "fake" {
		t.Errorf("envelope: %+v", out)
	}

	// The request the engine got.
	req := f.lastSearch(t)
	if req.Query != "deploy" || !req.ExcludeDeprecated || !req.IncludeSummaries || req.Limit != nil ||
		req.MaxTokenBudget != nil || !req.Now.Equal(testNow) {
		t.Errorf("search request: %+v", req)
	}
	// The engine leaves the deprecated unit out, not the gate: the unit may
	// have a successor, or be one.
	if len(req.Candidates) != 4 {
		t.Errorf("candidates %v, want every unit that is not hidden", req.Candidates)
	}
}

// TestSearchCandidates: the engine gets every unit that is not hidden, also
// one that the request leaves out. It cannot know the window of a federation
// source, so a unit of a source that is not served is kept from it.
func TestSearchCandidates(t *testing.T) {
	past := &Temporal{ValidUntil: "2026-01-31", NotAfter: day(2026, 2, 1).Add(-time.Nanosecond)}
	f := newFake("Docs")
	for _, id := range []string{"open", "deprecated", "ended", "human"} {
		u := agentUnit(id)
		switch id {
		case "deprecated":
			u.Deprecated = true
		case "ended":
			u.Temporal = past
		case "human":
			u.Audience = []string{"human"}
		}
		f.add("", u, id)
	}
	for _, id := range []string{"active", "inactive"} {
		f.source(Manifest{ID: id, Project: id, Trust: Trust{Tier: TierUnsigned}})
		f.add(id, agentUnit("of-"+id), id)
	}
	f.manifests[0].Federation[1].Temporal = past

	for _, tt := range []struct {
		name string
		cfg  func(*Config)
		args map[string]any
		want []string
	}{
		{"the defaults", func(*Config) {}, nil, []string{"open", "deprecated", "ended", "human", "of-active"}},
		{"every window", func(*Config) {}, map[string]any{"include_all_temporal": true}, []string{"open", "deprecated", "ended", "human", "of-active", "of-inactive"}},
		{"deprecated units and units for people are hidden", func(c *Config) { c.NoDeprecated, c.AgentOnly = true, true }, nil, []string{"open", "ended", "of-active"}},
	} {
		cfg := testConfig()
		tt.cfg(&cfg)
		if tt.args == nil {
			tt.args = map[string]any{}
		}
		call(t, connect(t, f, cfg), ToolSearch, tt.args, nil)
		var got []string
		for _, ref := range f.lastSearch(t).Candidates {
			got = append(got, ref.Unit)
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: candidates %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestSearchPassesEveryArgument(t *testing.T) {
	f := docsFixture()
	cs := connect(t, f, testConfig())
	res := call(t, cs, ToolSearch, map[string]any{
		"query": "deploy", "terms": []string{"deploy", "prod"}, "audience": "agent", "scope": "project",
		"sensitivity_max": "internal", "max_token_budget": 8000, "include_summaries": false,
		"exclude_deprecated": false, "has_capabilities": []string{}, "exclude_stale": true,
		"as_of": "2026-06-15", "include_all_temporal": true, "limit": 2,
	}, nil)
	if res.IsError {
		t.Fatalf("search failed: %s", raw(t, res))
	}
	req := f.lastSearch(t)
	budget, limit := 8000, 2
	want := SearchRequest{
		Query: "deploy", Terms: []string{"deploy", "prod"}, Audience: "agent", Scope: "project",
		SensitivityMax: "internal", MaxTokenBudget: &budget, IncludeSummaries: false, ExcludeDeprecated: false,
		HasCapabilities: []string{}, ExcludeStale: true, AsOf: "2026-06-15", IncludeAllTemporal: true,
		Limit: &limit, Now: testNow, Candidates: req.Candidates,
	}
	if !reflect.DeepEqual(req, want) {
		t.Errorf("search request:\n got %+v\nwant %+v", req, want)
	}
	if len(req.Candidates) != 4 {
		t.Errorf("candidates %v, want all four units with exclude_deprecated: false", req.Candidates)
	}
}

func TestSearchErrors(t *testing.T) {
	tests := []struct {
		name string
		args map[string]any
		code string
	}{
		{"as_of with include_all_temporal", map[string]any{"as_of": "2026-01-01", "include_all_temporal": true}, CodeTemporalQueryConflict},
		{"a datetime as_of with include_all_temporal", map[string]any{"as_of": "2026-06-15T12:00:00Z", "include_all_temporal": true}, CodeTemporalQueryConflict},
		{"as_of is not a date", map[string]any{"as_of": "yesterday"}, CodeInvalidAsOf},
		{"as_of is not a real date", map[string]any{"as_of": "2026-02-30"}, CodeInvalidAsOf},
		{"as_of is a datetime without an offset", map[string]any{"as_of": "2026-06-15T12:00:00"}, CodeInvalidAsOf},
		{"as_of has a space for the T", map[string]any{"as_of": "2026-06-15 12:00:00Z"}, CodeInvalidAsOf},
		{"as_of has surrounding space", map[string]any{"as_of": " 2026-06-15"}, CodeInvalidAsOf},
		{"query is a number", map[string]any{"query": 42}, CodeInvalidArguments},
		{"limit is text", map[string]any{"limit": "five"}, CodeInvalidArguments},
		{"limit is a fraction", map[string]any{"limit": 2.5}, CodeInvalidArguments},
		{"limit is negative", map[string]any{"limit": -1}, CodeInvalidArguments},
		{"budget is negative", map[string]any{"max_token_budget": -5}, CodeInvalidArguments},
		{"terms is a string", map[string]any{"terms": "deploy"}, CodeInvalidArguments},
		{"a boolean is text", map[string]any{"exclude_deprecated": "no"}, CodeInvalidArguments},
		{"sensitivity_max is unknown", map[string]any{"sensitivity_max": "secret"}, CodeInvalidArguments},
		{"sensitivity_max is empty", map[string]any{"sensitivity_max": ""}, CodeInvalidArguments},
		{"audience is empty", map[string]any{"audience": ""}, CodeInvalidArguments},
		{"scope is empty", map[string]any{"scope": ""}, CodeInvalidArguments},
		{"as_of is empty", map[string]any{"as_of": ""}, CodeInvalidArguments},
		{"query is too long", map[string]any{"query": strings.Repeat("a", maxQueryBytes+1)}, CodeInvalidArguments},
	}
	f := docsFixture()
	cs := connect(t, f, testConfig())
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out SearchOutput
			res := call(t, cs, ToolSearch, tt.args, &out)
			if !res.IsError || out.Error == nil || out.Error.Code != tt.code {
				t.Fatalf("got %s, want the error %s", raw(t, res), tt.code)
			}
			// The text has the reference server's error shape.
			var text map[string]any
			if err := json.Unmarshal([]byte(texts(res)[0]), &text); err != nil || text["error"] != tt.code || text["message"] == "" {
				t.Errorf("error text %q", texts(res)[0])
			}
			if len(out.Results) != 0 {
				t.Errorf("an error with results: %+v", out.Results)
			}
		})
	}
	if n := len(f.searches); n != 0 {
		t.Errorf("the engine was asked %d times for requests that are refused before it", n)
	}
}

func TestSearchTodayAsOfWithAllTemporalIsNotAConflict(t *testing.T) {
	cs := connect(t, docsFixture(), testConfig())
	res := call(t, cs, ToolSearch, map[string]any{"as_of": "2026-06-15", "include_all_temporal": true}, nil)
	if res.IsError {
		t.Errorf("as_of of today with include_all_temporal is the default date and no conflict: %s", raw(t, res))
	}
}

func TestSearchEngineErrors(t *testing.T) {
	t.Run("an error with a code reaches the client", func(t *testing.T) {
		f := docsFixture()
		f.searchErr = &Error{Code: CodeTemporalQueryConflict, Message: "from the engine"}
		cs := connect(t, f, testConfig())
		var out SearchOutput
		res := call(t, cs, ToolSearch, map[string]any{"query": "x"}, &out)
		if !res.IsError || out.Error.Code != CodeTemporalQueryConflict {
			t.Errorf("got %s", raw(t, res))
		}
	})
	t.Run("any other error is internal and its text stays in the server", func(t *testing.T) {
		f := docsFixture()
		f.searchErr = errors.New("open /srv/private/knowledge.yaml: permission denied")
		cs := connect(t, f, testConfig())
		var out SearchOutput
		res := call(t, cs, ToolSearch, map[string]any{"query": "x"}, &out)
		if !res.IsError || out.Error.Code != CodeInternalError {
			t.Errorf("got %s", raw(t, res))
		}
		if strings.Contains(raw(t, res), "/srv/private") {
			t.Errorf("the client saw the server's error text: %s", raw(t, res))
		}
	})
}

func TestSearchWarnsAboutUnknownArguments(t *testing.T) {
	cs := connect(t, docsFixture(), testConfig())
	var out SearchOutput
	res := call(t, cs, ToolSearch, map[string]any{"query": "deploy", "federation_scope": "declared"}, &out)
	if res.IsError {
		t.Fatalf("an unknown argument failed the call: %s", raw(t, res))
	}
	if len(out.Warnings) != 1 || out.Warnings[0].Code != WarnUnknownArgument {
		t.Errorf("warnings: %+v", out.Warnings)
	}
	// The warnings follow the results as a text block of their own; the
	// first block is still the array.
	blocks := texts(res)
	if len(blocks) != 2 || !strings.HasPrefix(blocks[0], "[") || !strings.Contains(blocks[1], WarnUnknownArgument) {
		t.Errorf("text blocks: %q", blocks)
	}
}

func TestSearchIncludeAllTemporalShowsTheWindow(t *testing.T) {
	f := docsFixture()
	f.add("", Unit{
		ID: "last-year", Path: "docs/2025.md", Intent: "deploy in 2025", Audience: []string{"agent"},
		Temporal: &Temporal{ValidUntil: "2025-12-31", NotAfter: day(2026, 1, 1).Add(-time.Nanosecond)},
	}, "2025\n")
	cs := connect(t, f, testConfig())

	var out SearchOutput
	call(t, cs, ToolSearch, map[string]any{"query": "deploy"}, &out)
	for _, h := range out.Results {
		if h.ID == "last-year" {
			t.Fatal("an expired unit is in a default search")
		}
	}

	out = SearchOutput{}
	call(t, cs, ToolSearch, map[string]any{"query": "deploy", "include_all_temporal": true}, &out)
	var expired *SearchHit
	for i, h := range out.Results {
		if h.ID == "last-year" {
			expired = &out.Results[i]
		}
	}
	if expired == nil {
		t.Fatal("include_all_temporal did not return the expired unit")
	}
	if expired.Temporal == nil || expired.Temporal.ValidUntil != "2025-12-31" {
		t.Errorf("the result has no temporal block: %+v", expired)
	}
	if expired.ContentRefusal != CodeTemporallyUnavailable {
		t.Errorf("content_refusal = %q", expired.ContentRefusal)
	}
	var warned bool
	for _, w := range out.Warnings {
		warned = warned || (w.Code == WarnTemporalFilterBypassed && w.UnitID == "last-year")
	}
	if !warned {
		t.Errorf("no warning for the expired unit: %+v", out.Warnings)
	}

	// The metadata is shown; the content is still refused.
	var unit UnitOutput
	res := call(t, cs, ToolGetUnit, map[string]any{"unit_id": "last-year"}, &unit)
	if !res.IsError || unit.Error.Code != CodeTemporallyUnavailable {
		t.Errorf("get_unit of an expired unit: %s", raw(t, res))
	}
}

func TestSearchAsOfMovesTheWindow(t *testing.T) {
	f := docsFixture()
	f.add("", Unit{
		ID: "last-year", Path: "docs/2025.md", Intent: "deploy in 2025", Audience: []string{"agent"},
		Temporal: &Temporal{ValidUntil: "2025-12-31", NotAfter: day(2026, 1, 1).Add(-time.Nanosecond)},
	}, "2025\n")
	cs := connect(t, f, testConfig())
	for asOf, want := range map[string]bool{
		"2025-12-31":           true,
		"2025-12-31T23:59:59Z": true,
		"2026-01-01":           false,
		"2026-01-01T00:00:00Z": false,
		// An offset is converted: these two are the instants above.
		"2026-01-01T01:59:59+02:00": true,
		"2025-12-31T19:00:00-05:00": false,
	} {
		var out SearchOutput
		call(t, cs, ToolSearch, map[string]any{"query": "2025", "as_of": asOf}, &out)
		if got := len(out.Results) == 1; got != want {
			t.Errorf("as_of %s: found = %v, want %v", asOf, got, want)
		}
	}
}

func TestGetUnit(t *testing.T) {
	f := docsFixture()
	cs := connect(t, f, testConfig())

	t.Run("by id", func(t *testing.T) {
		var out UnitOutput
		res := call(t, cs, ToolGetUnit, map[string]any{"unit_id": "deploy-guide"}, &out)
		if res.IsError {
			t.Fatalf("failed: %s", raw(t, res))
		}
		// The text is the content alone, as from the reference server.
		if blocks := texts(res); len(blocks) != 1 || blocks[0] != "# Deploy\n" {
			t.Errorf("text blocks %q", blocks)
		}
		want := UnitContent{
			ID: "deploy-guide", UnitID: "deploy-guide", URI: "knowledge://acme-docs/deploy-guide",
			TrustTier: TierUnsigned, MIMEType: "text/markdown", SizeBytes: 9, ContentHash: HashInfo(*sha256Hex("# Deploy\n")),
			ContentVerified: "verified", Encoding: "utf-8", Content: "# Deploy\n",
		}
		if !reflect.DeepEqual(out.Results, []UnitContent{want}) {
			t.Errorf("result:\n got %+v\nwant %+v", out.Results, want)
		}
		if out.Trust == nil || out.Trust.Tier != TierUnsigned {
			t.Errorf("trust: %+v", out.Trust)
		}
	})

	t.Run("by alias", func(t *testing.T) {
		var out UnitOutput
		res := call(t, cs, ToolGetUnit, map[string]any{"unit_id": "ship-it"}, &out)
		blocks := texts(res)
		if len(blocks) != 2 || blocks[0] != `{"canonical_id":"deploy-guide","matched_alias":"ship-it"}` || blocks[1] != "# Deploy\n" {
			t.Errorf("text blocks %q", blocks)
		}
		if got := out.Results[0]; got.MatchedAlias != "ship-it" || got.CanonicalID != "deploy-guide" || got.ID != "deploy-guide" {
			t.Errorf("result %+v", got)
		}
	})

	t.Run("no declared hash", func(t *testing.T) {
		var out UnitOutput
		call(t, cs, ToolGetUnit, map[string]any{"unit_id": "deploy-tldr"}, &out)
		got := out.Results[0]
		if got.ContentVerified != "absent" || got.ContentHash != HashInfo(*sha256Hex("ship it\n")) {
			t.Errorf("result %+v", got)
		}
	})

	t.Run("binary content", func(t *testing.T) {
		var out UnitOutput
		res := call(t, cs, ToolGetUnit, map[string]any{"unit_id": "logo"}, &out)
		got := out.Results[0]
		data, err := base64.StdEncoding.DecodeString(got.Content)
		if got.Encoding != "base64" || err != nil || string(data) != "\x89PNG\r\n\x1a\n" || got.SizeBytes != 8 {
			t.Errorf("result %+v", got)
		}
		if blocks := texts(res); len(blocks) != 1 || blocks[0] != "[Binary content: image/png, base64 length: 12]" {
			t.Errorf("text blocks %q", blocks)
		}
	})

	t.Run("deprecated", func(t *testing.T) {
		var out UnitOutput
		res := call(t, cs, ToolGetUnit, map[string]any{"unit_id": "old-guide"}, &out)
		if res.IsError || !out.Results[0].Deprecated || len(out.Warnings) != 1 || out.Warnings[0].Code != CodeUnitDeprecated {
			t.Errorf("got %s", raw(t, res))
		}
	})

	t.Run("not found", func(t *testing.T) {
		var out UnitOutput
		res := call(t, cs, ToolGetUnit, map[string]any{"unit_id": "no-such-unit"}, &out)
		if !res.IsError || out.Error.Code != CodeUnitNotFound {
			t.Fatalf("got %s", raw(t, res))
		}
		// A not-found answer names no other unit: a list of ids would name
		// units that a gate hides.
		if strings.Contains(raw(t, res), "deploy-guide") {
			t.Errorf("a not-found answer names other units: %s", raw(t, res))
		}
	})

	t.Run("invalid arguments", func(t *testing.T) {
		for _, args := range []map[string]any{{}, {"unit_id": 7}, {"unit_id": nil},
			{"unit_id": strings.Repeat("x", maxUnitIDBytes+1)}} {
			var out UnitOutput
			res := call(t, cs, ToolGetUnit, args, &out)
			if !res.IsError || out.Error.Code != CodeInvalidArguments {
				t.Errorf("%v: got %s", args, raw(t, res))
			}
		}
	})
}

// TestRestrictedUnit follows the protocol step of C20 and checks that the
// server says each time that it is not access control (finding T8).
func TestRestrictedUnit(t *testing.T) {
	f := docsFixture()
	f.manifests[0].Attestation = &Attestation{
		Required: true, TrustedProviders: []string{"agents.example.org"}, AttestationURL: "https://example.org/attest",
	}
	f.add("", Unit{
		ID: "payroll", Path: "hr/payroll.md", Intent: "deploy payroll", Audience: []string{"agent"}, Access: "restricted",
	}, "salaries\n")
	cfg := testConfig()
	cfg.Credential = CredentialPresented
	cs := connect(t, f, cfg)

	var search SearchOutput
	call(t, cs, ToolSearch, map[string]any{"query": "payroll"}, &search)
	if len(search.Results) != 1 || !search.Results[0].RequiresAttestation ||
		search.Results[0].ContentRefusal != CodeAttestationRequired {
		t.Errorf("search without a credential: %+v", search.Results)
	}

	var out UnitOutput
	res := call(t, cs, ToolGetUnit, map[string]any{"unit_id": "payroll"}, &out)
	if !res.IsError || out.Error.Code != CodeAttestationRequired {
		t.Fatalf("get_unit without a credential: %s", raw(t, res))
	}
	if !strings.Contains(out.Error.Message, "not access control") {
		t.Errorf("the refusal does not say what the check is: %q", out.Error.Message)
	}
	// The text has the reference server's shape, with the requirement as data.
	var text struct {
		Error             string         `json:"error"`
		AgentRequirements map[string]any `json:"agent_requirements"`
	}
	if err := json.Unmarshal([]byte(texts(res)[0]), &text); err != nil || text.Error != CodeAttestationRequired ||
		text.AgentRequirements["require_attestation"] != true ||
		text.AgentRequirements["attestation_url"] != "https://example.org/attest" {
		t.Errorf("error text %q", texts(res)[0])
	}
	if strings.Contains(raw(t, res), "salaries") {
		t.Error("a refusal holds the content")
	}

	out = UnitOutput{}
	res = call(t, cs, ToolGetUnit, map[string]any{"unit_id": "payroll", "attestation": "any-token"}, &out)
	if res.IsError || out.Results[0].Content != "salaries\n" {
		t.Fatalf("get_unit with a credential: %s", raw(t, res))
	}
	if len(out.Warnings) != 1 || out.Warnings[0].Code != WarnAttestationNotVerified ||
		!strings.Contains(out.Warnings[0].Message, "not access control") {
		t.Errorf("warnings: %+v", out.Warnings)
	}

	search = SearchOutput{}
	call(t, cs, ToolSearch, map[string]any{"query": "payroll", "attestation": "any-token"}, &search)
	if len(search.Results) != 1 || search.Results[0].RequiresAttestation {
		t.Errorf("search with a credential: %+v", search.Results)
	}

	// A resource read has no argument for a credential.
	_, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "knowledge://acme-docs/payroll"})
	if code := readCode(t, err); code != CodeAttestationRequired {
		t.Errorf("resource read: %q", code)
	}
}

func TestReadUnitResource(t *testing.T) {
	cs := connect(t, docsFixture(), testConfig())

	res, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "knowledge://acme-docs/deploy-guide"})
	if err != nil {
		t.Fatal(err)
	}
	c := res.Contents[0]
	if c.URI != "knowledge://acme-docs/deploy-guide" || c.MIMEType != "text/markdown" || c.Text != "# Deploy\n" {
		t.Errorf("contents %+v", c)
	}
	hash := sha256Hex("# Deploy\n")
	for key, want := range map[string]any{
		"io.descoped.dkcp/unit_id":          "deploy-guide",
		"io.descoped.dkcp/content_hash":     "sha256:" + hash.Value,
		"io.descoped.dkcp/content_verified": "verified",
		"io.descoped.dkcp/trust_tier":       TierUnsigned,
	} {
		if c.Meta[key] != want {
			t.Errorf("_meta %s = %v, want %v", key, c.Meta[key], want)
		}
	}

	res, err = cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "knowledge://acme-docs/logo"})
	if err != nil {
		t.Fatal(err)
	}
	if c := res.Contents[0]; string(c.Blob) != "\x89PNG\r\n\x1a\n" || c.Text != "" || c.MIMEType != "image/png" {
		t.Errorf("binary contents %+v", c)
	}
}

// TestHiddenAndUnknownResourceAreTheSame compares the whole error a client
// gets for a hidden unit with the one for a URI that names nothing.
func TestHiddenAndUnknownResourceAreTheSame(t *testing.T) {
	cfg := testConfig()
	cfg.AgentOnly = true
	cs := connect(t, docsFixture(), cfg)

	wire := func(uri string) (int64, string) {
		_, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: uri})
		var werr *jsonrpc.Error
		if !errors.As(err, &werr) {
			t.Fatalf("%s: %v", uri, err)
		}
		return werr.Code, strings.ReplaceAll(werr.Message+string(werr.Data), uri, "<uri>")
	}
	hiddenCode, hiddenText := wire("knowledge://acme-docs/logo") // audience: human
	for _, uri := range []string{
		"knowledge://acme-docs/never-existed",
		"knowledge://other-project/logo",
		"file:///etc/passwd",
	} {
		if code, text := wire(uri); code != hiddenCode || text != hiddenText {
			t.Errorf("%s: %d %s; the hidden unit: %d %s", uri, code, text, hiddenCode, hiddenText)
		}
	}

	var hidden, unknown UnitOutput
	a := call(t, cs, ToolGetUnit, map[string]any{"unit_id": "logo"}, &hidden)
	b := call(t, cs, ToolGetUnit, map[string]any{"unit_id": "never-existed"}, &unknown)
	if raw(t, a) != raw(t, b) {
		t.Errorf("get_unit tells a hidden unit from an unknown one:\n%s\n%s", raw(t, a), raw(t, b))
	}
}

// TestNoContentIsReadForARefusedUnit checks that the gate refuses before
// it reads.
func TestNoContentIsReadForARefusedUnit(t *testing.T) {
	f := docsFixture()
	f.add("", Unit{ID: "runner", Path: "bin/run.sh", Intent: "run", Audience: []string{"human"}, Kind: "executable"}, "#!/bin/sh\n")
	cfg := testConfig()
	cs := connect(t, f, cfg)
	call(t, cs, ToolGetUnit, map[string]any{"unit_id": "runner"}, nil)
	call(t, cs, ToolGetUnit, map[string]any{"unit_id": "no-such-unit"}, nil)
	_, _ = cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "knowledge://acme-docs/runner"})
	if n := f.readCount(); n != 0 {
		t.Errorf("the catalog was read %d times for units that are refused", n)
	}
}

func TestListManifests(t *testing.T) {
	f := docsFixture()
	f.manifests[0].Federation = []FederationEntry{
		{ID: "platform", URL: "https://example.org/platform/knowledge.yaml", Label: "Platform", Relationship: "foundation",
			HasLocalMirror: true, UpdateFrequency: "weekly", VersionPin: "1.2.0", VersionPolicy: "exact"},
		{ID: "legacy", URL: "https://example.org/legacy/knowledge.yaml",
			Temporal: &Temporal{ValidUntil: "2026-01-31", NotAfter: day(2026, 2, 1).Add(-time.Nanosecond)}},
	}
	f.manifests = append(f.manifests,
		Manifest{ID: "platform", Project: "Platform", Trust: Trust{Tier: TierKnown, Reasons: []string{"key_not_allowlisted"}}},
		// The refused manifest: nothing it says about itself may be shown.
		Manifest{ID: "legacy", Project: "REFUSED-PROJECT", Version: "REFUSED-VERSION", KCPVersion: "REFUSED-KCP",
			Trust:         Trust{Tier: TierFailed, Reasons: []string{"signature_invalid"}},
			Attestation:   &Attestation{Required: true, AttestationURL: "https://refused.example/REFUSED-URL"},
			Federation:    []FederationEntry{{ID: "REFUSED-FEDERATION", URL: "https://refused.example/"}},
			Relationships: []Relationship{{From: "REFUSED-FROM", To: "REFUSED-TO", Type: "REFUSED-TYPE"}}},
	)
	f.add("legacy", Unit{ID: "refused-unit", Path: "REFUSED-PATH", Intent: "REFUSED-INTENT", Audience: []string{"agent"}}, "REFUSED-CONTENT")
	cs := connect(t, f, testConfig())

	var out ManifestsOutput
	res := call(t, cs, ToolListManifests, nil, &out)
	if res.IsError {
		t.Fatalf("failed: %s", raw(t, res))
	}
	var list []map[string]any
	if err := json.Unmarshal([]byte(texts(res)[0]), &list); err != nil || len(list) != 2 {
		t.Fatalf("text %q: %v", texts(res)[0], err)
	}
	wantFirst := map[string]any{
		"id": "platform", "url": "https://example.org/platform/knowledge.yaml", "label": "Platform",
		"relationship": "foundation", "has_local_mirror": true, "update_frequency": "weekly",
		"version_pin": "1.2.0", "version_policy": "exact", "temporal": nil, "temporally_active": true,
	}
	if !reflect.DeepEqual(list[0], wantFirst) {
		t.Errorf("first entry:\n got %v\nwant %v", list[0], wantFirst)
	}
	if list[1]["label"] != nil || list[1]["temporally_active"] != false {
		t.Errorf("second entry: %v", list[1])
	}

	wantServed := []ServedManifest{
		{ID: "", Project: "Acme Docs", Trust: TrustInfo{Tier: TierUnsigned, Reasons: []string{}}, Served: true},
		{ID: "platform", Project: "Platform", Trust: TrustInfo{Tier: TierKnown, Reasons: []string{"key_not_allowlisted"}}, Served: true},
		{ID: "legacy", Trust: TrustInfo{Tier: TierFailed, Reasons: []string{"signature_invalid"}}, Served: false, Refusal: CodeManifestRefused},
	}
	if !reflect.DeepEqual(out.Served, wantServed) {
		t.Errorf("served:\n got %+v\nwant %+v", out.Served, wantServed)
	}
	// The federation entry of the refused source is the primary manifest's
	// text and stays; what the refused manifest says about itself is nowhere,
	// on any path.
	index, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "knowledge://acme-docs/manifest"})
	if err != nil {
		t.Fatal(err)
	}
	var search SearchOutput
	found := call(t, cs, ToolSearch, map[string]any{"query": "", "limit": 0, "include_all_temporal": true}, &search)
	listed, cursors := walkResourceList(t, cs)
	everything := raw(t, res) + raw(t, index) + raw(t, found) + raw(t, listed) + raw(t, cursors)
	if strings.Contains(strings.ToUpper(everything), "REFUSED-") || strings.Contains(everything, "refused-unit") {
		t.Errorf("text of the refused manifest reached the client: %s", everything)
	}
	if !strings.Contains(everything, "https://example.org/legacy/knowledge.yaml") {
		t.Error("the federation entry of the refused source is not listed")
	}

	out = ManifestsOutput{}
	call(t, cs, ToolListManifests, map[string]any{"as_of": "2026-01-15"}, &out)
	if !out.Results[1].TemporallyActive {
		t.Error("as_of inside the window: the source is not active")
	}
	res = call(t, cs, ToolListManifests, map[string]any{"as_of": "last week"}, &out)
	if !res.IsError || out.Error.Code != CodeInvalidAsOf {
		t.Errorf("a bad as_of: %s", raw(t, res))
	}
}

// TestFloorOfAServedManifestOnly (finding FD36): a manifest that the server
// refuses sets no floor, because nothing it says is shown, and the floor of a
// governing manifest is not one on the units of another source.
func TestFloorOfAServedManifestOnly(t *testing.T) {
	const provider = "agents.governing.example"
	for _, requireTrusted := range []bool{false, true} {
		f := docsFixture()
		f.manifests[0].Trust = Trust{Tier: TierTrusted}
		f.manifests[0].Federation = []FederationEntry{{ID: "org", MayGovern: true}, {ID: "team"}}
		f.manifests = append(f.manifests,
			Manifest{ID: "org", Trust: Trust{Tier: TierKnown}, Floor: &Floor{Attestation: Attestation{Required: true, TrustedProviders: []string{provider}}, Weaker: "it asks for less"}},
			Manifest{ID: "team", Trust: Trust{Tier: TierTrusted}})
		f.add("", Unit{ID: "payroll", Path: "p.md", Audience: []string{"agent"}, Access: "restricted"}, "salaries\n")
		f.add("team", Unit{ID: "theirs", Path: "t.md", Audience: []string{"agent"}, Access: "restricted"}, "theirs\n")
		cfg := testConfig()
		cfg.Credential, cfg.RequireTrusted = CredentialPresented, requireTrusted
		cs := connect(t, f, cfg)

		var own, theirs, served UnitOutput
		refused := call(t, cs, ToolGetUnit, map[string]any{"unit_id": "payroll"}, &own)
		call(t, cs, ToolGetUnit, map[string]any{"unit_id": "theirs"}, &theirs)
		if own.Error == nil || theirs.Error == nil || own.Error.Code != CodeAttestationRequired || theirs.Error.Code != CodeAttestationRequired {
			t.Fatalf("without a credential: %+v, %+v", own.Error, theirs.Error)
		}
		if got := strings.Contains(raw(t, refused), provider); got == requireTrusted {
			t.Errorf("require trusted %v: the refusal names the governing provider: %v", requireTrusted, got)
		}
		if _, there := theirs.Error.Data["governing_requirements"]; there {
			t.Errorf("a floor on a unit of another source: %+v", theirs.Error.Data)
		}
		call(t, cs, ToolGetUnit, map[string]any{"unit_id": "payroll", "attestation": "x"}, &served)
		if got := strings.Contains(raw(t, served), string(diag.GovernedAttestationWeaker)); got == requireTrusted {
			t.Errorf("require trusted %v: the unit has the warning: %v", requireTrusted, got)
		}
	}
}

// TestFederationNamespace checks the merged namespace of the reference
// server: one slug, the first unit with an id wins, and a result names the
// source manifest.
func TestFederationNamespace(t *testing.T) {
	f := docsFixture()
	f.manifests[0].Federation = []FederationEntry{{ID: "platform", URL: "https://example.org/knowledge.yaml", HasLocalMirror: true}}
	f.manifests = append(f.manifests, Manifest{ID: "platform", Project: "Platform", Trust: Trust{Tier: TierUnsigned}})
	f.add("platform", Unit{ID: "deploy-guide", Path: "x.md", Intent: "shadowed", Audience: []string{"agent"}}, "shadowed\n")
	f.add("platform", Unit{ID: "platform-guide", Path: "p.md", Intent: "platform deploy", Audience: []string{"agent"}}, "platform\n")
	cs := connect(t, f, testConfig())

	var unit UnitOutput
	call(t, cs, ToolGetUnit, map[string]any{"unit_id": "deploy-guide"}, &unit)
	if unit.Results[0].Content != "# Deploy\n" || unit.Results[0].SourceManifest != nil {
		t.Errorf("the primary manifest's unit does not win: %+v", unit.Results[0])
	}
	unit = UnitOutput{}
	call(t, cs, ToolGetUnit, map[string]any{"unit_id": "platform-guide"}, &unit)
	got := unit.Results[0]
	if got.Content != "platform\n" || got.SourceManifest == nil || *got.SourceManifest != "platform" ||
		got.URI != "knowledge://acme-docs/platform-guide" {
		t.Errorf("the federation unit: %+v", got)
	}

	var search SearchOutput
	call(t, cs, ToolSearch, map[string]any{"query": "platform"}, &search)
	if len(search.Results) != 1 || *search.Results[0].SourceManifest != "platform" {
		t.Errorf("search: %+v", search.Results)
	}
}

// TestRefusedManifestCannotShadow checks that a federation source that is
// refused does not take an id from a manifest that is served.
func TestRefusedManifestCannotShadow(t *testing.T) {
	f := newFake("Acme Docs")
	f.source(Manifest{ID: "bad", Project: "Bad", Trust: Trust{Tier: TierFailed}})
	f.source(Manifest{ID: "good", Project: "Good", Trust: Trust{Tier: TierUnsigned}})
	f.add("bad", Unit{ID: "guide", Path: "g.md", Intent: "from the refused manifest", Audience: []string{"agent"}}, "bad\n")
	f.add("good", Unit{ID: "guide", Path: "g.md", Intent: "from the served manifest", Audience: []string{"agent"}}, "good\n")
	cs := connect(t, f, testConfig())
	var out UnitOutput
	res := call(t, cs, ToolGetUnit, map[string]any{"unit_id": "guide"}, &out)
	if res.IsError || out.Results[0].Content != "good\n" {
		t.Errorf("got %s", raw(t, res))
	}
}

func TestUnitIDsThatAreNotPlain(t *testing.T) {
	f := newFake("Acme Docs")
	odd := []string{"manifest", "a/b", "with space", "q?x=1#frag", "%2e%2e", "ünïcode", "..", strings.Repeat("x", 150)}
	for _, id := range odd {
		f.add("", Unit{ID: id, Path: "p.md", Intent: "odd id", Audience: []string{"agent"}}, "content of "+id)
	}
	f.add("", Unit{ID: "", Path: "p.md", Intent: "no id"}, "never served")
	cs := connect(t, f, testConfig())

	for r, err := range cs.Resources(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		res, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: r.URI})
		if err != nil {
			t.Errorf("listed resource %s cannot be read: %v", r.URI, err)
			continue
		}
		if r.Name == "manifest" {
			// The index keeps its URI; the unit with this id has none.
			if res.Contents[0].MIMEType != "application/json" {
				t.Errorf("the index URI serves a unit: %+v", res.Contents[0])
			}
			continue
		}
		if want := "content of " + r.Name; res.Contents[0].Text != want {
			t.Errorf("%s: content %q, want %q", r.URI, res.Contents[0].Text, want)
		}
	}
	for _, id := range odd {
		var out UnitOutput
		res := call(t, cs, ToolGetUnit, map[string]any{"unit_id": id}, &out)
		if res.IsError || out.Results[0].Content != "content of "+id {
			t.Errorf("get_unit %q: %s", id, raw(t, res))
		}
	}
}

func TestStartIsRefused(t *testing.T) {
	tests := []struct {
		name  string
		trust Trust
		cfg   func(*Config)
		code  string
	}{
		{"tier failed", Trust{Tier: TierFailed, Reasons: []string{"signature_invalid"}}, func(*Config) {}, CodeManifestRefused},
		{"an unknown tier", Trust{Tier: "platinum"}, func(*Config) {}, CodeManifestRefused},
		{"no tier", Trust{}, func(*Config) {}, CodeManifestRefused},
		{"unsigned when trusted is required", Trust{Tier: TierUnsigned}, func(c *Config) { c.RequireTrusted = true }, CodeManifestUntrusted},
		{"known when trusted is required", Trust{Tier: TierKnown}, func(c *Config) { c.RequireTrusted = true }, CodeManifestUntrusted},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := docsFixture()
			f.manifests[0].Trust = tt.trust
			cfg := testConfig()
			tt.cfg(&cfg)
			_, err := New(context.Background(), f, cfg)
			var start *StartError
			if !errors.As(err, &start) || start.Code != tt.code {
				t.Fatalf("New: %v, want a StartError with code %s", err, tt.code)
			}
			if !reflect.DeepEqual(start.Reasons, tt.trust.Reasons) {
				t.Errorf("reasons %v, want %v", start.Reasons, tt.trust.Reasons)
			}
		})
	}

	t.Run("trusted when trusted is required", func(t *testing.T) {
		f := docsFixture()
		f.manifests[0].Trust = Trust{Tier: TierTrusted}
		cfg := testConfig()
		cfg.RequireTrusted = true
		if _, err := New(context.Background(), f, cfg); err != nil {
			t.Errorf("New: %v", err)
		}
	})
	t.Run("configuration errors", func(t *testing.T) {
		coded := func(what, code string, cat Catalog, cfg Config) {
			t.Helper()
			srv, err := New(context.Background(), cat, cfg)
			var start *StartError
			if srv != nil || !errors.As(err, &start) || start.Code != code {
				t.Errorf("%s: server %v, error %v, want the code %s", what, srv != nil, err, code)
			}
		}
		cfg := testConfig()
		cfg.SensitivityMax = "secret"
		coded("an unknown ceiling", CodeConfigInvalid, docsFixture(), cfg)
		cfg = testConfig()
		cfg.MaxContentBytes = -1
		coded("a negative content limit", CodeConfigInvalid, docsFixture(), cfg)
		coded("no catalog", CodeConfigInvalid, nil, testConfig())
		empty := newFake("x")
		empty.manifests = nil
		coded("no manifest", CodeCatalogInvalid, empty, testConfig())
	})
}

func TestProjectSlug(t *testing.T) {
	// The expected values are what the reference server's toProjectSlug
	// returns, except the last three, where it returns an empty slug.
	for project, want := range map[string]string{
		"Acme Docs":          "acme-docs",
		"my-project":         "my-project",
		"  Hello, World!  ":  "hello-world",
		"a__b--c":            "a-b-c",
		"Café Menu":          "caf-menu",
		"v2.0 API":           "v2-0-api",
		"\u0130stanbul":      "i-stanbul",
		"K8s \u212Aelvin":    "k8s-kelvin",
		"UPPER":              "upper",
		"":                   "kcp",
		"!!!":                "kcp",
		"\u65e5\u672c\u8a9e": "kcp",
	} {
		if got := projectSlug(project); got != want {
			t.Errorf("projectSlug(%q) = %q, want %q", project, got, want)
		}
	}
}

func TestRunStopsWhenTheContextIsCancelled(t *testing.T) {
	srv, err := New(context.Background(), docsFixture(), testConfig())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	serverSide, clientSide := mcp.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx, serverSide) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "0"}, nil)
	cs, err := client.Connect(ctx, clientSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Run returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after the context was cancelled")
	}
}
