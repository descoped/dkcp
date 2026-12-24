package netguard

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"

	"github.com/descoped/dkcp/federation/internal/testclient"
)

// Codes of the refusals of the client, beside the Reason codes of a refused
// address.
const (
	// CodeSchemeNotHTTPS: the URL, or a redirect target, does not use HTTPS.
	CodeSchemeNotHTTPS = "scheme_not_https"
	// CodeTooManyRedirects: the number of redirects exceeds Options.MaxRedirects
	// (default 5).
	CodeTooManyRedirects = "too_many_redirects"
	// CodeRedirectUserInformation: the URL of a redirect target contains a user
	// name or a password. The client would send them to the target as an
	// Authorization header, and it sends no credentials.
	CodeRedirectUserInformation = "redirect_user_information"
	// CodeResponseTooLarge: the response body exceeds Options.MaxResponseBytes
	// (default 1 MiB).
	CodeResponseTooLarge = "response_too_large"
	// CodeTimeout: the exchange exceeded Options.Timeout. A timeout of the TLS
	// handshake has this code too, not tls_failed.
	CodeTimeout = "fetch_timeout"
	// CodeTLS: the TLS handshake failed for a reason other than a timeout: a
	// certificate that does not verify, a certificate for another name, a server
	// without TLS 1.3 or without TLS, or a connection that closed during the
	// handshake.
	CodeTLS = "tls_failed"
	// CodeFailed: the exchange failed for any other reason, such as a DNS
	// failure or a connection reset.
	CodeFailed = "fetch_failed"
)

// The defaults of Options.
const (
	// DefaultMaxRedirects is the number of redirects followed. The number is
	// dkcp's: the specification sets no limit on redirects (finding FD12).
	DefaultMaxRedirects = 5
	// DefaultMaxResponseBytes is the largest response body accepted, 1 MiB,
	// the size SPEC §3.6 and §14.3 recommend.
	DefaultMaxResponseBytes int64 = 1 << 20
	// DefaultTimeout bounds one fetch: connecting, every redirect and
	// reading the body. It is the time SPEC §3.6 and §14.3 recommend.
	DefaultTimeout = 10 * time.Second
)

// maxHeaderBytes bounds the response headers. A manifest server has no
// reason to send more.
//
// Headers over the limit are refused with CodeFailed, not
// CodeResponseTooLarge: net/http reports them with an error made by
// fmt.Errorf, which has no type and no sentinel value to match, and a match
// on its message would break without notice when the message changes.
const maxHeaderBytes = 64 << 10

// Idle connections kept for reuse: one per host, because a fetcher asks a
// host for one manifest at a time, and few in total.
const (
	maxIdleConnsPerHost = 1
	maxIdleConns        = 8
)

// Options sets the limits of a client. The zero value gives the defaults.
type Options struct {
	// MaxRedirects is the number of redirects followed before the fetch is
	// refused. Zero means DefaultMaxRedirects; a negative value refuses
	// every redirect.
	MaxRedirects int
	// MaxResponseBytes is the largest response body accepted. Zero or a
	// negative value means DefaultMaxResponseBytes.
	MaxResponseBytes int64
	// Timeout bounds the whole fetch: connecting, every redirect and
	// reading the body. Zero or a negative value means DefaultTimeout.
	Timeout time.Duration
}

func (o Options) withDefaults() Options {
	if o.MaxRedirects == 0 {
		o.MaxRedirects = DefaultMaxRedirects
	}
	if o.MaxRedirects < 0 {
		o.MaxRedirects = 0
	}
	if o.MaxResponseBytes <= 0 {
		o.MaxResponseBytes = DefaultMaxResponseBytes
	}
	if o.Timeout <= 0 {
		o.Timeout = DefaultTimeout
	}
	return o
}

// Control is a Control function for a net.Dialer. The dialer calls it with
// the address of each connection it is about to make, after name resolution,
// and Control refuses the connection unless Classify allows the address.
//
// Because the address checked is the address connected to, a name whose DNS
// answer changes between a check and the connection (DNS rebinding) cannot
// pass. The error is an *Error whose Code is the Reason.
func Control(network, address string, _ syscall.RawConn) error {
	return control(nil)(network, address, nil)
}

// control builds the Control function. allow is the test hook: an address
// it accepts skips Classify. It is nil outside tests.
func control(allow func(netip.AddrPort) bool) func(string, string, syscall.RawConn) error {
	return func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			// Not an IP address and port: a Unix socket path, or a name.
			return &Error{Code: ReasonInvalid, Detail: fmt.Sprintf("%q is not an IP address and port", address)}
		}
		return checkAddr(ap, allow)
	}
}

func checkAddr(ap netip.AddrPort, allow func(netip.AddrPort) bool) error {
	if allow != nil && allow(ap) {
		return nil
	}
	if v := Classify(ap.Addr()); !v.Allowed {
		return &Error{Code: v.Reason, Addr: ap.Addr(), Detail: describe(v)}
	}
	return nil
}

// hooks are the seams of the tests. The exported API always passes the zero
// value, so no caller can switch the guard off.
type hooks struct {
	// allow lets the tests reach their own listener on the loopback
	// interface.
	allow func(netip.AddrPort) bool
	// rootCAs makes the client trust the certificate of a test server.
	rootCAs *x509.CertPool
	// resolver replaces name resolution, for the DNS rebinding test.
	resolver *net.Resolver
	// wrap stands between the client and each network connection.
	wrap func(net.Conn) net.Conn
}

// The tests of package federation reach the hooks through an internal
// package that no code outside the federation directory can import.
func init() {
	testclient.New = func(l testclient.Limits, h testclient.Hooks) *http.Client {
		return newClient(Options(l), hooks{allow: h.Allow, rootCAs: h.RootCAs, wrap: h.Wrap})
	}
}

// NewClient returns an HTTP client for fetching remote manifests:
//
//   - every connection goes through Control, on every redirect hop, before
//     a byte of TLS is sent;
//   - only https URLs are requested, also after a redirect, and the server
//     must offer TLS 1.3;
//   - at most Options.MaxRedirects redirects are followed, none of them to a
//     URL with user information, and a redirected request names no referrer;
//   - a body larger than Options.MaxResponseBytes is refused, when the
//     server announces it and otherwise while it is read;
//   - the whole fetch is bounded by Options.Timeout;
//   - no proxy is used, because the guard would then check the address of
//     the proxy and not that of the server;
//   - an idle connection is closed after Options.Timeout, and at most one is
//     kept per host, so a client that lives long does not hold connections
//     open. CloseIdleConnections closes them at once.
//
// A refusal is an *Error somewhere in the chain of the returned error; Code
// extracts its code.
func NewClient(o Options) *http.Client {
	return newClient(o, hooks{})
}

func newClient(o Options, h hooks) *http.Client {
	o = o.withDefaults()
	dialer := &net.Dialer{
		Timeout:  o.Timeout,
		Control:  control(h.allow),
		Resolver: h.resolver,
	}
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		// A URL with an IP address needs no name resolution, so it can be
		// refused before a socket exists. That gives the same code on a
		// machine without IPv6, where creating the socket would fail first.
		// Control remains the check for every connection.
		if ap, err := netip.ParseAddrPort(address); err == nil {
			if err := checkAddr(ap, h.allow); err != nil {
				return nil, &net.OpError{Op: "dial", Net: network, Err: err}
			}
		}
		conn, err := dialer.DialContext(ctx, network, address)
		if err != nil || h.wrap == nil {
			return conn, err
		}
		return h.wrap(conn), nil
	}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: h.rootCAs}
	transport := &http.Transport{
		Proxy: nil,
		// Every request is https (guardedTransport refuses the rest), so
		// every connection is made by DialTLSContext. DialContext is set
		// all the same: a connection the transport made by itself would not
		// pass the guard.
		DialContext: dial,
		DialTLSContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return dialTLS(ctx, dial, tlsConfig, o.Timeout, network, address)
		},
		ResponseHeaderTimeout:  o.Timeout,
		IdleConnTimeout:        o.Timeout,
		MaxIdleConns:           maxIdleConns,
		MaxIdleConnsPerHost:    maxIdleConnsPerHost,
		MaxResponseHeaderBytes: maxHeaderBytes,
		// A hash and a signature cover the bytes as served, and the size
		// limit should count those bytes, so nothing is decompressed.
		DisableCompression: true,
	}
	return &http.Client{
		Transport: &guardedTransport{base: transport, maxBytes: o.MaxResponseBytes},
		Timeout:   o.Timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > o.MaxRedirects {
				return &Error{Code: CodeTooManyRedirects, Detail: fmt.Sprintf("more than %d redirects", o.MaxRedirects)}
			}
			if err := requireHTTPS(req); err != nil {
				return err
			}
			if req.URL.User != nil {
				return &Error{Code: CodeRedirectUserInformation, Detail: "redirect to a URL with user information"}
			}
			// net/http names the URL that redirected, its query included,
			// to the next host.
			req.Header.Del("Referer")
			return nil
		},
	}
}

// dialTLS connects through dial, which checks the address, and then does
// the TLS handshake itself, within timeout.
//
// It stops when the request it was started for is cancelled. net/http
// detaches the context of a dial from that of its request, so that a later
// request can use the connection, and a connection would stay open until the
// timeout after its fetch was given up. RoundTrip leaves the context of the
// request among the values, which net/http keeps.
//
// The handshake is done here and not by net/http so that its failure gets a
// code. crypto/tls reports a failure in several forms: a typed error for a
// certificate, a net.OpError for an alert, and a plain error for much that
// the client finds wrong itself, such as a server that answers with TLS 1.2
// ("tls: server selected unsupported protocol version 303"). Seen from
// here, every error of the handshake that is not about time is a failed
// handshake, whatever its form.
func dialTLS(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), base *tls.Config, timeout time.Duration, network, address string) (net.Conn, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	if request, ok := ctx.Value(requestKey{}).(context.Context); ok {
		defer context.AfterFunc(request, stop)()
	}
	conn, err := dial(ctx, network, address)
	if err != nil {
		return nil, err
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		conn.Close()
		return nil, err
	}
	config := base.Clone()
	config.ServerName = host
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	tlsConn := tls.Client(conn, config)
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		conn.Close()
		if isTimeout(err) || errors.Is(err, context.Canceled) {
			// Not a verdict on the server's TLS: the time ran out, or the
			// caller gave up.
			return nil, err
		}
		return nil, &Error{Code: CodeTLS, Detail: "handshake with " + host, Err: err}
	}
	return tlsConn, nil
}

// isTimeout reports whether err is, or wraps, a timeout.
func isTimeout(err error) bool {
	var timeout interface{ Timeout() bool }
	return errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &timeout) && timeout.Timeout())
}

func requireHTTPS(req *http.Request) error {
	if req.URL == nil || req.URL.Scheme != "https" {
		scheme := ""
		if req.URL != nil {
			scheme = req.URL.Scheme
		}
		return &Error{Code: CodeSchemeNotHTTPS, Detail: fmt.Sprintf("scheme %q", scheme)}
	}
	return nil
}

// guardedTransport refuses requests that are not https and bounds the
// response body. It sees every request the client sends, the redirects too.
type guardedTransport struct {
	base     http.RoundTripper
	maxBytes int64
}

// requestKey is the key under which the context of a request holds that
// context as a value; see dialTLS.
type requestKey struct{}

// RoundTrip implements http.RoundTripper.
func (g *guardedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := requireHTTPS(req); err != nil {
		return nil, err
	}
	ctx := req.Context()
	resp, err := g.base.RoundTrip(req.WithContext(context.WithValue(ctx, requestKey{}, ctx)))
	if err != nil {
		return nil, err
	}
	resp.Request = req
	if resp.ContentLength > g.maxBytes {
		resp.Body.Close()
		return nil, tooLarge(g.maxBytes)
	}
	resp.Body = &limitedBody{body: resp.Body, remaining: g.maxBytes, max: g.maxBytes}
	return resp, nil
}

// CloseIdleConnections lets http.Client.CloseIdleConnections reach the
// transport.
func (g *guardedTransport) CloseIdleConnections() {
	if c, ok := g.base.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}

func tooLarge(max int64) *Error {
	return &Error{Code: CodeResponseTooLarge, Detail: fmt.Sprintf("the body exceeds the limit of %d bytes", max)}
}

// limitedBody fails the read that would pass the limit. io.LimitReader would
// end the body there without an error, and a cut manifest would look whole.
type limitedBody struct {
	body      io.ReadCloser
	remaining int64
	max       int64
	err       error
}

func (l *limitedBody) Read(p []byte) (int, error) {
	if l.err != nil {
		return 0, l.err
	}
	if len(p) == 0 {
		return 0, nil
	}
	// Ask for one byte more than is left, to tell a body of exactly the
	// limit from a longer one. Written so that a limit of the largest int64
	// does not overflow: remaining+1 is computed only when it is smaller
	// than len(p).
	if int64(len(p))-1 > l.remaining {
		p = p[:l.remaining+1]
	}
	n, err := l.body.Read(p)
	if int64(n) > l.remaining {
		n = int(l.remaining)
		l.remaining = 0
		l.err = tooLarge(l.max)
		return n, l.err
	}
	l.remaining -= int64(n)
	return n, err
}

func (l *limitedBody) Close() error { return l.body.Close() }

// Code returns the stable code of an error from the client: the Code of the
// *Error in its chain, CodeTimeout for a timeout, CodeTLS for a TLS failure
// after the handshake and CodeFailed for any other error. It returns ""
// only for nil.
func Code(err error) string {
	if err == nil {
		return ""
	}
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	if isTimeout(err) {
		return CodeTimeout
	}
	// A failed handshake is an *Error from dialTLS. What follows is for a
	// TLS failure on a connection that is already in use, and for an error
	// a caller got from crypto/tls by another way.
	var certificate *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	if errors.As(err, &certificate) || errors.As(err, &record) {
		return CodeTLS
	}
	// crypto/tls reports an alert, sent or received, as a net.OpError with
	// one of these two operations.
	var op *net.OpError
	if errors.As(err, &op) && (op.Op == "remote error" || op.Op == "local error") {
		return CodeTLS
	}
	return CodeFailed
}
