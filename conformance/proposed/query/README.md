# Query fixtures

Fixtures for the query engine of SPEC §15: scoring, the predicates, `not_for`, temporal filtering, budget selection
and the limit. Upstream's suite has none ([finding C1](../../../docs/spec-findings.md)). Each case pins one rule of
the baseline that [`docs/spec-findings.md`](../../../docs/spec-findings.md) proposes (findings Q1 to Q12), and says
where the spec's own text or examples give a different answer.

Every expected value was derived by hand from a stated rule, and the derivation is in the file. No KCP
implementation produced any of them.

## A case

One directory per case, `query/<name>/`, with three files.

### `knowledge.yaml`

A small, valid manifest. Units are named `alpha`, `bravo`, ... unless the case is about ids.

### `request.json`

The request of SPEC §15.2 with the same field names, and seven more fields. A request with none of the seven, apart
from `now`, is the spec's request.

| Field | Meaning |
|---|---|
| `terms`, `audience`, `scope`, `sensitivity_max`, `max_token_budget`, `include_summaries`, `exclude_deprecated`, `has_capabilities`, `exclude_stale`, `as_of`, `include_all_temporal` | As in SPEC §15.2. A field that is absent has its default. A field of text that is written is never empty. |
| `now` | The evaluation time, an RFC 3339 instant in UTC. "Today" is its UTC date. The engine never reads a clock. Present in every case but `error-now-missing`. That date must be in the years 0000 to 9999. |
| `limit` | The top-N limit. Absent means the default (5). `0` means no cap. |
| `scorer` | `baseline` (the default), `guarded` or `hybrid`. See [The two scorers](#the-two-scorers) and [The hybrid scorer](#the-hybrid-scorer). Only the `guarded-` and `hybrid-` cases, `error-scorer-unknown` and `error-semantic-missing` set it; every other case is the baseline. |
| `semantic` | For `hybrid` only, which needs it: `similarities`, an object with a number from -1 to 1 for each unit id that has one, and `min_similarity`, the cut-off. |
| `on_missing_estimate` | What a unit without `token_estimate` costs under a budget. `include` (the default): 0, as SPEC §15.5 says, whatever its `size_bytes`. `size_bytes`: a quarter of its `size_bytes`, rounded up, and 0 without one. `exclude`: a quarter of its `size_bytes` too, and a unit without either is left out. |
| `kind`, `format` | Filters on a unit's `kind` and `format`. They are dkcp extensions that the spec does not define, and no case sets them. |

`federation_scope` is set only in `error-federation-scope-unknown`: every other case is local.

A request is read strictly. A field that is not in this table, a value of the wrong type and a name written twice
are the error `request_invalid`. So are a field of text that is written and empty, and a null entry in a list:
reading either as "not set" drops what the caller wrote. A null inside `semantic` is refused too, because it would read as 0. An empty term is dropped, as the baseline says.

### `expected.json`

| Key | Meaning |
|---|---|
| `scoring` | Optional. The name of the scorer the response states. |
| `results` | The results in order. Each has `unit_id`, `score` and `match_reason`, plus `caution` and `substituted_for` when they apply. `path`, `token_estimate`, `summary_unit`, `matched_alias` and `temporal` are optional. |
| `excluded` | One `{unit_id, code}` for every unit of the manifest that is not in `results`, in declaration order. |
| `budget_exact` | Present when the request sets `max_token_budget`. `false` when a unit was taken whose cost is not known and counted as 0. |
| `budget_used` | Optional. The summed cost of the results under a budget. A lower bound when `budget_exact` is `false`. |
| `load_order` | Optional. The ids of the results, ordered so that every unit comes after the units it depends on. |
| `warnings` | Optional. The codes of the warnings of the response, in any order. |
| `error` | The error code when the request must fail. Then there is no `results` and no `excluded`. |
| `_finding` | The findings the case pins. |
| `_derivation` | The arithmetic and the reason for every score and every exclusion, in plain words. |
| `_spec_differs` | Where the spec gives another answer: a list of `{line, quote, difference}`, with `line` as `SPEC.md:n` at tag `v0.34.0`. |
| `_open` | `true` when the findings and the design do not settle the case. The `_note` says what was chosen and why. |
| `_note` | Anything else worth knowing. |

Keys that start with `_` are for readers. A runner ignores them.

**Result fields.**

- `match_reason` is the set of places a term was found: `trigger`, `intent`, `id`, `path`, `alias`, and `semantic` for a
  place in the semantic ranking of `hybrid`. It is written sorted, and is `[]` when the request has no terms.
- `caution` is `not_for match: '<entry>'`, with the first matching `not_for` entry as written in the manifest. This
  is the form of the example at `SPEC.md:4394`.
- `path` is the unit's path as written, not its normal form. `token_estimate` and `summary_unit` are the unit's
  hints, null when it declares none. `matched_alias` is the first alias of the unit's list that contains a term.
  `temporal` is the unit's temporal block, under `include_all_temporal` only.
- `substituted_for` is the id of the unit a summary replaced. The result then has the summary's `unit_id` and the
  original's `score`, `match_reason` and `caution`.

**Exclusion codes.** A unit gets the code of the first step of the pipeline that removes it.

| Code | Step | The unit was left out because |
|---|---|---|
| `path_invalid` | predicate | its `path` is written and was refused, such as one that leaves the manifest's directory (no case: such a manifest has an error) |
| `audience` | predicate | its `audience` does not include the request's |
| `scope` | predicate | its `scope` is not the request's |
| `kind` | predicate | its `kind` is not the request's (a dkcp extension; no case) |
| `format` | predicate | its `format` is not the request's (a dkcp extension; no case) |
| `deprecated` | predicate | it is deprecated and `exclude_deprecated` is true |
| `sensitivity` | predicate | its sensitivity is above `sensitivity_max` |
| `sensitivity_unknown` | predicate | it has no sensitivity, or one that cannot be read, and `sensitivity_max` is set |
| `capabilities` | predicate | it requires a capability that `has_capabilities` lacks, or what it requires cannot be read |
| `stale` | predicate | it is stale and `exclude_stale` is true |
| `outside_validity` | predicate | the evaluation date is outside its validity window |
| `no_match` | score | terms were given and it scored 0; under `hybrid`, it has no place in the semantic ranking either |
| `not_for_strict` | `not_for` | a `not_for` entry matched and `not_for_strict` is true |
| `not_for_unreadable` | `not_for` | terms were given, `not_for_strict` is true, no entry that can be read matched, and `not_for` or one of its entries cannot be read |
| `superseded` | supersession | its `superseded_by` successor is selectable: active at the evaluation instant and for the request's audience |
| `estimate_missing` | budget | it declares neither `token_estimate` nor `size_bytes`, and `on_missing_estimate` is `exclude` |
| `over_budget` | budget | it did not fit the remaining budget; this includes a unit replaced by its summary |
| `limit` | cap | it ranked below the limit |

The design names `audience`, `deprecated`, `stale`, `not_for_strict`, `outside_validity`, `superseded`,
`over_budget` and `sensitivity_unknown`. This suite adds `scope`, `sensitivity`, `capabilities`, `no_match`,
`limit`, `estimate_missing`, `kind`, `format`, `not_for_unreadable` and `path_invalid`.

**Error codes.** The spec names one, `temporal_query_conflict` (cases `temporal-query-conflict`, and for an `as_of`
that is an instant of today `error-temporal-conflict-instant-of-today`). The others are this suite's, with one
`error-` case each and three for `request_invalid`: `now_missing`, `now_invalid`, `request_invalid`, `too_many_terms`,
`term_too_long`, `scorer_unknown`, `semantic_missing`, `sensitivity_max_unknown`, `max_token_budget_negative`, `limit_negative`,
`on_missing_estimate_unknown`, `federation_scope_unknown` and `as_of_invalid`. Four have no case: `semantic_invalid` and
`semantic_scope_unsupported` (`query/hybrid_test.go` has them), `term_invalid` (a
term that is not UTF-8 cannot be written in JSON) and `too_many_capabilities` (more than 1024 entries).

**Warning codes.** `manifest_not_for_match` (a root-level `not_for` entry matched), `temporal_superseded_cycle`
(a `superseded_by` cycle was broken), `federation_scope_local` (`federation_scope: declared` was answered from the
local manifest), `unit_id_missing`, `duplicate_unit_id`, and four that say a rule could not judge a unit it let
through:

- `budget_estimate_missing`: a unit was returned under a budget at cost 0 because its cost is not known.
- `not_for_unreadable`: terms were given, and the `not_for` of a unit that was returned, or of the manifest, cannot be
  read in full.
- `validity_unreadable`: `include_all_temporal` returned a unit whose validity window cannot be read.
- `wrong_type`: another field that the request made the query read has a value of the wrong type and counted as not
  declared (`deprecated`, `scope`, `kind`, `not_for_strict`, `superseded_by`, `depends_on`), or an entry of `units`
  cannot be read.

Each of the four is one warning for each field, however many units it is about.

The predicates commute, so their order is not specified (rule R5). No case therefore has a unit that fails two
predicates: its code would depend on an order nobody fixed.

## What a runner compares

1. If `error` is present: the request fails with that code. Nothing else is compared.
2. `results`: the same units in the same order, each with the same `score` and the same set of `match_reason`.
   `caution` and `substituted_for` are equal when expected, and absent or null when not.
3. `excluded`: the same set of `{unit_id, code}` pairs. Every unit of the manifest is in `results` under its own id
   or in `excluded`, never both and never neither.
4. `budget_exact`: equal when present.
5. `budget_used`, `load_order`, `scoring` and `warnings`: each is compared only when the case has the key. The first
   three must be equal; `warnings` must be the same codes, each as many times, in any order.
6. `path`, `token_estimate`, `summary_unit`, `matched_alias` and `temporal` of a result: each is compared only when the
   case has the key. A null in the case is null or absent in the response.

## The baseline in one page

Terms are taken as given and never split into words. An empty term and a repeated term are dropped.
All matching is "the field contains the term", on text in one normal form: NFC, Unicode simple case folding, NFC
again, the same in every locale.

1. **Predicates**, in any order: audience, scope, deprecated, sensitivity, capabilities, staleness, validity window.
2. **Score**, per term: +5 if any trigger contains it, +3 if the intent contains it, +1 if the id, the path or an
   alias contains it. At most 9 per term. With terms given, a unit that scores 0 is left out. Without terms every
   unit matches with score 0.
3. **`not_for`**: when an entry contains a term, a strict unit is left out; any other unit gets the score
   `max(1, floor(score / 2))` and a `caution`. "Contains" is substring, as in step 2 and as `SPEC.md:4372-4373`
   says. A root-level `not_for` changes no unit; a match is reported as a warning. The scorer `guarded` matches
   whole words here; see [Whole words](#whole-words).
4. **Supersession**: a unit is left out when the unit its `superseded_by` names is selectable: "active as of the
   evaluation date and audience/access-eligible" (`SPEC.md:3563-3566`). The successor's window and the request's
   audience count. Its score and every other filter do not, and neither does it count that the successor is
   itself superseded. A query can therefore return nothing where the one matching unit is superseded. Skipped
   under `include_all_temporal`.
5. **Sort**: score, highest first; at equal score a unit without a `caution` before a unit with one
   (`SPEC.md:4379-4380`); remaining ties in declaration order.
6. **Budget**, when `max_token_budget` is set: walk the whole sorted list. A unit is taken when its cost fits what
   is left. Otherwise its `summary_unit` is taken in its place, when `include_summaries` is true and the summary
   may stand in and fits. Otherwise the unit is skipped. The cost is `token_estimate`, and 0 without it
   (`SPEC.md:4154-4155`); the response then has `budget_exact: false` and the warning `budget_estimate_missing`. With
   `on_missing_estimate` a request can count `size_bytes` instead, or leave such units out. A negative figure is not a
   cost and reads as not declared.

   **The summary rule.** A summary may stand in for its original when it exists, is not already a result, and no
   filter of this request removed it: it passed the predicates, it is not superseded, and it is not strict with a
   `not_for` entry that matches the terms or a `not_for` that cannot be read. It need not match the terms itself. It
   is returned at the original's rank with the original's `score`, `match_reason` and `caution`, and `substituted_for`
   names the original.
7. **Cap** at `limit`. The default of 5 applies only when no budget is set.

Dates: all evaluation is in UTC. A date is the whole UTC day and a datetime is an instant; bounds are inclusive. A
unit is valid when its window and the evaluation day intersect. A unit is stale when the whole days from
`validated` to today exceed `max_age_days`; staleness is judged on today's date, also under `as_of`.

A field that limits and cannot be read denies (rule R3): a sensitivity that is not a level is unknown and above
every ceiling, a validity bound that is not a date makes the unit never active, a `max_age_days` that is not an
integer is 0 days, and a `requires_capabilities` that is not a list, or has an entry that is not text, fails every
capability filter. With terms, a strict unit whose `not_for` is no list or has such an entry is left out. Under a
ceiling a unit's `visibility.default` comes before its flat `sensitivity` (SPEC §4.16).

### Whole words

The scorer `guarded` uses whole-word matching; the baseline never does. A text contains a term as whole words when
it contains the term and the term begins and ends at word boundaries of the text. A word is the longest run of
letters, digits and combining marks. Every other character ends a word, so `end-user` is two words and `v2` is
one. A character of a script written without spaces between words (Han, Hiragana, Thai, Lao, Khmer, Myanmar) is a
word of its own. A term of several words matches when it begins at the start of a word and ends at the end of
one.

### The two scorers

`baseline` is the text of the spec in both steps that compare a term with text: the table of step 2 and the
`not_for` rule of step 3, by substring, whatever the length of a term. It is the default, and the scorer of every
case that names none. An implementation that follows the spec text can be compared with it case by case.

`guarded` differs in the same two steps, and in both it is a proposal:

- **Step 2:** a term of fewer than three code points matches a field only as a whole word. A term of three or
  more matches by substring, as in the baseline.
- **Step 3:** a `not_for` entry matches a term, of any length, only as whole words of the entry.

It is for terms that come from a question in free text, where the short words ("a", "I", "is") are contained in
almost every field and in almost every `not_for` entry. The cost of the substring rule in step 3, measured: over
the 30 questions of the interoperability harness and 19 `not_for` entries of the upstream corpus, 345 of the 570
pairs of a question and an entry fire, in 29 of the 30 questions; by whole words 43 do. The one-letter word "I"
alone fires 224 times (`not-for-one-letter-term` and `guarded-not-for-one-letter-term` are the same manifest and
terms under the two scorers).

The response names the scorer it used in `scoring`. The `guarded-` cases are marked `_open`: the spec defines no
such scorer.

### The hybrid scorer

`hybrid` is a proposal too ([finding Q15](../../../docs/spec-findings.md)). The similarities are input, so a runner needs
no model.

1. The predicates, `not_for` and supersession are those of `guarded`, with one difference: a unit that scores 0 stays
   when its similarity is at least `min_similarity`. Similarities are compared after rounding to six decimals.
2. Two rankings of the units that are left: by the score of `guarded`, units with score 0 without a place, and by
   similarity, at most ten units and none below the cut-off. Equal units keep declaration order.
3. A place `n` gives `1000000000/(60+n)`, rounded down. The score is the sum over the two rankings. A unit without a
   place is left out as `no_match`. A unit with a caution has the sum halved.
4. The sort is by score, then units without a caution first, then the place by words, then declaration order. Budget
   and limit follow as for every scorer.

## The cases

| Prefix | What | Findings |
|---|---|---|
| `score-` | The scoring table, matching, order, the limit, the trigger limits, empty and repeated triggers | Q1, Q2, Q10, P8, A2 |
| `guarded-` | The scorer `guarded`: short terms in the table, and `not_for` by whole words (`guarded-not-for-`) | Q1, Q9, Q12, Q13 |
| `hybrid-` | The scorer `hybrid`: two rankings merged by reciprocal rank fusion | Q3, Q15 |
| `spec-` | The worked examples of SPEC §15.10.1 to §15.10.3 and §15.11, reconstructed, and the strict example of §4.20 as printed | Q1, Q5, Q9 |
| `filter-` | The predicates | Q6, Q7, Q8, Q11, P1, P3 |
| `not-for-` | `not_for` and `not_for_strict`, by substring | Q9 |
| `temporal-` | Validity windows, `as_of`, `include_all_temporal`, supersession | Q6, Q7, Q10 |
| `budget-` | Budget selection and summary substitution | Q4, Q5 |
| `pipeline-`, `duplicate-` | The exclusion code rule; a duplicate unit id | Q6, P5 |
| `error-` | One request error each | Q7, Q10 |
| `load-order-` | `load_order` | Q3 |

176 cases, 70 of them open.

The first 21 open cases and what each one chose are listed in
[`docs/findings-inbox/fixtures.md`](../../../docs/findings-inbox/fixtures.md); the 42 added with the engine and the 7
that followed its independent review are in [`docs/findings-inbox/query.md`](../../../docs/findings-inbox/query.md).
Every open case says in its `_note` what was chosen and why.

`budget-size-bytes-rounded-up` pinned the count by bytes as the default until the review of the engine. The default now
follows `SPEC.md:4154-4155`, the case asks for the count with `on_missing_estimate`, and
`budget-size-bytes-is-not-an-estimate` pins the default.

Five cases were corrected when the baseline was made to follow `SPEC.md:4372-4373` in step 3:
`not-for-one-letter-term`, `not-for-term-inside-word` and `not-for-multi-word-term` have new expected values, and
each says so in its `_note`; `not-for-unspaced-script` and `spec-4-20-not-for-strict-example` keep their values
with a derivation by substring, and the first of the two is no longer open. What they pinned before is pinned by
the `guarded-not-for-` case of the same name.
