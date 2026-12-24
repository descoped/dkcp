package validate_test

import (
	"strconv"
	"strings"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/validate"
)

type ruleCase struct {
	name string
	src  string
	hit  bool
	opts validate.Options
}

type rule struct {
	code     diag.Code
	severity diag.Severity
	cases    []ruleCase
}

func hit(name, src string) ruleCase  { return ruleCase{name: name, src: src, hit: true} }
func miss(name, src string) ruleCase { return ruleCase{name: name, src: src} }

// includeBase is a composition whose one include has the prefix "base".
const includeBase = "composition: {includes: [{source: base.yaml, as: base}]}"

const (
	isError   = diag.SeverityError
	isWarning = diag.SeverityWarning
	isInfo    = diag.SeverityInfo
)

// june is the clock for the rules that need one.
var june = validate.Options{Now: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)}

const sha256Hex = "9f86d081884c7d659a2f0d0a8c9e1e0b5c2a3f4e5d6c7b8a9f0e1d2c3b4a5968"

// Units used by the playbook cases.
var (
	eligibleSkill = unit("s", "kind: skill", "load_eligible: true", "action_scope: {tools: [shell]}")
	plainSkill    = unit("s", "kind: skill")
)

func playbook(fields ...string) string {
	return unit("pb", append([]string{"kind: playbook"}, fields...)...)
}

func manifests(entries string) string { return "manifests:\n" + entries }

// manySubsetTests renders a manifest where every one of the playbooks uses
// every one of the skills. Each skill allows the same tokens and one more,
// and each playbook denies those tokens and another one, so every pair is
// compared to its last token and no step is nullified. Judging it takes
// playbooks x skills x tokens comparisons, from a file whose size grows
// with their sum.
func manySubsetTests(playbooks, skills, tokens int) string {
	var b strings.Builder
	b.WriteString(head)
	list := numberedLong("t", tokens)
	b.WriteString("x-allowed: &allowed [" + list + ",kept]\nx-denied: &denied [" + list + ",other]\nx-steps: &steps [")
	for i := 0; i < skills; i++ {
		b.WriteString("{id: s" + strconv.Itoa(i) + ", uses: sk" + strconv.Itoa(i) + "},")
	}
	b.WriteString("]\nunits:\n")
	for i := 0; i < skills; i++ {
		b.WriteString("  - {id: sk" + strconv.Itoa(i) + ", path: a.md, intent: i, scope: global, audience: [agent], kind: skill, load_eligible: true, action_scope: {tools: *allowed}}\n")
	}
	for i := 0; i < playbooks; i++ {
		b.WriteString("  - {id: pb" + strconv.Itoa(i) + ", path: a.md, intent: i, scope: global, audience: [agent], kind: playbook, steps: *steps, action_scope: {deny: {tools: *denied}}}\n")
	}
	return b.String()
}

const platform = "  - {id: platform, url: \"https://example.com/knowledge.yaml\"}\n"

var rules = []rule{
	// The root.
	{diag.ProjectMissing, isError, []ruleCase{
		hit("absent", "kcp_version: \"0.34\"\nunits:\n"+unit("a")),
		hit("empty", "kcp_version: \"0.34\"\nproject: \"\"\nunits:\n"+unit("a")),
		hit("white space", "kcp_version: \"0.34\"\nproject: \" \\t\"\nunits:\n"+unit("a")),
		hit("not text", "kcp_version: \"0.34\"\nproject: [a]\nunits:\n"+unit("a")),
		miss("present", one()),
		miss("a number is read as text", "kcp_version: \"0.34\"\nproject: 12\nunits:\n"+unit("a")),
	}},
	{diag.UnitsMissing, isError, []ruleCase{
		hit("absent", head),
		hit("not a list", head+"units: none\n"),
		miss("present", one()),
		miss("empty is another rule", head+"units: []\n"),
	}},
	{diag.UnitsEmpty, isError, []ruleCase{
		hit("empty list", head+"units: []\n"),
		miss("one unit", one()),
		miss("absent is another rule", head),
	}},
	{diag.KCPVersionMissing, isWarning, []ruleCase{
		hit("absent", "project: p\nunits:\n"+unit("a")),
		miss("present", one()),
	}},
	{diag.KCPVersionUnknown, isWarning, []ruleCase{
		hit("higher", "kcp_version: \"0.35\"\nproject: p\nunits:\n"+unit("a")),
		hit("much higher", "kcp_version: \"99.0\"\nproject: p\nunits:\n"+unit("a")),
		hit("never a spec version", "kcp_version: \"0.15\"\nproject: p\nunits:\n"+unit("a")),
		hit("not a version", "kcp_version: latest\nproject: p\nunits:\n"+unit("a")),
		miss("current", one()),
		miss("first draft", "kcp_version: \"0.1\"\nproject: p\nunits:\n"+unit("a")),
		miss("unquoted 0.10 is read as text", "kcp_version: 0.10\nproject: p\nunits:\n"+unit("a")),
	}},
	{diag.VersionNotSemver, isWarning, []ruleCase{
		hit("two parts", root(`version: "0.21"`)),
		hit("leading zero", root(`version: "1.02.0"`)),
		miss("release", root(`version: "1.2.0"`)),
		miss("pre-release", root(`version: "1.0.0-rc.1+build.5"`)),
		miss("absent", one()),
		hit("empty pre-release before a build", root(`version: "1.2.3-+"`)),
		hit("empty identifier", root(`version: "1.2.3-a..b"`)),
		hit("two builds", root(`version: "1.2.3+a+b"`)),
		hit("numeric pre-release with a leading zero", root(`version: "1.2.3-01"`)),
		hit("spaces", root(`version: "1.2.3- x y"`)),
		hit("a letter outside ASCII", root(`version: "1.2.3-α"`)),
		miss("a build identifier may have a leading zero", root(`version: "1.2.3+001"`)),
		miss("hyphens inside a pre-release", root(`version: "1.0.0-alpha-beta.0.x-y"`)),
	}},
	{diag.InvalidDate, isWarning, []ruleCase{
		hit("updated", root(`updated: "13.06.2026"`)),
		hit("validated", one(`validated: "2026-13-01"`)),
		hit("temporal", one(`temporal: {valid_from: soon}`)),
		hit("discovery", one(`discovery: {observed_at: yesterday}`)),
		miss("date", root("updated: 2026-06-13")),
		miss("datetime in temporal", one(`temporal: {valid_from: "2026-01-01T00:00:00Z", valid_until: "2026-12-31"}`)),
		hit("a datetime with no offset", one(`temporal: {valid_from: "2026-01-01T00:00:00"}`)),
		hit("a datetime with no seconds", one(`temporal: {valid_until: "2026-01-01T00:00Z"}`)),
		hit("a lower-case t", one(`discovery: {verified_at: "2026-01-01t00:00:00Z"}`)),
		hit("a datetime where a date belongs", root(`updated: "2026-06-13T00:00:00Z"`)),
		hit("federation link", root(manifests("  - {id: m, url: \"https://example.com/k.yaml\", temporal: {valid_until: \"31.12.2026\"}}\n"))),
		miss("a numeric offset and a fraction", one(`temporal: {recorded_at: "2026-01-01T00:00:00.123+02:00"}`)),
	}},

	// Units.
	{diag.UnitIDMissing, isError, []ruleCase{
		hit("absent", head+"units:\n  - {path: a.md, intent: i, scope: global, audience: [agent]}\n"),
		hit("empty", head+"units:\n  - {id: \"\", path: a.md, intent: i, scope: global, audience: [agent]}\n"),
		hit("white space", head+"units:\n  - {id: \" \", path: a.md, intent: i, scope: global, audience: [agent]}\n"),
		hit("not text", head+"units:\n  - {id: [a], path: a.md, intent: i, scope: global, audience: [agent]}\n"),
		miss("present", one()),
	}},
	{diag.UnitPathMissing, isError, []ruleCase{
		hit("absent", head+"units:\n  - {id: a, intent: i, scope: global, audience: [agent]}\n"),
		hit("empty", head+"units:\n  - {id: a, path: \"\", intent: i, scope: global, audience: [agent]}\n"),
		hit("white space", head+"units:\n  - {id: a, path: \"  \", intent: i, scope: global, audience: [agent]}\n"),
		miss("present", one()),
	}},
	{diag.UnitIntentMissing, isError, []ruleCase{
		hit("absent", head+"units:\n  - {id: a, path: a.md, scope: global, audience: [agent]}\n"),
		hit("empty", head+"units:\n  - {id: a, path: a.md, intent: \"\", scope: global, audience: [agent]}\n"),
		hit("white space", head+"units:\n  - {id: a, path: a.md, intent: \"   \", scope: global, audience: [agent]}\n"),
		hit("white space that is not ASCII", head+"units:\n  - {id: a, path: a.md, intent: \"\\u00a0\\u3000\", scope: global, audience: [agent]}\n"),
		miss("a zero-width space is not white space", head+"units:\n  - {id: a, path: a.md, intent: \"\\u200b\", scope: global, audience: [agent]}\n"),
		miss("white space around a text", head+"units:\n  - {id: a, path: a.md, intent: \" i \", scope: global, audience: [agent]}\n"),
		hit("absent on a skill", head+"units:\n  - {id: a, path: a.md, kind: skill, scope: global, audience: [agent]}\n"),
		miss("present", one()),
	}},
	{diag.UnitAudienceMissing, isError, []ruleCase{
		hit("absent", head+"units:\n  - {id: a, path: a.md, intent: i, scope: global}\n"),
		hit("text where a list is needed", head+"units:\n  - {id: a, path: a.md, intent: i, scope: global, audience: agent}\n"),
		miss("present", one()),
	}},
	{diag.UnitAudienceEmpty, isWarning, []ruleCase{
		hit("empty list", head+"units:\n  - {id: a, path: a.md, intent: i, scope: global, audience: []}\n"),
		miss("one entry", one()),
	}},
	{diag.ListEntryDuplicate, isWarning, []ruleCase{
		hit("audience", head+"units:\n  - {id: a, path: a.md, intent: i, scope: global, audience: [agent, human, agent]}\n"),
		hit("depends_on", doc("", unit("a"), unit("b", "depends_on: [a, a]"))),
		hit("an unknown id twice", one("depends_on: [gone, gone]")),
		{name: "strict does not raise it", src: doc("", unit("a"), unit("b", "depends_on: [a, a]")), hit: true, opts: validate.Options{Strict: true}},
		miss("two names", doc("", unit("a"), unit("b"), unit("c", "depends_on: [a, b]"))),
		miss("letter case", one("depends_on: [gone, Gone]")),
		miss("the same name in two units", doc("", unit("a"), unit("b", "depends_on: [a]"), unit("c", "depends_on: [a]"))),
	}},
	{diag.UnitScopeInvalid, isError, []ruleCase{
		hit("empty", head+"units:\n  - {id: a, path: a.md, intent: i, scope: \"\", audience: [agent]}\n"),
		hit("unknown", head+"units:\n  - {id: a, path: a.md, intent: i, scope: universe, audience: [agent]}\n"),
		hit("not text", head+"units:\n  - {id: a, path: a.md, intent: i, scope: [global], audience: [agent]}\n"),
		miss("module", head+"units:\n  - {id: a, path: a.md, intent: i, scope: module, audience: [agent]}\n"),
		miss("absent takes the default", head+"units:\n  - {id: a, path: a.md, intent: i, audience: [agent]}\n"),
	}},
	{diag.UnitScopeDefaulted, isInfo, []ruleCase{
		hit("absent", head+"units:\n  - {id: a, path: a.md, intent: i, audience: [agent]}\n"),
		hit("null", head+"units:\n  - {id: a, path: a.md, intent: i, scope: ~, audience: [agent]}\n"),
		miss("declared", one()),
	}},
	{diag.UnitIDPattern, isWarning, []ruleCase{
		hit("capitals and underscore", doc("", unit("My_Unit"))),
		hit("not ASCII", doc("", unit("blåbær"))),
		miss("dots and hyphens", doc("", unit("api-v2.0.beta"))),
	}},
	{diag.DuplicateUnitID, isWarning, []ruleCase{
		hit("twice", doc("", unit("a"), unit("a"))),
		miss("different", doc("", unit("a"), unit("b"))),
	}},
	{diag.AliasPattern, isWarning, []ruleCase{
		hit("capitals", one("aliases: [Bad]")),
		hit("starts with a dot", one("aliases: [.hidden]")),
		miss("underscore is allowed in an alias", one("aliases: [old_name, v1.2-x]")),
	}},
	{diag.AliasCollision, isWarning, []ruleCase{
		hit("alias equals an id", doc("", unit("a", "aliases: [b]"), unit("b"))),
		hit("alias declared twice", doc("", unit("a", "aliases: [old]"), unit("b", "aliases: [old]"))),
		miss("distinct", doc("", unit("a", "aliases: [old-a]"), unit("b", "aliases: [old-b]"))),
	}},
	{diag.TooManyAliases, isWarning, []ruleCase{
		hit("101", one("aliases: ["+numbered("x", 101)+"]")),
		miss("100", one("aliases: ["+numbered("x", 100)+"]")),
	}},
	{diag.TriggerTooLong, isWarning, []ruleCase{
		hit("61 characters", one("triggers: ["+strings.Repeat("x", 61)+"]")),
		miss("60 characters", one("triggers: ["+strings.Repeat("x", 60)+"]")),
	}},
	{diag.TooManyTriggers, isWarning, []ruleCase{
		hit("21", one("triggers: ["+numbered("t", 21)+"]")),
		miss("20", one("triggers: ["+numbered("t", 20)+"]")),
	}},
	{diag.TriggerEmpty, isWarning, []ruleCase{
		hit("the empty string", one(`triggers: [overview, "", summary]`)),
		hit("white space", one(`triggers: ["  "]`)),
		hit("a tab and a no-break space", one(`triggers: ["\t\u00A0"]`)),
		hit("white space up to the cut", one(`triggers: ["`+strings.Repeat(" ", 60)+`x"]`)),
		miss("a character", one(`triggers: ["-"]`)),
		miss("white space around a word", one(`triggers: [" a "]`)),
		miss("no triggers", one(`triggers: []`)),
		// A YAML null is a value of the wrong type for a text, not an
		// empty trigger: the entry is left out when the list is read.
		miss("a null entry", one(`triggers: [a, ~]`)),
	}},
	{diag.TriggerDuplicate, isWarning, []ruleCase{
		hit("twice", one(`triggers: [oauth2, bearer-token, oauth2]`)),
		hit("another letter case", one(`triggers: [OAuth2, bearer-token, oauth2]`)),
		hit("a long s", one(`triggers: [ſtatus, status]`)),
		hit("a final sigma", one(`triggers: [ΟΔΟΣ, οδος]`)),
		hit("composed and decomposed", one(`triggers: ["caf\u00E9", "cafe\u0301"]`)),
		hit("composed only after folding", one(`triggers: ["J\u030C", "\u01F0"]`)),
		hit("the same up to the cut", one(`triggers: [`+strings.Repeat("x", 60)+`a, `+strings.Repeat("x", 60)+`b]`)),
		miss("distinct", one(`triggers: [oauth2, oauth]`)),
		miss("another accent", one(`triggers: ["caf\u00E9", "caf\u00E8", cafe]`)),
		miss("a ligature and its letters", one(`triggers: ["\uFB01le", file]`)),
		miss("sharp s and two s", one(`triggers: [straße, strasse]`)),
		miss("a dotted capital I", one(`triggers: [İstanbul, istanbul]`)),
		miss("white space counts", one(`triggers: ["a b", "ab"]`)),
		miss("in two units", doc("", unit("a", "triggers: [x]"), unit("b", "triggers: [X]"))),
	}},
	{diag.NotForStrictWithoutNotFor, isWarning, []ruleCase{
		hit("alone", one("not_for_strict: true")),
		hit("false is still declared", one("not_for_strict: false")),
		hit("empty not_for", one("not_for_strict: true", "not_for: []")),
		miss("with not_for", one("not_for_strict: true", "not_for: [billing questions]")),
		miss("absent", one()),
	}},
	{diag.DeprecatedWithoutSuccessor, isWarning, []ruleCase{
		hit("no successor", one("deprecated: true")),
		miss("another unit supersedes it", doc("", unit("a", "deprecated: true"), unit("b", "supersedes: a"))),
		miss("a relationship supersedes it", doc("relationships:\n  - {from: b, to: a, type: supersedes}", unit("a", "deprecated: true"), unit("b"))),
		miss("not deprecated", one("deprecated: false")),
	}},
	{diag.ContentHashMalformed, isError, []ruleCase{
		hit("text", one("content_hash: "+sha256Hex)),
		hit("no value", one("content_hash: {algorithm: sha256}")),
		hit("no algorithm", one("content_hash: {value: "+sha256Hex+"}")),
		hit("not hexadecimal", one("content_hash: {algorithm: sha256, value: \"not-a-digest\"}")),
		hit("a pin that is text", root("composition: {includes: [{source: base.yaml, integrity: {manifest_hash: \"sha256:abcd\"}}]}")),
		miss("a pin written as null", root("composition: {includes: [{source: base.yaml, integrity: {manifest_hash: null}}]}")),
		hit("manifest hash", root("trust: {content_integrity: {manifest_hash: {algorithm: sha256}}}")),
		miss("well formed", one("content_hash: {algorithm: sha256, value: "+sha256Hex+"}")),
	}},
	{diag.ContentHashAlgorithm, isError, []ruleCase{
		hit("md5", one("content_hash: {algorithm: md5, value: d41d8cd98f00b204e9800998ecf8427e}")),
		hit("capitals", one("content_hash: {algorithm: SHA256, value: "+sha256Hex+"}")),
		hit("include pin", root("composition: {includes: [{source: base.yaml, integrity: {manifest_hash: {algorithm: crc32, value: abcd}}}]}")),
		miss("sha512", one("content_hash: {algorithm: sha512, value: "+strings.Repeat("ab", 64)+"}")),
	}},
	{diag.ContentHashLength, isWarning, []ruleCase{
		hit("65 digits", one("content_hash: {algorithm: sha256, value: "+sha256Hex+"0}")),
		hit("sha256 length under sha384", one("content_hash: {algorithm: sha384, value: "+sha256Hex+"}")),
		miss("64 digits", one("content_hash: {algorithm: sha256, value: "+sha256Hex+"}")),
	}},
	{diag.SummaryUnitMissing, isWarning, []ruleCase{
		hit("announced and not named", one("hints: {summary_available: true}")),
		miss("named", doc("", unit("a", "hints: {summary_available: true, summary_unit: b}"), unit("b"))),
		miss("not announced", one("hints: {summary_available: false}")),
	}},
	{diag.SummaryNotAnnounced, isWarning, []ruleCase{
		hit("the original says nothing", doc("", unit("a"), unit("b", "hints: {summary_of: a}"))),
		miss("the original announces it", doc("", unit("a", "hints: {summary_available: true, summary_unit: b}"), unit("b", "hints: {summary_of: a}"))),
	}},
	{diag.ChunkIndexOutOfRange, isWarning, []ruleCase{
		hit("4 of 3", one("hints: {chunk_index: 4, total_chunks: 3}")),
		miss("3 of 3", one("hints: {chunk_index: 3, total_chunks: 3}")),
	}},
	{diag.NegativeValue, isWarning, []ruleCase{
		hit("token estimate", one("hints: {token_estimate: -1}")),
		hit("delegation depth", root("delegation: {max_depth: -1}")),
		hit("rate limit of zero", root("rate_limits: {default: {requests_per_minute: 0}}")),
		hit("freshness", root("freshness_policy: {max_age_days: -5}")),
		miss("zero tokens", one("hints: {token_estimate: 0}")),
		miss("unlimited", root("rate_limits: {default: {requests_per_minute: unlimited, requests_per_day: 1}}")),
		miss("no delegation", root("delegation: {max_depth: 0}")),
	}},
	{diag.RequiredFieldMissing, isWarning, []ruleCase{
		hit("relationship without type", doc("relationships:\n  - {from: a, to: a}", unit("a"))),
		hit("relationship with a type of white space", doc("relationships:\n  - {from: a, to: a, type: \" \"}", unit("a"))),
		hit("oauth2 without issuer", root("auth: {methods: [{type: oauth2}]}")),
		hit("api_key without header", root("auth: {methods: [{type: api_key}]}")),
		hit("x402 without price", root("payment: {methods: [{type: x402, currency: USDC}]}")),
		hit("custom approval without docs", root("delegation: {human_in_the_loop: {approval_mechanism: custom}}")),
		hit("external dependency without unit", doc(manifests(platform), unit("a", "external_depends_on: [{manifest: platform}]"))),
		miss("complete", doc("auth: {methods: [{type: oauth2, issuer: \"https://id.example.com\"}]}\nrelationships:\n  - {from: a, to: a, type: context}", unit("a"))),
	}},
	{diag.HTTPSRequired, isWarning, []ruleCase{
		hit("publisher url", root("trust: {provenance: {publisher_url: \"http://example.com\"}}")),
		hit("issuer", root("auth: {methods: [{type: oauth2, issuer: \"http://id.example.com\"}]}")),
		hit("attestation url", root("trust: {agent_requirements: {require_attestation: true, attestation_url: \"http://a.example.com\"}}")),
		hit("include source", root("composition: {includes: [{source: \"http://example.com/k.yaml\"}]}")),
		miss("https", root("trust: {provenance: {publisher_url: \"https://example.com\"}}")),
		miss("a relative include", root("composition: {includes: [{source: ./base/knowledge.yaml}]}")),
	}},

	// Unknown values.
	{diag.UnknownKind, isWarning, []ruleCase{
		hit("unknown", one("kind: robot")),
		miss("playbook", doc("", plainSkill, playbook("steps: [{id: one, uses: s}]"))),
		miss("absent", one()),
	}},
	{diag.UnknownAudience, isWarning, []ruleCase{
		hit("unknown", head+"units:\n  - {id: a, path: a.md, intent: i, scope: global, audience: [agent, researcher]}\n"),
		miss("known", head+"units:\n  - {id: a, path: a.md, intent: i, scope: global, audience: [human, devops]}\n"),
	}},
	{diag.UnknownFormat, isWarning, []ruleCase{
		hit("unknown", one("format: clay-tablet")),
		miss("known", one("format: openapi")),
	}},
	{diag.UnknownUpdateFrequency, isWarning, []ruleCase{
		hit("unit", one("update_frequency: quarterly")),
		hit("manifest reference", root(manifests("  - {id: m, url: \"https://example.com/k.yaml\", update_frequency: sometimes}\n"))),
		miss("hourly", one("update_frequency: hourly")),
	}},
	{diag.UnknownIndexingMode, isWarning, []ruleCase{
		hit("root", root("indexing: sometimes")),
		hit("unit", one("indexing: sometimes")),
		miss("shorthand", one("indexing: no-train")),
		miss("structured", one("indexing: {allow: [read], deny: [train]}")),
	}},
	{diag.UnknownAccess, isWarning, []ruleCase{
		hit("unknown", doc("auth: {methods: [{type: api_key, header: X-Key}]}", unit("a", "access: secret"))),
		miss("public", one("access: public")),
	}},
	{diag.UnknownSensitivity, isWarning, []ruleCase{
		hit("unit", one("sensitivity: top-secret")),
		hit("visibility default", root("visibility: {default: top-secret}")),
		hit("visibility condition", root("visibility: {conditions: [{when: {environment: prod}, then: {sensitivity: top-secret}}]}")),
		miss("known", one("sensitivity: confidential")),
	}},
	{diag.UnknownHintValue, isWarning, []ruleCase{
		hit("load strategy", one("hints: {load_strategy: whenever}")),
		hit("priority", one("hints: {priority: urgent}")),
		miss("known", one("hints: {load_strategy: lazy, priority: critical, density: dense, token_estimate_method: measured}")),
	}},
	{diag.UnknownContentStructureValue, isWarning, []ruleCase{
		hit("primary", one("content_structure: {primary: hologram}")),
		hit("contains", one("content_structure: {primary: prose, contains: [table, hologram]}")),
		hit("density", one("content_structure: {density: heavy}")),
		miss("known", one("content_structure: {primary: prose, contains: [table, code], density: dense}")),
	}},
	{diag.UnknownRelationshipType, isWarning, []ruleCase{
		hit("unknown", doc("relationships:\n  - {from: a, to: a, type: admires}", unit("a"))),
		hit("external", doc(manifests(platform)+"external_relationships:\n  - {from_unit: a, to_manifest: platform, to_unit: x, type: admires}", unit("a"))),
		miss("governs", doc("relationships:\n  - {from: a, to: a, type: governs}", unit("a"))),
	}},
	{diag.UnknownAuthorityValue, isWarning, []ruleCase{
		hit("named action", root("authority: {read: sometimes}")),
		hit("custom action", one("authority: {deploy: yes-please}")),
		hit("in a visibility condition", root("visibility: {conditions: [{when: {environment: prod}, then: {authority: {modify: maybe}}}]}")),
		miss("known values", one("authority: {read: initiative, modify: requires_approval, deploy: denied}")),
	}},
	{diag.UnknownAuthorityLevel, isWarning, []ruleCase{
		hit("not in the declared scale", root("authority_level_scale: [low, high]\ntask_types:\n  - {id: t, authority_level: mid}")),
		hit("not in the default scale", one("authority_level: wizard")),
		hit("agent", root("agents:\n  - {id: bot, authority_level: wizard}")),
		miss("in the declared scale", root("authority_level_scale: [low, high]\ntask_types:\n  - {id: t, authority_level: high}")),
		miss("in the default scale", one("authority_level: prepare")),
	}},
	{diag.UnknownVerificationStatus, isWarning, []ruleCase{
		hit("unknown", one("discovery: {verification_status: guessed}")),
		miss("observed", one("discovery: {verification_status: observed}")),
	}},
	{diag.UnknownDiscoverySource, isWarning, []ruleCase{
		hit("unknown", one("discovery: {source: hearsay}")),
		miss("openapi", one("discovery: {source: openapi}")),
	}},
	{diag.UnknownStepValue, isWarning, []ruleCase{
		hit("on_failure", doc("", plainSkill, playbook("steps: [{id: one, uses: s, on_failure: panic}]"))),
		hit("escalation", doc("", plainSkill, playbook("steps: [{id: one, uses: s, escalation: [boredom]}]"))),
		miss("known", doc("", plainSkill, playbook("steps: [{id: one, uses: s, on_failure: escalate, escalation: requires_approval}]"))),
	}},
	{diag.UnknownValue, isWarning, []ruleCase{
		hit("federation relationship", root(manifests("  - {id: m, url: \"https://example.com/k.yaml\", relationship: sibling}\n"))),
		hit("payment tier", root("payment: {default_tier: gold}")),
		hit("backoff", root("rate_limits: {backoff: random}")),
		hit("on_stale", one("freshness_policy: {on_stale: panic}")),
		hit("signing method", root("trust: {content_integrity: {signing: {method: pgp}}}")),
		hit("on_failure", doc(manifests(platform), unit("a", "external_depends_on: [{manifest: platform, unit: x, on_failure: explode}]"))),
		miss("known", root(manifests("  - {id: m, url: \"https://example.com/k.yaml\", relationship: governs, version_policy: exact}\n")+"payment: {default_tier: metered}\nrate_limits: {backoff: exponential}")),
	}},

	// References between units.
	{diag.DanglingDependsOn, isWarning, []ruleCase{
		hit("unknown unit", one("depends_on: [ghost]")),
		hit("an alias is not a target", doc("", unit("a", "depends_on: [old-b]"), unit("b", "aliases: [old-b]"))),
		miss("known unit", doc("", unit("a", "depends_on: [b]"), unit("b"))),
	}},
	{diag.DependsOnCycle, isInfo, []ruleCase{
		hit("two units", doc("", unit("a", "depends_on: [b]"), unit("b", "depends_on: [a]"))),
		hit("itself", one("depends_on: [a]")),
		miss("a chain", doc("", unit("a", "depends_on: [b]"), unit("b", "depends_on: [c]"), unit("c"))),
		miss("a diamond", doc("", unit("a", "depends_on: [b, c]"), unit("b", "depends_on: [d]"), unit("c", "depends_on: [d]"), unit("d"))),
	}},
	{diag.DanglingRelationship, isWarning, []ruleCase{
		hit("unknown from", doc("relationships:\n  - {from: ghost, to: a, type: context}", unit("a"))),
		hit("unknown to", doc("relationships:\n  - {from: a, to: ghost, type: context}", unit("a"))),
		hit("local end of an external relationship", doc(manifests(platform)+"external_relationships:\n  - {from_unit: ghost, to_manifest: platform, to_unit: x, type: context}", unit("a"))),
		miss("known ends", doc("relationships:\n  - {from: a, to: b, type: enables}", unit("a"), unit("b"))),
		miss("the far end is not checked", doc(manifests(platform)+"external_relationships:\n  - {from_unit: a, to_manifest: platform, to_unit: anything, type: context}", unit("a"))),
	}},
	{diag.IncludedReferenceUnchecked, isInfo, []ruleCase{
		hit("uses under a prefix", doc(includeBase, playbook("steps: [{id: one, uses: \"base:s\"}]"))),
		hit("uses that an include without a prefix may supply", doc("composition: {includes: [{source: base.yaml}]}", playbook("steps: [{id: one, uses: s}]"))),
		hit("depends_on", doc(includeBase, unit("a", "depends_on: [\"base:b\"]"))),
		hit("summary_unit", doc(includeBase, unit("a", "hints: {summary_available: true, summary_unit: \"base:b\"}"))),
		hit("summary_of", doc(includeBase, unit("a", "hints: {summary_of: \"base:b\"}"))),
		hit("chunk_of", doc(includeBase, unit("a", "hints: {chunk_of: \"base:b\"}"))),
		hit("superseded_by", doc(includeBase, unit("a", "temporal: {superseded_by: \"base:b\"}"))),
		hit("contradicted_by", doc(includeBase, unit("a", "discovery: {contradicted_by: \"base:b\"}"))),
		hit("recommended_entry_point", root(includeBase+"\nhints: {recommended_entry_point: \"base:b\"}")),
		hit("unit_ref of a grant ceiling", root(includeBase+"\ngrant_ceiling: {sources: [{id: s, unit_ref: \"base:b\"}]}")),
		hit("unit_ref of the ceiling of a task type", root(includeBase+"\ntask_types: [{id: t, grant_ceiling: {sources: [{id: s, unit_ref: \"base:b\"}]}}]")),
		hit("local end of an external relationship", doc(includeBase+"\n"+manifests(platform)+"external_relationships:\n  - {from_unit: \"base:b\", to_manifest: platform, to_unit: x, type: context}", unit("a"))),
		miss("the far end of an external relationship", doc(includeBase+"\n"+manifests(platform)+"external_relationships:\n  - {from_unit: a, to_manifest: platform, to_unit: \"base:x\", type: context}", unit("a"))),
		hit("relationship", doc(includeBase+"\nrelationships:\n  - {from: a, to: \"base:b\", type: context}", unit("a"))),
		miss("a prefix that no include has", doc(includeBase, unit("a", "depends_on: [\"other:b\"]"))),
		miss("no prefix, and every include has one", doc(includeBase, unit("a", "depends_on: [b]"))),
		miss("no includes", one("depends_on: [\"base:b\"]")),
		miss("a unit of the manifest", doc("composition: {includes: [{source: base.yaml}]}", unit("a", "depends_on: [b]"), unit("b"))),
	}},
	{diag.DanglingReference, isWarning, []ruleCase{
		hit("a prefix that no include has", doc(includeBase, unit("a", "temporal: {superseded_by: \"other:b\"}"))),
		miss("an include without a prefix may supply it", doc("composition: {includes: [{source: base.yaml}]}", unit("a", "temporal: {superseded_by: b}"))),
		hit("summary_unit", one("hints: {summary_available: true, summary_unit: ghost}")),
		hit("summary_of", one("hints: {summary_of: ghost}")),
		hit("chunk_of", one("hints: {chunk_of: ghost}")),
		hit("superseded_by", one("temporal: {superseded_by: ghost}")),
		hit("contradicted_by", one("discovery: {contradicted_by: ghost}")),
		hit("recommended_entry_point", root("hints: {recommended_entry_point: ghost}")),
		miss("known units", doc("hints: {recommended_entry_point: a}", unit("a", "hints: {chunk_of: b}", "temporal: {superseded_by: b}", "discovery: {contradicted_by: b}"), unit("b"))),
		miss("a prefixed successor in a composed manifest", doc("composition: {includes: [{source: base.yaml, as: base}]}", unit("a", "temporal: {superseded_by: \"base:new\"}"))),
	}},

	// Temporal validity.
	{diag.TemporalSupersededCycle, isError, []ruleCase{
		hit("two units", doc("", unit("a", "temporal: {superseded_by: b}"), unit("b", "temporal: {superseded_by: a}"))),
		hit("itself", one("temporal: {superseded_by: a}")),
		hit("three units, entered from outside", doc("", unit("z", "temporal: {superseded_by: a}"), unit("a", "temporal: {superseded_by: b}"), unit("b", "temporal: {superseded_by: c}"), unit("c", "temporal: {superseded_by: a}"))),
		miss("a chain", doc("", unit("a", "temporal: {superseded_by: b}"), unit("b", "temporal: {superseded_by: c}"), unit("c"))),
	}},
	{diag.TemporalWindowEmpty, isWarning, []ruleCase{
		hit("until before from", one(`temporal: {valid_from: "2026-06-01", valid_until: "2026-05-31"}`)),
		hit("root from, unit until", doc(`temporal: {valid_from: "2026-06-01"}`, unit("a", `temporal: {valid_until: "2026-01-01"}`))),
		miss("one day", one(`temporal: {valid_from: "2026-06-01", valid_until: "2026-06-01"}`)),
	}},
	{diag.TemporalExpired, isWarning, []ruleCase{
		{name: "ended yesterday", src: one(`temporal: {valid_until: "2026-05-31"}`), hit: true, opts: june},
		{name: "inherited from the root", src: root(`temporal: {valid_until: "2026-05-31"}`), hit: true, opts: june},
		{name: "federation link", src: root(manifests("  - {id: m, url: \"https://example.com/k.yaml\", temporal: {valid_until: \"2026-05-31\"}}\n")), hit: true, opts: june},
		{name: "ends today", src: one(`temporal: {valid_until: "2026-06-01"}`), opts: june},
		{name: "has a successor", src: doc("", unit("a", `temporal: {valid_until: "2026-05-31", superseded_by: b}`), unit("b")), opts: june},
		{name: "no clock given", src: one(`temporal: {valid_until: "2020-01-01"}`)},
		{name: "an end that cannot be read is not judged", src: one(`temporal: {valid_until: "2020-01-01T00:00"}`), opts: june},
	}},
	{diag.ValidatedInFuture, isWarning, []ruleCase{
		{name: "two days ahead", src: one(`validated: "2026-06-03"`), opts: june, hit: true},
		{name: "tomorrow, today in another time zone", src: one(`validated: "2026-06-02"`), opts: june},
		{name: "no clock", src: one(`validated: "2999-01-01"`)},
		{name: "not a date", src: one(`validated: "2999-13-01"`), opts: june},
	}},
	{diag.TemporalExpiryNotChecked, isInfo, []ruleCase{
		hit("no clock given", one(`temporal: {valid_until: "2020-01-01"}`)),
		hit("federation link", root(manifests("  - {id: m, url: \"https://example.com/k.yaml\", temporal: {valid_until: \"2020-01-01\"}}\n"))),
		{name: "a clock is given", src: one(`temporal: {valid_until: "2020-01-01"}`), opts: june},
		miss("no valid_until", one(`temporal: {valid_from: "2020-01-01"}`)),
		miss("a successor is named", doc("", unit("a", `temporal: {valid_until: "2020-01-01", superseded_by: b}`), unit("b"))),
		miss("an end that cannot be read", one(`temporal: {valid_until: soon}`)),
	}},

	// Discovery.
	{diag.RumoredConfidenceCeiling, isError, []ruleCase{
		hit("0.5", one("discovery: {verification_status: rumored, confidence: 0.5}")),
		hit("no confidence declared", one("discovery: {verification_status: rumored}")),
		hit("status from the root", doc("discovery: {verification_status: rumored}", unit("a", "discovery: {confidence: 0.9}"))),
		miss("0.49", one("discovery: {verification_status: rumored, confidence: 0.49}")),
		miss("declared", one("discovery: {verification_status: declared, confidence: 0.9}")),
	}},
	{diag.ConfidenceOutsideBand, isWarning, []ruleCase{
		hit("declared too high", one("discovery: {verification_status: declared, confidence: 0.8}")),
		hit("declared too low", one("discovery: {verification_status: declared, confidence: 0.4}")),
		hit("verified too low", one("discovery: {verification_status: verified, verified_by: k, confidence: 0.79}")),
		miss("declared in band", one("discovery: {verification_status: declared, confidence: 0.5}")),
		miss("verified in band", one("discovery: {verification_status: verified, verified_by: k, confidence: 0.8}")),
		miss("observed has no band", one("discovery: {verification_status: observed, confidence: 0.1}")),
	}},
	{diag.ConfidenceOutOfRange, isWarning, []ruleCase{
		hit("above one", one("discovery: {confidence: 1.5}")),
		hit("negative", one("discovery: {confidence: -0.1}")),
		hit("task type threshold", root("task_types:\n  - {id: t, confidence_threshold: 2}")),
		miss("one", one("discovery: {confidence: 1.0}")),
	}},
	{diag.VerifiedWithoutVerifiedBy, isWarning, []ruleCase{
		hit("verified", one("discovery: {verification_status: verified}")),
		miss("names the verifier", one("discovery: {verification_status: verified, verified_by: \"ed25519:abc\"}")),
		miss("a default status is not a claim", one("discovery: {source: openapi}")),
	}},
	{diag.VerifiedAtUnexpected, isWarning, []ruleCase{
		hit("observed", one(`discovery: {verification_status: observed, verified_at: "2026-03-20T10:05:00Z"}`)),
		miss("verified", one(`discovery: {verification_status: verified, verified_by: k, verified_at: "2026-03-20T10:05:00Z"}`)),
	}},

	// Access, visibility and authority.
	{diag.AuthScopeWithoutRestricted, isWarning, []ruleCase{
		hit("authenticated", doc("auth: {methods: [{type: api_key, header: X-Key}]}", unit("a", "access: authenticated", "auth_scope: team"))),
		hit("public by default", one("auth_scope: team")),
		miss("restricted", doc("auth: {methods: [{type: api_key, header: X-Key}]}", unit("a", "access: restricted", "auth_scope: team"))),
		miss("an unknown level is read as restricted", doc("auth: {methods: [{type: api_key, header: X-Key}]}", unit("a", "access: secret", "auth_scope: team"))),
	}},
	{diag.AuthBlockMissing, isWarning, []ruleCase{
		hit("authenticated unit", one("access: authenticated")),
		hit("restricted unit", one("access: restricted")),
		hit("an unknown level is read as restricted", one("access: secret")),
		miss("auth declared", doc("auth: {methods: [{type: api_key, header: X-Key}]}", unit("a", "access: restricted"))),
		miss("all public", one("access: public")),
		miss("the unit has its own auth", one("access: restricted", "auth: {methods: [{type: api_key, header: X-Key}]}")),
		hit("another unit has its own auth", doc("", unit("a", "access: restricted", "auth: {methods: [{type: api_key, header: X-Key}]}"), unit("b", "access: restricted"))),
		miss("the unit's auth has no methods, which auth_no_recognised_method reports", one("access: restricted", "auth: {}")),
		hit("the unit's auth is null", one("access: restricted", "auth: null")),
	}},
	{diag.AuthOnlyNone, isWarning, []ruleCase{
		hit("only none on the unit", one("access: restricted", "auth: {methods: [{type: none}]}")),
		miss("only none on a public unit", one("access: public", "auth: {methods: [{type: none}]}")),
		miss("only none at the root, and the unit has its own", doc("auth: {methods: [{type: none}]}", unit("a", "access: restricted", "auth: {methods: [{type: api_key, header: X-Key}]}"))),
		hit("only none", doc("auth: {methods: [{type: none}]}", unit("a", "access: restricted"))),
		miss("none and a real method", doc("auth: {methods: [{type: api_key, header: X-Key}, {type: none}]}", unit("a", "access: restricted"))),
		miss("all public", doc("auth: {methods: [{type: none}]}", unit("a"))),
	}},
	{diag.AuthNoRecognisedMethod, isWarning, []ruleCase{
		hit("unknown type", root("auth: {methods: [{type: retina-scan}]}")),
		hit("no methods", root("auth: {}")),
		hit("no methods on a unit", one("access: restricted", "auth: {}")),
		hit("unit block", one("auth: {methods: []}")),
		miss("one known among unknown", root("auth: {methods: [{type: retina-scan}, {type: none}]}")),
	}},
	{diag.VisibilityConditionIncomplete, isWarning, []ruleCase{
		hit("no then", root("visibility: {conditions: [{when: {environment: prod}}]}")),
		hit("no when", one("visibility: {conditions: [{then: {sensitivity: internal}}]}")),
		miss("both", root("visibility: {conditions: [{when: {environment: [prod, staging]}, then: {sensitivity: internal}}]}")),
	}},
	{diag.AttestationNotRequired, isWarning, []ruleCase{
		hit("url without the requirement", root("trust: {agent_requirements: {attestation_url: \"https://a.example.com\"}}")),
		miss("required", root("trust: {agent_requirements: {require_attestation: true, attestation_url: \"https://a.example.com\"}}")),
	}},

	// Skills and playbooks.
	{diag.LoadEligibleWrongKind, isError, []ruleCase{
		hit("knowledge", one("load_eligible: true")),
		hit("false is still declared", one("kind: policy", "load_eligible: false")),
		hit("unknown kind", one("kind: robot", "load_eligible: true")),
		miss("skill", doc("", eligibleSkill)),
		miss("a value that is not a boolean is not declared", one("load_eligible: yes")),
	}},
	{diag.EligibleSkillWithoutActionScope, isError, []ruleCase{
		hit("no action_scope", one("kind: skill", "load_eligible: true")),
		miss("with action_scope", doc("", eligibleSkill)),
		miss("not eligible", doc("", plainSkill)),
	}},
	{diag.DenyEmpty, isWarning, []ruleCase{
		hit("empty mapping", one("kind: skill", "action_scope: {tools: [shell], deny: {}}")),
		hit("empty lists", one("kind: skill", "action_scope: {deny: {tools: []}}")),
		miss("one entry", one("kind: skill", "action_scope: {tools: [shell], deny: {paths: [/etc]}}")),
	}},
	{diag.DenyOverlapsAllow, isWarning, []ruleCase{
		hit("same tool", one("kind: skill", "action_scope: {tools: [shell, git], deny: {tools: [shell]}}")),
		miss("another dimension", one("kind: skill", "action_scope: {tools: [shell], deny: {capabilities: [shell]}}")),
	}},
	{diag.PlaybookDenyMalformed, isError, []ruleCase{
		hit("text", doc("", plainSkill, playbook("steps: [{id: one, uses: s}]", "action_scope: {deny: everything}"))),
		hit("a dimension that is not a list", doc("", plainSkill, playbook("steps: [{id: one, uses: s}]", "action_scope: {deny: {tools: shell}}"))),
		hit("an entry that is not text", doc("", plainSkill, playbook("steps: [{id: one, uses: s}]", "action_scope: {tools: [x], deny: {tools: [a, {b: c}]}}"))),
		hit("an empty entry", doc("", plainSkill, playbook("steps: [{id: one, uses: s}]", "action_scope: {deny: {paths: [/etc, ~]}}"))),
		miss("well formed", doc("", plainSkill, playbook("steps: [{id: one, uses: s}]", "action_scope: {deny: {tools: [shell]}}"))),
		miss("a skill has a code of its own", one("kind: skill", "action_scope: {deny: everything}")),
	}},
	{diag.DenyMalformed, isError, []ruleCase{
		hit("text", one("kind: skill", "action_scope: {deny: everything}")),
		hit("a dimension that is not a list", one("kind: skill", "action_scope: {deny: {capabilities: net}}")),
		hit("an entry that is not text", one("kind: skill", "action_scope: {tools: [x], deny: {tools: [a, {b: c}]}}")),
		miss("well formed", one("kind: skill", "action_scope: {tools: [x], deny: {tools: [a]}}")),
		miss("a playbook has the code of the specification", doc("", plainSkill, playbook("steps: [{id: one, uses: s}]", "action_scope: {deny: everything}"))),
		miss("a dropped entry in an allow list only narrows", one("kind: skill", "action_scope: {tools: [x, [y]], deny: {tools: [a]}}")),
	}},
	{diag.ListEntryMalformed, isError, []ruleCase{
		hit("units", head+"units:\n  - just-text\n"+unit("a")),
		hit("only entries that are not units", head+"units: [just-text]\n"),
		hit("grant_ceiling.sources", root("grant_ceiling: {sources: [oops]}")),
		hit("sources of a task type", root("task_types: [{id: t, grant_ceiling: {sources: [oops, {id: s, authority_level: observe}]}}]")),
		hit("mandatory_sources", root("grant_ceiling: {sources: [{id: s, authority_level: observe}], mandatory_sources: [s, [t]]}")),
		hit("steps", doc("", plainSkill, playbook("steps: [oops, {id: s, uses: s}]"))),
		hit("manifests", root("manifests: [oops]")),
		hit("charter never", one("charter: {scope: {never: [deploy, [delete]]}, authority: suggest}")),
		hit("an include", root("composition: {includes: [base.yaml]}")),
		hit("an override", root("composition: {includes: [{source: a.yaml}], overrides: [x]}")),
		hit("an exclude", root("composition: {includes: [{source: a.yaml}], excludes: [x]}")),
		miss("an empty composition block", root("composition: {includes: [], overrides: [], excludes: []}")),
		miss("every entry has the right type", doc("grant_ceiling: {sources: [{id: s, authority_level: observe}], mandatory_sources: [s]}\n"+manifests(platform),
			plainSkill, playbook("steps: [{id: one, uses: s}]"), unit("c", "charter: {scope: {never: [deploy]}, authority: suggest}"))),
		miss("a list of text elsewhere stays a warning", one("triggers: [x, [y]]", "not_for: [a, [b]]")),
	}},
	{diag.PlaybookWithoutSteps, isError, []ruleCase{
		hit("no steps", doc("", playbook())),
		hit("empty steps", doc("", playbook("steps: []"))),
		miss("one step", doc("", plainSkill, playbook("steps: [{id: one, uses: s}]"))),
		miss("not a playbook", one("kind: skill")),
	}},
	{diag.StepWithoutUsesOrAction, isError, []ruleCase{
		hit("neither", doc("", playbook("steps: [{id: one}]"))),
		miss("action", doc("", playbook("steps: [{id: one, action: \"Ask the user\"}]"))),
		miss("uses", doc("", plainSkill, playbook("steps: [{id: one, uses: s}]"))),
	}},
	{diag.DuplicateStepID, isError, []ruleCase{
		hit("twice", doc("", playbook("steps: [{id: one, action: x}, {id: one, action: y}]"))),
		miss("distinct", doc("", playbook("steps: [{id: one, action: x}, {id: two, action: y}]"))),
	}},
	{diag.StepDependsOnUnknown, isError, []ruleCase{
		hit("unknown step", doc("", playbook("steps: [{id: one, action: x, depends_on: [zero]}]"))),
		miss("known step", doc("", playbook("steps: [{id: one, action: x}, {id: two, action: y, depends_on: [one]}]"))),
	}},
	{diag.StepDependsOnCycle, isError, []ruleCase{
		hit("two steps", doc("", playbook("steps: [{id: one, action: x, depends_on: [two]}, {id: two, action: y, depends_on: [one]}]"))),
		hit("itself", doc("", playbook("steps: [{id: one, action: x, depends_on: [one]}]"))),
		hit("the default dependency on the step before", doc("", playbook("steps: [{id: one, action: x, depends_on: [two]}, {id: two, action: y}]"))),
		miss("a later step that declares it depends on none", doc("", playbook("steps: [{id: one, action: x, depends_on: [two]}, {id: two, action: y, depends_on: []}]"))),
		miss("a chain", doc("", playbook("steps: [{id: one, action: x}, {id: two, action: y, depends_on: [one]}, {id: three, action: z, depends_on: [one, two]}]"))),
	}},
	{diag.StepUsesUnknownUnit, isError, []ruleCase{
		hit("unknown unit", doc("", playbook("steps: [{id: one, uses: ghost}]"))),
		hit("no include can supply it", doc(includeBase, playbook("steps: [{id: one, uses: ghost}]"))),
		miss("an include may supply it", doc(includeBase, playbook("steps: [{id: one, uses: \"base:s\"}]"))),
		miss("known unit", doc("", plainSkill, playbook("steps: [{id: one, uses: s}]"))),
	}},
	{diag.StepUsesPlaybook, isError, []ruleCase{
		hit("another playbook", doc("", plainSkill, playbook("steps: [{id: one, uses: other}]"), unit("other", "kind: playbook", "steps: [{id: one, uses: s}]"))),
		hit("itself", doc("", playbook("steps: [{id: one, uses: pb}]"))),
		miss("a skill", doc("", plainSkill, playbook("steps: [{id: one, uses: s}]"))),
	}},
	{diag.StepUsesNeverEligible, isError, []ruleCase{
		hit("executable", doc("", unit("x", "kind: executable"), playbook("steps: [{id: one, uses: x}]"))),
		hit("service", doc("", unit("x", "kind: service"), playbook("steps: [{id: one, uses: x}]"))),
		hit("unknown kind", doc("", unit("x", "kind: robot"), playbook("steps: [{id: one, uses: x}]"))),
		miss("a skill", doc("", plainSkill, playbook("steps: [{id: one, uses: s}]"))),
	}},
	{diag.StepUsesNotSkill, isWarning, []ruleCase{
		hit("knowledge", doc("", unit("k"), playbook("steps: [{id: one, uses: k}]"))),
		hit("policy", doc("", unit("k", "kind: policy"), playbook("steps: [{id: one, uses: k}]"))),
		miss("a skill", doc("", plainSkill, playbook("steps: [{id: one, uses: s}]"))),
	}},
	{diag.StepSelfNullified, isWarning, []ruleCase{
		hit("the playbook denies the only tool", doc("", eligibleSkill, playbook("steps: [{id: one, uses: s}]", "action_scope: {deny: {tools: [shell]}}"))),
		hit("the skill denies its own tool", doc("", unit("s", "kind: skill", "action_scope: {tools: [shell], deny: {tools: [shell]}}"), playbook("steps: [{id: one, uses: s}]"))),
		miss("one tool is left", doc("", unit("s", "kind: skill", "action_scope: {tools: [shell, git]}"), playbook("steps: [{id: one, uses: s}]", "action_scope: {deny: {tools: [shell]}}"))),
		miss("one tool is left after the skill's own deny", doc("", unit("s", "kind: skill", "action_scope: {tools: [shell, git, shell], deny: {tools: [shell]}}"), playbook("steps: [{id: one, uses: s}]", "action_scope: {deny: {tools: [curl]}}"))),
		hit("the two denies together cover the tools", doc("", unit("s", "kind: skill", "action_scope: {tools: [shell, git, shell], deny: {tools: [shell]}}"), playbook("steps: [{id: one, uses: s}]", "action_scope: {deny: {tools: [git, curl]}}"))),
	}},
	{diag.LintBudgetExceeded, isInfo, []ruleCase{
		hit("many playbooks, each denying everything many skills allow", manySubsetTests(120, 120, 1000)),
		miss("a few", manySubsetTests(3, 3, 10)),
	}},
	{diag.EligiblePlaybookInlineStep, isError, []ruleCase{
		hit("inline step", doc("", eligibleSkill, playbook("load_eligible: true", "steps: [{id: one, uses: s}, {id: two, action: \"Ask\"}]"))),
		miss("only uses", doc("", eligibleSkill, playbook("load_eligible: true", "steps: [{id: one, uses: s}]"))),
		miss("the playbook is not eligible", doc("", playbook("steps: [{id: one, action: \"Ask\"}]"))),
	}},
	{diag.EligiblePlaybookIneligibleStep, isError, []ruleCase{
		hit("the skill has no grant", doc("", plainSkill, playbook("load_eligible: true", "steps: [{id: one, uses: s}]"))),
		hit("the skill says false", doc("", unit("s", "kind: skill", "load_eligible: false"), playbook("load_eligible: true", "steps: [{id: one, uses: s}]"))),
		miss("the skill is eligible", doc("", eligibleSkill, playbook("load_eligible: true", "steps: [{id: one, uses: s}]"))),
	}},
	{diag.PlaybookIneligibleStep, isWarning, []ruleCase{
		hit("neither is eligible", doc("", plainSkill, playbook("steps: [{id: one, uses: s}]"))),
		miss("the skill is eligible", doc("", eligibleSkill, playbook("steps: [{id: one, uses: s}]"))),
		miss("an eligible playbook gets the error", doc("", plainSkill, playbook("load_eligible: true", "steps: [{id: one, uses: s}]"))),
	}},
	{diag.PlaybookInlineSteps, isInfo, []ruleCase{
		hit("one inline step", doc("", playbook("steps: [{id: one, action: \"Ask\"}]"))),
		miss("only uses", doc("", eligibleSkill, playbook("steps: [{id: one, uses: s}]"))),
	}},
	{diag.PlaybookScopeUnverified, isInfo, []ruleCase{
		hit("a used skill declares no scope", doc("", plainSkill, playbook("steps: [{id: one, uses: s}]", "action_scope: {tools: [shell]}"))),
		hit("an inline step", doc("", playbook("steps: [{id: one, action: \"Ask\"}]", "action_scope: {tools: [shell]}"))),
		miss("every step is bounded", doc("", eligibleSkill, playbook("steps: [{id: one, uses: s}]", "action_scope: {tools: [shell]}"))),
		miss("the playbook declares no scope", doc("", plainSkill, playbook("steps: [{id: one, uses: s}]"))),
	}},

	// Charters.
	{diag.CharterWrongKind, isError, []ruleCase{
		hit("on a skill", one("kind: skill", "charter: {scope: {never: [prod]}, authority: suggest}")),
		miss("on knowledge", one("charter: {scope: {never: [prod]}, authority: suggest}")),
	}},
	{diag.CharterIncomplete, isError, []ruleCase{
		hit("no authority", one("charter: {scope: {never: [prod]}}")),
		hit("authority of white space", one("charter: {scope: {never: [prod]}, authority: \" \"}")),
		hit("no scope", one("charter: {authority: suggest}")),
		hit("text", one("charter: be-nice")),
		miss("complete", one("charter: {scope: {never: [prod]}, authority: suggest}")),
	}},
	{diag.CharterNeverEmpty, isError, []ruleCase{
		hit("empty", one("charter: {scope: {never: []}, authority: suggest}")),
		hit("absent", one("charter: {scope: {read: [docs]}, authority: suggest}")),
		miss("one entry", one("charter: {scope: {never: [prod]}, authority: suggest}")),
	}},
	{diag.CharterProposeNeverOverlap, isError, []ruleCase{
		hit("same entry", one("charter: {scope: {propose: [deploys], never: [deploys]}, authority: suggest}")),
		miss("distinct", one("charter: {scope: {propose: [fixes], never: [deploys]}, authority: suggest}")),
	}},
	{diag.DuplicateCharterRuleID, isError, []ruleCase{
		hit("twice", one("charter: {scope: {never: [prod]}, authority: suggest, rules: [{id: r1, text: a}, {id: r1, text: b}]}")),
		miss("distinct", one("charter: {scope: {never: [prod]}, authority: suggest, rules: [{id: r1, text: a}, {id: r2, text: b}]}")),
	}},
	{diag.CharterPersonaInText, isWarning, []ruleCase{
		hit("in a rule", one("charter: {scope: {never: [prod]}, authority: suggest, persona: Captain, rules: [{id: r1, text: \"As Captain, be brief\"}]}")),
		miss("not in a rule", one("charter: {scope: {never: [prod]}, authority: suggest, persona: Captain, rules: [{id: r1, text: \"Be brief\"}]}")),
	}},

	// Authority levels and grants.
	{diag.DuplicateTaskTypeID, isError, []ruleCase{
		hit("twice", root("task_types:\n  - {id: t}\n  - {id: t}")),
		miss("distinct", root("task_types:\n  - {id: t}\n  - {id: u}")),
		miss("the same id as an agent", root("task_types:\n  - {id: t}\nagents:\n  - {id: t}")),
	}},
	{diag.DuplicateAgentID, isError, []ruleCase{
		hit("twice", root("agents:\n  - {id: bot}\n  - {id: bot}")),
		miss("distinct", root("agents:\n  - {id: bot}\n  - {id: other}")),
	}},
	{diag.AuthorityCeilingUndeclared, isWarning, []ruleCase{
		hit("scale declared, no ceiling", root("authority_level_scale: [observe, commit]\ntask_types:\n  - {id: t}")),
		miss("authority_level", root("authority_level_scale: [observe, commit]\ntask_types:\n  - {id: t, authority_level: observe}")),
		miss("grant_ceiling", root("authority_level_scale: [observe, commit]\ntask_types:\n  - {id: t, grant_ceiling: {sources: [{id: s, authority_level: observe}]}}")),
		miss("no scale declared", root("task_types:\n  - {id: t}")),
	}},
	{diag.GrantCeilingMandatorySourceMissing, isError, []ruleCase{
		hit("not among the sources", root("grant_ceiling: {sources: [{id: s1, authority_level: suggest}], mandatory_sources: [s1, s2]}")),
		hit("no sources at all", root("grant_ceiling: {mandatory_sources: [s1]}")),
		hit("a task type leaves it out", root("grant_ceiling: {sources: [{id: org, authority_level: suggest}], mandatory_sources: [org]}\ntask_types:\n  - {id: t, grant_ceiling: {sources: [{id: own, authority_level: observe}]}}")),
		miss("all present", root("grant_ceiling: {sources: [{id: s1, authority_level: suggest}], mandatory_sources: [s1]}")),
		miss("a task type cites it", root("grant_ceiling: {sources: [{id: org, authority_level: suggest}], mandatory_sources: [org]}\ntask_types:\n  - {id: t, grant_ceiling: {sources: [{id: org, authority_level: suggest}, {id: own, authority_level: observe}]}}")),
	}},
	{diag.GrantSourceNotExactlyOne, isError, []ruleCase{
		hit("two", root("grant_ceiling: {sources: [{id: s1, authority_level: suggest, unit_ref: a}]}")),
		hit("none", root("grant_ceiling: {sources: [{id: s1}]}")),
		miss("one", root("grant_ceiling: {sources: [{id: s1, unit_ref: a}]}")),
	}},
	{diag.GrantSourceUnknownRef, isError, []ruleCase{
		hit("unit", root("grant_ceiling: {sources: [{id: s1, unit_ref: ghost}]}")),
		hit("task type", root("grant_ceiling: {sources: [{id: s1, task_type_ref: ghost}]}")),
		hit("agent", root("agents:\n  - {id: bot}\ngrant_ceiling: {sources: [{id: s1, agent_ref: a}]}")),
		hit("in the block of a task type", root("task_types:\n  - {id: t, grant_ceiling: {sources: [{id: s1, unit_ref: ghost}]}}")),
		miss("known", root("task_types:\n  - {id: t}\nagents:\n  - {id: bot}\ngrant_ceiling: {sources: [{id: s1, unit_ref: a}, {id: s2, task_type_ref: t}, {id: s3, agent_ref: bot}]}")),
	}},
	{diag.GrantCeilingCycle, isError, []ruleCase{
		hit("two task types", root("task_types:\n  - {id: t1, grant_ceiling: {sources: [{id: s, task_type_ref: t2}]}}\n  - {id: t2, grant_ceiling: {sources: [{id: s, task_type_ref: t1}]}}")),
		hit("itself", root("task_types:\n  - {id: t1, grant_ceiling: {sources: [{id: s, task_type_ref: t1}]}}")),
		hit("three task types", root("task_types:\n  - {id: t1, grant_ceiling: {sources: [{id: s, task_type_ref: t2}]}}\n  - {id: t2, grant_ceiling: {sources: [{id: s, task_type_ref: t3}]}}\n  - {id: t3, grant_ceiling: {sources: [{id: s, task_type_ref: t1}]}}")),
		miss("the root block is not an entity a source can refer to", root("task_types:\n  - {id: t1, grant_ceiling: {sources: [{id: s, authority_level: observe}]}}\ngrant_ceiling: {sources: [{id: s, task_type_ref: t1}]}")),
		miss("a chain", root("task_types:\n  - {id: t1, grant_ceiling: {sources: [{id: s, task_type_ref: t2}]}}\n  - {id: t2}")),
		miss("the same id in two id spaces", root("task_types:\n  - {id: x, grant_ceiling: {sources: [{id: s, agent_ref: x}]}}\nagents:\n  - {id: x}")),
	}},

	// Delegation and compliance.
	{diag.DelegationDepthExceedsRoot, isError, []ruleCase{
		hit("5 over 2", doc("delegation: {max_depth: 2}", unit("a", "delegation: {max_depth: 5}"))),
		hit("the root depth is quoted", doc("delegation: {max_depth: \"1\"}", unit("a", "delegation: {max_depth: 9}"))),
		hit("the root depth is a fraction", doc("delegation: {max_depth: 1.5}", unit("a", "delegation: {max_depth: 1}"))),
		hit("the root block is text", doc("delegation: none", unit("a", "delegation: {max_depth: 1}"))),
		hit("the root block is a list", doc("delegation: [{max_depth: 3}]", unit("a", "delegation: {max_depth: 1}"))),
		miss("0 under a root depth that cannot be read", doc("delegation: {max_depth: many}", unit("a", "delegation: {max_depth: 0}"))),
		miss("no depth under a root depth that cannot be read", doc("delegation: {max_depth: many}", unit("a", "delegation: {audit_chain: true}"))),
		miss("the root block is null", doc("delegation: null", unit("a", "delegation: {max_depth: 9}"))),
		miss("only another root field cannot be read", doc("delegation: {audit_chain: perhaps}", unit("a", "delegation: {max_depth: 9}"))),
		miss("equal", doc("delegation: {max_depth: 2}", unit("a", "delegation: {max_depth: 2}"))),
		miss("the root sets none", one("delegation: {max_depth: 5}")),
	}},
	{diag.DelegationRelaxed, isWarning, []ruleCase{
		hit("audit chain switched off", doc("delegation: {audit_chain: true}", unit("a", "delegation: {audit_chain: false}"))),
		hit("human in the loop switched off", doc("delegation: {human_in_the_loop: {required: true}}", unit("a", "delegation: {human_in_the_loop: {required: false}}"))),
		hit("the root flag cannot be read", doc("delegation: {human_in_the_loop: {required: yes}}", unit("a", "delegation: {human_in_the_loop: {required: false}}"))),
		hit("the root human_in_the_loop is text", doc("delegation: {human_in_the_loop: always}", unit("a", "delegation: {human_in_the_loop: {required: false}}"))),
		hit("the root block is text", doc("delegation: strict", unit("a", "delegation: {require_capability_attenuation: false}"))),
		hit("the root proof cannot be read", doc("delegation: {require_delegation_proof: on}", unit("a", "delegation: {require_delegation_proof: false}"))),
		miss("only another root field cannot be read", doc("delegation: {max_depth: many}", unit("a", "delegation: {audit_chain: false}"))),
		miss("tightened", doc("delegation: {audit_chain: false}", unit("a", "delegation: {audit_chain: true}"))),
		miss("left out", doc("delegation: {audit_chain: true}", unit("a", "delegation: {max_depth: 1}"))),
	}},
	{diag.ApprovalMechanismInvalid, isError, []ruleCase{
		hit("root", root("delegation: {human_in_the_loop: {required: true, approval_mechanism: sometimes}}")),
		hit("unit", one("delegation: {human_in_the_loop: {approval_mechanism: sometimes}}")),
		miss("uma", root("delegation: {human_in_the_loop: {required: true, approval_mechanism: uma}}")),
	}},
	{diag.ComplianceSensitivityInvalid, isError, []ruleCase{
		hit("unit", one("compliance: {sensitivity: top-secret}")),
		hit("root", root("compliance: {sensitivity: top-secret}")),
		miss("known", one("compliance: {sensitivity: restricted, regulations: [GDPR, MADE-UP]}")),
	}},

	// Federation, composition and serving.
	{diag.ManifestRefIDInvalid, isError, []ruleCase{
		hit("capitals", root(manifests("  - {id: Platform_Team, url: \"https://example.com/k.yaml\"}\n"))),
		hit("absent", root(manifests("  - {url: \"https://example.com/k.yaml\"}\n"))),
		miss("well formed", root(manifests(platform))),
	}},
	{diag.ManifestRefIDDuplicate, isError, []ruleCase{
		hit("twice", root(manifests(platform+platform))),
		miss("distinct", root(manifests(platform+"  - {id: security, url: \"https://example.com/s.yaml\"}\n"))),
	}},
	{diag.ManifestRefURLInvalid, isError, []ruleCase{
		hit("http", root(manifests("  - {id: m, url: \"http://example.com/k.yaml\"}\n"))),
		hit("a path", root(manifests("  - {id: m, url: /security/knowledge.yaml}\n"))),
		hit("absent", root(manifests("  - {id: m}\n"))),
		miss("https", root(manifests(platform))),
		hit("a port that is not a number", root(manifests("  - {id: m, url: \"https://127.0.0.1:x/k\"}\n"))),
		hit("a broken escape", root(manifests("  - {id: m, url: \"https://localhost/%zz\"}\n"))),
		hit("no host", root(manifests("  - {id: m, url: \"https:///k.yaml\"}\n"))),
		hit("a percent-encoded host name", root(manifests("  - {id: m, url: \"https://%6c%6f%63%61%6c%68%6f%73%74/k\"}\n"))),
	}},
	{diag.ManifestRefSupersededCycle, isError, []ruleCase{
		hit("two references", root(manifests("  - {id: m1, url: \"https://example.com/1.yaml\", temporal: {superseded_by: m2}}\n  - {id: m2, url: \"https://example.com/2.yaml\", temporal: {superseded_by: m1}}\n"))),
		miss("a chain", root(manifests("  - {id: m1, url: \"https://example.com/1.yaml\", temporal: {superseded_by: m2}}\n  - {id: m2, url: \"https://example.com/2.yaml\"}\n"))),
	}},
	{diag.UnknownManifestRef, isWarning, []ruleCase{
		hit("external dependency", doc(manifests(platform), unit("a", "external_depends_on: [{manifest: ghost, unit: x}]"))),
		hit("external relationship", doc("external_relationships:\n  - {from_unit: a, to_manifest: ghost, to_unit: x, type: context}", unit("a"))),
		hit("superseded_by", root(manifests("  - {id: m, url: \"https://example.com/k.yaml\", temporal: {superseded_by: ghost}}\n"))),
		miss("declared", doc(manifests(platform), unit("a", "external_depends_on: [{manifest: platform, unit: x}]"))),
	}},
	{diag.PrivateAddress, isWarning, []ruleCase{
		hit("loopback", root(manifests("  - {id: m, url: \"https://127.0.0.1/k.yaml\"}\n"))),
		hit("localhost", root(manifests("  - {id: m, url: \"https://localhost:8443/k.yaml\"}\n"))),
		hit("private range", root(manifests("  - {id: m, url: \"https://10.1.2.3/k.yaml\"}\n"))),
		hit("link-local metadata address", root(manifests("  - {id: m, url: \"https://169.254.169.254/k.yaml\"}\n"))),
		hit("IPv6 loopback", root(manifests("  - {id: m, url: \"https://[::1]/k.yaml\"}\n"))),
		hit("IPv4 mapped in IPv6", root(manifests("  - {id: m, url: \"https://[::ffff:10.0.0.1]/k.yaml\"}\n"))),
		miss("public name", root(manifests(platform))),
		miss("public address", root(manifests("  - {id: m, url: \"https://93.184.216.34/k.yaml\"}\n"))),
		hit("loopback in two parts", root(manifests("  - {id: m, url: \"https://127.1/k\"}\n"))),
		hit("loopback as one number", root(manifests("  - {id: m, url: \"https://2130706433/k\"}\n"))),
		hit("loopback in hexadecimal", root(manifests("  - {id: m, url: \"https://0x7f.0.0.1/k\"}\n"))),
		hit("loopback in octal", root(manifests("  - {id: m, url: \"https://0177.0.0.1/k\"}\n"))),
		hit("zero", root(manifests("  - {id: m, url: \"https://0/k\"}\n"))),
		hit("IPv4-compatible IPv6", root(manifests("  - {id: m, url: \"https://[::10.0.0.1]/k\"}\n"))),
		hit("carrier-grade NAT", root(manifests("  - {id: m, url: \"https://100.64.0.1/k\"}\n"))),
		hit("a trailing dot and a port", root(manifests("  - {id: m, url: \"https://LocalHost.:8443/k\"}\n"))),
		hit("behind user information", root(manifests("  - {id: m, url: \"https://example.com@127.0.0.1/k\"}\n"))),
		hit("an include source", root("composition: {includes: [{source: \"https://10.0.0.1/base.yaml\"}]}")),
		hit("an include source that cannot be parsed", root("composition: {includes: [{source: \"https://127.0.0.1:x/base.yaml\"}]}")),
		miss("a name with digits", root(manifests("  - {id: m, url: \"https://k8s.example.com/k\"}\n"))),
		miss("an include source with a public name", root("composition: {includes: [{source: \"https://example.com/base.yaml\"}]}")),
		miss("an include source that is a path", root("composition: {includes: [{source: base/knowledge.yaml}]}")),
	}},
	{diag.ContextEmpty, isWarning, []ruleCase{
		hit("empty", root(manifests("  - {id: m, url: \"https://example.com/k.yaml\", context: []}\n"))),
		miss("one label", root(manifests("  - {id: m, url: \"https://example.com/k.yaml\", context: [prod]}\n"))),
		miss("absent", root(manifests(platform))),
	}},
	{diag.AgentIdentityIncomplete, isWarning, []ruleCase{
		hit("required without a hint", root(manifests("  - {id: m, url: \"https://example.com/k.yaml\", agent_identity: {required: true}}\n"))),
		hit("issuer hint for an api key", root(manifests("  - {id: m, url: \"https://example.com/k.yaml\", agent_identity: {credential_hint: api_key, issuer_hint: \"https://id\"}}\n"))),
		miss("oauth2 with an issuer", root(manifests("  - {id: m, url: \"https://example.com/k.yaml\", agent_identity: {required: true, credential_hint: oauth2, issuer_hint: \"https://id\"}}\n"))),
	}},
	{diag.ExternalRelationshipLocal, isWarning, []ruleCase{
		hit("no manifest named", doc("external_relationships:\n  - {from_unit: a, to_unit: a, type: context}", unit("a"))),
		miss("to_manifest", doc(manifests(platform)+"external_relationships:\n  - {from_unit: a, to_manifest: platform, to_unit: x, type: context}", unit("a"))),
	}},
	{diag.DuplicateIncludePrefix, isWarning, []ruleCase{
		hit("twice", root("composition: {includes: [{source: a.yaml, as: base}, {source: b.yaml, as: base}]}")),
		miss("distinct", root("composition: {includes: [{source: a.yaml, as: base}, {source: b.yaml, as: other}]}")),
		miss("no prefix", root("composition: {includes: [{source: a.yaml}, {source: b.yaml}]}")),
	}},
	{diag.CompositionTargetUnknown, isWarning, []ruleCase{
		hit("override with no includes", root("composition: {overrides: [{id: ghost, intent: x}]}")),
		hit("exclude with an undeclared prefix", root("composition: {includes: [{source: a.yaml, as: base}], excludes: [{id: \"other:x\"}]}")),
		miss("a declared prefix", root("composition: {includes: [{source: a.yaml, as: base}], overrides: [{id: \"base:x\", intent: y}], excludes: [{id: \"base:z\"}]}")),
		miss("an include without a prefix may supply it", root("composition: {includes: [{source: a.yaml}], excludes: [{id: x}]}")),
	}},
	{diag.ServingNotHTTPS, isError, []ruleCase{
		hit("http manifest", root("serving: {manifest: [\"http://example.com/knowledge.yaml\"]}")),
		hit("http mcp", root("serving: {mcp: [\"https://example.com/mcp\", \"http://example.com/mcp\"]}")),
		hit("not a URL", root("serving: {manifest: [example.com/knowledge.yaml]}")),
		hit("entries that are not text", root("serving: {manifest: [[\"http://x\"], {a: b}]}")),
		hit("one entry that is not text beside a good one", root("serving: {mcp: [\"https://example.com/mcp\", [x]]}")),
		miss("https", root("serving: {manifest: [\"https://example.com/knowledge.yaml\"], mcp: [\"https://example.com/mcp\"]}")),
		miss("an empty list asserts that nothing is served", root("serving: {manifest: [], mcp: []}")),
	}},
}

// numbered renders n comma-separated names: x0, x1, ...
func numbered(prefix string, n int) string {
	names := make([]string, n)
	for i := range names {
		names[i] = prefix + string(rune('a'+i/26)) + string(rune('a'+i%26))
	}
	return strings.Join(names, ", ")
}
