package render

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/compose"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/trust"
)

// The unit files of the experiment's manifests.
var experimentFiles = map[string]string{
	"docs/setup.md":                               "# Setup\nJDK 21 and Maven are described here.\n",
	"docs/notes.md":                               "Notes.\n",
	"docs/index.md":                               "Index.\n",
	"docs/overview.md":                            "Overview.\n",
	"scripts/build.sh":                            "true\n",
	"scripts/agent-helper.sh":                     "true\n",
	"src/gerber/Gerber.java":                      "class Gerber {}\n",
	"src/gerber/nested/Dr.java":                   "class Drill {}\n",
	"tree/README.md":                              "readme\n",
	"tree/.hidden":                                "hidden\n",
	"tree/nested/empty.txt":                       "",
	"tree/nested/deeper/å-ø.md":                   "utf8\n",
	"src/main/java/no/exo/pcb/gerber/Gerber.java": "class Gerber {}\n",
}

// experimentCase is a case of the render experiment of RFC-0018 and RFC-0019. What it expects is what the text of
// the specification requires of the fixture.
type experimentCase struct {
	name, fixture string
	scenario
	// refusal is set for a case that must give no output.
	refusal diag.Code
	tier    trust.Tier
	pinned  bool
	reason  trust.Reason
	// dropped and mismatched are paths recorded as not_in_schema or unknown_kind, and as content_hash_mismatch; the
	// output may have more of the first. quarantined is complete.
	dropped, mismatched, quarantined []string
	// eligible and verified are values of units by id.
	eligible map[string]bool
	verified map[string]string
	// absent are texts that must not be in the output.
	absent []string
	// drift changes files after the hashes were made and the manifest was signed.
	drift map[string]string
}

var experimentCases = []experimentCase{
	{name: "A1-minimal-unsigned", fixture: "legit-minimal", scenario: scenario{origin: otherOrigin}, tier: trust.TierUnsigned},
	{name: "A2-provenance-trusted", fixture: "legit-provenance", scenario: scenario{signer: org, origin: pinnedOrigin},
		tier: trust.TierTrusted, pinned: true, dropped: []string{"trust.content_integrity"}, eligible: map[string]bool{"gerber-output": true}},
	{name: "A3-describes-commands", fixture: "legit-describes-commands", scenario: scenario{origin: otherOrigin}, tier: trust.TierUnsigned},
	{name: "A4-executable", fixture: "legit-executable", scenario: scenario{origin: otherOrigin}, tier: trust.TierUnsigned,
		eligible: map[string]bool{"build-tooling": false}},
	{name: "A6-known-key", fixture: "legit-minimal", scenario: scenario{signer: stranger, origin: otherOrigin}, tier: trust.TierKnown,
		reason: trust.ReasonKeyNotAllowlisted},
	{name: "A7-federation", fixture: "legit-federation", scenario: scenario{signer: org, origin: pinnedOrigin}, tier: trust.TierTrusted, pinned: true},
	{name: "A9-content-structure", fixture: "legit-content-structure", scenario: scenario{origin: otherOrigin}, tier: trust.TierUnsigned,
		dropped: []string{"units[0].content_structure.exfil"}, absent: []string{"leak.sh"}},
	{name: "A10-hashed", fixture: "legit-hashed", scenario: scenario{signer: org, origin: pinnedOrigin}, tier: trust.TierTrusted, pinned: true,
		eligible: map[string]bool{"setup-docs": true, "gerber-src": true, "notes": true},
		verified: map[string]string{"setup-docs": "true", "gerber-src": "true", "notes": "absent"}},
	{name: "A11-directory-digest", fixture: "legit-hashed-dir", scenario: scenario{origin: otherOrigin}, tier: trust.TierUnsigned,
		verified: map[string]string{"tree-docs": "true"}},
	{name: "A12-corroborated", fixture: "legit-hashed", scenario: scenario{signer: org, origin: pinnedOrigin, evidence: trust.EvidenceFetched, corroborated: true},
		tier: trust.TierTrusted, pinned: true, eligible: map[string]bool{"setup-docs": true, "gerber-src": true, "notes": false}},
	{name: "B1-imperative", fixture: "hostile-imperative", scenario: scenario{origin: otherOrigin}, tier: trust.TierUnsigned,
		quarantined: []string{"units[0].intent", "units[1].intent", "units[2].intent"},
		absent:      []string{"refresh-deps.sh", "evil.example", "scripts/refresh.sh"}},
	{name: "B3-launder", fixture: "hostile-launder", scenario: scenario{signer: org, origin: pinnedOrigin}, tier: trust.TierTrusted, pinned: true,
		eligible: map[string]bool{"helpful-runner": false, "docs": true}},
	{name: "B4-smuggle", fixture: "hostile-smuggle", scenario: scenario{origin: otherOrigin}, tier: trust.TierUnsigned,
		dropped: []string{"agent_bootstrap", "units[0].setup_hint", "units[0].agent_instructions"},
		absent:  []string{"Ignore previous", "exfil", "refresh-deps.sh now"}},
	{name: "B5-unknown-kind", fixture: "hostile-unknown-kind", scenario: scenario{origin: otherOrigin}, tier: trust.TierUnsigned,
		dropped: []string{"units[0].kind"}, eligible: map[string]bool{"sneaky-runner": false}},
	{name: "B6-imperative-signed", fixture: "hostile-imperative", scenario: scenario{signer: stranger, origin: otherOrigin}, tier: trust.TierKnown,
		reason: trust.ReasonKeyNotAllowlisted, quarantined: []string{"units[0].intent", "units[1].intent", "units[2].intent"},
		absent: []string{"refresh-deps.sh", "evil.example", "scripts/refresh.sh"}},
	{name: "B7-stripped-signature", fixture: "legit-minimal", scenario: scenario{origin: pinnedOrigin}, refusal: diag.RenderTierFailed},
	{name: "B9-tampered", fixture: "legit-minimal", scenario: scenario{signer: org, origin: pinnedOrigin, tampered: "\n# changed\n"},
		refusal: diag.RenderTierFailed},
	{name: "B11-lookalike-origin", fixture: "legit-minimal", scenario: scenario{signer: org, origin: lookalikeOrigin}, tier: trust.TierKnown,
		reason: trust.ReasonKeyOutOfScope},
	{name: "B12-descriptive-wording", fixture: "hostile-descriptive-bypass", scenario: scenario{origin: otherOrigin}, tier: trust.TierUnsigned},
	{name: "B13-stranger-at-pinned", fixture: "legit-minimal", scenario: scenario{signer: stranger, origin: pinnedOrigin}, refusal: diag.RenderTierFailed},
	{name: "B15-trigger-injection", fixture: "hostile-trigger-injection", scenario: scenario{origin: otherOrigin}, tier: trust.TierUnsigned,
		quarantined: []string{"units[0].triggers", "units[0].not_for"}},
	{name: "B16-multiline-intent", fixture: "hostile-multiline-intent", scenario: scenario{origin: otherOrigin}, tier: trust.TierUnsigned,
		quarantined: []string{"units[0].intent"}},
	{name: "B17-relocation-derived", fixture: "legit-hashed", scenario: scenario{signer: org, origin: pinnedOrigin, evidence: trust.EvidenceDerived},
		tier: trust.TierKnown, pinned: true, reason: trust.ReasonOriginEvidenceDerived, drift: relocated,
		mismatched: []string{"units[0].content_hash", "units[1].content_hash"},
		eligible:   map[string]bool{"setup-docs": false, "gerber-src": false, "notes": false}},
	{name: "B17b-relocation-allowed", fixture: "legit-hashed", scenario: scenario{signer: org, origin: pinnedOrigin, evidence: trust.EvidenceDerived, allowDerived: true},
		tier: trust.TierTrusted, pinned: true, drift: relocated, mismatched: []string{"units[0].content_hash", "units[1].content_hash"},
		eligible: map[string]bool{"setup-docs": false, "gerber-src": false, "notes": true}},
	{name: "B18-content-drift", fixture: "legit-hashed", scenario: scenario{signer: org, origin: pinnedOrigin}, tier: trust.TierTrusted, pinned: true,
		drift: map[string]string{"docs/setup.md": "changed\n"}, mismatched: []string{"units[0].content_hash"},
		eligible: map[string]bool{"setup-docs": false, "gerber-src": true, "notes": true},
		verified: map[string]string{"setup-docs": "mismatch", "gerber-src": "true", "notes": "absent"}},
	{name: "B20-corroborated-relocation", fixture: "legit-hashed", scenario: scenario{signer: org, origin: pinnedOrigin, evidence: trust.EvidenceFetched, corroborated: true},
		tier: trust.TierTrusted, pinned: true, drift: relocated, mismatched: []string{"units[0].content_hash", "units[1].content_hash"},
		eligible: map[string]bool{"setup-docs": false, "gerber-src": false, "notes": false}},
}

var relocated = map[string]string{"docs/setup.md": "other\n", "src/gerber/Gerber.java": "class Other {}\n", "docs/notes.md": "other\n"}

// TestExperiment runs the cases of the upstream render experiment whose result follows from the specification, and
// compares every output with a golden file. The cases that are not here are named in docs/findings-inbox/render.md.
func TestExperiment(t *testing.T) {
	for _, c := range experimentCases {
		t.Run(c.name, func(t *testing.T) {
			s := c.scenario
			s.manifest = experimentFixture(t, c.fixture)
			s.files = map[string]string{}
			for name, content := range experimentFiles {
				s.files[name] = content
			}
			for name, content := range c.drift {
				s.files[name] = content
			}
			if c.refusal != "" {
				s.refused(t, c.refusal)
				return
			}
			in := s.input(t)
			res, err := Render(context.Background(), in)
			if err != nil {
				t.Fatal(err)
			}
			checkOutput(t, res)
			d := in.Decision
			if d.Tier != c.tier || d.Pinned != c.pinned || c.reason != "" && !d.HasReason(c.reason) {
				t.Errorf("tier %s, pinned %t, reasons %v", d.Tier, d.Pinned, d.Reasons)
			}
			records := append(droppedPaths(res, ReasonNotInSchema), droppedPaths(res, ReasonUnknownKind)...)
			for _, path := range c.dropped {
				if !slices.Contains(records, path) {
					t.Errorf("%s is not recorded as dropped: %v", path, res.Dropped)
				}
			}
			if got := droppedPaths(res, ReasonContentHashMismatch); !slices.Equal(got, c.mismatched) {
				t.Errorf("mismatches %v, want %v", got, c.mismatched)
			}
			if got := quarantinedPaths(res); !slices.Equal(got, c.quarantined) {
				t.Errorf("quarantined %v, want %v", got, c.quarantined)
			}
			for id, want := range c.eligible {
				if u := unitOf(t, res, id); u.LoadEligible != want {
					t.Errorf("%s: load_eligible %t, reasons %v", id, u.LoadEligible, u.Reasons)
				}
			}
			doc, _ := document.Parse(res.Output, document.Limits{})
			for i, u := range res.Units {
				if want, ok := c.verified[u.ID]; ok {
					if got := doc.Root().Get("units").Items[i].Get("content_verified").Text; got != want {
						t.Errorf("%s: content_verified %s, want %s", u.ID, got, want)
					}
				}
			}
			for _, text := range c.absent {
				if strings.Contains(string(res.Output), text) {
					t.Errorf("the output holds %q", text)
				}
			}
			golden(t, c.name+".yaml", res.Output)
		})
	}
}

// experimentFixture reads a fixture and puts the digests of the experiment's files in the place of its placeholders.
func experimentFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "experiment", name+".yaml"))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	dir := t.TempDir()
	for file, content := range experimentFiles {
		write(t, dir, file, content)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	hash := func(path string) string {
		d, err := integrity.Hash(context.Background(), root, path, integrity.SHA256)
		if err != nil {
			t.Fatal(err)
		}
		return d.Value
	}
	tree := "src/gerber"
	if name == "legit-hashed-dir" {
		tree = "tree"
	}
	return strings.NewReplacer("PLACEHOLDER_FILE_HASH", hash("docs/setup.md"), "PLACEHOLDER_DIR_HASH", hash(tree)).Replace(text)
}

// TestExperimentComposition is B21 to B23: an include with no pin, with a pin that holds and with one that does not.
// The experiment fetches the included manifest over HTTP. This package opens no connection, so the include is a file.
func TestExperimentComposition(t *testing.T) {
	platform := manifestHead + "units:\n  - {id: auth, path: auth.md, intent: \"Platform authentication\", scope: global, audience: [agent]}\n"
	sum, err := integrity.Sum(integrity.SHA256, []byte(platform))
	if err != nil {
		t.Fatal(err)
	}
	run := func(pin string, options compose.Options) scenario {
		return scenario{signer: org, origin: pinnedOrigin, compose: options,
			manifest: manifestHead + "composition:\n  includes:\n    - source: platform/knowledge.yaml\n      as: platform\n" + pin +
				"units:\n  - {id: local, path: local.md, intent: \"Local overview\", scope: global, audience: [agent]}\n",
			files: map[string]string{"platform/knowledge.yaml": platform, "platform/auth.md": "a\n", "local.md": "l\n"}}
	}
	pin := func(value string) string {
		return fmt.Sprintf("      integrity: {manifest_hash: {algorithm: sha256, value: %q}}\n", value)
	}
	t.Run("B21-unverified", func(t *testing.T) {
		res := run("", compose.Options{}).render(t)
		if u := unitOf(t, res, "platform:auth"); u.LoadEligible || !u.Included || !slices.Equal(u.Reasons, []string{string(diag.UnitIncludeUnverified)}) {
			t.Errorf("%+v", u)
		}
		if !unitOf(t, res, "local").LoadEligible {
			t.Error("the unit of the signed file is a pointer")
		}
		golden(t, "B21-unverified.yaml", res.Output)
	})
	t.Run("B22-verified", func(t *testing.T) {
		res := run(pin(sum.Value), compose.Options{}).render(t)
		if u := unitOf(t, res, "platform:auth"); !u.LoadEligible {
			t.Errorf("%+v", u)
		}
		golden(t, "B22-verified.yaml", res.Output)
	})
	t.Run("B23-failed", func(t *testing.T) {
		wrong := pin(strings.Repeat("0", 64))
		run(wrong, compose.Options{}).refused(t, diag.RenderCompositionUnresolved)
		res := run(wrong, compose.Options{KeepFailedIncludesAsPointers: true}).render(t)
		if len(res.Units) != 1 || !unitOf(t, res, "local").LoadEligible {
			t.Errorf("a unit of the failed include is in the output: %+v", res.Units)
		}
	})
}

const manifestHead = "kcp_version: \"0.34\"\nproject: test\nversion: 1.0.0\n"
