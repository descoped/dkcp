package netguard

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"testing"
	"time"
)

// Rule: a fetch that was given up leaves nothing running: "No goroutine
// outlives the call" (package federation). net/http detaches a dial from the
// context of its request, so without dialTLS a TLS handshake would go on
// after the request was cancelled (R15 of
// docs/findings-inbox/federation-review.md).
func TestReviewCancelledFetchClosesItsConnection(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	started, closed := make(chan struct{}), make(chan struct{})
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		// The client's first message arrives and is never answered.
		buf := make([]byte, 64<<10)
		conn.Read(buf)
		close(started)
		for err == nil {
			_, err = conn.Read(buf)
		}
		close(closed)
	}()
	own := netip.MustParseAddrPort(listener.Addr().String())
	client := newClient(Options{Timeout: 5 * time.Second}, hooks{allow: func(ap netip.AddrPort) bool { return ap == own }})
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		<-started
		cancel()
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+own.String()+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp, err := client.Do(req); err == nil {
		resp.Body.Close()
		t.Fatal("the request succeeded")
	}
	returned := time.Now()
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Error("the request was cancelled and has returned; its connection is still open 2 seconds later")
		<-closed
		t.Logf("the connection was closed after %v", time.Since(returned).Round(time.Second))
	}
}

// Rule: no content coding is asked for, so the bytes counted and hashed are
// the bytes served.
func TestReviewNoContentCodingIsAskedFor(t *testing.T) {
	asked := make(chan string, 1)
	ts := newTLSServer(t, func(_ http.ResponseWriter, r *http.Request) { asked <- r.Header.Get("Accept-Encoding") })
	client := newClient(Options{}, hooksFor(ts))
	defer client.CloseIdleConnections()
	if _, err := get(t, client, ts.URL); err != nil {
		t.Fatal(err)
	}
	if got := <-asked; got != "" {
		t.Errorf("Accept-Encoding: %q", got)
	}
}

// Rule: a redirect to a URL with user information is refused with a code of
// its own, because the client would send it as an Authorization header; and
// a redirected request names no referrer.
func TestReviewRedirectCarriesNothingOver(t *testing.T) {
	var target string
	seen := make(chan http.Header, 4)
	ts := newTLSServer(t, func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Header
		switch r.URL.Path {
		case "/plain":
			w.Header().Set("Location", "/end")
			w.WriteHeader(http.StatusFound)
		case "/user":
			w.Header().Set("Location", target)
			w.WriteHeader(http.StatusFound)
		}
	})
	target = "https://name:word@" + ts.addr.String() + "/end"
	client := newClient(Options{}, hooksFor(ts))
	defer client.CloseIdleConnections()

	if _, err := get(t, client, ts.URL+"/plain?key=secret"); err != nil {
		t.Fatal(err)
	}
	<-seen
	if got := (<-seen).Get("Referer"); got != "" {
		t.Errorf("Referer: %q", got)
	}
	if _, err := get(t, client, ts.URL+"/user"); Code(err) != CodeRedirectUserInformation {
		t.Errorf("a redirect to a URL with user information: %v, want %s", err, CodeRedirectUserInformation)
	}
	<-seen
	if len(seen) != 0 {
		t.Error("the target of the refused redirect was asked")
	}
}
