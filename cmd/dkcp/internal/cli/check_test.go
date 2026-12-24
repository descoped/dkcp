package cli

import (
	"strings"
	"testing"

	"github.com/descoped/dkcp/signature"
)

// TestCheckOutput pins the text and the JSON of each verdict.
func TestCheckOutput(t *testing.T) {
	authoringProject(t)
	writeFile(t, "docs/new.md", "# New\n")
	for _, step := range []struct {
		golden string
		exit   int
		args   []string
		before []string
	}{
		{"drift", ExitFindings, []string{"check"}, nil},
		{"reviewed-not", ExitOK, []string{"check", "--exclude", "docs/new.md"}, []string{"sync", "--write"}},
		{"reviewed-not-strict", ExitFindings, []string{"check", "--strict", "--exclude", "docs/new.md"}, nil},
		{"clean", ExitOK, []string{"check", "--strict", "--include", "*.txt", "clean.yaml"}, nil},
	} {
		if step.before != nil {
			if code, _, errOut := runWithClock(t, testClock, step.before...); code != ExitOK {
				t.Fatalf("%v: %s", step.before, errOut)
			}
			writeFile(t, "clean.yaml", strings.Replace(readFile(t, "knowledge.yaml"), "    x-dkcp-review: changed\n", "", 1))
		}
		code, out, errOut := runWithClock(t, testClock, step.args...)
		if code != step.exit || errOut != "" {
			t.Errorf("%s: exit %d, stderr %q", step.golden, code, errOut)
		}
		golden(t, "check/"+step.golden+".txt", out)
		code, out, errOut = runWithClock(t, testClock, append([]string{"check", "--json"}, step.args[1:]...)...)
		if code != step.exit || errOut != "" {
			t.Errorf("%s --json: exit %d, stderr %q", step.golden, code, errOut)
		}
		golden(t, "check/"+step.golden+".json", out)
	}
}

// Rule: the check writes nothing, drift or not.
func TestCheckWritesNothing(t *testing.T) {
	authoringProject(t)
	before := readFile(t, "knowledge.yaml")
	run(t, "check")
	run(t, "check", "--strict", "--json")
	if readFile(t, "knowledge.yaml") != before || len(tempFiles(t, ".")) != 0 {
		t.Error("the check wrote something")
	}
}

// Rule: "dkcp sync --write" takes away everything a sync can settle, and a
// signature made after it covers the manifest.
func TestCheckAfterSync(t *testing.T) {
	signed(t, signature.EdDSA)
	if code, out, _ := run(t, "check"); code != ExitFindings || !strings.Contains(out, "computed_field_absent") {
		t.Errorf("exit %d, %q", code, out)
	}
	run(t, "sync", "--write")
	if code, out, _ := run(t, "check"); code != ExitFindings || !strings.Contains(out, " error signature_stale: ") {
		t.Errorf("exit %d, %q", code, out)
	}
	if code, _, errOut := run(t, "sign", "--key", "key.pem"); code != ExitOK {
		t.Fatal(errOut)
	}
	if code, out, _ := run(t, "check"); strings.Contains(out, "signature_stale") || code != ExitOK {
		t.Errorf("exit %d, %q", code, out)
	}
}

// Rule: the age of validated is judged by --now, and by the clock without.
func TestCheckNow(t *testing.T) {
	project(t)
	writeFile(t, "knowledge.yaml", projectManifest("validated: \"2026-12-01\"", "freshness_policy: {max_age_days: 30}"))
	run(t, "sync", "--write")
	if code, out, _ := runWithClock(t, testClock, "check"); code != ExitOK {
		t.Errorf("exit %d, %q", code, out)
	}
	if code, out, _ := runWithClock(t, testClock, "check", "--now", "2027-03-01T00:00:00Z"); code != ExitFindings || !strings.Contains(out, "unit_stale") {
		t.Errorf("exit %d, %q", code, out)
	}
}

// Rule: the check reads the included manifests. One that does not match its
// manifest_hash, or is not there, is drift; one that could not be read was
// not compared, and the verdict is never "clean".
func TestCheckComposition(t *testing.T) {
	authoringProject(t)
	if code, _, errOut := runWithClock(t, testClock, "sync", "--write"); code != ExitOK {
		t.Fatal(errOut)
	}
	included := strings.NewReplacer("id: guide", "id: lib", "docs/guide.md", "guide.md").Replace(projectManifest())
	writeFile(t, "lib/guide.md", "# Guide\n")
	writeFile(t, "lib/knowledge.yaml", included)
	own := readFile(t, "knowledge.yaml")
	include := func(source, integrity string) string {
		return own + "composition:\n  includes:\n    - source: " + source + "\n      as: lib\n      " + integrity + "\n"
	}
	wrong := "integrity: {manifest_hash: {algorithm: sha256, value: \"" + strings.Repeat("0", 64) + "\"}}"
	check := func(name, manifest string, exit int, verdict, code string, args ...string) {
		t.Helper()
		writeFile(t, name, manifest)
		args = append([]string{"check", "--json", "--include", "*.txt"}, append(args, name)...)
		got, out, errOut := runWithClock(t, testClock, args...)
		if got != exit || errOut != "" || !strings.Contains(out, `"verdict": "`+verdict+`"`) || !strings.Contains(out, code) {
			t.Errorf("%s %v: exit %d, %s%s", name, args, got, out, errOut)
		}
	}
	check("knowledge.yaml", include("lib/knowledge.yaml", pinOf(included)), ExitOK, "warnings", "")
	check("knowledge.yaml", include("lib/knowledge.yaml", wrong), ExitFindings, "drift", "composition_integrity_failed")
	check("knowledge.yaml", include("lib/gone.yaml", pinOf(included)), ExitFindings, "drift", "composition_source_not_found")
	// An override that names no included unit does nothing.
	stale := include("lib/knowledge.yaml", pinOf(included)) + "  overrides:\n    - {id: \"lib:renamed\", triggers: [x]}\n"
	check("knowledge.yaml", stale, ExitOK, "warnings", "composition_target_unknown")
	check("knowledge.yaml", stale, ExitFindings, "drift", "composition_target_unknown", "--strict")
	// What --root does not settle does not name it.
	writeFile(t, "knowledge.yaml", include("https://example.com/knowledge.yaml", pinOf(included)))
	if code, out, _ := runWithClock(t, testClock, "check", "--json", "--include", "*.txt"); code != ExitUsage || !strings.Contains(out, "composition_remote_unsupported") || strings.Contains(out, "--root") {
		t.Errorf("a URL: exit %d, %s", code, out)
	}
	// The manifest in a directory of its own, with an include beside it.
	writeFile(t, "app/docs/guide.md", readFile(t, "docs/guide.md"))
	writeFile(t, "app/docs/faq.md", readFile(t, "docs/faq.md"))
	outside := include("../lib/knowledge.yaml", pinOf(included))
	check("app/knowledge.yaml", outside, ExitUsage, "incomplete", "file_checks_skipped")
	check("app/knowledge.yaml", outside, ExitOK, "warnings", "", "--root", ".")
	if code, _, errOut := run(t, "check", "--root", "docs"); code != ExitUsage || !strings.Contains(errOut, "manifest_outside_root") {
		t.Errorf("--root without the manifest: exit %d, %s", code, errOut)
	}
	if code, _, errOut := run(t, "check", "--root", ""); code != ExitUsage || !strings.Contains(errOut, "[usage_error]") {
		t.Errorf("an empty --root: exit %d, %s", code, errOut)
	}
}
