---
title: "Query"
description: "Rank the units of a Knowledge Context Protocol (KCP) manifest with dkcp query: scoring, filters, token budget and JSON."
order: 30
---

# Query

`dkcp query` ranks the [units](../glossary.md) of a Knowledge Context Protocol (KCP) manifest against a query and
returns the best matches. By default, it uses keyword search on the manifest fields and does not read the unit files.

```console
$ dkcp query --max-token-budget 60 "roll back the service"
knowledge.yaml: 1 result from 3 units, scorer guarded
terms: "roll", "back", "the", "service"

1. docs-rollback (score 15)
   path:          docs/rollback.md
   matched:       id, intent, path, trigger
   tokens:        57

budget: 57 of 60 tokens used
excluded: 2 over_budget; --show-excluded lists them
```

## Scoring

The query is split into terms at white space. Punctuation at both ends of a term is removed, and a repeated term counts
once. Matching is case-insensitive. Each term adds to the score of a unit:

| Matching field | Points per term |
|---|---|
| `triggers` | 5 |
| `intent` | 3 |
| `id`, `path` or `aliases` | 1 |

There is no stop word list: "how" and "the" are terms, so an unrelated unit can have a low score. Compare scores, not
only ranks.

If a term matches `not_for`, the score is halved and the result has a `caution`. If the unit also declares
`not_for_strict: true`, it is excluded.

```console
$ dkcp query "how do I undo a deployment?"
...
3. docs-deploy (score 6)
   path:          docs/deploy.md
   matched:       intent
   caution:       not_for match: 'undo'
   tokens:        57
load order: docs-deploy, docs-rollback, docs-api
```

`load order` lists the results with dependencies (`depends_on`) first. It is printed when it differs from the ranking.

`--scorer` selects the ranking algorithm:

| Scorer | Matching |
|---|---|
| `guarded` | default; substring match, but whole words for terms of one or two characters and for `not_for` |
| `baseline` | substring match for all terms, as in the KCP specification; default with `--term` |
| `hybrid` | `guarded` combined with [semantic search](semantic-search.md); experimental |

## Filters and token budget

| Flag | Effect |
|---|---|
| `--limit <n>` | maximum number of results; default: 5, or unlimited with `--max-token-budget` |
| `--max-token-budget <n>` | maximum total tokens of the results |
| `--audience <value>` | only units with this audience, such as `agent` |
| `--scope <value>` | only units with this scope: `global`, `project` or `module` |
| `--kind <kind>` | only units of this `kind`, such as `knowledge` or `skill` |
| `--sensitivity-max <level>` | excludes units above this sensitivity level and units without a known level |
| `--has-capability <name>` | declares a capability of the agent; excludes units that require a capability that is not declared; repeatable |
| `--as-of <date>` | date for the validity check; default: today (UTC) |
| `--exclude-stale` | excludes units that are stale by their `freshness_policy` |
| `--include-deprecated` | includes deprecated units |

A unit without a `token_estimate` counts as 0 tokens. `--on-missing-estimate` changes this.

`--show-excluded` lists the excluded units with a reason code. The filters select relevant units. They do not enforce
[access control](access-control.md).

## Exact term matching

`--term` replaces the query with literal terms, including spaces. It is repeatable and uses the `baseline` scorer by
default:

```sh
dkcp query --term rollback --term "health check"
```

## JSON output

`--json` prints one JSON document with the results, the excluded units and the load order:

```sh
dkcp query --json "how do I undo a deployment?" | jq -r '.results[0].path'
```

| Exit code | Meaning |
|---|---|
| 0 | at least one unit matches |
| 1 | no unit matches |
| 2 | the query failed, for example because of an invalid manifest |

## Limitations

- Keyword search depends on the vocabulary of the manifest. A query with synonyms can miss the correct unit. Add
  `triggers`, and test them with [retrieval evaluation](evaluation.md).
- `dkcp query` does not verify the manifest signature. Use [`dkcp verify`](signing.md), or the
  [MCP server](mcp-server.md), which verifies it at startup.
- Federated manifests are queried only with [`--federation-scope declared`](composition-and-federation.md).
