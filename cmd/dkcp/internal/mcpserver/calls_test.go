package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// hooked is a catalog whose methods the test replaces.
type hooked struct {
	*fakeCatalog
	manifests func(context.Context) ([]Manifest, error)
	units     func(context.Context, string) ([]Unit, error)
	read      func(context.Context, UnitRef) (Content, error)
	search    func(context.Context) (SearchResponse, error)
}

func (h *hooked) Manifests(ctx context.Context) ([]Manifest, error) {
	if h.manifests != nil {
		return h.manifests(ctx)
	}
	return h.fakeCatalog.Manifests(ctx)
}

func (h *hooked) Units(ctx context.Context, id string) ([]Unit, error) {
	if h.units != nil {
		return h.units(ctx, id)
	}
	return h.fakeCatalog.Units(ctx, id)
}

func (h *hooked) Read(ctx context.Context, ref UnitRef, limit int64) (Content, error) {
	if h.read != nil {
		return h.read(ctx, ref)
	}
	return h.fakeCatalog.Read(ctx, ref, limit)
}

func (h *hooked) Search(ctx context.Context, req SearchRequest) (SearchResponse, error) {
	if h.search != nil {
		return h.search(ctx)
	}
	return h.fakeCatalog.Search(ctx, req)
}

// codeOf returns the JSON-RPC code of an error and the stable code in its
// data.
func codeOf(t *testing.T, err error) (int64, string) {
	t.Helper()
	var werr *jsonrpc.Error
	if !errors.As(err, &werr) {
		t.Fatalf("not a JSON-RPC error: %v", err)
	}
	var data struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(werr.Data, &data)
	return werr.Code, data.Code
}

// serveOverHTTP serves srv on a loopback port until the test ends.
func serveOverHTTP(t *testing.T, srv *Server) string {
	t.Helper()
	hs, err := srv.ListenHTTP(context.Background(), HTTPConfig{Listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- hs.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	return hs.URL()
}

func newServer(t *testing.T, cat Catalog, change func(*Config)) *Server {
	t.Helper()
	cfg := testConfig()
	if change != nil {
		change(&cfg)
	}
	srv, err := New(context.Background(), cat, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

func readUnit(id int, uri string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"resources/read","params":{"uri":%q}}`, id, uri)
}

// batchOf is a batch of n reads of one URI.
func batchOf(n int, uri string) string {
	reads := make([]string, n)
	for i := range reads {
		reads[i] = readUnit(i+1, uri)
	}
	return "[" + strings.Join(reads, ",") + "]"
}

// The one protocol version of the SDK that has batches over HTTP.
var withBatches = map[string]string{"Mcp-Protocol-Version": "2025-03-26"}

type panicText struct{}

func (panicText) Error() string { return "SECRET /srv/private \x1b[2J\nforged line" }

// TestPanicEndsOneRequest panics in every call below a handler, and ends
// the goroutine with runtime.Goexit. The client gets an internal error with
// a code and nothing of the panic, the log has one escaped line, and the
// session goes on.
func TestPanicEndsOneRequest(t *testing.T) {
	crashes := map[string]func(){
		"panic":  func() { panic(panicText{}) },
		"goexit": runtime.Goexit,
		// A panic of the runtime. Not a nil dereference, which is a hardware
		// exception: on Windows with some processors Go 1.27.5 can end the
		// process for one that is recovered (golang/go#81238).
		"runtime error": func() {
			var units []Unit
			_ = units[len(units)]
		},
	}
	for name, crash := range crashes {
		t.Run(name, func(t *testing.T) {
			cat := &hooked{fakeCatalog: docsFixture()}
			restricted := agentUnit("restricted")
			restricted.Access = "restricted"
			cat.add("", restricted, "x")
			var log reviewLog
			armed := false
			cfg := testConfig()
			cfg.Logger = slog.New(slog.NewTextHandler(&log, nil))
			cfg.Credential = func(context.Context, Credential) bool {
				if armed {
					crash()
				}
				return true
			}
			cs := connect(t, cat, cfg)
			armed = true
			cat.read = func(context.Context, UnitRef) (Content, error) { crash(); return Content{}, nil }
			cat.search = func(context.Context) (SearchResponse, error) { crash(); return SearchResponse{}, nil }

			ctx := context.Background()
			for what, ask := range map[string]func() error{
				"search": func() error {
					_, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: ToolSearch, Arguments: map[string]any{}})
					return err
				},
				"get_unit": func() error {
					_, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: ToolGetUnit, Arguments: map[string]any{"unit_id": "deploy-guide"}})
					return err
				},
				"read": func() error {
					_, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "knowledge://acme-docs/deploy-guide"})
					return err
				},
				"the credential check, in the list": func() error {
					_, err := cs.ListResources(ctx, nil)
					return err
				},
			} {
				err := ask()
				if err == nil {
					t.Errorf("%s: answered as if nothing happened", what)
					continue
				}
				if rpc, code := codeOf(t, err); rpc != jsonrpc.CodeInternalError || code != CodeInternalError || strings.Contains(err.Error(), "SECRET") {
					t.Errorf("%s: %v (%d, %s)", what, err, rpc, code)
				}
			}
			for _, line := range strings.Split(strings.TrimSpace(log.String()), "\n") {
				if !strings.HasPrefix(line, "time=") || strings.Contains(line, "\x1b") {
					t.Errorf("a log line the panic wrote: %q", line)
				}
			}
			if !strings.Contains(log.String(), "a call panicked") && name != "goexit" {
				t.Errorf("the log does not name the panic: %s", log.String())
			}
			// Every place is free again and the session works.
			armed, cat.read, cat.search = false, nil, nil
			if res := call(t, cs, ToolGetUnit, map[string]any{"unit_id": "deploy-guide"}, nil); res.IsError {
				t.Errorf("after the panics: %s", raw(t, res))
			}
		})
	}
}

// TestCatalogThatFailsAtStart checks that New returns with a code when the
// catalog panics or never answers.
func TestCatalogThatFailsAtStart(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	for name, build := range map[string]func(*hooked){
		"Manifests panics":     func(h *hooked) { h.manifests = func(context.Context) ([]Manifest, error) { panic("x") } },
		"Units panics":         func(h *hooked) { h.units = func(context.Context, string) ([]Unit, error) { panic("x") } },
		"Manifests never ends": func(h *hooked) { h.manifests = func(context.Context) ([]Manifest, error) { <-block; return nil, nil } },
		"Units never ends":     func(h *hooked) { h.units = func(context.Context, string) ([]Unit, error) { <-block; return nil, nil } },
		"Manifests, a nil error": func(h *hooked) {
			h.manifests = func(context.Context) ([]Manifest, error) { var e *Error; return nil, e }
		},
	} {
		cat := &hooked{fakeCatalog: docsFixture()}
		build(cat)
		cfg := testConfig()
		cfg.CallTimeout = 50 * time.Millisecond
		srv, err := New(context.Background(), cat, cfg)
		var start *StartError
		if srv != nil || !errors.As(err, &start) || start.Code != CodeCatalogFailed {
			t.Errorf("%s: %v", name, err)
		}
	}
	cfg := testConfig()
	cfg.CallTimeout = -1
	var start *StartError
	if _, err := New(context.Background(), docsFixture(), cfg); !errors.As(err, &start) || start.Code != CodeConfigInvalid {
		t.Errorf("a negative timeout: %v", err)
	}
}

// TestCallTimeout gives the catalog a deadline, once with a catalog that
// honours it and once with one that does not.
func TestCallTimeout(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	for name, wait := range map[string]func(context.Context){
		"honours the context": func(ctx context.Context) { <-ctx.Done() },
		"ignores the context": func(context.Context) { <-block },
	} {
		cat := &hooked{fakeCatalog: docsFixture()}
		// The server answers at the deadline and does not wait for the
		// catalog, so the test does.
		returned := make(chan error, 1)
		cat.read = func(ctx context.Context, _ UnitRef) (Content, error) {
			wait(ctx)
			returned <- ctx.Err()
			return Content{}, ctx.Err()
		}
		cfg := testConfig()
		cfg.CallTimeout = 50 * time.Millisecond
		cs := connect(t, cat, cfg)
		_, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: ToolGetUnit, Arguments: map[string]any{"unit_id": "deploy-guide"}})
		if rpc, code := codeOf(t, err); rpc != jsonrpc.CodeInternalError || code != CodeCallTimeout {
			t.Errorf("%s: %v (%s)", name, err, code)
		}
		if name == "honours the context" {
			select {
			case err := <-returned:
				if err == nil {
					t.Errorf("%s: the catalog's context did not end", name)
				}
			case <-time.After(10 * time.Second):
				t.Errorf("%s: the catalog did not return", name)
			}
		}
		if _, err := cs.ListTools(context.Background(), nil); err != nil {
			t.Errorf("%s: the session is broken: %v", name, err)
		}
	}
}

// TestCallsInFlightAreBounded leaves calls behind in a catalog that ignores
// its context. At the limit the server refuses with server_busy, never
// starts one more, and serves again when a call returns.
func TestCallsInFlightAreBounded(t *testing.T) {
	block := make(chan struct{})
	var running atomic.Int64
	cat := &hooked{fakeCatalog: docsFixture()}
	cat.read = func(context.Context, UnitRef) (Content, error) {
		running.Add(1)
		defer running.Add(-1)
		<-block
		return Content{Data: []byte("# Deploy\n")}, nil
	}
	srv := newServer(t, cat, func(c *Config) { c.CallTimeout = 300 * time.Millisecond })
	get := func(cs *mcp.ClientSession) error {
		_, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: ToolGetUnit, Arguments: map[string]any{"unit_id": "deploy-guide"}})
		return err
	}
	var wg sync.WaitGroup
	codes := make(chan string, maxCallsInFlight)
	for i := 0; i < maxCallsInFlight/maxCallsPerConnection; i++ {
		cs := connectServer(t, srv)
		for j := 0; j < maxCallsPerConnection; j++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, code := codeOf(t, get(cs))
				codes <- code
			}()
		}
	}
	wg.Wait()
	close(codes)
	for code := range codes {
		if code != CodeCallTimeout {
			t.Errorf("a call up to the limit: %s", code)
		}
	}
	if n := running.Load(); n != maxCallsInFlight {
		t.Fatalf("%d calls run, want %d", n, maxCallsInFlight)
	}

	cs := connectServer(t, srv)
	rpc, code := codeOf(t, get(cs))
	if rpc != BusyErrorCode || code != CodeServerBusy || running.Load() != maxCallsInFlight {
		t.Errorf("one call over the limit: %d, %s, %d calls run", rpc, code, running.Load())
	}
	if err := cs.Ping(context.Background(), nil); err != nil && !strings.Contains(err.Error(), "not supported") && !strings.Contains(err.Error(), "ethod") {
		t.Errorf("a ping of a busy server: %v", err)
	}
	close(block)
	for end := time.Now().Add(5 * time.Second); running.Load() > 0 && time.Now().Before(end); {
		time.Sleep(time.Millisecond)
	}
	if err := get(cs); err != nil {
		t.Errorf("after the calls returned: %v", err)
	}
}

// TestWaitingCallsAreBounded checks the queue at the limit and one over.
func TestWaitingCallsAreBounded(t *testing.T) {
	c := newCalls(time.Minute, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	conn, _ := withConnection(ctx, false).Value(connectionKey{}).(*connection)
	for i := 0; i < maxCallsPerConnection; i++ {
		if err := c.admit(ctx, conn); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	ended := make(chan error, maxCallsWaiting)
	for i := 0; i < maxCallsWaiting; i++ {
		go func() { ended <- c.admit(ctx, conn) }()
	}
	for end := time.Now().Add(5 * time.Second); len(c.waiting) < maxCallsWaiting; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%d calls wait, want %d", len(c.waiting), maxCallsWaiting)
		}
	}
	if err := c.admit(ctx, conn); !errors.Is(err, errBusy) {
		t.Errorf("one more waiting call: %v", err)
	}
	cancel()
	for i := 0; i < maxCallsWaiting; i++ {
		if err := <-ended; !errors.Is(err, errGone) {
			t.Errorf("a waiting call whose client left: %v", err)
		}
	}
	if len(c.waiting) != 0 || len(c.running) != maxCallsPerConnection {
		t.Errorf("%d wait and %d run after the end", len(c.waiting), len(c.running))
	}
}

// TestBatchLimits sends a batch at the limit and one over, over both
// transports. At the limit every request is answered and no more than
// maxCallsPerConnection run at a time; over it none runs.
func TestBatchLimits(t *testing.T) {
	var running, most, reads atomic.Int64
	cat := &hooked{fakeCatalog: docsFixture()}
	cat.read = func(context.Context, UnitRef) (Content, error) {
		reads.Add(1)
		now := running.Add(1)
		defer running.Add(-1)
		for m := most.Load(); now > m && !most.CompareAndSwap(m, now); m = most.Load() {
		}
		time.Sleep(10 * time.Millisecond)
		return Content{Data: []byte("# Deploy\n")}, nil
	}
	srv := newServer(t, cat, nil)
	const uri = "knowledge://acme-docs/deploy-guide"
	endpoint := serveOverHTTP(t, srv)
	conn := reviewOpen(t, srv)
	conn.initialize("2025-03-26")
	send := map[string]func(string) string{
		"http": func(body string) string {
			_, answer := reviewPost(t, endpoint, body, withBatches)
			return answer
		},
		"stdio": func(body string) string {
			if !conn.write(body) {
				t.Fatal("the server no longer reads")
			}
			select {
			case line := <-conn.lines:
				return line
			case <-time.After(10 * time.Second):
				t.Fatal("no answer")
				return ""
			}
		},
	}
	for name, ask := range send {
		reads.Store(0)
		most.Store(0)
		answer := ask(batchOf(maxBatchMessages, uri))
		if n := strings.Count(answer, "# Deploy"); n != maxBatchMessages || reads.Load() != maxBatchMessages {
			t.Errorf("%s, a batch of %d: %d answers, %d reads: %.300s", name, maxBatchMessages, n, reads.Load(), answer)
		}
		if most.Load() != maxCallsPerConnection {
			t.Errorf("%s: %d requests of a batch ran at a time, want %d", name, most.Load(), maxCallsPerConnection)
		}
		reads.Store(0)
		answer = ask(batchOf(maxBatchMessages+1, uri))
		if !strings.Contains(answer, `"code":"`+CodeBatchTooLarge+`"`) || !strings.Contains(answer, `"id":null`) || reads.Load() != 0 {
			t.Errorf("%s, a batch of %d: %d reads: %.300s", name, maxBatchMessages+1, reads.Load(), answer)
		}
	}
	if _, ok := conn.request(99, "ping", "{}"); !ok {
		t.Error("the stdio session ended with the refused batch")
	}
}

// TestAnswerBudget checks the budget at the limit and one over, for an
// answer of its own and for the answers of one HTTP request.
func TestAnswerBudget(t *testing.T) {
	const max = maxAnswerBytes - answerReserveBytes
	own, _ := withConnection(context.Background(), false).Value(connectionKey{}).(*connection)
	for i := 0; i < 2; i++ {
		if !own.fits(max) || own.fits(max+1) {
			t.Errorf("an answer of its own, round %d", i)
		}
	}
	shared, _ := withConnection(context.Background(), true).Value(connectionKey{}).(*connection)
	if shared.fits(max+1) || !shared.fits(max-1) || shared.fits(2) || !shared.fits(1) || shared.fits(1) {
		t.Error("the answers of one HTTP request")
	}
}

// TestHTTPAnswerIsBounded asks for a unit of 1 MiB in a batch that would
// need more than the limit. What fits is answered, the rest has a code, and
// the body is within the limit.
func TestHTTPAnswerIsBounded(t *testing.T) {
	f := docsFixture()
	f.files[UnitRef{Unit: "deploy-guide"}] = bytes.Repeat([]byte("x"), DefaultMaxContentBytes)
	f.units[""][0].Hash = nil
	endpoint := serveOverHTTP(t, newServer(t, f, nil))
	reads := make([]string, maxBatchMessages)
	for i := range reads {
		reads[i] = fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"get_unit","arguments":{"unit_id":"deploy-guide"}}}`, i+1)
	}
	status, body := reviewPost(t, endpoint, "["+strings.Join(reads, ",")+"]", withBatches)
	var answers []struct {
		Error *struct {
			Data struct {
				Code string `json:"code"`
			} `json:"data"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &answers); err != nil || status != http.StatusOK || len(answers) != maxBatchMessages {
		t.Fatalf("status %d, %d answers, %v", status, len(answers), err)
	}
	refused := 0
	for _, a := range answers {
		if a.Error != nil {
			refused++
			if a.Error.Data.Code != CodeAnswerTooLarge {
				t.Errorf("the code %q", a.Error.Data.Code)
			}
		}
	}
	// Each answer holds the megabyte twice, so seven fit in 16 MiB.
	if refused != maxBatchMessages-7 || len(body) > maxAnswerBytes {
		t.Errorf("%d answers refused, a body of %d bytes", refused, len(body))
	}
}

// TestRunReturnsWhateverTheClientDoes cancels Run while a client has
// stopped reading and a write is blocked. The catalog is not involved.
func TestRunReturnsWhateverTheClientDoes(t *testing.T) {
	srv := newServer(t, docsFixture(), func(c *Config) { c.stopGrace = 100 * time.Millisecond })
	in, client := io.Pipe()
	_, out := io.Pipe() // nobody reads
	defer client.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.RunIO(ctx, in, out) }()
	if _, err := io.WriteString(client, `{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Run returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return")
	}
}

// TestHTTPConnectionLimit opens connections up to the limit and one more.
func TestHTTPConnectionLimit(t *testing.T) {
	const limit = 3
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln := limitConnections(inner, limit)
	accepted := make(chan net.Conn, limit+1)
	ended := make(chan error, 1)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				ended <- err
				return
			}
			accepted <- c
		}
	}()
	var open []net.Conn
	for i := 0; i <= limit; i++ {
		c, err := net.Dial("tcp", inner.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		if i < limit {
			open = append(open, <-accepted)
		}
	}
	select {
	case <-accepted:
		t.Error("one connection over the limit was accepted")
	case <-time.After(50 * time.Millisecond):
	}
	_ = open[0].Close()
	_ = open[0].Close() // frees one place, not two
	select {
	case c := <-accepted:
		defer c.Close()
	case <-time.After(5 * time.Second):
		t.Fatal("no connection was accepted after one closed")
	}
	_ = ln.Close()
	if err := <-ended; !errors.Is(err, net.ErrClosed) {
		t.Errorf("Accept after Close: %v", err)
	}
}
