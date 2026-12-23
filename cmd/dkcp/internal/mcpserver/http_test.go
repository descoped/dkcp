package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// testToken is a bearer token of the least length the server accepts.
const testToken = "0123456789abcdef0123456789abcdef"

// initializeBody is a valid first request of an MCP client.
const initializeBody = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18",` +
	`"capabilities":{},"clientInfo":{"name":"raw","version":"0"}}}`

// startHTTP serves the docs fixture over HTTP on a loopback port chosen by
// the system and returns the endpoint URL. The server stops, and the test
// waits for it, when the test ends.
func startHTTP(t *testing.T, cfg HTTPConfig, change func(*Config)) string {
	t.Helper()
	conf := testConfig()
	if change != nil {
		change(&conf)
	}
	srv, err := New(context.Background(), docsFixture(), conf)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen == "" {
		cfg.Listen = "127.0.0.1:0"
	}
	hs, err := srv.ListenHTTP(context.Background(), cfg)
	if err != nil {
		t.Fatalf("ListenHTTP: %v", err)
	}
	if !hs.Loopback() {
		t.Fatalf("bound to %v, not loopback", hs.Addr())
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- hs.Serve(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("Serve returned %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("the HTTP server did not stop")
		}
	})
	return hs.URL()
}

// httpClient makes no use of a proxy and keeps no connection, so that a
// test never leaves the machine and never holds the server open.
var httpClient = &http.Client{
	Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true},
	Timeout:   10 * time.Second,
}

// post sends the initialize request, changed by the function, and returns
// the status, the headers and the body.
func post(t *testing.T, url string, change func(*http.Request)) (int, http.Header, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(initializeBody))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if change != nil {
		change(req)
	}
	res, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, res.Header, string(body)
}

// refusalCode is the stable code in the body of a refused request.
func refusalCode(t *testing.T, body string) string {
	t.Helper()
	var doc struct {
		Error ErrorInfo `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatalf("the body of a refusal is not JSON: %q", body)
	}
	return doc.Error.Code
}

// TestHTTPRefusesToStartWithoutToken checks that an address that is not
// loopback is never bound without a bearer token. The addresses cannot be
// bound or resolved on the test machine, so the code that comes back also
// shows that the server refused before it tried.
func TestHTTPRefusesToStartWithoutToken(t *testing.T) {
	srv, err := New(context.Background(), docsFixture(), testConfig())
	if err != nil {
		t.Fatal(err)
	}
	for _, listen := range []string{
		"0.0.0.0:8000", ":8000", "[::]:8000", "192.0.2.1:8000", "[2001:db8::1]:8000",
		"kcp.example.org:8000", "LOCALHOST.example.org:8000", "127.0.0.1.example.org:8000",
	} {
		hs, err := srv.ListenHTTP(context.Background(), HTTPConfig{Listen: listen})
		var start *StartError
		if !errors.As(err, &start) || start.Code != CodeBearerTokenRequired {
			t.Errorf("%s without a token: %v, want %s", listen, err, CodeBearerTokenRequired)
		}
		if hs != nil {
			hs.Close()
		}
	}
}

// fixedAddrListener is a listener that reports another address than the
// one it is bound to.
type fixedAddrListener struct {
	net.Listener
	addr net.Addr
}

func (l fixedAddrListener) Addr() net.Addr { return l.addr }

// TestHTTPTokenRuleUsesTheBoundAddress checks the second application of
// the rule: a name such as localhost is accepted before binding, and the
// address it resolved to decides.
func TestHTTPTokenRuleUsesTheBoundAddress(t *testing.T) {
	srv, err := New(context.Background(), docsFixture(), testConfig())
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	public := fixedAddrListener{Listener: ln, addr: &net.TCPAddr{IP: net.ParseIP("192.0.2.1"), Port: 8000}}

	guard, err := newHTTPGuard(HTTPConfig{}, srv.log)
	if err != nil {
		t.Fatal(err)
	}
	_, err = srv.httpServer(public, HTTPConfig{}, guard)
	var start *StartError
	if !errors.As(err, &start) || start.Code != CodeBearerTokenRequired {
		t.Errorf("a public address without a token: %v", err)
	}

	guard, err = newHTTPGuard(HTTPConfig{BearerToken: testToken}, srv.log)
	if err != nil {
		t.Fatal(err)
	}
	hs, err := srv.httpServer(public, HTTPConfig{BearerToken: testToken}, guard)
	if err != nil || hs.Loopback() {
		t.Errorf("a public address with a token: %v, loopback %v", err, hs != nil && hs.Loopback())
	}
}

func TestHTTPConfigurationErrors(t *testing.T) {
	srv, err := New(context.Background(), docsFixture(), testConfig())
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		cfg  HTTPConfig
		code string
	}{
		{"no port", HTTPConfig{Listen: "127.0.0.1"}, CodeListenInvalid},
		{"a port alone", HTTPConfig{Listen: "8000"}, CodeListenInvalid},
		{"a URL", HTTPConfig{Listen: "http://127.0.0.1:8000"}, CodeListenInvalid},
		{"a port that does not exist", HTTPConfig{Listen: "127.0.0.1:99999"}, CodeListenFailed},
		{"a short token", HTTPConfig{BearerToken: testToken[:MinBearerTokenBytes-1]}, CodeBearerTokenWeak},
		{"a token with a space", HTTPConfig{BearerToken: testToken + " x"}, CodeBearerTokenWeak},
		{"a token with a line break", HTTPConfig{BearerToken: testToken + "\n"}, CodeBearerTokenWeak},
		{"a token that is not ASCII", HTTPConfig{BearerToken: testToken + "é"}, CodeBearerTokenWeak},
		{"a token that is too long", HTTPConfig{BearerToken: strings.Repeat("a", maxBearerTokenBytes+1)}, CodeBearerTokenWeak},
		{"an origin with a path", HTTPConfig{AllowedOrigins: []string{"https://app.example.org/"}}, CodeOriginInvalid},
		{"an origin without a scheme", HTTPConfig{AllowedOrigins: []string{"app.example.org"}}, CodeOriginInvalid},
		{"the origin null", HTTPConfig{AllowedOrigins: []string{"null"}}, CodeOriginInvalid},
		{"any origin", HTTPConfig{AllowedOrigins: []string{"*"}}, CodeOriginInvalid},
		{"a host with a path", HTTPConfig{AllowedHosts: []string{"kcp.example.org/mcp"}}, CodeHostInvalid},
		{"an empty host", HTTPConfig{AllowedHosts: []string{""}}, CodeHostInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.cfg.Listen == "" {
				tt.cfg.Listen = "127.0.0.1:0"
			}
			hs, err := srv.ListenHTTP(context.Background(), tt.cfg)
			var start *StartError
			if !errors.As(err, &start) || start.Code != tt.code {
				t.Errorf("got %v, want %s", err, tt.code)
			}
			if hs != nil {
				hs.Close()
			}
			// A start error never repeats the token.
			if err != nil && tt.cfg.BearerToken != "" && strings.Contains(err.Error(), tt.cfg.BearerToken) {
				t.Errorf("the error holds the token: %v", err)
			}
		})
	}
}

// TestHTTPServesAnMCPClient runs the SDK's client against the transport,
// and checks that the gates hold on it as on any other.
func TestHTTPServesAnMCPClient(t *testing.T) {
	url := startHTTP(t, HTTPConfig{}, func(c *Config) { c.AgentOnly = true })

	client := mcp.NewClient(&mcp.Implementation{Name: "http-client", Version: "0"}, nil)
	cs, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint: url, HTTPClient: httpClient, MaxRetries: -1, DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer cs.Close()

	if got := cs.InitializeResult(); got.ServerInfo.Name != "dkcp" || got.Instructions != instructions(TierUnsigned) {
		t.Errorf("initialize result: %+v", got)
	}
	var out UnitOutput
	if res := call(t, cs, ToolGetUnit, map[string]any{"unit_id": "deploy-guide"}, &out); res.IsError ||
		out.Results[0].Content != "# Deploy\n" {
		t.Errorf("get_unit: %s", raw(t, res))
	}
	// The unit "logo" is for people, and the server is agent-only.
	out = UnitOutput{}
	if res := call(t, cs, ToolGetUnit, map[string]any{"unit_id": "logo"}, &out); !res.IsError ||
		out.Error.Code != CodeUnitNotFound {
		t.Errorf("get_unit of a hidden unit: %s", raw(t, res))
	}
	_, err = cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "knowledge://acme-docs/logo"})
	if code := readCode(t, err); code != CodeUnitNotFound {
		t.Errorf("reading a hidden unit: %q", code)
	}
	list, err := cs.ListResources(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range list.Resources {
		if r.Name == "logo" {
			t.Error("a hidden unit is listed over HTTP")
		}
	}
}

func TestHTTPBearerToken(t *testing.T) {
	url := startHTTP(t, HTTPConfig{BearerToken: testToken}, nil)

	tests := []struct {
		name      string
		header    []string
		status    int
		challenge string
	}{
		{"no header", nil, 401, `Bearer realm="dkcp"`},
		{"a wrong token", []string{"Bearer " + strings.Repeat("f", 32)}, 401, `Bearer realm="dkcp", error="invalid_token"`},
		{"a prefix of the token", []string{"Bearer " + testToken[:31]}, 401, `Bearer realm="dkcp", error="invalid_token"`},
		{"the token and more", []string{"Bearer " + testToken + "0"}, 401, `Bearer realm="dkcp", error="invalid_token"`},
		{"an empty token", []string{"Bearer "}, 401, `Bearer realm="dkcp", error="invalid_token"`},
		{"the token without a scheme", []string{testToken}, 401, `Bearer realm="dkcp", error="invalid_token"`},
		{"another scheme", []string{"Basic " + testToken}, 401, `Bearer realm="dkcp", error="invalid_token"`},
		{"two headers", []string{"Bearer " + testToken, "Bearer " + testToken}, 401, `Bearer realm="dkcp", error="invalid_token"`},
		{"the token", []string{"Bearer " + testToken}, 200, ""},
		{"the token, scheme in lower case", []string{"bearer " + testToken}, 200, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, header, body := post(t, url, func(r *http.Request) {
				for _, v := range tt.header {
					r.Header.Add("Authorization", v)
				}
			})
			if status != tt.status {
				t.Fatalf("status %d, want %d: %s", status, tt.status, body)
			}
			if got := header.Get("WWW-Authenticate"); got != tt.challenge {
				t.Errorf("WWW-Authenticate %q, want %q", got, tt.challenge)
			}
			if status == 401 {
				if code := refusalCode(t, body); code != CodeUnauthorized {
					t.Errorf("code %q", code)
				}
				if header.Get("Cache-Control") != "no-store" || header.Get("Content-Type") != "application/json" {
					t.Errorf("headers of a refusal: %v", header)
				}
				if strings.Contains(body, testToken) || strings.Contains(body, "deploy") {
					t.Errorf("the refusal holds a token or content: %s", body)
				}
			} else if !strings.Contains(body, `"serverInfo"`) {
				t.Errorf("no initialize result: %s", body)
			}
		})
	}

	// The token is asked for on every method, not only on POST.
	for _, method := range []string{http.MethodGet, http.MethodDelete, http.MethodPut, http.MethodOptions} {
		req, _ := http.NewRequest(method, url, nil)
		res, err := httpClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 401 {
			t.Errorf("%s without a token: status %d", method, res.StatusCode)
		}
	}
}

func TestHTTPOrigin(t *testing.T) {
	const allowed = "https://app.example.org"
	url := startHTTP(t, HTTPConfig{BearerToken: testToken, AllowedOrigins: []string{allowed}}, nil)
	withToken := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+testToken) }

	refused := map[string][]string{
		"another site":                   {"https://evil.example"},
		"null":                           {"null"},
		"a local page":                   {"http://localhost:3000"},
		"the server's own address":       {strings.TrimSuffix(url, EndpointPath)},
		"the allowed host, other scheme": {"http://app.example.org"},
		"the allowed host, other port":   {"https://app.example.org:8443"},
		"the allowed origin as a prefix": {"https://app.example.org.evil.example"},
		"the allowed origin with a path": {"https://app.example.org/"},
		"an empty value":                 {""},
		"two values":                     {allowed, "https://evil.example"},
		"not an origin":                  {"javascript:alert(1)"},
	}
	for name, origins := range refused {
		t.Run(name, func(t *testing.T) {
			// The token is right: the Origin alone refuses the request.
			status, header, body := post(t, url, func(r *http.Request) {
				withToken(r)
				for _, o := range origins {
					r.Header.Add("Origin", o)
				}
			})
			if status != http.StatusForbidden || refusalCode(t, body) != CodeOriginNotAllowed {
				t.Errorf("status %d: %s", status, body)
			}
			if header.Get("Access-Control-Allow-Origin") != "" {
				t.Errorf("a refused origin is allowed by CORS: %v", header)
			}
			if origins[0] != "" && origins[0] != allowed && strings.Contains(body, origins[0]) {
				t.Errorf("the refusal repeats the header: %s", body)
			}
		})
	}

	t.Run("no Origin header", func(t *testing.T) {
		if status, _, body := post(t, url, withToken); status != 200 {
			t.Errorf("status %d: %s", status, body)
		}
	})
	t.Run("the allowed origin", func(t *testing.T) {
		status, header, body := post(t, url, func(r *http.Request) { withToken(r); r.Header.Set("Origin", allowed) })
		if status != 200 || header.Get("Access-Control-Allow-Origin") != allowed || header.Get("Vary") != "Origin" {
			t.Errorf("status %d, headers %v: %s", status, header, body)
		}
	})
	t.Run("the allowed origin still needs the token", func(t *testing.T) {
		status, _, _ := post(t, url, func(r *http.Request) { r.Header.Set("Origin", allowed) })
		if status != 401 {
			t.Errorf("status %d", status)
		}
	})
	t.Run("a preflight request from the allowed origin", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodOptions, url, nil)
		req.Header.Set("Origin", allowed)
		req.Header.Set("Access-Control-Request-Method", "POST")
		req.Header.Set("Access-Control-Request-Headers", "authorization, content-type")
		res, err := httpClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != http.StatusNoContent || len(body) != 0 ||
			res.Header.Get("Access-Control-Allow-Origin") != allowed ||
			res.Header.Get("Access-Control-Allow-Methods") != "POST" ||
			!strings.Contains(res.Header.Get("Access-Control-Allow-Headers"), "Authorization") {
			t.Errorf("status %d, headers %v, body %q", res.StatusCode, res.Header, body)
		}
	})
	t.Run("a preflight request from another origin", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodOptions, url, nil)
		req.Header.Set("Origin", "https://evil.example")
		req.Header.Set("Access-Control-Request-Method", "POST")
		res, err := httpClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusForbidden || res.Header.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("status %d, headers %v", res.StatusCode, res.Header)
		}
	})
}

// TestHTTPOriginWithoutAllowList checks the default: with no allowed
// origin, every request with an Origin header is refused.
func TestHTTPOriginWithoutAllowList(t *testing.T) {
	url := startHTTP(t, HTTPConfig{}, nil)
	for _, origin := range []string{"https://evil.example", "http://localhost:6274", "http://127.0.0.1:8000", "null"} {
		status, _, body := post(t, url, func(r *http.Request) { r.Header.Set("Origin", origin) })
		if status != http.StatusForbidden || refusalCode(t, body) != CodeOriginNotAllowed {
			t.Errorf("Origin %s: status %d: %s", origin, status, body)
		}
	}
	if status, _, body := post(t, url, nil); status != 200 {
		t.Errorf("no Origin: status %d: %s", status, body)
	}
}

func TestHTTPHost(t *testing.T) {
	t.Run("on loopback", func(t *testing.T) {
		url := startHTTP(t, HTTPConfig{}, nil)
		for host, want := range map[string]int{
			"localhost":                  200,
			"localhost:8000":             200,
			"LocalHost:1":                200,
			"127.0.0.1":                  200,
			"127.0.0.1:9":                200,
			"127.8.9.10:8000":            200,
			"[::1]:8000":                 200,
			"[::1]":                      200,
			"evil.example":               403,
			"evil.example:8000":          403,
			"localhost.evil.example":     403,
			"127.0.0.1.evil.example":     403,
			"192.0.2.1:8000":             403,
			"0.0.0.0:8000":               403,
			"[2001:db8::1]:8000":         403,
			"kcp.example.org":            403,
			"localhost:8000@evil.exampl": 403,
		} {
			status, _, body := post(t, url, func(r *http.Request) { r.Host = host })
			if status != want {
				t.Errorf("Host %s: status %d, want %d: %s", host, status, want, body)
			}
			// 400 is the Go HTTP server refusing a Host it cannot parse.
			if status == 403 && refusalCode(t, body) != CodeHostNotAllowed {
				t.Errorf("Host %s: %s", host, body)
			}
		}
	})
	t.Run("with an allowed host", func(t *testing.T) {
		url := startHTTP(t, HTTPConfig{AllowedHosts: []string{"KCP.example.org", "proxy.example.org:8443"}}, nil)
		for host, want := range map[string]int{
			"kcp.example.org":        200,
			"kcp.example.org:9000":   200,
			"proxy.example.org:8443": 200,
			"proxy.example.org":      403,
			"proxy.example.org:1":    403,
			"evil.example":           403,
			"localhost":              200,
		} {
			status, _, body := post(t, url, func(r *http.Request) { r.Host = host })
			if status != want {
				t.Errorf("Host %s: status %d, want %d: %s", host, status, want, body)
			}
		}
	})
}

func TestHTTPEndpoint(t *testing.T) {
	url := startHTTP(t, HTTPConfig{}, nil)
	base := strings.TrimSuffix(url, EndpointPath)

	for _, path := range []string{"/", "/mcp/", "/mcp/x", "/MCP", "/sse", "/.well-known/oauth-protected-resource"} {
		status, _, _ := post(t, base+path, nil)
		if status != http.StatusNotFound {
			t.Errorf("POST %s: status %d, want 404", path, status)
		}
	}
	// The server keeps no session, so there is no stream to open and no
	// session to end.
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		req, _ := http.NewRequest(method, url, nil)
		req.Header.Set("Accept", "text/event-stream")
		res, err := httpClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("%s: status %d, want 405", method, res.StatusCode)
		}
	}

	status, header, body := post(t, url, nil)
	if status != 200 || !strings.HasPrefix(header.Get("Content-Type"), "application/json") ||
		header.Get("X-Content-Type-Options") != "nosniff" || header.Get("Mcp-Session-Id") != "" {
		t.Errorf("status %d, headers %v: %s", status, header, body)
	}

	t.Run("a body over the limit", func(t *testing.T) {
		big := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_knowledge","arguments":{"query":"` +
			strings.Repeat("a", maxRequestBodyBytes) + `"}}}`
		req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(big))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		res, err := httpClient.Do(req)
		if err != nil {
			// The server may close the connection while the client still
			// writes; that is a refusal too.
			return
		}
		res.Body.Close()
		if res.StatusCode != http.StatusRequestEntityTooLarge {
			t.Errorf("status %d, want 413", res.StatusCode)
		}
	})
}

// TestHTTPStops checks that Serve returns when its context is cancelled
// and that the address is free afterwards.
func TestHTTPStops(t *testing.T) {
	srv, err := New(context.Background(), docsFixture(), testConfig())
	if err != nil {
		t.Fatal(err)
	}
	hs, err := srv.ListenHTTP(context.Background(), HTTPConfig{Listen: "127.0.0.1:0", ShutdownTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- hs.Serve(ctx) }()

	if status, _, body := post(t, hs.URL(), nil); status != 200 {
		t.Fatalf("status %d: %s", status, body)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Serve returned %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Serve did not return")
	}
	conn, err := net.DialTimeout("tcp", hs.Addr().String(), time.Second)
	if err == nil {
		conn.Close()
		t.Error("the address still accepts connections after Serve returned")
	}
}

// TestHTTPCloseWithoutServe checks that a server that never serves gives
// its address back.
func TestHTTPCloseWithoutServe(t *testing.T) {
	srv, err := New(context.Background(), docsFixture(), testConfig())
	if err != nil {
		t.Fatal(err)
	}
	hs, err := srv.ListenHTTP(context.Background(), HTTPConfig{Listen: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	addr := hs.Addr().String()
	if err := hs.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("the address is not free after Close: %v", err)
	}
	ln.Close()
}
