---
title: "Retrieval evaluation"
description: "Measure with dkcp eval whether questions return the right units of a Knowledge Context Protocol (KCP) manifest."
order: 70
---

# Retrieval evaluation

`dkcp eval` runs a list of test questions against a Knowledge Context Protocol (KCP) manifest and reports how often the
right unit comes first. A unit is one entry in the manifest, usually one document. The command uses no AI model.

Write the questions in `.kcp/eval.yaml`, beside `knowledge.yaml`:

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
  misroutes:            2
  unwanted units:       in 1 case

deploy: "How do I deploy to the EU region?"
  came first: docs-rollback (score 23)
  expected:   docs-deploy, place 2 (score 13)
...
```

## Write cases

| Field | Value |
|---|---|
| `id` | required, unique in the file |
| `question` | required |
| `expect` | units that answer the question; one of them is enough |
| `not_expect` | units that must not be in the results |

A case needs `expect`, `not_expect` or both. Use questions that people have asked, in their own words.

## Read the result

Each question runs like [`dkcp query`](query.md) with the same defaults, so only the first five results count. The rank
of a case is the best position of its expected units.

| Metric | Meaning |
|---|---|
| hit rate at 1 | the share of cases with rank 1 |
| hit rate at 3 | the share of cases with rank 1, 2 or 3 |
| mean reciprocal rank | the mean of 1/rank; a case without a rank counts as 0 |
| `misroutes` | the number of cases whose rank is not 1 |
| unwanted units | the number of cases where a `not_expect` unit is in the results |

A case with only `not_expect` counts in the last metric and not in the others.

When a case has the wrong rank, improve `intent`, `triggers` or `not_for` of the two units and run the command again.
[Write a manifest](manifest.md) has advice for each field.

## Fail a build

Set thresholds to use the command in [CI](ci.md):

```console
$ dkcp eval --min-hit-at-1 0.8 --max-unwanted 0
knowledge.yaml: 5 cases from .kcp/eval.yaml, scorer guarded
  hit rate at 1:        0.600 (3 of 5), below the threshold 0.8 [threshold_missed]
...
```

`--min-hit-at-3` is also available. The exit code is 1 when a threshold is missed, and 2 when the evaluation could not
run. Without a threshold, a completed evaluation exits with code 0.

## Generate cases

`dkcp eval generate` uses an AI model to write questions for the units that no case has in `expect`. It uses the same
provider settings, and sends documents by the same rules, as [AI-assisted authoring](ai-authoring.md).

This output is from a local test server with fixed answers:

```console
$ dkcp eval generate docs-rollback
...
  docs-rollback-1: "How do I undo a release?", expect docs-rollback
  docs-rollback-2: "Are database migrations rolled back?", expect docs-rollback
  docs-rollback-not-1: "What is the rate limit of the API?", not_expect docs-rollback
.kcp/eval.yaml: 3 cases, not written; write with --write
...
```

`--write` adds the cases to the end of the file, each marked with `x-dkcp-review: draft`. Read each case and delete the
marker. Generated questions tend to use the words of the document, so the hit rate can be too high.

## Tune the search terms

`dkcp tune` uses an AI model to propose new `triggers` and `not_for` for the units of failed cases. It runs the
evaluation again for each proposal and keeps a proposal only if:

- at least one of the cases that the model saw improves, and
- no case gets a lower rank or a new unwanted unit.

About one case in three is held out: its question is not sent to the model. Check whether the held-out cases improve
too. The other cases improve by design, because the terms were written for them.

```console
$ dkcp tune
...
  tuning part, 4 cases: hit rate at 1 0.500 -> 1.000, at 3 1.000 -> 1.000, mean reciprocal rank 0.750 -> 1.000, unwanted units in 1 -> 1
  held out, 1 case: hit rate at 1 1.000 -> 1.000, at 3 1.000 -> 1.000, mean reciprocal rank 1.000 -> 1.000, unwanted units in 0 -> 0
...
knowledge.yaml: 8 changes, not written; write with --write
```

This output is also from the test server. With `--write`, each changed unit is marked as a draft. Review it, then run
`dkcp accept <unit>`. Run `dkcp draft` and `dkcp review` before `dkcp tune`, because they skip units that are already
marked as drafts.

## Errors

| Code | Cause and fix |
|---|---|
| `file_unreadable` | There is no `.kcp/eval.yaml`. Create it, or name another file with `--eval`. |
| `eval_file_invalid` | The file has an error, so nothing was measured. The line above gives its position. |
| `eval_unit_unknown` | A case names a unit that is not in the manifest. |
| `tune_too_few_cases` | All cases with `expect` are in one of the two parts. Add cases. |

## Limits

- A few questions are weak evidence. One case in five changes the hit rate by 0.2.
- After tuning, test with new questions that were not in the file.
- Manifests that are included through `composition` are evaluated. Those in the `manifests` block are not. See
  [Composition and federation](composition-and-federation.md).
