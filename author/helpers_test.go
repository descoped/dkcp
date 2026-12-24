package author

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/validate"
	llmclient "github.com/descoped/llm-client/go"
)

// testModel is the model name of clients that never call a provider.
const testModel = "test-model"

// scriptedChat is a llmclient.Chat that answers every request with the same
// text and keeps the requests it was given. It stands in for a model whose
// answer a test wants to choose, hostile ones included.
type scriptedChat struct {
	text   string
	finish llmclient.FinishReason
	tool   string // when set, the answer is a call of this tool with text as its input
	err    error
	// noUsage and noOutputCount make a response without a usage, or with a
	// usage that has only the input count.
	noUsage, noOutputCount bool
	// extra blocks come before the answer in the response.
	extra []llmclient.ContentBlock

	mu       sync.Mutex
	requests []llmclient.LlmRequest
}

func (c *scriptedChat) Capabilities() llmclient.ChatCapabilitySet {
	return llmclient.NewChatCapabilitySet(llmclient.CapabilityStructuredOutputs, llmclient.CapabilityToolUse)
}

func (c *scriptedChat) MinOutputTokens() uint32 { return 1 }

func (c *scriptedChat) Dispatch(_ context.Context, req llmclient.LlmRequest) (*llmclient.LlmResponse, error) {
	c.mu.Lock()
	c.requests = append(c.requests, req)
	c.mu.Unlock()
	if c.err != nil {
		return nil, c.err
	}
	finish := c.finish
	if finish == nil {
		finish = llmclient.FinishReasonEndTurn{}
	}
	resp := &llmclient.LlmResponse{FinishReason: finish, ModelID: req.Model, Usage: c.usage()}
	resp.Content = append(resp.Content, c.extra...)
	if c.tool != "" {
		var input map[string]any
		if err := json.Unmarshal([]byte(c.text), &input); err != nil {
			return nil, err
		}
		resp.Content = append(resp.Content, llmclient.ToolUseBlock{ID: "call_1", Name: c.tool, Input: input})
	} else {
		resp.Content = append(resp.Content, llmclient.TextBlock{Text: c.text})
	}
	return resp, nil
}

// usage is what the scripted provider reports for one call: 100 input and
// 20 output tokens unless the test takes a count away.
func (c *scriptedChat) usage() *llmclient.TokenUsage {
	if c.noUsage {
		return nil
	}
	input, output := uint64(100), uint64(20)
	if c.noOutputCount {
		return &llmclient.TokenUsage{InputTokens: &input}
	}
	return &llmclient.TokenUsage{InputTokens: &input, OutputTokens: &output}
}

func (c *scriptedChat) DispatchStream(context.Context, llmclient.LlmRequest) (*llmclient.ChunkStream, error) {
	return nil, errors.New("scriptedChat does not stream")
}

func (c *scriptedChat) calls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.requests)
}

// scripted returns a client whose model answers with text.
func scripted(text string) (*Client, *scriptedChat) {
	chat := &scriptedChat{text: text}
	return &Client{Chat: chat, Model: testModel}, chat
}

// The inputs most tests use: a small document in a manifest with two other
// units, of which "overview" depends on "glossary".
var (
	testUnit   = Unit{ID: "auth", Path: "docs/auth.md", Content: []byte("# Authentication\n\nClients authenticate with OAuth 2.0 bearer tokens.\n"), Policy: openPolicy()}
	testOthers = []Other{
		{ID: "overview", Intent: "What is this project?", DependsOn: []string{"glossary"}},
		{ID: "glossary", Intent: "What do the project's terms mean?"},
	}
	testFields = Fields{
		Intent:    "How do API clients authenticate?",
		Triggers:  []string{"oauth2", "bearer token"},
		NotFor:    []string{"End-user login"},
		Kind:      "knowledge",
		Audience:  []string{"developer"},
		Scope:     "project",
		DependsOn: []string{},
	}
)

// refusal returns the RefusedError in err, and fails the test when err is not
// one.
func refusal(t *testing.T, err error) *RefusedError {
	t.Helper()
	var refused *RefusedError
	if !errors.As(err, &refused) {
		t.Fatalf("want a RefusedError, got %v", err)
	}
	return refused
}

// wantViolation fails the test unless err is a RefusedError with a violation
// of that code at that field.
func wantViolation(t *testing.T, err error, code Code, field string) {
	t.Helper()
	refused := refusal(t, err)
	if !slices.ContainsFunc(refused.Violations, func(v Violation) bool { return v.Code == code && v.Field == field }) {
		t.Errorf("want %s at %q, got %v", code, field, refused.Violations)
	}
}

// wantDiagnostic fails the test unless err is a RefusedError with a
// violation that carries that code of the manifest validator at that field.
func wantDiagnostic(t *testing.T, err error, code diag.Code, field string) {
	t.Helper()
	refused := refusal(t, err)
	if !slices.ContainsFunc(refused.Violations, func(v Violation) bool {
		return v.Validator && v.Code == Code(code) && v.Field == field
	}) {
		t.Errorf("want the validator's %s at %q, got %v", code, field, refused.Violations)
	}
}

// strictValidate is the validator as a command runs it on a file in strict
// mode.
func strictValidate(m *manifest.Manifest) []diag.Diagnostic {
	return validate.Validate(m, validate.Options{Strict: true})
}
