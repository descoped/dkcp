# Query fixtures

Fixtures for the query engine of SPEC §15: scoring, the predicates, `not_for`, temporal filtering, budget selection
and the limit. Upstream's suite has none ([finding C1](../../../docs/spec-findings.md)). Each case pins one rule of
the baseline that [`docs/spec-findings.md`](../../../docs/spec-findings.md) proposes (findings Q1 to Q11), and says
where the spec's own text or examples give a different answer.

Every expected value was derived by hand from a stated rule, and the derivation is in the file. No KCP
implementation produced any of them.

## A case

One directory per case, `query/<name>/`, with three files.

### `knowledge.yaml`

A small, valid manifest. Units are named `alpha`, `bravo`, ... unless the case is about ids.

### `request.json`

The request of SPEC §15.2 with the same field names, and two more fields:

| Field | Meaning |
|---|---|
| `terms`, `audience`, `scope`, `sensitivity_max`, `max_token_budget`, `include_summaries`, `exclude_deprecated`, `has_capabilities`, `exclude_stale`, `as_of`, `include_all_temporal` | As in SPEC §15.2. A field that is absent has its default. |
| `now` | The evaluation time, an RFC 3339 instant in UTC. Always present. "Today" is its UTC date. The engine never reads a clock. |
| `limit` | The top-N limit. Absent means the default (5). `0` means no cap. |

`federation_scope` is never set: every case is local.

### `expected.json`

| Key | Meaning |
|---|---|
| `results` | The results in order. Each has `unit_id`, `score` and `match_reason`, plus `caution` and `substituted_for` when they apply. |
| `excluded` | One `{unit_id, code}` for every unit of the manifest that is not in `results`, in declaration order. |
| `budget_exact` | Present when the request sets `max_token_budget`. `false` when a unit was taken that declares neither `token_estimate` nor `size_bytes`. |
| `error` | The error code when the request must fail. Then there is no `results` and no `excluded`. |
| `_finding` | The findings the case pins. |
| `_derivation` | The arithmetic and the reason for every score and every exclusion, in plain words. |
| `_spec_differs` | Where the spec gives another answer: a list of `{line, quote, difference}`, with `line` as `SPEC.md:n` at tag `v0.34.0`. |
| `_open` | `true` when the findings and the design do not settle the case. The `_note` says what was chosen and why. |
| `_note` | Anything else worth knowing. |

Keys that start with `_` are for readers. A runner ignores them.

**Result fields.**

- `match_reason` is the set of places a term was found: `trigger`, `intent`, `id`, `path`, `alias`. It is written
  sorted, and is `[]` when the request has no terms.
- `caution` is `not_for match: '<entry>'`, with the first matching `not_for` entry as written in the manifest. This
  is the form of the example at `SPEC.md:4394`.
- `substituted_for` is the id of the unit a summary replaced. The result then has the summary's `unit_id` and the
  original's `score` and `match_reason`.

**Exclusion codes.** A unit gets the code of the first step of the pipeline that removes it.

| Code | Step | The unit was left out because |
|---|---|---|
| `audience` | predicate | its `audience` does not include the request's |
| `scope` | predicate | its `scope` is not the request's |
| `deprecated` | predicate | it is deprecated and `exclude_deprecated` is true |
| `sensitivity` | predicate | its sensitivity is above `sensitivity_max` |
| `sensitivity_unknown` | predicate | it has no sensitivity and `sensitivity_max` is set |
| `capabilities` | predicate | it requires a capability that `has_capabilities` lacks |
| `stale` | predicate | it is stale and `exclude_stale` is true |
| `outside_validity` | predicate | the evaluation date is outside its validity window |
| `no_match` | score | terms were given and it scored 0 |
| `not_for_strict` | `not_for` | a `not_for` entry matched and `not_for_strict` is true |
| `superseded` | supersession | its `superseded_by` successor is a candidate |
| `over_budget` | budget | it did not fit the remaining budget; this includes a unit replaced by its summary |
| `limit` | cap | it ranked below the limit |

The design names `audience`, `deprecated`, `stale`, `not_for_strict`, `outside_validity`, `superseded`,
`over_budget` and `sensitivity_unknown`. This suite adds `scope`, `sensitivity`, `capabilities`, `no_match` and
`limit`.

The predicates commute, so their order is not specified (rule R5). No case therefore has a unit that fails two
predicates: its code would depend on an order nobody fixed.

## What a runner compares

1. If `error` is present: the request fails with that code. Nothing else is compared.
2. `results`: the same units in the same order, each with the same `score` and the same set of `match_reason`.
   `caution` and `substituted_for` are equal when expected, and absent or null when not.
3. `excluded`: the same set of `{unit_id, code}` pairs. Every unit of the manifest is in `results` under its own id
   or in `excluded`, never both and never neither.
4. `budget_exact`: equal when present.

## The baseline in one page

Terms are taken as given and never split into words. An empty term and a repeated term are dropped.
All matching is "the field contains the term", on text normalised to NFC and folded with Unicode simple case
folding, the same in every locale.

1. **Predicates**, in any order: audience, scope, deprecated, sensitivity, capabilities, staleness, validity window.
2. **Score**, per term: +5 if any trigger contains it, +3 if the intent contains it, +1 if the id, the path or an
   alias contains it. At most 9 per term. With terms given, a unit that scores 0 is left out. Without terms every
   unit matches with score 0.
3. **`not_for`**: when an entry contains a term, a strict unit is left out; any other unit gets the score
   `max(1, floor(score / 2))` and a `caution`. A root-level `not_for` changes nothing.
4. **Supersession**: a unit whose `superseded_by` names a unit that is still a candidate is left out. Skipped under
   `include_all_temporal`.
5. **Sort**: score, highest first; at equal score a unit without a `caution` before a unit with one
   (`SPEC.md:4379-4380`); remaining ties in declaration order.
6. **Budget**, when `max_token_budget` is set: walk the whole sorted list. A unit is taken when its cost fits what
   is left. Otherwise its `summary_unit` is taken in its place, when `include_summaries` is true and the summary
   exists, passed the predicates, is not already taken and fits. Otherwise the unit is skipped. The cost is
   `token_estimate`; without it `size_bytes / 4` rounded up; without both 0.
7. **Cap** at `limit`. The default of 5 applies only when no budget is set.

Dates: all evaluation is in UTC. A date is the whole UTC day and a datetime is an instant; bounds are inclusive. A
unit is valid when its window and the evaluation day intersect. A unit is stale when the whole days from
`validated` to today exceed `max_age_days`.

## The cases

| Prefix | What | Findings |
|---|---|---|
| `score-` | The scoring table, matching, order, the limit | Q1, Q2, Q10 |
| `spec-` | The worked examples of SPEC §15.10.1 to §15.10.3 and §15.11, reconstructed | Q1, Q5, Q9 |
| `filter-` | The predicates | Q6, Q7, Q8, Q11, P1, P3 |
| `not-for-` | `not_for` and `not_for_strict` | Q9 |
| `temporal-` | Validity windows, `as_of`, `include_all_temporal`, supersession | Q6, Q7, Q10 |
| `budget-` | Budget selection and summary substitution | Q4, Q5 |
| `pipeline-`, `duplicate-` | The exclusion code rule; a duplicate unit id | Q6, P5 |

The open cases and what each one chose are listed in
[`docs/findings-inbox/fixtures.md`](../../../docs/findings-inbox/fixtures.md).
