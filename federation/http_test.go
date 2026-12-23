package federation

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/descoped/dkcp/federation/netguard"
)

// Every test here uses listeners on the loopback interface and nothing
// else. The guard of package netguard refuses loopback, and its exported
// client has no way around that, so these tests cannot use it to reach their
// own servers. They wrap a client that differs from it in one point: its
// dialer lets a connection through to the exact address and port of a
// server the test names, and hands every other address to netguard.Control.
// A redirect to any other listener on this machine is therefore refused by
// the real guard.

// loopbackFetcher returns an HTTPFetcher that may reach the given servers
// and trusts their certificates.
func loopbackFetcher(t *testing.T, servers ...*httptest.Server) *HTTPFetcher {
	t.Helper()
	return loopbackFetcherTrusting(t, servers, servers)
}

// loopbackFetcherTrusting is loopbackFetcher with the servers it may reach
// and the servers whose certificates it trusts given apart.
func loopbackFetcherTrusting(t *testing.T, reach, trust []*httptest.Server) *HTTPFetcher {
	t.Helper()
	return loopbackFetcherWith(t, reach, trust, 0, nil)
}

// loopbackFetcherWith is loopbackFetcherTrusting with the timeout of the
// client (zero means 10 seconds) and a hook on every connection the client
// makes: wrap, when it is not nil, stands between the client and the
// network.
func loopbackFetcherWith(t *testing.T, reach, trust []*httptest.Server, timeout time.Duration, wrap func(net.Conn) net.Conn) *HTTPFetcher {
	t.Helper()
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	allowed := map[string]bool{}
	for _, s := range reach {
		allowed[s.Listener.Addr().String()] = true
	}
	pool := x509.NewCertPool()
	for _, s := range trust {
		if cert := s.Certificate(); cert != nil {
			pool.AddCert(cert)
		}
	}
	dialer := &net.Dialer{
		Timeout: 10 * time.Second,
		Control: func(network, address string, conn syscall.RawConn) error {
			if allowed[address] {
				return nil
			}
			return netguard.Control(network, address, conn)
		},
	}
	dial := dialer.DialContext
	if wrap != nil {
		dial = func(ctx context.Context, network, address string) (net.Conn, error) {
			conn, err := dialer.DialContext(ctx, network, address)
			if err != nil {
				return nil, err
			}
			return wrap(conn), nil
		}
	}
	client := &http.Client{
		Transport: &http.Transport{
			// No proxy: the address that is checked is the address that
			// is connected to.
			Proxy:              nil,
			DialContext:        dial,
			TLSClientConfig:    &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: pool},
			DisableCompression: true,
			MaxIdleConns:       8,
		},
		Timeout: timeout,
	}
	f := newHTTPFetcher(client, 0)
	t.Cleanup(f.Close)
	return f
}

// testSite is one HTTPS server on the loopback interface with a log of what
// it was asked.
type testSite struct {
	*httptest.Server
	mu       sync.Mutex
	requests []*http.Request
	// released is closed when the test ends, so a handler that waits never
	// keeps the server from closing.
	released chan struct{}
}

func newSite(t *testing.T, configure func(*httptest.Server), routes func(s *testSite, mux *http.ServeMux)) *testSite {
	t.Helper()
	s := &testSite{released: make(chan struct{})}
	mux := http.NewServeMux()
	s.Server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.requests = append(s.requests, r.Clone(context.Background()))
		s.mu.Unlock()
		mux.ServeHTTP(w, r)
	}))
	// Refused handshakes and cut connections are what several tests are
	// about; keep them out of the test output.
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	if configure != nil {
		configure(s.Server)
	}
	s.StartTLS()
	routes(s, mux)
	t.Cleanup(func() {
		close(s.released)
		s.Close()
	})
	return s
}

// at returns the URL of a path on the server.
func (s *testSite) at(path string) string { return s.URL + path }

// asked returns the paths requested, in order.
func (s *testSite) asked() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, r := range s.requests {
		out = append(out, r.URL.RequestURI())
	}
	return out
}

func (s *testSite) count(path string) int {
	n := 0
	for _, p := range s.asked() {
		if p == path {
			n++
		}
	}
	return n
}

// serve answers a path with a body.
func serve(mux *http.ServeMux, path, body string) {
	mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, body) })
}

// link returns a manifests entry for a path on the server.
func (s *testSite) link(id, path string, more ...string) string {
	fields := append([]string{"id: " + id, "url: \"" + s.at(path) + "\""}, more...)
	return "{" + strings.Join(fields, ", ") + "}"
}

// victim is a listener on the loopback interface that counts the
// connections it accepts. It stands for a service that only this machine
// can reach.
type victim struct {
	listener net.Listener
	accepted atomic.Int64
	done     chan struct{}
}

func newVictim(t *testing.T) *victim {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	v := &victim{listener: l, done: make(chan struct{})}
	go func() {
		defer close(v.done)
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			v.accepted.Add(1)
			conn.Close()
		}
	}()
	t.Cleanup(func() {
		l.Close()
		<-v.done
	})
	return v
}

func (v *victim) port() string {
	return strconv.Itoa(v.listener.Addr().(*net.TCPAddr).Port)
}

// hasIPv6Loopback reports whether this machine has ::1. Where it has not, a
// connection to ::1 fails before the guard is asked, and the entries that
// name it would test the machine and not the guard.
func hasIPv6Loopback() bool {
	l, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		return false
	}
	l.Close()
	return true
}

// untouched fails the test when the victim accepted a connection. It then
// connects once itself and waits for that to be counted, which shows that
// the counter works and that an earlier connection would have been seen:
// the listener hands connections over in the order they arrived.
func (v *victim) untouched(t *testing.T) {
	t.Helper()
	conn, err := net.Dial("tcp", v.listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	eventually(t, 5*time.Second, "the victim counts the control connection", func() bool { return v.accepted.Load() >= 1 })
	if got := v.accepted.Load(); got != 1 {
		t.Errorf("the victim accepted %d connections before the control connection; want none", got-1)
	}
}

// Rule: a manifest and its signature file are fetched over HTTPS with a
// GET, a fixed generic User-Agent and nothing that identifies the caller:
// no credentials, no cookies, no referrer, no conditional request.
func TestHTTPFetch(t *testing.T) {
	s := newSite(t, nil, func(s *testSite, mux *http.ServeMux) {
		mux.HandleFunc("/a/knowledge.yaml", func(w http.ResponseWriter, _ *http.Request) {
			// A cookie the client must not send back.
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "1", Path: "/"})
			w.Header().Set("Content-Type", "application/yaml")
			w.Header().Set("ETag", `"v1"`)
			io.WriteString(w, doc("a"))
		})
		serve(mux, "/a/knowledge.yaml.sig", `{"key_id":"k"}`)
	})
	f := loopbackFetcher(t, s.Server)
	res := resolve(t, doc("hub", s.link("a", "/a/knowledge.yaml", `auth: {methods: [{type: api_key, header: X-Key}]}`)),
		Options{Fetcher: f})
	a := only(t, res, "a")
	if a.State != StateResolvedURL || a.RetrievedFrom != s.at("/a/knowledge.yaml") || a.ContentType != "application/yaml" {
		t.Fatalf("a: %s (%s %s) from %q", a.State, a.Cause, a.Detail, a.RetrievedFrom)
	}
	if string(a.Bytes()) != doc("a") || a.SignatureState != SignatureFound || string(a.Signature) != `{"key_id":"k"}` {
		t.Errorf("bytes or signature differ: %s", a.SignatureState)
	}
	if got := strings.Join(s.asked(), " "); got != "/a/knowledge.yaml /a/knowledge.yaml.sig" {
		t.Errorf("requests: %s", got)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.requests {
		if r.Method != http.MethodGet || r.Header.Get("User-Agent") != "kcp-client" {
			t.Errorf("%s %s with User-Agent %q", r.Method, r.URL.Path, r.Header.Get("User-Agent"))
		}
		for name := range r.Header {
			switch name {
			case "User-Agent":
			default:
				t.Errorf("%s: the request carries the header %s: %q", r.URL.Path, name, r.Header[name])
			}
		}
	}
}

// Rule: no connection is made to an address the guard refuses. A redirect
// to a service on the loopback interface, by address or by name, ends the
// source in refused_address, and that service never sees a connection.
func TestHTTPRedirectToARefusedAddress(t *testing.T) {
	v := newVictim(t)
	s := newSite(t, nil, func(s *testSite, mux *http.ServeMux) {
		mux.HandleFunc("/by-address", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://127.0.0.1:"+v.port()+"/internal", http.StatusFound)
		})
		mux.HandleFunc("/by-name", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://localhost:"+v.port()+"/internal", http.StatusFound)
		})
		mux.HandleFunc("/by-ipv6", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://[::1]:"+v.port()+"/internal", http.StatusFound)
		})
		serve(mux, "/fine", doc("fine"))
	})
	ids := []string{"by-address", "by-name"}
	entries := []string{s.link("by-address", "/by-address"), s.link("by-name", "/by-name"), s.link("fine", "/fine")}
	if hasIPv6Loopback() {
		ids = append(ids, "by-ipv6")
		entries = append(entries, s.link("by-ipv6", "/by-ipv6"))
	}
	res := resolve(t, doc("hub", entries...), Options{Fetcher: loopbackFetcher(t, s.Server)})
	for _, id := range ids {
		got := only(t, res, id)
		if got.State != StateRefusedAddress || got.Cause != netguard.ReasonLoopback || got.Manifest != nil {
			t.Errorf("%s: %s (%s) %s", id, got.State, got.Cause, got.Detail)
		}
	}
	// The refusals fail alone.
	if got := only(t, res, "fine").State; got != StateResolvedURL {
		t.Errorf("fine: %s", got)
	}
	v.untouched(t)
}

// Rule: the fetcher for production has no way to reach the loopback
// interface, by address or by name. The entry is refused before a
// connection exists.
func TestHTTPProductionFetcherRefusesLoopback(t *testing.T) {
	v := newVictim(t)
	f := NewHTTPFetcher(FetchOptions{})
	defer f.Close()
	ids := []string{"by-address", "by-name"}
	entries := []string{
		`{id: by-address, url: "https://127.0.0.1:` + v.port() + `/knowledge.yaml"}`,
		`{id: by-name, url: "https://localhost:` + v.port() + `/knowledge.yaml"}`,
	}
	if hasIPv6Loopback() {
		ids = append(ids, "by-ipv6")
		entries = append(entries, `{id: by-ipv6, url: "https://[::1]:`+v.port()+`/knowledge.yaml"}`)
	}
	res := resolve(t, doc("hub", entries...), Options{Fetcher: f})
	for _, id := range ids {
		got := only(t, res, id)
		if got.State != StateRefusedAddress || got.Cause != netguard.ReasonLoopback {
			t.Errorf("%s: %s (%s) %s", id, got.State, got.Cause, got.Detail)
		}
	}
	v.untouched(t)
}

// Rule: every redirect hop is https. A redirect to http is refused before
// the request is sent.
func TestHTTPRedirectToPlainHTTP(t *testing.T) {
	var plainHits atomic.Int64
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		plainHits.Add(1)
		io.WriteString(w, doc("plain"))
	}))
	defer plain.Close()
	s := newSite(t, nil, func(s *testSite, mux *http.ServeMux) {
		mux.HandleFunc("/down", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, plain.URL+"/knowledge.yaml", http.StatusFound)
		})
	})
	res := resolve(t, doc("hub", s.link("down", "/down")), Options{Fetcher: loopbackFetcher(t, s.Server, plain)})
	if got := only(t, res, "down"); got.State != StateRefusedScheme || got.Cause != netguard.CodeSchemeNotHTTPS {
		t.Errorf("down: %s (%s)", got.State, got.Cause)
	}
	if plainHits.Load() != 0 {
		t.Error("the plain http server was asked")
	}
}

// Rule: at most five redirects are followed; a chain within the limit ends
// at its last URL, which is the origin of the bytes and the place of the
// signature file.
func TestHTTPRedirectLimit(t *testing.T) {
	s := newSite(t, nil, func(s *testSite, mux *http.ServeMux) {
		mux.HandleFunc("/hop/", func(w http.ResponseWriter, r *http.Request) {
			n, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/hop/"))
			if n == 0 {
				http.Redirect(w, r, "/final/knowledge.yaml", http.StatusFound)
				return
			}
			http.Redirect(w, r, "/hop/"+strconv.Itoa(n-1), http.StatusFound)
		})
		serve(mux, "/final/knowledge.yaml", doc("final"))
		serve(mux, "/final/knowledge.yaml.sig", "envelope")
	})
	// /hop/4 is five redirects from the manifest, /hop/5 is six.
	res := resolve(t, doc("hub", s.link("five", "/hop/4"), s.link("six", "/hop/5")), Options{Fetcher: loopbackFetcher(t, s.Server)})
	five := only(t, res, "five")
	if five.State != StateResolvedURL || five.RetrievedFrom != s.at("/final/knowledge.yaml") ||
		five.SignatureFrom != s.at("/final/knowledge.yaml.sig") || five.SignatureState != SignatureFound {
		t.Errorf("five: %s from %q, signature %s at %q", five.State, five.RetrievedFrom, five.SignatureState, five.SignatureFrom)
	}
	if six := only(t, res, "six"); six.State != StateRefusedRedirects || six.Cause != netguard.CodeTooManyRedirects {
		t.Errorf("six: %s (%s)", six.State, six.Cause)
	}
}

// Rule: a server that does not answer in time fails its own source and no
// other, whether it sends nothing or stops in the middle of a body. The
// test waits for the timeout it sets and no longer.
//
// The handlers here hold their response open until the test ends. What
// happens when a server instead ends its response as the client gives up
// is the subject of TestHTTPCleanEndAfterTheDeadline.
func TestHTTPSlowServer(t *testing.T) {
	s := newSite(t, nil, func(s *testSite, mux *http.ServeMux) {
		mux.HandleFunc("/slow", func(http.ResponseWriter, *http.Request) {
			<-s.released
		})
		mux.HandleFunc("/slow-body", func(w http.ResponseWriter, _ *http.Request) {
			io.WriteString(w, "kcp_version: \"0.34\"\n")
			w.(http.Flusher).Flush()
			<-s.released
		})
		serve(mux, "/fine", doc("fine"))
	})
	f := loopbackFetcher(t, s.Server)
	shortTimeouts(t, func(timeout time.Duration) bool {
		start := time.Now()
		res := resolve(t, doc("hub", s.link("slow", "/slow"), s.link("slow-body", "/slow-body"), s.link("fine", "/fine")),
			Options{Fetcher: f, Limits: Limits{FetchTimeout: timeout}})
		if took := time.Since(start); took > timeout+5*time.Second {
			t.Errorf("the session took %v with a timeout of %v", took, timeout)
		}
		for _, id := range []string{"slow", "slow-body"} {
			if got := only(t, res, id); got.State != StateTimedOut || got.Manifest != nil {
				t.Errorf("%s: %s (%s) %s", id, got.State, got.Cause, got.Detail)
			}
		}
		return only(t, res, "fine").State == StateResolvedURL
	})
}

// shortTimeouts runs a session under a short fetch timeout. A source that
// is meant to resolve has to beat that timeout, and on a machine under load
// it may not at the first value. The session reports whether it did; when
// it did not, the session is run again with four times the timeout. What a
// session asserts about its stalled sources holds at every value, so a
// test that uses this does not depend on how fast the machine is.
func shortTimeouts(t *testing.T, session func(timeout time.Duration) (healthy bool)) {
	t.Helper()
	for timeout := 150 * time.Millisecond; ; timeout *= 4 {
		if session(timeout) {
			return
		}
		if timeout > 5*time.Second {
			t.Fatalf("a source that should resolve did not within %v", timeout)
		}
		t.Logf("a healthy fetch did not finish within %v; the session runs again with a longer timeout", timeout)
	}
}

// Rule: a body over the limit is refused, from its Content-Length when the
// server sends one and otherwise while it is read. The first megabyte of a
// larger body is never handed over. A body of exactly the limit is read.
func TestHTTPTooLarge(t *testing.T) {
	const limit = 4096
	pad := func(n int) string { return strings.Repeat("#", n-len(doc("pad"))-1) + "\n" + doc("pad") }
	s := newSite(t, nil, func(s *testSite, mux *http.ServeMux) {
		serve(mux, "/declared", pad(limit+1))
		mux.HandleFunc("/streamed", func(w http.ResponseWriter, _ *http.Request) {
			body := pad(limit + 1)
			// Written in pieces with a flush between them, so the server
			// sends no Content-Length.
			for len(body) > 0 {
				n := min(len(body), 1000)
				io.WriteString(w, body[:n])
				w.(http.Flusher).Flush()
				body = body[n:]
			}
		})
		mux.HandleFunc("/endless", func(w http.ResponseWriter, r *http.Request) {
			chunk := strings.Repeat("#", 1024)
			for r.Context().Err() == nil {
				if _, err := io.WriteString(w, chunk); err != nil {
					return
				}
				w.(http.Flusher).Flush()
			}
		})
		serve(mux, "/exact", pad(limit))
	})
	res := resolve(t, doc("hub", s.link("declared", "/declared"), s.link("streamed", "/streamed"),
		s.link("endless", "/endless"), s.link("exact", "/exact")),
		Options{Fetcher: loopbackFetcher(t, s.Server), Limits: Limits{MaxBytes: limit}})
	for _, id := range []string{"declared", "streamed", "endless"} {
		if got := only(t, res, id); got.State != StateTooLarge || got.Manifest != nil || got.Bytes() != nil {
			t.Errorf("%s: %s (%s), %d bytes kept", id, got.State, got.Cause, len(got.Bytes()))
		}
	}
	if got := only(t, res, "exact"); got.State != StateResolvedURL || len(got.Bytes()) != limit {
		t.Errorf("exact: %s, %d bytes", got.State, len(got.Bytes()))
	}
}

// Rule: the Content-Type header is recorded and not judged, because the
// specification names no media type for a manifest. The bytes decide: a
// manifest served as text/html resolves, and a web page served in the place
// of a manifest is malformed whatever its header says.
func TestHTTPOtherContentType(t *testing.T) {
	const page = "<!DOCTYPE html>\n<html><head><title>Sign in</title></head><body>Please sign in.</body></html>\n"
	s := newSite(t, nil, func(s *testSite, mux *http.ServeMux) {
		with := func(path, contentType, body string) {
			mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", contentType)
				io.WriteString(w, body)
			})
		}
		with("/manifest-as-html", "text/html; charset=utf-8", doc("as-html"))
		with("/manifest-as-binary", "application/octet-stream", doc("as-binary"))
		with("/page-as-html", "text/html; charset=utf-8", page)
		with("/page-as-yaml", "application/yaml", page)
		with("/json-as-json", "application/json", `{"project": "as-json", "units": []}`)
		with("/long-header", "text/"+strings.Repeat("x", 5000), doc("long-header"))
	})
	res := resolve(t, doc("hub", s.link("manifest-as-html", "/manifest-as-html"), s.link("manifest-as-binary", "/manifest-as-binary"),
		s.link("page-as-html", "/page-as-html"), s.link("page-as-yaml", "/page-as-yaml"), s.link("json-as-json", "/json-as-json")),
		Options{Fetcher: loopbackFetcher(t, s.Server)})
	// The header is the server's text, and only its start is kept.
	if got := only(t, resolve(t, doc("hub", s.link("long-header", "/long-header")), Options{Fetcher: loopbackFetcher(t, s.Server)}), "long-header"); got.State != StateResolvedURL || len(got.ContentType) != 255 {
		t.Errorf("long-header: %s with %d bytes of Content-Type", got.State, len(got.ContentType))
	}
	for id, want := range map[string]struct {
		state       State
		contentType string
	}{
		"manifest-as-html":   {StateResolvedURL, "text/html; charset=utf-8"},
		"manifest-as-binary": {StateResolvedURL, "application/octet-stream"},
		"page-as-html":       {StateMalformed, "text/html; charset=utf-8"},
		"page-as-yaml":       {StateMalformed, "application/yaml"},
		"json-as-json":       {StateResolvedURL, "application/json"},
	} {
		got := only(t, res, id)
		if got.State != want.state || got.ContentType != want.contentType {
			t.Errorf("%s: %s with %q, want %s with %q", id, got.State, got.ContentType, want.state, want.contentType)
		}
		if got.Digest.IsZero() {
			t.Errorf("%s: no digest of the bytes that were read", id)
		}
	}
}

// Rule: a body that ends before its declared length is a failed fetch. The
// part that arrived is never parsed: a cut YAML file can still be a valid
// one. HTTP has two ways to declare the length, a Content-Length and the
// last chunk of a chunked body, and both are held: the read ends in
// io.ErrUnexpectedEOF and that error is the result.
func TestHTTPBodyCutMidway(t *testing.T) {
	whole := doc("cut", ref("never-declared"))
	half := whole[:strings.Index(whole, "manifests:")]
	// Twenty bytes that are a manifest by themselves, sent as the start
	// of a body of a hundred.
	const twenty = "kcp_version: \"0.34\"\n"
	if len(twenty) != 20 {
		t.Fatalf("the short body is %d bytes", len(twenty))
	}
	hijack := func(response string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			conn, buf, err := w.(http.Hijacker).Hijack()
			if err != nil {
				return
			}
			buf.WriteString(response)
			buf.Flush()
			conn.Close()
		}
	}
	s := newSite(t, nil, func(s *testSite, mux *http.ServeMux) {
		mux.HandleFunc("/cut", hijack(fmt.Sprintf(
			"HTTP/1.1 200 OK\r\nContent-Type: application/yaml\r\nContent-Length: %d\r\n\r\n%s", len(whole), half)))
		mux.HandleFunc("/cut-short", hijack(
			"HTTP/1.1 200 OK\r\nContent-Type: application/yaml\r\nContent-Length: 100\r\n\r\n"+twenty))
		mux.HandleFunc("/cut-chunked", hijack(fmt.Sprintf(
			"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n%x\r\n%s\r\n", len(half), half)))
	})
	f := loopbackFetcher(t, s.Server)
	ids := []string{"cut", "cut-short", "cut-chunked"}
	res := resolve(t, doc("hub", s.link("cut", "/cut"), s.link("cut-short", "/cut-short"), s.link("cut-chunked", "/cut-chunked")),
		Options{Fetcher: f, Follow: FollowAll})
	for _, id := range ids {
		got := only(t, res, id)
		if got.State != StateFetchFailed || got.Cause != CauseBodyIncomplete || got.Manifest != nil || got.Bytes() != nil {
			t.Errorf("%s: %s (%s) %s", id, got.State, got.Cause, got.Detail)
		}
		// The fetcher by itself: no bytes, and the error of the read.
		resp, err := f.Fetch(t.Context(), Request{URL: s.at("/" + id)})
		if resp != nil || !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("%s: Fetch returned %v, %v", id, resp, err)
		}
	}
	// What arrived parses as a manifest. It must not have been.
	parse(t, half)
	parse(t, twenty)
	if len(res.Sources) != len(ids) {
		t.Errorf("sources:\n%s", states(res))
	}
}

// Rule: bytes are bytes. A body in a content coding the request did not
// ask for is not the manifest a digest or a signature covers, and is
// refused without being decoded.
func TestHTTPContentCoding(t *testing.T) {
	var packed bytes.Buffer
	zw := gzip.NewWriter(&packed)
	io.WriteString(zw, doc("packed"))
	zw.Close()
	s := newSite(t, nil, func(s *testSite, mux *http.ServeMux) {
		mux.HandleFunc("/packed", func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Accept-Encoding") != "" {
				t.Errorf("the request asks for a content coding: %q", r.Header.Get("Accept-Encoding"))
			}
			w.Header().Set("Content-Encoding", "gzip")
			w.Write(packed.Bytes())
		})
	})
	res := resolve(t, doc("hub", s.link("packed", "/packed")), Options{Fetcher: loopbackFetcher(t, s.Server)})
	if got := only(t, res, "packed"); got.State != StateFetchFailed || got.Cause != CauseContentCoding {
		t.Errorf("packed: %s (%s)", got.State, got.Cause)
	}
}

// Rule: a certificate that does not verify, and a server without TLS 1.3,
// end the source in refused_tls.
func TestHTTPTLSFailures(t *testing.T) {
	one := func(project string) func(*testSite, *http.ServeMux) {
		return func(_ *testSite, mux *http.ServeMux) { serve(mux, "/knowledge.yaml", doc(project)) }
	}
	trusted := newSite(t, nil, one("trusted"))
	old := newSite(t, func(s *httptest.Server) { s.TLS = &tls.Config{MaxVersion: tls.VersionTLS12} }, one("old"))
	// Every httptest server presents the same certificate, so the server
	// the client does not trust gets one of its own.
	stranger := newSite(t, func(s *httptest.Server) { s.TLS = &tls.Config{Certificates: []tls.Certificate{selfSigned(t)}} }, one("stranger"))

	// The fetcher may connect to all three and trusts the certificates of
	// the first two only.
	all := []*httptest.Server{trusted.Server, old.Server, stranger.Server}
	allowed := loopbackFetcherTrusting(t, all, all[:2])
	res := resolve(t, doc("hub", trusted.link("trusted", "/knowledge.yaml"), old.link("old", "/knowledge.yaml"),
		stranger.link("stranger", "/knowledge.yaml")), Options{Fetcher: allowed})
	if got := only(t, res, "trusted").State; got != StateResolvedURL {
		t.Errorf("trusted: %s", got)
	}
	for _, id := range []string{"old", "stranger"} {
		if got := only(t, res, id); got.State != StateRefusedTLS || got.Cause != netguard.CodeTLS {
			t.Errorf("%s: %s (%s) %s", id, got.State, got.Cause, got.Detail)
		}
	}
	if n := len(stranger.asked()) + len(old.asked()); n != 0 {
		t.Errorf("%d requests reached a server whose handshake must fail", n)
	}
}

// selfSigned returns a new certificate for 127.0.0.1 that no pool holds.
func selfSigned(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "stranger"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1)},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// Rule: each HTTP status has one state, and only 200 is a manifest.
func TestHTTPStatuses(t *testing.T) {
	s := newSite(t, nil, func(s *testSite, mux *http.ServeMux) {
		mux.HandleFunc("/status/", func(w http.ResponseWriter, r *http.Request) {
			code, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/status/"))
			w.WriteHeader(code)
			// A body that would parse, to show that the status decides.
			io.WriteString(w, doc("status"))
		})
	})
	want := map[int]State{
		200: StateResolvedURL, 203: StateFetchFailed, 204: StateFetchFailed, 206: StateFetchFailed, 304: StateFetchFailed,
		400: StateFetchFailed, 401: StateUnauthorized, 403: StateUnauthorized, 404: StateNotFound, 410: StateNotFound,
		429: StateFetchFailed, 500: StateFetchFailed, 503: StateFetchFailed,
	}
	var entries []string
	for code := range want {
		entries = append(entries, s.link(fmt.Sprintf("s%d", code), fmt.Sprintf("/status/%d", code)))
	}
	res := resolve(t, doc("hub", entries...), Options{Fetcher: loopbackFetcher(t, s.Server)})
	for code, state := range want {
		got := only(t, res, fmt.Sprintf("s%d", code))
		if got.State != state {
			t.Errorf("%d: %s, want %s", code, got.State, state)
		}
		if code != 200 && got.Cause != fmt.Sprintf("http_%d", code) {
			t.Errorf("%d: cause %q", code, got.Cause)
		}
		if code != 200 && got.Manifest != nil {
			t.Errorf("%d: a manifest was read", code)
		}
	}
}

// Rule: a manifest that federates back to the manifest that declared it is
// a cycle and is fetched once (SPEC §3.6, §14.3), over real connections.
func TestHTTPCycle(t *testing.T) {
	s := newSite(t, nil, func(s *testSite, mux *http.ServeMux) {
		mux.HandleFunc("/a/knowledge.yaml", func(w http.ResponseWriter, _ *http.Request) {
			io.WriteString(w, doc("a", s.link("b", "/b/knowledge.yaml")))
		})
		mux.HandleFunc("/b/knowledge.yaml", func(w http.ResponseWriter, _ *http.Request) {
			io.WriteString(w, doc("b", s.link("a", "/a/knowledge.yaml"), s.link("hub", "/hub/knowledge.yaml")))
		})
	})
	primary := parse(t, doc("hub", s.link("a", "/a/knowledge.yaml")))
	res, err := Resolve(t.Context(), Primary{Manifest: primary, URL: s.at("/hub/knowledge.yaml")},
		Options{At: day, Fetcher: loopbackFetcher(t, s.Server), Follow: FollowAll})
	if err != nil {
		t.Fatal(err)
	}
	want := "1 -1 a resolved_url -1\n2 0 b resolved_url -1\n3 1 a cycle 0\n3 1 hub cycle -1\n"
	if got := states(res); got != want {
		t.Errorf("states:\n%s\nwant:\n%s", got, want)
	}
	for _, path := range []string{"/a/knowledge.yaml", "/b/knowledge.yaml"} {
		if n := s.count(path); n != 1 {
			t.Errorf("%s was requested %d times", path, n)
		}
	}
	if n := s.count("/hub/knowledge.yaml"); n != 0 {
		t.Errorf("the primary manifest was requested %d times", n)
	}
}

// Rule: a manifest that declares 1,000 others costs 50 fetches and no
// more (SPEC §3.6 "Fetch limits"). Every entry still gets a state.
func TestHTTPThousandEntries(t *testing.T) {
	s := newSite(t, nil, func(s *testSite, mux *http.ServeMux) {
		mux.HandleFunc("/fan/knowledge.yaml", func(w http.ResponseWriter, _ *http.Request) {
			var entries []string
			for i := range 1000 {
				entries = append(entries, s.link(fmt.Sprintf("m%04d", i), fmt.Sprintf("/m/%04d/knowledge.yaml", i)))
			}
			io.WriteString(w, doc("fan", entries...))
		})
		mux.HandleFunc("/m/", func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, ".sig") {
				http.NotFound(w, r)
				return
			}
			io.WriteString(w, doc("leaf"))
		})
	})
	res := resolve(t, doc("hub", s.link("fan", "/fan/knowledge.yaml")),
		Options{Fetcher: loopbackFetcher(t, s.Server), Follow: FollowAll, Limits: Limits{Concurrency: 8}})
	counts := res.Counts()
	// The fan itself and 49 of its entries are read; 951 are not. With the
	// fan, the session lists 1,001 entries, one more than it keeps.
	if counts[StateResolvedURL] != 50 || counts[StateLimitCount] != 950 || len(res.Sources) != 1000 || res.Omitted != 1 || res.Read != 50 {
		t.Fatalf("%d resolved, %d over the count limit, %d sources, %d omitted, %d read",
			counts[StateResolvedURL], counts[StateLimitCount], len(res.Sources), res.Omitted, res.Read)
	}
	manifests, signatures := 0, 0
	for _, path := range s.asked() {
		if strings.HasSuffix(path, ".sig") {
			signatures++
		} else {
			manifests++
		}
	}
	if manifests != 50 || signatures != 50 {
		t.Errorf("%d manifest requests and %d signature requests; want 50 and 50", manifests, signatures)
	}
	// The one number that bounds the session: 100 requests, envelopes
	// included, and the server saw no more.
	if res.Requests != DefaultMaxRequests || len(s.asked()) != DefaultMaxRequests {
		t.Errorf("%d requests counted, %d reached the server; the limit is %d", res.Requests, len(s.asked()), DefaultMaxRequests)
	}
	// The ones that were read are the first in declaration order.
	if first, last := res.Sources[1], res.Sources[49]; first.Entry.ID != "m0000" || last.Entry.ID != "m0048" || !last.State.Resolved() {
		t.Errorf("read: %s ... %s (%s)", first.Entry.ID, last.Entry.ID, last.State)
	}
	if next := res.Sources[50]; next.Entry.ID != "m0049" || next.State != StateLimitCount {
		t.Errorf("the first entry past the limit: %s %s", next.Entry.ID, next.State)
	}
}

// Rule: when the context is cancelled while fetches are in progress,
// Resolve returns with every unfinished source cancelled, and no goroutine
// of the session is left: not a worker, and not a connection of the client
// once its idle connections are closed.
func TestHTTPCancelLeavesNoGoroutines(t *testing.T) {
	const slow = 6
	started := make(chan struct{}, slow)
	s := newSite(t, nil, func(s *testSite, mux *http.ServeMux) {
		mux.HandleFunc("/slow/", func(_ http.ResponseWriter, r *http.Request) {
			started <- struct{}{}
			select {
			case <-r.Context().Done():
			case <-s.released:
			}
		})
		serve(mux, "/fine", doc("fine"))
	})
	entries := []string{s.link("fine", "/fine")}
	for i := range slow {
		entries = append(entries, s.link(fmt.Sprintf("slow%d", i), fmt.Sprintf("/slow/%d", i)))
	}
	primary := parse(t, doc("hub", entries...))

	// Warm the server up with one finished session, so that what the
	// first connection starts on the server side is in the baseline.
	warm := loopbackFetcher(t, s.Server)
	resolve(t, doc("hub", s.link("fine", "/fine")), Options{Fetcher: warm})
	warm.Close()
	settle := func() int {
		runtime.GC()
		return runtime.NumGoroutine()
	}
	var before int
	eventually(t, 5*time.Second, "the goroutine count settles before the session", func() bool {
		a := settle()
		time.Sleep(5 * time.Millisecond)
		before = settle()
		return a == before
	})

	f := loopbackFetcher(t, s.Server)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan *Result, 1)
	go func() {
		res, _ := Resolve(ctx, Primary{Manifest: primary}, Options{At: day, Fetcher: f, Limits: Limits{Concurrency: 3}})
		done <- res
	}()
	// Three slots: the fast source finishes and three slow ones are in
	// progress when the session is cancelled. The other three never start.
	for range 3 {
		<-started
	}
	cancel()
	res := <-done
	counts := res.Counts()
	if counts[StateResolvedURL] != 1 || counts[StateCancelled] != slow {
		t.Errorf("states:\n%s", states(res))
	}
	slowAsked := 0
	for _, path := range s.asked() {
		if strings.HasPrefix(path, "/slow/") {
			slowAsked++
		}
	}
	if slowAsked != 3 {
		t.Errorf("%d slow requests reached the server, want 3: nothing starts after the cancel", slowAsked)
	}
	f.Close()
	eventually(t, 10*time.Second, "the goroutines of the session end", func() bool { return settle() <= before })
}

// Rule: the fetcher checks the URL itself and does not rest on its caller:
// a URL that is not an https URL is refused before any connection, and a
// request without a size limit gets the default one.
func TestHTTPFetcherChecksItsRequest(t *testing.T) {
	var hits atomic.Int64
	plain := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer plain.Close()
	s := newSite(t, nil, func(_ *testSite, mux *http.ServeMux) { serve(mux, "/knowledge.yaml", doc("a")) })
	f := loopbackFetcher(t, s.Server, plain)
	for url, want := range map[string]State{
		plain.URL + "/knowledge.yaml":        StateURLNotHTTPS,
		"":                                   StateURLInvalid,
		"knowledge.yaml":                     StateURLNotHTTPS,
		"https://user:secret@127.0.0.1/k":    StateURLInvalid,
		"file:///etc/passwd":                 StateURLNotHTTPS,
		"https://127.0.0.1:99999/knowledge.": StateURLInvalid,
	} {
		_, err := f.Fetch(t.Context(), Request{URL: url})
		var fe *FetchError
		if !errors.As(err, &fe) || fe.State != want {
			t.Errorf("%q: %v, want %s", url, err, want)
		}
	}
	if hits.Load() != 0 {
		t.Error("a refused URL was requested")
	}
	resp, err := f.Fetch(t.Context(), Request{URL: s.at("/knowledge.yaml")})
	if err != nil || string(resp.Body) != doc("a") || resp.URL != s.at("/knowledge.yaml") {
		t.Errorf("a request with no size limit: %v", err)
	}
}
