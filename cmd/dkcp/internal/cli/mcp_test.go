package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/descoped/dkcp/cmd/dkcp/internal/catalog"
	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/cmd/dkcp/internal/usage"
)

// stubCatalog is a catalog of one manifest with two units: one for agents
// and one for people.
type stubCatalog struct {
	tier string
}

func (c stubCatalog) Manifests(context.Context) ([]mcpserver.Manifest, error) {
	return []mcpserver.Manifest{{Project: "CLI Test", Trust: mcpserver.Trust{Tier: c.tier, Reasons: []string{"stub"}}}}, nil
}

func (stubCatalog) Units(context.Context, string) ([]mcpserver.Unit, error) {
	return []mcpserver.Unit{
		{ID: "for-agents", Path: "a.md", Intent: "for agents", Audience: []string{"agent"}},
		{ID: "for-people", Path: "p.md", Intent: "for people", Audience: []string{"human"}},
	}, nil
}

func (stubCatalog) Search(context.Context, mcpserver.SearchRequest) (mcpserver.SearchResponse, error) {
	return mcpserver.SearchResponse{}, nil
}

func (stubCatalog) Read(_ context.Context, ref mcpserver.UnitRef, _ int64) (mcpserver.Content, error) {
	return mcpserver.Content{Data: []byte("content of " + ref.Unit)}, nil
}

// withCatalog makes the mcp command serve the stub and records the
// manifest path it was asked to open.
func withCatalog(t *testing.T, tier string) *string {
	t.Helper()
	opened := new(string)
	// The developer's own usage log and allowlist are not part of a test.
	t.Setenv(usage.EnvPath, "")
	setHome(t, t.TempDir())
	old := openCatalog
	openCatalog = func(_ context.Context, path string, _ catalog.Options) (mcpserver.Catalog, error) {
		*opened = path
		return stubCatalog{tier: tier}, nil
	}
	t.Cleanup(func() { openCatalog = old })
	return opened
}

// setHome makes dir the home directory on every system.
func setHome(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}

// runSession runs dkcp with an MCP client's messages on standard input.
// Like a client, it keeps standard input open until every answer has come,
// then closes it, which ends the server.
func runSession(t *testing.T, answers int, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	return runSessionWith(t, session, answers, args...)
}

func runSessionWith(t *testing.T, messages string, answers int, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	in, client := io.Pipe()
	var out, errOut syncBuffer
	app := New("1.2.3", in, &out, &errOut)
	exit := make(chan int, 1)
	go func() { exit <- app.Run(args) }()
	go func() { _, _ = io.WriteString(client, messages) }()

	deadline := time.After(10 * time.Second)
	for strings.Count(out.String(), "\n") < answers {
		select {
		case code := <-exit:
			client.Close()
			return code, out.String(), errOut.String()
		case <-deadline:
			client.Close()
			<-exit
			t.Fatalf("%v: %d answers after ten seconds:\n%s\n%s", args, strings.Count(out.String(), "\n"), out.String(), errOut.String())
		case <-time.After(5 * time.Millisecond):
		}
	}
	client.Close()
	select {
	case code = <-exit:
	case <-time.After(10 * time.Second):
		t.Fatalf("%v: the server did not stop when standard input closed", args)
	}
	return code, out.String(), errOut.String()
}

func TestMCPHelp(t *testing.T) {
	code, out, errOut := run(t, "help", "mcp")
	if code != ExitOK || errOut != "" {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	for _, want := range []string{"usage: dkcp mcp", "-manifest", "-transport", "-listen", "-agent-only",
		"-sensitivity-max", "-bearer-token-env", "-bearer-token-file", "-require-trusted", "not access control",
		"-allowlist", "-origin", "-allow-derived-origin", "-scorer", "-usage-log", "-usage-log-text", "KCP_USAGE_DB",
		"-rollback-check", "DKCP_TRUST_STATE"} {
		if !strings.Contains(out, want) {
			t.Errorf("the help text lacks %q:\n%s", want, out)
		}
	}
	// No flag takes the token itself: it would show in the process list.
	if regexp.MustCompile(`(?m)^\s+-(bearer-)?token(\s|$)`).MatchString(out) {
		t.Errorf("a flag takes the bearer token as its value:\n%s", out)
	}
}

func TestMCPUsageErrors(t *testing.T) {
	withCatalog(t, mcpserver.TierUnsigned)
	t.Setenv("DKCP_TEST_EMPTY", "")
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"an unknown transport", []string{"--transport", "sse"}, "unknown transport"},
		{"--listen with stdio", []string{"--listen", "127.0.0.1:9000"}, "require --transport http"},
		{"a token with stdio", []string{"--bearer-token-env", "X"}, "require --transport http"},
		{"--listen and --port", []string{"--transport", "http", "--listen", "127.0.0.1:1", "--port", "2"}, "mutually exclusive"},
		{"a port out of range", []string{"--transport", "http", "--port", "70000"}, "--port must be"},
		{"two manifests", []string{"a.yaml", "b.yaml"}, "at most one manifest"},
		{"the manifest twice", []string{"--manifest", "a.yaml", "b.yaml"}, "set twice"},
		{"a token variable that is not set", []string{"--transport", "http", "--bearer-token-env", "DKCP_TEST_UNSET_VARIABLE"}, "empty or not set"},
		{"a token variable that is empty", []string{"--transport", "http", "--bearer-token-env", "DKCP_TEST_EMPTY"}, "empty or not set"},
		{"a token file that does not exist", []string{"--transport", "http", "--bearer-token-file", filepath.Join(t.TempDir(), "none")}, "--bearer-token-file"},
		{"two token sources", []string{"--transport", "http", "--bearer-token-env", "A", "--bearer-token-file", "b"}, "mutually exclusive"},
		{"an unknown ceiling", []string{"--sensitivity-max", "secret"}, "sensitivity"},
		{"a call timeout of zero", []string{"--call-timeout", "0s"}, "--call-timeout must be above zero [usage_error]"},
		{"a content limit above any answer", []string{"--max-content-bytes", "17000000"}, mcpserver.CodeConfigInvalid},
		{"an empty origin", []string{"--origin", ""}, "--origin is empty"},
		{"an empty allowlist path", []string{"--allowlist="}, "--allowlist is empty"},
		{"query text without the usage log", []string{"--usage-log-text"}, "requires --usage-log"},
		{"a content limit of zero", []string{"--max-content-bytes", "0"}, "--max-content-bytes"},
		{"an address that is not loopback, without a token", []string{"--transport", "http", "--listen", "0.0.0.0:8000"}, mcpserver.CodeBearerTokenRequired},
		{"every interface, without a token", []string{"--transport", "http", "--listen", ":8000"}, mcpserver.CodeBearerTokenRequired},
		{"an origin that is not one", []string{"--transport", "http", "--allow-origin", "*"}, mcpserver.CodeOriginInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, errOut := run(t, append([]string{"mcp"}, tt.args...)...)
			if code != ExitUsage || out != "" || !strings.Contains(errOut, tt.want) {
				t.Errorf("code %d, stdout %q, stderr %q, want %q", code, out, errOut, tt.want)
			}
			// Every refusal is one line that ends in a stable code.
			if !regexp.MustCompile(`^dkcp mcp: [^\n]+ \[[a-z_]+\]\n$`).MatchString(errOut) {
				t.Errorf("no code: %q", errOut)
			}
		})
	}
}

func TestMCPWeakTokenIsRefused(t *testing.T) {
	withCatalog(t, mcpserver.TierUnsigned)
	t.Setenv("DKCP_TEST_TOKEN", "short-token")
	code, _, errOut := run(t, "mcp", "--transport", "http", "--listen", "127.0.0.1:0", "--bearer-token-env", "DKCP_TEST_TOKEN")
	if code != ExitUsage || !strings.Contains(errOut, mcpserver.CodeBearerTokenWeak) || strings.Contains(errOut, "short-token") {
		t.Errorf("code %d, stderr %q", code, errOut)
	}
}

func TestMCPRefusedManifestIsAFinding(t *testing.T) {
	withCatalog(t, mcpserver.TierFailed)
	code, out, errOut := run(t, "mcp")
	if code != ExitFindings || out != "" || !strings.Contains(errOut, mcpserver.CodeManifestRefused) ||
		!strings.Contains(errOut, "stub") {
		t.Errorf("code %d, stdout %q, stderr %q", code, out, errOut)
	}

	withCatalog(t, mcpserver.TierUnsigned)
	code, _, errOut = run(t, "mcp", "--require-trusted")
	if code != ExitFindings || !strings.Contains(errOut, mcpserver.CodeManifestUntrusted) {
		t.Errorf("--require-trusted: code %d, stderr %q", code, errOut)
	}
}

// session is what an MCP client writes on standard input: the handshake
// and two calls of get_unit.
const session = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get_unit","arguments":{"unit_id":"for-agents"}}}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"get_unit","arguments":{"unit_id":"for-people"}}}
`

func TestMCPStdio(t *testing.T) {
	opened := withCatalog(t, mcpserver.TierUnsigned)

	// The manifest may stand before the flags, as with the reference server,
	// or after them.
	for _, args := range [][]string{
		{"mcp", "docs/knowledge.yaml", "--agent-only"},
		{"mcp", "--agent-only", "docs/knowledge.yaml"},
		{"mcp", "--agent-only", "--manifest", "docs/knowledge.yaml"},
	} {
		code, out, errOut := runSession(t, 3, args...)
		if code != ExitOK {
			t.Fatalf("%v: code %d, stderr %q", args, code, errOut)
		}
		if *opened != "docs/knowledge.yaml" {
			t.Errorf("%v: opened %q", args, *opened)
		}
		// The server answers calls as they finish, so the answers are
		// found by their id.
		answer := map[int]string{}
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			for id := 1; id <= 3; id++ {
				if strings.Contains(line, fmt.Sprintf(`"id":%d,`, id)) {
					answer[id] = line
				}
			}
		}
		if len(answer) != 3 {
			t.Fatalf("%v: want three responses on standard output:\n%s", args, out)
		}
		if !strings.Contains(answer[1], `"name":"dkcp"`) || !strings.Contains(answer[1], `"version":"1.2.3"`) {
			t.Errorf("initialize: %s", answer[1])
		}
		if !strings.Contains(answer[2], "content of for-agents") {
			t.Errorf("get_unit: %s", answer[2])
		}
		// --agent-only: the unit for people does not exist for this client.
		if !strings.Contains(answer[3], mcpserver.CodeUnitNotFound) || strings.Contains(answer[3], "content of") {
			t.Errorf("get_unit of a hidden unit: %s", answer[3])
		}
	}

	code, out, _ := runSession(t, 3, "mcp")
	if code != ExitOK || *opened != "knowledge.yaml" || !strings.Contains(out, "content of for-people") {
		t.Errorf("the default: code %d, opened %q, stdout %s", code, *opened, out)
	}
}

// syncBuffer is a buffer that one goroutine writes and another reads.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestMCPHTTP(t *testing.T) {
	withCatalog(t, mcpserver.TierUnsigned)
	const token = "0123456789abcdef0123456789abcdef"
	tokenFile := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenFile, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	old := serveContext
	serveContext = func() (context.Context, context.CancelFunc) { return ctx, cancel }
	t.Cleanup(func() { serveContext = old })

	var out, errOut syncBuffer
	app := New("1.2.3", strings.NewReader(""), &out, &errOut)
	exit := make(chan int, 1)
	go func() {
		exit <- app.Run([]string{"mcp", "--transport", "http", "--listen", "127.0.0.1:0", "--bearer-token-file", tokenFile})
	}()
	stopped := false
	defer func() {
		cancel()
		if !stopped {
			<-exit
		}
	}()

	// The command says where it listens on standard error.
	listening := regexp.MustCompile(`listening on (http://127\.0\.0\.1:\d+/mcp)`)
	var url string
	for deadline := time.Now().Add(10 * time.Second); url == "" && time.Now().Before(deadline); {
		if m := listening.FindStringSubmatch(errOut.String()); m != nil {
			url = m[1]
			break
		}
		select {
		case code := <-exit:
			stopped = true
			t.Fatalf("the command stopped with code %d: %s", code, errOut.String())
		case <-time.After(10 * time.Millisecond):
		}
	}
	if url == "" {
		t.Fatalf("the command did not say where it listens: %s", errOut.String())
	}

	client := &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}, Timeout: 10 * time.Second}
	post := func(auth string) (int, string) {
		body := strings.SplitN(session, "\n", 2)[0]
		req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		return res.StatusCode, string(data)
	}
	if status, body := post(""); status != http.StatusUnauthorized {
		t.Errorf("no token: status %d: %s", status, body)
	}
	if status, body := post("Bearer " + strings.Repeat("0", 32)); status != http.StatusUnauthorized {
		t.Errorf("a wrong token: status %d: %s", status, body)
	}
	if status, body := post("Bearer " + token); status != http.StatusOK || !strings.Contains(body, `"name":"dkcp"`) {
		t.Errorf("the token from the file: status %d: %s", status, body)
	}

	cancel()
	select {
	case code := <-exit:
		stopped = true
		if code != ExitOK {
			t.Errorf("exit code %d after the stop signal: %s", code, errOut.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the command did not stop")
	}
	if out.String() != "" {
		t.Errorf("the HTTP transport wrote to standard output: %q", out.String())
	}
	if strings.Contains(errOut.String(), token) {
		t.Errorf("the token is in the log: %s", errOut.String())
	}
}

// TestTokenText pins what is stripped from a token's source: one line break
// at the end, and nothing else.
func TestTokenText(t *testing.T) {
	for in, want := range map[string]string{
		"t": "t", "t\n": "t", "t\r\n": "t", "t\n\n": "t\n", " t": " t", "t ": "t ", "t \n": "t ",
		"\nt": "\nt", "\tt\t\r\n": "\tt\t", "t\u00a0\n": "t\u00a0", "": "",
		"t\r": "t\r", "\r": "\r", "t\n\r": "t\n\r", "t\r\r\n": "t\r", "\n": "", "\r\n": "",
	} {
		if got := tokenText(in); got != want {
			t.Errorf("tokenText(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestArgumentsCannotForgeALine puts text that acts on a terminal in every
// argument the command repeats, for each command.
func TestArgumentsCannotForgeALine(t *testing.T) {
	withCatalog(t, mcpserver.TierUnsigned)
	for _, args := range [][]string{
		{reviewHostile},
		{"help", reviewHostile},
		{"mcp", "--" + reviewHostile},
		{"mcp", "--port", reviewHostile},
		{"mcp", "--transport", reviewHostile},
		{"mcp", "--sensitivity-max", reviewHostile},
		{"mcp", "--transport", "http", "--listen", reviewHostile},
		{"mcp", "--transport", "http", "--listen", "127.0.0.1:" + reviewHostile},
		{"mcp", "--transport", "http", "--allow-host", reviewHostile},
		{"mcp", "--transport", "http", "--allow-origin", reviewHostile},
		{"mcp", "--transport", "http", "--bearer-token-env", reviewHostile},
		{"mcp", "--transport", "http", "--bearer-token-file", reviewHostile},
		{"stats", reviewHostile},
		{"stats", "--since", reviewHostile},
		{"stats", "--db", filepath.Join(t.TempDir(), reviewHostile)},
		{"version", "--" + reviewHostile},
	} {
		code, _, errOut := run(t, args...)
		if code == ExitOK || errOut == "" {
			t.Errorf("%q: code %d, stderr %q", args, code, errOut)
		}
		if found := reviewRaw(errOut); len(found) > 0 {
			t.Errorf("%q: standard error holds %v: %q", args, found, errOut)
		}
	}
}

// TestNilStartErrorIsReported gives the command a nil *StartError as an
// error, which errors.As finds. It must be reported, not dereferenced.
func TestNilStartErrorIsReported(t *testing.T) {
	old := openCatalog
	t.Cleanup(func() { openCatalog = old })
	openCatalog = func(context.Context, string, catalog.Options) (mcpserver.Catalog, error) {
		var none *mcpserver.StartError
		return nil, none
	}
	code, out, errOut := run(t, "mcp")
	if code != ExitUsage || out != "" || !strings.HasPrefix(errOut, "dkcp mcp: ") || !strings.Contains(errOut, "["+mcpserver.CodeCatalogFailed+"]") {
		t.Errorf("code %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestBearerToken(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string, mode os.FileMode) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
		// WriteFile applies the umask; the test needs the exact mode.
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		return path
	}
	t.Setenv("DKCP_TEST_TOKEN", "from-the-environment\n")

	var warn bytes.Buffer
	if got, err := bearerToken("DKCP_TEST_TOKEN", "", errTerminal(&warn)); err != nil || got != "from-the-environment" {
		t.Errorf("from the environment: %q, %v", got, err)
	}
	// A file only its owner can read gives no warning, on any system.
	if got, err := bearerToken("", write("private", "from-a-file\r\n", 0o600), errTerminal(&warn)); err != nil || got != "from-a-file" || warn.Len() != 0 {
		t.Errorf("from a file: %q, %v, warning %q", got, err, warn.String())
	}
	if got, err := bearerToken("", "", errTerminal(&warn)); err != nil || got != "" {
		t.Errorf("no source: %q, %v", got, err)
	}
	if _, err := bearerToken("", write("empty", " \n", 0o600), errTerminal(&warn)); err == nil {
		t.Error("an empty file was accepted")
	}
	if _, err := bearerToken("", write("big", strings.Repeat("a", maxTokenFileBytes+1), 0o600), errTerminal(&warn)); err == nil {
		t.Error("a file over the limit was accepted")
	}
	if _, err := bearerToken("A", "b", errTerminal(&warn)); err == nil || err.code != CodeUsage {
		t.Errorf("two sources: %v", err)
	}
	if warn.Len() != 0 {
		t.Errorf("a warning without a file other users can read: %q", warn.String())
	}

	// A file other users can read is accepted with a warning, where the
	// permission bits say who can read a file. Where they do not (Windows),
	// the command cannot tell and warns about nothing.
	shared := write("shared", "from-a-shared-file", 0o644)
	info, err := os.Stat(shared)
	if err != nil {
		t.Fatal(err)
	}
	_, modeIsKnown := tokenFileIsPrivate(info)
	got, r := bearerToken("", shared, errTerminal(&warn))
	if r != nil || got != "from-a-shared-file" {
		t.Errorf("a file other users can read: %q, %v", got, r)
	}
	if warned := strings.Contains(warn.String(), "is readable by other users") && strings.Contains(warn.String(), "["+CodeTokenFilePermissive+"]"); warned != modeIsKnown {
		t.Errorf("warning %q; permission bits are known here: %v", warn.String(), modeIsKnown)
	}
	if strings.Contains(warn.String(), "from-a-shared-file") {
		t.Errorf("the warning holds the token: %q", warn.String())
	}
}
