package federation

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// answer is what the fake fetcher returns for one URL.
type answer struct {
	// status is the HTTP status; 0 means 200.
	status int
	body   string
	// redirect names the URL the request ends at.
	redirect string
	// err is returned as is.
	err error
	// final overrides the final URL of the response.
	final string
	// hold makes the fetch wait until the context is done.
	hold bool
	// late makes the fetch wait until the context is done and then return
	// its body with no error: a response that is complete after its time.
	late bool
}

// fake is a Fetcher that answers from a table and opens no connection. It
// records every URL it is asked for.
type fake struct {
	mu       sync.Mutex
	remote   map[string]answer
	requests []string
	// running and peak count the fetches in progress.
	running, peak int
	// gate, when set, is called at the start of each fetch and may block.
	gate func(ctx context.Context, url string)
}

func newFake(remote map[string]answer) *fake {
	if remote == nil {
		remote = map[string]answer{}
	}
	return &fake{remote: remote}
}

// serve adds a manifest at site(name).
func (f *fake) serve(name, body string) *fake {
	f.remote[site(name)] = answer{body: body}
	return f
}

func (f *fake) Fetch(ctx context.Context, req Request) (*Response, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req.URL)
	f.running++
	if f.running > f.peak {
		f.peak = f.running
	}
	gate := f.gate
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.running--
		f.mu.Unlock()
	}()
	if gate != nil {
		gate(ctx, req.URL)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	url := req.URL
	a, ok := f.lookup(url)
	for hops := 0; ok && a.redirect != ""; hops++ {
		if hops > 5 {
			return nil, &FetchError{State: StateRefusedRedirects}
		}
		url = a.redirect
		a, ok = f.lookup(url)
	}
	switch {
	case !ok:
		return nil, &FetchError{State: StateNotFound, Cause: "http_404", Status: 404}
	case a.hold:
		<-ctx.Done()
		return nil, ctx.Err()
	case a.err != nil:
		return nil, a.err
	case a.late:
		<-ctx.Done()
	}
	switch status := a.status; {
	case status == 0 || status == 200:
	case status == 404 || status == 410:
		return nil, &FetchError{State: StateNotFound, Cause: fmt.Sprintf("http_%d", status), Status: status}
	case status == 401 || status == 403:
		return nil, &FetchError{State: StateUnauthorized, Cause: fmt.Sprintf("http_%d", status), Status: status}
	default:
		return nil, &FetchError{State: StateFetchFailed, Cause: fmt.Sprintf("http_%d", status), Status: status}
	}
	if a.final != "" {
		url = a.final
	}
	return &Response{Body: []byte(a.body), URL: url, ContentType: "application/yaml"}, nil
}

func (f *fake) lookup(url string) (answer, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a, ok := f.remote[url]
	return a, ok
}

// inFlight returns the number of fetches in progress.
func (f *fake) inFlight() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.running
}

// peakSeen returns the largest number of fetches that were in progress at
// the same time.
func (f *fake) peakSeen() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.peak
}

// asked returns the URLs requested so far, sorted.
func (f *fake) asked() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := append([]string{}, f.requests...)
	sort.Strings(out)
	return out
}

// resolve runs a session at the fixed day and fails the test on an error
// of the arguments.
func resolve(t testing.TB, primary string, o Options) *Result {
	t.Helper()
	if !o.At.Valid() && !o.IncludeAllTemporal {
		o.At = day
	}
	res, err := Resolve(context.Background(), Primary{Manifest: parse(t, primary), URL: site("hub")}, o)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// states renders the sources of a result one per line, for comparing two
// results and for messages: "depth parent id state same_as".
func states(res *Result) string {
	var b strings.Builder
	for i := range res.Sources {
		s := &res.Sources[i]
		fmt.Fprintf(&b, "%d %d %s %s %d\n", s.Depth, s.Parent, s.Entry.ID, s.State, s.SameAs)
	}
	return b.String()
}

// only returns the single source with the id and fails when there is not
// exactly one.
func only(t testing.TB, res *Result, id string) *Source {
	t.Helper()
	var found *Source
	for i := range res.Sources {
		if res.Sources[i].Entry.ID == id {
			if found != nil {
				t.Fatalf("more than one source with the id %q:\n%s", id, states(res))
			}
			found = &res.Sources[i]
		}
	}
	if found == nil {
		t.Fatalf("no source with the id %q:\n%s", id, states(res))
	}
	return found
}

// tree writes files under a new directory and opens it as a root.
func tree(t testing.TB, files map[string]string) *os.Root {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root
}

// eventually polls until ok reports true, and fails the test when it has
// not within the limit. It returns as soon as the condition holds.
func eventually(t testing.TB, limit time.Duration, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("still not true after %v: %s", limit, what)
		}
		time.Sleep(time.Millisecond)
	}
}
