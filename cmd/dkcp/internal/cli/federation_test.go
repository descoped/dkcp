package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/federation"
	"github.com/descoped/dkcp/query"
	"github.com/descoped/dkcp/signature"
	"github.com/descoped/dkcp/trust"
)

// noFetcher fails the test when a command opens the network.
func noFetcher(t *testing.T) openFetcher {
	return func() (federation.Fetcher, func()) {
		t.Error("the command opened the network without --fetch")
		return nil, func() {}
	}
}

// web is a local TLS server that stands in for every host of a test: the
// manifest at https://leaf.example/knowledge.yaml is its file
// /leaf.example/knowledge.yaml.
type web struct {
	server *httptest.Server
	mu     sync.Mutex
	files  map[string]string
	// broken are the URLs that the server answers with status 500.
	broken map[string]bool
	// asked are the URLs requested, and opened the number of fetchers made.
	asked  []string
	opened int
}

func newWeb(t *testing.T) *web {
	w := &web{files: map[string]string{}}
	w.server = httptest.NewUnstartedServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		defer w.mu.Unlock()
		target := "https:/" + r.URL.Path
		w.asked = append(w.asked, target)
		if w.broken[target] {
			out.WriteHeader(http.StatusInternalServerError)
			return
		}
		body, ok := w.files[target]
		if !ok {
			out.WriteHeader(http.StatusNotFound)
			return
		}
		io.WriteString(out, body)
	}))
	w.server.Config.ErrorLog = log.New(io.Discard, "", 0)
	w.server.StartTLS()
	t.Cleanup(w.server.Close)
	return w
}

func (w *web) open() (federation.Fetcher, func()) {
	w.opened++
	return w, func() {}
}

// Fetch asks the local server for the file of a URL. The rules of the real
// client are tested in package federation.
func (w *web) Fetch(ctx context.Context, req federation.Request) (*federation.Response, error) {
	u, err := url.Parse(req.URL)
	if err != nil {
		return nil, err
	}
	get, err := http.NewRequestWithContext(ctx, http.MethodGet, w.server.URL+"/"+u.Host+u.Path, nil)
	if err != nil {
		return nil, err
	}
	resp, err := w.server.Client().Do(get)
	if err != nil {
		return nil, &federation.FetchError{State: federation.StateFetchFailed}
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusInternalServerError {
		return nil, &federation.FetchError{State: federation.StateFetchFailed, Cause: "http_500", Status: 500}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &federation.FetchError{State: federation.StateNotFound, Cause: "http_404", Status: 404}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, req.MaxBytes))
	if err != nil {
		return nil, err
	}
	return &federation.Response{Body: body, URL: req.URL}, nil
}

func (w *web) requests() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := slices.Clone(w.asked)
	sort.Strings(out)
	return out
}

func fixedClock() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }

// leaf is a valid manifest with one unit, and more at its root.
func leaf(project, unit, intent, more string) string {
	return "kcp_version: \"0.34\"\nproject: " + project + "\nversion: 2.1.0\nunits:\n  - id: " + unit +
		"\n    path: docs/" + unit + ".md\n    intent: \"" + intent + "\"\n    scope: global\n    audience: [agent]\n" + more
}

// hub is leaf with a manifests block: each entry is lines of an entry after
// its id and url, which are made of the name.
func hub(entries ...[2]string) string {
	more := "manifests:\n"
	for _, e := range entries {
		more += "  - id: " + e[0] + "\n    url: https://" + e[0] + ".example/knowledge.yaml\n" + e[1]
	}
	return leaf("hub", "start", "Where do I start?", more)
}

// signedHub writes a signed hub and an allowlist that trusts its key for
// hub.example, and returns the arguments with which it is trusted.
func signedHub(t *testing.T, manifest string) []string {
	t.Helper()
	writeFile(t, "knowledge.yaml", manifest)
	for _, old := range []string{"hub-2026.pem", "hub-2026.pub", "knowledge.yaml.sig"} {
		os.Remove(old)
	}
	return append(signHere(t, "hub-2026", "hub.example"), "--origin", "https://hub.example/knowledge.yaml")
}

// signHere signs knowledge.yaml with a new key and returns the --allowlist
// with that key.
func signHere(t *testing.T, id, domain string) []string {
	t.Helper()
	out, _ := keygen(t, signature.EdDSA, id)
	if code, _, errOut := run(t, "sign", "--allow-invalid", "--key", id+".pem", "--key-id", id); code != ExitOK {
		t.Fatal(errOut)
	}
	file := filepath.ToSlash(t.TempDir()) + "/keys.yaml"
	writeFile(t, file, "version: 1\nkeys:\n  - key_id: "+id+"\n    public_key: "+keygenOutput.FindStringSubmatch(out)[3]+
		"\n    scope: {domains: [\""+domain+"\"]}\n")
	return []string{"--allowlist", file}
}

// emptyProject is an empty directory with an empty home directory.
func emptyProject(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
}

func federationOf(t *testing.T, fetcher openFetcher, args ...string) (federationReport, int) {
	t.Helper()
	code, out, errOut := runWithFetcher(t, fixedClock, fetcher, append([]string{"federation", "--json"}, args...)...)
	var doc federationReport
	dec := json.NewDecoder(strings.NewReader(out))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("%v\nstdout %q\nstderr %q", err, out, errOut)
	}
	if want := map[string]int{verdictOK: ExitOK, verdictFindings: ExitFindings, verdictIncomplete: ExitUsage}[doc.Verdict]; want != code {
		t.Errorf("verdict %s with exit %d", doc.Verdict, code)
	}
	return doc, code
}

// stateList is "id state cause" of each entry.
func stateList(doc federationReport) []string {
	out := []string{}
	for _, m := range doc.Manifests {
		out = append(out, strings.TrimSpace(m.ID+" "+m.State+" "+m.Cause))
	}
	return out
}

func wantList(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

// TestFederationReport pins the text and the JSON of a report with each thing
// it can show.
func TestFederationReport(t *testing.T) {
	const dir = "testdata/federation/"
	for _, tc := range []struct {
		golden string
		args   []string
		exit   int
	}{
		{"mirrors", []string{dir + "hub.yaml"}, ExitOK},
		{"findings", []string{dir + "findings.yaml"}, ExitFindings},
		{"depth", []string{"--depth", "2", dir + "hub.yaml"}, ExitOK},
		{"not-allowed", []string{"--fetch", dir + "hub.yaml"}, ExitUsage},
	} {
		t.Run(tc.golden, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("USERPROFILE", os.Getenv("HOME"))
			w := newWeb(t)
			args := append([]string{"federation", "--now", fixedNow}, tc.args...)
			code, out, errOut := runWithFetcher(t, fixedClock, w.open, args...)
			if code != tc.exit || (out == "") != (tc.exit == ExitUsage) {
				t.Errorf("exit %d, want %d\nstdout %q\nstderr %q", code, tc.exit, out, errOut)
			}
			checkGolden(t, "federation/"+tc.golden+".txt", out+errOut)
			code, out, errOut = runWithFetcher(t, fixedClock, w.open, append(args, "--json")...)
			if code != tc.exit || errOut != "" {
				t.Errorf("--json: exit %d, stderr %q", code, errOut)
			}
			checkGolden(t, "federation/"+tc.golden+".json", out)
			if got := w.requests(); len(got) != 0 {
				t.Errorf("requested %v", got)
			}
		})
	}
}

// TestFederationFetchesOnRequestOnly: without --fetch no fetcher is made;
// with it a trusted manifest's entries are requested, and a mirror is read in
// place of its url.
func TestFederationFetchesOnRequestOnly(t *testing.T) {
	emptyProject(t)
	w := newWeb(t)
	w.files["https://a.example/knowledge.yaml"] = leaf("a", "one", "What is a?", "")
	writeFile(t, "m.yaml", leaf("m", "two", "What is m?", ""))
	args := signedHub(t, hub([2]string{"a", ""}, [2]string{"m", "    local_mirror: m.yaml\n"}))

	doc, code := federationOf(t, noFetcher(t), args...)
	wantList(t, "without --fetch", stateList(doc), "a not_fetched", "m resolved_mirror")
	if code != ExitOK || doc.Tier != string(trust.TierTrusted) || doc.Requests != 0 {
		t.Errorf("exit %d, %+v", code, doc)
	}
	doc, code = federationOf(t, w.open, append(args, "--fetch")...)
	wantList(t, "with --fetch", stateList(doc), "a resolved_url", "m resolved_mirror")
	wantList(t, "requests", w.requests(), "https://a.example/knowledge.yaml", "https://a.example/knowledge.yaml.sig")
	if code != ExitOK || doc.Requests != 2 || doc.Manifests[0].Version != "2.1.0" || *doc.Manifests[0].Units != 1 ||
		doc.Manifests[0].RetrievedFrom != "https://a.example/knowledge.yaml" {
		t.Errorf("exit %d, %+v", code, doc)
	}
}

// TestNothingIsFetchedForAManifestBelowTrusted: the tiers known, unsigned and
// failed, and a trusted manifest with a validation error, name no host that is
// contacted, for federation and for query (finding FD27). Mirrors are read.
func TestNothingIsFetchedForAManifestBelowTrusted(t *testing.T) {
	manifest := hub([2]string{"a", ""}, [2]string{"m", "    local_mirror: m.yaml\n"})
	for _, tc := range []struct {
		name, tier string
		setup      func(t *testing.T) []string
	}{
		{"unsigned", "unsigned", func(t *testing.T) []string {
			writeFile(t, "knowledge.yaml", manifest)
			return nil
		}},
		{"signed by a key nobody trusts", "known", func(t *testing.T) []string {
			signedHub(t, manifest)
			return nil
		}},
		{"changed after it was signed", "failed", func(t *testing.T) []string {
			args := signedHub(t, manifest)
			writeFile(t, "knowledge.yaml", manifest+"# changed\n")
			return args
		}},
		{"trusted and invalid", "trusted", func(t *testing.T) []string {
			return signedHub(t, strings.Replace(manifest, "scope: global", "scope: galaxy", 1)+"  - id: a\n    url: http://b.example/knowledge.yaml\n")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			emptyProject(t)
			w := newWeb(t)
			writeFile(t, "m.yaml", leaf("m", "two", "What is m?", ""))
			args := append(tc.setup(t), "--fetch")
			doc, code := federationOf(t, w.open, args...)
			if doc.Tier != tc.tier || code == ExitOK {
				t.Errorf("tier %s, exit %d", doc.Tier, code)
			}
			wantList(t, "states", stateList(doc)[:2], "a not_fetched fetch_not_allowed", "m resolved_mirror")
			if tc.name != "trusted and invalid" { // query refuses an invalid manifest
				_, out, _ := runWithFetcher(t, fixedClock, w.open, append([]string{"query", "--json", "--federation-scope", "declared", "What is m"}, args...)...)
				got := decodeQuery(t, out)
				if len(got.Results) == 0 || *got.Results[0].SourceManifest != "m" ||
					!diag.Has(got.Warnings, diag.Code(federation.CauseFetchNotAllowed)) || !diag.Has(got.Warnings, diag.FederationScopePartial) {
					t.Errorf("query: %s", out)
				}
			}
			if got := w.requests(); len(got) != 0 {
				t.Errorf("requested %v", got)
			}
		})
	}
}

// TestTrustIsNotInherited: a manifest that a trusted one declares has the tier
// of its own signature: none, a scoped key that covers where it was fetched
// from, and the same key on a mirror, whose origin is only claimed (finding
// FD28).
func TestTrustIsNotInherited(t *testing.T) {
	emptyProject(t)
	w := newWeb(t)
	writeFile(t, "knowledge.yaml", leaf("signed", "one", "What is signed?", ""))
	leafKeys := signHere(t, "leaf-2026", "signed.example")[1]
	body, envelope := readFile(t, "knowledge.yaml"), readFile(t, "knowledge.yaml.sig")
	w.files["https://signed.example/knowledge.yaml"] = body
	w.files["https://signed.example/knowledge.yaml.sig"] = envelope
	w.files["https://plain.example/knowledge.yaml"] = leaf("plain", "one", "What is plain?", "")
	w.files["https://broken.example/knowledge.yaml"] = body + "# changed\n"
	w.files["https://broken.example/knowledge.yaml.sig"] = envelope

	hubArgs := signedHub(t, hub([2]string{"signed", ""}, [2]string{"plain", ""}, [2]string{"broken", ""}))
	keys := readFile(t, hubArgs[1]) + strings.SplitN(readFile(t, leafKeys), "keys:\n", 2)[1]
	writeFile(t, hubArgs[1], keys)
	doc, code := federationOf(t, w.open, append(hubArgs, "--fetch")...)
	tiers := []string{doc.Tier}
	for _, m := range doc.Manifests {
		tiers = append(tiers, m.Tier+" "+m.Refusal)
	}
	wantList(t, "tiers", tiers, "trusted", "trusted ", "unsigned ", "failed "+trust.CodeManifestFailed)
	if code != ExitFindings || doc.Reason != trust.CodeManifestFailed {
		t.Errorf("exit %d, reason %s", code, doc.Reason)
	}
	// The text does not say of the trusted manifest what holds for the declared one.
	if _, text, _ := runWithFetcher(t, fixedClock, w.open, append([]string{"federation", "--fetch"}, hubArgs...)...); strings.Contains(text, "consumers refuse this manifest") {
		t.Errorf("text:\n%s", text)
	}

	// The failed one gives no unit, and the answer says so.
	_, out, _ := runWithFetcher(t, fixedClock, w.open, append([]string{"query", "--json", "--federation-scope", "declared", "--fetch", "what is"}, hubArgs...)...)
	got := decodeQuery(t, out)
	var from []string
	for _, r := range got.Results {
		if r.SourceManifest != nil {
			from = append(from, r.Ref()+" "+r.SourceTier)
		} else if r.SourceTier != "" {
			t.Errorf("a tier on a local unit: %+v", r)
		}
	}
	wantList(t, "results", from, "signed#one trusted", "plain#one unsigned")
	if !diag.Has(got.Warnings, diag.FederationScopePartial) || !strings.Contains(out, "'broken' ("+trust.CodeManifestFailed+")") {
		t.Errorf("%s", out)
	}

	// The same bytes and envelope as a mirror.
	writeFile(t, "copy.yaml", body)
	writeFile(t, "copy.yaml.sig", envelope)
	hubKeys := signedHub(t, hub([2]string{"signed", "    local_mirror: copy.yaml\n"}))
	writeFile(t, hubKeys[1], readFile(t, hubKeys[1])+strings.SplitN(readFile(t, leafKeys), "keys:\n", 2)[1])
	doc, _ = federationOf(t, noFetcher(t), hubKeys...)
	if m := doc.Manifests[0]; m.State != string(federation.StateResolvedMirror) || m.Tier != string(trust.TierKnown) {
		t.Errorf("%+v", m)
	}
}

// TestDepthAsksEachDeclaringManifest: with --depth 2 the entries of a trusted
// federated manifest are fetched, and those of an unsigned one are not.
func TestDepthAsksEachDeclaringManifest(t *testing.T) {
	emptyProject(t)
	w := newWeb(t)
	next := func(name string) string {
		return "manifests:\n  - id: " + name + "\n    url: https://" + name + ".example/knowledge.yaml\n"
	}
	writeFile(t, "knowledge.yaml", leaf("good", "one", "What is good?", next("under-good")))
	leafKeys := signHere(t, "leaf-2026", "good.example")[1]
	w.files["https://good.example/knowledge.yaml"] = readFile(t, "knowledge.yaml")
	w.files["https://good.example/knowledge.yaml.sig"] = readFile(t, "knowledge.yaml.sig")
	w.files["https://plain.example/knowledge.yaml"] = leaf("plain", "one", "What is plain?", next("under-plain"))
	w.files["https://under-good.example/knowledge.yaml"] = leaf("under", "one", "What is under?", "")
	args := signedHub(t, hub([2]string{"good", ""}, [2]string{"plain", ""}))
	writeFile(t, args[1], readFile(t, args[1])+strings.SplitN(readFile(t, leafKeys), "keys:\n", 2)[1])

	doc, code := federationOf(t, w.open, append(args, "--fetch")...)
	wantList(t, "one hop", stateList(doc), "good resolved_url", "plain resolved_url", "under-good not_followed", "under-plain not_followed")
	if code != ExitOK {
		t.Errorf("exit %d", code)
	}
	doc, code = federationOf(t, w.open, append(args, "--fetch", "--depth", "2")...)
	wantList(t, "two hops", stateList(doc), "good resolved_url", "plain resolved_url", "under-good resolved_url", "under-plain not_fetched fetch_not_allowed")
	if code != ExitUsage || doc.Manifests[2].DeclaredBy == nil || *doc.Manifests[2].DeclaredBy != 0 || *doc.Manifests[3].DeclaredBy != 1 {
		t.Errorf("exit %d, %+v", code, doc.Manifests)
	}
	if slices.Contains(w.requests(), "https://under-plain.example/knowledge.yaml") {
		t.Error("an unsigned manifest chose a host that was contacted")
	}
}

// TestFederationExitCodes: a finding is a "no", a manifest that was asked for
// and not read is no answer, and a finding wins (finding CL19).
func TestFederationExitCodes(t *testing.T) {
	good, mirror := leaf("m", "two", "What is m?", ""), "    local_mirror: m.yaml\n"
	for _, tc := range []struct {
		name, manifest string
		fetch          bool
		exit           int
		reason         string
	}{
		{"nothing declared", leaf("hub", "a", "What?", ""), false, ExitOK, ""},
		{"not fetched, and not asked for", hub([2]string{"gone", ""}), false, ExitOK, ""},
		{"asked for and not found", hub([2]string{"gone", ""}), true, ExitUsage, string(federation.StateNotFound)},
		{"a pin that holds", hub([2]string{"m", mirror + "    version_pin: 2.0.0\n    version_policy: minimum\n"}), false, ExitOK, ""},
		{"a pin that does not", hub([2]string{"m", mirror + "    version_pin: 3.0.0\n    version_policy: exact\n"}), false, ExitFindings, string(federation.PinNotSatisfied)},
		{"a finding and one not found", hub([2]string{"gone", ""}, [2]string{"m", mirror + "    version_pin: 3.0.0\n    version_policy: exact\n"}), true, ExitFindings, string(federation.PinNotSatisfied)},
		{"outside its window", hub([2]string{"m", mirror + "    temporal: {valid_until: \"2020-01-01\"}\n"}), true, ExitOK, ""},
		{"an invalid mirror", hub([2]string{"m", "    local_mirror: invalid.yaml\n"}), false, ExitFindings, CodeManifestInvalid},
		{"an entry that is none", strings.Replace(hub([2]string{"m", mirror}), "manifests:\n", "manifests:\n  - 7\n", 1), false, ExitFindings, federation.CodeEntryUnreadable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			emptyProject(t)
			writeFile(t, "m.yaml", good)
			writeFile(t, "invalid.yaml", strings.Replace(good, "scope: global", "scope: galaxy", 1))
			args := signedHub(t, tc.manifest)
			fetcher := noFetcher(t)
			if tc.fetch {
				args, fetcher = append(args, "--fetch"), newWeb(t).open
			}
			doc, code := federationOf(t, fetcher, args...)
			if code != tc.exit || doc.Reason != tc.reason {
				t.Errorf("exit %d, reason %q; want %d, %q\n%+v", code, doc.Reason, tc.exit, tc.reason, doc)
			}
		})
	}
}

// TestASignatureThatCannotBeAskedFor: it is not known whether the manifest is
// signed, so it is not used, and the report is no answer and no finding.
func TestASignatureThatCannotBeAskedFor(t *testing.T) {
	emptyProject(t)
	w := newWeb(t)
	w.files["https://a.example/knowledge.yaml"] = leaf("a", "one", "What is a?", "")
	w.broken = map[string]bool{"https://a.example/knowledge.yaml.sig": true}
	args := append(signedHub(t, hub([2]string{"a", ""})), "--fetch")
	doc, code := federationOf(t, w.open, args...)
	if m := doc.Manifests[0]; code != ExitUsage || doc.Reason != string(federation.SignatureUnavailable) || m.Refusal != trust.CodeManifestFailed {
		t.Errorf("exit %d, %+v", code, doc)
	}
	_, out, _ := runWithFetcher(t, fixedClock, w.open, append([]string{"query", "--json", "--federation-scope", "declared", "--term", "what is a"}, args...)...)
	if got := decodeQuery(t, out); len(got.Results) != 0 || !diag.Has(got.Warnings, diag.FederationScopeLocal) {
		t.Errorf("%s", out)
	}
}

// TestFederationLimitIsNoAnswer: entries past the limit are counted, and the
// report is incomplete.
func TestFederationLimitIsNoAnswer(t *testing.T) {
	emptyProject(t)
	var b strings.Builder
	for range federation.DefaultMaxEntries + 3 {
		b.WriteString("  - {}\n")
	}
	writeFile(t, "knowledge.yaml", leaf("hub", "a", "What?", "manifests:\n"+b.String()))
	doc, code := federationOf(t, noFetcher(t))
	if doc.Limits.Entries != 3 || code != ExitFindings { // the entries have no id either
		t.Errorf("exit %d, limits %+v", code, doc.Limits)
	}
}

// TestQueryDeclared pins the text and the JSON of an answer from several
// manifests.
func TestQueryDeclared(t *testing.T) {
	for _, tc := range []struct {
		golden, manifest string
		args             []string
		exit             int
	}{
		{"federated", "hub.yaml", []string{"--show-excluded", "How do I rotate an api key?"}, ExitOK},
		{"federated-complete", "complete.yaml", []string{"rotate"}, ExitOK},
		{"federated-unknown", "hub.yaml", []string{"zeppelin"}, ExitUsage},
		{"federated-none", "complete.yaml", []string{"zeppelin"}, ExitFindings},
	} {
		t.Run(tc.golden, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("USERPROFILE", os.Getenv("HOME"))
			args := append([]string{"query", "--now", fixedNow, "--manifest", "testdata/federation/" + tc.manifest, "--federation-scope", "declared"}, tc.args...)
			code, out, errOut := runWithClock(t, fixedClock(), args...)
			if code != tc.exit || (out == "") != (tc.exit == ExitUsage) {
				t.Errorf("exit %d, want %d\nstdout %q\nstderr %q", code, tc.exit, out, errOut)
			}
			checkGolden(t, "query/"+tc.golden+".txt", out+errOut)
			code, out, errOut = runWithClock(t, fixedClock(), append(args, "--json")...)
			if code != tc.exit || errOut != "" {
				t.Errorf("--json: exit %d, stderr %q", code, errOut)
			}
			decodeQuery(t, out)
			checkGolden(t, "query/"+tc.golden+".json", out)
		})
	}
}

// TestQueryDeclaredTemporal: an entry that is not active gives no unit and no
// warning, "identical to a sub-manifest with no matching units" (SPEC §3.6).
// --as-of moves the date, and --include-all-temporal reads it with a caution.
func TestQueryDeclaredTemporal(t *testing.T) {
	emptyProject(t)
	writeFile(t, "m.yaml", leaf("m", "two", "What is m?", ""))
	writeFile(t, "knowledge.yaml", hub([2]string{"m", "    local_mirror: m.yaml\n    temporal: {valid_until: \"2025-12-31\"}\n"}))
	ask := func(args ...string) queryJSON {
		_, out, _ := runWithClock(t, fixedClock(), append([]string{"query", "--json", "--federation-scope", "declared", "--term", "what is m"}, args...)...)
		return decodeQuery(t, out)
	}
	if doc := ask(); len(doc.Results) != 0 || len(doc.Warnings) != 0 || len(doc.Manifests) != 0 {
		t.Errorf("today: %+v", doc)
	}
	if doc := ask("--as-of", "2025-06-01"); len(doc.Results) != 1 || doc.Results[0].Caution != "" {
		t.Errorf("then: %+v", doc)
	}
	if doc := ask("--include-all-temporal"); len(doc.Results) != 1 || doc.Results[0].Caution != "source_manifest inactive_window" {
		t.Errorf("all: %+v", doc)
	}
}

// TestQueryDeclaredOneHop: a manifest that a declared one declares takes no
// part and is not missing, and one manifest under two ids is counted once.
func TestQueryDeclaredOneHop(t *testing.T) {
	emptyProject(t)
	writeFile(t, "far.yaml", leaf("far", "three", "What is far?", ""))
	writeFile(t, "m.yaml", leaf("m", "two", "What is m?", "manifests:\n  - {id: far, url: \"https://far.example/knowledge.yaml\", local_mirror: far.yaml}\n"))
	writeFile(t, "knowledge.yaml", hub([2]string{"m", "    local_mirror: m.yaml\n"})+
		"  - id: again\n    url: https://m.example:443/knowledge.yaml\n    local_mirror: m.yaml\n")
	_, out, _ := runWithClock(t, fixedClock(), "query", "--json", "--federation-scope", "declared", "--term", "what is")
	doc := decodeQuery(t, out)
	if len(doc.Results) != 1 || doc.Results[0].Ref() != "m#two" || len(doc.Warnings) != 0 || len(doc.Manifests) != 1 {
		t.Errorf("%s", out)
	}
}

// TestQueryDeclaredCountsWhatALimitLeftOut: an entry past the limit has no
// name, and the answer still says that it lacks it.
func TestQueryDeclaredCountsWhatALimitLeftOut(t *testing.T) {
	emptyProject(t)
	var entries [][2]string
	for i := range federation.DefaultMaxEntries + 2 {
		entries = append(entries, [2]string{fmt.Sprintf("m%d", i), "    temporal: {valid_until: \"2020-01-01\"}\n"})
	}
	writeFile(t, "knowledge.yaml", hub(entries...))
	code, out, _ := runWithClock(t, fixedClock(), "query", "--json", "--federation-scope", "declared", "zeppelin")
	if code != ExitUsage || !strings.Contains(out, "queried: 2 that were excluded by a limit") {
		t.Errorf("exit %d, %.2000s", code, out)
	}
}

// TestQueryDeclaredWarningsNameTheFile: a warning about a declared manifest
// has the path or the URL it was read from.
func TestQueryDeclaredWarningsNameTheFile(t *testing.T) {
	emptyProject(t)
	w := newWeb(t)
	remark := "not_for: [\"billing\"]\n"
	writeFile(t, "copies/m.yaml", leaf("m", "two", "What is m?", remark))
	w.files["https://a.example/knowledge.yaml"] = leaf("a", "one", "What is a?", remark)
	args := signedHub(t, hub([2]string{"a", ""}, [2]string{"m", "    local_mirror: copies/m.yaml\n"}))
	_, out, errOut := runWithFetcher(t, fixedClock, w.open, append([]string{"query", "--federation-scope", "declared", "--fetch", "billing"}, args...)...)
	for _, file := range []string{"\ncopies/m.yaml:", "\nhttps://a.example/knowledge.yaml:"} {
		if !strings.Contains(out, file) {
			t.Errorf("%q is not in\n%s%s", file, out, errOut)
		}
	}
}

// TestQueryDeclaredTrustWarnings: what the trust decision about a declared
// manifest warns of is in the answer, with the place it was read from. A
// manifest that came from a URL its serving.manifest does not list needs a
// warning that names both (C22, SPEC §3.12), also when it is unsigned and has
// no tier to lower.
func TestQueryDeclaredTrustWarnings(t *testing.T) {
	const wrongURL = "https://other.example/k.yaml"
	emptyProject(t)
	w := newWeb(t)
	w.files["https://a.example/knowledge.yaml"] = leaf("a", "one", "What is a?", "serving: {manifest: [\""+wrongURL+"\"]}\n")
	writeFile(t, "m.yaml", leaf("m", "two", "What is m?", "trust: {content_integrity: {signing: {enabled: true}}}\n"))
	args := signedHub(t, hub([2]string{"a", ""}, [2]string{"m", "    local_mirror: m.yaml\n"}))
	code, out, errOut := runWithFetcher(t, fixedClock, w.open,
		append([]string{"query", "--json", "--federation-scope", "declared", "--fetch", "--term", "what is"}, args...)...)
	doc := decodeQuery(t, out)
	if code != ExitOK || len(doc.Results) != 2 {
		t.Fatalf("exit %d, stdout %s, stderr %s", code, out, errOut)
	}
	var got []string
	for _, d := range doc.Warnings {
		got = append(got, d.Source+" "+string(d.Code))
		if d.Code == diag.Code(trust.WarningServingURLNotDeclared) &&
			(!strings.Contains(d.Message, wrongURL) || !strings.Contains(d.Message, "https://a.example/knowledge.yaml")) {
			t.Errorf("the warning does not name both URLs: %s", d.Message)
		}
	}
	wantList(t, "warnings", got, "https://a.example/knowledge.yaml "+trust.WarningServingURLNotDeclared,
		"m.yaml "+trust.WarningSigningDeclaredEnvelopeAbsent)
}

// TestQueryDeclaredOwnTrustWarnings: the decision about the queried manifest
// is made in this scope too, and its warnings are in the answer.
func TestQueryDeclaredOwnTrustWarnings(t *testing.T) {
	emptyProject(t)
	writeFile(t, "m.yaml", leaf("m", "two", "What is m?", ""))
	writeFile(t, "knowledge.yaml", leaf("own", "one", "What is this?", "trust: {content_integrity: {signing: {enabled: true}}}\n"+
		"manifests:\n  - {id: m, url: \"https://m.example/knowledge.yaml\", local_mirror: m.yaml}\n"))
	code, out, errOut := run(t, "query", "--json", "--federation-scope", "declared", "--term", "what is")
	doc := decodeQuery(t, out)
	if code != ExitOK || len(doc.Results) != 2 {
		t.Fatalf("exit %d, stdout %s, stderr %s", code, out, errOut)
	}
	if len(doc.Warnings) != 1 || doc.Warnings[0].Code != diag.Code(trust.WarningSigningDeclaredEnvelopeAbsent) || doc.Warnings[0].Source != "" {
		t.Errorf("warnings: %+v", doc.Warnings)
	}
}

// TestGovernedAttestationFloor (C21, finding FD36): dkcp federation and dkcp
// query warn when a declared manifest that governs this one passes stronger
// attestation requirements on. The warning names both manifests and changes no
// exit code: the entry and its manifest are as declared, and the units are used.
func TestGovernedAttestationFloor(t *testing.T) {
	const (
		demands = "trust: {agent_requirements: {require_attestation: true, trusted_providers: [agents.example.com], propagate_to_governed: %s}}\n"
		mirror  = "    local_mirror: org.yaml\n    relationship: "
	)
	same := fmt.Sprintf(demands, "false")
	for name, tt := range map[string]struct {
		entry, propagate, own string
		want                  bool
	}{
		"nothing declared":        {mirror + "governs\n", "true", "", true},
		"one more provider":       {mirror + "governs\n", "true", strings.Replace(same, "com]", "com, other.example]", 1), true},
		"a misspelt relationship": {mirror + "govern\n", "true", "", true},
		"the same requirements":   {mirror + "governs\n", "true", same, false},
		"not passed on":           {mirror + "governs\n", "false", "", false},
		"a peer":                  {mirror + "peer\n", "true", "", false},
		"an entry that has ended": {mirror + "governs\n    temporal: {valid_until: \"2020-01-01\"}\n", "true", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			emptyProject(t)
			writeFile(t, "org.yaml", leaf("org", "rules", "What is ruled?", fmt.Sprintf(demands, tt.propagate)))
			writeFile(t, "knowledge.yaml", hub([2]string{"org", tt.entry})+tt.own)
			check := func(command string, exit int, ds []diag.Diagnostic) {
				if exit != ExitOK {
					t.Errorf("%s: exit %d", command, exit)
				}
				if got := diag.Has(ds, diag.GovernedAttestationWeaker); got != tt.want {
					t.Errorf("%s: warned %v, want %v: %v", command, got, tt.want, ds)
				}
				for _, d := range ds {
					if d.Code == diag.GovernedAttestationWeaker && (!strings.Contains(d.Message, "'org'") || !strings.Contains(d.Message, "knowledge.yaml")) {
						t.Errorf("%s: the warning does not name both manifests: %s", command, d.Message)
					}
				}
			}
			report, exit := federationOf(t, noFetcher(t))
			if report.Manifests[0].Outcome != outcomeOK {
				t.Errorf("the outcome is %s", report.Manifests[0].Outcome)
			}
			check("federation", exit, report.Manifests[0].Diagnostics)
			exit, out, _ := runWithClock(t, fixedClock(), "query", "--json", "--federation-scope", "declared", "Where do I start?")
			check("query", exit, decodeQuery(t, out).Warnings)
		})
	}
}

// TestQueryDeclaredPinIsAWarning: a version_pin that does not hold is reported
// and the units are used (SPEC §3.6).
func TestQueryDeclaredPinIsAWarning(t *testing.T) {
	emptyProject(t)
	writeFile(t, "m.yaml", leaf("m", "two", "What is m?", ""))
	writeFile(t, "knowledge.yaml", hub([2]string{"m", "    local_mirror: m.yaml\n    version_pin: 3.0.0\n    version_policy: exact\n"}))
	_, out, _ := runWithClock(t, fixedClock(), "query", "--json", "--federation-scope", "declared", "--term", "what is m")
	if doc := decodeQuery(t, out); len(doc.Results) != 1 || !diag.Has(doc.Warnings, diag.Code(federation.PinNotSatisfied)) {
		t.Errorf("%s", out)
	}
}

// TestARefusedQueryFetchesNothing: the request is judged before the network
// is opened.
func TestARefusedQueryFetchesNothing(t *testing.T) {
	emptyProject(t)
	args := signedHub(t, hub([2]string{"a", ""}))
	code, _, errOut := runWithFetcher(t, fixedClock, noFetcher(t),
		append([]string{"query", "--federation-scope", "declared", "--fetch", "--sensitivity-max", "secret", "x"}, args...)...)
	if code != ExitUsage || !strings.Contains(errOut, query.CodeSensitivityMaxUnknown) {
		t.Errorf("exit %d, %q", code, errOut)
	}
}

// TestTheRealFetcherRefusesALocalServer: the fetcher of the commands is the
// guarded one. A server on this machine gets no connection.
func TestTheRealFetcherRefusesALocalServer(t *testing.T) {
	w := newWeb(t)
	f, done := networkFetcher()
	defer done()
	_, err := f.Fetch(t.Context(), federation.Request{URL: w.server.URL + "/knowledge.yaml", MaxBytes: 1 << 10})
	refused, ok := err.(*federation.FetchError)
	if !ok || refused.State != federation.StateRefusedAddress && refused.State != federation.StateRefusedScheme {
		t.Errorf("%v", err)
	}
	if got := w.requests(); len(got) != 0 {
		t.Errorf("the server was asked for %v", got)
	}
}

const proposedFederation = "../../../../conformance/proposed/federation"

// TestQueryAnswersTheProposedFederationCases runs the cases of
// conformance/proposed/federation through the command: the same units, in the
// same order, with the same source, and the same warnings.
func TestQueryAnswersTheProposedFederationCases(t *testing.T) {
	entries, err := os.ReadDir(proposedFederation)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	ran := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		ran++
		t.Run(entry.Name(), func(t *testing.T) {
			dir := filepath.Join(proposedFederation, entry.Name())
			args, ok := queryFlags(t, []byte(readFile(t, filepath.Join(dir, "request.json"))))
			if !ok {
				t.Fatal("the command line cannot say the request")
			}
			_, out, _ := runWithClock(t, fixedClock(), append([]string{"query", "--json", "--manifest", filepath.Join(dir, "knowledge.yaml")}, args...)...)
			doc := decodeQuery(t, out)
			var want struct {
				Results, Excluded []struct {
					UnitID         string  `json:"unit_id"`
					SourceManifest *string `json:"source_manifest"`
					Score          int
					Caution, Code  string
				}
				LoadOrder []string `json:"load_order"`
				Warnings  []string
				Trust     []string `json:"trust_warnings"`
			}
			if err := json.Unmarshal([]byte(readFile(t, filepath.Join(dir, "expected.json"))), &want); err != nil {
				t.Fatal(err)
			}
			var got, expected []string
			line := func(id string, source *string, more ...any) string {
				r := query.Result{UnitID: id, SourceManifest: source}
				return strings.TrimSpace(fmt.Sprintln(append([]any{r.Ref()}, more...)...))
			}
			for _, r := range doc.Results {
				got = append(got, line(r.UnitID, r.SourceManifest, r.Score, r.Caution))
			}
			for _, r := range want.Results {
				expected = append(expected, line(r.UnitID, r.SourceManifest, r.Score, r.Caution))
			}
			for _, e := range doc.Excluded {
				got = append(got, line(e.UnitID, e.SourceManifest, e.Code))
			}
			for _, e := range want.Excluded {
				expected = append(expected, line(e.UnitID, e.SourceManifest, e.Code))
			}
			for _, w := range doc.Warnings {
				got = append(got, string(w.Code))
			}
			wantList(t, "answer", got, append(append(expected, want.Warnings...), want.Trust...)...)
			wantList(t, "load order", doc.LoadOrder, want.LoadOrder...)
		})
	}
	if ran != 12 {
		t.Errorf("%d cases, want 12", ran)
	}
}
