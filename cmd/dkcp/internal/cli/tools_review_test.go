package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

const oneUnit = "units:\n  - {id: %s, path: a.md, intent: \"What is a?\", scope: global, audience: [agent]%s}\n"

func oneUnitManifest(id, more string) string {
	return "kcp_version: \"0.34\"\nproject: s\nversion: 1.0.0\n" + strings.Replace(strings.Replace(oneUnit, "%s", id, 1), "%s", more, 1)
}

// TestMCPRefusesAnEmptyFlag: an empty value is most likely a variable that is
// not set; read as "not given" it would serve without the ceiling or the token.
func TestMCPRefusesAnEmptyFlag(t *testing.T) {
	t.Chdir(t.TempDir())
	setHome(t, t.TempDir())
	writeFile(t, "a.md", "secret\n")
	writeFile(t, "knowledge.yaml", oneUnitManifest("a", ", sensitivity: confidential"))
	old := serveContext
	serveContext = func() (context.Context, context.CancelFunc) {
		return context.WithTimeout(context.Background(), time.Second)
	}
	t.Cleanup(func() { serveContext = old })
	for _, args := range [][]string{
		{"mcp", "--sensitivity-max", ""},
		{"mcp", "--manifest", ""},
		{"mcp", "--transport", "http", "--listen", "127.0.0.1:0", "--bearer-token-env", ""},
		{"mcp", "--transport", "http", "--listen", "127.0.0.1:0", "--bearer-token-file", ""},
	} {
		code, _, errOut := run(t, args...)
		if code != ExitUsage || !strings.Contains(errOut, "is empty") {
			t.Errorf("%q: exit %d, %q", args, code, errOut)
		}
	}
}

// TestAuthorityNamesTheIncludedFile: a warning about an included manifest
// has the name of that file, as in dkcp query.
func TestAuthorityNamesTheIncludedFile(t *testing.T) {
	t.Chdir(t.TempDir())
	setHome(t, t.TempDir())
	writeFile(t, "a.md", "a\n")
	writeFile(t, "mid/a.md", "a\n")
	writeFile(t, "low/a.md", "a\n")
	writeFile(t, "low/knowledge.yaml", oneUnitManifest("low", ""))
	writeFile(t, "mid/knowledge.yaml", oneUnitManifest("mid", "")+"composition:\n  includes:\n    - source: ../low/knowledge.yaml\n  excludes:\n    - {id: nosuch}\n")
	writeFile(t, "knowledge.yaml", oneUnitManifest("top", "")+"composition:\n  includes:\n    - source: mid/knowledge.yaml\n")
	_, out, _ := run(t, "query", "--term", "top")
	_, _, errOut := run(t, "authority")
	const want = "mid/knowledge.yaml:10:"
	if !strings.Contains(out, "\n"+want) {
		t.Errorf("query: %s", out)
	}
	if !strings.Contains("\n"+errOut, "\n"+want) {
		t.Errorf("authority: %s", errOut)
	}
}

// TestInitPrintsWhatItWrites: the printed manifest is the written one, also for
// characters that the terminal output escapes.
func TestInitPrintsWhatItWrites(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFile(t, "d/README.md", "# \u845b\U000E0100\u57ce\u5e02\n")
	writeFile(t, "d/\u845b\U000E0100.md", "x\n")
	_, printed, _ := runWithClock(t, testClock, "init", "--project", "so\u00adft", "d")
	if code, _, errOut := runWithClock(t, testClock, "init", "--project", "so\u00adft", "--write", "d"); code != ExitOK {
		t.Fatal(errOut)
	}
	if got := readFile(t, "d/knowledge.yaml"); got != printed {
		t.Errorf("printed:\n%s\nwritten:\n%s", printed, got)
	}
	writeFile(t, "d/knowledge.yaml", printed)
	if code, out, errOut := run(t, "validate", "--check-files", "d/knowledge.yaml"); code != ExitOK {
		t.Errorf("the printed manifest: exit %d\n%s%s", code, out, errOut)
	}
}

// fullDisk takes a number of bytes and then no more.
type fullDisk struct {
	buf  bytes.Buffer
	left int
}

func (w *fullDisk) Write(p []byte) (int, error) {
	if len(p) > w.left {
		w.buf.Write(p[:w.left])
		n := w.left
		w.left = 0
		return n, io.ErrShortWrite
	}
	w.left -= len(p)
	return w.buf.Write(p)
}

// TestRenderToAFullDisk: a render that was cut is not a success.
func TestRenderToAFullDisk(t *testing.T) {
	t.Chdir(t.TempDir())
	setHome(t, t.TempDir())
	writeFile(t, "a.md", "a\n")
	writeFile(t, "knowledge.yaml", oneUnitManifest("a", ""))
	_, whole, _ := run(t, "render")
	for _, args := range [][]string{{"render"}, {"render", "--json"}} {
		out, errOut := &fullDisk{left: 200}, &bytes.Buffer{}
		code := New("1.2.3", os.Stdin, out, errOut).Run(args)
		if code != ExitUsage || !strings.Contains(errOut.String(), CodeWriteFailed) {
			t.Errorf("%v: %d of %d bytes were written, exit %d, %q", args, out.buf.Len(), len(whole), code, errOut)
		}
	}
}

// TestHashCheckUnitsNotRead: a unit that cannot be read may declare a hash, so the
// answer is not yes.
func TestHashCheckUnitsNotRead(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFile(t, "a.md", "a\n")
	head := "kcp_version: \"0.34\"\nproject: s\nversion: 1.0.0\nunits:\n"
	zero := "content_hash: {algorithm: sha256, value: \"" + strings.Repeat("0", 64) + "\"}"
	good := "content_hash: {algorithm: sha256, value: \"" + sha256Hex("a\n") + "\"}"
	for name, units := range map[string]string{
		"a map of units":     "  a: {path: a.md, " + zero + "}\n",
		"an entry in a list": "  - {id: a, path: a.md, " + good + "}\n  - - {id: b, path: a.md, " + zero + "}\n",
	} {
		writeFile(t, "knowledge.yaml", head+units)
		code, out, errOut := run(t, "hash", "--check")
		if code != ExitFindings || !strings.Contains(errOut, CodeManifestInvalid) {
			t.Errorf("%s: exit %d, %q %q", name, code, out, errOut)
		}
	}
}
