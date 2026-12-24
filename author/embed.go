package author

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"

	llmclient "github.com/descoped/llm-client/go"
)

// The limits of one embedding call. Gemini takes 100 texts in a call, and
// OpenAI 300,000 tokens; a token is a byte at least.
const (
	maxEmbedTexts = 100
	maxEmbedBytes = 256 << 10
)

// embedVersion is part of the cache key of a vector, as the prompt version is
// of an answer.
const embedVersion = "embed/1"

// CodeVectorInvalid: the provider gave a vector that cannot be used: numbers
// that are not finite, zeros only, or another length than the vectors before it.
const CodeVectorInvalid Code = "vector_invalid"

// UnitText is the text of one unit for EmbedUnits.
type UnitText struct {
	// Text is what is embedded, from IndexText.
	Text string
	// Policies are what the manifest says against sending the unit, and, when
	// the text has a summary, against sending the summary unit. A text without
	// a policy is not sent.
	Policies []Policy
	// IncludeSensitive is Client.IncludeSensitive for this unit.
	IncludeSensitive bool
}

// decide joins the decisions about all policies: one that holds back is enough.
func (u UnitText) decide() Decision {
	return MaySendAll(u.Policies, u.IncludeSensitive)
}

// MaySendAll is MaySend for a text that comes from more than one unit. It may be
// sent when each may, and Reasons has the codes of all. Without a policy it may
// not.
func MaySendAll(policies []Policy, includeSensitive bool) Decision {
	if len(policies) == 0 {
		policies = []Policy{{}}
	}
	all := Decision{Send: true}
	for _, p := range policies {
		d := MaySend(p, includeSensitive)
		all.Send = all.Send && d.Send
		for _, code := range d.Reasons {
			if !slices.Contains(all.Reasons, code) {
				all.Reasons = append(all.Reasons, code)
			}
		}
	}
	all.Overridden = all.Send && len(all.Reasons) > 0
	return all
}

// Embedded is the vector of one text.
type Embedded struct {
	// Vector is nil when there is none: the call failed or was not made.
	Vector Vector
	// Cached says that it came from the cache.
	Cached bool
	// Tried says that a call with the text was made and gave no vector for it.
	// The texts after that call were not sent.
	Tried bool
}

// EmbedUnits returns the vector of each unit text. Several texts go in one call.
// The policies are asked first: when one text may not be sent, none is.
//
// With an error the result has the vectors that there are. A dry run gives a
// NotSentError with CodeDryRun after it has counted every call.
func (c *Client) EmbedUnits(ctx context.Context, units []UnitText) ([]Embedded, error) {
	texts := make([]embedText, len(units))
	for i, u := range units {
		decision := u.decide()
		if !decision.Send {
			c.count(func(use *Usage) { use.HeldBack++ })
			return make([]Embedded, len(units)), &NotSentError{Code: CodeHeldBack, Reasons: decision.Reasons, Message: "the unit's own policy holds its text back"}
		}
		// A cache is a log of what the unit says, on this machine.
		texts[i] = embedText{text: u.Text, uncached: slices.Contains(decision.Reasons, CodeNoLogging)}
	}
	return c.embed(ctx, OpIndex, texts, nil)
}

// EmbedQuestions returns the vector of each question. before, when it is set,
// runs once, before the first call and only when there is one: a caller says
// there what is sent and how many of the questions are.
func (c *Client) EmbedQuestions(ctx context.Context, questions []string, before func(sent int)) ([]Embedded, error) {
	texts := make([]embedText, len(questions))
	for i, question := range questions {
		texts[i] = embedText{text: question}
	}
	return c.embed(ctx, OpQuestion, texts, before)
}

type embedText struct {
	text     string
	uncached bool
}

func (c *Client) embed(ctx context.Context, op Operation, texts []embedText, before func(int)) ([]Embedded, error) {
	out := make([]Embedded, len(texts))
	switch {
	case c.Embedder == nil:
		return out, &NotSentError{Code: CodeNotConfigured, Message: "the provider has no embeddings"}
	case strings.TrimSpace(c.EmbedModel) == "":
		return out, &NotSentError{Code: CodeNotConfigured, Message: "no embedding model is configured"}
	}
	for _, t := range texts {
		if strings.TrimSpace(t.text) == "" || len(t.text) > maxEmbedBytes {
			return out, &NotSentError{Code: CodeProviderConfiguration, Message: "a text is empty or too long to embed"}
		}
	}

	dimensions := 0
	accept := func(v Vector) bool {
		if v.problem() != "" || dimensions != 0 && len(v) != dimensions {
			return false
		}
		dimensions = len(v)
		return true
	}
	// A cached vector is checked as a fresh one, because a cache file is input
	// too.
	var missing []int
	for i, t := range texts {
		if c.Cache != nil && !t.uncached {
			if raw, ok := c.Cache.Get(c.embedKey(op, t.text)); ok {
				var v Vector
				if decodeVector(raw, &v) == nil && accept(v) {
					out[i] = Embedded{Vector: v, Cached: true}
					c.count(func(u *Usage) { u.CacheHits++ })
					continue
				}
			}
		}
		missing = append(missing, i)
	}
	if len(missing) > 0 && before != nil && !c.DryRun {
		before(len(missing))
	}
	var dry error
	for len(missing) > 0 {
		batch := missing[:1]
		for size := len(texts[missing[0]].text); len(batch) < min(len(missing), maxEmbedTexts); {
			if size += len(texts[missing[len(batch)]].text); size > maxEmbedBytes {
				break
			}
			batch = missing[:len(batch)+1]
		}
		missing = missing[len(batch):]
		vectors, err := c.embedCall(ctx, op, texts, batch)
		if IsDryRun(err) {
			dry = err
			continue
		}
		var notSent *NotSentError
		if err != nil {
			for _, i := range batch {
				out[i].Tried = !errors.As(err, &notSent)
			}
			return out, err
		}
		// A vector that cannot be used costs its own text only: the others of the
		// call were sent and paid for.
		var refused error
		for n, vector := range vectors {
			if !accept(vector) {
				out[batch[n]].Tried = true
				refused = &RefusedError{Operation: string(op), Violations: []Violation{{Code: CodeVectorInvalid, Message: "the provider gave a vector that cannot be used"}}}
				continue
			}
			i := batch[n]
			out[i] = Embedded{Vector: vector}
			if c.Cache == nil || texts[i].uncached {
				continue
			}
			raw, err := json.Marshal([]float32(vector))
			if err == nil {
				err = c.Cache.Put(c.embedKey(op, texts[i].text), raw)
			}
			if err != nil {
				c.count(func(u *Usage) { u.CacheErrors++ })
			}
		}
		if refused != nil {
			return out, refused
		}
	}
	return out, dry
}

// embedCall embeds the texts of one batch.
func (c *Client) embedCall(ctx context.Context, op Operation, texts []embedText, batch []int) ([]Vector, error) {
	req := llmclient.EmbeddingRequest{Model: c.EmbedModel, InputType: c.inputType(op)}
	for _, i := range batch {
		req.Inputs = append(req.Inputs, texts[i].text)
	}
	size, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("author: encode the %s request: %w", op, err)
	}
	if err := c.admit(len(size)); err != nil {
		return nil, err
	}
	resp, err := c.Embedder.Embed(ctx, req)
	if err != nil {
		return nil, callError(op, err)
	}
	if resp == nil || len(resp.Embeddings) != len(batch) {
		return nil, &RefusedError{Operation: string(op), Violations: []Violation{{Code: CodeVectorInvalid, Message: "the provider did not give one vector for each text"}}}
	}
	var input *uint64
	if resp.Usage != nil {
		input = &resp.Usage.InputTokens
	}
	c.count(func(u *Usage) { u.InputTokens.add(input) })
	vectors := make([]Vector, len(batch))
	for i, v := range resp.Embeddings {
		vectors[i] = v
	}
	return vectors, nil
}

// inputType tells a Gemini model whether a text is a document or a question,
// because its older model puts the two in different places. The names of
// OpenRouter depend on the model behind it, so nothing is said there, and the
// other providers have no such field.
func (c *Client) inputType(op Operation) *string {
	if llmclient.ProviderKind(c.kind) != llmclient.ProviderKindGemini {
		return nil
	}
	name := "RETRIEVAL_DOCUMENT"
	if op == OpQuestion {
		name = "RETRIEVAL_QUERY"
	}
	return &name
}

// embedKey is the cache key of one vector. It holds a digest and not the text.
// The cached vector still says something about the text: much of a short one can
// be recovered from its embedding.
func (c *Client) embedKey(op Operation, text string) CacheKey {
	inputType := ""
	if t := c.inputType(op); t != nil {
		inputType = *t
	}
	return CacheKey{Operation: op, PromptVersion: embedVersion, Model: c.EmbedModel, ContentHash: TextDigest(text), Variant: c.variant(inputType)}
}

func decodeVector(raw []byte, v *Vector) error { return jsonv2.Unmarshal(raw, v) }
