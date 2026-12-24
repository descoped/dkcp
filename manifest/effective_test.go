package manifest_test

import (
	"reflect"
	"testing"

	"github.com/descoped/dkcp/manifest"
)

func TestUnitDefaults(t *testing.T) {
	m, _ := parse(t, "project: p\nunits:\n  - id: a\n  - {id: b, kind: skill, scope: module, access: restricted, deprecated: true, not_for_strict: true, load_eligible: true}\n  - {id: c, kind: robot, load_eligible: true}\n  - {id: d, load_eligible: true}\n  - {id: e, kind: playbook, load_eligible: maybe}\n")
	units := m.Units.Value()
	a, b, c, d, e := &units[0], &units[1], &units[2], &units[3], &units[4]

	if a.KindOrDefault() != "knowledge" || a.ScopeOrDefault() != "global" || a.AccessOrDefault() != "public" ||
		a.IsDeprecated() || a.IsNotForStrict() || a.IsLoadEligible() {
		t.Error("defaults of a unit that declares nothing")
	}
	if b.KindOrDefault() != "skill" || b.ScopeOrDefault() != "module" || b.AccessOrDefault() != "restricted" ||
		!b.IsDeprecated() || !b.IsNotForStrict() || !b.IsLoadEligible() {
		t.Error("declared values")
	}
	if c.KindOrDefault() != "robot" || c.IsLoadEligible() {
		t.Error("an unknown kind is kept and is never eligible")
	}
	if d.IsLoadEligible() {
		t.Error("a knowledge unit is never eligible")
	}
	if e.IsLoadEligible() {
		t.Error("a load_eligible that is not a boolean is not a grant")
	}
}

func TestEffectiveAccess(t *testing.T) {
	m, _ := parse(t, "project: p\nunits:\n  - {id: a}\n  - {id: b, access: authenticated}\n  - {id: c, access: secret}\n  - {id: d, access: [public]}\n")
	units := m.Units.Value()
	// "secret" is outside the vocabulary and [public] has the wrong type:
	// neither is understood, and a limit that is not understood is read as
	// the strictest.
	want := []string{"public", "authenticated", "restricted", "restricted"}
	for i := range units {
		if got := units[i].EffectiveAccess(); got != want[i] {
			t.Errorf("unit %s: access %q, want %q", units[i].ID.Value(), got, want[i])
		}
	}
	if got := units[2].AccessOrDefault(); got != "secret" {
		t.Errorf("the text as written = %q", got)
	}
}

func TestEffectiveValuesReplaceAsAWhole(t *testing.T) {
	m, _ := parse(t, `
project: p
language: en
license: MIT
indexing: open
auth: {methods: [{type: oauth2, issuer: "https://i"}]}
payment: {default_tier: metered, billing_contact: a@b}
rate_limits: {backoff: linear, default: {requests_per_minute: 10}}
freshness_policy: {max_age_days: 90, on_stale: block, review_contact: a@b}
visibility: {default: internal}
authority: {read: initiative, modify: denied}
units:
  - id: inherits
  - id: overrides
    language: nb
    license: Apache-2.0
    indexing: none
    auth: {methods: [{type: none}]}
    payment: {default_tier: free}
    rate_limits: {default: {requests_per_minute: 5}}
    freshness_policy: {max_age_days: 7}
    visibility: {default: restricted}
    authority: {read: denied}
`)
	units := m.Units.Value()
	in, over := &units[0], &units[1]

	if m.EffectiveLanguage(in).Value() != "en" || m.EffectiveLanguage(over).Value() != "nb" {
		t.Error("language")
	}
	if m.EffectiveLicense(in).Value().SPDX.Value() != "MIT" || m.EffectiveLicense(over).Value().SPDX.Value() != "Apache-2.0" {
		t.Error("license")
	}
	if m.EffectiveIndexing(in).Value().Mode.Value() != "open" || m.EffectiveIndexing(over).Value().Mode.Value() != "none" {
		t.Error("indexing")
	}
	if m.EffectiveAuth(in).Value().Methods.Value()[0].Type.Value() != "oauth2" ||
		m.EffectiveAuth(over).Value().Methods.Value()[0].Type.Value() != "none" {
		t.Error("auth")
	}
	// The unit block replaces the root block: a field the unit block leaves
	// out is not taken from the root.
	if p := m.EffectivePayment(over).Value(); p.DefaultTier.Value() != "free" || p.BillingContact.IsSet() {
		t.Errorf("payment = %+v", p)
	}
	if m.EffectivePayment(in).Value().DefaultTier.Value() != "metered" {
		t.Error("payment is inherited")
	}
	if r := m.EffectiveRateLimits(over).Value(); r.Backoff.IsSet() || r.Default.Value().RequestsPerMinute.Value().N != 5 {
		t.Errorf("rate_limits = %+v", r)
	}
	if f := m.EffectiveFreshnessPolicy(over).Value(); f.MaxAgeDays.Value() != 7 || f.OnStale.IsSet() {
		t.Errorf("freshness_policy = %+v", f)
	}
	if m.EffectiveFreshnessPolicy(in).Value().OnStale.Value() != "block" {
		t.Error("freshness_policy is inherited")
	}
	if m.EffectiveVisibility(in).Value().Default.Value() != "internal" || m.EffectiveVisibility(over).Value().Default.Value() != "restricted" {
		t.Error("visibility")
	}
	if a := m.EffectiveAuthority(over).Value(); a.Read.Value() != "denied" || a.Modify.IsSet() {
		t.Errorf("authority = %+v", a)
	}
}

func TestEffectiveValuesMergeFieldByField(t *testing.T) {
	m, _ := parse(t, `
project: p
discovery: {source: web_traversal, verification_status: observed, confidence: 0.7}
temporal: {valid_from: "2026-01-01", valid_until: "2026-12-31"}
delegation: {max_depth: 3, audit_chain: true}
compliance: {sensitivity: internal, regulations: [GDPR]}
units:
  - id: inherits
  - id: overrides
    discovery: {confidence: 0.9}
    temporal: {valid_until: "2026-06-30", superseded_by: inherits}
    delegation: {max_depth: 1}
    compliance: {sensitivity: confidential}
  - id: own-sensitivity
    sensitivity: restricted
    compliance: {sensitivity: confidential}
  - id: bad
    discovery: {confidence: high}
`)
	units := m.Units.Value()
	in, over, own, bad := &units[0], &units[1], &units[2], &units[3]

	if d := m.EffectiveDiscovery(in); d.Source.Value() != "web_traversal" || d.Confidence.Value() != 0.7 {
		t.Errorf("inherited discovery = %+v", d)
	}
	if d := m.EffectiveDiscovery(over); d.Confidence.Value() != 0.9 || d.Source.Value() != "web_traversal" || d.VerificationStatus.Value() != "observed" {
		t.Errorf("merged discovery = %+v", d)
	}
	// A unit value of the wrong type is not declared, so the root applies.
	if d := m.EffectiveDiscovery(bad); d.Confidence.Value() != 0.7 {
		t.Errorf("discovery with an invalid unit value = %+v", d)
	}
	// Where the root has nothing to give, it stays a value that was written
	// and cannot be read, and gives the zero value.
	if d := (&manifest.Manifest{}).EffectiveDiscovery(bad); !d.Confidence.IsInvalid() || d.Confidence.Value() != 0 || !d.Source.IsAbsent() {
		t.Errorf("discovery with an invalid unit value and no root = %+v", d)
	}
	if w := m.EffectiveTemporal(over); w.ValidFrom.Value() != "2026-01-01" || w.ValidUntil.Value() != "2026-06-30" || w.SupersededBy.Value() != "inherits" {
		t.Errorf("merged temporal = %+v", w)
	}
	if w := m.EffectiveTemporal(in); w.ValidUntil.Value() != "2026-12-31" || w.SupersededBy.IsSet() {
		t.Errorf("inherited temporal = %+v", w)
	}
	if d := m.EffectiveDelegation(over); d.MaxDepth.Value() != 1 || !d.AuditChain.Value() {
		t.Errorf("merged delegation = %+v", d)
	}
	if c := m.EffectiveCompliance(over); c.Sensitivity.Value() != "confidential" || !reflect.DeepEqual(c.Regulations.Value(), []string{"GDPR"}) {
		t.Errorf("merged compliance = %+v", c)
	}

	if got := m.EffectiveSensitivity(in).Value(); got != "internal" {
		t.Errorf("sensitivity from the root compliance block = %q", got)
	}
	if got := m.EffectiveSensitivity(over).Value(); got != "confidential" {
		t.Errorf("sensitivity from the unit compliance block = %q", got)
	}
	if got := m.EffectiveSensitivity(own).Value(); got != "restricted" {
		t.Errorf("the unit's own sensitivity wins, got %q", got)
	}
}

func TestEffectiveSensitivityIsUnknownWhenNothingDeclaresIt(t *testing.T) {
	m, _ := parse(t, "project: p\nunits:\n  - id: a\n")
	if s := m.EffectiveSensitivity(&m.Units.Value()[0]); s.IsSet() {
		t.Errorf("undeclared sensitivity must not read as a value, got %q", s.Value())
	}
}

func TestDependencies(t *testing.T) {
	m, _ := parse(t, `
project: p
units:
  - {id: a, depends_on: [b, ghost]}
  - {id: b, depends_on: [c]}
  - {id: c, depends_on: [a, c]}
  - {id: a, depends_on: [c]}
  - {id: d, depends_on: [a]}
`)
	g := m.Dependencies()
	want := map[string][]string{"a": {"b"}, "b": {"c"}, "d": {"a"}}
	if !reflect.DeepEqual(g.Kept, want) {
		t.Errorf("kept = %v, want %v", g.Kept, want)
	}
	if len(g.Dangling) != 1 || g.Dangling[0] != (manifest.DependencyEdge{From: "a", To: "ghost", Unit: 0, Index: 1}) {
		t.Errorf("dangling = %+v", g.Dangling)
	}
	// The walk is depth first from the first unit: c -> a closes the cycle
	// a -> b -> c, and c -> c is a cycle of one. The second unit named "a"
	// is not part of the graph, because the first occurrence wins.
	wantDropped := []manifest.DependencyEdge{
		{From: "c", To: "a", Unit: 2, Index: 0},
		{From: "c", To: "c", Unit: 2, Index: 1},
	}
	if !reflect.DeepEqual(g.Dropped, wantDropped) {
		t.Errorf("dropped = %+v, want %+v", g.Dropped, wantDropped)
	}
}

func TestDependenciesOnALongChain(t *testing.T) {
	// A chain far deeper than any call stack would be if the walk recursed.
	const n = 20000
	src := []byte("project: p\nunits:\n")
	for i := 0; i < n; i++ {
		src = append(src, "  - {id: u"+itoa(i)+", depends_on: [u"+itoa((i+1)%n)+"]}\n"...)
	}
	m, _ := parse(t, string(src))
	g := m.Dependencies()
	if len(g.Dropped) != 1 || g.Dropped[0].From != "u"+itoa(n-1) || g.Dropped[0].To != "u0" {
		t.Errorf("dropped = %+v", g.Dropped)
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for ; i > 0; i /= 10 {
		b = append([]byte{byte('0' + i%10)}, b...)
	}
	return string(b)
}
