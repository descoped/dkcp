package cli

import (
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/signature"
)

// directoryDigest computes the digest of a directory unit from the text of
// SPEC 4.21.1, without the integrity package: one entry for each file,
// "relative_path NUL hex(sha256(bytes)) LF", sorted, and hashed.
func directoryDigest(files map[string]string) string {
	var entries []string
	for name, content := range files {
		entries = append(entries, name+"\x00"+sha256Hex(content)+"\n")
	}
	sort.Strings(entries)
	return sha256Hex(strings.Join(entries, ""))
}

// hashTree is the content of the directory the hash tests work in.
var hashTree = map[string]string{
	"docs/guide.md":      unitContent,
	"docs/api/index.md":  "# API\n",
	"docs/api/empty.txt": "",
}

func hashProject(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	for name, content := range hashTree {
		writeFile(t, name, content)
	}
}

func TestHashPrintsTheDigestOfAFileAndOfADirectory(t *testing.T) {
	hashProject(t)
	docs := directoryDigest(map[string]string{
		"guide.md": unitContent, "api/index.md": "# API\n", "api/empty.txt": "",
	})
	code, out, errOut := run(t, "hash", "docs/guide.md", "docs", "docs/api/empty.txt")
	want := "sha256:" + sha256Hex(unitContent) + "  docs/guide.md\n" +
		"sha256:" + docs + "  docs\n" +
		"sha256:" + sha256Hex("") + "  docs/api/empty.txt\n"
	if code != ExitOK || out != want || errOut != "" {
		t.Errorf("exit %d, stderr %q\n got %q\nwant %q", code, errOut, out, want)
	}
}

func TestHashAlgorithms(t *testing.T) {
	hashProject(t)
	sum384 := sha512.Sum384([]byte(unitContent))
	sum512 := sha512.Sum512([]byte(unitContent))
	for _, tc := range []struct{ algorithm, want string }{
		{"sha256", sha256Hex(unitContent)},
		{"sha384", hex.EncodeToString(sum384[:])},
		{"sha512", hex.EncodeToString(sum512[:])},
	} {
		code, out, _ := run(t, "hash", "--algorithm", tc.algorithm, "docs/guide.md")
		if want := tc.algorithm + ":" + tc.want + "  docs/guide.md\n"; code != ExitOK || out != want {
			t.Errorf("%s: exit %d, got %q, want %q", tc.algorithm, code, out, want)
		}
	}
	// The name is matched exactly, as in a content_hash block.
	for _, algorithm := range []string{"SHA256", "md5", ""} {
		code, out, errOut := run(t, "hash", "--algorithm", algorithm, "docs/guide.md")
		if code != ExitUsage || out != "" || !strings.HasSuffix(errOut, " ["+integrity.CodeAlgorithmUnsupported+"]\n") {
			t.Errorf("%q: exit %d, stdout %q, stderr %q", algorithm, code, out, errOut)
		}
	}
}

func TestHashRootIsWhereThePathsStart(t *testing.T) {
	hashProject(t)
	code, out, _ := run(t, "hash", "--root", "docs", "guide.md", "api")
	want := "sha256:" + sha256Hex(unitContent) + "  guide.md\n" +
		"sha256:" + directoryDigest(map[string]string{"index.md": "# API\n", "empty.txt": ""}) + "  api\n"
	if code != ExitOK || out != want {
		t.Errorf("exit %d\n got %q\nwant %q", code, out, want)
	}
}

// TestHashNeverReadsOutsideTheRoot gives paths that leave the root, by
// their text and through a symbolic link. Each is refused with a code and
// the others are still hashed.
func TestHashNeverReadsOutsideTheRoot(t *testing.T) {
	hashProject(t)
	writeFile(t, "outside.txt", "outside the root\n")
	args := []string{"hash", "--root", "docs", "../outside.txt", "guide.md"}
	wantErrors := 1
	if err := os.Symlink("../outside.txt", "docs/link.txt"); err == nil {
		args = append(args, "link.txt")
		wantErrors = 2
	} else {
		t.Logf("no symbolic link on this system, that part is not run: %v", err)
	}
	code, out, errOut := run(t, args...)
	if code != ExitUsage || out != "sha256:"+sha256Hex(unitContent)+"  guide.md\n" {
		t.Errorf("exit %d, stdout %q", code, out)
	}
	if got := strings.Count(errOut, " ["+integrity.CodeEscapesRoot+"]\n"); got != wantErrors || strings.Contains(errOut, sha256Hex("outside the root\n")) {
		t.Errorf("stderr %q", errOut)
	}
}

// Rule: the work of every command that hashes the units of a manifest is
// bounded over all units, by bytes and by directory entries. One directory
// that many units name is read once. Over the budget no command says that a
// hash was verified, no file is written, and the message names the flag that
// raises the limit.
func TestHashBudgetOfTheCommands(t *testing.T) {
	signedProject(t, signature.EdDSA)
	inA, inB := map[string]string{"1": "ab", "2": ""}, map[string]string{"1": "", "2": "", "3": ""}
	for name, content := range inA {
		writeFile(t, "a/"+name, content)
	}
	for name, content := range inB {
		writeFile(t, "b/"+name, content)
	}
	var b strings.Builder
	b.WriteString("kcp_version: \"0.34\"\nproject: p\nversion: 1.0.0\nunits:\n")
	for i, dir := range []string{"a", "a", "a", "b", "b"} {
		digest := directoryDigest(map[string]map[string]string{"a": inA, "b": inB}[dir])
		fmt.Fprintf(&b, "  - {id: u%d, path: %s/, intent: \"What is it?\", scope: global, audience: [agent], content_hash: {algorithm: sha256, value: \"%s\"}}\n", i, dir, digest)
	}
	writeFile(t, "knowledge.yaml", b.String())

	for _, c := range []struct {
		args []string
		code string
	}{
		{[]string{"hash", "--check"}, integrity.CodeBudgetExceeded},
		{[]string{"sign", "--key", "key.pem", "--out", "out.sig"}, integrity.CodeBudgetExceeded},
		{[]string{"render", "--out", "out.yaml"}, string(diag.RenderHashBudgetExceeded)},
		{[]string{"validate", "--check-files"}, string(diag.FileChecksSkipped)},
		{[]string{"sync", "--write"}, string(diag.FileChecksSkipped)},
	} {
		for _, limit := range []struct {
			flag, fits, over string
		}{{"--max-hash-entries", "5", "4"}, {"--max-hash-bytes", "3", "1"}} {
			with := func(value string) []string { return append(slices.Clone(c.args), limit.flag, value) }
			if code, out, errOut := run(t, with(limit.fits)...); code != ExitOK {
				t.Errorf("%v: exit %d, %q, %q", with(limit.fits), code, out, errOut)
			}
			os.Remove("out.sig")
			os.Remove("out.yaml")
			code, out, errOut := run(t, with(limit.over)...)
			if code != ExitUsage || strings.Contains(out, "verified\n") || !strings.HasSuffix(errOut, " ["+c.code+"]\n") {
				t.Errorf("%v: exit %d, %q, %q", with(limit.over), code, out, errOut)
			}
			if c.code != string(diag.FileChecksSkipped) && (out != "" || !strings.Contains(errOut, limit.flag)) {
				t.Errorf("%v: %q, %q", with(limit.over), out, errOut)
			}
			if exists("out.sig") || exists("out.yaml") {
				t.Errorf("%v wrote a file", with(limit.over))
			}
		}
	}
}

func TestHashErrorsHaveACodeAndExitTwo(t *testing.T) {
	hashProject(t)
	for _, tc := range []struct {
		name string
		args []string
		code string
	}{
		{"a path that does not exist", []string{"absent.md"}, integrity.CodeNotFound},
		{"a root that does not exist", []string{"--root", "absent", "guide.md"}, CodeFileUnreadable},
		{"no path", nil, CodeUsage},
		{"--check with --root", []string{"--check", "--root", "docs"}, CodeUsage},
		{"--check with --algorithm", []string{"--check", "--algorithm", "sha512"}, CodeUsage},
		{"--check with two manifests", []string{"--check", "a.yaml", "b.yaml"}, CodeUsage},
		{"--check without a manifest", []string{"--check"}, CodeFileUnreadable},
	} {
		code, out, errOut := run(t, append([]string{"hash"}, tc.args...)...)
		if code != ExitUsage || out != "" || !strings.HasSuffix(errOut, " ["+tc.code+"]\n") {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", tc.name, code, out, errOut)
		}
	}
}

func TestHashJSON(t *testing.T) {
	hashProject(t)
	code, out, errOut := run(t, "hash", "--json", "docs/guide.md", "absent.md", "docs/api")
	if code != ExitUsage || errOut != "" {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
	checkGoldenIn(t, "hash/hash.json", out)
}

// checkGoldenIn is checkGolden for a test that changed the working
// directory: the golden files are found from the directory of the package.
func checkGoldenIn(t *testing.T, name, got string) {
	t.Helper()
	t.Chdir(packageDir)
	checkGolden(t, name, got)
}

// checkManifest is a manifest with one unit for each outcome of a check.
func hashCheckManifest() string {
	unit := func(id, path string, lines ...string) string {
		s := "  - id: " + id + "\n    path: " + path + "\n    intent: \"What is " + id + "?\"\n    scope: global\n    audience: [agent]\n"
		for _, line := range lines {
			s += "    " + line + "\n"
		}
		return s
	}
	hash := func(algorithm, value string) []string {
		return []string{"content_hash:", "  algorithm: " + algorithm, "  value: \"" + value + "\""}
	}
	return "kcp_version: \"0.34\"\nproject: cli-test\nversion: 1.0.0\nunits:\n" +
		unit("verified-file", "docs/guide.md", hash("sha256", sha256Hex(unitContent))...) +
		unit("verified-directory", "docs/api", hash("sha256", directoryDigest(map[string]string{"index.md": "# API\n", "empty.txt": ""}))...) +
		unit("no-hash", "docs/guide.md") +
		unit("mismatch", "docs/api/index.md", hash("sha256", sha256Hex("something else"))...) +
		unit("crlf", "docs/crlf.md", hash("sha256", sha256Hex("line one\nline two\n"))...) +
		unit("missing", "docs/absent.md", hash("sha256", sha256Hex(""))...) +
		unit("short-value", "docs/guide.md", hash("sha256", "abc123")...) +
		unit("unknown-algorithm", "docs/guide.md", hash("md5", "d41d8cd98f00b204e9800998ecf8427e")...) +
		unit("covers-manifest", ".", hash("sha256", sha256Hex(""))...)
}

func TestHashCheckOutput(t *testing.T) {
	hashProject(t)
	writeFile(t, "docs/crlf.md", "line one\r\nline two\r\n")
	writeFile(t, "knowledge.yaml", hashCheckManifest())

	code, text, errOut := run(t, "hash", "--check")
	if code != ExitFindings || errOut != "" {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
	code, asJSON, errOut := run(t, "hash", "--check", "--json", "knowledge.yaml")
	if code != ExitFindings || errOut != "" {
		t.Errorf("--json: exit %d, stderr %q", code, errOut)
	}
	// Each outcome has its own code, in the text and in the JSON.
	for _, code := range []string{
		integrity.CodeMismatch, integrity.HintCRLFSuspected, integrity.CodeNotFound, integrity.CodeValueMalformed,
		integrity.CodeAlgorithmUnsupported, integrity.CodeCoversManifest,
	} {
		if !strings.Contains(text, code) || !strings.Contains(asJSON, `"`+code+`"`) {
			t.Errorf("the code %s is missing from the text or the JSON output", code)
		}
	}
	checkGoldenIn(t, "hash/check.txt", text)
	checkGoldenIn(t, "hash/check.json", asJSON)
}

// TestHashCheckExitCodes has one row for each way hash --check can end.
func TestHashCheckExitCodes(t *testing.T) {
	for _, tc := range []struct {
		name     string
		manifest string
		change   func(t *testing.T)
		exit     int
		stdout   string
		code     string
	}{
		{name: "0: every declared hash verifies", manifest: projectManifest(contentHashLines(unitContent)...),
			exit: ExitOK, stdout: "knowledge.yaml: 1 of 1 content hash verified\n"},
		{name: "0: no unit declares a hash", manifest: projectManifest(),
			exit: ExitOK, stdout: "knowledge.yaml: no unit declares a content_hash\n"},
		{name: "1: the content changed", manifest: projectManifest(contentHashLines(unitContent)...),
			change: func(t *testing.T) { writeFile(t, "docs/guide.md", unitContent+"one more line\n") },
			exit:   ExitFindings, code: integrity.CodeMismatch},
		{name: "1: the content is gone", manifest: projectManifest(contentHashLines(unitContent)...),
			change: func(t *testing.T) {
				if err := os.Remove("docs/guide.md"); err != nil {
					t.Fatal(err)
				}
			},
			exit: ExitFindings, code: integrity.CodeNotFound},
		{name: "1: the content_hash is not a mapping", manifest: projectManifest("content_hash: " + sha256Hex(unitContent)),
			exit: ExitFindings, code: string(diag.ContentHashMalformed)},
		{name: "1: the file is not a manifest", manifest: "- a list\n- not a mapping\n",
			exit: ExitFindings, code: CodeManifestInvalid},
		{name: "1: a unit path leaves the directory", manifest: strings.Replace(projectManifest(contentHashLines(unitContent)...), "docs/guide.md", "../guide.md", 1),
			exit: ExitFindings, code: CodeManifestInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project(t)
			writeFile(t, "knowledge.yaml", tc.manifest)
			if tc.change != nil {
				tc.change(t)
			}
			code, out, errOut := run(t, "hash", "--check")
			if code != tc.exit {
				t.Errorf("exit %d, want %d\nstdout %q\nstderr %q", code, tc.exit, out, errOut)
			}
			if tc.stdout != "" && out != tc.stdout {
				t.Errorf("stdout %q, want %q", out, tc.stdout)
			}
			if tc.code != "" && !strings.Contains(out+errOut, tc.code) {
				t.Errorf("the code %s is not in the output\nstdout %q\nstderr %q", tc.code, out, errOut)
			}
			// The same answer as JSON: the code is a member value.
			jcode, jout, _ := run(t, "hash", "--check", "--json")
			if !json.Valid([]byte(jout)) || jcode != tc.exit || (tc.code != "" && !strings.Contains(jout, `"`+tc.code+`"`)) {
				t.Errorf("--json: exit %d, output %s", jcode, jout)
			}
		})
	}
}

func TestHashCheckReadsUnitsBesideTheManifest(t *testing.T) {
	// The manifest is named from another directory; its units are found
	// beside it, not beside the working directory.
	dir := project(t)
	t.Chdir(t.TempDir())
	code, out, errOut := run(t, "hash", "--check", dir+"/knowledge.yaml")
	if code != ExitOK || !strings.HasSuffix(out, ": 1 of 1 content hash verified\n") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestHashCheckDoesNotFollowAUnitOutOfTheDirectory(t *testing.T) {
	project(t)
	outside := t.TempDir() + "/secret.md"
	writeFile(t, outside, "outside\n")
	if err := os.Symlink(outside, "docs/link.md"); err != nil {
		t.Skipf("this system does not let the test make a symbolic link: %v", err)
	}
	manifest := strings.Replace(projectManifest(contentHashLines("outside\n")...), "docs/guide.md", "docs/link.md", 1)
	writeFile(t, "knowledge.yaml", manifest)
	code, out, _ := run(t, "hash", "--check")
	if code != ExitFindings || !strings.Contains(out, integrity.CodeEscapesRoot) {
		t.Errorf("exit %d, stdout %q", code, out)
	}
}

func TestDirectoryDigestOfTheTestIsTheOneOfTheLibrary(t *testing.T) {
	// The helper above is the text of the specification; this keeps it
	// honest against a plain SHA-256 of the entry lines.
	entry := "a.txt\x00" + sha256Hex("a") + "\n"
	sum := sha256.Sum256([]byte(entry))
	if got := directoryDigest(map[string]string{"a.txt": "a"}); got != hex.EncodeToString(sum[:]) {
		t.Errorf("directoryDigest = %s", got)
	}
}
