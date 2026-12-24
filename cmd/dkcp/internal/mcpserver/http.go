package mcpserver

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	// DefaultListen is the address of the HTTP transport when none is given:
	// loopback, on the port the reference server uses.
	DefaultListen = "127.0.0.1:8000"
	// EndpointPath is the path of the MCP endpoint, as in the reference
	// server.
	EndpointPath = "/mcp"
	// MinBearerTokenBytes is the shortest bearer token the server accepts
	// from its operator. 32 characters of hexadecimal text are 128 bits.
	MinBearerTokenBytes = 32

	// maxBearerTokenBytes bounds the token the operator configures.
	maxBearerTokenBytes = 4096
	// maxRequestBodyBytes bounds one HTTP request body. The largest valid
	// tool call is a few kilobytes.
	maxRequestBodyBytes = 1 << 20
	// maxHTTPConnections is the number of connections open at a time. The next
	// one waits in the system's queue until one closes.
	maxHTTPConnections = 256
	// writeGrace is how long the answer of a call may take to write, after
	// the longest a call can run.
	writeGrace = 40 * time.Second
	// maxHeaderBytes bounds the headers of one HTTP request.
	maxHeaderBytes = 64 << 10
	// defaultShutdownTimeout is how long requests in flight get to finish
	// when the server stops.
	defaultShutdownTimeout = 5 * time.Second
)

// HTTPConfig configures the streamable HTTP transport.
type HTTPConfig struct {
	// Listen is the TCP address to bind, "host:port". Empty means
	// DefaultListen. Port 0 lets the system choose.
	Listen string
	// BearerToken, when set, is required on every request, in the
	// Authorization header. It must be set when Listen is not a loopback
	// address: without it the server refuses to start. The caller reads it
	// from an environment variable or a file, never from a command line
	// argument, which other users of the machine can see in the process
	// list.
	BearerToken string
	// AllowedOrigins are the values of the Origin header the server accepts,
	// each "scheme://host" or "scheme://host:port". A request with any other
	// Origin is refused. A request without the header is not from a browser
	// and is not refused for it.
	AllowedOrigins []string
	// AllowedHosts are values of the Host header the server accepts besides
	// the loopback names, each "host" or "host:port". It names the public
	// name of the server when it is behind a reverse proxy.
	AllowedHosts []string
	// ShutdownTimeout is how long requests in flight get to finish when the
	// server stops. Zero means five seconds.
	ShutdownTimeout time.Duration
}

// HTTPServer is the streamable HTTP transport of a Server, bound to its
// address and not yet serving.
type HTTPServer struct {
	ln       net.Listener
	srv      *http.Server
	log      *slog.Logger
	loopback bool
	timeout  time.Duration
}

// ListenHTTP checks the configuration and binds the address. It returns a
// *StartError and binds nothing when the address is not loopback and no
// bearer token is configured.
//
// The transport is plain HTTP. On an address other than loopback the bearer
// token and the content cross the network unencrypted unless a proxy that
// terminates TLS is in front.
func (s *Server) ListenHTTP(ctx context.Context, cfg HTTPConfig) (*HTTPServer, error) {
	addr := cfg.Listen
	if addr == "" {
		addr = DefaultListen
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, &StartError{Code: CodeListenInvalid, Message: "the listen address must be host:port"}
	}
	guard, err := newHTTPGuard(cfg, s.log)
	if err != nil {
		return nil, err
	}
	// Refuse before binding when the address cannot be loopback. The name
	// localhost is checked again below, on the address it resolved to.
	if ip := net.ParseIP(host); guard.token == nil && host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return nil, tokenRequired()
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		return nil, &StartError{Code: CodeListenFailed, Message: err.Error()}
	}
	hs, err := s.httpServer(ln, cfg, guard)
	if err != nil {
		_ = ln.Close()
		return nil, err
	}
	return hs, nil
}

// httpServer builds the transport on a bound listener. The rule that an
// address other than loopback needs a bearer token is applied here, to the
// address that was bound.
func (s *Server) httpServer(ln net.Listener, cfg HTTPConfig, guard *httpGuard) (*HTTPServer, error) {
	tcp, ok := ln.Addr().(*net.TCPAddr)
	loopback := ok && tcp.IP.IsLoopback()
	if !loopback && guard.token == nil {
		return nil, tokenRequired()
	}

	guard.next = mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return s.mcp },
		&mcp.StreamableHTTPOptions{
			// Each request stands alone: the server keeps no session, so
			// there is none to steal and none to expire. The server sends no
			// requests and no notifications to a client, which is all a
			// session would add.
			Stateless: true,
			// One JSON document per request, as the reference server answers.
			JSONResponse:                 true,
			MaxRequestBodyBytes:          maxRequestBodyBytes,
			PropagateRequestCancellation: true,
			Logger:                       s.log,
			// The SDK refuses a Host that is not loopback on a loopback
			// connection. The guard applies the same rule and also knows the
			// allowed hosts, so the SDK's check is off only when there are
			// any.
			DisableLocalhostProtection: len(guard.hosts) > 0,
		},
	)
	mux := http.NewServeMux()
	mux.Handle(EndpointPath, guard)

	timeout := cfg.ShutdownTimeout
	if timeout <= 0 {
		timeout = defaultShutdownTimeout
	}
	return &HTTPServer{
		ln:       limitConnections(ln, maxHTTPConnections),
		log:      s.log,
		loopback: loopback,
		timeout:  timeout,
		srv: &http.Server{
			Handler:           mux,
			ReadHeaderTimeout: 10 * time.Second,
			ReadTimeout:       30 * time.Second,
			WriteTimeout:      s.calls.timeout + writeGrace,
			IdleTimeout:       2 * time.Minute,
			MaxHeaderBytes:    maxHeaderBytes,
			ErrorLog:          slog.NewLogLogger(s.log.Handler(), slog.LevelWarn),
		},
	}, nil
}

func tokenRequired() *StartError {
	return &StartError{
		Code: CodeBearerTokenRequired,
		Message: "the listen address is not loopback, so a bearer token is required; " +
			"give it in an environment variable or a file",
	}
}

// Addr is the address the server is bound to.
func (h *HTTPServer) Addr() net.Addr { return h.ln.Addr() }

// URL is the URL of the MCP endpoint.
func (h *HTTPServer) URL() string { return "http://" + h.ln.Addr().String() + EndpointPath }

// Loopback reports whether the server is bound to a loopback address.
func (h *HTTPServer) Loopback() bool { return h.loopback }

// Serve answers requests until ctx is cancelled, then lets requests in
// flight finish, for at most the shutdown timeout, and returns ctx's error.
// It returns earlier only when the listener fails. Serve owns the one
// goroutine it starts and returns after that goroutine has stopped. Call it
// once.
func (h *HTTPServer) Serve(ctx context.Context) error {
	// Requests get a context that outlives ctx by the shutdown timeout, so
	// that they can finish, and that is cancelled when Serve returns.
	base, stop := context.WithCancel(context.WithoutCancel(ctx))
	defer stop()
	h.srv.BaseContext = func(net.Listener) context.Context { return base }

	served := make(chan error, 1)
	go func() { served <- h.srv.Serve(h.ln) }()

	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}
	wait, cancel := context.WithTimeout(context.WithoutCancel(ctx), h.timeout)
	defer cancel()
	if err := h.srv.Shutdown(wait); err != nil {
		h.log.Warn("requests were still in flight at shutdown", "error", err)
		stop()
		_ = h.srv.Close()
	}
	<-served
	return ctx.Err()
}

// Close releases the address of a server that will not serve.
func (h *HTTPServer) Close() error {
	err := h.ln.Close()
	if errors.Is(err, net.ErrClosed) {
		err = nil
	}
	return errors.Join(err, h.srv.Close())
}

// httpGuard is the HTTP middleware in front of the MCP endpoint. It checks,
// in this order, the Host header, the Origin header and the bearer token.
type httpGuard struct {
	next http.Handler
	log  *slog.Logger
	// token is the SHA-256 digest of the bearer token; nil when none is
	// configured.
	token []byte
	// origins and hosts are the allowed values, in lower case.
	origins map[string]bool
	hosts   map[string]bool
}

func newHTTPGuard(cfg HTTPConfig, log *slog.Logger) (*httpGuard, error) {
	g := &httpGuard{log: log, origins: map[string]bool{}, hosts: map[string]bool{}}
	if t := cfg.BearerToken; t != "" {
		if len(t) < MinBearerTokenBytes || len(t) > maxBearerTokenBytes || !visibleASCII(t) {
			return nil, &StartError{
				Code: CodeBearerTokenWeak,
				Message: fmt.Sprintf("the bearer token must be %d to %d visible ASCII characters with no space",
					MinBearerTokenBytes, maxBearerTokenBytes),
			}
		}
		digest := sha256.Sum256([]byte(t))
		g.token = digest[:]
	}
	for _, o := range cfg.AllowedOrigins {
		origin, ok := normalOrigin(o)
		if !ok {
			return nil, &StartError{Code: CodeOriginInvalid,
				Message: "an allowed origin must be scheme://host or scheme://host:port, with the scheme http or https"}
		}
		g.origins[origin] = true
	}
	for _, h := range cfg.AllowedHosts {
		h = strings.ToLower(h)
		if h == "" || strings.ContainsAny(h, "/ \t@") {
			return nil, &StartError{Code: CodeHostInvalid, Message: "an allowed host must be host or host:port"}
		}
		g.hosts[h] = true
	}
	return g, nil
}

// visibleASCII reports whether s is printable ASCII with no space.
func visibleASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] <= ' ' || s[i] > '~' {
			return false
		}
	}
	return true
}

// normalOrigin returns an origin in lower case, and false when the text is
// not an origin: a scheme of http or https, a host, an optional port, and
// nothing else.
func normalOrigin(s string) (string, bool) {
	if len(s) > 512 {
		return "", false
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil ||
		u.Path != "" || u.Opaque != "" || strings.ContainsAny(s, "?#") {
		return "", false
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), true
}

// corsRequestHeaders are the request headers a browser client on an allowed
// origin may send: those of HTTP and of the MCP transport.
const corsRequestHeaders = "Authorization, Content-Type, Accept, Last-Event-ID, " +
	"Mcp-Protocol-Version, Mcp-Session-Id, Mcp-Method, Mcp-Name"

// ServeHTTP implements http.Handler.
func (g *httpGuard) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	header := w.Header()
	header.Set("X-Content-Type-Options", "nosniff")

	if !g.hostAllowed(r) {
		g.refuse(w, r, http.StatusForbidden, CodeHostNotAllowed, "the Host header does not name this server")
		return
	}

	// The MCP transport requires 403 for an Origin that is present and not
	// valid: it is how a server on this machine keeps a web page in the
	// user's browser from calling it.
	if origins := r.Header.Values("Origin"); len(origins) > 0 {
		origin, ok := normalOrigin(origins[0])
		if len(origins) != 1 || !ok || !g.origins[origin] {
			g.refuse(w, r, http.StatusForbidden, CodeOriginNotAllowed, "the Origin header is not an allowed origin")
			return
		}
		header.Set("Access-Control-Allow-Origin", origins[0])
		header.Add("Vary", "Origin")
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			// A preflight request carries no credentials, so it is answered
			// before the bearer token is checked. It returns no content.
			header.Set("Access-Control-Allow-Methods", "POST")
			header.Set("Access-Control-Allow-Headers", corsRequestHeaders)
			header.Set("Access-Control-Max-Age", "600")
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}

	if g.token != nil && !g.authorized(r) {
		challenge := `Bearer realm="dkcp"`
		if r.Header.Get("Authorization") != "" {
			challenge += `, error="invalid_token"`
		}
		header.Set("WWW-Authenticate", challenge)
		g.refuse(w, r, http.StatusUnauthorized, CodeUnauthorized, "a valid bearer token is required")
		return
	}
	if r.Method == http.MethodPost && !g.screenBody(w, r) {
		return
	}
	// The requests of this HTTP request run under one connection: it ends
	// when the client closes the connection or the server stops, it bounds
	// how many requests of a batch run at a time, and it holds the bytes left
	// for the answer.
	coded := &codedWriter{ResponseWriter: w, guard: g}
	g.next.ServeHTTP(coded, r.WithContext(withConnection(r.Context(), true)))
	coded.finish()
}

// codedWriter turns a refusal the SDK writes as plain text into the JSON
// body of the guard's own refusals, so that every refusal has a stable code.
type codedWriter struct {
	http.ResponseWriter
	guard *httpGuard
	// code is set once a refusal has started: its status and headers are
	// sent, and its body is still to come unless written is set.
	code    string
	status  int
	written bool
}

// Unwrap lets http.ResponseController reach the writer below.
func (w *codedWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// WriteHeader implements http.ResponseWriter. It sends the status at once:
// a handler may write no body, or flush before it does.
func (w *codedWriter) WriteHeader(status int) {
	if w.code != "" {
		return // the status is out
	}
	kind := w.Header().Get("Content-Type")
	if status >= 400 && (kind == "" || strings.HasPrefix(kind, "text/plain")) {
		w.status = status
		switch status {
		case http.StatusMethodNotAllowed:
			w.code = CodeMethodNotAllowed
		case http.StatusUnsupportedMediaType:
			w.code = CodeContentTypeUnsupported
		case http.StatusForbidden:
			w.code = CodeHostNotAllowed
		case http.StatusBadRequest:
			w.code = CodeBadRequest
		default:
			w.code = CodeInternalError
		}
		w.Header().Del("Content-Length") // it was that of the plain text
		w.guard.writeHeader(w.ResponseWriter, status)
		return
	}
	w.ResponseWriter.WriteHeader(status)
}

// Write implements http.ResponseWriter.
func (w *codedWriter) Write(p []byte) (int, error) {
	if w.code == "" {
		return w.ResponseWriter.Write(p)
	}
	w.writeBody(clean(string(p), 200))
	return len(p), nil
}

// finish writes the body of a refusal for which the handler wrote none.
func (w *codedWriter) finish() {
	if w.code != "" {
		w.writeBody(http.StatusText(w.status))
	}
}

func (w *codedWriter) writeBody(message string) {
	if !w.written {
		w.written = true
		w.guard.writeBody(w.ResponseWriter, refusalBody(w.code, message))
	}
}

// limitedListener is a listener with a largest number of open connections.
type limitedListener struct {
	net.Listener
	places chan struct{}
	done   chan struct{}
	once   sync.Once
}

func limitConnections(ln net.Listener, n int) net.Listener {
	return &limitedListener{Listener: ln, places: make(chan struct{}, n), done: make(chan struct{})}
}

// Accept implements net.Listener.
func (l *limitedListener) Accept() (net.Conn, error) {
	select {
	case l.places <- struct{}{}:
	case <-l.done:
		return nil, net.ErrClosed
	}
	c, err := l.Listener.Accept()
	if err != nil {
		<-l.places
		return nil, err
	}
	return &limitedConn{Conn: c, free: func() { <-l.places }}, nil
}

// Close implements net.Listener.
func (l *limitedListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return l.Listener.Close()
}

// limitedConn frees its place when it is closed.
type limitedConn struct {
	net.Conn
	once sync.Once
	free func()
}

// Close implements net.Conn.
func (c *limitedConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.free)
	return err
}

// hostAllowed applies the Host rule. On a connection that arrived on a
// loopback address the Host must be a loopback name or an allowed host:
// that stops DNS rebinding, where a web page reaches this server under a
// name of its own. On any other connection the bearer token is required,
// and the Host is checked when allowed hosts are configured.
func (g *httpGuard) hostAllowed(r *http.Request) bool {
	full := strings.ToLower(r.Host)
	name := full
	if h, _, err := net.SplitHostPort(full); err == nil {
		name = h
	} else {
		name = strings.TrimSuffix(strings.TrimPrefix(name, "["), "]")
	}
	if g.hosts[full] || g.hosts[name] {
		return true
	}
	local, _ := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	tcp, ok := local.(*net.TCPAddr)
	if !ok || tcp.IP.IsLoopback() {
		// A connection whose local address is unknown is held to the
		// loopback rule, the stricter one.
		ip := net.ParseIP(name)
		return name == "localhost" || (ip != nil && ip.IsLoopback())
	}
	return len(g.hosts) == 0
}

// authorized reports whether the request carries the bearer token: exactly
// one Authorization header that is "Bearer", one space and the token. The
// scheme's name is compared without regard to case (RFC 9110 section 11.1),
// the rest of the value byte for byte: nothing is trimmed from it. (Spaces
// and tabs around a header value are not part of it; net/http has removed
// them.) Both
// tokens are hashed first, so the comparison takes the same time whatever
// the length and the content of what the client sent.
func (g *httpGuard) authorized(r *http.Request) bool {
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return false
	}
	scheme, token, found := strings.Cut(values[0], " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return false
	}
	digest := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(digest[:], g.token) == 1
}

// refuse answers a request the guard does not let through. The body names
// the stable code; it never repeats a header the client sent.
func (g *httpGuard) refuse(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	g.log.Warn("HTTP request refused", "code", code, "remote", r.RemoteAddr, "method", r.Method)
	g.write(w, status, refusalBody(code, message))
}

// refusalBody is the body of a refusal that is not about a JSON-RPC message.
func refusalBody(code, message string) []byte {
	body, err := json.Marshal(struct {
		Error ErrorInfo `json:"error"`
	}{ErrorInfo{Code: code, Message: message}})
	if err != nil {
		body = []byte(`{"error":{"code":"` + CodeInternalError + `"}}`)
	}
	return body
}

// write sends the JSON body of a refusal.
func (g *httpGuard) write(w http.ResponseWriter, status int, body []byte) {
	g.writeHeader(w, status)
	g.writeBody(w, body)
}

func (g *httpGuard) writeHeader(w http.ResponseWriter, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
}

func (g *httpGuard) writeBody(w http.ResponseWriter, body []byte) {
	if _, err := w.Write(body); err != nil && !errors.Is(err, http.ErrHandlerTimeout) {
		g.log.Debug("writing a refusal", "error", err)
	}
}
