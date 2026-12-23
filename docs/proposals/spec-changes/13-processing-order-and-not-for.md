# 13. Processing order, supersession and `not_for`

| | |
|---|---|
| Register ids | Q6, Q9 |
| Priority | 2 |
| Sections of SPEC.md | §4.20, §4.22, §15.3, §15.4 (sorting), §15.11, §15.12, §15.13 |
| Breaks a valid manifest | No |
| Breaks an implementation | Small: the tie between a demoted and an undemoted result; supersession in the reference tools |
| Adoption | Minor version |

## 1. Summary

The specification gives the order "score → `not_for` filter → temporal filter → top-N cut" and never places the
other six filters, supersession, sorting or the budget. The `not_for` step has an "implementation-defined" weight
and does not say which string must contain the other. This proposal gives one processing order that fixes only
the steps whose order changes the result, and completes the `not_for` rule with the values both reference tools
already use.

## 2. Problem

### 2.1 Order

`SPEC.md:4414-4417`

```text
Bridges that implement temporal evaluation (§4.22) MUST apply temporal filtering after
`not_for` filtering (§15.11) and before the top-N cut. The complete filter order is:

> **score → `not_for` filter → temporal filter → top-N cut**
```

The same line is repeated in §15.13 (`SPEC.md:4471`) and, in words, in §4.22 (`SPEC.md:3558`). §3.6 has a
different list for federation (`SPEC.md:828-830`).

Not placed anywhere: the `audience`, `scope`, `sensitivity_max`, `exclude_deprecated`, `has_capabilities` and
`exclude_stale` filters; the supersession rule; the sort; budget selection.

The two reference tools apply `not_for` and the temporal filter in opposite orders and return the same results,
because each step decides on one unit at a time (`docs/findings-inbox/interop.md`, Q6;
`testdata/interop/queries/probe-order-not-for-temporal`). So the printed order fixes something that does not
matter and leaves open what does.

### 2.2 Supersession

`SPEC.md:3562-3566`

```text
- Validity windows MAY overlap during transitions (old unit valid until Sunday, successor
  valid from Saturday); `superseded_by` disambiguates the overlap. A unit whose declared
  `superseded_by` successor is itself selectable (active as of the evaluation date and
  audience/access-eligible) SHOULD NOT be selected — supersession takes precedence over
  temporal overlap.
```

The rule is a SHOULD NOT, it has no step in the order, and §15.12 does not mention it. Under
`include_all_temporal` it is switched off:

`SPEC.md:4456-4457`

```text
When `include_all_temporal: true`, temporal filtering is bypassed entirely. All
units are returned regardless of `valid_from`, `valid_until`, or `superseded_by`.
```

### 2.3 `not_for`

`SPEC.md:4372-4382`

```text
For each candidate unit that declares `not_for`, the processor compares each `not_for` entry
against the query `terms` (case-insensitive substring, the same matching basis as §15.4):

- **No `not_for` entry matches:** the unit is unaffected.
- **A `not_for` entry matches and `not_for_strict` is absent or `false` (soft demotion):**
  the unit's `score` is demoted and the result carries a `caution` annotation naming the
  matched phrase. The unit remains in results. The numeric demotion weight is
  implementation-defined; a stronger `not_for` match SHOULD demote more than a weaker one,
  and a demoted unit SHOULD rank below an otherwise-equal unit with no `not_for` match.
- **A `not_for` entry matches and `not_for_strict` is `true` (strict exclusion):** the unit
  is **excluded** from results entirely, exactly as if it had not matched the query.
```

- **Direction.** The processor "compares each `not_for` entry against the query `terms`"; that does not say
  whether the entry must contain the term or the term the entry. The example (`SPEC.md:4386`, `SPEC.md:4394`) has
  an entry that contains the term.
- **Weight.** It is "implementation-defined", here and in §4.20 (`SPEC.md:3461-3462`), and "a stronger `not_for`
  match" is not defined.
- **Several entries.** Not stated: which entry the `caution` names, and whether the demotion is applied once.
- **The `caution` text.** The response table shows the term (`SPEC.md:4119`: `"not_for match: 'end-user login'"`);
  the example shows the entry (`SPEC.md:4394`: `"not_for match: 'End-user login and session management'"`).
- **The example cannot occur.** The request has the one term `end-user login` (`SPEC.md:4386`). The unit it
  returns is the one of §4.20, whose intent is "How do we authenticate API clients?" (`SPEC.md:3421`). Neither the
  intent, the id nor the path contains the term, so the unit scores 0 and is not a candidate. The example prints
  `match_reason: [intent]` (`SPEC.md:4393`).

Both reference tools match "the entry contains the term" and demote to `max(1, floor(score / 2))`
(`docs/findings-inbox/interop.md`, Q9; `testdata/interop/queries/probe-not-for-direction`,
`testdata/interop/queries/probe-not-for-soft`). With that rule a unit that scored 1 stays at 1. The sort
(`SPEC.md:4135-4136`) then orders it by declaration order, and it can come before an undemoted unit with score 1,
against the SHOULD at `SPEC.md:4379-4380`. Both tools show this.

## 3. Proposed text

### Change A. The processing order, in §15.12

**Before** (`SPEC.md:4414-4417`):

```text
Bridges that implement temporal evaluation (§4.22) MUST apply temporal filtering after
`not_for` filtering (§15.11) and before the top-N cut. The complete filter order is:

> **score → `not_for` filter → temporal filter → top-N cut**
```

**After:**

```text
A query processor produces a response in these steps.

1. **Filters.** A unit is removed when it fails any of: `audience`, `scope`,
   `sensitivity_max`, `exclude_deprecated`, `has_capabilities` (§15.6), `exclude_stale`
   (§15.7), and the validity window (below). Each filter looks at one unit. They may be
   applied in any order.
2. **Supersession.** A unit whose `temporal.superseded_by` names a unit that passed step 1 is
   removed (§4.22). All units are judged against the result of step 1, so the outcome does not
   depend on the order in which they are visited. A `superseded_by` that names no unit of the
   manifest removes nothing.
3. **Score** (§15.4). The units that remain, and score above 0 when terms were given, are the
   candidates.
4. **`not_for`** (§15.11).
5. **Sort** (§15.4).
6. **Budget selection** (§15.5), when `max_token_budget` is set.
7. **Limit** (§15.4).

Steps 1 and 2 do not depend on the terms and MAY be applied after step 3 or 4; the response
is the same. Bridges that implement temporal evaluation (§4.22) MUST apply the validity
window and supersession. Under `include_all_temporal: true` (§15.13) the validity window and
step 2 are both skipped.
```

The block quote at `SPEC.md:4469-4474` ("The complete filter order remains ...") is replaced by "The validity
window of step 1 (§15.12) uses `as_of` as the evaluation time." In §4.22, the sentence at `SPEC.md:3558`
("Temporal filtering is applied after ...") becomes "See §15.12 for its place in query processing."

### Change B. Supersession, in §4.22

**Before** (`SPEC.md:3562-3566`):

```text
- Validity windows MAY overlap during transitions (old unit valid until Sunday, successor
  valid from Saturday); `superseded_by` disambiguates the overlap. A unit whose declared
  `superseded_by` successor is itself selectable (active as of the evaluation date and
  audience/access-eligible) SHOULD NOT be selected — supersession takes precedence over
  temporal overlap.
```

**After:**

```text
- Validity windows MAY overlap during transitions (old unit valid until Sunday, successor
  valid from Saturday); `superseded_by` disambiguates the overlap. A unit is **superseded**
  when the unit its `superseded_by` names is active at the evaluation time and passes the
  other filters of the request (§15.12, step 1). A bridge that implements temporal
  evaluation MUST NOT return a superseded unit — supersession takes precedence over temporal
  overlap.
```

### Change C. The `not_for` rule, in §15.11

**Before** (`SPEC.md:4372-4382`):

```text
For each candidate unit that declares `not_for`, the processor compares each `not_for` entry
against the query `terms` (case-insensitive substring, the same matching basis as §15.4):

- **No `not_for` entry matches:** the unit is unaffected.
- **A `not_for` entry matches and `not_for_strict` is absent or `false` (soft demotion):**
  the unit's `score` is demoted and the result carries a `caution` annotation naming the
  matched phrase. The unit remains in results. The numeric demotion weight is
  implementation-defined; a stronger `not_for` match SHOULD demote more than a weaker one,
  and a demoted unit SHOULD rank below an otherwise-equal unit with no `not_for` match.
- **A `not_for` entry matches and `not_for_strict` is `true` (strict exclusion):** the unit
  is **excluded** from results entirely, exactly as if it had not matched the query.
```

**After:**

```text
For each candidate unit that declares `not_for`, the processor takes the entries in list
order. An entry **matches** when it contains at least one of the query `terms` (the entry
contains the term, under the matching of §15.4).

- **No `not_for` entry matches:** the unit is unaffected.
- **An entry matches and `not_for_strict` is absent or `false` (soft demotion):** the unit's
  `score` becomes `max(1, floor(score / 2))`. The demotion is applied once, however many
  entries match. The result carries `caution: "not_for match: '<entry>'"`, where `<entry>` is
  the first matching entry as written in the manifest. The unit remains in results.
- **An entry matches and `not_for_strict` is `true` (strict exclusion):** the unit is
  **excluded** from results entirely, exactly as if it had not matched the query.
```

### Change D. The sort

**Before** (`SPEC.md:4135-4136`):

```text
**Sorting:** Results are sorted descending by `score`. Ties are broken by declaration order in
the manifest (earlier units first).
```

**After:**

```text
**Sorting:** Results are sorted descending by `score`. At equal score, a result without a
`caution` (§15.11) comes before a result with one. Remaining ties are broken by declaration
order in the manifest (earlier units first).
```

### Change E. The example in §15.11

**Before** (`SPEC.md:4385-4394`):

```text
# Query request
terms: ["end-user login"]

# Query response (soft demotion)
results:
  - unit_id: api-security
    score: 1                  # demoted from a higher pre-not_for score
    path: docs/security/api-auth.md
    match_reason: [intent]
    caution: "not_for match: 'End-user login and session management'"
```

**After:**

```text
# Query request
terms: ["api", "end-user login"]

# Query response (soft demotion)
results:
  - unit_id: api-security
    score: 2                  # 4 before not_for: intent("api")=3 + id/path("api")=1
    path: docs/security/api-auth.md
    match_reason: [intent, id, path]
    caution: "not_for match: 'End-user login and session management'"
```

### Change F. Two sentences that repeat the old rule

**Before** (`SPEC.md:3461-3462`):

```text
[...] The demotion weight for soft matches is
implementation-defined. [...]
```

**After:**

```text
The demotion for soft matches is defined in §15.11.
```

In the response table (`SPEC.md:4119`), the example `"not_for match: 'end-user login'"` becomes
`"not_for match: 'End-user login and session management'"`, and "the matching negative-space phrase" becomes "the
first matching `not_for` entry as written".

## 4. Conformance

- **Upstream fixtures.** None covers a query. None changes verdict.
- **Proposed fixtures that pin the new text**, in `conformance/proposed/query/`:

  | Rule | Cases |
  |---|---|
  | Direction | `not-for-direction`, `not-for-case-insensitive`, `not-for-no-match` |
  | Demotion | `not-for-soft-demotion`, `not-for-soft-demotion-floor-one`, `not-for-demoted-rank` |
  | Several entries | `not-for-first-matching-entry` |
  | The tie | `not-for-soft-tie-uncautioned-first` |
  | Strict | `not-for-strict-exclusion`, `not-for-strict-without-match` |
  | Root-level `not_for` | `not-for-root-level-no-effect` |
  | Supersession | `temporal-superseded-successor-selectable`, `temporal-superseded-successor-not-yet-valid`, `temporal-superseded-successor-wrong-audience`, `temporal-superseded-as-of`, `temporal-superseded-dangling`, `temporal-superseded-chain` |
  | `include_all_temporal` | `temporal-include-all`, `temporal-include-all-superseded`, `temporal-query-conflict` |
  | A unit is removed by the first step that removes it | `pipeline-exclusion-code-first-step` |

- **The case of a successor that does not match the query.** dkcp follows the text: a unit is superseded when
  its successor is selectable, whether or not the successor matches the terms. The open case
  `conformance/proposed/query/temporal-superseded-successor-no-match` gets that answer (nothing is returned),
  and the query engine is being changed to give it.
- **A proposed fixture that Change E changes.** `conformance/proposed/query/spec-15-11-not-for-example`
  reconstructs the example as printed (no result). After Change E it needs the second term.

## 5. Compatibility

- **Manifests.** None changes validity.
- **Query processor.** The `not_for` direction and the demotion are what the reference CLI and bridge do today.
  New for both: the tie rule of Change D. Supersession becomes a MUST for an implementation that evaluates
  `temporal`.
- **Bridge.** Under `include_all_temporal` the reference bridge adds a `caution` text "temporal filtering
  bypassed" and joins it to a `not_for` caution with a semicolon (`docs/findings-inbox/interop.md`, Q10). With one
  defined `caution` format that text needs its own field.
- **Migration.** None.

## 6. Alternatives considered

- **Keep the printed order and add the missing steps to it.** Not chosen. The register's rule R5: order only what
  does not commute. A fixed order for independent filters makes two correct implementations look different.
- **A successor counts only if it is still a candidate** (matched the terms, not removed by `not_for`). This is
  the reading of the register's Q6 as it stands. Not chosen: `SPEC.md:3563-3566` defines a selectable successor
  by time, audience and access, not by the query, and §3.6 does the same for sub-manifests (`SPEC.md:814-818`:
  "Once a successor is live, the superseded source is dropped rather than co-served"). Under the other reading a
  query that matches only the old unit returns content that its publisher has replaced. Open question 1 states
  what the chosen rule costs.
- **Leave the demotion implementation-defined.** Not chosen: a normative baseline cannot have an undefined step
  (register Q9), and both reference tools already agree on the value.
- **Demote more for "a stronger match".** Dropped from the text: strength is not defined, and one demotion with
  one named entry can be tested.
- **Fire `not_for` only when every word of the entry is among the terms.** The register names this as the
  alternative to measure before the rule is changed. Not proposed here.

## 7. Open questions

1. Under Change B a query can return nothing although a unit matches it: the only match is superseded, and
   its successor is selectable and does not match the terms. The caller asked a question the old unit answers
   and gets no result and no pointer. Should the text let, or require, a bridge to return the successor in the
   place of the superseded unit, marked as a substitution (as `summary_unit` is substituted under a budget,
   §15.5)? Change B does not do this; it only removes the superseded unit.
2. Short terms. With one-word terms a single shared word fires `not_for`, and under `not_for_strict` the unit is
   removed for a question it should answer (`testdata/interop/queries/probe-not-for-strict`). The guard is to be
   measured (register Q9, Q12): a minimum term length for this step, or whole-word matching.
3. Should a strict exclusion be visible to the caller? "Exactly as if it had not matched" hides it; an agent
   cannot tell an excluded unit from a missing one.

## Corrections to the register

- **Q6 calls supersession "order-sensitive (it asks whether the successor is selectable)" and places it after
  `not_for`.** By `SPEC.md:3563-3566` "selectable" means "active as of the evaluation date and
  audience/access-eligible". That depends on the filters only, so the step commutes with scoring and `not_for`.
  `docs/findings-inbox/fixtures.md` (Q6) records the same gap; the register entry was not changed.
