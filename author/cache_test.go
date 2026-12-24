package author

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	llmclient "github.com/descoped/llm-client/go"

	"github.com/descoped/dkcp/diag"
)

func openCache(t *testing.T) (*Cache, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), ".kcp", "cache")
	cache, err := OpenCache(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cache.Close() })
	return cache, dir
}

var testKey = CacheKey{
	Operation: OpDraft, PromptVersion: DraftPromptVersion, Model: testModel,
	ContentHash: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
}

// TestCacheRoundTrip: what is put under a key is what Get returns for it.
func TestCacheRoundTrip(t *testing.T) {
	cache, _ := openCache(t)
	if _, ok := cache.Get(testKey); ok {
		t.Fatal("hit in an empty cache")
	}
	output := []byte(`{"intent":"x"}`)
	if err := cache.Put(testKey, output); err != nil {
		t.Fatal(err)
	}
	got, ok := cache.Get(testKey)
	if !ok || !bytes.Equal(got, output) {
		t.Errorf("Get = %q, %v", got, ok)
	}
}

// TestCacheKeyParts: content hash, prompt version, operation, model and
// variant each make another entry.
func TestCacheKeyParts(t *testing.T) {
	cache, _ := openCache(t)
	if err := cache.Put(testKey, []byte(`{"n":0}`)); err != nil {
		t.Fatal(err)
	}
	changes := map[string]func(*CacheKey){
		"operation":      func(k *CacheKey) { k.Operation = OpSummarize },
		"prompt version": func(k *CacheKey) { k.PromptVersion = "draft/2" },
		"model":          func(k *CacheKey) { k.Model = "another-model" },
		"content hash":   func(k *CacheKey) { k.ContentHash = strings.Repeat("0", 64) },
		"variant":        func(k *CacheKey) { k.Variant = "fields-hash" },
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			key := testKey
			change(&key)
			if _, ok := cache.Get(key); ok {
				t.Errorf("a key with another %s hit", name)
			}
		})
	}
	if _, ok := cache.Get(testKey); !ok {
		t.Error("the original key no longer hits")
	}
}

// TestCacheFilesAreNamedByHash: nothing a manifest or a configuration says
// becomes part of a path.
func TestCacheFilesAreNamedByHash(t *testing.T) {
	cache, dir := openCache(t)
	key := testKey
	key.Model = "../../../etc/evil"
	key.ContentHash = "../../outside"
	if err := cache.Put(key, []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "draft"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || len(entries[0].Name()) != 64+len(".json") {
		t.Errorf("unexpected files: %v", entries)
	}
	if _, err := os.Stat(filepath.Join(dir, "..", "..", "outside")); err == nil {
		t.Error("a file was written outside the cache")
	}
	bad := testKey
	bad.Operation = "../escape"
	if err := cache.Put(bad, []byte(`{}`)); err == nil {
		t.Error("an operation that does not exist was stored")
	}
	if _, ok := cache.Get(bad); ok {
		t.Error("an operation that does not exist hit")
	}
}

// TestCacheMissOnBadFile: a file that is malformed, too large, empty or
// written for another key is a miss, never an error and never an answer.
func TestCacheMissOnBadFile(t *testing.T) {
	cache, dir := openCache(t)
	if err := cache.Put(testKey, []byte(`{"n":1}`)); err != nil {
		t.Fatal(err)
	}
	_, name, _ := testKey.file()
	path := filepath.Join(dir, "draft", name)
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	other := testKey
	other.Model = "another-model"
	otherEntry, _ := json.Marshal(cacheEntry{other.Operation, other.PromptVersion, other.Model, other.ContentHash, "", json.RawMessage(`{"n":2}`)})
	cases := map[string][]byte{
		"not JSON":      []byte("not json"),
		"empty":         nil,
		"another key":   otherEntry,
		"extra field":   bytes.Replace(good, []byte(`{"operation"`), []byte(`{"extra":1,"operation"`), 1),
		"no output":     bytes.Replace(good, []byte(`"output":{"n":1}`), []byte(`"output":null`), 1),
		"too large":     append(bytes.Repeat([]byte(" "), maxCacheFile), good...),
		"truncated":     good[:len(good)/2],
		"array":         []byte(`[]`),
		"missing brace": good[:len(good)-1],
		"trailing text": append(append([]byte(nil), good...), " {}"...),
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(path, content, 0o600); err != nil {
				t.Fatal(err)
			}
			if got, ok := cache.Get(testKey); ok {
				t.Errorf("hit on a bad file: %q", got)
			}
		})
	}
}

// TestCachePutRefusesWhatIsNotJSON: only an answer that is JSON is stored.
func TestCachePutRefusesWhatIsNotJSON(t *testing.T) {
	cache, _ := openCache(t)
	if err := cache.Put(testKey, []byte("not json")); err == nil {
		t.Error("stored text that is not JSON")
	}
	if err := cache.Put(testKey, []byte(`"`+strings.Repeat("a", maxCacheFile)+`"`)); err == nil {
		t.Error("stored an answer above the size limit")
	}
}

// TestCacheStaysInsideItsDirectory: a symbolic link in the cache directory
// that points outside it is not followed.
func TestCacheStaysInsideItsDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating a symbolic link needs a privilege on Windows")
	}
	base := t.TempDir()
	outside := filepath.Join(base, "outside")
	dir := filepath.Join(base, "cache")
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "draft")); err != nil {
		t.Fatal(err)
	}
	cache, err := OpenCache(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	if err := cache.Put(testKey, []byte(`{}`)); err == nil {
		t.Error("wrote through a link that leaves the cache directory")
	}
	entries, _ := os.ReadDir(outside)
	if len(entries) != 0 {
		t.Errorf("files outside the cache: %v", entries)
	}
}

// TestUnchangedContentCostsNothing: the second draft of the same content
// with the same prompt and model comes from the cache, and a changed content,
// model or prompt does not.
func TestUnchangedContentCostsNothing(t *testing.T) {
	cache, _ := openCache(t)
	client, chat := scripted(encode(t, validDraft()))
	client.Cache = cache
	in := DraftInput{Project: "demo", Unit: testUnit, Others: testOthers}

	first, err := client.Draft(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	second, err := client.Draft(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if chat.calls() != 1 {
		t.Errorf("%d calls for two drafts of one content, want 1", chat.calls())
	}
	if first.Intent != second.Intent || second.Source != first.Source {
		t.Error("the cached draft differs from the first")
	}
	if usage := client.Usage(); usage.Calls != 1 || usage.CacheHits != 1 {
		t.Errorf("usage = %+v", usage)
	}

	changed := in
	changed.Unit.Content = append([]byte(nil), testUnit.Content...)
	changed.Unit.Content = append(changed.Unit.Content, "More.\n"...)
	if _, err := client.Draft(context.Background(), changed); err != nil {
		t.Fatal(err)
	}
	client.Model = "another-model"
	if _, err := client.Draft(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if chat.calls() != 3 {
		t.Errorf("%d calls, want 3: changed content and another model must miss", chat.calls())
	}
}

// TestCachedAnswerIsCheckedAgain: a cache file is input. A planted or stale
// entry that fails the checks is not served; the model is asked instead.
func TestCachedAnswerIsCheckedAgain(t *testing.T) {
	cache, _ := openCache(t)
	client, chat := scripted(encode(t, validDraft()))
	client.Cache = cache
	in := DraftInput{Project: "demo", Unit: testUnit, Others: testOthers}
	key := draftKey(t, client, in)

	planted := validDraft()
	planted["kind"] = "executable"
	planted["load_eligible"] = true
	if err := cache.Put(key, []byte(encode(t, planted))); err != nil {
		t.Fatal(err)
	}
	draft, err := client.Draft(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if draft.Kind != "knowledge" || chat.calls() != 1 {
		t.Errorf("the planted entry was served: kind %q, %d calls", draft.Kind, chat.calls())
	}

	// An entry that names a unit the manifest does not have.
	stale := validDraft()
	stale["depends_on"] = []any{"removed-unit"}
	if err := cache.Put(key, []byte(encode(t, stale))); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Draft(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if chat.calls() != 2 {
		t.Errorf("%d calls, want 2: the stale entry must miss", chat.calls())
	}
}

// TestCacheIsOfOneProvider: a server at another address, or another kind of
// provider, is asked although the model has the same name.
func TestCacheIsOfOneProvider(t *testing.T) {
	cache, _ := openCache(t)
	ask := func(kind, baseURL, text string) string {
		t.Helper()
		client, _ := scripted(encode(t, map[string]any{"summary": text}))
		client.Cache, client.kind, client.baseURL = cache, kind, baseURL
		s, err := client.Summarize(context.Background(), SummarizeInput{Project: "demo", Unit: testUnit})
		if err != nil {
			t.Fatal(err)
		}
		return s.Text
	}
	const first, second, third = "The first server says this.", "The second server says that.", "The third one differs."
	ask("openai_compatible", "http://127.0.0.1:1111/v1", first)
	if got := ask("openai_compatible", "http://127.0.0.1:1111/v1", second); got != first {
		t.Errorf("the same server was asked twice: %q", got)
	}
	if got := ask("openai_compatible", "http://127.0.0.1:2222/v1", second); got != second {
		t.Errorf("another address got %q", got)
	}
	if got := ask("openrouter", "http://127.0.0.1:1111/v1", third); got != third {
		t.Errorf("another provider got %q", got)
	}
}

// TestCacheHasNothingOfAUnitThatForbidsIt: no answer about a unit whose
// restriction is no-logging or whose indexing denies cache-permanently is stored,
// and one that was stored before is not served.
func TestCacheHasNothingOfAUnitThatForbidsIt(t *testing.T) {
	for _, tc := range []struct{ root, unit string }{
		{"", "indexing: {deny: [cache-permanently]}"},
		{"indexing: {deny: [cache-permanently]}\n", ""},
		{"", "compliance: {restrictions: [no-logging]}"},
	} {
		t.Run(tc.root+tc.unit, func(t *testing.T) {
			cache, dir := openCache(t)
			client, chat := scripted(encode(t, map[string]any{"summary": "The page explains how clients authenticate."}))
			client.Cache, client.IncludeSensitive = cache, true
			unit := testUnit
			unit.Policy = policyFrom(t, tc.root, tc.unit)
			ask := func(calls int) {
				t.Helper()
				if _, err := client.Summarize(context.Background(), SummarizeInput{Project: "demo", Unit: unit}); err != nil {
					t.Fatal(err)
				}
				if chat.calls() != calls {
					t.Errorf("%d calls, want %d", chat.calls(), calls)
				}
			}
			ask(1)
			if entries, _ := os.ReadDir(dir); len(entries) != 0 {
				t.Errorf("the cache has %v", entries)
			}
			unit.Policy = openPolicy()
			ask(2)
			ask(2) // from the cache
			unit.Policy = policyFrom(t, tc.root, tc.unit)
			ask(3)
		})
	}
}

// draftKey returns the cache key the client uses for a draft of in. It asks a
// second client that has no cache and reads the request that client sent.
func draftKey(t *testing.T, client *Client, in DraftInput) CacheKey {
	t.Helper()
	probe, chat := scripted(encode(t, validDraft()))
	probe.Model, probe.MaxOutputTokens = client.Model, client.MaxOutputTokens
	probe.Reasoning, probe.CoerceViaToolUse = client.Reasoning, client.CoerceViaToolUse
	if _, err := probe.Draft(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	digest, err := llmclient.RequestDigest(chat.requests[0])
	if err != nil {
		t.Fatal(err)
	}
	return CacheKey{
		Operation: OpDraft, PromptVersion: DraftPromptVersion, Model: client.Model,
		ContentHash: Frame(in.Unit.Path, in.Unit.Content).SHA256, Variant: client.variant(digest),
	}
}

// TestCacheKeyCoversTheRequest: the key covers every input of the request,
// so a change to any of them misses the cache. A draft written before a unit
// was added to the manifest is not served after it.
func TestCacheKeyCoversTheRequest(t *testing.T) {
	low := llmclient.ReasoningLow
	changes := map[string]func(*Client, *DraftInput){
		"another unit in the manifest": func(_ *Client, in *DraftInput) {
			in.Others = append(slices.Clone(in.Others), Other{ID: "deploy", Intent: "How is the service deployed?"})
		},
		"another intent of another unit": func(_ *Client, in *DraftInput) {
			in.Others = slices.Clone(in.Others)
			in.Others[0].Intent = "What does the project do?"
		},
		"a unit removed from the manifest": func(_ *Client, in *DraftInput) { in.Others = in.Others[1:] },
		"project":                          func(_ *Client, in *DraftInput) { in.Project = "another" },
		"unit id":                          func(_ *Client, in *DraftInput) { in.Unit.ID = "authn" },
		"reasoning":                        func(c *Client, _ *DraftInput) { c.Reasoning = &low },
		"tool use":                         func(c *Client, _ *DraftInput) { c.CoerceViaToolUse = true },
		"max output tokens":                func(c *Client, _ *DraftInput) { c.MaxOutputTokens = 512 },
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			cache, _ := openCache(t)
			client, chat := scripted(encode(t, validDraft()))
			client.Cache = cache
			in := DraftInput{Project: "demo", Unit: testUnit, Others: testOthers}
			for range 2 {
				if _, err := client.Draft(context.Background(), in); err != nil {
					t.Fatal(err)
				}
			}
			if chat.calls() != 1 {
				t.Fatalf("%d calls for the same draft twice, want 1", chat.calls())
			}
			change(client, &in)
			if client.CoerceViaToolUse {
				chat.tool = prompts[OpDraft].schemaName
			}
			if _, err := client.Draft(context.Background(), in); err != nil {
				t.Fatal(err)
			}
			if chat.calls() != 2 {
				t.Errorf("%d calls, want 2: a changed %s must miss the cache", chat.calls(), name)
			}
			if usage := client.Usage(); usage.CacheHits != 1 {
				t.Errorf("%d cache hits, want 1", usage.CacheHits)
			}
		})
	}
}

// TestCacheKeyLeavesOutWhatOnlyChecksRead: the dependencies of the other
// units are not shown to the model, so they are not in the key. The cached
// answer is checked against them again, and one that would now close a cycle
// is not served.
func TestCacheKeyLeavesOutWhatOnlyChecksRead(t *testing.T) {
	cache, _ := openCache(t)
	answer := validDraft()
	answer["depends_on"] = []any{"overview"}
	client, chat := scripted(encode(t, answer))
	client.Cache = cache
	in := DraftInput{Project: "demo", Unit: testUnit, Others: testOthers}
	if _, err := client.Draft(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	// The same manifest, except that "glossary" now depends on this unit:
	// auth -> overview -> glossary -> auth.
	in.Others = slices.Clone(in.Others)
	in.Others[1].DependsOn = []string{testUnit.ID}
	_, err := client.Draft(context.Background(), in)
	wantDiagnostic(t, err, diag.DependsOnCycle, "depends_on[0]")
	if chat.calls() != 2 || client.Usage().CacheHits != 0 {
		t.Errorf("%d calls and %d cache hits, want 2 and 0: the cached draft must not be served", chat.calls(), client.Usage().CacheHits)
	}
}

// TestRefusedAnswerIsNotCached: an answer that fails a check is never stored.
func TestRefusedAnswerIsNotCached(t *testing.T) {
	cache, dir := openCache(t)
	bad := validDraft()
	bad["kind"] = "skill"
	client, chat := scripted(encode(t, bad))
	client.Cache = cache
	in := DraftInput{Unit: testUnit}
	for range 2 {
		if _, err := client.Draft(context.Background(), in); err == nil {
			t.Fatal("a refused draft was returned")
		}
	}
	if chat.calls() != 2 {
		t.Errorf("%d calls, want 2", chat.calls())
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, "draft")); len(entries) != 0 {
		t.Errorf("a refused answer was stored: %v", entries)
	}
}

// TestReviewCacheFollowsTheFields: a review is about the current fields, so
// other fields for the same content are asked about again.
func TestReviewCacheFollowsTheFields(t *testing.T) {
	cache, _ := openCache(t)
	client, chat := scripted(`{"reason":"Still fits.","accurate":true,"draft":null}`)
	client.Cache = cache
	in := ReviewInput{Project: "demo", Unit: testUnit, Current: testFields, Others: testOthers}
	for range 2 {
		if _, err := client.Review(context.Background(), in); err != nil {
			t.Fatal(err)
		}
	}
	if chat.calls() != 1 {
		t.Errorf("%d calls for the same review twice, want 1", chat.calls())
	}
	in.Current.Intent = "How do I deploy?"
	if _, err := client.Review(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if chat.calls() != 2 {
		t.Errorf("%d calls, want 2: changed fields must miss", chat.calls())
	}
}
