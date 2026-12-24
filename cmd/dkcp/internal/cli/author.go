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
		Summary: "Let a model draft the fields that take judgement (intent, triggers, not_for, ...), marked for review.",
		Usage:   authorUsage,
		Run:     c.run,
	}
}

func newReviewCommand(now func() time.Time) *Command {
	c := authorCommand{name: "review", op: author.OpReview, marker: "changed", does: "review", now: now}
	return &Command{
		Name:    c.name,
		Summary: "Let a model compare the fields of changed units with their content and propose new ones.",
		Usage:   authorUsage,
		Run:     c.run,
	}
}

func newSummarizeCommand(now func() time.Time) *Command {
	c := authorCommand{name: "summarize", op: author.OpSummarize, does: "summarize", now: now}
	return &Command{
		Name:    c.name,
		Summary: "Let a model write summaries of long documents, each as a unit that is marked for review.",
		Usage:   "[--min-tokens <n>] " + authorUsage,
		Run:     c.run,
	}
}

func newEvalGenerateCommand(now func() time.Time) *Command {
	c := authorCommand{name: "eval generate", op: author.OpEvalGenerate, does: "write questions for", now: now}
	return &Command{
		Name:    c.name,
		Summary: "Let a model write questions for units, as cases for \"dkcp eval\" that are marked for review.",
		Usage:   "[--eval <file>] " + authorUsage,
		Run:     c.run,
	}
}

func newTuneCommand(now func() time.Time) *Command {
	c := authorCommand{name: "tune", op: author.OpTune, does: "tune", now: now}
	return &Command{
		Name:    c.name,
		Summary: "Let a model propose triggers and not_for for misrouted questions, and keep what measures better.",
		Usage:   "[--eval <file>] " + authorUsage,
		Run:     c.run,
	}
}

const draftHelp = `The units with the marker x-dkcp-review: scaffold are drafted, or the units
that are named. A model reads the file of a unit and proposes intent, triggers,
not_for, kind, audience, scope and depends_on. Without --write the changes
are printed and nothing is written.

A draft is never a confirmation. A unit that is written gets the marker
x-dkcp-review: draft and a discovery block that says that a model wrote the
fields (llm_inference, confidence 0.6). Read it, then run "dkcp accept".

A draft does not open a unit before that: an audience with a new reader, a
kind in place of one that is not knowledge, schema or policy, and a not_for
that loses an entry while not_for_strict is on are not written
(draft_field_kept). A unit whose discovery block somebody else wrote is left
as it is (draft_discovery_kept).
`

const reviewHelp = `The units with the marker x-dkcp-review: changed are reviewed, or the units
that are named. A model reads the file of a unit and its fields, and says
whether the fields still describe the file. When they do, nothing is written,
the marker stays, and the command prints the "dkcp accept" line for a person
who has read the file. When they do not, the model proposes new fields, and
these are printed or written as "dkcp draft" does it.
`

const summarizeHelp = `Every document of 2000 tokens or more (--min-tokens; a token is estimated as
four bytes) is summarized, unless it has a summary of its content as it is
now, or the units that are named. Without --write the summaries are printed
and nothing is written.

With --write a summary goes to .kcp/summaries/<unit id>.md beside the
manifest, with the digest of the document in its first line. The manifest gets
a unit <unit id>-summary with hints.summary_of, the marker x-dkcp-review: draft
and a copy of every field that limits the document (access, sensitivity,
authority, indexing and the others), and the document gets
hints.summary_available and hints.summary_unit. A summary that is out of date is
replaced, and its unit is marked as a draft again, also when a person had
accepted the old text.

A document is left, and not sent, when the unit of its summary no longer has
its limits (summary_limits_differ), has a discovery block or a review marker of
somebody else (draft_discovery_kept, sync_review_marker_unknown) or cannot be
edited, when this command did not write the file that is there
(summary_file_foreign), and when discovery.verification_status says that the
document is deprecated (summary_not_supported). A deprecated one that is not
named is passed over.
`

const evalGenerateHelp = `A model reads the file of a unit and writes questions that the unit answers and
questions on nearby topics that it does not. They become cases of the file that
"dkcp eval" reads: .kcp/eval.yaml in the directory of the manifest, or the one
--eval names. Without --write they are printed and nothing is written.

Without a unit id the units are taken that no case names in expect. Units of a
kind that no agent reads as a document (service, executable, skill, playbook)
and summaries are taken only when they are named.

A question that the unit answers has it in expect, the other has it in
not_expect. Every case has x-dkcp-review: draft: a question that a model wrote
from the document tends to use the words of the document, which people do not.
Read each case, correct it, and delete that line.

The cases that are there and the comments stay byte for byte; new ones are added
at the end. A question that is there already, in other letter case, punctuation
or order of words too, is not added again. A file that has an error or cannot be
edited is refused before anything is sent (eval_file_invalid), and so is one
that is a symbolic link (file_not_regular). The manifest is not changed.
`

const tuneHelp = `The questions of .kcp/eval.yaml, or of the file --eval names, are asked as "dkcp
eval" asks them without a flag. A model is then shown a unit with the questions
that should have reached it and did not, what came first in its place, and the
questions it was found for wrongly. It may propose triggers and not_for for that
unit and nothing else. Without --write the changes are printed and nothing is
written.

A manifest that is fitted to the questions it is measured with proves nothing.
So the cases are in two parts. About one in three is held out: no request has
its question, and the output lists it. The part of a case follows from a hash of
the words of its question, so it is the same in every run and does not move
when cases are added. When one of the two parts has no case with expect, nothing
is tuned (tune_too_few_cases). The question of a case that names a unit which is
held back goes with no request either, also when another case asks the same; the
case is measured.

A proposal is kept only when it measures better, one unit after the other, each
on top of what was kept before:

  - a case of the tuning part gets a better rank or loses an unwanted unit, else
    tune_no_gain;
  - no case of either part gets a worse rank or loses it (tune_case_worse);
  - no case of either part finds a new unwanted unit (tune_unwanted_unit).

A proposal that is not kept is listed with its code and the case that spoke
against it. A unit whose questions reach it by then is not asked about.

What the numbers show. The output has the hit rate at 1 and at 3, the mean
reciprocal rank and the unwanted units before and after, for both parts. The
numbers of the tuning part rise by design and say nothing about other questions.
Those of the held-out part cannot fall, because a change that makes one of its
cases worse is not kept; only a rise there is evidence, and with few cases a weak
one. When they stay the same, nothing shows that the change helps with questions
nobody wrote down. Terms that were dropped and that no case asks for are not
noticed at all, so read the changes.

A unit that is changed gets the marker x-dkcp-review: draft and the discovery
block of a draft, also when a person had confirmed it: the output says so. The
marker takes the place of scaffold or changed too, and "dkcp draft" and "dkcp
review" then take the unit only when it is named, so run these first. The rules of "dkcp draft"
hold: a not_for with not_for_strict loses no entry (draft_field_kept), and a
discovery block that somebody else wrote is left (draft_discovery_kept). Units
of included manifests are measured and not tuned.
`

const authorHelp = `
A document is sent to a provider that you name, and never without one:

  --provider or $DKCP_PROVIDER  openai, anthropic, gemini, openrouter or
                                openai_compatible (with a base URL)
  --model    or $DKCP_MODEL     the model; there is no default
  --base-url or $DKCP_BASE_URL  another address, such as a local server
  --key-env  or $DKCP_KEY_ENV   the variable that holds the API key

The variables are read only when --provider is not given. The key comes from
the usual variable of the provider (ANTHROPIC_API_KEY, OPENAI_API_KEY,
GEMINI_API_KEY or GOOGLE_API_KEY, OPENROUTER_API_KEY); a server on this
machine may need none. Before the first call the command prints on standard
error the provider, the units it sends and the units it holds back, and first the
warnings about the manifests it includes, such as an exclude that names no unit
(composition_target_unknown).

A unit is held back by what the manifest says about it: sensitivity
confidential or restricted, access restricted, indexing that forbids training
or reading, a processing restriction, or an approval that is needed. Each
reason has a code. --include-sensitive <unit id> sends that unit all the same;
it does not lift a denial (read_denied, summarize_denied). The id and the
intent of the other units go with each request (not for summarize); the intent
of a unit that is held back does not, and neither do its other fields.

--dry-run prints how many calls and bytes would be sent, needs no key and
sends nothing. --max-calls bounds the calls of one run. A call that fails for
a moment is sent again by the client and counts once. Answers are kept in a
cache in the directory for caches of the user (dkcp/author), so the same
question to the same server costs nothing the second time: "dkcp draft" and then
"dkcp draft --write" is one call for each unit. The answer about a unit with the
restriction no-logging, or whose indexing denies cache-permanently, is neither
kept there nor taken from there, so it is paid for each time.

An answer that fails a check is refused whole. Its unit stays as it is, with
the codes, and the others go on. The manifest is written as "dkcp sync --write"
writes it: only the changed fields, through a temporary file, not over a
change by something else, and with the warning signature_stale. An
interrupted run writes nothing.

With --json the result is one JSON document:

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

"cases" and "repeated_questions" are of "dkcp eval generate"; "proposed",
"was_confirmed" and "measurement" are of "dkcp tune". A token count that the provider did not report is null. "complete" is false
when a call failed or was not made.

`

func (c authorCommand) help() string {
	text := map[author.Operation]string{author.OpDraft: draftHelp, author.OpReview: reviewHelp, author.OpSummarize: summarizeHelp,
		author.OpEvalGenerate: evalGenerateHelp, author.OpTune: tuneHelp}[c.op]
	if c.op == author.OpIndex {
		return indexHelp + embedProviderHelp + indexOutputHelp + exitCodesHelp(
			"every unit has a vector of its text as it is now, or would have one after --write",
			"a unit has none because of what it is or what the model answered: held back, an id that two units\n"+
				"     have, an answer that was refused, an id that no unit has; or the manifest is invalid") +
			`
When calls failed or were not made (the provider, the key, --max-calls) and
no unit has the code 1, the exit code is 2. The vectors that did arrive are
still shown and, with --write, written. An index file that cannot be used is
exit code 2 too: nothing is sent and the file stays.
`
	}
	refused := "an answer that was refused"
	if c.op == author.OpTune {
		refused += " or did not measure better"
	}
	return text + authorHelp + exitCodesHelp(
		"every unit has its answer, shown or written, or there was no unit to "+c.does,
		"a unit was left as it is because of what it is or what the model answered: held back, content that\n"+
			"     cannot be used, "+refused+", an id that no unit has; or the manifest is invalid") +
		`
When calls failed or were not made (the provider, the key, --max-calls) and
no unit has the code 1, the exit code is 2. What was answered before is still
shown and, with --write, written.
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
	provider := fs.String("provider", "", "the "+what+"model `provider`: "+kinds+" (default: $"+envProvider+")")
	model := fs.String("model", "", "the "+what+"`model` (default: $"+envModel+", when --provider is not given)")
	baseURL := fs.String("base-url", "", "the `address` of the provider in place of its usual one; openai_compatible needs it (default: $"+envBaseURL+", when --provider is not given)")
	keyEnv := fs.String("key-env", "", "the `name` of the environment variable that holds the API key (default: $"+envKeyEnv+", when --provider is not given, else the usual one of the provider)")
	maxOutput, reasoning, coerce := uint(author.DefaultMaxOutputTokens), "", false
	if !embeds {
		fs.UintVar(&maxOutput, "max-output-tokens", maxOutput, "the most `tokens` of one answer, the thinking of a model included")
		fs.StringVar(&reasoning, "reasoning", "", "the reasoning `effort`: none, minimal, low, medium, high, xhigh or max (default: that of the provider)")
		fs.BoolVar(&coerce, "coerce-tool-use", false, "ask for the answer as a tool call, for a model without structured output")
	}
	maxCalls := fs.Int("max-calls", defaultMaxCalls, "the most `calls` of this run")
	cacheDir := fs.String("cache", "", "the `directory` of the cache of answers (default: dkcp/author in the user's directory for caches)")
	noCache := fs.Bool("no-cache", false, "neither read nor write the cache of answers")
	var include listFlag
	if op != author.OpQuestion {
		fs.Var(&include, "include-sensitive", "send the unit with this `id` although the manifest speaks against it; may be repeated. It does not lift a denial")
	}
	tokens := int64(defaultMinTokens)
	if op == author.OpSummarize {
		fs.Int64Var(&tokens, "min-tokens", defaultMinTokens, "without a unit id, summarize documents of at least this many `tokens`")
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
			return authorSettings{}, refuse(ExitUsage, string(author.CodeNotConfigured), "no provider is named, and nothing is sent without one: give --provider and --model, or set $%s and $%s", envProvider, envModel)
		case *model == "":
			return authorSettings{}, refuse(ExitUsage, string(author.CodeNotConfigured), "no model is named: give --model, or set both $%s and $%s", envProvider, envModel)
		case *keyEnv != "" && !envName.MatchString(*keyEnv):
			return usage("--key-env takes the name of an environment variable, not a key")
		case *keyEnv != "" && !dryRun && os.Getenv(*keyEnv) == "":
			return authorSettings{}, refuse(ExitUsage, string(author.CodeNotConfigured), "the variable that --key-env or $%s names is not set", envKeyEnv)
		case *maxCalls < 1:
			return usage("--max-calls must be at least 1")
		case maxOutput < 1 || maxOutput > 1<<20:
			return usage("--max-output-tokens must be between 1 and %d", 1<<20)
		case tokens < 1:
			return usage("--min-tokens must be at least 1")
		case slices.Contains(include, ""):
			return usage("--include-sensitive is empty")
		case *noCache && set["cache"]:
			return usage("give --cache or --no-cache, not both")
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
				return s, refuse(ExitUsage, CodeCacheUnusable, "there is no directory for caches (%v); name one with --cache, or give --no-cache", err)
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
			return nil, refuse(ExitUsage, CodeCacheUnusable, "%s: %v; name another directory with --cache, or give --no-cache", s.cacheDir, underlying(err))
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
