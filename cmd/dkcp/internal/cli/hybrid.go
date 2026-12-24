package cli

import (
	"flag"
	"fmt"
	"slices"
	"strings"

	"github.com/descoped/dkcp/author"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/eval"
	"github.com/descoped/dkcp/query"
)

// The scorer hybrid of query and eval. The engine merges two rankings and calls
// no model; this file gives it the second one: the similarity of the question to
// the vectors that "dkcp index" wrote.

// measuredHelp is what was measured of the scorer. It is a constant of its own, so
// that query and eval say the same.
const measuredHelp = `Benchmark results of "dkcp eval" (one measurement, all constants fixed before):

  at 1, at 3: hit rate at 1 and at 3
  MRR:        mean reciprocal rank

  this repository, 10 units, 25 queries         at 1    at 3    MRR
    baseline                                    0.440   0.720   0.583
    guarded                                     0.560   0.720   0.655
    hybrid, openai text-embedding-3-small       0.640   0.720   0.703
    hybrid, gemini gemini-embedding-001         0.560   0.720   0.655

  the KCP specification, 53 units, 30 queries
    baseline                                    0.300   0.500   0.396
    guarded                                     0.300   0.533   0.441
    hybrid, openai text-embedding-3-small       0.533   0.900   0.694
    hybrid, gemini gemini-embedding-001         0.467   0.667   0.590

hybrid improved the results on the larger manifest, where the vocabulary of the
queries differs from the manifest. On the small manifest, the OpenAI model
improved the rank of three queries. The Gemini model changed no rank, because
almost no unit reached the similarity cut-off. The sample is small: two manifests
and 55 queries. The queries for the specification were written for this
measurement. Compare "dkcp eval" and "dkcp eval --scorer hybrid" on your own test
cases, and use hybrid only if it improves the result of more than one or two test
cases.
`

const hybridHelp = `
The scorer hybrid is experimental and never the default. It merges two rankings
with reciprocal rank fusion: the ranking of guarded, and a ranking by the
similarity of the query to the embeddings of "dkcp index --write". The score of a
unit is the sum of 1/(60+rank) over the rankings that contain it, in billionths.
It is not comparable with the scores of other scorers. The similarity ranking has
at most ten units. Its cut-off is the mean similarity between two units of the
index. It can return units that match no keyword. All filters, not_for, the limit
and the token budget apply as with guarded. A unit whose not_for matches the query
is not in the similarity ranking.

` + measuredHelp + `
The query is sent to the provider, which is printed to standard error before the
call. No part of the manifest is sent. The provider configuration is that of "dkcp
index", and the index must be from the same provider and model. The index file
does not determine the provider. Without an index, the command fails
(index_missing); it does not fall back to another scorer. A unit without an
embedding of its current text is ranked by keyword search only, and the output
reports the number of these units. The command reads the summary files to compare
the texts with the index. The embedding of a query is cached under a digest of the
query. It can reveal much of the query text; --no-cache disables the cache.
Not supported with this scorer: --term and --federation-scope declared.
` + embedProviderHelp + "\n"

// hybridFlags are the flags of query and eval that are for the scorer hybrid
// only.
var hybridFlags = []string{"provider", "model", "base-url", "key-env", "max-calls", "cache", "no-cache"}

// addHybridFlags declares them and returns the function that reads them. It
// gives nil for another scorer, which needs no provider and no key.
func addHybridFlags(fs *flag.FlagSet) func(scorer string) (*authorSettings, *refusal) {
	settings := authorFlags(fs, author.OpQuestion)
	return func(scorer string) (*authorSettings, *refusal) {
		if scorer != query.ScorerHybrid {
			set := setFlags(fs)
			for _, name := range hybridFlags {
				if set[name] {
					return nil, refuse(ExitUsage, CodeUsage, "--%s requires --scorer %s", name, query.ScorerHybrid)
				}
			}
			return nil, nil
		}
		s, refused := settings(false)
		return &s, refused
	}
}

// noSemantic is the semantic input that finds nothing. It stands in for the
// real one while a request is judged, so that one that is refused has sent
// nothing, and for a question that is not sent.
func noSemantic() *query.Semantic { return &query.Semantic{MinSimilarity: new(1.0)} }

// hybridUse says in the JSON of query and eval what the semantic ranking came
// from.
type hybridUse struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	BaseURL  string `json:"base_url,omitempty"`
	Index    string `json:"index"`
	// Calls and CacheHits are of this run.
	Calls     int `json:"calls"`
	CacheHits int `json:"cache_hits"`
}

// hybridSearch gives questions their similarities to the units of a manifest.
type hybridSearch struct {
	app      *App
	command  string
	settings authorSettings
	file     *vectorFile
	// usable are the vectors of the units as they are now, and min the cut-off.
	usable   author.Index
	min      float64
	warnings []diag.Diagnostic
	client   *author.Client
}

func (h *hybridSearch) close() { h.client.Close() }

// openHybrid reads the index beside the manifest. The provider and the model are
// the configured ones: a file that came with a project does not choose where a
// question is sent. The caller closes it.
func openHybrid(app *App, command, manifestPath, rootDir string, q queriedManifest, s authorSettings) (search *hybridSearch, refused *refusal) {
	root, name, refused := openManifestRoot(manifestPath, "")
	if refused != nil {
		return nil, refused
	}
	defer root.Close()
	h := &hybridSearch{app: app, command: command, settings: s, min: 1}
	if h.client, refused = openAuthor(s); refused != nil {
		return nil, refused
	}
	defer func() {
		if search == nil {
			h.close()
		}
	}()
	if h.file, refused = openVectors(root, name, manifestPath, s.config.Provider, s.model()); refused != nil {
		return nil, refused
	}
	if h.file.old == nil {
		return nil, refuse(ExitUsage, CodeIndexMissing, "the index %s for %s, model %s, does not exist; create it with \"dkcp index --write\"", h.file.shown, s.config.Provider, s.model())
	}
	ctx, cancel := interruptContext()
	defer cancel()
	if h.file.texts, refused = unitTexts(ctx, manifestPath, rootDir, q.m, q.resolved); refused != nil {
		return nil, refused
	}

	// A denial that the manifest got after the index was made holds from now on,
	// and not from the next "dkcp index". Another reason to hold a unit back is
	// one that --include-sensitive may have lifted, so its vector stays.
	digests, denied := map[string]string{}, map[string]bool{}
	for i, u := range q.m.Units.Value() {
		if _, seen := digests[u.ID.Value()]; !seen {
			digests[u.ID.Value()] = author.TextDigest(h.file.texts[i].text)
			denied[u.ID.Value()] = !author.MayIndex(h.file.texts[i].policies, true).Send
		}
	}
	h.usable = *h.file.old
	h.usable.Entries = nil
	var unknown, stale, refusedUnits []string
	for _, e := range h.file.old.Entries {
		switch digest, known := digests[e.ID]; {
		case !known:
			unknown = append(unknown, e.ID)
		case denied[e.ID]:
			refusedUnits = append(refusedUnits, e.ID)
		case digest != e.TextSHA256:
			stale = append(stale, e.ID)
		default:
			h.usable.Entries = append(h.usable.Entries, e)
		}
	}
	if min, ok := h.usable.Baseline(); ok {
		h.min = min
	}
	h.warn(diag.IndexUnitUnknown, unknown, "%s has %s of units that are not in the manifest: %s; \"dkcp index --write\" removes them", "embedding")
	h.warn(diag.IndexVectorStale, stale, "%s has %s of an outdated unit text, not used: %s; run \"dkcp index --write\"", "embedding")
	h.warn(diag.IndexVectorDenied, refusedUnits, "%s has %s of units that the manifest now excludes from an index, not used: %s; \"dkcp index --write\" removes them", "embedding")
	return h, nil
}

// warn adds one warning about some units or cases. The first ones are named.
func (h *hybridSearch) warn(code diag.Code, ids []string, format, what string) {
	if len(ids) == 0 {
		return
	}
	const most = 5
	names := make([]string, 0, most+1)
	for _, id := range ids[:min(len(ids), most)] {
		names = append(names, "'"+diag.Clip(id, diag.MaxValueLength)+"'")
	}
	if more := len(ids) - most; more > 0 {
		names = append(names, fmt.Sprintf("and %d more", more))
	}
	h.warnings = append(h.warnings, diag.Diagnostic{Code: code, Severity: diag.SeverityWarning,
		Message: fmt.Sprintf(format, h.file.shown, plural(len(ids), what), strings.Join(names, ", "))})
}

// ask returns the semantic input for each question. Without a usable vector
// there is nothing to compare a question with, and none is sent.
func (h *hybridSearch) ask(questions []string) ([]*query.Semantic, *refusal) {
	out := make([]*query.Semantic, len(questions))
	if len(h.usable.Entries) == 0 || len(questions) == 0 {
		for i := range out {
			out[i] = noSemantic()
		}
		return out, nil
	}
	ctx, cancel := interruptContext()
	defer cancel()
	vectors, err := h.client.EmbedQuestions(ctx, questions, func(sent int) {
		what := "the query"
		if h.command == "eval" {
			what = "1 query"
			if sent != 1 {
				what = fmt.Sprintf("%d queries", sent)
			}
		}
		h.app.errf("dkcp %s: sending %s to %s, model %s\n", h.command, what, providerName(h.settings.config), h.settings.model())
	})
	if err != nil {
		refused := embedRefusal(err)
		refused.message += "; the query has no embedding, and there is no fallback to another scorer"
		return nil, refused
	}
	for i := range vectors {
		similarities, err := h.usable.Similarities(vectors[i].Vector)
		if err != nil {
			return nil, h.file.refuse(err)
		}
		out[i] = &query.Semantic{MinSimilarity: &h.min, Similarities: similarities}
	}
	return out, nil
}

func (h *hybridSearch) use() *hybridUse {
	usage := h.client.Usage()
	return &hybridUse{Provider: h.settings.config.Provider, Model: h.settings.model(), BaseURL: h.settings.config.BaseURL,
		Index: h.file.shown, Calls: usage.Calls, CacheHits: usage.CacheHits}
}

// askSuite returns the semantic input for the questions of a file of cases, by
// the question. heldQuestions says which go to the provider, as for "dkcp tune".
func (h *hybridSearch) askSuite(q queriedManifest, suite *eval.Suite) (map[string]*query.Semantic, *refusal) {
	units := q.m.Units.Value()
	maySend := func(i int) bool { return author.MaySend(author.PolicyOf(q.m, &units[i]), false).Send }
	in := map[string]*query.Semantic{}
	var held, questions []string
	keys := heldQuestions(q.m, suite, maySend)
	for i := range suite.Cases {
		if c := &suite.Cases[i]; keys[eval.QuestionKey(c.Question)] {
			held = append(held, c.ID)
			in[c.Question] = noSemantic()
		}
	}
	for i := range suite.Cases {
		text := suite.Cases[i].Question
		if in[text] == nil && !slices.Contains(questions, text) {
			questions = append(questions, text)
		}
	}
	h.warn(diag.QuestionHeldBack, held, "the queries of %[2]s were not sent, because a test case with the query references an excluded unit; ranked by keyword search only: %[3]s", "test case")
	semantic, refused := h.ask(questions)
	if refused != nil {
		return nil, refused
	}
	for i, question := range questions {
		in[question] = semantic[i]
	}
	return in, nil
}

// withoutVector says for a person how many units were ranked by words alone.
func withoutVector(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("%s without an embedding, ranked by keyword search only", plural(n, "unit"))
}
