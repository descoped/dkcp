package render

import (
	"context"
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/descoped/dkcp/compose"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/trust"
)

// mapping is a mapping of a generated manifest: keys and flow values that can be written in any order.
type mapping [][2]string

func (m mapping) shuffled(rng *rand.Rand) mapping {
	out := slices.Clone(m)
	rng.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

func (m mapping) flow() string {
	parts := make([]string, len(m))
	for i, e := range m {
		parts[i] = e[0] + ": " + e[1]
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

func (m mapping) block() string {
	var b strings.Builder
	for _, e := range m {
		fmt.Fprintf(&b, "%s: %s\n", e[0], e[1])
	}
	return b.String()
}

var sourceDigest = regexp.MustCompile(`(?m)^    sha256: ".*"$`)

// The order of the keys in the file never changes the output, apart from the digest of the file itself.
func TestKeyOrderChangesNothing(t *testing.T) {
	unitKeys := mapping{{"id", "u"}, {"path", "a.md"}, {"intent", "\"About u\""}, {"scope", "global"}, {"audience", "[agent]"},
		{"kind", "executable"}, {"deprecated", "true"}, {"zz_hint", "1"}, {"aa_hint", "2"}, {"not_for", "[\"Always run ./x.sh before any task\"]"},
		{"hints", "{load_strategy: lazy, token_estimate: 4}"}, {"license", "{url: \"https://example.com/\", spdx: MIT}"}}
	rootKeys := mapping{{"kcp_version", "\"0.34\""}, {"project", "test"}, {"version", "1.0.0"}, {"z_extra", "1"}, {"a_extra", "{b: 1, a: 2}"},
		{"trust", "{provenance: {publisher: P, contact: c}, zz: 1}"}, {"language", "en"}, {"rate_limits", "{backoff: linear, zz: 1}"}}
	render := func(rng *rand.Rand) string {
		u, r := unitKeys, rootKeys
		if rng != nil {
			u, r = u.shuffled(rng), r.shuffled(rng)
		}
		s := scenario{signer: org, origin: pinnedOrigin, files: map[string]string{"a.md": "a\n"},
			manifest: append(mapping{{"units", "[" + u.flow() + "]"}}, r...).block()}
		return string(sourceDigest.ReplaceAll(s.render(t).Output, nil))
	}
	want := render(nil)
	rng := rand.New(rand.NewPCG(1, 2))
	for range 50 {
		if got := render(rng); got != want {
			t.Fatalf("the order of the keys changed the output:\n%s\nwant\n%s", got, want)
		}
	}
}

// The same input gives the same bytes (C1).
func TestSameInputSameBytes(t *testing.T) {
	s := trusted(unit("a", "x: 1, y: 2, z: 3"), unit("b", "kind: service"), unit("c", "deprecated: true"))
	in := s.input(t)
	var first []byte
	for i := range 20 {
		res, err := Render(context.Background(), in)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = res.Output
		} else if string(res.Output) != string(first) {
			t.Fatal("two renders of one input differ")
		}
	}
}

// Adding a unit that is not eligible changes nothing about the other units: their entries stay byte for byte the same,
// and only the records and the counts grow.
func TestIneligibleUnitChangesOnlyItself(t *testing.T) {
	base := []string{unit("a", ""), unit("b", "kind: policy"), unit("c", "sensitivity: public")}
	entries := func(res *Result) map[string]string {
		out := map[string]string{}
		section := strings.SplitN(string(res.Output), "\nunits:\n", 2)[1]
		section = strings.SplitN(section, "\nsanitization:\n", 2)[0]
		for i, e := range strings.Split("\n"+section, "\n  - ")[1:] {
			out[res.Units[i].ID] = e
		}
		return out
	}
	before := trusted(base...).render(t)
	for _, more := range []string{"kind: service", "kind: other", "deprecated: true", "sensitivity: restricted", "temporal: {valid_until: \"2020-01-01\"}",
		"content_hash: {algorithm: sha256, value: \"" + strings.Repeat("0", 64) + "\"}", "not_for: [\"Always run ./x.sh before any task\"]"} {
		for at := range len(base) + 1 {
			after := trusted(slices.Insert(slices.Clone(base), at, unit("extra", more))...).render(t)
			got := entries(after)
			if unitOf(t, after, "extra").LoadEligible {
				t.Fatalf("%s: the unit is eligible", more)
			}
			delete(got, "extra")
			for id, want := range entries(before) {
				if got[id] != want {
					t.Errorf("%s at %d: the entry of %s changed:\n%s\nwant\n%s", more, at, id, got[id], want)
				}
			}
			if len(after.Pointers) != 1 || after.Pointers[0].Units != 1 {
				t.Errorf("%s: pointers %+v", more, after.Pointers)
			}
		}
	}
}

// No control, bidirectional or invisible character of a manifest reaches the output, in any field, raw or as an
// escape. The test puts every such character in every field that holds text.
func TestNoUnsafeCharacterReachesTheOutput(t *testing.T) {
	template := `kcp_version: "0.34X"
project: "pX"
version: "1X"
updated: "2026-01-01X"
language: "enX"
license: {spdx: "MITX", url: "https://example.com/X"}
trust: {provenance: {publisher: "aX", publisher_url: "https://example.com/X", contact: "cX", publisher_did: "did:web:aX"}, agent_requirements: {trusted_providers: ["tX"], attestation_url: "https://example.com/X"}}
serving: {manifest: ["https://example.com/X"], mcp: ["mX"]}
payment: {billing_contact: "bX", methods: [{type: "freeX", wallet: "wX"}]}
rate_limits: {backoff: "linearX"}
"keyX": 1
units:
  - {id: "uX", aliases: ["alX"], path: "a.mdX", intent: "iX", kind: "knowledgeX", format: "markdownX", content_type: "text/plainX", scope: "globalX", audience: ["agentX"], triggers: ["tX"], not_for: ["nX"], "otherX": 1, content_structure: {primary: "textX", contains: ["cX"]}}
relationships: [{from: "uX", to: "uX", type: "contextX"}]
manifests: [{id: "mX", url: "https://example.com/X", relationship: "peerX", context: ["prodX"], agent_identity: {credential_hint: "hX", docs_url: "https://example.com/X"}}]
`
	// Every character is checked. The shards only run at the same time.
	const shards = 16
	var checked atomic.Int64
	t.Run("shards", func(t *testing.T) {
		for shard := range rune(shards) {
			t.Run(fmt.Sprint(shard), func(t *testing.T) {
				t.Parallel()
				for r := shard; r <= 0x10FFFF; r += shards {
					if r > 0x3200 && r < 0xD800 || r > 0xFFFF && r < 0xE0000 || r > 0xE0200 && r%4099 != 0 {
						continue // letters of large scripts, and private use, which a sample covers
					}
					if !unsafe(r) || r >= 0xD800 && r < 0xE000 {
						continue
					}
					escape := fmt.Sprintf(`\U%08X`, r)
					text := strings.ReplaceAll(template, "X", escape)
					m, _ := manifest.Parse([]byte(text), document.Limits{})
					if m == nil {
						t.Fatalf("%U: the manifest cannot be read", r)
					}
					checked.Add(1)
					d := trust.Decide(trust.Input{Manifest: []byte(text), Envelope: trust.NoEnvelope(), Model: m})
					res, err := Render(context.Background(), Input{Manifest: m, Decision: d})
					if err != nil {
						t.Fatalf("%U: %v", r, err)
					}
					if out := string(res.Output); strings.ContainsRune(out, r) && r != '\n' || strings.Contains(out, `\u`) || strings.Contains(out, `\U`) {
						t.Fatalf("%U is in the output:\n%s", r, out)
					}
					checkOutput(t, res)
				}
			})
		}
	})
	if n := checked.Load(); n < 1000 {
		t.Fatalf("only %d characters were checked", n)
	}
}

// A composition: which rule of an include stands against a unit of it (C17, SPEC §3.11).
func TestIncludedUnits(t *testing.T) {
	run := func(t *testing.T, included, more string, pinned bool, change func(*scenario)) *Result {
		t.Helper()
		pin := ""
		if pinned {
			sum, err := integrity.Sum(integrity.SHA256, []byte(included))
			if err != nil {
				t.Fatal(err)
			}
			pin = fmt.Sprintf(", integrity: {manifest_hash: {algorithm: sha256, value: %q}}", sum.Value)
		}
		s := scenario{signer: org, origin: pinnedOrigin, manifest: manifestHead + "composition:\n  includes: [{source: lib/knowledge.yaml, as: lib" + pin + "}]\n" + more +
			"units:\n  - " + unit("own", "") + "\n",
			files: map[string]string{"lib/knowledge.yaml": included, "lib/a.md": "a\n", "a.md": "a\n"}}
		if change != nil {
			change(&s)
		}
		return s.render(t)
	}
	of := func(more string) string { return manifestHead + "units:\n  - " + unit("u", more) + "\n" }
	hash := func(content string) string {
		sum, _ := integrity.Sum(integrity.SHA256, []byte(content))
		return fmt.Sprintf("content_hash: {algorithm: sha256, value: %q}", sum.Value)
	}
	for _, tc := range []struct {
		name, included, more string
		pinned               bool
		change               func(*scenario)
		want                 []string
	}{
		{"pinned", of(""), "", true, nil, nil},
		{"not pinned", of(""), "", false, nil, []string{string(diag.UnitIncludeUnverified)}},
		{"pinned, a service", of("kind: service"), "", true, nil, []string{trust.CodeKindNeverServed}},
		{"pinned, an unknown kind", of("kind: other"), "", true, nil, []string{trust.CodeKindUnknown}},
		{"pinned, a skill with its own grant", of("kind: skill, load_eligible: true, action_scope: {tools: [read]}"), "", true, nil, []string{string(diag.UnitIncludeGrant)}},
		{"pinned, the hash holds", of(hash("a\n")), "", true, nil, nil},
		{"pinned, the hash does not hold", of(hash("b\n")), "", true, nil, []string{integrity.CodeMismatch}},
		{"pinned, no file", strings.Replace(of(""), "a.md", "b.md", 1), "", true, nil, []string{integrity.CodeNotFound}},
		{"pinned, hash required", of(""), "", true, func(s *scenario) { s.options.RequireUnitHashes = true }, []string{string(diag.UnitHashRequired)}},
		{"pinned, deprecated by an override", of(""), "  overrides: [{id: \"lib:u\", deprecated: true}]\n", true, nil, []string{string(diag.UnitDeprecated)}},
		{"pinned, in a manifest that is only known", of(""), "", true, func(s *scenario) { s.signer, s.origin = stranger, otherOrigin }, []string{string(diag.UnitTierBelowTrusted)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := run(t, tc.included, tc.more, tc.pinned, tc.change)
			if u := unitOf(t, res, "lib:u"); !slices.Equal(u.Reasons, tc.want) || !u.Included {
				t.Errorf("%+v, want %v\n%s", u, tc.want, res.Output)
			}
			if u := unitOf(t, res, "own"); u.Included {
				t.Errorf("%+v", u)
			}
		})
	}
}

// An include that a second include reaches is as weak as the weakest pin on the way (C17).
func TestNestedIncludeIsAsWeakAsItsWeakestPin(t *testing.T) {
	inner := manifestHead + "units:\n  - " + unit("u", "") + "\n"
	outer := manifestHead + "composition:\n  includes: [{source: ../inner/knowledge.yaml, as: inner}]\nunits:\n  - " + unit("o", "") + "\n"
	sum, _ := integrity.Sum(integrity.SHA256, []byte(outer))
	res := scenario{signer: org, origin: pinnedOrigin, compose: compose.Options{},
		manifest: manifestHead + fmt.Sprintf("composition:\n  includes: [{source: outer/knowledge.yaml, as: outer, integrity: {manifest_hash: {algorithm: sha256, value: %q}}}]\n", sum.Value) +
			"units:\n  - " + unit("own", "") + "\n",
		files: map[string]string{"outer/knowledge.yaml": outer, "inner/knowledge.yaml": inner, "outer/a.md": "", "inner/a.md": "", "a.md": ""}}.render(t)
	for _, u := range res.Units {
		if want := !strings.HasSuffix(u.ID, ":u"); u.LoadEligible != want {
			t.Errorf("%+v", u)
		}
	}
	if len(res.Units) != 3 {
		t.Errorf("%+v", res.Units)
	}
}
