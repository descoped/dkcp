package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/descoped/dkcp/cmd/dkcp/internal/catalog"
	"github.com/descoped/dkcp/diag"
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
	if _, help, _ := run(t, "help", "authority"); !strings.Contains(help, "enacts nothing and grants nothing") {
		t.Error("the help does not say that nothing is enacted")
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

// Rule: a manifest that includes others is reported on its own and says so,
// with the code dkcp query uses. A unit that an include may supply is not
// known to be missing.
func TestAuthorityComposition(t *testing.T) {
	project(t)
	writeFile(t, "knowledge.yaml", authorityManifest+"composition:\n  includes:\n    - source: other.yaml\n")
	doc, code := reportOf(t)
	warned := 0
	for _, d := range doc.Diagnostics {
		if d.Code == catalog.CodeCompositionNotResolved && d.Severity == diag.SeverityWarning {
			warned++
		}
	}
	if code != ExitOK || warned != 1 || len(doc.Units) != 2 {
		t.Errorf("exit %d, %d warnings, %d units", code, warned, len(doc.Units))
	}
	if _, _, errOut := run(t, "authority"); !strings.Contains(errOut, string(catalog.CodeCompositionNotResolved)) {
		t.Errorf("standard error %q", errOut)
	}
	code, out, errOut := run(t, "authority", "--unit", "deploy", "--unit", "elsewhere")
	if code != ExitUsage || out != "" || !strings.HasSuffix(errOut, "["+catalog.CodeCompositionNotResolved+"]\n") {
		t.Errorf("a unit an include may supply: exit %d, %q, %q", code, out, errOut)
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
