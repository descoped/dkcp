package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite the golden files under testdata with the current output")

// checkGolden compares got with the golden file testdata/<name>. The files
// are stored with LF line endings on every system (.gitattributes), and the
// commands write LF, so the comparison is byte for byte.
func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", filepath.FromSlash(name))
	if *updateGolden {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run the test with -update-golden to create it)", err)
	}
	if got != string(want) {
		t.Errorf("output differs from %s\n--- got\n%s--- want\n%s", path, got, want)
	}
}

// packageDir is the directory of this package: the working directory of
// the test binary when it starts, before any test changes it.
var packageDir = func() string {
	dir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	return dir
}()

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func sha256Hex(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// unitContent is the content of the one unit file of a test project.
const unitContent = "# Guide\n\nHow to deploy.\n"

// projectManifest returns a valid manifest with one unit, docs/guide.md,
// and the given lines added to that unit.
func projectManifest(unitLines ...string) string {
	var b strings.Builder
	b.WriteString("kcp_version: \"0.34\"\nproject: cli-test\nversion: 1.0.0\nunits:\n")
	b.WriteString("  - id: guide\n    path: docs/guide.md\n    intent: \"How do I deploy?\"\n    scope: global\n    audience: [agent]\n")
	for _, line := range unitLines {
		b.WriteString("    " + line + "\n")
	}
	return b.String()
}

// contentHashLines are the lines of a content_hash block with the SHA-256
// of the given content.
func contentHashLines(content string) []string {
	return []string{"content_hash:", "  algorithm: sha256", "  value: \"" + sha256Hex(content) + "\""}
}

// project makes a new directory the working directory of the test and
// writes a manifest into it, with its unit file and the right content_hash.
// The tests then name every file by a relative path with forward slashes,
// so their output is the same on every system. It returns the directory.
func project(t *testing.T) string {
	t.Helper()
	// The directory is made before the change of directory, so that it is
	// removed after the working directory is put back.
	dir := t.TempDir()
	t.Chdir(dir)
	writeFile(t, "docs/guide.md", unitContent)
	writeFile(t, "knowledge.yaml", projectManifest(contentHashLines(unitContent)...))
	return dir
}

// symlink makes a symbolic link and reports whether the system let it.
func symlink(t *testing.T, target, link string) bool {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Logf("no symbolic link on this system, those cases are not run: %v", err)
		return false
	}
	return true
}

// tempFiles returns the names in dir that look like a temporary file of
// writeAtomic.
func tempFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			names = append(names, e.Name())
		}
	}
	return names
}
