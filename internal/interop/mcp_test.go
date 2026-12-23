package interop

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
)

// fakeMCPArg makes the test binary act as an MCP server in place of running the tests. The MCP subject starts a
// server process and speaks to it over pipes, so its handling of a server that hangs, exits or floods can only
// be tested with a real process. This one needs no Node.
const fakeMCPArg = "interop-fake-mcp-server"

func TestMain(m *testing.M) {
	if len(os.Args) > 2 && os.Args[1] == fakeMCPArg {
		fakeMCP(os.Args[2])
		return
	}
	os.Exit(m.Run())
}

// fakeLongLine is how much the "flood" server writes without a line end.
const fakeLongLine = 1 << 20

// fakeMCP serves on standard input and output until its input ends. The mode says where it misbehaves:
//
//	serve           answers everything
//	refuse          prints an error and exits, as the bridge does on a manifest it rejects
//	silent          never answers
//	hang-on-search  completes the handshake and tools/list, then never answers a tools/call
//	flood           answers the first request with one endless line
//	sleep           reads nothing and stays for a minute: a command-line tool that hangs
func fakeMCP(mode string) {
	if mode == "sleep" {
		time.Sleep(time.Minute)
		return
	}
	if mode == "refuse" {
		fmt.Fprintln(os.Stderr, "  [kcp-mcp] warning: something minor")
		fmt.Fprintln(os.Stderr, "Error: Invalid manifest m.yaml:\nUnit 'a': missing required field 'audience'")
		os.Exit(1)
	}
	out := bufio.NewWriter(os.Stdout)
	reply := func(id int, result any) {
		line, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
		out.Write(line)
		out.WriteByte('\n')
		out.Flush()
	}
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		var req struct {
			ID     *int   `json:"id"`
			Method string `json:"method"`
		}
		if json.Unmarshal(in.Bytes(), &req) != nil || req.ID == nil {
			continue // a notification
		}
		switch {
		case mode == "silent":
		case mode == "flood":
			out.WriteString(strings.Repeat("x", fakeLongLine))
			out.Flush()
		case req.Method == "initialize":
			reply(*req.ID, map[string]any{
				"protocolVersion": mcpProtocol,
				"serverInfo":      map[string]any{"name": "fake", "version": "1.2.3"},
			})
		case req.Method == "tools/list":
			// A message that answers nothing comes first; the client must skip it.
			out.WriteString(`{"jsonrpc":"2.0","method":"notifications/message"}` + "\n")
			reply(*req.ID, map[string]any{"tools": []any{map[string]any{
				"name": "search_knowledge",
				"inputSchema": map[string]any{"properties": map[string]any{
					"query": map[string]any{}, "as_of": map[string]any{},
				}},
			}}})
		case req.Method == "tools/call" && mode == "hang-on-search":
		case req.Method == "tools/call":
			reply(*req.ID, map[string]any{"content": []any{map[string]any{
				"type": "text",
				"text": `[{"id":"a","path":"docs/a.md","score":5,"match_reason":["trigger"]}]`,
			}}})
		}
	}
}

// fakeSubject is the MCP subject with the test binary as its server.
func fakeSubject(t *testing.T, mode string, timeout time.Duration) *MCP {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	m := NewMCP(Env{Root: t.TempDir(), Home: t.TempDir(), Timeout: timeout})
	m.command = func(string) (string, []string) { return self, []string{fakeMCPArg, mode} }
	return m
}

// A time limit long enough that only a broken harness reaches it, and one short enough to wait for.
const (
	fakeGenerous = 30 * time.Second
	fakeShort    = 300 * time.Millisecond
)

func fakeRequest() Request {
	budget := 1000
	return Request{Question: "deploy", AsOf: "2026-06-15", MaxTokenBudget: &budget}
}

func TestMCPQueryAgainstAServerThatAnswers(t *testing.T) {
	t.Parallel()
	out, raw, err := fakeSubject(t, "serve", fakeGenerous).Query(context.Background(), "m.yaml", fakeRequest())
	if err != nil {
		t.Fatal(err)
	}
	want := []Result{{Rank: 1, ID: "a", Score: 5, MatchReason: []string{"trigger"}, Path: "docs/a.md"}}
	if !reflect.DeepEqual(out.Results, want) || out.Error != "" {
		t.Errorf("outcome %+v", out)
	}
	if !reflect.DeepEqual(out.NotAccepted, []string{"max_token_budget"}) {
		t.Errorf("fields not accepted: %v", out.NotAccepted)
	}
	if raw.TimedOut != 0 || len(raw.Response) == 0 || len(raw.Text) == 0 {
		t.Errorf("raw %+v", raw)
	}
}

// A server that exits before the handshake refused the manifest: the record keeps its error.
func TestMCPQueryAgainstAServerThatRefuses(t *testing.T) {
	t.Parallel()
	out, raw, err := fakeSubject(t, "refuse", fakeGenerous).Query(context.Background(), "m.yaml", fakeRequest())
	if err != nil {
		t.Fatal(err)
	}
	if out.Error != "Error: Invalid manifest m.yaml:\nUnit 'a': missing required field 'audience'" {
		t.Errorf("error %q", out.Error)
	}
	if raw.TimedOut != 0 || !strings.Contains(string(raw.Stderr), "warning: something minor") {
		t.Errorf("raw %+v", raw)
	}
}

// A server that hangs is recorded as giving no answer in time, never as refusing the manifest, and it does not
// end the run with an error.
func TestMCPQueryAgainstAServerThatHangs(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		mode    string
		timeout time.Duration
		// notAccepted is known only when the server got as far as listing its tools.
		notAccepted []string
	}{
		{"silent", fakeShort, []string{}},
		// So short that it has passed before the process is started.
		{"silent", time.Nanosecond, []string{}},
		// Long enough for the handshake to complete on a slow machine before the search hangs.
		{"hang-on-search", 3 * time.Second, []string{"max_token_budget"}},
	} {
		t.Run(tc.mode+" "+tc.timeout.String(), func(t *testing.T) {
			t.Parallel()
			out, raw, err := fakeSubject(t, tc.mode, tc.timeout).Query(context.Background(), "m.yaml", fakeRequest())
			if err != nil {
				t.Fatalf("a hang is a result, got the error %v", err)
			}
			if raw.TimedOut != tc.timeout || raw.ExitCode != nil || len(raw.Stderr) != 0 || len(raw.Response) != 0 {
				t.Errorf("raw %+v", raw)
			}
			if want := "no result within " + tc.timeout.String(); out.Error != want || len(out.Results) != 0 {
				t.Errorf("outcome %+v, want the error %q", out, want)
			}
			if !reflect.DeepEqual(out.NotAccepted, tc.notAccepted) {
				t.Errorf("fields not accepted: %v, want %v", out.NotAccepted, tc.notAccepted)
			}
			// The record follows from the raw output again.
			again, err := normaliseMCPQuery(raw)
			if err != nil || again.Error != out.Error {
				t.Errorf("renormalised: %+v, %v", again, err)
			}
		})
	}
}

// The caller's own cancellation is neither a timeout nor a refusal: it is an error, and nothing is recorded.
func TestMCPQueryCancelledByTheCaller(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(fakeShort, cancel)
	_, _, err := fakeSubject(t, "silent", fakeGenerous).Query(ctx, "m.yaml", fakeRequest())
	if !errors.Is(err, context.Canceled) {
		t.Errorf("got %v, want context.Canceled", err)
	}
}

// One line of the server's output is read up to the limit and no further.
func TestMCPLineLimit(t *testing.T) {
	t.Parallel()
	m := fakeSubject(t, "flood", fakeGenerous)
	m.maxLine = 4096
	_, _, err := m.Query(context.Background(), "m.yaml", fakeRequest())
	if err == nil || !strings.Contains(err.Error(), "over 4096 bytes") {
		t.Fatalf("got %v, want a refusal of the long line", err)
	}

	// Under the limit the same server would have to send a megabyte first; here the limit is above the line of
	// an ordinary answer and the answer is read whole.
	m = fakeSubject(t, "serve", fakeGenerous)
	m.maxLine = 4096
	if _, _, err := m.Query(context.Background(), "m.yaml", fakeRequest()); err != nil {
		t.Errorf("an answer under the limit: %v", err)
	}
}

func TestMCPHandshake(t *testing.T) {
	t.Parallel()
	info, fields, err := fakeSubject(t, "serve", fakeGenerous).Handshake(context.Background(), "m.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if info != (ServerInfo{Name: "fake", Version: "1.2.3", ProtocolVersion: mcpProtocol}) {
		t.Errorf("server info %+v", info)
	}
	if !reflect.DeepEqual(fields, []string{"as_of", "query"}) {
		t.Errorf("fields %v", fields)
	}
}

// A command-line tool that hangs is stopped at the time limit, and that is a result with no exit code. One that
// exits is a result with its exit code and output.
func TestRunTimeLimit(t *testing.T) {
	t.Parallel()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	env := Env{Root: t.TempDir(), Home: t.TempDir(), Timeout: fakeShort}
	raw, err := env.run(context.Background(), self, fakeMCPArg, "sleep")
	if err != nil {
		t.Fatalf("a hang is a result, got the error %v", err)
	}
	if raw.TimedOut != fakeShort || raw.ExitCode != nil {
		t.Errorf("raw %+v", raw)
	}
	for _, normalise := range []func(Raw) error{
		func(r Raw) error { _, err := normaliseCLIValidate(r); return err },
		func(r Raw) error { _, err := normaliseCLIQuery(r); return err },
		func(r Raw) error { _, err := normaliseParserValidate("tool", r); return err },
	} {
		if err := normalise(raw); err != nil {
			t.Errorf("the timeout does not normalise: %v", err)
		}
	}

	env.Timeout = fakeGenerous
	raw, err = env.run(context.Background(), self, fakeMCPArg, "refuse")
	if err != nil {
		t.Fatal(err)
	}
	if raw.TimedOut != 0 || raw.ExitCode == nil || *raw.ExitCode != 1 || !strings.Contains(string(raw.Stderr), "Invalid manifest") {
		t.Errorf("raw %+v", raw)
	}
}

// brokenPipe is the input of a server that has already exited.
type brokenPipe struct{}

func (brokenPipe) Write([]byte) (int, error) {
	return 0, &os.PathError{Op: "write", Path: "|1", Err: syscall.EPIPE}
}
func (brokenPipe) Close() error { return nil }

// A server that exits before the request is written is the same as one that exits after: the call ends with
// io.EOF, which open turns into the record of a refused manifest. Without this the outcome depends on timing.
func TestCallToAServerThatIsGoneIsAnEndOfOutput(t *testing.T) {
	t.Parallel()
	sess := &mcpSession{
		ctx:    context.Background(),
		stdin:  brokenPipe{},
		stdout: bufio.NewScanner(strings.NewReader("")),
	}
	if _, err := sess.call("initialize", map[string]any{}); !errors.Is(err, io.EOF) {
		t.Errorf("got %v, want io.EOF", err)
	}
}

// The time limit still wins over a closed pipe: a server stopped by the limit is a timeout, not a refusal.
func TestCallToAServerStoppedByTheTimeLimitIsATimeout(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithDeadline(context.Background(), time.Unix(0, 0))
	defer cancel()
	sess := &mcpSession{ctx: ctx, timeout: time.Second, stdin: brokenPipe{}, stdout: bufio.NewScanner(strings.NewReader(""))}
	var timeout *mcpTimeoutError
	if _, err := sess.call("initialize", map[string]any{}); !errors.As(err, &timeout) {
		t.Errorf("got %v, want a time limit error", err)
	}
}

// A request that cannot be encoded is not a server that is gone: the record must not say "refused".
func TestCallWithAValueThatCannotBeEncodedIsNotAnEndOfOutput(t *testing.T) {
	t.Parallel()
	sess := &mcpSession{ctx: context.Background(), stdin: brokenPipe{}, stdout: bufio.NewScanner(strings.NewReader(""))}
	_, err := sess.call("tools/call", map[string]any{"limit": math.NaN()})
	var unsupported *json.UnsupportedValueError
	if errors.Is(err, io.EOF) || !errors.As(err, &unsupported) {
		t.Errorf("got %v, want the encoding error", err)
	}
}
