package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/descoped/dkcp/author"
)

// fakeEmbedder is a server that speaks the embeddings API of OpenAI on a
// loopback address. A text gets one number for each subject it is about, so the
// tests know which texts are alike.
type fakeEmbedder struct {
	mu     sync.Mutex
	texts  []string // every text that was sent
	calls  int
	status int
	vector func(text string) []float64
}

// subjects has the words of one subject in each entry.
var subjects = [][]string{{"deploy", "ship", "release"}, {"faq", "question", "ask"}, {"api", "endpoint", "calls"}}

func subjectVector(text string) []float64 {
	v := make([]float64, len(subjects)+2)
	// What all units share, and a question has less of: their intents end in a
	// question mark, and the questions of the tests do not.
	v[len(subjects)] = 0.1
	if strings.Contains(text, "?") {
		v[len(subjects)] = 0.5
	}
	v[len(subjects)+1] = 1 // no subject
	for i, words := range subjects {
		for _, word := range words {
			if strings.Contains(strings.ToLower(text), word) {
				v[i], v[len(subjects)+1] = 1, 0
			}
		}
	}
	return v
}

func embedder(t *testing.T) *fakeEmbedder {
	t.Helper()
	f := &fakeEmbedder{status: 200, vector: subjectVector}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var request struct{ Input []string }
		if json.Unmarshal(body, &request) != nil || r.URL.Path != "/v1/embeddings" {
			w.WriteHeader(404)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls++
		f.texts = append(f.texts, request.Input...)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("x-should-retry", "false")
		w.WriteHeader(f.status)
		if f.status != 200 {
			json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": "no"}})
			return
		}
		data := []any{}
		for i, text := range request.Input {
			data = append(data, map[string]any{"object": "embedding", "index": i, "embedding": f.vector(text)})
		}
		json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data, "model": "fake", "usage": map[string]any{"prompt_tokens": 7, "total_tokens": 7}})
	}))
	t.Cleanup(server.Close)
	home := t.TempDir()
	for name, value := range map[string]string{
		envProvider: "", envModel: "", envBaseURL: "", envKeyEnv: "",
		envEmbedProvider: "openai_compatible", envEmbedModel: "fake", envEmbedBaseURL: server.URL, envEmbedKeyEnv: "",
		"HOME": home, "XDG_CACHE_HOME": filepath.Join(home, "cache"), "LocalAppData": filepath.Join(home, "cache"),
	} {
		t.Setenv(name, value)
	}
	return f
}

// sent returns the texts that were sent since the last time, and the calls.
func (f *fakeEmbedder) sent() ([]string, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	texts, calls := f.texts, f.calls
	f.texts, f.calls = nil, 0
	return texts, calls
}

const indexFileName = ".kcp/index/openai_compatible-fake.json"

// indexed is a project with its index.
func indexed(t *testing.T, extra ...string) *fakeEmbedder {
	t.Helper()
	f := embedder(t)
	authorProject(t, extra...)
	if code, out, errOut := run(t, "index", "--write"); code != ExitOK {
		t.Fatalf("exit %d\n%s%s", code, out, errOut)
	}
	f.sent()
	return f
}

type hybridOutput struct {
	Error    any
	Semantic *struct {
		Min     float64 `json:"min_similarity"`
		Without int     `json:"units_without_similarity"`
	}
	Hybrid  *hybridUse
	Results []struct {
		UnitID string `json:"unit_id"`
		Ranks  *struct {
			Lexical  *int `json:"lexical_rank"`
			Semantic *int `json:"semantic_rank"`
		}
	}
	Excluded []struct {
		UnitID string `json:"unit_id"`
		Code   string
	}
	Warnings []struct{ Code, Message string }
}

func (o hybridOutput) ids() string {
	var ids []string
	for _, r := range o.Results {
		ids = append(ids, r.UnitID)
	}
	return strings.Join(ids, " ")
}

func (o hybridOutput) codes() string {
	var codes []string
	for _, w := range o.Warnings {
		codes = append(codes, w.Code)
	}
	return strings.Join(codes, " ")
}

func askHybrid(t *testing.T, exit int, args ...string) (hybridOutput, string) {
	t.Helper()
	code, out, errOut := run(t, append([]string{"query", "--json", "--scorer", "hybrid"}, args...)...)
	var doc hybridOutput
	if err := json.Unmarshal([]byte(out), &doc); err != nil || code != exit {
		t.Fatalf("%v: exit %d, want %d, %v\n%s%s", args, code, exit, err, out, errOut)
	}
	return doc, errOut
}

// TestIndexOutput pins the text, the JSON and the file.
func TestIndexOutput(t *testing.T) {
	f := embedder(t)
	authorProject(t, "triggers: [deploy, release]")
	code, out, errOut := run(t, "index")
	if code != ExitOK || exists(".kcp") || !strings.Contains(errOut, "dkcp index: sending 3 texts to openai_compatible at http://127.0.0.1:") ||
		!strings.Contains(errOut, "  to send: guide (docs/guide.md, 33 bytes)") {
		t.Errorf("exit %d\n%s", code, errOut)
	}
	golden(t, "index/index.txt", out)
	texts, calls := f.sent()
	if want := []string{"How do I deploy?\n\ndeploy, release", "What is faq?", "What is api?\n\napi"}; !slices.Equal(texts, want) || calls != 1 {
		t.Errorf("%d calls with %q", calls, texts)
	}

	code, out, _ = run(t, "index", "--write", "--json")
	if _, calls := f.sent(); code != ExitOK || calls != 0 {
		t.Errorf("exit %d, %d calls: the vectors were in the cache", code, calls)
	}
	golden(t, "index/written.json", strings.ReplaceAll(out, os.Getenv(envEmbedBaseURL), "http://127.0.0.1"))
	golden(t, "index/file.json", readFile(t, indexFileName))
	if left := tempFiles(t, ".kcp/index"); len(left) > 0 {
		t.Errorf("temporary files: %v", left)
	}

	// Nothing changed: no vector is asked for, with the cache or without.
	doc := authored(t, ExitOK, "index", "--write", "--no-cache")
	if _, calls := f.sent(); calls != 0 || doc.Verdict != "unchanged" || doc.outcomes() != "guide:current faq:current api:current" {
		t.Errorf("%d calls, %+v", calls, doc)
	}
}

// Rule: only the units whose text changed are embedded again; a unit that left
// the manifest loses its vector; with an id the others keep theirs.
func TestIndexIsIncremental(t *testing.T) {
	f := indexed(t)
	writeFile(t, "knowledge.yaml", strings.NewReplacer("What is faq?", "Which questions are asked?", "What is api?", "Which endpoints are there?").Replace(readFile(t, "knowledge.yaml")))
	doc := authored(t, ExitOK, "index", "--write", "faq")
	if texts, _ := f.sent(); doc.outcomes() != "faq:embedded" || !slices.Equal(texts, []string{"Which questions are asked?"}) {
		t.Errorf("%s, sent %q", doc.outcomes(), texts)
	}
	x, err := author.ParseIndex([]byte(readFile(t, indexFileName)))
	if err != nil || len(x.Entries) != 2 { // api is out of date, so its vector is gone
		t.Fatalf("%+v %v", x, err)
	}
	writeFile(t, "knowledge.yaml", projectManifest())
	doc = authored(t, ExitOK, "index", "--write")
	if x, _ = author.ParseIndex([]byte(readFile(t, indexFileName))); doc.Verdict != "written" || len(x.Entries) != 1 || x.Entries[0].ID != "guide" {
		t.Errorf("%+v %+v", doc, x)
	}
}

// Rule: a unit whose policy, or the policy of whose summary, speaks against
// sending is held back with the codes and has no vector, also when the index had
// one. no-logging keeps the vector out of the cache.
func TestIndexHoldsBack(t *testing.T) {
	f := indexed(t)
	summary := "  - id: guide-summary\n    path: docs/faq.md\n    intent: \"A short guide?\"\n    scope: global\n    audience: [agent]\n    sensitivity: restricted\n"
	writeFile(t, "knowledge.yaml", strings.Replace(projectManifest("hints: {summary_unit: guide-summary}"), "units:\n", "units:\n"+summary, 1))
	doc := authored(t, ExitFindings, "index", "--write")
	if texts, _ := f.sent(); doc.outcomes() != "guide-summary:held_back:sensitivity_restricted guide:held_back:sensitivity_restricted" || len(texts) != 0 {
		t.Errorf("%s, sent %q", doc.outcomes(), texts)
	}
	if x, err := author.ParseIndex([]byte(readFile(t, indexFileName))); err != nil || len(x.Entries) != 0 {
		t.Errorf("%+v %v", x, err)
	}
	doc = authored(t, ExitFindings, "index", "--include-sensitive", "guide")
	if texts, _ := f.sent(); !strings.Contains(doc.outcomes(), "guide:embedded") || len(texts) != 1 || !strings.Contains(texts[0], "# FAQ") {
		t.Errorf("%s, sent %q", doc.outcomes(), texts)
	}

	// The text is the same, and the vector is there from before.
	indexed(t)
	writeFile(t, "knowledge.yaml", readFile(t, "knowledge.yaml")+"    sensitivity: restricted\n")
	doc = authored(t, ExitFindings, "index", "--write", "guide", "api")
	if x, _ := author.ParseIndex([]byte(readFile(t, indexFileName))); doc.outcomes() != "guide:current api:held_back:sensitivity_restricted" || len(x.Entries) != 2 {
		t.Errorf("%s, %+v", doc.outcomes(), x)
	}

	f = embedder(t)
	authorProject(t)
	writeFile(t, "knowledge.yaml", projectManifest("trust: {}", "compliance: {restrictions: [no-logging]}"))
	for range 2 {
		doc = authored(t, ExitOK, "index", "--include-sensitive", "guide")
		if _, calls := f.sent(); calls != 1 || len(doc.Units[0].Overridden) != 1 {
			t.Errorf("%d calls, %+v", calls, doc)
		}
	}
}

// Rule: a unit that denies index is not sent for the index and has no vector in
// it, also when it had one, and --include-sensitive does not lift that. A summary
// unit that denies index holds back the text it would go into. The commands that
// make no index send the unit.
func TestIndexObeysADeniedIndex(t *testing.T) {
	f := indexed(t)
	writeFile(t, "knowledge.yaml", projectManifest("indexing: {deny: [index]}"))
	doc := authored(t, ExitFindings, "index", "--write", "--include-sensitive", "guide")
	if texts, _ := f.sent(); doc.outcomes() != "guide:held_back:index_denied" || len(texts) != 0 || strings.Contains(readFile(t, indexFileName), `"guide"`) {
		t.Errorf("%s, sent %q, the file:\n%s", doc.outcomes(), texts, readFile(t, indexFileName))
	}

	summary := "  - id: s\n    path: docs/faq.md\n    intent: \"In short?\"\n    scope: global\n    audience: [agent]\n    indexing: {deny: [index]}\n"
	writeFile(t, "knowledge.yaml", projectManifest("hints: {summary_unit: s}")+summary)
	doc = authored(t, ExitFindings, "index", "--write")
	if texts, _ := f.sent(); doc.outcomes() != "guide:held_back:index_denied s:held_back:index_denied" || len(texts) != 0 {
		t.Errorf("%s, sent %q", doc.outcomes(), texts)
	}

	model(t)
	authorProject(t, "indexing: {deny: [index]}")
	if doc = authored(t, ExitOK, "draft"); doc.outcomes() != "guide:drafted" {
		t.Errorf("%s", doc.outcomes())
	}
}

// Rule: the summary is part of the text, without its digest line. One that is not
// as the manifest describes it is left out and named.
func TestIndexReadsTheSummary(t *testing.T) {
	f := embedder(t)
	authorProject(t)
	summary := func(hash string) {
		writeFile(t, ".kcp/summaries/guide-summary.md", "<!-- dkcp summary of sha256:"+sha256Hex(unitContent)+" -->\n\nThe release in short.\n")
		writeFile(t, "knowledge.yaml", projectManifest("hints: {summary_unit: s}")+"  - id: s\n    path: .kcp/summaries/guide-summary.md\n    intent: \"In short?\"\n    scope: global\n    audience: [agent]\n    content_hash: {algorithm: sha256, value: \""+hash+"\"}\n")
	}
	summary(strings.Repeat("0", 64))
	doc := authored(t, ExitOK, "index", "guide")
	if texts, _ := f.sent(); doc.outcomes() != "guide:embedded:content_hash_mismatch" || texts[0] != "How do I deploy?" {
		t.Errorf("%s, sent %q", doc.outcomes(), texts)
	}
	summary(sha256Hex(readFile(t, ".kcp/summaries/guide-summary.md")))
	doc = authored(t, ExitOK, "index", "guide")
	if texts, _ := f.sent(); doc.outcomes() != "guide:embedded" || texts[0] != "How do I deploy?\n\nThe release in short." {
		t.Errorf("%s, sent %q", doc.outcomes(), texts)
	}
}

// Rule: the units of an included manifest are indexed and found, because a
// question is asked of the composed manifest.
func TestIndexComposition(t *testing.T) {
	embedder(t)
	authorProject(t)
	writeFile(t, "lib/docs/guide.md", unitContent)
	writeFile(t, "lib/lib.yaml", strings.NewReplacer("id: guide", "id: lib", "cli-test", "lib", "How do I deploy?", "Which endpoints are there?").Replace(projectManifest()))
	writeFile(t, "knowledge.yaml", strings.Replace(projectManifest(), "units:\n", "composition: {includes: [{source: lib/lib.yaml}]}\nunits:\n", 1))
	if doc := authored(t, ExitOK, "index", "--write"); !strings.Contains(doc.outcomes(), "lib:embedded") || !strings.Contains(doc.outcomes(), "guide:embedded") {
		t.Errorf("%s", doc.outcomes())
	}
	if doc, _ := askHybrid(t, ExitOK, "list every api"); doc.ids() != "lib" || doc.Semantic.Without != 0 {
		t.Errorf("%+v", doc)
	}
}

// Rule: the index that something else wrote in the meantime is not replaced.
func TestIndexChangedMeanwhile(t *testing.T) {
	f := embedder(t)
	authorProject(t)
	f.vector = func(text string) []float64 {
		writeFile(t, indexFileName, indexOf("openai_compatible", "fake"))
		return subjectVector(text)
	}
	if doc := authored(t, ExitUsage, "index", "--write"); doc.Error != CodeFileChanged || readFile(t, indexFileName) != indexOf("openai_compatible", "fake") {
		t.Errorf("%+v", doc)
	}
}

// Rule: nothing is written through a link or over a file that is no index of
// this model, and nothing is sent for it either.
func TestIndexNeverReplacesAForeignFile(t *testing.T) {
	for name, tc := range map[string]struct {
		make func(t *testing.T) bool
		code string
	}{
		"another file": {func(t *testing.T) bool { writeFile(t, indexFileName, "{}"); return true }, "index_invalid"},
		"a directory":  {func(t *testing.T) bool { writeFile(t, indexFileName+"/x", ""); return true }, CodeIndexFileForeign},
		"a link": {func(t *testing.T) bool {
			writeFile(t, ".kcp/index/x", "")
			return symlink(t, "../../docs/api.md", indexFileName)
		}, CodeIndexFileForeign},
		"a linked folder": {func(t *testing.T) bool { writeFile(t, ".kcp/x", ""); return symlink(t, "../docs", ".kcp/index") }, CodeIndexFileForeign},
		"a linked .kcp":   {func(t *testing.T) bool { return symlink(t, "docs", ".kcp") }, ""},
		"another model":   {func(t *testing.T) bool { writeFile(t, indexFileName, indexOf("openai", "fake")); return true }, "index_model_differs"},
		"an oversized one": {func(t *testing.T) bool {
			writeFile(t, indexFileName, "")
			return os.Truncate(indexFileName, author.MaxIndexBytes+1) == nil
		}, "index_too_large"},
	} {
		t.Run(name, func(t *testing.T) {
			f := embedder(t)
			authorProject(t)
			if !tc.make(t) {
				t.Skip("not on this system")
			}
			code := tc.code
			if code == "" {
				code = CodeIndexFileForeign
			}
			doc := authored(t, ExitUsage, "index", "--write")
			if _, calls := f.sent(); doc.Error != code || calls != 0 || exists("docs/index") || readFile(t, "docs/api.md") != "# API\n\nCalls.\n" {
				t.Errorf("%q, %d calls", doc.Error, calls)
			}
			if name == "a linked .kcp" {
				return
			}
			if _, out, _ := run(t, "query", "--json", "--scorer", "hybrid", "deploy"); !strings.Contains(out, `"`+code+`"`) {
				t.Errorf("query: %s", out)
			}
		})
	}
}

func indexOf(provider, model string) string {
	return `{"format":"dkcp-index/1","provider":"` + provider + `","model":"` + model + `","dimensions":5,"units":[]}`
}

// Rule: what arrived before a call failed is kept, and the exit code is 2; a
// vector that cannot be used is refused; --max-calls and --dry-run hold; and
// vectors of another length than those that stay are refused.
func TestIndexFailures(t *testing.T) {
	f := embedder(t)
	authorProject(t)
	f.status = 500
	if doc := authored(t, ExitUsage, "index", "--write"); doc.Complete || !strings.HasPrefix(doc.outcomes(), "guide:failed:provider_transient") || exists(".kcp") {
		t.Errorf("%+v", doc)
	}
	if code, _, errOut := run(t, "index"); code != ExitUsage || !strings.HasSuffix(errOut, " [provider_transient]\n") {
		t.Errorf("exit %d, %s", code, errOut)
	}
	f.status = 200
	f.vector = func(string) []float64 { return []float64{0, 0} }
	if doc := authored(t, ExitFindings, "index", "--write"); doc.outcomes() != "guide:refused:vector_invalid faq:refused:vector_invalid api:refused:vector_invalid" || exists(".kcp") {
		t.Errorf("%s", doc.outcomes())
	}
	f.vector = subjectVector
	f.sent()
	if doc := authored(t, ExitOK, "index", "--dry-run"); doc.Verdict != "dry_run" || doc.Usage.Calls != 1 || doc.Usage.Bytes == 0 || doc.outcomes() != "guide:would_send faq:would_send api:would_send" {
		t.Errorf("%+v", doc)
	}
	if _, calls := f.sent(); calls != 0 {
		t.Errorf("a dry run made %d calls", calls)
	}
	run(t, "index", "--write", "guide")
	f.vector = func(string) []float64 { return []float64{1, 2} }
	if doc := authored(t, ExitUsage, "index", "--write"); doc.Error != "index_model_differs" {
		t.Errorf("%+v", doc)
	}
}

// Rule: a vector that cannot be used refuses its own unit. The others of the call
// are written, so the next run sends that unit alone.
func TestIndexKeepsTheOtherVectors(t *testing.T) {
	f := embedder(t)
	authorProject(t)
	f.vector = func(text string) []float64 {
		if text == "What is faq?" {
			return []float64{0, 0, 0, 0, 0}
		}
		return subjectVector(text)
	}
	if doc := authored(t, ExitFindings, "index", "--write"); doc.outcomes() != "guide:embedded faq:refused:vector_invalid api:embedded" || doc.Verdict != "written" || !doc.Complete {
		t.Errorf("%+v", doc)
	}
	f.sent()
	doc := authored(t, ExitFindings, "index", "--write")
	if texts, _ := f.sent(); doc.outcomes() != "guide:current faq:refused:vector_invalid api:current" || !slices.Equal(texts, []string{"What is faq?"}) {
		t.Errorf("%s, sent %q", doc.outcomes(), texts)
	}
}

// Rule: --scorer hybrid sends the question and nothing else, says so before, and
// finds a unit that no word matched. The second time the cache answers and
// nothing is said.
func TestQueryHybrid(t *testing.T) {
	f := indexed(t)
	question := "when may we ship our work"
	doc, errOut := askHybrid(t, ExitOK, question)
	texts, calls := f.sent()
	if !slices.Equal(texts, []string{question}) || calls != 1 || !strings.HasPrefix(errOut, "dkcp query: sending the question to openai_compatible at http://127.0.0.1:") || !strings.HasSuffix(errOut, ", model fake\n") {
		t.Errorf("sent %q, stderr %q", texts, errOut)
	}
	if doc.ids() != "guide" || doc.Results[0].Ranks.Lexical != nil || *doc.Results[0].Ranks.Semantic != 1 || doc.Semantic.Without != 0 || doc.Hybrid.Calls != 1 || doc.Hybrid.Index != indexFileName || len(doc.Warnings) != 0 {
		t.Errorf("%+v", doc)
	}
	doc, errOut = askHybrid(t, ExitOK, question)
	if _, calls := f.sent(); calls != 0 || errOut != "" || doc.Hybrid.CacheHits != 1 || doc.Hybrid.Calls != 0 {
		t.Errorf("%d calls, %q", calls, errOut)
	}
	// The cache holds no question.
	filepath.WalkDir(os.Getenv("HOME"), func(p string, d os.DirEntry, _ error) error {
		if !d.IsDir() && strings.Contains(readFile(t, p), "ship our work") {
			t.Errorf("the question is in %s", p)
		}
		return nil
	})
	askHybrid(t, ExitOK, "--no-cache", question)
	if _, calls := f.sent(); calls != 1 {
		t.Errorf("--no-cache: %d calls", calls)
	}
	// Other scorers send nothing, and a question about nothing finds nothing.
	run(t, "query", question)
	if _, calls := f.sent(); calls != 0 {
		t.Errorf("the default scorer made %d calls", calls)
	}
	if doc, _ := askHybrid(t, ExitFindings, "banana bread"); len(doc.Results) != 0 {
		t.Errorf("%+v", doc.Results)
	}
	_, out, _ := run(t, "query", "--scorer", "hybrid", question)
	golden(t, "index/query.txt", out)
}

// Rule: a request that is refused, a missing index and an index of another model
// send no question.
func TestQueryHybridRefusals(t *testing.T) {
	f := embedder(t)
	authorProject(t)
	refused := func(code string, args ...string) {
		t.Helper()
		exit, out, errOut := run(t, args...)
		if exit != ExitUsage || out != "" || !strings.HasSuffix(errOut, " ["+code+"]\n") {
			t.Errorf("%v: exit %d, %q, %q", args, exit, out, errOut)
		}
		if _, calls := f.sent(); calls != 0 {
			t.Errorf("%v: %d calls", args, calls)
		}
	}
	refused(CodeIndexMissing, "query", "--scorer", "hybrid", "deploy")
	run(t, "index", "--write")
	f.sent()
	refused(CodeIndexMissing, "query", "--scorer", "hybrid", "--model", "other", "deploy")
	refused(CodeUsage, "query", "--scorer", "hybrid", "--term", "deploy")
	refused(CodeUsage, "query", "--scorer", "hybrid")
	refused("semantic_scope_unsupported", "query", "--scorer", "hybrid", "--federation-scope", "declared", "deploy")
	refused("sensitivity_max_unknown", "query", "--scorer", "hybrid", "--sensitivity-max", "secret", "deploy")
	refused(CodeUsage, "query", "--provider", "openai", "deploy")
	refused(CodeUsage, "query", "--scorer", "guarded", "--no-cache", "deploy")
	refused(CodeUsage, "eval", "--max-calls", "3")
	refused("not_configured", "query", "--scorer", "hybrid", "--provider", "anthropic", "--model", "m", "deploy")
	t.Setenv(envEmbedProvider, "")
	refused("not_configured", "query", "--scorer", "hybrid", "deploy")
	// The set for texts does not count.
	t.Setenv(envProvider, "openai_compatible")
	t.Setenv(envModel, "fake")
	refused("not_configured", "query", "--scorer", "hybrid", "deploy")
}

// Rule: when the call fails there is no answer, and none by another scorer.
func TestQueryHybridFailedCall(t *testing.T) {
	f := indexed(t)
	f.status = 500
	if code, out, errOut := run(t, "query", "--scorer", "hybrid", "deploy"); code != ExitUsage || out != "" || !strings.HasSuffix(errOut, "[provider_transient]\n") {
		t.Errorf("exit %d, %q, %q", code, out, errOut)
	}
	f.status = 200
	f.vector = func(string) []float64 { return []float64{1} }
	if code, out, errOut := run(t, "query", "--scorer", "hybrid", "deploy"); code != ExitUsage || out != "" || !strings.HasSuffix(errOut, "[index_model_differs]\n") {
		t.Errorf("exit %d, %q, %q", code, out, errOut)
	}
}

// Rule: a vector of an earlier text and one of an unknown unit are not used and
// are reported, and the units without a vector are counted. When none is left,
// the question is not sent and the words alone answer.
func TestQueryHybridStaleVectors(t *testing.T) {
	f := indexed(t)
	manifest := readFile(t, "knowledge.yaml")
	writeFile(t, "knowledge.yaml", strings.NewReplacer("What is api?", "Which calls are there?", "id: faq", "id: faq2").Replace(manifest))
	doc, _ := askHybrid(t, ExitOK, "deploy")
	if doc.codes() != "index_unit_unknown index_vector_stale" || doc.Semantic.Without != 2 || !strings.Contains(doc.Warnings[0].Message, "'faq'") {
		t.Errorf("%+v", doc)
	}
	f.sent()
	writeFile(t, "knowledge.yaml", strings.Replace(projectManifest(), "How do I deploy?", "How do we deploy?", 1))
	doc, errOut := askHybrid(t, ExitOK, "to deploy")
	if _, calls := f.sent(); calls != 0 || errOut != "" || doc.ids() != "guide" || doc.Semantic.Without != 1 {
		t.Errorf("%d calls, %q, %+v", calls, errOut, doc)
	}
}

// Rule: a denial that the manifest got after the index was made holds at once: the
// vector is not used. Of a unit that is only confidential now it is, because
// --include-sensitive may have put it there.
func TestQueryHybridDeniedVectors(t *testing.T) {
	for field, want := range map[string]string{
		"indexing: {deny: [index]}":             "index_vector_denied",
		"indexing: read-only":                   "index_vector_denied",
		"indexing: {deny: [cache-permanently]}": "index_vector_denied",
		"sensitivity: confidential":             "",
	} {
		t.Run(field, func(t *testing.T) {
			indexed(t)
			writeFile(t, "knowledge.yaml", strings.Replace(readFile(t, "knowledge.yaml"), "id: faq", field+"\n    id: faq", 1))
			doc, _ := askHybrid(t, ExitOK, "deploy")
			if doc.codes() != want || want != "" && (doc.Semantic.Without != 1 || !strings.Contains(doc.Warnings[0].Message, "'faq'")) {
				t.Errorf("%+v", doc)
			}
		})
	}
}

// Rule: a filter and not_for_strict leave a unit out under the hybrid scorer with
// the code they have without it.
func TestQueryHybridKeepsTheFilters(t *testing.T) {
	indexed(t, "sensitivity: internal", "not_for: [ship cargo]", "not_for_strict: true")
	for _, tc := range []struct {
		code string
		args []string
	}{
		{"not_for_strict", []string{"how do I ship"}},
		{"sensitivity", []string{"--sensitivity-max", "public", "how do I release"}},
		{"audience", []string{"--audience", "human", "how do I release"}},
	} {
		doc, _ := askHybrid(t, ExitFindings, tc.args...)
		found := false
		for _, e := range doc.Excluded {
			found = found || e.UnitID == "guide" && e.Code == tc.code
		}
		if !found {
			t.Errorf("%v: %+v", tc.args, doc.Excluded)
		}
	}
}

// Rule: eval sends the questions in one call and nothing the second time. A
// question whose case names a held-back unit is not sent, and is measured by words.
func TestEvalHybrid(t *testing.T) {
	f := embedder(t)
	authorProject(t, "sensitivity: confidential")
	run(t, "index", "--write")
	f.sent()
	writeFile(t, ".kcp/eval.yaml", `cases:
  - {id: secret, question: "how do I deploy", expect: [guide]}
  - {id: api, question: "list the endpoints", expect: [api]}
  - {id: api-again, question: "list the endpoints", expect: [api]}
  - {id: soup, question: "tomato soup", not_expect: [api]}
  - {id: salt, question: "salted fish", not_expect: [guide]}
`)
	for run1 := range 2 {
		code, out, errOut := run(t, "eval", "--json", "--scorer", "hybrid")
		var doc struct {
			Scoring string
			Hits    int `json:"hits_at_1"`
			Hybrid  *hybridUse
			hybridOutput
		}
		if err := json.Unmarshal([]byte(out), &doc); err != nil || code != ExitOK || doc.Scoring != "hybrid" || doc.Hits != 3 || doc.Semantic.Without != 1 || doc.codes() != "question_held_back" {
			t.Fatalf("exit %d, %v\n%s%s", code, err, out, errOut)
		}
		texts, calls := f.sent()
		if run1 == 0 && (!slices.Equal(texts, []string{"list the endpoints", "tomato soup"}) || calls != 1 || !strings.Contains(errOut, "sending 2 questions to ")) || run1 == 1 && (calls != 0 || errOut != "") {
			t.Errorf("run %d: %d calls with %q, stderr %q", run1, calls, texts, errOut)
		}
	}
	_, out, _ := run(t, "eval", "--scorer", "hybrid")
	golden(t, "index/eval.txt", out)
	f.status = 500
	if code, out, errOut := run(t, "eval", "--scorer", "hybrid", "--no-cache"); code != ExitUsage || out != "" || !strings.HasSuffix(errOut, "[provider_transient]\n") {
		t.Errorf("exit %d, %q, %q", code, out, errOut)
	}
	// A file of cases with an error sends nothing.
	f.sent()
	writeFile(t, ".kcp/eval.yaml", "cases:\n  - {id: a, question: \"deploy\", expect: [nope]}\n")
	if code, _, errOut := run(t, "eval", "--scorer", "hybrid", "--no-cache"); code != ExitUsage || !strings.HasSuffix(errOut, "[eval_file_invalid]\n") {
		t.Errorf("exit %d, %q", code, errOut)
	}
	if _, calls := f.sent(); calls != 0 {
		t.Errorf("%d calls", calls)
	}
}

// Rule: a question is held back when any case that asks the same names a
// held-back unit, as for "dkcp tune".
func TestEvalHybridHoldsBackARepeatedQuestion(t *testing.T) {
	f := embedder(t)
	authorProject(t, "sensitivity: confidential")
	run(t, "index", "--write")
	f.sent()
	writeFile(t, ".kcp/eval.yaml", `cases:
  - {id: repeated, question: "when is the merger with acme", not_expect: [api]}
  - {id: secret, question: "When is the merger with Acme?", expect: [guide]}
  - {id: api, question: "list the endpoints", expect: [api]}
`)
	_, out, errOut := run(t, "eval", "--scorer", "hybrid")
	if texts, _ := f.sent(); !slices.Equal(texts, []string{"list the endpoints"}) || !strings.Contains(out, "'repeated', 'secret'") {
		t.Errorf("sent %q\n%s%s", texts, out, errOut)
	}
}
