package cli

import (
	"flag"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/descoped/dkcp/cmd/dkcp/internal/composed"
	"github.com/descoped/dkcp/cmd/dkcp/internal/terms"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
	"github.com/descoped/dkcp/sync"
	"github.com/descoped/dkcp/validate"
)

func queryCommand() *Command { return newQueryCommand(time.Now, networkFetcher) }

const queryHelp = `Ranks the units of a manifest against a query and prints the matching units. The
command reads the manifest and its included manifests. It reads no unit files,
except summary files with --scorer hybrid, and uses the network only with --fetch
and --scorer hybrid. Paths in the output are relative to the directory of the
manifest.

All arguments that are not flags form the query, with or without quotes. Put "--"
before a word that starts with a dash. The query is split at white space, and
punctuation at both ends of a word is removed. Each word is one term. A term in a
trigger of a unit scores 5, in the intent 3, and in the id, the path or an alias 1.
--term sets a term unchanged, including spaces, and cannot be combined with a
query. Without a query and --term, every unit that passes the filters is a result
with score 0.

Results are sorted by score. "load order" lists the same units with each unit after
its dependencies; it is printed if it differs. Scorers:

  guarded   default for a query. A term of one or two characters, and every
            term that is compared with a not_for entry, matches whole words
            only. "I" and "a" therefore do not affect the ranking.
  baseline  default for --term. Substring matching for every term, as in the
            text of the specification.
  hybrid    experimental. Sends the query to an embedding provider, see below.

An empty filter value is an error, because the filter would have no effect. Each
excluded unit has the code of the step that excluded it; run "dkcp explain <code>"
for its description.

The command makes no trust decision. It does not verify the signature of the
manifest; run "dkcp verify". A result means that a unit matches the query, not that
its content is correct or may be loaded. The filters, including --sensitivity-max,
are not access control (SPEC 15.9).

A manifest with a validation error is not queried. Warnings about the manifest are
not printed; run "dkcp validate".

If a manifest includes others, the command queries the composed manifest (SPEC
3.11), with its includes, overrides and excludes. "included from" names the
manifest that declares a unit. Included manifests must be inside the directory of
the manifest, or inside --root. If the composition fails (missing include,
manifest_hash mismatch, cycle), the exit code is 2, with the code of the error.
Warnings of the composition are printed, except for a missing manifest_hash.

--federation-scope declared also queries the federated manifests that the manifest
declares (SPEC 15.8), one level deep. All units are ranked together, with the same
filters, scorer, budget and limit. At equal score, the units of the manifest itself
are first, then the federated manifests in the order of their declaration. A result
from a federated manifest has "source_manifest", and its path is relative to that
manifest.

By default, only local mirrors are read, in every trust tier of the manifest.
--fetch requests the url of each federated manifest without a mirror, over HTTPS
and from public addresses only. The manifest must then have the trust tier trusted
(--allowlist, --origin); otherwise no request is made. The trust tier of each
federated manifest is evaluated from its own signature and printed with its
results. A federated manifest with the tier failed or with a validation error is
not used. The warnings include the trust warnings of each used manifest, and
governed_attestation_weaker: a federated manifest that governs this one requires
more attestation than this one does.

If federated manifests are missing from the search, the output has the warning
federation_scope_local (all are missing) or federation_scope_partial (some are
missing). Without a result, the exit code is then 2 and not 1, because a manifest
that was not read may contain a matching unit. "dkcp federation" reports the
status of each manifest.

With --json, the output is one JSON document, the response of the query engine:

  {"scoring": ..., "results": [{"unit_id", "score", "path", "token_estimate",
   "summary_unit", "match_reason", "matched_alias", "caution",
   "substituted_for", "temporal", "source_manifest", "included_from",
   "source_tier"}],
   "excluded": [{"unit_id", "code", "source_manifest"}], "load_order": [...],
   "budget_exact": ..., "budget_used": ..., "warnings": [...],
   "manifests": [{"id", "read_from", "tier", "tier_reasons"}]}

"manifests" is present only with --federation-scope declared and contains the
federated manifests that were queried. A unit of a federated manifest has the form
"<manifest id>#<unit id>" in "load_order".

With --scorer hybrid, the document also has "semantic": {"min_similarity",
"units_without_similarity"} and "hybrid": {"provider", "model", "base_url",
"index", "calls", "cache_hits"}. Each result has "ranks": {"lexical_rank",
"lexical_score", "semantic_rank", "similarity"}, null for a ranking that does not
contain the unit.

If the query fails:

  {"error": {"code", "message"}, "diagnostics": [...]}
` + hybridHelp

// newQueryCommand returns the query command with its clock, so that a test
// can fix "now". The clock is read once and passed to the engine, which
// never reads it.
func newQueryCommand(now func() time.Time, fetcher openFetcher) *Command {
	return &Command{
		Name:    "query",
		Summary: "Rank the units of a manifest against a query.",
		Usage:   "[flags] <query>\n       dkcp query [flags] --term <term>...",
		Run: func(app *App, fs *flag.FlagSet, args []string) int {
			return runQuery(app, fs, args, now, fetcher)
		},
	}
}

// requestFlags are the flags that decide what a question is answered with.
// "dkcp query" and "dkcp eval" both declare them here, so a case is answered as
// the same question is.
type requestFlags struct {
	rootDir, scorer, audience, scope, kind, format *string
	sensitivity, asOf, missing, now                *string
	capabilities                                   listFlag
	deprecated, stale, allTemporal, noSummaries    *bool
	limit                                          *int
	budget                                         *int64
}

func addRequestFlags(fs *flag.FlagSet) *requestFlags {
	f := &requestFlags{}
	f.rootDir = fs.String("root", "", "root `directory` that contains the manifest and its included manifests (default: the directory of the manifest)")
	f.scorer = fs.String("scorer", "", "`scorer`: guarded, baseline or hybrid (experimental, sends the query to an embedding provider). Default: guarded for a query, baseline for --term")
	f.audience = fs.String("audience", "", "include only units with this audience `value`, such as agent or developer")
	f.scope = fs.String("scope", "", "include only units with this `scope`: global, project or module")
	f.kind = fs.String("kind", "", "include only units of this `kind`, such as knowledge or skill (extension of dkcp)")
	f.format = fs.String("format", "", "include only units with this `format`, such as markdown (extension of dkcp)")
	f.sensitivity = fs.String("sensitivity-max", "", "exclude units above this sensitivity `level`: public, internal, confidential or restricted. Units with an unknown level are also excluded")
	fs.Var(&f.capabilities, "has-capability", "`capability` of the agent; repeatable. Units that require another capability are excluded. For an agent without capabilities, set \"\"")
	// Switches, not booleans that default to true: "--exclude-deprecated
	// false" would leave the filter on and make "false" a word of the
	// question.
	f.deprecated = fs.Bool("include-deprecated", false, "include deprecated units, which are excluded by default")
	f.stale = fs.Bool("exclude-stale", false, "exclude units that are stale by their freshness_policy")
	f.asOf = fs.String("as-of", "", "evaluation `date` (YYYY-MM-DD) or RFC 3339 time for validity windows (default: today, UTC)")
	f.allTemporal = fs.Bool("include-all-temporal", false, "include superseded units and units outside their validity window, and print the window")
	f.limit = fs.Int("limit", query.DefaultLimit, "maximum number of results; 0 = unlimited. With --max-token-budget, the default is unlimited")
	f.budget = fs.Int64("max-token-budget", 0, "maximum total of token_estimate over all results, in `tokens` (default: no budget)")
	f.noSummaries = fs.Bool("no-summaries", false, "with a budget: do not replace a unit that exceeds the budget with its summary unit")
	f.missing = fs.String("on-missing-estimate", "", "with a budget: `policy` for units without token_estimate: include (counts as 0; default), size_bytes (counts as size_bytes / 4) or exclude (as size_bytes, but excludes units without size_bytes)")
	f.now = fs.String("now", "", "evaluation `time`, in RFC 3339, such as 2026-12-01T08:00:00Z (default: the current time)")
	return f
}

// request returns the request that the flags describe, without its terms. more
// names the flags of the command itself that may not be empty either.
func (f *requestFlags) request(fs *flag.FlagSet, clock func() time.Time, more ...string) (query.Request, *refusal) {
	set := setFlags(fs)
	// An empty value is what a shell variable that is not set gives. The
	// engine reads it as "no filter", so the query would answer with units
	// the caller meant to leave out.
	for _, name := range append([]string{"root", "scorer", "audience", "scope", "kind", "format", "sensitivity-max", "as-of", "on-missing-estimate", "now"}, more...) {
		if set[name] && fs.Lookup(name).Value.String() == "" {
			return query.Request{}, refuse(ExitUsage, CodeUsage, "--%s is empty; set a value or omit the flag", name)
		}
	}
	at, r := evaluationTime(clock, *f.now)
	if r != nil {
		return query.Request{}, r
	}
	excludeDeprecated, summaries := !*f.deprecated, !*f.noSummaries
	req := query.Request{
		Scorer:             *f.scorer,
		Audience:           *f.audience,
		Scope:              *f.scope,
		Kind:               *f.kind,
		Format:             *f.format,
		SensitivityMax:     *f.sensitivity,
		IncludeSummaries:   &summaries,
		OnMissingEstimate:  *f.missing,
		ExcludeDeprecated:  &excludeDeprecated,
		ExcludeStale:       *f.stale,
		AsOf:               *f.asOf,
		IncludeAllTemporal: *f.allTemporal,
		Now:                at,
	}
	if set["max-token-budget"] {
		req.MaxTokenBudget = f.budget
	}
	if set["limit"] {
		req.Limit = f.limit
	}
	if set["has-capability"] {
		// Set and empty is an agent with no capability, which filters; nil
		// is no filter.
		req.HasCapabilities = []string{}
		for _, c := range f.capabilities {
			if c != "" {
				req.HasCapabilities = append(req.HasCapabilities, c)
			}
		}
	}
	return req, nil
}

// queriedManifest is a manifest that questions are asked of.
type queriedManifest struct {
	// checked is the manifest file itself.
	checked checked
	// m is what is queried: the manifest, or its composition.
	m *manifest.Manifest
	// resolved is the composition, nil for a manifest that includes nothing.
	resolved *composed.Resolution
}

// readQueried reads, validates and composes the manifest at path. A refusal can
// have diagnostics behind it. It is always exit code 2: the manifest is what a
// question is asked of, so one that is refused is no answer, and 1 would read
// as "no unit answers".
func readQueried(path, rootDir string, at time.Time) (queriedManifest, *refusal, []diag.Diagnostic) {
	var none queriedManifest
	data, r := readManifest(path)
	if r != nil {
		// In the other commands a manifest over the size limit is a "no"
		// about the manifest. This one is asked about a question.
		r.exit = ExitUsage
		return none, r, nil
	}
	c := checkManifest(data, validate.Options{Now: at})
	if c.invalid() {
		errs := diag.WithSeverity(c.diags, diag.SeverityError)
		return none, refuse(ExitUsage, CodeManifestInvalid, "%s is invalid (%s) and was not queried", path, plural(len(errs), "error")), errs
	}
	q := queriedManifest{checked: c, m: c.m}
	if !composed.Needed(c.m) && rootDir == "" && !sync.OmitsComputed(c.m) {
		return q, nil, nil
	}
	root, name, r := openManifestRoot(path, rootDir)
	if r != nil {
		return none, r, nil
	}
	defer root.Close()
	if composed.Needed(c.m) {
		ctx, cancel := interruptContext()
		defer cancel()
		var failed *composed.Failure
		if q.resolved, failed = composed.Resolve(ctx, root, name, data, at); failed != nil {
			return none, refuse(ExitUsage, failed.Code, "the composition of %s failed, and the manifest was not queried: %s",
				path, failed.Message), failed.Diagnostics
		}
		q.m = q.resolved.Manifest
	}
	q.m = composed.WithEstimates(root, name, q.m, q.resolved)
	return q, nil, nil
}

func runQuery(app *App, fs *flag.FlagSet, args []string, now func() time.Time, fetcher openFetcher) int {
	var given listFlag
	path := fs.String("manifest", defaultManifest, "manifest `file`")
	fs.Var(&given, "term", "query `term`, used unchanged instead of a query; repeatable")
	qf := addRequestFlags(fs)
	scopeFlag := fs.String("federation-scope", "", "`scope`: local (this manifest) or declared (also its federated manifests, from their local mirrors) (default: local)")
	tf := addTrustFlags(fs)
	hybridSettings := addHybridFlags(fs)
	showExcluded := fs.Bool("show-excluded", false, "list every excluded unit with its code; always included with --json")
	asJSON := fs.Bool("json", false, "print one JSON document")
	withHelp(fs, queryHelp+exitCodesHelp(
		"at least one result",
		"no results: no term matched, or the filters, the validity windows or the budget excluded every\n     unit")+
		"\nWithout results, the exit code is also 2 if a federated manifest was not queried.\n")
	positional, exit, stop := app.parseInterleaved(fs, args)
	if stop {
		return exit
	}
	out := queryOutput{app: app, asJSON: *asJSON, file: *path, showExcluded: *showExcluded}
	set := setFlags(fs)

	req, r := qf.request(fs, now, "manifest", "federation-scope", "allowlist", "origin")
	if r != nil {
		return out.refuse(r, nil)
	}
	req.FederationScope = *scopeFlag
	declared := *scopeFlag == query.FederationDeclared
	for _, name := range []string{"fetch", "allowlist", "origin"} {
		// Without the scope the flag would silently do nothing.
		if set[name] && !declared {
			return out.refuse(refuse(ExitUsage, CodeUsage, "--%s requires --federation-scope declared", name), nil)
		}
	}
	if r := searchTerms(&req, positional, given); r != nil {
		return out.refuse(r, nil)
	}

	settings, r := hybridSettings(req.Scorer)
	if r != nil {
		return out.refuse(r, nil)
	}
	if settings != nil {
		if len(positional) == 0 {
			return out.refuse(refuse(ExitUsage, CodeUsage, "--scorer %s requires a query and does not support --term", query.ScorerHybrid), nil)
		}
		req.Semantic = noSemantic()
	}

	q, r, errs := readQueried(*path, *qf.rootDir, req.Now)
	if r != nil {
		return out.refuse(r, errs)
	}
	ix := query.NewIndex(q.m)
	if settings != nil {
		// The request is judged first: one that is refused must not have sent
		// the question.
		if resp := ix.Run(req); resp.Error != nil {
			return out.refuse(refuse(ExitUsage, resp.Error.Code, "%s", resp.Error.Message), nil)
		}
		if out.hybrid, r = openHybrid(app, "query", *path, *qf.rootDir, q, *settings); r != nil {
			return out.refuse(r, nil)
		}
		defer out.hybrid.close()
		semantic, r := out.hybrid.ask([]string{strings.Join(positional, " ")})
		if r != nil {
			return out.refuse(r, nil)
		}
		req.Semantic = semantic[0]
	}
	var fed federatedQuery
	if declared {
		// The request is judged first: one that is refused must not have
		// fetched anything.
		if resp := ix.Run(req); resp.Error != nil {
			return out.refuse(refuse(ExitUsage, resp.Error.Code, "%s", resp.Error.Message), nil)
		}
		if fed, r = federate(q.checked, q.m, federationRequest{path: *path, rootDir: *qf.rootDir, checked: q.checked, flags: tf, fetcher: fetcher,
			at: asOfDate(req), now: req.Now, includeAllTemporal: req.IncludeAllTemporal, depth: 1}); r != nil {
			return out.refuse(r, nil)
		}
		ix, out.federated = fed.index, &fed
	}
	resp := ix.Run(req)
	if resp.Error != nil {
		return out.refuse(refuse(ExitUsage, resp.Error.Code, "%s", resp.Error.Message), nil)
	}
	if declared {
		fed.locate(resp.Warnings)
		resp.Warnings = append(resp.Warnings, fed.warnings...)
	}
	if out.hybrid != nil {
		resp.Warnings = append(resp.Warnings, out.hybrid.warnings...)
	}
	if q.resolved != nil {
		resp.Warnings = append(resp.Warnings, q.resolved.Warnings()...)
		out.includedFrom = includedUnits(q.resolved)
	}
	return out.answer(&req, &resp)
}

// searchTerms puts the terms and the scorer into the request: the words of
// the question, or the terms given with --term, by the rule of package terms.
func searchTerms(req *query.Request, question, explicit []string) *refusal {
	var asked *string
	switch {
	case len(question) > 0 && len(explicit) > 0:
		return refuse(ExitUsage, CodeUsage, "a query and --term are mutually exclusive")
	case len(question) > 0:
		text := strings.Join(question, " ")
		asked = &text
	}
	words, scorer, refused := terms.Of(asked, explicit)
	if refused != nil {
		return refuse(ExitUsage, refused.Code, "%s", refused.Message)
	}
	req.Terms = words
	if req.Scorer == "" {
		req.Scorer = scorer
	}
	return nil
}

// includedUnits returns the manifest that declares each included unit, by the
// id of the unit.
func includedUnits(resolved *composed.Resolution) map[string]string {
	from := map[string]string{}
	for i, u := range resolved.Manifest.Units.Value() {
		if name := resolved.IncludedFrom(i); name != "" {
			from[u.ID.Or("")] = name
		}
	}
	return from
}

// queryJSON is the --json output of query: the members of the response as
// package query defines them, in its order. Every refusal has the form of a
// refused request, so that one type reads every document of the command.
type queryJSON struct {
	Error   *query.Error `json:"error,omitzero"`
	Scoring string       `json:"scoring,omitzero"`
	// Semantic and Hybrid are there with --scorer hybrid only.
	Semantic    *query.SemanticUse `json:"semantic,omitzero"`
	Results     []queryResult      `json:"results,omitzero"`
	Excluded    []query.Exclusion  `json:"excluded,omitzero"`
	LoadOrder   []string           `json:"load_order,omitzero"`
	BudgetExact *bool              `json:"budget_exact,omitzero"`
	BudgetUsed  *int64             `json:"budget_used,omitzero"`
	Warnings    []diag.Diagnostic  `json:"warnings,omitzero"`
	// Manifests are the declared manifests that took part, under
	// --federation-scope declared.
	Manifests []declaredManifest `json:"manifests,omitzero"`
	// Hybrid says what the semantic ranking came from.
	Hybrid *hybridUse `json:"hybrid,omitzero"`
	// Diagnostics are the errors of a manifest that was refused with
	// manifest_invalid, or of its composition. An answer never has the member.
	Diagnostics []diag.Diagnostic `json:"diagnostics,omitempty"`
}

// queryResult is a result as package query defines it, and where the unit
// comes from.
type queryResult struct {
	query.Result
	// IncludedFrom is the manifest that declares the unit, relative to the
	// directory of the manifest that was queried. It is left out for a unit
	// that this manifest declares itself.
	IncludedFrom string `json:"included_from,omitzero"`
	// SourceTier is the trust tier of the manifest that source_manifest names,
	// by its own signature. It is left out for a unit of the manifest that was
	// queried, about which the command makes no trust decision.
	SourceTier string `json:"source_tier,omitzero"`
}

// queryOutput prints the one result of a run.
type queryOutput struct {
	app          *App
	asJSON       bool
	file         string
	showExcluded bool
	// includedFrom is the origin of the included units, by id.
	includedFrom map[string]string
	// federated is set for --federation-scope declared.
	federated *federatedQuery
	// hybrid is set for --scorer hybrid.
	hybrid *hybridSearch
}

// refuse reports why there is no answer and returns the exit code.
func (o queryOutput) refuse(r *refusal, errs []diag.Diagnostic) int {
	if o.asJSON {
		doc := queryJSON{Error: &query.Error{Code: r.code, Message: r.message}, Diagnostics: errs}
		if err := o.app.writeJSON(doc, "  "); err == nil {
			return r.exit
		}
	}
	o.diagnostics(o.app.err(), errs)
	return o.app.fail("query", false, r)
}

// answer prints the response and returns the exit code: 1 when no unit
// answers.
func (o queryOutput) answer(req *query.Request, resp *query.Response) int {
	// No unit answers, and there are declared manifests that were not asked:
	// that is no "no" (finding CL20).
	unknown := len(resp.Results) == 0 && o.federated != nil && o.federated.incomplete
	if o.asJSON {
		doc := queryJSON{
			Scoring: resp.Scoring, Semantic: resp.Semantic, Results: make([]queryResult, len(resp.Results)), Excluded: resp.Excluded, LoadOrder: resp.LoadOrder,
			BudgetExact: resp.BudgetExact, BudgetUsed: resp.BudgetUsed, Warnings: resp.Warnings,
		}
		for i, r := range resp.Results {
			doc.Results[i] = queryResult{Result: r, IncludedFrom: o.includedIn(&r)}
			if source := o.source(&r); source != nil {
				doc.Results[i].SourceTier = source.Tier
			}
		}
		if o.hybrid != nil {
			doc.Hybrid = o.hybrid.use()
		}
		if o.federated != nil {
			doc.Manifests = o.federated.manifests
		}
		if err := o.app.writeJSON(doc, "  "); err != nil {
			return o.app.fail("query", false, refuse(ExitUsage, CodeWriteFailed, "%v", err))
		}
	} else if unknown {
		o.text(o.app.err(), req, resp)
		return o.app.fail("query", false, refuse(ExitUsage, o.federated.code(resp),
			"no results, and at least one federated manifest was not queried"))
	} else {
		o.text(o.app.out(), req, resp)
	}
	if unknown {
		return ExitUsage
	}
	if len(resp.Results) == 0 {
		return ExitFindings
	}
	return ExitOK
}

// includedIn is the included manifest that declares the unit of a result, ""
// for one that the manifest declares itself and for a federated one.
func (o queryOutput) includedIn(r *query.Result) string {
	if r.SourceManifest != nil {
		return ""
	}
	return o.includedFrom[r.UnitID]
}

// source is the declared manifest that a result is from, or nil.
func (o queryOutput) source(r *query.Result) *declaredManifest {
	if r.SourceManifest == nil || o.federated == nil {
		return nil
	}
	return o.federated.manifest(*r.SourceManifest)
}

// text prints the response for a person.
func (o queryOutput) text(app terminal, req *query.Request, resp *query.Response) {
	units := plural(len(resp.Results)+len(resp.Excluded), "unit")
	if o.federated != nil && len(o.federated.manifests) > 0 {
		units += fmt.Sprintf(" of %s", plural(1+len(o.federated.manifests), "manifest"))
	}
	if len(resp.Results) == 0 {
		app.printf("%s: 0 results from %s, scorer %s [%s]\n", o.file, units, resp.Scoring, CodeNoResults)
	} else {
		app.printf("%s: %s from %s, scorer %s\n", o.file, plural(len(resp.Results), "result"), units, resp.Scoring)
	}
	if len(req.Terms) == 0 {
		app.printf("terms: none; every unit that passes the filters has score 0\n")
	} else {
		quotedTerms := make([]string, len(req.Terms))
		for i, term := range req.Terms {
			quotedTerms[i] = quoted(term)
		}
		app.printf("terms: %s\n", strings.Join(quotedTerms, ", "))
	}
	if o.hybrid != nil {
		app.printf("min similarity: %.3f, model %s\n", resp.Semantic.MinSimilarity, o.hybrid.settings.model())
		if text := withoutVector(resp.Semantic.WithoutSimilarity); text != "" {
			app.printf("embeddings: %s\n", text)
		}
	}

	for i, r := range resp.Results {
		app.printf("\n%d. %s (score %d)\n", i+1, r.UnitID, r.Score)
		field := func(name, value string) { app.printf("   %-14s %s\n", trusted(name+":"), value) }
		field("path", r.Path)
		if from := o.includedIn(&r); from != "" {
			field("included from", from)
		}
		if source := o.source(&r); source != nil {
			field("manifest", source.ID+", tier "+source.Tier+reasonList(source.TierReasons))
			field("read from", source.ReadFrom)
		}
		if len(r.MatchReason) > 0 {
			field("matched", strings.Join(r.MatchReason, ", "))
		}
		if ranks := r.Ranks; ranks != nil {
			field("ranks", ranksText(ranks))
		}
		if r.MatchedAlias != "" {
			field("alias", r.MatchedAlias)
		}
		if r.Caution != "" {
			field("caution", r.Caution)
		}
		if r.SubstitutedFor != "" {
			field("replaces", r.SubstitutedFor+", which exceeds the token budget; score and match are those of that unit")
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
		app.printf("\n")
	}
	if resp.BudgetUsed != nil {
		if *resp.BudgetExact {
			app.printf("budget: %d of %d tokens used\n", *resp.BudgetUsed, *req.MaxTokenBudget)
		} else {
			app.printf("budget: at least %d of %d tokens used; results without token_estimate count as 0\n", *resp.BudgetUsed, *req.MaxTokenBudget)
		}
	}
	if order := resp.LoadOrder; !inRankOrder(order, resp.Results) {
		app.printf("load order: %s\n", strings.Join(order, ", "))
	}
	if len(resp.Excluded) > 0 {
		hint := "; --show-excluded lists them"
		if o.showExcluded {
			hint = ""
		}
		app.printf("excluded: %s%s\n", countByCode(resp.Excluded), trusted(hint))
	}
	if o.showExcluded {
		for _, e := range resp.Excluded {
			unit := query.Result{UnitID: e.UnitID, SourceManifest: e.SourceManifest}
			app.printf("  %s: %s\n", unit.Ref(), e.Code)
		}
	}
	o.diagnostics(app, resp.Warnings)
}

// ranksText says which part each ranking had in a hybrid score.
func ranksText(r *query.Ranks) string {
	words, similar := "keyword none", "semantic none"
	if r.Lexical != nil {
		words = fmt.Sprintf("keyword %d (score %d)", *r.Lexical, r.LexicalScore)
	}
	if r.Semantic != nil {
		similar = fmt.Sprintf("semantic %d", *r.Semantic)
	}
	if r.Similarity != nil {
		similar += fmt.Sprintf(" (%.3f)", *r.Similarity)
	}
	return words + ", " + similar
}

// diagnostics prints a list, each entry with the file it is about: the
// manifest that was queried, or the included one that the entry names.
func (o queryOutput) diagnostics(t terminal, ds []diag.Diagnostic) {
	writeSourced(t, o.file, ds)
}

// writeSourced is writeDiagnostics for a result about more than one manifest:
// the source of a diagnostic is the file it lies in, seen from manifestFile.
func writeSourced(t terminal, manifestFile string, ds []diag.Diagnostic) {
	for _, d := range ds {
		file := manifestFile
		switch {
		case strings.HasPrefix(d.Source, "https://"):
			file = d.Source
		case d.Source != "":
			file = filepath.ToSlash(filepath.Join(filepath.Dir(manifestFile), filepath.FromSlash(d.Source)))
		}
		writeDiagnostics(t, file, []diag.Diagnostic{d})
	}
}

// inRankOrder reports whether the load order is the order of the results,
// and so says nothing new.
func inRankOrder(order []string, results []query.Result) bool {
	for i, id := range order {
		if results[i].Ref() != id {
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
