package federation

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// lingeringConn is a client connection whose Close waits until the reader
// has been handed whatever the server sent in answer to the close.
//
// It makes one interleaving certain that is otherwise rare. When a request
// is cancelled, the client first tells the server that it is closing (the
// TLS close_notify) and then closes the socket. A server that ends its
// chunked body cleanly when the client goes away answers the first step, and
// its last chunk can reach the client's reader before the second step. The
// reader then sees a body that ended cleanly, with no error, after the
// deadline of the request has passed.
type lingeringConn struct {
	net.Conn
	closing atomic.Bool
	once    sync.Once
	// answered is closed when a Read has returned after Close began.
	answered chan struct{}
}

func linger(conn net.Conn) net.Conn {
	return &lingeringConn{Conn: conn, answered: make(chan struct{})}
}

func (c *lingeringConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if c.closing.Load() {
		c.once.Do(func() { close(c.answered) })
	}
	return n, err
}

func (c *lingeringConn) Close() error {
	if c.closing.CompareAndSwap(false, true) {
		select {
		case <-c.answered:
		case <-time.After(5 * time.Second):
			// No reader, or a server that sent nothing: close anyway.
		}
	}
	return c.Conn.Close()
}

// Rule: a fetch whose deadline has passed when its body is complete is
// timed_out, never resolved. The server here sends the start of a body,
// stalls, and ends the body cleanly the moment the client gives up; the
// connection makes sure the client reads that clean end. As far as HTTP can
// tell the response is complete. It still did not arrive in time.
func TestHTTPCleanEndAfterTheDeadline(t *testing.T) {
	s := newSite(t, nil, func(s *testSite, mux *http.ServeMux) {
		stall := func(w http.ResponseWriter, r *http.Request, start string) {
			io.WriteString(w, start)
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
			case <-s.released:
			}
			// Returning ends the chunked body with its last chunk.
		}
		mux.HandleFunc("/stalls/knowledge.yaml", func(w http.ResponseWriter, r *http.Request) {
			// What has arrived is a manifest by itself.
			stall(w, r, "kcp_version: \"0.34\"\nproject: stalls\n")
		})
		mux.HandleFunc("/silent/knowledge.yaml", func(_ http.ResponseWriter, r *http.Request) {
			// Nothing is sent until the client gives up; then the
			// server answers 200 with an empty body.
			select {
			case <-r.Context().Done():
			case <-s.released:
			}
		})
		serve(mux, "/signed/knowledge.yaml", doc("signed"))
		mux.HandleFunc("/signed/knowledge.yaml.sig", func(w http.ResponseWriter, r *http.Request) {
			stall(w, r, `{"key_id":"k"}`)
		})
	})
	servers := []*httptest.Server{s.Server}
	f := loopbackFetcherWith(t, servers, servers, 0, linger)
	shortTimeouts(t, func(timeout time.Duration) bool {
		res := resolve(t, doc("hub", s.link("stalls", "/stalls/knowledge.yaml"), s.link("silent", "/silent/knowledge.yaml"),
			s.link("signed", "/signed/knowledge.yaml")),
			Options{Fetcher: f, Limits: Limits{FetchTimeout: timeout}})

		stalls := only(t, res, "stalls")
		if stalls.State != StateTimedOut || stalls.Manifest != nil || stalls.Units() != nil {
			t.Errorf("stalls: %s (%s) %s", stalls.State, stalls.Cause, stalls.Detail)
		}
		// A whole response that comes after the deadline is as late as
		// the end of one.
		if silent := only(t, res, "silent"); silent.State != StateTimedOut || silent.Manifest != nil {
			t.Errorf("silent: %s (%s) %s", silent.State, silent.Cause, silent.Detail)
		}
		// The same for a signature envelope: what arrived parses as JSON,
		// and it is not handed over as the envelope.
		signed := only(t, res, "signed")
		if signed.State != StateResolvedURL {
			return false
		}
		if signed.SignatureState != SignatureUnavailable || signed.Signature != nil || signed.SignatureCause != string(StateTimedOut) {
			t.Errorf("signed: signature %s (%s), %d bytes", signed.SignatureState, signed.SignatureCause, len(signed.Signature))
		}
		return true
	})

	// The fetcher holds the rule by itself, for a caller that is not the
	// walk: with a deadline in the context,
	const short = 100 * time.Millisecond
	var fe *FetchError
	ctx, stop := context.WithTimeout(t.Context(), short)
	defer stop()
	resp, err := f.Fetch(ctx, Request{URL: s.at("/stalls/knowledge.yaml")})
	if resp != nil || !errors.As(err, &fe) || fe.State != StateTimedOut {
		t.Errorf("Fetch after its deadline: %v, %v", resp, err)
	}
	// with its own timeout and none from the caller,
	own := loopbackFetcherWith(t, servers, servers, short, linger)
	resp, err = own.Fetch(t.Context(), Request{URL: s.at("/stalls/knowledge.yaml")})
	if resp != nil || !errors.As(err, &fe) || fe.State != StateTimedOut {
		t.Errorf("Fetch after the timeout of the fetcher: %v, %v", resp, err)
	}
	// also when the timer of the fetch is late. No other timer may end the
	// request: when the client had one of its own and it came first, the
	// clean end of the body was read while the context had not ended yet.
	own.timeout += 2 * short
	resp, err = own.Fetch(t.Context(), Request{URL: s.at("/stalls/knowledge.yaml")})
	if resp != nil || !errors.As(err, &fe) || fe.State != StateTimedOut {
		t.Errorf("Fetch with a late timer: %v, %v", resp, err)
	}
	// and for a caller that cancels, who gets cancelled and not a body.
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(short, cancel)
	resp, err = f.Fetch(ctx, Request{URL: s.at("/stalls/knowledge.yaml")})
	if resp != nil || !errors.As(err, &fe) || fe.State != StateCancelled {
		t.Errorf("Fetch after a cancel: %v, %v", resp, err)
	}
}
