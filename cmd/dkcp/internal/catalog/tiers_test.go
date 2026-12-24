package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/trust"
)

func sha(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func hashLine(content string) string {
	return "content_hash: {algorithm: sha256, value: \"" + sha(content) + "\"}"
}

// tierManifest has one unit for each way a unit can be served or refused.
var tierManifest = head +
	unitYAML("doc", "doc.md", hashLine("the handbook\n")) +
	unitYAML("plain", "plain.md") +
	unitYAML("other-bytes", "plain.md", hashLine("something else")) +
	unitYAML("missing", "missing.md") +
	unitYAML("secret", "secret.md", "access: restricted") +
	unitYAML("expired", "plain.md", "temporal: {valid_until: \"2026-01-01\"}") +
	unitYAML("old", "plain.md", "deprecated: true") +
	unitYAML("procedure", "plain.md", "kind: skill", "load_eligible: true", "action_scope: {tools: [git]}") +
	unitYAML("steps", "plain.md", "kind: playbook", "load_eligible: true", "steps: [{id: one, uses: procedure}]")

var tierFiles = map[string]string{
	"knowledge.yaml": tierManifest, "doc.md": "the handbook\n", "plain.md": "plain text\n", "secret.md": "for few\n",
}

// TestServerForEachTier serves one tree at each trust tier that is served,
// over both transports, and checks what is listed, found and readable, the
// code of each refusal, and that every answer names the tier.
func TestServerForEachTier(t *testing.T) {
	key, stranger := newKey(t), newKey(t)
	allowed := allowlistFile(t, allowlistYAML("acme-2026", key))
	tests := []struct {
		tier     trust.Tier
		envelope string
		// playbook is the code of a playbook with a grant, which only a
		// trusted manifest can give.
		playbook string
	}{
		{trust.TierTrusted, signed(t, tierManifest, "acme-2026", key), ""},
		{trust.TierKnown, signed(t, tierManifest, "stranger", stranger), trust.CodeGrantRequiresTrusted},
		{trust.TierUnsigned, "", trust.CodeGrantRequiresTrusted},
	}
	for _, tt := range tests {
		for name, connect := range transports {
			t.Run(string(tt.tier)+"/"+name, func(t *testing.T) {
				dir := writeTree(t, tierFiles)
				if tt.envelope != "" {
					write(t, dir, "knowledge.yaml.sig", tt.envelope)
				}
				opts := options()
				opts.Allowlist = allowed
				cs := connect(t, newServer(t, open(t, dir, opts), mcpserver.Config{}))

				if got, want := listed(t, cs), []string{"doc", "plain", "other-bytes", "missing", "secret", "old", "procedure", "steps"}; !sameSet(got, want) {
					t.Errorf("listed %v, want %v", got, want)
				}
				found := search(t, cs, map[string]any{"query": "handbook", "limit": 0})
				if got, want := hitIDs(found), []string{"doc", "plain", "other-bytes", "missing", "secret", "procedure", "steps"}; !reflect.DeepEqual(got, want) {
					t.Errorf("found %v, want %v", got, want)
				}
				if found.Trust == nil || found.Trust.Tier != string(tt.tier) {
					t.Errorf("search names the trust %+v, want %s", found.Trust, tt.tier)
				}
				for id, want := range map[string]string{
					"doc": "", "plain": "", "old": "",
					"other-bytes": integrity.CodeMismatch,
					"missing":     integrity.CodeNotFound,
					"secret":      mcpserver.CodeRestrictedNotServed,
					"expired":     mcpserver.CodeTemporallyUnavailable,
					"procedure":   mcpserver.CodeKindNotServable,
					"steps":       tt.playbook,
					"no-such":     mcpserver.CodeUnitNotFound,
				} {
					var out mcpserver.UnitOutput
					call(t, cs, mcpserver.ToolGetUnit, map[string]any{"unit_id": id}, &out)
					code := ""
					if out.Error != nil {
						code = out.Error.Code
					}
					if code != want {
						t.Errorf("get_unit %s: code %q, want %q", id, code, want)
					}
					if out.Trust == nil || out.Trust.Tier != string(tt.tier) {
						t.Errorf("get_unit %s names the trust %+v, want %s", id, out.Trust, tt.tier)
					}
				}
				if text, code := resourceCode(cs, "knowledge://catalog-test/doc"); text != "the handbook\n" || code != "" {
					t.Errorf("the resource of doc: %q, code %q", text, code)
				}
				var list mcpserver.ManifestsOutput
				call(t, cs, mcpserver.ToolListManifests, nil, &list)
				if list.Trust == nil || list.Trust.Tier != string(tt.tier) || len(list.Served) != 1 || !list.Served[0].Served {
					t.Errorf("list_manifests: trust %+v, served %+v", list.Trust, list.Served)
				}
			})
		}
	}
}

// TestFailedManifestIsNotServed: the server refuses to start, and the
// catalog itself gives nothing, should a server start all the same.
func TestFailedManifestIsNotServed(t *testing.T) {
	key := newKey(t)
	for name, envelope := range map[string]string{
		"an envelope over other bytes": signed(t, tierManifest+"# changed\n", "acme-2026", key),
		"an envelope that is no JSON":  "not an envelope",
	} {
		t.Run(name, func(t *testing.T) {
			dir := writeTree(t, tierFiles)
			write(t, dir, "knowledge.yaml.sig", envelope)
			opts := options()
			opts.Allowlist = allowlistFile(t, allowlistYAML("acme-2026", key))
			c := open(t, dir, opts)

			_, err := mcpserver.New(context.Background(), c, mcpserver.Config{Now: clock})
			if startCode(t, err) != mcpserver.CodeManifestRefused {
				t.Errorf("New: %v", err)
			}
			ms, err := c.Manifests(context.Background())
			if err != nil || len(ms) != 1 || ms[0].Trust.Tier != mcpserver.TierFailed || len(ms[0].Trust.Reasons) == 0 {
				t.Fatalf("Manifests: %+v, %v", ms, err)
			}
			if ms[0].Project != "" || ms[0].Version != "" || ms[0].KCPVersion != "" {
				t.Errorf("text of a failed manifest: %+v", ms[0])
			}
			if units, err := c.Units(context.Background(), ""); err != nil || len(units) != 0 {
				t.Errorf("Units: %v, %v", units, err)
			}
			resp, err := c.Search(context.Background(), mcpserver.SearchRequest{Query: "handbook", Now: testNow, Candidates: []mcpserver.UnitRef{{Unit: "doc"}}})
			if err != nil || len(resp.Results)+len(resp.Excluded)+len(resp.LoadOrder) != 0 {
				t.Errorf("Search: %+v, %v", resp, err)
			}
			if data, err := c.Read(context.Background(), mcpserver.UnitRef{Unit: "doc"}, 1<<20); data.Data != nil || codeOf(err) != trust.CodeManifestFailed {
				t.Errorf("Read: %q, %v", data.Data, err)
			}
		})
	}
}

// TestUnsignedIsRefusedWhenTrustIsRequired: --require-trusted decides what a
// manifest below trusted may do.
func TestUnsignedIsRefusedWhenTrustIsRequired(t *testing.T) {
	c := open(t, writeTree(t, tierFiles), options())
	_, err := mcpserver.New(context.Background(), c, mcpserver.Config{Now: clock, RequireTrusted: true})
	if startCode(t, err) != mcpserver.CodeManifestUntrusted {
		t.Errorf("New: %v", err)
	}
}

// TestDuplicateIDNeverServesAnotherUnit: the first unit with an id is the
// unit. It is hidden here, and the id then names nothing, whatever the later
// unit with the same id declares.
func TestDuplicateIDNeverServesAnotherUnit(t *testing.T) {
	for name, order := range map[string][2]string{
		"the hidden unit first": {
			unitYAML("twice", "hidden.md", "audience: [human]"), unitYAML("twice", "open.md")},
		"the hidden unit last": {
			unitYAML("twice", "open.md"), unitYAML("twice", "hidden.md", "audience: [human]")},
	} {
		t.Run(name, func(t *testing.T) {
			dir := writeTree(t, map[string]string{
				"knowledge.yaml": head + order[0] + order[1], "hidden.md": "hidden bytes", "open.md": "open bytes",
			})
			c := open(t, dir, options())
			if units, _ := c.Units(context.Background(), ""); len(units) != 1 {
				t.Fatalf("%d units, want one", len(units))
			}
			if !slices.ContainsFunc(c.Warnings(), func(w Warning) bool { return w.Code == "duplicate_unit_id" }) {
				t.Errorf("no warning: %+v", c.Warnings())
			}
			cs := overMemory(t, newServer(t, c, mcpserver.Config{AgentOnly: true}))
			content, code := getUnit(t, cs, "twice")
			if strings.HasPrefix(name, "the hidden unit first") {
				if code != mcpserver.CodeUnitNotFound {
					t.Errorf("content %q, code %q", content, code)
				}
			} else if content != "open bytes" {
				t.Errorf("content %q, code %q", content, code)
			}
		})
	}
}

// TestOpenRefuses has one case for each code of a manifest that cannot be
// opened.
func TestOpenRefuses(t *testing.T) {
	good := head + unitYAML("doc", "doc.md")
	tests := []struct {
		name string
		text string
		opts func(*Options)
		want string
	}{
		{"no file", "", nil, CodeManifestNotFound},
		{"over the size limit", good + "# " + strings.Repeat("x", 1<<20) + "\n", nil, string(diag.TooLarge)},
		{"not YAML", "a: [", nil, CodeManifestInvalid},
		{"no units", "kcp_version: \"0.34\"\nproject: p\nversion: 1.0.0\n", nil, CodeManifestInvalid},
		{"a path that leaves the directory", head + unitYAML("doc", "../doc.md"), nil, CodeManifestInvalid},
		{"an unknown scorer", good, func(o *Options) { o.Scorer = "best" }, "scorer_unknown"},
		{"an allowlist that is named and absent", good, func(o *Options) { o.Allowlist = filepath.Join(t.TempDir(), "none.yaml") }, CodeAllowlistNotFound},
		{"an allowlist in a directory that is absent", good, func(o *Options) { o.Allowlist = filepath.Join(t.TempDir(), "no", "none.yaml") }, CodeAllowlistNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.text != "" {
				write(t, dir, "knowledge.yaml", tt.text)
			}
			opts := options()
			if tt.opts != nil {
				tt.opts(&opts)
			}
			c, err := Open(context.Background(), filepath.Join(dir, "knowledge.yaml"), opts)
			if c != nil || startCode(t, err) != tt.want {
				t.Errorf("Open: %v, want %s", err, tt.want)
			}
		})
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Open(ctx, "knowledge.yaml", options()); !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled Open: %v", err)
	}
}

// TestAllowlistOfTheOperator: a default allowlist may be absent; one that is
// there and cannot be read as one refuses every manifest and names why.
func TestAllowlistOfTheOperator(t *testing.T) {
	dir := writeTree(t, tierFiles)
	opts := options()
	opts.Allowlist, opts.AllowlistOptional = filepath.Join(t.TempDir(), ".kcp", "trusted-keys.yaml"), true
	if tier := open(t, dir, opts).decision.Tier; tier != trust.TierUnsigned {
		t.Errorf("no allowlist: tier %s", tier)
	}

	key := newKey(t)
	for text, code := range map[string]string{
		allowlistYAML("a", key, "https://github.com/Acme"): "allowlist_scope_not_normalized",
		"keys: {": "",
	} {
		opts.Allowlist = allowlistFile(t, text)
		c := open(t, dir, opts)
		_, err := mcpserver.New(context.Background(), c, mcpserver.Config{Now: clock})
		if startCode(t, err) != mcpserver.CodeManifestRefused || !strings.Contains(err.Error(), "allowlist_invalid") ||
			!strings.Contains(err.Error(), code) {
			t.Errorf("allowlist %q: %v", text, err)
		}
	}
}

// TestCompositionAndFederationAreNamed: the manifest's own units are served,
// and the operator and the client are told what is not.
func TestCompositionAndFederationAreNamed(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"knowledge.yaml": "kcp_version: \"0.34\"\nproject: catalog-test\nversion: 1.0.0\nupdated: \"2026-06-01\"\n" +
			"composition:\n  includes:\n    - source: ./base/knowledge.yaml\n" +
			"manifests:\n  - id: other\n    url: https://example.org/knowledge.yaml\n    local_mirror: ./mirror/knowledge.yaml\n" +
			"units:\n" + unitYAML("own", "own.md"),
		"own.md":                "own",
		"base/knowledge.yaml":   head + unitYAML("included", "included.md"),
		"base/included.md":      "included",
		"mirror/knowledge.yaml": head + unitYAML("federated", "federated.md"),
		"mirror/federated.md":   "federated",
	})
	c := open(t, dir, options())
	var codes []string
	for _, w := range c.Warnings() {
		codes = append(codes, w.Code)
	}
	want := []string{CodeCompositionNotResolved, CodeFederationNotResolved}
	if !reflect.DeepEqual(codes, want) {
		t.Errorf("warnings %v, want %v", codes, want)
	}
	// Without an include nothing is missing: an exclude changes included units.
	without := open(t, writeTree(t, map[string]string{
		"knowledge.yaml": "composition:\n  excludes: [own]\n" + head + unitYAML("own", "own.md"),
	}), options())
	if ws := without.Warnings(); len(ws) != 0 || len(without.units) != 1 {
		t.Errorf("a composition without includes: %+v, %d units", ws, len(without.units))
	}
	cs := overMemory(t, newServer(t, c, mcpserver.Config{}))
	if got := listed(t, cs); !reflect.DeepEqual(got, []string{"own"}) {
		t.Errorf("listed %v", got)
	}
	var list mcpserver.ManifestsOutput
	call(t, cs, mcpserver.ToolListManifests, nil, &list)
	if len(list.Results) != 1 || list.Results[0].ID != "other" {
		t.Errorf("federation: %+v", list.Results)
	}
	if len(list.Served) != 1 || !reflect.DeepEqual(list.Served[0].Trust.Reasons, []string{}) {
		t.Errorf("served: %+v; a unit that is not loaded is no reason of the tier", list.Served)
	}
	if got := warned(list.Warnings); !reflect.DeepEqual(got, want) {
		t.Errorf("list_manifests warns %v, want %v", got, want)
	}
	// A search looks at this manifest only, unless it asks for others; a
	// composition is part of this manifest.
	var found mcpserver.SearchOutput
	call(t, cs, mcpserver.ToolSearch, map[string]any{"query": "handbook"}, &found)
	if got := warned(found.Warnings); !reflect.DeepEqual(got, want[:1]) {
		t.Errorf("search_knowledge warns %v, want %v", got, want[:1])
	}
}

func sameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}
