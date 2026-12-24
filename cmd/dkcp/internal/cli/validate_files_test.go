package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/descoped/dkcp/cmd/dkcp/internal/composed"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/signature"
	"github.com/descoped/dkcp/validate"
)

// filesProject makes a project whose manifest and files disagree in one
// way of each severity that --check-files reports, plus one unit that is
// right.
func filesProject(t *testing.T) {
	t.Helper()
	project(t)
	writeFile(t, "docs/big.md", "four\n")
	writeFile(t, "wrong.yaml", projectManifest(contentHashLines("other content")...)+
		"  - id: gone\n    path: docs/gone.md\n    intent: i\n    scope: global\n    audience: [agent]\n"+
		"  - id: big\n    path: docs/big.md\n    intent: i\n    scope: global\n    audience: [agent]\n    hints:\n      size_bytes: 4\n"+
		"    content_hash:\n      algorithm: sha256\n      value: \""+sha256Hex("four\n")+"\"\n")
	writeFile(t, "warned.yaml", projectManifest()+
		"  - id: gone\n    path: docs/gone.md\n    intent: i\n    scope: global\n    audience: [agent]\n")
	writeFile(t, "refused.yaml", "project: [unclosed\n")
}

// TestValidateCheckFilesOutput pins the text and the JSON output of
// validate --check-files, and the exit code, for each verdict.
func TestValidateCheckFilesOutput(t *testing.T) {
	filesProject(t)
	for _, tc := range []struct {
		name, golden string
		args         []string
		exit         int
	}{
		{"every file agrees", "files-valid", []string{"knowledge.yaml"}, ExitOK},
		{"a missing file is a warning", "files-warned", []string{"warned.yaml"}, ExitOK},
		{"a missing file with --strict", "files-strict", []string{"--strict", "warned.yaml"}, ExitFindings},
		{"a content hash that does not match", "files-wrong", []string{"wrong.yaml"}, ExitFindings},
		{"a file that is no manifest", "files-refused", []string{"refused.yaml"}, ExitFindings},
		{"a limit ended the checks", "files-incomplete", []string{"--max-hash-bytes", "3", "knowledge.yaml"}, ExitUsage},
		{"a limit ended the checks after an error", "files-wrong-partial", []string{"--max-hash-bytes", "25", "wrong.yaml", "--strict"}, ExitFindings},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"validate", "--check-files", "--now", fixedNow}, tc.args...)
			code, out, errOut := run(t, args...)
			if code != tc.exit {
				t.Errorf("exit %d, want %d", code, tc.exit)
			}
			// An answer is on standard output, and no answer is on standard
			// error; never both.
			if (out == "") != (tc.exit == ExitUsage) || (errOut == "") == (tc.exit == ExitUsage) {
				t.Errorf("stdout %q\nstderr %q", out, errOut)
			}
			jcode, jout, jerr := run(t, append(args, "--json")...)
			if jcode != tc.exit || jerr != "" {
				t.Errorf("--json: exit %d, want %d, stderr %q", jcode, tc.exit, jerr)
			}
			t.Chdir(packageDir)
			checkGolden(t, "validate/"+tc.golden+".txt", out+errOut)
			checkGolden(t, "validate/"+tc.golden+".json", jout)
		})
	}
}

// TestValidateCheckFilesNeverSaysValidWhenALimitCutItShort: whatever else
// the manifest is reported for, and however few diagnostics are listed, a
// run that did not check every file is not "valid" and not exit code 0.
func TestValidateCheckFilesNeverSaysValidWhenALimitCutItShort(t *testing.T) {
	project(t)
	var units strings.Builder
	for i := range 20 {
		units.WriteString("  - id: u" + strings.Repeat("x", i) + "\n    path: docs/guide.md\n    intent: i\n    scope: global\n    audience: [agent]\n    kind: nope\n")
	}
	writeFile(t, "many.yaml", projectManifest(contentHashLines(unitContent)...)+units.String())
	for _, limit := range []string{"3", "4", "10", "1000"} {
		args := []string{"validate", "--check-files", "--max-hash-bytes", "1", "--max-diagnostics", limit, "many.yaml"}
		code, out, errOut := run(t, args...)
		if code != ExitUsage || out != "" || !strings.HasSuffix(errOut, " ["+string(diag.FileChecksSkipped)+"]\n") {
			t.Errorf("limit %s: exit %d\nstdout %q\nstderr %q", limit, code, out, errOut)
		}
		_, out, _ = run(t, append(args, "--json")...)
		var doc validateJSON
		if err := json.Unmarshal([]byte(out), &doc); err != nil {
			t.Fatal(err)
		}
		if doc.Verdict != verdictIncomplete || doc.FileChecks != fileChecksPartial || !diag.Has(doc.Diagnostics, diag.FileChecksSkipped) {
			t.Errorf("limit %s: %s", limit, out)
		}
	}
}

// TestValidateRoot: the root is the directory of the manifest, or a
// directory above it given with --root, and unit paths are relative to the
// manifest in both cases. Where the manifest is in the root is decided by
// the directories, not by the text of the paths.
func TestValidateRoot(t *testing.T) {
	dir := project(t)
	manifest := readFile(t, "knowledge.yaml")
	writeFile(t, "team/a/knowledge.yaml", manifest)
	writeFile(t, "team/a/docs/guide.md", unitContent)
	writeFile(t, "elsewhere/x", "x")
	rows := []struct {
		name, file string
		root       []string
		exit       int
		code       string
	}{
		{"the directory of the manifest", "team/a/knowledge.yaml", nil, ExitOK, ""},
		{"the same directory, named", "team/a/knowledge.yaml", []string{"team/a"}, ExitOK, ""},
		{"a directory above", "team/a/knowledge.yaml", []string{"."}, ExitOK, ""},
		{"a directory above, another spelling", "team/../team/a/knowledge.yaml", []string{"elsewhere/.."}, ExitOK, ""},
		{"an absolute path and a relative root", filepath.Join(dir, "team", "a", "knowledge.yaml"), []string{"team"}, ExitOK, ""},
		{"a directory beside", "team/a/knowledge.yaml", []string{"elsewhere"}, ExitUsage, composed.CodeManifestOutsideRoot},
		{"a directory below", "knowledge.yaml", []string{"team"}, ExitUsage, composed.CodeManifestOutsideRoot},
		{"a directory that does not exist", "knowledge.yaml", []string{"absent"}, ExitUsage, CodeFileUnreadable},
		{"a file", "knowledge.yaml", []string{"elsewhere/x"}, ExitUsage, CodeFileUnreadable},
		{"an empty value", "knowledge.yaml", []string{""}, ExitUsage, CodeUsage},
	}
	if symlink(t, filepath.Join("team", "a"), "link") {
		rows = append(rows, []struct {
			name, file string
			root       []string
			exit       int
			code       string
		}{
			{"through a link, the target's parent", "link/knowledge.yaml", []string{"team"}, ExitOK, ""},
			{"a link as the root", "team/a/knowledge.yaml", []string{"link"}, ExitOK, ""},
		}...)
	}
	for _, tc := range rows {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"validate", "--check-files", tc.file}
			for _, root := range tc.root {
				args = append(args, "--root", root)
			}
			code, out, errOut := run(t, args...)
			if code != tc.exit || tc.code != "" && !strings.HasSuffix(errOut, " ["+tc.code+"]\n") {
				t.Errorf("exit %d, want %d %s\nstdout %q\nstderr %q", code, tc.exit, tc.code, out, errOut)
			}
			if tc.exit == ExitOK && !strings.Contains(out, ": valid, files checked (0 errors, 0 warnings, 0 infos)") {
				t.Errorf("stdout %q", out)
			}
		})
	}
}

// TestValidateCheckFilesReadsNothingOutsideTheDirectory: a unit path that is
// a link out of the directory is an error, and --root does not widen what
// the manifest may name.
func TestValidateCheckFilesReadsNothingOutsideTheDirectory(t *testing.T) {
	project(t)
	writeFile(t, "team/knowledge.yaml", projectManifest(contentHashLines(unitContent)...))
	if err := os.MkdirAll("team/docs", 0o755); err != nil {
		t.Fatal(err)
	}
	if !symlink(t, filepath.Join("..", "..", "docs", "guide.md"), filepath.Join("team", "docs", "guide.md")) {
		t.Skip("no symbolic link on this system")
	}
	for _, root := range [][]string{nil, {"--root", "."}} {
		code, out, _ := run(t, append([]string{"validate", "--check-files", "team/knowledge.yaml"}, root...)...)
		if code != ExitFindings || !strings.Contains(out, " error "+string(diag.PathSymlinkEscapesRoot)+": ") {
			t.Errorf("%v: exit %d\n%s", root, code, out)
		}
	}
	// A manifest that is itself a link out of the directory cannot be
	// placed in it, which is no answer about the manifest.
	symlink(t, filepath.Join("..", "knowledge.yaml"), filepath.Join("team", "linked.yaml"))
	code, out, errOut := run(t, "validate", "--check-files", "team/linked.yaml")
	if code != ExitUsage || out != "" || !strings.HasSuffix(errOut, " ["+string(diag.RootUnusable)+"]\n") {
		t.Errorf("exit %d\nstdout %q\nstderr %q", code, out, errOut)
	}
}

// TestValidateFileFlagsNeedCheckFiles: a flag that would have no effect is
// refused, so that nobody reads a run without it as one with it.
func TestValidateFileFlagsNeedCheckFiles(t *testing.T) {
	project(t)
	for _, args := range [][]string{
		{"--root", "."}, {"--max-dir-entries", "5"}, {"--max-hash-bytes", "5"},
		{"--check-files", "--max-dir-entries", "0"}, {"--check-files", "--max-hash-bytes", "-1"},
		{"--check-files", "--max-diagnostics", "2"},
	} {
		code, out, errOut := run(t, append([]string{"validate"}, args...)...)
		if code != ExitUsage || out != "" || !strings.HasSuffix(errOut, " ["+CodeUsage+"]\n") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out, errOut)
		}
	}
}

// TestValidateDoesNotReadStandardInput: "-" is a file name like any other.
func TestValidateDoesNotReadStandardInput(t *testing.T) {
	project(t)
	for _, args := range [][]string{{"validate", "-"}, {"validate", "--check-files", "-"}} {
		if code, _, errOut := run(t, args...); code != ExitUsage || !strings.HasSuffix(errOut, " ["+CodeFileUnreadable+"]\n") {
			t.Errorf("%v: exit %d, stderr %q", args, code, errOut)
		}
	}
}

// TestValidateChecksTheFormOfTheSignatureFileOnly: --check-files looks at
// the envelope beside the manifest and never says that it verified.
func TestValidateChecksTheFormOfTheSignatureFileOnly(t *testing.T) {
	signed(t, signature.EdDSA)
	_, out, _ := run(t, "validate", "--check-files")
	if !strings.Contains(out, string(diag.SignatureNotDeclared)) || strings.Contains(out, "verified") {
		t.Errorf("stdout %q", out)
	}
	writeFile(t, "knowledge.yaml.sig", "{}")
	code, out, _ := run(t, "validate", "--check-files")
	if code != ExitFindings || !strings.Contains(out, " error "+string(diag.SignatureEnvelopeMalformed)+": ") {
		t.Errorf("exit %d, stdout %q", code, out)
	}
}

// TestValidateCheckFilesAgreesWithTheLibrary runs the command over the
// upstream examples in place and compares the diagnostics with those the
// library gives for the same directory.
func TestValidateCheckFilesAgreesWithTheLibrary(t *testing.T) {
	files, err := filepath.Glob("../../../../testdata/corpus/upstream/examples/*/knowledge.yaml")
	if err != nil || len(files) < 10 {
		t.Fatalf("%d example manifests found (%v)", len(files), err)
	}
	for _, path := range files {
		root, err := os.OpenRoot(filepath.Dir(path))
		if err != nil {
			t.Fatal(err)
		}
		m, ds := manifest.Parse([]byte(readFile(t, path)), document.Limits{})
		at, _ := evaluationTime(nil, fixedNow)
		ds = append(ds, validate.Validate(m, validate.Options{Now: at, Root: root})...)
		root.Close()
		diag.Sort(ds)

		code, out, errOut := run(t, "validate", "--check-files", "--json", "--now", fixedNow, path)
		var doc validateJSON
		if err := json.Unmarshal([]byte(out), &doc); err != nil {
			t.Fatalf("%s: %v\n%s", path, err, errOut)
		}
		if (code == ExitOK) != !diag.HasErrors(ds) || doc.FileChecks != fileChecksComplete || len(doc.Diagnostics) != len(ds) {
			t.Fatalf("%s: exit %d, %s, %d diagnostics, the library gives %d", path, code, doc.FileChecks, len(doc.Diagnostics), len(ds))
		}
		for i := range ds {
			if doc.Diagnostics[i] != ds[i] {
				t.Errorf("%s: diagnostic %d is %v, the library gives %v", path, i, doc.Diagnostics[i], ds[i])
			}
		}
	}
}
