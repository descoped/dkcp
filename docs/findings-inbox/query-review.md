# Review of the query package

Reviewed: branch `query/engine` at `d8b96e9`, against the fixtures and `SPEC.md` at tag `v0.34.0`. No production
code was changed and no reference implementation was run or read. `SPEC.md:n` is a line at the tag.

- `query/review_test.go`: one failing test for each of R1 to R9.
- `query/review_model_test.go`: an independent model of the query, the comparison with it, robustness tests and two
  fuzz targets. All pass. One class of generated cases is left out by name: a `requires_capabilities` list with an
  unreadable entry under a capability filter (R1).

For each of R1 to R9 a minimal fix was tried through `go test -overlay`. Each made its own test pass and left the
other eight failing.

**Status.** All of R1 to R12 and the points of section 2 are settled on the branch `query/review-fixes`; what was done is
in [`query.md`](query.md), section 11. The text below is the review as it was written, about `d8b96e9`.

## 1. Findings

| Id | Severity | Class | Finding | Test |
|---|---|---|---|---|
| R1 | critical | code | An unreadable entry of `requires_capabilities` is dropped, and the unit is returned to an agent without that capability | `TestReviewCapabilityEntryThatCannotBeRead` |
| R2 | critical | code | A filter written as `""` in a JSON request is silently off | `TestReviewEmptyFilterInRequestJSON` |
| R3 | major | code, spec gap | An unreadable `not_for` is ignored without a trace, also with `not_for_strict: true` | `TestReviewNotForThatCannotBeRead` |
| R4 | major | code, case | Under a budget a unit without `token_estimate` can be left out; the case that pins it is not `_open` | `TestReviewUnitWithoutTokenEstimateUnderABudget` |
| R5 | minor | code | A `now` outside the years 0000 to 9999 is accepted, and every unit is `outside_validity` | `TestReviewNowOutsideTheYears` |
| R6 | minor | code | `include_all_temporal` does not show that a bound is unreadable | `TestReviewUnreadableWindowInAnAudit` |
| R7 | minor | code | The normal form is not NFC after 30 combining marks, and a match is lost | `TestReviewNormalFormOfLongMarkSequences` |
| R8 | minor | code | U+FB05 and U+FB06 fold to U+FB05; the Unicode table says U+FB06 | `TestReviewFoldingOfLongST` |
| R9 | minor | code | `"terms": [null]` is accepted as a request without terms | `TestReviewNullTermInRequestJSON` |
| R10 | minor | test gap | Nine planted defects pass every existing test | section 4 |
| R11 | minor | wrong citation | Three cases quote a sentence that the spec does not have; one register citation is a line short | section 3 |
| R12 | minor | documentation | Four statements in comments and in `query.md` are not true | below |

### R1. An unreadable capability entry is dropped (critical, code)

- **Evidence.** `requires_capabilities: ["tool:kubectl", permission: deploy-prod]` (a space after the colon makes a
  mapping), `[[permission, deploy-prod]]` and `["tool:kubectl", null]`. With `has_capabilities: [tool:kubectl]` all
  three units are returned. `SPEC.md:4161-4162` excludes a unit whose list "contains values not present in the
  `has_capabilities` list".
- **Cause.** `newUnit` in `query/index.go` sets `requiresInvalid` from `IsInvalid()`, which covers only a field that
  is wholly unreadable. `manifest.Opt.Dropped` reports lost entries, and its comment says that a limiting list must
  not be trusted when it is not zero. The query never asks.
- **Fix.** Set `requiresInvalid` also when `Dropped()` is not zero. Add a case beside
  `filter-capabilities-wrong-type`, and remove the class from `rvKnownDefect`.

### R2. An empty filter in a JSON request is silently off (critical, code)

- **Evidence.** `{"sensitivity_max": ""}` returns a `restricted` unit. `"audience": ""` and `"scope": ""` return
  every unit. `"as_of": ""` is answered for today.
- **Grounding.** The spec does not say what an unknown ceiling is. The package's own rule does (Q10, E2): `secret` is
  refused with `sensitivity_max_unknown`, because a filter that is misspelled must not be silently off. `""` is no
  more a level than `secret` is. For `audience`, `SPEC.md:4075` returns only units whose list includes the value.
  For `as_of`, `SPEC.md:4780` rejects what is not a date, and Q7 reads an empty bound of a manifest as invalid. A
  client that fills a template from an unset variable sends exactly this.
- **Cause.** The fields of `Request` are plain strings, and `""` means "not set". `ParseRequest` cannot tell the two
  apart afterwards. By reading, `kind`, `format`, `scorer`, `on_missing_estimate` and `federation_scope` have the
  same defect; the test covers the first four fields only.
- **Fix.** `ParseRequest` refuses a string field that is present and empty, with the code its unknown value has, or
  `request_invalid`. The Go API can keep `""` as "not set", since that is documented there.

### R3. An unreadable `not_for` is ignored without a trace (major, code and spec gap)

- **Evidence.** With `not_for_strict: true`, `not_for: "Frontend login flows"` (not a list) and
  `not_for: ["Database access", Frontend: login flows]` (the second entry is a mapping). For the term `login` the
  unit comes back with its full score 5, no caution and no warning.
- **Grounding.** `SPEC.md:3443-3444`: a strict unit MUST be excluded when any entry matches. `SPEC.md:3460-3461`: the
  bridge "MUST NOT silently ignore `not_for` when scoring". What to do with an entry that cannot be read is not said.
  It is major and not critical for that reason. `not_for` is also missing from the limiting fields of rule R3 in
  `manifest`. The parser does report the wrong type, but a caller of `query.Run` does not see that.
- **Fix.** At the least a warning in the response, with a new code. For a strict unit under a request with terms, the
  most restrictive reading is exclusion; record the choice in Q9 and propose the sentence for §4.20.

### R4. A unit without `token_estimate` can be left out under a budget (major, code and case)

- **Evidence.** `hints: {size_bytes: 1001}`, budget 250: excluded as `over_budget`. `SPEC.md:4154-4155` is part of
  the algorithm that `:4145` makes a MUST: such units have "an estimate of 0 — they are always included".
- **Status.** This is a decision (Q4), it is documented, and it is the safer reading. Three things are still wrong.
  The case `budget-size-bytes-rounded-up` is not marked `_open`, though its own `_spec_differs` says that the spec
  returns both units. No request option gives the answer of the text. The comment of `Request` says that a request
  without the added fields "is answered as the specification says", which is not true here.
- **Fix.** Mark the case `_open`. Then either cost `size_bytes` only under an explicit value of
  `on_missing_estimate`, or keep the decision and say in `Request`, the register and the changelog that the default
  departs from a MUST. If the decision is kept, this test goes.

### R5. A clock outside the years 0000 to 9999 (minor, code)

- **Evidence.** `"now": "9999-12-31T23:59:59-10:00"` is year 10000 in UTC. A unit with no `temporal` block is excluded
  as `outside_validity`; `SPEC.md:4424` says that such units are not excluded. It fails closed, but the reason is
  wrong. `0000-01-01T00:00:00+14:00` does the same.
- **Fix.** Refuse the request. `temporal.Day` already gives `temporal_clock_invalid`; the query drops it.

### R6. An audit does not show an unreadable bound (minor, code)

- **Evidence.** `temporal: {valid_until: ["2025-12-31"]}` and `temporal: "2025-12-31"`. An ordinary query never
  returns these units. Under `include_all_temporal` they come back without a `temporal` block and without a warning,
  which reads as "always valid" (`SPEC.md:4424`). `SPEC.md:4457-4459` returns the block so that audit tooling can
  inspect the windows.
- **Fix.** A warning that names the unit.

### R7. The normal form after 30 combining marks (minor, code)

- **Evidence.** The field is `x`, 5 × U+0316, 35 × U+0317; the term is the 35 × U+0317. The field contains the term,
  both are in Form C, and the package finds no match. `norm.NFC` inserts U+034F after 30 marks, at another place in
  the field than in the term. `query.md` line 175 says that "matching is unaffected". Real text does not have such
  sequences, but an author can write one to keep a `not_for` entry from matching.
- **Fix.** Correct the note at least. For the form itself, compose without the stream-safe limit, or state the limit
  in the definition that Q2 proposes.

### R8. U+FB05 and U+FB06 (minor, code)

- **Evidence.** `CaseFolding.txt` 17.0.0 has `FB05; S; FB06`. The package folds both to U+FB05. The other 1,511
  mappings of status C and S agree, and no other code point changes. No answer of a query changes, because the two
  still share one form.
- **Fix.** One exception in `foldRune`, and a vector in `normal-form.json`.

### R9. A null term (minor, code)

- **Evidence.** `{"terms": [null]}` is read as the empty term, which is dropped, so every unit matches with score 0.
  `ParseRequest` documents `request_invalid` for a value of the wrong type. `has_capabilities: [null]` is accepted in
  the same way, but it grants nothing.
- **Fix.** Refuse a null entry in both lists.

### R12. Statements that are not true (minor, documentation)

- `Response.LoadOrder` (`query/response.go:196`): "Units that do not depend on each other keep their rank order";
  `docs/findings-inbox/query.md:536` says the same. This cannot hold in general. With the rank x, y, z and x
  depending on z, the order is z, x, y; y and z do not depend on each other and have changed places.
- `ExcludedSuperseded` (`query/response.go:98`): "successor is a candidate". Since E8 the successor need only be
  selectable.
- The header of `conformance/proposed_query_test.go` says 157 cases, 54 open. There are 167, 63 open.
- `docs/findings-inbox/query.md` has two sections numbered 9.

## 2. Suspected, without a failing test

- `Request.HasCapabilities` nil means "no filter". A Go caller that builds the list with `append` and finds no
  capability passes nil, and every unit is returned. It is documented, but the mistake is easy.
- `Limit` 0 means no limit, while `MaxTokenBudget` 0 is the most restrictive budget.
- `(*Index)(nil).Len()` panics; `Run` accepts a nil index.
- A caller that ignores the errors of `manifest.Parse` can get a unit with a refused path (`../b.md`) as a result with
  an empty `path`. Entries of `units` that are not mappings are absent from the response without a warning.
- `superseded_by` with a wrong type falls back to the root's value or to "not superseded". `kind` and `scope` with a
  wrong type take their default and so pass that filter. The register counts these as describing fields.
- The twenty-first written trigger is used when an earlier one is empty or repeated, while `SPEC.md:2551` counts what
  is declared. Open under A2.
- The demotion does not grow with the strength of the match (`SPEC.md:4379`, SHOULD). Recorded in Q9.
- `ParseRequest("null")` gives a zero request. `Run` then refuses it for the missing `now`.

## 3. Citations

Every `SPEC.md` line cited in section 4 of the register (Q1 to Q14, E1 to E14), in `query/*.go` with its tests, and in
`docs/findings-inbox/query.md` was printed beside the sentence that cites it and compared. The `SPEC §n` references in
`query/*.go` were compared with the headings, and the 24 `_spec_differs` quotations of the cases with the text.

| Where | Written | Right |
|---|---|---|
| Q4, `docs/spec-findings.md:361` | `:4154` for "are always included, since their cost is unknown and presumed small" | `:4154-4155` |
| `guarded-question-short-words`, `guarded-short-term-in-id-and-path`, `guarded-short-term-whole-word` | quote "any trigger contains the term" at `SPEC.md:4129-4133` | The sentence is not in the spec. `:4131` has "Per search term that matches any entry in `triggers` (§4.9), case-insensitive substring." |

No other wrong citation was found. None is wrong in `query/*.go`.

## 4. Planted defects

98 defects, one at a time, through `go test -overlay`; all compiled.

| Area | Planted | Tests of `query` | With `conformance`, `manifest`, `textform` | Model tests |
|---|---|---|---|---|
| Scoring, terms, triggers | 21 | 15 | 18 | 21 |
| Normal form, whole words | 8 | 6 | 7 | 8 |
| `not_for` | 8 | 5 | 8 | 8 |
| Filters | 17 | 15 | 16 | 17 |
| Temporal, supersession | 13 | 13 | 13 | 13 |
| Ordering | 4 | 4 | 4 | 4 |
| Budget, limit | 16 | 13 | 13 | 16 |
| Load order, result fields, question | 11 | 10 | 10 | 11 |
| **Total** | **98** | **81** | **89** | **98** |

The model tests were extended during this run. The first run showed three misses (a guard that counts bytes, an
unstable sort, a limit that overwrites an earlier code) and a later one a fourth (the overlapping match below).
`TestModelRareAnswers` and two words of the generator were added for them, so the last column is not a blind result:
on the first run the model tests missed 3 of the 93 that compiled.

**R10, test gaps.** Missed by every existing test:

1. `matched_alias` is the alias of the first term that matches, not the first alias in the list.
2. `matched_alias` is the last matching alias.
3. Terms are trimmed of white space.
4. The whole-word search continues after a rejected match and not inside it (`a a` in `ba a a`).
5. A unit without an `audience` passes the audience filter. This one fails open.
6. A summary that costs exactly the remaining budget is refused.
7. A summary that is already among the results is returned again.
8. A summary of unknown cost is taken under `on_missing_estimate: exclude`.
9. `path` is returned in normal form. The case runner does not compare `path`.

Missed by the tests of `query` and caught by another package: terms that are only lower-cased, repeated terms counted
twice, a trigger limit of 61, Cherokee folding, the floor of 1 after a demotion, strict exclusion only for the first
entry, the caution of the last entry, and the `tool:` prefix.

**The case runner.** 18 wrong expected values were set in memory: score, reason, order, a lost result, caution text and
absence, `substituted_for`, exclusion code and absence, `budget_exact` value and absence, `budget_used`, `load_order`,
warnings, and four for errors. The runner failed on all 18. It accepts another order of `excluded`, as documented. It
does not compare `path`, `token_estimate`, `summary_unit`, `matched_alias`, `temporal` or `scoring`.

## 5. Checked and found sound

- **Answers.** The model and the package agree on 396,485 generated cases (3,547 more are of class R1). Every
  exclusion code, reason and warning of the package and ten error codes occur in them. This covers scoring, trigger
  limits, `not_for` under both scorers, all filters, `as_of`, supersession chains and cycles, order, budget with
  summaries, limit and warnings. No difference but R1 to R9 was found.
- **Proposed cases.** Package, model and expected values agree on all 167. 52 were derived by hand from the text before
  the expected value was read; all 52 match. The one remark is the missing `_open` (R4).
- **Order and determinism.** All four ordering defects were caught; ties of 200 units keep declaration order.
- **Bounds.** No recursion in the package, and time grows linearly. `NewIndex` takes 6.2 ms for 10,000 units and 88 ms
  for 100,000; `Run` with everything returned under a budget 2.7 ms and 46 ms, with 6 and 61 MB allocated. The slowest
  input found is one long `not_for` entry of one repeated letter against 64 long terms under `guarded`: 36 ms at
  64 KiB, 149 ms at 256 KiB, 601 ms at 1 MiB, 2.4 s at 4 MiB. The default manifest limit is 1 MiB. YAML alias
  expansion is refused by `document`. Times are from one Mac with Apple silicon.
- **Robustness.** Nil and empty manifests, invalid UTF-8, the largest integers, concurrent use of one manifest and one
  index under `-race`, no change of the input, no memory shared between response and index.
- **Fuzzing**, 60 s each, no failure: `FuzzModel` 2.7 million inputs, `FuzzModelRequest` 26.1 million, `FuzzRun`
  20.7 million, `FuzzSplitQuestion` 22.8 million.
- **Question splitting.** 100,000 generated questions agree with the model.
- `go vet ./...` and staticcheck 0.8.2 on `query` and `internal/textform` report nothing. Under
  `go test -race ./query/... ./internal/textform/... ./manifest/... ./conformance/...` exactly the nine `TestReview`
  tests fail.

## 6. Not checked

- The model reads the same register as the package. Where the spec is silent it follows the recorded decision, so it
  does not test whether that decision is right.
- The 115 other proposed cases were compared with the model, not derived by hand.
- The scores and answers of the reference tools that `query.md` quotes in sections 4 and 5: they were out of scope.
- Federation: the package answers for one manifest only.
- Other platforms, 32-bit integers and a Go version other than 1.27.5.
- The `author` and `cmd/dkcp` modules.
