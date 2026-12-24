# 12. Budget selection

| | |
|---|---|
| Register ids | Q4, Q5 |
| Priority | 1 (Q4), 2 (Q5) |
| Sections of SPEC.md | §15.2, §15.3, §15.4 (Top-N), §15.5 |
| Breaks a valid manifest | No |
| Breaks an implementation | No reference tool implements a budget, so none changes behaviour it has |
| Adoption | Minor version |

## 1. Summary

§15.5 selects units under a token budget in four lines. It says a unit with no estimate costs nothing and is
always included, which defeats the purpose of a budget. It leaves open when the walk stops, how the limit of five
relates to the budget, and what happens when a summary unit is missing or already returned. This proposal
replaces §15.5 with a complete algorithm and makes an unknown cost visible in the response.

## 2. Problem

`SPEC.md:4145-4155`

```text
When `max_token_budget` is set, the scorer MUST apply the following algorithm after scoring:

1. Sort candidates by score (descending).
2. Walk the sorted list. For each candidate unit:
   a. If `hints.token_estimate` fits in the remaining budget, include it and decrement the budget.
   b. If `include_summaries: true` and the unit has `hints.summary_unit`, check whether the summary unit's `token_estimate` fits. If so, include the summary unit (not the original) and decrement the budget accordingly.
   c. Otherwise, skip the unit.
3. Stop when the budget is exhausted or all candidates have been evaluated.

Units without `hints.token_estimate` are treated as having an estimate of 0 — they are always
included, since their cost is unknown and presumed small.
```

**A unit of unknown size passes every budget.** The cost is "presumed small", which is a guess. `hints.size_bytes`
exists for the case where no token count is known (`SPEC.md:2581`: "Model-agnostic; useful for non-text assets
(PDFs, images, audio)") and §15.5 does not use it. The caller cannot see that a returned unit had no estimate.

**Step 3 and the last paragraph disagree.** Step 3 stops the walk "when the budget is exhausted". The last
paragraph says a unit without an estimate is "always included". A unit of cost 0 that comes after the budget is
exhausted is included only if the walk continues.

**Step 2b has no conditions on the summary unit.** Not stated: a `summary_unit` that names no unit; a summary
unit that is already in the results; a summary unit that the request's own filters exclude (another audience, a
sensitivity above `sensitivity_max`); the score and `match_reason` of a substituted result. The example in
§15.10.1 gives the substituted result the original's score and reason (`SPEC.md:4268-4273`), and the response has
no field that names the original.

**The limit.**

`SPEC.md:4138-4139`

```text
**Top-N:** Implementations SHOULD return the top 5 results by default. The limit MAY be
configurable by the caller.
```

Whether the limit of five is applied before or after the budget walk is not stated. Applied before, a budget of
100,000 tokens never returns more than five units.

**A budget of 0** is not mentioned. It can be read as "no budget" or as the smallest budget.

**No reference tool implements a budget.** The CLI and the TypeScript bridge return the same results with and
without `max_token_budget`, and the bridge accepts the field without an error
(`docs/findings-inbox/interop.md`, Q4; `testdata/interop/queries/probe-budget`). So the text has no implementation
to agree or disagree with.

## 3. Proposed text

### Change A. §15.5

**Before** (`SPEC.md:4145-4155`):

```text
When `max_token_budget` is set, the scorer MUST apply the following algorithm after scoring:

1. Sort candidates by score (descending).
2. Walk the sorted list. For each candidate unit:
   a. If `hints.token_estimate` fits in the remaining budget, include it and decrement the budget.
   b. If `include_summaries: true` and the unit has `hints.summary_unit`, check whether the summary unit's `token_estimate` fits. If so, include the summary unit (not the original) and decrement the budget accordingly.
   c. Otherwise, skip the unit.
3. Stop when the budget is exhausted or all candidates have been evaluated.

Units without `hints.token_estimate` are treated as having an estimate of 0 — they are always
included, since their cost is unknown and presumed small.
```

**After:**

```text
When `max_token_budget` is set, a query processor MUST select results as follows, after
sorting (§15.4). A budget of 0 is a budget, not the absence of one.

**Cost.** The cost of a unit is:

1. `hints.token_estimate`, if declared;
2. otherwise `hints.size_bytes` divided by 4, rounded up, if declared;
3. otherwise unknown.

A unit of unknown cost is handled by the request field `on_missing_estimate`:

- `include` (default): the unit costs 0, and the response carries `budget_exact: false` if
  such a unit is among the results.
- `exclude`: the unit is skipped.

**Selection.** Walk the whole sorted list of candidates, in order. For each candidate:

a. If its cost fits in the remaining budget, take it and subtract its cost.
b. Otherwise, if `include_summaries` is `true` and the candidate declares
   `hints.summary_unit`, take the summary unit in its place when all of these hold: the
   summary unit exists in the manifest; it passes the filters of the request (§15.2); it has
   not been taken already; and its cost fits in the remaining budget. Subtract its cost.
c. Otherwise skip the candidate.

The walk does not stop when a candidate does not fit: a later, smaller candidate is still
taken.

**A substituted result** has the summary unit's `unit_id`, `path` and `token_estimate`, the
original's `score` and `match_reason`, and `substituted_for` with the original's `id`. It
takes the original's place in the order. A unit is returned at most once: a summary unit that
was taken as a substitute is not returned again as a candidate of its own.

The response carries `budget_exact` (boolean) whenever `max_token_budget` is set.
```

### Change B. The limit

**Before** (`SPEC.md:4138-4139`):

```text
**Top-N:** Implementations SHOULD return the top 5 results by default. The limit MAY be
configurable by the caller.
```

**After:**

```text
**Limit:** The request field `limit` caps the number of results; `0` means no cap. When
`limit` is absent and no `max_token_budget` is set, a query processor returns the top 5
results. When `max_token_budget` is set, the budget is the limit: no default cap applies. A
`limit` the caller sets is applied after budget selection (§15.5).
```

### Change C. The request and response tables

**Before** (`SPEC.md:4078-4079`):

```text
| `max_token_budget` | `integer` | absent | Maximum total `hints.token_estimate` across all returned results. |
| `include_summaries` | `boolean` | `true` | When `true` and `max_token_budget` is set, substitute `summary_unit` for units that exceed the remaining budget. |
```

**After:**

```text
| `max_token_budget` | `integer` | absent | Maximum total cost (§15.5) of the returned results. `0` is a budget of zero. |
| `include_summaries` | `boolean` | `true` | When `true` and `max_token_budget` is set, substitute `summary_unit` for units that exceed the remaining budget (§15.5). |
| `on_missing_estimate` | `string` | `include` | What to do, under a budget, with a unit that declares neither `hints.token_estimate` nor `hints.size_bytes`: `include` (cost 0, `budget_exact: false`) or `exclude`. |
| `limit` | `integer` | absent | Maximum number of results. `0` means no cap. See §15.4. |
```

Add to the response field table (after `SPEC.md:4117`):

```text
| `substituted_for` | `string` or `null` | The `id` of the unit this summary unit replaced under a budget (§15.5). Absent/`null` otherwise. |
```

and below the table: "`budget_exact` (`boolean`, response level): present when the request sets
`max_token_budget`; `false` when a result was taken at an unknown cost."

A line is added to the §7 warnings (`SPEC.md:3665-3693`): "A unit that declares neither `hints.token_estimate`
nor `hints.size_bytes`".

## 4. Conformance

- **Upstream fixtures.** None covers a budget. `conformance/upstream/fixtures/level2/invalid-summary-unit-missing`
  (a dangling `summary_unit` is valid with a warning) agrees. None changes verdict.
- **Proposed fixtures that pin the new text**, in `conformance/proposed/query/`:

  | Rule | Cases |
  |---|---|
  | Cost: estimate, then bytes rounded up, then 0 | `budget-token-estimate-before-size-bytes`, `budget-size-bytes-rounded-up`, `budget-no-estimate-costs-zero` |
  | `on_missing_estimate: exclude` | `budget-missing-estimate-excluded` |
  | The walk continues past a unit that does not fit | `budget-skip-then-take-smaller`, `budget-walk-in-score-order`, `budget-everything-fits` |
  | Substitution | `budget-summary-substitution`, `budget-summary-keeps-rank`, `budget-include-summaries-false` |
  | Conditions on the summary unit | `budget-summary-dangling`, `budget-summary-too-large`, `budget-summary-already-in-results`, `budget-summary-is-later-candidate`, `budget-summary-fails-predicate` |
  | Budget 0 | `budget-zero`, `budget-zero-no-estimate` |
  | The limit | `budget-no-default-limit`, `budget-with-limit`, `score-limit-zero-no-cap` |
  | The example of §15.10.1 | `spec-15-10-1-budget-summary` |

  Cases that the current text does not settle are marked open in the suite.
- **What changes with the proposal.** dkcp follows the current text by default, so a unit with `size_bytes` alone
  costs 0 (`budget-size-bytes-is-not-an-estimate`). It counts the bytes only when the request has
  `on_missing_estimate: size_bytes`, as `budget-size-bytes-rounded-up` does. With the text proposed here the count by
  bytes is the default, the first case changes its expected values, and the second drops the field.
- **Needed.** No case for a summary unit of unknown cost, nor for a summary unit that has a summary unit (one step is followed).

## 5. Compatibility

- **Manifests.** None changes validity. A manifest whose large units have no estimate gets a new warning.
- **Query processor.** The reference CLI and TypeScript bridge implement no budget, so they add the algorithm.
  Their limit of five stays as it is for requests without a budget.
- **Callers.** For a unit that declares neither figure the default `on_missing_estimate: include` keeps the result
  that `SPEC.md:4154-4155` gives today, and the new information is `budget_exact`. A unit that declares `size_bytes`
  and no estimate costs 0 today and a quarter of its size after the change, so it can be left out.
- **Migration.** An author adds `hints.token_estimate` or `hints.size_bytes` to each unit; a tool can write both
  from the file.

## 6. Alternatives considered

- **Exclude units without an estimate by default.** Not chosen for the default. The register (Q4) keeps
  `include` "for compatibility" with `SPEC.md:4154-4155` and gives a strict caller `exclude`. By rule R3 the
  stricter default would be the consistent one; see open question 1.
- **Take units without an estimate after all estimated units** (the register's first wording). Not chosen:
  `docs/findings-inbox/fixtures.md` (Q4) shows it gives the same results as a cost of 0 in the sorted walk, so the
  simpler statement is used.
- **Apply the limit before the budget.** Not chosen. The budget is already a limit, and a default cap of five
  under a large budget returns less than the caller asked for (register Q5).
- **Divide `size_bytes` by another number** (my analysis). Four bytes per token is a common rule of thumb for
  English text and overstates binary formats. It is a bound for selection, not a measurement; the result is
  marked exact only in the sense that every taken unit declared a size.

## 7. Open questions

1. Should the default of `on_missing_estimate` be `exclude`? The compatible default lets a large unit without an
   estimate pass every budget, with only `budget_exact: false` to show it.
2. Is `budget_exact` `true` when a cost came from `size_bytes`? The proposed cases say yes.
3. A unit replaced by its summary: is it reported anywhere besides `substituted_for`? The proposed fixtures list
   it as excluded with the code `over_budget`; a list of exclusions is not part of §15.3 today (register Q10).
