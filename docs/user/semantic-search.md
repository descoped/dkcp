---
title: "Semantic search"
description: "Add embedding-based search to Knowledge Context Protocol (KCP) queries with the experimental hybrid scorer."
order: 80
---

# Semantic search

The `hybrid` scorer adds semantic search to `dkcp query` and `dkcp eval` for Knowledge Context Protocol (KCP)
manifests. It can find a unit when the question uses other words than the manifest. A unit is one entry in the
manifest, usually one document. The scorer is experimental and never the default.

```sh
export DKCP_EMBED_PROVIDER=openai DKCP_EMBED_MODEL=<model>    # the key is read from OPENAI_API_KEY
dkcp index --write
dkcp query --scorer hybrid "revert yesterday's change"
```

`dkcp index` creates one embedding for each unit. The query creates an embedding for the question and compares them.

## Configure a provider

| Variable | Flag | Value |
|---|---|---|
| `DKCP_EMBED_PROVIDER` | `--provider` | `openai`, `gemini`, `openrouter` or `openai_compatible` |
| `DKCP_EMBED_MODEL` | `--model` | the name of the embedding model |
| `DKCP_EMBED_BASE_URL` | `--base-url` | the address of the server; required for `openai_compatible` |
| `DKCP_EMBED_KEY_ENV` | `--key-env` | the name of the variable that holds the API key |

These variables are separate from `DKCP_PROVIDER` and `DKCP_MODEL`, which [AI-assisted authoring](ai-authoring.md) uses.
Use the same provider and model for `index` and `query`.

Not supported: `anthropic`, which has no embedding models.

## Create the index

```console
$ dkcp index --dry-run
knowledge.yaml: unit docs-api (docs/api.md): would send
knowledge.yaml: unit docs-deploy (docs/deploy.md): would send
knowledge.yaml: unit docs-rollback (docs/rollback.md): would send
knowledge.yaml: a dry run; 1 call with 339 bytes would be sent to openai_compatible at http://localhost:8099/v1, model test-embedding
```

`dkcp index --write` stores the embeddings in `.kcp/index/`. Add this directory to `.gitignore`. Run the command again
after a change to the manifest; it sends only the units whose text changed.

## Query with the hybrid scorer

Keyword search finds nothing here, because no word of the question is in the manifest:

```console
$ dkcp query "revert yesterday's change"
knowledge.yaml: none of 3 units answers the query, scorer guarded [no_results]
...
```

The next output is from a local test server with fixed embeddings. It shows the output format, not the quality of a
model:

```console
$ dkcp query --scorer hybrid "revert yesterday's change"
dkcp query: sending the question to openai_compatible at http://localhost:8099/v1, model test-embedding
...
1. docs-rollback (score 16393442)
   path:          docs/rollback.md
   matched:       semantic
   ranks:         none by words, 1 by similarity (0.949)
   tokens:        49
...
```

The scorer ranks the units by keyword and by similarity, and merges the two rankings with reciprocal rank fusion. Its
scores cannot be compared with those of the other scorers. All [filters](query.md), the limit and the token budget apply
as usual.

## Decide whether to use it

Run your own [test questions](evaluation.md) with both scorers:

```sh
dkcp eval
dkcp eval --scorer hybrid
```

Use `hybrid` only if it is better by more than one or two questions. These are the results of one measurement:

| Manifest | Scorer | Hit rate at 1 | Hit rate at 3 | Mean reciprocal rank |
|---|---|---|---|---|
| dkcp, 10 units, 25 questions | `guarded` (default) | 0.560 | 0.720 | 0.655 |
| | `hybrid`, OpenAI `text-embedding-3-small` | 0.640 | 0.720 | 0.703 |
| | `hybrid`, Gemini `gemini-embedding-001` | 0.560 | 0.720 | 0.655 |
| KCP specification, 53 units, 30 questions | `guarded` (default) | 0.300 | 0.533 | 0.441 |
| | `hybrid`, OpenAI `text-embedding-3-small` | 0.533 | 0.900 | 0.694 |
| | `hybrid`, Gemini `gemini-embedding-001` | 0.467 | 0.667 | 0.590 |

It helped on the larger manifest, where the questions use other words than the units. On the small one it helped little
or not at all. Two manifests and 55 questions are weak evidence, and the 30 questions about the specification were
written for this measurement.

## What is sent

- `dkcp index` sends the `intent`, the `triggers` and the [summary](ai-authoring.md) of each unit, not the document.
- `dkcp query` sends the question. `dkcp eval` sends all questions, except those of cases that name a restricted unit.

Units that the manifest restricts are not sent, by the same rules as for [AI-assisted authoring](ai-authoring.md). A
unit is also excluded when its `indexing` is `read-only` or denies `index` or `cache-permanently`.

The embedding of a question is cached in your user cache directory. Much of a question can be recovered from its
embedding, so use `--no-cache` for a sensitive question.

## Errors

| Code | Cause and fix |
|---|---|
| `index_missing` | There is no index for this provider and model. Run `dkcp index --write`. |
| `index_vector_stale` | A unit changed after the index was created, so only keyword search was used for it. Run `dkcp index --write`. |
| `not_configured` | No provider, model or API key is configured, or the provider has no embeddings. |
| `index_denied` | The manifest does not allow an index of this unit. The unit has no embedding. |

If the provider does not respond, the query fails. It does not use another scorer instead.

## Limits

- The [MCP server](mcp-server.md) does not support the `hybrid` scorer.
- `--term` and `--federation-scope declared` cannot be combined with it.
- The index does not record the server address. Delete it when `--base-url` changes to another server that has a model
  with the same name.
