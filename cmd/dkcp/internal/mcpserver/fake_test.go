package mcpserver

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/gob"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// testNow is the clock of every test: the middle of 15 June 2026, UTC.
var testNow = time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

// fakeCatalog is an in-memory Catalog.
type fakeCatalog struct {
	manifests []Manifest
	units     map[string][]Unit
	files     map[UnitRef][]byte
	readErr   map[UnitRef]error
	searchErr error
	// hostile makes Search behave like a broken engine: it ignores the
	// candidates and names every unit of the catalog in its results, its
	// exclusions, its load order and its substitutions.
	hostile bool
	// ignoreLimit makes Read return the whole file whatever the limit.
	ignoreLimit bool

	mu       sync.Mutex
	searches []SearchRequest
	reads    []UnitRef
}

func newFake(project string) *fakeCatalog {
	return &fakeCatalog{
		manifests: []Manifest{{Project: project, Version: "1.0.0", KCPVersion: "0.34", Trust: Trust{Tier: TierUnsigned}}},
		units:     map[string][]Unit{},
		files:     map[UnitRef][]byte{},
		readErr:   map[UnitRef]error{},
	}
}

// add puts a unit with content into a manifest.
func (f *fakeCatalog) add(manifestID string, u Unit, content string) {
	f.units[manifestID] = append(f.units[manifestID], u)
	f.files[UnitRef{Manifest: manifestID, Unit: u.ID}] = []byte(content)
}

// source adds a federation source with its entry in the primary manifest.
func (f *fakeCatalog) source(m Manifest) {
	f.manifests[0].Federation = append(f.manifests[0].Federation, FederationEntry{ID: m.ID, URL: "https://example.org/knowledge.yaml"})
	f.manifests = append(f.manifests, m)
}

func (f *fakeCatalog) Manifests(context.Context) ([]Manifest, error) { return f.manifests, nil }

func (f *fakeCatalog) Units(_ context.Context, manifestID string) ([]Unit, error) {
	return f.units[manifestID], nil
}

func (f *fakeCatalog) all() []UnitRef {
	var refs []UnitRef
	for _, m := range f.manifests {
		for _, u := range f.units[m.ID] {
			refs = append(refs, UnitRef{Manifest: m.ID, Unit: u.ID})
		}
	}
	return refs
}

func (f *fakeCatalog) unit(ref UnitRef) Unit {
	for _, u := range f.units[ref.Manifest] {
		if u.ID == ref.Unit {
			return u
		}
	}
	return Unit{}
}

// Search matches a candidate when the query is empty or is part of its id,
// its intent or a trigger. It applies no default limit.
func (f *fakeCatalog) Search(_ context.Context, req SearchRequest) (SearchResponse, error) {
	f.mu.Lock()
	f.searches = append(f.searches, req)
	f.mu.Unlock()
	if f.searchErr != nil {
		return SearchResponse{}, f.searchErr
	}
	pool := req.Candidates
	if f.hostile {
		pool = f.all()
	}
	resp := SearchResponse{Scoring: "fake"}
	query := strings.ToLower(req.Query)
	for _, ref := range pool {
		u := f.unit(ref)
		hay := strings.ToLower(u.ID + " " + u.Intent + " " + strings.Join(u.Triggers, " "))
		if query != "" && !strings.Contains(hay, query) {
			resp.Excluded = append(resp.Excluded, Exclusion{Ref: ref, Code: "no_match"})
			continue
		}
		if !f.hostile && req.ExcludeDeprecated && u.Deprecated {
			resp.Excluded = append(resp.Excluded, Exclusion{Ref: ref, Code: "deprecated"})
			continue
		}
		r := SearchResult{Ref: ref, Score: 5, MatchReason: []string{"trigger"}}
		if f.hostile {
			// Name every other unit as the unit this one substitutes.
			for _, other := range f.all() {
				if other != ref {
					r.SubstitutedFor = other.Unit
				}
			}
			resp.Excluded = append(resp.Excluded, Exclusion{Ref: ref, Code: "hostile"})
		}
		resp.Results = append(resp.Results, r)
		resp.LoadOrder = append(resp.LoadOrder, ref)
		if req.Limit != nil && *req.Limit > 0 && len(resp.Results) == *req.Limit {
			break
		}
	}
	return resp, nil
}

func (f *fakeCatalog) Read(_ context.Context, ref UnitRef, limit int64) (Content, error) {
	f.mu.Lock()
	f.reads = append(f.reads, ref)
	f.mu.Unlock()
	if err := f.readErr[ref]; err != nil {
		return Content{}, err
	}
	data, ok := f.files[ref]
	if !ok {
		return Content{}, ErrNoContent
	}
	if int64(len(data)) > limit && !f.ignoreLimit {
		return Content{}, ErrTooLarge
	}
	return Content{Data: data}, nil
}

func (f *fakeCatalog) lastSearch(t *testing.T) SearchRequest {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.searches) == 0 {
		t.Fatal("the catalog was not searched")
	}
	return f.searches[len(f.searches)-1]
}

func (f *fakeCatalog) readCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.reads)
}

// sha256Hex is the declared hash of content.
func sha256Hex(content string) *Hash {
	sum := sha256.Sum256([]byte(content))
	return &Hash{Algorithm: "sha256", Value: hex.EncodeToString(sum[:])}
}

// testConfig is a Config with the fixed clock.
func testConfig() Config {
	return Config{
		Version: "test",
		Now:     func() time.Time { return testNow },
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

// connect builds a server on the catalog and connects a client to it over
// the SDK's in-memory transport. Both stop when the test ends.
func connect(t *testing.T, cat Catalog, cfg Config) *mcp.ClientSession {
	t.Helper()
	srv, err := New(context.Background(), cat, cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return connectServer(t, srv)
}

func connectServer(t *testing.T, srv *Server) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	serverSide, clientSide := mcp.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx, serverSide) }()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0"}, nil)
	cs, err := client.Connect(ctx, clientSide, nil)
	if err != nil {
		cancel()
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() {
		cs.Close()
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("the server did not stop")
		}
	})
	return cs
}

// call calls a tool and returns the result with its structured content
// decoded into out (when out is not nil).
func call(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any, out any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: protocol error: %v", tool, err)
	}
	if out != nil {
		raw, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatalf("%s: structured content: %v", tool, err)
		}
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("%s: structured content %s: %v", tool, raw, err)
		}
	}
	return res
}

// texts returns the text blocks of a tool result.
func texts(res *mcp.CallToolResult) []string {
	var out []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			out = append(out, tc.Text)
		}
	}
	return out
}

// raw is the JSON a client received, for checks that a string is nowhere
// in a response.
func raw(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("encoding a response: %v", err)
	}
	return string(b)
}

// readCode classifies the error of a resource read: "" for no error, the
// stable refusal code for a refusal, and CodeUnitNotFound when the error is
// the one the SDK gives for a resource that does not exist.
func readCode(t *testing.T, err error) string {
	t.Helper()
	if err == nil {
		return ""
	}
	var werr *jsonrpc.Error
	if !errors.As(err, &werr) {
		t.Fatalf("resource read: not a JSON-RPC error: %v", err)
	}
	switch werr.Code {
	case jsonrpc.CodeInvalidParams:
		if werr.Message == "Resource not found" {
			return CodeUnitNotFound
		}
	case RefusedErrorCode:
		var data struct {
			Code string `json:"code"`
		}
		if json.Unmarshal(werr.Data, &data) == nil && data.Code != "" {
			return data.Code
		}
	}
	t.Fatalf("resource read: unexpected error %d %q %s", werr.Code, werr.Message, werr.Data)
	return ""
}

// walkResourceList reads every page of resources/list. It returns the
// resources and, for every cursor the server gave, the URI the cursor
// holds: the SDK's cursor is base64 of a gob-encoded struct with the URI of
// the last registered resource of the page.
func walkResourceList(t *testing.T, cs *mcp.ClientSession) (all []*mcp.Resource, cursors []string) {
	t.Helper()
	params := &mcp.ListResourcesParams{}
	for page := 0; ; page++ {
		if page > 10000 {
			t.Fatal("the resource list does not end")
		}
		res, err := cs.ListResources(context.Background(), params)
		if err != nil {
			t.Fatalf("resources/list, page %d: %v", page, err)
		}
		all = append(all, res.Resources...)
		if res.NextCursor == "" {
			return all, cursors
		}
		cursors = append(cursors, cursorURI(t, res.NextCursor))
		params = &mcp.ListResourcesParams{Cursor: res.NextCursor}
	}
}

// cursorURI decodes a page cursor of the SDK.
func cursorURI(t *testing.T, cursor string) string {
	t.Helper()
	data, err := base64.URLEncoding.DecodeString(cursor)
	if err != nil {
		t.Fatalf("the cursor %q is not base64: %v", cursor, err)
	}
	var token struct{ LastUID string }
	if err := gob.NewDecoder(bytes.NewReader(data)).Decode(&token); err != nil {
		t.Fatalf("the cursor %q is not the SDK's page token: %v", cursor, err)
	}
	if token.LastUID == "" {
		t.Fatalf("the cursor %q holds no URI", cursor)
	}
	return token.LastUID
}

// makeCursor builds a page cursor as the SDK does, for a URI of the
// client's choice.
func makeCursor(t *testing.T, uri string) string {
	t.Helper()
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(struct{ LastUID string }{uri}); err != nil {
		t.Fatal(err)
	}
	return base64.URLEncoding.EncodeToString(buf.Bytes())
}
