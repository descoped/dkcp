package author

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"

	llmclient "github.com/descoped/llm-client/go"
)

// DefaultMaxOutputTokens is the output token limit of a call when the
// configuration gives none. A model that reasons spends part of it on
// thinking, so it is well above what the largest answer needs.
const DefaultMaxOutputTokens = 4096

// Client makes the model calls of the author module. Its port is llm-client
// itself: Chat and Embedder are llm-client's own call interfaces, and tests
// give it the chat of a llmclient.ReplayProvider.
//
// Build one with Open, or as a literal around a Chat. The methods are safe
// for concurrent use; the exported fields are not changed after the first
// call.
type Client struct {
	// Chat is the provider's chat, from llmclient.Provider.Chat.
	Chat llmclient.Chat
	// Embedder is the provider's embeddings, nil when the provider has none.
	Embedder llmclient.Embedder
	// Model is the chat model. It is configuration and has no default.
	Model string
	// EmbedModel is the embedding model. It is configuration and has no
	// default.
	EmbedModel string
	// MaxOutputTokens limits the output of one call; 0 means
	// DefaultMaxOutputTokens.
	MaxOutputTokens uint32
	// Reasoning is the reasoning effort; nil leaves it to the provider.
	Reasoning *llmclient.ReasoningEffort
	// CoerceViaToolUse binds the answer with a forced tool call in place of
	// the provider's structured output. It is for a provider or a model
	// without structured output, and never the default: the newest Claude
	// models refuse a forced tool choice.
	CoerceViaToolUse bool
	// Cache keeps answers and vectors, see CacheKey; nil turns caching off. What
	// is derived from a unit whose policy forbids it is not kept (see PolicyOf).
	Cache *Cache
	// DryRun counts the calls and bytes that would be sent, and sends
	// nothing: every operation returns a NotSentError with CodeDryRun.
	DryRun bool
	// MaxCalls stops the client after that many calls; 0 means no limit.
	MaxCalls int
	// IncludeSensitive sends units that their own policy would hold back
	// (see MaySend). It is the explicit override, --include-sensitive. It
	// does not lift a denial.
	IncludeSensitive bool

	mu       sync.Mutex
	usage    Usage
	provider io.Closer
	// kind and baseURL say which provider this is: what is in the cache is of
	// one provider, and Gemini is told what an embedded text is for.
	kind, baseURL string
}

// Usage is what a client has sent, or in dry-run mode would send.
type Usage struct {
	// Calls is the number of model calls.
	Calls int
	// Bytes is the size of those requests in llm-client's JSON form: the
	// messages, the schema and the settings. A provider's wire body differs
	// from it by a small amount per call.
	Bytes int64
	// InputTokens and OutputTokens are what the provider counted for the
	// calls that were sent. A provider may leave a count out, and a count
	// that was not reported is absent, never 0: see TokenCount. An answer
	// from the cache and a dry run add nothing to either.
	InputTokens, OutputTokens TokenCount
	// CacheHits is the number of answers taken from the cache.
	CacheHits int
	// CacheErrors is the number of answers that could not be stored. Such an
	// answer is still returned.
	CacheErrors int
	// HeldBack is the number of units that were not sent because of their
	// own policy.
	HeldBack int
}

// TokenCount is a token count added up over calls. A provider reports a
// count or leaves it out, so the sum alone cannot say "nothing was counted".
type TokenCount struct {
	// Sum is the total over the calls that reported the count.
	Sum uint64
	// Reported is the number of calls that reported the count. When it is
	// 0 the count is absent and Sum means nothing.
	Reported int
	// Unreported is the number of calls that got a response without the
	// count. When it is above 0, Sum is a lower bound.
	Unreported int
}

// Known reports whether one or more calls reported the count.
func (t TokenCount) Known() bool { return t.Reported > 0 }

// add counts one response: n is the count it reported, nil when it reported
// none.
func (t *TokenCount) add(n *uint64) {
	if n == nil {
		t.Unreported++
		return
	}
	t.Sum += *n
	t.Reported++
}

// Config is the configuration a Client is opened from. Nothing in it is a
// secret: the key is read from the environment.
type Config struct {
	// Provider is the llm-client provider kind: openai, anthropic, gemini,
	// openrouter or openai_compatible.
	Provider string
	// Model is the chat model; "" when only embeddings are used.
	Model string
	// EmbedModel is the embedding model; "" when embeddings are not used. One
	// of the two models must be set.
	EmbedModel string
	// BaseURL replaces the provider's address. openai_compatible needs it.
	BaseURL string
	// KeyEnv names the environment variable that holds the API key; "" means
	// the provider's usual one (see KeyEnvFor). For an openai_compatible
	// server on a loopback address the variable may be unset.
	KeyEnv string
	// MaxOutputTokens limits the output of one call; 0 means
	// DefaultMaxOutputTokens.
	MaxOutputTokens uint32
	// Reasoning is the reasoning effort (none, minimal, low, medium, high,
	// xhigh, max); "" leaves it to the provider.
	Reasoning string
	// CoerceViaToolUse is Client.CoerceViaToolUse.
	CoerceViaToolUse bool
	// DryRun is Client.DryRun. A dry run needs no key, and none is read.
	DryRun bool
}

// noKey stands in for the key of a dry run, which sends nothing.
const noKey = "dry-run-no-key"

// KeyEnvFor returns the environment variables a provider's API key is usually
// in (the first that is set wins), an empty list for openai_compatible, which
// has no usual name, and nil for a provider that is not known.
func KeyEnvFor(provider string) []string {
	switch llmclient.ProviderKind(provider) {
	case llmclient.ProviderKindOpenAI:
		return []string{"OPENAI_API_KEY"}
	case llmclient.ProviderKindAnthropic:
		return []string{"ANTHROPIC_API_KEY"}
	case llmclient.ProviderKindGemini:
		return []string{"GEMINI_API_KEY", "GOOGLE_API_KEY"}
	case llmclient.ProviderKindOpenRouter:
		return []string{"OPENROUTER_API_KEY"}
	case llmclient.ProviderKindOpenAICompatible:
		// No usual name: the configuration names the variable when the
		// server wants a key.
		return []string{}
	}
	return nil
}

// Open builds a Client from configuration with llm-client's profile,
// credential and provider factories. getenv is os.Getenv outside tests. The
// key goes from the environment to llm-client and nowhere else: it is not
// kept in the Client, not logged and not part of any error. Close the client
// when done.
func Open(cfg Config, getenv func(string) string) (*Client, error) {
	if strings.TrimSpace(cfg.Model) == "" && strings.TrimSpace(cfg.EmbedModel) == "" {
		return nil, &NotSentError{Code: CodeNotConfigured, Message: "no model is configured"}
	}
	var reasoning *llmclient.ReasoningEffort
	if cfg.Reasoning != "" {
		effort := llmclient.ReasoningEffort(cfg.Reasoning)
		if !slices.Contains(llmclient.AllReasoningEfforts(), effort) {
			return nil, &NotSentError{Code: CodeNotConfigured, Message: fmt.Sprintf("unknown reasoning effort %q", cfg.Reasoning)}
		}
		reasoning = &effort
	}
	provider, err := openProvider(cfg, getenv)
	if err != nil {
		return nil, err
	}
	chat, ok := provider.Chat()
	if !ok && cfg.Model != "" {
		_ = provider.Close()
		return nil, &NotSentError{Code: CodeNotConfigured, Message: fmt.Sprintf("provider %q does not support chat completions", cfg.Provider)}
	}
	client := &Client{
		Chat:             chat,
		Model:            cfg.Model,
		EmbedModel:       cfg.EmbedModel,
		MaxOutputTokens:  cfg.MaxOutputTokens,
		Reasoning:        reasoning,
		CoerceViaToolUse: cfg.CoerceViaToolUse,
		DryRun:           cfg.DryRun,
		provider:         provider,
		kind:             cfg.Provider,
		baseURL:          cfg.BaseURL,
	}
	if embedder, ok := provider.Embedder(); ok {
		client.Embedder = embedder
	} else if cfg.Model == "" {
		_ = provider.Close()
		return nil, &NotSentError{Code: CodeNotConfigured, Message: fmt.Sprintf("provider %q does not support embeddings", cfg.Provider)}
	}
	return client, nil
}

// openProvider makes the llm-client provider of a configuration: a profile of
// the configured kind, the key from the environment as its credential.
func openProvider(cfg Config, getenv func(string) string) (llmclient.Provider, error) {
	candidates := KeyEnvFor(cfg.Provider)
	if candidates == nil {
		return nil, &NotSentError{Code: CodeNotConfigured, Message: fmt.Sprintf("unknown provider %q; expected openai, anthropic, gemini, openrouter or openai_compatible", cfg.Provider)}
	}
	if cfg.KeyEnv != "" {
		candidates = []string{cfg.KeyEnv}
	}
	kind := llmclient.ProviderKind(cfg.Provider)
	params := llmclient.ProviderProfileParams{ID: "dkcp-author", Kind: kind}
	if cfg.BaseURL != "" {
		params.BaseURL = &cfg.BaseURL
	}
	profile, err := llmclient.NewProviderProfile(params)
	if err != nil {
		return nil, fmt.Errorf("author: provider profile: %w", err)
	}

	var cred *llmclient.ProviderCredential
	key := ""
	if cfg.DryRun {
		key = noKey
	} else {
		for _, name := range candidates {
			if key = getenv(name); key != "" {
				break
			}
		}
	}
	switch {
	case key != "":
		if cred, err = llmclient.NewAPIKeyCredential(key); err != nil {
			return nil, fmt.Errorf("author: the API key in %s was rejected: %w", strings.Join(candidates, " or "), err)
		}
		// The provider keeps its own copy; this one is wiped.
		defer func() { _ = cred.Close() }()
	case kind != llmclient.ProviderKindOpenAICompatible || len(candidates) > 0:
		// A named variable that is empty is a mistake also for a local
		// server: it is not silently treated as "no key".
		return nil, &NotSentError{Code: CodeNotConfigured, Message: "no API key: set " + strings.Join(candidates, " or ")}
	}

	provider, err := llmclient.CreateProvider(profile, cred, llmclient.DefaultClientOptions())
	if err != nil {
		return nil, fmt.Errorf("author: provider: %w", err)
	}
	return provider, nil
}

// Close closes the provider that Open made and the cache, if any. A client
// built as a literal has no provider of its own; its Close closes only the
// cache.
func (c *Client) Close() error {
	var errs []error
	if c.provider != nil {
		errs = append(errs, c.provider.Close())
	}
	if c.Cache != nil {
		errs = append(errs, c.Cache.Close())
	}
	return errors.Join(errs...)
}

// Usage returns what the client has sent so far, or in dry-run mode what it
// would have sent.
func (c *Client) Usage() Usage {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.usage
}

// material is what one call shows the model: the framed document and the
// facts about it for the context block.
type material struct {
	// policy is what the unit declares about who may read it.
	policy Policy
	frame  Framed
	facts  any
	// ready, when set, runs once the policy lets the content be sent and
	// before anything else is done. An error from it ends the operation
	// with nothing sent.
	ready func() error
}

// run makes one model call for an operation, or takes the answer from the
// cache. accept decodes and checks an answer; it is applied to a cached
// answer exactly as to a fresh one, because a cache file is input too. An
// answer that accept refuses is never stored.
//
// This function, embedCall and Open are the only places that use llm-client's
// request and response types.
func (c *Client) run(ctx context.Context, p prompt, m material, accept func(raw []byte) []Violation) error {
	if c.Chat == nil {
		return &NotSentError{Code: CodeNotConfigured, Message: "no chat provider is configured"}
	}
	if strings.TrimSpace(c.Model) == "" {
		return &NotSentError{Code: CodeNotConfigured, Message: "no model is configured"}
	}
	// The policy comes before the cache: an answer that was stored under the
	// override is not served without it.
	if decision := MaySend(m.policy, c.IncludeSensitive); !decision.Send {
		c.count(func(u *Usage) { u.HeldBack++ })
		return &NotSentError{Code: CodeHeldBack, Reasons: decision.Reasons, Message: "the policy of the unit denies sending its content"}
	}
	if m.ready != nil {
		if err := m.ready(); err != nil {
			return err
		}
	}
	req, err := c.request(p, m)
	if err != nil {
		return err
	}
	size, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("author: encode the %s request: %w", p.operation, err)
	}
	// The key holds the provider and the digest of the whole request, so
	// everything the answer depends on is in it: the other units, the project,
	// the current fields, the reasoning setting, the output limit and the way
	// the schema is bound.
	digest, err := llmclient.RequestDigest(req)
	if err != nil {
		return fmt.Errorf("author: digest of the %s request: %w", p.operation, err)
	}
	key := CacheKey{
		Operation:     p.operation,
		PromptVersion: p.version,
		Model:         c.Model,
		ContentHash:   m.frame.SHA256,
		Variant:       c.variant(digest),
	}
	cache := c.Cache
	if m.policy.uncached {
		cache = nil
	}
	if cache != nil {
		if raw, ok := cache.Get(key); ok && len(accept(raw)) == 0 {
			c.count(func(u *Usage) { u.CacheHits++ })
			if c.DryRun {
				return &NotSentError{Code: CodeDryRun, Message: "the response is cached"}
			}
			return nil
		}
	}

	if err := c.admit(len(size)); err != nil {
		return err
	}
	resp, err := c.Chat.Dispatch(ctx, req)
	if err != nil {
		return callError(p.operation, err)
	}

	if resp != nil {
		input, output := tokensOf(resp)
		c.count(func(u *Usage) {
			u.InputTokens.add(input)
			u.OutputTokens.add(output)
		})
	}
	raw, violations := c.answer(resp, p)
	if len(violations) == 0 {
		violations = accept(raw)
	}
	if len(violations) > 0 {
		return &RefusedError{Operation: string(p.operation), Violations: violations}
	}
	if cache != nil {
		if err := cache.Put(key, raw); err != nil {
			c.count(func(u *Usage) { u.CacheErrors++ })
		}
	}
	return nil
}

// request builds the request of one call. Everything that reaches the model
// is in it, which is why its digest is in the cache key's Variant.
func (c *Client) request(p prompt, m material) (llmclient.LlmRequest, error) {
	block, err := contextBlock(m.frame.Tag, m.facts)
	if err != nil {
		return llmclient.LlmRequest{}, err
	}
	maxTokens := c.MaxOutputTokens
	if maxTokens == 0 {
		maxTokens = DefaultMaxOutputTokens
	}
	maxTokens = max(maxTokens, c.Chat.MinOutputTokens())
	req := llmclient.LlmRequest{
		Model: c.Model,
		Messages: []llmclient.Message{
			llmclient.SystemMessage(p.system(m.frame.Rule)),
			llmclient.UserMessage(block + "\n\n" + m.frame.Block),
		},
		MaxTokens: maxTokens,
		Reasoning: c.Reasoning,
	}
	if c.CoerceViaToolUse {
		tool, choice := llmclient.CoerceViaToolUse(p.schemaName, "Give the answer.", p.schema)
		req.Tools, req.ToolChoice = []llmclient.ToolDefinition{tool}, choice
	} else {
		req.ResponseFormat = llmclient.ResponseFormatJSONSchema{Name: p.schemaName, Schema: p.schema}
	}
	return req, nil
}

// admit counts one call of the given size, or says why it is not sent.
func (c *Client) admit(size int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.DryRun {
		c.usage.Calls++
		c.usage.Bytes += int64(size)
		return &NotSentError{Code: CodeDryRun, Message: "dry run"}
	}
	if c.MaxCalls > 0 && c.usage.Calls >= c.MaxCalls {
		return &NotSentError{Code: CodeMaxCalls, Message: fmt.Sprintf("the limit of %d calls is reached", c.MaxCalls)}
	}
	c.usage.Calls++
	c.usage.Bytes += int64(size)
	return nil
}

func (c *Client) count(change func(*Usage)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	change(&c.usage)
}

// tokensOf returns the token counts of a response, nil for a count the
// provider did not report. It is the one place that reads llm-client's usage
// type.
func tokensOf(resp *llmclient.LlmResponse) (input, output *uint64) {
	if resp.Usage == nil {
		return nil, nil
	}
	return resp.Usage.InputTokens, resp.Usage.OutputTokens
}

// callError turns the error of a call into a CallError with a code of this
// package. It is the one place that reads llm-client's error type, so a
// caller needs no import of llm-client to tell spent credit from a rate
// limit.
func callError(op Operation, err error) error {
	out := &CallError{Operation: string(op), Code: CodeProviderError, err: err}
	var provider *llmclient.LlmProviderError
	if !errors.As(err, &provider) {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			out.Code = CodeCallCancelled
		}
		return out
	}
	out.Status = int(provider.Status)
	switch provider.Kind {
	case llmclient.ErrKindRateLimited:
		// Spent credit is rate_limited with the reason quota since
		// llm-client 0.4.0. Its retry policies never retry it, and no wait
		// helps, so it gets a code of its own.
		if provider.RateLimitReason == llmclient.RateLimitReasonQuota {
			out.Code = CodeQuotaExhausted
			break
		}
		out.Code = CodeRateLimited
		if provider.RetryAfterSeconds != nil {
			seconds := *provider.RetryAfterSeconds
			out.RetryAfterSeconds = &seconds
		}
	case llmclient.ErrKindFiltered:
		out.Code = CodeRequestFiltered
	case llmclient.ErrKindContextExceeded:
		out.Code = CodeContextExceeded
	case llmclient.ErrKindUpstreamTimeout:
		out.Code = CodeProviderTimeout
	case llmclient.ErrKindTransient, llmclient.ErrKindHTTP:
		out.Code = CodeProviderTransient
	case llmclient.ErrKindStatus:
		out.Code = CodeProviderStatus
	case llmclient.ErrKindConfiguration, llmclient.ErrKindCapabilityUnsupported:
		out.Code = CodeProviderConfiguration
	case llmclient.ErrKindParse:
		out.Code = CodeProviderParse
	case llmclient.ErrKindCancelled:
		out.Code = CodeCallCancelled
	case llmclient.ErrKindInternal:
		// CodeProviderError
	}
	return out
}

// answer returns the JSON text of the model's answer. A response that was
// cut, withheld or called malformed by the provider has no answer, whatever
// text it carries, and neither has a response that holds anything but the
// answer: every ending and every block is either known to be part of an
// answer or refuses the response.
func (c *Client) answer(resp *llmclient.LlmResponse, p prompt) ([]byte, []Violation) {
	if resp == nil {
		return nil, []Violation{{Code: CodeMalformedOutput, Message: "the provider returned no response"}}
	}
	switch resp.FinishReason.(type) {
	case llmclient.FinishReasonEndTurn, llmclient.FinishReasonStopSequence:
	case llmclient.FinishReasonToolUse:
		if !c.CoerceViaToolUse {
			return nil, []Violation{{Code: CodeUnexpectedOutput, Message: "the response ends with a tool call, but the request has no tool"}}
		}
	case llmclient.FinishReasonMaxTokens:
		return nil, []Violation{{Code: CodeOutputTruncated, Message: "the response was truncated at the output token limit"}}
	case llmclient.FinishReasonFiltered:
		return nil, []Violation{{Code: CodeOutputFiltered, Message: "the provider withheld the response"}}
	case llmclient.FinishReasonMalformedOutput:
		return nil, []Violation{{Code: CodeMalformedOutput, Message: "the provider reported output that does not match the schema"}}
	case llmclient.FinishReasonPaused:
		return nil, []Violation{{Code: CodeUnexpectedOutput, Message: "the provider paused for a provider tool, but the request has no tool"}}
	default:
		return nil, []Violation{{Code: CodeUnexpectedOutput, Message: "the response has an unknown finish reason"}}
	}
	// A response has exactly one answer.
	//
	// With tool coercion it is the input of the one call of the schema's
	// tool. A second call refuses the response: ExtractCoercedResponse
	// would take the first, and which of two answers is meant is not for
	// this package to choose. Text beside the call is not read.
	//
	// Without coercion it is the text blocks joined in their order, as
	// DecodeJSON reads them: a provider may deliver one text in parts. The
	// joined text must be one JSON object, so two answers, or words around
	// an answer, are refused below as malformed. Thinking is never read.
	answers := 0
	for _, block := range resp.Content {
		switch b := block.(type) {
		case llmclient.TextBlock, llmclient.ThinkingBlock, llmclient.RedactedThinkingBlock:
		case llmclient.ToolUseBlock:
			if !c.CoerceViaToolUse || b.Name != p.schemaName {
				return nil, []Violation{{Code: CodeUnexpectedOutput, Message: "the response calls a tool that is not in the request"}}
			}
			if answers++; answers > 1 {
				return nil, []Violation{{Code: CodeUnexpectedOutput, Message: "the response calls the tool more than once"}}
			}
		default:
			// A provider_tool block is output of a kind llm-client does not
			// know, kept in the provider's own JSON. It is not text of the
			// answer and nothing of it may reach a manifest. The message
			// names the kind of block, never its content.
			kind := "unknown"
			if block != nil {
				kind = block.ContentBlockKind()
			}
			return nil, []Violation{{Code: CodeUnexpectedOutput, Message: "the response contains an unexpected block: " + kind}}
		}
	}
	if c.CoerceViaToolUse {
		input, err := llmclient.ExtractCoercedResponse(resp, p.schemaName)
		if err != nil {
			return nil, []Violation{{Code: CodeMalformedOutput, Message: "the response does not use the tool"}}
		}
		raw, err := json.Marshal(input)
		if err != nil {
			return nil, []Violation{{Code: CodeMalformedOutput, Message: "the tool input is not valid JSON"}}
		}
		return raw, nil
	}
	// DecodeJSON reads the final answer strictly (no fence stripping) and
	// json.RawMessage keeps its bytes, so the strict decoding in accept sees
	// exactly what the model wrote.
	var raw json.RawMessage
	if err := resp.DecodeJSON(&raw); err != nil {
		return nil, []Violation{{Code: CodeMalformedOutput, Message: "the response is not valid JSON"}}
	}
	return raw, nil
}
