package manifest_test

import (
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
)

// TestLongKeyInASharedListIsReadInProportion is the review's input: an
// 850 KB key in a list that 330 units share through an alias. The decoder
// built the path of every field before it knew whether the key was a field
// at all, which allocated 268 GB. The text limit of the document reader is
// raised here, so that the decoder itself is measured.
func TestLongKeyInASharedListIsReadInProportion(t *testing.T) {
	key := strings.Repeat("k", 850_000)
	src := "project: p\nx-shared: &shared [{" + key + ": 1}]\nunits:\n" +
		strings.Repeat("  - {id: a, external_depends_on: *shared}\n", 330)
	start := time.Now()
	m, diags := manifest.Parse([]byte(src), document.Limits{MaxExpandedBytes: 1 << 40})
	elapsed := time.Since(start)
	if m == nil || len(m.Units.Value()) != 330 {
		t.Fatalf("the manifest must be read: %v", diags)
	}
	if elapsed > slowdown*2*time.Second {
		t.Errorf("reading took %v", elapsed)
	}

	// With the default limits the file is refused before the decoder runs.
	start = time.Now()
	_, diags = manifest.Parse([]byte(src), document.Limits{})
	if !diag.Has(diags, diag.ExpandedTooLarge) {
		t.Errorf("want %s, got %v", diag.ExpandedTooLarge, diags)
	}
	if elapsed := time.Since(start); elapsed > slowdown*2*time.Second {
		t.Errorf("the refusal took %v", elapsed)
	}
}

// TestAPathIsBuiltOnlyForADiagnostic pins the form of the path now that it
// is built from the decoder's position when a diagnostic is reported.
func TestAPathIsBuiltOnlyForADiagnostic(t *testing.T) {
	_, diags := parse(t, "project: p\nhints: {unit_count: many}\nunits:\n  - id: a\n    hints: {token_estimate: big}\n    triggers: [x, [y]]\n    intnet: typo\nmanifests:\n  - id: m\n    auth: {methods: [{type: [x]}]}\n")
	want := []string{
		"hints.unit_count",
		"units[0].hints.token_estimate",
		"units[0].triggers[1]",
		"units[0].intnet",
		"manifests[0].auth.methods[0].type",
	}
	var got []string
	for _, d := range diags {
		got = append(got, d.Path)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("paths = %q, want %q", got, want)
	}
	// A key is manifest text, so it is cut in a path like any other value.
	_, diags = parse(t, "project: p\nunits:\n  - id: a\n    "+strings.Repeat("x", 5000)+"intent: [1]\n    hints: {"+strings.Repeat("y", 5000)+": 1, token_estimate: x}\n")
	for _, d := range diags {
		if len(d.Path) > 2*diag.MaxValueLength+3 {
			t.Errorf("path of %d bytes", len(d.Path))
		}
	}
}

// TestDroppedListEntriesAreCounted: a list that lost an entry is not the
// list the author wrote, and the model says so per list.
func TestDroppedListEntriesAreCounted(t *testing.T) {
	m, _ := parse(t, `
project: p
grant_ceiling: {sources: [oops, {id: s}]}
manifests: [oops]
serving: {manifest: [[http://x], {a: b}, "https://ok"], mcp: ["https://ok"]}
units:
  - just-text
  - id: pb
    kind: playbook
    steps: [oops, {id: s, uses: sk}]
    action_scope: {tools: [x], deny: {tools: [a, {b: c}], paths: [p]}}
    triggers: [x, [y], ~, z]
    escalation-free: true
`)
	u := m.Units.Value()[0]
	deny := u.ActionScope.Value().Deny.Value()
	for name, tt := range map[string]struct{ got, want, kept, wantKept int }{
		"units":                   {m.Units.Dropped(), 1, len(m.Units.Value()), 1},
		"grant_ceiling.sources":   {m.GrantCeiling.Value().Sources.Dropped(), 1, len(m.GrantCeiling.Value().Sources.Value()), 1},
		"manifests":               {m.Manifests.Dropped(), 1, len(m.Manifests.Value()), 0},
		"serving.manifest":        {m.Serving.Value().Manifest.Dropped(), 2, len(m.Serving.Value().Manifest.Value()), 1},
		"serving.mcp":             {m.Serving.Value().MCP.Dropped(), 0, len(m.Serving.Value().MCP.Value()), 1},
		"steps":                   {u.Steps.Dropped(), 1, len(u.Steps.Value()), 1},
		"action_scope.deny.tools": {deny.Tools.Dropped(), 1, len(deny.Tools.Value()), 1},
		"action_scope.deny.paths": {deny.Paths.Dropped(), 0, len(deny.Paths.Value()), 1},
		"action_scope.tools":      {u.ActionScope.Value().Tools.Dropped(), 0, 1, 1},
		"triggers":                {u.Triggers.Dropped(), 2, len(u.Triggers.Value()), 2},
	} {
		if tt.got != tt.want || tt.kept != tt.wantKept {
			t.Errorf("%s: %d dropped and %d kept, want %d and %d", name, tt.got, tt.kept, tt.want, tt.wantKept)
		}
	}
	// A field that is not a list, or absent, or invalid, has nothing dropped.
	if m.Project.Dropped() != 0 || m.Agents.Dropped() != 0 || u.Kind.Dropped() != 0 {
		t.Error("Dropped is zero for a field that is not a list with a dropped entry")
	}
}

// TestListsDoNotShareSpareCapacity: an append by a caller of Get must copy,
// or two callers would write into the same array.
func TestListsDoNotShareSpareCapacity(t *testing.T) {
	m, _ := parse(t, "project: p\nunits:\n  - id: a\n    triggers: [x, [y], z]\n  - oops\n")
	units := m.Units.Value()
	if cap(units) != len(units) {
		t.Errorf("units: len %d, cap %d", len(units), cap(units))
	}
	if triggers := units[0].Triggers.Value(); cap(triggers) != len(triggers) {
		t.Errorf("triggers: len %d, cap %d", len(triggers), cap(triggers))
	}
}

// TestEffectiveDelegationMergesNestedBlocks: the merge went one level deep,
// so a unit that set any field of human_in_the_loop lost the root's
// required: true.
func TestEffectiveDelegationMergesNestedBlocks(t *testing.T) {
	m, _ := parse(t, `
project: p
delegation:
  max_depth: 3
  human_in_the_loop: {required: true, approval_mechanism: uma, docs_url: "https://root"}
units:
  - id: sets-mechanism
    delegation: {human_in_the_loop: {approval_mechanism: custom}}
  - id: sets-required
    delegation: {human_in_the_loop: {required: false}}
  - id: sets-depth
    delegation: {max_depth: 1}
  - id: nothing
`)
	units := m.Units.Value()
	hitl := func(i int) manifest.HumanInTheLoop { return m.EffectiveDelegation(&units[i]).HumanInTheLoop.Value() }

	if h := hitl(0); !h.Required.Value() || h.ApprovalMechanism.Value() != "custom" || h.DocsURL.Value() != "https://root" {
		t.Errorf("a unit that sets approval_mechanism must keep the root's required and docs_url: %+v", m.Map()["delegation"])
	}
	if d := m.EffectiveDelegation(&units[0]); d.MaxDepth.Value() != 3 {
		t.Errorf("max_depth = %d", d.MaxDepth.Value())
	}
	// A value the unit writes is the unit's; validation reports a unit that
	// relaxes the root.
	if h := hitl(1); h.Required.Value() || h.ApprovalMechanism.Value() != "uma" {
		t.Errorf("a written value wins and the rest is inherited: required %v, mechanism %q", h.Required.Value(), h.ApprovalMechanism.Value())
	}
	if h := hitl(2); !h.Required.Value() || h.ApprovalMechanism.Value() != "uma" {
		t.Error("a unit block without human_in_the_loop inherits it whole")
	}
	if h := hitl(3); !h.Required.Value() {
		t.Error("a unit without a delegation block inherits the root block")
	}
	// The model is not changed by a merge.
	if own := units[0].Delegation.Value().HumanInTheLoop.Value(); own.Required.IsSet() || own.DocsURL.IsSet() {
		t.Error("the merge changed the unit's own block")
	}
	if root := m.Delegation.Value().HumanInTheLoop.Value(); root.ApprovalMechanism.Value() != "uma" {
		t.Error("the merge changed the root block")
	}
}

// TestLimitingFieldsReadAsMostRestrictive is rule R3: a field that limits,
// written with a value that cannot be read, takes its most restrictive
// value and never the root's or the default. One case per entry of
// LimitingFields.
func TestLimitingFieldsReadAsMostRestrictive(t *testing.T) {
	const root = `
project: p
compliance: {sensitivity: public}
authority: {read: initiative, summarize: initiative, modify: initiative, share_externally: initiative, execute: initiative}
indexing: open
delegation: {max_depth: 5, require_capability_attenuation: false, require_delegation_proof: false, audit_chain: false, human_in_the_loop: {required: false}}
temporal: {valid_from: "2020-01-01", valid_until: "2099-01-01"}
freshness_policy: {max_age_days: 90, on_stale: warn}
visibility: {default: public}
units:
  - id: u
`
	cases := map[string]struct {
		unit  string // the fields of the unit, in flow style
		check func(m *manifest.Manifest, u *manifest.Unit) string
	}{
		"access": {"access: [restricted]", func(_ *manifest.Manifest, u *manifest.Unit) string {
			return expect(u.EffectiveAccess(), "restricted")
		}},
		"sensitivity": {"sensitivity: [restricted]", func(m *manifest.Manifest, u *manifest.Unit) string {
			return expect(m.EffectiveSensitivity(u).Value(), "restricted")
		}},
		"compliance": {"compliance: nope", func(m *manifest.Manifest, u *manifest.Unit) string {
			return expect(m.EffectiveSensitivity(u).Value()+" "+strings.Join(m.EffectiveCompliance(u).Restrictions.Value(), " "),
				"restricted "+strings.Join(manifest.Restrictions(), " "))
		}},
		"compliance.restrictions": {"compliance: {restrictions: [no-logging, [x]]}", func(m *manifest.Manifest, u *manifest.Unit) string {
			return expect(strings.Join(m.EffectiveCompliance(u).Restrictions.Value(), " "), strings.Join(manifest.Restrictions(), " "))
		}},
		"compliance.sensitivity": {"compliance: {sensitivity: {a: b}}", func(m *manifest.Manifest, u *manifest.Unit) string {
			return expect(m.EffectiveCompliance(u).Sensitivity.Value(), "restricted")
		}},
		"authority": {"authority: denied", func(m *manifest.Manifest, u *manifest.Unit) string {
			a := m.EffectiveAuthority(u).Value()
			return expect(a.Permission("read")+" "+a.Permission("summarize")+" "+a.Permission("modify")+" "+
				a.Permission("share_externally")+" "+a.Permission("execute")+" "+a.Permission("custom"),
				"denied denied denied denied denied denied")
		}},
		"authority.<action>": {"authority: {execute: [initiative], read: sometimes, summarize: initiative, export: [x], print: requires_approval}", func(m *manifest.Manifest, u *manifest.Unit) string {
			a := m.EffectiveAuthority(u).Value()
			return expect(a.Execute.Value()+" "+a.Permission("execute")+" "+a.Permission("read")+" "+a.Permission("summarize")+" "+
				a.Permission("modify")+" "+a.Permission("export")+" "+a.Permission("print"),
				"denied denied denied initiative denied denied requires_approval")
		}},
		"indexing": {"indexing: [none]", func(m *manifest.Manifest, u *manifest.Unit) string {
			return expect(m.EffectiveIndexing(u).Value().Mode.Value(), "none")
		}},
		"indexing.allow": {"indexing: {allow: read}", func(m *manifest.Manifest, u *manifest.Unit) string {
			return expect(m.EffectiveIndexing(u).Value().Mode.Value(), "none")
		}},
		"indexing.deny": {"indexing: {allow: [read], deny: [train, [index]]}", func(m *manifest.Manifest, u *manifest.Unit) string {
			return expect(m.EffectiveIndexing(u).Value().Mode.Value(), "none")
		}},
		"delegation": {"delegation: nope", func(m *manifest.Manifest, u *manifest.Unit) string {
			d := m.EffectiveDelegation(u)
			return expect(describeDelegation(d), "depth 0, attenuation true, proof true, audit true, human true")
		}},
		"delegation.max_depth": {"delegation: {max_depth: lots}", func(m *manifest.Manifest, u *manifest.Unit) string {
			return expect(describeDelegation(m.EffectiveDelegation(u)), "depth 0, attenuation false, proof false, audit false, human false")
		}},
		"delegation.require_capability_attenuation": {"delegation: {require_capability_attenuation: maybe}", func(m *manifest.Manifest, u *manifest.Unit) string {
			return expect(describeDelegation(m.EffectiveDelegation(u)), "depth 5, attenuation true, proof false, audit false, human false")
		}},
		"delegation.require_delegation_proof": {"delegation: {require_delegation_proof: [true]}", func(m *manifest.Manifest, u *manifest.Unit) string {
			return expect(describeDelegation(m.EffectiveDelegation(u)), "depth 5, attenuation false, proof true, audit false, human false")
		}},
		"delegation.audit_chain": {"delegation: {audit_chain: yes}", func(m *manifest.Manifest, u *manifest.Unit) string {
			return expect(describeDelegation(m.EffectiveDelegation(u)), "depth 5, attenuation false, proof false, audit true, human false")
		}},
		"delegation.human_in_the_loop": {"delegation: {human_in_the_loop: always}", func(m *manifest.Manifest, u *manifest.Unit) string {
			return expect(describeDelegation(m.EffectiveDelegation(u)), "depth 5, attenuation false, proof false, audit false, human true")
		}},
		"delegation.human_in_the_loop.required": {"delegation: {human_in_the_loop: {required: no}}", func(m *manifest.Manifest, u *manifest.Unit) string {
			return expect(describeDelegation(m.EffectiveDelegation(u)), "depth 5, attenuation false, proof false, audit false, human true")
		}},
		"temporal.valid_from": {"temporal: {valid_from: [2030-01-01]}", func(m *manifest.Manifest, u *manifest.Unit) string {
			w := m.EffectiveTemporal(u)
			if !w.ValidFrom.IsInvalid() {
				return "valid_from took the root value " + w.ValidFrom.Value()
			}
			return expect(w.ValidUntil.Value(), "2099-01-01")
		}},
		"temporal.valid_until": {"temporal: {valid_until: {a: b}}", func(m *manifest.Manifest, u *manifest.Unit) string {
			w := m.EffectiveTemporal(u)
			if !w.ValidUntil.IsInvalid() {
				return "valid_until took the root value " + w.ValidUntil.Value()
			}
			return expect(w.ValidFrom.Value(), "2020-01-01")
		}},
		"temporal": {"temporal: always", func(m *manifest.Manifest, u *manifest.Unit) string {
			w := m.EffectiveTemporal(u)
			if !w.ValidFrom.IsInvalid() || !w.ValidUntil.IsInvalid() {
				return "a bound took the root value: " + w.ValidFrom.Value() + " " + w.ValidUntil.Value()
			}
			return expect(w.ValidFrom.Raw(), "always")
		}},
		"validated": {"validated: [2026-01-01]", func(_ *manifest.Manifest, u *manifest.Unit) string {
			if !u.Validated.IsInvalid() {
				return "validated reads as " + u.Validated.Value()
			}
			return ""
		}},
		"freshness_policy": {"freshness_policy: 90", func(m *manifest.Manifest, u *manifest.Unit) string {
			p := m.EffectiveFreshnessPolicy(u)
			if !p.Value().MaxAgeDays.IsSet() || p.Value().OnStale.IsSet() {
				return "the policy is not a set limit on its own, or it took a root field"
			}
			return expect(itoa(int(p.Value().MaxAgeDays.Value())), "0")
		}},
		"freshness_policy.max_age_days": {"freshness_policy: {max_age_days: soon, on_stale: block}", func(m *manifest.Manifest, u *manifest.Unit) string {
			p := m.EffectiveFreshnessPolicy(u).Value()
			if !p.MaxAgeDays.IsSet() {
				return "max_age_days is not set"
			}
			return expect(itoa(int(p.MaxAgeDays.Value()))+" "+p.OnStale.Value(), "0 block")
		}},
		"visibility": {"visibility: public", func(m *manifest.Manifest, u *manifest.Unit) string {
			return expect(m.EffectiveVisibility(u).Value().Default.Value(), "restricted")
		}},
		"visibility.default": {"visibility: {default: open}", func(m *manifest.Manifest, u *manifest.Unit) string {
			return expect(m.EffectiveVisibility(u).Value().Default.Value(), "restricted")
		}},
	}
	for _, field := range manifest.LimitingFields() {
		tt, ok := cases[field.Field]
		if !ok {
			t.Errorf("the limiting field %s has no test case", field.Field)
			continue
		}
		t.Run(field.Field, func(t *testing.T) {
			m, _ := parse(t, root+"    "+tt.unit+"\n")
			if problem := tt.check(m, &m.Units.Value()[0]); problem != "" {
				t.Errorf("unit {%s}: %s", tt.unit, problem)
			}
		})
	}
	if len(cases) != len(manifest.LimitingFields()) {
		t.Errorf("%d cases for %d limiting fields", len(cases), len(manifest.LimitingFields()))
	}
}

func expect(got, want string) string {
	if got != want {
		return "got " + got + ", want " + want
	}
	return ""
}

func describeDelegation(d manifest.Delegation) string {
	b := func(v bool) string {
		if v {
			return "true"
		}
		return "false"
	}
	return "depth " + itoa(int(d.MaxDepth.Value())) + ", attenuation " + b(d.RequireCapabilityAttenuation.Value()) +
		", proof " + b(d.RequireDelegationProof.Value()) + ", audit " + b(d.AuditChain.Value()) +
		", human " + b(d.HumanInTheLoop.Value().Required.Value())
}

// TestUnreadableUnitValueNeverFallsBackToThePermissiveRoot is the review's
// input, word for word.
func TestUnreadableUnitValueNeverFallsBackToThePermissiveRoot(t *testing.T) {
	m, _ := parse(t, `
project: p
compliance: {sensitivity: public}
authority: {execute: initiative}
indexing: open
units:
  - id: u
    sensitivity: [restricted]
    authority: denied
    indexing: [none]
`)
	u := &m.Units.Value()[0]
	if got := m.EffectiveSensitivity(u).Value(); got != "restricted" {
		t.Errorf("sensitivity = %q", got)
	}
	if got := m.EffectiveAuthority(u).Value().Permission("execute"); got != "denied" {
		t.Errorf("execute = %q", got)
	}
	if got := m.EffectiveIndexing(u).Value().Mode.Value(); got != "none" {
		t.Errorf("indexing = %q", got)
	}
}

// TestLimitingFieldsOutsideTheVocabulary: a value of the right type that is
// not in the vocabulary cannot be read either.
func TestLimitingFieldsOutsideTheVocabulary(t *testing.T) {
	m, _ := parse(t, `
project: p
compliance: {sensitivity: public}
indexing: open
authority: {execute: initiative}
units:
  - {id: a, sensitivity: top-secret, indexing: closed, authority: {execute: always}}
  - {id: b, compliance: {sensitivity: secret}, indexing: {deny: [trian]}}
  - {id: c, indexing: {allow: [read, bogus], deny: [train]}}
  - {id: d}
`)
	units := m.Units.Value()
	a, b, c, d := &units[0], &units[1], &units[2], &units[3]
	if m.EffectiveSensitivity(a).Value() != "restricted" || m.EffectiveIndexing(a).Value().Mode.Value() != "none" ||
		m.EffectiveAuthority(a).Value().Permission("execute") != "denied" {
		t.Error("unit a: unknown values must read as the most restrictive")
	}
	if m.EffectiveSensitivity(b).Value() != "restricted" || m.EffectiveIndexing(b).Value().Mode.Value() != "none" {
		t.Error("unit b: an unknown compliance.sensitivity and an unknown deny entry must read as the most restrictive")
	}
	// An unknown entry in an allow list grants nothing; the block stays as
	// written.
	if x := m.EffectiveIndexing(c).Value(); x.Mode.IsSet() || len(x.Deny.Value()) != 1 {
		t.Errorf("unit c: a readable block must be returned as written: %+v", x)
	}
	// A field that is not written inherits.
	if m.EffectiveSensitivity(d).Value() != "public" || m.EffectiveIndexing(d).Value().Mode.Value() != "open" ||
		m.EffectiveAuthority(d).Value().Permission("execute") != "initiative" {
		t.Error("unit d: a field that is not written takes the root value")
	}
	// The same rule holds for the root value itself.
	m, _ = parse(t, "project: p\nindexing: [open]\ncompliance: {sensitivity: 7}\nauthority: yes\ndelegation: {audit_chain: [x]}\nunits:\n  - id: a\n")
	u := &m.Units.Value()[0]
	if m.EffectiveIndexing(u).Value().Mode.Value() != "none" || m.EffectiveSensitivity(u).Value() != "restricted" ||
		m.EffectiveAuthority(u).Value().Permission("read") != "denied" || !m.EffectiveDelegation(u).AuditChain.Value() {
		t.Error("an unreadable root value must read as the most restrictive")
	}
}

func TestPermissionDefaults(t *testing.T) {
	var none manifest.Authority
	want := map[string]string{
		"read": "initiative", "summarize": "initiative", "modify": "denied",
		"share_externally": "denied", "execute": "denied", "export_to_pdf": "denied", "": "denied",
	}
	for action, permission := range want {
		if got := none.Permission(action); got != permission {
			t.Errorf("default for %q = %q, want %q", action, got, permission)
		}
	}
	m, _ := parse(t, "project: p\nunits:\n  - id: a\n")
	if got := m.EffectiveAuthority(&m.Units.Value()[0]).Value().Permission("read"); got != "initiative" {
		t.Errorf("a unit with no authority block: read = %q", got)
	}
}

// TestEmptyIDIsNotAnID: a lookup of an id that is not in the index gave
// position 0, so a unit at index 0 with an empty id was walked as if it had
// one, and the same unit at index 1 was not.
func TestEmptyIDIsNotAnID(t *testing.T) {
	for _, src := range []string{
		"project: p\nunits:\n  - {id: \"\", depends_on: [ghost]}\n  - {id: b}\n",
		"project: p\nunits:\n  - {id: b}\n  - {id: \"\", depends_on: [ghost]}\n",
	} {
		m, _ := parse(t, src)
		if g := m.Dependencies(); len(g.Dangling) != 0 || len(g.Kept) != 0 {
			t.Errorf("a unit with an empty id is not part of the graph: %+v\n%s", g, src)
		}
		if m.UnitByID("") != nil {
			t.Error("the empty id names no unit")
		}
	}
}

// TestEffectiveUnitsLeaveOutLaterDuplicates: for a duplicate id the first
// unit wins, and the later one is not a unit of the manifest.
func TestEffectiveUnitsLeaveOutLaterDuplicates(t *testing.T) {
	m, _ := parse(t, `
project: p
units:
  - {id: alpha, path: first.md, depends_on: [bravo]}
  - {id: alpha, path: second.md, depends_on: [ghost]}
  - {path: no-id-1.md}
  - {id: bravo}
  - {path: no-id-2.md}
  - {id: bravo, path: again.md}
  - {id: ""}
  - {id: ""}
`)
	written, effective := m.Units.Value(), m.EffectiveUnits()
	if len(written) != 8 {
		t.Fatalf("%d units as written", len(written))
	}
	var paths []string
	for i := range effective {
		paths = append(paths, effective[i].ID.Value()+":"+effective[i].Path.Value())
	}
	want := []string{"alpha:first.md", ":no-id-1.md", "bravo:", ":no-id-2.md", ":", ":"}
	if !reflect.DeepEqual(paths, want) {
		t.Errorf("effective units = %q, want %q", paths, want)
	}
	if u := m.UnitByID("alpha"); u == nil || u.Path.Value() != "first.md" {
		t.Error("UnitByID returns the first unit")
	}
	// The later duplicate's dependency on an unknown unit is not part of
	// the graph.
	if g := m.Dependencies(); len(g.Dangling) != 0 || !reflect.DeepEqual(g.Kept["alpha"], []string{"bravo"}) {
		t.Errorf("dependencies = %+v", g)
	}
	units, _ := m.Map()["units"].([]any)
	if len(units) != len(want) || units[0].(map[string]any)["path"] != "first.md" {
		t.Errorf("Map lists %d units", len(units))
	}

	// With no duplicate the two lists are the same.
	m, _ = parse(t, "project: p\nunits:\n  - {id: a}\n  - {id: b}\n")
	if got := m.EffectiveUnits(); len(got) != 2 || &got[0] != &m.Units.Value()[0] {
		t.Error("without a duplicate EffectiveUnits is the list as written")
	}
	// A manifest built or changed in code is not served from the cache.
	m.Units = manifest.Some([]manifest.Unit{{ID: manifest.Some("x")}, {ID: manifest.Some("x")}, {ID: manifest.Some("y")}})
	if got := m.EffectiveUnits(); len(got) != 2 || got[1].ID.Value() != "y" {
		t.Errorf("after a change in code: %d units", len(got))
	}
	var empty manifest.Manifest
	if got := empty.EffectiveUnits(); len(got) != 0 {
		t.Errorf("an empty manifest has %d units", len(got))
	}
}

// TestEffectiveTriggers is the recovery of SPEC §4.9: the first 20
// triggers, each cut to 60 code points, never inside a code point.
func TestEffectiveTriggers(t *testing.T) {
	ascii61 := strings.Repeat("abcdefghij", 6) + "k"
	twoByte61 := strings.Repeat("ø", 61)
	astral61 := strings.Repeat("𝄞", 61)
	combining := strings.Repeat("a", 59) + "e\u0301" // 61 code points; the 61st is a combining accent
	exactly60 := strings.Repeat("é", 60)

	src := "project: p\nunits:\n  - id: a\n    triggers: [\"" + strings.Join([]string{ascii61, twoByte61, astral61, combining, exactly60, "short", ""}, "\", \"") + "\"]\n"
	m, _ := parse(t, src)
	u := &m.Units.Value()[0]
	// The empty trigger at the end is not a trigger.
	want := []string{
		ascii61[:60], strings.Repeat("ø", 60), strings.Repeat("𝄞", 60), strings.Repeat("a", 59) + "e", exactly60, "short",
	}
	if got := u.EffectiveTriggers(); !reflect.DeepEqual(got, want) {
		t.Errorf("effective triggers = %q", got)
	}
	if got := u.Triggers.Value(); got[0] != ascii61 || got[2] != astral61 {
		t.Error("the triggers as written must stay readable")
	}
	mapped := m.Map()["units"].([]any)[0].(map[string]any)["triggers"].([]any)
	if mapped[0] != ascii61[:60] || mapped[3] != strings.Repeat("a", 59)+"e" {
		t.Errorf("Map must hold the recovered triggers: %q", mapped)
	}

	var many []string
	for i := 0; i < 25; i++ {
		many = append(many, "t"+itoa(i))
	}
	m, _ = parse(t, "project: p\nunits:\n  - id: a\n    triggers: ["+strings.Join(many, ", ")+"]\n  - id: b\n    triggers: [x, y]\n  - id: c\n")
	units := m.Units.Value()
	if got := units[0].EffectiveTriggers(); len(got) != 20 || got[19] != "t19" || len(units[0].Triggers.Value()) != 25 {
		t.Errorf("%d effective triggers", len(got))
	}
	if got := units[1].EffectiveTriggers(); len(got) != 2 || cap(got) != 2 {
		t.Errorf("triggers within the limits are returned as written: %q", got)
	}
	if got := units[2].EffectiveTriggers(); len(got) != 0 {
		t.Errorf("no triggers: %q", got)
	}
	if got := m.Map()["units"].([]any)[2].(map[string]any)["triggers"]; got != nil {
		t.Errorf("triggers that were not written stay nil in Map, got %v", got)
	}
}

// TestEffectiveTriggersLeaveOutEmptyAndRepeated: an empty trigger is not a
// trigger, and two triggers that differ only in letter case, or only in how
// an accented letter is encoded, are one, in the spelling that was written
// first (finding A2).
func TestEffectiveTriggersLeaveOutEmptyAndRepeated(t *testing.T) {
	for name, tt := range map[string]struct {
		written string
		want    []string
	}{
		"an empty entry":             {`[overview, "", summary]`, []string{"overview", "summary"}},
		"white space":                {`["  ", "\t", "\u00A0", a]`, []string{"a"}},
		"only empty entries":         {`["", " "]`, []string{}},
		"another letter case":        {`[OAuth2, bearer-token, oauth2, OAUTH2]`, []string{"OAuth2", "bearer-token"}},
		"the first spelling stays":   {`[oauth2, OAuth2]`, []string{"oauth2"}},
		"the same twice":             {`[a, a, b, a]`, []string{"a", "b"}},
		"a long s":                   {`[ſtatus, status, STATUS]`, []string{"ſtatus"}},
		"the three sigmas":           {`[ΟΔΟΣ, οδος, οδοσ]`, []string{"ΟΔΟΣ"}},
		"the Kelvin sign":            {`["\u212A9", k9, K9]`, []string{"\u212A9"}},
		"sharp s is not two s":       {`[straße, strasse, STRASSE]`, []string{"straße", "strasse"}},
		"a dotted I is not i":        {`[İstanbul, istanbul]`, []string{"İstanbul", "istanbul"}},
		"white space is kept":        {`[" a ", a, "a b", ab]`, []string{" a ", "a", "a b", "ab"}},
		"composed and decomposed":    {`["\u00E9", "e\u0301"]`, []string{"\u00E9"}},
		"decomposed and composed":    {`["e\u0301", "\u00E9", "E\u0301", "\u00C9"]`, []string{"e\u0301"}},
		"composes after folding":     {`["J\u030C", "\u01F0"]`, []string{"J\u030C"}},
		"the order of two marks":     {`["a\u0323\u0301", "a\u0301\u0323", "\u1EA1\u0301"]`, []string{"a\u0323\u0301"}},
		"another accent is another":  {`["\u00E9", "e\u0300", e]`, []string{"\u00E9", "e\u0300", "e"}},
		"nothing to change":          {`[a, b]`, []string{"a", "b"}},
		"an entry that is not text":  {`[a, [b], c]`, []string{"a", "c"}},
		"a number is text in a text": {`[1, 1.0, "1"]`, []string{"1", "1.0"}},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := parse(t, "project: p\nunits:\n  - id: a\n    triggers: "+tt.written+"\n")
			u := &m.Units.Value()[0]
			if got := u.EffectiveTriggers(); !slices.Equal(got, tt.want) {
				t.Errorf("effective triggers = %q, want %q", got, tt.want)
			}
			mapped, _ := m.Map()["units"].([]any)[0].(map[string]any)["triggers"].([]any)
			if len(mapped) != len(tt.want) {
				t.Errorf("Map holds %q", mapped)
			}
		})
	}
}

// TestEffectiveTriggersOrder: the cut, the removal of empty entries, the
// removal of repeated entries and the limit of twenty are applied in that
// order. The limit counts what remains, so an entry no consumer reads never
// costs the unit a real trigger.
func TestEffectiveTriggersOrder(t *testing.T) {
	effective := func(triggers []string) []string {
		t.Helper()
		quoted := make([]string, len(triggers))
		for i, trigger := range triggers {
			quoted[i] = strconv.Quote(trigger)
		}
		m, _ := parse(t, "project: p\nunits:\n  - id: a\n    triggers: ["+strings.Join(quoted, ", ")+"]\n")
		return m.Units.Value()[0].EffectiveTriggers()
	}
	var real []string // t0 … t24
	for i := 0; i < 25; i++ {
		real = append(real, "t"+itoa(i))
	}

	// The case the order is chosen for. Twenty real triggers, with an empty
	// entry and a repeated one among the first twenty written: counted on
	// the list as written, t18 and t19 would be the 21st and 22nd entry
	// and be lost.
	written := slices.Concat([]string{"t0", "", "T0"}, real[1:20])
	if got := effective(written); !slices.Equal(got, real[:20]) {
		t.Errorf("an empty and a repeated entry pushed a trigger out: %q", got)
	}
	// And they cannot be used to get more than twenty either.
	written = slices.Concat([]string{"", "t0", "T0", " "}, real, []string{"T1", ""})
	if got := effective(written); !slices.Equal(got, real[:20]) {
		t.Errorf("got %d triggers: %q", len(got), got)
	}
	// Thousands of entries that are no triggers before the real ones.
	written = slices.Concat(slices.Repeat([]string{"", "x", "X"}, 2000), real[:19], []string{"late"})
	if got := effective(written); !slices.Equal(got, slices.Concat([]string{"x"}, real[:19])) {
		t.Errorf("got %q", got)
	}

	// The cut comes before the comparison: two entries that differ only
	// after character 60 are one trigger to a consumer.
	sixty := strings.Repeat("x", 60)
	if got := effective([]string{sixty + "a", sixty + "b", sixty, strings.ToUpper(sixty) + "c", "y"}); !slices.Equal(got, []string{sixty, "y"}) {
		t.Errorf("entries that are the same after the cut: %q", got)
	}
	// The cut comes before the test for empty: sixty characters of white
	// space are no trigger, whatever follows them.
	if got := effective([]string{strings.Repeat(" ", 60) + "x", "y"}); !slices.Equal(got, []string{"y"}) {
		t.Errorf("white space up to the cut: %q", got)
	}
	// Not the other way round: white space is not removed, so a word after
	// 59 spaces is still there after the cut.
	if got := effective([]string{strings.Repeat(" ", 59) + "xy"}); !slices.Equal(got, []string{strings.Repeat(" ", 59) + "x"}) {
		t.Errorf("got %q", got)
	}
	// The cut never falls inside a code point, also when the comparison
	// follows it.
	if got := effective([]string{strings.Repeat("É", 61), strings.Repeat("é", 60)}); !slices.Equal(got, []string{strings.Repeat("É", 60)}) {
		t.Errorf("got %q", got)
	}
}

// TestTriggerKey: the form two triggers are compared in.
func TestTriggerKey(t *testing.T) {
	for _, pair := range [][2]string{
		{"OAuth2", "oauth2"}, {"ſ", "S"}, {"σ", "ς"}, {"\u212A", "k"}, {strings.Repeat("x", 60) + "a", strings.Repeat("X", 60) + "b"},
		// One letter in two encodings: composed, and a base letter with a
		// combining mark. Also when only the folded letter composes.
		{"\u00E9", "e\u0301"}, {"\u00C9", "e\u0301"}, {"J\u030C", "\u01F0"}, {"\u212B", "\u00E5"},
	} {
		if manifest.TriggerKey(pair[0]) != manifest.TriggerKey(pair[1]) || manifest.TriggerKey(pair[0]) == "" {
			t.Errorf("%q and %q must have one key", pair[0], pair[1])
		}
	}
	// Compatibility forms are not folded together: the normal form is Form C,
	// not Form KC, so the ligature "ﬁ" is not "fi".
	for _, pair := range [][2]string{{"ß", "ss"}, {"İ", "i"}, {"a", " a"}, {"\u00E9", "e"}, {"\uFB01", "fi"}, {"a", "b"}} {
		if manifest.TriggerKey(pair[0]) == manifest.TriggerKey(pair[1]) {
			t.Errorf("%q and %q must have two keys", pair[0], pair[1])
		}
	}
	for _, empty := range []string{"", " ", "\t\n", "\u00A0\u2003", strings.Repeat(" ", 60) + "x"} {
		if key := manifest.TriggerKey(empty); key != "" {
			t.Errorf("%q is empty, got the key %q", empty, key)
		}
	}
	// A key is at most the cut trigger: a long trigger costs no more.
	if key := manifest.TriggerKey(strings.Repeat("A", 1<<20)); len(key) != 60 || key != manifest.TriggerKey(strings.Repeat("a", 60)) {
		t.Errorf("key of %d bytes", len(key))
	}
	// The cut counts the code points as written, before the normal form: 60
	// letters each written as two code points are cut to 30 letters.
	if got, want := manifest.TriggerKey(strings.Repeat("e\u0301", 60)), strings.Repeat("\u00E9", 30); got != want {
		t.Errorf("the key of a decomposed trigger has %d code points, want 30", utf8.RuneCountInString(got))
	}
}

// TestTextKey: the key of a text of any length. It is the key of a trigger
// where nothing is cut, and it tells two long texts apart that a trigger's
// key does not.
func TestTextKey(t *testing.T) {
	for _, pair := range [][2]string{{"OAuth2", "oauth2"}, {"caf\u00E9", "CAFE\u0301"}, {"J\u030C", "\u01F0"}, {"\u212A", "k"}} {
		if manifest.TextKey(pair[0]) != manifest.TextKey(pair[1]) {
			t.Errorf("%q and %q must have one key", pair[0], pair[1])
		}
		if manifest.TextKey(pair[0]) != manifest.TriggerKey(pair[0]) {
			t.Errorf("%q: a text that is not cut has the key of a trigger", pair[0])
		}
	}
	long := strings.Repeat("x", 200)
	if manifest.TextKey(long+"a") == manifest.TextKey(long+"b") || manifest.TextKey(long+"A") != manifest.TextKey(long+"a") {
		t.Error("the key of a long text is the key of all of it")
	}
	if manifest.TextKey("a b") == manifest.TextKey("a  b") || manifest.TextKey(" ") != " " {
		t.Error("white space is kept")
	}
}

// TestMapAppliesTheLimitingRule: the plain form is what a consumer that
// does not use the typed model reads, so it must not be more permissive
// than the Effective methods.
func TestMapAppliesTheLimitingRule(t *testing.T) {
	src := `kcp_version: "0.34"
project: p
version: 1.0.0
indexing: [open]
authority: allow-all
delegation: {max_depth: many, human_in_the_loop: {required: sometimes}}
compliance: {sensitivity: [public]}
units:
  - id: a
    path: a.md
    intent: i
    scope: global
    audience: [agent]
    access: [restricted]
    sensitivity: secret
    indexing: {allow: read, deny: [train]}
    authority: {read: [initiative], modify: initiative, deploy: [x]}
    delegation: {audit_chain: yes}
  - id: b
    path: b.md
    intent: i
    scope: global
    audience: [agent]
    access: authenticated
    sensitivity: internal
`
	m, _ := manifest.Parse([]byte(src), document.Limits{})
	if m == nil {
		t.Fatal("no manifest")
	}
	root := m.Map()
	get := func(path ...any) any {
		t.Helper()
		var current any = root
		for _, hop := range path {
			switch h := hop.(type) {
			case string:
				current = current.(map[string]any)[h]
			case int:
				current = current.([]any)[h]
			}
		}
		return current
	}
	for _, tt := range []struct {
		path []any
		want any
	}{
		{[]any{"indexing"}, "none"},
		{[]any{"authority", "read"}, "denied"},
		{[]any{"authority", "execute"}, "denied"},
		{[]any{"delegation", "max_depth"}, int64(0)},
		{[]any{"delegation", "human_in_the_loop", "required"}, true},
		{[]any{"compliance", "sensitivity"}, "restricted"},
		{[]any{"units", 0, "access"}, "restricted"},
		{[]any{"units", 0, "sensitivity"}, "restricted"},
		{[]any{"units", 0, "authority", "read"}, "denied"},
		{[]any{"units", 0, "authority", "modify"}, "initiative"},
		{[]any{"units", 0, "delegation", "audit_chain"}, true},
		// What can be read is left as written.
		{[]any{"units", 1, "access"}, "authenticated"},
		{[]any{"units", 1, "sensitivity"}, "internal"},
		{[]any{"units", 1, "authority"}, nil},
		{[]any{"units", 1, "delegation"}, nil},
		{[]any{"units", 1, "indexing"}, nil},
	} {
		if got := get(tt.path...); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%v = %#v, want %#v", tt.path, got, tt.want)
		}
	}
	// The unit's indexing block: allow cannot be read, so nothing is allowed.
	if got := get("units", 0, "indexing"); got != "none" {
		t.Errorf("indexing = %#v, want none", got)
	}
	// The model itself keeps what was written.
	if !m.Units.Value()[0].Access.IsInvalid() || !m.Indexing.IsInvalid() {
		t.Error("the fields of the model must stay as written")
	}
}

// TestFieldWrittenAsEmptyTextIsSet: the first step of the rule that a
// validity window with an end written as "" is never active. The model must
// keep the difference between a field that was not written and one written
// as the empty string, and a unit's empty string must not give way to the
// root's value: both would make the window open at that end.
//
// Rule: a text field written as "" is set, with the empty string as its
// value. Only a field that is missing or written as null is absent.
func TestFieldWrittenAsEmptyTextIsSet(t *testing.T) {
	m, _ := parse(t, `
project: p
temporal: {valid_from: "2020-01-01", valid_until: "2099-01-01"}
units:
  - {id: quoted, validated: "", temporal: {valid_until: ""}}
  - {id: single, temporal: {valid_from: ''}}
  - {id: tilde, validated: ~, temporal: {valid_until: ~}}
  - {id: bare, temporal: {valid_until: }}
  - {id: none}
`)
	units := m.Units.Value()
	written := func(o manifest.Opt[string]) bool {
		text, ok := o.Get()
		return ok && text == "" && o.IsSet() && !o.IsAbsent() && !o.IsInvalid()
	}

	quoted := m.EffectiveTemporal(&units[0])
	if !written(quoted.ValidUntil) {
		t.Errorf(`valid_until: "" must be set to the empty string, got %q (absent %v)`, quoted.ValidUntil.Value(), quoted.ValidUntil.IsAbsent())
	}
	if quoted.ValidFrom.Value() != "2020-01-01" {
		t.Errorf("valid_from was not written and comes from the root, got %q", quoted.ValidFrom.Value())
	}
	if !written(units[0].Validated) {
		t.Error(`validated: "" must be set to the empty string`)
	}
	single := m.EffectiveTemporal(&units[1])
	if !written(single.ValidFrom) || single.ValidUntil.Value() != "2099-01-01" {
		t.Errorf("valid_from: '' must be set to the empty string, got from %q until %q", single.ValidFrom.Value(), single.ValidUntil.Value())
	}
	// null in both spellings is absent, and the root's value applies.
	for _, i := range []int{2, 3, 4} {
		w := m.EffectiveTemporal(&units[i])
		if w.ValidUntil.Value() != "2099-01-01" || w.ValidFrom.Value() != "2020-01-01" {
			t.Errorf("unit %s: window %q to %q, want the root's", units[i].ID.Value(), w.ValidFrom.Value(), w.ValidUntil.Value())
		}
	}
	if !units[2].Validated.IsAbsent() {
		t.Error("validated: ~ is absent")
	}
}

// TestRootLimitingBlocksThatCannotBeRead: the three readings added for the
// query hold at the root too, for every unit that writes nothing of its own,
// and a unit's own readable block still replaces the root's.
func TestRootLimitingBlocksThatCannotBeRead(t *testing.T) {
	m, _ := parse(t, `
project: p
temporal: forever
freshness_policy: {max_age_days: [90]}
visibility: [public]
units:
  - id: inherits
  - id: own
    temporal: {valid_from: "2026-01-01"}
    freshness_policy: {max_age_days: 30}
    visibility: {default: internal}
`)
	units := m.Units.Value()
	inherits, own := &units[0], &units[1]

	if w := m.EffectiveTemporal(inherits); !w.ValidFrom.IsInvalid() || !w.ValidUntil.IsInvalid() {
		t.Errorf("a unit under an unreadable root temporal block has readable bounds: %+v", w)
	}
	// The unit's own bound is read; the bound it does not write is the
	// root's, which cannot be read.
	if w := m.EffectiveTemporal(own); w.ValidFrom.Value() != "2026-01-01" || !w.ValidUntil.IsInvalid() {
		t.Errorf("own temporal: valid_from %q, valid_until invalid %v", w.ValidFrom.Value(), w.ValidUntil.IsInvalid())
	}
	if p := m.EffectiveFreshnessPolicy(inherits).Value(); !p.MaxAgeDays.IsSet() || p.MaxAgeDays.Value() != 0 {
		t.Errorf("inherited max_age_days = %v, set %v", p.MaxAgeDays.Value(), p.MaxAgeDays.IsSet())
	}
	if p := m.EffectiveFreshnessPolicy(own).Value(); p.MaxAgeDays.Value() != 30 {
		t.Errorf("own max_age_days = %d", p.MaxAgeDays.Value())
	}
	if v := m.EffectiveVisibility(inherits).Value(); v.Default.Value() != "restricted" {
		t.Errorf("inherited visibility default = %q", v.Default.Value())
	}
	if v := m.EffectiveVisibility(own).Value(); v.Default.Value() != "internal" {
		t.Errorf("own visibility default = %q", v.Default.Value())
	}

	// Map shows the two that have a restrictive value.
	plain := m.Map()
	if got := plain["freshness_policy"].(map[string]any)["max_age_days"]; got != int64(0) {
		t.Errorf("Map freshness_policy.max_age_days = %v (%T)", got, got)
	}
	if got := plain["visibility"].(map[string]any)["default"]; got != "restricted" {
		t.Errorf("Map visibility.default = %v", got)
	}
	// The model still holds what was written.
	if !m.Temporal.IsInvalid() || !m.Visibility.IsInvalid() || !m.FreshnessPolicy.Value().MaxAgeDays.IsInvalid() {
		t.Error("an Effective method changed the model")
	}
}

// TestSensitivityRank is the order of SPEC §4.12.
func TestSensitivityRank(t *testing.T) {
	for want, level := range []string{"public", "internal", "confidential", "restricted"} {
		if got, ok := manifest.SensitivityRank(level); !ok || got != want {
			t.Errorf("SensitivityRank(%q) = %d, %v", level, got, ok)
		}
	}
	for _, level := range []string{"", "Public", "secret", " internal"} {
		if _, ok := manifest.SensitivityRank(level); ok {
			t.Errorf("SensitivityRank(%q) is ok", level)
		}
	}
}

// TestSensitivityForCeiling is one case per rule of the sensitivity a
// ceiling is compared with: the visibility default before the flat field
// (SPEC.md:3114), the default and no condition for a caller that names no
// environment (SPEC.md:3099), the unit before the root, the higher of two
// values that disagree, and unknown whenever a written value is not a level.
func TestSensitivityForCeiling(t *testing.T) {
	cases := []struct {
		name, root, unit string
		// want is the level, "" when it is unknown.
		want string
	}{
		{"nothing declared", ``, ``, ""},
		{"unit sensitivity", ``, `sensitivity: internal`, "internal"},
		{"root compliance", `compliance: {sensitivity: confidential}`, ``, "confidential"},
		{"unit before root compliance", `compliance: {sensitivity: restricted}`, `sensitivity: public`, "public"},
		{"unit compliance block", ``, `compliance: {sensitivity: internal}`, "internal"},
		{"unit compliance before root compliance", `compliance: {sensitivity: restricted}`, `compliance: {sensitivity: public}`, "public"},
		{"unit sensitivity and compliance differ", ``, `sensitivity: public, compliance: {sensitivity: confidential}`, "confidential"},
		{"unit compliance and sensitivity differ", ``, `sensitivity: restricted, compliance: {sensitivity: public}`, "restricted"},
		{"unit compliance without sensitivity", `compliance: {sensitivity: internal}`, `compliance: {regulations: [GDPR]}`, "internal"},
		{"unit compliance of a wrong type", `compliance: {sensitivity: public}`, `compliance: [public]`, ""},
		{"unit compliance sensitivity of a wrong type", `compliance: {sensitivity: public}`, `compliance: {sensitivity: [public]}`, ""},
		{"unit sensitivity of a wrong type", `compliance: {sensitivity: public}`, `sensitivity: [public]`, ""},
		{"unit sensitivity outside the vocabulary", `compliance: {sensitivity: public}`, `sensitivity: secret`, ""},
		{"one unit value unreadable, the other readable", ``, `sensitivity: public, compliance: {sensitivity: secret}`, ""},
		{"root compliance of a wrong type", `compliance: public`, ``, ""},
		{"root sensitivity outside the vocabulary", `compliance: {sensitivity: open}`, ``, ""},
		{"root sensitivity of a wrong type", `compliance: {sensitivity: [public]}`, ``, ""},

		{"own visibility default raises", ``, `sensitivity: public, visibility: {default: confidential}`, "confidential"},
		{"own visibility default lowers", ``, `sensitivity: restricted, visibility: {default: internal}`, "internal"},
		{"own visibility without default", ``, `sensitivity: internal, visibility: {conditions: []}`, "internal"},
		{"own visibility default alone", ``, `visibility: {default: internal}`, "internal"},
		{"own visibility of a wrong type", ``, `sensitivity: public, visibility: confidential`, ""},
		{"own visibility default of a wrong type", ``, `sensitivity: public, visibility: {default: [public]}`, ""},
		{"own visibility default outside the vocabulary", ``, `sensitivity: public, visibility: {default: hidden}`, ""},
		{"a condition that lowers is not read",
			``, `visibility: {default: internal, conditions: [{when: {environment: dev}, then: {sensitivity: public}}]}`, "internal"},
		{"a condition that raises is not read",
			``, `visibility: {default: public, conditions: [{when: {environment: prod}, then: {sensitivity: restricted}}]}`, "public"},

		{"root visibility default", `visibility: {default: confidential}`, ``, "confidential"},
		{"root visibility before root compliance",
			"visibility: {default: internal}\ncompliance: {sensitivity: restricted}", ``, "internal"},
		{"root visibility and a higher unit sensitivity", `visibility: {default: public}`, `sensitivity: restricted`, "restricted"},
		{"root visibility and a lower unit sensitivity", `visibility: {default: restricted}`, `sensitivity: public`, "restricted"},
		{"root visibility and a unit compliance sensitivity", `visibility: {default: internal}`, `compliance: {sensitivity: confidential}`, "confidential"},
		{"own visibility replaces the root block",
			`visibility: {default: restricted}`, `sensitivity: internal, visibility: {conditions: []}`, "internal"},
		{"own visibility default before the root block",
			`visibility: {default: restricted}`, `visibility: {default: public}`, "public"},
		{"root visibility of a wrong type", `visibility: public`, `sensitivity: public`, ""},
		{"root visibility of a wrong type, nothing on the unit", `visibility: public`, ``, ""},
		{"root visibility default outside the vocabulary", "visibility: {default: open}\ncompliance: {sensitivity: public}", ``, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			unit := "  - {id: a"
			if tc.unit != "" {
				unit += ", " + tc.unit
			}
			m, _ := parse(t, "project: p\n"+tc.root+"\nunits:\n"+unit+"}\n")
			level, known := m.SensitivityForCeiling(&m.Units.Value()[0])
			if known != (tc.want != "") || level != tc.want {
				t.Errorf("SensitivityForCeiling = %q, %v; want %q", level, known, tc.want)
			}
		})
	}
}

// TestUnreadableSensitivityHasTwoReadings pins the two readings of a
// sensitivity that is written and cannot be read, side by side. The label
// is restricted, the strictest label there is (EffectiveSensitivity, the
// pair limiting-fields/sensitivity-wrong-type). The rank under a ceiling is
// unknown, which is above every ceiling (SensitivityForCeiling): with the
// label as the rank, a ceiling of restricted would let the unit through.
// A unit that writes nothing is unknown in both.
func TestUnreadableSensitivityHasTwoReadings(t *testing.T) {
	for _, written := range []string{`[restricted]`, `secret`, `3`, `{level: public}`, `""`, `Restricted`} {
		t.Run(written, func(t *testing.T) {
			m, _ := parse(t, "project: p\ncompliance: {sensitivity: public}\nunits:\n  - {id: a, sensitivity: "+written+"}\n")
			u := &m.Units.Value()[0]
			if label, ok := m.EffectiveSensitivity(u).Get(); !ok || label != manifest.SensitivityRestricted {
				t.Errorf("EffectiveSensitivity = %q, %v; want restricted", label, ok)
			}
			if level, known := m.SensitivityForCeiling(u); known || level != "" {
				t.Errorf("SensitivityForCeiling = %q, %v; want unknown", level, known)
			}
		})
	}
	m, _ := parse(t, "project: p\nunits:\n  - {id: a}\n")
	u := &m.Units.Value()[0]
	if !m.EffectiveSensitivity(u).IsAbsent() {
		t.Error("nothing written: the label must not be set")
	}
	if _, known := m.SensitivityForCeiling(u); known {
		t.Error("nothing written: the rank must be unknown")
	}
}
