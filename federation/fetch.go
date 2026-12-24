package federation

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/descoped/dkcp/federation/netguard"
)

// UserAgent is the User-Agent header of every request. It is fixed and
// generic: it names the protocol and nothing about the machine, the user or
// the project the request is made for.
const UserAgent = "kcp-client"

// Request is one fetch.
type Request struct {
	// URL is an https URL in the form Identity returns.
	URL string
	// MaxBytes is the largest body accepted.
	MaxBytes int64
}

// Response is a fetched body.
type Response struct {
	// Body is the body as served, complete and at most Request.MaxBytes
	// long. A signature covers exactly these bytes.
	Body []byte
	// URL is the URL the body came from: the request URL, or the last URL
	// of a chain of redirects.
	URL string
	// ContentType is the Content-Type header as served. It is recorded and
	// never judged: the specification names no media type for a manifest.
	ContentType string
}

// Fetcher fetches the bytes at an https URL. It is the seam between the
// walk and the network.
//
// An implementation must stop when ctx is done, must return the whole body
// or an error and never a part of it, and must be safe for concurrent use.
// An error should be a *FetchError, which says which State the source ends
// in; any other error is StateFetchFailed.
//
// A response returned when ctx is already done is not used: the walk checks
// the context after Fetch returns, so a body that is complete after its
// deadline is StateTimedOut, and one that arrives as the session is
// cancelled is StateCancelled. An implementation should check too, as
// HTTPFetcher does.
//
// "The whole body" is what HTTP can tell. A body shorter than its
// Content-Length, and a chunked body without its last chunk, are errors
// (StateFetchFailed, CauseBodyIncomplete). A server that sends no
// Content-Length and ends a short body cleanly has sent a complete response
// as far as the protocol goes, and a Fetcher cannot tell it from the body
// that was meant. A signature over the bytes, or a pinned digest, is what
// detects it; Source.Digest and Source.Signature are returned for that.
//
// The implementation for production is HTTPFetcher. Anything else that
// opens a network connection gives up the guard of package netguard.
type Fetcher interface {
	Fetch(ctx context.Context, req Request) (*Response, error)
}

// FetchError is a fetch that did not return a body.
type FetchError struct {
	// State is the state the source ends in: one of the fetch states, such
	// as StateRefusedAddress, StateTimedOut or StateNotFound.
	State State
	// Cause is the code from the layer below when there is one: a code of
	// package netguard such as "address_loopback", or "http_503".
	Cause string
	// Status is the HTTP status when the server answered, and 0 otherwise.
	Status int
	// Err is the underlying error, when there is one.
	Err error
}

// Error implements the error interface.
func (e *FetchError) Error() string {
	msg := string(e.State)
	if e.Cause != "" {
		msg += " (" + e.Cause + ")"
	}
	if e.Err != nil {
		msg += ": " + e.Err.Error()
	}
	return msg
}

// Unwrap returns the underlying error.
func (e *FetchError) Unwrap() error { return e.Err }

// Causes of a FetchError that no lower layer has a code for.
const (
	// CauseContentCoding: the response body has a content coding that was not
	// requested, such as gzip, so the bytes are not those of the manifest.
	CauseContentCoding = "content_coding"
	// CauseBodyIncomplete: the connection closed before the response body was
	// complete.
	CauseBodyIncomplete = "body_incomplete"
	// CauseContextCanceled: the source has StateCancelled, because the context
	// was cancelled.
	CauseContextCanceled = "context_canceled"
	// CauseContextDeadline: the source has StateCancelled, because the deadline
	// of the context passed.
	CauseContextDeadline = "context_deadline_exceeded"
	// CauseTimeout: the fetch passed the per-fetch timeout. It has the
	// text of the timeout code of package netguard.
	CauseTimeout = netguard.CodeTimeout
	// CauseNoClient: the HTTPFetcher was not created by NewHTTPFetcher and has
	// no client. No request was made.
	CauseNoClient = "fetcher_without_client"
	// CauseFinalURL: a Fetcher returned a final URL that does not use HTTPS.
	CauseFinalURL = "final_url_invalid"
)

// FetchOptions sets the limits of an HTTPFetcher. The zero value gives the
// defaults.
type FetchOptions struct {
	// MaxBytes is the largest body the client accepts whatever a request
	// asks for. Zero means DefaultMaxBytes.
	MaxBytes int64
	// Timeout bounds one fetch: connecting, every redirect and reading the
	// body to its last byte. A body that is complete after it is not
	// returned. Zero means DefaultFetchTimeout.
	Timeout time.Duration
	// MaxRedirects is the number of redirects followed. Zero means
	// netguard.DefaultMaxRedirects; a negative value refuses every
	// redirect.
	MaxRedirects int
}

// HTTPFetcher is the Fetcher for production. Every request goes through
// the client of package netguard: the address is checked when the
// connection is made, on every redirect hop; only https is requested, with
// TLS 1.3; no proxy is used; and the size and time of a fetch are bounded.
// The time is that of the context or FetchOptions.Timeout, whichever ends
// first, and it is checked once more when the body has been read: a body
// that is complete after its time is StateTimedOut, or StateCancelled when
// the context was cancelled, and is not returned.
//
// It sends a GET with the fixed UserAgent and no other header of its own:
// no credentials, no cookies, no referrer after a redirect, no conditional
// request. A redirect to a URL with user information is refused. It keeps no
// cache.
//
// The zero HTTPFetcher has no client and refuses every request
// (CauseNoClient).
type HTTPFetcher struct {
	client *http.Client
	// timeout bounds one fetch. Fetch puts it in the context of the
	// request, so that there is one place to ask whether the time of a
	// fetch has passed.
	timeout time.Duration
}

// NewHTTPFetcher returns an HTTPFetcher. Call Close when it is no longer
// needed.
func NewHTTPFetcher(o FetchOptions) *HTTPFetcher {
	return fetcherWith(o, netguard.NewClient)
}

// fetcherWith is NewHTTPFetcher with the function that makes the client. The
// tests give one that lets the client reach their own servers on the
// loopback interface; everything else is what production uses.
func fetcherWith(o FetchOptions, newClient func(netguard.Options) *http.Client) *HTTPFetcher {
	if o.MaxBytes <= 0 {
		o.MaxBytes = DefaultMaxBytes
	}
	if o.Timeout <= 0 {
		o.Timeout = DefaultFetchTimeout
	}
	client := newClient(netguard.Options{
		MaxRedirects:     o.MaxRedirects,
		MaxResponseBytes: o.MaxBytes,
		Timeout:          o.Timeout,
	})
	return newHTTPFetcher(client, o.MaxRedirects)
}

// newHTTPFetcher wraps a client.
//
// The redirect rules are applied here as well as in the client, so that
// they do not depend on which client is wrapped: every hop is https, there
// are at most maxRedirects of them, none has user information in its URL,
// and no request names the URL it was redirected from.
func newHTTPFetcher(client *http.Client, maxRedirects int) *HTTPFetcher {
	switch {
	case maxRedirects == 0:
		maxRedirects = netguard.DefaultMaxRedirects
	case maxRedirects < 0:
		maxRedirects = 0
	}
	guarded := *client
	inner := client.CheckRedirect
	guarded.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL == nil || req.URL.Scheme != "https" {
			return &netguard.Error{Code: netguard.CodeSchemeNotHTTPS, Detail: "redirect to a URL that does not use https"}
		}
		if len(via) > maxRedirects {
			return &netguard.Error{Code: netguard.CodeTooManyRedirects, Detail: fmt.Sprintf("more than %d redirects", maxRedirects)}
		}
		if req.URL.User != nil {
			return &netguard.Error{Code: netguard.CodeRedirectUserInformation, Detail: "redirect to a URL with user information"}
		}
		req.Header.Del("Referer")
		if inner != nil {
			return inner(req, via)
		}
		return nil
	}
	// No cookie is kept between requests, whatever the wrapped client does.
	guarded.Jar = nil
	// The time of a fetch has one timer, that of the context (Fetch). A
	// second one in the client can fire first; the request then ends while
	// the context says that there is time left.
	guarded.Timeout = 0
	return &HTTPFetcher{client: &guarded, timeout: client.Timeout}
}

// Close closes the idle connections of the fetcher.
func (f *HTTPFetcher) Close() {
	if f != nil && f.client != nil {
		f.client.CloseIdleConnections()
	}
}

// Fetch implements Fetcher.
func (f *HTTPFetcher) Fetch(ctx context.Context, req Request) (*Response, error) {
	if f == nil || f.client == nil {
		return nil, &FetchError{State: StateFetchFailed, Cause: CauseNoClient, Err: errors.New("the fetcher was not created by NewHTTPFetcher")}
	}
	identity, state, detail := Identity(req.URL)
	if state != "" {
		return nil, &FetchError{State: state, Err: errors.New(detail)}
	}
	max := req.MaxBytes
	if max <= 0 {
		max = DefaultMaxBytes
	}
	// The timeout of the fetcher goes into the context, and the context is
	// asked again when the body is complete (below). It is the only timer:
	// a timeout of the client turns a read that fails into a timeout, but a
	// read that ends cleanly has not failed.
	if f.timeout > 0 {
		var stop context.CancelFunc
		ctx, stop = context.WithTimeout(ctx, f.timeout)
		defer stop()
	}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodGet, identity, nil)
	if err != nil {
		return nil, &FetchError{State: StateURLInvalid, Err: err}
	}
	hreq.Header.Set("User-Agent", UserAgent)
	resp, err := f.client.Do(hreq)
	if err != nil {
		return nil, classify(err)
	}
	defer resp.Body.Close()

	switch status := resp.StatusCode; {
	case status == http.StatusOK:
	case status == http.StatusNotFound || status == http.StatusGone:
		return nil, &FetchError{State: StateNotFound, Cause: fmt.Sprintf("http_%d", status), Status: status}
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return nil, &FetchError{State: StateUnauthorized, Cause: fmt.Sprintf("http_%d", status), Status: status}
	default:
		return nil, &FetchError{State: StateFetchFailed, Cause: fmt.Sprintf("http_%d", status), Status: status}
	}
	// The request asks for no content coding. A body that carries one
	// anyway is not the bytes a digest or a signature covers. The header is
	// a list and can come in several lines (RFC 9110, section 5.3).
	if coding := strings.Join(resp.Header.Values("Content-Encoding"), ","); coding != "" && !strings.EqualFold(coding, "identity") {
		return nil, &FetchError{State: StateFetchFailed, Cause: CauseContentCoding, Status: resp.StatusCode}
	}
	if resp.ContentLength > max {
		return nil, &FetchError{State: StateTooLarge, Cause: netguard.CodeResponseTooLarge, Status: resp.StatusCode}
	}
	body, whole, err := readUpTo(resp.Body, max)
	if err != nil {
		return nil, classify(err)
	}
	if !whole {
		return nil, &FetchError{State: StateTooLarge, Cause: netguard.CodeResponseTooLarge, Status: resp.StatusCode}
	}
	// A read that ends without an error is not proof that the body came in
	// time. When a request is cancelled the client tells the server that it
	// is closing before it closes the socket, and a server that ends its
	// body at that moment can get a clean end to the reader first. The
	// context decides, after the last byte: a body that is complete when
	// its time has passed was not fetched.
	if err := ctx.Err(); err != nil {
		return nil, classify(err)
	}
	final := identity
	if resp.Request != nil && resp.Request.URL != nil {
		final = resp.Request.URL.String()
	}
	// The header is the server's text. It is kept short, like every other
	// value a result repeats.
	contentType := resp.Header.Get("Content-Type")
	if len(contentType) > maxContentType {
		contentType = contentType[:maxContentType]
	}
	return &Response{Body: body, URL: final, ContentType: contentType}, nil
}

// readUpTo reads r to its end when it holds at most max bytes. whole is
// false when there is more: data is then a part and must not be used.
func readUpTo(r io.Reader, max int64) (data []byte, whole bool, err error) {
	// One byte more than the limit tells an input of exactly the limit from
	// a longer one. Nothing is longer than the largest limit, and one more
	// than that is a negative number, for which nothing would be read.
	bound := max
	if bound < math.MaxInt64 {
		bound++
	}
	data, err = io.ReadAll(io.LimitReader(r, bound))
	return data, int64(len(data)) <= max, err
}

// maxContentType is the number of bytes kept of a Content-Type header.
const maxContentType = 255

// classify turns an error of the client into a FetchError. The code is the
// one package netguard gives the error.
func classify(err error) *FetchError {
	if errors.Is(err, context.Canceled) {
		return &FetchError{State: StateCancelled, Cause: CauseContextCanceled, Err: err}
	}
	code := netguard.Code(err)
	e := &FetchError{State: StateFetchFailed, Cause: code, Err: err}
	switch {
	case strings.HasPrefix(code, "address_"):
		e.State = StateRefusedAddress
	case code == netguard.CodeSchemeNotHTTPS:
		e.State = StateRefusedScheme
	case code == netguard.CodeTooManyRedirects, code == netguard.CodeRedirectUserInformation:
		e.State = StateRefusedRedirects
	case code == netguard.CodeResponseTooLarge:
		e.State = StateTooLarge
	case code == netguard.CodeTimeout:
		e.State = StateTimedOut
	case code == netguard.CodeTLS:
		e.State = StateRefusedTLS
	case errors.Is(err, io.ErrUnexpectedEOF):
		e.Cause = CauseBodyIncomplete
	}
	return e
}
