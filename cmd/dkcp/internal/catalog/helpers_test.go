package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/query"
	"github.com/descoped/dkcp/signature"
)

// testNow is the clock of every test: the middle of 15 June 2026, UTC.
var testNow = time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

func clock() time.Time { return testNow }

// writeTree writes files into a new directory and returns it.
func writeTree(t testing.TB, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		write(t, dir, name, content)
	}
	return dir
}

func write(t testing.TB, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// head is the start of a small manifest; units follow it.
const head = "kcp_version: \"0.34\"\nproject: catalog-test\nversion: 1.0.0\nupdated: \"2026-06-01\"\nunits:\n"

// unitYAML is one unit; extra lines are indented by the function.
func unitYAML(id, path string, extra ...string) string {
	s := fmt.Sprintf("  - id: %s\n    path: %s\n    intent: \"What is %s?\"\n    scope: global\n", id, path, id)
	if !strings.Contains(strings.Join(extra, "\n"), "audience:") {
		s += "    audience: [agent]\n"
	}
	if !strings.Contains(strings.Join(extra, "\n"), "triggers:") {
		s += "    triggers: [handbook]\n"
	}
	for _, line := range extra {
		s += "    " + line + "\n"
	}
	return s
}

// options are the options of a test: no allowlist file, an unknown origin
// that does not depend on where the test runs, and the fixed clock.
func options() Options { return Options{Now: clock} }

func open(t testing.TB, dir string, opts Options) *Catalog {
	t.Helper()
	c, err := Open(context.Background(), filepath.Join(dir, "knowledge.yaml"), opts)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// startCode is the code of a StartError.
func startCode(t testing.TB, err error) string {
	t.Helper()
	var start *mcpserver.StartError
	if !errors.As(err, &start) {
		t.Fatalf("not a StartError: %v", err)
	}
	return start.Code
}

// codeOf is the code of an error of Read, as package trust gave it.
func codeOf(err error) string {
	var coded *mcpserver.Error
	switch {
	case errors.As(err, &coded):
		return coded.Code
	case errors.Is(err, mcpserver.ErrTooLarge):
		return integrity.CodeTooLarge
	case errors.Is(err, mcpserver.ErrOutsideRoot):
		return integrity.CodeEscapesRoot
	}
	return ""
}

// warned are the codes of the warnings of an answer.
func warned(warnings []mcpserver.Warning) []string {
	var codes []string
	for _, w := range warnings {
		codes = append(codes, w.Code)
	}
	return codes
}

func newKey(t testing.TB) *signature.PrivateKey {
	t.Helper()
	key, err := signature.GenerateKey(signature.EdDSA)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func signed(t testing.TB, text, keyID string, key *signature.PrivateKey) string {
	t.Helper()
	envelope, err := signature.Sign([]byte(text), signature.Signer{KeyID: keyID, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	return string(envelope)
}

func allowlistYAML(keyID string, key *signature.PrivateKey, domains ...string) string {
	s := fmt.Sprintf("keys:\n  - key_id: %q\n    algorithm: EdDSA\n    public_key: %q\n", keyID, key.PublicKey())
	if len(domains) > 0 {
		s += fmt.Sprintf("    scope:\n      domains: [%q]\n", strings.Join(domains, `", "`))
	}
	return s
}

// allowlistFile writes an allowlist outside the manifest's tree.
func allowlistFile(t testing.TB, text string) string {
	t.Helper()
	return filepath.Join(writeTree(t, map[string]string{"trusted-keys.yaml": text}), "trusted-keys.yaml")
}

func newServer(t testing.TB, c mcpserver.Catalog, cfg mcpserver.Config) *mcpserver.Server {
	t.Helper()
	cfg.Now = clock
	srv, err := mcpserver.New(context.Background(), c, cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return srv
}

// overMemory connects a client to the server over the in-memory transport.
func overMemory(t testing.TB, srv *mcpserver.Server) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	serverSide, clientSide := mcp.NewInMemoryTransports()
	done := make(chan struct{})
	go func() { defer close(done); _ = srv.Run(ctx, serverSide) }()
	return connect(t, clientSide, func() { cancel(); <-done })
}

// overHTTP connects a client to the server over HTTP on a loopback port.
func overHTTP(t testing.TB, srv *mcpserver.Server) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	hs, err := srv.ListenHTTP(ctx, mcpserver.HTTPConfig{Listen: "127.0.0.1:0"})
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); _ = hs.Serve(ctx) }()
	return connect(t, &mcp.StreamableClientTransport{Endpoint: hs.URL(), MaxRetries: -1, DisableStandaloneSSE: true},
		func() { cancel(); <-done })
}

func connect(t testing.TB, transport mcp.Transport, stop func()) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0"}, nil)
	cs, err := client.Connect(context.Background(), transport, nil)
	if err != nil {
		stop()
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { cs.Close(); stop() })
	return cs
}

// transports are the two ways a test reaches the server.
var transports = map[string]func(testing.TB, *mcpserver.Server) *mcp.ClientSession{
	"in-memory": overMemory, "http": overHTTP,
}

func callTool(cs *mcp.ClientSession, tool string, args map[string]any, out any) error {
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return err
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

func call(t testing.TB, cs *mcp.ClientSession, tool string, args map[string]any, out any) {
	t.Helper()
	if err := callTool(cs, tool, args, out); err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
}

// getUnit calls get_unit and returns the content or the refusal's code.
func getUnit(t testing.TB, cs *mcp.ClientSession, id string) (content, code string) {
	t.Helper()
	var out mcpserver.UnitOutput
	call(t, cs, mcpserver.ToolGetUnit, map[string]any{"unit_id": id}, &out)
	if out.Error != nil {
		return "", out.Error.Code
	}
	if len(out.Results) != 1 {
		t.Fatalf("get_unit %s: %d results", id, len(out.Results))
	}
	return out.Results[0].Content, ""
}

// resourceCode reads a resource and returns the text or the refusal's code.
func resourceCode(cs *mcp.ClientSession, uri string) (text, code string) {
	res, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: uri})
	if err != nil {
		var werr *jsonrpc.Error
		var data struct {
			Code string `json:"code"`
		}
		if errors.As(err, &werr) && json.Unmarshal(werr.Data, &data) == nil && data.Code != "" {
			return "", data.Code
		}
		return "", err.Error()
	}
	for _, c := range res.Contents {
		text += c.Text
	}
	return text, ""
}

// listed returns the unit ids of resources/list, by their URI's last part.
func listed(t testing.TB, cs *mcp.ClientSession) []string {
	t.Helper()
	var ids []string
	for r, err := range cs.Resources(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		if id := r.URI[strings.LastIndex(r.URI, "/")+1:]; id != "manifest" {
			ids = append(ids, id)
		}
	}
	return ids
}

func search(t testing.TB, cs *mcp.ClientSession, args map[string]any) mcpserver.SearchOutput {
	t.Helper()
	var out mcpserver.SearchOutput
	call(t, cs, mcpserver.ToolSearch, args, &out)
	return out
}

func hitIDs(out mcpserver.SearchOutput) []string {
	var ids []string
	for _, r := range out.Results {
		ids = append(ids, r.UnitID)
	}
	return ids
}

// logBuffer is a log that one goroutine writes and another reads.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *logBuffer) logger() *slog.Logger { return slog.New(slog.NewTextHandler(b, nil)) }

// countByCode is what search_knowledge returns for the exclusions of a query.
func countByCode(excluded []query.Exclusion) map[string]int {
	counts := map[string]int{}
	for _, x := range excluded {
		counts[x.Code]++
	}
	return counts
}
