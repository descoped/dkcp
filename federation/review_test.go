package federation

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/federation/netguard"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/validate"
)

// The tests of this file pin the fixes of the findings R1 to R14 and R18 of
// docs/findings-inbox/federation-review.md. Each names its finding.

// R1. SPEC §7 (SPEC.md:3695-3700): a file with no project, or with no units
// or an empty units list, is not a manifest. A server that answers 200 with
// something else must not read as a source that has no units. The rules are
// those of package validate, and so are the codes.
func TestReviewAnAnswerThatIsNotAManifestIsMalformed(t *testing.T) {
	cases := []struct {
		body string
		code diag.Code
	}{
		{"{}", diag.ProjectMissing},
		{`{"error": "not found"}`, diag.ProjectMissing},
		{"status: ok\n", diag.ProjectMissing},
		{"units:\n  - {id: a, path: a.md, intent: what}\n", diag.ProjectMissing},
		{"project: \"  \"\nunits:\n  - {id: a, path: a.md, intent: what}\n", diag.ProjectMissing},
		{"project: [a]\nunits:\n  - {id: a, path: a.md, intent: what}\n", diag.ProjectMissing},
		{"project: a\n", diag.UnitsMissing},
		{"project: a\nunits: later\n", diag.UnitsMissing},
		{"project: a\nunits: later\ncomposition: {includes: [{source: b.yaml}]}\n", diag.UnitsMissing},
		{"project: a\nunits: []\n", diag.UnitsEmpty},
		{"project: a\nunits: []\ncomposition: {includes: []}\n", diag.UnitsEmpty},
		{"project: a\nunits: [a.md, b.md]\n", diag.ListEntryMalformed},
		// A manifest that takes its units from includes may have none (K18).
		{"project: a\ncomposition: {includes: [{source: b.yaml}]}\n", ""},
		{"project: a\nunits: []\ncomposition: {includes: [{source: b.yaml}]}\n", ""},
		{doc("a"), ""},
	}
	required := map[diag.Code]bool{diag.ProjectMissing: true, diag.UnitsMissing: true, diag.UnitsEmpty: true, diag.ListEntryMalformed: true}
	for _, c := range cases {
		f := newFake(nil).serve("a", c.body)
		fetched := only(t, resolve(t, doc("hub", ref("a")), Options{Fetcher: f}), "a")
		root := tree(t, map[string]string{"a.yaml": c.body})
		mirrored := only(t, resolve(t, doc("hub", ref("a", "local_mirror: a.yaml")), Options{Root: root}), "a")
		for _, got := range []*Source{fetched, mirrored} {
			if c.code == "" {
				if !got.State.Resolved() {
					t.Errorf("%q: %s (%s), want a resolved source", c.body, got.State, got.Cause)
				}
				continue
			}
			if got.State != StateMalformed || got.Cause != string(c.code) || got.Manifest != nil || !diag.Has(got.Diagnostics, c.code) {
				t.Errorf("%q: %s (%s), want %s (%s) and the diagnostic", c.body, got.State, got.Cause, StateMalformed, c.code)
			}
		}
		// The validator says the same about the same document.
		m, _ := manifest.Parse([]byte(c.body), document.Limits{})
		var first diag.Code
		for _, d := range validate.Validate(m, validate.Options{}) {
			if required[d.Code] && (d.Path == "" || d.Path == "project" || strings.HasPrefix(d.Path, "units")) {
				first = d.Code
				break
			}
		}
		if first != c.code {
			t.Errorf("%q: validate reports %q first, federation %q", c.body, first, c.code)
		}
	}
}

// R2 and R3. A version_pin or a version_policy that was written and is not
// text, or is empty, is not the absence of one: what the author expects of
// the manifest is not known. The entry fails with the code of the field and
// is not fetched, whether pins are enforced or not. A text that can be read
// keeps the reading of the specification (FD5, FD6), and null is the absence
// of a value.
func TestReviewUnreadablePinFailsTheEntry(t *testing.T) {
	const pin, policy = "version_pin: \"1.0.0\"", "version_policy: exact"
	cases := []struct {
		fields []string
		cause  string // "" for an entry that is read
	}{
		{[]string{`version_pin: ["1.0.0"]`, policy}, CausePinUnreadable},
		{[]string{`version_pin: {exact: "1.0.0"}`}, CausePinUnreadable},
		{[]string{`version_pin: ""`, policy}, CausePinUnreadable},
		{[]string{`version_pin: "  "`}, CausePinUnreadable},
		{[]string{pin, `version_policy: ""`}, CausePolicyUnreadable},
		{[]string{pin, `version_policy: " "`}, CausePolicyUnreadable},
		{[]string{pin, `version_policy: [exact]`}, CausePolicyUnreadable},
		{[]string{pin, `version_policy: {is: exact}`}, CausePolicyUnreadable},
		{[]string{`version_policy: ""`}, CausePolicyUnreadable},
		{[]string{pin, "version_policy: null"}, ""},
		{[]string{"version_pin: null", policy}, ""},
		{[]string{pin, "version_policy: exakt"}, ""},
	}
	for _, c := range cases {
		for _, enforce := range []bool{false, true} {
			f := newFake(nil).serve("a", doc("a"))
			got := only(t, resolve(t, doc("hub", ref("a", c.fields...)), Options{Fetcher: f, EnforcePins: enforce}), "a")
			if c.cause == "" {
				if got.State != StateResolvedURL {
					t.Errorf("%v, enforced %v: %s (%s)", c.fields, enforce, got.State, got.Cause)
				}
				continue
			}
			if got.State != StateEntryMalformed || got.Cause != c.cause || len(f.asked()) != 0 {
				t.Errorf("%v, enforced %v: %s (%s) after the requests %v, want %s (%s) and none",
					c.fields, enforce, got.State, got.Cause, f.asked(), StateEntryMalformed, c.cause)
			}
		}
	}
}

// R4. SPEC.md:1028: a pin is a statement of one entry, and it is compared
// when it is present. An entry that shares its url with an earlier one has a
// pin of its own, which is reported there. Without enforcement nothing else
// changes; with it, the manifest is withheld from every entry that names it.
func TestReviewPinsOfASharedManifest(t *testing.T) {
	f := newFake(nil).serve("a", doc("a", ref("below"))).serve("below", doc("below")).
		serve("b", doc("b", `{id: deep, url: "`+site("a")+`", version_pin: "9.0.0"}`))
	pinned := `{id: pinned, url: "` + site("a") + `", version_pin: "9.0.0"}`
	holds := `{id: holds, url: "` + site("a") + `", version_pin: "1.0.0"}`

	res := resolve(t, doc("hub", ref("a"), pinned, holds, ref("b")), Options{Fetcher: f, Follow: FollowAll})
	for id, want := range map[string]struct {
		state State
		pin   PinCode
	}{
		"a": {StateResolvedURL, PinNone}, "pinned": {StateAlreadyResolved, PinNotSatisfied}, "holds": {StateAlreadyResolved, PinSatisfied},
		"b": {StateResolvedURL, PinNone}, "deep": {StateAlreadyResolved, PinNotSatisfied}, "below": {StateResolvedURL, PinNone},
	} {
		if got := only(t, res, id); got.State != want.state || got.Pin.Code != want.pin {
			t.Errorf("%s: %s with the pin %q, want %s with %q", id, got.State, got.Pin.Code, want.state, want.pin)
		}
	}
	if got := only(t, res, "pinned").Pin.Version; got != "1.0.0" {
		t.Errorf("pinned: compared with the version %q", got)
	}

	// Enforced, with the pin beside the entry: the manifest is judged once,
	// before its signature is asked for, and its own entries are not read.
	res = resolve(t, doc("hub", ref("a"), pinned, holds), Options{Fetcher: f, Follow: FollowAll, EnforcePins: true})
	for id, cause := range map[string]string{"a": CausePinElsewhere, "pinned": string(PinNotSatisfied), "holds": CausePinElsewhere} {
		if got := only(t, res, id); got.State != StatePinNotSatisfied || got.Cause != cause || got.Manifest != nil || got.Units() != nil {
			t.Errorf("%s: %s (%s), want %s (%s) and no manifest", id, got.State, got.Cause, StatePinNotSatisfied, cause)
		}
	}
	if len(res.Sources) != 3 || res.Requests != 1 {
		t.Errorf("%d sources, %d requests, want 3 and 1:\n%s", len(res.Sources), res.Requests, states(res))
	}

	// Enforced, with the pin one level further down: the manifest is
	// withheld all the same. The source it declares was read by then.
	res = resolve(t, doc("hub", ref("a"), holds, ref("b")), Options{Fetcher: f, Follow: FollowAll, EnforcePins: true})
	for id, want := range map[string]State{
		"a": StatePinNotSatisfied, "holds": StatePinNotSatisfied, "deep": StatePinNotSatisfied, "b": StateResolvedURL, "below": StateResolvedURL,
	} {
		if got := only(t, res, id); got.State != want || got.State.Resolved() != (got.Manifest != nil) {
			t.Errorf("pin further down, %s: %s, want %s", id, got.State, want)
		}
	}
}

// R4. The pin of an entry that is not acted on does not count: nothing of
// an entry outside its window, or of one the caller does not follow, is
// used.
func TestReviewPinOfAnEntryNotActedOn(t *testing.T) {
	f := newFake(nil).serve("a", doc("a")).serve("b", doc("b", `{id: deep, url: "`+site("a")+`", version_pin: "9.0.0"}`))
	expired := `{id: expired, url: "` + site("a") + `", version_pin: "9.0.0", temporal: {valid_until: "2020-01-01"}}`
	res := resolve(t, doc("hub", expired, ref("a"), ref("b")), Options{Fetcher: f, EnforcePins: true})
	if got := only(t, res, "a"); got.State != StateResolvedURL {
		t.Errorf("a: %s (%s)", got.State, got.Cause)
	}
	if got := only(t, res, "deep"); got.State != StateNotFollowed || got.Pin.Code != PinNone {
		t.Errorf("deep: %s with the pin %q", got.State, got.Pin.Code)
	}
}

// R4. The pin of an entry that names an ancestor or the primary manifest is
// compared and reported too. It withholds the ancestor from the entry it was
// read for; the primary manifest is the caller's and is not withheld.
func TestReviewPinOfACycle(t *testing.T) {
	back := func(id, to string) string { return `{id: ` + id + `, url: "` + site(to) + `", version_pin: "9.0.0"}` }
	f := newFake(nil).serve("a", doc("a", ref("b"))).serve("b", doc("b", back("to-a", "a"), back("to-hub", "hub")))
	for _, enforce := range []bool{false, true} {
		res := resolve(t, doc("hub", ref("a"), back("self", "hub")), Options{Fetcher: f, Follow: FollowAll, EnforcePins: enforce})
		for _, id := range []string{"to-a", "to-hub", "self"} {
			if got := only(t, res, id); got.State != StateCycle || got.Pin.Code != PinNotSatisfied {
				t.Errorf("enforced %v, %s: %s with the pin %q", enforce, id, got.State, got.Pin.Code)
			}
		}
		want := StateResolvedURL
		if enforce {
			want = StatePinNotSatisfied
		}
		if got := only(t, res, "a"); got.State != want {
			t.Errorf("enforced %v, a: %s, want %s", enforce, got.State, want)
		}
		if got := only(t, res, "b"); got.State != StateResolvedURL {
			t.Errorf("enforced %v, b: %s", enforce, got.State)
		}
	}
}

// R4. Under EnforcePins the result does not depend on the order of the
// entries. Six entries lead to one manifest, two of them through a redirect
// and one from a level further down; every order of them, with every choice
// of the entry whose pin does not hold, gives each entry the same state,
// cause and pin.
func TestReviewPinsDoNotDependOnOrder(t *testing.T) {
	entry := func(id, to, pin string) string {
		return `{id: ` + id + `, url: "` + site(to) + `"` + pin + `}`
	}
	ids := []string{"plain", "holds", "again", "moved", "sub"}
	for _, bad := range []string{"", "plain", "holds", "again", "moved", "deep"} {
		pinOf := func(id string) string {
			switch id {
			case bad:
				return `, version_pin: "9.0.0"`
			case "holds":
				return `, version_pin: "1.0.0"`
			}
			return ""
		}
		f := newFake(nil).serve("a", doc("a", ref("below"))).serve("below", doc("below")).
			serve("sub", doc("sub", entry("deep", "a", pinOf("deep"))))
		f.remote[site("old")] = answer{redirect: site("a")}
		to := map[string]string{"plain": "a", "holds": "a", "again": "a", "moved": "old", "sub": "sub"}
		var first string
		permute(ids, func(order []string) {
			var entries []string
			for _, id := range order {
				entries = append(entries, entry(id, to[id], pinOf(id)))
			}
			res := resolve(t, doc("hub", entries...), Options{Fetcher: f, Follow: FollowAll, EnforcePins: true})
			var lines []string
			for i := range res.Sources {
				s := &res.Sources[i]
				state := string(s.State)
				if s.State == StateResolvedURL || s.State == StateAlreadyResolved {
					// Which entry holds a manifest that is not withheld is
					// decided by the order: the first one does (FD17).
					_, ok := res.Holder(i)
					state = fmt.Sprintf("usable %v", ok)
				}
				lines = append(lines, fmt.Sprintf("%s: %s (%s) pin %q", s.Entry.ID, state, s.Cause, s.Pin.Code))
			}
			sort.Strings(lines)
			// A source below a manifest is declared once, by its holder,
			// or twice when the manifest was read through a redirect too.
			got := strings.Join(slices.Compact(lines), "\n")
			if first == "" {
				first = got
			}
			if got != first {
				t.Fatalf("the pin of %q does not hold; the order %v gives\n%s\nand the first order\n%s", bad, order, got, first)
			}
			for i := range res.Sources {
				s := &res.Sources[i]
				named := s.Entry.ID != "sub" && s.Entry.ID != "below"
				if _, ok := res.Holder(i); named && ok != (bad == "") {
					t.Fatalf("the pin of %q does not hold; order %v: %s is usable: %v", bad, order, s.Entry.ID, ok)
				}
			}
		})
	}
}

// R4 and R5. An entry that redirects back to an ancestor is a cycle, also
// when a pin has withheld that ancestor by then.
func TestReviewRedirectToAWithheldAncestor(t *testing.T) {
	pinned := `{id: pinned, url: "` + site("a") + `", version_pin: "9.0.0"}`
	f := newFake(nil).serve("a", doc("a", ref("mid"), pinned)).serve("mid", doc("mid", ref("back")))
	f.remote[site("back")] = answer{redirect: site("a")}
	res := resolve(t, doc("hub", ref("a")), Options{Fetcher: f, Follow: FollowAll, EnforcePins: true})
	if got := only(t, res, "a"); got.State != StatePinNotSatisfied || got.Cause != CausePinElsewhere {
		t.Errorf("a: %s (%s)", got.State, got.Cause)
	}
	if got := only(t, res, "back"); got.State != StateCycle || got.SameAs != 0 || got.Manifest != nil {
		t.Errorf("back: %s, same as %d, want %s, same as 0", got.State, got.SameAs, StateCycle)
	}
}

// permute calls do with every order of the names.
func permute(names []string, do func([]string)) {
	var step func(done, left []string)
	step = func(done, left []string) {
		if len(left) == 0 {
			do(done)
			return
		}
		for i := range left {
			rest := append(append([]string{}, left[:i]...), left[i+1:]...)
			step(append(append([]string{}, done...), left[i]), rest)
		}
	}
	step(nil, names)
}

// R5. SPEC.md:940-942 and :4015-4017: a url that redirects to a manifest an
// earlier level already holds gives that manifest a second time. It is a
// cycle or already resolved, and has no units of its own. A later entry with
// the first url points at the source that holds the manifest.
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
		if got := &res.Sources[2]; got.State != c.state || got.SameAs != c.sameAs || len(got.Units()) != 0 || got.Manifest != nil {
			t.Errorf("a redirect to %s: %s, same as %d, %d units; want %s, same as %d, no units",
				c.name, got.State, got.SameAs, len(got.Units()), c.state, c.sameAs)
		}
	}
	// Further down, an entry with the url that redirects.
	f := newFake(nil).serve("x", doc("x")).serve("a", doc("a", ref("again"), ref("b"))).serve("b", doc("b", ref("again")))
	f.remote[site("again")] = answer{redirect: site("x")}
	res := resolve(t, doc("hub", ref("x"), ref("a")), Options{Fetcher: f, Follow: FollowAll})
	if got := &res.Sources[4]; got.State != StateAlreadyResolved || got.SameAs != 0 {
		t.Errorf("the redirecting url again: %s, same as %d", got.State, got.SameAs)
	}
	// A read that failed holds nothing: the redirect gives the only copy.
	n := 0
	f = newFake(nil).serve("a", doc("a", ref("again")))
	f.remote[site("x")] = answer{status: 500}
	f.remote[site("again")] = answer{body: doc("x"), final: site("x")}
	res = resolve(t, doc("hub", ref("x"), ref("a")), Options{Fetcher: f, Follow: FollowAll})
	for i := range res.Sources {
		if len(res.Sources[i].Units()) > 0 && res.Sources[i].Manifest.Project.Value() == "x" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d sources hold x, want the one that was read after the failure:\n%s", n, states(res))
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
// the parser left out, and a manifests value that is not a list, have no
// source, and are not the absence of a declaration: the result counts them,
// apart from the entries past a limit, for the primary manifest and for
// every resolved source, followed or not.
func TestReviewUnreadableEntriesAreCounted(t *testing.T) {
	f := newFake(nil).serve("a", doc("a"))
	lost := doc("hub", `"`+site("b")+`"`, ref("a"), "[]")
	res := resolve(t, lost, Options{Fetcher: f})
	if len(res.Sources) != 1 || res.Unreadable != 2 || res.Omitted != 0 {
		t.Errorf("two entries that are not mappings: %d sources, %d unreadable, %d omitted; want 1, 2, 0", len(res.Sources), res.Unreadable, res.Omitted)
	}
	notAList := strings.Replace(doc("sub"), "units:", "manifests: "+ref("b")+"\nunits:", 1)
	if res = resolve(t, notAList, Options{Fetcher: f}); len(res.Sources) != 0 || res.Unreadable != 1 {
		t.Errorf("manifests is a mapping: %d sources, %d unreadable; want 0 and 1", len(res.Sources), res.Unreadable)
	}
	f.serve("lost", lost).serve("sub", notAList)
	for _, follow := range []func(Source) bool{nil, FollowAll} {
		res = resolve(t, doc("top", ref("lost"), ref("sub")), Options{Fetcher: f, Follow: follow})
		if len(res.Sources) != 3 || res.Unreadable != 3 || res.Omitted != 0 {
			t.Errorf("fetched manifests: %d sources, %d unreadable, %d omitted; want 3, 3, 0", len(res.Sources), res.Unreadable, res.Omitted)
		}
	}
	// With no room left the entries are counted, each in its own number.
	res = resolve(t, doc("top", ref("lost"), ref("sub")), Options{Fetcher: f, Limits: Limits{MaxEntries: 2}})
	if len(res.Sources) != 2 || res.Unreadable != 3 || res.Omitted != 1 {
		t.Errorf("no room: %d sources, %d unreadable, %d omitted; want 2, 3, 1", len(res.Sources), res.Unreadable, res.Omitted)
	}
	d, err := Declare(parse(t, lost), DeclareOptions{At: day})
	if err != nil || len(d.Entries) != 1 || d.Unreadable != 2 {
		t.Errorf("Declare: %d entries, %d unreadable, %v", len(d.Entries), d.Unreadable, err)
	}
}

// R8. Rule R3: superseded_by can only exclude an entry. Written with a value
// that is empty or not text, it names a successor nobody can check, and the
// entry fails with a code. With the temporal filter off the field is not
// asked for, like the bounds of the window; a window that excludes the entry
// is the first reason.
func TestReviewUnreadableSuccessorFailsTheEntry(t *testing.T) {
	for _, value := range []string{"[new]", "{id: new}", `""`, `" "`} {
		m := parse(t, doc("hub",
			ref("old", "temporal: {superseded_by: "+value+"}"),
			ref("expired", `temporal: {valid_until: "2020-01-01", superseded_by: `+value+"}"),
			ref("new")))
		d, err := Declare(m, DeclareOptions{At: day})
		if err != nil {
			t.Fatal(err)
		}
		if e := d.Entries[0]; e.State != StateEntryMalformed || e.Cause != CauseSuccessorUnreadable {
			t.Errorf("superseded_by: %s: %s (%s), want %s (%s)", value, e.State, e.Cause, StateEntryMalformed, CauseSuccessorUnreadable)
		}
		if got := d.Entries[1].State; got != StateInactiveWindow {
			t.Errorf("superseded_by: %s outside the window: %s", value, got)
		}
		d, _ = Declare(m, DeclareOptions{IncludeAllTemporal: true})
		if got := d.Entries[0].State; got != StateActive {
			t.Errorf("superseded_by: %s with the filter off: %s", value, got)
		}
	}
	// null is the absence of a value.
	d, _ := Declare(parse(t, doc("hub", ref("old", "temporal: {superseded_by: null}"))), DeclareOptions{At: day})
	if got := d.Entries[0].State; got != StateActive {
		t.Errorf("superseded_by: null: %s", got)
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
// redirect net/http would name the URL it came from, query included, to the
// next host.
func TestReviewRedirectSendsNoReferrer(t *testing.T) {
	s := redirectSite(t, func(host string) string { return "https://" + host + "/k.yaml" })
	if _, err := loopbackFetcher(t, s.Server).Fetch(t.Context(), Request{URL: s.at("/from?key=secret")}); err != nil {
		t.Fatal(err)
	}
	if got := headerOf(s, "Referer"); len(got) != 0 {
		t.Errorf("the request after the redirect carries Referer: %q", got)
	}
}

// R10. FD3 refuses user information in a url and HTTPFetcher sends "no
// credentials". For a redirect to a URL with user information net/http would
// send it as an Authorization header. The redirect is refused.
func TestReviewRedirectWithUserInformationIsRefused(t *testing.T) {
	s := redirectSite(t, func(host string) string { return "https://name:word@" + host + "/k.yaml" })
	resp, err := loopbackFetcher(t, s.Server).Fetch(t.Context(), Request{URL: s.at("/from")})
	if got := headerOf(s, "Authorization"); len(got) != 0 {
		t.Errorf("the request after the redirect carries Authorization: %q", got)
	}
	if err == nil {
		t.Fatalf("the fetch succeeded with the final URL %s", resp.URL)
	}
	var f *FetchError
	if !errors.As(err, &f) || f.State != StateRefusedRedirects || f.Cause != netguard.CodeRedirectUserInformation {
		t.Errorf("%v, want %s (%s)", err, StateRefusedRedirects, netguard.CodeRedirectUserInformation)
	}
	if got := s.count("/k.yaml"); got != 0 {
		t.Errorf("the target was asked %d times", got)
	}
}

// R11. FD11 and rule R6: a body in a content coding is refused. The header
// is a list and may come in more than one line.
func TestReviewContentCodingInASecondLineIsRefused(t *testing.T) {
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
// it". With the largest limit, one more than the limit would be a negative
// number.
func TestReviewLargestLimitReadsTheBody(t *testing.T) {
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
			defer f.Close()
			_, err := f.Fetch(context.Background(), Request{URL: site("a")})
			var fe *FetchError
			if errors.As(err, &fe) && fe.Cause != CauseNoClient {
				t.Errorf("%s: %v, want the cause %s", name, err, CauseNoClient)
			}
			return err
		})
	}
	f := newFake(map[string]answer{site("a"): {err: (*FetchError)(nil)}})
	if got := only(t, resolve(t, doc("hub", ref("a")), Options{Fetcher: f}), "a"); got.State != StateFetchFailed {
		t.Errorf("a source whose fetcher returned a nil *FetchError: %s", got.State)
	}
}

// R14. FD7: a local_mirror that names no file is never read as "no mirror".
// An empty text was written, as an empty bound was (finding L10). Where a
// mirror is not consulted at all, as in a fetched manifest, an empty one
// changes nothing.
func TestReviewEmptyMirrorIsRefused(t *testing.T) {
	for _, value := range []string{`""`, `"  "`} {
		f := newFake(nil).serve("a", doc("a")).serve("sub", doc("sub", ref("b", "local_mirror: "+value))).serve("b", doc("b"))
		res := resolve(t, doc("hub", ref("a", "local_mirror: "+value)), Options{Fetcher: f, Root: tree(t, nil)})
		if got := only(t, res, "a"); got.State != StateMirrorRefused || got.Cause != CauseMirrorEmpty || len(f.asked()) != 0 {
			t.Errorf("local_mirror %s: %s (%s) after the requests %v, want %s (%s) and none", value, got.State, got.Cause, f.asked(), StateMirrorRefused, CauseMirrorEmpty)
		}
		res = resolve(t, doc("hub", ref("sub")), Options{Fetcher: f, Root: tree(t, nil), Follow: FollowAll})
		if got := only(t, res, "b"); got.State != StateResolvedURL || !got.MirrorIgnored {
			t.Errorf("local_mirror %s in a fetched manifest: %s, ignored %v", value, got.State, got.MirrorIgnored)
		}
	}
}

// R18. The includes of a federated manifest are not read (FD26), so the units
// they supply are missing from Source.Units. The source says so with a
// warning.
func TestReviewCompositionIsReported(t *testing.T) {
	with := func(composition string) string { return doc("a") + "composition: " + composition + "\n" }
	for body, want := range map[string]bool{
		with("{includes: [{source: b.yaml}]}"):                      true,
		with("{includes: b.yaml}"):                                  true,
		with("{includes: [b.yaml]}"):                                true,
		with("b.yaml"):                                              true,
		"project: a\ncomposition: {includes: [{source: b.yaml}]}\n": true,
		with("{includes: []}"):                                      false,
		with("{excludes: [{id: x}]}"):                               false,
		doc("a"):                                                    false,
	} {
		f := newFake(nil).serve("a", body)
		got := only(t, resolve(t, doc("hub", ref("a")), Options{Fetcher: f}), "a")
		if got.State != StateResolvedURL || diag.Has(got.Diagnostics, diag.FederationCompositionNotRead) != want {
			t.Errorf("%q: %s with the warnings %v, want the warning: %v", body, got.State, got.Diagnostics, want)
		}
		if diag.HasErrors(got.Diagnostics) {
			t.Errorf("%q: %v", body, got.Diagnostics)
		}
	}
}
