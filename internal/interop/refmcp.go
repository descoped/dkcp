package interop

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// MCP is the reference TypeScript MCP bridge: npm package kcp-mcp. It serves one manifest over the Model
// Context Protocol on standard input and output; a query is a call of its search_knowledge tool.
type MCP struct {
	env Env
	// command gives the program and arguments that serve a manifest. The tests put a stand-in server here.
	command func(manifestPath string) (name string, args []string)
	// maxLine bounds one line of the server's output, which is one JSON-RPC message.
	maxLine int
}

// NewMCP returns the subject for the bridge built under env.Work.
func NewMCP(env Env) *MCP {
	m := &MCP{env: env, maxLine: maxOutput}
	m.command = func(manifestPath string) (string, []string) {
		return "node", []string{filepath.Join(m.dir(), "dist", "cli.js"), manifestPath}
	}
	return m
}

// Name implements Subject.
func (*MCP) Name() string { return "kcp-mcp" }

func (m *MCP) dir() string {
	return filepath.Join(m.env.Work, "ref", "bridge", "typescript")
}

// Version implements Subject: the version of the npm package. The version the server reports about itself in
// the MCP handshake is a different number; see ServerInfo.
func (m *MCP) Version(context.Context) (string, error) {
	data, err := readBounded(filepath.Join(m.dir(), "package.json"), 1<<20)
	if err != nil {
		return "", err
	}
	var pkg struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return "", err
	}
	return pkg.Version, nil
}

// Validate implements Subject. The bridge has no validate operation.
func (*MCP) Validate(context.Context, string) (Validation, Raw, error) {
	return Validation{}, Raw{}, ErrUnsupported
}

// mcpArguments builds the arguments of a search_knowledge call. Every field of the request goes in under its
// name in SPEC §15, whether the tool declares it or not: what the tool does with a field it does not declare is
// part of what is observed.
func mcpArguments(req Request) map[string]any {
	args := map[string]any{"query": req.Question}
	for _, field := range req.setFields() {
		switch field {
		case "as_of":
			args[field] = req.AsOf
		case "audience":
			args[field] = req.Audience
		case "exclude_deprecated":
			args[field] = *req.ExcludeDeprecated
		case "exclude_stale":
			args[field] = *req.ExcludeStale
		case "federation_scope":
			args[field] = req.FederationScope
		case "has_capabilities":
			args[field] = req.HasCapabilities
		case "include_all_temporal":
			args[field] = true
		case "include_summaries":
			args[field] = *req.IncludeSummaries
		case "max_token_budget":
			args[field] = *req.MaxTokenBudget
		case "scope":
			args[field] = req.Scope
		case "sensitivity_max":
			args[field] = req.SensitivityMax
		}
	}
	return args
}

// Query implements Subject: one server process per query, a search_knowledge call, then the process is stopped.
func (m *MCP) Query(ctx context.Context, manifestPath string, req Request) (QueryOutcome, Raw, error) {
	notAccepted := []string{}
	sess, err := m.open(ctx, manifestPath)
	if err != nil {
		return noAnswer(err, req, notAccepted)
	}
	defer sess.close()

	declared, err := sess.searchFields()
	if err != nil {
		return noAnswer(err, req, notAccepted)
	}
	for _, field := range req.setFields() {
		if !slices.Contains(declared, field) {
			notAccepted = append(notAccepted, field)
		}
	}
	line, err := sess.call("tools/call", map[string]any{"name": "search_knowledge", "arguments": mcpArguments(req)})
	if err != nil {
		return noAnswer(err, req, notAccepted)
	}
	raw := Raw{Response: m.env.scrub(line)}
	text, _, err := mcpToolText(raw.Response)
	if err != nil {
		return QueryOutcome{}, raw, err
	}
	raw.Text = []byte(text)
	out, err := normaliseMCPQuery(raw)
	out.Request, out.NotAccepted = req, notAccepted
	return out, raw, err
}

// noAnswer turns the two ways a server gives no search result into the record of the query: it refused the
// manifest, or it gave no answer within the time limit. Both are something the server did. Any other failure is
// an error of the run.
func noAnswer(err error, req Request, notAccepted []string) (QueryOutcome, Raw, error) {
	var (
		refused *mcpStartError
		late    *mcpTimeoutError
		raw     Raw
	)
	switch {
	case errors.As(err, &refused):
		raw = Raw{Stderr: []byte(refused.message + "\n")}
	case errors.As(err, &late):
		raw = Raw{TimedOut: late.after}
	default:
		return QueryOutcome{}, Raw{}, err
	}
	out, err := normaliseMCPQuery(raw)
	out.Request, out.NotAccepted = req, notAccepted
	return out, raw, err
}

// normaliseMCPQuery reads what the bridge answered: the JSON-RPC response of the search_knowledge call, or,
// when the server refused to start on the manifest, what it printed on standard error.
func normaliseMCPQuery(raw Raw) (QueryOutcome, error) {
	out := QueryOutcome{Results: []Result{}, NotAccepted: []string{}}
	if raw.TimedOut > 0 {
		out.Error = timedOut(raw).Errors[0]
		return out, nil
	}
	if len(raw.Response) == 0 {
		msg := strings.TrimRight(string(raw.Stderr), "\n")
		if msg == "" {
			return out, fmt.Errorf("kcp-mcp: neither a response nor an error")
		}
		// The record keeps the error itself; the raw output also has the warnings printed before it.
		out.Error = msg
		if i := strings.LastIndex("\n"+msg, "\nError: "); i >= 0 {
			out.Error = msg[i:]
		}
		return out, nil
	}
	text, isError, err := mcpToolText(raw.Response)
	if err != nil {
		return out, err
	}
	return out, normaliseMCPSearch(text, isError, &out)
}

// ServerInfo is what the bridge says about itself in the MCP handshake.
type ServerInfo struct {
	Name            string `json:"name"`
	Version         string `json:"version"`
	ProtocolVersion string `json:"-"`
}

// Handshake starts the bridge on a manifest and returns its handshake answer and the input fields its
// search_knowledge tool declares.
func (m *MCP) Handshake(ctx context.Context, manifestPath string) (ServerInfo, []string, error) {
	sess, err := m.open(ctx, manifestPath)
	if err != nil {
		return ServerInfo{}, nil, err
	}
	defer sess.close()
	fields, err := sess.searchFields()
	return sess.info, fields, err
}

// normaliseMCPSearch reads the text of a search_knowledge result: a JSON array of results, a JSON object with
// an error code, or a sentence.
func normaliseMCPSearch(text string, isError bool, out *QueryOutcome) error {
	trimmed := strings.TrimSpace(text)
	switch {
	case strings.HasPrefix(trimmed, "["):
		var items []struct {
			ID                  string   `json:"id"`
			Path                string   `json:"path"`
			Score               int      `json:"score"`
			MatchReason         []string `json:"match_reason"`
			TokenEstimate       *int     `json:"token_estimate"`
			SummaryUnit         *string  `json:"summary_unit"`
			Caution             *string  `json:"caution"`
			MatchedAlias        *string  `json:"matched_alias"`
			RequiresAttestation bool     `json:"requires_attestation"`
		}
		if err := json.Unmarshal([]byte(trimmed), &items); err != nil {
			return fmt.Errorf("kcp-mcp: search result is not the expected JSON: %w", err)
		}
		for i, it := range items {
			out.Results = append(out.Results, Result{
				Rank:                i + 1,
				ID:                  it.ID,
				Score:               it.Score,
				MatchReason:         orEmpty(it.MatchReason),
				Path:                it.Path,
				Caution:             deref(it.Caution),
				TokenEstimate:       it.TokenEstimate,
				SummaryUnit:         deref(it.SummaryUnit),
				MatchedAlias:        deref(it.MatchedAlias),
				RequiresAttestation: it.RequiresAttestation,
			})
		}
	case strings.HasPrefix(trimmed, "{"):
		var obj struct {
			Error   string `json:"error"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal([]byte(trimmed), &obj); err != nil || obj.Error == "" {
			return fmt.Errorf("kcp-mcp: search result object has no error code: %s", firstLine([]byte(trimmed)))
		}
		out.Error, out.Message = obj.Error, obj.Message
	case isError:
		out.Error = text
	default:
		out.Message = text
	}
	return nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// mcpToolText takes the text content and the isError flag out of a tools/call response.
func mcpToolText(line []byte) (text string, isError bool, err error) {
	var resp struct {
		Result *struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(line, &resp); err != nil {
		return "", false, fmt.Errorf("kcp-mcp: response is not JSON: %w", err)
	}
	if resp.Error != nil {
		return fmt.Sprintf("JSON-RPC error %d: %s", resp.Error.Code, resp.Error.Message), true, nil
	}
	if resp.Result == nil {
		return "", false, fmt.Errorf("kcp-mcp: response has neither result nor error")
	}
	var parts []string
	for _, c := range resp.Result.Content {
		if c.Type == "text" {
			parts = append(parts, c.Text)
		}
	}
	return strings.Join(parts, "\n"), resp.Result.IsError, nil
}

// mcpStartError reports that the server exited before the handshake, with what it printed.
type mcpStartError struct {
	message string
}

func (e *mcpStartError) Error() string { return "kcp-mcp did not start: " + e.message }

// mcpTimeoutError reports that the server was stopped because the session's time limit passed.
type mcpTimeoutError struct {
	after time.Duration
}

func (e *mcpTimeoutError) Error() string { return fmt.Sprintf("kcp-mcp: no result within %s", e.after) }

// mcpSession is one running bridge process and the JSON-RPC conversation with it.
type mcpSession struct {
	// ctx ends when the session's time limit passes or the caller cancels; either stops the process.
	ctx     context.Context
	cancel  context.CancelFunc
	timeout time.Duration
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	// stdout gives one line at a time and refuses a line over maxLine bytes.
	stdout  *bufio.Scanner
	maxLine int
	stderr  *limitedBuffer
	nextID  int
	info    ServerInfo
}

// mcpProtocol is the protocol revision the harness offers. The server answers with the one it speaks.
const mcpProtocol = "2025-06-18"

// open starts the bridge on a manifest and completes the MCP handshake. The time limit covers the whole
// session, as it covers the whole run of a command-line tool.
func (m *MCP) open(ctx context.Context, manifestPath string) (*mcpSession, error) {
	timeout := m.env.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	name, args := m.command(manifestPath)
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = m.env.Root
	cmd.Env = m.env.environ()
	// A process of the server's own that outlives it must not keep Wait from returning.
	cmd.WaitDelay = 2 * time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	stderr := &limitedBuffer{}
	cmd.Stderr = stderr
	lines := bufio.NewScanner(stdout)
	lines.Buffer(make([]byte, 0, min(1<<16, m.maxLine)), m.maxLine)
	sess := &mcpSession{
		ctx: ctx, cancel: cancel, timeout: timeout, cmd: cmd,
		stdin: stdin, stdout: lines, maxLine: m.maxLine, stderr: stderr,
	}
	if err := cmd.Start(); err != nil {
		cancel()
		// A time limit that passes before the process exists is still the time limit.
		return nil, sess.ended(err)
	}

	line, err := sess.call("initialize", map[string]any{
		"protocolVersion": mcpProtocol,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "dkcp-interop", "version": "0"},
	})
	if err != nil {
		sess.close()
		if errors.Is(err, io.EOF) {
			msg := strings.TrimSpace(stripANSI(string(m.env.scrub(stderr.Bytes()))))
			return nil, &mcpStartError{message: msg}
		}
		return nil, err
	}
	var init struct {
		Result struct {
			ProtocolVersion string     `json:"protocolVersion"`
			ServerInfo      ServerInfo `json:"serverInfo"`
		} `json:"result"`
	}
	if err := json.Unmarshal(line, &init); err != nil {
		sess.close()
		return nil, fmt.Errorf("kcp-mcp: initialize response: %w", err)
	}
	sess.info = init.Result.ServerInfo
	sess.info.ProtocolVersion = init.Result.ProtocolVersion
	if err := sess.send(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"}); err != nil {
		sess.close()
		return nil, err
	}
	return sess, nil
}

// errServerGone reports that a message could not be written because the server no longer reads its input.
var errServerGone = errors.New("kcp-mcp: the server closed its input")

// send writes one JSON-RPC message as one line. A message that cannot be encoded is the caller's error and is
// returned as it is; a failed write wraps errServerGone, whatever the platform calls a closed pipe.
func (s *mcpSession) send(msg map[string]any) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	if _, err := s.stdin.Write(append(data, '\n')); err != nil {
		return fmt.Errorf("%w: %w", errServerGone, err)
	}
	return nil
}

// call sends a request and returns the line that answers it. Notifications and other messages from the server
// in between are skipped. When the time limit stopped the server, the error is a *mcpTimeoutError; when the
// server closed its output or its input, it is io.EOF: at the handshake that is a refused manifest, and later
// in a session it is a server that died in the middle.
func (s *mcpSession) call(method string, params map[string]any) ([]byte, error) {
	s.nextID++
	id := s.nextID
	if err := s.send(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		// A server that exits at once may be gone before the request is written. The write then fails with a
		// closed pipe, and whether it does depends on timing alone. It is the same event as an end of output.
		if errors.Is(err, errServerGone) {
			err = io.EOF
		}
		return nil, s.ended(err)
	}
	for {
		if !s.stdout.Scan() {
			err := s.stdout.Err()
			switch {
			case errors.Is(err, bufio.ErrTooLong):
				return nil, fmt.Errorf("kcp-mcp: a line of output over %d bytes", s.maxLine)
			case err == nil:
				err = io.EOF
			}
			return nil, s.ended(err)
		}
		var head struct {
			ID *int `json:"id"`
		}
		if line := s.stdout.Bytes(); json.Unmarshal(line, &head) == nil && head.ID != nil && *head.ID == id {
			// The scanner reuses its buffer on the next read.
			return bytes.Clone(line), nil
		}
	}
}

// ended explains a failed read or write. A process that the context stopped fails with a closed pipe or an end
// of output, exactly as one that exited by itself; the context tells the two apart.
func (s *mcpSession) ended(err error) error {
	switch cause := s.ctx.Err(); {
	case errors.Is(cause, context.DeadlineExceeded):
		return &mcpTimeoutError{after: s.timeout}
	case cause != nil:
		return cause
	}
	return err
}

// searchFields lists the input fields that the search_knowledge tool declares, sorted.
func (s *mcpSession) searchFields() ([]string, error) {
	line, err := s.call("tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Result struct {
			Tools []struct {
				Name        string `json:"name"`
				InputSchema struct {
					Properties map[string]json.RawMessage `json:"properties"`
				} `json:"inputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(line, &resp); err != nil {
		return nil, fmt.Errorf("kcp-mcp: tools/list response: %w", err)
	}
	for _, tool := range resp.Result.Tools {
		if tool.Name == "search_knowledge" {
			fields := make([]string, 0, len(tool.InputSchema.Properties))
			for name := range tool.InputSchema.Properties {
				fields = append(fields, name)
			}
			slices.Sort(fields)
			return fields, nil
		}
	}
	return nil, fmt.Errorf("kcp-mcp: the server has no search_knowledge tool")
}

// close stops the server. Closing its standard input is the orderly way; the context ends it if that is not
// enough.
func (s *mcpSession) close() {
	_ = s.stdin.Close()
	done := make(chan struct{})
	go func() {
		_ = s.cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		s.cancel()
		<-done
	}
	s.cancel()
}
