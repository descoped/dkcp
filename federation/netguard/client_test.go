package netguard

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// All tests use listeners on the loopback interface only. The guard refuses
// loopback, so the tests reach their own server through the unexported
// allow hook, which accepts that one address and port and nothing else.

type testServer struct {
	*httptest.Server
	addr netip.AddrPort
	hits atomic.Int64
}

// newTLSServer starts an HTTPS server on the loopback interface. The handler
// may be nil for a server that answers "ok".
func newTLSServer(t *testing.T, handler http.HandlerFunc) *testServer {
	t.Helper()
	ts := &testServer{}
	if handler == nil {
		handler = func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok") }
	}
	ts.Server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ts.hits.Add(1)
		handler(w, r)
	}))
	// Refused handshakes are what several tests are about; keep them out of
	// the test output.
	ts.Config.ErrorLog = log.New(io.Discard, "", 0)
	ts.StartTLS()
	t.Cleanup(ts.Close)
	ts.addr = netip.MustParseAddrPort(ts.Listener.Addr().String())
	return ts
}

// hooksFor trusts the certificates of the servers and allows connections to
// exactly the first one.
func hooksFor(allowed *testServer, others ...*testServer) hooks {
	pool := x509.NewCertPool()
	pool.AddCert(allowed.Certificate())
	for _, o := range others {
		pool.AddCert(o.Certificate())
	}
	return hooks{
		allow:   func(ap netip.AddrPort) bool { return ap == allowed.addr },
		rootCAs: pool,
	}
}

func get(t *testing.T, c *http.Client, url string) (string, error) {
	t.Helper()
	resp, err := c.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return string(body), err
}

// Rule: the zero Options are the size and the time SPEC §3.6 and §14.3
// recommend, and five redirects, which is dkcp's own number.
func TestDefaults(t *testing.T) {
	o := Options{}.withDefaults()
	if o.MaxRedirects != 5 || o.MaxResponseBytes != 1<<20 || o.Timeout != 10*time.Second {
		t.Fatalf("defaults: %+v", o)
	}
	if c := NewClient(Options{}); c.Timeout != 10*time.Second || c.CheckRedirect == nil {
		t.Fatalf("client: timeout %v", c.Timeout)
	}
	if o := (Options{MaxRedirects: -1, MaxResponseBytes: -1, Timeout: -1}).withDefaults(); o.MaxRedirects != 0 || o.MaxResponseBytes != 1<<20 || o.Timeout != 10*time.Second {
		t.Fatalf("negative values: %+v", o)
	}
}

// Rule: the client fetches from an allowed address. This is the control case
// for the refusals below.
func TestFetchFromAllowedServer(t *testing.T) {
	// A proxy in the environment must not be used: the guard would check
	// the proxy's address and not the server's.
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	srv := newTLSServer(t, nil)
	body, err := get(t, newClient(Options{}, hooksFor(srv)), srv.URL)
	if err != nil || body != "ok" {
		t.Fatalf("body %q, err %v", body, err)
	}
	if srv.hits.Load() != 1 {
		t.Fatalf("hits = %d", srv.hits.Load())
	}
}

// Rule: the exported client has no way to reach a loopback address, by
// literal or by name.
func TestLoopbackRefused(t *testing.T) {
	srv := newTLSServer(t, nil)
	port := strconv.Itoa(int(srv.addr.Port()))
	for _, url := range []string{
		srv.URL,
		"https://127.0.0.1:" + port + "/",
		"https://localhost:" + port + "/",
		"https://[::1]:" + port + "/",
		"https://[::ffff:127.0.0.1]:" + port + "/",
		"https://0.0.0.0:" + port + "/",
	} {
		_, err := get(t, NewClient(Options{Timeout: 5 * time.Second}), url)
		if got := Code(err); got != ReasonLoopback && got != ReasonUnspecified {
			t.Errorf("%s: error = %v (code %q), want a refused address", url, err, got)
		}
	}
	if srv.hits.Load() != 0 {
		t.Fatalf("the server was reached %d times", srv.hits.Load())
	}
}

// Rule: the address check applies on every redirect hop. A redirect to a
// loopback address, or to any other refused address, is refused before a
// connection is made.
func TestRedirectToRefusedAddress(t *testing.T) {
	victim := newTLSServer(t, nil)
	cases := []struct {
		target string
		code   string
	}{
		{victim.URL + "/secret", ReasonLoopback},
		{"https://localhost:" + strconv.Itoa(int(victim.addr.Port())) + "/secret", ReasonLoopback},
		{"https://[::1]/", ReasonLoopback},
		{"https://10.0.0.1/", ReasonPrivate},
		{"https://192.168.1.1/", ReasonPrivate},
		{"https://169.254.169.254/latest/meta-data/", ReasonLinkLocal},
		{"https://100.64.0.1/", ReasonCGNAT},
		{"https://[fd00::1]/", ReasonUniqueLocal},
		{"https://[fe80::1]/", ReasonLinkLocal},
		{"https://[::ffff:10.0.0.1]/", ReasonPrivate},
		{"https://[64:ff9b::a00:1]/", ReasonPrivate},
		{"https://0.0.0.0/", ReasonUnspecified},
	}
	ran := 0
	for _, c := range cases {
		t.Run(c.target, func(t *testing.T) {
			entry := newTLSServer(t, func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, c.target, http.StatusFound)
			})
			_, err := get(t, newClient(Options{Timeout: 5 * time.Second}, hooksFor(entry, victim)), entry.URL)
			if got := Code(err); got != c.code {
				t.Fatalf("error = %v (code %q), want code %q", err, got, c.code)
			}
			if entry.hits.Load() != 1 {
				t.Errorf("the entry server was reached %d times, want 1", entry.hits.Load())
			}
		})
		ran++
	}
	if ran != 12 {
		t.Fatalf("ran %d cases, want 12", ran)
	}
	if victim.hits.Load() != 0 {
		t.Fatalf("the redirect target was reached %d times", victim.hits.Load())
	}
}

// Rule: the check is at connect time, so a name that resolves to a public
// address when it is checked and to a loopback address when it is connected
// to (DNS rebinding) is refused.
func TestDNSRebindingRefused(t *testing.T) {
	victim := newTLSServer(t, nil)
	public := netip.MustParseAddr("8.8.8.8")
	dns := newFakeDNS(t, func(query int) netip.Addr {
		if query == 1 {
			return public
		}
		return victim.addr.Addr()
	})

	// A check before connecting sees the public address and passes.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	first, err := dns.resolver.LookupNetIP(ctx, "ip4", "rebind.test")
	if err != nil && runtime.GOOS == "windows" {
		// The test needs the resolver written in Go to use the fake server.
		t.Skipf("the Go resolver did not reach the fake DNS server: %v", err)
	}
	if err != nil || len(first) != 1 || first[0] != public {
		t.Fatalf("first answer = %v, %v", first, err)
	}
	if !Classify(first[0]).Allowed {
		t.Fatal("the first answer must pass the check")
	}

	// The connection resolves the name again and gets the loopback address.
	h := hooks{resolver: dns.resolver, rootCAs: x509.NewCertPool()}
	h.rootCAs.AddCert(victim.Certificate())
	url := "https://rebind.test:" + strconv.Itoa(int(victim.addr.Port())) + "/"
	_, err = get(t, newClient(Options{Timeout: 5 * time.Second}, h), url)
	if got := Code(err); got != ReasonLoopback {
		t.Fatalf("error = %v (code %q), want code %q", err, got, ReasonLoopback)
	}
	if dns.queries.Load() < 2 {
		t.Fatalf("the name was resolved %d times, want at least 2", dns.queries.Load())
	}
	if victim.hits.Load() != 0 {
		t.Fatalf("the loopback server was reached %d times", victim.hits.Load())
	}
}

// Rule: only https is fetched (SPEC §14.3), at the first request and after a
// redirect.
func TestPlainHTTPRefused(t *testing.T) {
	var plainHits atomic.Int64
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		plainHits.Add(1)
	}))
	t.Cleanup(plain.Close)
	plainAddr := netip.MustParseAddrPort(plain.Listener.Addr().String())

	entry := newTLSServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plain.URL+"/downgrade", http.StatusFound)
	})
	h := hooksFor(entry)
	// Allow the plain server's address too, so that only the scheme rule
	// can be what refuses it.
	h.allow = func(ap netip.AddrPort) bool { return ap == entry.addr || ap == plainAddr }
	c := newClient(Options{Timeout: 5 * time.Second}, h)

	for _, url := range []string{
		plain.URL,
		"http://example.com/knowledge.yaml",
		"HTTP://example.com/",
		"ftp://example.com/knowledge.yaml",
		"file:///etc/passwd",
		"//example.com/knowledge.yaml",
		"example.com/knowledge.yaml",
		entry.URL, // redirects to http
	} {
		_, err := get(t, c, url)
		if got := Code(err); got != CodeSchemeNotHTTPS {
			t.Errorf("%s: error = %v (code %q), want code %q", url, err, got, CodeSchemeNotHTTPS)
		}
	}
	if plainHits.Load() != 0 {
		t.Fatalf("the plain server was reached %d times", plainHits.Load())
	}
	if entry.hits.Load() != 1 {
		t.Fatalf("the entry server was reached %d times, want 1", entry.hits.Load())
	}
}

// Rule: at most MaxRedirects redirects are followed; the default is 5.
func TestRedirectCap(t *testing.T) {
	// /n redirects to /n-1, and /0 answers.
	srv := newTLSServer(t, func(w http.ResponseWriter, r *http.Request) {
		n, err := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/"))
		if err != nil {
			http.Error(w, "bad path", http.StatusBadRequest)
			return
		}
		if n == 0 {
			io.WriteString(w, "arrived")
			return
		}
		http.Redirect(w, r, fmt.Sprintf("/%d", n-1), http.StatusFound)
	})
	cases := []struct {
		max, redirects int
		code           string
	}{
		{0, 0, ""},
		{0, 5, ""},
		{0, 6, CodeTooManyRedirects},
		{2, 2, ""},
		{2, 3, CodeTooManyRedirects},
		{-1, 0, ""},
		{-1, 1, CodeTooManyRedirects},
	}
	for _, c := range cases {
		client := newClient(Options{MaxRedirects: c.max, Timeout: 5 * time.Second}, hooksFor(srv))
		body, err := get(t, client, fmt.Sprintf("%s/%d", srv.URL, c.redirects))
		if got := Code(err); got != c.code {
			t.Errorf("max %d, %d redirects: error = %v (code %q), want code %q", c.max, c.redirects, err, got, c.code)
		}
		if c.code == "" && body != "arrived" {
			t.Errorf("max %d, %d redirects: body %q", c.max, c.redirects, body)
		}
	}
}

// Rule: a body over the size limit is refused, with a code, and is never
// handed over cut short.
func TestOversizedBodyRefused(t *testing.T) {
	const limit = 1024
	srv := newTLSServer(t, func(w http.ResponseWriter, r *http.Request) {
		size, _ := strconv.Atoi(r.URL.Query().Get("size"))
		payload := strings.Repeat("x", size)
		if r.URL.Path == "/announced" {
			w.Header().Set("Content-Length", strconv.Itoa(size))
			io.WriteString(w, payload)
			return
		}
		// Streamed: no Content-Length, flushed in pieces.
		flusher := w.(http.Flusher)
		for len(payload) > 0 {
			n := min(100, len(payload))
			io.WriteString(w, payload[:n])
			flusher.Flush()
			payload = payload[n:]
		}
	})
	client := newClient(Options{MaxResponseBytes: limit, Timeout: 5 * time.Second}, hooksFor(srv))

	for _, path := range []string{"/announced", "/streamed"} {
		for _, size := range []int{0, 1, limit - 1, limit} {
			body, err := get(t, client, fmt.Sprintf("%s%s?size=%d", srv.URL, path, size))
			if err != nil || len(body) != size {
				t.Errorf("%s size %d: got %d bytes, err %v", path, size, len(body), err)
			}
		}
		for _, size := range []int{limit + 1, limit * 10} {
			body, err := get(t, client, fmt.Sprintf("%s%s?size=%d", srv.URL, path, size))
			if got := Code(err); got != CodeResponseTooLarge {
				t.Errorf("%s size %d: error = %v (code %q), want code %q", path, size, err, got, CodeResponseTooLarge)
			}
			if len(body) > limit {
				t.Errorf("%s size %d: %d bytes were handed over, more than the limit", path, size, len(body))
			}
		}
	}

	// An announced oversized body is refused before any of it is read.
	resp, err := client.Get(fmt.Sprintf("%s/announced?size=%d", srv.URL, limit+1))
	if err == nil {
		resp.Body.Close()
		t.Fatal("an announced oversized body must fail at the response, not at the read")
	}

	// The error repeats on later reads.
	resp, err = client.Get(fmt.Sprintf("%s/streamed?size=%d", srv.URL, limit*3))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	_, first := io.ReadAll(resp.Body)
	_, second := resp.Body.Read(make([]byte, 10))
	if Code(first) != CodeResponseTooLarge || Code(second) != CodeResponseTooLarge {
		t.Errorf("first %v, second %v", first, second)
	}
}

// Rule: the default size limit is 1 MiB (SPEC §14.3).
func TestDefaultSizeLimit(t *testing.T) {
	srv := newTLSServer(t, func(w http.ResponseWriter, r *http.Request) {
		size, _ := strconv.Atoi(r.URL.Query().Get("size"))
		w.Write(make([]byte, size))
	})
	client := newClient(Options{}, hooksFor(srv))
	body, err := get(t, client, fmt.Sprintf("%s/?size=%d", srv.URL, 1<<20))
	if err != nil || len(body) != 1<<20 {
		t.Fatalf("1 MiB: %d bytes, err %v", len(body), err)
	}
	_, err = get(t, client, fmt.Sprintf("%s/?size=%d", srv.URL, 1<<20+1))
	if got := Code(err); got != CodeResponseTooLarge {
		t.Fatalf("1 MiB + 1: error = %v (code %q)", err, got)
	}
}

// Rule: the whole fetch is bounded by the timeout: waiting for the headers
// and reading the body.
func TestSlowServerTimesOut(t *testing.T) {
	release := make(chan struct{})
	srv := newTLSServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow-body" {
			w.Header().Set("Content-Length", "100")
			io.WriteString(w, "start")
			w.(http.Flusher).Flush()
		}
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	// Cleanups run last in, first out: release the handlers before the
	// server waits for them.
	t.Cleanup(func() { close(release) })
	client := newClient(Options{Timeout: 200 * time.Millisecond}, hooksFor(srv))

	for _, path := range []string{"/slow-headers", "/slow-body"} {
		start := time.Now()
		_, err := get(t, client, srv.URL+path)
		if got := Code(err); got != CodeTimeout {
			t.Errorf("%s: error = %v (code %q), want code %q", path, err, got, CodeTimeout)
		}
		if elapsed := time.Since(start); elapsed > 5*time.Second {
			t.Errorf("%s: took %v", path, elapsed)
		}
	}
}

// Rule: a certificate that does not verify and a server without TLS 1.3 are
// refused with a code.
func TestTLSFailures(t *testing.T) {
	srv := newTLSServer(t, nil)
	untrusted := hooksFor(srv)
	untrusted.rootCAs = x509.NewCertPool()
	_, err := get(t, newClient(Options{Timeout: 5 * time.Second}, untrusted), srv.URL)
	if got := Code(err); got != CodeTLS {
		t.Errorf("untrusted certificate: error = %v (code %q), want code %q", err, got, CodeTLS)
	}

	old := &testServer{}
	old.Server = httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { old.hits.Add(1) }))
	old.TLS = &tls.Config{MaxVersion: tls.VersionTLS12}
	old.Config.ErrorLog = log.New(io.Discard, "", 0)
	old.StartTLS()
	t.Cleanup(old.Close)
	old.addr = netip.MustParseAddrPort(old.Listener.Addr().String())
	_, err = get(t, newClient(Options{Timeout: 5 * time.Second}, hooksFor(old)), old.URL)
	if got := Code(err); got != CodeTLS {
		t.Errorf("TLS 1.2 only: error = %v (code %q), want code %q", err, got, CodeTLS)
	}
	if srv.hits.Load() != 0 || old.hits.Load() != 0 {
		t.Errorf("a request was served: %d, %d", srv.hits.Load(), old.hits.Load())
	}
}

// Rule: every error from the client has a code.
func TestCode(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{nil, ""},
		{errors.New("connection reset"), CodeFailed},
		{context.DeadlineExceeded, CodeTimeout},
		{fmt.Errorf("get: %w", context.DeadlineExceeded), CodeTimeout},
		{&net.OpError{Op: "dial", Err: &Error{Code: ReasonLoopback}}, ReasonLoopback},
		{fmt.Errorf("wrapped: %w", &Error{Code: CodeResponseTooLarge}), CodeResponseTooLarge},
		{&net.DNSError{IsTimeout: true}, CodeTimeout},
		{&net.DNSError{IsNotFound: true}, CodeFailed},
		{&tls.CertificateVerificationError{Err: errors.New("x")}, CodeTLS},
		{tls.RecordHeaderError{Msg: "first record does not look like a TLS handshake"}, CodeTLS},
	}
	for _, c := range cases {
		if got := Code(c.err); got != c.want {
			t.Errorf("Code(%v) = %q, want %q", c.err, got, c.want)
		}
	}
	for _, e := range []*Error{
		{Code: "c"},
		{Code: "c", Detail: "d"},
		{Code: "c", Addr: netip.MustParseAddr("127.0.0.1")},
		{Code: "c", Addr: netip.MustParseAddr("127.0.0.1"), Detail: "d"},
	} {
		if !strings.HasPrefix(e.Error(), "c") {
			t.Errorf("message %q does not start with the code", e.Error())
		}
	}
}

// fakeDNS is a DNS server on the loopback interface that answers every A
// query with the address answer returns for the number of the query, every
// AAAA query with aaaa when that is set, and every other query with no
// records.
type fakeDNS struct {
	resolver *net.Resolver
	queries  atomic.Int64
	// aaaa is the answer to an AAAA query, or nil for no record.
	aaaa atomic.Pointer[netip.Addr]
}

func newFakeDNS(t *testing.T, answer func(query int) netip.Addr) *fakeDNS {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeDNS{}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		buf := make([]byte, 1500)
		for {
			n, from, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			if reply := f.reply(buf[:n], answer); reply != nil {
				conn.WriteTo(reply, from)
			}
		}
	}()
	t.Cleanup(func() {
		conn.Close()
		wg.Wait()
	})
	server := conn.LocalAddr().String()
	f.resolver = &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "udp", server)
		},
	}
	return f
}

// reply builds the response to one DNS query (RFC 1035 §4).
func (f *fakeDNS) reply(query []byte, answer func(int) netip.Addr) []byte {
	const headerLen = 12
	if len(query) < headerLen {
		return nil
	}
	// The question: a name of length-prefixed labels, then type and class.
	end := headerLen
	for end < len(query) && query[end] != 0 {
		end += int(query[end]) + 1
	}
	end += 1 + 4
	if end > len(query) {
		return nil
	}
	question := query[headerLen:end]
	qtype := binary.BigEndian.Uint16(question[len(question)-4:])

	reply := make([]byte, headerLen, 512)
	copy(reply[0:2], query[0:2])                   // id
	binary.BigEndian.PutUint16(reply[2:4], 0x8180) // response, recursion available, no error
	binary.BigEndian.PutUint16(reply[4:6], 1)      // one question
	reply = append(reply, question...)
	const typeA, typeAAAA = 1, 28
	var data []byte
	aaaa := f.aaaa.Load()
	switch {
	case qtype == typeA:
		addr := answer(int(f.queries.Add(1))).As4()
		data = addr[:]
	case qtype == typeAAAA && aaaa != nil:
		addr := aaaa.As16()
		data = addr[:]
	default:
		return reply
	}
	binary.BigEndian.PutUint16(reply[6:8], 1)   // one answer
	reply = append(reply, 0xc0, headerLen)      // the name: a pointer to the question
	reply = append(reply, 0, byte(qtype), 0, 1) // the type asked for, class IN
	reply = append(reply, 0, 0, 0, 0)           // TTL 0
	reply = append(reply, 0, byte(len(data)))   // the length of the data
	return append(reply, data...)
}

// Rule: a client that lives long does not hold idle connections open: an
// idle connection is closed after the timeout, and few are kept.
func TestIdleConnectionsAreClosed(t *testing.T) {
	tr := NewClient(Options{Timeout: 3 * time.Second}).Transport.(*guardedTransport).base.(*http.Transport)
	if tr.IdleConnTimeout != 3*time.Second || tr.MaxIdleConnsPerHost != 1 || tr.MaxIdleConns != 8 {
		t.Fatalf("IdleConnTimeout %v, MaxIdleConnsPerHost %d, MaxIdleConns %d", tr.IdleConnTimeout, tr.MaxIdleConnsPerHost, tr.MaxIdleConns)
	}
	if tr := NewClient(Options{}).Transport.(*guardedTransport).base.(*http.Transport); tr.IdleConnTimeout != DefaultTimeout {
		t.Fatalf("default IdleConnTimeout %v", tr.IdleConnTimeout)
	}

	closed := make(chan struct{}, 4)
	srv := &testServer{}
	srv.Server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		srv.hits.Add(1)
		io.WriteString(w, "ok")
	}))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateClosed {
			closed <- struct{}{}
		}
	}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	srv.addr = netip.MustParseAddrPort(srv.Listener.Addr().String())

	client := newClient(Options{Timeout: 300 * time.Millisecond}, hooksFor(srv))
	if body, err := get(t, client, srv.URL); err != nil || body != "ok" {
		t.Fatalf("body %q, err %v", body, err)
	}
	// Nothing closes the connection but the idle timeout of the client.
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("the idle connection was not closed")
	}

	// CloseIdleConnections reaches the transport through the wrapper.
	patient := newClient(Options{Timeout: time.Minute}, hooksFor(srv))
	if _, err := get(t, patient, srv.URL); err != nil {
		t.Fatal(err)
	}
	patient.CloseIdleConnections()
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("CloseIdleConnections did not close the connection")
	}
}
