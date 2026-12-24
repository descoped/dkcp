package compose

import (
	"fmt"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/manifest"
)

// A root that declares every default a unit can take, with permissive
// values.
const permissiveRoot = `language: en
license: MIT
indexing: open
freshness_policy:
  max_age_days: 900
visibility:
  default: public
authority:
  read: initiative
  modify: initiative
  execute: initiative
  deploy: initiative
discovery:
  verification_status: verified
  source: manual
temporal:
  valid_from: "2020-01-01"
  recorded_at: "2020-01-02"
delegation:
  max_depth: 9
compliance:
  sensitivity: public
  regulations: [NONE]
auth:
  methods:
    - type: none
payment:
  default_tier: free
rate_limits:
  backoff: linear
trust:
  provenance:
    publisher: "Composer"
`

// A root with restrictive values in the same fields.
const restrictiveRoot = `language: "no"
license: LicenseRef-Proprietary
indexing: none
freshness_policy:
  max_age_days: 7
visibility:
  default: restricted
authority:
  read: requires_approval
  summarize: denied
discovery:
  verification_status: rumored
  confidence: 0.2
temporal:
  valid_until: "2027-01-01"
delegation:
  max_depth: 0
  audit_chain: true
  human_in_the_loop:
    required: true
compliance:
  sensitivity: restricted
  regulations: [GDPR]
  data_residency: [EU]
auth:
  methods:
    - type: oauth2
      issuer: "https://issuer.example"
payment:
  default_tier: metered
rate_limits:
  backoff: exponential
`

// A root whose limiting fields are written and cannot be read.
const unreadableRoot = `indexing: [open]
authority: denied
delegation: 5
compliance: internal
temporal: never
visibility: [x]
`

// unitsForDefaults are units that write nothing, write their own values, or
// write values that cannot be read.
func unitsForDefaults() []string {
	return []string{
		u("bare"),
		u("own", "language: de", "license: Apache-2.0", "indexing: no-train", "sensitivity: internal",
			"freshness_policy:\n  max_age_days: 30", "visibility:\n  default: internal",
			"authority:\n  modify: requires_approval\n  deploy: denied",
			"discovery:\n  source: llm_inference", "temporal:\n  valid_from: \"2026-01-01\"\n  superseded_by: bare",
			"delegation:\n  max_depth: 2\n  human_in_the_loop:\n    approval_mechanism: uma",
			"compliance:\n  regulations: [HIPAA]", "auth:\n  methods:\n    - type: api_key\n      header: X-Key",
			"payment:\n  default_tier: premium", "rate_limits:\n  backoff: none"),
		u("unreadable", "language: [x]", "indexing: sometimes", "sensitivity: [restricted]", "access: [public]",
			"authority:\n  read: maybe", "delegation:\n  max_depth: many\n  audit_chain: perhaps",
			"compliance:\n  sensitivity: secret", "temporal:\n  valid_from: [x]"),
	}
}

// view is every value that applies to a unit in a manifest, as text. content
// selects the defaults for content, source the blocks that describe the
// serving source.
func view(m *manifest.Manifest, un *manifest.Unit, content, source bool) string {
	var b strings.Builder
	line := func(name string, value any) { fmt.Fprintf(&b, "%s=%v\n", name, value) }
	row := func(values ...any) string {
		parts := make([]string, len(values))
		for i, value := range values {
			parts[i] = fmt.Sprint(value)
		}
		return strings.Join(parts, "|")
	}
	opt := func(name string, set bool, value any) {
		if set {
			line(name, value)
		} else {
			line(name, "<none>")
		}
	}
	if content {
		language, ok := m.EffectiveLanguage(un).Get()
		opt("language", ok, language)
		license, ok := m.EffectiveLicense(un).Get()
		opt("license", ok, license.SPDX.Value())
		indexing, ok := m.EffectiveIndexing(un).Get()
		opt("indexing", ok, row(indexing.Mode.Value(), indexing.Allow.Value(), indexing.Deny.Value()))
		freshness, ok := m.EffectiveFreshnessPolicy(un).Get()
		opt("freshness_policy", ok, freshness.MaxAgeDays.Value())
		visibility, ok := m.EffectiveVisibility(un).Get()
		opt("visibility", ok, visibility.Default.Value())
		level, known := m.SensitivityForCeiling(un)
		line("ceiling", row(level, known))
		authority := m.EffectiveAuthority(un).Value()
		for _, action := range []string{"read", "summarize", "modify", "share_externally", "execute", "deploy"} {
			line("authority."+action, authority.Permission(action))
		}
		discovery := m.EffectiveDiscovery(un)
		line("discovery", row(discovery.VerificationStatus.Value(), discovery.Source.Value(), discovery.Confidence.Value()))
		window := m.EffectiveTemporal(un)
		line("temporal", row(window.ValidFrom.Value(), window.ValidFrom.IsInvalid(), window.ValidUntil.Value(),
			window.RecordedAt.Value(), window.SupersededBy.Value()))
		delegation := m.EffectiveDelegation(un)
		depth, limited := delegation.MaxDepth.Get()
		opt("delegation.max_depth", limited, depth)
		line("delegation", row(delegation.RequireCapabilityAttenuation.Or(false), delegation.RequireDelegationProof.Or(false),
			delegation.AuditChain.Or(false), delegation.HumanInTheLoop.Value().Required.Or(false),
			delegation.HumanInTheLoop.Value().ApprovalMechanism.Value()))
		compliance := m.EffectiveCompliance(un)
		line("compliance", row(compliance.Sensitivity.Value(), compliance.Regulations.Value(), compliance.DataResidency.Value()))
		sensitivity, ok := m.EffectiveSensitivity(un).Get()
		opt("sensitivity", ok, sensitivity)
		line("access", un.EffectiveAccess())
	}
	if source {
		auth, ok := m.EffectiveAuth(un).Get()
		kind := ""
		if methods := auth.Methods.Value(); len(methods) > 0 {
			kind = methods[0].Type.Value()
		}
		opt("auth", ok, kind)
		payment, ok := m.EffectivePayment(un).Get()
		opt("payment", ok, payment.DefaultTier.Value())
		limits, ok := m.EffectiveRateLimits(un).Get()
		opt("rate_limits", ok, limits.Backoff.Value())
	}
	return b.String()
}

// Rule: a root default applies to the units of the file it is written in.
// Every value that applies to a unit in the composed manifest is the value
// that applies to it in the manifest that declares it, whatever the roots
// of the other manifests say.
func TestDefaultsAreResolvedWhereAUnitIsDeclared(t *testing.T) {
	roots := map[string]string{"none": "", "permissive": permissiveRoot, "restrictive": restrictiveRoot, "unreadable": unreadableRoot}
	for composing, composingRoot := range roots {
		for included, includedRoot := range roots {
			t.Run(composing+" includes "+included, func(t *testing.T) {
				files := map[string]string{
					"knowledge.yaml": doc(composingRoot+includes("source: base.yaml\nas: inc"), unitsForDefaults()...),
					"base.yaml":      doc(includedRoot, unitsForDefaults()...),
				}
				res := ok(t, files)
				entry, base := res.Sources[0].Manifest, res.Sources[1].Manifest
				for i, id := range []string{"bare", "own", "unreadable"} {
					// An included unit: the content defaults are its own
					// manifest's and nothing else.
					got, _ := unitOf(t, res, "inc:"+id)
					declared := base.Units.Value()[i]
					want := view(base, &declared, true, false)
					// The prefix is on the reference too.
					want = strings.Replace(want, "|bare\n", "|inc:bare\n", 1)
					if have := view(res.Manifest, got, true, false); have != want {
						t.Errorf("included unit %s:\n got:\n%s want:\n%s", id, have, want)
					}
					// A unit of the composing manifest is unchanged.
					local, _ := unitOf(t, res, id)
					written := entry.Units.Value()[i]
					if have, want := view(res.Manifest, local, true, true), view(entry, &written, true, true); have != want {
						t.Errorf("local unit %s:\n got:\n%s want:\n%s", id, have, want)
					}
				}
			})
		}
	}
}

// Rule: no default of the composing manifest reaches an included unit. An
// included unit that declares nothing, from a manifest that declares
// nothing, declares nothing in the composed manifest.
func TestComposingDefaultsDoNotReachIncludedUnits(t *testing.T) {
	files := map[string]string{
		"knowledge.yaml": doc(permissiveRoot+includes("source: base.yaml"), u("local")),
		"base.yaml":      doc("", u("a")),
	}
	res := ok(t, files)
	composed := res.Manifest
	a, _ := unitOf(t, res, "a")
	authority := composed.EffectiveAuthority(a).Value()
	if authority.Permission("modify") != manifest.PermissionDenied || authority.Permission("execute") != manifest.PermissionDenied ||
		authority.Permission("deploy") != manifest.PermissionDenied {
		t.Errorf("the included unit gained authority: %+v", authority)
	}
	if composed.EffectiveSensitivity(a).IsSet() || composed.EffectiveIndexing(a).IsSet() ||
		composed.EffectiveLanguage(a).IsSet() || composed.EffectiveLicense(a).IsSet() ||
		composed.EffectiveVisibility(a).IsSet() || composed.EffectiveDiscovery(a).VerificationStatus.IsSet() ||
		composed.EffectiveTemporal(a).ValidFrom.IsSet() || composed.EffectiveDelegation(a).MaxDepth.IsSet() {
		t.Errorf("the included unit took a default of the composing manifest:\n%s", view(composed, a, true, false))
	}

	// The composing manifest's own unit has them, written onto it.
	local, _ := unitOf(t, res, "local")
	if local.Language.Value() != "en" || local.Authority.Value().Modify.Value() != manifest.PermissionInitiative ||
		local.Compliance.Value().Sensitivity.Value() != "public" || local.Temporal.Value().ValidFrom.Value() != "2020-01-01" {
		t.Errorf("the local unit lost its defaults: %+v", local)
	}
	// The root of the composed manifest holds no default for content, and
	// keeps the blocks that describe the source.
	if !composed.Language.IsAbsent() || !composed.License.IsAbsent() || !composed.Indexing.IsAbsent() ||
		!composed.FreshnessPolicy.IsAbsent() || !composed.Visibility.IsAbsent() || !composed.Authority.IsAbsent() ||
		!composed.Discovery.IsAbsent() || !composed.Temporal.IsAbsent() || !composed.Delegation.IsAbsent() ||
		!composed.Compliance.IsAbsent() {
		t.Error("the composed root still holds a content default")
	}
	if !composed.Auth.IsSet() || !composed.Payment.IsSet() || !composed.RateLimits.IsSet() || !composed.Trust.IsSet() {
		t.Error("the composed root lost a block that describes the source")
	}
	// The entry manifest as written is untouched.
	if entry := res.Sources[0].Manifest; !entry.Language.IsSet() || !entry.Units.Value()[0].Language.IsAbsent() {
		t.Error("the entry manifest was changed")
	}
}

// Rule: the blocks that describe the serving source are the composing
// manifest's. An included unit keeps what its own manifest said, and reads
// the composing root where its own manifest said nothing.
func TestSourceBlocks(t *testing.T) {
	files := map[string]string{
		"knowledge.yaml": doc(permissiveRoot + includes("source: said.yaml\nas: said", "source: silent.yaml\nas: silent")),
		"said.yaml":      doc(restrictiveRoot, u("a")),
		"silent.yaml":    doc("", u("a")),
	}
	res := ok(t, files)
	said, _ := unitOf(t, res, "said:a")
	if got := view(res.Manifest, said, false, true); got != "auth=oauth2\npayment=metered\nrate_limits=exponential\n" {
		t.Errorf("said:\n%s", got)
	}
	silent, _ := unitOf(t, res, "silent:a")
	if got := view(res.Manifest, silent, false, true); got != "auth=none\npayment=free\nrate_limits=linear\n" {
		t.Errorf("silent:\n%s", got)
	}
}

// Rule: defaults are resolved once, in the manifest that declares the unit,
// and not again in a manifest between it and the composing manifest.
func TestDefaultsThroughTwoLevels(t *testing.T) {
	files := map[string]string{
		"knowledge.yaml": doc(permissiveRoot + includes("source: middle.yaml")),
		"middle.yaml":    doc(restrictiveRoot+includes("source: leaf.yaml"), u("m")),
		"leaf.yaml":      doc("", u("leaf")),
	}
	res := ok(t, files)
	leaf, _ := unitOf(t, res, "leaf")
	declared := res.Sources[2].Manifest.Units.Value()[0]
	if got, want := view(res.Manifest, leaf, true, false), view(res.Sources[2].Manifest, &declared, true, false); got != want {
		t.Errorf("leaf:\n got:\n%s want:\n%s", got, want)
	}
	m, _ := unitOf(t, res, "m")
	if res.Manifest.EffectiveSensitivity(m).Value() != "restricted" || res.Manifest.EffectiveLanguage(m).Value() != "no" {
		t.Errorf("middle unit:\n%s", view(res.Manifest, m, true, false))
	}
}

// Rule: an included manifest that requires attestation for its restricted
// units cannot be composed into a manifest that does not: the requirement
// exists at the root only, and dropping it would open the units.
func TestAttestationLost(t *testing.T) {
	requires := "trust:\n  agent_requirements:\n    require_attestation: true\n    trusted_providers: [x]\n"
	tests := []struct {
		name     string
		composer string
		included string
		units    []string
		excludes string
		lost     bool
	}{
		{"lost", "", requires, []string{u("open"), u("gated", "access: restricted")}, "", true},
		{"composer requires it too", requires, requires, []string{u("gated", "access: restricted")}, "", false},
		{"no restricted unit", "", requires, []string{u("open"), u("auth", "access: authenticated")}, "", false},
		{"the restricted unit is excluded", "", requires, []string{u("open"), u("gated", "access: restricted")}, "  excludes:\n    - id: gated\n", false},
		{"an access that cannot be read is restricted", "", requires, []string{u("odd", "access: [public]")}, "", true},
		{"a requirement that cannot be read binds", "", "trust:\n  agent_requirements:\n    require_attestation: sometimes\n",
			[]string{u("gated", "access: restricted")}, "", true},
		{"not required", "", "trust:\n  agent_requirements:\n    require_attestation: false\n", []string{u("gated", "access: restricted")}, "", false},
		// The composing manifest keeps the requirement only by stating it
		// readably and by admitting no attester the included one does not.
		{"the composer's flag cannot be read", "trust:\n  agent_requirements:\n    require_attestation: nope\n", requires,
			[]string{u("gated", "access: restricted")}, "", true},
		{"the composer's trust block cannot be read", "trust: 7\n", requires, []string{u("gated", "access: restricted")}, "", true},
		{"the composer trusts another provider", "trust:\n  agent_requirements:\n    require_attestation: true\n    trusted_providers: [x, anyone]\n",
			requires, []string{u("gated", "access: restricted")}, "", true},
		// A shorter list is another decision about who is trusted (K22).
		{"the composer trusts fewer providers", "trust:\n  agent_requirements:\n    require_attestation: true\n    trusted_providers: [x]\n",
			"trust:\n  agent_requirements:\n    require_attestation: true\n    trusted_providers: [x, y]\n",
			[]string{u("gated", "access: restricted")}, "", true},
		{"the same providers in another order", "trust:\n  agent_requirements:\n    require_attestation: true\n    trusted_providers: [y, x]\n",
			"trust:\n  agent_requirements:\n    require_attestation: true\n    trusted_providers: [x, y]\n",
			[]string{u("gated", "access: restricted")}, "", false},
		{"providers with no requirement", "", "trust:\n  agent_requirements:\n    trusted_providers: [x]\n",
			[]string{u("gated", "access: restricted")}, "", true},
		{"a key set that cannot be read", "", "trust:\n  agent_requirements:\n    attestation_jwks: [x]\n",
			[]string{u("gated", "access: restricted")}, "", true},
		{"a provider of the composer cannot be read", "trust:\n  agent_requirements:\n    require_attestation: true\n    trusted_providers: [x, {y: z}]\n",
			"trust:\n  agent_requirements:\n    require_attestation: true\n    trusted_providers: [x]\n",
			[]string{u("gated", "access: restricted")}, "", true},
		{"a provider of the included manifest cannot be read", "trust:\n  agent_requirements:\n    require_attestation: true\n    trusted_providers: [x]\n",
			"trust:\n  agent_requirements:\n    require_attestation: true\n    trusted_providers: [x, {y: z}]\n",
			[]string{u("gated", "access: restricted")}, "", true},
		{"only the composer states attesters", requires, "", []string{u("gated", "access: restricted")}, "", false},
		{"the composer names another attestation URL",
			"trust:\n  agent_requirements:\n    require_attestation: true\n    attestation_url: \"https://a.example/attest\"\n",
			"trust:\n  agent_requirements:\n    require_attestation: true\n    attestation_url: \"https://b.example/attest\"\n",
			[]string{u("gated", "access: restricted")}, "", true},
		{"the same attestation URL",
			"trust:\n  agent_requirements:\n    require_attestation: true\n    attestation_url: \"https://a.example/attest\"\n",
			"trust:\n  agent_requirements:\n    require_attestation: true\n    attestation_url: \"https://a.example/attest\"\n",
			[]string{u("gated", "access: restricted")}, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := map[string]string{
				"knowledge.yaml": doc(tt.composer + includes("source: base.yaml") + tt.excludes),
				"base.yaml":      doc(tt.included, tt.units...),
			}
			res := run(t, files)
			got := find(res.Diagnostics, diag.CompositionAttestationLost)
			if (len(got) == 1) != tt.lost {
				t.Fatalf("diagnostics = %v", res.Diagnostics)
			}
			if tt.lost && (got[0].Severity != diag.SeverityError || got[0].Source != "base.yaml" || res.Manifest != nil) {
				t.Errorf("diagnostic = %+v", got[0])
			}
		})
	}
}

// Rule: a root block of an included manifest that binds an agent and has no
// place on a unit is named in a warning, once for each manifest that still
// has a unit in the result.
func TestRootNotCarried(t *testing.T) {
	bound := `trust:
  audit:
    agent_must_log: true
    require_trace_context: true
grant_ceiling:
  sources:
    - id: s
      authority_level: observe
task_types:
  - id: t
    authority_level: observe
agents:
  - id: g
    authority_level: observe
authority_level_scale: [low, high]
manifests:
  - id: other
    url: "https://example.com/knowledge.yaml"
external_relationships:
  - from_unit: a
    to_manifest: other
    to_unit: x
    type: context
`
	files := map[string]string{
		"knowledge.yaml": doc(includes("source: bound.yaml", "source: unused.yaml") + "  excludes:\n    - id: u\n"),
		"bound.yaml":     doc(bound, u("a")),
		"unused.yaml":    doc(bound, u("u")),
	}
	res := ok(t, files)
	got := find(res.Diagnostics, diag.CompositionRootNotCarried)
	if len(got) != 1 || got[0].Severity != diag.SeverityWarning || got[0].Source != "bound.yaml" {
		t.Fatalf("diagnostics = %v", res.Diagnostics)
	}
	for _, name := range []string{"trust.audit.agent_must_log", "trust.audit.require_trace_context",
		"authority_level_scale", "grant_ceiling", "task_types", "agents", "external_relationships"} {
		if !strings.Contains(got[0].Message, name) {
			t.Errorf("the message does not name %s: %s", name, got[0].Message)
		}
	}
	// The composing manifest's own blocks stay, and what it states itself
	// is not lost.
	files["knowledge.yaml"] = doc("trust:\n  audit:\n    agent_must_log: true\n    require_trace_context: true\n" + includes("source: bound.yaml"))
	files["knowledge.yaml"] = doc("authority_level_scale: [low, high]\n" + files["knowledge.yaml"][len(doc("")):])
	files["bound.yaml"] = doc("authority_level_scale: [low, high]\ntrust:\n  audit:\n    agent_must_log: true\n    require_trace_context: true\n", u("a"))
	if res := ok(t, files); diag.Has(res.Diagnostics, diag.CompositionRootNotCarried) || !res.Manifest.Trust.IsSet() {
		t.Errorf("diagnostics = %v", res.Diagnostics)
	}
}

// Rule: external_depends_on of an included unit refers to the manifests
// block of its own file, which is not carried; the entries are dropped with
// a warning. The composing manifest's own entries stay.
func TestExternalDropped(t *testing.T) {
	external := "external_depends_on:\n  - manifest: platform\n    unit: x"
	files := map[string]string{
		"knowledge.yaml": doc(includes("source: base.yaml"), u("local", external)),
		"base.yaml":      doc("", u("a", external), u("b", external), u("c")),
	}
	res := ok(t, files)
	if a, _ := unitOf(t, res, "a"); !a.ExternalDependsOn.IsAbsent() {
		t.Error("the entries of an included unit were kept")
	}
	if local, _ := unitOf(t, res, "local"); len(local.ExternalDependsOn.Value()) != 1 {
		t.Error("the entries of a local unit were dropped")
	}
	got := find(res.Diagnostics, diag.CompositionExternalDropped)
	if len(got) != 1 || got[0].Severity != diag.SeverityWarning || got[0].Source != "base.yaml" || !strings.Contains(got[0].Message, "2 units") {
		t.Errorf("diagnostics = %v", res.Diagnostics)
	}
}
