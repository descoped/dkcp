package validate_test

import (
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/temporal"
	"github.com/descoped/dkcp/validate"
)

// A field of the manifest goes to package temporal as it is, so that
// temporal sees whether it was written.
var _ temporal.Field = manifest.Opt[string]{}

// unbounded lifts the text limit of the document reader, so that a test
// measures the rules and not the refusal that comes before them.
var unbounded = document.Limits{MaxExpandedBytes: 1 << 40}

// timed parses and validates src and fails when the two together take
// longer than the bound.
func timed(t *testing.T, src string, lim document.Limits, opts validate.Options, bound time.Duration) (*manifest.Manifest, []diag.Diagnostic) {
	t.Helper()
	start := time.Now()
	m, diags := manifest.Parse([]byte(src), lim)
	if m != nil {
		diags = append(diags, validate.Validate(m, opts)...)
	}
	if elapsed := time.Since(start); elapsed > slowdown*bound {
		t.Errorf("reading and validating %d bytes took %v, want under %v", len(src), elapsed, bound)
	}
	return m, diags
}

// TestLongTriggerSharedByManyUnitsCostsNoMoreThanItsLimit is the review's
// input: an 850,000-byte trigger in a list of 1000 that 950 units share.
// The length rule counted the code points of every trigger at every
// reference, which took 3 m 12 s.
func TestLongTriggerSharedByManyUnitsCostsNoMoreThanItsLimit(t *testing.T) {
	src := head + "x-t: &t [" + strings.Repeat("x", 850_000) + strings.Repeat(",t", 999) + "]\nunits:\n" +
		strings.Repeat("  - {id: a, path: a.md, intent: i, scope: global, audience: [agent], triggers: *t}\n", 950)

	// With the default limits the file is refused: 950 references to
	// 850 KB of text are far over the text limit.
	m, diags := timed(t, src, document.Limits{}, validate.Options{}, 2*time.Second)
	if m != nil || !diag.Has(diags, diag.ExpandedTooLarge) {
		t.Errorf("want %s, got %d diagnostics", diag.ExpandedTooLarge, len(diags))
	}
	// With the text limit lifted the rule itself must not read the text.
	m, diags = timed(t, src, unbounded, validate.Options{}, 3*time.Second)
	if m == nil || !diag.Has(diags, diag.TriggerTooLong) || !diag.Has(diags, diag.TooManyTriggers) {
		t.Errorf("the manifest must be read and both trigger rules reported, got %d diagnostics", len(diags))
	}
}

// TestPlaybooksThatShareASkillAreJudgedOncePerSkill is the review's input:
// one skill that allows and denies the same 200,000 tools, and 45,000
// playbooks that each use it. The deny sets of the skill were rebuilt for
// every playbook, which took 2 m 06 s.
func TestPlaybooksThatShareASkillAreJudgedOncePerSkill(t *testing.T) {
	const playbooks = 45_000
	src := head + "x-big: &big [" + numberedLong("t", 200_000) + "]\n" +
		"x-p: &p {id: p, path: a.md, intent: i, audience: [agent], kind: playbook, steps: [{id: s, uses: sk}]}\n" +
		"units:\n" +
		"  - {id: sk, path: a.md, intent: i, audience: [agent], kind: skill, load_eligible: true, action_scope: {tools: *big, deny: {tools: *big}}}\n" +
		"  - " + strings.Repeat("*p\n  - ", playbooks-1) + "*p\n"
	// Every diagnostic is asked for, so that the lint's own are among them.
	m, diags := timed(t, src, document.Limits{MaxBytes: 8 << 20, MaxNodes: 4_000_000},
		validate.Options{MaxDiagnostics: 10_000_000}, 6*time.Second)
	if m == nil {
		t.Fatalf("the manifest must be read: %v", diags)
	}
	nullified := 0
	for _, d := range diags {
		if d.Code == diag.StepSelfNullified {
			nullified++
		}
	}
	// Every step is nullified by the skill's own deny, which is known from
	// the skill alone and needs no comparison per playbook.
	if nullified != playbooks || diag.Has(diags, diag.LintBudgetExceeded) {
		t.Errorf("%d steps reported as nullified, want %d; budget exceeded: %v", nullified, playbooks, diag.Has(diags, diag.LintBudgetExceeded))
	}
}

// TestMandatorySourcesAreCheckedInLinearTime is the review's input: 80,000
// mandatory sources and 120,000 task types with an empty grant_ceiling.
// Every mandatory id was looked up, and its diagnostic built, for every
// block, which took 3 m 50 s.
func TestMandatorySourcesAreCheckedInLinearTime(t *testing.T) {
	src := head + "x-t: &t {grant_ceiling: {}}\ngrant_ceiling: {mandatory_sources: [" + numberedLong("a", 80_000) + "]}\n" +
		"task_types: [" + strings.Repeat("*t,", 120_000) + "]\nunits:\n" + unit("a")
	m, diags := timed(t, src, document.Limits{}, validate.Options{}, 3*time.Second)
	if m == nil {
		t.Fatalf("the manifest must be read: %v", diags)
	}
	if !diag.Has(diag.WithSeverity(diags, diag.SeverityError), diag.GrantCeilingMandatorySourceMissing) {
		t.Error("the missing mandatory sources must be reported")
	}
	if len(diags) > validate.DefaultMaxDiagnostics+manifest.MaxDiagnostics {
		t.Errorf("%d diagnostics", len(diags))
	}
	// 80,000 ids are missing from each of the 120,001 blocks, and each is
	// counted without being built.
	last := diags[len(diags)-1]
	number, _, _ := strings.Cut(last.Message, " ")
	omitted, _ := strconv.Atoi(number)
	if last.Code != diag.DiagnosticsTruncated || omitted < 80_000*120_001-validate.DefaultMaxDiagnostics {
		t.Errorf("the notice must count what is not listed: %v", last)
	}
}

// TestMandatorySourcesMissingFromOneBlock checks the rule itself after the
// rewrite: every block, each missing id once, nothing for a block that has
// them all.
func TestMandatorySourcesMissingFromOneBlock(t *testing.T) {
	src := root(`grant_ceiling: {mandatory_sources: [org, team], sources: [{id: org, authority_level: observe}, {id: team, authority_level: observe}, {id: org, authority_level: observe}]}
task_types:
  - {id: t1, grant_ceiling: {sources: [{id: org, authority_level: observe}]}}
  - {id: t2, grant_ceiling: {mandatory_sources: [extra], sources: [{id: team, authority_level: observe}, {id: extra, authority_level: observe}, {id: org, authority_level: observe}]}}
  - {id: t3}`)
	var got []string
	for _, d := range run(t, src, validate.Options{}) {
		if d.Code == diag.GrantCeilingMandatorySourceMissing {
			got = append(got, d.Path+" "+d.Message[:strings.Index(d.Message, " is not")])
		}
	}
	want := []string{
		`grant_ceiling.sources the mandatory source "extra"`,
		`task_types[0].grant_ceiling.sources the mandatory source "team"`,
		`task_types[0].grant_ceiling.sources the mandatory source "extra"`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// TestMalformedPlaybookDenyIsAnError: a deny list with an entry that is not
// text lost the entry and was read as a narrower deny, with no error
// (SPEC §4.3b: "A validator MUST error on a malformed playbook deny").
func TestMalformedPlaybookDenyIsAnError(t *testing.T) {
	src := doc("", plainSkill, playbook("steps: [{id: one, uses: s}]", "action_scope: {tools: [x], deny: {tools: [a, {b: c}]}}"))
	diags := run(t, src, validate.Options{})
	if !diag.Has(diag.WithSeverity(diags, diag.SeverityError), diag.PlaybookDenyMalformed) {
		t.Errorf("diagnostics: %v", diags)
	}
}

// TestListEntryOfTheWrongTypeIsAtLeastTheErrorOfAnEmptyEntry: an entry that
// is not a mapping was left out when the manifest was read, so no rule for
// the list ever saw it and the manifest was valid.
func TestListEntryOfTheWrongTypeIsAtLeastTheErrorOfAnEmptyEntry(t *testing.T) {
	tests := map[string]struct {
		src  string
		code diag.Code
	}{
		"units":                 {head + "units:\n  - just-text\n" + unit("a"), diag.ListEntryMalformed},
		"grant_ceiling.sources": {root("grant_ceiling: {sources: [oops]}"), diag.ListEntryMalformed},
		"steps":                 {doc("", plainSkill, playbook("steps: [oops, {id: s, uses: s}]")), diag.ListEntryMalformed},
		"manifests":             {root("manifests: [oops]"), diag.ListEntryMalformed},
		"serving.manifest":      {root("serving: {manifest: [[\"http://x\"], {a: b}]}"), diag.ServingNotHTTPS},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			diags := run(t, tt.src, validate.Options{})
			if !diag.Has(diag.WithSeverity(diags, diag.SeverityError), tt.code) {
				t.Errorf("want the error %s, got %v", tt.code, diags)
			}
		})
	}
	// The same lists with an empty mapping in place of the bad entry are
	// errors too: that is the rule the bad entry may not escape.
	for name, src := range map[string]string{
		"units":                 head + "units:\n  - {}\n" + unit("a"),
		"grant_ceiling.sources": root("grant_ceiling: {sources: [{}]}"),
		"steps":                 doc("", plainSkill, playbook("steps: [{}, {id: s, uses: s}]")),
		"manifests":             root("manifests: [{}]"),
	} {
		if diags := run(t, src, validate.Options{}); !diag.HasErrors(diags) {
			t.Errorf("%s: an empty mapping must be an error: %v", name, diags)
		}
	}
}

// TestLimitThatCannotBeReadAtAllIsAnError: a value that is wholly of the wrong
// type says less than a list with one bad entry, so it is an error too
// (V13, K17). It is one error, also where the value has a code of its own.
func TestLimitThatCannotBeReadAtAllIsAnError(t *testing.T) {
	const ceiling = "grant_ceiling: {sources: [{id: s, authority_level: observe}], "
	include := func(integrity string) string {
		return root("composition: {includes: [{source: a.yaml, integrity: " + integrity + "}]}")
	}
	for name, tt := range map[string]struct {
		src  string
		code diag.Code
		path string
	}{
		"grant_ceiling is text":                {root("grant_ceiling: observe"), diag.ListEntryMalformed, "grant_ceiling"},
		"grant_ceiling is a list":              {root("grant_ceiling: [{id: s, authority_level: observe}]"), diag.ListEntryMalformed, "grant_ceiling"},
		"grant_ceiling of a task type is text": {root("task_types: [{id: t}, {id: u, grant_ceiling: observe}]"), diag.ListEntryMalformed, "task_types[1].grant_ceiling"},
		"sources is a mapping":                 {root("grant_ceiling: {sources: {s: observe}}"), diag.ListEntryMalformed, "grant_ceiling.sources"},
		"mandatory_sources is text":            {root(ceiling + "mandatory_sources: s}"), diag.ListEntryMalformed, "grant_ceiling.mandatory_sources"},
		"mandatory_sources of a task type":     {root("task_types: [{id: t, " + ceiling + "mandatory_sources: s}}]"), diag.ListEntryMalformed, "task_types[0].grant_ceiling.mandatory_sources"},
		"serving is text":                      {root("serving: \"https://example.com/k.yaml\""), diag.ListEntryMalformed, "serving"},
		"serving.manifest is text":             {root("serving: {manifest: \"https://example.com/k.yaml\"}"), diag.ServingNotHTTPS, "serving.manifest"},
		"serving.mcp is a mapping":             {root("serving: {mcp: {url: \"https://example.com/mcp\"}}"), diag.ServingNotHTTPS, "serving.mcp"},
		"composition is a list":                {root("composition: [a.yaml]"), diag.ListEntryMalformed, "composition"},
		"includes is text":                     {root("composition: {includes: a.yaml}"), diag.ListEntryMalformed, "composition.includes"},
		"overrides is a mapping":               {root("composition: {includes: [{source: a.yaml}], overrides: {id: x}}"), diag.ListEntryMalformed, "composition.overrides"},
		"excludes is a mapping":                {root("composition: {includes: [{source: a.yaml}], excludes: {id: x}}"), diag.ListEntryMalformed, "composition.excludes"},
		"integrity is text":                    {include("\"sha256:abcd\""), diag.ListEntryMalformed, "composition.includes[0].integrity"},
		"manifest_hash is text":                {include("{manifest_hash: \"sha256:abcd\"}"), diag.ContentHashMalformed, "composition.includes[0].integrity.manifest_hash"},
		"expected_signer is a list":            {include("{expected_signer: [k]}"), diag.ListEntryMalformed, "composition.includes[0].integrity.expected_signer"},
		"expected_signer is empty":             {include("{expected_signer: \"\"}"), diag.ListEntryMalformed, "composition.includes[0].integrity.expected_signer"},
		"manifest_hash has the wrong length":   {include("{manifest_hash: {algorithm: sha256, value: abcd}}"), diag.ContentHashMalformed, "composition.includes[0].integrity.manifest_hash.value"},
		"an include without source":            {root("composition: {includes: [{as: a}]}"), diag.ListEntryMalformed, "composition.includes[0].source"},
		"a prefix with a colon":                {root("composition: {includes: [{source: a.yaml, as: \"a:b\"}]}"), diag.CompositionPrefixInvalid, "composition.includes[0].as"},
		"a prefix that is a list":              {root("composition: {includes: [{source: a.yaml, as: [a]}]}"), diag.CompositionPrefixInvalid, "composition.includes[0].as"},
		"an empty prefix":                      {root("composition: {includes: [{source: a.yaml, as: \"\"}]}"), diag.CompositionPrefixInvalid, "composition.includes[0].as"},
		"an override without id":               {root("composition: {includes: [{source: a.yaml}], overrides: [{title: t}]}"), diag.ListEntryMalformed, "composition.overrides[0].id"},
		"an exclude without id":                {root("composition: {includes: [{source: a.yaml}], excludes: [{reason: old}]}"), diag.ListEntryMalformed, "composition.excludes[0].id"},
		"task_types is a mapping":              {root("task_types: {t: {authority_level: observe}}"), diag.ListEntryMalformed, "task_types"},
		"an entry of agents is text":           {root("agents: [{id: a}, bot]"), diag.ListEntryMalformed, "agents"},
		"the hash of the manifest is text":     {root("trust: {content_integrity: {manifest_hash: \"sha256:abcd\"}}"), diag.ContentHashMalformed, "trust.content_integrity.manifest_hash"},
		"manifests is text":                    {root("manifests: platform"), diag.ListEntryMalformed, "manifests"},
		"units is text":                        {head + "units: later\n", diag.UnitsMissing, "units"},
		"no entry of units can be read":        {head + "units: [later]\n", diag.ListEntryMalformed, "units"},
		"steps is text":                        {doc("", playbook("steps: later")), diag.PlaybookWithoutSteps, "units[0].steps"},
		"the never list of a charter is text":  {one("charter: {scope: {never: deploy}, authority: suggest}"), diag.CharterNeverEmpty, "units[0].charter.scope.never"},
	} {
		t.Run(name, func(t *testing.T) {
			got := diag.WithSeverity(run(t, tt.src, validate.Options{}), diag.SeverityError)
			if len(got) != 1 || got[0].Code != tt.code || got[0].Path != tt.path || got[0].Line == 0 {
				t.Errorf("errors = %v, want one %s at %s", got, tt.code, tt.path)
			}
		})
	}
	// A null is a field that is not written, and a field that only describes
	// stays a warning.
	for name, src := range map[string]string{
		"null blocks":              root("grant_ceiling: null\nserving: null\ncomposition: null\nmanifests: null"),
		"null lists":               root("task_types: null\nagents: null\ntrust: {content_integrity: {manifest_hash: null}}\ngrant_ceiling: {sources: null, mandatory_sources: null}\nserving: {manifest: null, mcp: null}\ncomposition: {includes: null, overrides: null, excludes: null}"),
		"a null prefix":            root("composition: {includes: [{source: a.yaml, as: null}]}"),
		"a null pin":               include("{manifest_hash: null, expected_signer: null}"),
		"a null integrity block":   include("null"),
		"a list that only informs": one("triggers: word", "not_for: word"),
	} {
		if diags := run(t, src, validate.Options{}); diag.HasErrors(diags) {
			t.Errorf("%s: %v", name, diags)
		}
	}
}

// TestUnreadableRootDelegationIsNamed: the value a unit exceeds is one nobody
// wrote when the root cannot be read, and the message says so.
func TestUnreadableRootDelegationIsNamed(t *testing.T) {
	const own = "delegation: {max_depth: 3, audit_chain: false}"
	for root, unreadable := range map[string]bool{
		"delegation: {max_depth: 1, audit_chain: true}": false, "delegation: {max_depth: \"1\", audit_chain: yes}": true, "delegation: strict": true,
	} {
		diags := run(t, doc(root, unit("a", own)), validate.Options{})
		for _, code := range []diag.Code{diag.DelegationDepthExceedsRoot, diag.DelegationRelaxed} {
			i := slices.IndexFunc(diags, func(d diag.Diagnostic) bool { return d.Code == code })
			if i < 0 || strings.Contains(diags[i].Message, "cannot be read") != unreadable {
				t.Errorf("%s: %s in %v", root, code, diags)
			}
		}
	}
}

// TestDiagnosticsLimitIsTheNumberReturned: MaxDiagnostics: 1 returned three
// entries and the default returned 1002.
func TestDiagnosticsLimitIsTheNumberReturned(t *testing.T) {
	var units []string
	for i := 0; i < 1500; i++ {
		units = append(units, unit("u"+strconv.Itoa(i), "kind: robot"))
	}
	src := doc("serving: {manifest: [\"http://example.com/knowledge.yaml\"]}", units...)
	for _, tt := range []struct{ limit, want, omitted int }{
		{0, validate.DefaultMaxDiagnostics, 1501 - (validate.DefaultMaxDiagnostics - 1)},
		{1, 2, 1500}, // the smallest limit is 2: the error and the notice
		{2, 2, 1500},
		{3, 3, 1499},
		{1501, 1501, 0},
		{5000, 1501, 0},
	} {
		diags := run(t, src, validate.Options{MaxDiagnostics: tt.limit})
		if len(diags) != tt.want {
			t.Errorf("MaxDiagnostics %d: %d entries, want %d", tt.limit, len(diags), tt.want)
			continue
		}
		if !diag.Has(diag.WithSeverity(diags, diag.SeverityError), diag.ServingNotHTTPS) {
			t.Errorf("MaxDiagnostics %d: the error is not listed", tt.limit)
		}
		last := diags[len(diags)-1]
		if tt.omitted == 0 {
			if diag.Has(diags, diag.DiagnosticsTruncated) {
				t.Errorf("MaxDiagnostics %d: nothing was left out", tt.limit)
			}
		} else if want := strconv.Itoa(tt.omitted) + " more diagnostics are not listed"; last.Message != want {
			t.Errorf("MaxDiagnostics %d: notice %q, want %q", tt.limit, last.Message, want)
		}
	}
}

// TestSameManifestSameDiagnostics: several rules walked a Go map, so the
// order of their diagnostics, and under a limit the choice of which are
// kept, changed from run to run.
func TestSameManifestSameDiagnostics(t *testing.T) {
	src := doc(`
hints: {recommended_entry_point: ghost}
delegation: {require_capability_attenuation: true, require_delegation_proof: true, audit_chain: true, human_in_the_loop: {required: true}}
authority: {read: a, summarize: b, modify: c, share_externally: d, execute: e, z1: x, a1: x, m1: x, k1: x, b1: x}
serving: {manifest: ["http://a", "http://b"], mcp: ["http://c", "http://d"]}
rate_limits: {default: {requests_per_minute: 0, requests_per_day: 0}, authenticated: {requests_per_hour: 0}, premium: {requests_per_minute: 0}, tokens: {default: {tokens_per_day: 0}, premium: {tokens_per_minute: 0}}}
relationships: [{from: x, to: y, type: context}, {type: nope}]
`,
		unit("a", "hints: {token_estimate: -1, size_bytes: -1, chunk_count: -1, chunk_index: -1, total_chunks: -2}",
			"delegation: {require_capability_attenuation: false, require_delegation_proof: false, audit_chain: false, human_in_the_loop: {required: false}}",
			"authority: {read: a, summarize: b, modify: c, share_externally: d, execute: e, q: x, c: x, w: x}",
			"rate_limits: {default: {requests_per_minute: 0}, authenticated: {requests_per_minute: 0}, premium: {requests_per_minute: 0}}"),
	)
	m, _ := manifest.Parse([]byte(src), document.Limits{})
	if m == nil {
		t.Fatal("no manifest")
	}
	for _, limit := range []int{0, 7, 20} {
		first := validate.Validate(m, validate.Options{MaxDiagnostics: limit})
		if len(first) < 7 {
			t.Fatalf("the manifest should trip many rules, got %d diagnostics", len(first))
		}
		for i := 0; i < 50; i++ {
			// The manifest is parsed again each time: the order of a map
			// in the model must not matter either.
			again, _ := manifest.Parse([]byte(src), document.Limits{})
			if got := validate.Validate(again, validate.Options{MaxDiagnostics: limit}); !reflect.DeepEqual(got, first) {
				t.Fatalf("limit %d, run %d differs:\n got %v\nwant %v", limit, i, got, first)
			}
		}
	}
}

// TestEmptyIDIsNotAReferenceTarget: a task type with no id registered the
// empty id, so task_type_ref: "" resolved to it.
func TestEmptyIDIsNotAReferenceTarget(t *testing.T) {
	for name, src := range map[string]string{
		"task type without an id":    root("task_types:\n  - {intent: x}\ngrant_ceiling: {sources: [{id: s, task_type_ref: \"\"}]}"),
		"task type with an empty id": root("task_types:\n  - {id: \"\"}\ngrant_ceiling: {sources: [{id: s, task_type_ref: \"\"}]}"),
		"agent without an id":        root("agents:\n  - {name: x}\ngrant_ceiling: {sources: [{id: s, agent_ref: \"\"}]}"),
	} {
		t.Run(name, func(t *testing.T) {
			if diags := run(t, src, validate.Options{}); !diag.Has(diags, diag.GrantSourceUnknownRef) {
				t.Errorf("the empty reference must not resolve: %v", diags)
			}
		})
	}
}

// TestSemverGrammar is the grammar of Semantic Versioning 2.0.0, with the
// valid and invalid examples semver.org links to.
func TestSemverGrammar(t *testing.T) {
	valid := []string{
		"0.0.4", "1.2.3", "10.20.30", "1.1.2-prerelease+meta", "1.1.2+meta", "1.1.2+meta-valid", "1.0.0-alpha",
		"1.0.0-beta", "1.0.0-alpha.beta", "1.0.0-alpha.beta.1", "1.0.0-alpha.1", "1.0.0-alpha0.valid",
		"1.0.0-alpha.0valid", "1.0.0-alpha-a.b-c-somethinglong+build.1-aef.1-its-okay", "1.0.0-rc.1+build.1",
		"2.0.0-rc.1+build.123", "1.2.3-beta", "10.2.3-DEV-SNAPSHOT", "1.2.3-SNAPSHOT-123", "1.0.0", "2.0.0",
		"1.1.7", "2.0.0+build.1848", "2.0.1-alpha.1227", "1.0.0-alpha+beta", "1.2.3----RC-SNAPSHOT.12.9.1--.12+788",
		"1.2.3----R-S.12.9.1--.12+meta", "1.2.3----RC-SNAPSHOT.12.9.1--.12", "1.0.0+0.build.1-rc.10000aaa-kk-0.1",
		"99999999999999999999999.999999999999999999.99999999999999999", "1.0.0-0A.is.legal", "1.2.3-0", "1.2.3+001", "0.0.0",
	}
	invalid := []string{
		"1", "1.2", "1.2.3-0123", "1.2.3-0123.0123", "1.1.2+.123", "+invalid", "-invalid", "-invalid+invalid",
		"-invalid.01", "alpha", "alpha.beta", "alpha.beta.1", "alpha.1", "alpha+beta", "alpha_beta", "alpha.",
		"alpha..", "beta", "1.0.0-alpha_beta", "-alpha.", "1.0.0-alpha..", "1.0.0-alpha..1", "1.0.0-alpha...1",
		"1.0.0-alpha....1", "1.0.0-alpha.....1", "1.0.0-alpha......1", "1.0.0-alpha.......1", "01.1.1", "1.01.1",
		"1.1.01", "1.2", "1.2.3.DEV", "1.2-SNAPSHOT", "1.2.31.2.3----RC-SNAPSHOT.12.09.1--..12+788", "1.2-RC-SNAPSHOT",
		"-1.0.3-gamma+b7718", "+justmeta", "9.8.7+meta+meta", "9.8.7-whatever+meta+meta",
		// The review's inputs.
		"1.2.3-+", "1.2.3-a..b", "1.2.3+a+b", "1.2.3-01", "1.2.3- x y", "1.2.3-α",
		"", " 1.2.3", "1.2.3 ", "1.2.3-", "1.2.3+", "1.2.3.", ".1.2.3", "1..3", "v1.2.3", "1.2.3-a.", "1.2.3+a.", "1.2.3-a+",
	}
	reported := func(version string) bool {
		m := &manifest.Manifest{Version: manifest.Some(version)}
		return diag.Has(validate.Validate(m, validate.Options{}), diag.VersionNotSemver)
	}
	for _, v := range valid {
		if reported(v) {
			t.Errorf("%q is a valid version", v)
		}
	}
	for _, v := range invalid {
		if !reported(v) {
			t.Errorf("%q is not a valid version", v)
		}
	}
}

// TestOneRuleForDatesAndTimes: the rule is that of package temporal, a date
// or an RFC 3339 datetime with an offset, in every field that holds a time.
func TestOneRuleForDatesAndTimes(t *testing.T) {
	accepted := []string{"2026-06-01", "2026-06-01T12:00:00Z", "2026-06-01T14:00:00+02:00", "2026-06-01T12:00:00.123456789Z", "2024-02-29"}
	refused := []string{
		"2026-06-01T12:00:00", "2026-06-01T12:00", "2026-06-01T12:00Z", "2026-06-01t12:00:00Z", "2026-06-01 12:00:00Z",
		"2026-6-1", "20260601", "2026-02-30", "2025-02-29", " 2026-06-01", "2026-06-01T12:00:00z", "2026-06-01T12:00:00+0200",
		"2026-W23", "yesterday", "",
	}
	fields := []string{
		"temporal: {valid_from: %s}", "temporal: {valid_until: %s}", "temporal: {recorded_at: %s}",
		"discovery: {observed_at: %s}", "discovery: {verified_at: %s}",
	}
	for _, field := range fields {
		for _, value := range accepted {
			if diags := run(t, one(strings.Replace(field, "%s", strconv.Quote(value), 1)), validate.Options{Now: june.Now}); diag.Has(diags, diag.InvalidDate) {
				t.Errorf("%s with %q must be accepted: %v", field, value, diags)
			}
		}
		for _, value := range refused {
			if diags := run(t, one(strings.Replace(field, "%s", strconv.Quote(value), 1)), validate.Options{Now: june.Now}); !diag.Has(diags, diag.InvalidDate) {
				t.Errorf("%s with %q must be reported: %v", field, value, diags)
			}
		}
	}
	// A field that holds a date takes a date only.
	if diags := run(t, one(`validated: "2026-06-01T12:00:00Z"`), validate.Options{}); !diag.Has(diags, diag.InvalidDate) {
		t.Errorf("validated takes a date: %v", diags)
	}
}

// TestUnreadableWindowEndIsReportedNotIgnored: a valid_until that did not
// parse switched the window rules off without a word. It is reported, the
// message says the window is never active, and the rules that compare the
// two ends do not guess.
func TestUnreadableWindowEndIsReportedNotIgnored(t *testing.T) {
	diags := run(t, one(`temporal: {valid_from: "2026-06-01", valid_until: "2026-05-31T00:00"}`), validate.Options{Now: june.Now})
	var found *diag.Diagnostic
	for i := range diags {
		if diags[i].Code == diag.InvalidDate {
			found = &diags[i]
		}
	}
	if found == nil || found.Path != "units[0].temporal.valid_until" || !strings.Contains(found.Message, "never active") {
		t.Fatalf("diagnostics: %v", diags)
	}
	if diag.Has(diags, diag.TemporalWindowEmpty) || diag.Has(diags, diag.TemporalExpired) || diag.Has(diags, diag.TemporalExpiryNotChecked) {
		t.Errorf("a window with an end that cannot be read is not judged further: %v", diags)
	}
	// The model keeps a bound of the wrong type invalid instead of taking
	// the root's, so a consumer sees that the window cannot be read.
	m, _ := manifest.Parse([]byte(doc(`temporal: {valid_until: "2099-01-01"}`, unit("a", "temporal: {valid_until: [2020-01-01]}"))), document.Limits{})
	if w := m.EffectiveTemporal(&m.Units.Value()[0]); !w.ValidUntil.IsInvalid() {
		t.Errorf("the unit's unreadable valid_until took the root value %q", w.ValidUntil.Value())
	}
	if diags := validate.Validate(m, validate.Options{Now: june.Now}); diag.Has(diags, diag.TemporalExpired) {
		t.Errorf("diagnostics: %v", diags)
	}
}

// TestExpiryRuleThatDidNotRunIsReported: with no evaluation time the expiry
// rule was skipped silently.
func TestExpiryRuleThatDidNotRunIsReported(t *testing.T) {
	src := doc("", unit("a", `temporal: {valid_until: "2020-01-01"}`), unit("b", `temporal: {valid_until: "2020-01-01"}`))
	diags := run(t, src, validate.Options{})
	count := 0
	for _, d := range diags {
		if d.Code == diag.TemporalExpiryNotChecked {
			count++
			if d.Severity != diag.SeverityInfo {
				t.Errorf("severity = %s", d.Severity)
			}
		}
	}
	if count != 1 || diag.Has(diags, diag.TemporalExpired) {
		t.Errorf("want one notice for the manifest and no verdict, got %v", diags)
	}
	withClock := run(t, src, validate.Options{Now: june.Now})
	if diag.Has(withClock, diag.TemporalExpiryNotChecked) || !diag.Has(withClock, diag.TemporalExpired) {
		t.Errorf("with a clock the rule runs: %v", withClock)
	}
	if diags := run(t, one(), validate.Options{}); len(diags) != 0 {
		t.Errorf("a manifest with nothing to judge gets no notice: %v", diags)
	}
}

// TestHostSpellingsOfPrivateAddresses is the review's list: spellings of
// the loopback interface that the text check missed, and URLs that do not
// parse, which it passed as "not private".
func TestHostSpellingsOfPrivateAddresses(t *testing.T) {
	ref := func(url string) string { return root(manifests("  - {id: m, url: \"" + url + "\"}\n")) }
	for _, url := range []string{
		"https://127.1/k", "https://2130706433/k", "https://0x7f.0.0.1/k", "https://0177.0.0.1/k", "https://0/k",
		"https://[::10.0.0.1]/k", "https://0x7f000001/k", "https://127.0.0.1./k", "https://017700000001/k",
		"https://192.168.1/k", "https://[fe80::1%25eth0]/k", "https://[fc00::1]/k", "https://[::ffff:127.0.0.1]/k",
		"https://0.0.0.0/k", "https://255.255.255.255/k", "https://app.localhost/k", "https://0x/k",
	} {
		diags := run(t, ref(url), validate.Options{})
		if !diag.Has(diags, diag.PrivateAddress) && !diag.Has(diags, diag.ManifestRefURLInvalid) {
			t.Errorf("%s: a consumer refuses this host, and the author must be told: %v", url, diags)
		}
	}
	// A URL that cannot be parsed is invalid, never "not private".
	for _, url := range []string{"https://127.0.0.1:x/k", "https://localhost/%zz", "https://[::1/k", "https://exa mple.com/k"} {
		if diags := run(t, ref(url), validate.Options{}); !diag.Has(diag.WithSeverity(diags, diag.SeverityError), diag.ManifestRefURLInvalid) {
			t.Errorf("%s: want the error %s, got %v", url, diag.ManifestRefURLInvalid, diags)
		}
	}
	for _, url := range []string{
		"https://example.com/k", "https://example.com:8443/k?x=1#y", "https://8.8.8.8/k", "https://[2606:4700:4700::1111]/k",
		"https://1e100.net/k", "https://k8s.example.com/k", "https://example.com./k", "https://xn--bcher-kva.example/k",
		"https://0x.example.com/k", "https://123.example.com/k",
	} {
		if diags := run(t, ref(url), validate.Options{}); len(diags) != 0 {
			t.Errorf("%s: a public host must pass: %v", url, diags)
		}
	}
}

// TestStepCycleIsReportedTheSameWayEveryTime pins which step a cycle is
// reported on: the one whose dependency closes the first cycle met when the
// steps are walked in list order, depth first.
func TestStepCycleIsReportedTheSameWayEveryTime(t *testing.T) {
	tests := map[string]struct {
		steps string
		want  string
	}{
		"two steps":            {"{id: a, uses: s, depends_on: [b]}, {id: b, uses: s, depends_on: [a]}", "units[1].steps[1].depends_on"},
		"itself":               {"{id: a, uses: s, depends_on: [a]}", "units[1].steps[0].depends_on"},
		"entered from outside": {"{id: z, uses: s, depends_on: [a]}, {id: a, uses: s, depends_on: [b]}, {id: b, uses: s, depends_on: [c]}, {id: c, uses: s, depends_on: [a]}", "units[1].steps[3].depends_on"},
		"two cycles":           {"{id: a, uses: s, depends_on: [b]}, {id: b, uses: s, depends_on: [a]}, {id: c, uses: s, depends_on: [d]}, {id: d, uses: s, depends_on: [c]}", "units[1].steps[1].depends_on"},
		// SPEC.md:2010-2012: a step without depends_on depends on the step
		// before it.
		"the default closes":       {"{id: a, uses: s, depends_on: [b]}, {id: b, uses: s}", "units[1].steps[1]"},
		"two defaults":             {"{id: a, uses: s, depends_on: [c]}, {id: b, uses: s}, {id: c, uses: s}", "units[1].steps[1]"},
		"second dependency closes": {"{id: a, uses: s, depends_on: [b, c]}, {id: b, uses: s, depends_on: []}, {id: c, uses: s, depends_on: [a]}", "units[1].steps[2].depends_on"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			src := doc("", eligibleSkill, playbook("steps: ["+tt.steps+"]"))
			for i := 0; i < 20; i++ {
				var got []string
				for _, d := range run(t, src, validate.Options{}) {
					if d.Code == diag.StepDependsOnCycle {
						got = append(got, d.Path)
					}
				}
				if !reflect.DeepEqual(got, []string{tt.want}) {
					t.Fatalf("run %d: reported on %q, want %q", i, got, tt.want)
				}
			}
		})
	}
}

// TestRootSupersededByIsInheritedByItsOwnTarget records what the
// specification's merge rule gives: a root temporal block is merged field
// by field, so a root superseded_by reaches the unit it names, which then
// supersedes itself. The finding is in docs/findings-inbox/core-read.md.
func TestRootSupersededByIsInheritedByItsOwnTarget(t *testing.T) {
	diags := run(t, doc("temporal: {superseded_by: a}", unit("a"), unit("b")), validate.Options{})
	if !diag.Has(diags, diag.TemporalSupersededCycle) {
		t.Errorf("diagnostics: %v", diags)
	}
}

// TestUnknownDenyEntryOfIndexingIsReported: the field limits, so a
// misspelled permission in a deny list is read as none and the author is
// told.
func TestUnknownDenyEntryOfIndexingIsReported(t *testing.T) {
	diags := run(t, one("indexing: {allow: [read, bogus], deny: [train, trian]}"), validate.Options{})
	if len(diags) != 1 || diags[0].Code != diag.UnknownIndexingMode || diags[0].Path != "units[0].indexing.deny[1]" {
		t.Errorf("diagnostics: %v", diags)
	}
}

// TestTriggersAreReportedAsWrittenAndReadAsRecovered: the validator reports
// every entry a consumer cuts or leaves out, at its place in the list as
// written, and the model keeps that list. Only the two limits of the
// specification become errors in strict mode; an empty trigger and a
// repeated one are finding A2, which the specification does not rule on.
func TestTriggersAreReportedAsWrittenAndReadAsRecovered(t *testing.T) {
	long := strings.Repeat("x", 61)
	src := one(`triggers: [OAuth2, "", oauth2, ` + long + `, " ", OAUTH2]`)
	type report struct {
		code diag.Code
		path string
	}
	// The model keeps one position for the list, so the diagnostics of its
	// entries come in the order of their codes.
	want := []report{
		{diag.TriggerDuplicate, "units[0].triggers[2]"},
		{diag.TriggerDuplicate, "units[0].triggers[5]"},
		{diag.TriggerEmpty, "units[0].triggers[1]"},
		{diag.TriggerEmpty, "units[0].triggers[4]"},
		{diag.TriggerTooLong, "units[0].triggers[3]"},
	}
	for _, strict := range []bool{false, true} {
		var got []report
		for _, d := range run(t, src, validate.Options{Strict: strict}) {
			got = append(got, report{d.Code, d.Path})
			wantSeverity := diag.SeverityWarning
			if strict && d.Code == diag.TriggerTooLong {
				wantSeverity = diag.SeverityError
			}
			if d.Severity != wantSeverity {
				t.Errorf("strict=%v: %s is %s, want %s", strict, d.Code, d.Severity, wantSeverity)
			}
			if d.Code == diag.TriggerDuplicate && !strings.Contains(d.Message, "triggers[0]") {
				t.Errorf("the message must name the first of the two: %s", d.Message)
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("strict=%v: got %v\nwant %v", strict, got, want)
		}
	}

	m, _ := manifest.Parse([]byte(src), document.Limits{})
	u := &m.Units.Value()[0]
	if got := u.Triggers.Value(); len(got) != 6 || got[2] != "oauth2" || got[3] != long {
		t.Errorf("the triggers as written: %q", got)
	}
	if got := u.EffectiveTriggers(); !reflect.DeepEqual(got, []string{"OAuth2", long[:60]}) {
		t.Errorf("the triggers a consumer reads: %q", got)
	}
}

// TestWrittenEmptyWindowEndIsNeverActive: a manifest with valid_until: ""
// got the right warning for the field and then a wrong one, "valid_until
// is in the past", because the window rules handed the text of the two
// fields to package temporal, which read "" as an end that was not written.
// A consumer that did the same would have found the window open.
//
// Rule: an end of a validity window that was written and cannot be read,
// the empty string included, is reported once, and the window is never
// active: not for the rules of this package, and not for a consumer that
// passes the fields of the model to temporal.ParseWindow.
func TestWrittenEmptyWindowEndIsNeverActive(t *testing.T) {
	link := func(window string) string {
		return root(manifests("  - {id: m, url: \"https://example.com/k.yaml\", temporal: " + window + "}\n"))
	}
	cases := []struct {
		name string
		src  string
		path string
	}{
		{"unit valid_until", one(`temporal: {valid_until: ""}`), "units[0].temporal.valid_until"},
		{"unit valid_from, ended", one(`temporal: {valid_from: "", valid_until: "2020-01-01"}`), "units[0].temporal.valid_from"},
		{"unit valid_from, not ended", one(`temporal: {valid_from: "", valid_until: "2099-01-01"}`), "units[0].temporal.valid_from"},
		{"unit valid_until after a later valid_from", one(`temporal: {valid_from: "2099-01-01", valid_until: ""}`), "units[0].temporal.valid_until"},
		{"root valid_until", root(`temporal: {valid_until: ""}`), "temporal.valid_until"},
		{"root valid_from, unit valid_until", doc(`temporal: {valid_from: ""}`, unit("a", `temporal: {valid_until: "2020-01-01"}`)), "temporal.valid_from"},
		{"unit valid_until over a root value", doc(`temporal: {valid_until: "2099-01-01"}`, unit("a", `temporal: {valid_until: ""}`)), "units[0].temporal.valid_until"},
		{"federation link valid_until", link(`{valid_until: ""}`), "manifests[0].temporal.valid_until"},
		{"federation link valid_from, ended", link(`{valid_from: "", valid_until: "2020-01-01"}`), "manifests[0].temporal.valid_from"},
	}
	clocks := map[string]time.Time{"with a clock": june.Now, "without a clock": {}}
	for _, c := range cases {
		for clock, now := range clocks {
			t.Run(c.name+", "+clock, func(t *testing.T) {
				diags := run(t, c.src, validate.Options{Now: now})
				reported := 0
				for _, d := range diags {
					if d.Code != diag.InvalidDate {
						continue
					}
					reported++
					if d.Path != c.path || !strings.Contains(d.Message, "never active") || d.Severity != diag.SeverityWarning {
						t.Errorf("the diagnostic for the empty end: %v", d)
					}
				}
				if reported != 1 {
					t.Errorf("the empty end was reported %d times, want once: %v", reported, diags)
				}
				for _, code := range []diag.Code{diag.TemporalExpired, diag.TemporalWindowEmpty, diag.TemporalExpiryNotChecked} {
					if diag.Has(diags, code) {
						t.Errorf("a window with an end that cannot be read is not judged further, got %s: %v", code, diags)
					}
				}
			})
		}
	}

	// The whole chain for a unit: the model keeps the written field, the
	// unit does not take the root's value in its place, and the window
	// that package temporal builds from the fields is never active.
	src := doc(`temporal: {valid_from: "2020-01-01", valid_until: "2099-01-01"}`,
		unit("a", `temporal: {valid_until: ""}`),
		unit("b", `temporal: {valid_from: ""}`),
		unit("c", `temporal: {valid_until: ~}`),
		unit("d"))
	m, _ := manifest.Parse([]byte(src), document.Limits{})
	if m == nil {
		t.Fatal("the test manifest is refused")
	}
	today := temporal.Day(june.Now)
	for i, want := range []bool{false, false, true, true} {
		u := &m.Units.Value()[i]
		effective := m.EffectiveTemporal(u)
		w, err := temporal.ParseWindow(effective.ValidFrom, effective.ValidUntil)
		if got := w.ActiveOn(today); got != want || (err == nil) != want {
			t.Errorf("unit %s: active %v, error %v; want active %v", u.ID.Value(), got, err, want)
		}
		if !want {
			for _, on := range []string{"0000-01-01", "2020-01-01", "2099-01-01", "9999-12-31"} {
				day, _ := temporal.ParseBound(on)
				if w.ActiveOn(day) {
					t.Errorf("unit %s is active on %s", u.ID.Value(), on)
				}
			}
		}
	}
}

// TestExpiryRuleDoesNotJudgeOnAnUnusableClock: the expiry rule compared
// valid_until with Options.Now as it was given. A time far outside the
// calendar, such as time.Unix(math.MaxInt64, 0), wraps inside the standard
// library and compares as earlier than every date, so no window had ended
// and the rule said nothing.
//
// Rule: with an evaluation time that is zero or outside the years 0000 to
// 9999, the expiry rule does not run, and temporal_expiry_not_checked says
// so. It never reports a window as expired, or passes one, on such a time.
func TestExpiryRuleDoesNotJudgeOnAnUnusableClock(t *testing.T) {
	src := one(`temporal: {valid_until: "2020-01-01"}`)
	cases := []struct {
		name   string
		now    time.Time
		reason string
	}{
		{"zero", time.Time{}, "no evaluation time was given"},
		{"the end of time", time.Unix(math.MaxInt64, 0), "outside the years 0000 to 9999"},
		{"the start of time", time.Unix(math.MinInt64, 0), "outside the years 0000 to 9999"},
		{"the year 10000", time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC), "outside the years 0000 to 9999"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			diags := run(t, src, validate.Options{Now: c.now})
			if diag.Has(diags, diag.TemporalExpired) || len(diags) != 1 || diags[0].Code != diag.TemporalExpiryNotChecked {
				t.Fatalf("want the one notice %s, got %v", diag.TemporalExpiryNotChecked, diags)
			}
			if d := diags[0]; d.Severity != diag.SeverityInfo || !strings.Contains(d.Message, c.reason) {
				t.Errorf("the notice: %v", d)
			}
		})
	}
	// The last instant a date can name is a clock like any other.
	last := time.Date(9999, 12, 31, 23, 59, 59, 999999999, time.UTC)
	if diags := run(t, src, validate.Options{Now: last}); !diag.Has(diags, diag.TemporalExpired) || diag.Has(diags, diag.TemporalExpiryNotChecked) {
		t.Errorf("on the last instant of the year 9999 the rule runs: %v", diags)
	}
	if diags := run(t, one(`temporal: {valid_until: "9999-12-31"}`), validate.Options{Now: last}); len(diags) != 0 {
		t.Errorf("a window that ends on the day of the clock has not ended: %v", diags)
	}
}

// pathsOf returns the paths of the diagnostics with the code, in order.
func pathsOf(diags []diag.Diagnostic, code diag.Code) []string {
	var paths []string
	for _, d := range diags {
		if d.Code == code {
			paths = append(paths, d.Path)
		}
	}
	return paths
}

// TestRepeatedNameIsReportedAtItsEntry: a name that is in a list again is
// reported once for each repeat, at the entry that repeats it (finding A11).
func TestRepeatedNameIsReportedAtItsEntry(t *testing.T) {
	src := doc("",
		unit("a"),
		unit("b"),
		unitFor("c", "[agent, human, agent, agent]", "depends_on: [a, b, b, gone, a]"))
	got := pathsOf(run(t, src, validate.Options{}), diag.ListEntryDuplicate)
	want := []string{"units[2].audience[2]", "units[2].audience[3]", "units[2].depends_on[2]", "units[2].depends_on[4]"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// TestUnknownAudienceIsReportedAtItsEntry: two unknown values give two
// diagnostics with two paths.
func TestUnknownAudienceIsReportedAtItsEntry(t *testing.T) {
	got := pathsOf(run(t, doc("", unitFor("a", "[wizard, agent, researcher]")), validate.Options{}), diag.UnknownAudience)
	if want := []string{"units[0].audience[0]", "units[0].audience[2]"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// unitFor renders a valid unit with the given audience list and extra fields.
func unitFor(id, audience string, fields ...string) string {
	return strings.Replace(unit(id, fields...), "audience: [agent]", "audience: "+audience, 1)
}
