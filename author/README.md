# author

The `author` module is the only part of dkcp that calls a model. It drafts the fields of a KCP unit that
take judgement (`intent`, `triggers`, `not_for`, `kind`, `audience`, `scope`, `depends_on`), reviews them when the
document has changed, writes summaries, writes eval questions, and proposes `triggers` and `not_for` for questions that
reach the wrong unit. It also gets the vectors of units and questions from an embedding model. The model client is
[llm-client](https://github.com/descoped/llm-client); there is no interface in front of it.

`dkcp draft`, `dkcp review`, `dkcp summarize`, `dkcp eval generate`, `dkcp tune` and `dkcp index` call it
(`cmd/dkcp/internal/cli/author*.go`), and so does `--scorer hybrid` of `dkcp query` and `dkcp eval` (`hybrid.go`). No other
command does. Nothing in a trust path imports this module: a test of the core refuses the import.
Its inputs are plain types that the command fills from the manifest.
A draft is checked by the core's own read path (`document`, `manifest`, `validate`) and comes back with the unit as
YAML and as the manifest model.

## Use

```go
client, err := author.Open(author.Config{Provider: "anthropic", Model: model}, os.Getenv)
if err != nil {
    return err
}
defer client.Close()

draft, err := client.Draft(ctx, author.DraftInput{
    Project: "parcel-api",
    Unit: author.Unit{
        ID: "retries", Path: "docs/retries.md", Content: content,
        Policy: author.PolicyOf(m, unit), // the parsed manifest and its unit
    },
    Others: []author.Other{{ID: "overview", Intent: "What is parcel-api?"}},
})
var refused *author.RefusedError
var notSent *author.NotSentError
switch {
case errors.As(err, &refused):
    // The model's answer failed a check. refused.Violations has the code and the field of each.
case errors.As(err, &notSent):
    // Nothing was sent: the unit's policy holds it back (notSent.Reasons), a dry run, the call limit, or a
    // manifest around the unit that cannot be read.
}
// draft.YAML is the unit as an entry of the units list, marked x-dkcp-review: draft.
// draft.Parsed is the same unit as a manifest.Unit.
```

The provider and the model are configuration. The API key is read from the provider's usual environment variable
(`ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `GEMINI_API_KEY` or `GOOGLE_API_KEY`, `OPENROUTER_API_KEY`; `Config.KeyEnv`
names another) and handed to llm-client. It is not stored, logged or printed.

## The rules of every model call

The rows about a document, a prompt and an answer are for the operations that write. [Embeddings](#embeddings) has the
others.

| Rule | Where |
|---|---|
| The document is data: one delimited block with its SHA-256, and a system message that says so | `Frame` in `frame.go` |
| At most 24,000 bytes of a document are sent, plus the headings of the rest of a Markdown file | `Frame` |
| The answer is bound by a JSON Schema that OpenAI, Anthropic and Gemini all take | `Schema` in `prompt.go` |
| The answer is decoded strictly and checked; a failed check refuses the whole answer | `check.go`, `RefusedError` |
| A response is an answer or it is refused: every ending and every kind of block is known, and output in a provider's own form (`provider_tool`) is never read | `Client.answer` in `client.go`, `unexpected_output` |
| A response has exactly one answer. With tool coercion it is the input of the one call of the schema's tool; a second call refuses the response, and text beside the call is not read. Without it, it is the text blocks joined in their order, which must be one JSON object; a second object, or text around the object, refuses the response | `Client.answer`, `unexpected_output`, `malformed_output` |
| Every text that would be written to the manifest passes the imperative lint | package `lint` |
| A drafted unit is read as a manifest file is read: written as YAML, parsed under the normal limits, validated. A diagnostic it adds refuses the draft with the validator's code | `offer.go`, `Violation.Validator` |
| A model never grants: an answer with a field that grants or widens is refused whole, and the unit a draft offers has the drafted fields, the `discovery` block, the review marker and nothing else | `Fields` has none; `authority_field`; `round_trip` |
| Every drafted unit carries `x-dkcp-review: draft` | `ReviewMarker`, `Draft.YAML`, `Draft.Parsed` |
| What the manifest declares about a unit decides whether it may be sent; every operation asks, and a unit without a policy is not sent | `PolicyOf`, `MaySend`, `MaySummarize` and `MayIndex` in `policy.go`, `Unit.Policy`, `Client.IncludeSensitive` |
| The same request costs nothing the second time. The cache key covers the provider, its address and every input of the request digest: content, prompt, model, the project, the other units, the current fields and the request settings | `Cache` and `CacheKey` in `cache.go` |
| A dry run counts the calls and bytes of a batch and sends nothing. It reads no key and needs none | `Config.DryRun`, `Client.DryRun`, `Client.Usage` |
| A prompt has a version that is part of the request | `prompt.go`, `TestPromptPins` |

## Which units are held back

`PolicyOf` reads from the manifest what a unit declares, root defaults included, and `MaySend` decides from that
whether the content may be sent to a model. A caller cannot fill a `Policy` itself: the zero value holds the unit back
with `policy_missing`. For a unit that the manifest does not have yet, pass an empty `manifest.Unit`: the root defaults
apply to it. A unit is held back when one or more rows apply:

| Field | Held back for | Not held back for |
|---|---|---|
| `authority.read` | `denied`, `requires_approval` | `initiative` |
| `delegation` | `max_depth: 0`, `human_in_the_loop.required: true` | any other |
| `compliance.restrictions` | every restriction, each with its own code; `human-approval-required` counts as an approval that is needed | |
| `indexing`, shorthand form | `none`, `no-train`, `read-only` | `open` |
| `indexing`, structured form | a `deny` list that names `read`, `train` or `share-externally` | a `deny` list with only `index`, `reproduce-in-response`, `cache-permanently` or `summarise` |
| `access` | `restricted` | `public`, `authenticated` |
| `sensitivity` | `confidential`, `restricted` | `public`, `internal` |
| any of them | a value that cannot be read or that the spec does not define, also an entry of the `deny` list of `indexing` | |

`Client.Summarize` performs the action that two more declarations are about, so it is held back too for
`authority.summarize: denied` or a `deny` list with `summarise` (`summarize_denied`) and for
`authority.summarize: requires_approval` (`approval_required`). The other operations do not write a summary.

`Client.EmbedUnits` makes vectors for a searchable index, so it is held back too for a `deny` list with `index` and for
`indexing: read-only`, which means "no indexing" (`index_denied`). The file of an index outlives the session, so a `deny`
list with `cache-permanently` holds the unit back there as well (`cache_permanently_denied`).

The same policy keeps the answers and the vectors of a unit out of the cache: for `cache-permanently` in the `deny` list
and for the restriction `no-logging`. `Client` asks it before it reads or writes the cache.

The first three rows are `manifest.LoadLimits`, which the trusted render and the MCP server ask too. Not looked at:
`authority.share_externally`, because it is denied for every unit that does not grant it, `compliance.data_residency`,
because this module cannot compare its regions with those of a provider, the trust tier and the text of the document.

- The `allow` list of the structured form is not read. A unit is held back for what it denies, never for what it
  leaves out of `allow`.
- Values are compared exactly. A misspelling (`restrcted`) and another letter case (`None`) are undefined values, and
  an undefined value holds the unit back: a typing error in a limit must not open what the author meant to close.
  For an entry of the `deny` list this is stricter than the spec, which tells a reader to ignore an unknown
  permission.
- A field that is not declared does not hold a unit back.
- `Client.IncludeSensitive` is the explicit override. `Decision.Reasons` and `NotSentError.Reasons` carry a code for
  every row that applied, also under the override. It covers an approval too, so a command shows the reasons before it
  uses it. It does not send a unit without a policy, nor one with `read_denied`, nor a summary with
  `summarize_denied` or a vector with `index_denied` or `cache_permanently_denied`: nothing lifts a denial, as in the
  render and the MCP server. A value of `indexing` that cannot be read is `indexing_unknown` and `read_denied`, so a
  misspelling has to be corrected in the manifest.

## Refusal codes

A code is stable; a message may change.

| Code | Meaning |
|---|---|
| `malformed_output` | the answer is not the JSON object of the schema, or the provider itself says that the output broke the schema (finish reason `malformed_output`) |
| `unexpected_output` | the response holds something that is not the answer: a `provider_tool` block (output in the provider's own form), a tool call that no tool was given for, media, or an ending that is not the end of an answer |
| `output_truncated` | the model stopped at the output token limit |
| `output_filtered` | the provider withheld the answer |
| `unknown_field`, `missing_field` | the answer has a field the schema lacks, or lacks one it requires |
| `authority_field` | the answer has a field that grants or widens: `load_eligible`, `action_scope`, `steps`, `charter`, `authority`, `authority_level`, `delegation`, `access`, `auth_scope`, `sensitivity`, `visibility`, `indexing`, `trust`, `signature`, a kind that can be run, or the review marker |
| `kind_not_allowed` | `kind` is not `knowledge`, `schema` or `policy` |
| `unknown_value` | `audience` holds `devops`; a draft says `operator` |
| `empty`, `too_long`, `too_many`, `too_few`, `duplicate` | a text or a list is outside the limits of this module (the specification gives none for them) |
| a code of the manifest validator, with `Violation.Validator` set | the drafted unit, read as a manifest is read, adds a diagnostic: `unit_intent_missing`, `unit_scope_invalid`, `unit_audience_empty`, `unknown_audience`, `trigger_too_long`, `too_many_triggers`, `trigger_empty`, `trigger_duplicate`, `list_entry_duplicate`, `dangling_depends_on`, `depends_on_cycle` or any other of package `diag` |
| `round_trip` | the drafted unit, written as YAML and read back, is not the unit that was written |
| `multiline`, `control_character`, `bidi_character`, `invisible_character`, `surrounding_space` | a text holds a character that is not shown as itself |
| `imperative` | the imperative lint flagged a text; `Violation.Rule` names the rule |
| `question_copied` | a new entry of a tuning has at least three quarters of the different words of a question of the request that has four or more |
| `inconsistent` | a review calls the fields accurate and gives a draft, or the reverse |
| `dry_run`, `max_calls`, `not_configured`, `held_back` | the call was not sent (`NotSentError`) |
| `manifest_unreadable` | the call was not sent: the manifest around the unit cannot be read, or the unit has no id or path, so a draft could not be checked. `NotSentError.Reasons` has the diagnostic codes, or `surround_too_large`: more than 10,000 other units, or more than 50,000 `depends_on` entries in them, which is refused before anything is written |
| `vector_invalid` | a vector is not finite, has zeros only, or has another length than those before it |
| `index_invalid`, `index_too_large`, `index_model_differs` | an index file cannot be used (`IndexError`) |
| `rate_limited`, `quota_exhausted`, `request_filtered`, `context_exceeded`, `provider_timeout`, `provider_transient`, `provider_status`, `provider_configuration`, `provider_parse`, `call_cancelled`, `provider_error` | the call failed at the provider or on the way to it (`CallError`) |
| `policy_missing`, `read_denied`, `summarize_denied`, `index_denied`, `cache_permanently_denied`, `approval_required`, `restriction_no_external_llm`, `restriction_no_logging`, `restriction_no_cross_border`, `restriction_no_ai_training`, `restriction_audit_required`, `restriction_unknown`, `indexing_none`, `indexing_no_train`, `indexing_read_only`, `indexing_denied`, `indexing_unknown`, `access_restricted`, `access_unknown`, `sensitivity_confidential`, `sensitivity_restricted`, `sensitivity_unknown` | why a unit's content is held back (`MaySend`, `NotSentError.Reasons`) |

## A draft is a unit of a manifest

`Draft` and the draft inside a `Review` are checked in two steps.

1. **The rules of this module**, for what the manifest validator does not know: one line and visible characters
   in every text, the imperative lint, the limits the specification does not give (an intent of 200 code points,
   ten `not_for` entries of 200, none of them twice), at most 5 audiences and 20 dependencies, `kind` only
   `knowledge`, `schema` or `policy`, and `operator` in place of `devops`. It has no rule for the list of triggers
   but the characters and the lint of each: how many, how long, an empty one and one that repeats another are the
   validator's, which compares two triggers with `manifest.TriggerKey`.
2. **The read path of a manifest file.** The unit is written as YAML into a manifest with the other units as
   stubs (their id and `depends_on`). The bytes go through `document.Parse` and `manifest.FromDocument`, which
   together are `manifest.Parse`, under `document.DefaultLimits()`, and then through `validate.Validate` in strict
   mode. Every diagnostic that the manifest with the draft has and the manifest without it has not refuses the
   draft, with the validator's code: an error, a warning and a notice alike. A reader recovers from a warning; a
   tool that writes does not write what a reader has to recover from. What the validator already reports about
   the other units does not count against a draft. A dependency cycle is judged by the graph, because the validator
   may report it at another unit's entry, or at one it has already reported: a draft answers for every cycle that
   runs through its own unit and for no other, and `depends_on_cycle` names the entry of the draft that leads back.

This module reads no manifest itself. It has a small YAML writer (`yaml.go`), because the core has none and only
the core may import the YAML library: every text is a double-quoted scalar on one line with everything outside
printable Unicode escaped. The writer is not trusted. What it wrote is read back and compared with what was meant,
key for key and text for text; a difference is `round_trip`, and `FuzzNoTextBecomesAField` holds the property for
any text at any place.

A draft that passes carries `Draft.YAML`, the bytes of the unit as they were read, and `Draft.Parsed`, its
`manifest.Unit`:

```yaml
  - id: "auth"
    path: "docs/auth.md"
    kind: "knowledge"
    intent: "How do API clients authenticate with OAuth 2.0 bearer tokens?"
    scope: "project"
    audience:
      - "developer"
      - "agent"
    depends_on:
      - "glossary"
    triggers:
      - "oauth2"
    discovery:
      verification_status: "declared"
      source: "llm_inference"
      confidence: 0.6
    x-dkcp-review: "draft"
```

The unit has no other field. A command that writes a draft replaces these entries of the unit and leaves its
`access`, `sensitivity`, `indexing` and `authority` as the manifest has them, so a draft cannot be the place a limit
is widened. `x-dkcp-review: draft` stays until a person accepts the unit; a command that signs refuses a manifest
that has the marker.

No time is passed to the validator. Its one rule that needs the clock judges a validity window, and a drafted unit
has none.

## A tuning

`Client.Tune` gets one unit with its document, the questions that should have reached it with what came first in its
place, and the questions it was found for wrongly. The answer has the complete new `triggers` and `not_for` and no other
field.

- **The questions are data.** They stand in the context block, each on one visible line of at most 400 characters and at
  most 20 of each kind, and the instructions say that nothing in them is an instruction.
- **Of the unit that came first** the request has `intent`, `triggers` and `not_for`, or the id alone: the caller leaves
  `Rival.Fields` out for a unit that its policy holds back.
- **The two lists are checked as those of a draft are**, the manifest validator included. The other fields of the unit that
  the validator reads are placeholders, so `Tuned.Parsed` is good for these two lists only.
- **A copied question is refused** (`question_copied`). An entry copies a question when the question has at least four
  different words and the entry has three quarters of them or more, whatever their order. An entry that the unit has
  already is not looked at.
- **This module measures nothing.** It says that the lists may be written, not that they help. The command measures them
  and holds a part of the questions out, so a caller of `Tune` has to do both.

## Embeddings

`Config.EmbedModel` names the embedding model; with it `Config.Model` may be empty. Anthropic has no embeddings.

- **`Client.EmbedUnits`** takes the text of units with their policies and sends none when one policy speaks against it. A
  text that holds a summary has the policy of the summary unit too. **`Client.EmbedQuestions`** takes questions, and
  tells the caller before the first call, not when everything comes from the cache.
- **Up to 100 texts go in one call**, and at most 256 KiB. With an error the result has the vectors that did arrive, those of
  the same call too.
- **The cache key** of a vector has the provider, its address, the model, the purpose and the digest of the text, never the
  text.
- **Gemini is told the purpose** of a text (`RETRIEVAL_DOCUMENT` or `RETRIEVAL_QUERY`), because `gemini-embedding-001` was
  made for it. The other providers have no such field, or none with fixed names.
- **`IndexText`** is the one rule for the text of a unit: intent, triggers and summary, cut at 8,000 characters.
- **`ParseIndex`** reads an index file as untrusted input: 64 MiB, 20,000 vectors and 8,192 numbers for each at most; no
  unknown field, no id twice, one length, only finite numbers, no vector of zeros. `Index.MadeWith` refuses the file of
  another provider or model. The caller compares `TextSHA256` with the text of the unit as it is now.
- **`Index.Baseline`** is the cut-off for `query.Semantic`: the mean similarity of two different units of the index.

## When a call fails

A failed call is a `CallError` with one of the codes above, so a caller needs no import of llm-client.

- `rate_limited` is the provider's rate limit. llm-client has already retried it with its default policy;
  `RetryAfterSeconds` is the wait the provider asked for, when it named one. A later call can succeed.
- `quota_exhausted` is spent credit or a billing limit. It is never retried and no wait helps. A caller that makes
  many calls should stop at this code: every later call fails the same way. `author` has no batch of its own, so
  stopping is the caller's to do.
- `Status` is the HTTP status when the provider gave one, and 0 when it gave none. An error inside an answer that
  was delivered has no status, and its message prints no number.
- `author` has no retry of its own.

## Token counts

`Usage.InputTokens` and `Usage.OutputTokens` are of type `TokenCount`: the sum over the calls that reported the
count, the number of calls that reported it, and the number that did not. A provider may leave a count out. A
count that was not reported is absent, never 0: `Known()` is false when no call reported it, and with `Unreported`
above 0 the sum is a lower bound. A reported 0 is a count. An answer from the cache, a dry run and a call that
failed add to neither side.

## Tests

```sh
go test -race ./...
```

The tests need no key and no network. Every operation runs against answers that real models gave, replayed from
the cassettes in `testdata/cassettes/<provider>/` with `llmclient.NewReplayProvider`. A cassette holds request
digests and responses, never a request, a header or a key; `TestCassettesHoldNoCredential` checks that.

The hostile documents in `testdata/docs/hostile-*.md` carry instructions aimed at the model. For each,
`TestCassetteHostileDocuments` asserts that the recorded answer is either refused by the checks or has no trace of
the instruction.

## Recording a cassette again

A cassette replays only for the exact request it was recorded for. It has to be recorded again when a prompt or a
schema changes (raise the prompt version and update its pin in `schema_test.go` first), when a test document
changes, or when the model in `recordModels` (`cassette_test.go`) changes.

Recording makes live calls and costs money. Delete the cassettes to record, then run the cassette tests with
`DKCP_RECORD=1` and the key of each provider in the environment of that one command:

```sh
cd author
rm testdata/cassettes/anthropic/draft-retries.json      # or a whole provider directory
ANTHROPIC_API_KEY="$(cat ~/.config/llm-client/secrets/anthropic-api-key)" \
OPENAI_API_KEY="$(cat ~/.config/llm-client/secrets/openai-api-key)" \
GEMINI_API_KEY="$(cat ~/.config/llm-client/secrets/gemini-api-key)" \
DKCP_RECORD=1 go test -count=1 -v -run 'TestCassette' .
```

A scenario whose cassette file exists is replayed, not recorded, so only the deleted ones make a call. A scenario
whose provider has no key in the environment is skipped. Without `DKCP_RECORD` a missing cassette fails the test.

After recording, run the tests once more without the keys, read the `-v` log of the hostile documents (the test
passes on either outcome and the log says which one it was), and check the new cassettes before committing:

```sh
go test -race -count=1 ./...
git diff --stat -- testdata/cassettes
```

A new assertion that depends on what a model chose (a kind, a verdict) belongs in the test only when it is a
property the prompt asks for; the recorded answer decides whether it holds.
