package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/cmd/dkcp/internal/composed"
	"github.com/descoped/dkcp/cmd/dkcp/internal/federated"
	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/cmd/dkcp/internal/truststate"
	"github.com/descoped/dkcp/cmd/dkcp/internal/usage"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/federation"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
	"github.com/descoped/dkcp/temporal"
	"github.com/descoped/dkcp/trust"
)

const proposedFederation = repository + "/conformance/proposed/federation"

// declaring is a manifest with a manifests block; each entry is the text of one.
func declaring(entries []string, units ...string) string {
	return strings.TrimSuffix(head, "units:\n") + "manifests:\n  - " + strings.Join(entries, "\n  - ") + "\nunits:\n" + strings.Join(units, "")
}

// entryYAML declares the mirror mirrors/<id>.yaml; more are further fields.
func entryYAML(id string, more ...string) string {
	return fmt.Sprintf("{id: %s, url: \"https://%s.example/knowledge.yaml\", local_mirror: mirrors/%s.yaml%s}",
		id, id, id, strings.Join(append([]string{""}, more...), ", "))
}

func federatedOptions() Options {
	opts := options()
	opts.Federated = true
	return opts
}

// federatedServer serves the tree with the manifests it declares.
func federatedServer(t testing.TB, files map[string]string, cfg mcpserver.Config) (*mcpserver.Server, *Catalog) {
	t.Helper()
	c := open(t, writeTree(t, files), federatedOptions())
	return newServer(t, c, cfg), c
}

func refusals(out mcpserver.ManifestsOutput) map[string]string {
	got := map[string]string{}
	for _, r := range out.Results {
		got[r.ID] = r.Refusal
	}
	return got
}

// hitRefs are the results as <source_manifest>#<id>.
func hitRefs(out mcpserver.SearchOutput) []string {
	var got []string
	for _, r := range out.Results {
		got = append(got, (&query.Result{UnitID: r.UnitID, SourceManifest: r.SourceManifest}).Ref())
	}
	return got
}

// oracle answers req as dkcp query --federation-scope declared does, over the
// manifest without the units that have no name of their own in a server.
func oracle(t *testing.T, path string, req query.Request) query.Response {
	t.Helper()
	root, name, err := composed.OpenRoot(path, "")
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	m, _ := manifest.Parse(data, document.Limits{})
	at := temporal.Day(req.Now)
	if req.AsOf != "" {
		if at, err = temporal.ParseBound(req.AsOf); err != nil {
			t.Fatal(err)
		}
	}
	r, err := federated.Resolve(context.Background(), federated.Input{Manifest: m, Root: root, Name: name, At: at, Now: req.Now,
		IncludeAllTemporal: req.IncludeAllTemporal})
	if err != nil {
		t.Fatal(err)
	}
	f, _ := r.Query()
	taken := map[string]bool{}
	named := func(m *manifest.Manifest) *manifest.Manifest {
		var kept []manifest.Unit
		units := m.EffectiveUnits()
		for _, u := range units {
			if !taken[u.ID.Or("")] {
				kept = append(kept, u)
			}
		}
		for _, u := range units {
			taken[u.ID.Or("")] = true
			for _, a := range u.Aliases.Value() {
				taken[a] = true
			}
		}
		copied := *m
		copied.Units = manifest.Some(kept)
		return &copied
	}
	local := named(m)
	for i := range f.Sources {
		f.Sources[i].Manifest = named(f.Sources[i].Manifest)
	}
	req.FederationScope = query.FederationDeclared
	resp := query.NewFederatedIndex(local, f).Run(req)
	if resp.Error != nil {
		t.Fatal(resp.Error)
	}
	return resp
}

// compareWithQuery sends req to the server and to the oracle and compares the
// results, the exclusions, the load order and the warnings of the query.
func compareWithQuery(t *testing.T, path string, req query.Request) {
	t.Helper()
	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	args := map[string]any{}
	if err := json.Unmarshal(raw, &args); err != nil {
		t.Fatal(err)
	}
	delete(args, "now")
	delete(args, "federation_scope")
	c := open(t, filepath.Dir(path), federatedOptions())
	got := search(t, overMemory(t, newServer(t, c, mcpserver.Config{})), args)
	want := oracle(t, path, req)

	var gotLines, wantLines, gotWarns, wantWarns []string
	// The two write the reasons of a match and the warnings in another order.
	sorted := func(reasons []string) []string { return slices.Sorted(slices.Values(reasons)) }
	bypassed := func(caution string) string {
		// The server has its own words for the bypass (finding M29).
		for _, text := range []string{"outside its validity window", "source_manifest inactive_window", "source_manifest inactive_superseded"} {
			caution = strings.ReplaceAll(caution, text, "bypassed")
		}
		return caution
	}
	for _, r := range got.Results {
		caution := ""
		if r.Caution != nil {
			caution = *r.Caution
		}
		gotLines = append(gotLines, fmt.Sprint((&query.Result{UnitID: r.UnitID, SourceManifest: r.SourceManifest}).Ref(), r.Score, sorted(r.MatchReason), bypassed(caution)))
	}
	for _, r := range want.Results {
		wantLines = append(wantLines, fmt.Sprint(r.Ref(), r.Score, sorted(r.MatchReason), bypassed(r.Caution)))
	}
	for _, x := range got.Excluded {
		gotLines = append(gotLines, fmt.Sprint("excluded ", (&query.Result{UnitID: x.UnitID, SourceManifest: x.SourceManifest}).Ref(), x.Code))
	}
	for _, x := range want.Excluded {
		wantLines = append(wantLines, fmt.Sprint("excluded ", (&query.Result{UnitID: x.UnitID, SourceManifest: x.SourceManifest}).Ref(), x.Code))
	}
	// These are not of the query: the oracle makes no trust decision.
	own := []string{mcpserver.WarnTemporalFilterBypassed, mcpserver.WarnSourceTrustLower, string(diag.GovernedAttestationWeaker)}
	for _, w := range got.Warnings {
		if !slices.Contains(own, w.Code) {
			gotWarns = append(gotWarns, w.Code)
		}
	}
	for _, w := range want.Warnings {
		wantWarns = append(wantWarns, string(w.Code))
	}
	gotLines, wantLines = append(gotLines, got.LoadOrder...), append(wantLines, want.LoadOrder...)
	if !slices.Equal(gotLines, wantLines) || !sameSet(gotWarns, wantWarns) {
		t.Errorf("%s:\nthe server %q, warns %v\ndkcp query %q, warns %v", raw, gotLines, gotWarns, wantLines, wantWarns)
	}
}

// TestFederatedSearchAnswersAsQueryDoes: over the cases of
// conformance/proposed/federation, and over each of them with other dates,
// limits and budgets, search_knowledge gives what dkcp query
// --federation-scope declared gives for the units that have a name.
func TestFederatedSearchAnswersAsQueryDoes(t *testing.T) {
	entries, err := os.ReadDir(proposedFederation)
	if err != nil {
		t.Fatal(err)
	}
	ran := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		ran++
		t.Run(entry.Name(), func(t *testing.T) {
			dir := filepath.Join(proposedFederation, entry.Name())
			data, err := os.ReadFile(filepath.Join(dir, "request.json"))
			if err != nil {
				t.Fatal(err)
			}
			var req query.Request
			if err := json.Unmarshal(data, &req); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "knowledge.yaml")
			compareWithQuery(t, path, req)
			one, budget := 1, int64(30)
			for _, edit := range []func(*query.Request){
				func(r *query.Request) { r.AsOf, r.IncludeAllTemporal = "2020-01-01", false },
				func(r *query.Request) { r.AsOf, r.IncludeAllTemporal = "2030-01-01", false },
				func(r *query.Request) { r.IncludeAllTemporal = true },
				func(r *query.Request) { r.Limit = &one },
				func(r *query.Request) { r.MaxTokenBudget = &budget },
			} {
				changed := req
				edit(&changed)
				compareWithQuery(t, path, changed)
			}
		})
	}
	if ran != 12 {
		t.Errorf("%d cases, want 12", ran)
	}
}

// yearly declares one url for two years, with a mirror for each, and a third
// manifest that replaces another by superseded_by. All have a unit policy.
var yearly = map[string]string{
	"knowledge.yaml": declaring([]string{
		`{id: p-2025, url: "https://p.example/k.yaml", local_mirror: mirrors/p-2025.yaml, temporal: {valid_until: "2026-06-14"}}`,
		`{id: p-2026, url: "https://p.example/k.yaml", local_mirror: mirrors/p-2026.yaml, temporal: {valid_from: "2026-06-10"}}`,
		entryYAML("old", `temporal: {superseded_by: new}`),
		entryYAML("new", `temporal: {valid_from: "2026-06-12"}`),
		entryYAML("absent", `temporal: {valid_from: "2026-06-20"}`),
	}, unitYAML("own", "own.md")),
	"own.md":              "own",
	"mirrors/p-2025.yaml": head + unitYAML("policy", "2025.md", hashLine("2025"), "aliases: [rules]") + unitYAML("only-2025", "2025.md", hashLine("2025")),
	"mirrors/p-2026.yaml": head + unitYAML("policy", "2026.md", hashLine("2026"), "aliases: [rules]") + unitYAML("only-2026", "2026.md", hashLine("2026")),
	"mirrors/old.yaml":    head + unitYAML("guide", "old.md", hashLine("old")),
	"mirrors/new.yaml":    head + unitYAML("guide", "new.md", hashLine("new")),
	"mirrors/2025.md":     "2025",
	"mirrors/2026.md":     "2026",
	"mirrors/old.md":      "old",
	"mirrors/new.md":      "new",
}

// TestFederationFollowsTheDate: which manifest is active, which of two entries
// with one url has the manifest, and what is missing follow the date of the
// request as dkcp query decides them.
func TestFederationFollowsTheDate(t *testing.T) {
	path := filepath.Join(writeTree(t, yearly), "knowledge.yaml")
	for day := 8; day <= 22; day++ {
		compareWithQuery(t, path, query.Request{Terms: []string{"handbook"}, Now: testNow, AsOf: fmt.Sprintf("2026-06-%02d", day)})
	}
	compareWithQuery(t, path, query.Request{Terms: []string{"handbook"}, Now: testNow, AsOf: "2026-06-12T00:00:00+02:00"})
}

// TestHitSaysWhatGetUnitAnswersNow (finding M11): get_unit has no as_of, so
// content_refusal of a hit is about today, whatever date the search was for: the
// code that get_unit gives, and temporally_unavailable where another manifest's
// unit has the id today.
func TestHitSaysWhatGetUnitAnswersNow(t *testing.T) {
	files := maps.Clone(yearly)
	files["knowledge.yaml"] += unitYAML("ended", "own.md", `temporal: {valid_until: "2026-06-10"}`) +
		unitYAML("later", "own.md", `temporal: {valid_from: "2026-07-01"}`)
	c := open(t, writeTree(t, files), federatedOptions())
	for _, tt := range []struct {
		today, asOf string
		want        map[string]string
	}{
		{"2026-06-15", "2026-06-08", map[string]string{"own": "", "ended": mcpserver.CodeTemporallyUnavailable,
			"p-2025#policy": mcpserver.CodeTemporallyUnavailable, "p-2025#only-2025": mcpserver.CodeTemporallyUnavailable,
			"old#guide": mcpserver.CodeTemporallyUnavailable}},
		{"2026-06-15", "2026-07-10", map[string]string{"own": "", "later": mcpserver.CodeTemporallyUnavailable,
			"p-2026#policy": "", "p-2026#only-2026": "", "new#guide": ""}},
		// p-2025 has the manifest on 12 June, so no unit has the id only-2026.
		{"2026-06-12", "2026-06-20", map[string]string{"own": "", "p-2026#policy": mcpserver.CodeTemporallyUnavailable,
			"p-2026#only-2026": mcpserver.CodeUnitNotFound, "new#guide": ""}},
	} {
		today, err := time.Parse(time.DateOnly, tt.today)
		if err != nil {
			t.Fatal(err)
		}
		srv, err := mcpserver.New(context.Background(), c, mcpserver.Config{Now: func() time.Time { return today }})
		if err != nil {
			t.Fatal(err)
		}
		cs := overMemory(t, srv)
		found := search(t, cs, map[string]any{"query": "handbook", "as_of": tt.asOf, "limit": 0})
		got := map[string]string{}
		for i, ref := range hitRefs(found) {
			hit := found.Results[i]
			got[ref] = hit.ContentRefusal
			var out mcpserver.UnitOutput
			call(t, cs, mcpserver.ToolGetUnit, map[string]any{"unit_id": hit.UnitID}, &out)
			switch {
			case out.Error != nil && out.Error.Code != hit.ContentRefusal:
				t.Errorf("%s: content_refusal %q, get_unit %q", ref, hit.ContentRefusal, out.Error.Code)
			case out.Error == nil && (hit.ContentRefusal == "") != reflect.DeepEqual(out.Results[0].SourceManifest, hit.SourceManifest):
				t.Errorf("%s: content_refusal %q, and get_unit gives a unit of %v", ref, hit.ContentRefusal, out.Results[0].SourceManifest)
			}
		}
		if !maps.Equal(got, tt.want) {
			t.Errorf("on %s, as of %s: %v, want %v", tt.today, tt.asOf, got, tt.want)
		}
	}
}

// TestTwoEntriesWithOneURL (finding FD35): the first active entry has the
// manifest. While it has it, the units of the other are nowhere, and a first
// entry that is refused leaves the second one unread, as in dkcp query.
func TestTwoEntriesWithOneURL(t *testing.T) {
	path := filepath.Join(writeTree(t, yearly), "knowledge.yaml")
	c := open(t, filepath.Dir(path), federatedOptions())
	june12 := func() time.Time { return time.Date(2026, 6, 12, 0, 0, 0, 0, time.UTC) }
	srv, err := mcpserver.New(context.Background(), c, mcpserver.Config{Now: june12})
	if err != nil {
		t.Fatal(err)
	}
	cs := overMemory(t, srv)
	if got, code := getUnit(t, cs, "only-2025"); got != "2025" {
		t.Errorf("the first entry: %q, code %q", got, code)
	}
	if _, code := getUnit(t, cs, "only-2026"); code != mcpserver.CodeUnitNotFound {
		t.Errorf("the second entry: code %q", code)
	}
	// With every window open, today is not asked: p-2025 has the manifest.
	cs = overMemory(t, newServer(t, c, mcpserver.Config{}))
	all := hitRefs(search(t, cs, map[string]any{"query": "handbook", "include_all_temporal": true, "limit": 0}))
	if !slices.Contains(all, "p-2025#only-2025") || slices.Contains(all, "p-2026#only-2026") {
		t.Errorf("every window: %v", all)
	}

	dir := writeTree(t, map[string]string{
		"knowledge.yaml": declaring([]string{
			`{id: first, url: "https://p.example/k.yaml", local_mirror: gone.yaml}`,
			`{id: second, url: "https://P.example:443/k.yaml", local_mirror: here.yaml}`}, unitYAML("own", "own.md")),
		"here.yaml": head + unitYAML("a", "a.md"),
	})
	compareWithQuery(t, filepath.Join(dir, "knowledge.yaml"), query.Request{Terms: []string{"handbook"}, Now: testNow})
	cs = overMemory(t, newServer(t, open(t, dir, federatedOptions()), mcpserver.Config{}))
	if _, code := getUnit(t, cs, "a"); code != mcpserver.CodeUnitNotFound {
		t.Errorf("behind a refused entry: code %q", code)
	}
}

// TestExpiredSourceKeepsNoName: a source that has expired or is superseded does
// not keep an id, an alias or a resource URI from its successor.
func TestExpiredSourceKeepsNoName(t *testing.T) {
	c := open(t, writeTree(t, yearly), federatedOptions())
	now := testNow
	srv, err := mcpserver.New(context.Background(), c, mcpserver.Config{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	cs := overMemory(t, srv)
	for _, tt := range []struct{ day, policy, guide string }{{"06-08", "2025", "old"}, {"06-15", "2026", "new"}} {
		if now, err = time.Parse("2006-01-02", "2026-"+tt.day); err != nil {
			t.Fatal(err)
		}
		for name, want := range map[string]string{"policy": tt.policy, "rules": tt.policy, "guide": tt.guide} {
			if got, code := getUnit(t, cs, name); got != want {
				t.Errorf("%s: get_unit %s: %q, code %q; want %q", tt.day, name, got, code, want)
			}
		}
		if got, code := resourceCode(cs, "knowledge://catalog-test/policy"); got != tt.policy {
			t.Errorf("%s: the resource: %q, code %q", tt.day, got, code)
		}
		if got := listed(t, cs); !reflect.DeepEqual(got, []string{"guide", "only-" + tt.policy, "own", "policy"}) {
			t.Errorf("%s: listed %v", tt.day, got)
		}
		for r, err := range cs.Resources(context.Background(), nil) {
			if err != nil {
				t.Fatal(err)
			}
			if r.Name == "policy" && !strings.Contains(r.Description, "Source manifest: p-"+tt.policy) {
				t.Errorf("%s: the entry is that of the other manifest: %s", tt.day, r.Description)
			}
		}
	}
}

// TestMirrorContentNeedsAHash (finding FD33): the content of a unit of a mirror
// is served when the bytes below the mirror's directory have its content_hash,
// and refused otherwise.
func TestMirrorContentNeedsAHash(t *testing.T) {
	srv, _ := federatedServer(t, map[string]string{
		"knowledge.yaml": declaring([]string{entryYAML("leaf")}, unitYAML("own", "own.md")),
		"own.md":         "own",
		"mirrors/leaf.yaml": head + unitYAML("good", "docs/good.md", hashLine("good")) + unitYAML("bare", "docs/bare.md") +
			unitYAML("other", "docs/other.md", hashLine("the content")) + unitYAML("gone", "docs/gone.md", hashLine("gone")) +
			unitYAML("dir", "docs", hashLine("docs")) + unitYAML("denied", "docs/good.md", hashLine("good"), "authority: {read: denied}"),
		"mirrors/docs/good.md": "good", "mirrors/docs/bare.md": "bare", "mirrors/docs/other.md": "a file of this project",
	}, mcpserver.Config{})
	cs := overMemory(t, srv)
	for id, want := range map[string]string{"own": "", "good": "", "bare": string(diag.UnitHashRequired), "other": "content_hash_mismatch",
		"gone": "content_not_found", "dir": "content_not_regular", "denied": string(diag.UnitReadDenied)} {
		content, code := getUnit(t, cs, id)
		if code != want || (code == "") != (content == id) {
			t.Errorf("get_unit %s: %q, code %q; want %q", id, content, code, want)
		}
		if _, code := resourceCode(cs, "knowledge://catalog-test/"+id); code != want {
			t.Errorf("the resource %s: code %q, want %q", id, code, want)
		}
	}
	for _, r := range search(t, cs, map[string]any{"query": "handbook", "limit": 0}).Results {
		if (r.ContentRefusal == string(diag.UnitHashRequired)) != (r.UnitID == "bare") {
			t.Errorf("search: %s has the content_refusal %q", r.UnitID, r.ContentRefusal)
		}
	}
}

// TestMirrorBesideThePrimary: a mirror in the directory of the manifest does not
// give out the file of a unit that the manifest hides, also through a link.
func TestMirrorBesideThePrimary(t *testing.T) {
	const secret = "for people only"
	dir := writeTree(t, map[string]string{
		"knowledge.yaml": declaring([]string{`{id: leaf, url: "https://leaf.example/k.yaml", local_mirror: leaf.yaml}`},
			unitYAML("people", "people.md", "audience: [human]"), unitYAML("folder", "private", "audience: [human]")),
		"leaf.yaml": head + unitYAML("a", "people.md", hashLine(secret)) + unitYAML("b", "link.md", hashLine(secret)) +
			unitYAML("c", "private/x.md", hashLine(secret)) + unitYAML("d", "copy.md", hashLine("free")),
		"people.md": secret, "private/x.md": secret, "copy.md": "free",
	})
	if err := os.Symlink("people.md", filepath.Join(dir, "link.md")); err != nil {
		t.Fatal(err)
	}
	cs := overMemory(t, newServer(t, open(t, dir, federatedOptions()), mcpserver.Config{AgentOnly: true}))
	for id, want := range map[string]string{"a": mcpserver.CodeFileOfPrimary, "b": mcpserver.CodeFileOfPrimary, "c": mcpserver.CodeFileOfPrimary, "d": ""} {
		if content, code := getUnit(t, cs, id); code != want || strings.Contains(content, secret) {
			t.Errorf("%s: %q, code %q; want %q", id, content, code, want)
		}
	}
}

// TestSourceUnitThatNamesAManifest: no unit gives out a manifest or a mirror,
// which hold the entries of hidden units.
func TestSourceUnitThatNamesAManifest(t *testing.T) {
	leaf := head + hiddenUnits["by audience"]
	root := func(leafHash, badHash string) map[string]string {
		return map[string]string{
			"knowledge.yaml": declaring([]string{`{id: leaf, url: "https://leaf.example/k.yaml", local_mirror: leaf.yaml}`,
				`{id: peek, url: "https://peek.example/k.yaml", local_mirror: peek.yaml}`,
				`{id: bad, url: "https://bad.example/k.yaml", local_mirror: bad.yaml}`},
				unitYAML("raw", "leaf.yaml", "sensitivity: public"), unitYAML("raw-bad", "bad.yaml", "sensitivity: public"),
				unitYAML("raw-sig", "leaf.yaml.sig", "sensitivity: public")),
			"leaf.yaml": leaf, "bad.yaml": "units: 7 # " + marker,
			"peek.yaml": head + unitYAML("theirs", "leaf.yaml", leafHash, "sensitivity: public") + unitYAML("theirs-bad", "bad.yaml", badHash, "sensitivity: public"),
		}
	}
	files := root(hashLine(leaf), hashLine("units: 7 # "+marker))
	dir := writeTree(t, files)
	c := open(t, dir, federatedOptions())
	write(t, dir, "leaf.yaml.sig", "{}")
	cs := overMemory(t, newServer(t, c, hidingConfig()))
	for _, id := range []string{"raw", "raw-bad", "raw-sig", "theirs", "theirs-bad"} {
		if content, code := getUnit(t, cs, id); code != trust.CodeUnitNamesManifest || strings.Contains(content, marker) {
			t.Errorf("%s: code %q, content %.60q", id, code, content)
		}
	}
}

// TestHiddenUnitOfASource: a unit of a source that the operator hides shows on
// no path: not in a result, a count, a warning, the load order, a reference or
// the text of an error.
func TestHiddenUnitOfASource(t *testing.T) {
	for name, hidden := range hiddenUnits {
		t.Run(name, func(t *testing.T) {
			srv, _ := federatedServer(t, map[string]string{
				"knowledge.yaml": declaring([]string{entryYAML("leaf"), entryYAML("only")},
					unitYAML("own", "own.md", "sensitivity: public", "depends_on: [m-"+marker+"]")),
				"own.md": "own", "mirrors/m.md": marker, "mirrors/seen.md": "seen",
				"mirrors/leaf.yaml": "not_for: [\"handbook\"]\n" + head + hidden +
					unitYAML("seen", "seen.md", "sensitivity: public", hashLine("seen"), "depends_on: [m-"+marker+"]", "temporal: {superseded_by: m-"+marker+"}"),
				// Every unit is hidden: its own not_for must not tell of it.
				"mirrors/only.yaml": "not_for: [\"handbook\"]\n" + head + hidden,
			}, hidingConfig())
			cs := overMemory(t, srv)
			var texts []string
			keep := func(v any) {
				raw, err := json.Marshal(v)
				if err != nil {
					t.Fatal(err)
				}
				texts = append(texts, string(raw))
			}
			found := search(t, cs, map[string]any{"query": "handbook", "limit": 0, "include_all_temporal": true, "exclude_deprecated": false})
			keep(found)
			for _, w := range found.Warnings {
				if w.Code == string(diag.ManifestNotForMatch) && w.SourceManifest != "leaf" {
					t.Errorf("a warning of a manifest without a visible unit: %+v", w)
				}
			}
			if got := hitRefs(found); !slices.Contains(got, "leaf#seen") || !slices.Contains(got, "own") || len(got) != 2 {
				t.Errorf("results %v", got)
			}
			var list mcpserver.ManifestsOutput
			call(t, cs, mcpserver.ToolListManifests, nil, &list)
			keep(list)
			index, _ := resourceCode(cs, "knowledge://catalog-test/manifest")
			texts = append(texts, index)
			for r, err := range cs.Resources(context.Background(), nil) {
				if err != nil {
					t.Fatal(err)
				}
				keep(r)
			}
			for _, text := range texts {
				if strings.Contains(text, marker) {
					t.Errorf("the hidden unit shows: %.600s", text)
				}
			}
			if _, code := getUnit(t, cs, "m-"+marker); code != mcpserver.CodeUnitNotFound {
				t.Errorf("get_unit: %s", code)
			}
		})
	}
}

// TestSourcesHaveTheirOwnTier: trust does not pass from the manifest to one that
// it declares, or back (SPEC.md §16.4), and each reason for a source that is not
// served has its code in list_manifests and one warning in every answer.
func TestSourcesHaveTheirOwnTier(t *testing.T) {
	key := newKey(t)
	files := map[string]string{
		"knowledge.yaml": declaring([]string{entryYAML("signed"), entryYAML("plain"), entryYAML("forged"), entryYAML("invalid"), entryYAML("absent"),
			`{id: self, url: "https://self.example/k.yaml", local_mirror: knowledge.yaml}`}, unitYAML("own", "own.md")),
		"mirrors/signed.yaml":     head + unitYAML("a", "a.md"),
		"mirrors/plain.yaml":      head + unitYAML("b", "b.md"),
		"mirrors/forged.yaml":     head + unitYAML("c-"+marker, "c.md"),
		"mirrors/forged.yaml.sig": "{}",
		"mirrors/invalid.yaml":    head + unitYAML("d-"+marker, "d.md") + unitYAML("", "e.md"),
	}
	files["mirrors/signed.yaml.sig"] = signed(t, files["mirrors/signed.yaml"], "k", key)
	files["knowledge.yaml.sig"] = signed(t, files["knowledge.yaml"], "k", key)
	opts := federatedOptions()
	opts.Allowlist = allowlistFile(t, allowlistYAML("k", key))
	c := open(t, writeTree(t, files), opts)
	cs := overMemory(t, newServer(t, c, mcpserver.Config{}))

	found := search(t, cs, map[string]any{"query": "handbook", "limit": 0})
	tiers := map[string]string{}
	for _, r := range found.Results {
		tiers[r.UnitID] = r.TrustTier
	}
	if want := map[string]string{"own": "trusted", "a": "trusted", "b": "unsigned"}; !reflect.DeepEqual(tiers, want) {
		t.Errorf("tiers %v, want %v", tiers, want)
	}
	if got := warned(found.Warnings); !slices.Contains(got, string(diag.FederationScopePartial)) {
		t.Errorf("warnings %v", got)
	}
	var list mcpserver.ManifestsOutput
	call(t, cs, mcpserver.ToolListManifests, nil, &list)
	want := map[string]string{"signed": "", "plain": "", "forged": mcpserver.CodeManifestRefused, "invalid": composed.CodeInvalid,
		"absent": string(federation.StateNotFetched), "self": ""}
	if got := refusals(list); !reflect.DeepEqual(got, want) {
		t.Errorf("refusals %v, want %v", got, want)
	}
	if text := fmt.Sprintf("%+v %+v", list, found); strings.Contains(text, marker) {
		t.Errorf("a refused manifest shows: %s", text)
	}
	for _, w := range c.Warnings() {
		if w.Code == CodeFederationNotResolved {
			t.Error("the operator is told that the manifests are not read")
		}
	}

	// The operator's own rule holds for a source alike.
	cs = overMemory(t, newServer(t, c, mcpserver.Config{RequireTrusted: true}))
	list = mcpserver.ManifestsOutput{}
	call(t, cs, mcpserver.ToolListManifests, nil, &list)
	if got := refusals(list)["plain"]; got != mcpserver.CodeManifestUntrusted {
		t.Errorf("--require-trusted: %q", got)
	}
	if got := hitRefs(search(t, cs, map[string]any{"query": "handbook", "limit": 0})); !slices.Equal(got, []string{"own", "signed#a"}) {
		t.Errorf("--require-trusted: %v", got)
	}
}

// TestSourceIsNotCheckedForRollback (finding T3): with the rollback check on, a
// declared manifest is not compared with the one accepted before, so it is not
// trusted, and the operator and the client are told. An older mirror with a
// valid signature must not look current.
func TestSourceIsNotCheckedForRollback(t *testing.T) {
	key := newKey(t)
	leaf := head + unitYAML("policy", "policy.md", hashLine("the rule")) +
		unitYAML("steps", "policy.md", hashLine("the rule"), "kind: playbook", "load_eligible: true", "steps: [{id: one, uses: skill}]") +
		unitYAML("skill", "policy.md", hashLine("the rule"), "kind: skill", "load_eligible: true", "action_scope: {tools: [git]}")
	files := map[string]string{
		"knowledge.yaml":     declaring([]string{entryYAML("signed"), entryYAML("plain"), entryYAML("forged")}, unitYAML("own", "own.md")),
		"own.md":             "own",
		"mirrors/policy.md":  "the rule",
		"mirrors/plain.yaml": head + unitYAML("a", "a.md"), "mirrors/forged.yaml": head + unitYAML("b", "b.md"), "mirrors/forged.yaml.sig": "{}",
		"mirrors/signed.yaml": leaf, "mirrors/signed.yaml.sig": signed(t, leaf, "k", key),
	}
	files["knowledge.yaml.sig"] = signed(t, files["knowledge.yaml"], "k", key)
	dir := writeTree(t, files)
	opts := federatedOptions()
	opts.Allowlist = allowlistFile(t, allowlistYAML("k", key))
	opts.Origin = "github.com/acme/hub"

	for _, check := range []bool{false, true} {
		tier, reasons, warnings, steps := mcpserver.TierTrusted, []string{}, 0, ""
		if check {
			opts.Rollback = &truststate.Store{Path: filepath.Join(t.TempDir(), "state.db")}
			// The one with the tier failed is refused and needs no such warning.
			tier, reasons, warnings, steps = mcpserver.TierKnown, []string{trust.WarningRollbackNotChecked}, 2, trust.CodeGrantRequiresTrusted
		}
		c := open(t, dir, opts)
		cs := overMemory(t, newServer(t, c, mcpserver.Config{}))
		var list mcpserver.ManifestsOutput
		call(t, cs, mcpserver.ToolListManifests, nil, &list)
		if got := list.Served[0].Trust.Tier; got != mcpserver.TierTrusted {
			t.Errorf("check %v: the manifest itself, which is checked, is %s", check, got)
		}
		if got := list.Served[1].Trust; got.Tier != tier || !slices.Equal(got.Reasons, reasons) {
			t.Errorf("check %v: the source is %+v, want %s %v", check, got, tier, reasons)
		}
		told := 0
		for _, w := range c.Warnings() {
			if w.Code == trust.WarningRollbackNotChecked {
				told++
			}
		}
		if told != warnings {
			t.Errorf("check %v: the operator is told of %d sources, want %d: %v", check, told, warnings, c.Warnings())
		}
		if _, code := getUnit(t, cs, "steps"); code != steps {
			t.Errorf("check %v: a playbook that needs a trusted manifest: code %q, want %q", check, code, steps)
		}
		cs = overMemory(t, newServer(t, c, mcpserver.Config{RequireTrusted: true}))
		if _, code := getUnit(t, cs, "policy"); (code != "") != check {
			t.Errorf("check %v: --require-trusted: code %q", check, code)
		}
	}
}

// TestGoverningAttestationIsAFloor (C21, finding FD36): the requirements of a
// declared manifest that governs the served one are in the refusal of a
// restricted unit, and weaker ones of the served manifest give a warning. Both
// follow the date of the request, and which of two entries has the manifest.
func TestGoverningAttestationIsAFloor(t *testing.T) {
	demands := func(provider string) string {
		return "trust: {agent_requirements: {require_attestation: true, trusted_providers: [" + provider +
			"], attestation_url: \"https://a.example/v1\", attestation_jwks: \"https://a.example/keys\", propagate_to_governed: true}}\n" + head + unitYAML("rules", "rules.md")
	}
	files := func(own string, entries ...string) map[string]string {
		return map[string]string{
			"knowledge.yaml": own + declaring(entries, unitYAML("secret", "secret.md", "access: restricted")+unitYAML("open", "open.md")),
			"secret.md":      "restricted text", "open.md": "open",
			"mirrors/org.yaml": demands("org.example"), "mirrors/new.yaml": demands("new.example"),
		}
	}
	const (
		governs = "relationship: governs"
		same    = "trust: {agent_requirements: {require_attestation: true, trusted_providers: [org.example]}}\n"
	)
	twice := `{id: org, url: "https://org.example/knowledge.yaml", local_mirror: mirrors/org.yaml, temporal: {valid_until: "2026-06-20"}}`
	for name, tt := range map[string]struct {
		files map[string]string
		// governing and weaker are the entries in the refusal and in the warnings.
		governing, weaker []string
		// later are those in the warnings of list_manifests on 1 July.
		later     []string
		untrusted bool
	}{
		"nothing declared":   {files: files("", entryYAML("org", governs)), governing: []string{"org"}, weaker: []string{"org"}, later: []string{"org"}},
		"met":                {files: files(same, entryYAML("org", governs)), governing: []string{"org"}},
		"a misspelt governs": {files: files("", entryYAML("org", "relationship: govern")), governing: []string{"org"}, weaker: []string{"org"}, later: []string{"org"}},
		"a peer":             {files: files("", entryYAML("org", "relationship: peer"))},
		"one after the other": {files: files("", entryYAML("org", governs, `temporal: {valid_until: "2026-06-20"}`), entryYAML("new", governs, `temporal: {valid_from: "2026-06-21"}`)),
			governing: []string{"org"}, weaker: []string{"org"}, later: []string{"new"}},
		// The first entry has the manifest while it is active, whatever the
		// mirror of the second one says.
		"one url twice": {files: files("", twice, `{id: gov, url: "https://org.example/knowledge.yaml", local_mirror: mirrors/new.yaml, relationship: governs}`),
			governing: []string{"gov"}, weaker: []string{"gov"}, later: []string{"gov"}},
		"not served": {files: files("", entryYAML("org", governs)), untrusted: true},
	} {
		t.Run(name, func(t *testing.T) {
			if tt.untrusted {
				tt.files["mirrors/org.yaml.sig"] = "{}"
			}
			c := open(t, writeTree(t, tt.files), federatedOptions())
			var log logBuffer
			cs := overMemory(t, newServer(t, c, mcpserver.Config{Credential: mcpserver.CredentialPresented, Logger: log.logger()}))
			about := func(ws []mcpserver.Warning) []string {
				var ids []string
				for _, w := range ws {
					if w.Code == string(diag.GovernedAttestationWeaker) {
						ids = append(ids, w.SourceManifest)
					}
				}
				return ids
			}

			var out mcpserver.UnitOutput
			_ = callTool(cs, mcpserver.ToolGetUnit, map[string]any{"unit_id": "secret"}, &out)
			if out.Error == nil || out.Error.Code != mcpserver.CodeAttestationRequired {
				t.Fatalf("without a credential: %+v", out)
			}
			var governing []string
			list, _ := out.Error.Data["governing_requirements"].([]any)
			for _, v := range list {
				g := v.(map[string]any)
				provider := "org.example"
				governing = append(governing, g["source_manifest"].(string))
				if want := (map[string]any{"source_manifest": g["source_manifest"], "require_attestation": true, "trusted_providers": []any{provider},
					"attestation_url": "https://a.example/v1", "attestation_jwks": "https://a.example/keys"}); !reflect.DeepEqual(g, want) {
					t.Errorf("governing_requirements %v, want %v", g, want)
				}
			}
			if !slices.Equal(governing, tt.governing) {
				t.Errorf("governing_requirements of %v, want %v", governing, tt.governing)
			}
			// The rule of the server stays: any credential is one (C20).
			out = mcpserver.UnitOutput{}
			call(t, cs, mcpserver.ToolGetUnit, map[string]any{"unit_id": "secret", "attestation": "x"}, &out)
			if len(out.Results) != 1 || !slices.Equal(about(out.Warnings), tt.weaker) {
				t.Errorf("with a credential: %+v, want warnings about %v", out, tt.weaker)
			}
			out = mcpserver.UnitOutput{}
			if call(t, cs, mcpserver.ToolGetUnit, map[string]any{"unit_id": "open"}, &out); len(about(out.Warnings)) != 0 {
				t.Errorf("a unit without a restriction: %+v", out.Warnings)
			}
			if got := about(search(t, cs, map[string]any{"query": "handbook"}).Warnings); !slices.Equal(got, tt.weaker) {
				t.Errorf("search warns about %v, want %v", got, tt.weaker)
			}
			for asOf, want := range map[string][]string{"2026-06-15": tt.weaker, "2026-07-01": tt.later} {
				var list mcpserver.ManifestsOutput
				call(t, cs, mcpserver.ToolListManifests, map[string]any{"as_of": asOf}, &list)
				if got := about(list.Warnings); !slices.Equal(got, want) {
					t.Errorf("list_manifests on %s warns about %v, want %v", asOf, got, want)
				}
			}
			if n := strings.Count(log.String(), string(diag.GovernedAttestationWeaker)); n != len(tt.weaker) {
				t.Errorf("the operator is told %d times, want %d: %s", n, len(tt.weaker), log.String())
			}
		})
	}
}

// TestNoSourceServedIsLocal: without one served source the answer says local,
// and an entry outside its window is not reported at all.
func TestNoSourceServedIsLocal(t *testing.T) {
	for want, entries := range map[string][]string{
		string(diag.FederationScopeLocal): {entryYAML("absent")},
		"":                                {entryYAML("absent", `temporal: {valid_until: "2020-01-01"}`)},
	} {
		srv, _ := federatedServer(t, map[string]string{"knowledge.yaml": declaring(entries, unitYAML("own", "own.md"))}, mcpserver.Config{})
		if got := strings.Join(warned(search(t, overMemory(t, srv), map[string]any{"query": "handbook"}).Warnings), " "); got != want {
			t.Errorf("warnings %q, want %q", got, want)
		}
	}
}

// TestMirrorPaths: a mirror that is a link out of the project is refused, one
// that is the manifest itself adds nothing, and of two entries with one mirror
// the first has the units.
func TestMirrorPaths(t *testing.T) {
	outside := writeTree(t, map[string]string{"k.yaml": head + unitYAML("x-"+marker, "x.md")})
	dir := writeTree(t, map[string]string{
		"knowledge.yaml": declaring([]string{entryYAML("link"),
			`{id: self, url: "https://self.example/k.yaml", local_mirror: self.yaml}`,
			`{id: one, url: "https://one.example/k.yaml", local_mirror: mirrors/same.yaml}`,
			`{id: two, url: "https://two.example/k.yaml", local_mirror: mirrors/same.yaml}`}, unitYAML("own", "own.md")),
		"mirrors/same.yaml": head + unitYAML("shared", "s.md", hashLine("s")), "mirrors/s.md": "s", "own.md": "own",
	})
	for link, to := range map[string]string{"mirrors/link.yaml": filepath.Join(outside, "k.yaml"), "self.yaml": "knowledge.yaml"} {
		if err := os.Symlink(to, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	cs := overMemory(t, newServer(t, open(t, dir, federatedOptions()), mcpserver.Config{}))
	found := search(t, cs, map[string]any{"query": "handbook", "limit": 0})
	if got := hitRefs(found); !slices.Equal(got, []string{"own", "one#shared"}) {
		t.Errorf("results %v", got)
	}
	var list mcpserver.ManifestsOutput
	call(t, cs, mcpserver.ToolListManifests, nil, &list)
	if got, want := refusals(list), (map[string]string{"link": string(federation.StateMirrorRefused), "self": "", "one": "", "two": ""}); !reflect.DeepEqual(got, want) {
		t.Errorf("refusals %v, want %v", got, want)
	}
}

// TestSourceTakesNoNameOfThePrimary: an id or an alias of the manifest itself
// stands for its own unit, whatever a source calls its units.
func TestSourceTakesNoNameOfThePrimary(t *testing.T) {
	srv, _ := federatedServer(t, map[string]string{
		"knowledge.yaml":    declaring([]string{entryYAML("leaf")}, unitYAML("own", "own.md", "aliases: [guide]")),
		"own.md":            "own",
		"mirrors/leaf.yaml": head + unitYAML("own", "x.md", hashLine("x")) + unitYAML("guide", "x.md", hashLine("x")) + unitYAML("free", "x.md", hashLine("x"), "aliases: [own, guide, spare]"),
		"mirrors/x.md":      "x",
	}, mcpserver.Config{})
	cs := overMemory(t, srv)
	for name, want := range map[string]string{"own": "own", "guide": "own", "free": "x", "spare": "x"} {
		if got, code := getUnit(t, cs, name); got != want {
			t.Errorf("%s: %q, code %q; want %q", name, got, code, want)
		}
	}
	if got := hitRefs(search(t, cs, map[string]any{"query": "handbook", "limit": 0})); !slices.Equal(got, []string{"own", "leaf#free"}) {
		t.Errorf("results %v", got)
	}
}

// TestFederationOfAComposition: the block of the manifest is read beside its
// composition, and that of an included manifest is not.
func TestFederationOfAComposition(t *testing.T) {
	lib := strings.TrimSuffix(head, "units:\n") + "manifests: [{id: far, url: \"https://far.example/k.yaml\", local_mirror: far.yaml}]\nunits:\n" + unitYAML("b", "b.md")
	text := strings.Replace(composing("{includes: [{source: lib/knowledge.yaml, "+pin(lib)+"}]}", unitYAML("own", "own.md")),
		"units:\n", "manifests: ["+entryYAML("leaf")+"]\nunits:\n", 1)
	srv, _ := federatedServer(t, map[string]string{
		"knowledge.yaml": text, "lib/knowledge.yaml": lib,
		"mirrors/leaf.yaml": head + unitYAML("a", "a.md"), "lib/far.yaml": head + unitYAML("far", "far.md"),
	}, mcpserver.Config{})
	got := hitRefs(search(t, overMemory(t, srv), map[string]any{"query": "handbook", "limit": 0}))
	slices.Sort(got)
	if !slices.Equal(got, []string{"b", "leaf#a", "own"}) {
		t.Errorf("results %v", got)
	}
}

// TestSourceWarnings: the operator is told of a pin that does not hold and the
// client of includes that were not read.
func TestSourceWarnings(t *testing.T) {
	srv, c := federatedServer(t, map[string]string{
		"knowledge.yaml":    declaring([]string{entryYAML("leaf", `version_pin: "2.0.0"`, "version_policy: exact")}, unitYAML("own", "own.md")),
		"mirrors/leaf.yaml": composing("{includes: [{source: lib.yaml}]}", unitYAML("a", "a.md")),
	}, mcpserver.Config{})
	var codes []string
	for _, w := range c.Warnings() {
		codes = append(codes, w.Code)
	}
	if want := []string{string(diag.FederationCompositionNotRead), string(federation.PinNotSatisfied)}; !slices.Equal(codes, want) {
		t.Errorf("the operator is told %v, want %v", codes, want)
	}
	var list mcpserver.ManifestsOutput
	call(t, overMemory(t, srv), mcpserver.ToolListManifests, nil, &list)
	if len(list.Warnings) != 1 || list.Warnings[0].Code != string(diag.FederationCompositionNotRead) || list.Warnings[0].SourceManifest != "leaf" {
		t.Errorf("list_manifests warns %+v", list.Warnings)
	}
}

// TestChangedMirrorIsReported: the version that was judged stays served, and a
// changed mirror, a new envelope and a mirror that appears are each logged once.
func TestChangedMirrorIsReported(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"knowledge.yaml":    declaring([]string{entryYAML("leaf"), entryYAML("absent")}, unitYAML("own", "own.md")),
		"mirrors/leaf.yaml": head + unitYAML("a", "a.md", hashLine("a")), "mirrors/a.md": "a",
	})
	var log logBuffer
	opts := federatedOptions()
	opts.Logger = log.logger()
	c := open(t, dir, opts)
	read := func() {
		if content, err := c.Read(context.Background(), mcpserver.UnitRef{Manifest: "leaf", Unit: "a"}, 100); err != nil || string(content.Data) != "a" {
			t.Fatalf("read: %q, %v", content.Data, err)
		}
	}
	if read(); log.String() != "" {
		t.Fatalf("nothing changed: %s", log.String())
	}
	write(t, dir, "mirrors/leaf.yaml", head+unitYAML("z", "z.md"))
	write(t, dir, "mirrors/leaf.yaml.sig", "{}")
	write(t, dir, "mirrors/absent.yaml", head)
	read()
	read()
	for text, want := range map[string]int{"code=" + CodeManifestChanged: 2, "code=" + CodeEnvelopeChanged: 1} {
		if n := strings.Count(log.String(), text); n != want {
			t.Errorf("%s is logged %d times, want %d:\n%s", text, n, want, log.String())
		}
	}
}

// TestUsageOfASource: an event names the manifest of the unit, and a unit with
// no-logging has none.
func TestUsageOfASource(t *testing.T) {
	r := &memoryRecorder{}
	opts := federatedOptions()
	opts.Recorder = r
	c := open(t, writeTree(t, map[string]string{
		"knowledge.yaml":    declaring([]string{entryYAML("leaf"), entryYAML("quiet")}, unitYAML("own", "own.md", "hints: {token_estimate: 5}")),
		"mirrors/leaf.yaml": head + unitYAML("a", "a.md", hashLine("a"), "hints: {token_estimate: 7}"),
		// The restriction is a default of the source, not of the manifest.
		"mirrors/quiet.yaml": "compliance: {restrictions: [no-logging]}\n" + head + unitYAML("quiet", "a.md", hashLine("a")),
		"mirrors/a.md":       "a",
	}), opts)
	cs := overMemory(t, newServer(t, c, mcpserver.Config{RespectedRestrictions: []string{"no-logging"}}))
	for _, id := range []string{"a", "quiet"} {
		if content, code := getUnit(t, cs, id); content != "a" {
			t.Errorf("%s: %q, code %q", id, content, code)
		}
	}
	if len(r.events) != 1 || r.events[0].Type != usage.GetUnit || r.events[0].UnitID != "leaf#a" || *r.events[0].ManifestTokenTotal != 12 {
		t.Errorf("events %+v", r.events)
	}
}

// TestFederationIsOptIn: without the option no mirror is read, and the warning
// is as before.
func TestFederationIsOptIn(t *testing.T) {
	c := open(t, writeTree(t, yearly), options())
	manifests, err := c.Manifests(context.Background())
	if err != nil || len(manifests) != 1 || len(c.files) != 2 || len(c.Warnings()) != 1 || c.Warnings()[0].Code != CodeFederationNotResolved {
		t.Errorf("%d manifests, %d files watched, warnings %v, %v", len(manifests), len(c.files), c.Warnings(), err)
	}
}
