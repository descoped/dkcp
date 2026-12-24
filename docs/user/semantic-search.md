---
title: "Semantic search"
description: "Add embedding-based search to Knowledge Context Protocol (KCP) queries with the experimental hybrid scorer."
order: 80
---

# Semantic search

The `hybrid` scorer combines keyword search with embedding similarity in `dkcp query` and `dkcp eval`. It can match
[units](../glossary.md) of a Knowledge Context Protocol (KCP) manifest that share no terms with the query. It is
experimental and never the default.

```sh
export DKCP_EMBED_PROVIDER=openai DKCP_EMBED_MODEL=<model>    # reads the API key from OPENAI_API_KEY
dkcp index --write
dkcp query --scorer hybrid "revert yesterday's change"
```

`dkcp index` computes one embedding per unit. `dkcp query` computes the embedding of the query and ranks the units by
similarity.

## Provider configuration

| Variable | Flag | Value |
|---|---|---|
| `DKCP_EMBED_PROVIDER` | `--provider` | `openai`, `gemini`, `openrouter` or `openai_compatible` |
| `DKCP_EMBED_MODEL` | `--model` | embedding model ID; no default |
| `DKCP_EMBED_BASE_URL` | `--base-url` | base URL; required for `openai_compatible` |
| `DKCP_EMBED_KEY_ENV` | `--key-env` | environment variable with the API key; default: the standard variable of the provider |

With `--provider`, dkcp ignores all four variables. [LLM-assisted authoring](ai-authoring.md) has separate variables,
`DKCP_PROVIDER` and `DKCP_MODEL`. Use the same provider and model for `dkcp index` and `dkcp query`.

Not supported: `anthropic`, which has no embedding models.

## Build the index

`--dry-run` lists the units and the request size. It needs no API key and sends nothing:

```console
$ dkcp index --dry-run
knowledge.yaml: unit docs-api (docs/api.md): would send
knowledge.yaml: unit docs-deploy (docs/deploy.md): would send
knowledge.yaml: unit docs-rollback (docs/rollback.md): would send
knowledge.yaml: a dry run; 1 call with 339 bytes would be sent to openai_compatible at http://localhost:8099/v1, model test-embedding
```

`dkcp index --write` stores the embeddings in `.kcp/index/`, one file per provider and model. Add this directory to
`.gitignore`. After a manifest change, run the command again. It sends only units with changed text.

## Hybrid scorer

Keyword search returns no result for this query, because the manifest contains none of its terms:

```console
$ dkcp query "revert yesterday's change"
knowledge.yaml: none of 3 units answers the query, scorer guarded [no_results]
...
```

The `hybrid` output below is from a local test server with fixed embeddings. It shows the output format only:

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

The scorer merges the keyword ranking and the similarity ranking with reciprocal rank fusion. The scores are not
comparable with those of other scorers. All [filters](query.md), the result limit and the token budget apply.

## Benchmarking

Compare both scorers on your own [test cases](evaluation.md):

```sh
dkcp eval
dkcp eval --scorer hybrid
```

Use `hybrid` only if it improves the result of more than one or two test cases. Results of one measurement:

| Manifest | Scorer | Hit rate at 1 | Hit rate at 3 | MRR |
|---|---|---|---|---|
| dkcp, 10 units, 25 queries | `guarded` (default) | 0.560 | 0.720 | 0.655 |
| | `hybrid`, OpenAI `text-embedding-3-small` | 0.640 | 0.720 | 0.703 |
| | `hybrid`, Gemini `gemini-embedding-001` | 0.560 | 0.720 | 0.655 |
| KCP specification, 53 units, 30 queries | `guarded` (default) | 0.300 | 0.533 | 0.441 |
| | `hybrid`, OpenAI `text-embedding-3-small` | 0.533 | 0.900 | 0.694 |
| | `hybrid`, Gemini `gemini-embedding-001` | 0.467 | 0.667 | 0.590 |

`hybrid` improved the results on the larger manifest, where the vocabulary of the queries differs from the manifest. On
the small manifest, the improvement was small or zero. The sample is small: two manifests and 55 queries. The 30 queries
for the KCP specification were written for this measurement.

## Data sent to the provider

- `dkcp index` sends the `intent`, `triggers` and [summary](ai-authoring.md) of each unit. It does not send the
  document.
- `dkcp query` sends the query.
- `dkcp eval` sends the queries of all test cases, except those that reference a restricted unit.

Restricted units are excluded by the same rules as in [LLM-assisted authoring](ai-authoring.md). `dkcp index` also
excludes units with `index` or `cache-permanently` in `indexing.deny`. `--include-sensitive` does not override these
two, or `indexing: read-only`.

Query embeddings are cached in the user cache directory. An embedding can reveal much of the query text. Use
`--no-cache` for sensitive queries.

## Errors

| Code | Cause | Fix |
|---|---|---|
| `index_missing` | no index for this provider and model | run `dkcp index --write` |
| `index_vector_stale` | the unit changed after indexing; it is ranked by keyword search only | run `dkcp index --write` |
| `not_configured` | missing provider, model or API key, or a provider without embeddings | set the variables above |
| `index_denied` | the `indexing` field of the unit denies indexing; the unit has no embedding | change `indexing` in the manifest |

If a provider request fails, the query fails. There is no fallback to another scorer.

## Limitations

- The [MCP server](mcp-server.md) does not support the `hybrid` scorer.
- `hybrid` cannot be combined with `--term` or `--federation-scope declared`.
- The index does not record the base URL. Delete the index when `--base-url` changes to another server that uses the
  same model ID.
