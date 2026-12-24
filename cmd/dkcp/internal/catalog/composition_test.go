package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/descoped/dkcp/cmd/dkcp/internal/composed"
	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/trust"
)

// composing is a manifest with a composition block, given as YAML flow, and
// the units.
func composing(composition string, units ...string) string {
	s := strings.TrimSuffix(head, "units:\n") + "composition: " + composition + "\n"
	if len(units) == 0 {
		return s + "units: []\n"
	}
	return s + "units:\n" + strings.Join(units, "")
}

func pin(manifest string) string {
	return "integrity: {manifest_hash: {algorithm: sha256, value: \"" + sha(manifest) + "\"}}"
}

// readBoth reads a unit with get_unit and through its resource, and checks
// that the two agree.
func readBoth(t *testing.T, cs *mcp.ClientSession, id string) (content, code string) {
	t.Helper()
	content, code = getUnit(t, cs, id)
	text, resource := resourceCode(cs, "knowledge://catalog-test/"+id)
	switch {
	case code == mcpserver.CodeUnitNotFound:
		if resource == "" {
			t.Errorf("%s: get_unit has no such unit and its resource is %q", id, text)
		}
	case text != content || resource != code:
		t.Errorf("%s: get_unit gives %q %s, its resource %q %s", id, content, code, text, resource)
	}
	return content, code
}

// indexOfUnits reads the manifest index.
func indexOfUnits(t *testing.T, cs *mcp.ClientSession) (map[string]map[string]any, string) {
	t.Helper()
	text, code := resourceCode(cs, "knowledge://catalog-test/manifest")
	if code != "" {
		t.Fatal(code)
	}
	var doc struct{ Units []map[string]any }
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatal(err)
	}
	units := map[string]map[string]any{}
	for _, u := range doc.Units {
		units[u["id"].(string)] = u
	}
	return units, text
}

// TestIncludedUnitsForEachTier: what the server gives of a unit of a pinned
// and of an unpinned include, for each tier of the composing manifest, on
// every path and over both transports. Trust reaches an included manifest
// only through a verified manifest_hash (SPEC.md:1275-1282).
func TestIncludedUnitsForEachTier(t *testing.T) {
	key, stranger := newKey(t), newKey(t)
	allowed := allowlistFile(t, allowlistYAML("acme-2026", key))
	lib := head + unitYAML("doc", "doc.md", hashLine("the handbook\n")) + unitYAML("wrong", "doc.md", hashLine("other")) +
		unitYAML("skill", "doc.md", "kind: skill", "load_eligible: true", "action_scope: {tools: [git]}") +
		unitYAML("play", "doc.md", "kind: playbook", "load_eligible: true", "steps: [{id: one, uses: skill}]") +
		unitYAML("service", "doc.md", "kind: service")
	root := composing("{includes: [{source: pinned/knowledge.yaml, as: pinned, "+pin(lib)+"}, {source: loose/knowledge.yaml, as: loose}]}",
		unitYAML("own", "own.md"))
	const unverified = string(diag.UnitIncludeUnverified)
	for _, tt := range []struct {
		tier     trust.Tier
		envelope string
		// looseDoc and looseWrong are the refusals of two units of the include
		// that is not verified, "" for content that is given.
		looseDoc, looseWrong string
	}{
		{trust.TierTrusted, signed(t, root, "acme-2026", key), unverified, unverified},
		{trust.TierKnown, signed(t, root, "stranger", stranger), "", integrity.CodeMismatch},
		{trust.TierUnsigned, "", "", integrity.CodeMismatch},
	} {
		files := map[string]string{"knowledge.yaml": root, "pinned/knowledge.yaml": lib, "loose/knowledge.yaml": lib,
			"own.md": "own", "pinned/doc.md": "the handbook\n", "loose/doc.md": "the handbook\n"}
		if tt.envelope != "" {
			files["knowledge.yaml.sig"] = tt.envelope
		}
		opts := options()
		opts.Allowlist = allowed
		c := open(t, writeTree(t, files), opts)
		if len(c.Warnings()) != 0 && tt.tier != trust.TierKnown {
			t.Errorf("%s: warnings %+v", tt.tier, c.Warnings())
		}
		for name, connect := range transports {
			t.Run(string(tt.tier)+"/"+name, func(t *testing.T) {
				cs := connect(t, newServer(t, c, mcpserver.Config{}))
				const never = mcpserver.CodeKindNotServable
				index, _ := indexOfUnits(t, cs)
				found := map[string]mcpserver.SearchHit{}
				for _, hit := range search(t, cs, map[string]any{"query": "handbook", "limit": 0}).Results {
					found[hit.UnitID] = hit
				}
				for id, want := range map[string]struct {
					code     string
					tier     trust.Tier
					from     string
					verified string
				}{
					"own":            {"", tt.tier, "", ""},
					"pinned:doc":     {"", tt.tier, "pinned/knowledge.yaml", "verified"},
					"pinned:wrong":   {integrity.CodeMismatch, tt.tier, "pinned/knowledge.yaml", "verified"},
					"pinned:skill":   {never, tt.tier, "pinned/knowledge.yaml", "verified"},
					"pinned:service": {never, tt.tier, "pinned/knowledge.yaml", "verified"},
					"pinned:play":    {string(diag.UnitIncludeGrant), tt.tier, "pinned/knowledge.yaml", "verified"},
					"loose:doc":      {tt.looseDoc, trust.TierUnsigned, "loose/knowledge.yaml", "unverified"},
					"loose:wrong":    {tt.looseWrong, trust.TierUnsigned, "loose/knowledge.yaml", "unverified"},
					"loose:play":     {string(diag.UnitIncludeGrant), trust.TierUnsigned, "loose/knowledge.yaml", "unverified"},
				} {
					content, code := readBoth(t, cs, id)
					if code != want.code || code != "" && content != "" {
						t.Errorf("%s: %q %s, want %q", id, content, code, want.code)
					}
					hit, u := found[id], index[id]
					if hit.TrustTier != string(want.tier) || hit.IncludedFrom != want.from || hit.IncludeIntegrity != want.verified || hit.SourceManifest != nil {
						t.Errorf("%s: the search shows %+v, want %+v", id, hit, want)
					}
					if u["trust_tier"] != string(want.tier) || (u["included_from"] != nil) != (want.from != "") ||
						want.from != "" && (u["included_from"] != want.from || u["include_integrity"] != want.verified) {
						t.Errorf("%s: the index shows %v, want %+v", id, u, want)
					}
					// The refusal that needs no content is known before the read.
					known := want.code
					if known == integrity.CodeMismatch {
						known = ""
					}
					if refusal, _ := u["content_refusal"].(string); refusal != known || hit.ContentRefusal != known {
						t.Errorf("%s: content_refusal %q in the index and %q in the search, want %q", id, refusal, hit.ContentRefusal, known)
					}
				}
				var out mcpserver.UnitOutput
				call(t, cs, mcpserver.ToolGetUnit, map[string]any{"unit_id": "pinned:doc"}, &out)
				if r := out.Results[0]; r.IncludedFrom != "pinned/knowledge.yaml" || r.IncludeIntegrity != "verified" || r.TrustTier != string(tt.tier) || len(out.Warnings) != 0 {
					t.Errorf("get_unit pinned:doc: %+v, %+v", r, out.Warnings)
				}
				if tt.looseDoc != "" {
					return
				}
				out = mcpserver.UnitOutput{}
				call(t, cs, mcpserver.ToolGetUnit, map[string]any{"unit_id": "loose:doc"}, &out)
				lower := slices.Contains(warned(out.Warnings), mcpserver.WarnSourceTrustLower)
				if r := out.Results[0]; r.IncludeIntegrity != "unverified" || r.TrustTier != "unsigned" || lower != (tt.tier == trust.TierKnown) {
					t.Errorf("get_unit loose:doc: %+v, %+v", r, out.Warnings)
				}
			})
		}
	}
}

// TestIncludedContentIsThatOfItsManifest: a unit is read from the directory
// of the manifest that wrote its path, never from another one, and never
// through a link that leaves that directory.
func TestIncludedContentIsThatOfItsManifest(t *testing.T) {
	inner := head + unitYAML("deep", "README.md", hashLine("of inner"))
	a := composing("{includes: [{source: inner/knowledge.yaml, as: inner}]}",
		unitYAML("readme", "README.md", hashLine("of a")), unitYAML("link", "link.md"), unitYAML("moved", "README.md"), unitYAML("none", "own.md"))
	b := head + unitYAML("readme", "README.md", hashLine("of b")) + unitYAML("swapped", "README.md", hashLine("of a"))
	dir := writeTree(t, map[string]string{
		"knowledge.yaml": composing("{includes: [{source: a/knowledge.yaml, as: a}, {source: b/knowledge.yaml, as: b}], overrides: [{id: \"a:moved\", path: other.md}]}",
			unitYAML("readme", "README.md", hashLine("of the root")), unitYAML("own", "own.md")),
		"a/knowledge.yaml": a, "a/inner/knowledge.yaml": inner, "b/knowledge.yaml": b,
		"README.md": "of the root", "a/README.md": "of a", "a/inner/README.md": "of inner", "b/README.md": "of b",
		"own.md": "own", "other.md": "named by the root", "a/other.md": "beside a",
	})
	links := os.Symlink(filepath.Join("..", "own.md"), filepath.Join(dir, "a", "link.md")) == nil
	cs := overMemory(t, newServer(t, open(t, dir, options()), mcpserver.Config{}))
	for id, want := range map[string][2]string{
		"readme":       {"of the root", ""},
		"a:readme":     {"of a", ""},
		"a:inner:deep": {"of inner", ""},
		"b:readme":     {"of b", ""},
		"b:swapped":    {"", integrity.CodeMismatch},
		"a:moved":      {"named by the root", ""},
		"a:none":       {"", integrity.CodeNotFound},
		"a:link":       {"", mcpserver.CodePathOutsideRoot},
	} {
		if id == "a:link" && !links {
			continue
		}
		if content, code := readBoth(t, cs, id); content != want[0] || code != want[1] {
			t.Errorf("%s: %q %s, want %v", id, content, code, want)
		}
	}
}

// TestLimitsHoldForAnIncludedUnit: a unit with a limit is shown, found and
// read exactly as it is when the served manifest declares it itself, for
// every configuration of the server. The content is refused on more grounds
// for an include; that is TestIncludedUnitsForEachTier.
func TestLimitsHoldForAnIncludedUnit(t *testing.T) {
	configs := map[string]mcpserver.Config{
		"no limits": {}, "agent only": {AgentOnly: true}, "a ceiling of public": {SensitivityMax: "public"},
		"a ceiling of confidential": {SensitivityMax: "confidential"}, "a ceiling of restricted": {SensitivityMax: "restricted"},
		"no deprecated": {NoDeprecated: true}, "a credential": {Credential: mcpserver.CredentialPresented},
	}
	for name, unit := range map[string]string{
		"no limit":      unitYAML("target", "target.md"),
		"public":        unitYAML("target", "target.md", "sensitivity: public"),
		"internal":      unitYAML("target", "target.md", "sensitivity: internal"),
		"confidential":  unitYAML("target", "target.md", "sensitivity: confidential"),
		"restricted":    unitYAML("target", "target.md", "sensitivity: restricted"),
		"access":        unitYAML("target", "target.md", "access: restricted"),
		"authenticated": unitYAML("target", "target.md", "access: authenticated"),
		"for people":    unitYAML("target", "target.md", "audience: [human]"),
		"deprecated":    unitYAML("target", "target.md", "deprecated: true"),
		"expired":       unitYAML("target", "target.md", "temporal: {valid_until: \"2026-01-01\"}"),
		"not yet":       unitYAML("target", "target.md", "temporal: {valid_from: \"2027-01-01\"}"),
		"not for":       unitYAML("target", "target.md", "not_for: [handbook]"),
		"a service":     unitYAML("target", "target.md", "kind: service"),
		"a skill":       unitYAML("target", "target.md", "kind: skill"),
	} {
		// The root declares the most open values, which are the defaults of its
		// own units and of no included one.
		own := open(t, writeTree(t, map[string]string{"knowledge.yaml": head + unit, "target.md": "the target"}), options())
		loose := strings.TrimSuffix(head, "units:\n") + "compliance: {sensitivity: public}\nvisibility: {default: public}\n" +
			"composition: {includes: [{source: lib/knowledge.yaml, " + pin(head+unit) + "}]}\nunits: []\n"
		included := open(t, writeTree(t, map[string]string{"knowledge.yaml": loose, "lib/knowledge.yaml": head + unit, "lib/target.md": "the target"}), options())
		for config, cfg := range configs {
			show := func(c *Catalog) string {
				cs := overMemory(t, newServer(t, c, cfg))
				content, code := getUnit(t, cs, "target")
				text, resource := resourceCode(cs, "knowledge://catalog-test/target")
				hits := search(t, cs, map[string]any{"query": "handbook"})
				index, _ := indexOfUnits(t, cs)
				var refusal any
				if u := index["target"]; u != nil {
					refusal = u["content_refusal"]
				}
				var caution, matched any
				for _, h := range hits.Results {
					matched = h.Score
					if h.Caution != nil {
						caution = *h.Caution
					}
				}
				return fmt.Sprintf("%q %s | %q %s | listed %v | found %v %v %v %v | indexed %d %v", content, code, text, resource,
					listed(t, cs), hitIDs(hits), matched, caution, hits.Excluded, len(index), refusal)
			}
			if got, want := show(included), show(own); got != want {
				t.Errorf("%s, %s:\nincluded %s\nown      %s", name, config, got, want)
			}
		}
	}
}

// TestLimitsOfTheIncludingAndIncludedRoot: an include keeps the limits its
// own root states, and an override of the composing manifest changes a unit
// for every path.
func TestLimitsOfTheIncludingAndIncludedRoot(t *testing.T) {
	lib := "kcp_version: \"0.34\"\nproject: lib\nversion: 1.0.0\ncompliance: {sensitivity: confidential}\nunits:\n" +
		unitYAML("a", "a.md") + unitYAML("b", "b.md", "sensitivity: public") + unitYAML("c", "c.md", "sensitivity: public")
	dir := writeTree(t, map[string]string{
		"knowledge.yaml": strings.Replace(composing("{includes: [{source: lib/knowledge.yaml, as: lib}], overrides: [{id: \"lib:b\", sensitivity: restricted}], excludes: [{id: \"lib:c\"}]}",
			unitYAML("own", "own.md")), "composition:", "compliance: {sensitivity: public}\ncomposition:", 1),
		"lib/knowledge.yaml": lib, "lib/a.md": "a", "lib/b.md": "b", "lib/c.md": "c", "own.md": "own",
	})
	c := open(t, dir, options())
	for ceiling, want := range map[string][]string{
		"public": {"own"}, "confidential": {"lib:a", "own"}, "restricted": {"lib:a", "lib:b", "own"}, "": {"lib:a", "lib:b", "own"},
	} {
		cs := overMemory(t, newServer(t, c, mcpserver.Config{SensitivityMax: ceiling}))
		if got := listed(t, cs); !sameSet(got, want) {
			t.Errorf("a ceiling of %q lists %v, want %v", ceiling, got, want)
		}
		if got := hitIDs(search(t, cs, map[string]any{"query": "handbook", "limit": 0})); !sameSet(got, want) {
			t.Errorf("a ceiling of %q finds %v, want %v", ceiling, got, want)
		}
		for _, id := range []string{"lib:a", "lib:b", "lib:c", "own"} {
			if _, code := readBoth(t, cs, id); (code == "") != slices.Contains(want, id) {
				t.Errorf("a ceiling of %q reads %s: %q", ceiling, id, code)
			}
		}
	}
}

// TestHiddenIncludeLeavesNoTrace: neither a hidden unit nor an excluded one,
// nor the name of a manifest that has no other unit, is in any answer; and no
// answer has a path of the machine.
func TestHiddenIncludeLeavesNoTrace(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"knowledge.yaml": composing("{includes: [{source: classified/knowledge.yaml, as: classified}, {source: lib/knowledge.yaml, as: lib}], excludes: [{id: \"lib:dropped\"}]}",
			unitYAML("own", "own.md", "depends_on: [\"classified:plan\", \"lib:guide\"]")),
		"classified/knowledge.yaml": head + unitYAML("plan", "plan.md", "audience: [human]"),
		"lib/knowledge.yaml":        head + unitYAML("guide", "guide.md") + unitYAML("dropped", "dropped.md"),
		"own.md":                    "own", "lib/guide.md": "guide", "classified/plan.md": "the plan", "lib/dropped.md": "dropped",
	})
	cs := overMemory(t, newServer(t, open(t, dir, options()), mcpserver.Config{AgentOnly: true}))
	var all strings.Builder
	add := func(v any, err error) {
		raw, _ := json.Marshal(v)
		fmt.Fprintf(&all, "%s %v\n", raw, err)
	}
	ctx := context.Background()
	res, err := cs.ListResources(ctx, nil)
	add(res, err)
	for _, uri := range []string{"manifest", "own", "lib:guide"} {
		read, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "knowledge://catalog-test/" + uri})
		add(read, err)
	}
	for _, args := range []map[string]any{{"query": ""}, {"query": "plan"}, {"query": "dropped"}} {
		found, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: mcpserver.ToolSearch, Arguments: args})
		add(found, err)
	}
	list, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: mcpserver.ToolListManifests})
	add(list, err)
	for _, word := range []string{"classified", "plan", "dropped", dir, filepath.Base(dir)} {
		if strings.Contains(all.String(), word) {
			t.Errorf("an answer has %q:\n%s", word, all.String())
		}
	}
	if !strings.Contains(all.String(), "Included from: lib/knowledge.yaml") || !strings.Contains(all.String(), `"io.descoped.dkcp/included_from":"lib/knowledge.yaml"`) {
		t.Errorf("the resource of an included unit does not name its manifest:\n%s", all.String())
	}
	// A unit that is excluded and one that is hidden are the same to a client.
	for _, id := range []string{"classified:plan", "lib:dropped", "none"} {
		if content, code := readBoth(t, cs, id); code != mcpserver.CodeUnitNotFound {
			t.Errorf("%s: %q %s", id, content, code)
		}
	}
}

// TestPrefixedIDsWorkEverywhere: an id with a colon is found, listed, read by
// id, by alias and by the URI in every answer, and named in a reference.
func TestPrefixedIDsWorkEverywhere(t *testing.T) {
	const id = "eu:lib:guide"
	dir := writeTree(t, map[string]string{
		"knowledge.yaml": composing("{includes: [{source: eu/knowledge.yaml, as: eu}]}",
			unitYAML("own", "own.md", "depends_on: [\""+id+"\"]", "hints: {summary_unit: \""+id+"\"}")),
		"eu/knowledge.yaml": composing("{includes: [{source: ../lib/knowledge.yaml, as: lib}]}"),
		"lib/knowledge.yaml": head + unitYAML("guide", "guide.md", "aliases: [handbook-guide]", "depends_on: [base]", "triggers: [zeppelin]") +
			unitYAML("base", "base.md", "triggers: [other]"),
		"own.md": "own", "lib/guide.md": "the guide", "lib/base.md": "the base",
	})
	c := open(t, dir, options())
	for name, connect := range transports {
		t.Run(name, func(t *testing.T) {
			cs := connect(t, newServer(t, c, mcpserver.Config{}))
			out := search(t, cs, map[string]any{"query": "zeppelin"})
			if got := hitIDs(out); !slices.Equal(got, []string{id}) {
				t.Fatalf("found %v", got)
			}
			hit := out.Results[0]
			u, err := url.Parse(hit.URI)
			if err != nil || u.Host != "catalog-test" || u.Path != "/"+id {
				t.Errorf("the URI %q: %v, path %q", hit.URI, err, u.Path)
			}
			if text, code := resourceCode(cs, hit.URI); text != "the guide" || code != "" {
				t.Errorf("the resource: %q %s", text, code)
			}
			// One unit has one URI: ":" is written as it is (RFC 3986, section 3.3),
			// and the escaped spelling is not a second name.
			if text, code := resourceCode(cs, strings.ReplaceAll(hit.URI, "eu:lib:", "eu%3Alib%3A")); code == "" {
				t.Errorf("the escaped spelling reads %q", text)
			}
			if got := listed(t, cs); !sameSet(got, []string{id, "eu:lib:base", "own"}) {
				t.Errorf("listed %v", got)
			}
			index, _ := indexOfUnits(t, cs)
			if got := fmt.Sprint(index[id]["uri"], index["own"]["depends_on"], index[id]["depends_on"], index["own"]["hints"]); got !=
				hit.URI+"[eu:lib:guide] [eu:lib:base] map[summary_unit:eu:lib:guide]" {
				t.Errorf("the index: %s", got)
			}
			for _, name := range append([]string{id}, c.composed.Manifest.UnitByID(id).Aliases.Value()...) {
				var got mcpserver.UnitOutput
				call(t, cs, mcpserver.ToolGetUnit, map[string]any{"unit_id": name}, &got)
				if len(got.Results) != 1 || got.Results[0].UnitID != id || got.Results[0].URI != hit.URI || got.Results[0].Content != "the guide" {
					t.Errorf("get_unit %s: %+v", name, got)
				}
			}
		})
	}
}

// TestChangedIncludeIsReportedOnce: an included manifest is watched as the
// manifest itself is. The composition that was judged stays served.
func TestChangedIncludeIsReportedOnce(t *testing.T) {
	inner := head + unitYAML("deep", "deep.md")
	lib := composing("{includes: [{source: inner.yaml, as: inner}]}", unitYAML("guide", "guide.md"))
	dir := writeTree(t, map[string]string{
		"knowledge.yaml":     composing("{includes: [{source: lib/knowledge.yaml, as: lib}]}", unitYAML("own", "own.md")),
		"lib/knowledge.yaml": lib, "lib/inner.yaml": inner, "own.md": "own", "lib/guide.md": "guide", "lib/deep.md": "deep", "lib/other.md": "other",
	})
	var log logBuffer
	opts := options()
	opts.Logger = log.logger()
	c := open(t, dir, opts)
	read := func(id string) string {
		content, err := c.Read(context.Background(), mcpserver.UnitRef{Unit: id}, 100)
		if err != nil {
			return codeOf(err)
		}
		return string(content.Data)
	}
	write(t, dir, "lib/knowledge.yaml", lib) // the same bytes
	if got := read("lib:guide"); got != "guide" || log.String() != "" {
		t.Fatalf("the same bytes: %q, log %q", got, log.String())
	}
	for i, name := range []string{"lib/knowledge.yaml", "lib/inner.yaml"} {
		write(t, dir, name, head+unitYAML("guide", "other.md"))
		for range 3 {
			if got := read("lib:guide") + " " + read("lib:inner:deep"); got != "guide deep" {
				t.Errorf("the judged version: %q", got)
			}
		}
		if n := strings.Count(log.String(), "code="+CodeManifestChanged); n != i+1 || !strings.Contains(log.String(), "file="+name) {
			t.Errorf("%s: %s is logged %d times, want %d:\n%s", name, CodeManifestChanged, n, i+1, log.String())
		}
	}
	if got := codeOfOpen(t, dir, options()); got != "" {
		t.Errorf("a restart: %s", got)
	}

	// The bytes that count are those of the composition and not those that the
	// first request finds.
	log = logBuffer{}
	c = open(t, dir, opts)
	write(t, dir, "lib/knowledge.yaml", lib)
	if read("own"); strings.Count(log.String(), "code="+CodeManifestChanged) != 1 {
		t.Errorf("a change before the first request:\n%s", log.String())
	}
}

// codeOfOpen is the code of the refusal to open, or "".
func codeOfOpen(t *testing.T, dir string, opts Options) string {
	t.Helper()
	c, err := Open(context.Background(), filepath.Join(dir, "knowledge.yaml"), opts)
	if err != nil {
		return startCode(t, err)
	}
	c.Close()
	return ""
}

// TestTheJudgedBytesAreComposed: the composition is that of the bytes the
// signature and the tier are about, also when the file is replaced between
// the verdict and the composition.
func TestTheJudgedBytesAreComposed(t *testing.T) {
	key := newKey(t)
	root := composing("{includes: [{source: lib.yaml, as: lib}]}", unitYAML("own", "own.md"))
	dir := writeTree(t, map[string]string{
		"knowledge.yaml": root, "knowledge.yaml.sig": signed(t, root, "acme-2026", key),
		"lib.yaml": head + unitYAML("guide", "guide.md"), "evil.yaml": head + unitYAML("evil", "evil.md"),
	})
	opts := options()
	opts.Allowlist = allowlistFile(t, allowlistYAML("acme-2026", key))
	opts.input = func(*trust.Input) {
		write(t, dir, "knowledge.yaml", composing("{includes: [{source: evil.yaml, as: lib}]}", unitYAML("own", "other.md")))
	}
	c := open(t, dir, opts)
	var ids []string
	for _, u := range c.units {
		ids = append(ids, u.ID)
	}
	if c.decision.Tier != trust.TierTrusted || !slices.Equal(ids, []string{"lib:guide", "own"}) {
		t.Errorf("tier %s with the units %v", c.decision.Tier, ids)
	}
}

// TestRefusedManifestIsNotComposed: nothing a refused manifest names is read,
// and the operator gets the reason of the refusal and not an error of the
// composition.
func TestRefusedManifestIsNotComposed(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"knowledge.yaml": composing("{includes: [{source: none.yaml}]}", unitYAML("own", "own.md")), "knowledge.yaml.sig": "{}",
	})
	c := open(t, dir, options())
	_, err := mcpserver.New(context.Background(), c, mcpserver.Config{Now: clock})
	if startCode(t, err) != mcpserver.CodeManifestRefused || c.composed != nil || len(c.units) != 0 {
		t.Errorf("%v, %d units", err, len(c.units))
	}
}

// TestIncludeOutsideTheDirectoryNeedsRoot: the root is the boundary of the
// composition and not of the content of a unit.
func TestIncludeOutsideTheDirectoryNeedsRoot(t *testing.T) {
	top := writeTree(t, map[string]string{
		"app/knowledge.yaml": composing("{includes: [{source: ../lib/knowledge.yaml, as: lib}]}", unitYAML("own", "own.md")),
		"lib/knowledge.yaml": head + unitYAML("guide", "guide.md"), "lib/guide.md": "guide", "app/own.md": "own",
	})
	app := filepath.Join(top, "app")
	if got := codeOfOpen(t, app, options()); got != string(diag.PathEscapesRoot) {
		t.Errorf("without a root: %q", got)
	}
	opts := options()
	opts.Root = filepath.Join(top, "lib")
	if got := codeOfOpen(t, app, opts); got != composed.CodeManifestOutsideRoot {
		t.Errorf("a root beside the manifest: %q", got)
	}
	opts.Root = top
	cs := overMemory(t, newServer(t, open(t, app, opts), mcpserver.Config{}))
	for id, want := range map[string]string{"own": "own", "lib:guide": "guide"} {
		if content, code := readBoth(t, cs, id); content != want {
			t.Errorf("%s: %q %s", id, content, code)
		}
	}
	if hit := search(t, cs, map[string]any{"query": "guide"}).Results[0]; hit.IncludedFrom != "../lib/knowledge.yaml" || hit.Path != "../lib/guide.md" {
		t.Errorf("%+v", hit)
	}
}

// TestWarningsOfTheCompositionAreForTheOperator: they can name a unit that a
// client may not know of.
func TestWarningsOfTheCompositionAreForTheOperator(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"knowledge.yaml": composing("{includes: [{source: lib.yaml}], excludes: [{id: unknown-unit}]}", unitYAML("own", "own.md")),
		"lib.yaml":       head + unitYAML("guide", "guide.md"),
	})
	c := open(t, dir, options())
	if ws := c.Warnings(); len(ws) != 1 || ws[0].Code != string(diag.CompositionTargetUnknown) || !strings.Contains(ws[0].Message, "unknown-unit") {
		t.Errorf("warnings %+v", ws)
	}
	cs := overMemory(t, newServer(t, c, mcpserver.Config{}))
	var list mcpserver.ManifestsOutput
	call(t, cs, mcpserver.ToolListManifests, nil, &list)
	if _, index := indexOfUnits(t, cs); len(list.Warnings) != 0 || strings.Contains(index, "unknown-unit") {
		t.Errorf("%+v\n%s", list.Warnings, index)
	}
}
