---
title: "AI-assisted authoring"
description: "Generate intent, triggers, not_for and summaries for a Knowledge Context Protocol (KCP) manifest with an AI model."
order: 60
---

# AI-assisted authoring

`dkcp draft`, `dkcp review` and `dkcp summarize` use an AI model to write fields and summaries for a Knowledge Context
Protocol (KCP) manifest. The model reads the document of a unit, which is one entry in `knowledge.yaml`. You review the
result before you accept it.

```console
$ export DKCP_PROVIDER=anthropic DKCP_MODEL=<model>
$ dkcp draft --dry-run
knowledge.yaml: unit docs-api (docs/api.md): would send
knowledge.yaml: unit docs-deploy (docs/deploy.md): would send
knowledge.yaml: unit docs-rollback (docs/rollback.md): would send
knowledge.yaml: a dry run; 3 calls with 16205 bytes would be sent to anthropic, model <model>
```

`--dry-run` needs no API key and sends nothing.

## Configure a provider

There is no default provider. Name one with environment variables or flags:

| Variable | Flag | Value |
|---|---|---|
| `DKCP_PROVIDER` | `--provider` | `openai`, `anthropic`, `gemini`, `openrouter` or `openai_compatible` |
| `DKCP_MODEL` | `--model` | the name of the model |
| `DKCP_BASE_URL` | `--base-url` | the address of the server; required for `openai_compatible` |
| `DKCP_KEY_ENV` | `--key-env` | the name of the variable that holds the API key |

With `--provider`, the four variables are ignored, so give `--model` too.

By default, the API key is read from `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `GEMINI_API_KEY` (or `GOOGLE_API_KEY`) or
`OPENROUTER_API_KEY`. For a local server with an OpenAI-compatible API, use `openai_compatible`:

```sh
export DKCP_PROVIDER=openai_compatible DKCP_BASE_URL=http://localhost:8099/v1 DKCP_MODEL=<model>
```

The examples below ran against a local test server that returns fixed answers. They show the output format, not the
quality of a model.

## Generate fields

`dkcp draft` takes the units that `dkcp init` created and nobody has reviewed, or the units that you name:

```console
$ dkcp draft docs-rollback
dkcp draft: sending 1 document to openai_compatible at http://localhost:8099/v1, model test-model, at most 50 calls
  to send: docs-rollback (docs/rollback.md, 193 bytes)
...
knowledge.yaml: unit docs-rollback: triggers: (none) -> ["rollback","previous version","undo a deployment"] [drafted]
knowledge.yaml: unit docs-rollback: not_for: (none) -> ["Deploying a new version"] [drafted]
...
knowledge.yaml: 5 changes, not written; write with --write
```

The model proposes `intent`, `triggers`, `not_for`, `kind`, `audience`, `scope` and `depends_on`.
[Write a manifest](manifest.md) explains these fields.

1. Run `dkcp draft --write` to write the changes. It uses the cached responses of the first run.
2. Read each unit and correct it. Written units have the marker `x-dkcp-review: draft`.
3. Run `dkcp accept <unit>` to remove the marker.

`dkcp check --strict` fails while a unit has a marker, so [CI](ci.md) can find units that nobody has reviewed.

## Review changed documents

When a document changes, `dkcp sync --write` marks its unit with `x-dkcp-review: changed`. `dkcp review` then checks
whether the fields still describe the document:

- If they do, dkcp changes nothing and prints the `dkcp accept` command to run after you have read the document.
- If they do not, dkcp prints new fields. `--write` writes them as a draft.

```console
$ dkcp review
...
  the model says: The document now also covers a canary deployment.
knowledge.yaml: unit docs-deploy: triggers: ["deploy","release","health check"] -> ["deploy","release","health check","canary"] [drafted]
...
```

## Summarise long documents

`dkcp summarize` writes a summary of each document of 2,000 tokens or more. `--min-tokens` changes the limit, and you
can also name units. One token is estimated as four bytes.

With `--write`, the summary of `docs-deploy` is stored in `.kcp/summaries/docs-deploy.md`. The manifest gets a unit
`docs-deploy-summary`, which has the same access rules as the document and is marked as a draft. A
[query](query.md) with a token budget returns the summary when the document does not fit.

## What is sent

Each request contains the document, up to 24,000 bytes, and the headings of the rest. `draft` and `review` also send the
`id` and `intent` of the other units. dkcp prints the provider and the units before the first request.

A unit is not sent when the manifest restricts it, for example with `sensitivity: confidential`, `access: restricted`,
`indexing: no-train` or a processing restriction such as `no-external-llm`:

```console
$ dkcp draft --dry-run docs-api
knowledge.yaml: unit docs-api (docs/api.md): held back
  the policy in the manifest excludes the content from AI models [sensitivity_confidential]
...
```

`--include-sensitive docs-api` sends the unit anyway. It does not override `read_denied` or `summarize_denied`; for
these, the manifest must change. [Access control](access-control.md) describes the fields.

## Cost and cache

- `--max-calls` limits the number of requests in one run. The default is 50.
- Responses are cached in `dkcp/author` in your user cache directory. `--no-cache` turns the cache off.
- Responses for units with the restriction `no-logging`, or whose `indexing` denies `cache-permanently`, are not cached.

## Errors

| Code | Cause and fix |
|---|---|
| `not_configured` | No provider, model or API key is configured. The message says which one is missing. |
| `max_calls` | The run reached `--max-calls`. Run the command again with a higher limit. |
| `malformed_output` | The response does not follow the required format. Try `--coerce-tool-use` or another model. |
| `provider_transient` | The request failed, for example because the server cannot be reached. Try again later. |
| `draft_field_kept` | The new value would give more access, so it was not written. Edit the field yourself if it is correct. |

A response that fails a check is rejected as a whole, and the unit does not change. Exit code 1 means that at least one
unit was not sent or its response was rejected. Exit code 2 means that the command or a request failed.

## Limits

- A generated `intent` can be wrong. Read the document before you accept the unit.
- The model writes with the words of the document. Add the words that people use to `triggers`, and test them with
  [retrieval evaluation](evaluation.md).
- Writing the manifest makes its signature invalid. [Sign](signing.md) after the review.
