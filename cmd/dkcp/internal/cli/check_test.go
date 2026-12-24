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
