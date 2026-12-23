package conformance_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/federation"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/temporal"
	"github.com/descoped/dkcp/validate"
)

// The totals for the federation fixtures at spec tag v0.34.0: every YAML file
// of the validation families that has a manifests block. There are 15, with
// 19 entries between them.
//
// A change in these numbers means the corpus or the implementation changed.
// Find out which; never adjust the numbers to make the test pass.
const (
	wantFederationFixtures = 15
	wantFederationEntries  = 19
)

// wantDeclared is the state of every entry of every federation fixture, in
// declaration order, as package federation reads it without opening a file
// or a connection.
var wantDeclared = map[string][]federation.State{
	"edge-cases/federation-cycle":                         {federation.StateActive},
	"edge-cases/federation-diamond":                       {federation.StateActive, federation.StateActive},
	"edge-cases/federation-on-failure-degrade":            {federation.StateActive},
	"edge-cases/invalid-federation-bad-manifest-id":       {federation.StateIDInvalid},
	"edge-cases/invalid-federation-dangling-manifest-ref": {federation.StateActive},
	"edge-cases/invalid-federation-duplicate-manifest-id": {federation.StateActive, federation.StateDuplicateID},
	"edge-cases/invalid-federation-http-url":              {federation.StateURLNotHTTPS},
	"edge-cases/valid-federation-version-pin-mismatch":    {federation.StateActive},
	"level3/valid-federation-archive":                     {federation.StateActive},
	"level3/valid-federation-basic":                       {federation.StateActive, federation.StateActive},
	"level3/valid-federation-default-on-failure":          {federation.StateActive},
	"level3/valid-federation-external-relationships":      {federation.StateActive},
	"level3/valid-federation-local-mirror":                {federation.StateActive},
	"level3/valid-federation-version-pin":                 {federation.StateActive, federation.StateActive},
	"level3/valid-with-freshness-and-capabilities":        {federation.StateURLNotHTTPS},
}

// wantDeclaredTotals is wantDeclared added up.
var wantDeclaredTotals = map[federation.State]int{
	federation.StateActive:      15,
	federation.StateIDInvalid:   1,
	federation.StateDuplicateID: 1,
	federation.StateURLNotHTTPS: 2,
}

// asOf is the effective date of every session here. No fixture has a
// validity window, so the date decides nothing; it is fixed so that the test
// never reads the clock.
var asOf = func() temporal.Bound {
	b, err := temporal.ParseBound("2026-01-01")
	if err != nil {
		panic(err)
	}
	return b
}()

// federationFixture is one upstream fixture with a manifests block.
type federationFixture struct {
	name     string
	manifest *manifest.Manifest
	// valid is the verdict of package validate.
	valid bool
}

// federationFixtures returns the fixtures of the validation families that
// declare at least one federated manifest. The serving family is left out, as
// in TestConformanceUpstream: its files belong to another runner.
func federationFixtures(t *testing.T) []federationFixture {
	t.Helper()
	var out []federationFixture
	for _, path := range fixtureFiles(t, fixturesDir) {
		// The name is the key of wantDeclared, so it is built from the
		// relative path and has forward slashes on every system.
		rel, err := filepath.Rel(fixturesDir, path)
		if err != nil {
			t.Fatal(err)
		}
		name := strings.TrimSuffix(filepath.ToSlash(rel), ".yaml")
		if strings.HasPrefix(name, "serving/") {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		m, diags := manifest.Parse(data, document.Limits{})
		if m == nil || len(m.Manifests.Value()) == 0 {
			continue
		}
		all := append(append([]diag.Diagnostic{}, diags...), validate.Validate(m, validate.Options{})...)
		out = append(out, federationFixture{name: name, manifest: m, valid: !diag.HasErrors(all)})
	}
	return out
}

// fixture returns one federation fixture by name.
func fixture(t *testing.T, name string) *manifest.Manifest {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(fixturesDir, filepath.FromSlash(name)+".yaml"))
	if err != nil {
		t.Fatal(err)
	}
	m, diags := manifest.Parse(data, document.Limits{})
	if m == nil {
		t.Fatalf("%s does not parse: %v", name, diags)
	}
	return m
}

// TestConformanceFederationUpstream reads the manifests block of every
// upstream fixture that has one and asserts the state of every entry and the
// totals.
//
// Upstream's runners judge these fixtures as documents only (valid, counts,
// values). No upstream fixture carries an expected result for federation, so
// the expected states here are this implementation's reading of SPEC §3.6,
// held against the verdict the suite does give: an entry is refused exactly
// in the fixtures the validator rejects.
func TestConformanceFederationUpstream(t *testing.T) {
	fixtures := federationFixtures(t)

	entries := 0
	totals := map[federation.State]int{}
	seen := map[string]bool{}
	for _, f := range fixtures {
		seen[f.name] = true
		want, known := wantDeclared[f.name]
		if !known {
			t.Errorf("%s has a manifests block and no expected states here", f.name)
			continue
		}
		d, err := federation.Declare(f.manifest, federation.DeclareOptions{At: asOf})
		if err != nil {
			t.Errorf("%s: %v", f.name, err)
			continue
		}
		var got []federation.State
		refused := false
		for _, e := range d.Entries {
			got = append(got, e.State)
			totals[e.State]++
			entries++
			if e.State != federation.StateActive {
				refused = true
			}
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("FAIL %s: states %v, want %v", f.name, got, want)
			continue
		}
		// The consumer and the validator agree: what one refuses to fetch,
		// the other reports as an error.
		if refused == f.valid {
			t.Errorf("FAIL %s: an entry is refused: %v, the manifest is valid: %v", f.name, refused, f.valid)
			continue
		}
		t.Logf("PASS %s %v", f.name, got)
	}
	for name := range wantDeclared {
		if !seen[name] {
			t.Errorf("%s is expected and was not found", name)
		}
	}

	t.Logf("Results: %d fixtures, %d entries, %v", len(fixtures), entries, totals)
	if len(fixtures) != wantFederationFixtures || entries != wantFederationEntries {
		t.Errorf("totals: %d fixtures, %d entries; want %d and %d", len(fixtures), entries, wantFederationFixtures, wantFederationEntries)
	}
	if fmt.Sprint(totals) != fmt.Sprint(wantDeclaredTotals) {
		t.Errorf("totals by state: %v, want %v", totals, wantDeclaredTotals)
	}
}

// memory is a federation.Fetcher that answers from a map and connects to
// nothing. A URL that is not in the map is not found.
type memory struct {
	mu       sync.Mutex
	bodies   map[string]string
	requests []string
}

func (f *memory) Fetch(_ context.Context, req federation.Request) (*federation.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, req.URL)
	body, ok := f.bodies[req.URL]
	if !ok {
		return nil, &federation.FetchError{State: federation.StateNotFound, Cause: "http_404", Status: 404}
	}
	return &federation.Response{Body: []byte(body), URL: req.URL}, nil
}

// manifests returns the manifest URLs requested, sorted, without the
// requests for signature files.
func (f *memory) manifests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, url := range f.requests {
		if !strings.HasSuffix(url, ".sig") {
			out = append(out, url)
		}
	}
	sort.Strings(out)
	return out
}

// outline is one line per source: depth, id and state.
func outline(res *federation.Result) string {
	var b strings.Builder
	for i := range res.Sources {
		s := &res.Sources[i]
		fmt.Fprintf(&b, "%d %s %s\n", s.Depth, s.Entry.ID, s.State)
	}
	return b.String()
}

func resolveFixture(t *testing.T, m *manifest.Manifest, primaryURL string, o federation.Options) *federation.Result {
	t.Helper()
	o.At = asOf
	res, err := federation.Resolve(t.Context(), federation.Primary{Manifest: m, URL: primaryURL}, o)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// The manifests the fixtures point at are not in the suite. The fixtures
// describe them in their comments ("manifest A references B, B references
// A"; "both B and C reference D"); these are those descriptions written out.
const (
	teamA = "https://example.com/team-a/knowledge.yaml"
	teamB = "https://example.com/team-b/knowledge.yaml"
	teamC = "https://example.com/team-c/knowledge.yaml"
	teamD = "https://example.com/team-d/knowledge.yaml"

	platformURL = "https://example.com/platform/knowledge.yaml"
	securityURL = "https://example.com/security/knowledge.yaml"
)

func remote(project, version string, entries ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "kcp_version: \"0.10\"\nproject: %s\nversion: %q\n", project, version)
	if len(entries) > 0 {
		b.WriteString("manifests:\n")
		for _, e := range entries {
			b.WriteString("  - " + e + "\n")
		}
	}
	fmt.Fprintf(&b, "units:\n  - {id: %s-overview, path: README.md, intent: \"What is %s?\"}\n", project, project)
	return b.String()
}

func peer(id, url string) string {
	return fmt.Sprintf("{id: %s, url: %q, relationship: peer}", id, url)
}

// TestConformanceFederationUpstreamResolution resolves the upstream
// federation fixtures against the manifests their comments describe, with a
// fetcher that answers from memory, and the federation example of the corpus
// against the mirror files it ships.
func TestConformanceFederationUpstreamResolution(t *testing.T) {
	// Every fixture, with nothing reachable. One source that fails never
	// fails another, an entry that was refused statically is not requested,
	// and no session asks for anything but the URLs it declares.
	t.Run("nothing-reachable", func(t *testing.T) {
		totals := map[federation.State]int{}
		requests := 0
		for _, f := range federationFixtures(t) {
			fetcher := &memory{}
			res := resolveFixture(t, f.manifest, "", federation.Options{Fetcher: fetcher, Follow: federation.FollowAll})
			for i := range res.Sources {
				totals[res.Sources[i].State]++
			}
			requests += len(fetcher.manifests())
		}
		want := map[federation.State]int{
			federation.StateNotFound:    15,
			federation.StateIDInvalid:   1,
			federation.StateDuplicateID: 1,
			federation.StateURLNotHTTPS: 2,
		}
		if fmt.Sprint(totals) != fmt.Sprint(want) || requests != 15 {
			t.Errorf("totals %v with %d requests; want %v with 15", totals, requests, want)
		}
	})

	// edge-cases/federation-cycle: "manifest A references B, B references A".
	t.Run("federation-cycle", func(t *testing.T) {
		fetcher := &memory{bodies: map[string]string{teamB: remote("team-b", "1.0.0", peer("team-a", teamA))}}
		res := resolveFixture(t, fixture(t, "edge-cases/federation-cycle"), teamA,
			federation.Options{Fetcher: fetcher, Follow: federation.FollowAll})
		if got := outline(res); got != "1 team-b resolved_url\n2 team-a cycle\n" {
			t.Errorf("sources:\n%s", got)
		}
		if got := fetcher.manifests(); fmt.Sprint(got) != fmt.Sprint([]string{teamB}) {
			t.Errorf("requests: %v", got)
		}
	})

	// The same cycle when the session does not know the URL of the primary
	// manifest: B's entry for A is fetched, and the bytes that come back are
	// the primary manifest's own. That ends the walk too.
	t.Run("federation-cycle-primary-url-unknown", func(t *testing.T) {
		primary := fixture(t, "edge-cases/federation-cycle")
		fetcher := &memory{bodies: map[string]string{
			teamA: string(primary.Document().Bytes()),
			teamB: remote("team-b", "1.0.0", peer("team-a", teamA)),
		}}
		res := resolveFixture(t, primary, "", federation.Options{Fetcher: fetcher, Follow: federation.FollowAll})
		if got := outline(res); got != "1 team-b resolved_url\n2 team-a cycle\n" {
			t.Errorf("sources:\n%s", got)
		}
	})

	// edge-cases/federation-diamond: "A references B and C, both B and C
	// reference D. D should appear once in resolution".
	t.Run("federation-diamond", func(t *testing.T) {
		fetcher := &memory{bodies: map[string]string{
			teamB: remote("team-b", "1.0.0", peer("team-d", teamD)),
			teamC: remote("team-c", "1.0.0", peer("team-d", teamD)),
			teamD: remote("team-d", "1.0.0"),
		}}
		res := resolveFixture(t, fixture(t, "edge-cases/federation-diamond"), teamA,
			federation.Options{Fetcher: fetcher, Follow: federation.FollowAll})
		want := "1 team-b resolved_url\n1 team-c resolved_url\n2 team-d resolved_url\n2 team-d already_resolved\n"
		if got := outline(res); got != want {
			t.Errorf("sources:\n%s", got)
		}
		if got := fetcher.manifests(); fmt.Sprint(got) != fmt.Sprint([]string{teamB, teamC, teamD}) {
			t.Errorf("requests: %v; D is fetched once", got)
		}
		// The second entry points at the first: one manifest, two edges.
		if last := res.Sources[3]; last.SameAs != 2 || last.Parent != 1 {
			t.Errorf("the second edge to D: same as %d, parent %d", last.SameAs, last.Parent)
		}
		// With the default, one hop, D is listed and not requested.
		fetcher = &memory{bodies: fetcher.bodies}
		res = resolveFixture(t, fixture(t, "edge-cases/federation-diamond"), teamA, federation.Options{Fetcher: fetcher})
		want = "1 team-b resolved_url\n1 team-c resolved_url\n2 team-d not_followed\n2 team-d not_followed\n"
		if got := outline(res); got != want {
			t.Errorf("one hop:\n%s", got)
		}
		if got := fetcher.manifests(); fmt.Sprint(got) != fmt.Sprint([]string{teamB, teamC}) {
			t.Errorf("one hop, requests: %v", got)
		}
	})

	// level3/valid-federation-local-mirror: the mirror is read when the file
	// exists and the url is then not fetched; without the file, the url is.
	t.Run("valid-federation-local-mirror", func(t *testing.T) {
		primary := fixture(t, "level3/valid-federation-local-mirror")
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "mirrors"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "mirrors", "platform.yaml"), []byte(remote("platform-mirror", "1.0.0")), 0o644); err != nil {
			t.Fatal(err)
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		fetcher := &memory{bodies: map[string]string{platformURL: remote("platform-remote", "1.0.0")}}
		res := resolveFixture(t, primary, "", federation.Options{Root: root, Fetcher: fetcher})
		s := res.Sources[0]
		if s.State != federation.StateResolvedMirror || s.MirrorPath != "mirrors/platform.yaml" || s.Manifest.Project.Value() != "platform-mirror" {
			t.Errorf("with the file: %s from %q", s.State, s.MirrorPath)
		}
		if got := fetcher.manifests(); len(got) != 0 {
			t.Errorf("with the file, requests: %v", got)
		}

		empty, err := os.OpenRoot(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		defer empty.Close()
		res = resolveFixture(t, primary, "", federation.Options{Root: empty, Fetcher: fetcher})
		s = res.Sources[0]
		if s.State != federation.StateResolvedURL || s.RetrievedFrom != platformURL || s.Manifest.Project.Value() != "platform-remote" {
			t.Errorf("without the file: %s from %q", s.State, s.RetrievedFrom)
		}
	})

	// level3/valid-federation-version-pin: platform 2.1.0 compatible,
	// security 1.0.0 minimum. A pin that is not satisfied is a warning: the
	// manifest still loads (SPEC §3.6). A consumer may enforce it.
	t.Run("valid-federation-version-pin", func(t *testing.T) {
		primary := fixture(t, "level3/valid-federation-version-pin")
		cases := []struct {
			platform, security string
			want               [2]federation.PinCode
		}{
			{"2.1.0", "1.0.0", [2]federation.PinCode{federation.PinSatisfied, federation.PinSatisfied}},
			{"2.3.0", "4.0.0", [2]federation.PinCode{federation.PinSatisfied, federation.PinSatisfied}},
			{"3.0.0", "0.9.0", [2]federation.PinCode{federation.PinNotSatisfied, federation.PinNotSatisfied}},
			{"1.9.9", "1.0.0-rc.1", [2]federation.PinCode{federation.PinNotSatisfied, federation.PinNotSatisfied}},
			{"latest", "1.0", [2]federation.PinCode{federation.PinUnverifiable, federation.PinUnverifiable}},
		}
		for _, c := range cases {
			bodies := map[string]string{platformURL: remote("platform", c.platform), securityURL: remote("security", c.security)}
			res := resolveFixture(t, primary, "", federation.Options{Fetcher: &memory{bodies: bodies}})
			for i, want := range c.want {
				s := res.Sources[i]
				if s.State != federation.StateResolvedURL || s.Pin.Code != want {
					t.Errorf("%s/%s, entry %d: %s with pin %s, want resolved_url with %s", c.platform, c.security, i, s.State, s.Pin.Code, want)
				}
			}
			res = resolveFixture(t, primary, "", federation.Options{Fetcher: &memory{bodies: bodies}, EnforcePins: true})
			for i, want := range c.want {
				s := res.Sources[i]
				enforced := federation.StateResolvedURL
				if want != federation.PinSatisfied {
					enforced = federation.StatePinNotSatisfied
				}
				if s.State != enforced || (enforced == federation.StatePinNotSatisfied && s.Manifest != nil) {
					t.Errorf("%s/%s enforced, entry %d: %s, want %s", c.platform, c.security, i, s.State, enforced)
				}
			}
		}
	})

	// edge-cases/valid-federation-version-pin-mismatch: a pin with no
	// policy is compatible.
	t.Run("valid-federation-version-pin-mismatch", func(t *testing.T) {
		primary := fixture(t, "edge-cases/valid-federation-version-pin-mismatch")
		for version, want := range map[string]federation.PinCode{"2.9.0": federation.PinSatisfied, "3.0.0": federation.PinNotSatisfied} {
			res := resolveFixture(t, primary, "", federation.Options{Fetcher: &memory{bodies: map[string]string{platformURL: remote("platform", version)}}})
			if s := res.Sources[0]; s.State != federation.StateResolvedURL || s.Pin.Code != want || s.Entry.Pin.Policy != federation.PolicyCompatible {
				t.Errorf("%s: %s with pin %s under %s", version, s.State, s.Pin.Code, s.Entry.Pin.Policy)
			}
		}
	})

	// level3/valid-federation-archive: "agents MAY skip archived manifests
	// unless requested". Skipping is the caller's choice.
	t.Run("valid-federation-archive", func(t *testing.T) {
		primary := fixture(t, "level3/valid-federation-archive")
		bodies := map[string]string{"https://example.com/legacy-api/knowledge.yaml": remote("legacy-api", "1.0.0")}
		res := resolveFixture(t, primary, "", federation.Options{Fetcher: &memory{bodies: bodies}})
		if s := res.Sources[0]; s.State != federation.StateResolvedURL || s.Entry.Relation != federation.RelationArchive || s.Entry.UpdateFrequency != "never" {
			t.Errorf("requested: %s", s.State)
		}
		fetcher := &memory{bodies: bodies}
		res = resolveFixture(t, primary, "", federation.Options{Fetcher: fetcher, SkipArchive: true})
		if s := res.Sources[0]; s.State != federation.StateSkippedArchive || len(fetcher.manifests()) != 0 {
			t.Errorf("skipped: %s, requests %v", s.State, fetcher.manifests())
		}
	})

	// level3/valid-federation-basic: a governs entry is read as governs, and
	// the units of each source stay with their source.
	t.Run("valid-federation-basic", func(t *testing.T) {
		primary := fixture(t, "level3/valid-federation-basic")
		before := len(primary.EffectiveUnits())
		bodies := map[string]string{platformURL: remote("platform", "1.0.0"), securityURL: remote("security", "1.0.0")}
		res := resolveFixture(t, primary, "", federation.Options{Fetcher: &memory{bodies: bodies}})
		if got := outline(res); got != "1 platform resolved_url\n1 security resolved_url\n" {
			t.Errorf("sources:\n%s", got)
		}
		if res.Sources[0].Entry.Relation.Governs() || !res.Sources[1].Entry.Relation.Governs() {
			t.Error("the relationship of the entries")
		}
		for i, id := range []string{"platform-overview", "security-overview"} {
			units := res.Sources[i].Units()
			if len(units) != 1 || units[0].ID.Value() != id {
				t.Errorf("source %d has %d units", i, len(units))
			}
		}
		if len(primary.EffectiveUnits()) != before {
			t.Error("the units of the primary manifest changed")
		}
	})

	// The corpus example scenario6-federation-resolution ships its mirror
	// files. Its README gives the outcome: compliance-core "loaded via
	// local_mirror", fraud-detection "remote unavailable", legacy-billing
	// "skipped by agent".
	t.Run("scenario6-federation-resolution", func(t *testing.T) {
		const dir = "../testdata/corpus/upstream/examples/scenario6-federation-resolution"
		data, err := os.ReadFile(filepath.Join(dir, "knowledge.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		primary, _ := manifest.Parse(data, document.Limits{})
		if primary == nil {
			t.Fatal("the example does not parse")
		}
		before := len(primary.EffectiveUnits())
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		fetcher := &memory{}
		res := resolveFixture(t, primary, "", federation.Options{Root: root, Fetcher: fetcher, SkipArchive: true})
		want := "1 compliance-core resolved_mirror\n1 fraud-detection not_found\n1 legacy-billing skipped_archive\n"
		if got := outline(res); got != want {
			t.Fatalf("sources:\n%s", got)
		}
		core := res.Sources[0]
		if core.MirrorPath != "sub-manifests/compliance-core.yaml" || core.Manifest.Project.Value() != "compliance-core" ||
			core.Manifest.Version.Value() != "2.4.0" || len(core.Units()) != 3 || core.Digest.IsZero() {
			t.Errorf("compliance-core: %q, %d units", core.MirrorPath, len(core.Units()))
		}
		if core.SignatureState != federation.SignatureAbsent || core.SignatureFrom != "sub-manifests/compliance-core.yaml.sig" {
			t.Errorf("compliance-core: signature %s at %q", core.SignatureState, core.SignatureFrom)
		}
		if got := fetcher.manifests(); fmt.Sprint(got) != fmt.Sprint([]string{"https://fraud-team.clearpay.example.com/knowledge.yaml"}) {
			t.Errorf("requests: %v", got)
		}
		if len(primary.EffectiveUnits()) != before {
			t.Error("the units of the primary manifest changed")
		}
	})
}
