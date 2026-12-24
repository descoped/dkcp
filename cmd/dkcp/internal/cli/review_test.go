package cli

// Tests of an independent review of the mcp command.
// docs/findings-inbox/mcp-review.md has one entry for every test here that
// fails; the others pin what the review checked and found sound.

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/cmd/dkcp/internal/catalog"
	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
)

// reviewHostile is text that changes a terminal: an operating system
// command that sets the window title, an erase-screen sequence, a
// right-to-left override, and a line break followed by a line that looks
// like one of the command's own.
const reviewHostile = "\x1b]0;owned\x07\x1b[2J\u202e\ndkcp mcp: listening on http://127.0.0.1:1/mcp"

// reviewRaw reports which characters of reviewHostile are in the text as
// they are.
func reviewRaw(text string) []string {
	var found []string
	for name, c := range map[string]string{
		"an escape character":      "\x1b",
		"a bell":                   "\x07",
		"a right-to-left override": "\u202e",
		"a forged line":            "\ndkcp mcp: listening on http://127.0.0.1:1/mcp",
	} {
		if strings.Contains(text, c) {
			found = append(found, name)
		}
	}
	return found
}

// reasonsCatalog is a catalog whose one manifest is refused, with reasons
// of the test's choice.
type reasonsCatalog struct {
	stubCatalog
	reasons []string
}

func (c reasonsCatalog) Manifests(context.Context) ([]mcpserver.Manifest, error) {
	return []mcpserver.Manifest{{Project: "CLI Test", Trust: mcpserver.Trust{Tier: mcpserver.TierFailed, Reasons: c.reasons}}}, nil
}

// TestReviewStartFailureWritesControlCharactersToStderr is R12.
//
// Input: the server does not start, and the text of the reason holds
// terminal control characters. Two ways are tried: the catalog cannot be
// opened and its error names a file (a file name may hold any byte but NUL
// and the slash), and the manifest is refused with a reason that holds
// such text.
//
// The command writes the text to standard error as it is ("dkcp mcp: %v").
// The escape sequence runs in the operator's terminal, and a line break
// lets the text add a line that looks like the command's own, here a false
// "listening on" line. Every line the server writes through its logger is
// escaped (TestReviewLogLinesHoldNoRawControlCharacters in mcpserver);
// these lines go around the logger.
//
// It should write an error the way the logger writes one: quoted, with
// control and format characters escaped. Today the only catalog is a stub
// with a fixed error and the verifier's reasons are fixed words, so the
// text is not yet under a manifest's control; the real catalog reads
// manifest files, and its errors will name paths and quote what it read.
func TestReviewStartFailureWritesControlCharactersToStderr(t *testing.T) {
	old := openCatalog
	t.Cleanup(func() { openCatalog = old })

	openCatalog = func(context.Context, string, catalog.Options) (mcpserver.Catalog, error) {
		return nil, &os.PathError{Op: "open", Path: "docs/" + reviewHostile + "/knowledge.yaml", Err: os.ErrNotExist}
	}
	code, out, errOut := run(t, "mcp")
	if code == ExitOK || out != "" {
		t.Fatalf("code %d, stdout %q", code, out)
	}
	if found := reviewRaw(errOut); len(found) > 0 {
		t.Errorf("the catalog cannot be opened: standard error holds %v: %q", found, errOut)
	}

	openCatalog = func(context.Context, string, catalog.Options) (mcpserver.Catalog, error) {
		return reasonsCatalog{reasons: []string{"signature_invalid", "key " + reviewHostile}}, nil
	}
	code, out, errOut = run(t, "mcp")
	if code != ExitFindings || out != "" || !strings.Contains(errOut, mcpserver.CodeManifestRefused) {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out, errOut)
	}
	if found := reviewRaw(errOut); len(found) > 0 {
		t.Errorf("the manifest is refused: standard error holds %v: %q", found, errOut)
	}
}

// TestReviewSessionErrorOnStderr runs the command over stdio and gives it
// lines that end the session, with terminal control characters in them. The
// error the command writes when the session ends is text of the JSON
// decoder, which quotes the byte it stopped at: nothing of the client's
// line reaches standard error raw. The exit code is not ExitOK, so a
// client that lost its server this way can tell.
func TestReviewSessionErrorOnStderr(t *testing.T) {
	withCatalog(t, mcpserver.TierUnsigned)
	handshake := strings.SplitN(session, "\n", 3)
	for _, line := range []string{
		reviewHostile,
		"\x1b]0;owned\x07",
		`{"jsonrpc":"2.0","id":"` + "\x1b]0;owned\x07\u202e" + `","method":` + "\x1b[2J}",
		`{"jsonrpc":"\u001b]0;owned\u0007","id":1,"method":"ping"}`,
		"\u202e",
		"not json",
	} {
		in, client := io.Pipe()
		var out, errOut syncBuffer
		app := New("1.2.3", in, &out, &errOut)
		exit := make(chan int, 1)
		go func() { exit <- app.Run([]string{"mcp"}) }()
		go func() {
			_, _ = io.WriteString(client, handshake[0]+"\n"+handshake[1]+"\n"+line+"\n")
		}()
		select {
		case code := <-exit:
			if code == ExitOK {
				t.Errorf("the line %q ended the session with the exit code %d and standard error %q", line, code, errOut.String())
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("the line %q: the command did not stop", line)
		}
		client.Close()
		if found := reviewRaw(errOut.String()); len(found) > 0 {
			t.Errorf("the line %q: standard error holds %v: %q", line, found, errOut.String())
		}
		if !strings.HasPrefix(errOut.String(), "dkcp mcp: ") && !strings.HasPrefix(errOut.String(), "time=") {
			t.Errorf("the line %q: standard error says %q", line, errOut.String())
		}
	}
}

// reviewStopSoon makes a server that starts against the test's
// expectation stop after two seconds, so that the test fails and does not
// hang.
func reviewStopSoon(t *testing.T) {
	t.Helper()
	old := serveContext
	serveContext = func() (context.Context, context.CancelFunc) {
		ctx, cancel := context.WithCancel(context.Background())
		timer := time.AfterFunc(2*time.Second, cancel)
		return ctx, func() { timer.Stop(); cancel() }
	}
	t.Cleanup(func() { serveContext = old })
}

// TestReviewTokenFile reads the bearer token from files of every kind the
// review could think of. A token is taken only from a regular file (also
// through a symbolic link, whose target's permissions are the ones
// checked), without one line break at its end; a file that holds anything
// but one token of visible ASCII does not start the server. No message
// holds the token.
//
// Adapted with R7: the review found that all white space around the token
// was dropped and pinned it. Now one trailing line break is, and a file with
// other white space around the token does not start the server.
func TestReviewTokenFile(t *testing.T) {
	withCatalog(t, mcpserver.TierUnsigned)
	reviewStopSoon(t)
	const token = "0123456789abcdef0123456789abcdef"
	dir := t.TempDir()
	write := func(name, content string, mode os.FileMode) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		return path
	}

	// What bearerToken returns.
	var warn bytes.Buffer
	for name, content := range map[string]string{
		"a line feed after it":       token + "\n",
		"a carriage return and a LF": token + "\r\n",
	} {
		if got, err := bearerToken("", write("ok", content, 0o600), errTerminal(&warn)); err != nil || got != token {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	if _, err := bearerToken("", dir, errTerminal(io.Discard)); err == nil {
		t.Error("a directory was accepted as the token file")
	}
	if _, err := bearerToken("", filepath.Join(dir, "missing"), errTerminal(&warn)); err == nil {
		t.Error("a file that does not exist was accepted")
	}
	if _, err := bearerToken("", write("exact", strings.Repeat("a", maxTokenFileBytes), 0o600), errTerminal(&warn)); err != nil {
		t.Errorf("a file of exactly the limit: %v", err)
	}
	if warn.Len() != 0 {
		t.Errorf("a warning about a file only its owner can read: %q", warn.String())
	}

	// A symbolic link is followed, and the permissions that count are
	// those of the file it names.
	shared := write("shared", token+"\n", 0o644)
	link := filepath.Join(dir, "link")
	if err := os.Symlink(shared, link); err == nil {
		info, statErr := os.Stat(shared)
		if statErr != nil {
			t.Fatal(statErr)
		}
		_, modeIsKnown := tokenFileIsPrivate(info)
		got, err := bearerToken("", link, errTerminal(&warn))
		if err != nil || got != token {
			t.Errorf("through a symbolic link: %q, %v", got, err)
		}
		if warned := strings.Contains(warn.String(), "is readable by other users"); warned != modeIsKnown {
			t.Errorf("through a symbolic link to a file others can read: warning %q", warn.String())
		}
		if strings.Contains(warn.String(), token) {
			t.Errorf("the warning holds the token: %q", warn.String())
		}
	}

	// What the command does with a file that holds no usable token. The
	// address is loopback with port 0, and the server must not get as far
	// as binding it.
	for name, content := range map[string]string{
		"spaces and tabs around it":   " \t" + token + "\t \n\n",
		"a space before it":           " " + token + "\n",
		"a tab after it":              token + "\t\n",
		"a carriage return after it":  token + "\r",
		"two line feeds after it":     token + "\n\n",
		"a no-break space before it":  "\u00a0" + token + "\n",
		"two tokens on two lines":     token + "\n" + token + "\n",
		"a token and a comment":       token + " # prod\n",
		"a byte order mark before it": "\ufeff" + token + "\n",
		"a NUL in it":                 token[:16] + "\x00" + token[16:],
		"a token that is too short":   token[:mcpserver.MinBearerTokenBytes-1] + "\n",
		"letters that are not ASCII":  strings.Repeat("\u00e9", 32),
		"only white space":            " \r\n\t\n",
		"nothing":                     "",
		"more than the limit":         strings.Repeat("a", maxTokenFileBytes+1),
		"an escape sequence in it":    token + "\x1b[2J",
	} {
		path := write("bad", content, 0o600)
		code, out, errOut := run(t, "mcp", "--transport", "http", "--listen", "127.0.0.1:0", "--bearer-token-file", path)
		if code != ExitUsage || out != "" || strings.Contains(errOut, "listening on") {
			t.Errorf("%s: code %d, stdout %q, stderr %q", name, code, out, errOut)
		}
		if strings.Contains(errOut, token[:16]) || strings.Contains(errOut, "\x1b") || strings.Contains(errOut, "\x00") {
			t.Errorf("%s: standard error holds part of the file: %q", name, errOut)
		}
	}

	// The same for the environment variable.
	t.Setenv("DKCP_REVIEW_TOKEN", token+"\n"+token)
	code, _, errOut := run(t, "mcp", "--transport", "http", "--listen", "127.0.0.1:0", "--bearer-token-env", "DKCP_REVIEW_TOKEN")
	if code != ExitUsage || !strings.Contains(errOut, mcpserver.CodeBearerTokenWeak) || strings.Contains(errOut, token) {
		t.Errorf("two tokens in the environment variable: code %d, stderr %q", code, errOut)
	}
}

// TestReviewHTTPNeedsATokenOffLoopback runs the command with listen
// addresses that are not loopback, or that only look like it, and no
// token. The command refuses each before it binds anything.
func TestReviewHTTPNeedsATokenOffLoopback(t *testing.T) {
	withCatalog(t, mcpserver.TierUnsigned)
	reviewStopSoon(t)
	for _, listen := range []string{
		"0.0.0.0:0", ":0", "[::]:0", "0:0", "192.0.2.1:0", "[2001:db8::1]:0", "[fe80::1%lo0]:0", "[::1%lo0]:0",
		"127.1:0", "2130706433:0", "0x7f.0.0.1:0", "127.0.0.1.example.org:0", "localhost.:0", "localhost.example.org:0",
		"LOCALHOST6:0", "ip6-localhost:0", "[::ffff:192.0.2.1]:0", "*:0",
	} {
		code, out, errOut := run(t, "mcp", "--transport", "http", "--listen", listen)
		if code != ExitUsage || out != "" || !strings.Contains(errOut, mcpserver.CodeBearerTokenRequired) || strings.Contains(errOut, "listening on") {
			t.Errorf("--listen %s without a token: code %d, stderr %q", listen, code, errOut)
		}
	}
	// A token on the command line is not possible: there is no such flag.
	code, _, errOut := run(t, "mcp", "--transport", "http", "--bearer-token", "0123456789abcdef0123456789abcdef")
	if code != ExitUsage || strings.Contains(errOut, "listening on") {
		t.Errorf("--bearer-token: code %d, stderr %q", code, errOut)
	}
}
