# author

The `author` module contains all LLM calls of dkcp. `Client` has seven operations:

| Method | Result | Command |
|---|---|---|
| `Draft` | `intent`, `triggers`, `not_for`, `kind`, `audience`, `scope` and `depends_on` of a unit | `dkcp draft` |
| `Review` | whether the current fields still match the document, and a new draft if not | `dkcp review` |
| `Summarize` | a summary of the document | `dkcp summarize` |
| `GenerateEval` | test queries that the unit answers, and queries that it does not answer | `dkcp eval generate` |
| `Tune` | new `triggers` and `not_for` for failed test cases | `dkcp tune` |
| `EmbedUnits` | embeddings of unit texts | `dkcp index` |
| `EmbedQuestions` | embeddings of queries | `--scorer hybrid` of `dkcp query` and `dkcp eval` |

The LLM client is [llm-client](https://github.com/descoped/llm-client), used without an abstraction layer. The callers
are `author*.go` and `hybrid.go` in `cmd/dkcp/internal/cli/`. The core module must not import `author`:
`TestCoreImportsNoModel` enforces this. The inputs are plain types that the command fills from the manifest.

## Usage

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
var failed *author.CallError
switch {
case errors.As(err, &refused):
    // The response failed validation. refused.Violations has the code and the field of each violation.
    return err
case errors.As(err, &notSent):
    // Nothing was sent. notSent.Code has the cause, notSent.Reasons the codes behind it.
    return err
case errors.As(err, &failed):
    // The call failed. failed.Code has the cause.
    return err
case err != nil:
    return err
}
// draft.YAML is the unit as an entry of the units list, with x-dkcp-review: draft.
// draft.Parsed is the same unit as a manifest.Unit.
```

`Config` sets the provider and the model; neither has a default. The API key is read from the environment and passed to
llm-client. This module does not store, log or print it.

| Provider | Default API key variable |
|---|---|
| `anthropic` | `ANTHROPIC_API_KEY` |
| `openai` | `OPENAI_API_KEY` |
| `gemini` | `GEMINI_API_KEY` or `GOOGLE_API_KEY` |
| `openrouter` | `OPENROUTER_API_KEY` |
| `openai_compatible` | none; the key is optional |

`Config.KeyEnv` sets another variable.

## Request and response rules

These rules apply to the five operations that generate text. See [Embeddings](#embeddings) for the other two.

**Requests**

| Rule | Implementation |
|---|---|
| The document is untrusted data: one delimited block with its SHA-256, and a system message that declares the block as data | `Frame` in `frame.go` |
| A request contains at most the first 24,000 bytes of a document and, for a Markdown file, up to 200 headings of the rest. Control characters and invisible characters are removed | `Frame` |
| The content policy of the unit is evaluated before each call. A unit without a policy is not sent | `policy.go`, `Unit.Policy` |
| A JSON Schema that OpenAI, Anthropic and Gemini support defines the response | `Schema` in `prompt.go` |
| The prompt version is part of the request | `prompt.go`, `TestPromptPins` |
| Responses are cached. The cache key covers the provider, its base URL and a digest of the whole request: content, prompt, model, project, other units, current fields and request settings. A cached response is validated again | `Cache` and `CacheKey` in `cache.go` |
| A dry run counts calls and bytes, sends nothing and does not read the API key | `Config.DryRun`, `Client.DryRun`, `Client.Usage` |

**Responses**

| Rule | Implementation |
|---|---|
| The response is decoded strictly and validated. One violation rejects the whole response; nothing is repaired | `check.go`, `RefusedError` |
| An unknown finish reason or an unexpected content block rejects the response. `provider_tool` blocks (provider-specific output) are never read | `Client.answer` in `client.go`, `unexpected_output` |
| Without tool coercion, the joined text blocks must be exactly one JSON object. Additional text or a second object rejects the response | `Client.answer`, `malformed_output` |
| With tool coercion, the response is the input of the single call of the schema's tool. A second call rejects the response. Text blocks are ignored | `Client.answer`, `unexpected_output` |
| The imperative lint checks every generated intent, trigger, `not_for` entry, summary and test query | package `lint` |
| A response cannot grant authority. A field that grants or widens access rejects the response | `authority_field`; the type `Fields` has no such field |
| A drafted unit passes the same parser and validator as a manifest file | `offer.go`; see [Draft validation](#draft-validation) |
| Every drafted unit has `x-dkcp-review: draft` | `ReviewMarker`, `Draft.YAML`, `Draft.Parsed` |

## Content policy

`PolicyOf` reads the restrictions of a unit from the manifest, root defaults included. `MaySend` decides whether the
content may be sent to a provider. `MaySummarize` and `MayIndex` add the rules for summaries and embeddings. Only
`PolicyOf` creates a usable `Policy`: the zero value excludes the unit with `policy_missing`. For a unit that is not in
the manifest yet, pass an empty `manifest.Unit`; the root defaults apply to it.

A unit is excluded if at least one row applies:

| Field | Excluded | Allowed |
|---|---|---|
| `authority.read` | `denied`, `requires_approval` | `initiative` |
| `delegation` | `max_depth: 0`, `human_in_the_loop.required: true` | other values |
| `compliance.restrictions` | every restriction, each with its own code; `human-approval-required` has the code `approval_required` | |
| `indexing`, shorthand form | `none`, `no-train`, `read-only` | `open` |
| `indexing`, structured form | `read`, `train` or `share-externally` in `deny` | only `index`, `reproduce-in-response`, `cache-permanently` or `summarise` in `deny` |
| `access` | `restricted` | `public`, `authenticated` |
| `sensitivity`, also from `visibility.default` and `compliance.sensitivity` | `confidential`, `restricted` | `public`, `internal` |
| all of these fields | a value that cannot be parsed or that the specification does not define, including an entry of `indexing.deny` | |

Additional rules per operation:

| Operation | Declaration | Code |
|---|---|---|
| `Summarize` | `authority.summarize: denied`, or `summarise` in `indexing.deny` | `summarize_denied` |
| `Summarize` | `authority.summarize: requires_approval` | `approval_required` |
| `EmbedUnits` | `indexing: read-only` (defined as "no indexing"), or `index` in `indexing.deny` | `index_denied` |
| `EmbedUnits` | `cache-permanently` in `indexing.deny`, because the index is a persistent file | `cache_permanently_denied` |

- **Cache:** responses and embeddings of a unit are not cached if `indexing.deny` contains `cache-permanently` or the
  unit has the restriction `no-logging`.
- **Undeclared fields** do not exclude a unit.
- **`indexing.allow`** is not evaluated. Only `deny` excludes a unit.
- **Exact comparison:** a misspelling (`restrcted`) or different letter case (`None`) is an undefined value and excludes
  the unit. For entries of `indexing.deny` this is stricter than the specification, which tells a reader to ignore
  unknown permissions.
- **Shared rules:** `manifest.LoadLimits` evaluates `authority.read`, `delegation`, `compliance.restrictions`,
  `indexing: none` and `read` in `indexing.deny`. The trusted render and the MCP server use the same function.
- **Not evaluated:** `authority.share_externally`, because it is denied for every unit that does not grant it;
  `compliance.data_residency`, because the module cannot compare its regions with those of a provider; the trust tier;
  the validity period; the text of the document.

### Override

`Client.IncludeSensitive` sends excluded units, including units that require an approval. For `EmbedUnits`, set
`UnitText.IncludeSensitive`. `Decision.Reasons` has the code of every row that applies, also with the override, so that
a command can print the reasons.

The override does not apply to:

- `policy_missing` and `read_denied`
- `summarize_denied`, for summaries
- `index_denied` and `cache_permanently_denied`, for embeddings

The code `read_denied` applies to `authority.read: denied`, `max_depth: 0`, `indexing: none`, `read` in `indexing.deny`,
more than 32 restrictions, and an `indexing` value that cannot be parsed or is undefined (together with
`indexing_unknown`). Correct these values in the manifest.

## Error codes

Codes are stable. Messages may change.

**Rejected responses** (`RefusedError`, one `Violation` per failed check):

| Code | Cause |
|---|---|
| `malformed_output` | the response is not the JSON object of the schema or exceeds 256 KiB, or the provider reports output that violates the schema (finish reason `malformed_output`) |
| `unexpected_output` | the response contains a `provider_tool` block, media or a tool call that was not requested, or has an unexpected finish reason |
| `output_truncated` | the output token limit was reached |
| `output_filtered` | the provider withheld the response |
| `unknown_field`, `missing_field` | a field is not in the schema, or a required field is missing |
| `authority_field` | the response has a field that grants or widens access: `load_eligible`, `action_scope`, `steps`, `charter`, `authority`, `authority_level`, `delegation`, `access`, `auth_scope`, `sensitivity`, `visibility`, `indexing`, `trust`, `signature`, `skill`, `playbook`, `service`, `executable` or the review marker |
| `kind_not_allowed` | `kind` is not `knowledge`, `schema` or `policy` |
| `unknown_value` | `audience` contains `devops`; a draft uses `operator` |
| `empty`, `too_long`, `too_many`, `too_few`, `duplicate` | a text or a list violates a limit of this module; the specification defines no limit for these |
| `multiline`, `control_character`, `bidi_character`, `invisible_character`, `surrounding_space` | a text contains a line break, a control, bidirectional or invisible character, or leading or trailing white space |
| `imperative` | the imperative lint flagged a text; `Violation.Rule` has the name of the rule |
| `inconsistent` | a review reports accurate fields and contains a draft, or reports inaccurate fields without a draft |
| `question_copied` | a new entry of `Tune` copies a test query; see [Tuning](#tuning) |
| `round_trip` | the drafted unit differs after it is written as YAML and parsed |
| a validator code, with `Violation.Validator` set | the drafted unit adds a diagnostic: `unit_intent_missing`, `unit_scope_invalid`, `unit_audience_empty`, `unknown_audience`, `trigger_too_long`, `too_many_triggers`, `trigger_empty`, `trigger_duplicate`, `list_entry_duplicate`, `dangling_depends_on`, `depends_on_cycle` or another code of package `diag` |
| `vector_invalid` | an embedding contains a non-finite number or only zeros, or has more than 8,192 dimensions or a different length than earlier ones; or the number of embeddings differs from the number of texts |

**Calls that were not sent** (`NotSentError`):

| Code | Cause |
|---|---|
| `dry_run` | dry-run mode is set |
| `max_calls` | the limit `Client.MaxCalls` is reached |
| `not_configured` | the provider, the model, the API key or the reasoning effort is missing or invalid, or the provider does not support the operation |
| `held_back` | the content policy excludes the unit; `Reasons` has the codes |
| `manifest_unreadable` | the unit has no `id` or `path`, or its manifest cannot be parsed, so a draft cannot be validated. `Reasons` has the diagnostic codes, `round_trip` or `surround_too_large` |
| `provider_configuration` | a text to embed is empty or exceeds 256 KiB |

`surround_too_large`: the manifest has more than 10,000 other units, or more than 50,000 `depends_on` entries in them.
The limits are checked before any YAML is written.

**Reasons of the content policy** (`Decision.Reasons`, `NotSentError.Reasons`): `policy_missing`, `read_denied`,
`summarize_denied`, `index_denied`, `cache_permanently_denied`, `approval_required`, `restriction_no_external_llm`,
`restriction_no_logging`, `restriction_no_cross_border`, `restriction_no_ai_training`, `restriction_audit_required`,
`restriction_unknown`, `indexing_none`, `indexing_no_train`, `indexing_read_only`, `indexing_denied`,
`indexing_unknown`, `access_restricted`, `access_unknown`, `sensitivity_confidential`, `sensitivity_restricted`,
`sensitivity_unknown`.

**Failed calls** (`CallError`): `rate_limited`, `quota_exhausted`, `request_filtered`, `context_exceeded`,
`provider_timeout`, `provider_transient`, `provider_status`, `provider_configuration`, `provider_parse`,
`call_cancelled`, `provider_error`. See [Provider errors](#provider-errors).

**Index files** (`IndexError`): `index_invalid`, `index_too_large`, `index_model_differs`.

## Draft validation

`Draft`, and the draft in a `Review`, are validated in two steps.

**1. Module rules**, for checks that the manifest validator does not have:

- `intent`: one line, at most 200 code points
- `not_for`: at most 10 entries of 200 code points each, without duplicates
- `audience`: at most 5 entries; `operator` instead of `devops`
- `depends_on`: at most 20 entries
- `kind`: `knowledge`, `schema` or `policy`
- `intent`, `triggers` and `not_for`: visible characters only, and the imperative lint

The validator checks the number, length, empty entries and duplicates of `triggers`. It compares triggers with
`manifest.TriggerKey`.

**2. Manifest parser and validator.** The module writes a manifest with the drafted unit and stubs of the other units
(`id` and `depends_on`). It parses the bytes with `document.Parse` and `manifest.FromDocument` under
`document.DefaultLimits()`, and runs `validate.Validate` in strict mode.

- Every diagnostic that the draft adds rejects it, with the validator's code and at any severity: error, warning or
  notice. Existing diagnostics of the other units are ignored.
- Dependency cycles are detected in the graph, because the validator can report a cycle at another unit. A draft is
  rejected for every cycle that contains its own unit. `depends_on_cycle` refers to the entry of the draft that closes
  the cycle.
- The validator gets no time. Only validity windows need one, and a drafted unit has none.

**YAML writer.** `yaml.go` writes each text as a double-quoted scalar on one line and escapes everything except
printable Unicode. The core has no YAML writer, and only the core may import the YAML library. The parsed result is
compared with the input, key by key; a difference is `round_trip`. `FuzzNoTextBecomesAField` tests that no text can
become a field.

`Draft.YAML` has the bytes that were parsed, and `Draft.Parsed` the `manifest.Unit`:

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

The unit has no other fields. A command that writes a draft replaces only these entries and keeps `access`,
`sensitivity`, `indexing` and `authority` of the manifest, so a draft cannot widen access. `dkcp accept` removes
`x-dkcp-review` after the review. `dkcp sign` rejects a manifest with the marker unless `--allow-unreviewed` is set.

## Tuning

The input of `Client.Tune` is one unit with its document, the queries that did not return the unit first, the unit that
was ranked first instead, and the queries that returned the unit incorrectly. The response contains the complete new
`triggers` and `not_for`, and no other field.

- **Queries are untrusted data.** They are in the context block, one line per query: at most 400 characters per query
  and 20 queries of each type.
- **Units ranked first instead:** the request has `intent`, `triggers` and `not_for` of at most 10 such units, and only
  the ID of the others. If the content policy excludes a unit, the caller sets `Rival.Fields` to nil and only the ID is
  sent.
- **Validation:** the rules for `triggers` and `not_for` in [Draft validation](#draft-validation) apply. The other
  fields of `Tuned.Parsed` are placeholders.
- **Copied queries:** an entry is rejected with `question_copied` if it contains at least three quarters of the distinct
  words of a query with four or more distinct words, in any order. Existing entries of the unit are exempt.
- **No evaluation:** `Tune` does not measure retrieval. The caller must evaluate the proposal and keep a held-out set of
  test cases that it does not send.

## Embeddings

`Config.EmbedModel` sets the embedding model. `Config.Model` is then optional. Anthropic does not provide embeddings.

- **`Client.EmbedUnits`** takes unit texts with their policies. If one policy excludes a text, nothing is sent. A text
  with a summary also needs the policy of the summary unit.
- **`Client.EmbedQuestions`** takes queries. The optional callback runs once before the first call, and not in a dry run
  or if all embeddings are cached.
- **Batches:** at most 100 texts and 256 KiB per call. On an error, the result contains the embeddings that were
  received. An invalid embedding does not affect the others of its batch.
- **Cache key:** provider, base URL, model, input type and the digest of the text, not the text.
- **Input type:** Gemini gets `RETRIEVAL_DOCUMENT` or `RETRIEVAL_QUERY`, which `gemini-embedding-001` supports. The
  other providers have no such field, or none with fixed values.
- **`IndexText`** builds the text of a unit from intent, triggers and summary, truncated at 8,000 characters.
- **`ParseIndex`** parses an index file as untrusted input. Limits: 64 MiB, 20,000 embeddings and 8,192 dimensions. It
  rejects unknown fields, duplicate IDs, different lengths, non-finite numbers and embeddings with only zeros.
- **`Index.MadeWith`** rejects an index of another provider or model. The caller compares `TextSHA256` with the digest
  of the current text.
- **`Index.Baseline`** returns the similarity cut-off for `query.Semantic`: the mean similarity between two units of the
  index.

## Provider errors

A failed call returns a `CallError` with a code of this module, so callers do not import llm-client.

- **Retries:** llm-client retries with its default policy. This module adds no retries.
- **`rate_limited`:** the rate limit still applies after the retries. `RetryAfterSeconds` has the wait time from the
  provider, or nil. A later call can succeed.
- **`quota_exhausted`:** the credit or billing limit is reached. The call is not retried, and later calls fail in the
  same way. A caller with many calls must stop at this code.
- **`Status`:** the HTTP status, or 0 if there is none, for example for an error in the body of a successful response.

## Token usage

`Usage.InputTokens` and `Usage.OutputTokens` have the type `TokenCount`:

| Field | Meaning |
|---|---|
| `Sum` | total of the reported counts |
| `Reported` | number of calls with a reported count |
| `Unreported` | number of calls without one |

A count that the provider did not report is absent, not 0. `Known()` is false if no call reported a count. If
`Unreported` is above 0, `Sum` is a lower bound. Cached responses, dry runs and failed calls are not counted.

## Tests

```sh
go test -race ./...
```

The tests need no API key and no network. The five text operations run against recorded LLM responses from
`testdata/cassettes/<provider>/`, replayed with `llmclient.NewReplayProvider`. The embedding tests use a fake provider.
A cassette contains request digests and responses, but no requests, headers or keys. `TestCassettesHoldNoCredential`
checks this.

`testdata/docs/hostile-*.md` contain prompt injections. For each file, `TestCassetteHostileDocuments` asserts that the
recorded response is rejected or contains no trace of the injected instruction.

## Recording cassettes

A cassette matches only the exact request that it was recorded for. Record it again after a change to:

- a prompt or a schema; first raise the prompt version and update its pin in `schema_test.go`
- a test document
- a model in `recordModels` (`cassette_test.go`)

Recording sends requests to the providers and costs money. Delete the cassettes to replace, then run the cassette tests
with `DKCP_RECORD=1` and the API keys in the environment of that command:

```sh
cd author
rm testdata/cassettes/anthropic/draft-retries.json      # or a whole provider directory
ANTHROPIC_API_KEY="$(cat ~/.config/llm-client/secrets/anthropic-api-key)" \
OPENAI_API_KEY="$(cat ~/.config/llm-client/secrets/openai-api-key)" \
GEMINI_API_KEY="$(cat ~/.config/llm-client/secrets/gemini-api-key)" \
DKCP_RECORD=1 go test -count=1 -v -run 'TestCassette' .
```

Existing cassettes are replayed, so only deleted ones cause calls. A missing cassette is skipped if its provider has no
API key in the environment. Without `DKCP_RECORD`, a missing cassette fails the test.

After recording:

1. Read the `-v` log of the hostile documents. The test passes for both outcomes, and the log has the actual one.
2. Run the tests without the API keys.
3. Review the new cassettes before the commit.

```sh
go test -race -count=1 ./...
git diff --stat -- testdata/cassettes
```

Add an assertion on a value that the LLM selects, such as `kind` or `accurate`, only if the prompt requires that value.
