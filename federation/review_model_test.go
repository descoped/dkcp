package federation

import (
	"context"
	"fmt"
	"math/big"
	"math/rand/v2"
	"net/http"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

// This file is an independent model of a federation session, written for a
// review from SPEC §3.6, §14.3, §16.2a and §16.4 and from the decisions FD1
// to FD18 of docs/spec-findings.md. It works on its own small description of
// a set of manifests and never on the types of the package, and it is
// compared with Resolve on generated sessions.

// modelEntry describes one manifests entry.
type modelEntry struct {
	id, url string // as written
	target  string // the site the url names, "" for a url that is refused
	refusal State  // the state of a refused url
	window  bool
	from    string // "", a date or unreadable text
	until   string
	next    string // superseded_by
	context []string
	archive bool
	mirror  string
	pin     string
	policy  string
}

type modelDoc struct {
	project, version string
	units            int
	entries          []modelEntry
}

// modelPage is what a site or a file holds.
type modelPage struct {
	doc      *modelDoc
	body     string // when doc is nil and status is 200
	status   int
	redirect string // the site the request ends at
	primary  bool   // the bytes of the primary manifest
}

type modelSession struct {
	hub    modelDoc
	sites  map[string]modelPage
	files  map[string]modelPage
	follow map[string]bool // by project
	env    string
	skip   bool // archives
	pins   bool // enforced
	all    bool // include_all_temporal
	lim    Limits
}

const modelToday = "2026-01-01"

func (d *modelDoc) yaml() string {
	var b strings.Builder
	fmt.Fprintf(&b, "kcp_version: \"0.34\"\nproject: %s\nversion: %q\n", d.project, d.version)
	if len(d.entries) > 0 {
		b.WriteString("manifests:\n")
	}
	for _, e := range d.entries {
		fmt.Fprintf(&b, "  - id: %q\n    url: %q\n", e.id, e.url)
		if e.window {
			b.WriteString("    temporal:\n      note: x\n")
			for _, f := range [][2]string{{"valid_from", e.from}, {"valid_until", e.until}, {"superseded_by", e.next}} {
				if f[1] != "" {
					fmt.Fprintf(&b, "      %s: %q\n", f[0], f[1])
				}
			}
		}
		if e.context != nil {
			fmt.Fprintf(&b, "    context: [%s]\n", strings.Join(e.context, ", "))
		}
		if e.archive {
			b.WriteString("    relationship: archive\n")
		}
		for _, f := range [][2]string{{"local_mirror", e.mirror}, {"version_pin", e.pin}, {"version_policy", e.policy}} {
			if f[1] != "" {
				fmt.Fprintf(&b, "    %s: %q\n", f[0], f[1])
			}
		}
	}
	b.WriteString("units:\n")
	for i := range d.units {
		fmt.Fprintf(&b, "  - {id: %s-%d, path: a.md, intent: \"what\", scope: global, audience: [agent]}\n", d.project, i)
	}
	return b.String()
}

// holds is SPEC.md:811-813 for dates; ISO dates order as text.
func (e *modelEntry) holds() bool {
	date := regexp.MustCompile(`^\d{4}-\d\d-\d\d$`)
	for _, v := range []string{e.from, e.until} {
		if v != "" && !date.MatchString(v) {
			return false
		}
	}
	return !e.window || ((e.from == "" || e.from <= modelToday) && (e.until == "" || e.until >= modelToday))
}

type modelSource struct {
	depth, parent, sameAs int
	id                    string
	state                 State
	pin                   PinCode
	units                 int
	site                  string // the site the entry names
	final                 string // the site or file the bytes came from
}

type modelResult struct {
	sources              []modelSource
	omitted, read, asked int
	requests             []string
	known                string // a defect of the review the session runs into
	doc                  map[int]*modelDoc
	local                map[int]string // index -> directory of the mirror
	chain                func(int) []int
	visited              map[string]int
}

// run is the model. One queue of (parent, entry) pairs is worked level by
// level; everything is decided from the lists built so far.
func (s *modelSession) run() *modelResult {
	r := &modelResult{doc: map[int]*modelDoc{-1: &s.hub}, local: map[int]string{-1: "."}, visited: map[string]int{"hub": -1}}
	r.chain = func(i int) []int {
		out := []int{-1}
		for ; i != -1; i = r.sources[i].parent {
			out = append(out, i)
		}
		return out
	}
	parents := []int{-1}
	for depth := 1; len(parents) > 0; depth++ {
		start := len(r.sources)
		var reads []int
		type decl struct {
			parent int
			e      *modelEntry
		}
		declared := map[int]decl{}
		budget := s.lim.MaxRequests - r.asked
		for _, p := range parents {
			d := r.doc[p]
			for i := range d.entries {
				e := &d.entries[i]
				if len(r.sources) == s.lim.MaxEntries {
					r.omitted++
					for j := range d.entries[:i] {
						if next := d.entries[j].next; next != "" && next == e.id {
							r.known = "R6"
						}
					}
					continue
				}
				src := modelSource{depth: depth, parent: p, sameAs: -1, id: e.id, site: e.target}
				src.state = s.static(d, i)
				held, seen := r.visited[e.target]
				followed := p == -1 || s.follow[d.project]
				switch {
				case src.state != "":
				case p == -1 && e.target == "hub":
					src.state = StateCycle
				case depth > s.lim.MaxDepth:
					src.state = StateLimitDepth
				case !followed:
					src.state = StateNotFollowed
				case seen && slices.Contains(r.chain(p), held):
					src.state, src.sameAs = StateCycle, held
				case seen:
					src.state, src.sameAs = StateAlreadyResolved, held
					if e.pin != "" || (held >= 0 && r.sources[held].state == StatePinNotSatisfied) {
						r.known = "R4"
					}
				case r.read == s.lim.MaxManifests, budget < 2:
					src.state = StateLimitCount
				default:
					budget -= 2
					r.read++
					r.visited[e.target] = len(r.sources)
					reads = append(reads, len(r.sources))
				}
				declared[len(r.sources)] = decl{p, e}
				r.sources = append(r.sources, src)
			}
		}
		// Pins of entries that share a url inside this level are judged on
		// the read of the first.
		parents = nil
		for _, i := range reads {
			src, d := &r.sources[i], declared[i]
			s.readOne(r, i, d.e, d.parent)
			for j := start; j < len(r.sources); j++ {
				if r.sources[j].sameAs == i && src.state == StatePinNotSatisfied {
					r.known = "R4"
				}
			}
		}
		for _, i := range reads {
			src := &r.sources[i]
			if src.final != "" && src.final != src.site && r.local[i] == "" {
				held, seen := r.visited[src.final]
				if !seen {
					r.visited[src.final] = i
				} else if held < start && src.state != StateCycle {
					r.known = "R5"
				}
			}
			if src.state.Resolved() {
				parents = append(parents, i)
			}
		}
	}
	sort.Strings(r.requests)
	return r
}

// static gives the state decided from the block alone, "" when none is.
func (s *modelSession) static(d *modelDoc, i int) State {
	e := &d.entries[i]
	if !regexp.MustCompile(`^[a-z0-9.\-]+$`).MatchString(e.id) {
		return StateIDInvalid
	}
	if e.refusal != "" {
		return e.refusal
	}
	byID := func(id string) int {
		return slices.IndexFunc(d.entries, func(o modelEntry) bool { return o.id == id })
	}
	if byID(e.id) != i {
		return StateDuplicateID
	}
	if !s.all {
		if !e.holds() {
			return StateInactiveWindow
		}
		if e.next != "" {
			if j := byID(e.next); j >= 0 && d.entries[j].holds() {
				return StateInactiveSuperseded
			}
		}
	}
	if s.env != "" && e.context != nil && !slices.Contains(e.context, s.env) {
		return StateSkippedContext
	}
	if s.skip && e.archive {
		return StateSkippedArchive
	}
	return ""
}

func (s *modelSession) readOne(r *modelResult, i int, e *modelEntry, parent int) {
	src := &r.sources[i]
	page, state, dir := modelPage{}, StateResolvedURL, ""
	if from, ok := r.local[parent]; ok && from != "" && e.mirror != "" {
		name := e.mirror
		if from != "." {
			name = from + "/" + e.mirror
		}
		if file, exists := s.files[name]; exists {
			page, state, dir = file, StateResolvedMirror, "."
			if k := strings.LastIndexByte(name, '/'); k >= 0 {
				dir = name[:k]
			}
			r.local[i] = dir
		}
	}
	if state == StateResolvedURL {
		at := e.target
		r.asked++
		r.requests = append(r.requests, site(at))
		page = s.sites[at]
		if page.redirect != "" {
			at = page.redirect
			page = s.sites[at]
		}
		switch page.status {
		case 200:
		case 404, 410, 0:
			src.state = StateNotFound
			return
		case 401, 403:
			src.state = StateUnauthorized
			return
		default:
			src.state = StateFetchFailed
			return
		}
		src.final = at
	}
	if page.primary {
		src.state = StateCycle
		return
	}
	if page.doc == nil {
		src.state = StateMalformed
		return
	}
	if page.doc.units > s.lim.MaxUnits {
		src.state = StateTooManyUnits
		return
	}
	src.pin = modelPin(e.pin, e.policy, page.doc.version, s.pins)
	if s.pins && src.pin != PinNone && src.pin != PinSatisfied {
		src.state = StatePinNotSatisfied
		return
	}
	src.state, src.units = state, page.doc.units
	r.doc[i] = page.doc
	if state == StateResolvedURL {
		r.asked++
		r.requests = append(r.requests, site(src.final)+".sig")
	}
}

// semverText is the regular expression semver.org suggests for a version.
var semverText = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-((?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*)(?:\.(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*))*))?(?:\+([0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*))?$`)

// modelOrder compares two versions by precedence with big integers.
func modelOrder(a, b []string) int {
	number := func(s string) *big.Int {
		if n, ok := new(big.Int).SetString(s, 10); ok && s[0] != '-' {
			return n
		}
		return nil
	}
	for i := 1; i <= 3; i++ {
		if c := number(a[i]).Cmp(number(b[i])); c != 0 {
			return c
		}
	}
	if a[4] == b[4] {
		return 0
	}
	if a[4] == "" {
		return 1
	}
	if b[4] == "" {
		return -1
	}
	x, y := strings.Split(a[4], "."), strings.Split(b[4], ".")
	for i := range min(len(x), len(y)) {
		if x[i] == y[i] {
			continue
		}
		n, m := number(x[i]), number(y[i])
		switch {
		case n != nil && m != nil:
			return n.Cmp(m)
		case n != nil:
			return -1
		case m != nil:
			return 1
		}
		return strings.Compare(x[i], y[i])
	}
	return len(x) - len(y)
}

func modelPin(pin, policy, version string, enforced bool) PinCode {
	if pin == "" {
		return PinNone
	}
	want, got := semverText.FindStringSubmatch(pin), semverText.FindStringSubmatch(version)
	if want == nil {
		return PinInvalid
	}
	if got == nil {
		return PinUnverifiable
	}
	holds := want[1] == got[1]
	switch {
	case policy == "minimum":
		holds = modelOrder(got, want) >= 0
	case policy == "exact", enforced && policy != "" && policy != "compatible":
		holds = modelOrder(got, want) == 0
	}
	if holds {
		return PinSatisfied
	}
	return PinNotSatisfied
}

// generate builds a session from a seed.
func generate(seed uint64) *modelSession {
	r := rand.New(rand.NewPCG(seed, 7))
	pick := func(of ...string) string { return of[r.IntN(len(of))] }
	names := []string{"a", "b", "c", "d", "e", "f"}[:2+r.IntN(5)]
	versions := []string{"1.0.0", "1.2.0", "2.0.0", "2.0.0-rc.1", "2.0.0-rc.1.2", "1.2.0+b1", "v2", ""}
	dates := []string{"", "", "", "2025-12-31", modelToday, "2026-01-02", "soon"}
	entries := func(n int) []modelEntry {
		var out []modelEntry
		for range n {
			to := pick(append([]string{"hub", "r0", "r1"}, names...)...)
			e := modelEntry{id: to, target: to, url: site(to)}
			switch r.IntN(12) {
			case 0:
				e.url = strings.Replace(e.url, "https://"+to, "HTTPS://"+strings.ToUpper(to), 1)
			case 1:
				e.url = strings.Replace(e.url, ".example/", ".example:443/", 1) + "#x"
			case 2:
				e.url, e.target, e.refusal = strings.Replace(e.url, "https", "http", 1), "", StateURLNotHTTPS
			case 3:
				e.url, e.target, e.refusal = pick("", "https:///x", "https://u@"+to+".example/", "https://a.example:0/"), "", StateURLInvalid
			}
			switch r.IntN(8) {
			case 0:
				e.id = pick("X", "", "a_b")
			case 1, 2:
				e.id = pick("p", "q", "s")
			}
			if r.IntN(4) == 0 {
				e.window, e.from, e.until, e.next = true, dates[r.IntN(len(dates))], dates[r.IntN(len(dates))], pick("", "", "a", "b", "p", "gone")
			}
			if r.IntN(6) == 0 {
				e.context = [][]string{{}, {"prod"}, {"dev", "prod"}, {"dev"}}[r.IntN(4)]
			}
			e.archive = r.IntN(8) == 0
			if r.IntN(4) == 0 {
				e.mirror = pick("m0.yaml", "sub/m1.yaml", "m2.yaml", "none.yaml")
			}
			if r.IntN(5) == 0 {
				e.pin, e.policy = versions[r.IntN(len(versions))], pick("", "exact", "minimum", "compatible", "exakt")
			}
			out = append(out, e)
		}
		return out
	}
	page := func(project string) modelPage {
		p := modelPage{status: 200}
		switch r.IntN(12) {
		case 0:
			p.status = []int{404, 410, 401, 403, 500, 304, 204}[r.IntN(7)]
		case 1:
			p.body = pick("- a\n", "a: [", "")
			return p
		}
		p.doc = &modelDoc{project: project, version: versions[r.IntN(len(versions))], units: 1 + r.IntN(4), entries: entries(r.IntN(5))}
		return p
	}
	s := &modelSession{
		hub:   modelDoc{project: "hub", version: "1.0.0", units: 1, entries: entries(1 + r.IntN(6))},
		sites: map[string]modelPage{"hub": {status: 200, primary: true}},
		files: map[string]modelPage{}, follow: map[string]bool{},
		env: pick("", "prod"), skip: r.IntN(3) == 0, pins: r.IntN(2) == 0, all: r.IntN(5) == 0,
		lim: Limits{MaxDepth: 1 + r.IntN(4), MaxManifests: 1 + r.IntN(8), MaxRequests: 1 + r.IntN(18), MaxUnits: 1 + r.IntN(4), MaxEntries: 1 + r.IntN(40)},
	}
	for _, n := range names {
		s.sites[n], s.follow[n] = page(n), r.IntN(4) > 0
	}
	for _, n := range []string{"r0", "r1"} {
		s.sites[n] = modelPage{redirect: pick(append([]string{"hub", "t"}, names...)...)}
	}
	s.sites["t"], s.follow["t"] = page("t"), true
	for i, n := range []string{"m0.yaml", "sub/m1.yaml", "m2.yaml", "sub/m0.yaml"} {
		project := fmt.Sprintf("file%d", i)
		p := page(project)
		if p.status == 200 && r.IntN(3) > 0 {
			s.files[n], s.follow[project] = p, r.IntN(4) > 0
		}
	}
	return s
}

// compareWithModel runs one generated session and reports the known defect
// it ran into, "" when it was compared.
func compareWithModel(t testing.TB, seed uint64) string {
	s := generate(seed)
	want := s.run()
	if want.known != "" {
		return want.known
	}
	text := func(p modelPage) string {
		switch {
		case p.primary:
			return s.hub.yaml()
		case p.doc != nil:
			return p.doc.yaml()
		}
		return p.body
	}
	files := map[string]string{}
	for name, p := range s.files {
		files[name] = text(p)
	}
	for _, concurrency := range []int{1, 5} {
		remote := map[string]answer{}
		for name, p := range s.sites {
			if p.redirect != "" {
				remote[site(name)] = answer{redirect: site(p.redirect)}
				continue
			}
			remote[site(name)] = answer{status: p.status, body: text(p)}
		}
		f := newFake(remote)
		f.gate = func(context.Context, string) {
			for range rand.IntN(4) {
				runtime.Gosched()
			}
		}
		lim := s.lim
		lim.Concurrency = concurrency
		o := Options{Fetcher: f, Root: tree(t, files), Environment: s.env, SkipArchive: s.skip, EnforcePins: s.pins, IncludeAllTemporal: s.all, Limits: lim,
			Follow: func(src Source) bool { return s.follow[src.Manifest.Project.Value()] }}
		got := resolve(t, s.hub.yaml(), o)
		var a, b strings.Builder
		for i := range got.Sources {
			g := &got.Sources[i]
			fmt.Fprintf(&a, "%d %d %q %s %d pin=%s units=%d\n", g.Depth, g.Parent, g.Entry.ID, g.State, g.SameAs, g.Pin.Code, len(g.Units()))
		}
		for _, w := range want.sources {
			fmt.Fprintf(&b, "%d %d %q %s %d pin=%s units=%d\n", w.depth, w.parent, w.id, w.state, w.sameAs, w.pin, w.units)
		}
		fmt.Fprintf(&a, "omitted %d read %d requests %d %v", got.Omitted, got.Read, got.Requests, f.asked())
		fmt.Fprintf(&b, "omitted %d read %d requests %d %v", want.omitted, want.read, want.asked, append([]string{}, want.requests...))
		if a.String() != b.String() {
			t.Fatalf("seed %d, concurrency %d, limits %+v\n%s\n--- package\n%s\n--- model\n%s", seed, concurrency, lim, s.hub.yaml(), a.String(), b.String())
		}
	}
	return ""
}

// Rule: Resolve gives the states, the counts and the requests the model
// gives, with one fetch at a time and with five.
func TestReviewModelOfASession(t *testing.T) {
	seen, reached := map[string]int{}, map[State]int{}
	for seed := range uint64(1500) {
		known := compareWithModel(t, seed)
		seen[known]++
		if known == "" {
			for _, src := range generate(seed).run().sources {
				reached[src.state]++
			}
		}
	}
	for _, state := range States() {
		switch state {
		case StateNotFetched, StateRefusedAddress, StateRefusedScheme, StateRefusedRedirects, StateRefusedTLS, StateTooLarge,
			StateTimedOut, StateCancelled, StateMirrorRefused, StateMirrorUnreadable:
			// Not in the model: they need a network, a clock or a file system.
		default:
			if reached[state] < 10 {
				t.Errorf("the sessions reach %s %d times only", state, reached[state])
			}
		}
	}
	t.Logf("sources by state: %v", reached)
	if seen[""] < 1200 {
		t.Fatalf("only %d sessions were compared: %v", seen[""], seen)
	}
	t.Logf("sessions by known defect: %v", seen)
}

func FuzzReviewModelOfASession(f *testing.F) {
	f.Add(uint64(1))
	f.Fuzz(func(t *testing.T, seed uint64) { compareWithModel(t, seed) })
}

// Rule: a pin has the outcome the model gives, for every pair of versions
// and every policy.
func TestReviewModelOfAPin(t *testing.T) {
	parts := []string{"1", "10", "9", "01", "99999999999999999999"}
	pres := []string{"", "-1", "-01", "-a", "-a.1", "-a.10", "-a.9", "-a.b", "--", "-a..b", "+01.a", "-a+b", "+", "-0a"}
	var versions []string
	for _, a := range parts {
		for _, b := range []string{"0", "10"} {
			for _, p := range pres {
				versions = append(versions, a+"."+b+".0"+p)
			}
		}
	}
	versions = append(versions, "1.0", "v1.0.0", " 1.0.0", "1.0.0 ", "1.0.0\n", "1.0.0.0", "١.0.0")
	for _, pin := range versions {
		for _, v := range versions {
			for _, policy := range []string{"", "exact", "minimum", "compatible", "Exact"} {
				p := Pin{Version: pin, Policy: policyOf(policy), Declared: policy}
				if got, want := CheckPin(p, v).Code, modelPin(pin, policy, v, false); got != want {
					t.Fatalf("pin %q policy %q version %q: %s, model %s", pin, policy, v, got, want)
				}
				if got, want := CheckPin(p.Enforced(), v).Code, modelPin(pin, policy, v, true); got != want {
					t.Fatalf("enforced pin %q policy %q version %q: %s, model %s", pin, policy, v, got, want)
				}
			}
		}
	}
}

// Rule: an identity is its own identity, names the same request, and starts
// with https and a host with no user information.
func FuzzReviewIdentity(f *testing.F) {
	for _, s := range []string{"https://a.example/k.yaml", "HTTPS://A.example:0443", "https://[::1]:8443/a b?x=%41#f", "https://ü.example/%2f?", "https://u@h/", "https://a%ff.example/"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		identity, state, _ := Identity(raw)
		if state != "" {
			if identity != "" {
				t.Fatalf("%q is refused with the identity %q", raw, identity)
			}
			return
		}
		if again, state, _ := Identity(identity); again != identity || state != "" {
			t.Fatalf("%q: identity %q has the identity %q (%s)", raw, identity, again, state)
		}
		req, err := http.NewRequest(http.MethodGet, identity, nil)
		if err != nil {
			t.Fatalf("%q: %q cannot be requested: %v", raw, identity, err)
		}
		if req.URL.Scheme != "https" || req.URL.User != nil || req.URL.Host == "" || req.URL.Fragment != "" {
			t.Fatalf("%q: %q", raw, identity)
		}
		if _, after, _ := strings.Cut(identity[len("https://"):], "/"); "/"+after != req.URL.RequestURI() {
			t.Fatalf("%q: the request is for %q, the identity is %q", raw, req.URL.RequestURI(), identity)
		}
	})
}

// Rule: the model of a pin gives the expected value of every vector, so the
// vectors and the model, both written by hand, agree without the package.
func TestReviewModelAgreesWithThePinVectors(t *testing.T) {
	var file struct {
		Vectors []struct {
			Name     string  `json:"name"`
			Pin      string  `json:"pin"`
			Policy   *string `json:"policy"`
			Version  *string `json:"version"`
			Enforced bool    `json:"enforced"`
			Result   string  `json:"result"`
		} `json:"vectors"`
	}
	readVectors(t, "version-pin.json", &file)
	text := func(s *string) string {
		if s == nil {
			return ""
		}
		return *s
	}
	names := map[PinCode]string{PinSatisfied: "satisfied", PinNotSatisfied: "not_satisfied", PinInvalid: "pin_invalid", PinUnverifiable: "unverifiable"}
	for _, v := range file.Vectors {
		if got := names[modelPin(v.Pin, text(v.Policy), text(v.Version), v.Enforced)]; got != v.Result {
			t.Errorf("%s: the model gives %s, the vector %s", v.Name, got, v.Result)
		}
	}
	if len(file.Vectors) != wantPinVectors {
		t.Errorf("%d vectors", len(file.Vectors))
	}
}

// The tests below pass. Each pins a rule that a planted defect broke
// without failing any earlier test.

// Rule: a manifest with an error of the parser is malformed, also when a
// model could be built: here a unit path that leaves the directory.
func TestReviewModelParserErrorIsMalformed(t *testing.T) {
	f := newFake(nil).serve("a", strings.Replace(doc("a"), "docs/a.md", "../../a.md", 1))
	if got := only(t, resolve(t, doc("hub", ref("a")), Options{Fetcher: f}), "a"); got.State != StateMalformed || got.Cause != "path_escapes_root" {
		t.Errorf("a: %s (%s)", got.State, got.Cause)
	}
}

// Rule: the unit limit counts the units as written, a repeated id included.
func TestReviewModelUnitLimitCountsRepeatedIDs(t *testing.T) {
	unit := "  - {id: u, path: a.md, intent: what}\n"
	f := newFake(nil).serve("two", "project: a\nunits:\n"+unit+unit).serve("three", "project: b\nunits:\n"+unit+unit+unit)
	res := resolve(t, doc("hub", ref("two"), ref("three")), Options{Fetcher: f, Limits: Limits{MaxUnits: 2}})
	if a, b := only(t, res, "two").State, only(t, res, "three").State; a != StateResolvedURL || b != StateTooManyUnits {
		t.Errorf("two units: %s, three: %s", a, b)
	}
}

// Rule: a bound that is not text is never active, like one that is no date.
func TestReviewModelBoundThatIsNotText(t *testing.T) {
	for _, bound := range []string{"valid_from: [2020-01-01]", "valid_until: {day: 2030-01-01}"} {
		d, err := Declare(parse(t, doc("hub", ref("a", "temporal: {"+bound+"}"))), DeclareOptions{At: day})
		if err != nil || d.Entries[0].State != StateInactiveWindow {
			t.Errorf("%s: %s, %v", bound, d.Entries[0].State, err)
		}
	}
}

// Rule: Follow is not asked about a source whose entries are past the depth
// limit ("asked only where its answer matters").
func TestReviewModelFollowIsNotAskedPastTheDepth(t *testing.T) {
	f := newFake(nil).serve("a", doc("a", ref("b"))).serve("b", doc("b", ref("c")))
	var asked []string
	resolve(t, doc("hub", ref("a")), Options{Fetcher: f, Limits: Limits{MaxDepth: 2},
		Follow: func(s Source) bool { asked = append(asked, s.Entry.ID); return true }})
	if !slices.Equal(asked, []string{"a"}) {
		t.Errorf("Follow was asked about %v", asked)
	}
}

// Rule: a body over the limit of the request is refused by the fetcher, with
// and without a declared length.
func TestReviewModelFetcherKeepsTheLimitOfTheRequest(t *testing.T) {
	s := newSite(t, nil, func(_ *testSite, mux *http.ServeMux) {
		serve(mux, "/declared", "0123456789")
		mux.HandleFunc("/chunked", func(w http.ResponseWriter, _ *http.Request) {
			w.(http.Flusher).Flush()
			fmt.Fprint(w, "0123456789")
		})
	})
	f := loopbackFetcher(t, s.Server)
	for _, path := range []string{"/declared", "/chunked"} {
		if resp, err := f.Fetch(t.Context(), Request{URL: s.at(path), MaxBytes: 10}); err != nil || len(resp.Body) != 10 {
			t.Errorf("%s at the limit: %v", path, err)
		}
		_, err := f.Fetch(t.Context(), Request{URL: s.at(path), MaxBytes: 9})
		if e, ok := err.(*FetchError); !ok || e.State != StateTooLarge {
			t.Errorf("%s over the limit: %v", path, err)
		}
	}
}

// Rule: NewHTTPFetcher passes on the timeout and the number of redirects.
// That it passes on MaxBytes cannot be seen without a public server.
func TestReviewModelFetchOptionsAreUsed(t *testing.T) {
	f := NewHTTPFetcher(FetchOptions{Timeout: 3 * time.Second, MaxRedirects: 7})
	defer f.Close()
	if f.timeout != 3*time.Second || f.client.Timeout != 3*time.Second {
		t.Errorf("timeout %v, client %v", f.timeout, f.client.Timeout)
	}
	req, err := http.NewRequest(http.MethodGet, site("a"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.client.CheckRedirect(req, make([]*http.Request, 7)); err != nil {
		t.Errorf("the seventh redirect: %v", err)
	}
	if err := f.client.CheckRedirect(req, make([]*http.Request, 8)); err == nil {
		t.Error("the eighth redirect is followed")
	}
}

// Rule: only a 404 and a 410 say that there is no envelope (FD8).
func TestReviewModelEnvelopeStatus(t *testing.T) {
	for status, want := range map[int]SignatureState{
		200: SignatureFound, 404: SignatureAbsent, 410: SignatureAbsent,
		401: SignatureUnavailable, 403: SignatureUnavailable, 204: SignatureUnavailable, 304: SignatureUnavailable, 500: SignatureUnavailable,
	} {
		f := newFake(nil).serve("a", doc("a"))
		f.remote[site("a")+".sig"] = answer{status: status, body: "envelope"}
		got := only(t, resolve(t, doc("hub", ref("a")), Options{Fetcher: f}), "a")
		if got.State != StateResolvedURL || got.SignatureState != want {
			t.Errorf("status %d for the envelope: %s, %s; want %s", status, got.State, got.SignatureState, want)
		}
	}
}
