package cli

import (
	"encoding/json"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/signature"
)

var testClock = time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

// authoringProject is a project with two units: the hash of the first is not
// the hash of its content, and the second has none.
func authoringProject(t *testing.T) {
	t.Helper()
	project(t)
	writeFile(t, "docs/faq.md", "# FAQ\n")
	writeFile(t, "knowledge.yaml", projectManifest(append([]string{"validated: \"2026-12-01\" # by a person"}, contentHashLines("old\n")...)...)+
		"  - id: faq\n    path: docs/faq.md\n    intent: \"What is often asked?\"\n    scope: global\n    audience: [agent]\n")
}

// TestSyncOutput pins the text and the JSON of each verdict.
func TestSyncOutput(t *testing.T) {
	authoringProject(t)
	steps := []struct {
		golden string
		exit   int
		args   []string
	}{
		{"changes", ExitFindings, []string{"sync"}},
		{"changes-existing", ExitFindings, []string{"sync", "--hashes", "existing"}},
		{"written", ExitOK, []string{"sync", "--write"}},
		{"in-sync", ExitOK, []string{"sync"}},
	}
	before := readFile(t, "knowledge.yaml")
	for _, step := range steps {
		if step.golden == "written" {
			writeFile(t, "copy.yaml", before)
			code, out, errOut := runWithClock(t, testClock, append(step.args, "--json", "copy.yaml")...)
			if code != step.exit || errOut != "" {
				t.Errorf("%s: exit %d, stderr %q", step.golden, code, errOut)
			}
			golden(t, "sync/"+step.golden+".json", out)
			if err := os.Remove("copy.yaml"); err != nil {
				t.Fatal(err)
			}
		} else {
			code, out, errOut := runWithClock(t, testClock, append(step.args, "--json")...)
			if code != step.exit || errOut != "" {
				t.Errorf("%s: exit %d, stderr %q", step.golden, code, errOut)
			}
			golden(t, "sync/"+step.golden+".json", out)
		}
		code, out, errOut := runWithClock(t, testClock, step.args...)
		if code != step.exit || errOut != "" {
			t.Errorf("%s: exit %d, stderr %q", step.golden, code, errOut)
		}
		golden(t, "sync/"+step.golden+".txt", out)
		if step.exit == ExitFindings && readFile(t, "knowledge.yaml") != before {
			t.Fatalf("%s: written without --write", step.golden)
		}
	}
	golden(t, "sync/knowledge.yaml", readFile(t, "knowledge.yaml"))
}

// golden is checkGolden for a test that changed its working directory.
func golden(t *testing.T, name, got string) {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(packageDir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(dir)
	checkGolden(t, name, got)
}

// Rule: a change of a manifest with a signature file beside it warns that
// the signature is stale after the write, and will be before it; no change, no
// warning.
func TestSyncWarnsAboutTheSignature(t *testing.T) {
	signed(t, signature.EdDSA)
	for _, tc := range []struct{ write, says string }{{"", "will not cover"}, {"--write", "does not cover"}} {
		args := strings.Fields("sync " + tc.write)
		_, out, _ := run(t, args...)
		if !strings.Contains(out, " warning signature_stale: ") || !strings.Contains(out, tc.says) || !strings.Contains(out, "dkcp sign") {
			t.Errorf("%v: %q", args, out)
		}
	}
	if code, out, _ := run(t, "sync"); code != ExitOK || strings.Contains(out, "signature_stale") {
		t.Errorf("exit %d, %q", code, out)
	}
	if code, _, _ := run(t, "verify", "--key", "key.pub"); code != ExitFindings {
		t.Error("the warning was wrong: the signature still verifies")
	}
}

// Rule: the changes found are an answer also when a limit left units out,
// and are not written then.
func TestSyncAtALimit(t *testing.T) {
	authoringProject(t)
	before := readFile(t, "knowledge.yaml")
	limit := []string{"--max-hash-bytes", "26"}
	if code, out, _ := run(t, append([]string{"sync"}, limit...)...); code != ExitFindings || !strings.Contains(out, "file_checks_skipped") {
		t.Errorf("exit %d, %q", code, out)
	}
	if code, out, errOut := run(t, append([]string{"sync", "--write"}, limit...)...); code != ExitUsage || out != "" || !strings.HasSuffix(errOut, " [file_checks_skipped]\n") {
		t.Errorf("exit %d, %q, %q", code, out, errOut)
	}
	if readFile(t, "knowledge.yaml") != before {
		t.Error("the manifest was written in part")
	}
}

// writers are the commands that replace a manifest, with arguments that make
// each of them change that of authoringProject.
var writers = map[string][]string{
	"sync":      {"sync", "--write"},
	"accept":    {"accept", "faq"},
	"draft":     {"draft", "--write", "faq"},
	"summarize": {"summarize", "--write", "faq"},
}

// callsModel tells the writers that ask a model, a fake one here. They say on
// standard error what they send, also with --json.
func callsModel(args []string) bool { return args[0] == "draft" || args[0] == "summarize" }

func eachWriter(t *testing.T, f func(t *testing.T, args []string)) {
	for name, args := range writers {
		t.Run(name, func(t *testing.T) {
			if callsModel(args) {
				model(t)
			}
			authoringProject(t)
			f(t, args)
		})
	}
}

// with adds the manifest to the arguments of a writer.
func with(args []string, file string) []string {
	if args[0] != "sync" {
		return append(append([]string{}, args...), "--manifest", file)
	}
	return append(append([]string{}, args...), file)
}

// refusedWrite holds what is true when nothing was written: exit code 2, the
// code last, the bytes as they were and no temporary file.
func refusedWrite(t *testing.T, code string, exit int, out, errOut, file, before string) {
	t.Helper()
	if exit != ExitUsage || out != "" || !strings.HasSuffix(errOut, " ["+code+"]\n") {
		t.Errorf("exit %d, stdout %q, stderr %q, want the code %s", exit, out, errOut, code)
	}
	if got := readFile(t, file); got != before {
		t.Errorf("the file was changed:\n%s", got)
	}
	if left := tempFiles(t, "."); len(left) != 0 {
		t.Errorf("temporary files: %v", left)
	}
}

// Rule: a file keeps its permission bits, and no temporary file is left.
func TestWritersKeepTheMode(t *testing.T) {
	eachWriter(t, func(t *testing.T, args []string) {
		if err := os.Chmod("knowledge.yaml", 0o640); err != nil {
			t.Fatal(err)
		}
		before, err := os.Stat("knowledge.yaml")
		if err != nil {
			t.Fatal(err)
		}
		old := readFile(t, "knowledge.yaml")
		if code, _, errOut := run(t, args...); code != ExitOK {
			t.Fatalf("exit %d, %q", code, errOut)
		}
		after, err := os.Stat("knowledge.yaml")
		if err != nil {
			t.Fatal(err)
		}
		if after.Mode() != before.Mode() || readFile(t, "knowledge.yaml") == old {
			t.Errorf("mode %v, was %v", after.Mode(), before.Mode())
		}
		if left := tempFiles(t, "."); len(left) != 0 {
			t.Errorf("temporary files: %v", left)
		}
	})
}

// Rule: a manifest that is a symbolic link to a file in its directory stays
// a link, and the file behind it is written.
func TestWritersFollowALinkInsideTheDirectory(t *testing.T) {
	eachWriter(t, func(t *testing.T, args []string) {
		old := readFile(t, "knowledge.yaml")
		writeFile(t, "sub/real.yaml", old)
		if !symlink(t, "sub/real.yaml", "link.yaml") {
			t.Skip("no symbolic link on this system")
		}
		if code, _, errOut := run(t, with(args, "link.yaml")...); code != ExitOK {
			t.Fatalf("exit %d, %q", code, errOut)
		}
		info, err := os.Lstat("link.yaml")
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Errorf("the link was replaced: %v, %v", info, err)
		}
		if readFile(t, "sub/real.yaml") == old {
			t.Error("the file behind the link was not written")
		}
	})
}

// Rule: a manifest that is a link to a file outside its directory is not
// written, whether the link is relative or absolute, or goes over another.
func TestWritersRefuseALinkOutOfTheDirectory(t *testing.T) {
	eachWriter(t, func(t *testing.T, args []string) {
		outside := t.TempDir() + "/outside.yaml"
		old := readFile(t, "knowledge.yaml")
		writeFile(t, outside, old)
		if !symlink(t, outside, "link.yaml") || !symlink(t, "link.yaml", "second.yaml") {
			t.Skip("no symbolic link on this system")
		}
		for _, name := range []string{"link.yaml", "second.yaml"} {
			code, out, errOut := run(t, with(args, name)...)
			refusedWrite(t, CodeLinkLeavesDirectory, code, out, errOut, outside, old)
		}
	})
}

// Rule: the directory of the manifest can itself be reached by a link.
func TestWritersTakeALinkedDirectory(t *testing.T) {
	eachWriter(t, func(t *testing.T, args []string) {
		old := readFile(t, "knowledge.yaml")
		if !symlink(t, ".", "here") {
			t.Skip("no symbolic link on this system")
		}
		if code, _, errOut := run(t, with(args, "here/knowledge.yaml")...); code != ExitOK || readFile(t, "knowledge.yaml") == old {
			t.Errorf("exit %d, %q", code, errOut)
		}
	})
}

// Rule: a read-only file and a read-only directory are not written.
func TestWritersRefuseReadOnly(t *testing.T) {
	eachWriter(t, func(t *testing.T, args []string) {
		old := readFile(t, "knowledge.yaml")
		if err := os.Chmod("knowledge.yaml", 0o444); err != nil {
			t.Fatal(err)
		}
		code, out, errOut := run(t, args...)
		refusedWrite(t, CodeWriteFailed, code, out, errOut, "knowledge.yaml", old)
		if err := os.Chmod("knowledge.yaml", 0o644); err != nil {
			t.Fatal(err)
		}

		if err := os.Chmod(".", 0o555); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(".", 0o755)
		if f, err := os.Create("probe"); err == nil {
			f.Close()
			t.Skip("the permissions of a directory are not enforced here")
		}
		code, out, errOut = run(t, args...)
		refusedWrite(t, CodeWriteFailed, code, out, errOut, "knowledge.yaml", old)
	})
}

// Rule: a file that something else changed between the read and the write is
// left as it is. The clock is read after the manifest, so a clock that edits
// the file stands for an editor that saves in between.
func TestWritersRefuseAFileThatChanged(t *testing.T) {
	eachWriter(t, func(t *testing.T, args []string) {
		saved := readFile(t, "knowledge.yaml") + "# saved by an editor\n"
		code, out, errOut := runWithClockFunc(t, func() time.Time {
			writeFile(t, "knowledge.yaml", saved)
			return testClock
		}, args...)
		refusedWrite(t, CodeFileChanged, code, out, errOut, "knowledge.yaml", saved)
	})
}

// Rule: with --json a refused write is one document on standard output.
func TestWritersRefuseInJSON(t *testing.T) {
	eachWriter(t, func(t *testing.T, args []string) {
		if err := os.Chmod("knowledge.yaml", 0o444); err != nil {
			t.Fatal(err)
		}
		code, out, errOut := run(t, append(args[:len(args):len(args)], "--json")...)
		var doc struct{ Error, Message string }
		if err := json.Unmarshal([]byte(out), &doc); err != nil || code != ExitUsage || doc.Error != CodeWriteFailed || errOut != "" && !callsModel(args) {
			t.Errorf("exit %d, %q, %q, %v", code, out, errOut, err)
		}
		if runtime.GOOS == "windows" {
			os.Chmod("knowledge.yaml", 0o644) // or the directory cannot be removed
		}
	})
}

// Rule: a hash written with a higher limit on one file verifies with the same
// limit in every command that reads the content.
func TestMaxFileBytes(t *testing.T) {
	project(t)
	writeFile(t, "docs/guide.md", "0123456789")
	writeFile(t, "knowledge.yaml", projectManifest())
	if code, _, errOut := run(t, "keygen", "--algorithm", signature.EdDSA, "--out", "key.pem"); code != ExitOK {
		t.Fatal(errOut)
	}
	for _, c := range []struct {
		limit string
		args  []string
		exit  int
	}{
		{"9", []string{"sync", "--write"}, ExitUsage},
		{"10", []string{"sync", "--write"}, ExitOK},
		{"9", []string{"check"}, ExitUsage},
		{"10", []string{"check"}, ExitOK},
		{"9", []string{"validate", "--check-files"}, ExitFindings},
		{"10", []string{"validate", "--check-files"}, ExitOK},
		{"9", []string{"hash", "--check"}, ExitFindings},
		{"10", []string{"hash", "--check"}, ExitOK},
		{"9", []string{"sign", "--key", "key.pem"}, ExitFindings},
		{"10", []string{"sign", "--key", "key.pem"}, ExitOK},
		{"9", []string{"accept", "guide"}, ExitUsage},
		{"10", []string{"accept", "guide"}, ExitOK},
	} {
		code, out, errOut := run(t, append(c.args, "--max-file-bytes", c.limit)...)
		if code != c.exit {
			t.Errorf("%v with %s: exit %d, want %d\n%s%s", c.args, c.limit, code, c.exit, out, errOut)
		}
	}
	for limit, exit := range map[string]int{"9": ExitUsage, "10": ExitOK} {
		if code, _, errOut := run(t, "hash", "--max-file-bytes", limit, "docs/guide.md"); code != exit {
			t.Errorf("hash with %s: exit %d\n%s", limit, code, errOut)
		}
	}
}

// Rule: the limit on the entries of one directory unit has a flag, and a
// project over it is not checked, never clean.
func TestMaxUnitEntries(t *testing.T) {
	project(t)
	writeFile(t, "docs/more.md", "more")
	writeFile(t, "knowledge.yaml", strings.Replace(projectManifest(), "docs/guide.md", "docs/", 1))
	if code, _, errOut := run(t, "sync", "--write"); code != ExitFindings && code != ExitOK {
		t.Fatalf("exit %d\n%s", code, errOut)
	}
	for limit, exit := range map[string]int{"1": ExitUsage, "2": ExitOK} {
		if code, out, errOut := run(t, "sync", "--max-unit-entries", limit); code != exit {
			t.Errorf("sync with %s: exit %d, want %d\n%s%s", limit, code, exit, out, errOut)
		}
		if code, _, errOut := run(t, "hash", "--max-unit-entries", limit, "docs"); code != exit {
			t.Errorf("hash with %s: exit %d, want %d\n%s", limit, code, exit, errOut)
		}
	}
}

// Rule: when a field that is not true had to be left, the other changes are
// written, and the run does not say that the manifest is in sync.
func TestSyncInPart(t *testing.T) {
	project(t)
	writeFile(t, "docs/other.txt", "other\n")
	odd := "  - id: odd\n    path: docs/other.txt\n    intent: \"What is it?\"\n    scope: global\n    audience: [agent]\n    x-dkcp-review: odd\n"
	for _, line := range contentHashLines("x") {
		odd += "    " + line + "\n"
	}
	writeFile(t, "knowledge.yaml", projectManifest()+odd)
	for _, c := range []struct{ verdict string }{
		{verdictWrittenInPart}, {verdictNotSynced},
	} {
		code, out, _ := run(t, "sync", "--write", "--json")
		if code != ExitFindings || !strings.Contains(out, `"verdict": "`+c.verdict+`"`) {
			t.Errorf("exit %d, want the verdict %s\n%s", code, c.verdict, out)
		}
	}
	if code, out, _ := run(t, "sync"); code != ExitFindings || !strings.Contains(out, "not in sync") {
		t.Errorf("exit %d\n%s", code, out)
	}
}

// Rule: the command that a sync prints can be copied into a shell. An id
// comes from the manifest, so one with a character that a shell or the flag
// parser reads is not in it.
func TestAcceptLine(t *testing.T) {
	const hash = "sha256:00"
	for _, c := range []struct{ path, unit, want string }{
		{"knowledge.yaml", "guide", "dkcp accept --hash sha256:00 guide"},
		{"docs/k.yaml", "a.b-c", "dkcp accept --hash sha256:00 --manifest docs/k.yaml a.b-c"},
		{"knowledge.yaml", "a;reboot", "dkcp accept --hash sha256:00 <unit id>"},
		{"knowledge.yaml", "$(id)", "dkcp accept --hash sha256:00 <unit id>"},
		{"knowledge.yaml", "a b", "dkcp accept --hash sha256:00 <unit id>"},
		{"knowledge.yaml", "a\nb", "dkcp accept --hash sha256:00 <unit id>"},
		{"knowledge.yaml", "--all", "dkcp accept --hash sha256:00 <unit id>"},
		{"knowledge.yaml", "", "dkcp accept --hash sha256:00 <unit id>"},
		{"my docs/k.yaml", "guide", "dkcp accept --hash sha256:00 --manifest <file> guide"},
	} {
		if got := acceptLine(c.path, reviewJSON{Unit: c.unit, ContentHash: hash}); got != c.want {
			t.Errorf("%q, %q: %s, want %s", c.path, c.unit, got, c.want)
		}
	}
}
