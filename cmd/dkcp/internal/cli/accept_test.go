package cli

import (
	"strings"
	"testing"

	"github.com/descoped/dkcp/signature"
)

// markedProject is authoringProject after a sync, with a scaffolded unit and
// a unit that a model drafted: every kind of marker.
func markedProject(t *testing.T) {
	t.Helper()
	authoringProject(t)
	writeFile(t, "docs/api.md", "# API\n")
	writeFile(t, "knowledge.yaml", readFile(t, "knowledge.yaml")+"    x-dkcp-review: scaffold\n"+
		"  - id: api\n    path: docs/api.md\n    intent: \"Which calls does the API have?\"\n    scope: global\n    audience: [agent]\n"+
		"    discovery:\n      verification_status: declared\n      source: llm_inference\n      confidence: 0.6\n    x-dkcp-review: draft\n")
	if code, _, errOut := runWithClock(t, testClock, "sync", "--write"); code != ExitOK {
		t.Fatal(errOut)
	}
}

// TestAcceptOutput pins the text, the JSON and the file of each verdict.
func TestAcceptOutput(t *testing.T) {
	for _, step := range []struct {
		golden string
		exit   int
		args   []string
	}{
		{"named", ExitOK, []string{"accept", "api", "guide"}},
		{"all", ExitOK, []string{"accept", "--all"}},
		{"dry-run", ExitOK, []string{"accept", "--all", "--dry-run"}},
		{"refused", ExitFindings, []string{"accept", "api", "gone", "other"}},
	} {
		markedProject(t)
		before := readFile(t, "knowledge.yaml")
		code, out, errOut := runWithClock(t, testClock, append([]string{"accept", "--json"}, step.args[1:]...)...)
		if code != step.exit || errOut != "" {
			t.Errorf("%s --json: exit %d, stderr %q", step.golden, code, errOut)
		}
		golden(t, "accept/"+step.golden+".json", out)
		changed := readFile(t, "knowledge.yaml")
		writeFile(t, "knowledge.yaml", before)
		code, out, errOut = runWithClock(t, testClock, step.args...)
		if code != step.exit {
			t.Errorf("%s: exit %d, stderr %q", step.golden, code, errOut)
		}
		golden(t, "accept/"+step.golden+".txt", out+errOut)
		if readFile(t, "knowledge.yaml") != changed {
			t.Errorf("%s: --json writes another file", step.golden)
		}
		if step.golden == "dry-run" || step.golden == "refused" {
			if changed != before {
				t.Errorf("%s: the manifest was written", step.golden)
			}
			continue
		}
		golden(t, "accept/"+step.golden+".yaml", changed)
	}
}

// Rule: nothing is accepted without a name or --all, and not with both.
func TestAcceptAsksForUnits(t *testing.T) {
	markedProject(t)
	before := readFile(t, "knowledge.yaml")
	for _, args := range [][]string{{"accept"}, {"accept", "--dry-run"}, {"accept", "--all", "guide"}} {
		if code, out, errOut := run(t, args...); code != ExitUsage || out != "" || !strings.HasSuffix(errOut, " [usage_error]\n") {
			t.Errorf("%v: exit %d, %q, %q", args, code, out, errOut)
		}
	}
	if readFile(t, "knowledge.yaml") != before {
		t.Error("the manifest was written")
	}
}

// Rule: content that changed after the sync is not accepted, and after
// another sync it is. The strict check then has nothing left to say.
func TestAcceptAfterAChange(t *testing.T) {
	markedProject(t)
	writeFile(t, "docs/api.md", "# API\n\nMore.\n")
	if code, _, errOut := run(t, "accept", "--all"); code != ExitFindings || !strings.Contains(errOut, "content_hash_mismatch") {
		t.Errorf("exit %d, %q", code, errOut)
	}
	for _, args := range [][]string{{"sync", "--write"}, {"accept", "--all"}, {"check", "--strict"}} {
		if code, out, errOut := run(t, args...); code != ExitOK {
			t.Errorf("%v: exit %d, %q, %q", args, code, out, errOut)
		}
	}
	if code, out, _ := run(t, "accept", "--all"); code != ExitOK || !strings.Contains(out, "nothing to accept") {
		t.Errorf("exit %d, %q", code, out)
	}
}

// Rule: accepting a unit makes a signature stale, and says so.
func TestAcceptWarnsAboutTheSignature(t *testing.T) {
	signed(t, signature.EdDSA)
	if code, out, _ := run(t, "accept", "--dry-run", "guide"); code != ExitOK || !strings.Contains(out, "will not cover") {
		t.Errorf("dry run: exit %d, %q", code, out)
	}
	if code, out, _ := run(t, "accept", "guide"); code != ExitOK || !strings.Contains(out, " warning signature_stale: ") || !strings.Contains(out, "does not cover") {
		t.Errorf("exit %d, %q", code, out)
	}
}

// TestAcceptHash takes the digest from the text of a sync, as a person does.
// The file then changes once more and is synced again, so the manifest is
// true, and only the digest shows that this content was not read.
func TestAcceptHash(t *testing.T) {
	authoringProject(t)
	_, out, _ := runWithClock(t, testClock, "sync", "--write")
	_, digest, ok := strings.Cut(out, "dkcp accept --hash ")
	digest, rest, _ := strings.Cut(digest, " ")
	if !ok || !strings.HasPrefix(digest, "sha256:") || !strings.HasPrefix(rest, "guide\n") {
		t.Fatalf("no digest in\n%s", out)
	}
	before := readFile(t, "docs/guide.md")
	writeFile(t, "docs/guide.md", "# Another guide\n")
	if code, _, errOut := runWithClock(t, testClock, "sync", "--write"); code != ExitOK {
		t.Fatal(errOut)
	}
	manifest := readFile(t, "knowledge.yaml")
	if code, _, errOut := runWithClock(t, testClock, "accept", "--hash", digest, "guide"); code != ExitFindings || readFile(t, "knowledge.yaml") != manifest {
		t.Errorf("exit %d\n%s", code, errOut)
	}
	writeFile(t, "docs/guide.md", before)
	runWithClock(t, testClock, "sync", "--write")
	if code, _, errOut := runWithClock(t, testClock, "accept", "--hash", digest, "guide"); code != ExitOK {
		t.Errorf("exit %d\n%s", code, errOut)
	}
}
