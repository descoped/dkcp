package federation

import (
	"errors"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/descoped/dkcp/federation/internal/testclient"
	"github.com/descoped/dkcp/federation/netguard"
)

// The tests of this file catch the planted defects that no other test found
// (docs/findings-inbox/federation-review.md, section 3).

// Rule: FetchOptions.MaxBytes bounds the client whatever a request asks
// for, and reaches it through NewHTTPFetcher's own code.
func TestReviewFetcherPassesItsSizeLimit(t *testing.T) {
	s := newSite(t, nil, func(_ *testSite, mux *http.ServeMux) {
		serve(mux, "/k.yaml", doc("a"))
		mux.HandleFunc("/streamed", func(w http.ResponseWriter, _ *http.Request) {
			w.(http.Flusher).Flush() // no Content-Length
			w.Write([]byte(doc("a")))
		})
	})
	servers := []*httptest.Server{s.Server}
	size := int64(len(doc("a")))
	for _, path := range []string{"/k.yaml", "/streamed"} {
		small := loopbackFetcherOf(t, FetchOptions{MaxBytes: size - 1}, servers, servers, nil)
		_, err := small.Fetch(t.Context(), Request{URL: s.at(path), MaxBytes: 10 * size})
		var f *FetchError
		if !errors.As(err, &f) || f.State != StateTooLarge {
			t.Errorf("%s, one byte over the limit of the fetcher: %v, want %s", path, err, StateTooLarge)
		}
		exact := loopbackFetcherOf(t, FetchOptions{MaxBytes: size}, servers, servers, nil)
		if _, err := exact.Fetch(t.Context(), Request{URL: s.at(path), MaxBytes: 10 * size}); err != nil {
			t.Errorf("%s, exactly the limit of the fetcher: %v", path, err)
		}
	}
}

// Rule: no cookie is kept or sent, also when the client that is wrapped has
// a cookie jar.
func TestReviewFetcherKeepsNoCookies(t *testing.T) {
	s := newSite(t, nil, func(_ *testSite, mux *http.ServeMux) {
		mux.HandleFunc("/k.yaml", func(w http.ResponseWriter, _ *http.Request) {
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "x", Path: "/"})
			w.Write([]byte(doc("a")))
		})
	})
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	at, err := url.Parse(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	jar.SetCookies(at, []*http.Cookie{{Name: "before", Value: "y"}})
	client := *loopbackFetcher(t, s.Server).client
	client.Jar = jar
	f := newHTTPFetcher(&client, 0)
	for range 2 {
		if _, err := f.Fetch(t.Context(), Request{URL: s.at("/k.yaml")}); err != nil {
			t.Fatal(err)
		}
	}
	if got := headerOf(s, "Cookie"); len(got) != 0 {
		t.Errorf("Cookie: %q", got)
	}
	if got := jar.Cookies(at); len(got) != 1 {
		t.Errorf("the jar holds %v", got)
	}
}

// trip answers a request without a network.
type trip func(*http.Request) *http.Response

func (f trip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

// Rule: the redirect rules hold whichever client is wrapped. The client
// here has none of its own and never opens a connection.
func TestReviewFetcherHoldsTheRedirectRules(t *testing.T) {
	var asked []*http.Request
	to := map[string]string{
		"/five": "/4", "/six": "/5", "/5": "/4", "/4": "/3", "/3": "/2", "/2": "/1", "/1": "/end",
		"/plain": "http://a.example/end", "/user": "https://name:word@a.example/end",
	}
	client := &http.Client{Transport: trip(func(r *http.Request) *http.Response {
		asked = append(asked, r)
		w := httptest.NewRecorder()
		if location := to[r.URL.Path]; location != "" {
			w.Header().Set("Location", location)
			w.WriteHeader(http.StatusFound)
		}
		w.WriteString(doc("a"))
		resp := w.Result()
		resp.Request = r
		return resp
	})}
	for _, c := range []struct {
		path, cause string
		state       State
		requests    int
	}{
		{"/five?key=secret", "", "", 6},
		{"/six", netguard.CodeTooManyRedirects, StateRefusedRedirects, 6},
		{"/plain", netguard.CodeSchemeNotHTTPS, StateRefusedScheme, 1},
		{"/user", netguard.CodeRedirectUserInformation, StateRefusedRedirects, 1},
	} {
		asked = nil
		_, err := newHTTPFetcher(client, 0).Fetch(t.Context(), Request{URL: "https://a.example" + c.path})
		var f *FetchError
		if !errors.As(err, &f) {
			f = &FetchError{}
		}
		if f.State != c.state || f.Cause != c.cause || len(asked) != c.requests {
			t.Errorf("%s: %v after %d requests, want %q (%s) after %d", c.path, err, len(asked), c.state, c.cause, c.requests)
		}
		for _, r := range asked {
			if got := r.Header.Get("Referer"); got != "" {
				t.Errorf("%s: %s carries the referrer %q", c.path, r.URL, got)
			}
		}
	}
}

// grown is a file that had grown between the check of its size and the read.
type grown struct {
	fs.File
	size int64
}

func (g grown) Stat() (fs.FileInfo, error) {
	info, err := g.File.Stat()
	return smaller{info, g.size}, err
}

type smaller struct {
	fs.FileInfo
	size int64
}

func (s smaller) Size() int64 { return s.size }

// Rule: a mirror that grows after its size was checked is still bounded: it
// is refused, never cut.
func TestReviewMirrorThatGrows(t *testing.T) {
	files := fstest.MapFS{"a.yaml": {Data: []byte(doc("a"))}}
	size := int64(len(doc("a")))
	for max, want := range map[int64]State{size - 1: StateTooLarge, size: ""} {
		f, err := files.Open("a.yaml")
		if err != nil {
			t.Fatal(err)
		}
		got := readRegular(grown{f, 1}, max)
		if got.state != want || (want != "" && got.data != nil) || (want == "" && string(got.data) != doc("a")) {
			t.Errorf("limit %d: state %q with %d bytes, want %q", max, got.state, len(got.data), want)
		}
	}
}

// Rule: the hook that lets the tests reach the loopback interface is used by
// tests only. Package netguard offers it; no other file that is not a test
// imports it.
func TestTestClientIsForTests(t *testing.T) {
	const hook = `"github.com/descoped/dkcp/federation/internal/testclient"`
	var importers []string
	files := 0
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		files++
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, i := range file.Imports {
			if i.Path.Value == hook {
				importers = append(importers, filepath.ToSlash(path))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 10 || len(importers) != 1 || importers[0] != "netguard/client.go" {
		t.Errorf("of %d files, %v import the test hook; want netguard/client.go only", files, importers)
	}
	// What production uses is not the hook.
	if testclient.New == nil || NewHTTPFetcher(FetchOptions{}).client == nil {
		t.Error("no client")
	}
	v := newVictim(t)
	client := testclient.New(testclient.Limits{}, testclient.Hooks{})
	defer client.CloseIdleConnections()
	if resp, err := client.Get("https://127.0.0.1:" + v.port() + "/"); err == nil || netguard.Code(err) != netguard.ReasonLoopback {
		t.Errorf("the client without hooks: %v, %v", resp, err)
	}
	v.untouched(t)
}
