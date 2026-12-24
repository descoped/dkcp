---
title: "LLM-assisted authoring"
description: "Generate unit fields and summaries for a Knowledge Context Protocol (KCP) manifest with an LLM."
order: 60
---

# LLM-assisted authoring

`dkcp draft`, `dkcp review` and `dkcp summarize` generate unit fields and summaries for a Knowledge Context Protocol
(KCP) manifest with an LLM. A generated [unit](../glossary.md) has a review marker until `dkcp accept` removes it.

```console
$ export DKCP_PROVIDER=anthropic DKCP_MODEL=<model>
$ dkcp draft --dry-run
knowledge.yaml: unit docs-api (docs/api.md): would send
knowledge.yaml: unit docs-deploy (docs/deploy.md): would send
knowledge.yaml: unit docs-rollback (docs/rollback.md): would send
knowledge.yaml: a dry run; 3 calls with 16205 bytes would be sent to anthropic, model <model>
```

`--dry-run` requires no API key and sends no data.

## Provider configuration

There is no default provider. Set the provider with environment variables or flags:

| Variable | Flag | Value |
|---|---|---|
| `DKCP_PROVIDER` | `--provider` | `openai`, `anthropic`, `gemini`, `openrouter` or `openai_compatible` |
| `DKCP_MODEL` | `--model` | model ID |
| `DKCP_BASE_URL` | `--base-url` | base URL; required for `openai_compatible` |
| `DKCP_KEY_ENV` | `--key-env` | name of the environment variable with the API key |

With `--provider`, dkcp ignores all four variables. Set `--model` too.

Default API key variables: `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `GEMINI_API_KEY` (or `GOOGLE_API_KEY`) and
`OPENROUTER_API_KEY`. For a local server with an OpenAI-compatible API, use `openai_compatible`:

```sh
export DKCP_PROVIDER=openai_compatible DKCP_BASE_URL=http://localhost:8099/v1 DKCP_MODEL=<model>
```

The examples below use a local test server with fixed responses. They show the output format, not the output quality of
an LLM.

## Draft unit fields

`dkcp draft` generates `intent`, `triggers`, `not_for`, `kind`, `audience`, `scope` and `depends_on`. See [Manifest
format](manifest.md) for these fields. Without arguments, it processes the unreviewed units that `dkcp init` created.
Unit IDs select specific units:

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

1. Run `dkcp draft --write` to write the changes. It uses the cached responses of the first run.
2. Review and correct each unit. Written units have the marker `x-dkcp-review: draft`.
3. Run `dkcp accept <unit>` to remove the marker.

`dkcp check --strict` exits with code 1 while a unit has a review marker. Use it in [CI](ci.md) to detect unreviewed
units.

## Review changed documents

`dkcp sync --write` marks the unit of a changed document with `x-dkcp-review: changed`. `dkcp review` sends the document
and the current fields of these units to the LLM:

- If the fields still match the document, dkcp changes nothing and prints the `dkcp accept` command. Read the document
  before you run it.
- If they do not match, dkcp prints new fields. `--write` writes them as a draft.

```console
$ dkcp review
...
  the model says: The document now also covers a canary deployment.
knowledge.yaml: unit docs-deploy: triggers: ["deploy","release","health check"] -> ["deploy","release","health check","canary"] [drafted]
...
```

## Summary units

`dkcp summarize` generates a summary of each document of at least 2,000 tokens. `--min-tokens` sets another threshold.
Unit IDs select specific units. Token counts are estimates: four bytes per token.

With `--write`, dkcp stores the summary of `docs-deploy` in `.kcp/summaries/docs-deploy.md` and adds the unit
`docs-deploy-summary` to the manifest. The summary unit has the access rules of the document and the marker
`x-dkcp-review: draft`. A [query](query.md) with a token budget returns the summary if the document does not fit.

## Data sent to the provider

Each request contains the first 24,000 bytes of the document. For a longer Markdown document, it also contains the
headings of the rest. `draft` and `review` also send the `id` and `intent` of the other units, without the `intent` of
excluded units. dkcp prints the provider and the units before the first request.

A unit is excluded if the manifest declares any of these, or an invalid value in one of the fields:

- `sensitivity: confidential` or `restricted`
- `access: restricted`
- `indexing: none`, `no-train` or `read-only`, or `read`, `train` or `share-externally` in `indexing.deny`
- any processing restriction, such as `no-external-llm`
- a required approval, or denied read access
- for `dkcp summarize`: `authority.summarize: denied` or `requires_approval`, or `summarise` in `indexing.deny`

```console
$ dkcp draft --dry-run docs-api
knowledge.yaml: unit docs-api (docs/api.md): held back
  the policy in the manifest excludes the content from AI models [sensitivity_confidential]
...
```

`--include-sensitive docs-api` sends the unit anyway. It does not override `read_denied` or `summarize_denied`. For
these, change the manifest. See [Access control](access-control.md) for the fields.

## Cost and caching

- `--max-calls` limits the number of requests per run. Default: 50.
- Responses are cached in `dkcp/author` in the user cache directory. `--no-cache` disables the cache.
- Responses are not cached for units with the restriction `no-logging` or with `cache-permanently` in `indexing.deny`.

## Errors

| Code | Cause | Fix |
|---|---|---|
| `not_configured` | the provider, model or API key is missing | set the value named in the message |
| `max_calls` | the run reached `--max-calls` | run the command again with a higher limit |
| `malformed_output` | the response does not match the required schema | set `--coerce-tool-use` or use another LLM |
| `provider_transient` | the request failed, for example because the server is unreachable | retry later |
| `draft_field_kept` | the generated value would widen access, so it was not written | edit the field manually if the value is correct |

dkcp validates each response and rejects invalid ones as a whole. The unit does not change.

| Exit code | Meaning |
|---|---|
| 0 | all units were processed |
| 1 | a unit was excluded or has an unknown ID, a response was rejected, or the manifest is invalid |
| 2 | the command failed, or a request failed or was not sent; exit code 1 has precedence |

## Limitations

- A generated `intent` can be wrong. Read the document before you accept the unit.
- Generated `triggers` use the vocabulary of the document. Add the terms that users search for, and test them with
  [retrieval evaluation](evaluation.md).
- Writing the manifest invalidates its signature. [Sign](signing.md) it again after the review.
