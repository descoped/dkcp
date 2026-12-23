package netguard

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"io"
	"log"
	"math"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestLargestResponseLimitDoesNotOverflow is the review's input: a size
// limit of the largest int64, which a caller writes for "no limit". The
// read computed remaining+1, which overflows to a negative number, and
// sliced the buffer with it: the first Read of the body panicked.
//
// Rule: a limit of the largest value means no limit, and a limit just below
// it is a limit like any other.
func TestLargestResponseLimitDoesNotOverflow(t *testing.T) {
	for _, max := range []int64{math.MaxInt64, math.MaxInt64 - 1} {
		body := &limitedBody{body: io.NopCloser(strings.NewReader("abc")), remaining: max, max: max}
		got, err := io.ReadAll(body)
		if err != nil || string(got) != "abc" {
			t.Errorf("limit %d: body %q, err %v", max, got, err)
		}
	}

	// The same through the client, as a caller meets it.
	srv := newTLSServer(t, nil)
	client := newClient(Options{MaxResponseBytes: math.MaxInt64, Timeout: 5 * time.Second}, hooksFor(srv))
	if body, err := get(t, client, srv.URL); err != nil || body != "ok" {
		t.Errorf("through the client: body %q, err %v", body, err)
	}
}

// rawServer is a TCP listener on the loopback interface that hands every
// connection to serve. It counts the connections it accepted.
type rawServer struct {
	addr     netip.AddrPort
	accepted atomic.Int64
}

func newRawServer(t *testing.T, serve func(net.Conn)) *rawServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &rawServer{addr: netip.MustParseAddrPort(ln.Addr().String())}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			s.accepted.Add(1)
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(10 * time.Second))
				serve(conn)
			}()
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		wg.Wait()
	})
	return s
}

func (s *rawServer) url() string { return "https://" + s.addr.String() + "/" }

// hooks returns hooks that allow connections to this server only and trust
// no certificate.
func (s *rawServer) hooks() hooks {
	return hooks{allow: func(ap netip.AddrPort) bool { return ap == s.addr }, rootCAs: x509.NewCertPool()}
}

// tls12ServerHello is a TLS 1.2 ServerHello record: what a server that
// knows nothing newer than TLS 1.2 answers. Such a server does not read the
// supported_versions extension, so it does not send an alert; it picks 1.2
// from the legacy version field of the ClientHello.
func tls12ServerHello() []byte {
	hello := []byte{0x03, 0x03} // server_version: TLS 1.2
	random := make([]byte, 32)
	for i := range random {
		random[i] = byte(i + 1)
	}
	hello = append(hello, random...)
	hello = append(hello, 0x00)       // session_id: empty
	hello = append(hello, 0xc0, 0x2f) // TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256
	hello = append(hello, 0x00)       // compression: none
	handshake := append([]byte{0x02, 0x00, byte(len(hello) >> 8), byte(len(hello))}, hello...)
	return append([]byte{0x16, 0x03, 0x03, byte(len(handshake) >> 8), byte(len(handshake))}, handshake...)
}

// expiredCertificate returns a self-signed certificate for 127.0.0.1 that
// was valid during the year 2000.
func expiredCertificate(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "expired"},
		NotBefore:             time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:              time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		IPAddresses:           []net.IP{net.IPv4(127, 0, 0, 1)},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
}

// newTLSServerWith starts an HTTPS server with the given TLS settings.
func newTLSServerWith(t *testing.T, config *tls.Config) *testServer {
	t.Helper()
	ts := &testServer{}
	ts.Server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		ts.hits.Add(1)
		io.WriteString(w, "ok")
	}))
	ts.TLS = config
	ts.Config.ErrorLog = log.New(io.Discard, "", 0)
	ts.StartTLS()
	t.Cleanup(ts.Close)
	ts.addr = netip.MustParseAddrPort(ts.Listener.Addr().String())
	return ts
}

// TestEveryHandshakeFailureHasTheTLSCode is the review's input and its
// neighbours. A server that answers with a TLS 1.2 ServerHello, as a server
// that knows nothing newer does, was reported as fetch_failed: crypto/tls
// returns a plain error for it, and Code knew a failed handshake only by
// the types of some of its errors. The test of the version rule passed
// because a Go server answers with an alert.
//
// Rule: every failure of the TLS handshake that is not about time has the
// code tls_failed, and its cause stays in the chain of the error.
func TestEveryHandshakeFailureHasTheTLSCode(t *testing.T) {
	var certificate *tls.CertificateVerificationError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	var unknown x509.UnknownAuthorityError
	var record tls.RecordHeaderError

	trusted := newTLSServer(t, nil)
	old := newTLSServerWith(t, &tls.Config{MaxVersion: tls.VersionTLS12})
	expiredCert := expiredCertificate(t)
	expired := newTLSServerWith(t, &tls.Config{Certificates: []tls.Certificate{expiredCert}})
	serverHello12 := newRawServer(t, func(conn net.Conn) {
		// The ClientHello, or its first part; its content is not needed.
		if _, err := conn.Read(make([]byte, 4096)); err != nil {
			return
		}
		conn.Write(tls12ServerHello())
		io.Copy(io.Discard, conn) // until the client gives up
	})
	plain := newRawServer(t, func(conn net.Conn) {
		conn.Read(make([]byte, 4096))
		io.WriteString(conn, "HTTP/1.1 400 Bad Request\r\nContent-Length: 0\r\n\r\n")
	})
	hangsUp := newRawServer(t, func(conn net.Conn) { conn.Read(make([]byte, 1)) })

	// A name that resolves to the trusted server, whose certificate does
	// not cover that name.
	dns := newFakeDNS(t, func(int) netip.Addr { return trusted.addr.Addr() })
	mismatch := hooksFor(trusted)
	mismatch.resolver = dns.resolver

	// The expired certificate is its own issuer and is trusted, so that
	// nothing but its dates is wrong with it.
	trustExpired := hooksFor(expired)
	trustExpired.rootCAs = x509.NewCertPool()
	trustExpired.rootCAs.AddCert(expiredCert.Leaf)

	// A pool that holds another server's certificate only.
	untrusted := hooksFor(trusted)
	untrusted.rootCAs = x509.NewCertPool()
	untrusted.rootCAs.AddCert(expired.Certificate())

	cases := []struct {
		name  string
		url   string
		hooks hooks
		// cause is found in the chain of the error, when not nil.
		cause any
	}{
		{"a certificate from an unknown authority", trusted.URL, untrusted, &unknown},
		{"a certificate for another name", "https://mismatch.test:" + strconv.Itoa(int(trusted.addr.Port())) + "/", mismatch, &hostname},
		{"an expired certificate", expired.URL, trustExpired, &invalid},
		{"a Go server without TLS 1.3 (an alert)", old.URL, hooksFor(old), nil},
		{"a TLS 1.2 ServerHello", serverHello12.url(), serverHello12.hooks(), nil},
		{"a server that does not speak TLS", plain.url(), plain.hooks(), &record},
		{"a server that hangs up during the handshake", hangsUp.url(), hangsUp.hooks(), nil},
	}
	ran := 0
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := get(t, newClient(Options{Timeout: 5 * time.Second}, c.hooks), c.url)
			if err == nil {
				t.Fatal("the fetch succeeded")
			}
			if got := Code(err); got != CodeTLS {
				t.Fatalf("error = %v (code %q), want code %q", err, got, CodeTLS)
			}
			if c.cause != nil && !errors.As(err, c.cause) {
				t.Errorf("the cause is not in the chain of %v", err)
			}
			if c.cause == &hostname || c.cause == &invalid || c.cause == &unknown {
				if !errors.As(err, &certificate) {
					t.Errorf("no certificate verification error in the chain of %v", err)
				}
			}
		})
		ran++
	}
	if ran != 7 {
		t.Fatalf("ran %d cases, want 7", ran)
	}
	if n := trusted.hits.Load() + old.hits.Load() + expired.hits.Load(); n != 0 {
		t.Errorf("%d requests were served after a failed handshake", n)
	}
	if invalid.Reason != x509.Expired {
		t.Errorf("the expired certificate was refused for reason %d, want %d (expired)", invalid.Reason, x509.Expired)
	}
}

// Rule: time that runs out during the handshake is a timeout, and a caller
// that gives up is not a verdict on the server's TLS. Neither is
// tls_failed.
func TestHandshakeThatRunsOutOfTimeIsNotATLSFailure(t *testing.T) {
	silent := newRawServer(t, func(conn net.Conn) { io.Copy(io.Discard, conn) })

	start := time.Now()
	_, err := get(t, newClient(Options{Timeout: 300 * time.Millisecond}, silent.hooks()), silent.url())
	if got := Code(err); got != CodeTimeout {
		t.Errorf("a server that never answers the ClientHello: error = %v (code %q), want code %q", err, got, CodeTimeout)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("the fetch took %v", elapsed)
	}

	// The handshake has its own bound, also when the caller of the dial
	// function gave none.
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, address)
	}
	start = time.Now()
	_, err = dialTLS(context.Background(), dial, &tls.Config{MinVersion: tls.VersionTLS13}, 300*time.Millisecond, "tcp", silent.addr.String())
	if got := Code(err); got != CodeTimeout {
		t.Errorf("dialTLS: error = %v (code %q), want code %q", err, got, CodeTimeout)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("dialTLS took %v", elapsed)
	}

	// A caller that cancels.
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	_, err = dialTLS(ctx, dial, &tls.Config{MinVersion: tls.VersionTLS13}, time.Minute, "tcp", silent.addr.String())
	if got := Code(err); got != CodeFailed || !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: error = %v (code %q), want code %q and context.Canceled", err, got, CodeFailed)
	}
}

// Rule: the address is checked on the socket, before a connection exists,
// so a refused address never receives a byte of TLS. This holds with the
// handshake done by the client itself.
func TestRefusedAddressReceivesNoConnection(t *testing.T) {
	var received atomic.Int64
	victim := newRawServer(t, func(conn net.Conn) {
		n, _ := io.Copy(io.Discard, conn)
		received.Add(n)
	})
	port := strconv.Itoa(int(victim.addr.Port()))
	dns := newFakeDNS(t, func(int) netip.Addr { return victim.addr.Addr() })

	// By literal, with the exported client.
	_, err := get(t, NewClient(Options{Timeout: 5 * time.Second}), victim.url())
	if got := Code(err); got != ReasonLoopback {
		t.Errorf("by literal: error = %v (code %q), want code %q", err, got, ReasonLoopback)
	}
	// By a name that resolves to it. Only the resolver is replaced.
	_, err = get(t, newClient(Options{Timeout: 5 * time.Second}, hooks{resolver: dns.resolver}), "https://victim.test:"+port+"/")
	if got := Code(err); got != ReasonLoopback {
		t.Errorf("by name: error = %v (code %q), want code %q", err, got, ReasonLoopback)
	}
	// After a redirect from an allowed server.
	entry := newTLSServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, victim.url(), http.StatusFound)
	})
	_, err = get(t, newClient(Options{Timeout: 5 * time.Second}, hooksFor(entry)), entry.URL)
	if got := Code(err); got != ReasonLoopback {
		t.Errorf("after a redirect: error = %v (code %q), want code %q", err, got, ReasonLoopback)
	}
	if entry.hits.Load() != 1 {
		t.Errorf("the entry server was reached %d times, want 1", entry.hits.Load())
	}
	if n, b := victim.accepted.Load(), received.Load(); n != 0 || b != 0 {
		t.Errorf("the refused address accepted %d connections and received %d bytes", n, b)
	}
}

// Rule: the client speaks HTTP/1.1 only, whatever the server offers. One
// connection then serves one host, and the address that was checked for a
// connection is the address of every request on it.
func TestClientDoesNotNegotiateHTTP2(t *testing.T) {
	ts := &testServer{}
	ts.Server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, r.Proto) }))
	ts.EnableHTTP2 = true
	ts.StartTLS()
	t.Cleanup(ts.Close)
	ts.addr = netip.MustParseAddrPort(ts.Listener.Addr().String())
	if proto, err := get(t, newClient(Options{}, hooksFor(ts)), ts.URL); err != nil || proto != "HTTP/1.1" {
		t.Fatalf("protocol %q, err %v, want HTTP/1.1", proto, err)
	}
}

// Rule: response headers over the limit are refused. The code is
// fetch_failed: see maxHeaderBytes for why it is not response_too_large.
func TestResponseHeadersAreBounded(t *testing.T) {
	srv := newTLSServer(t, func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("kib"))
		for i := 0; i < n; i++ {
			w.Header().Add("X-Padding-"+strconv.Itoa(i), strings.Repeat("a", 1000))
		}
		io.WriteString(w, "ok")
	})
	client := newClient(Options{Timeout: 5 * time.Second}, hooksFor(srv))
	if body, err := get(t, client, srv.URL+"/?kib=50"); err != nil || body != "ok" {
		t.Errorf("50 KiB of headers: body %q, err %v", body, err)
	}
	for _, kib := range []int{70, 1000} {
		_, err := get(t, client, srv.URL+"/?kib="+strconv.Itoa(kib))
		if got := Code(err); got != CodeFailed {
			t.Errorf("%d KiB of headers: error = %v (code %q), want code %q", kib, err, got, CodeFailed)
		}
	}
}

// Rule: when a name resolves to several addresses, each one is checked when
// a connection is made to it. An address that is refused gets no
// connection, and the fetch goes on to an address that passes. The fetch
// fails, with the reason code of a refused address, only when no address
// passes.
//
// SPEC §14.3 says that a fetcher must not resolve a URL that "targets" a
// private range and does not say what a name with a public and a private
// address targets (L5 in docs/findings-inbox/leaf-review.md). This test is
// what the guard does. The two addresses of the name are the two loopback
// addresses, 127.0.0.1 and ::1, with the same port: the test server on the
// first stands for the public address, a listener on the second for the
// private one.
func TestNameWithAnAllowedAndARefusedAddress(t *testing.T) {
	// The certificate of the test server names example.com. The name is
	// resolved by the fake DNS server only; no packet leaves the machine.
	const name = "example.com"
	var srv *testServer
	var victim net.Listener
	for attempt := 0; victim == nil; attempt++ {
		srv = newTLSServer(t, nil)
		var err error
		victim, err = net.Listen("tcp6", net.JoinHostPort("::1", strconv.Itoa(int(srv.addr.Port()))))
		if err != nil && attempt == 4 {
			t.Skipf("no listener on the IPv6 loopback address with the port of the test server: %v", err)
		}
	}
	var accepted atomic.Int64
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := victim.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			conn.Close()
		}
	}()
	t.Cleanup(func() {
		victim.Close()
		wg.Wait()
	})
	refused := netip.MustParseAddrPort(victim.Addr().String())

	dns := newFakeDNS(t, func(int) netip.Addr { return srv.addr.Addr() })
	private := refused.Addr()
	dns.aaaa.Store(&private)
	var mu sync.Mutex
	var checked []netip.AddrPort
	// takeChecked returns the addresses checked so far and starts anew.
	takeChecked := func() []netip.AddrPort {
		mu.Lock()
		defer mu.Unlock()
		out := checked
		checked = nil
		return out
	}
	allowOnly := func(allowed netip.AddrPort) hooks {
		return hooks{
			rootCAs:  hooksFor(srv).rootCAs,
			resolver: dns.resolver,
			allow: func(ap netip.AddrPort) bool {
				mu.Lock()
				defer mu.Unlock()
				checked = append(checked, ap)
				return ap == allowed
			},
		}
	}
	url := "https://" + name + ":" + strconv.Itoa(int(srv.addr.Port())) + "/"

	// One address passes: the fetch succeeds through it.
	body, err := get(t, newClient(Options{Timeout: 5 * time.Second}, allowOnly(srv.addr)), url)
	if err != nil || body != "ok" {
		t.Fatalf("a name with one allowed address: body %q, err %v", body, err)
	}
	if srv.hits.Load() != 1 {
		t.Errorf("the allowed address served %d requests, want 1", srv.hits.Load())
	}
	t.Logf("addresses checked, in order: %v", takeChecked())

	// No address passes: the fetch fails with the reason of a refusal,
	// after both were checked.
	_, err = get(t, newClient(Options{Timeout: 5 * time.Second}, allowOnly(netip.AddrPort{})), url)
	if got := Code(err); got != ReasonLoopback {
		t.Errorf("a name with no allowed address: error = %v (code %q), want code %q", err, got, ReasonLoopback)
	}
	both := takeChecked()
	if !slices.Contains(both, refused) || !slices.Contains(both, srv.addr) {
		t.Errorf("both addresses of the name must be checked before the fetch fails, checked %v", both)
	}
	if srv.hits.Load() != 1 {
		t.Errorf("the test server served %d requests, want the 1 of the first fetch", srv.hits.Load())
	}
	if n := accepted.Load(); n != 0 {
		t.Errorf("the refused address accepted %d connections", n)
	}
}
