package cli

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/descoped/dkcp/author"
)

// The commands draft, review, summarize, eval generate, tune and index. With the
// scorer hybrid of query and eval they are all that calls a model, and this package is the only one that knows both
// the core and the author module. author.go has the commands and their
// configuration, author_run.go what a run does, author_summary.go the files of
// summaries, author_eval.go the file of cases, author_tune.go the measurement
// that decides about a tuning, author_index.go the index of vectors, and
// hybrid.go what query and eval do with it.

// The environment variables that name the provider and the model. They are
// one set: they are read only when --provider is not given, so that the model
// or the address of one provider is never combined with another provider.
const (
	envProvider = "DKCP_PROVIDER"
	envModel    = "DKCP_MODEL"
	envBaseURL  = "DKCP_BASE_URL"
	envKeyEnv   = "DKCP_KEY_ENV"
)

// The same for the embeddings of index and of the scorer hybrid. The model of
// the other set writes texts and gives no vectors, so it is never used for them.
const (
	envEmbedProvider = "DKCP_EMBED_PROVIDER"
	envEmbedModel    = "DKCP_EMBED_MODEL"
	envEmbedBaseURL  = "DKCP_EMBED_BASE_URL"
	envEmbedKeyEnv   = "DKCP_EMBED_KEY_ENV"
)

// defaultMaxCalls is the most calls of one run without --max-calls.
const defaultMaxCalls = 50

// defaultMinTokens is the token estimate from which a document gets a
// summary when no unit is named.
const defaultMinTokens = 2000

// authorCommand is one of the six commands.
type authorCommand struct {
	name string
	// op is what the model is asked to do.
	op author.Operation
	// marker is the review marker of the units that draft and review take when
	// none is named, and "" for the others.
	marker string
	// does says what the command does with a unit, for a message.
	does string
	now  func() time.Time
}

func draftCommand() *Command     { return newDraftCommand(time.Now) }
func reviewCommand() *Command    { return newReviewCommand(time.Now) }
func summarizeCommand() *Command { return newSummarizeCommand(time.Now) }
func tuneCommand() *Command      { return newTuneCommand(time.Now) }

const authorUsage = "[--provider <name>] [--model <name>] [--base-url <url>] [--key-env <name>] [--write | --dry-run] [--max-calls <n>] [--cache <directory> | --no-cache] [--include-sensitive <unit id>]... [--manifest <file>] [--root <directory>] [--json] [<unit id>...]"

func newDraftCommand(now func() time.Time) *Command {
	c := authorCommand{name: "draft", op: author.OpDraft, marker: "scaffold", does: "draft", now: now}
	return &Command{
		Name:    c.name,
		Summary: "Generate intent, triggers, not_for and other unit fields with an LLM, marked for review.",
		Usage:   authorUsage,
		Run:     c.run,
	}
}

func newReviewCommand(now func() time.Time) *Command {
	c := authorCommand{name: "review", op: author.OpReview, marker: "changed", does: "review", now: now}
	return &Command{
		Name:    c.name,
		Summary: "Check the fields of units with changed content with an LLM, and generate new ones.",
		Usage:   authorUsage,
		Run:     c.run,
	}
}

func newSummarizeCommand(now func() time.Time) *Command {
	c := authorCommand{name: "summarize", op: author.OpSummarize, does: "summarize", now: now}
	return &Command{
		Name:    c.name,
		Summary: "Generate summaries of long documents with an LLM, each as a unit marked for review.",
		Usage:   "[--min-tokens <n>] " + authorUsage,
		Run:     c.run,
	}
}

func newEvalGenerateCommand(now func() time.Time) *Command {
	c := authorCommand{name: "eval generate", op: author.OpEvalGenerate, does: "generate test cases for", now: now}
	return &Command{
		Name:    c.name,
		Summary: "Generate test cases for \"dkcp eval\" with an LLM, marked for review.",
		Usage:   "[--eval <file>] " + authorUsage,
		Run:     c.run,
	}
}

func newTuneCommand(now func() time.Time) *Command {
	c := authorCommand{name: "tune", op: author.OpTune, does: "tune", now: now}
	return &Command{
		Name:    c.name,
		Summary: "Generate triggers and not_for with an LLM, and keep those that improve the evaluation.",
		Usage:   "[--eval <file>] " + authorUsage,
		Run:     c.run,
	}
}

const draftHelp = `Drafts the units with the marker x-dkcp-review: scaffold, or the units given as
arguments. The LLM receives the document of a unit and generates intent,
triggers, not_for, kind, audience, scope and depends_on. Without --write, the
changes are printed and nothing is written.

With --write, each drafted unit gets the marker x-dkcp-review: draft and a
discovery block with source: llm_inference and confidence: 0.6. Review the
fields, then run "dkcp accept".

A value that would widen access before the review is not written
(draft_field_kept): an audience with an additional reader, a change of kind from
or to a kind other than knowledge, schema and policy, and, with not_for_strict,
a not_for that lacks an existing entry. A unit with a discovery block that is
not from a draft is not changed (draft_discovery_kept).
`

const reviewHelp = `Reviews the units with the marker x-dkcp-review: changed, or the units given as
arguments. The LLM receives the document and the current fields of a unit and
reports whether the fields still match the document. If they match, nothing is
written, the marker stays, and the command prints the "dkcp accept" command. Read
the document before you run it. If they do not match, the LLM generates new
fields, which are printed or written as with "dkcp draft".
`

const summarizeHelp = `Summarizes each document of at least 2000 tokens (--min-tokens; estimate: four
bytes per token) that has no current summary, or the units given as arguments.
Without arguments, only units of the kinds knowledge, schema and policy are
summarized, and deprecated units and summaries are skipped. Without --write, the
summaries are printed and nothing is written.

With --write, the summary is written to .kcp/summaries/<unit id>.md, relative to
the manifest, with the digest of the document in the first line. The manifest
gets a unit <unit id>-summary with hints.summary_of, the marker x-dkcp-review:
draft and a copy of every field that limits the document (access, sensitivity,
authority, indexing and others). The unit of the document gets
hints.summary_available and hints.summary_unit. An outdated summary is replaced
and its unit is marked as a draft again, even if the old text was accepted.

A document is skipped and not sent if:

  - the summary unit does not have the limits of the document
    (summary_limits_differ);
  - the summary unit has a discovery block that is not from a draft
    (draft_discovery_kept) or an unknown review marker
    (sync_review_marker_unknown), or cannot be edited;
  - the summary file exists and was not written by this command
    (summary_file_foreign);
  - discovery.verification_status of the document is deprecated
    (summary_not_supported).
`

const evalGenerateHelp = `The LLM receives the document of a unit and generates queries that the unit
answers and queries on related topics that it does not answer. They become test
cases in the file of "dkcp eval": .kcp/eval.yaml in the directory of the
manifest, or the file set with --eval. Without --write, the test cases are
printed and nothing is written.

Without unit ids, the command processes the units that are not in the expect list
of any test case, except summaries and units of a kind other than knowledge,
schema and policy.

The unit is in expect for a query that it answers, and in not_expect for the
others. Each test case has x-dkcp-review: draft. Generated queries tend to repeat
the vocabulary of the document, unlike user queries. Review and correct each test
case, then delete that line.

New test cases are appended; existing test cases and comments stay unchanged byte
for byte. A query that differs from an existing one only in letter case,
punctuation or word order is not added. If the file is invalid or cannot be
edited (eval_file_invalid) or is a symbolic link (file_not_regular), the command
fails before it sends anything. The manifest is not changed.
`

const tuneHelp = `Evaluates the test cases of .kcp/eval.yaml, or of the file set with --eval, like
"dkcp eval" without flags. For each unit with failed test cases, the LLM receives
the document, the queries that should return the unit first, the unit that is
ranked first instead, and the queries that return the unit incorrectly. It
proposes triggers and not_for and no other field. Without --write, the changes
are printed and nothing is written.

The test cases are split into a tuning set and a held-out set of about one third.
Queries of the held-out set are never sent; the output lists its test cases. The
split uses a hash of the words of the query, so it is the same in every run and
does not change when test cases are added. If one of the sets has no test case
with expect, nothing is tuned (tune_too_few_cases). The query of a test case that
references an excluded unit is not sent either, also if another test case has the
same query. The test case is still evaluated.

Proposals are evaluated one unit at a time, each on top of the kept ones. A
proposal is kept only if all conditions are met:

  - at least one test case of the tuning set gets a better rank or loses an
    unwanted unit (otherwise tune_no_gain);
  - no test case of either set gets a lower rank or none (tune_case_worse);
  - no test case of either set returns a new unwanted unit (tune_unwanted_unit).

A rejected proposal is listed with its code and the test case that caused the
rejection. A unit without failed test cases at its turn is not sent.

The output has hit rate at 1 and at 3, mean reciprocal rank and unwanted units
before and after, for both sets. The tuning set improves by design. The held-out
set cannot get worse, because such a proposal is rejected. Only an improvement of
the held-out set indicates better retrieval for other queries, and with few test
cases the evidence is weak. The evaluation does not detect the loss of a trigger
that no test case uses, so review the changes.

A changed unit gets the marker x-dkcp-review: draft and the discovery block of a
draft, even if it was accepted before; the output reports this. The marker also
replaces scaffold and changed. "dkcp draft" and "dkcp review" then process the
unit only if its id is an argument, so run them before "dkcp tune". As with "dkcp
draft", a not_for with not_for_strict loses no entry (draft_field_kept), and a
unit with a discovery block that is not from a draft is not changed
(draft_discovery_kept). Units of included manifests are evaluated but not tuned.
`

const authorHelp = `
Provider configuration (there is no default provider and no default model):

  --provider or $DKCP_PROVIDER  openai, anthropic, gemini, openrouter or
                                openai_compatible (requires a base URL)
  --model    or $DKCP_MODEL     model ID
  --base-url or $DKCP_BASE_URL  base URL, for example of a local server
  --key-env  or $DKCP_KEY_ENV   environment variable with the API key

With --provider, all four variables are ignored. Default API key variables:
ANTHROPIC_API_KEY, OPENAI_API_KEY, GEMINI_API_KEY or GOOGLE_API_KEY, and
OPENROUTER_API_KEY. A local server may need no key.

Before the first call, the command prints to standard error the warnings about
included manifests, such as an exclude that matches no unit
(composition_target_unknown), then the provider, the units it sends and the units
it excludes.

A unit is excluded if the manifest declares sensitivity: confidential or
restricted, access: restricted, indexing that denies reading, training or
external sharing, a processing restriction, a required approval or denied read
access, or has an invalid value in one of these fields. "dkcp summarize" also
excludes units that deny summaries or require an approval for them. Each reason
has a code. --include-sensitive <unit id> sends the unit anyway; it does not
override read_denied and summarize_denied.

Each request, except those of "dkcp summarize", also contains the id and the
intent of the other units. For an excluded unit it contains only the id.

--dry-run prints the number of calls and bytes, requires no API key and sends
nothing. --max-calls limits the calls of one run. The client retries a call after
a temporary failure; the retries count as one call. Responses are cached in
dkcp/author in the user cache directory, so "dkcp draft" followed by "dkcp draft
--write" makes one call per unit. Responses are not cached for a unit with the
restriction no-logging or with cache-permanently in indexing.deny.

A response that fails validation is rejected as a whole: the unit is not changed,
the output lists the codes, and the run continues with the next unit. The
manifest is written as with "dkcp sync --write": only the changed fields are
edited, the file is replaced atomically, a concurrent change is not overwritten,
and a signed manifest gets the warning signature_stale. An interrupted run writes
nothing.

With --json, the output is one JSON document:

  {"file", "command", "verdict": "nothing_to_do", "dry_run", "unchanged",
     "changes" or "written",
   "complete", "provider", "model", "base_url",
   "units": [{"id", "path", "outcome": "drafted", "accurate", "summarized",
     "generated", "tuned", "not_kept", "not_needed", "would_send",
     "held_back", "left", "refused", "failed" or "not_sent",
     "problems": [{"code", "field", "case", "message"}], "overridden": [codes],
     "comment", "summary", "content_hash", "shown_bytes", "total_bytes",
     "cached",
     "cases": [{"id", "question", "expect", "not_expect"}],
     "repeated_questions": [...],
     "proposed": {"triggers", "not_for"}, "was_confirmed"}],
   "changes": [{"index", "unit", "field", "old", "new", "reason"}],
   "files": [paths written], "diagnostics": [...],
   "usage": {"calls", "bytes", "input_tokens", "output_tokens",
     "cache_hits"},
   "eval_file",
   "measurement": {"scoring", "held_out": [case ids],
     "tuning_part" and "held_out_part": {"cases", "ranked_cases",
       "before" and "after": {"hit_rate_at_1", "hit_rate_at_3",
         "mean_reciprocal_rank", "unwanted"}},
     "moved": [{"id", "held_out", "rank_before", "rank_after"}]}}

"cases" and "repeated_questions" are set by "dkcp eval generate"; "proposed",
"was_confirmed" and "measurement" by "dkcp tune". A token count is null if the
provider did not report it. "complete" is false if a call failed or was not made.
The text output shows the outcomes "held_back", "left", "refused" and "not_kept"
as "excluded", "skipped", "response rejected" and "proposal not kept".

`

func (c authorCommand) help() string {
	text := map[author.Operation]string{author.OpDraft: draftHelp, author.OpReview: reviewHelp, author.OpSummarize: summarizeHelp,
		author.OpEvalGenerate: evalGenerateHelp, author.OpTune: tuneHelp}[c.op]
	if c.op == author.OpIndex {
		return indexHelp + embedProviderHelp + indexOutputHelp + exitCodesHelp(
			"every unit has an embedding of its current text, or would have one after --write",
			"a unit has no embedding because it is excluded, its id is not unique or its\n"+
				"     response was rejected, a unit id is unknown, or the manifest is invalid") +
			`
If calls failed or were not made (provider, API key, --max-calls) and no unit has
a cause for exit code 1, the exit code is 2. The embeddings that were received are
still counted and, with --write, written. An invalid index file also causes exit
code 2: nothing is sent and the file is not changed.
`
	}
	refused := "a response was rejected"
	if c.op == author.OpTune {
		refused += ", a proposal was not kept"
	}
	return text + authorHelp + exitCodesHelp(
		"every unit was processed, or there was no unit to "+c.does,
		"a unit was excluded or skipped, "+refused+",\n"+
			"     a unit id is unknown, or the manifest is invalid") +
		`
If calls failed or were not made (provider, API key, --max-calls) and no unit has
a cause for exit code 1, the exit code is 2. The results of the other units are
still printed and, with --write, written.
`
}

// authorSettings is what the flags and the environment configure.
type authorSettings struct {
	config    author.Config
	maxCalls  int
	cacheDir  string // "" for no cache
	minTokens int64
	include   []string
}

// envName matches the name of an environment variable. A key that is given in
// place of a name does not match as a rule, and the value is never repeated.
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// authorFlags declares the flags of the configuration and returns the
// function that reads them.
//
// author.OpQuestion is for query and eval, which send a question and no unit.
func authorFlags(fs *flag.FlagSet, op author.Operation) func(dryRun bool) (authorSettings, *refusal) {
	embeds := op == author.OpIndex || op == author.OpQuestion
	envProvider, envModel, envBaseURL, envKeyEnv, kinds := envProvider, envModel, envBaseURL, envKeyEnv, "openai, anthropic, gemini, openrouter or openai_compatible"
	if embeds {
		envProvider, envModel, envBaseURL, envKeyEnv, kinds = envEmbedProvider, envEmbedModel, envEmbedBaseURL, envEmbedKeyEnv, "openai, gemini, openrouter or openai_compatible"
	}
	what := ""
	if embeds {
		what = "embedding "
	}
	provider := fs.String("provider", "", "the "+what+"`provider`: "+kinds+" (default: $"+envProvider+")")
	model := fs.String("model", "", "the ID of the "+what+"`model` (default without --provider: $"+envModel+")")
	baseURL := fs.String("base-url", "", "the base `URL` of the provider; required for openai_compatible (default without --provider: $"+envBaseURL+")")
	keyEnv := fs.String("key-env", "", "the `name` of the environment variable with the API key (default without --provider: $"+envKeyEnv+"; otherwise the standard variable of the provider)")
	maxOutput, reasoning, coerce := uint(author.DefaultMaxOutputTokens), "", false
	if !embeds {
		fs.UintVar(&maxOutput, "max-output-tokens", maxOutput, "maximum output `tokens` per response, including reasoning tokens")
		fs.StringVar(&reasoning, "reasoning", "", "reasoning `effort`: none, minimal, low, medium, high, xhigh or max (default: provider default)")
		fs.BoolVar(&coerce, "coerce-tool-use", false, "request the response as a tool call, for models without structured output")
	}
	maxCalls := fs.Int("max-calls", defaultMaxCalls, "maximum number of `calls` per run")
	cacheDir := fs.String("cache", "", "response cache `directory` (default: dkcp/author in the user cache directory)")
	noCache := fs.Bool("no-cache", false, "disable the response cache")
	var include listFlag
	if op != author.OpQuestion {
		fs.Var(&include, "include-sensitive", "send the unit with this `id` even if the manifest excludes it; repeatable. Does not override a denial")
	}
	tokens := int64(defaultMinTokens)
	if op == author.OpSummarize {
		fs.Int64Var(&tokens, "min-tokens", defaultMinTokens, "without unit ids, summarize documents of at least this number of `tokens`")
	}
	return func(dryRun bool) (authorSettings, *refusal) {
		usage := func(format string, a ...any) (authorSettings, *refusal) {
			return authorSettings{}, refuse(ExitUsage, CodeUsage, format, a...)
		}
		set := setFlags(fs)
		for _, name := range []string{"provider", "model", "base-url", "key-env", "cache", "reasoning"} {
			if set[name] && fs.Lookup(name).Value.String() == "" {
				return usage("--%s is empty", name)
			}
		}
		if !set["provider"] {
			*provider = os.Getenv(envProvider)
			for name, from := range map[string]string{"model": envModel, "base-url": envBaseURL, "key-env": envKeyEnv} {
				if !set[name] {
					fs.Lookup(name).Value.Set(os.Getenv(from))
				}
			}
		}
		switch {
		case *provider == "":
			return authorSettings{}, refuse(ExitUsage, string(author.CodeNotConfigured), "no provider is configured; set --provider and --model, or $%s and $%s", envProvider, envModel)
		case *model == "":
			return authorSettings{}, refuse(ExitUsage, string(author.CodeNotConfigured), "no model is configured; set --model, or both $%s and $%s", envProvider, envModel)
		case *keyEnv != "" && !envName.MatchString(*keyEnv):
			return usage("--key-env requires the name of an environment variable, not the key")
		case *keyEnv != "" && !dryRun && os.Getenv(*keyEnv) == "":
			return authorSettings{}, refuse(ExitUsage, string(author.CodeNotConfigured), "the environment variable named by --key-env or $%s is not set", envKeyEnv)
		case *maxCalls < 1:
			return usage("--max-calls must be at least 1")
		case maxOutput < 1 || maxOutput > 1<<20:
			return usage("--max-output-tokens must be between 1 and %d", 1<<20)
		case tokens < 1:
			return usage("--min-tokens must be at least 1")
		case slices.Contains(include, ""):
			return usage("--include-sensitive is empty")
		case *noCache && set["cache"]:
			return usage("--cache and --no-cache are mutually exclusive")
		}
		s := authorSettings{
			config: author.Config{Provider: *provider, Model: *model, BaseURL: *baseURL, KeyEnv: *keyEnv,
				MaxOutputTokens: uint32(maxOutput), Reasoning: reasoning, CoerceViaToolUse: coerce, DryRun: dryRun},
			maxCalls: *maxCalls, minTokens: tokens, include: include, cacheDir: *cacheDir,
		}
		if embeds {
			s.config.Model, s.config.EmbedModel = "", *model
		}
		if s.cacheDir == "" && !*noCache {
			dir, err := os.UserCacheDir()
			if err != nil {
				return s, refuse(ExitUsage, CodeCacheUnusable, "there is no user cache directory (%v); set --cache or --no-cache", err)
			}
			s.cacheDir = filepath.Join(dir, "dkcp", "author")
		}
		return s, nil
	}
}

// model is the model that a run asks.
func (s authorSettings) model() string { return cmp.Or(s.config.Model, s.config.EmbedModel) }

// openAuthor opens the client and its cache. A dry run creates no directory.
func openAuthor(s authorSettings) (*author.Client, *refusal) {
	client, err := author.Open(s.config, os.Getenv)
	if err != nil {
		text := strings.TrimPrefix(err.Error(), "author: ")
		var notSent *author.NotSentError
		if errors.As(err, &notSent) {
			text = notSent.Message
		}
		return nil, refuse(ExitUsage, string(author.CodeNotConfigured), "%s", text)
	}
	client.MaxCalls = s.maxCalls
	if s.cacheDir != "" {
		if _, err := os.Stat(s.cacheDir); s.config.DryRun && err != nil {
			return client, nil
		}
		if client.Cache, err = author.OpenCache(s.cacheDir); err != nil {
			client.Close()
			return nil, refuse(ExitUsage, CodeCacheUnusable, "%s: %v; set another directory with --cache, or set --no-cache", s.cacheDir, underlying(err))
		}
	}
	return client, nil
}

// providerName is the provider for a person, with the address when it is not
// the usual one.
func providerName(c author.Config) string {
	if c.BaseURL == "" {
		return c.Provider
	}
	return fmt.Sprintf("%s at %s", c.Provider, c.BaseURL)
}
