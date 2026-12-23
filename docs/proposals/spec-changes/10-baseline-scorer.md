# 10. The baseline scorer

| | |
|---|---|
| Register ids | Q1, Q2, Q3, C1; Q11 and the `alias` reason of Q10 |
| Priority | 1 (Q1, Q3, C1), 2 (Q2), 3 (Q11) |
| Sections of SPEC.md | §15.2, §15.3, §15.4, §15.6, §15.10 |
| Breaks a valid manifest | No |
| Breaks an implementation | Yes: the reference CLI and bridge score differently from the table |
| Adoption | The corrections to the examples: patch release. The normative scorer: minor version |

## 1. Summary

§15.4 gives a scoring table, says implementations SHOULD use it, and permits any other algorithm. Three worked
examples do not follow the table, and the reference tools follow neither. This proposal makes the table the
**baseline scorer**: normative, with every step stated, and required of a query processor. Another scorer stays
allowed when the response names it. The examples are corrected to what the table gives.

## 2. Problem

**The scorer is optional.**

`SPEC.md:4126-4127`

```text
Implementations SHOULD score units using the following rules. Alternative scoring algorithms
are permitted but the default SHOULD produce equivalent ordering for identical inputs.
```

With this sentence no query result can be a conformance test. The upstream suite has no query fixture (register
C1).

**The table.**

`SPEC.md:4129-4133`

```text
| Rule | Points | Condition |
|------|--------|-----------|
| Trigger match | 5 | Per search term that matches any entry in `triggers` (§4.9), case-insensitive substring. |
| Intent match | 3 | Per search term that appears as a substring in `intent` (§4.5), case-insensitive. |
| ID/path match | 1 | Per search term that appears as a substring in `id` or `path`, case-insensitive. |
```

The table does not say: whether a term that matches three triggers scores 5 or 15; whether "in `id` or `path`" is
one point or two when both match; which string contains the other for a trigger; what "case-insensitive" means
outside ASCII; whether a unit that scores 0 is returned; what an alias scores, although §4.2a says search "MUST
also match against declared aliases" (`SPEC.md:1722`). The intent row cites §4.5; `intent` is §4.4.

**The examples do not follow the table.**

| Example | Printed | By the table |
|---|---|---|
| §15.3 (`SPEC.md:4101-4105`) | `score: 8` with `match_reason: [intent]` | An intent-only score is a multiple of 3 |
| §15.10.1 (`SPEC.md:4268-4269`) | the term `"expense report"` credited as `intent("expense")=3` | The term is `expense report`; the table has no rule that splits a term into words |
| §15.10.2 (`SPEC.md:4309-4313`) | `deploy-overview` scores 6, `[trigger, path]` | 9: the intent at `SPEC.md:4298` contains `deploy` (in "deployment"), and the id contains it too |
| §15.10.3 (`SPEC.md:4341-4345`) | `api-key-rotation`: `[trigger, id]` | The path `docs/api-keys.md` contains `api-key` as well |
| §15.10.3 (`SPEC.md:4355-4359`) | `portal-getting-started` scores 1 for `path("api-key")` | 0: the path `docs/getting-started.md` does not contain `api-key` |

Examples §15.10.2 and §15.10.3 both count one point where `id` and `path` both match, so they read "in `id` or
`path`" as one award. They differ on the reason they report.

**The reference tools follow a third rule.** Run at the tag (`docs/findings-inbox/interop.md`, Q1 and Q2):

- +5 for every (term, trigger) pair: a unit with the triggers `deploy`, `deployment`, `redeploy` scores 15 for the
  term `deploy` (`testdata/interop/queries/probe-trigger-pairs`).
- +1 for `id` and +1 for `path` separately (`testdata/interop/queries/probe-id-and-path`).
- For §15.10.2 as printed the CLI returns both units with 10 each. For §15.10.1 it returns 18, 12, 4 and 1 where
  the specification prints 10, 5 and 3.
- `istanbul` does not match the trigger `İstanbul`, and `STRASSE` does not match `Straße`
  (`testdata/interop/queries/probe-case-folding`).

## 3. Proposed text

### Change A. §15.4

**Before** (`SPEC.md:4126-4133`):

```text
Implementations SHOULD score units using the following rules. Alternative scoring algorithms
are permitted but the default SHOULD produce equivalent ordering for identical inputs.

| Rule | Points | Condition |
|------|--------|-----------|
| Trigger match | 5 | Per search term that matches any entry in `triggers` (§4.9), case-insensitive substring. |
| Intent match | 3 | Per search term that appears as a substring in `intent` (§4.5), case-insensitive. |
| ID/path match | 1 | Per search term that appears as a substring in `id` or `path`, case-insensitive. |
```

**After:**

```text
A query processor MUST implement the **baseline scorer** defined here. It is deterministic:
the same manifest and the same request give the same scores in every implementation.

**Terms.** `terms` is a list of strings. Each term is matched whole; a term that contains a
space is not split into words. An empty term is dropped. A term that equals an earlier term
after normalisation is dropped.

**Matching.** A field *contains* a term when the normalised term is a substring of the
normalised field. Normalisation is: Unicode Normalization Form C, then Unicode simple case
folding (the `C` and `S` mappings of `CaseFolding.txt`). It does not depend on a locale.

**Score.** The score of a unit is the sum, over the terms, of:

| Rule | Points | Condition |
|------|--------|-----------|
| Trigger match | 5 | At least one entry of `triggers` (§4.9) contains the term. |
| Intent match | 3 | `intent` (§4.4) contains the term. |
| Identifier match | 1 | The `id`, the `path`, or at least one entry of `aliases` (§4.2a) contains the term. |

Each rule is awarded at most once per term, so a term adds at most 9. Several triggers that
contain the same term add 5, not 5 each.

**Candidates.** When the request has at least one term, a unit with score 0 is not a
candidate and is not returned. When the request has no terms, every unit that passes the
filters is a candidate with score 0.

**`match_reason`** is the set of places in which any term was found: `trigger`, `intent`,
`id`, `path`, `alias`. It names every such place, also where two places share one award.

**Other scorers.** A query processor MAY offer other scorers. A request selects a scorer with
`scoring`; `scoring: baseline` MUST select the baseline scorer. A response that was not
scored by the baseline scorer MUST carry `scoring` with the name of the scorer used.
```

### Change B. The request and response tables

**Before** (`SPEC.md:4074`):

```text
| `terms` | `list[string]` | `[]` | Free-text search terms. Matched against `triggers`, `intent`, `id`, and `path`. |
```

**After:**

```text
| `terms` | `list[string]` | `[]` | Search terms. Matched against `triggers`, `intent`, `id`, `path` and `aliases` (§15.4). |
| `scoring` | `string` | absent | The scorer to use. `baseline` is the scorer of §15.4. Absent means the query processor's default. |
```

**Before** (`SPEC.md:4118`):

```text
| `match_reason` | `list[string]` | Scoring rules that contributed. Values: `trigger`, `intent`, `id`, `path`. |
```

**After:**

```text
| `match_reason` | `list[string]` | The places in which a term was found. Values: `trigger`, `intent`, `id`, `path`, `alias`. Empty when the request has no terms. |
```

A response-level field is added below the table: "`scoring` (`string`): the scorer that produced the scores.
Absent means `baseline`."

### Change C. The example in §15.3

**Before** (`SPEC.md:4101-4102`):

```text
  - unit_id: sso-integration-guide
    score: 8
```

**After:**

```text
  - unit_id: sso-integration-guide
    score: 6
```

### Change D. Example §15.10.1

**Before** (`SPEC.md:4269`):

```text
    score: 3             # intent("expense")=3                exceeded remaining budget (1000)
```

**After:**

```text
    score: 3             # intent("expense report")=3         exceeded remaining budget (1000)
```

The printed response is then reachable: the original unit's intent contains the whole term `expense report`.

### Change E. Example §15.10.2

**Before** (`SPEC.md:4309-4313`):

```text
  - unit_id: deploy-overview           # included: no requires_capabilities
    score: 6                           # trigger("deploy")=5 + path("deploy")=1
    path: docs/deploy-overview.md
    token_estimate: 1400
    match_reason: [trigger, path]
```

**After:**

```text
  - unit_id: deploy-overview           # included: no requires_capabilities
    score: 9                           # trigger("deploy")=5 + intent("deploy")=3 + id/path("deploy")=1
    path: docs/deploy-overview.md
    token_estimate: 1400
    match_reason: [trigger, intent, id, path]
```

### Change F. Example §15.10.3

**Before** (`SPEC.md:4342-4345`):

```text
    score: 6                           # trigger("api-key")=5 + id("api-key")=1
    path: docs/api-keys.md             # resolve relative to payments-service base URL
    token_estimate: 2100
    match_reason: [trigger, id]
```

**After:**

```text
    score: 6                           # trigger("api-key")=5 + id/path("api-key")=1
    path: docs/api-keys.md             # resolve relative to payments-service base URL
    token_estimate: 2100
    match_reason: [trigger, id, path]
```

**Before** (`SPEC.md:4355-4359`):

```text
  - unit_id: portal-getting-started
    score: 1                           # path("api-key")=1 substring match
    path: docs/getting-started.md
    token_estimate: 900
    match_reason: [path]
```

**After:**

```text
  - unit_id: portal-getting-started
    score: 1                           # path("api-key")=1 substring match
    path: docs/api-key-quickstart.md
    token_estimate: 900
    match_reason: [path]
```

The example in §15.11 is corrected in proposal 13, because its score depends on the demotion rule.

### Change G. Editorial (Q11)

- `SPEC.md:4081`, `SPEC.md:4082`, `SPEC.md:4083`: "See §15.5", "See §15.6" and "See §15.7" become "See §15.6",
  "See §15.7" and "See §15.8". The sections are Capability Filter (§15.6, `SPEC.md:4159`), Freshness Filter
  (§15.7, `SPEC.md:4173`) and Federation Scope (§15.8, `SPEC.md:4188`).
- `SPEC.md:4164-4165`: "Implementations SHOULD treat bare values and `tool:`-prefixed values as equivalent"
  becomes "A query processor MUST treat a bare value and the same value with the prefix `tool:` as equal".

## 4. Conformance

- **Upstream fixtures.** None covers a query. None changes verdict.
- **Proposed fixtures that pin the new text**, in `conformance/proposed/query/` (format in
  `conformance/proposed/query/README.md`: a manifest, a request with the evaluation time, the expected results
  with scores and reasons, and one exclusion code for every unit left out):

  | Rule of Change A | Cases |
  |---|---|
  | One award per term per rule | `score-same-term-several-triggers`, `score-all-fields-nine`, `score-two-terms` |
  | `id`, `path` and aliases share one award | `score-id-and-path-one-award`, `score-id-only`, `score-path-only`, `score-alias-only`, `score-alias-and-id-one-award`, `score-alias-several-one-award` |
  | The trigger contains the term | `score-trigger-direction` |
  | A term is matched whole | `score-multi-word-term-whole`, `spec-15-10-1-term-not-split` |
  | Empty and repeated terms | `score-empty-term-ignored`, `score-duplicate-terms` |
  | Score 0 | `score-zero-left-out`, `score-terms-absent`, `score-empty-terms` |
  | Normalisation | `score-nfc-normalisation`, `score-case-fold-simple-not-full`, `score-case-fold-final-sigma`, `score-case-fold-locale-independent`, `score-case-insensitive-non-ascii`, `score-case-insensitive-ascii` |
  | Sort and limit (unchanged text) | `score-sort-descending`, `score-tie-declaration-order`, `score-default-limit-five`, `score-explicit-limit` |
  | The corrected examples | `spec-15-10-1-budget-summary`, `spec-15-10-2-capabilities`, `spec-15-10-3-federation-flattened` |
  | `tool:` prefix | `filter-capabilities-tool-prefix` |

  Six of these are marked open in the suite; `docs/findings-inbox/fixtures.md` (section 3) lists the question and
  the choice made for each.
- **Needed.** A case with `scoring: baseline` in the request, and a case for a scorer name the query processor
  does not know (see open question 3).

## 5. Compatibility

- **Manifests.** None changes validity. The ranking of a manifest's units changes in any tool that scored by
  pairs: a unit no longer gains by listing many triggers that contain the same word.
- **Query processor (CLI and bridge).** One award per term per rule in place of one per (term, trigger) pair; one
  award for `id`, `path` and aliases together; folding in place of lower-casing. The reference CLI has no alias
  scoring; the reference bridge already reports `alias` (`testdata/interop/queries/probe-alias`).
- **Callers.** A caller that sent one free-text string as a single term gets whole-term matching. Proposal 11
  defines the step from a question to terms.
- **Migration.** An implementation that keeps its current scorer names it in `scoring` and adds the baseline.

## 6. Alternatives considered

- **The reference code's rule (count pairs).** Not chosen. The register's analysis (Q1): twenty triggers that
  contain `deploy` give 100 points for one term, so the ranking measures how many triggers an author wrote. One
  award per term and field is the bounded, field-weighted form, and the only one of the two with a maximum per
  term (9).
- **Split each term into words.** Not chosen here. The request field is a list of terms, and only the comment in
  §15.10.1 implies a split. Splitting a question is a separate step (proposal 11).
- **Keep "alternative scoring algorithms are permitted" as it is.** Not chosen: no result can then be tested
  (Q3).
- **Forbid other scorers.** Not chosen. A better ranking should stay possible; naming the scorer keeps the result
  explainable.
- **Unicode full case folding** (so that `STRASSE` matches `Straße`) (my analysis). Not chosen. Full folding
  changes string length, and simple folding is what standard libraries offer without tables of their own. The
  case `score-case-fold-simple-not-full` pins the choice so that it can be changed in one place.

## 7. Open questions

1. Is substring matching the right basis? The register leaves this open, "to be measured": substring matching
   handles compound words (`kunde` in `kundeservice`) and languages without spaces and needs no tokenizer; it
   also lets `the` match `authentication`. The alternative is matching at token prefixes.
2. Which reasons are reported when `id` and `path` both contain the term? Change A reports both. The printed
   examples report one, and not the same one.
3. What does a query processor answer to a `scoring` value it does not implement: an error, or the baseline with
   `scoring: baseline` in the response?
4. Should the response carry the unit's canonical `id` and a `matched_alias` when the match was on an alias?
   `SPEC.md:1745-1747` names `matched_alias`; the response table does not have it (register Q10).

## Corrections to the register

- **Q1, an addition (mine).** Example §15.10.3 writes `relationship: component` (`SPEC.md:4330`,
  `SPEC.md:4333`). That value is not among the relationship values of §3.6 (`SPEC.md:770-776`), so the example
  also shows a value that `SPEC.md:778` tells a parser to ignore.
- **Q10.** The register and the interop record cite the `temporal_query_conflict` MUST as `:4464-4466`. The
  sentence is at `SPEC.md:4463-4465`.
