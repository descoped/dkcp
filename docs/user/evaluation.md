---
title: "Retrieval evaluation"
description: "Measure hit rate and MRR of a Knowledge Context Protocol (KCP) manifest with dkcp eval, and set thresholds in CI."
order: 70
---

# Retrieval evaluation

`dkcp eval` runs test queries against a Knowledge Context Protocol (KCP) manifest and reports hit rate and mean
reciprocal rank (MRR) of the expected [units](../glossary.md). It is deterministic and uses no LLM. Only the
experimental [`hybrid` scorer](semantic-search.md) sends the queries to a provider.

Test cases are in `.kcp/eval.yaml`, relative to the directory of `knowledge.yaml`:

```yaml
cases:
  - id: deploy
    question: "How do I deploy to the EU region?"
    expect: [docs-deploy]
  - id: undo
    question: "How do I undo a release?"
    expect: [docs-rollback]
  - id: token
    question: "Where do I put my API token?"
    expect: [docs-api]
    not_expect: [docs-deploy]
  - id: limit
    question: "How many requests can I send per minute?"
    expect: [docs-api]
  - id: revert
    question: "Can I revert to yesterday's version?"
    expect: [docs-rollback]
```

```console
$ dkcp eval
knowledge.yaml: 5 cases from .kcp/eval.yaml, scorer guarded
  hit rate at 1:        0.600 (3 of 5)
  hit rate at 3:        1.000 (5 of 5)
  mean reciprocal rank: 0.800
  incorrect top result: 2
  unwanted units:       in 1 case

deploy: "How do I deploy to the EU region?"
  top result: docs-rollback (score 23)
  expected:   docs-deploy, rank 2 (score 13)
...
```

## Test cases

| Field | Value |
|---|---|
| `id` | required; unique in the file |
| `question` | required; the query text |
| `expect` | IDs of correct units; one of them in the results is sufficient |
| `not_expect` | IDs of units that must not be in the results |

Each test case requires `expect`, `not_expect` or both. Use real user queries with their original wording.

## Metrics

Each test case runs as a [`dkcp query`](query.md) with the same defaults, so only the top five results count. The rank
of a test case is the best rank of its expected units.

| Metric | Definition |
|---|---|
| hit rate at 1 | share of test cases with rank 1 |
| hit rate at 3 | share of test cases with rank 1, 2 or 3 |
| mean reciprocal rank | mean of 1/rank; 0 for a test case without an expected unit in the results |
| incorrect top result | number of test cases without an expected unit at rank 1, including those with no expected unit in the results |
| unwanted units | number of test cases with a `not_expect` unit in the results |

Test cases with only `not_expect` count only towards unwanted units.

To fix an incorrect result, edit `intent`, `triggers` or `not_for` of the expected unit and of the unit ranked above
it. See [Manifest format](manifest.md).

## CI thresholds

`--min-hit-at-1`, `--min-hit-at-3` and `--max-unwanted` set thresholds for [CI](ci.md):

```console
$ dkcp eval --min-hit-at-1 0.8 --max-unwanted 0
knowledge.yaml: 5 cases from .kcp/eval.yaml, scorer guarded
  hit rate at 1:        0.600 (3 of 5), below the threshold 0.8 [threshold_missed]
...
```

| Exit code | Meaning |
|---|---|
| 0 | the evaluation completed; no threshold is set, or all thresholds are met |
| 1 | a threshold is missed |
| 2 | the evaluation failed |

## Case generation

`dkcp eval generate` uses an LLM to generate test cases for units that are not in the `expect` list of any test case.
Without unit IDs, it skips summaries and units of the kinds `service`, `executable`, `skill` and `playbook`. Provider
configuration and content restrictions are the same as in [LLM-assisted authoring](ai-authoring.md).

The output below is from a local test server with fixed responses:

```console
$ dkcp eval generate docs-rollback
...
  docs-rollback-1: "How do I undo a release?", expect docs-rollback
  docs-rollback-2: "Are database migrations rolled back?", expect docs-rollback
  docs-rollback-not-1: "What is the rate limit of the API?", not_expect docs-rollback
.kcp/eval.yaml: 3 cases, not written; write with --write
...
```

`--write` appends the test cases to the file, each with `x-dkcp-review: draft`. Review each test case and delete the
marker. Generated queries tend to repeat the vocabulary of the document, which can inflate the hit rate.

## Keyword tuning

`dkcp tune` uses an LLM to propose `triggers` and `not_for` for the units of failed test cases. It evaluates each
proposal and keeps it only if both conditions are true:

- At least one test case of the tuning set improves: a better rank or fewer unwanted units.
- No test case gets a lower rank or a new unwanted unit.

About one third of the test cases are held out: their queries are not sent to the LLM. Queries of test cases that
reference a restricted unit are not sent either. The tuning set improves by design. Only an improvement of the held-out
set indicates better retrieval for other queries.

```console
$ dkcp tune
...
  tuning set, 4 cases: hit rate at 1 0.500 -> 1.000, at 3 1.000 -> 1.000, mean reciprocal rank 0.750 -> 1.000, unwanted units in 1 -> 1
  held-out set, 1 case: hit rate at 1 1.000 -> 1.000, at 3 1.000 -> 1.000, mean reciprocal rank 1.000 -> 1.000, unwanted units in 0 -> 0
...
knowledge.yaml: 8 changes, not written; write with --write
```

This output is also from the test server. `--write` marks each changed unit with `x-dkcp-review: draft`. Review the
unit, then run `dkcp accept <unit>`.

Run `dkcp draft` and `dkcp review` before `dkcp tune`. Without unit IDs, both commands skip units with the `draft`
marker.

## Errors

| Code | Cause | Fix |
|---|---|---|
| `file_unreadable` | `.kcp/eval.yaml` does not exist | create it, or set another path with `--eval` |
| `eval_file_invalid` | the file is invalid; no test case ran | fix the errors listed above this message |
| `eval_unit_unknown` | a test case references a unit that is not in the manifest | correct the unit ID |
| `tune_too_few_cases` | the tuning set or the held-out set has no test case with `expect` | add test cases |

## Limitations

- Few test cases give imprecise metrics. With five test cases, each one changes the hit rate by 0.2.
- After tuning, evaluate the manifest with new queries that are not in the file.
- Units included through `composition` are evaluated. Federated manifests in the `manifests` block are not. See
  [Composition and federation](composition-and-federation.md).
