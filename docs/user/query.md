---
title: "Query"
description: "Find the documents that answer a question with dkcp query: scoring, filters, token budget and JSON output."
order: 30
---

# Query

`dkcp query` ranks the units of a Knowledge Context Protocol (KCP) manifest for a question. It uses keyword search on
the manifest and does not open the documents.

```console
$ dkcp query --max-token-budget 60 "roll back the service"
knowledge.yaml: 1 result from 3 units, scorer guarded
terms: "roll", "back", "the", "service"

1. docs-rollback (score 15)
   path:          docs/rollback.md
   matched:       id, intent, path, trigger
   tokens:        57

budget: 57 of 60 tokens used
left out: 2 over_budget; --show-excluded lists them
```

## Scoring

The question is split into words, and each word is a search term. For each term, a unit gets:

| Match in | Points |
|---|---|
| `triggers` | 5 |
| `intent` | 3 |
| `id`, `path` or `aliases` | 1 |

Common words such as "how" and "the" are search terms too, so an unrelated unit can get a few points. Compare the
scores, not only the positions.

A unit gets half its score when a word of the question is in its `not_for`, and the result shows a caution:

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

`load order` is printed when a result depends on another one. It lists the units in the order to read them.

## Limit the results

| Flag | Effect |
|---|---|
| `--limit <n>` | at most this many results; the default is 5, or no limit with `--max-token-budget` |
| `--max-token-budget <n>` | only units that fit in this many tokens together |
| `--audience <value>` | only units for this audience, such as `agent` |
| `--scope <value>` | only `global`, `project` or `module` |
| `--sensitivity-max <level>` | no unit above this sensitivity level |
| `--has-capability <name>` | no unit that needs a capability the agent does not have |
| `--as-of <date>` | units that are valid on this date; the default is today |
| `--exclude-stale` | no unit that is stale according to its `freshness_policy` |
| `--include-deprecated` | deprecated units too |

`--show-excluded` lists each unit that was left out, with a code for the reason. These filters help to find the right
document. They are not [access control](access-control.md).

## Exact terms

`--term` searches for a term as you wrote it, including spaces. It can be repeated and replaces the question:

```sh
dkcp query --term rollback --term "health check"
```

A question uses the `guarded` scorer, where terms of one or two characters match whole words only. `--term` uses
`baseline`, which follows the text of the specification and matches any part of a word. `--scorer` selects one. The
third, `hybrid`, adds [semantic search](semantic-search.md) and is experimental.

## Use the result in a script

`--json` prints one JSON document with the results, the excluded units and the load order:

```sh
dkcp query --json "how do I undo a deployment?" | jq -r '.results[0].path'
```

| Exit code | Meaning |
|---|---|
| 0 | at least one unit matches |
| 1 | no unit matches |
| 2 | the query could not run, for example because the manifest is invalid |

## Limits

- The result depends on the words in the manifest. A question with other words can miss the right document. Add
  `triggers`, and test with [retrieval evaluation](evaluation.md).
- `dkcp query` does not verify the signature of the manifest. Use [`dkcp verify`](signing.md), or the
  [MCP server](mcp-server.md), which verifies it at startup.
- Units of other projects are searched only with [`--federation-scope declared`](composition-and-federation.md).
