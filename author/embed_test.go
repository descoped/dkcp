package author

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	llmclient "github.com/descoped/llm-client/go"
)

// fakeEmbedder gives each text the vector [length, 1].
type fakeEmbedder struct {
	requests []llmclient.EmbeddingRequest
	fail     func(call int) error
	vector   func(text string) []float32
}

func (f *fakeEmbedder) Embed(_ context.Context, req llmclient.EmbeddingRequest) (*llmclient.EmbeddingResponse, error) {
	f.requests = append(f.requests, req)
	if f.fail != nil {
		if err := f.fail(len(f.requests)); err != nil {
			return nil, err
		}
	}
	out := &llmclient.EmbeddingResponse{Usage: &llmclient.EmbeddingUsage{InputTokens: 3}}
	for _, text := range req.Inputs {
		v := []float32{float32(len(text)), 1}
		if f.vector != nil {
			v = f.vector(text)
		}
		out.Embeddings = append(out.Embeddings, v)
	}
	return out, nil
}

func openUnit(text string) UnitText {
	return UnitText{Text: text, Policies: []Policy{openPolicy()}}
}

// TestEmbedBatches: texts go in calls of at most 100, in order, and
// MaxCalls ends the run with what there is.
func TestEmbedBatches(t *testing.T) {
	f := &fakeEmbedder{}
	c := &Client{Embedder: f, EmbedModel: "e", MaxCalls: 2}
	units := make([]UnitText, 250)
	for i := range units {
		units[i] = openUnit(strings.Repeat("x", i+1))
	}
	got, err := c.EmbedUnits(context.Background(), units)
	var notSent *NotSentError
	if !errors.As(err, &notSent) || notSent.Code != CodeMaxCalls || len(f.requests) != 2 || len(f.requests[0].Inputs) != 100 {
		t.Fatalf("%v, %d calls", err, len(f.requests))
	}
	for i, e := range got {
		if i < 200 != (e.Vector != nil) || i < 200 && e.Vector[0] != float32(i+1) || e.Tried {
			t.Fatalf("text %d: %+v", i, e)
		}
	}
	// The size of a call is bounded too.
	f.requests = nil
	c.MaxCalls = 0
	big := strings.Repeat("y", maxEmbedBytes/2)
	if _, err := c.EmbedUnits(context.Background(), []UnitText{openUnit(big), openUnit(big), openUnit("z")}); err != nil || len(f.requests) != 2 {
		t.Errorf("%v, %d calls", err, len(f.requests))
	}
	if u := c.Usage(); u.InputTokens.Sum != 12 || u.Calls != 4 {
		t.Errorf("%+v", u)
	}
}

// TestEmbedPolicy: one unit that may not be sent keeps every text back. A text
// without a policy may not be sent.
func TestEmbedPolicy(t *testing.T) {
	secret := policyFrom(t, "", "sensitivity: restricted")
	for name, held := range map[string]UnitText{
		"its own policy":           {Text: "s", Policies: []Policy{secret}},
		"the policy of a summary":  {Text: "s", Policies: []Policy{openPolicy(), secret}},
		"no policy":                {Text: "s"},
		"a policy that is not set": {Text: "s", Policies: []Policy{{}}},
	} {
		f := &fakeEmbedder{}
		c := &Client{Embedder: f, EmbedModel: "e"}
		_, err := c.EmbedUnits(context.Background(), []UnitText{openUnit("x"), held})
		var notSent *NotSentError
		if !errors.As(err, &notSent) || notSent.Code != CodeHeldBack || len(f.requests) != 0 {
			t.Errorf("%s: %v, %d calls", name, err, len(f.requests))
		}
	}
	f := &fakeEmbedder{}
	c := &Client{Embedder: f, EmbedModel: "e"}
	if _, err := c.EmbedUnits(context.Background(), []UnitText{{Text: "s", Policies: []Policy{secret}, IncludeSensitive: true}}); err != nil || len(f.requests) != 1 {
		t.Errorf("%v", err)
	}
}

// TestEmbedCache: a vector is asked for once for the same text, model, provider
// and purpose; the cache has no question in it; a damaged entry is asked for
// again; and before runs only before a call.
func TestEmbedCache(t *testing.T) {
	dir := t.TempDir()
	cache, err := OpenCache(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	f := &fakeEmbedder{}
	c := &Client{Embedder: f, EmbedModel: "e", Cache: cache, kind: "gemini"}
	announced := 0
	ask := func(calls int, questions ...string) []Embedded {
		t.Helper()
		f.requests = nil
		got, err := c.EmbedQuestions(context.Background(), questions, func(n int) { announced += n })
		if err != nil || len(f.requests) != calls {
			t.Fatalf("%v, %d calls, want %d", err, len(f.requests), calls)
		}
		return got
	}
	ask(1, "my secret question", "b")
	if got := ask(0, "my secret question"); !got[0].Cached || got[0].Vector[0] != 18 {
		t.Errorf("%+v", got)
	}
	if got := ask(1, "b", "ccc"); !got[0].Cached || got[1].Cached || !slices.Equal(f.requests[0].Inputs, []string{"ccc"}) {
		t.Errorf("%+v", got)
	}
	if announced != 3 {
		t.Errorf("announced %d texts", announced)
	}
	files := 0
	filepath.WalkDir(dir, func(name string, d os.DirEntry, _ error) error {
		if d.IsDir() {
			return nil
		}
		files++
		data, _ := os.ReadFile(name)
		if strings.Contains(string(data), "secret") {
			t.Errorf("%s has the question", name)
		}
		return os.WriteFile(name, []byte(strings.Replace(string(data), "[", "[null,", 1)), 0o600)
	})
	if files != 3 {
		t.Errorf("%d files", files)
	}
	ask(1, "b")

	// Another purpose, provider, address or model is another vector.
	ask(0, "b")
	if _, err := c.EmbedUnits(context.Background(), []UnitText{openUnit("b")}); err != nil || len(f.requests) != 1 {
		t.Errorf("a question served as a unit: %v", err)
	}
	c.baseURL = "http://127.0.0.1"
	ask(1, "b")
	c.EmbedModel = "e2"
	ask(1, "b")
	c.kind = "openai"
	ask(1, "b")

	// no-logging keeps a vector out of the cache.
	private := policyFrom(t, "", "compliance: {restrictions: [no-logging]}")
	f.requests = nil
	for range 2 {
		if _, err := c.EmbedUnits(context.Background(), []UnitText{{Text: "private", Policies: []Policy{private}, IncludeSensitive: true}}); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.requests) != 2 {
		t.Errorf("%d calls", len(f.requests))
	}
}

// TestEmbedInputType: only Gemini is told what a text is for.
func TestEmbedInputType(t *testing.T) {
	for kind, want := range map[string][2]string{"gemini": {"RETRIEVAL_DOCUMENT", "RETRIEVAL_QUERY"}, "openai": {}, "openrouter": {}, "openai_compatible": {}} {
		f := &fakeEmbedder{}
		c := &Client{Embedder: f, EmbedModel: "e", kind: kind}
		c.EmbedUnits(context.Background(), []UnitText{openUnit("a")})
		c.EmbedQuestions(context.Background(), []string{"a"}, nil)
		var got [2]string
		for i, r := range f.requests {
			if r.InputType != nil {
				got[i] = *r.InputType
			}
		}
		if got != want {
			t.Errorf("%s: %q", kind, got)
		}
	}
}

// TestEmbedRefusals: a vector that cannot be used is refused with a code and is
// not stored, a failed call has its code, and a dry run sends nothing.
func TestEmbedRefusals(t *testing.T) {
	for name, vector := range map[string]func(string) []float32{
		"zeros":          func(string) []float32 { return []float32{0, 0} },
		"nothing":        func(string) []float32 { return nil },
		"too long":       func(string) []float32 { return make([]float32, MaxDimensions+1) },
		"lengths differ": func(s string) []float32 { return slices.Repeat([]float32{1}, len(s)) },
	} {
		cache, _ := OpenCache(t.TempDir())
		c := &Client{Embedder: &fakeEmbedder{vector: vector}, EmbedModel: "e", Cache: cache}
		got, err := c.EmbedQuestions(context.Background(), []string{"a", "bb"}, nil)
		var refused *RefusedError
		if !errors.As(err, &refused) || refused.Violations[0].Code != CodeVectorInvalid || got[1].Vector != nil {
			t.Errorf("%s: %v", name, err)
		}
		cache.Close()
	}

	f := &fakeEmbedder{fail: func(call int) error {
		if call == 2 {
			return fmt.Errorf("broken")
		}
		return nil
	}}
	c := &Client{Embedder: f, EmbedModel: "e"}
	units := make([]UnitText, 201)
	for i := range units {
		units[i] = openUnit("x")
	}
	got, err := c.EmbedUnits(context.Background(), units)
	var call *CallError
	if !errors.As(err, &call) || got[99].Vector == nil || !got[100].Tried || got[200].Tried || got[200].Vector != nil {
		t.Errorf("%v", err)
	}

	f = &fakeEmbedder{}
	c = &Client{Embedder: f, EmbedModel: "e", DryRun: true}
	if _, err := c.EmbedUnits(context.Background(), units); !IsDryRun(err) || len(f.requests) != 0 || c.Usage().Calls != 3 {
		t.Errorf("%v, %+v", err, c.Usage())
	}
	for name, c := range map[string]*Client{"no embedder": {EmbedModel: "e"}, "no model": {Embedder: f}} {
		var notSent *NotSentError
		if _, err := c.EmbedUnits(context.Background(), units); !errors.As(err, &notSent) || notSent.Code != CodeNotConfigured {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := (&Client{Embedder: f, EmbedModel: "e"}).EmbedQuestions(context.Background(), []string{" "}, nil); err == nil || len(f.requests) != 0 {
		t.Error("an empty text was sent")
	}
}

// TestEmbedKeepsTheOtherVectorsOfACall: a vector that cannot be used costs its
// own text only. The others of the call are returned and cached, and no later
// call is made.
func TestEmbedKeepsTheOtherVectorsOfACall(t *testing.T) {
	cache, _ := openCache(t)
	f := &fakeEmbedder{vector: func(text string) []float32 {
		if text == "bad" {
			return []float32{0, 0}
		}
		return []float32{1, 2}
	}}
	c := &Client{Embedder: f, EmbedModel: "e", Cache: cache}
	units := make([]UnitText, maxEmbedTexts+1)
	for i := range units {
		units[i] = openUnit(strings.Repeat("x", i+1))
	}
	units[1] = openUnit("bad")
	got, err := c.EmbedUnits(context.Background(), units)
	var refused *RefusedError
	if !errors.As(err, &refused) || refused.Violations[0].Code != CodeVectorInvalid || len(f.requests) != 1 {
		t.Fatalf("%v after %d calls", err, len(f.requests))
	}
	for i, e := range got[:maxEmbedTexts] {
		if (e.Vector == nil) != (i == 1) || e.Tried != (i == 1) {
			t.Errorf("text %d: %+v", i, e)
		}
	}
	if last := got[maxEmbedTexts]; last.Vector != nil || last.Tried {
		t.Errorf("the text of the call that was not made: %+v", last)
	}
	if got, err := c.EmbedUnits(context.Background(), units[2:4]); err != nil || !got[0].Cached || !got[1].Cached {
		t.Errorf("the vectors that arrived were not cached: %+v, %v", got, err)
	}
}

// TestOpenForEmbeddingsOnly: an embedding model needs no chat model, and a
// provider without embeddings is refused.
func TestOpenForEmbeddingsOnly(t *testing.T) {
	keys := env(map[string]string{"OPENAI_API_KEY": fakeKey, "ANTHROPIC_API_KEY": fakeKey})
	c, err := Open(Config{Provider: "openai", EmbedModel: "e"}, keys)
	if err != nil || c.Embedder == nil {
		t.Fatalf("%v", err)
	}
	c.Close()
	var notSent *NotSentError
	if _, err := Open(Config{Provider: "anthropic", EmbedModel: "e"}, keys); !errors.As(err, &notSent) || notSent.Code != CodeNotConfigured {
		t.Errorf("%v", err)
	}
}
