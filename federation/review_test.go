package federation

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"strings"
	"testing"
)

// The tests of this file fail until the findings R1 to R14 of
// docs/findings-inbox/federation-review.md are fixed. Each names its finding.

// R1. SPEC §7 (SPEC.md:3695-3700): a file with no project, or with no units
// or an empty units list, is not a manifest. A server that answers 200 with
// something else must not read as a source that has no units.
func TestReviewAnAnswerThatIsNotAManifestResolves(t *testing.T) {
	for _, body := range []string{
		"{}",
		`{"error": "not found"}`,
		"status: ok\n",
		"project: a\n",
		"project: a\nunits: []\n",
		"project: a\nunits: later\n",
		"units:\n  - {id: a, path: a.md, intent: what}\n",
	} {
		f := newFake(nil).serve("a", body)
		if got := only(t, resolve(t, doc("hub", ref("a")), Options{Fetcher: f}), "a"); got.State != StateMalformed {
			t.Errorf("fetched %q: %s with %d units, want %s", body, got.State, len(got.Units()), StateMalformed)
		}
		root := tree(t, map[string]string{"a.yaml": body})
		if got := only(t, resolve(t, doc("hub", ref("a", "local_mirror: a.yaml")), Options{Root: root}), "a"); got.State != StateMalformed {
			t.Errorf("mirror %q: %s with %d units, want %s", body, got.State, len(got.Units()), StateMalformed)
		}
	}
	// A manifest that takes its units from includes may have none (K18).
	f := newFake(nil).serve("a", "project: a\ncomposition: {includes: [{source: b.yaml}]}\n")
	if got := only(t, resolve(t, doc("hub", ref("a")), Options{Fetcher: f}), "a"); got.State != StateResolvedURL {
		t.Errorf("a manifest that composes: %s", got.State)
	}
}

// R2. FD6 and rule R3: a pin that was written and cannot be read is not the
// absence of a pin. Nothing satisfies it, so it is a warning, and under
// EnforcePins the manifest is withheld.
func TestReviewUnreadablePinIsNoPin(t *testing.T) {
	for _, pin := range []string{`["2.1.0"]`, `{exact: "2.1.0"}`, `""`} {
		f := newFake(nil).serve("a", doc("a"))
		primary := doc("hub", ref("a", "version_pin: "+pin, "version_policy: exact"))
		if got := only(t, resolve(t, primary, Options{Fetcher: f}), "a"); got.State != StateResolvedURL || got.Pin.Code != PinInvalid {
			t.Errorf("version_pin: %s: %s with the pin %q, want a warning %s", pin, got.State, got.Pin.Code, PinInvalid)
		}
		if got := only(t, resolve(t, primary, Options{Fetcher: f, EnforcePins: true}), "a"); got.State != StatePinNotSatisfied {
			t.Errorf("version_pin: %s, enforced: %s, want %s", pin, got.State, StatePinNotSatisfied)
		}
	}
}

// R3. FD6: under EnforcePins a version_policy that was written and is not
// one of the three values is exact. An empty text was written.
func TestReviewEmptyPolicyIsTheDefault(t *testing.T) {
	f := newFake(nil).serve("a", doc("a")) // version 1.0.0
	got := only(t, resolve(t, doc("hub", ref("a", `version_pin: "1.2.0"`, `version_policy: ""`)), Options{Fetcher: f, EnforcePins: true}), "a")
	if got.State != StatePinNotSatisfied || got.Pin.Policy != PolicyExact {
		t.Errorf("version_policy \"\", enforced: %s under %q, want %s under exact", got.State, got.Pin.Policy, StatePinNotSatisfied)
	}
}

// R4. SPEC.md:1028: a pin is a statement of one entry, and it is compared
// when it is present. An entry that shares its url with an earlier one has a
// pin of its own.
func TestReviewPinOfASharedURLIsNotCompared(t *testing.T) {
	f := newFake(nil).serve("a", doc("a")).serve("b", doc("b", `{id: deep, url: "`+site("a")+`", version_pin: "9.0.0"}`))
	primary := doc("hub", ref("a"), `{id: pinned, url: "`+site("a")+`", version_pin: "9.0.0"}`, ref("b"))
	for _, enforce := range []bool{false, true} {
		res := resolve(t, primary, Options{Fetcher: f, Follow: FollowAll, EnforcePins: enforce})
		if got := only(t, res, "a").State; got != StateResolvedURL {
			t.Fatalf("a: %s", got)
		}
		for _, id := range []string{"pinned", "deep"} {
			got := only(t, res, id)
			if got.Pin.Code != PinNotSatisfied {
				t.Errorf("enforced %v: %s is %s with the pin %q; version 1.0.0 does not satisfy 9.0.0", enforce, id, got.State, got.Pin.Code)
			}
			if enforce && got.State != StatePinNotSatisfied {
				t.Errorf("%s: %s, want %s", id, got.State, StatePinNotSatisfied)
			}
		}
	}
}

// R5. SPEC.md:940-942 and :4015-4017: a url that redirects to a manifest an
// earlier level already holds gives that manifest a second time. It is a
// cycle or already resolved, and has no units of its own.
func TestReviewRedirectToAHeldManifest(t *testing.T) {
	cases := []struct {
		name, target string
		state        State
		sameAs       int
	}{
		{"an ancestor", "a", StateCycle, 0},
		{"the primary manifest", "hub", StateCycle, PrimaryIndex},
		{"another source", "x", StateAlreadyResolved, 1},
	}
	for _, c := range cases {
		f := newFake(nil).serve("a", doc("a", ref("again"))).serve("x", doc("x"))
		// The primary manifest was read from an older copy of the file, so
		// its bytes are not those the server has.
		f.serve("hub", doc("hub", ref("a"))+"# newer\n")
		f.remote[site("again")] = answer{redirect: site(c.target)}
		res := resolve(t, doc("hub", ref("a"), ref("x")), Options{Fetcher: f, Follow: FollowAll})
		if got := &res.Sources[2]; got.State != c.state || got.SameAs != c.sameAs || len(got.Units()) != 0 {
			t.Errorf("a redirect to %s: %s, same as %d, %d units; want %s, same as %d, no units",
				c.name, got.State, got.SameAs, len(got.Units()), c.state, c.sameAs)
		}
	}
}

// R6. C18 b (SPEC.md:4775-4776): a source superseded by a source that is
// temporally included is never fetched. The limit on the entries listed is
// this package's own and does not change what the block says.
func TestReviewSuccessorPastTheEntryLimit(t *testing.T) {
	f := newFake(nil).serve("old", doc("old")).serve("new", doc("new"))
	primary := doc("hub", ref("old", "temporal: {superseded_by: new}"), ref("new"))
	res := resolve(t, primary, Options{Fetcher: f, Limits: Limits{MaxEntries: 1}})
	if got := only(t, res, "old").State; got != StateInactiveSuperseded || len(f.asked()) != 0 {
		t.Errorf("primary: old is %s after the requests %v, want %s and none", got, f.asked(), StateInactiveSuperseded)
	}
	// The room left for a manifest further down is smaller than the limit.
	f.serve("sub", primary)
	res = resolve(t, doc("hub", ref("sub")), Options{Fetcher: f, Follow: FollowAll, Limits: Limits{MaxEntries: 2}})
	if got := only(t, res, "old").State; got != StateInactiveSuperseded {
		t.Errorf("fetched: old is %s, want %s", got, StateInactiveSuperseded)
	}
}

// R7. "Every declared entry ends in exactly one State" (doc.go). An entry
// the parser left out, and a manifests value that is not a list, are not
// the absence of a declaration: they are at least counted.
func TestReviewUnreadableEntriesAreNotCounted(t *testing.T) {
	f := newFake(nil).serve("a", doc("a"))
	lost := doc("hub", `"`+site("b")+`"`, ref("a"))
	res := resolve(t, lost, Options{Fetcher: f})
	if got := len(res.Sources) + res.Omitted; got != 2 {
		t.Errorf("a url in place of a mapping: %d of 2 entries accounted for", got)
	}
	notAList := strings.Replace(doc("sub"), "units:", "manifests: "+ref("b")+"\nunits:", 1)
	if res = resolve(t, notAList, Options{Fetcher: f}); len(res.Sources)+res.Omitted == 0 {
		t.Error("manifests is a mapping: the result says that nothing is declared")
	}
	f.serve("lost", lost).serve("sub", notAList)
	res = resolve(t, doc("top", ref("lost"), ref("sub")), Options{Fetcher: f, Follow: FollowAll})
	if len(res.Sources) != 3 || res.Omitted != 2 {
		t.Errorf("fetched manifests: %d sources and %d omitted, want 3 and 2", len(res.Sources), res.Omitted)
	}
}

// R8. Rule R3: superseded_by can only exclude an entry. Written with a value
// that is not text, it names a successor nobody can check, and the entry is
// not read as one that has none.
func TestReviewUnreadableSuccessor(t *testing.T) {
	d, err := Declare(parse(t, doc("hub", ref("old", "temporal: {superseded_by: [new]}"), ref("new"))), DeclareOptions{At: day})
	if err != nil {
		t.Fatal(err)
	}
	if got := d.Entries[0].State; got == StateActive {
		t.Errorf("superseded_by: [new]: %s, want an inactive state", got)
	}
}

// redirectSite serves a manifest at /k.yaml and redirects to it from
// /from, to the location the function gives.
func redirectSite(t *testing.T, location func(host string) string) *testSite {
	return newSite(t, nil, func(_ *testSite, mux *http.ServeMux) {
		serve(mux, "/k.yaml", doc("a"))
		mux.HandleFunc("/from", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", location(r.Host))
			w.WriteHeader(http.StatusFound)
		})
	})
}

// headerOf returns the values of a header in all requests of the site.
func headerOf(s *testSite, name string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, r := range s.requests {
		out = append(out, r.Header.Values(name)...)
	}
	return out
}

// R9. FD11: "No cookie is kept or sent, no credential, no referrer." After a
// redirect the client names the URL it came from, query included, to the
// next host.
func TestReviewRedirectSendsAReferrer(t *testing.T) {
	s := redirectSite(t, func(host string) string { return "https://" + host + "/k.yaml" })
	if _, err := loopbackFetcher(t, s.Server).Fetch(t.Context(), Request{URL: s.at("/from?key=secret")}); err != nil {
		t.Fatal(err)
	}
	if got := headerOf(s, "Referer"); len(got) != 0 {
		t.Errorf("the request after the redirect carries Referer: %q", got)
	}
}

// R10. FD3 refuses user information in a url and HTTPFetcher sends "no
// credentials". A redirect to a URL with user information makes the client
// send it as an Authorization header.
func TestReviewRedirectWithUserInformation(t *testing.T) {
	s := redirectSite(t, func(host string) string { return "https://name:word@" + host + "/k.yaml" })
	resp, err := loopbackFetcher(t, s.Server).Fetch(t.Context(), Request{URL: s.at("/from")})
	if got := headerOf(s, "Authorization"); len(got) != 0 {
		t.Errorf("the request after the redirect carries Authorization: %q", got)
	}
	if err == nil {
		t.Errorf("the fetch succeeded with the final URL %s", resp.URL)
	}
}

// R11. FD11 and rule R6: a body in a content coding is refused. The header
// is a list and may come in more than one line.
func TestReviewContentCodingInASecondLine(t *testing.T) {
	s := newSite(t, nil, func(_ *testSite, mux *http.ServeMux) {
		mux.HandleFunc("/k.yaml", func(w http.ResponseWriter, _ *http.Request) {
			w.Header()["Content-Encoding"] = []string{"identity", "gzip"}
			io.WriteString(w, doc("a"))
		})
	})
	_, err := loopbackFetcher(t, s.Server).Fetch(t.Context(), Request{URL: s.at("/k.yaml")})
	var f *FetchError
	if !errors.As(err, &f) || f.Cause != CauseContentCoding {
		t.Errorf("Content-Encoding: identity, then gzip: error %v, want the cause %s", err, CauseContentCoding)
	}
}

// R12. A Fetcher returns "the whole body or an error and never a part of
// it". With the largest limit, one more than the limit is negative and
// nothing is read.
func TestReviewLargestLimitReadsNothing(t *testing.T) {
	s := newSite(t, nil, func(_ *testSite, mux *http.ServeMux) { serve(mux, "/k.yaml", doc("a")) })
	resp, err := loopbackFetcher(t, s.Server).Fetch(t.Context(), Request{URL: s.at("/k.yaml"), MaxBytes: math.MaxInt64})
	if err != nil {
		t.Fatal(err)
	}
	if string(resp.Body) != doc("a") {
		t.Errorf("fetched %d of %d bytes with no error", len(resp.Body), len(doc("a")))
	}
	res := resolve(t, doc("hub", ref("a", "local_mirror: a.yaml")),
		Options{Root: tree(t, map[string]string{"a.yaml": doc("a")}), Limits: Limits{MaxBytes: math.MaxInt64}})
	if got := only(t, res, "a"); got.State != StateResolvedMirror {
		t.Errorf("mirror: %s (%s), want %s", got.State, got.Cause, StateResolvedMirror)
	}
}

// R13. An error value that holds a nil *FetchError is an error with nothing
// in it, and an HTTPFetcher that NewHTTPFetcher did not make has no client.
// Resolve calls both on its own goroutine, where a panic ends the process.
func TestReviewNilFetchErrorAndZeroFetcher(t *testing.T) {
	try := func(name string, call func() error) {
		defer func() {
			if p := recover(); p != nil {
				t.Errorf("%s: panic: %v", name, p)
			}
		}()
		if err := call(); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	try("a nil *FetchError", func() error { return failure((*FetchError)(nil)) })
	for name, f := range map[string]*HTTPFetcher{"a nil fetcher": nil, "a zero fetcher": {}} {
		try(name, func() error {
			_, err := f.Fetch(context.Background(), Request{URL: site("a")})
			return err
		})
	}
}

// R14. FD7: a local_mirror that names no file is never read as "no mirror".
// An empty text was written, as an empty bound was (finding L10).
func TestReviewEmptyMirrorIsNoMirror(t *testing.T) {
	f := newFake(nil).serve("a", doc("a"))
	res := resolve(t, doc("hub", ref("a", `local_mirror: ""`)), Options{Fetcher: f, Root: tree(t, nil)})
	if got := only(t, res, "a"); got.State != StateMirrorRefused || len(f.asked()) != 0 {
		t.Errorf("local_mirror \"\": %s after the requests %v, want %s and none", got.State, f.asked(), StateMirrorRefused)
	}
}
