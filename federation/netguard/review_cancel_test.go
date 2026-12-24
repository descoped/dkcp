package netguard

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"testing"
	"time"
)

// R15 of docs/findings-inbox/federation-review.md. A fetch that was given up
// leaves nothing running: "No goroutine outlives the call" (package
// federation). net/http detaches a dial from the context of its request, so
// a TLS handshake goes on after the request was cancelled.
func TestReviewCancelledFetchKeepsItsConnection(t *testing.T) {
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
// the bytes served. This test passes; a planted defect showed that no other
// test looks at the header.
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
