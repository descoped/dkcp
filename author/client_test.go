package author

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	llmclient "github.com/descoped/llm-client/go"
)

// fakeKey looks like a key and is none. The tests look for it in everything
// a client prints or returns.
const fakeKey = "sk-test-0123456789abcdefghijklmnopqrstuvwxyz"

func env(vars map[string]string) func(string) string {
	return func(name string) string { return vars[name] }
}

// TestOpenReadsTheUsualVariable: each provider's key comes from its usual
// environment variable, and the client that results has a chat.
func TestOpenReadsTheUsualVariable(t *testing.T) {
	cases := []struct{ provider, variable string }{
		{"openai", "OPENAI_API_KEY"},
		{"anthropic", "ANTHROPIC_API_KEY"},
		{"gemini", "GEMINI_API_KEY"},
		{"gemini", "GOOGLE_API_KEY"},
		{"openrouter", "OPENROUTER_API_KEY"},
	}
	for _, tc := range cases {
		t.Run(tc.provider+"/"+tc.variable, func(t *testing.T) {
			client, err := Open(Config{Provider: tc.provider, Model: "some-model"}, env(map[string]string{tc.variable: fakeKey}))
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			if client.Chat == nil || client.Model != "some-model" {
				t.Errorf("client = %+v", client)
			}
			if _, err := Open(Config{Provider: tc.provider, Model: "some-model"}, env(nil)); err == nil {
				t.Error("opened without a key")
			} else if !strings.Contains(err.Error(), tc.variable) {
				t.Errorf("the error does not name %s: %v", tc.variable, err)
			}
		})
	}
}

// TestOpenNeverRevealsTheKey: the key is in no field, no printed form and no
// error of the client.
func TestOpenNeverRevealsTheKey(t *testing.T) {
	client, err := Open(Config{Provider: "anthropic", Model: "some-model", EmbedModel: "e"}, env(map[string]string{"ANTHROPIC_API_KEY": fakeKey}))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	for _, printed := range []string{fmt.Sprintf("%v", client), fmt.Sprintf("%+v", client), fmt.Sprintf("%#v", client)} {
		if strings.Contains(printed, fakeKey) {
			t.Errorf("a printed client holds the key")
		}
	}
	// A key llm-client refuses (a line break cannot go into a header).
	_, err = Open(Config{Provider: "openai", Model: "m"}, env(map[string]string{"OPENAI_API_KEY": fakeKey + "\nx"}))
	if err == nil {
		t.Fatal("a key with a line break was accepted")
	}
	if strings.Contains(err.Error(), fakeKey) {
		t.Errorf("the error holds the key: %v", err)
	}
}

// TestOpenConfiguration: the model has no default, the provider must be
// known, and a named key variable replaces the usual one.
func TestOpenConfiguration(t *testing.T) {
	keys := env(map[string]string{"OPENAI_API_KEY": fakeKey, "MY_KEY": fakeKey})
	notConfigured := func(cfg Config, getenv func(string) string) {
		t.Helper()
		_, err := Open(cfg, getenv)
		var notSent *NotSentError
		if !errors.As(err, &notSent) || notSent.Code != CodeNotConfigured {
			t.Errorf("Open(%+v) = %v, want not_configured", cfg, err)
		}
	}
	notConfigured(Config{Provider: "openai"}, keys)
	notConfigured(Config{Provider: "openai", Model: "  "}, keys)
	notConfigured(Config{Provider: "", Model: "m"}, keys)
	notConfigured(Config{Provider: "system_one", Model: "m"}, keys)
	notConfigured(Config{Provider: "no-such-provider", Model: "m"}, keys)
	notConfigured(Config{Provider: "openai", Model: "m", Reasoning: "extreme"}, keys)
	notConfigured(Config{Provider: "openai", Model: "m", KeyEnv: "UNSET_KEY"}, keys)
	notConfigured(Config{Provider: "openai_compatible", Model: "m", BaseURL: "http://127.0.0.1:11434", KeyEnv: "UNSET_KEY"}, keys)

	client, err := Open(Config{Provider: "anthropic", Model: "m", KeyEnv: "MY_KEY", Reasoning: "low", MaxOutputTokens: 900, CoerceViaToolUse: true}, keys)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if client.Reasoning == nil || *client.Reasoning != llmclient.ReasoningLow || client.MaxOutputTokens != 900 || !client.CoerceViaToolUse {
		t.Errorf("configuration not carried over: %+v", client)
	}

	local, err := Open(Config{Provider: "openai_compatible", Model: "m", BaseURL: "http://127.0.0.1:11434"}, env(nil))
	if err != nil {
		t.Fatalf("a local server without a key: %v", err)
	}
	defer local.Close()
	if _, err := Open(Config{Provider: "openai_compatible", Model: "m", BaseURL: "https://llm.example.com"}, env(nil)); err == nil {
		t.Error("a remote server without a key was accepted")
	}
}

// TestOpenGivesTheEmbedder: a provider with embeddings gives the client its
// embedder; one without leaves it nil.
func TestOpenGivesTheEmbedder(t *testing.T) {
	with, err := Open(Config{Provider: "openai", Model: "m", EmbedModel: "e"}, env(map[string]string{"OPENAI_API_KEY": fakeKey}))
	if err != nil {
		t.Fatal(err)
	}
	defer with.Close()
	if with.Embedder == nil || with.EmbedModel != "e" {
		t.Error("openai gave no embedder")
	}
	without, err := Open(Config{Provider: "anthropic", Model: "m"}, env(map[string]string{"ANTHROPIC_API_KEY": fakeKey}))
	if err != nil {
		t.Fatal(err)
	}
	defer without.Close()
	if without.Embedder != nil {
		t.Error("anthropic gave an embedder")
	}
}

// TestClientNeedsChatAndModel: a client without a chat or a model sends
// nothing. No model name is a default anywhere.
func TestClientNeedsChatAndModel(t *testing.T) {
	for name, client := range map[string]*Client{
		"no chat":  {Model: testModel},
		"no model": {Chat: &scriptedChat{text: "{}"}},
	} {
		_, err := client.Draft(context.Background(), DraftInput{Unit: testUnit})
		var notSent *NotSentError
		if !errors.As(err, &notSent) || notSent.Code != CodeNotConfigured {
			t.Errorf("%s: %v, want not_configured", name, err)
		}
	}
}

// TestRequestShape: one call is a system message and a user message. The
// system message opens with the prompt version and ends with the framing
// rule; the user message is the context block and the document block; the
// answer is bound by the operation's schema through ResponseFormatJSONSchema.
func TestRequestShape(t *testing.T) {
	client, chat := scripted(encode(t, validDraft()))
	client.MaxOutputTokens = 777
	effort := llmclient.ReasoningLow
	client.Reasoning = &effort
	if _, err := client.Draft(context.Background(), DraftInput{Project: "demo", Unit: testUnit, Others: testOthers}); err != nil {
		t.Fatal(err)
	}
	req := chat.requests[0]
	frame := Frame(testUnit.Path, testUnit.Content)

	if req.Model != testModel || req.MaxTokens != 777 || req.Reasoning == nil || *req.Reasoning != llmclient.ReasoningLow {
		t.Errorf("model, token limit or reasoning not as configured: %+v", req)
	}
	if req.Sampling != (llmclient.Sampling{}) {
		t.Error("the request sets sampling, which some models refuse")
	}
	if len(req.Messages) != 2 || req.Messages[0].Role != llmclient.RoleSystem || req.Messages[1].Role != llmclient.RoleUser {
		t.Fatalf("messages = %+v", req.Messages)
	}
	system := req.Messages[0].Content[0].(llmclient.TextBlock).Text
	user := req.Messages[1].Content[0].(llmclient.TextBlock).Text
	if !strings.HasPrefix(system, "prompt: "+DraftPromptVersion+"\n\n") {
		t.Errorf("the system message does not open with the prompt version:\n%s", system)
	}
	if !strings.HasSuffix(system, frame.Rule) {
		t.Error("the system message does not end with the framing rule")
	}
	if strings.Contains(system, "OAuth 2.0 bearer tokens") {
		t.Error("document text is in the system message")
	}
	wantUser := `<kcp-context-` + frame.Tag + `>` + "\n" +
		`{"project":"demo","unit":{"id":"auth","path":"docs/auth.md"},"units":[{"id":"overview","intent":"What is this project?"},{"id":"glossary","intent":"What do the project's terms mean?"}]}` +
		"\n</kcp-context-" + frame.Tag + ">\n\n" + frame.Block
	if user != wantUser {
		t.Errorf("user message:\n%s\nwant:\n%s", user, wantUser)
	}
	format, ok := req.ResponseFormat.(llmclient.ResponseFormatJSONSchema)
	if !ok {
		t.Fatalf("response format is %T", req.ResponseFormat)
	}
	if raw, isRaw := format.Schema.(json.RawMessage); !isRaw || string(raw) != string(Schema(OpDraft)) {
		t.Error("the schema is not the draft schema as JSON text")
	}
	if len(req.Tools) != 0 || req.ToolChoice != nil {
		t.Error("tool coercion is on without being asked for")
	}
}

// TestDefaultOutputLimit: without a configured limit the request asks for
// DefaultMaxOutputTokens.
func TestDefaultOutputLimit(t *testing.T) {
	client, chat := scripted(encode(t, validDraft()))
	if _, err := client.Draft(context.Background(), DraftInput{Unit: testUnit, Others: testOthers}); err != nil {
		t.Fatal(err)
	}
	if got := chat.requests[0].MaxTokens; got != DefaultMaxOutputTokens {
		t.Errorf("MaxTokens = %d, want %d", got, DefaultMaxOutputTokens)
	}
}

// TestToolCoercionIsExplicit: with CoerceViaToolUse the answer is bound by a
// forced tool call and read from the tool input; the same checks apply.
func TestToolCoercionIsExplicit(t *testing.T) {
	client, chat := scripted(encode(t, validDraft()))
	client.CoerceViaToolUse = true
	chat.tool = "kcp_draft"
	draft, err := client.Draft(context.Background(), DraftInput{Unit: testUnit, Others: testOthers})
	if err != nil {
		t.Fatal(err)
	}
	if draft.Kind != "knowledge" {
		t.Errorf("draft = %+v", draft)
	}
	req := chat.requests[0]
	if _, auto := req.ResponseFormat.(llmclient.ResponseFormatJSONSchema); auto {
		t.Error("the request has a response format beside the tool")
	}
	if len(req.Tools) != 1 || req.Tools[0].Name != "kcp_draft" || req.ToolChoice != (llmclient.ToolChoiceTool{Name: "kcp_draft"}) {
		t.Errorf("tools = %+v, choice = %+v", req.Tools, req.ToolChoice)
	}

	bad := validDraft()
	bad["kind"] = "executable"
	chat.text = encode(t, bad)
	_, err = client.Draft(context.Background(), DraftInput{Unit: testUnit, Others: testOthers})
	wantViolation(t, err, CodeKindNotAllowed, "kind")

	chat.tool = "another_tool"
	_, err = client.Draft(context.Background(), DraftInput{Unit: testUnit, Others: testOthers})
	wantViolation(t, err, CodeUnexpectedOutput, "")
}

// TestDryRunSendsNothing: a dry run counts the calls and bytes of a batch
// and makes no call.
func TestDryRunSendsNothing(t *testing.T) {
	client, chat := scripted(encode(t, validDraft()))
	client.DryRun = true
	units := []Unit{
		testUnit,
		{ID: "big", Path: "docs/big.md", Content: []byte(strings.Repeat("word ", 20000)), Policy: openPolicy()},
	}
	for _, unit := range units {
		draft, err := client.Draft(context.Background(), DraftInput{Project: "demo", Unit: unit, Others: testOthers})
		if !IsDryRun(err) || draft != nil {
			t.Fatalf("Draft in a dry run = %v, %v", draft, err)
		}
	}
	if _, err := client.Summarize(context.Background(), SummarizeInput{Project: "demo", Unit: testUnit}); !IsDryRun(err) {
		t.Fatalf("Summarize in a dry run = %v", err)
	}
	if chat.calls() != 0 {
		t.Errorf("%d calls in a dry run", chat.calls())
	}
	usage := client.Usage()
	if usage.Calls != 3 {
		t.Errorf("Calls = %d, want 3", usage.Calls)
	}
	// The two small requests are mostly prompt and schema; the big one also
	// carries MaxContentBytes of the document.
	if usage.Bytes < MaxContentBytes || usage.Bytes > MaxContentBytes+3*8000 {
		t.Errorf("Bytes = %d", usage.Bytes)
	}

	// The count is what a real run then sends.
	client.DryRun = false
	client.usage = Usage{}
	for _, unit := range units {
		if _, err := client.Draft(context.Background(), DraftInput{Project: "demo", Unit: unit, Others: testOthers}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := client.Summarize(context.Background(), SummarizeInput{Project: "demo", Unit: testUnit}); err == nil {
		t.Fatal("the scripted draft passed as a summary")
	}
	if real := client.Usage(); real.Calls != usage.Calls || real.Bytes != usage.Bytes {
		t.Errorf("a real run sent %+v, the dry run said %+v", real, usage)
	}
}

// TestDryRunCountsCachedAnswersApart: an answer that is in the cache is not
// counted as a call that would be sent.
func TestDryRunCountsCachedAnswersApart(t *testing.T) {
	cache, _ := openCache(t)
	client, _ := scripted(encode(t, validDraft()))
	client.Cache = cache
	in := DraftInput{Project: "demo", Unit: testUnit, Others: testOthers}
	if _, err := client.Draft(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	client.DryRun = true
	client.usage = Usage{}
	if _, err := client.Draft(context.Background(), in); !IsDryRun(err) {
		t.Fatalf("Draft in a dry run = %v", err)
	}
	if usage := client.Usage(); usage.Calls != 0 || usage.Bytes != 0 || usage.CacheHits != 1 {
		t.Errorf("usage = %+v", usage)
	}
}

// TestMaxCallsStopsTheClient: after MaxCalls calls the next one is not sent.
func TestMaxCallsStopsTheClient(t *testing.T) {
	client, chat := scripted(encode(t, validDraft()))
	client.MaxCalls = 2
	in := DraftInput{Unit: testUnit, Others: testOthers}
	for i := range 4 {
		_, err := client.Draft(context.Background(), in)
		var notSent *NotSentError
		stopped := errors.As(err, &notSent) && notSent.Code == CodeMaxCalls
		if (i < 2) == stopped {
			t.Errorf("call %d: %v", i+1, err)
		}
	}
	if chat.calls() != 2 || client.Usage().Calls != 2 {
		t.Errorf("%d calls sent, usage %+v", chat.calls(), client.Usage())
	}
}

// TestCallErrorCodes: every error of a call reaches the caller as a
// CallError with a code of this package, so a command can tell spent credit
// from a rate limit and a wrong key without importing llm-client.
func TestCallErrorCodes(t *testing.T) {
	wait := uint64(30)
	quota := llmclient.NewRateLimitedErrorWithReason(llmclient.RateLimitReasonQuota, &wait)
	cases := []struct {
		name   string
		err    error
		code   Code
		status int
		wait   *uint64
	}{
		{"rate limit with a wait", llmclient.NewRateLimitedError(&wait), CodeRateLimited, 0, &wait},
		{"rate limit without a wait", llmclient.NewRateLimitedError(nil), CodeRateLimited, 0, nil},
		{"the caller's limiter", llmclient.NewRateLimitedErrorWithReason(llmclient.RateLimitReasonLimiter, nil), CodeRateLimited, 0, nil},
		// Spent credit never carries a wait to a caller: no wait helps.
		{"spent credit", quota, CodeQuotaExhausted, 0, nil},
		{"request refused by the content policy", llmclient.NewFilteredError(nil), CodeRequestFiltered, 0, nil},
		{"context window", llmclient.NewContextExceededError("m"), CodeContextExceeded, 0, nil},
		{"timeout", llmclient.NewUpstreamTimeoutError(llmclient.TimeoutPhaseAwaitingResponse), CodeProviderTimeout, 0, nil},
		{"transient with a status", llmclient.NewTransientError(503, "overloaded"), CodeProviderTransient, 503, nil},
		{"transient without a status", llmclient.NewTransientError(0, "timeout_error"), CodeProviderTransient, 0, nil},
		{"transport", llmclient.NewHTTPError("connection reset"), CodeProviderTransient, 0, nil},
		{"wrong key", llmclient.NewStatusError(401, "bad key"), CodeProviderStatus, 401, nil},
		{"error inside a delivered answer", llmclient.NewStatusError(0, "server_error"), CodeProviderStatus, 0, nil},
		{"configuration", llmclient.NewConfigurationError("empty messages"), CodeProviderConfiguration, 0, nil},
		{"capability", llmclient.NewCapabilityUnsupportedError(llmclient.CapabilityStructuredOutputs), CodeProviderConfiguration, 0, nil},
		{"unreadable response", llmclient.NewParseError("no choices"), CodeProviderParse, 0, nil},
		{"cancelled by llm-client", llmclient.NewCancelledError(), CodeCallCancelled, 0, nil},
		{"cancelled context", context.Canceled, CodeCallCancelled, 0, nil},
		{"internal", llmclient.NewInternalError("invariant"), CodeProviderError, 0, nil},
		{"an error of another kind", errors.New("boom"), CodeProviderError, 0, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, chat := scripted("")
			chat.err = tc.err
			_, err := client.Draft(context.Background(), DraftInput{Unit: testUnit})
			var call *CallError
			if !errors.As(err, &call) {
				t.Fatalf("err = %v, want a CallError", err)
			}
			if call.Code != tc.code || call.Status != tc.status || call.Operation != "draft" {
				t.Errorf("CallError = %+v, want code %s and status %d", call, tc.code, tc.status)
			}
			if (call.RetryAfterSeconds == nil) != (tc.wait == nil) || (tc.wait != nil && *call.RetryAfterSeconds != *tc.wait) {
				t.Errorf("RetryAfterSeconds = %v, want %v", call.RetryAfterSeconds, tc.wait)
			}
			if !errors.Is(err, tc.err) {
				t.Error("the error of the model client is not in the chain")
			}
			if !strings.Contains(err.Error(), string(tc.code)) {
				t.Errorf("the message does not name the code: %v", err)
			}
		})
	}
}

// TestStatusInTheMessage pins what the message of a CallError says about the
// HTTP status. The message has two parts: the words of this package, which
// name the operation and the code and never print Status, and the message
// of the model client's error after them. So a status is printed once, by
// the model client, and an error without a status has no number at all: no
// "status 0" from this package. Status itself is the field a program reads.
func TestStatusInTheMessage(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		code   Code
		status int
	}{
		{"no status", llmclient.NewStatusError(0, "server_error"), CodeProviderStatus, 0},
		{"a status", llmclient.NewStatusError(503, "server_error"), CodeProviderStatus, 503},
		{"a transient error with a status", llmclient.NewTransientError(529, "overloaded"), CodeProviderTransient, 529},
		{"a transient error without one", llmclient.NewTransientError(0, "overloaded"), CodeProviderTransient, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, chat := scripted("")
			chat.err = tc.err
			_, err := client.Draft(context.Background(), DraftInput{Unit: testUnit})
			var call *CallError
			if !errors.As(err, &call) || call.Status != tc.status || call.Code != tc.code {
				t.Fatalf("want a CallError with %s and status %d, got %v", tc.code, tc.status, err)
			}
			own := "author: draft call failed (" + string(tc.code) + "): "
			if got, want := err.Error(), own+tc.err.Error(); got != want {
				t.Errorf("message = %q, want %q", got, want)
			}
			number := strconv.Itoa(tc.status)
			if tc.status == 0 {
				if strings.ContainsAny(err.Error(), "0123456789") {
					t.Errorf("the message of an error with no status has a number: %s", err)
				}
				return
			}
			if n := strings.Count(err.Error(), number); n != 1 || !strings.Contains(tc.err.Error(), number) {
				t.Errorf("the status is in the message %d times, want once and from the model client: %s", n, err)
			}
		})
	}
}

// TestFailedCallIsNotCachedAndCountsAsCall: a call that failed was sent, so
// it counts, and nothing is stored for it.
func TestFailedCallIsNotCachedAndCountsAsCall(t *testing.T) {
	cache, dir := openCache(t)
	client, chat := scripted(encode(t, validDraft()))
	client.Cache = cache
	chat.err = llmclient.NewRateLimitedErrorWithReason(llmclient.RateLimitReasonQuota, nil)
	if _, err := client.Draft(context.Background(), DraftInput{Unit: testUnit, Others: testOthers}); err == nil {
		t.Fatal("no error")
	}
	usage := client.Usage()
	if usage.Calls != 1 || usage.InputTokens.Known() || usage.InputTokens.Unreported != 0 {
		t.Errorf("usage = %+v: a failed call has no response and reports no count", usage)
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, "draft")); len(entries) != 0 {
		t.Errorf("a failed call was stored: %v", entries)
	}
}

// TestUsageCountsTokens: the provider's token counts are added up.
func TestUsageCountsTokens(t *testing.T) {
	client, _ := scripted(encode(t, validDraft()))
	for range 2 {
		if _, err := client.Draft(context.Background(), DraftInput{Unit: testUnit, Others: testOthers}); err != nil {
			t.Fatal(err)
		}
	}
	if usage := client.Usage(); usage.Calls != 2 || usage.InputTokens != (TokenCount{Sum: 200, Reported: 2}) || usage.OutputTokens != (TokenCount{Sum: 40, Reported: 2}) {
		t.Errorf("usage = %+v", usage)
	}
}

// TestUsageKeepsAnAbsentCountAbsent: a count the provider did not report is
// not counted as 0. The sum covers the calls that reported it, and the usage
// says how many did not.
func TestUsageKeepsAnAbsentCountAbsent(t *testing.T) {
	draft := func(client *Client) {
		t.Helper()
		if _, err := client.Draft(context.Background(), DraftInput{Unit: testUnit, Others: testOthers}); err != nil {
			t.Fatal(err)
		}
	}

	client, chat := scripted(encode(t, validDraft()))
	chat.noUsage = true
	draft(client)
	usage := client.Usage()
	if usage.InputTokens.Known() || usage.OutputTokens.Known() {
		t.Errorf("a response with no usage gave a known count: %+v", usage)
	}
	if usage.InputTokens != (TokenCount{Unreported: 1}) || usage.OutputTokens != (TokenCount{Unreported: 1}) {
		t.Errorf("usage = %+v", usage)
	}

	chat.noUsage, chat.noOutputCount = false, true
	draft(client)
	usage = client.Usage()
	if usage.InputTokens != (TokenCount{Sum: 100, Reported: 1, Unreported: 1}) {
		t.Errorf("input tokens = %+v", usage.InputTokens)
	}
	if usage.OutputTokens != (TokenCount{Unreported: 2}) || usage.OutputTokens.Known() {
		t.Errorf("output tokens = %+v: a usage with only an input count has no output count", usage.OutputTokens)
	}

	chat.noOutputCount = false
	draft(client)
	usage = client.Usage()
	if usage.OutputTokens != (TokenCount{Sum: 20, Reported: 1, Unreported: 2}) || !usage.OutputTokens.Known() {
		t.Errorf("output tokens = %+v", usage.OutputTokens)
	}
}

// TestReportedZeroIsACount: a provider that reports 0 reported a count.
func TestReportedZeroIsACount(t *testing.T) {
	var count TokenCount
	zero := uint64(0)
	count.add(&zero)
	if !count.Known() || count != (TokenCount{Reported: 1}) {
		t.Errorf("count = %+v", count)
	}
}

// TestCachedAnswerAddsNoTokens: an answer from the cache was not counted by
// a provider, so it adds to neither side of a token count.
func TestCachedAnswerAddsNoTokens(t *testing.T) {
	cache, _ := openCache(t)
	client, _ := scripted(encode(t, validDraft()))
	client.Cache = cache
	in := DraftInput{Unit: testUnit, Others: testOthers}
	for range 3 {
		if _, err := client.Draft(context.Background(), in); err != nil {
			t.Fatal(err)
		}
	}
	usage := client.Usage()
	if usage.CacheHits != 2 || usage.InputTokens != (TokenCount{Sum: 100, Reported: 1}) || usage.OutputTokens != (TokenCount{Sum: 20, Reported: 1}) {
		t.Errorf("usage = %+v", usage)
	}
}

// TestOpenForADryRun: a dry run reads no key and needs none, checks the rest of
// the configuration, and sends nothing.
func TestOpenForADryRun(t *testing.T) {
	noEnv := func(name string) string {
		t.Errorf("a dry run read %s", name)
		return ""
	}
	for _, provider := range []string{"openai", "anthropic", "gemini", "openrouter"} {
		client, err := Open(Config{Provider: provider, Model: "m", DryRun: true}, noEnv)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.Summarize(context.Background(), SummarizeInput{Project: "p", Unit: testUnit}); !IsDryRun(err) {
			t.Errorf("%s: %v", provider, err)
		}
		if u := client.Usage(); u.Calls != 1 || u.Bytes == 0 {
			t.Errorf("%s: %+v", provider, u)
		}
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	}
	for _, cfg := range []Config{{Provider: "none", Model: "m"}, {Provider: "openai"}, {Provider: "openai_compatible", Model: "m"}} {
		cfg.DryRun = true
		if client, err := Open(cfg, noEnv); err == nil {
			client.Close()
			t.Errorf("%+v was opened", cfg)
		}
	}
}
