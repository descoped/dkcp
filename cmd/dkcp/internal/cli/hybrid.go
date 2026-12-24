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
const measuredHelp = `What was measured with "dkcp eval", once, with all constants fixed before:

  At 1, at 3: the part of the questions whose unit came first, or in the first
  three. MRR: mean reciprocal rank.

  this repository, 10 units, 25 questions       at 1    at 3    MRR
    baseline                                    0.440   0.720   0.583
    guarded                                     0.560   0.720   0.655
    hybrid, openai text-embedding-3-small       0.640   0.720   0.703
    hybrid, gemini gemini-embedding-001         0.560   0.720   0.655

  the KCP specification, 53 units, 30 questions
    baseline                                    0.300   0.500   0.396
    guarded                                     0.300   0.533   0.441
    hybrid, openai text-embedding-3-small       0.533   0.900   0.694
    hybrid, gemini gemini-embedding-001         0.467   0.667   0.590

It helped most on the larger manifest, where the questions use other words than
the units. On the small one the first model moved three questions up, and the
second changed no rank: its cut-off left almost no similar unit. These are two
manifests and 55 questions, and those about the specification were written for
this measurement. So do not take the scorer for better in general: measure it on
your own questions, "dkcp eval" and then "dkcp eval --scorer hybrid", and use it
only when it wins there by more than one or two questions.
`

const hybridHelp = `
The scorer hybrid is an experiment and never a default. It merges two rankings:
the one of guarded, and one by the similarity of the question to the vectors that
"dkcp index --write" made. A unit gets 1/(60+place) from each ranking it has a
place in, and the score is the sum in billionths, so it cannot be compared with
the score of another scorer. The second ranking has at most ten units, and none
that is less similar to the question than two units of the index are to each other
on average. Similarity can bring in a unit that no word matched. It lifts
nothing else: every filter, not_for, the limit and the budget hold as for guarded.
A unit whose not_for matches the question gets no place by similarity.

` + measuredHelp + `
The question is sent to the provider, which standard error says before the call;
no part of the manifest is. The provider and the model are configured as for
"dkcp index", and an index of another one is not used. The file only holds
vectors: it never decides where a question goes. Without an index there is no
answer (index_missing), and never one by another scorer. A unit without a vector
of its text as it is now is ranked by keyword search; the output says how many.
To compare the texts, the files of summaries are read. The vector of a question
is kept in the cache, with a digest in place of the question. Much of a question
can be recovered from its vector, so use --no-cache to keep no trace of it.
--term and --federation-scope declared do not go with this scorer.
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
					return nil, refuse(ExitUsage, CodeUsage, "--%s is for --scorer %s", name, query.ScorerHybrid)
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
		return nil, refuse(ExitUsage, CodeIndexMissing, "there is no index %s for %s, model %s; make it with \"dkcp index --write\"", h.file.shown, s.config.Provider, s.model())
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
	h.warn(diag.IndexUnitUnknown, unknown, "%s has %s of units that the manifest does not have: %s; \"dkcp index --write\" removes them", "vector")
	h.warn(diag.IndexVectorStale, stale, "%s has %s of an earlier text of the unit, not used: %s; run \"dkcp index --write\"", "vector")
	h.warn(diag.IndexVectorDenied, refusedUnits, "%s has %s of units that the manifest now keeps out of an index, not used: %s; \"dkcp index --write\" removes them", "vector")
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
		what := "the question"
		if h.command == "eval" {
			what = plural(sent, "question")
		}
		h.app.errf("dkcp %s: sending %s to %s, model %s\n", h.command, what, providerName(h.settings.config), h.settings.model())
	})
	if err != nil {
		refused := embedRefusal(err)
		refused.message += "; there is no answer without the vector of a question"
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
	h.warn(diag.QuestionHeldBack, held, "%[2]s not sent, because a unit that a case with the question names is held back, and answered by keyword search: %[3]s", "question")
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
	return fmt.Sprintf("%s without a vector, ranked by words alone", plural(n, "unit"))
}
