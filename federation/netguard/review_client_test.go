package netguard

import (
	"crypto/x509"
	"io"
	"math"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
)

// Review finding: a size limit of the largest int64 ("no limit") makes the
// first Read of the body panic. limitedBody.Read computes l.remaining+1,
// which overflows to a negative number, and slices the buffer with it.
// The integrity package has the same idiom and handles it
// (TestLargestLimits).
func TestReviewLargestResponseLimitDoesNotPanic(t *testing.T) {
	body := &limitedBody{body: io.NopCloser(strings.NewReader("abc")), remaining: math.MaxInt64, max: math.MaxInt64}
	var got []byte
	var err error
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("Read panicked with MaxResponseBytes = math.MaxInt64: %v", r)
			}
		}()
		got, err = io.ReadAll(body)
	}()
	if err != nil || string(got) != "abc" {
		t.Fatalf("body %q, err %v", got, err)
	}
}

// The same finding through the client, as a caller meets it.
func TestReviewLargestResponseLimitThroughTheClient(t *testing.T) {
	srv := newTLSServer(t, nil)
	client := newClient(Options{MaxResponseBytes: math.MaxInt64, Timeout: 5 * time.Second}, hooksFor(srv))
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("reading the body panicked with MaxResponseBytes = math.MaxInt64: %v", r)
		}
	}()
	got, err := io.ReadAll(resp.Body)
	if err != nil || string(got) != "ok" {
		t.Fatalf("body %q, err %v", got, err)
	}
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

// Review finding: CodeTLS is documented as "a server that offers no TLS 1.3",
// and finding N5 says such a server is refused as tls_failed. That holds
// only against a server that understands supported_versions and answers
// with an alert (a Go server with MaxVersion TLS 1.2, as in
// TestTLSFailures). A real TLS 1.2 server answers with a TLS 1.2
// ServerHello; crypto/tls then returns a plain error ("tls: server selected
// unsupported protocol version 303"), not a net.OpError, and Code reports
// fetch_failed.
func TestReviewTLS12ServerHelloHasTheTLSCode(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(5 * time.Second))
				// The ClientHello, or its first part; the content is not needed.
				if _, err := conn.Read(make([]byte, 4096)); err != nil {
					return
				}
				conn.Write(tls12ServerHello())
				io.Copy(io.Discard, conn) // until the client gives up
			}()
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		wg.Wait()
	})
	addr := netip.MustParseAddrPort(ln.Addr().String())
	h := hooks{allow: func(ap netip.AddrPort) bool { return ap == addr }, rootCAs: x509.NewCertPool()}
	_, err = get(t, newClient(Options{Timeout: 5 * time.Second}, h), "https://"+addr.String()+"/")
	if err == nil {
		t.Fatal("a TLS 1.2 server was accepted")
	}
	if got := Code(err); got != CodeTLS {
		t.Fatalf("TLS 1.2 ServerHello: error = %v (code %q), want code %q", err, got, CodeTLS)
	}
}
