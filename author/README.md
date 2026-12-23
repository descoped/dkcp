# author

The `author` module is the only part of dkcp that calls a model. It drafts the fields of a KCP unit that
take judgement (`intent`, `triggers`, `not_for`, `kind`, `audience`, `scope`, `depends_on`), reviews them when the
document has changed, writes summaries and writes eval questions. The model client is
[llm-client](https://github.com/descoped/llm-client); there is no interface in front of it.

Nothing in a trust path imports this module, and the module does not know the manifest model: its inputs and
results are plain types that the command maps to and from the manifest.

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
        Policy: author.Policy{Indexing: unitIndexing, Access: unitAccess, Sensitivity: unitSensitivity},
    },
    Others: []author.Other{{ID: "overview", Intent: "What is parcel-api?"}},
})
var refused *author.RefusedError
var notSent *author.NotSentError
switch {
case errors.As(err, &refused):
    // The model's answer failed a check. refused.Violations has the code and the field of each.
case errors.As(err, &notSent):
    // Nothing was sent: the unit's policy holds it back (notSent.Reasons), a dry run, or the call limit.
}
```

The provider and the model are configuration. The API key is read from the provider's usual environment variable
(`ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `GEMINI_API_KEY` or `GOOGLE_API_KEY`, `OPENROUTER_API_KEY`; `Config.KeyEnv`
names another) and handed to llm-client. It is not stored, logged or printed.

## The rules of every model call

| Rule | Where |
|---|---|
| The document is data: one delimited block with its SHA-256, and a system message that says so | `Frame` in `frame.go` |
| At most 24,000 bytes of a document are sent, plus the headings of the rest of a Markdown file | `Frame` |
| The answer is bound by a JSON Schema that OpenAI, Anthropic and Gemini all take | `Schema` in `prompt.go` |
| The answer is decoded strictly and checked; a failed check refuses the whole answer | `check.go`, `RefusedError` |
| A response is an answer or it is refused: every ending and every kind of block is known, and output in a provider's own form (`provider_tool`) is never read | `Client.answer` in `client.go`, `unexpected_output` |
| A response has exactly one answer. With tool coercion it is the input of the one call of the schema's tool; a second call refuses the response, and text beside the call is not read. Without it, it is the text blocks joined in their order, which must be one JSON object; a second object, or text around the object, refuses the response | `Client.answer`, `unexpected_output`, `malformed_output` |
| Every text that would be written to the manifest passes the imperative lint | package `lint` |
| A model never writes a field that grants authority | `Fields` has none; `authority_field` |
| A unit's own `indexing`, `access` and `sensitivity` decide whether it may be sent; every operation asks | `MaySend` in `policy.go`, `Unit.Policy`, `Client.IncludeSensitive` |
| The same request costs nothing the second time. The cache key covers every input of the request digest: content, prompt, model, the project, the other units, the current fields and the request settings | `Cache` and `CacheKey` in `cache.go` |
| A dry run counts the calls and bytes of a batch and sends nothing | `Client.DryRun`, `Client.Usage` |
| A prompt has a version that is part of the request | `prompt.go`, `TestPromptPins` |

## Which units are held back

`MaySend` decides from a unit's `indexing`, `access` and `sensitivity` whether its content may be sent to a model.
The caller passes the effective values: the unit's own, or the manifest's root default. This is the whole rule. A
unit is held back when one or more rows apply:

| Field | Held back for | Not held back for |
|---|---|---|
| `indexing`, shorthand form | `none`, `no-train`, `read-only` | `open` |
| `indexing`, structured form | a `deny` list that names `read`, `train` or `share-externally` | a `deny` list with only `index`, `reproduce-in-response`, `cache-permanently` or `summarise` |
| `access` | `restricted` | `public`, `authenticated` |
| `sensitivity` | `confidential`, `restricted` | `public`, `internal` |
| any of the three | a value the spec does not define: the shorthand of `indexing`, an entry of its `deny` list, `access` or `sensitivity` | |

- The `allow` list of the structured form is not read. A unit is held back for what it denies, never for what it
  leaves out of `allow`.
- Values are compared exactly. A misspelling (`restrcted`) and another letter case (`None`) are undefined values, and
  an undefined value holds the unit back: a typing error in a limit must not open what the author meant to close.
  For an entry of the `deny` list this is stricter than the spec, which tells a reader to ignore an unknown
  permission.
- A field that is not declared does not hold a unit back.
- `Client.IncludeSensitive` is the explicit override. `Decision.Reasons` and `NotSentError.Reasons` carry a code for
  every row that applied, also under the override.

## Refusal codes

A code is stable; a message may change.

| Code | Meaning |
|---|---|
| `malformed_output` | the answer is not the JSON object of the schema, or the provider itself says that the output broke the schema (finish reason `malformed_output`) |
| `unexpected_output` | the response holds something that is not the answer: a `provider_tool` block (output in the provider's own form), a tool call that no tool was given for, media, or an ending that is not the end of an answer |
| `output_truncated` | the model stopped at the output token limit |
| `output_filtered` | the provider withheld the answer |
| `unknown_field`, `missing_field` | the answer has a field the schema lacks, or lacks one it requires |
| `authority_field` | the answer has a field that grants authority (`load_eligible`, `action_scope`, `authority`, `access`, `trust` and the like) |
| `kind_not_allowed` | `kind` is not `knowledge`, `schema` or `policy` |
| `unknown_value` | `audience` or `scope` is outside the spec's list |
| `empty`, `too_long`, `too_many`, `too_few`, `duplicate` | a text or a list is outside its limits |
| `multiline`, `control_character`, `bidi_character`, `invisible_character`, `surrounding_space` | a text holds a character that is not shown as itself |
| `unknown_dependency`, `dependency_cycle` | `depends_on` names an id that was not given, or closes a cycle |
| `imperative` | the imperative lint flagged a text; `Violation.Rule` names the rule |
| `inconsistent` | a review calls the fields accurate and gives a draft, or the reverse |
| `dry_run`, `max_calls`, `not_configured`, `held_back` | the call was not sent (`NotSentError`) |
| `rate_limited`, `quota_exhausted`, `request_filtered`, `context_exceeded`, `provider_timeout`, `provider_transient`, `provider_status`, `provider_configuration`, `provider_parse`, `call_cancelled`, `provider_error` | the call failed at the provider or on the way to it (`CallError`) |
| `indexing_none`, `indexing_no_train`, `indexing_read_only`, `indexing_denied`, `indexing_unknown`, `access_restricted`, `access_unknown`, `sensitivity_confidential`, `sensitivity_restricted`, `sensitivity_unknown` | why a unit's content is held back (`MaySend`, `NotSentError.Reasons`) |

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
