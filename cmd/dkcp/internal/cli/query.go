package cli

import (
	"flag"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
	"github.com/descoped/dkcp/validate"
)

func queryCommand() *Command { return newQueryCommand(time.Now) }

const queryHelp = `The command ranks the units of a manifest for a question and prints which to
load. Nothing but the manifest is read: no unit file, no include, no
network. A path in the output is relative to the directory of the manifest.

The arguments that are not flags are the question, with or without quotes.
Put "--" before a word that starts with a dash. The question is split on
white space, punctuation at both ends of a word is dropped, and each word is
one search term. A term scores 5 when a trigger of the unit contains it, 3 when the
intent does, and 1 when the id, the path or an alias does. --term gives a
search term as it is, with its spaces; give --term or a question, not both.
With neither, every unit that passes the filters is a result with score 0.

Results are in order of score. "load order" is the same units with each one
after the units it depends on; it is printed when the two orders differ.
The scorer is named in the output:

  guarded   the default for a question. A term of one or two characters, and
            every term compared with a not_for entry, matches whole words
            only, so that "I" and "a" do not decide the answer.
  baseline  the default for --term: the text of the specification, substring
            matching everywhere.

A value of a filter that is empty is refused, because the filter would
silently not apply. A unit that is left out has the code of the step that
removed it; "dkcp explain <code>" says what a code means.

The command makes no trust decision. It does not look at the signature of
the manifest ("dkcp verify" does) and does not know who wrote it. A result
says that a unit fits the question, not that its content is right or may be
loaded. The filters, --sensitivity-max among them, are for navigation and
are not access control (SPEC 15.9).

A manifest with an error is not queried. Warnings about the manifest are not
printed; run "dkcp validate". A manifest that includes others is queried
without them, with the warning composition_not_resolved.

With --json the output is one JSON document, the response of the query
engine:

  {"scoring": ..., "results": [{"unit_id", "score", "path", "token_estimate",
   "summary_unit", "match_reason", "matched_alias", "caution",
   "substituted_for", "temporal", "source_manifest"}],
   "excluded": [{"unit_id", "code"}], "load_order": [...],
   "budget_exact": ..., "budget_used": ..., "warnings": [...]}

or, when there is no answer:

  {"error": {"code", "message"}, "diagnostics": [...]}

`

// newQueryCommand returns the query command with its clock, so that a test
// can fix "now". The clock is read once and passed to the engine, which
// never reads it.
func newQueryCommand(now func() time.Time) *Command {
	return &Command{
		Name:    "query",
		Summary: "Find the units of a manifest that answer a question.",
		Usage:   "[flags] <question>\n       dkcp query [flags] --term <term>...",
		Run: func(app *App, fs *flag.FlagSet, args []string) int {
			return runQuery(app, fs, args, now)
		},
	}
}

func runQuery(app *App, fs *flag.FlagSet, args []string, now func() time.Time) int {
	var terms, capabilities listFlag
	path := fs.String("manifest", defaultManifest, "the manifest `file`")
	fs.Var(&terms, "term", "a search `term`, used as given in place of a question; may be repeated")
	scorer := fs.String("scorer", "", "the `scorer`: guarded or baseline (default: guarded for a question, baseline for --term)")
	audience := fs.String("audience", "", "only units whose audience has this `value`, such as agent or developer")
	scope := fs.String("scope", "", "only units with this `scope`: global, project or module")
	kind := fs.String("kind", "", "only units of this `kind`, such as knowledge or skill (not in the specification)")
	format := fs.String("format", "", "only units that declare this `format`, such as markdown (not in the specification)")
	sensitivity := fs.String("sensitivity-max", "", "leave out units above this `level`: public, internal, confidential or restricted. A unit whose level is not known is left out too")
	fs.Var(&capabilities, "has-capability", "a `capability` the agent has; may be repeated. Units that require another are left out. Give \"\" alone for an agent that has none")
	// Switches, not booleans that default to true: "--exclude-deprecated
	// false" would leave the filter on and make "false" a word of the
	// question.
	deprecated := fs.Bool("include-deprecated", false, "keep deprecated units, which are left out by default")
	stale := fs.Bool("exclude-stale", false, "leave out units that are stale by their freshness_policy")
	asOf := fs.String("as-of", "", "the `date` (YYYY-MM-DD) or RFC 3339 time a unit must be active at (default: today, UTC)")
	allTemporal := fs.Bool("include-all-temporal", false, "keep units outside their validity window and superseded ones, and show the window")
	limit := fs.Int("limit", query.DefaultLimit, "the most results; 0 for no limit. With --max-token-budget there is no limit unless this is given")
	budget := fs.Int64("max-token-budget", 0, "the most `tokens` the results may cost together (default: no budget)")
	noSummaries := fs.Bool("no-summaries", false, "with a budget: do not return the summary unit of a unit that does not fit")
	missing := fs.String("on-missing-estimate", "", "with a budget, for a unit that declares no token_estimate: the `choice` include (at cost 0, the default), size_bytes (a quarter of its size) or exclude (as size_bytes, and a unit without a size is left out)")
	federation := fs.String("federation-scope", "", "the `scope` local or declared. Federated manifests are not queried yet: declared is answered as local, with a warning (default: local)")
	nowFlag := fs.String("now", "", "the evaluation `time`, in RFC 3339 (2026-12-01T08:00:00Z); default: the current time")
	showExcluded := fs.Bool("show-excluded", false, "list every unit that was left out, with its code; --json always does")
	asJSON := fs.Bool("json", false, "print one JSON document")
	withHelp(fs, queryHelp+exitCodesHelp(
		"at least one unit answers the question",
		"no unit does: no term matched, or the filters, the validity windows or the budget left out every unit"))
	positional, exit, stop := app.parseInterleaved(fs, args)
	if stop {
		return exit
	}
	out := queryOutput{app: app, asJSON: *asJSON, file: *path, showExcluded: *showExcluded}
	set := setFlags(fs)

	// An empty value is what a shell variable that is not set gives. The
	// engine reads it as "no filter", so the query would answer with units
	// the caller meant to leave out.
	for _, name := range []string{"manifest", "scorer", "audience", "scope", "kind", "format", "sensitivity-max", "as-of", "on-missing-estimate", "federation-scope", "now"} {
		if set[name] && fs.Lookup(name).Value.String() == "" {
			return out.refuse(refuse(ExitUsage, CodeUsage, "--%s is empty; leave the flag out if it is not meant", name), nil)
		}
	}
	at, r := evaluationTime(now, *nowFlag)
	if r != nil {
		return out.refuse(r, nil)
	}
	excludeDeprecated, summaries := !*deprecated, !*noSummaries
	req := query.Request{
		Scorer:             *scorer,
		Audience:           *audience,
		Scope:              *scope,
		Kind:               *kind,
		Format:             *format,
		SensitivityMax:     *sensitivity,
		IncludeSummaries:   &summaries,
		OnMissingEstimate:  *missing,
		ExcludeDeprecated:  &excludeDeprecated,
		ExcludeStale:       *stale,
		FederationScope:    *federation,
		AsOf:               *asOf,
		IncludeAllTemporal: *allTemporal,
		Now:                at,
	}
	if set["max-token-budget"] {
		req.MaxTokenBudget = budget
	}
	if set["limit"] {
		req.Limit = limit
	}
	if set["has-capability"] {
		// Set and empty is an agent with no capability, which filters; nil
		// is no filter.
		req.HasCapabilities = []string{}
		for _, c := range capabilities {
			if c != "" {
				req.HasCapabilities = append(req.HasCapabilities, c)
			}
		}
	}
	if r := searchTerms(&req, positional, terms); r != nil {
		return out.refuse(r, nil)
	}

	data, r := readManifest(*path)
	if r != nil {
		// In the other commands a manifest over the size limit is a "no"
		// about the manifest. This one is asked about a question.
		r.exit = ExitUsage
		return out.refuse(r, nil)
	}
	c := checkManifest(data, validate.Options{Now: at})
	if c.invalid() {
		errs := diag.WithSeverity(c.diags, diag.SeverityError)
		return out.refuse(refuse(ExitUsage, CodeManifestInvalid, "%s is invalid (%s) and was not queried", *path, plural(len(errs), "error")), errs)
	}

	resp := query.Run(c.m, req)
	if resp.Error != nil {
		return out.refuse(refuse(ExitUsage, resp.Error.Code, "%s", resp.Error.Message), nil)
	}
	if w, composed := compositionNotResolved(c.m); composed {
		resp.Warnings = append(resp.Warnings, w)
	}
	return out.answer(&req, &resp)
}

// searchTerms puts the terms and the scorer into the request: the words of
// the question, or the terms given with --term.
//
// The default scorer depends on where the terms come from (finding Q1 in
// docs/spec-findings.md, measured on 30 questions): for the words of a
// question the guarded scorer puts an expected unit first for 28 and the
// baseline for 23, and by the baseline's substring rule 345 of 570 pairs of
// a question and a not_for entry fire, against 43 (finding Q9). Explicit
// terms get the baseline, the text of the specification, so that the answer
// can be compared with that of another implementation.
func searchTerms(req *query.Request, question, terms []string) *refusal {
	scorer := query.ScorerBaseline
	switch {
	case len(question) > 0 && len(terms) > 0:
		return refuse(ExitUsage, CodeUsage, "give a question or --term, not both")
	case len(question) > 0:
		scorer = query.ScorerGuarded
		words, err := query.SplitQuestion(strings.Join(question, " "))
		if err != nil {
			return refuse(ExitUsage, err.Code, "%s", err.Message)
		}
		req.Terms = words
	default:
		for _, term := range terms {
			if term != "" {
				req.Terms = append(req.Terms, term)
			}
		}
	}
	if len(req.Terms) == 0 && len(question)+len(terms) > 0 {
		// The engine would answer a request without terms with every unit,
		// and that is not the answer to a question that was lost.
		return refuse(ExitUsage, CodeNoSearchTerm, "there is no search term in what was given; leave it out to list every unit that passes the filters")
	}
	if req.Scorer == "" {
		req.Scorer = scorer
	}
	return nil
}

// compositionNotResolved returns the warning for a manifest that includes
// others. Their units are part of the composed manifest (SPEC §3.11) and
// the engine is given this file only, so an answer from it can miss a unit
// and must say so. Overrides and excludes change included units only: local
// units are merged last and win.
func compositionNotResolved(m *manifest.Manifest) (diag.Diagnostic, bool) {
	includes := m.Composition.Value().Includes
	n := len(includes.Value()) + includes.Dropped()
	line, column := includes.Pos()
	switch {
	case m.Composition.IsInvalid():
		line, column = m.Composition.Pos()
	case n == 0 && !includes.IsInvalid():
		return diag.Diagnostic{}, false
	}
	what := "other manifests"
	if n > 0 {
		what = plural(n, "other manifest")
	}
	return diag.Diagnostic{
		Code:     CodeCompositionNotResolved,
		Severity: diag.SeverityWarning,
		Message:  "the manifest includes " + what + " and this command does not resolve a composition yet; the units they supply are not in this answer",
		Path:     "composition.includes",
		Line:     line,
		Column:   column,
	}, true
}

// queryJSON is the --json output of query: the response as package query
// defines it. Every refusal has the form of a refused request, so that one
// type reads every document of the command.
type queryJSON struct {
	query.Response
	// Diagnostics are the errors of a manifest that was refused with
	// manifest_invalid. An answer never has the member.
	Diagnostics []diag.Diagnostic `json:"diagnostics,omitempty"`
}

// queryOutput prints the one result of a run.
type queryOutput struct {
	app          *App
	asJSON       bool
	file         string
	showExcluded bool
}

// refuse reports why there is no answer and returns the exit code.
func (o queryOutput) refuse(r *refusal, errs []diag.Diagnostic) int {
	if o.asJSON {
		doc := queryJSON{Response: query.Response{Error: &query.Error{Code: r.code, Message: r.message}}, Diagnostics: errs}
		if err := o.app.writeJSON(doc, "  "); err == nil {
			return r.exit
		}
	}
	writeDiagnostics(o.app.err(), o.file, errs)
	return o.app.fail("query", false, r)
}

// answer prints the response and returns the exit code: 1 when no unit
// answers.
func (o queryOutput) answer(req *query.Request, resp *query.Response) int {
	if o.asJSON {
		if err := o.app.writeJSON(queryJSON{Response: *resp}, "  "); err != nil {
			return o.app.fail("query", false, refuse(ExitUsage, CodeWriteFailed, "%v", err))
		}
	} else {
		o.text(req, resp)
	}
	if len(resp.Results) == 0 {
		return ExitFindings
	}
	return ExitOK
}

// text prints the response for a person.
func (o queryOutput) text(req *query.Request, resp *query.Response) {
	app := o.app
	units := plural(len(resp.Results)+len(resp.Excluded), "unit")
	if len(resp.Results) == 0 {
		app.outf("%s: none of %s answers the query, scorer %s [%s]\n", o.file, units, resp.Scoring, CodeNoResults)
	} else {
		app.outf("%s: %s from %s, scorer %s\n", o.file, plural(len(resp.Results), "result"), units, resp.Scoring)
	}
	if len(req.Terms) == 0 {
		app.outf("terms: none, so every unit that passes the filters has score 0\n")
	} else {
		quotedTerms := make([]string, len(req.Terms))
		for i, term := range req.Terms {
			quotedTerms[i] = quoted(term)
		}
		app.outf("terms: %s\n", strings.Join(quotedTerms, ", "))
	}

	for i, r := range resp.Results {
		app.outf("\n%d. %s (score %d)\n", i+1, r.UnitID, r.Score)
		field := func(name, value string) { app.outf("   %-14s %s\n", trusted(name+":"), value) }
		field("path", r.Path)
		if len(r.MatchReason) > 0 {
			field("matched", strings.Join(r.MatchReason, ", "))
		}
		if r.MatchedAlias != "" {
			field("alias", r.MatchedAlias)
		}
		if r.Caution != "" {
			field("caution", r.Caution)
		}
		if r.SubstitutedFor != "" {
			field("in place of", r.SubstitutedFor+", which does not fit the budget; the score and the match are those of that unit")
		}
		if r.TokenEstimate != nil {
			field("tokens", fmt.Sprint(*r.TokenEstimate))
		}
		if r.SummaryUnit != nil {
			field("summary unit", *r.SummaryUnit)
		}
		if t := r.Temporal; t != nil {
			if t.ValidFrom != "" {
				field("from", t.ValidFrom)
			}
			if t.ValidUntil != "" {
				field("until", t.ValidUntil)
			}
			if t.RecordedAt != "" {
				field("recorded at", t.RecordedAt)
			}
			if t.SupersededBy != "" {
				field("superseded by", t.SupersededBy)
			}
		}
	}

	if resp.BudgetUsed != nil || len(resp.Excluded) > 0 || len(resp.Warnings) > 0 {
		app.outf("\n")
	}
	if resp.BudgetUsed != nil {
		if *resp.BudgetExact {
			app.outf("budget: %d of %d tokens used\n", *resp.BudgetUsed, *req.MaxTokenBudget)
		} else {
			app.outf("budget: at least %d of %d tokens used; a result declares no cost and is counted as 0\n", *resp.BudgetUsed, *req.MaxTokenBudget)
		}
	}
	if order := resp.LoadOrder; !inRankOrder(order, resp.Results) {
		app.outf("load order: %s\n", strings.Join(order, ", "))
	}
	if len(resp.Excluded) > 0 {
		hint := "; --show-excluded lists them"
		if o.showExcluded {
			hint = ""
		}
		app.outf("left out: %s%s\n", countByCode(resp.Excluded), trusted(hint))
	}
	if o.showExcluded {
		for _, e := range resp.Excluded {
			app.outf("  %s: %s\n", e.UnitID, e.Code)
		}
	}
	writeDiagnostics(app.out(), o.file, resp.Warnings)
}

// inRankOrder reports whether the load order is the order of the results,
// and so says nothing new.
func inRankOrder(order []string, results []query.Result) bool {
	for i, id := range order {
		if results[i].UnitID != id {
			return false
		}
	}
	return true
}

// countByCode returns "12 no_match, 3 superseded": the largest count first,
// and equal counts by code.
func countByCode(excluded []query.Exclusion) string {
	counts := map[string]int{}
	var found []string
	for _, e := range excluded {
		if counts[e.Code] == 0 {
			found = append(found, e.Code)
		}
		counts[e.Code]++
	}
	sort.Slice(found, func(a, b int) bool {
		if ca, cb := counts[found[a]], counts[found[b]]; ca != cb {
			return ca > cb
		}
		return found[a] < found[b]
	})
	for i, code := range found {
		found[i] = fmt.Sprintf("%d %s", counts[code], code)
	}
	return strings.Join(found, ", ")
}
