package compose

import (
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/validate"
)

// Rule: a manifest without a composition block is its own composition, as
// written.
func TestNoCompositionBlock(t *testing.T) {
	files := map[string]string{"knowledge.yaml": doc("language: en\n", u("a"), u("b"), u("a"))}
	res := ok(t, files)
	if res.Manifest != res.Sources[0].Manifest {
		t.Error("the manifest was copied or changed")
	}
	if len(res.Units) != 3 || res.Units[0].DeclaredID != "a" || res.Units[0].Included {
		t.Errorf("provenance = %+v", res.Units)
	}
	wantCodes(t, res)
	if len(res.Sources) != 1 || !res.Sources[0].Entry || len(res.Includes) != 0 {
		t.Errorf("sources = %+v, includes = %+v", res.Sources, res.Includes)
	}
}

// Rule: the order is includes in the order written, then overrides, then
// excludes, then the manifest's own units (SPEC §3.11, "Resolution order").
func TestResolutionOrder(t *testing.T) {
	files := map[string]string{
		"knowledge.yaml": doc(`composition:
  includes:
    - source: one.yaml
    - source: two.yaml
  overrides:
    - id: a
      intent: "Overridden"
    - id: d
      intent: "Applied before the exclude"
    - id: local
      intent: "An override never reaches a unit of this file"
  excludes:
    - id: d
    - id: local
`, u("local"), u("b", "triggers: [local-b]")),
		"one.yaml": doc("", u("a"), u("b"), u("c")),
		"two.yaml": doc("", u("d"), u("e")),
	}
	res := ok(t, files)
	wantIDs(t, res, "a", "c", "e", "local", "b")
	if a, p := unitOf(t, res, "a"); a.Intent.Value() != "Overridden" || !slices.Equal(p.Overridden, []string{"intent"}) {
		t.Errorf("a = %q, overridden %v", a.Intent.Value(), p.Overridden)
	}
	if local, _ := unitOf(t, res, "local"); local.Intent.Value() != "What is local?" {
		t.Errorf("an override or an exclude reached a local unit: %q", local.Intent.Value())
	}
	if b, p := unitOf(t, res, "b"); !slices.Equal(b.Triggers.Value(), []string{"local-b"}) || p.Included {
		t.Errorf("b = %v, included %v", b.Triggers.Value(), p.Included)
	}
	// One info per unpinned include, the two targets no include supplies,
	// and the local unit that replaces an included one.
	wantCodes(t, res,
		diag.CompositionIncludeUnverified, diag.CompositionIncludeUnverified,
		diag.CompositionTargetUnknown, diag.CompositionTargetUnknown, diag.CompositionLocalReplaces)
}

// Rule: where two includes supply the same id the later include wins, and
// the unit stands where the later include puts it (SPEC §3.11: "later wins
// on id collision").
func TestLaterIncludeWins(t *testing.T) {
	files := map[string]string{
		"knowledge.yaml": doc(includes("source: one.yaml", "source: two.yaml")),
		"one.yaml":       doc("", u("a"), u("shared", "access: restricted"), u("b")),
		"two.yaml":       doc("", u("c"), u("shared", "access: public")),
	}
	res := ok(t, files)
	wantIDs(t, res, "a", "b", "c", "shared")
	shared, p := unitOf(t, res, "shared")
	if shared.EffectiveAccess() != "public" || res.Sources[p.Source].ID.Name != "two.yaml" {
		t.Errorf("shared = %s from %s", shared.EffectiveAccess(), res.Sources[p.Source].ID.Name)
	}
	collisions := find(res.Diagnostics, diag.CompositionIDCollision)
	if len(collisions) != 1 || collisions[0].Severity != diag.SeverityWarning || collisions[0].Unit != "shared" ||
		!strings.Contains(collisions[0].Message, "one.yaml") || !strings.Contains(collisions[0].Message, "two.yaml") {
		t.Errorf("collision diagnostics = %v", collisions)
	}
}

// Rule: a unit of the composing manifest with the id of an included unit
// replaces it as a whole. No field of the included unit is inherited
// (SPEC §3.11: "wins on all collisions").
func TestLocalUnitReplacesIncluded(t *testing.T) {
	files := map[string]string{
		"knowledge.yaml": doc(includes("source: base.yaml"), u("a")),
		"base.yaml": doc("", u("a", "kind: skill", "load_eligible: true", "access: restricted",
			"triggers: [deploy]", "authority:\n  execute: initiative"), u("b")),
	}
	res := ok(t, files)
	wantIDs(t, res, "b", "a")
	a, p := unitOf(t, res, "a")
	if p.Included || p.Source != 0 {
		t.Errorf("provenance = %+v", p)
	}
	if a.IsLoadEligible() || !a.Kind.IsAbsent() || !a.Triggers.IsAbsent() || !a.Access.IsAbsent() || !a.Authority.IsAbsent() {
		t.Errorf("the local unit inherited from the included one: %+v", a)
	}
	if got := find(res.Diagnostics, diag.CompositionLocalReplaces); len(got) != 1 || got[0].Severity != diag.SeverityInfo {
		t.Errorf("diagnostics = %v", res.Diagnostics)
	}
}

// Rule: "as" puts "prefix:" on every unit id of the include and on every
// reference to a unit id in it (SPEC §3.11: "Applied as <prefix>:<id>").
func TestPrefix(t *testing.T) {
	files := map[string]string{
		"knowledge.yaml": doc(includes("source: base.yaml\nas: base", "source: base.yaml\nas: other"),
			u("local", "temporal:\n  superseded_by: base:a")),
		"base.yaml": doc("relationships:\n  - from: a\n    to: b\n    type: enables\n",
			u("a", "depends_on: [b, missing]", "supersedes: b", "aliases: [first]",
				"temporal:\n  superseded_by: b", "discovery:\n  contradicted_by: b",
				"hints:\n  summary_unit: b\n  summary_of: b\n  chunk_of: b"),
			u("b", "kind: playbook", "steps:\n  - id: one\n    uses: a\n    depends_on: [zero]\n  - id: two\n    action: \"Inline\"")),
	}
	res := ok(t, files)
	wantIDs(t, res, "base:a", "base:b", "other:a", "other:b", "local")
	a, p := unitOf(t, res, "base:a")
	if p.DeclaredID != "a" || !p.Included {
		t.Errorf("provenance = %+v", p)
	}
	if got := a.DependsOn.Value(); !slices.Equal(got, []string{"base:b", "base:missing"}) {
		t.Errorf("depends_on = %v", got)
	}
	hints := a.Hints.Value()
	if a.Supersedes.Value() != "base:b" || a.Temporal.Value().SupersededBy.Value() != "base:b" ||
		a.Discovery.Value().ContradictedBy.Value() != "base:b" ||
		hints.SummaryUnit.Value() != "base:b" || hints.SummaryOf.Value() != "base:b" || hints.ChunkOf.Value() != "base:b" {
		t.Errorf("references = %+v", a)
	}
	if got := a.Aliases.Value(); !slices.Equal(got, []string{"first"}) {
		t.Errorf("aliases = %v, want them unchanged", got)
	}
	b, _ := unitOf(t, res, "base:b")
	steps := b.Steps.Value()
	if steps[0].Uses.Value() != "base:a" || !slices.Equal(steps[0].DependsOn.Value(), []string{"zero"}) || !steps[1].Uses.IsAbsent() {
		t.Errorf("steps = %+v", steps)
	}
	rels := res.Manifest.Relationships.Value()
	if len(rels) != 2 || rels[0].From.Value() != "base:a" || rels[0].To.Value() != "base:b" || rels[1].From.Value() != "other:a" {
		t.Errorf("relationships = %+v", rels)
	}
	// The included manifest as written is untouched.
	if got := res.Sources[1].Manifest.Units.Value()[0].DependsOn.Value(); !slices.Equal(got, []string{"b", "missing"}) {
		t.Errorf("the source manifest was changed: %v", got)
	}
	if local, _ := unitOf(t, res, "local"); local.Temporal.Value().SupersededBy.Value() != "base:a" {
		t.Error("a reference of the composing manifest was changed")
	}
	// The alias is on both copies of the unit, and that is reported.
	wantCodes(t, res, diag.CompositionIncludeUnverified, diag.CompositionIncludeUnverified, diag.CompositionAliasCollision)
}

// Rule: a prefix is lowercase letters, digits, dots and hyphens. Anything
// else fails the composition; a prefix with a colon could make two ids of
// different includes collide.
func TestPrefixInvalid(t *testing.T) {
	for _, as := range []string{`""`, `"a:b"`, "Upper", `"a b"`, "a/b", "[x]", "under_score", strings.Repeat("a", 65)} {
		t.Run(as, func(t *testing.T) {
			files := map[string]string{
				"knowledge.yaml": doc(includes("source: base.yaml\nas: " + as)),
				"base.yaml":      doc("", u("a")),
			}
			res := run(t, files)
			if got := find(res.Diagnostics, diag.CompositionPrefixInvalid); len(got) != 1 || got[0].Severity != diag.SeverityError {
				t.Errorf("diagnostics = %v", res.Diagnostics)
			}
		})
	}
	for _, as := range []string{"a", "a.b-c", "9", strings.Repeat("a", 64)} {
		files := map[string]string{
			"knowledge.yaml": doc(includes("source: base.yaml\nas: " + as)),
			"base.yaml":      doc("", u("a")),
		}
		if res := run(t, files); res.Manifest == nil {
			t.Errorf("as: %s was refused: %v", as, res.Diagnostics)
		}
	}
}

// Rule: nested prefixes stack, outermost first.
func TestPrefixNested(t *testing.T) {
	files := map[string]string{
		"knowledge.yaml": doc(includes("source: b.yaml\nas: b") + "  overrides:\n    - id: b:c:x\n      intent: \"Top\"\n"),
		"b.yaml":         doc(includes("source: c.yaml\nas: c"), u("y", "depends_on: [c:x]")),
		"c.yaml":         doc("", u("x")),
	}
	res := ok(t, files)
	wantIDs(t, res, "b:c:x", "b:y")
	if y, _ := unitOf(t, res, "b:y"); !slices.Equal(y.DependsOn.Value(), []string{"b:c:x"}) {
		t.Errorf("depends_on = %v", y.DependsOn.Value())
	}
	x, p := unitOf(t, res, "b:c:x")
	if x.Intent.Value() != "Top" || p.DeclaredID != "x" || res.Sources[p.Source].ID.Name != "c.yaml" {
		t.Errorf("x = %q, %+v", x.Intent.Value(), p)
	}
}

// Rule: a field written on an override replaces that field of the unit, as
// a whole; a field not written is kept (SPEC §3.11).
func TestOverride(t *testing.T) {
	files := map[string]string{
		"knowledge.yaml": doc(includes("source: base.yaml\nas: p") + `  overrides:
    - id: p:a
      title: "An extension field"
      triggers: [one, two]
      temporal:
        valid_until: "2030-01-01"
      delegation:
        max_depth: 1
    - id: p:b
      temporal:
        valid_from: "2026-01-01"
    - id: p:a
      triggers: [three]
    - id: p:c
      intent: [not, text]
      language: [x]
      access: restricted
      load_eligible: false
    - id: missing
      intent: "No such unit"
    - id: a
      intent: "The id without its prefix names nothing"
`),
		"base.yaml": doc("", u("a", "triggers: [zero]", "depends_on: [b]",
			"temporal:\n  valid_from: \"2025-01-01\"\n  valid_until: \"2026-01-01\"",
			"delegation:\n  max_depth: 3\n  audit_chain: true"),
			u("b"), u("c", "kind: skill", "load_eligible: true", "access: public")),
	}
	res := ok(t, files)
	wantIDs(t, res, "p:a", "p:b", "p:c")

	a, p := unitOf(t, res, "p:a")
	if got := a.Triggers.Value(); !slices.Equal(got, []string{"three"}) {
		t.Errorf("triggers = %v, want the last override", got)
	}
	if a.Intent.Value() != "What is a?" || !slices.Equal(a.DependsOn.Value(), []string{"p:b"}) {
		t.Errorf("fields not written were not kept: %q %v", a.Intent.Value(), a.DependsOn.Value())
	}
	// A block is replaced as a whole, not merged.
	if window := a.Temporal.Value(); !window.ValidFrom.IsAbsent() || window.ValidUntil.Value() != "2030-01-01" {
		t.Errorf("temporal = %+v", window)
	}
	if d := a.Delegation.Value(); d.MaxDepth.Value() != 1 || !d.AuditChain.IsAbsent() {
		t.Errorf("delegation = %+v", d)
	}
	if node := a.Extra["title"]; node == nil || node.Text != "An extension field" {
		t.Errorf("extension field = %+v", a.Extra)
	}
	// In the order applied: per override, the fields in the order of the
	// unit model, then the extension fields.
	if want := []string{"triggers", "temporal", "delegation", "title", "triggers"}; !slices.Equal(p.Overridden, want) {
		t.Errorf("overridden = %v, want %v", p.Overridden, want)
	}
	if p.DeclaredID != "a" {
		t.Errorf("declared id = %q", p.DeclaredID)
	}

	// SPEC §3.11: an override MAY add a temporal block.
	if b, _ := unitOf(t, res, "p:b"); b.Temporal.Value().ValidFrom.Value() != "2026-01-01" {
		t.Errorf("temporal was not added: %+v", b.Temporal)
	}

	// A describing field with a value of the wrong type keeps the unit's
	// own value.
	c, pc := unitOf(t, res, "p:c")
	if c.Intent.Value() != "What is c?" || c.EffectiveAccess() != "restricted" || c.IsLoadEligible() {
		t.Errorf("c: intent %q, access %s, load eligible %v", c.Intent.Value(), c.EffectiveAccess(), c.IsLoadEligible())
	}
	if want := []string{"load_eligible", "access"}; !slices.Equal(pc.Overridden, want) {
		t.Errorf("overridden = %v, want %v", pc.Overridden, want)
	}

	unknown := find(res.Diagnostics, diag.CompositionTargetUnknown)
	if len(unknown) != 2 || unknown[0].Unit != "missing" || unknown[1].Unit != "a" || unknown[0].Severity != diag.SeverityWarning {
		t.Errorf("unknown targets = %v", unknown)
	}
	// The source manifest keeps its unit.
	if got := res.Sources[1].Manifest.Units.Value()[0].Triggers.Value(); !slices.Equal(got, []string{"zero"}) {
		t.Errorf("the source manifest was changed: %v", got)
	}
}

// Rule: an override may make a limiting field more permissive, because the
// specification lets it replace any field; each such field is reported.
func TestOverrideWidens(t *testing.T) {
	tests := []struct {
		name     string
		unit     []string // fields of the included unit
		override string   // fields of the override
		want     []string
	}{
		{"access narrowed", []string{"access: public"}, "access: restricted", nil},
		{"access widened", []string{"access: restricted"}, "access: public", []string{"access"}},
		{"access unknown to authenticated", []string{"access: secret"}, "access: authenticated", []string{"access"}},
		{"sensitivity narrowed", []string{"sensitivity: internal"}, "sensitivity: confidential", nil},
		{"sensitivity widened", []string{"sensitivity: confidential"}, "sensitivity: internal", []string{"sensitivity"}},
		{"sensitivity declared where there was none", nil, "sensitivity: restricted", []string{"sensitivity"}},
		{"sensitivity removed", []string{"compliance:\n  sensitivity: internal\n  regulations: [GDPR]"}, "compliance:\n  regulations: [GDPR]", nil},
		{"sensitivity through compliance", []string{"compliance:\n  sensitivity: restricted"}, "compliance:\n  sensitivity: public", []string{"sensitivity"}},
		{"authority narrowed", []string{"authority:\n  modify: initiative"}, "authority:\n  modify: denied", nil},
		{"authority widened", []string{"authority:\n  read: denied"}, "authority:\n  modify: initiative\n  deploy: initiative",
			[]string{"authority.read", "authority.modify", "authority.deploy"}},
		{"authority granted where there was none", nil, "authority:\n  execute: requires_approval", []string{"authority.execute"}},
		{"load_eligible granted", []string{"kind: skill"}, "load_eligible: true", []string{"load_eligible"}},
		{"load_eligible through kind", []string{"load_eligible: true"}, "kind: playbook", []string{"load_eligible"}},
		{"load_eligible removed", []string{"kind: skill", "load_eligible: true"}, "load_eligible: false", nil},
		{"indexing to none", []string{"indexing: no-train"}, "indexing: none", nil},
		{"indexing from open", []string{"indexing: open"}, "indexing: no-train", nil},
		{"indexing changed", []string{"indexing: none"}, "indexing: open", []string{"indexing"}},
		{"indexing unchanged", []string{"indexing: no-train"}, "indexing: no-train", nil},
		{"indexing declared where there was none", nil, "indexing: read-only", []string{"indexing"}},
		{"indexing none where there was none", nil, "indexing: none", nil},
		{"delegation tightened", []string{"delegation:\n  max_depth: 3"}, "delegation:\n  max_depth: 1\n  audit_chain: true", nil},
		{"delegation loosened", []string{"delegation:\n  max_depth: 1\n  audit_chain: true\n  human_in_the_loop:\n    required: true"},
			"delegation:\n  max_depth: 2", []string{"delegation.max_depth", "delegation.audit_chain", "delegation.human_in_the_loop.required"}},
		{"window narrowed", []string{"temporal:\n  valid_from: \"2026-01-01\"\n  valid_until: \"2027-01-01\""},
			"temporal:\n  valid_from: \"2026-06-01\"\n  valid_until: \"2026-12-01\"", nil},
		{"window widened", []string{"temporal:\n  valid_from: \"2026-01-01\"\n  valid_until: \"2027-01-01\""},
			"temporal:\n  valid_from: \"2025-06-01\"\n  valid_until: \"2028-01-01\"", []string{"temporal.valid_from", "temporal.valid_until"}},
		{"bound removed", []string{"temporal:\n  valid_until: \"2027-01-01\""}, "temporal:\n  recorded_at: \"2026-01-01\"", []string{"temporal.valid_until"}},
		{"describing fields only", []string{"access: restricted"}, "intent: \"Other\"\ntriggers: [x]", nil},
		{"restriction removed", []string{"compliance:\n  sensitivity: restricted\n  restrictions: [no-external-llm, no-logging]"},
			"compliance:\n  sensitivity: restricted\n  restrictions: [no-logging]", []string{"compliance.restrictions"}},
		{"restriction added", []string{"compliance:\n  restrictions: [no-logging]"},
			"compliance:\n  restrictions: [no-logging, no-external-llm]", nil},
		{"compliance block replaced", []string{"compliance:\n  regulations: [GDPR]\n  data_residency: [EEA]\n  restrictions: [no-logging]"},
			"compliance:\n  data_residency: [US]",
			[]string{"compliance.regulations", "compliance.restrictions", "compliance.data_residency"}},
		{"residency region added", []string{"compliance:\n  data_residency: [EEA]"}, "compliance:\n  data_residency: [EEA, US]",
			[]string{"compliance.data_residency"}},
		{"residency unchanged", []string{"compliance:\n  data_residency: [EEA, CH]"}, "compliance:\n  data_residency: [CH, EEA]", nil},
		{"not_for_strict switched off", []string{"not_for: [x]", "not_for_strict: true"}, "not_for_strict: false", []string{"not_for_strict"}},
		{"not_for entry removed while strict", []string{"not_for: [x, y]", "not_for_strict: true"}, "not_for: [y]", []string{"not_for"}},
		{"not_for entry removed, not strict", []string{"not_for: [x, y]"}, "not_for: [y]", nil},
		{"unreadable not_for replaced while strict", []string{"not_for: x", "not_for_strict: true"}, "not_for: [y]", []string{"not_for"}},
		{"not_for with an unreadable entry replaced while strict", []string{"not_for: [x, {topic: y}]", "not_for_strict: true"}, "not_for: [x]", []string{"not_for"}},
		{"not_for with only unreadable entries emptied while strict", []string{"not_for: [[y]]", "not_for_strict: true"}, "not_for: []", []string{"not_for"}},
		{"unreadable not_for replaced, not strict", []string{"not_for: x"}, "not_for: [y]", nil},
		{"unreadable not_for kept while strict", []string{"not_for: x", "not_for_strict: true"}, "not_for_strict: true", nil},
		{"unreadable successor removed", []string{"temporal:\n  superseded_by: [b]"}, "temporal:\n  recorded_at: \"2026-01-01\"", nil},
		{"compliance lists with an unreadable entry replaced",
			[]string{"compliance:\n  regulations: [GDPR, [x]]\n  restrictions: no-export\n  data_residency: [EEA, {x: y}]"},
			"compliance:\n  regulations: [GDPR]\n  restrictions: [no-export]\n  data_residency: [EEA]",
			[]string{"compliance.regulations", "compliance.restrictions", "compliance.data_residency"}},
		{"not_for entry added while strict", []string{"not_for: [x]", "not_for_strict: true"}, "not_for: [x, y]", nil},
		{"age limit raised", []string{"freshness_policy:\n  max_age_days: 30"}, "freshness_policy:\n  max_age_days: 31", []string{"freshness_policy.max_age_days"}},
		{"age limit removed", []string{"freshness_policy:\n  max_age_days: 30"}, "freshness_policy:\n  on_stale: block", []string{"freshness_policy.max_age_days"}},
		{"stale units no longer blocked", []string{"freshness_policy:\n  on_stale: block"}, "freshness_policy:\n  on_stale: degrade", []string{"freshness_policy.on_stale"}},
		{"stale units blocked", []string{"freshness_policy:\n  on_stale: warn"}, "freshness_policy:\n  on_stale: block", nil},
		{"successor changed", []string{"temporal:\n  superseded_by: b"}, "temporal:\n  superseded_by: c", []string{"temporal.superseded_by"}},
		{"successor added", nil, "temporal:\n  superseded_by: c", nil},
		{"reader added", nil, "audience: [agent, human]", []string{"audience"}},
		{"reader removed", nil, "audience: []", nil},
		{"invoked kind made one that is read", []string{"kind: service"}, "kind: policy", []string{"kind"}},
		{"read kind made one that is invoked", nil, "kind: service", nil},
		{"deprecation removed", []string{"deprecated: true"}, "deprecated: false", []string{"deprecated"}},
		{"visibility default lowered under a sensitivity", []string{"sensitivity: restricted"}, "visibility:\n  default: internal", []string{"sensitivity"}},
		{"visibility default raised", []string{"sensitivity: internal"}, "visibility:\n  default: restricted", nil},
		{"age limit lowered", []string{"freshness_policy:\n  max_age_days: 30"}, "freshness_policy:\n  max_age_days: 7", nil},
		{"not_for_strict switched on", []string{"not_for: [x]"}, "not_for_strict: true", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := map[string]string{
				"knowledge.yaml": doc(includes("source: base.yaml") + "  overrides:\n    - id: a\n      " +
					strings.ReplaceAll(tt.override, "\n", "\n      ") + "\n"),
				"base.yaml": doc("", u("a", tt.unit...)),
			}
			res := ok(t, files)
			got := find(res.Diagnostics, diag.CompositionOverrideWidens)
			if len(tt.want) == 0 {
				if len(got) != 0 {
					t.Errorf("reported as widening: %v", got)
				}
				return
			}
			if len(got) != 1 || got[0].Severity != diag.SeverityWarning || got[0].Unit != "a" {
				t.Fatalf("diagnostics = %v", res.Diagnostics)
			}
			for _, field := range tt.want {
				if !strings.Contains(got[0].Message, field) {
					t.Errorf("the message does not name %q: %s", field, got[0].Message)
				}
			}
			before := res.Sources[1].Manifest.Units.Value()[0]
			after, _ := unitOf(t, res, "a")
			if names := widened(&before, after, func(...string) bool { return true }); !slices.Equal(names, tt.want) {
				t.Errorf("widened = %v, want %v", names, tt.want)
			}
		})
	}
}

// Rule: an override that replaces a governance bound the unit declared is
// reported, whichever way the bound moved: a scope and a level have no order
// that composition can compare. A scope or steps are reported also where the
// unit had none, because without them it may do nothing.
func TestOverrideReplacesGovernanceBound(t *testing.T) {
	scope := "action_scope:\n  tools: [read]\n  deny:\n    tools: [shell]"
	tests := []struct {
		name     string
		unit     []string
		override string
		want     []string
	}{
		{"scope replaced", []string{"kind: skill", scope}, "action_scope:\n  tools: [read, shell]", []string{"action_scope"}},
		{"scope added where there was none", []string{"kind: skill"}, "action_scope:\n  tools: [read]", []string{"action_scope"}},
		{"steps added where there were none", []string{"kind: playbook"}, "steps:\n  - id: one\n    uses: a", []string{"steps"}},
		{"level added where there was none", []string{"kind: skill"}, "authority_level: observe", nil},
		{"scope and steps written as null", []string{"kind: skill"}, "action_scope: null\nsteps: null\ntriggers: [x]", nil},
		{"level replaced", []string{"kind: skill", "authority_level: observe"}, "authority_level: commit", []string{"authority_level"}},
		{"steps replaced", []string{"kind: playbook", "steps:\n  - id: one\n    action: \"Look\""},
			"steps:\n  - id: one\n    action: \"Act\"", []string{"steps"}},
		{"scope kept, triggers replaced", []string{"kind: skill", scope}, "triggers: [x]", nil},
		{"visibility replaced", []string{"visibility:\n  default: restricted"}, "visibility:\n  default: public", []string{"visibility"}},
		{"auth replaced", []string{"auth:\n  methods:\n    - type: oauth2\n      issuer: \"https://issuer.example\""},
			"auth:\n  methods:\n    - type: none", []string{"auth"}},
		{"auth scope and capabilities replaced", []string{"auth_scope: admin", "requires_capabilities: [tool:shell]"},
			"auth_scope: everyone\nrequires_capabilities: []", []string{"auth_scope, requires_capabilities"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := map[string]string{
				"knowledge.yaml": doc(includes("source: base.yaml") + "  overrides:\n    - id: a\n      " +
					strings.ReplaceAll(tt.override, "\n", "\n      ") + "\n"),
				"base.yaml": doc("", u("a", tt.unit...)),
			}
			res := ok(t, files)
			got := find(res.Diagnostics, diag.CompositionOverrideWidens)
			if len(tt.want) == 0 {
				if len(got) != 0 {
					t.Errorf("reported: %v", got)
				}
				return
			}
			if len(got) != 1 || !strings.Contains(got[0].Message, "not compared here: "+strings.Join(tt.want, ", ")) {
				t.Errorf("diagnostics = %v", res.Diagnostics)
			}
		})
	}
	// Both kinds in one override give one warning.
	res := ok(t, map[string]string{
		"knowledge.yaml": doc(includes("source: base.yaml") + "  overrides:\n    - id: a\n      access: public\n      authority_level: commit\n"),
		"base.yaml":      doc("", u("a", "access: restricted", "authority_level: observe")),
	})
	got := find(res.Diagnostics, diag.CompositionOverrideWidens)
	if len(got) != 1 || !strings.Contains(got[0].Message, "more permissive in: access; and it writes a bound that is not compared here: authority_level") {
		t.Errorf("diagnostics = %v", res.Diagnostics)
	}
}

// Rule: an exclude removes the named unit; what refers to it is left as
// written and names no unit any more (SPEC §3.11).
func TestExclude(t *testing.T) {
	files := map[string]string{
		"knowledge.yaml": doc(includes("source: base.yaml")+`  excludes:
    - id: gone
    - id: gone
    - id: replaced
    - id: quiet
    - id: nothing
`, u("replaced"), u("local", "depends_on: [gone]")),
		"base.yaml": doc("relationships:\n  - from: keeps\n    to: gone\n    type: enables\n",
			u("gone"), u("replaced"), u("quiet"),
			u("keeps", "depends_on: [gone, replaced]", "kind: playbook", "steps:\n  - id: s\n    uses: gone")),
	}
	res := ok(t, files)
	wantIDs(t, res, "keeps", "replaced", "local")
	keeps, _ := unitOf(t, res, "keeps")
	if !slices.Equal(keeps.DependsOn.Value(), []string{"gone", "replaced"}) || keeps.Steps.Value()[0].Uses.Value() != "gone" {
		t.Errorf("the references were rewritten: %+v", keeps)
	}
	if _, p := unitOf(t, res, "replaced"); p.Included {
		t.Error("the local unit was excluded")
	}
	wantCodes(t, res, diag.CompositionIncludeUnverified, diag.CompositionTargetUnknown, diag.CompositionExcludeReferenced)
	referenced := find(res.Diagnostics, diag.CompositionExcludeReferenced)[0]
	if referenced.Unit != "gone" || referenced.Severity != diag.SeverityWarning ||
		!strings.Contains(referenced.Message, "unit keeps") || !strings.Contains(referenced.Message, "unit local") ||
		!strings.Contains(referenced.Message, "a relationship") {
		t.Errorf("diagnostic = %v", referenced)
	}
	if find(res.Diagnostics, diag.CompositionTargetUnknown)[0].Unit != "nothing" {
		t.Errorf("diagnostics = %v", res.Diagnostics)
	}
}

// Rule: an entry of the composition block that cannot be read fails the
// composition. What it would have done is unknown, and for an exclude or an
// override it may have been a limit.
func TestMalformedEntries(t *testing.T) {
	tests := map[string]string{
		"composition is a list":       "composition: [x]\n",
		"includes is text":            "composition:\n  includes: base.yaml\n",
		"an include is text":          "composition:\n  includes:\n    - base.yaml\n",
		"an include has no source":    "composition:\n  includes:\n    - as: p\n",
		"a source is empty":           "composition:\n  includes:\n    - source: \"\"\n",
		"a source is a list":          "composition:\n  includes:\n    - source: [base.yaml]\n",
		"overrides is a mapping":      "composition:\n  overrides:\n    id: a\n",
		"an override is text":         "composition:\n  includes:\n    - source: base.yaml\n  overrides:\n    - a\n",
		"an override has no id":       "composition:\n  includes:\n    - source: base.yaml\n  overrides:\n    - intent: \"x\"\n",
		"an exclude is text":          "composition:\n  includes:\n    - source: base.yaml\n  excludes:\n    - a\n",
		"an exclude has no id":        "composition:\n  includes:\n    - source: base.yaml\n  excludes:\n    - {}\n",
		"an exclude id is a sequence": "composition:\n  includes:\n    - source: base.yaml\n  excludes:\n    - id: [a]\n",
	}
	for name, head := range tests {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{"knowledge.yaml": doc(head, u("local")), "base.yaml": doc("", u("a"))}
			res := run(t, files)
			got := find(res.Diagnostics, diag.CompositionEntryMalformed)
			if len(got) == 0 || got[0].Severity != diag.SeverityError || got[0].Source != "knowledge.yaml" || got[0].Path == "" {
				t.Errorf("diagnostics = %v", res.Diagnostics)
			}
		})
	}
}

// Rule: an included file that is not a manifest fails the composition, and
// its own diagnostics are kept with the source.
func TestSourceInvalid(t *testing.T) {
	tests := map[string]string{
		"not YAML":         "a: [",
		"a list":           "- a\n- b\n",
		"a path that left": doc("", "  - id: a\n    path: ../x.md\n    intent: i\n"),
		"empty":            "",
	}
	for name, content := range tests {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{"knowledge.yaml": doc(includes("source: base.yaml")), "base.yaml": content}
			res := run(t, files)
			got := find(res.Diagnostics, diag.CompositionSourceInvalid)
			if len(got) != 1 || got[0].Severity != diag.SeverityError || got[0].Source != "knowledge.yaml" {
				t.Fatalf("diagnostics = %v", res.Diagnostics)
			}
			if src := res.Sources[1]; src.Manifest != nil || !diag.HasErrors(src.Diagnostics) {
				t.Errorf("source = %+v", src)
			}
		})
	}
	// The same for the manifest the composition starts at.
	res := run(t, map[string]string{"knowledge.yaml": "- a\n"})
	if got := find(res.Diagnostics, diag.CompositionSourceInvalid); len(got) != 1 || !diag.Has(res.Sources[0].Diagnostics, diag.RootNotMapping) {
		t.Errorf("diagnostics = %v, source %v", res.Diagnostics, res.Sources[0].Diagnostics)
	}
	// And one that does not exist.
	res = run(t, map[string]string{})
	wantCodes(t, res, diag.CompositionSourceNotFound)
}

// Rule (K18): a manifest that only composes needs no units of its own, also
// when another manifest includes it.
func TestNoUnits(t *testing.T) {
	files := map[string]string{
		"knowledge.yaml": doc(includes("source: middle.yaml", "source: bare.yaml")),
		"middle.yaml":    doc(includes("source: base.yaml")),
		"bare.yaml":      doc(includes("source: base.yaml") + "units: []\n"),
		"base.yaml":      doc("", u("a")),
	}
	wantIDs(t, ok(t, files), "a")
	files["knowledge.yaml"] += "  excludes:\n    - id: a\n"
	if res := ok(t, files); !res.Manifest.Units.IsAbsent() {
		t.Errorf("units = %+v", res.Manifest.Units)
	}
}

// Rule (K18, FD19): a file that SPEC §7 has a parser reject, because it has no
// project or no units, is not a manifest that has nothing to say: the include
// is refused, with the code that validation gives the file.
func TestIncludedFileThatIsNoManifest(t *testing.T) {
	for _, tt := range []struct {
		name, base string
		code       diag.Code // of the composition
		cause      diag.Code // of the file
	}{
		{"another YAML file", "services:\n  web:\n    image: nginx\n", diag.CompositionSourceInvalid, diag.ProjectMissing},
		{"no project", "units:\n" + u("a"), diag.CompositionSourceInvalid, diag.ProjectMissing},
		{"a blank project", "project: \" \"\nunits:\n" + u("a"), diag.CompositionSourceInvalid, diag.ProjectMissing},
		{"no project, and includes", includes("source: x.yaml"), diag.CompositionSourceInvalid, diag.ProjectMissing},
		{"units misspelt", "project: p\nunit:\n" + u("a"), diag.CompositionSourceInvalid, diag.UnitsMissing},
		{"units null", "project: p\nunits:\n", diag.CompositionSourceInvalid, diag.UnitsMissing},
		{"units empty", "project: p\nunits: []\n", diag.CompositionSourceInvalid, diag.UnitsEmpty},
		{"units empty, and no include", "project: p\ncomposition: {includes: []}\nunits: []\n", diag.CompositionSourceInvalid, diag.UnitsEmpty},
		{"only relationships", "project: p\nrelationships: [{from: a, to: b, type: context}]\n", diag.CompositionSourceInvalid, diag.UnitsMissing},
		// The entries of the list have a code of their own (K25).
		{"units is text", "project: p\nunits: none\n", diag.CompositionEntryMalformed, ""},
		{"no unit can be read", "project: p\nunits: [none]\n", diag.CompositionEntryMalformed, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			res := run(t, map[string]string{
				"knowledge.yaml": doc(includes("source: base.yaml"), u("local")), "base.yaml": tt.base, "x.yaml": doc("", u("x")),
			})
			got := diag.WithSeverity(res.Diagnostics, diag.SeverityError)
			if len(got) != 1 || got[0].Code != tt.code || !strings.Contains(got[0].Message, string(tt.cause)) {
				t.Fatalf("diagnostics = %v", res.Diagnostics)
			}
			if tt.cause == "" {
				return
			}
			if !diag.Has(res.Sources[1].Diagnostics, tt.cause) || res.Sources[1].Manifest != nil {
				t.Errorf("the source has the diagnostics %v", res.Sources[1].Diagnostics)
			}
			m, _ := manifest.Parse([]byte(tt.base), document.Limits{})
			if !diag.Has(validate.Validate(m, validate.Options{}), tt.cause) {
				t.Errorf("validation does not report %s", tt.cause)
			}
		})
	}
	// The manifest the composition starts at is judged once composed.
	wantIDs(t, ok(t, map[string]string{"knowledge.yaml": includes("source: base.yaml"), "base.yaml": doc("", u("a"))}), "a")
}

// Rule (K7): the manifests block of an included manifest is not carried. That
// is named when an entry may be the edge to a manifest that governs this one,
// also when nobody can read whether it is (FD13).
func TestLostGoverningManifestIsNamed(t *testing.T) {
	entry := func(fields string) string {
		return "manifests:\n  - {id: policy, url: \"https://policy.example/knowledge.yaml\"" + fields + "}\n"
	}
	for name, tt := range map[string]struct {
		block string
		named bool
	}{
		"governs":                        {entry(", relationship: governs"), true},
		"misspelt":                       {entry(", relationship: Governs"), true},
		"empty":                          {entry(", relationship: \"\""), true},
		"a list":                         {entry(", relationship: [governs]"), true},
		"governs after another":          {entry(", relationship: child") + "  - {id: other, url: \"https://o.example/k.yaml\", relationship: governs}\n", true},
		"an entry that cannot be read":   {entry(", relationship: child") + "  - policy\n", true},
		"the block cannot be read":       {"manifests: policy\n", true},
		"another relationship":           {entry(", relationship: child"), false},
		"no relationship":                {entry(""), false},
		"a relationship written as null": {entry(", relationship: null"), false},
		"no block":                       {"", false},
	} {
		t.Run(name, func(t *testing.T) {
			for place, files := range map[string]map[string]string{
				"included": {"knowledge.yaml": doc(includes("source: own.yaml")), "own.yaml": doc(tt.block, u("a"))},
				"in the middle": {"knowledge.yaml": doc(includes("source: own.yaml")),
					"own.yaml": doc(tt.block + includes("source: base.yaml")), "base.yaml": doc("", u("a"))},
			} {
				got := find(ok(t, files).Diagnostics, diag.CompositionRootNotCarried)
				if (len(got) == 1) != tt.named {
					t.Fatalf("%s: %v, want it named: %v", place, got, tt.named)
				}
				if tt.named && (got[0].Source != "own.yaml" || got[0].Path != "manifests" || got[0].Severity != diag.SeverityWarning) {
					t.Errorf("%s: %+v", place, got[0])
				}
			}
			// The composing manifest keeps its own block.
			own := map[string]string{"knowledge.yaml": doc(tt.block + includes("source: base.yaml")), "base.yaml": doc("", u("a"))}
			if got := find(ok(t, own).Diagnostics, diag.CompositionRootNotCarried); len(got) != 0 {
				t.Errorf("composing: %v", got)
			}
		})
	}
}

// Rule: a unit of an included manifest that repeats an id is not a unit of
// that manifest (SPEC §7: the first wins), so it is not included.
func TestDuplicateIDInSource(t *testing.T) {
	files := map[string]string{
		"knowledge.yaml": doc(includes("source: base.yaml")),
		"base.yaml":      doc("", u("a", "access: restricted"), u("a", "access: public"), u("b")),
	}
	res := ok(t, files)
	wantIDs(t, res, "a", "b")
	if a, _ := unitOf(t, res, "a"); a.EffectiveAccess() != manifest.AccessRestricted {
		t.Errorf("access = %s, want the first unit", a.EffectiveAccess())
	}
	wantCodes(t, res, diag.CompositionIncludeUnverified)
}
