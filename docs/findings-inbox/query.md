# Findings inbox: the query engine

What building the query engine (`query/`) against the proposed fixture cases in `conformance/proposed/query/`
(112 when the work began, 177 when it ended; six of the scorer `hybrid`, finding Q15, came later) showed about the findings in [`docs/spec-findings.md`](../spec-findings.md).
`SPEC.md:n` is a line at tag `v0.34.0`. A case name is a directory of `conformance/proposed/query/`. A record is a file under
`testdata/interop/records/`, written by the interoperability harness from the reference tools at the same tag.

Each finding below is **confirmed** (the engine and the fixtures bear it out), **corrected** (the finding needs a
change, stated here) or **added to** (a case the finding does not settle, decided here with its grounding).
Decisions that belong to no existing finding are in section 3 as E1 to E14.

Every number in this file is asserted by a test in `query/`, named beside it. Existing fixture cases were changed
three times, each time on a decision of the coordinator: `temporal-superseded-successor-no-match` was corrected against
`SPEC.md:3563-3566` (Q6 below), five `not_for` cases were corrected when the baseline scorer was made to
follow `SPEC.md:4372-4373` (section 10), and `budget-size-bytes-rounded-up` when the default budget rule was made to
follow `SPEC.md:4154-4155` (section 11). In no other existing case did an expected value change.

The register has the result of this file: `docs/spec-findings.md` Q1 to Q12 carry a "State: confirmed in code"
block each, Q13 and Q14 are new, and E1 to E14 are a table there. This file keeps the evidence.

## 1. The runner

`TestConformanceProposedQuery` (`conformance/proposed_query_test.go`) runs every case and asserts the totals:

| | Cases |
|---|---|
| Passed (not open) | 106 |
| Open, and the engine agrees with the choice in the case's note | 77 |
| Open, and the engine differs | 0 |
| Failed | 0 |
| Total | 183 |

The suite had 112 cases (91 and 21 open) when the engine was written. All 112 kept their verdicts through the
rebase onto the merged core and through the move of the limiting rules into `manifest`. One verdict then changed
by decision: the open case `temporal-superseded-successor-no-match` expected the old unit back, the engine now
follows the spec text and returns nothing, and the case was corrected (Q6). 45 cases were added (section 7): 12
that are not open and 33 that are. Every expected value of the 45 was derived by hand before the engine ran it,
and all 45 agreed on the first run. The review round added 10 more, all open, and corrected five (section 10). The
independent review added 9, of which 3 are not open, and changed one (section 11).
One more, open, pins a chain with a deprecated middle (`temporal-superseded-chain-middle-deprecated`).

A case may pin optional keys, which the runner compares only when present: `budget_used`, `load_order`, `scoring`
and `warnings` (the codes, in any order), and `path`, `token_estimate`, `summary_unit`, `matched_alias` and
`temporal` of a result. A request that cannot be read is the error `request_invalid`.

Each case is run twice and the two responses are compared byte for byte as JSON. The runner was checked by
mutation: with the trigger award changed from 5 to 4, 32 cases fail; with the caution key taken out of the sort,
`not-for-soft-tie-uncautioned-first` fails.

### The 21 open cases

The engine implements the choice each case made. One line each: the choice, and why it stands.

| Case | Verdict |
|---|---|
| `budget-no-default-limit` | Agrees. The default limit of 5 applies only without a budget (Q5). The design's unconditional cap is the document to change. |
| `budget-summary-fails-predicate` | Agrees. A summary that fails a predicate is not substituted. E7 widens the rule to strict `not_for` and supersession. |
| `budget-summary-is-later-candidate` | Agrees. A summary taken as a substitute is not returned a second time under its own score. |
| `budget-zero-no-estimate` | Agrees. A budget of 0 returns the unit of unknown cost, with `budget_exact: false`. This is Q4's fail-open case; `on_missing_estimate: exclude` closes it (E6). |
| `budget-zero` | Agrees. 0 is the most restrictive budget, not "no budget". |
| `duplicate-id-first-wins` | Agrees. The later duplicate is not a unit for a query: not scored, not returned, not in `excluded`. The response carries the warning `duplicate_unit_id` (E10). |
| `filter-audience-devops-operator` | Agrees since E15: `devops` and `operator` are one value for the filter. |
| `filter-capabilities-empty-list` | Agrees. A present, empty `has_capabilities` is an agent with no capabilities. In Go, a nil slice is "no filter" and an empty non-nil slice is the filter; in JSON, absent or `null` against `[]`. |
| `filter-sensitivity-unit-overrides-root` | Agrees for the two flat fields. E1 adds `visibility.default`, which SPEC §4.16 puts above both. |
| `not-for-first-matching-entry` | Agrees. The caution names the first matching entry in list order, and the demotion applies once. |
| `score-alias-and-id-one-award` | Agrees. An alias shares the one point of id and path, so 9 stays the maximum per term. |
| `score-duplicate-terms` | Agrees. A repeated term is dropped. "Repeated" is judged on the normal form, so `Deploy` and `deploy` are one term. |
| `score-empty-term-ignored` | Agrees. An empty term is dropped. So is a term that is empty after normalisation. |
| `score-id-and-path-one-award` | Agrees. One point, and `match_reason` names every place the term was found (`id`, `path`, `alias`). |
| `score-limit-zero-no-cap` | Agrees. `limit: 0` is no cap. A negative limit is refused (`limit_negative`). |
| `score-trigger-direction` | Agrees. The trigger contains the term, as for intent, id and path. |
| `temporal-as-of-datetime` | Agrees. An `as_of` with a time is an instant. E4 adds what that means for the conflict rule. |
| `temporal-include-all-superseded` | Agrees. `include_all_temporal` skips the supersession step (`SPEC.md:4456-4457`). |
| `temporal-superseded-chain` | Agrees. Whether a successor is itself superseded is not part of "selectable" (`SPEC.md:3563-3566`), so the outcome does not depend on the order of removal. |
| `temporal-superseded-successor-no-match` | **Corrected, then agrees.** The case expected the old unit back, reading "selectable" as "still a candidate". The text defines the word without the terms; the case now expects no result (Q6, register Q14). |
| `temporal-valid-from-explicit-null` | Agrees. A null bound is an absent bound; `manifest` already reads it so. |

## 2. Verdict on the findings

### Q1. Scoring: confirmed, with one addition measured

The table as the baseline (one award per term and field; id, path and alias one field; terms never split) is
implemented and passes every `score-` and `spec-` case.

**Added: substring matching and short terms.** Q1 left open "whether substring matching is the best rule". With
terms that are content words it works. With the terms of a natural question it does not, because the one-letter
and two-letter words of the question are contained in almost every text. Measured on the 30 questions of
`testdata/interop/questions.json` over their manifests (`TestQuestionsAgainstReference`):

| Terms | Unit-question pairs that score above 0, of 1001 |
|---|---|
| All terms of `SplitQuestion`, substring matching | 926 (92.5 %) |
| Terms of three or more code points only (what the reference CLI does) | 718 (71.7 %) |
| All terms; a term shorter than three code points matches whole words only | 769 (76.8 %) |

So `no_match` removes almost nothing, and the short words decide the ranking. Five of the 30 questions have a unit
that is beyond doubt the answer. Its rank:

| Question | Unit | All terms | Without short terms | Short terms as whole words |
|---|---|---|---|---|
| q11 "How do I install the Python parser?" | `parser-python` | 1 | 1 | 1 |
| q12 "Is there a Java implementation?" | `parser-java` | 6 | 1 | 1 |
| q16 "Where is the MCP bridge?" | `bridge-typescript` | 1 | 1 | 1 |
| q17 "How do I set up single sign-on?" | `iam-sso` | 2 | 1 | 1 |
| q28 "Can I export analytics in bulk?" | `analytics-export-api` | 2 | 1 | 1 |

In q12 the term `a` alone matches all 53 units of the manifest and `is` matches 25, each with up to 9 points;
`java` matches one unit. With all terms six units tie at 18 points, and `parser-java` is the sixth of them in
declaration order: its 9 points from `java` count no more than another unit's 9 points from `is`. Against the
ranking with all terms, leaving the short terms out keeps the first result for 23 of the 30 questions and the
first five for 9; matching them as whole words keeps the first result for 23 and the first five for 10.

- **Decided: two named scorers.** `Request.Scorer` is `baseline` (the default) or `guarded`; `Response.Scoring`
  reports it; an unknown name is the error `scorer_unknown`. `baseline` is the table exactly as the spec writes
  it, substring at every length: an implementation asked with explicit `terms` must score as the text says, or
  its scores cannot be compared with another's. `guarded` changes one thing in the table: a term of fewer than
  three code points (`GuardedTermLength`) matches a field only as a whole word, by the word rule of Q12. It also
  has its own `not_for` rule, whole words, where `baseline` has the substring rule of the spec (section 10). The
  callers that turn a question into terms with `SplitQuestion` ask for `guarded`. `TestGuardedScorer` (17 cases),
  `TestGuardedScorerLeavesTheRestAlone`, cases `guarded-*` (open) and `score-short-terms-substring`.
- **Why whole words and not a length filter.** It keeps the words (`a`, `I`, `C`, `Go`, `ID`, `CI` stay usable
  terms), needs no stop list in any language, and in a script without spaces a short term still matches inside a
  run of characters. It does not remove the noise of longer function words (`how`, `the`, `and`): 71.7 % of
  pairs still match without any short term.

**Measured against expected units** (`TestScorersAgainstExpectedUnits`). The question set names no expected
unit, so the 30 questions were labelled for this: `query/testdata/question-expected.json` lists, for each, the
units that are about what it asks, the closest first, written by hand from the ids, intents and triggers of the
manifests before either scorer was run against the labels. 7 questions have two labels (an RFC and its example,
a guide and a skill). The request is the one a caller of `SplitQuestion` makes: the terms and nothing else, on
the evaluation date of the question set.

| | `baseline` | `guarded` |
|---|---|---|
| An expected unit is the first result, of 30 | 23 | 28 |
| An expected unit is in the first five | 28 | 29 |
| An expected unit is returned at all | 30 | 30 |
| Mean reciprocal rank | 0.8563 | 0.9518 |
| With only the first label accepted: first result | 21 | 27 |
| With only the first label accepted: mean reciprocal rank | 0.8145 | 0.9343 |

Rank of the expected unit, q01 to q30:

```text
baseline  2 2 1 1 1 44 1 1 1 1 1 6 1 1 1 1 2 1 2 1 1 1 1 1 1 1 1 2 1 1
guarded   1 1 1 1 1 19 1 1 1 1 1 1 1 1 1 1 1 1 2 1 1 1 1 1 1 1 1 1 1 1
```

- **`guarded` is better on the whole set, and worse nowhere.** It ranks the expected unit higher for 6 questions
  (q01, q02, q06, q12, q17, q28) and lower for none; with one label per question, higher for 8 and lower for
  none. The first result of `guarded` is the first result of `baseline` for 23 of the 30 questions.
- **What neither fixes.** q06, "How is a manifest signed and how are signatures verified?": the expected unit
  ranks 44th and 19th. `signed` and `signatures` are not substrings of the trigger `signing`. q19, "How do we
  release software with zero downtime?": `config-and-update` (zero-downtime auto-update) stands before
  `release-strategies` under both.
- **The limits of the measurement.** 30 questions, four manifests, labels by one person who also wrote the
  scorer. The labels were written before the run and the test pins every rank, so a change of either is visible.
  A larger labelled set belongs to `dkcp eval`.

### Q2. Case-insensitive matching: confirmed, three additions

`Normalize` is NFC, Unicode simple case folding, NFC again, with no locale.

- **Added: one NFC pass is not enough.** Folding can produce a sequence that composes. `J` followed by U+030C
  (combining caron) has no composed form, but its folding `j` + U+030C composes to U+01F0. A second NFC pass after
  folding makes the result stable; without it `Normalize(Normalize(x)) != Normalize(x)`, and a term that went
  through `SplitQuestion` would not match a field that went through the index. `TestNormalizeComposesAfterFolding`,
  `TestNormalizeIdempotent` (every code point, and every cased letter with five combining marks).
- **Added: the Unicode version is part of the rule.** Two implementations fold alike only on the same Unicode
  data. Go 1.27 (`unicode.Version`) and `golang.org/x/text` v0.45.0 (`norm.Version`) are both at 17.0.0;
  `TestUnicodeVersionsAgree` fails if they drift apart. The spec should name a minimum version and say that code
  points unassigned in it are compared as they are.
- **Added: what simple folding does not do.** It maps one code point to one code point. So `STRASSE` does not
  match `Straße` (that needs full folding, ß to ss) and `istanbul` does not match `İstanbul` (U+0130 has no simple
  folding). The reference tools have the same two misses and a third the engine does not have: a medial sigma
  against a final sigma (records `probe-case-folding/*`). This is the price of a rule that never changes the
  length of a text; the finding should say so, so that nobody reads "case-insensitive" as more.
- **Note on the library.** `norm.NFC` writes stream-safe text (UAX #15): after 30 combining marks in a row it
  inserts U+034F. The place depends on what stands before the marks, so it differs between a field and a term, and
  a match was lost (review finding R7; this file said the opposite before). `textform.Normalize` now composes such a
  text itself, by the algorithm of the Unicode standard. `TestNormalizeManyMarks`, `TestComposeAllIsFormC`,
  `TestNormalizeWorkIsBounded`.
- **Cherokee** folds to capitals in Unicode (the capitals were encoded first). `foldRune` handles it; the folding
  of a set of code points is always one member of the set (`TestFoldRuneIsOneFoldingPerSet`, exhaustive). U+FB05 and
  U+FB06 fold to U+FB06, as `CaseFolding.txt` says (review finding R8). `TestFoldRuneIsCaseFolding` compares all
  1512 mappings of status C and S.

### Q3. Alternative scorers: confirmed

The response carries `scoring`, the name of the scorer that was used. The engine has two, `baseline` and
`guarded` (Q1). A request that names none is answered byte for byte as one that names `baseline`
(`TestRequestWithoutExtensionsIsTheSpecRequest`).

### Q4. A unit with no estimate: the default corrected, one addition

Cost is `token_estimate`, else 0 with `budget_exact: false` and the warning `budget_estimate_missing`. Under
`on_missing_estimate: size_bytes` it is `token_estimate`, else `size_bytes / 4` rounded up, else 0 as before. Under
`exclude` the cost is counted the same way, and a unit with neither figure is left out with the code
`estimate_missing`. Section 11 (R4) has the reasons for the default. `TestOnMissingEstimate`.

- **Added: a negative figure is not a cost.** `token_estimate: -5` would enlarge the budget of every unit after
  it. A negative `token_estimate` or `size_bytes` is read as not declared (R3). `TestNegativeEstimateIsNotACost`.

### Q5. Budget selection: confirmed, four additions

- **Added: which summaries may substitute.** See E7.
- **Added: `budget_used`.** The response has `budget_used`, the summed cost of the results as returned, beside
  `budget_exact`. With a budget and a limit both figures describe the results after the cap, not the units the
  walk took. `TestBudgetUsed`, and invariant 5 of `checkInvariants`.
- **Added: a substitute cut by the limit.** When the limit removes a substituted summary, the summary is listed
  as excluded with the code it would have had without the substitution if it had one (`no_match`), else `limit`.
  The original keeps `over_budget`. `TestSubstituteBelowTheLimit`.
- **Added: a summary of unknown cost.** It costs 0 like any unit of unknown cost, so it always "fits" and sets
  `budget_exact: false`. Under `on_missing_estimate: exclude` it is not substituted.

### Q6. Filter order: confirmed

The predicates are evaluated in one fixed order (audience, scope, kind, format, deprecated, sensitivity,
capabilities, staleness, validity window). The order decides only which code a unit gets when it fails two
predicates; it never decides whether a unit is returned. `TestPredicatesCommute` runs each filter alone and all
together, and checks that a unit is returned under all of them exactly when it passes each; `TestPredicateCodeOrder`
pins the codes.

**Corrected: supersession follows the text.** The first version of the engine left a unit out when its
successor was "still a candidate" (passed the predicates, scored above 0, not removed by a strict `not_for`),
which is how the finding read "selectable". `SPEC.md:3563-3566` defines the word: "active as of the evaluation
date and audience/access-eligible". No upstream fixture covers it, so the text decides. `(*unit).selectable`,
`TestSupersession` (23 cases):

- **What counts:** the successor's validity window at the evaluation instant (an unreadable bound is never
  active), and the audience filter of the request.
- **"Access-eligible" has nothing to check.** The words name the unit field `access` (SPEC §4.11;
  `SPEC.md:3098` pairs it with `sensitivity`). The request of §15.2 has no field for the access a caller has, so
  no filter corresponds. No other line of the spec uses "selectable" or "eligible" for a query.
- **What does not count:** the successor's score, and every other filter. A successor that matches no term, is
  deprecated, is of another scope or kind, is above the sensitivity ceiling, is stale, needs a capability the
  agent lacks, or is strictly `not_for` the question still supersedes. The query then returns neither unit.
- **A chain.** Being superseded is not part of the definition. In `a → b → c`, all active, only `c` is returned.
  With `c` not yet valid, `b` is returned and `a` is superseded. With `b` no longer valid, `a` is not superseded
  and is returned beside `c`: only the direct successor counts. The other reading, "selectable" as "would be
  selected", returns `a`, the oldest, in the first chain, so it cannot be what the text means.
- **The step no longer depends on the steps before it.** It reads predicates only. Its place in the order
  decides which code a unit gets that another step leaves out as well: a superseded unit that matches no term is
  `no_match`.
- **A superseded summary** is not returned through its original, whatever code it has
  (`TestSummaryIsNeverReturnedPastAFilter`).
- **The consequence** is register finding Q14: a query can return nothing where the one matching unit is
  superseded by a unit that does not match. Proposed there: return the successor in its place, marked
  `substituted_for`. Not implemented.

### Q7. Dates and time: confirmed, three additions

- **Added: staleness is judged on today, not on `as_of`.** `SPEC.md:4181` says "today − validated_date". A unit
  does not become fresh because the caller asks about a day in the past. `TestStalenessIsJudgedToday`. The spec
  should say this in §15.13, where `as_of` is defined only against the validity window.
- **Added: the conflict rule for an `as_of` with a time.** See E4.
- **Added: a wrong-typed bound, and a wrong-typed block.** `temporal: {valid_from: [2026]}` and `temporal: "2026"`
  both make the unit never active (R3). The same for a wrong-typed root `temporal` block: every unit that does not
  replace the field is never active. `TestLimitingFieldOfWrongType`, `TestRootTemporalOfWrongType`. The rule now
  lives in `manifest.EffectiveTemporal`; the query no longer reads the blocks itself.

### Q8. Undeclared sensitivity: confirmed, corrected in one point

Unknown is excluded under a ceiling with the code `sensitivity_unknown`.

- **Corrected: the finding's order leaves out `visibility`.** See E1. A unit with `sensitivity: public` and
  `visibility.default: confidential` passed a ceiling of `public` in the first version of the engine. The order
  is now `manifest.SensitivityForCeiling`, for the MCP server and the renderer as well.
- **Added: an unknown ceiling is an error.** `sensitivity_max: secret` is refused with `sensitivity_max_unknown`.
  The reference tools let every unit through (record `probe-sensitivity/ceiling-unknown`).

### Q9. `not_for` matching: confirmed, and the rule measured

Direction (the entry contains the term), halving with a floor of 1, the first matching entry, and the tie rule
are implemented as the finding says. The guard is in Q12 below, because it was measured with the question terms.

- **Added: the common-word problem remains, and it is not a matter of length** (register finding Q13, case
  `spec-4-20-not-for-strict-example`). The spec's own strict example
  (§4.20, `SPEC.md:3450-3457`) is a unit `v1-migration-guide` with the intent "How do I migrate from KCP v1 to
  v2?" and the entry "Migration from v2 to v3" under `not_for_strict`. For the question q23, "How do I migrate
  from v1 to v2?", the unit is removed: the question shares `from`, `to` and `v2` with the entry. Substring
  matching removes it, whole-word matching removes it, and a minimum length of up to four characters removes it
  (`from`). So the example the spec gives for the feature excludes its unit for the question the unit exists to
  answer.
- **The alternative Q9 asked to measure** ("fire only when every word of the entry is among the terms") would fix
  that case. It cannot be the rule of this baseline: the cases `not-for-soft-demotion`,
  `not-for-soft-demotion-floor-one` and the other `not-for-` cases that are not open fire on one term of a longer
  entry. Changing it is a decision for the finding, with those cases rewritten.
- **Recommendation to the spec.** Keep "a term that is whole words of the entry" as the baseline, and say in §4.20
  that an entry is matched word by word, so authors write entries of distinctive words. Longer term: `not_for`
  entries are phrases, and a phrase rule (all content words of the entry present) is the right shape; it needs a
  definition of "content word" that the spec does not have.

### Q10. Response shape and errors: confirmed

One envelope: `{error}` alone, or `{scoring, results, excluded, load_order, budget_exact, budget_used, warnings}`.
Field names are the spec's (`unit_id`, `score`, `path`, `token_estimate`, `summary_unit`, `match_reason`,
`caution`, `source_manifest`) plus `matched_alias`, `substituted_for` and `temporal`. A refused request carries
nothing but its error (invariant 1).

- **Added: `source_manifest` is left out for a local unit** where `SPEC.md:4099` prints `null`. `SPEC.md:4119`
  allows both for `caution` ("Absent/`null`"); the same should be said of every optional result field.
- **Added: the `temporal` block** is in a result only under `include_all_temporal` (`SPEC.md:4458`) and only when
  the unit has one, with the effective values (root defaults applied) and only the fields that are set.

### Q11. Editorial: confirmed

`tool:kubectl` and `kubectl` are one capability; any other prefix is part of the value. Capabilities and audience
values are compared exactly, case included (`Kubectl` is not `kubectl`). The spec does not say; identifiers in KCP
are case-sensitive everywhere else.

### Q12. From a question to terms: confirmed, the guard decided by measurement

`query.SplitQuestion` implements the rule of the finding. 29 vectors in
`conformance/proposed/vectors/question-terms.json`, read by `TestConformanceProposedQuestionTerms`.

**What "punctuation" is.** The Unicode general categories P (punctuation) and S (symbol), trimmed from both ends
of each word. S is included because `$`, `+`, `<`, `=`, `^`, `|`, `~` and the back quote are symbols in Unicode
and punctuation to a writer. The cost: `C++` and `C#` become `c`. Punctuation inside a word stays (`api-key`,
`don't`, `v0.34.0`, `docs/a.md`). A zero-width space is not white space in Unicode and does not split.

**Nothing is dropped for being short or common.** The 30 questions give 222 terms; 23 have one character and 38
have two. A stop list is per language and would be a second vocabulary to maintain; a length filter loses real
terms. The guard therefore belongs in matching, not in splitting.

**The guard for `not_for`: whole words, under the scorer `guarded`.** (The scorer `baseline` has no guard: it
matches by substring, as `SPEC.md:4372-4373` says; section 10.) A term fires an entry when the entry contains it
beginning and ending at word boundaries of the entry. A multi-word term such as `end-user login` still fires
"End-user login and session management"; `log` does not fire "login page styling"; `i` does not fire anything but
the word "I".

A word is a longest run of letters, digits and combining marks. Every other character separates words, so
`user` is a word of "End-user" and `v2` is a word of "v2.0". In Han, Hiragana, Thai, Lao, Khmer and Myanmar text,
which is written without spaces, every character is its own word, so matching there stays substring matching; a
run of Katakana is one word. This is simpler than the word boundaries of UAX #29 and agrees with them except
inside words with an apostrophe, a full stop between digits or an underscore, which UAX #29 keeps whole and this
rule splits. Splitting more can only make an entry fire more, never less, and it is a rule two implementations
can write alike without the Unicode word-break tables.

Measured (`TestNotForRuleMeasured`): the terms of the 30 questions against the 19 `not_for` entries that
`SPEC.md` and RFC-0015 give as examples (`query/testdata/not-for-entries.json`, with the source line of each).
No manifest of the upstream corpus declares `not_for`, so the questions cannot be measured on their own
manifests. A pair is one question and one entry. Almost no pair is a question about what its entry excludes
(q01, "How do I get started with KCP?", against "Initial KCP adoption (no prior version)" is one that is), so
nearly every pair that fires is a false alarm.

| Rule | Pairs that fire, of 570 | Questions with a pair that fires, of 30 | Terms that fire |
|---|---|---|---|
| Substring (the spec, the reference tools, the scorer `baseline`) | 345 | 29 | `i` 224, `a` 126, `do` 32, `an` 24, `how` 20, `the` 18, `in` 12, ... |
| Substring, terms of 2 or more | 130 | 29 | `do` 32, `an` 24, `how` 20, `the` 18, `in` 12, ... |
| Substring, terms of 3 or more | 61 | 28 | `how` 20, `the` 18, `and` 6, `for` 4, `kcp` 3, ... |
| Substring, terms of 4 or more | 11 | 8 | content words 8, `from`, and `work` 2 (inside "workflows") |
| **Whole words (the scorer `guarded`)** | **43** | **25** | `how` 20, `and` 6, `for` 4, `to` 3, `kcp` 3, `from`, `v2`, content words 8 |
| Whole words, terms of 4 or more | 9 | 6 | content words 8, `from` |

Why whole words and not a minimum length:

1. It removes the defect of the finding at its cause. `i` fires 224 pairs because it is a letter of other words.
   As a whole word it fires none.
2. A minimum length is a number without a ground. Three still fires 61 pairs, through `the` inside
   "authentication", `run` inside "runbook" and `not` inside "Notification"; four drops `api`, `sso`, `vpn`, `jwt`
   and `eu`, the very words a `not_for` entry is written with.
3. Whole words fire nothing that a reader of the entry would not call a word of the entry. What is left (43
   pairs, from 46 matches of a term) is words that the question and the entry share. 38 matches are function
   words and names: 20 of them are `how`, from the one entry "How to implement event sourcing (see implementation
   guide)" (`RFC-0015:188`). 8 are content words of a shared subject, such as `authentication` in a question
   about MFA against "Identity and authentication". That is Q9's problem and needs Q9's answer.
4. It is the same rule in every language, and it is already the rule of `SplitQuestion`: a term is a word.

Against the reference bridge (`TestNotForProbesAgainstReference`, record
`kcp-mcp/query.json`, case `probe-not-for-strict/without-the-word`): for "how do I configure api tokens" the
bridge removes the strict unit `api-authentication` and puts a caution on the soft one, because of the term `I`.
The engine returns both without a caution, as the reference CLI does (which drops `I` for its length).

**Bounds.** `SplitQuestion` is the first code to touch text from a client, so it has limits of its own and
returns `([]string, *Error)`. It refuses, and never cuts: a question that is silently cut is another question,
and rule 4 of the project asks for a refusal with a code.

| Refused | Code | Limit |
|---|---|---|
| A text longer than the limit; nothing is read | `question_too_long` | `MaxQuestionBytes`, 8 KiB |
| Text that is not valid UTF-8 | `question_invalid` | |
| More different terms than a request may carry | `too_many_terms` | `MaxTerms`, 64 |
| A term longer than a request may carry | `term_too_long` | `MaxTermLength`, 256 code points |

The term limits are checked on the normal form, which can be longer than the text (U+0958 is two code points in
NFC). What the function returns, `Run` always accepts. `TestSplitQuestionBounds` (18 cases, each bound at the
limit and one past it), `TestSplitQuestionNormalFormCanGrow`, `FuzzSplitQuestion`.

- **The rule is in one place.** `notForRule` in `query/notfor.go`; the unit step, the root `not_for` warning and
  the check of a substitute all use it (`TestNotForRuleIsUsedEverywhere`).
- **Proposed spec text (§15.11).** "A `not_for` entry matches when it contains a query term that begins and ends
  at word boundaries of the entry, after the normalisation of §15.4. A word is a longest run of letters, digits
  and combining marks (Unicode general categories L, Nd and M); each character of a script written without
  spaces is a word of its own."

## 3. Decisions no finding covers

### E1. A sensitivity ceiling and `visibility` (adds to Q8)

- **Evidence.** §15.2 says "units above the ceiling are excluded" (`SPEC.md:4077`) and never names `visibility`.
  §4.16 puts `visibility.default` above the unit's `sensitivity` ("When both `visibility` and `sensitivity` are
  declared on a unit, `visibility` takes precedence", `SPEC.md:3114`) and says an agent that cannot determine its
  environment or role "MUST treat `visibility.default` as the effective visibility" (`SPEC.md:3099`). A query
  request has no environment and no role.
- **Chosen.** The ceiling is compared with: the `visibility.default` of the unit's own block; else the unit's
  `sensitivity` and its `compliance.sensitivity` (`SPEC.md:641` calls them equivalent; when both are written, the
  higher); else the root `visibility.default`; else the root `compliance.sensitivity`.
  `manifest.SensitivityForCeiling` with `TestSensitivityForCeiling` (36 cases) in `manifest`;
  `TestSensitivityUnderACeiling` (26 cases) checks the filter in `query`.
- **Three points decided by R3.**
  1. A value that is written but is not a level (wrong type, unknown word) makes the sensitivity unknown. Nothing
     lower in the order stands in for it.
  2. A unit that states its own `sensitivity` under a **root** `visibility.default` gets the higher of the two.
     The precedence list of §4.16 puts `visibility.default` first; every other root default in KCP yields to the
     unit's own value; and `SPEC.md:3114` speaks only of both "declared on a unit". The two readings give
     different answers, so the engine takes the one that denies.
  3. The levels in `visibility.conditions` are not read. They apply in an environment the request does not name.
- **A weakness in the spec's rule.** `SPEC.md:3099` is fail-open when a condition raises the level: with
  `default: public` and a condition "in production: restricted", an agent that does not know where it runs is
  told `public`. The sentence forbids assuming "the most permissive condition" and then names the default, which
  may be more permissive than every condition. Proposed: the request gains `environment` and `agent_role`; without
  them the effective level is the highest of the default and all conditions.
- **Not measured.** No probe of the harness has a `visibility` block, so what the reference tools do is not
  recorded.

### E2. The request is checked before anything is read

`ParseRequest` refuses unknown fields, duplicate names, names in another case, invalid UTF-8 and trailing data
(`request_invalid`), and input over 64 KiB. It also refuses a field of text that is written and empty, a null entry
in a list and the request `null`: each would read as "not set". The Go type `Request` has no way to tell `""` from
"not set", and documents that `""` is the second. A filter that is misspelled must not be a filter that is silently
off: `sensitivty_max: public` would return restricted units. Further codes, one per cause: `now_missing`, `now_invalid`,
`too_many_terms` (64), `term_too_long` (256 code points), `term_invalid`, `sensitivity_max_unknown`,
`max_token_budget_negative`, `limit_negative`, `on_missing_estimate_unknown`, `too_many_capabilities` (1024),
`federation_scope_unknown`, `as_of_invalid`, `temporal_query_conflict`, `manifest_missing`. The spec has one
error code (`SPEC.md:4465`); the registry Q10 asks for needs these.

### E3. `federation_scope: declared` is answered locally, with a warning

`SPEC.md:4212-4213`: an implementation without federation "MUST treat it as `local` and MUST NOT return an
error". The engine does, and says so in the warning `federation_scope_local`. A caller that asked for the
federation and got one manifest should be able to see it; the MUST forbids an error, not a warning. An unknown
value of the field is an error.

### E4. The conflict rule for `as_of`

`SPEC.md:4463-4465`: `as_of` "(a date other than today)" with `include_all_temporal` is
`temporal_query_conflict`. The engine refuses every `as_of` under `include_all_temporal` except a date equal to
today's UTC date. An `as_of` with a time is an instant, not "today", and is refused even when the instant is
within today: it asks for a point in time, and `include_all_temporal` asks for no point in time.
`TestAsOfTodayIsNoConflict`. The reference CLI lets `include_all_temporal` win silently (record
`kcp-cli/query.json`, case `probe-temporal-date-datetime/conflict`).

### E5. Two request fields the spec does not have: `kind` and `format`

The brief for the engine asks for them as filter predicates; neither §15.2 nor the design (§5) has them. They
compare the unit's effective `kind` (default `knowledge`) and its `format`, exactly. New exclusion codes `kind`
and `format`. `TestKindAndFormatFilters`. **Decided: they stay, as dkcp extensions.** The MCP port and the brief
name them; the spec does not define them, and the doc comments, the README of the fixtures and the register say
so. A request that sets neither is not filtered by kind or format (`TestKindAndFormatAreOptIn`), and over every
fixture case a request without the added fields is answered as the spec's request
(`TestRequestWithoutExtensionsIsTheSpecRequest`).

### E6. `on_missing_estimate` and the code `estimate_missing`

Q4 proposes the field with two values. Implemented: `include` (default), `size_bytes` or `exclude`.
`TestOnMissingEstimate`, `TestOnMissingEstimateExclude`, cases `budget-size-bytes-is-not-an-estimate`,
`budget-size-bytes-rounded-up` and `budget-missing-estimate-excluded`.

### E7. Which summary may stand in for its original (adds to Q5)

The fixtures settle a summary that fails a predicate. The engine applies one rule to every step: a summary is
substituted only when it was itself a candidate at the budget step, or was left out for `no_match` alone. So a
summary is never returned past a predicate, past its own strict `not_for` match (judged against the same terms
even though it scored 0), or past supersession. `TestSummaryIsNeverReturnedPastAFilter` (6 cases).

- A substitute carries the original's score, reasons and caution: they say why this place in the ranking was
  earned. The summary's own soft `not_for` is not looked at. An earlier version gave the substitute its own
  caution when the original had none; the fuzz invariants showed a cautioned result then standing before an
  uncautioned one of the same score. `TestSubstituteCarriesCaution`.
- `matched_alias` is left out of a substitute: the alias is the original's.
- A unit that names itself as its summary is skipped (`TestSummaryOfItself`).

### E8. A supersession cycle

`SPEC.md:3568`: cycles "MUST be detected and reported as a manifest error". That is the validator's part. A
consumer still has to answer (R1). With `a` superseded by `b` and `b` by `a`, each has a selectable successor,
both are left out, and the query returns neither version. Recovery: walking the units in declaration order, the
`superseded_by` entry that closes a cycle is dropped, and the response carries the warning
`temporal_superseded_cycle`. In the example `b` loses its entry, `a` is superseded and `b` is returned.
`TestSupersessionCycle`. `superseded_by` is inherited from the root field by field like the bounds
(`SPEC.md:3567`, `TestSupersededByRootDefault`).

### E9. Limiting fields of a wrong type (R3 applied)

| Field written with a wrong type | Read as |
|---|---|
| `requires_capabilities`, or one entry of it | requires a capability nobody has: fails every capability filter, passes without one |
| `not_for`, or one entry of it, with terms in the request | may match: a strict unit is left out (`not_for_unreadable`), any other gets a warning (Q9). A summary that stands in carries the caution of the unit it replaces (E7), so the warning names that unit |
| `path` | the unit is left out (`path_invalid`) |
| `audience`, or one entry of it | an entry that cannot be read admits nobody |
| `sensitivity`, `compliance`, `visibility` | unknown sensitivity (E1) |
| `temporal`, `valid_from`, `valid_until` | never active |
| `validated`, with a `max_age_days` in force | stale (`temporal.Stale` already does this) |
| `freshness_policy` or its `max_age_days` | an age limit of 0 days: a unit validated before today is stale; the root policy does not stand in for an unreadable unit policy |
| `token_estimate`, `size_bytes` (also negative) | not declared: cost unknown |

`TestLimitingFieldOfWrongType`, `TestNotForThatCannotBeRead`, `TestUnitWithARefusedPath`,
`TestUnitWithoutAudienceFailsTheFilter`.

**Fields that do not limit** count as not declared, which `SPEC.md:150-151` requires of the booleans. The unit is
returned, and the warning `wrong_type` names it when the request made the query read the field:

| Field | Warning when |
|---|---|
| `deprecated` | `exclude_deprecated` is on |
| `scope`, `kind` | the request filters on it |
| `not_for_strict` | terms were given, and an entry matched or cannot be read |
| `temporal.superseded_by` | always: a newer version may exist |
| `depends_on`, or one entry of it | the unit is a result, or a result depends on it: `load_order` may lack an edge |
| `units`, or one entry of it | always: the entry has no id to list as excluded |

A window that cannot be read gives `validity_unreadable` under `include_all_temporal`. A trigger or an alias that
cannot be read can only lower a score and is not reported. `access` is not read: a request does not say what access
the caller has. `TestFieldsReadAsUndeclaredAreReported`, `TestUnitsThatAreLost`.

The rows for sensitivity, the temporal fields and the freshness policy are now rows of the one table in
`manifest` (`manifest.LimitingFields`), and the query reads them through `SensitivityForCeiling`,
`EffectiveTemporal` and `EffectiveFreshnessPolicy`. One reading changed with the move: an unreadable
`max_age_days` used to make every dated unit stale; as an age limit of 0 days it leaves a unit validated on the
evaluation date fresh. `requires_capabilities`, `not_for` and the costs stay in `query`: the first two have no most restrictive
value to give, and a cost is not a limiting field of the model.

### E10. Units without an identity

A unit without `id` cannot be named in a result or in `excluded`, so it is not a unit for a query. A later unit
with an id already seen is dropped (P5, first wins). Each kind gives one warning for the whole manifest
(`unit_id_missing`, `duplicate_unit_id`) with the count, not one per unit, so a manifest of 10,000 bad units
does not make a response of 10,000 warnings. `TestUnitsWithoutIdentity`. The invariant "every unit is a result
or excluded, once" is stated over the first unit of each id.

### E11. Trigger limits are applied by the query (P8)

`SPEC.md:2550-2554`: at most 20 triggers of at most 60 characters; parsers SHOULD truncate and ignore the rest.
The recovery is `Unit.EffectiveTriggers` in `manifest`, which the index calls: the first 20 triggers, each cut
to 60 code points. A term that only the 21st trigger or the 61st character contains does not match
(`TestTriggerLimits`). The reference tools match both (records `probe-trigger-limits/*`). "Characters" is read as
code points; the spec should say which unit it means.

### E12. A root `not_for` match is a warning

The README says a root-level `not_for` "changes nothing" in the results. When an entry of the root `not_for`
matches the terms, by the same rule as for a unit, the response carries the warning `manifest_not_for_match`
with the entry: the manifest says it is the wrong place for this question, and a caller that searches several
manifests can use that. `TestNotForRuleIsUsedEverywhere`.

### E13. Aliases in results

`SPEC.md:1722` requires search to match aliases; `SPEC.md:1747` names `matched_alias`. A term found in an alias
gives the reason `alias`. `matched_alias` is the first alias in list order that contains any term, as written in
the manifest. `TestMatchedAlias`.

### E14. Load order

The response has `load_order`: the results again, with every unit after the units it depends on
(`depends_on`, read through `manifest.Dependencies().Kept`, so dangling and cyclic edges are already dropped).
Dependencies are followed through units that are not results, so `a → b → c` with `b` filtered out still puts
`c` before `a`. The walk goes from each result in rank order and
places what it needs before it. The rank order is therefore kept only where no result depends on another: with the
rank `x, y, z` and `x` depending on `z`, the order is `z, x, y`. The walk is iterative; a chain of
12,000 units does not grow the stack (`TestLoadOrder`, 8 cases; `TestLoadOrderLongChain`). The spec has no such
field; the design (§5) asks for it.

## 4. The worked examples of SPEC §15.10

Run through the engine on the manifests the harness reconstructed (`testdata/interop/queries/spec-15-10-*`), with
the terms the spec prints. `TestSpecWorkedExamples` asserts the dkcp columns; each value is derived by hand in the
test. The reference columns are the records `kcp-cli/query.json` and `kcp-mcp/query.json`. `→` marks a summary
returned for its original.

| Example | The spec prints | dkcp, terms as printed | dkcp, terms split into words | Reference CLI | Reference bridge |
|---|---|---|---|---|---|
| §15.10.1 (`SPEC.md:4234`) | `submit-expense-report` 10, `expense-policy-eu` 5, `expense-approval-workflow-tldr` 3 (→) | 10, 5; the third unit is `no_match` | 17, 11, `expense-approval-workflow-tldr` 4 (→) | 18, 12, `expense-approval-workflow` 4, `expense-approval-workflow-tldr` 1 | as the CLI |
| §15.10.2 (`SPEC.md:4279`) | `deploy-overview` 6 `[trigger, path]` | `deploy-overview` 9 `[id, intent, path, trigger]`; `deploy-to-prod` excluded, `capabilities` | the same (one word) | `deploy-to-prod` 10, `deploy-overview` 10 | refuses the manifest as printed (no `audience`); with it added: 10, 10 |
| §15.10.3, the three units in one manifest (`SPEC.md:4319`) | `api-key-rotation` 6, `oauth2-token-exchange` 5, `portal-getting-started` 1 | 6 `[id, path, trigger]`, 5 `[trigger]`; `portal-getting-started` is `no_match` | the same | 7, 5 | 7, 5 |
| §15.10.3, the hub as printed | (federated results) | no result; warning `federation_scope_local` | the same | no result | no result |

What the table shows:

- **On these manifests no example comes out as printed**, from the engine or from either reference tool.
- **§15.10.1.** With the terms as printed (`"expense report"`, `"reimbursement"`), the third unit's intent has
  the word "expense" and not the term, so it scores 0. The printed shape (two units and the substituted summary)
  appears when the terms are split into words, which is what the comment at `SPEC.md:4269` assumes, with scores
  17, 11, 4. It also appears with the printed scores when the intent contains the whole term (case
  `spec-15-10-1-budget-summary`). The reference tools have no budget step: they return the 6000-token original
  under a budget of 4000.
- **§15.10.2.** 9, not 6: the intent contains `deploy` inside "deployment" (Q1). The reference tools have no
  capability filter and count id and path separately (10).
- **§15.10.3.** The engine's 6 and 5 are the printed scores of the first two units. The third unit cannot score:
  neither its id nor its path contains a term (Q1).

## 5. Every probe of the harness against the reference records

`TestProbesAgainstReference` runs the 57 probe and worked-example requests of `testdata/interop/queries/` and logs
each answer beside the two records (`go test -v -run TestProbesAgainstReference ./query`).

| Against | Cases | The same units in the same order | And the same scores |
|---|---|---|---|
| Reference CLI | 57 | 27 | 19 |
| Reference bridge | 57 | 34 | 23 |

On the 30 natural questions (`TestQuestionsAgainstReference`): the engine's first result is the CLI's for 15 and
its first five are the CLI's for 8. The bridge answers 14 of the 30 (it refuses upstream's own manifest, whose
signature does not verify at the tag); of those the first result is the same for 10 and the first five for 10.
The engine is closer to the bridge because both keep every word; the CLI drops words of one and two characters.

Where the units differ, by cause. Every difference is a rule of the baseline, not a defect found in the engine.

| Cause | Probes | Finding |
|---|---|---|
| The reference tools have no budget step | `probe-budget/budget-1000`, `budget-0`, `spec-15-10-1` | Q4, Q5 |
| No capability filter (CLI); the manifest refused (bridge) | `spec-15-10-2*` | Q1, interop N5 |
| No staleness filter | `probe-staleness/exclude-stale` | Q7 |
| Undeclared sensitivity passes a ceiling; the root default is ignored; an unknown ceiling passes everything | `probe-sensitivity/*`, `probe-sensitivity-root/ceiling-public` | Q8 |
| Bounds compared as strings; unquoted YAML dates | `probe-temporal-date-datetime/date-same-day`, `datetime-morning`, `datetime-afternoon` | Q7, interop N4 |
| The conflict is not an error (CLI) | `probe-temporal-date-datetime/conflict` | Q10, E4 |
| Punctuation stays on the word | `probe-punctuation/comma`, `question-mark` (CLI) | Q12 |
| A medial sigma does not match a final sigma | `probe-case-folding/sigma` | Q2 |
| A duplicate id: the CLI searches both units, the bridge only the last | `probe-duplicate-id/second`, `both` (CLI), `first` (bridge) | P5, E10 |
| Aliases are not searched (CLI) | `probe-alias/alias-term` | Q10, E13 |
| No terms: an error (CLI), nothing (bridge), every unit at 0 (dkcp) | `probe-empty-query/no-terms` | Q10 |
| The 21st trigger and the 61st character match | `probe-trigger-limits/*` | P8, E11 |
| A demoted unit stands before an equal undemoted one | `probe-not-for-soft/demotion`, `probe-not-for-strict/shared-word` (CLI) | Q9 |
| The word "I" fires `not_for` (bridge) | `probe-not-for-strict/without-the-word` | Q12 |
| No audience, scope or deprecated filter (CLI) | `probe-request-filters/*` | Q6 |
| Words of one and two characters dropped (CLI) | `probe-multi-word/*` | Q12 |

Where only the scores differ, the cause is one of two: the reference tools count every (term, trigger) pair and
count id and path separately (Q1), or the bridge adds a caution to every result under `include_all_temporal`
(Q10).

## 6. Determinism, bounds and invariants

- **Determinism.** No map is iterated to build a response. `TestRunIsDeterministic` runs every fixture case from
  eight goroutines, on one shared `Index` and on a second built from a second parse, and compares the JSON bytes;
  it runs under the race detector in `just check`. `TestNowIsTheOnlyClock` checks that the answer follows
  `Request.Now`.
- **Bounds.** `MaxTerms` 64, `MaxTermLength` 256 code points, `MaxCapabilities` 1024, `MaxRequestBytes` 64 KiB,
  `MaxQuestionBytes` 8 KiB for `SplitQuestion`. The text of a manifest is normalised once, in `NewIndex`. A query costs the size of that text times the number
  of terms, plus one sort.
- **Measured** (Apple M5 Ultra, `go test -bench . ./query`): 10,000 units with eight terms, every filter and a
  budget, 6.5 ms; three terms and the first five, 3.2 ms; `NewIndex` on 10,000 units, 11 ms.
  `TestTenThousandUnits` bounds each at 5 s. `TestCostGrowsWithTheManifest` checks that ten times the units do
  not cost more than forty times the time. After the rebase and the second scorer the figures were taken again
  on the same machine under a load average of about 100, side by side with the code before the change: 14 to 18
  ms against 17 ms for the heavy request, 7 to 9 ms against 8 ms for the first five. No difference shows through
  the noise; the baseline scorer still calls the substring comparison directly.
- **Invariants.** `checkInvariants` (`query/invariants_test.go`) states seven: an error and nothing else, or an
  answer; every unit a result or excluded, once, with a known code, in declaration order; the results sorted by
  the rule (score, uncautioned first, declaration order, a substitute at its original's place); the limit; the
  budget (`budget_used` is the cost of the results and never above the budget, whether or not `budget_exact`);
  the load order respects the dependencies; a second run gives the same bytes. It runs on every fixture under
  nine requests and in `FuzzRun`, on arbitrary request JSON and manifests of up to 16 KiB. On the rebased code
  with both scorers, `FuzzRun` ran for 60 seconds (6.0 million executions) and `FuzzSplitQuestion`, now on text of
  any length, for 60 seconds (5.0 million), without a failure. Before the rebase `FuzzRun` had run for 105
  seconds (28 million executions).
- **The two scorers are related by a test.** A whole word of a text is a substring of it, so whatever `guarded`
  matches `baseline` matches too, in the scoring table and in the `not_for` step. With no budget and no limit, a
  unit that `guarded` returns `baseline` returns or leaves out as `not_for_strict`; a caution under `guarded` is
  a caution under `baseline`; and where both return a unit and agree on the caution, the `guarded` score is not
  the higher (`TestGuardedMatchesAreBaselineMatches`, every fixture manifest under eleven sets of terms).
- **Two defects the invariants found in the engine**, both fixed: `budget_used` and `budget_exact` were computed
  before the cap (seen on the fixture `budget-with-limit`, whose `expected.json` has no `budget_used` to catch
  it); and the substitute's own caution, described in E7.

## 7. The 45 cases added

New directories only. Every expected value was derived by hand, in the `_derivation` of the case, before the
engine ran it. "Open" means `_open: true`: the spec is silent or reads two ways, or the case is about something
dkcp adds.

| Case | Rule | Open |
|---|---|---|
| `not-for-one-letter-term` | The term `i` does not fire an entry that only has the letter inside its words | |
| `not-for-term-inside-word` | `work` does not fire "Workflows of the build system" | |
| `not-for-multi-word-term` | `session management` fires "End-user login and session management" and not "Obsession management" | |
| `not-for-unspaced-script` | In Han text every character is a word, so a term fires inside a run of characters | yes: the definition of a word |
| `not-for-root-warning` | A root `not_for` match changes no result; warning `manifest_not_for_match` | yes |
| `score-fold-then-compose` | `J` + U+030C in the term, U+01F0 in the trigger | |
| `score-trigger-21st`, `score-trigger-61st-character` | The trigger limits; the second has a two-byte character, so a cut by bytes scores 0 | |
| `score-short-terms-substring` | The baseline on the words of a question: the unit that shares only letters comes first | |
| `filter-sensitivity-visibility-default` | A unit's `visibility.default` before its flat `sensitivity`; conditions are not read | |
| `filter-sensitivity-visibility-root` | A root `visibility.default` and a unit `sensitivity`: the higher | yes |
| `filter-capabilities-wrong-type`, `filter-stale-policy-wrong-type`, `temporal-bound-wrong-type` | E9 | |
| `filter-stale-with-as-of` | Staleness is judged on today | yes |
| `temporal-as-of-datetime-today-conflict` | E4 | yes |
| `temporal-superseded-cycle` | E8 | yes |
| `temporal-superseded-chain-last-not-valid`, `-chain-middle-not-valid` | A chain, by the definition of selectable (Q6) | yes |
| `temporal-superseded-successor-deprecated`, `-above-ceiling` | A successor that a filter removes still supersedes (Q6) | yes |
| `budget-summary-strict-not-for`, `budget-summary-superseded` | E7 | yes |
| `budget-substitute-carries-caution` | E7 | yes |
| `budget-negative-estimate` | Q4 | yes |
| `budget-missing-estimate-excluded` | E6 | yes: the field is not the spec's |
| `error-*`, 11 cases, one per request error code | E2 | yes: the codes are this suite's |
| `load-order-dependency-first`, `load-order-through-unreturned-unit` | E14 | yes: the field is not the spec's |
| `guarded-question-short-words`, `-short-term-whole-word`, `-three-characters`, `-short-term-in-id-and-path`, `-unspaced-script` | The scorer `guarded` (Q1) | yes |
| `spec-4-20-not-for-strict-example` | The strict example of §4.20 as printed is excluded for the terms of its own intent (register Q13) | |

Left out of the list first proposed here: `score-matched-alias` (the `score-alias-*` cases cover the reason
`alias`, and `matched_alias` is not a key of `expected.json`) and `temporal-as-of-today-include-all` (the case
`temporal-as-of-today-with-include-all` exists). Two error codes have no case: `term_invalid` (a term that is not
UTF-8 cannot be written in JSON) and `too_many_capabilities`.

## 8. What was owed, and where it went

The first version of this section listed what the work needed from others. All of it is done:

- **The trigger limits** are `Unit.EffectiveTriggers` in `manifest`; `maxTriggers`, `maxTriggerLength` and
  `cutRunes` are gone from `query/index.go`.
- **The invalid state of a limiting field** is kept by the model. `EffectiveTemporal` reads a `temporal` block
  that is not a mapping as two invalid bounds; `EffectiveFreshnessPolicy` reads an unreadable policy or
  `max_age_days` as 0 days; `EffectiveVisibility` reads an unreadable block or default as `restricted`; none of
  the three falls back to the root for a unit field that is written. Each is a row of `manifest.LimitingFields`
  with a case in `TestLimitingFieldsReadAsMostRestrictive`, and `Manifest.Map` shows the last two. The query
  reads no block of the model directly any more, and takes its units from `Manifest.EffectiveUnits`.
- **One function for the sensitivity of a unit under a ceiling** is `manifest.SensitivityForCeiling`, with
  `manifest.SensitivityRank`. It differs from `EffectiveSensitivity` in one point, on purpose: an unreadable
  value is unknown, not `restricted`, because a ceiling of `restricted` would otherwise return the unit.
- **The owed lines** are written: `CHANGELOG.md`, the two READMEs under `conformance/proposed/`, and the query
  findings of `docs/spec-findings.md`.

Still open, for others:

- **Rule R5 of the register** lists supersession among the order-sensitive steps. By `SPEC.md:3563-3566` it is
  not (Q6). The rule is outside the query findings and was left as it stands.
- **`docs/findings-inbox/fixtures.md`** describes the candidate reading of "selectable" as pinned (its Q6 entry).
  The case it names is corrected; the file is not mine.
- **The design (§5)** has `Scorer` as a function value and `Run(m, req, now)`. The engine has a scorer name in
  the request and the time in the request, so that a request is one JSON object and a response can say how it
  was scored.

## 9. The dependency

`golang.org/x/text` v0.45.0 is added to the root `go.mod`. The query imports one package of it,
`golang.org/x/text/unicode/norm`, which brings `golang.org/x/text/transform` with it. `go list -deps ./query`
shows the standard library, this module, the YAML parser and those two packages. The Go standard library has
case mapping (`unicode.SimpleFold`) and no normalisation, which is why the dependency is needed.

## 10. The review round

Pull request #18 was reviewed with no critical finding. What the review and the rebase onto the merged core
changed, by point. Every number is asserted by the test named beside it.

### One normal form

The normal form of matching (NFC, simple case folding, NFC) moved from `query` into the leaf package
`internal/textform`, which imports the standard library and `golang.org/x/text/unicode/norm` and nothing of this
module (`TestPackageIsALeaf`). `query.Normalize` calls it, and so does `manifest.TriggerKey`, which had its own
simple case folding. "Two triggers of a unit are the same" and "a term matches a trigger" are now one comparison:

- two triggers with one key match exactly the same terms;
- two triggers with different keys are told apart by one of them used as the term
  (`TestTriggersWithOneKeyMatchTheSameTerms`, 40 spellings, every pair).

**What changed:** two triggers that differ only in Unicode normalization form are one trigger, in the first
spelling: `caf\u00E9` and `cafe\u0301`, and `J\u030C` and `\u01F0`, which compose only after folding. Before,
they were two triggers that no query could tell apart. Compatibility forms stay apart (`\uFB01` is not `fi`): the
form is Form C, not Form KC.

**What is affected:** nothing that existed. `TestConformanceTriggerNormalFormTouchesOnlyItsOwnCases` reads every
manifest under `conformance/` and `testdata/` (429 manifests, 847 units, 1218 triggers) and lists the units with
two triggers that have one key and differ by more than letter case: the two fixtures written for this change, and
no other. One existing trigger is not in Form C, in the query case `score-nfc-normalisation`, and it has no
second spelling beside it. The upstream suite stays at 67 passed. New:
the validation pair `triggers/triggers-differ-only-in-normal-form` (open with A2), the query case
`score-trigger-repeated-normal-form`, and 35 vectors of the form itself (39 since section 11), derived by hand from the Unicode data
files (`conformance/proposed/vectors/normal-form.json`, `TestConformanceProposedNormalForm`).

One thing the cut decides: the 60 code points of a trigger are counted on the value as written, before the
normal form. A trigger written with decomposed letters is cut after fewer letters than the same trigger written
composed. The spec counts "characters" of the value (`SPEC.md:3670`), so the count stays on the value.

### Empty and repeated triggers in the query

The merged core leaves an empty trigger and a repeated one out of a unit before it counts the 20. No query case
had either, so no expected value changed. Three cases now pin the consequence for a query, all open with A2:
`score-trigger-repeated` (the 21st written trigger is the 20th read, and scores), `score-trigger-empty` (two empty
entries take none of the 20 places) and `score-trigger-repeated-normal-form`.

### `not_for`: the spec text under `baseline`, whole words under `guarded`

The review found that `ScorerBaseline` was documented as the spec read strictly while its `not_for` step matched
whole words. Decided by the coordinator, and nothing in the measurements speaks against it: `baseline` follows
`SPEC.md:4372-4373` exactly, substring, and `guarded` matches whole words. The measurement of section 4 is the
reason `guarded` exists: by substring 345 of 570 pairs fire, in 29 of 30 questions; by whole words 43.

- **The scorer measurement did not move.** `TestScorersAgainstExpectedUnits` gives the same ranks and figures as
  before (first result 23 and 28 of 30, mean reciprocal rank 0.8563 and 0.9518). The five manifests of the
  question set have no `not_for` entry, on a unit or at the root, so the `not_for` rule cannot enter that
  measurement. The test now asserts this.
- **The comparison with the reference tools moved by one probe** (`TestProbesAgainstReference`):
  `probe-not-for-strict/without-the-word`. The word "I" removes the strict unit in the bridge and now under
  `baseline` too; the CLI, which drops short words, keeps it. Same units as the CLI: 26 of 57 (27 before). Same
  units as the bridge: 35 (34 before). The scores agree as before, 19 and 23.
- **Five cases corrected, by hand.** `not-for-one-letter-term` (the strict unit is now left out),
  `not-for-term-inside-word` (score 4 with a caution, was 8) and `not-for-multi-word-term` (both units 2 with a
  caution, in declaration order) have new expected values. `not-for-unspaced-script` and
  `spec-4-20-not-for-strict-example` keep theirs with a derivation by substring; the first is no longer open,
  because substring needs no definition of a word. Each says in its `_note` what it pinned before.
- **Five cases added**, the same manifests and terms under `guarded`, all open: `guarded-not-for-one-letter-term`,
  `-term-inside-word`, `-multi-word-term`, `-unspaced-script` and `guarded-spec-4-20-not-for-strict-example`. The
  notes of the five earlier `guarded-` cases now name the second difference.
- **The relation of the scorers changed.** "The `guarded` score is never above the `baseline` score" no longer
  holds: where `baseline` demotes a unit for a term inside a word, `guarded` does not. What holds is in section 6.

### Two warning codes declared in `diag`

`federation_scope_local` and `manifest_not_for_match` were emitted as codes of a `diag.Diagnostic` and declared
only in `query`. They are now `diag.FederationScopeLocal` and `diag.ManifestNotForMatch`, with the same values,
and `TestWarningCodesAreDeclaredInDiag` reads `diag/codes.go` and checks every warning that any fixture case
produces. The codes of a refused request stay on `query.Error`.

### An `as_of` instant of today with `include_all_temporal`

Kept as a refusal, `temporal_query_conflict`. The spec states the rule three times: "a non-default `as_of`" at
`SPEC.md:4085` and in clause C16 (`:4765`), and "`as_of` (a date other than today)" at `:4463`. The default is
the current date (`:4084`, `:4451`). An instant of today is not that value, and it is not equivalent to it: a
unit whose window begins later today is active on the date and not at the instant
(`TestAsOfInstantOfTodayIsNotTheDefault`, case `temporal-as-of-instant-of-today`). `include_all_temporal` would
ignore a parameter that changes the answer, which `:4465` forbids. The other reading rests on the wording of
`:4463` alone. Case `error-temporal-conflict-instant-of-today` (open), register Q7 and E4.

### The two readings of an unreadable `sensitivity`

`manifest.EffectiveSensitivity` gives `restricted`, the label; `manifest.SensitivityForCeiling` gives unknown,
the rank above every ceiling. Both are right for their purpose. The doc comments now point at each other,
`TestUnreadableSensitivityHasTwoReadings` pins the two side by side, and the register says it in Q8 and in the
P1 row.

### Rebase

Onto `origin/main` at `4dd75ed`. Two conflicts, both resolved by keeping both sides: `manifest/review_test.go`
(tests added at the end of the file by both) and the Q7 entry of the register. `temporal` changed its API
(`ParseWindow` takes fields, `Stale` an `int64`), and the query now reads dates through `temporal.ParseField`,
which also removed the engine's own `neverActive` flag.

### The 10 cases added in this round

| Case | Rule | Open |
|---|---|---|
| `guarded-not-for-one-letter-term`, `-term-inside-word`, `-multi-word-term`, `-unspaced-script` | `not_for` by whole words under `guarded` (Q9) | yes |
| `guarded-spec-4-20-not-for-strict-example` | The strict example is excluded under `guarded` too (Q13) | yes |
| `score-trigger-repeated`, `score-trigger-empty`, `score-trigger-repeated-normal-form` | The trigger recovery before the limit of 20 (P8, A2, Q2) | yes |
| `temporal-as-of-instant-of-today` | An instant of today gives another answer than today's date (Q7) | yes |
| `error-temporal-conflict-instant-of-today` | E4 | yes |

## 11. The independent review

[`query-review.md`](query-review.md) reviewed the package at `d8b96e9` with a model written from the text. Each of
its findings was checked against the code and the spec, and all of R1 to R12 are right.

| Id | What changed |
|---|---|
| R1 | An entry of `requires_capabilities` that cannot be read makes the requirement unknown: the unit is left out as `capabilities`. The other fields the query reads were checked for the same defect (E9) |
| R2, R9 | `ParseRequest` refuses an empty text in every one of the nine text fields, a null entry and the request `null`, as `request_invalid` with the name of the field (E2) |
| R3 | `not_for` that cannot be read: `not_for_unreadable`, an exclusion for a strict unit and a warning for any other (register Q9) |
| R4 | The default follows the text, see below |
| R5 | `now_invalid` for a clock whose UTC date is outside the years 0000 to 9999 |
| R6 | The warning `validity_unreadable` under `include_all_temporal` |
| R7, R8 | Form C for any number of marks, and U+FB05 folds to U+FB06 (Q2) |
| R10 | A named test for each of the nine planted defects, and a runner that compares every field a case states |
| R11, R12 | The citations and statements are corrected |

### R4: the default follows the text

Two readings were possible: something normative contradicts `SPEC.md:4154-4155`, or nothing does. Nothing does.

- `:4145` makes the algorithm a MUST, and `:4154-4155` is its last paragraph: a unit without `hints.token_estimate`
  has "an estimate of 0" and is "always included".
- `:4078` defines the budget as the "maximum total `hints.token_estimate` across all returned results", and `:4149`
  tests `hints.token_estimate`. Neither names another figure.
- `:2581` defines `size_bytes`. No line of the spec converts it to tokens.
- `:4152` ends the walk "when the budget is exhausted", which is about the walk and was settled before
  (`budget-no-estimate-costs-zero`).

So the default is the text, and the former default is the value `size_bytes`. The text is still the fail-open
choice (register Q4), so the response names each unit it took at an unknown cost.

### The points the review only suspected

- **`HasCapabilities` nil** stays "no filter": the JSON request needs to tell an absent field from an empty list, and
  so does Go. The field says it, with the mistake to avoid. `TestNilCapabilitiesAreNoFilter`.
- **`Limit` 0** stays "no cap": it is the register's rule (Q5), and a cap leaves nothing in that a filter would have
  left out. The field says it.
- **`(*Index)(nil).Len()`** is 0, since `Run` accepts a nil index.
- **A unit with a refused path** is left out as `path_invalid`. A result with an empty path names nothing to load.
  Entries of `units` that are no mapping give the warning `wrong_type`.

### The 9 cases added

| Case | Rule | Open |
|---|---|---|
| `budget-size-bytes-is-not-an-estimate` | The default of the budget (Q4) | no |
| `filter-capabilities-entry-unreadable` | R1 | no |
| `score-result-path-as-written` | `path` is not in normal form (Q2) | no |
| `not-for-strict-unreadable`, `not-for-unreadable-warning` | R3 (Q9) | yes |
| `temporal-include-all-unreadable-window` | R6 | yes |
| `error-now-invalid` | R5 | yes |
| `error-request-empty-field`, `error-request-null-term` | R2, R9 | yes |

`budget-size-bytes-rounded-up` keeps its results, asks for them with `on_missing_estimate: size_bytes`, and is open.
