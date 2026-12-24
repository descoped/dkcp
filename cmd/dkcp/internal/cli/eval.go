package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"path/filepath"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/eval"
	"github.com/descoped/dkcp/internal/rootfs"
	"github.com/descoped/dkcp/query"
)

func evalCommand() *Command { return newEvalCommand(time.Now) }

// evalGenerateWord after "dkcp eval" makes it the command that writes cases.
const evalGenerateWord = "generate"

const evalHelp = `"dkcp eval generate", with generate as the first argument, lets a model write
cases; "dkcp eval generate -h" has its help. A manifest that is called generate
is given as ./generate. The rest of this text is about measuring.

The command asks a list of questions of a manifest and reports how often the
right unit comes first. It is deterministic: it uses no model and no network,
and it reads the manifest, the manifests it includes and the file of cases. Only
--scorer hybrid sends the questions to an embedding model, see below.

The file of cases is .kcp/eval.yaml in the directory of the manifest, or the
one --eval names:

  cases:
    - id: rollback                     # required, unique in the file
      question: "How do I roll back?"  # required
      expect: [deploy-runbook]         # units that should answer it
      not_expect: [ftp-deploy]         # units that must not be a result
      x-dkcp-review: draft             # written by a model, not confirmed

A case has expect, not_expect or both. An unknown field, an id that two cases
have and a unit that the manifest does not have are errors, and nothing is
measured. A case that a model wrote is marked x-dkcp-review: draft until a
person has confirmed it and deletes the line. It counts in every number, and
the output says how many there are.

Each question is answered as "dkcp query <question>" answers it, with the same
flags and the same defaults: the scorer guarded, and five results. The scope is
the manifest and its includes; the manifests of its manifests block are not
asked. The warnings of a single answer are not printed; ask "dkcp query".

The place of a unit is its position in the results, after the filters, the
budget and the limit. Equal scores do not share a place: the order that "dkcp
query" prints counts. A summary unit in place of a unit that does not fit the
budget gives that unit its place. The numbers are about the cases with expect,
and the rank of such a case is the best place of any of its expected units:

  hit rate at 1          the part of the cases with rank 1
  hit rate at 3          the part of the cases with rank 1, 2 or 3
  mean reciprocal rank   the mean of 1/rank. A case none of whose units is
                         among the results counts as 0
  misroute               a case whose rank is not 1. It is listed with what came
                         first and where its units came, or the code of the step
                         that left them out ("dkcp explain <code>")

A case with only not_expect counts in none of them. An unwanted unit, one of
not_expect that is among the results at any place, is counted and listed.

Without a threshold the command only measures. --min-hit-at-1, --min-hit-at-3
and --max-unwanted make it fail; a number equal to its threshold passes. A hit
rate without a case that has expect does not exist, so a threshold for it is
then refused (threshold_not_measured).

With --json the output is one JSON document:

  {"file", "eval_file", "scoring", "verdict": "measured" or "threshold_missed",
   "cases", "ranked_cases", "draft_cases", "hits_at_1", "hits_at_3",
   "hit_rate_at_1", "hit_rate_at_3", "mean_reciprocal_rank", "misroutes",
   "unwanted",
   "thresholds": [{"name", "threshold", "value", "passed"}],
   "results": [{"id", "question", "draft", "rank",
                "first": {"unit_id", "place", "score"},
                "expected": [{"unit_id", "place", "score", "code"}],
                "unwanted": [{"unit_id", "place", "score"}]}],
   "warnings": [...]}

"results" has every case. A rate is null when no case has expect, "rank" is
null when no expected unit is among the results, and "first" is null when there
was no result. With --scorer hybrid the document has "semantic" and "hybrid" too,
as that of "dkcp query".
` + hybridHelp + `The questions go in as few calls as they fit in. A question is not sent
when a case that asks it names a unit that may not be sent, by the rules of "dkcp
draft"; it is answered by its words alone (question_held_back). "units_without_similarity" counts the
units without a vector and not such questions. When a call fails, nothing is
measured.

`

// The verdicts of eval. A threshold that is missed has a code.
const verdictMeasured = "measured"

// newEvalCommand returns the eval command with its clock, which is read once.
func newEvalCommand(now func() time.Time) *Command {
	return &Command{
		Name:    "eval",
		Summary: "Measure how well a manifest leads questions to the right units.",
		Usage:   "[--eval <file>] [--min-hit-at-1 <rate>] [--min-hit-at-3 <rate>] [--max-unwanted <n>] [flags] [knowledge.yaml]",
		Run: func(app *App, fs *flag.FlagSet, args []string) int {
			if len(args) > 0 && args[0] == evalGenerateWord {
				generate := newEvalGenerateCommand(now)
				return generate.Run(app, app.flagSet(generate), args[1:])
			}
			return runEval(app, fs, args, now)
		},
	}
}

// evalJSON is the --json output of eval. The names and the order of its members
// are part of the command's contract.
type evalJSON struct {
	File     string `json:"file"`
	EvalFile string `json:"eval_file"`
	Scoring  string `json:"scoring"`
	// Semantic and Hybrid are there with --scorer hybrid only.
	Semantic *query.SemanticUse `json:"semantic,omitempty"`
	Hybrid   *hybridUse         `json:"hybrid,omitempty"`
	// Verdict is "measured" (exit code 0) or "threshold_missed" (exit code 1).
	Verdict     string `json:"verdict"`
	Cases       int    `json:"cases"`
	RankedCases int    `json:"ranked_cases"`
	DraftCases  int    `json:"draft_cases"`
	HitsAt1     int    `json:"hits_at_1"`
	HitsAt3     int    `json:"hits_at_3"`
	// The rates are null when no case is ranked.
	HitRateAt1         *float64          `json:"hit_rate_at_1"`
	HitRateAt3         *float64          `json:"hit_rate_at_3"`
	MeanReciprocalRank *float64          `json:"mean_reciprocal_rank"`
	Misroutes          int               `json:"misroutes"`
	Unwanted           int               `json:"unwanted"`
	Thresholds         []evalThreshold   `json:"thresholds"`
	Results            []evalCase        `json:"results"`
	Warnings           []diag.Diagnostic `json:"warnings"`
}

// evalThreshold is a threshold that was given, and what became of it.
type evalThreshold struct {
	// Name is the member of evalJSON that the threshold is about.
	Name      string  `json:"name"`
	Threshold float64 `json:"threshold"`
	Value     float64 `json:"value"`
	Passed    bool    `json:"passed"`
}

// evalCase is what became of one case.
type evalCase struct {
	ID       string       `json:"id"`
	Question string       `json:"question"`
	Draft    bool         `json:"draft"`
	Rank     *int         `json:"rank"`
	First    *evalPlace   `json:"first"`
	Expected []evalPlaced `json:"expected"`
	Unwanted []evalPlace  `json:"unwanted"`
}

// evalPlace is a unit among the results.
type evalPlace struct {
	UnitID string `json:"unit_id"`
	Place  int    `json:"place"`
	Score  int    `json:"score"`
}

// evalPlaced is an expected unit: its place and score, or the code of the step
// that left it out.
type evalPlaced struct {
	UnitID string `json:"unit_id"`
	Place  *int   `json:"place"`
	Score  *int   `json:"score"`
	Code   string `json:"code,omitempty"`
}

func runEval(app *App, flags *flag.FlagSet, args []string, clock func() time.Time) int {
	evalFlag := flags.String("eval", "", "the `file` with the cases (default: "+eval.DefaultFile+" in the directory of the manifest)")
	minAt1 := flags.Float64("min-hit-at-1", 0, "the lowest hit rate at 1 that passes, a `rate` from 0 to 1 (default: no threshold)")
	minAt3 := flags.Float64("min-hit-at-3", 0, "the lowest hit rate at 3 that passes, a `rate` from 0 to 1 (default: no threshold)")
	maxUnwanted := flags.Int("max-unwanted", 0, "the most cases with an unwanted unit that pass, a `number` (default: no threshold)")
	rf := addRequestFlags(flags)
	hybridSettings := addHybridFlags(flags)
	asJSON := flags.Bool("json", false, "print one JSON document")
	withHelp(flags, evalHelp+exitCodesHelp(
		"the questions were asked, and no threshold was missed",
		"a threshold was missed"))
	positional, exit, stop := app.parseInterleaved(flags, args)
	if stop {
		return exit
	}
	// file is the one that the diagnostics are about.
	fail := func(r *refusal, file string, ds []diag.Diagnostic) int {
		if *asJSON {
			return app.failWith("eval", true, file, r, ds)
		}
		writeSourced(app.err(), file, ds)
		return app.fail("eval", false, r)
	}
	path, r := manifestArgument(positional)
	if r != nil {
		return fail(r, "", nil)
	}
	set := setFlags(flags)
	req, r := rf.request(flags, clock, "eval")
	if r != nil {
		return fail(r, "", nil)
	}
	// Written so that NaN, which the flag package reads, is refused.
	if !(*minAt1 >= 0 && *minAt1 <= 1 && *minAt3 >= 0 && *minAt3 <= 1) {
		return fail(refuse(ExitUsage, CodeUsage, "--min-hit-at-1 and --min-hit-at-3 are rates from 0 to 1, such as 0.8"), "", nil)
	}
	if *maxUnwanted < 0 {
		return fail(refuse(ExitUsage, CodeUsage, "--max-unwanted is negative"), "", nil)
	}

	settings, r := hybridSettings(req.Scorer)
	if r != nil {
		return fail(r, "", nil)
	}

	q, r, errs := readQueried(path, *rf.rootDir, req.Now)
	if r != nil {
		return fail(r, path, errs)
	}
	evalFile := *evalFlag
	var data []byte
	if evalFile == "" {
		evalFile = filepath.ToSlash(filepath.Join(filepath.Dir(path), eval.DefaultFile))
		data, r = readBesideManifest(path, eval.DefaultFile, evalFile)
	} else {
		data, r = readEvalFile(evalFile)
	}
	if r != nil {
		return fail(r, evalFile, nil)
	}
	suite, ds := eval.Parse(data)
	if suite == nil {
		return fail(evalFileInvalid(evalFile, ds), evalFile, ds)
	}

	ask := askedAs(req)
	if settings != nil {
		// The first run finds what is wrong with the cases and the request, and
		// the questions are sent after it.
		ask = askedWith(req, nil)
	}
	// An interrupt ends the process while the questions are asked.
	ctx := context.Background()
	report, err := eval.Run(ctx, q.m, suite, ask)
	var search *hybridSearch
	if err == nil && settings != nil {
		if search, r = openHybrid(app, "eval", path, *rf.rootDir, q, *settings); r != nil {
			return fail(r, "", nil)
		}
		defer search.close()
		semantic, r := search.askSuite(q, suite)
		if r != nil {
			return fail(r, "", nil)
		}
		report, err = eval.Run(ctx, q.m, suite, askedWith(req, semantic))
	}
	var invalid *eval.InvalidError
	var refused *query.Error
	switch {
	case errors.As(err, &invalid):
		return fail(evalFileInvalid(evalFile, invalid.Diagnostics), evalFile, invalid.Diagnostics)
	case errors.As(err, &refused):
		return fail(refuse(ExitUsage, refused.Code, "%s", refused.Message), "", nil)
	case err != nil:
		return fail(refuse(ExitUsage, CodeUsage, "%v", err), "", nil)
	}

	doc := evalDocument(path, evalFile, report)
	if search != nil {
		doc.Hybrid = search.use()
		doc.Semantic = &query.SemanticUse{MinSimilarity: search.min, WithoutSimilarity: query.NewIndex(q.m).Len() - len(search.usable.Entries)}
		doc.Warnings = append(doc.Warnings, search.warnings...)
	}
	if q.resolved != nil {
		doc.Warnings = append(doc.Warnings, q.resolved.Warnings()...)
	}
	// Both sides are the float64 nearest to the exact number, so 4 of 5 is not
	// below 0.8.
	for _, t := range []struct {
		flag, name string
		value      *float64
		min        float64
	}{
		{"min-hit-at-1", "hit_rate_at_1", doc.HitRateAt1, *minAt1},
		{"min-hit-at-3", "hit_rate_at_3", doc.HitRateAt3, *minAt3},
	} {
		if !set[t.flag] {
			continue
		}
		if t.value == nil {
			return fail(refuse(ExitUsage, CodeThresholdNotMeasured, "no case in %s has expect, so there is no hit rate to compare with --%s",
				evalFile, t.flag), "", nil)
		}
		doc.Thresholds = append(doc.Thresholds, evalThreshold{Name: t.name, Threshold: t.min, Value: *t.value, Passed: *t.value >= t.min})
	}
	if set["max-unwanted"] {
		doc.Thresholds = append(doc.Thresholds, evalThreshold{Name: "unwanted", Threshold: float64(*maxUnwanted),
			Value: float64(report.Unwanted), Passed: report.Unwanted <= *maxUnwanted})
	}
	exit = ExitOK
	for _, t := range doc.Thresholds {
		if !t.Passed {
			doc.Verdict, exit = CodeThresholdMissed, ExitFindings
		}
	}
	if *asJSON {
		if err := app.writeJSON(doc, "  "); err != nil {
			return app.fail("eval", false, refuse(ExitUsage, CodeWriteFailed, "%v", err))
		}
		return exit
	}
	writeEval(app.out(), doc)
	return exit
}

// askedAs returns the function that makes a request of a question, with the
// settings of req. It is the way a question of "dkcp query" goes.
func askedAs(req query.Request) func(string) (query.Request, *query.Error) {
	return func(question string) (query.Request, *query.Error) {
		asked := req
		if r := searchTerms(&asked, []string{question}, nil); r != nil {
			return asked, &query.Error{Code: r.code, Message: r.message}
		}
		return asked, nil
	}
}

// askedWith is askedAs for the scorer hybrid, with the semantic input of each
// question.
func askedWith(req query.Request, semantic map[string]*query.Semantic) func(string) (query.Request, *query.Error) {
	ask := askedAs(req)
	return func(question string) (query.Request, *query.Error) {
		asked, err := ask(question)
		if asked.Semantic = semantic[question]; asked.Semantic == nil {
			asked.Semantic = noSemantic()
		}
		return asked, err
	}
}

// readBesideManifest reads the file of cases from the directory of the
// manifest, and never from outside it.
func readBesideManifest(manifestPath, name, shown string) ([]byte, *refusal) {
	root, _, r := openManifestRoot(manifestPath, "")
	if r != nil {
		return nil, r
	}
	defer root.Close()
	f, err := rootfs.OpenRead(root, filepath.FromSlash(name))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, refuse(ExitUsage, CodeFileUnreadable, "%s: the file does not exist; it holds the questions to ask, see \"dkcp help eval\"", shown)
		}
		return nil, refuse(ExitUsage, CodeFileUnreadable, "%s: %v", shown, underlying(err))
	}
	defer f.Close()
	data, err := rootfs.ReadRegular(f, eval.MaxFileBytes)
	switch {
	case errors.Is(err, rootfs.ErrTooLarge):
		return nil, evalFileTooLarge(shown)
	case errors.Is(err, rootfs.ErrNotRegular):
		return nil, refuse(ExitUsage, CodeFileNotRegular, "%s: not a regular file", shown)
	case err != nil:
		return nil, refuse(ExitUsage, CodeFileUnreadable, "%s: %v", shown, underlying(err))
	}
	return data, nil
}

// readEvalFile reads the file of cases that --eval names, wherever it is.
func readEvalFile(path string) ([]byte, *refusal) {
	data, over, r := readBounded(path, eval.MaxFileBytes)
	if r == nil && over {
		r = evalFileTooLarge(path)
	}
	return data, r
}

func evalFileTooLarge(path string) *refusal {
	return refuse(ExitUsage, string(diag.TooLarge), "%s is larger than %d bytes, the limit for a file of cases", path, eval.MaxFileBytes)
}

func evalFileInvalid(path string, ds []diag.Diagnostic) *refusal {
	return refuse(ExitUsage, CodeEvalFileInvalid, "%s cannot be used (%s), so nothing was measured", path,
		plural(len(diag.WithSeverity(ds, diag.SeverityError)), "error"))
}

// evalDocument is the report as the command prints it, without thresholds.
func evalDocument(path, evalFile string, report *eval.Report) evalJSON {
	rate := func(value float64, ok bool) *float64 {
		if !ok {
			return nil
		}
		return &value
	}
	doc := evalJSON{
		File: path, EvalFile: evalFile, Scoring: report.Scoring, Verdict: verdictMeasured,
		Cases: len(report.Cases), RankedCases: report.Ranked, DraftCases: report.Drafts,
		HitsAt1: report.HitsAt1, HitsAt3: report.HitsAt3,
		HitRateAt1: rate(report.HitRateAt1()), HitRateAt3: rate(report.HitRateAt3()), MeanReciprocalRank: rate(report.MeanReciprocalRank()),
		Unwanted:   report.Unwanted,
		Thresholds: []evalThreshold{}, Results: make([]evalCase, len(report.Cases)), Warnings: []diag.Diagnostic{},
	}
	for i := range report.Cases {
		c := &report.Cases[i]
		if c.Misrouted() {
			doc.Misroutes++
		}
		out := evalCase{ID: c.Case.ID, Question: c.Case.Question, Draft: c.Case.Draft, Expected: []evalPlaced{}, Unwanted: []evalPlace{}}
		if c.Rank > 0 {
			out.Rank = &c.Rank
		}
		if c.First != nil {
			out.First = &evalPlace{UnitID: c.First.UnitID, Place: c.First.Place, Score: c.First.Score}
		}
		for j := range c.Expected {
			p := &c.Expected[j]
			placed := evalPlaced{UnitID: p.UnitID, Code: p.Code}
			if p.Place > 0 {
				placed.Place, placed.Score = &p.Place, &p.Score
			}
			out.Expected = append(out.Expected, placed)
		}
		for _, p := range c.Unwanted {
			out.Unwanted = append(out.Unwanted, evalPlace{UnitID: p.UnitID, Place: p.Place, Score: p.Score})
		}
		doc.Results[i] = out
	}
	return doc
}

// writeEval prints the report for a person: the numbers, and then only the
// cases that did not go as they should.
func writeEval(t terminal, doc evalJSON) {
	t.printf("%s: %s from %s, scorer %s\n", doc.File, plural(doc.Cases, "case"), doc.EvalFile, doc.Scoring)
	field := func(name, value string) { t.printf("  %-22s%s\n", name+":", value) }
	if doc.Hybrid != nil {
		field("similar", fmt.Sprintf("%.3f or more, by %s", doc.Semantic.MinSimilarity, doc.Hybrid.Model))
		if text := withoutVector(doc.Semantic.WithoutSimilarity); text != "" {
			field("vectors", text)
		}
	}
	missed := func(name string) string {
		for _, th := range doc.Thresholds {
			if th.Name == name && !th.Passed {
				word := "below"
				if name == "unwanted" {
					word = "over"
				}
				return fmt.Sprintf(", %s the threshold %v [%s]", word, th.Threshold, CodeThresholdMissed)
			}
		}
		return ""
	}
	if doc.RankedCases == 0 {
		field("hit rate", "none, because no case has expect")
	} else {
		field("hit rate at 1", fmt.Sprintf("%.3f (%d of %d)", *doc.HitRateAt1, doc.HitsAt1, doc.RankedCases)+missed("hit_rate_at_1"))
		field("hit rate at 3", fmt.Sprintf("%.3f (%d of %d)", *doc.HitRateAt3, doc.HitsAt3, doc.RankedCases)+missed("hit_rate_at_3"))
		field("mean reciprocal rank", fmt.Sprintf("%.3f", *doc.MeanReciprocalRank))
	}
	field("misroutes", fmt.Sprint(doc.Misroutes))
	field("unwanted units", "in "+plural(doc.Unwanted, "case")+missed("unwanted"))
	if doc.DraftCases > 0 {
		field("not confirmed", fmt.Sprintf("%s marked %s: %s", plural(doc.DraftCases, "case"), eval.ReviewField, eval.ReviewDraft))
	}
	for _, c := range doc.Results {
		misrouted := len(c.Expected) > 0 && (c.Rank == nil || *c.Rank != 1)
		if !misrouted && len(c.Unwanted) == 0 {
			continue
		}
		t.printf("\n%s: %s\n", c.ID, quoted(c.Question))
		if misrouted {
			if c.First == nil {
				t.printf("  came first: nothing, there is no result\n")
			} else {
				t.printf("  came first: %s (score %d)\n", c.First.UnitID, c.First.Score)
			}
			for _, p := range c.Expected {
				if p.Place == nil {
					t.printf("  expected:   %s, left out: %s\n", p.UnitID, p.Code)
				} else {
					t.printf("  expected:   %s, place %d (score %d)\n", p.UnitID, *p.Place, *p.Score)
				}
			}
		}
		for _, p := range c.Unwanted {
			t.printf("  unwanted:   %s, place %d (score %d)\n", p.UnitID, p.Place, p.Score)
		}
	}
	if len(doc.Warnings) > 0 {
		t.printf("\n")
		writeSourced(t, doc.File, doc.Warnings)
	}
}
