package cli

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/descoped/dkcp/governance"
)

// authorityManifest has a unit that is not governed, a skill bound by two
// tied sources, and a playbook bound by its own level.
const authorityManifest = `kcp_version: "0.34"
project: handbook
version: 1.0.0
authority_level_scale: [observe, explain, suggest, prepare, commit]
authority: {read: initiative, modify: initiative, execute: requires_approval}
task_types:
  - id: change
    authority_level: prepare
grant_ceiling:
  mandatory_sources: [org]
  sources:
    - {id: org, authority_level: prepare}
    - {id: task, task_type_ref: change}
units:
  - id: guide
    path: guide.md
    intent: "How do I deploy?"
    scope: global
    audience: [agent]
  - id: deploy
    path: deploy.md
    intent: "Deploy the site"
    kind: skill
    load_eligible: true
    scope: global
    audience: [agent]
    authority_level: commit
    action_scope:
      tools: [git, "a, b"]
      paths: ["docs/**"]
      spend: {max_spend: 20.5, currency: EUR, allowed_vendors: [acme]}
      deny:
        paths: ["docs/secrets/**"]
  - id: release
    path: release.md
    intent: "Release"
    kind: playbook
    load_eligible: true
    scope: global
    audience: [agent]
    authority_level: suggest
    authority: {summarize: denied}
    action_scope: {deny: {tools: [sh]}}
    steps:
      - {id: build, uses: deploy, authority_level: suggest, success_condition: built}
`

// damagedAuthority is authorityManifest with one value of the wrong type in
// each of three places: the grant and the level of the skill, and its deny.
func damagedAuthority() string {
	return strings.NewReplacer(
		`paths: ["docs/secrets/**"]`, `paths: docs/secrets`,
		"    kind: skill\n    load_eligible: true", "    kind: skill\n    load_eligible: yes",
		"authority_level: commit", "authority_level: [commit]",
	).Replace(authorityManifest)
}

// Rule: the report says for each governed unit what its level is and why,
// what each action is capped to and what is prohibited, and in every form
// that dkcp enacts nothing.
func TestAuthorityReport(t *testing.T) {
	project(t)
	writeFile(t, "knowledge.yaml", authorityManifest)
	writeFile(t, "damaged.yaml", damagedAuthority())
	type output struct{ name, out, errOut string }
	var outputs []output
	for _, tc := range []struct {
		name string
		args []string
		exit int
	}{
		{"report.txt", []string{"authority"}, ExitOK},
		{"report.json", []string{"authority", "--json"}, ExitOK},
		{"unit.txt", []string{"authority", "--unit", "guide"}, ExitOK},
		{"damaged.txt", []string{"authority", "damaged.yaml"}, ExitFindings},
		{"damaged.json", []string{"authority", "--json", "damaged.yaml"}, ExitFindings},
	} {
		code, out, errOut := run(t, tc.args...)
		if code != tc.exit {
			t.Errorf("%s: exit %d, want %d; stderr %q", tc.name, code, tc.exit, errOut)
		}
		if !strings.Contains(out, enactsNothing) {
			t.Errorf("%s does not say that nothing is enacted", tc.name)
		}
		if strings.HasSuffix(tc.name, ".json") {
			var doc any
			if err := json.Unmarshal([]byte(out), &doc); err != nil || errOut != "" {
				t.Errorf("%s: %v, stderr %q", tc.name, err, errOut)
			}
			for _, list := range []string{"scale", "units", "findings", "diagnostics", "binding", "reasons", "refusals", "permissions", "tools", "paths", "capabilities", "unreadable", "allowed_vendors"} {
				if strings.Contains(out, `"`+list+`": null`) {
					t.Errorf("%s: the list %s is null", tc.name, list)
				}
			}
		}
		outputs = append(outputs, output{tc.name, out, errOut})
	}
	t.Chdir(packageDir)
	for _, o := range outputs {
		checkGolden(t, "authority/"+o.name, o.out)
		if o.name == "damaged.txt" {
			checkGolden(t, "authority/damaged.stderr.txt", o.errOut)
		}
	}
	if _, help, _ := run(t, "help", "authority"); !strings.Contains(help, "the agent runtime must enforce the permissions") {
		t.Error("the help does not say that the runtime enforces the permissions")
	}
}

// reportOf runs authority --json and decodes the document.
func reportOf(t *testing.T, args ...string) (authorityReport, int) {
	t.Helper()
	code, out, errOut := run(t, append([]string{"authority", "--json"}, args...)...)
	var doc authorityReport
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("%v\n%s%s", err, out, errOut)
	}
	return doc, code
}

// Rule: exit code 1 means that an error took authority away. A manifest that
// grants little, or nothing, is no error.
func TestAuthorityVerdict(t *testing.T) {
	project(t)
	const scale = "authority_level_scale: [observe, explain, suggest, prepare, commit]\n"
	for _, tc := range []struct {
		name, root string
		unit       []string
		exit       int
		status     string
	}{
		{"nothing about authority", "", nil, ExitOK, ""},
		{"no ceiling", "", []string{"kind: skill"}, ExitOK, "unconstrained"},
		{"the lowest level", scale, []string{"authority_level: observe"}, ExitOK, "level"},
		{"every action denied", "authority: {read: denied, summarize: denied}\n", []string{"kind: skill"}, ExitOK, "unconstrained"},
		{"a level that is not on the scale", scale, []string{"authority_level: boss"}, ExitFindings, "none"},
		{"a level without a scale", "", []string{"authority_level: observe"}, ExitFindings, "none"},
		{"a grant_ceiling that is a word", scale + "grant_ceiling: observe\n", []string{"kind: skill"}, ExitFindings, "none"},
		{"a permission outside the vocabulary", "", []string{"authority: {read: often}"}, ExitFindings, "unconstrained"},
		{"a load_eligible that is a word", "", []string{"kind: skill", "load_eligible: yes"}, ExitFindings, "unconstrained"},
		{"a confidence_threshold that is a word", scale + "task_types: [{id: a, authority_level: observe, confidence_threshold: high}]\n", []string{"kind: skill"}, ExitFindings, "unconstrained"},
		{"an error that is not about authority", "", []string{"kind: skill", "content_hash: {algorithm: md5, value: x}"}, ExitFindings, "unconstrained"},
	} {
		writeFile(t, "knowledge.yaml", strings.Replace(projectManifest(tc.unit...), "units:\n", tc.root+"units:\n", 1))
		doc, code := reportOf(t)
		if code != tc.exit || (doc.Verdict == verdictOK) != (code == ExitOK) {
			t.Errorf("%s: exit %d, verdict %s, want exit %d; findings %+v, units %+v, diagnostics %+v", tc.name, code, doc.Verdict, tc.exit, doc.Findings, doc.Units, doc.Diagnostics)
		}
		status := ""
		if len(doc.Units) == 1 {
			status = doc.Units[0].Status
		}
		if status != tc.status {
			t.Errorf("%s: status %q, want %q", tc.name, status, tc.status)
		}
		// The text output has the same exit code.
		if text, _, _ := run(t, "authority"); text != code {
			t.Errorf("%s: exit %d as text and %d with --json", tc.name, text, code)
		}
	}
}

// Rule: the report is on the composed manifest. An included unit is there
// with the manifest that declares it, the root's ceiling holds for it, and
// its grant does not count, neither for itself nor for a step that uses it.
func TestAuthorityComposition(t *testing.T) {
	project(t)
	const included = `kcp_version: "0.34"
project: other
version: 1.0.0
units:
  - id: ship
    path: SHIP.md
    intent: How to ship
    scope: global
    audience: [agent]
    kind: skill
    load_eligible: true
    action_scope:
      tools: [git]
`
	const user = `  - id: use-ship
    path: USE.md
    intent: Ship by the shared skill
    scope: global
    audience: [agent]
    kind: playbook
    load_eligible: true
    action_scope:
      tools: [git]
    steps:
      - id: one
        uses: lib:ship
`
	const block = "composition:\n  includes:\n    - source: other.yaml\n      as: lib\n"
	writeFile(t, "other.yaml", included)
	writeFile(t, "knowledge.yaml", authorityManifest+user+block)
	doc, code := reportOf(t)
	units := map[string]authorityUnit{}
	for _, u := range doc.Units {
		units[u.ID] = u
	}
	ship, use := units["lib:ship"], units["use-ship"]
	if code != ExitOK || len(doc.Units) != 4 {
		t.Fatalf("exit %d, %d units: %+v", code, len(doc.Units), doc.Units)
	}
	if ship.IncludedFrom != "other.yaml" || ship.Eligible == nil || *ship.Eligible || !slices.Contains(ship.Refusals, "unit_include_grant") {
		t.Errorf("the included skill: %+v", ship)
	}
	if use.IncludedFrom != "" || use.Eligible == nil || *use.Eligible || !slices.Contains(use.Refusals, governance.CodeStepTargetComposed) {
		t.Errorf("the playbook that uses it: %+v", use)
	}
	if ship.Status != units["deploy"].Status {
		t.Errorf("the ceiling of the root gives %q to the included unit and %q to its own", ship.Status, units["deploy"].Status)
	}
	if _, out, _ := run(t, "authority", "--unit", "lib:ship"); !strings.Contains(out, "included from:") || !strings.Contains(out, "not granted [unit_include_grant]") {
		t.Errorf("as text: %s", out)
	}

	// No composition, no report. Whether that is a "no" depends on the cause.
	for _, tc := range []struct {
		name, block string
		exit        int
		code        string
	}{
		{"an include that is not there", "composition:\n  includes:\n    - source: gone.yaml\n", ExitUsage, "composition_source_not_found"},
		{"a hash that does not match", "composition:\n  includes:\n    - source: other.yaml\n      integrity: {manifest_hash: {algorithm: sha256, value: \"" + strings.Repeat("0", 64) + "\"}}\n", ExitFindings, "composition_integrity_failed"},
	} {
		writeFile(t, "knowledge.yaml", authorityManifest+tc.block)
		if code, out, errOut := run(t, "authority"); code != tc.exit || out != "" || !strings.HasSuffix(errOut, "["+tc.code+"]\n") {
			t.Errorf("%s: exit %d, %q, %q", tc.name, code, out, errOut)
		}
	}
}

// Rule: the report grows with the manifest. What the manifest writes once, a
// source of the root grant_ceiling, its id, a level or the id of a mandatory
// source, is not written again in full for every unit or finding.
func TestAuthorityReportGrowsWithTheManifest(t *testing.T) {
	project(t)
	const units = 300
	long := strings.Repeat("x", 20_000)
	list := func(n int, format string) string {
		var b strings.Builder
		for i := range n {
			b.WriteString(strings.ReplaceAll(format, "#", strconv.Itoa(i)))
		}
		return b.String()
	}
	head := func(scale string) string {
		return "kcp_version: \"0.34\"\nproject: p\nversion: 1.0.0\nauthority_level_scale: [" + scale + "]\n"
	}
	skills := "units:\n" + list(units, "- {id: u#, kind: skill}\n")
	for _, tc := range []struct {
		name, text string
	}{
		{"one source", head("observe, commit") + "grant_ceiling: {sources: [{id: s, authority_level: observe}]}\n" + skills},
		{"the most sources", head("observe, commit") + "grant_ceiling:\n  sources:\n" + list(governance.MaxSources, "  - {id: s#, authority_level: observe}\n") + skills},
		{"the most sources, all in error", head("observe, commit") + "grant_ceiling:\n  sources:\n" + list(governance.MaxSources, "  - {id: s#, authority_level: no}\n") + skills},
		{"a long source id", head("observe, commit") + "grant_ceiling: {sources: [{id: " + long + ", authority_level: observe}]}\n" + skills},
		{"a long level", head("observe, "+long) + "grant_ceiling: {sources: [{id: s, authority_level: " + long + "}]}\n" + skills},
		{"a long mandatory source that every task type lacks", head("observe, commit") + "grant_ceiling: {mandatory_sources: [" + long + "], sources: [{id: " + long + ", authority_level: observe}]}\n" +
			"task_types:\n" + list(units, "- {id: t#, grant_ceiling: {sources: [{id: s, authority_level: observe}]}}\n") + skills},
		{"a playbook that uses a long id", head("observe, commit") + "units:\n- id: p\n  kind: playbook\n  load_eligible: true\n  steps:\n  - {id: s, uses: &long " + long + "}\n" + list(3, "  - {id: s#, uses: *long}\n")},
	} {
		writeFile(t, "knowledge.yaml", tc.text)
		for _, args := range [][]string{{"authority"}, {"authority", "--json"}} {
			_, out, _ := run(t, args...)
			// Beside the manifest itself, 2,000 bytes for each unit and task type.
			if most := 4*len(tc.text) + 2000*2*units; len(out) > most {
				t.Errorf("%s, %v: %d bytes from a manifest of %d, want at most %d", tc.name, args, len(out), len(tc.text), most)
			}
			if !strings.Contains(out, enactsNothing) {
				t.Errorf("%s, %v: no report: %.200s", tc.name, args, out)
			}
		}
	}

	// Every source is still named, once.
	writeFile(t, "knowledge.yaml", head("observe, commit")+"grant_ceiling: {sources: [{id: "+long+", authority_level: observe}, {id: other, authority_level: observe}]}\n"+skills)
	doc, _ := reportOf(t)
	if !slices.Equal(doc.CeilingBinding, []string{long, "other"}) || len(doc.Units) != units || !slices.Equal(doc.Units[7].Binding, []governance.Origin{governance.OriginCeiling}) {
		t.Errorf("%d binding sources, unit %+v", len(doc.CeilingBinding), doc.Units[7])
	}
}

// Rule: two units with one id are both reported, and neither has authority
// through that id.
func TestAuthorityRepeatedUnit(t *testing.T) {
	project(t)
	writeFile(t, "knowledge.yaml", strings.Replace(authorityManifest, "id: release", "id: deploy", 1))
	doc, code := reportOf(t, "--unit", "deploy")
	if code != ExitFindings || len(doc.Units) != 2 || doc.Units[0].Status != "none" || doc.Units[1].Status != "none" || doc.Units[0].Index == doc.Units[1].Index {
		t.Errorf("exit %d, units %+v", code, doc.Units)
	}
}

// A playbook whose steps is not a list is refused, and the report says why there is no count.
func TestAuthoritySteps(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFile(t, "knowledge.yaml", projectManifest("kind: playbook", "load_eligible: true", "steps: soon"))
	code, out, _ := run(t, "authority", "knowledge.yaml")
	if code != ExitFindings || !strings.Contains(strings.Join(strings.Fields(out), " "), "steps: unreadable") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	if _, out, _ = run(t, "authority", "--json", "knowledge.yaml"); !strings.Contains(out, `"steps_unreadable": true`) {
		t.Errorf("JSON:\n%s", out)
	}
}
