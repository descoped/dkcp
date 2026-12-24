package compose

import (
	"context"
	"fmt"
	"math/rand"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/manifest"
)

// The values the property tests draw for each field: readable ones, a wrong
// type and text outside the vocabulary.
var drawnValues = map[string][]string{
	"language":         {"en", "[x]"},
	"license":          {"MIT", "{spdx: CC0-1.0}", "[x]"},
	"indexing":         {"open", "none", "no-train", "sometimes", "[open]", "{allow: [read], deny: [train]}", "{deny: [fly]}"},
	"visibility":       {"{default: public}", "{default: internal}", "{default: restricted}", "{default: secret}", "{default: [x]}", "[x]", "{conditions: []}", "{}"},
	"compliance":       {"{sensitivity: public}", "{sensitivity: confidential}", "{sensitivity: secret}", "{sensitivity: [x]}", "5", "{regulations: [GDPR]}", "{data_residency: [EU], restrictions: [no-logging]}", "{}"},
	"authority":        {"{read: denied}", "{modify: initiative, deploy: initiative}", "{modify: maybe}", "{execute: [x]}", "denied"},
	"discovery":        {"{source: manual}", "{confidence: 0.4}", "{source: [x]}", "{verification_status: deprecated}", "{verification_status: verified}", "{verification_status: [x]}", "3"},
	"delegation":       {"{max_depth: 2}", "{max_depth: many}", "{audit_chain: true}", "{audit_chain: perhaps}", "{human_in_the_loop: {required: true}}", "{human_in_the_loop: {approval_mechanism: uma}}", "{human_in_the_loop: {required: maybe}}", "{human_in_the_loop: yes}", "7"},
	"temporal":         {"{valid_from: \"2026-01-01\"}", "{valid_until: \"2027-01-01\"}", "{valid_until: [x]}", "{valid_from: soon}", "{superseded_by: b, recorded_at: \"2025-01-01\"}", "never"},
	"auth":             {"{methods: [{type: none}]}", "{methods: [{type: api_key}]}", "[x]"},
	"payment":          {"{default_tier: free}", "[x]"},
	"rate_limits":      {"{backoff: linear}", "[x]"},
	"freshness_policy": {"{max_age_days: 3}", "{max_age_days: old}", "{on_stale: block}", "{max_age_days: 9, on_stale: degrade}", "never"},
}

// unitValues are drawn for a unit only.
var unitValues = map[string][]string{
	"sensitivity":           {"public", "internal", "restricted", "secret", "[restricted]"},
	"access":                {"public", "authenticated", "restricted", "secret", "[public]"},
	"kind":                  {"knowledge", "skill", "service", "novel", "[x]"},
	"load_eligible":         {"true", "false", "maybe"},
	"deprecated":            {"true", "false", "maybe"},
	"not_for":               {"[x, y]", "[x]", "word", "[x, [y]]"},
	"action_scope":          {"{tools: [git]}", "{}", "{tools: git}"},
	"steps":                 {"[{id: one, uses: b}]", "[]", "run"},
	"not_for_strict":        {"true", "maybe"},
	"triggers":              {"[one, ONE, two]", "word"},
	"requires_capabilities": {"[x]", "admin"},
	"validated":             {"\"2026-01-01\"", "soon", "[x]"},
}

func draw(rng *rand.Rand, percent int, from ...map[string][]string) map[string]string {
	out := map[string]string{}
	for _, pool := range from {
		for _, name := range sortedNames(pool) {
			if rng.Intn(100) < percent {
				out[name] = pool[name][rng.Intn(len(pool[name]))]
			}
		}
	}
	return out
}

func sortedNames[V any](m map[string]V) []string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func rootText(fields map[string]string) string {
	var b strings.Builder
	for _, name := range sortedNames(fields) {
		fmt.Fprintf(&b, "%s: %s\n", name, fields[name])
	}
	return b.String()
}

func unitLines(fields map[string]string) []string {
	var out []string
	for _, name := range sortedNames(fields) {
		out = append(out, name+": "+fields[name])
	}
	return out
}

// answers calls every method of the manifest and of the unit that answers a
// question about one unit, and gives each answer as text. The methods are
// found by reflection, so an accessor that is added is covered.
func answers(t *testing.T, m *manifest.Manifest, un *manifest.Unit) map[string]string {
	t.Helper()
	out := map[string]string{}
	record := func(name string, results []reflect.Value) {
		var parts []string
		for _, r := range results {
			parts = append(parts, written(r))
		}
		out[name] = strings.Join(parts, ", ")
	}
	mv := reflect.ValueOf(m)
	for i := range mv.NumMethod() {
		method := mv.Type().Method(i)
		// The receiver and one *Unit.
		if method.Type.NumIn() == 2 && method.Type.In(1) == reflect.TypeFor[*manifest.Unit]() {
			record(method.Name, mv.Method(i).Call([]reflect.Value{reflect.ValueOf(un)}))
		}
	}
	uv := reflect.ValueOf(un)
	for i := range uv.NumMethod() {
		// UnreadableFields is about what the unit writes itself, root
		// defaults not included.
		if method := uv.Type().Method(i); method.Type.NumIn() == 1 && method.Name != "UnreadableFields" {
			record("Unit."+method.Name, uv.Method(i).Call(nil))
		}
	}
	authority := m.EffectiveAuthority(un).Value()
	for _, action := range []string{"read", "summarize", "modify", "share_externally", "execute", "deploy"} {
		out["Permission "+action] = authority.Permission(action)
	}
	if len(out) < 24 {
		t.Fatalf("only %d accessors were found: %v", len(out), sortedNames(out))
	}
	return out
}

// written is a value of the model as text, without source positions: an Opt
// is "-" when absent, "!" when it cannot be read, and else its value.
func written(v reflect.Value) string {
	if opt, ok := v.Interface().(optState); ok {
		switch {
		case opt.IsAbsent():
			return "-"
		case opt.IsInvalid():
			return "!"
		}
		return written(v.MethodByName("Value").Call(nil)[0])
	}
	switch v.Kind() {
	case reflect.Struct:
		var parts []string
		for i := range v.NumField() {
			switch f := v.Type().Field(i); {
			case f.Name == "Block":
				extra := v.Field(i).Interface().(manifest.Block).Extra
				for _, key := range sortedNames(extra) {
					parts = append(parts, key+"="+extra[key].Text)
				}
			case f.IsExported():
				if text := written(v.Field(i)); text != "-" {
					parts = append(parts, f.Name+"="+text)
				}
			}
		}
		return "{" + strings.Join(parts, " ") + "}"
	case reflect.Slice:
		var parts []string
		for i := range v.Len() {
			parts = append(parts, written(v.Index(i)))
		}
		return "[" + strings.Join(parts, " ") + "]"
	}
	return fmt.Sprint(v.Interface())
}

// Rule (K6, K21): every accessor of package manifest gives for a unit in the
// composed manifest the answer it gives for the unit in its own manifest,
// for an included unit, for one that passed through a manifest in the
// middle, and for a unit of the composing manifest. A value that cannot be
// read stays unreadable.
func TestEveryAccessorAnswersAsInTheOwnManifest(t *testing.T) {
	rng := rand.New(rand.NewSource(21))
	for range 3000 {
		root := draw(rng, 45, drawnValues)
		text := doc(rootText(root), u("a", unitLines(draw(rng, 35, drawnValues, unitValues))...))
		// The other manifests declare defaults that must not reach the
		// unit. The blocks that describe the source are not among them: the
		// composing manifest's apply where the unit's manifest has none (K6).
		others := draw(rng, 45, drawnValues)
		for _, source := range []string{"auth", "payment", "rate_limits"} {
			delete(others, source)
		}
		for place, files := range map[string]map[string]string{
			"included":  {"knowledge.yaml": doc(rootText(others) + includes("source: own.yaml")), "own.yaml": text},
			"two below": {"knowledge.yaml": doc(rootText(others) + includes("source: m.yaml")), "m.yaml": doc(rootText(others) + includes("source: own.yaml")), "own.yaml": text},
			"composing": {"knowledge.yaml": strings.Replace(text, "units:\n", includes("source: z.yaml")+"units:\n", 1), "z.yaml": doc(rootText(others), u("z"))},
		} {
			res := ok(t, files)
			source := slices.IndexFunc(res.Sources, func(s Source) bool { return s.ID.Name == "own.yaml" })
			own := res.Sources[max(source, 0)].Manifest
			composed, _ := unitOf(t, res, "a")
			want, got := answers(t, own, &own.Units.Value()[0]), answers(t, res.Manifest, composed)
			for _, name := range sortedNames(want) {
				a, b := want[name], got[name]
				if own.EffectiveLanguage(&own.Units.Value()[0]).IsInvalid() && name == "EffectiveLanguage" ||
					own.EffectiveLicense(&own.Units.Value()[0]).IsInvalid() && name == "EffectiveLicense" ||
					(name == "EffectiveAuth" || name == "EffectivePayment" || name == "EffectiveRateLimits") && a == "!" {
					// A describing field that cannot be read counts as not
					// declared (SPEC §2.1), and may be left out.
					a, b = strings.Trim(a, "!-"), strings.Trim(b, "!-")
				}
				if a != b {
					t.Fatalf("%s, %s:\n composed %s\n own      %s\n%s", place, name, b, a, text)
				}
			}
		}
	}
}

// Rule (K8, K23): an override that is not reported loosens no limit, also
// where the unit's own value cannot be read.
func TestUnreportedOverrideLoosensNothing(t *testing.T) {
	limits := func(m *manifest.Manifest, un *manifest.Unit) map[string]int {
		label := 4
		if level, set := m.EffectiveSensitivity(un).Get(); set {
			label = sensitivityRank(level)
		}
		out := map[string]int{"access": accessRank(un.EffectiveAccess()), "ceiling": ceilingRank(un), "label": label}
		for _, action := range []string{"read", "modify", "execute", "deploy"} {
			out[action] = permissionRank(m.EffectiveAuthority(un).Value().Permission(action))
		}
		flag := func(name string, on bool) {
			if on {
				out[name] = 1
			}
		}
		delegation := m.EffectiveDelegation(un)
		flag("audit chain", delegation.AuditChain.Or(false))
		flag("human", delegation.HumanInTheLoop.Value().Required.Or(false))
		flag("depth", delegation.MaxDepth.IsSet())
		flag("age", m.EffectiveFreshnessPolicy(un).Value().MaxAgeDays.IsSet())
		flag("from", !m.EffectiveTemporal(un).ValidFrom.IsAbsent())
		flag("until", !m.EffectiveTemporal(un).ValidUntil.IsAbsent())
		flag("successor", m.EffectiveTemporal(un).SupersededBy.Value() != "")
		flag("no grant", !un.IsLoadEligible())
		flag("strict", un.IsNotForStrict())
		flag("capabilities", !un.RequiresCapabilities.IsAbsent())
		flag("deprecated", un.IsDeprecated())
		flag("withdrawn", m.EffectiveDiscovery(un).VerificationStatus.Value() == "deprecated")
		flag("no scope", un.ActionScope.IsAbsent())
		flag("no steps", un.Steps.IsAbsent())
		flag("unreadable exclusion", un.IsNotForStrict() && (un.NotFor.IsInvalid() || un.NotFor.Dropped() > 0))
		return out
	}
	rng := rand.New(rand.NewSource(23))
	quiet, reported, refused := 0, 0, 0
	for range 6000 {
		override := unitLines(draw(rng, 9, drawnValues, unitValues))
		if len(override) == 0 {
			continue
		}
		base := doc(rootText(draw(rng, 30, drawnValues)), u("a", unitLines(draw(rng, 30, drawnValues, unitValues))...))
		files := map[string]string{"base.yaml": base, "knowledge.yaml": doc(includes("source: base.yaml"))}
		before, _ := unitOf(t, ok(t, files), "a")
		files["knowledge.yaml"] += "  overrides:\n    - id: a\n      " + strings.Join(override, "\n      ") + "\n"
		res := run(t, files)
		switch {
		case res.Manifest == nil:
			if !diag.Has(res.Diagnostics, diag.CompositionEntryMalformed) {
				t.Fatalf("refused for another reason: %v", res.Diagnostics)
			}
			refused++
			continue
		case diag.Has(res.Diagnostics, diag.CompositionOverrideWidens):
			reported++
			continue
		}
		quiet++
		after, _ := unitOf(t, res, "a")
		was, now := limits(res.Manifest, before), limits(res.Manifest, after)
		for name, rank := range was {
			if now[name] < rank {
				t.Fatalf("%s goes from %d to %d and nothing says so\n%s\noverride %v", name, rank, now[name], base, override)
			}
		}
	}
	if quiet < 500 || reported < 500 || refused < 500 {
		t.Errorf("%d quiet, %d reported, %d refused: the draws do not cover the rule", quiet, reported, refused)
	}
}

// Rule (K24): an override with a limit that cannot be read fails the
// composition, whatever is wrong with the value. A describing field that
// cannot be read is left out (SPEC §2.1).
func TestUnreadableLimitOnAnOverride(t *testing.T) {
	for _, field := range []string{
		"access: [restricted]", "access: secret", "sensitivity: secret", "compliance: {sensitivity: secret}", "compliance: 5",
		"compliance: {regulations: [GDPR, {x: y}]}", "authority: {modify: maybe}", "authority: denied", "authority: {deploy: maybe}", "indexing: sometimes",
		"indexing: {deny: [fly]}", "delegation: {max_depth: many}", "delegation: {human_in_the_loop: {required: maybe}}",
		"temporal: {valid_from: soon}", "temporal: {valid_until: [x]}", "temporal: never", "validated: soon",
		"freshness_policy: {max_age_days: old}", "freshness_policy: {on_stale: explode}", "visibility: [x]", "visibility: {default: secret}",
		"visibility: {conditions: [{then: {sensitivity: secret}}]}", "visibility: {conditions: [{then: {authority: {modify: maybe}}}]}",
		"requires_capabilities: admin", "requires_capabilities: [x, {y: z}]", "content_hash: \"sha256:00\"", "content_hash: {algorithm: sha256}",
		"not_for: word", "not_for_strict: maybe", "load_eligible: maybe", "action_scope: {tools: read}", "steps: [{uses: [x]}]",
		"auth: [x]", "auth_scope: [x]", "authority_level: [x]", "charter: x", "audience: agent", "kind: [x]", "deprecated: maybe",
		"discovery: 3", "discovery: {verification_status: [deprecated]}",
	} {
		res := run(t, reviewOverride(field, "license: MIT"))
		name, _, _ := strings.Cut(field, ":")
		got := find(res.Diagnostics, diag.CompositionEntryMalformed)
		if len(got) != 1 || got[0].Unit != "a" || got[0].Path != "composition.overrides[0]" || !strings.HasSuffix(got[0].Message, ": "+name) {
			t.Errorf("%s: %v", field, res.Diagnostics)
		}
	}
	for _, field := range []string{"intent: [x]", "language: [x]", "payment: 5", "triggers: x"} {
		res := ok(t, reviewOverride(field, "license: MIT"))
		if _, p := unitOf(t, res, "a"); len(p.Overridden) != 0 {
			t.Errorf("%s: overridden = %v", field, p.Overridden)
		}
	}
	// Of a discovery block the status limits, and the rest describes.
	ok(t, reviewOverride("discovery: {source: [x], confidence: high}", "license: MIT"))
}

// Rule (K22): Provenance.Through names every included manifest a unit passed
// through, on every path, and the root statements of each are judged. The
// order of the includes does not matter.
func TestThrough(t *testing.T) {
	requires := "trust:\n  agent_requirements:\n    require_attestation: true\n"
	for _, order := range [][]string{{"strict.yaml", "plain.yaml"}, {"plain.yaml", "strict.yaml"}} {
		files := map[string]string{
			"knowledge.yaml": doc(includes("source: "+order[0], "source: "+order[1])),
			"strict.yaml":    doc(requires + includes("source: inner.yaml")),
			"plain.yaml":     doc(includes("source: base.yaml")),
			"inner.yaml":     doc(includes("source: base.yaml"), u("i")),
			"base.yaml":      doc("", u("a", "access: restricted"), u("b")),
		}
		res := run(t, files)
		if got := find(res.Diagnostics, diag.CompositionAttestationLost); len(got) != 1 || got[0].Source != "strict.yaml" {
			t.Errorf("%v: %v", order, res.Diagnostics)
		}
		files["strict.yaml"] = doc(includes("source: inner.yaml"))
		res = ok(t, files)
		for id, want := range map[string][]string{
			"a": {"inner.yaml", "plain.yaml", "strict.yaml"}, "b": {"inner.yaml", "plain.yaml", "strict.yaml"}, "i": {"strict.yaml"},
		} {
			_, p := unitOf(t, res, id)
			var names []string
			for _, source := range p.Through {
				names = append(names, res.Sources[source].ID.Name)
			}
			if !slices.IsSorted(p.Through) {
				t.Errorf("%s: %v is not in order", id, p.Through)
			}
			slices.Sort(names)
			if !slices.Equal(names, want) {
				t.Errorf("%v: %s came through %v, want %v", order, id, names, want)
			}
		}
	}
}

// Rule (K22): a root statement that cannot be read counts as one that binds.
func TestUnreadableRootStatementIsReported(t *testing.T) {
	for _, trust := range []string{"trust: 5\n", "trust: {audit: yes}\n", "trust: {audit: {agent_must_log: maybe}}\n"} {
		res := ok(t, map[string]string{
			"knowledge.yaml": doc(includes("source: middle.yaml")),
			"middle.yaml":    doc(trust + includes("source: base.yaml")),
			"base.yaml":      doc("", u("a")),
		})
		got := find(res.Diagnostics, diag.CompositionRootNotCarried)
		if len(got) != 1 || got[0].Source != "middle.yaml" || !strings.Contains(got[0].Message, "trust.audit.agent_must_log") {
			t.Errorf("%q: %v", trust, res.Diagnostics)
		}
	}
}

// Rule (K25): relationships that cannot be read are named. They limit
// nothing, so the composition goes on.
func TestUnreadableRelationshipsAreReported(t *testing.T) {
	for _, relationships := range []string{"relationships: none\n", "relationships: [x, {from: a, to: a, type: context}]\n"} {
		res := ok(t, map[string]string{"knowledge.yaml": doc(includes("source: base.yaml")), "base.yaml": doc(relationships, u("a"))})
		if got := find(res.Diagnostics, diag.CompositionRootNotCarried); len(got) != 1 || got[0].Path != "relationships" {
			t.Errorf("%q: %v", relationships, res.Diagnostics)
		}
	}
}

// countdown is a context that is done once it was asked n times.
type countdown struct {
	context.Context
	left int
}

func (c *countdown) Err() error {
	if c.left--; c.left < 0 {
		return context.Canceled
	}
	return nil
}

// Rule (K10): a run that is cancelled ends at the next override or unit, and
// not when the file is done.
func TestCancelledInTheLoops(t *testing.T) {
	const n = 5000
	many := func(line string) string { return strings.Repeat(line, n) }
	for name, files := range map[string]map[string]string{
		"overrides": {"knowledge.yaml": doc(includes("source: base.yaml") + "  overrides:\n" + many("    - {id: a, intent: x}\n")), "base.yaml": doc("", u("a"))},
		"units":     {"knowledge.yaml": doc(includes("source: base.yaml"), u("k")), "base.yaml": doc("", many("  - {path: a.md, intent: x}\n"))},
	} {
		ctx := &countdown{Context: bg, left: 100}
		res := Compose(ctx, newMem(files), "knowledge.yaml", Options{})
		if res.Manifest != nil || !diag.Has(res.Diagnostics, diag.CompositionCancelled) {
			t.Errorf("%s: not cancelled: %v", name, res.Diagnostics)
		}
		if ctx.left < -3 {
			t.Errorf("%s: asked %d times after the end", name, -ctx.left)
		}
	}
}
