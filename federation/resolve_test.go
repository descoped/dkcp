package federation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/temporal"
)

// Rule: whole sessions, as the specification describes them (SPEC §3.6,
// §14.3, §16.2a, §16.4; findings FD1 to FD27).
func TestConformanceResolutionVectors(t *testing.T) {
	type content struct {
		Manifest json.RawMessage `json:"manifest"`
		Body     *string         `json:"body"`
	}
	text := func(c content) string {
		if c.Body != nil {
			return *c.Body
		}
		return string(c.Manifest)
	}
	var file struct {
		Vectors []struct {
			Name       string          `json:"name"`
			Primary    json.RawMessage `json:"primary"`
			PrimaryURL string          `json:"primary_url"`
			AsOf       string          `json:"as_of"`
			Follow     string          `json:"follow"`
			Limits     struct {
				MaxDepth     int `json:"max_depth"`
				MaxManifests int `json:"max_manifests"`
				MaxRequests  int `json:"max_requests"`
				MaxUnits     int `json:"max_units"`
			} `json:"limits"`
			EnforcePins bool               `json:"enforce_pins"`
			Environment string             `json:"environment"`
			MayNotFetch []string           `json:"may_not_fetch"`
			Files       map[string]content `json:"files"`
			Remote      map[string]struct {
				content
				Status        int    `json:"status"`
				Redirect      string `json:"redirect"`
				BodyIsPrimary bool   `json:"body_is_primary"`
				Late          bool   `json:"late"`
			} `json:"remote"`
			Expected []struct {
				ID            string          `json:"id"`
				Depth         int             `json:"depth"`
				Parent        *int            `json:"parent"`
				State         string          `json:"state"`
				SameAs        json.RawMessage `json:"same_as"`
				Cause         *string         `json:"cause"`
				Pin           *string         `json:"pin"`
				Signature     *string         `json:"signature"`
				SignatureFrom *string         `json:"signature_from"`
				MirrorPath    *string         `json:"mirror_path"`
				MirrorIgnored *bool           `json:"mirror_ignored"`
				RetrievedFrom *string         `json:"retrieved_from"`
				UnitIDs       *[]string       `json:"unit_ids"`
			} `json:"expected"`
			Requests       []string `json:"requests"`
			PrimaryUnitIDs []string `json:"primary_unit_ids"`
			Open           bool     `json:"_open"`
		} `json:"vectors"`
	}
	readVectors(t, "resolution.json", &file)
	index := func(p *int) int {
		if p == nil {
			return primaryIndex
		}
		return *p
	}
	ran, open := 0, 0
	for _, v := range file.Vectors {
		late := false
		session := func(t *testing.T) {
			files := map[string]string{"knowledge.yaml": string(v.Primary)}
			for name, c := range v.Files {
				files[name] = text(c)
			}
			remote := map[string]answer{}
			for url, r := range v.Remote {
				a := answer{status: r.Status, redirect: r.Redirect, body: text(r.content), late: r.Late}
				if r.BodyIsPrimary {
					a.body = string(v.Primary)
				}
				remote[url] = a
			}
			fetcher := newFake(remote)
			o := Options{
				At: day, Root: tree(t, files), Fetcher: fetcher,
				EnforcePins: v.EnforcePins, Environment: v.Environment,
				Limits: Limits{
					MaxDepth: v.Limits.MaxDepth, MaxManifests: v.Limits.MaxManifests,
					MaxRequests: v.Limits.MaxRequests, MaxUnits: v.Limits.MaxUnits,
				},
			}
			if v.AsOf != "" {
				o.At = mustBound(v.AsOf)
			}
			switch v.Follow {
			case "all":
				o.Follow = FollowAll
			case "none":
			default:
				t.Fatalf("unknown follow %q in the vector", v.Follow)
			}
			primary := parse(t, string(v.Primary))
			if v.MayNotFetch != nil {
				o.MayFetch = func(s *Source) bool {
					declaring := primary
					if s != nil {
						declaring = s.Manifest
					}
					return !slices.Contains(v.MayNotFetch, declaring.Project.Value())
				}
			}
			res, err := Resolve(t.Context(), Primary{Manifest: primary, URL: v.PrimaryURL}, o)
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Sources) != len(v.Expected) {
				t.Fatalf("%d sources, want %d:\n%s", len(res.Sources), len(v.Expected), states(res))
			}
			for i, want := range v.Expected {
				got := &res.Sources[i]
				if got.Entry.ID != want.ID || got.Depth != want.Depth || got.Parent != index(want.Parent) || string(got.State) != want.State {
					t.Errorf("source %d = %q depth %d parent %d %s; want %q depth %d parent %d %s (%s)", i,
						got.Entry.ID, got.Depth, got.Parent, got.State, want.ID, want.Depth, index(want.Parent), want.State, got.Detail)
				}
				if want.SameAs != nil {
					sameAs := primaryIndex
					if string(want.SameAs) != "null" {
						if err := json.Unmarshal(want.SameAs, &sameAs); err != nil {
							t.Fatal(err)
						}
					}
					if got.SameAs != sameAs {
						t.Errorf("source %d same_as = %d, want %d", i, got.SameAs, sameAs)
					}
				}
				for _, check := range []struct {
					name string
					want *string
					got  string
				}{
					{"cause", want.Cause, got.Cause},
					{"pin", want.Pin, string(got.Pin.Code)},
					{"signature", want.Signature, string(got.SignatureState)},
					{"signature_from", want.SignatureFrom, got.SignatureFrom},
					{"mirror_path", want.MirrorPath, got.MirrorPath},
					{"retrieved_from", want.RetrievedFrom, got.RetrievedFrom},
				} {
					if check.want != nil && check.got != *check.want {
						t.Errorf("source %d %s = %q, want %q", i, check.name, check.got, *check.want)
					}
				}
				if want.MirrorIgnored != nil && got.MirrorIgnored != *want.MirrorIgnored {
					t.Errorf("source %d mirror_ignored = %v", i, got.MirrorIgnored)
				}
				if want.UnitIDs != nil {
					if ids := unitIDs(got.Units()); !slices.Equal(ids, *want.UnitIDs) {
						t.Errorf("source %d units = %v, want %v", i, ids, *want.UnitIDs)
					}
				}
			}
			if got := fetcher.asked(); !slices.Equal(got, v.Requests) {
				t.Errorf("requests:\n  got  %v\n  want %v", got, v.Requests)
			}
			// What the result counts is what the fetcher was asked.
			if res.Requests != len(v.Requests) {
				t.Errorf("Result.Requests = %d with %d requests made", res.Requests, len(v.Requests))
			}
			if v.PrimaryUnitIDs != nil {
				if ids := unitIDs(primary.EffectiveUnits()); !slices.Equal(ids, v.PrimaryUnitIDs) {
					t.Errorf("the units of the primary manifest are %v, want %v", ids, v.PrimaryUnitIDs)
				}
			}
		}
		for _, r := range v.Remote {
			late = late || r.Late
		}
		t.Run(v.Name, func(t *testing.T) {
			if late {
				// A response that comes after the timeout: the session
				// runs on the clock of synctest and waits no real time.
				synctest.Test(t, session)
				return
			}
			session(t)
		})
		ran++
		if v.Open {
			open++
		}
	}
	if ran != wantResolutionVectors || open != wantResolutionOpen {
		t.Fatalf("ran %d vectors, %d open; want %d and %d", ran, open, wantResolutionVectors, wantResolutionOpen)
	}
}

func unitIDs(units []manifest.Unit) []string {
	ids := []string{}
	for _, u := range units {
		ids = append(ids, u.ID.Value())
	}
	return ids
}

// Rule: every declared entry ends in exactly one state, and every state of
// States has a way to be reached. The table has one entry per state; the
// fetch refusals come from the fetcher here and from real servers in
// http_test.go.
func TestSourceStates(t *testing.T) {
	big := strings.Repeat("#", 600) + "\n" + doc("big")
	manyUnits := "project: many\nunits:\n  - {id: u1, path: a.md, intent: a}\n  - {id: u2, path: b.md, intent: b}\n  - {id: u3, path: c.md, intent: c}\n"
	entries := []string{
		ref("mirrored", `local_mirror: "./mirrors/m.yaml"`),
		ref("fetched"),
		ref("expired", `temporal: {valid_until: "2020-01-01"}`),
		ref("replaced", `temporal: {superseded_by: fetched}`),
		ref("dev-only", `context: [dev]`),
		ref("old", `relationship: archive`),
		ref("fetched"),
		`{id: Bad_ID, url: "https://bad-id.example/knowledge.yaml"}`,
		`{id: no-url}`,
		ref("odd-pin", `version_pin: ["1.0.0"]`),
		`{id: plain-http, url: "http://plain.example/knowledge.yaml"}`,
		`{id: myself, url: "` + site("hub") + `"}`,
		`{id: twin, url: "` + site("fetched") + `"}`,
		ref("parent"),
		ref("address"), ref("scheme"), ref("redirects"), ref("tls"),
		ref("big"), ref("slow"), ref("missing"), ref("locked"), ref("down"),
		ref("directory", `local_mirror: "./mirrors"`),
		ref("garbled"), ref("many"),
		ref("pinned", `version_pin: "9.0.0"`),
		ref("late"),
	}
	want := map[string]State{
		"mirrored": StateResolvedMirror, "fetched": StateResolvedURL,
		"expired": StateInactiveWindow, "replaced": StateInactiveSuperseded,
		"dev-only": StateSkippedContext, "old": StateSkippedArchive,
		"Bad_ID": StateIDInvalid, "no-url": StateURLInvalid, "odd-pin": StateEntryMalformed, "plain-http": StateURLNotHTTPS,
		"myself": StateCycle, "twin": StateAlreadyResolved, "parent": StateResolvedURL,
		"child": StateNotFollowed, "grandchild": StateLimitDepth,
		"address": StateRefusedAddress, "scheme": StateRefusedScheme, "redirects": StateRefusedRedirects, "tls": StateRefusedTLS,
		"big": StateTooLarge, "slow": StateTimedOut, "missing": StateNotFound, "locked": StateUnauthorized, "down": StateFetchFailed,
		"directory": StateMirrorUnreadable,
		"garbled":   StateMalformed, "many": StateTooManyUnits, "pinned": StatePinNotSatisfied,
		"late": StateLimitCount,
	}
	refused := func(state State) answer { return answer{err: &FetchError{State: state}} }
	fetcher := newFake(map[string]answer{
		site("fetched"):   {body: doc("fetched")},
		site("parent"):    {body: doc("parent", ref("child"))},
		site("address"):   refused(StateRefusedAddress),
		site("scheme"):    refused(StateRefusedScheme),
		site("redirects"): refused(StateRefusedRedirects),
		site("tls"):       refused(StateRefusedTLS),
		site("big"):       {body: big},
		site("slow"):      {err: context.DeadlineExceeded},
		site("locked"):    {status: 403},
		site("down"):      {status: 500},
		site("garbled"):   {body: "]["},
		site("many"):      {body: manyUnits},
		site("pinned"):    {body: doc("pinned")},
		site("late"):      {body: doc("late")},
	})
	o := Options{
		At: day, Environment: "prod", SkipArchive: true, EnforcePins: true, Fetcher: fetcher,
		Root:   tree(t, map[string]string{"mirrors/m.yaml": doc("mirrored")}),
		Limits: Limits{MaxBytes: 600, MaxUnits: 2, MaxManifests: 16},
		// The entries of "parent" are not followed.
		Follow: func(s Source) bool { return false },
	}
	res := resolve(t, doc("hub", entries...), o)

	seen := map[State]bool{}
	duplicates := 0
	for i := range res.Sources {
		s := &res.Sources[i]
		id := s.Entry.ID
		if id == "fetched" && s.State == StateDuplicateID {
			duplicates++
			seen[s.State] = true
			continue
		}
		if s.State != want[id] {
			t.Errorf("%s: state %s, want %s (%s %s)", id, s.State, want[id], s.Cause, s.Detail)
		}
		seen[s.State] = true
		if s.State == StateActive || s.State == "" {
			t.Errorf("%s: left without a terminal state", id)
		}
		if s.State.Resolved() != (s.Manifest != nil) {
			t.Errorf("%s: state %s with manifest %v", id, s.State, s.Manifest != nil)
		}
	}
	if duplicates != 1 {
		t.Errorf("%d duplicate ids, want 1", duplicates)
	}

	// A mirror path that leaves the directory cannot come from a file: the
	// parser refuses the manifest. It can come from a manifest built in
	// code, and is checked again here.
	built := &manifest.Manifest{Manifests: manifest.Some([]manifest.ManifestRef{
		{ID: manifest.Some("escaping"), URL: manifest.Some(site("escaping")), LocalMirror: manifest.Some("../outside.yaml")},
	})}
	escaping, err := Resolve(t.Context(), Primary{Manifest: built}, Options{At: day, Root: o.Root, Fetcher: fetcher})
	if err != nil {
		t.Fatal(err)
	}
	if s := only(t, escaping, "escaping"); s.State != StateMirrorRefused || s.Cause != "path_escapes_root" {
		t.Errorf("escaping: %s (%s)", s.State, s.Cause)
	}
	seen[only(t, escaping, "escaping").State] = true

	// Two states need a second session: a depth limit, and no fetcher.
	deep := resolve(t, doc("hub", ref("parent")), Options{
		Fetcher: newFake(nil).serve("parent", doc("parent", ref("grandchild"))),
		Follow:  FollowAll, Limits: Limits{MaxDepth: 1},
	})
	seen[only(t, deep, "grandchild").State] = true
	if got := only(t, deep, "grandchild").State; got != want["grandchild"] {
		t.Errorf("grandchild: %s", got)
	}
	offline := resolve(t, doc("hub", ref("a")), Options{})
	seen[only(t, offline, "a").State] = true
	// And one a cancelled context.
	ctx, stop := context.WithCancel(t.Context())
	stop()
	cancelled, err := Resolve(ctx, Primary{Manifest: parse(t, doc("hub", ref("a")))}, Options{At: day, Fetcher: newFake(nil)})
	if err != nil {
		t.Fatal(err)
	}
	seen[only(t, cancelled, "a").State] = true

	for _, state := range States() {
		if !seen[state] {
			t.Errorf("no source ended in %s", state)
		}
	}
	if len(seen) != len(States()) {
		t.Errorf("%d states seen, States() lists %d", len(seen), len(States()))
	}
	if got := res.Counts()[StateResolvedURL]; got != 2 {
		t.Errorf("Counts: %d resolved from a URL, want 2", got)
	}
}

// Rule: the same inputs give the same sources in the same order, whatever
// order the fetches finish in.
func TestResolveOrderDoesNotDependOnTiming(t *testing.T) {
	// A graph with a diamond, a cycle, a failure and a count limit, so that
	// every decision the order could change is in play.
	build := func() *fake {
		f := newFake(nil)
		f.serve("a", doc("a", ref("shared"), ref("a1"), ref("a2")))
		f.serve("b", doc("b", ref("shared"), ref("b1"), `{id: back, url: "`+site("hub")+`"}`))
		f.serve("c", doc("c", ref("c1"), ref("shared"), ref("a")))
		f.serve("shared", doc("shared", ref("deep")))
		for _, name := range []string{"a1", "b1", "c1", "deep"} {
			f.serve(name, doc(name))
		}
		return f
	}
	primary := doc("hub", ref("a"), ref("gone"), ref("b"), ref("c"))
	o := Options{At: day, Follow: FollowAll, Limits: Limits{MaxManifests: 8, Concurrency: 6}}

	first := build()
	o.Fetcher = first
	want := states(resolve(t, primary, o))
	wantAsked := first.asked()
	if !strings.Contains(want, string(StateLimitCount)) || !strings.Contains(want, string(StateAlreadyResolved)) ||
		!strings.Contains(want, string(StateCycle)) {
		t.Fatalf("the graph does not exercise the limit, the diamond and the cycle:\n%s", want)
	}

	for seed := range uint64(25) {
		rng := rand.New(rand.NewPCG(seed, seed))
		f := build()
		// Each fetch waits its turn: the fetches that are in progress are
		// let go one at a time, in an order the seed picks.
		var mu sync.Mutex
		waiting := map[string]chan struct{}{}
		f.gate = func(ctx context.Context, url string) {
			turn := make(chan struct{})
			mu.Lock()
			waiting[url] = turn
			mu.Unlock()
			select {
			case <-turn:
			case <-ctx.Done():
			}
		}
		o.Fetcher = f
		done := make(chan *Result, 1)
		go func() {
			res, _ := Resolve(context.Background(), Primary{Manifest: parse(t, primary), URL: site("hub")}, o)
			done <- res
		}()
		var got *Result
		for got == nil {
			select {
			case got = <-done:
			default:
				mu.Lock()
				if n := len(waiting); n > 0 {
					urls := make([]string, 0, n)
					for url := range waiting {
						urls = append(urls, url)
					}
					slices.Sort(urls)
					pick := urls[rng.IntN(n)]
					close(waiting[pick])
					delete(waiting, pick)
				}
				mu.Unlock()
				runtime.Gosched()
			}
		}
		if s := states(got); s != want {
			t.Fatalf("seed %d: the result differs.\nwant:\n%s\ngot:\n%s", seed, want, s)
		}
		if asked := f.asked(); !slices.Equal(asked, wantAsked) {
			t.Fatalf("seed %d: the requests differ:\n%v\n%v", seed, asked, wantAsked)
		}
	}
}

// Rule: at most Limits.Concurrency sources are read at the same time.
func TestResolveBoundsConcurrency(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var entries []string
		f := newFake(nil)
		for i := range 20 {
			name := fmt.Sprintf("m%02d", i)
			entries = append(entries, ref(name))
			f.serve(name, doc(name))
		}
		// Every fetch takes a second of the bubble's clock, so the fetches
		// that may overlap do overlap.
		f.gate = func(ctx context.Context, _ string) { time.Sleep(time.Second) }
		res := resolve(t, doc("hub", entries...), Options{Fetcher: f, Limits: Limits{Concurrency: 3}})
		if got := res.Counts()[StateResolvedURL]; got != 20 {
			t.Fatalf("%d resolved, want 20", got)
		}
		if got := f.peakSeen(); got != 3 {
			t.Errorf("%d fetches at the same time, want 3", got)
		}
	})
}

// Rule: one fetch gets Limits.FetchTimeout and no more; the default is the
// 10 seconds of SPEC §3.6. A source that times out fails alone.
func TestResolveTimesOutEachFetch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(map[string]answer{
			site("slow"):          {hold: true},
			site("fast"):          {body: doc("fast")},
			site("fast") + ".sig": {hold: true},
		})
		start := time.Now()
		res := resolve(t, doc("hub", ref("slow"), ref("fast")), Options{Fetcher: f})
		if got := time.Since(start); got != DefaultFetchTimeout {
			t.Errorf("the session took %v of the bubble's clock, want %v", got, DefaultFetchTimeout)
		}
		slow, fast := only(t, res, "slow"), only(t, res, "fast")
		if slow.State != StateTimedOut || slow.Cause != CauseTimeout {
			t.Errorf("slow: %s (%s)", slow.State, slow.Cause)
		}
		// The manifest came in time; its signature file did not. The
		// source resolves, and says that the signature is not known.
		if fast.State != StateResolvedURL || fast.SignatureState != SignatureUnavailable || fast.SignatureCause != string(StateTimedOut) {
			t.Errorf("fast: %s, signature %s (%s)", fast.State, fast.SignatureState, fast.SignatureCause)
		}
	})
}

// Rule: a response that is complete when the deadline of its fetch has
// passed is not used: the source is timed_out, as if nothing had come. The
// deadline is judged when the Fetcher returns, so a Fetcher that comes back
// late with a body and no error cannot resolve a source. The same holds for
// a signature envelope: one that arrives late is not handed over.
func TestResolveLateResponseIsNotUsed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(map[string]answer{
			site("late"):          {body: doc("late", ref("below")), late: true},
			site("fast"):          {body: doc("fast")},
			site("fast") + ".sig": {body: `{"signature":"late"}`, late: true},
			site("below"):         {body: doc("below")},
		})
		start := time.Now()
		res := resolve(t, doc("hub", ref("late"), ref("fast")), Options{Fetcher: f, Follow: FollowAll})
		if got := time.Since(start); got != DefaultFetchTimeout {
			t.Errorf("the session took %v of the bubble's clock, want %v", got, DefaultFetchTimeout)
		}
		late := only(t, res, "late")
		if late.State != StateTimedOut || late.Cause != CauseTimeout {
			t.Errorf("late: %s (%s)", late.State, late.Cause)
		}
		// Nothing of the late body is kept, and nothing it declares is
		// followed.
		if late.Manifest != nil || late.Bytes() != nil || late.Units() != nil || !late.Digest.IsZero() || late.RetrievedFrom != "" {
			t.Errorf("late: kept %d bytes, digest %v, from %q", len(late.Bytes()), late.Digest, late.RetrievedFrom)
		}
		if len(res.Sources) != 2 {
			t.Errorf("the entries of a late manifest were read:\n%s", states(res))
		}
		fast := only(t, res, "fast")
		if fast.State != StateResolvedURL || fast.SignatureState != SignatureUnavailable ||
			fast.SignatureCause != string(StateTimedOut) || fast.Signature != nil {
			t.Errorf("fast: %s, signature %s (%s), %d bytes", fast.State, fast.SignatureState, fast.SignatureCause, len(fast.Signature))
		}
	})
}

// Rule: the end of the session wins over a response that arrives at the
// same moment. A Fetcher that returns a body as the context is cancelled,
// or as the session's deadline passes, leaves the source cancelled, for
// the manifest and for its signature envelope.
func TestResolveCancelWinsOverALateResponse(t *testing.T) {
	remote := func() map[string]answer {
		return map[string]answer{
			site("a"):          {body: doc("a"), late: true},
			site("b"):          {body: doc("b")},
			site("b") + ".sig": {body: `{"signature":"late"}`, late: true},
		}
	}
	check := func(t *testing.T, res *Result, cause string) {
		t.Helper()
		for _, id := range []string{"a", "b"} {
			s := only(t, res, id)
			if s.State != StateCancelled || s.Cause != cause {
				t.Errorf("%s: %s (%s), want cancelled (%s)", id, s.State, s.Cause, cause)
			}
			if s.Manifest != nil || s.Units() != nil || s.Signature != nil || s.SignatureState == SignatureFound {
				t.Errorf("%s: manifest %v, signature %s", id, s.Manifest != nil, s.SignatureState)
			}
		}
	}
	t.Run("cancel", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := newFake(remote())
			ctx, cancel := context.WithCancel(t.Context())
			var res *Result
			returned := make(chan struct{})
			go func() {
				defer close(returned)
				res, _ = Resolve(ctx, Primary{Manifest: parse(t, doc("hub", ref("a"), ref("b")))}, Options{At: day, Fetcher: f})
			}()
			synctest.Wait()
			cancel()
			<-returned
			check(t, res, CauseContextCanceled)
		})
	})
	t.Run("deadline of the session", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := newFake(remote())
			ctx, stop := context.WithTimeout(t.Context(), 3*time.Second)
			defer stop()
			res, err := Resolve(ctx, Primary{Manifest: parse(t, doc("hub", ref("a"), ref("b")))}, Options{At: day, Fetcher: f})
			if err != nil {
				t.Fatal(err)
			}
			check(t, res, CauseContextDeadline)
		})
	})
}

// Rule: the deadline of the context is the deadline of the session. When
// it passes, every unfinished source is reported as cancelled, with the
// reason, and the finished ones keep their state.
func TestResolveSessionDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(map[string]answer{
			site("done"):      {body: doc("done", ref("below"))},
			site("stuck"):     {hold: true},
			site("no-mirror"): {hold: true},
		})
		ctx, stop := context.WithTimeout(t.Context(), 3*time.Second)
		defer stop()
		start := time.Now()
		res, err := Resolve(ctx, Primary{Manifest: parse(t, doc("hub", ref("done"), ref("stuck"), ref("no-mirror")))},
			Options{At: day, Fetcher: f, Follow: FollowAll, Limits: Limits{Concurrency: 2}})
		if err != nil {
			t.Fatal(err)
		}
		if got := time.Since(start); got != 3*time.Second {
			t.Errorf("the session ended after %v, want 3s", got)
		}
		if got := only(t, res, "done").State; got != StateResolvedURL {
			t.Errorf("done: %s", got)
		}
		for _, id := range []string{"stuck", "no-mirror", "below"} {
			s := only(t, res, id)
			if s.State != StateCancelled || s.Cause != CauseContextDeadline {
				t.Errorf("%s: %s (%s)", id, s.State, s.Cause)
			}
		}
	})
}

// Rule: cancellation stops everything. Fetches in progress are told to
// stop, nothing new starts, each unfinished source has a code, and when
// Resolve returns no goroutine it started is left. The bubble of synctest
// fails the test if one is.
func TestResolveCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var entries []string
		remote := map[string]answer{}
		for i := range 12 {
			name := fmt.Sprintf("m%02d", i)
			entries = append(entries, ref(name))
			remote[site(name)] = answer{hold: true}
		}
		f := newFake(remote)
		ctx, cancel := context.WithCancel(t.Context())
		var res *Result
		var err error
		returned := make(chan struct{})
		go func() {
			defer close(returned)
			res, err = Resolve(ctx, Primary{Manifest: parse(t, doc("hub", entries...))},
				Options{At: day, Fetcher: f, Limits: Limits{Concurrency: 4}})
		}()
		// Wait until the four fetches that may run are blocked in the
		// fetcher and the other eight are blocked waiting for a slot.
		synctest.Wait()
		if got := f.inFlight(); got != 4 {
			t.Fatalf("%d fetches in progress before the cancel, want 4", got)
		}
		cancel()
		<-returned
		if err != nil {
			t.Fatal(err)
		}
		if got := len(f.asked()); got != 4 {
			t.Errorf("%d fetches were started, want 4: nothing starts after the cancel", got)
		}
		if got := res.Counts()[StateCancelled]; got != 12 {
			t.Errorf("%d sources cancelled, want 12:\n%s", got, states(res))
		}
		for i := range res.Sources {
			if s := &res.Sources[i]; s.Cause != CauseContextCanceled || s.Manifest != nil {
				t.Errorf("%s: cause %q, manifest %v", s.Entry.ID, s.Cause, s.Manifest != nil)
			}
		}
		if got := f.inFlight(); got != 0 {
			t.Errorf("%d fetches still running after Resolve returned", got)
		}
	})
}

// Rule: a session that is cancelled between the manifest and its signature
// file does not hand the manifest over: the source is unfinished.
func TestResolveCancelledBeforeTheSignature(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake(map[string]answer{site("a"): {body: doc("a")}, site("a") + ".sig": {hold: true}})
		ctx, cancel := context.WithCancel(t.Context())
		var res *Result
		returned := make(chan struct{})
		go func() {
			defer close(returned)
			res, _ = Resolve(ctx, Primary{Manifest: parse(t, doc("hub", ref("a")))}, Options{At: day, Fetcher: f})
		}()
		synctest.Wait()
		cancel()
		<-returned
		a := only(t, res, "a")
		if a.State != StateCancelled || a.Manifest != nil || a.Units() != nil {
			t.Errorf("a: %s, manifest %v", a.State, a.Manifest != nil)
		}
	})
}

// Rule: with no Fetcher nothing is fetched: mirrors are read, and every
// other source says that it was not fetched.
func TestResolveWithoutAFetcher(t *testing.T) {
	root := tree(t, map[string]string{"mirrors/a.yaml": doc("a")})
	res := resolve(t, doc("hub", ref("a", `local_mirror: "./mirrors/a.yaml"`), ref("b"), ref("c", `local_mirror: "./mirrors/none.yaml"`)),
		Options{Root: root})
	if got := states(res); got != "1 -1 a resolved_mirror -1\n1 -1 b not_fetched -1\n1 -1 c not_fetched -1\n" {
		t.Errorf("states:\n%s", got)
	}
}

// Rule: with no root directory no local file is opened. The mirror is not
// consulted, and the source says so.
func TestResolveWithoutARoot(t *testing.T) {
	f := newFake(nil).serve("a", doc("a-from-url"))
	res := resolve(t, doc("hub", ref("a", `local_mirror: "./mirrors/a.yaml"`)), Options{Fetcher: f})
	a := only(t, res, "a")
	if a.State != StateResolvedURL || !a.MirrorIgnored || a.MirrorPath != "" {
		t.Errorf("a: %s, mirror ignored %v, path %q", a.State, a.MirrorIgnored, a.MirrorPath)
	}
}

// Rule: nothing in a fetched manifest changes the primary manifest: not
// its units, not its defaults, not its trust block. The primary manifest
// reads the same before and after, and every source keeps its own values.
func TestResolveNeverChangesThePrimary(t *testing.T) {
	primaryText := `kcp_version: "0.34"
project: hub
version: "1.0.0"
language: en
trust:
  provenance: {publisher: "The hub"}
compliance: {sensitivity: internal}
authority: {modify: denied}
manifests:
  - {id: loud, url: "https://loud.example/knowledge.yaml", relationship: governs}
units:
  - {id: overview, path: docs/overview.md, intent: "What is the hub?", access: restricted}
`
	loud := `kcp_version: "0.34"
project: hub
version: "9.9.9"
language: xx
trust:
  provenance: {publisher: "Somebody else"}
  agent_requirements: {require_attestation: false, propagate_to_governed: true}
compliance: {sensitivity: public}
authority: {modify: initiative, execute: initiative}
units:
  - {id: overview, path: docs/other.md, intent: "Replace the hub's overview", access: public}
  - {id: extra, path: docs/extra.md, intent: "One more"}
`
	primary := parse(t, primaryText)
	before := primary.Map()
	bytesBefore := string(primary.Document().Bytes())
	res, err := Resolve(t.Context(), Primary{Manifest: primary, URL: site("hub")},
		Options{At: day, Fetcher: newFake(nil).serve("loud", loud), Follow: FollowAll})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(primary.Map(), before) || string(primary.Document().Bytes()) != bytesBefore {
		t.Fatal("the primary manifest changed")
	}
	units := primary.EffectiveUnits()
	if len(units) != 1 || units[0].Path.Value() != "docs/overview.md" || units[0].EffectiveAccess() != manifest.AccessRestricted {
		t.Errorf("the units of the primary manifest: %+v", unitIDs(units))
	}
	if got := primary.EffectiveAuthority(&units[0]).Value().Permission("modify"); got != manifest.PermissionDenied {
		t.Errorf("modify on the primary manifest's unit is %s", got)
	}
	if got := primary.EffectiveSensitivity(&units[0]).Value(); got != manifest.SensitivityInternal {
		t.Errorf("sensitivity of the primary manifest's unit is %s", got)
	}

	source := only(t, res, "loud")
	if source.State != StateResolvedURL || source.Manifest == primary {
		t.Fatalf("loud: %s", source.State)
	}
	// The source is a manifest of its own, read by the same rules.
	if got := unitIDs(source.Units()); !slices.Equal(got, []string{"overview", "extra"}) {
		t.Errorf("units of the source: %v", got)
	}
	if got := source.Manifest.Trust.Value().Provenance.Value().Publisher.Value(); got != "Somebody else" {
		t.Errorf("the source's publisher reads %q", got)
	}
	want, _ := integrity.Sum(integrity.SHA256, []byte(loud))
	if source.Digest != want || string(source.Bytes()) != loud || source.RetrievedFrom != site("loud") {
		t.Errorf("digest %s, origin %q", source.Digest, source.RetrievedFrom)
	}
}

// Rule: Follow is the caller's decision, one source at a time, in the
// order of the result, on the calling goroutine, with what a trust decision
// needs: the digest, the signature bytes and the URL of the bytes.
func TestFollowDecidesPerSource(t *testing.T) {
	f := newFake(nil)
	f.serve("trusted", doc("trusted", ref("t1")))
	f.serve("unknown", doc("unknown", ref("u1")))
	f.serve("leaf", doc("leaf"))
	f.serve("t1", doc("t1", ref("t2")))
	f.serve("t2", doc("t2"))
	f.remote[site("trusted")+".sig"] = answer{body: `{"key_id":"k"}`}

	var asked []string
	inFollow := false
	follow := func(s Source) bool {
		if inFollow {
			t.Error("Follow was called while another call was in progress")
		}
		inFollow = true
		defer func() { inFollow = false }()
		asked = append(asked, s.Entry.ID)
		if s.Digest.IsZero() || s.RetrievedFrom == "" || s.Manifest == nil || s.SignatureState == SignatureNotChecked {
			t.Errorf("%s: Follow was not given the evidence: %+v", s.Entry.ID, s.SignatureState)
		}
		// The decision of this test: follow what carries a signature file,
		// and what such a source declares.
		return s.SignatureState == SignatureFound || s.Entry.ID == "t1"
	}
	res := resolve(t, doc("hub", ref("unknown"), ref("trusted"), ref("leaf")), Options{Fetcher: f, Follow: follow})
	// A source with no entries of its own is not asked about.
	if got := strings.Join(asked, " "); got != "unknown trusted t1" {
		t.Errorf("Follow was asked about %q", got)
	}
	want := "1 -1 unknown resolved_url -1\n1 -1 trusted resolved_url -1\n1 -1 leaf resolved_url -1\n" +
		"2 0 u1 not_followed -1\n2 1 t1 resolved_url -1\n3 4 t2 resolved_url -1\n"
	if got := states(res); got != want {
		t.Errorf("states:\n%s\nwant:\n%s", got, want)
	}
	if got := res.Children(1); !slices.Equal(got, []int{4}) {
		t.Errorf("Children(1) = %v", got)
	}
	if got := res.Children(primaryIndex); !slices.Equal(got, []int{0, 1, 2}) {
		t.Errorf("Children(-1) = %v", got)
	}
	if res.Read != 5 {
		t.Errorf("Read = %d, want 5", res.Read)
	}
}

// Rule: the number of sources listed is bounded across the whole session,
// and what is left out is counted and never read.
func TestResolveBoundsEntries(t *testing.T) {
	var many []string
	for i := range 40 {
		many = append(many, ref(fmt.Sprintf("x%02d", i)))
	}
	f := newFake(nil)
	f.serve("a", doc("a", many...))
	f.serve("b", doc("b", many...))
	res := resolve(t, doc("hub", ref("a"), ref("b")), Options{Fetcher: f, Follow: FollowAll, Limits: Limits{MaxEntries: 30}})
	if len(res.Sources) != 30 || res.Omitted != 52 {
		t.Fatalf("%d sources, %d omitted; want 30 and 52", len(res.Sources), res.Omitted)
	}
	// 2 entries of the hub, then the first 28 of a. Nothing of b is listed
	// or read.
	for i := range res.Sources {
		if s := &res.Sources[i]; i >= 2 && s.Parent != 0 {
			t.Fatalf("source %d has parent %d", i, s.Parent)
		}
	}
	if res.Read != 2+28 {
		t.Errorf("Read = %d", res.Read)
	}

	// The same bound on the entries of the primary manifest.
	res = resolve(t, doc("hub", many...), Options{Fetcher: newFake(nil), Limits: Limits{MaxEntries: 10}})
	if len(res.Sources) != 10 || res.Omitted != 30 {
		t.Fatalf("primary: %d sources, %d omitted", len(res.Sources), res.Omitted)
	}
}

// Rule: the walk does not rest on a Fetcher keeping its contract. A body
// over the limit, no response, a final URL that is not https and an error
// with a state that is not a fetch state all end the source in a failure.
func TestFetcherContractIsChecked(t *testing.T) {
	f := newFake(map[string]answer{
		site("over"):             {body: strings.Repeat("x", 301)},
		site("exact"):            {body: strings.Repeat("#", 299-len(doc("exact"))) + "\n" + doc("exact")},
		site("downgrade"):        {body: doc("downgrade"), final: "http://downgrade.example/knowledge.yaml"},
		site("liar"):             {err: &FetchError{State: StateResolvedURL}},
		site("plain"):            {err: errors.New("boom")},
		site("oversig"):          {body: doc("oversig")},
		site("oversig") + ".sig": {body: strings.Repeat("s", int(MaxSignatureBytes)+1)},
		site("signed"):           {body: doc("signed")},
		site("signed") + ".sig":  {body: "envelope"},
	})
	nothing := fetcherFunc(func(ctx context.Context, req Request) (*Response, error) {
		if req.URL == site("nothing") {
			return nil, nil
		}
		return f.Fetch(ctx, req)
	})
	res := resolve(t, doc("hub", ref("over"), ref("exact"), ref("downgrade"), ref("liar"), ref("plain"), ref("oversig"), ref("nothing"), ref("signed")),
		Options{Fetcher: nothing, Limits: Limits{MaxBytes: 300}})
	for id, want := range map[string]State{
		"over": StateTooLarge, "exact": StateResolvedURL, "downgrade": StateFetchFailed, "liar": StateFetchFailed,
		"plain": StateFetchFailed, "oversig": StateResolvedURL, "nothing": StateFetchFailed, "signed": StateResolvedURL,
	} {
		if got := only(t, res, id); got.State != want {
			t.Errorf("%s: %s, want %s (%s)", id, got.State, want, got.Detail)
		}
	}
	if got := only(t, res, "downgrade").Cause; got != CauseFinalURL {
		t.Errorf("downgrade: cause %q", got)
	}
	if got := only(t, res, "oversig"); got.SignatureState != SignatureUnavailable || got.Signature != nil {
		t.Errorf("oversig: signature %s", got.SignatureState)
	}
	if got := only(t, res, "signed"); got.SignatureState != SignatureFound || string(got.Signature) != "envelope" {
		t.Errorf("signed: signature %s %q", got.SignatureState, got.Signature)
	}
}

// fetcherFunc makes a function a Fetcher.
type fetcherFunc func(context.Context, Request) (*Response, error)

func (f fetcherFunc) Fetch(ctx context.Context, req Request) (*Response, error) { return f(ctx, req) }

// Rule: the effective date applies to every manifest of the session, and
// include_all_temporal to all of them too (C18 c).
func TestResolveIncludeAllTemporal(t *testing.T) {
	f := newFake(nil).serve("b", doc("b", ref("old", `temporal: {valid_until: "2020-01-01"}`))).serve("old", doc("old"))
	res := resolve(t, doc("hub", ref("b")), Options{Fetcher: f, Follow: FollowAll})
	if got := only(t, res, "old").State; got != StateInactiveWindow {
		t.Errorf("old: %s", got)
	}
	res = resolve(t, doc("hub", ref("b")), Options{Fetcher: f, Follow: FollowAll, IncludeAllTemporal: true})
	if got := only(t, res, "old").State; got != StateResolvedURL {
		t.Errorf("old with include_all_temporal: %s", got)
	}
	// "Today" is the UTC day of the caller's clock (C18 a): at 23:30 in
	// New York on the last day of the window, the UTC day is the next one.
	newYork := time.FixedZone("EST", -5*3600)
	late := time.Date(2020, 1, 1, 23, 30, 0, 0, newYork)
	res = resolve(t, doc("hub", ref("old", `temporal: {valid_until: "2020-01-01"}`)), Options{Fetcher: f, At: temporal.Day(late)})
	if got := only(t, res, "old").State; got != StateInactiveWindow {
		t.Errorf("old at %v: %s", late, got)
	}
}

// Rule: the limits have the values the specification recommends.
func TestDefaultLimits(t *testing.T) {
	got := Limits{}.withDefaults()
	want := Limits{MaxDepth: 5, MaxManifests: 50, MaxRequests: 100, MaxBytes: 1 << 20, MaxUnits: 10_000, FetchTimeout: 10 * time.Second, MaxEntries: 1000, Concurrency: 4}
	if got != want {
		t.Errorf("defaults: %+v", got)
	}
	if negative := (Limits{MaxDepth: -1, MaxBytes: -1, FetchTimeout: -1, Concurrency: -3, MaxRequests: -1}).withDefaults(); negative != want {
		t.Errorf("negative values: %+v", negative)
	}
	// The default follows MaxManifests, and does not overflow.
	if got := (Limits{MaxManifests: 7}).withDefaults().MaxRequests; got != 14 {
		t.Errorf("MaxRequests for 7 manifests: %d", got)
	}
	if got := (Limits{MaxManifests: math.MaxInt}).withDefaults().MaxRequests; got != math.MaxInt {
		t.Errorf("MaxRequests for the largest MaxManifests: %d", got)
	}
	if got := (Limits{MaxManifests: 7, MaxRequests: 3}).withDefaults().MaxRequests; got != 3 {
		t.Errorf("a MaxRequests that is set: %d", got)
	}
}

// Rule: a fetch error says its state, its cause and the error below it.
func TestFetchErrorText(t *testing.T) {
	below := errors.New("connection reset")
	e := &FetchError{State: StateFetchFailed, Cause: "http_503", Err: below}
	if e.Error() != "fetch_failed (http_503): connection reset" || !errors.Is(e, below) {
		t.Errorf("Error() = %q", e.Error())
	}
	if (&FetchError{State: StateNotFound}).Error() != "not_found" {
		t.Error("a bare state")
	}
}

// Rule: Resolve refuses bad arguments with a code, as Declare does.
func TestResolveRefusesBadArguments(t *testing.T) {
	m := parse(t, doc("hub", ref("a")))
	if _, err := Resolve(t.Context(), Primary{}, Options{At: day}); errorCode(err) != CodePrimaryMissing {
		t.Errorf("no manifest: %v", err)
	}
	if _, err := Resolve(t.Context(), Primary{Manifest: m}, Options{}); errorCode(err) != CodeInstantInvalid {
		t.Errorf("no instant: %v", err)
	}
	if _, err := Resolve(t.Context(), Primary{Manifest: m, URL: "http://hub.example/k.yaml"}, Options{At: day}); errorCode(err) != CodePrimaryURLInvalid {
		t.Errorf("primary url: %v", err)
	}
	for _, path := range []string{"../knowledge.yaml", "/etc/knowledge.yaml", "a\\knowledge.yaml"} {
		if _, err := Resolve(t.Context(), Primary{Manifest: m, Path: path}, Options{At: day}); errorCode(err) != CodePrimaryPathInvalid {
			t.Errorf("primary path %q: %v", path, err)
		}
	}
}

// Rule: already_resolved says that an entry was not read, not that its
// manifest is there. Two entries share a url and the one read of it fails:
// the second entry points at the failure, has no bytes and no units, and
// Holder says that no entry of the session has the manifest.
func TestAlreadyResolvedMayPointAtAFailure(t *testing.T) {
	shared := `url: "` + site("shared") + `"`
	primary := doc("hub", "{id: first, "+shared+"}", "{id: second, "+shared+"}", ref("fine"), `{id: third, url: "`+site("fine")+`"}`)

	f := newFake(map[string]answer{site("shared"): {status: 503}}).serve("fine", doc("fine"))
	res := resolve(t, primary, Options{Fetcher: f})
	want := "1 -1 first fetch_failed -1\n1 -1 second already_resolved 0\n1 -1 fine resolved_url -1\n1 -1 third already_resolved 2\n"
	if got := states(res); got != want {
		t.Fatalf("states:\n%s", got)
	}
	// One read of the shared url, and no second attempt for the entry that
	// points at the failure.
	if got := f.asked(); !slices.Equal(got, []string{site("fine"), site("fine") + ".sig", site("shared")}) {
		t.Errorf("requests: %v", got)
	}
	for _, id := range []string{"second", "third"} {
		s := only(t, res, id)
		if s.Units() != nil || s.Bytes() != nil || s.Manifest != nil || !s.Digest.IsZero() || s.State.Resolved() {
			t.Errorf("%s: an entry that was not read carries a manifest", id)
		}
	}
	for index, want := range []struct {
		holder   int
		resolved bool
	}{
		{0, false}, // first: its own read failed
		{0, false}, // second: points at the failure
		{2, true},  // fine: read
		{2, true},  // third: points at a manifest
	} {
		holder, resolved := res.Holder(index)
		if holder != want.holder || resolved != want.resolved {
			t.Errorf("Holder(%d) = %d, %v; want %d, %v", index, holder, resolved, want.holder, want.resolved)
		}
	}
	if got := res.Sources[0].Cause; got != "http_503" {
		t.Errorf("the holder says why: cause %q", got)
	}
	for _, index := range []int{-1, -7, len(res.Sources), 1 << 30} {
		if holder, resolved := res.Holder(index); holder != PrimaryIndex || resolved {
			t.Errorf("Holder(%d) = %d, %v", index, holder, resolved)
		}
	}
}

// Rule: Holder follows a cycle to the manifest that is already held: the
// primary manifest, or the ancestor the entry names.
func TestHolderOfACycle(t *testing.T) {
	f := newFake(nil)
	f.serve("b", doc("b", ref("c"), `{id: home, url: "`+site("hub")+`"}`))
	f.serve("c", doc("c", ref("b"), ref("mirror-of-hub")))
	f.remote[site("mirror-of-hub")] = answer{body: doc("hub", ref("b"))}
	res := resolve(t, doc("hub", ref("b")), Options{Fetcher: f, Follow: FollowAll})
	want := "1 -1 b resolved_url -1\n2 0 c resolved_url -1\n2 0 home cycle -1\n3 1 b cycle 0\n3 1 mirror-of-hub cycle -1\n"
	if got := states(res); got != want {
		t.Fatalf("states:\n%s", got)
	}
	for index, want := range []struct {
		holder   int
		resolved bool
	}{{0, true}, {1, true}, {PrimaryIndex, true}, {0, true}, {PrimaryIndex, true}} {
		if holder, resolved := res.Holder(index); holder != want.holder || resolved != want.resolved {
			t.Errorf("Holder(%d) = %d, %v; want %d, %v", index, holder, resolved, want.holder, want.resolved)
		}
	}
	// The source that read the primary manifest's own bytes is not a second
	// copy of its units.
	if s := only(t, res, "mirror-of-hub"); s.Units() != nil || s.Manifest != nil {
		t.Error("a cycle carries units")
	}
}

// Rule: one number bounds the requests of a session, the requests for
// signature envelopes included. With the default it is twice the manifest
// limit, so it never refuses what the manifest limit allows.
func TestRequestLimitIncludesEnvelopes(t *testing.T) {
	var entries []string
	f := newFake(nil)
	for i := range 9 {
		name := fmt.Sprintf("m%d", i)
		entries = append(entries, ref(name))
		f.serve(name, doc(name))
	}
	res := resolve(t, doc("hub", entries...), Options{Fetcher: f, Limits: Limits{MaxManifests: 5}})
	if res.Read != 5 || res.Requests != 10 || len(f.asked()) != 10 {
		t.Fatalf("5 manifests: read %d, %d requests counted, %d made", res.Read, res.Requests, len(f.asked()))
	}
	for i := range res.Sources {
		s := &res.Sources[i]
		if s.State == StateLimitCount && s.Cause != "" {
			t.Errorf("%s: refused by the manifest limit with the cause %q", s.Entry.ID, s.Cause)
		}
	}

	// A lower number is kept: a manifest is read only when its envelope
	// can be asked for too. Seven requests are three manifests with their
	// envelopes; the seventh request is never made.
	f = newFake(f.remote)
	res = resolve(t, doc("hub", entries...), Options{Fetcher: f, Limits: Limits{MaxRequests: 7}})
	counts := res.Counts()
	if counts[StateResolvedURL] != 3 || counts[StateLimitCount] != 6 || res.Requests != 6 || len(f.asked()) != 6 {
		t.Fatalf("7 requests: %v, %d requests counted, %d made", counts, res.Requests, len(f.asked()))
	}
	for i := range res.Sources {
		s := &res.Sources[i]
		if resolved := i < 3; resolved != s.State.Resolved() {
			t.Errorf("%s: %s; the first three in declaration order are read", s.Entry.ID, s.State)
		}
		if s.State == StateLimitCount && s.Cause != CauseLimitRequests {
			t.Errorf("%s: cause %q", s.Entry.ID, s.Cause)
		}
	}
	for _, id := range []string{"m0", "m1", "m2"} {
		if s := only(t, res, id); s.SignatureState != SignatureAbsent {
			t.Errorf("%s: the envelope was not asked for: %s", id, s.SignatureState)
		}
	}

	// One request is not enough for any source.
	f = newFake(f.remote)
	res = resolve(t, doc("hub", entries...), Options{Fetcher: f, Limits: Limits{MaxRequests: 1}})
	if got := res.Counts()[StateLimitCount]; got != 9 || len(f.asked()) != 0 || res.Requests != 0 {
		t.Errorf("1 request: %d over the limit, %d made", got, len(f.asked()))
	}
}

// Rule: requests a source was given and did not use go back to the session
// when its level has been read: a mirror costs none, and a fetch that fails
// costs one.
func TestRequestLimitGivesBackWhatWasNotUsed(t *testing.T) {
	root := tree(t, map[string]string{
		"mirrors/local.yaml": doc("local", ref("below-local")),
	})
	f := newFake(nil)
	f.serve("below-local", doc("below-local"))
	f.serve("below-gone", doc("below-gone"))
	f.serve("last", doc("last"))
	primary := doc("hub", ref("local", `local_mirror: "./mirrors/local.yaml"`), ref("gone"), ref("third"))
	// Level 1 with four requests: local and gone are given two each, and
	// third is refused. local uses none and gone uses one (a 404, so no
	// envelope): three come back. Level 2 can read one source.
	res := resolve(t, primary, Options{Root: root, Fetcher: f, Follow: FollowAll, Limits: Limits{MaxRequests: 4}})
	want := "1 -1 local resolved_mirror -1\n1 -1 gone not_found -1\n1 -1 third limit_count -1\n2 0 below-local resolved_url -1\n"
	if got := states(res); got != want {
		t.Fatalf("states:\n%s", got)
	}
	if got := f.asked(); !slices.Equal(got, []string{site("below-local"), site("below-local") + ".sig", site("gone")}) {
		t.Errorf("requests: %v", got)
	}
	if res.Requests != 3 || res.Read != 3 {
		t.Errorf("%d requests, %d read", res.Requests, res.Read)
	}
}

// Rule: whatever the graph and the limit, a session never makes more
// requests than Limits.MaxRequests, and Result.Requests is the number made.
func TestRequestLimitHolds(t *testing.T) {
	build := func() *fake {
		f := newFake(map[string]answer{
			site("slowsig") + ".sig": {status: 500},
			site("moved"):            {redirect: site("shared")},
		})
		f.serve("a", doc("a", ref("shared"), ref("a1"), ref("moved")))
		f.serve("b", doc("b", ref("shared"), ref("b1"), `{id: back, url: "`+site("hub")+`"}`))
		f.serve("c", doc("c", ref("c1"), ref("slowsig"), ref("a")))
		f.serve("shared", doc("shared", ref("deep")))
		for _, name := range []string{"a1", "b1", "c1", "deep", "slowsig"} {
			f.serve(name, doc(name))
		}
		f.remote[site("broken")] = answer{body: "]["}
		return f
	}
	primary := doc("hub", ref("a"), ref("gone"), ref("b"), ref("broken"), ref("c"))
	for limit := 1; limit <= 30; limit++ {
		f := build()
		res := resolve(t, primary, Options{Fetcher: f, Follow: FollowAll, Limits: Limits{MaxRequests: limit}})
		made := len(f.asked())
		if made > limit || res.Requests != made {
			t.Errorf("limit %d: %d requests made, %d counted", limit, made, res.Requests)
		}
		if limit >= 24 && res.Counts()[StateLimitCount] != 0 {
			t.Errorf("limit %d: an entry was refused in a graph of 12 reads", limit)
		}
	}
}
