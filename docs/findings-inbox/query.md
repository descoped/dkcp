# Findings inbox: the query engine

What building the query engine (`query/`) against the 112 proposed fixture cases in `conformance/proposed/query/`
showed about the findings in [`docs/spec-findings.md`](../spec-findings.md). `SPEC.md:n` is a line at tag
`v0.34.0`. A case name is a directory of `conformance/proposed/query/`. A record is a file under
`testdata/interop/records/`, written by the interoperability harness from the reference tools at the same tag.

Each finding below is **confirmed** (the engine and the fixtures bear it out), **corrected** (the finding needs a
change, stated here) or **added to** (a case the finding does not settle, decided here with its grounding).
Decisions that belong to no existing finding are in section 3 as E1 to E14.

Every number in this file is asserted by a test in `query/`, named beside it. No fixture case was edited and none
is wrong.

## 1. The runner

`TestConformanceProposedQuery` (`conformance/proposed_query_test.go`) runs every case and asserts the totals:

| | Cases |
|---|---|
| Passed (not open) | 91 |
| Open, and the engine agrees with the choice in the case's note | 21 |
| Open, and the engine differs | 0 |
| Failed | 0 |
| Total | 112 |

The task brief counted 88 cases that are not open. The directory has 91: of the 24 open cases that
`docs/findings-inbox/fixtures.md` lists, 21 are query cases and 3 are in `conformance/proposed/fixtures/`.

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
| `filter-audience-devops-operator` | Agrees. The audience is compared literally; `devops` and `operator` are two values. |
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
| `temporal-superseded-chain` | Agrees. Every unit is judged against one list of candidates, so the outcome does not depend on the order of removal. |
| `temporal-superseded-successor-no-match` | Agrees. A successor that scored 0 is not a candidate and supersedes nothing. |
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

- **Not changed in the engine.** The baseline is the one the fixtures pin: every term, substring matching. No
  fixture has a term shorter than three characters (the shortest is `vpn`), so the fixtures do not settle this.
- **Proposed.** In the baseline scorer, a term shorter than three code points matches only as a whole word. This
  keeps the words (`a`, `I`, `é`, `C`, `Go`, `ID`, `CI` stay usable terms, which a length filter in
  `SplitQuestion` would lose), needs no stop list in any language, and leaves every existing fixture unchanged.
  The cost is a tokenizer for those terms; `query/text.go` has one for `not_for` already (Q9 below). It does not
  remove the noise of longer function words (`how`, `the`, `and`): 71.7 % of pairs still match without any short
  term. That part is Q3's subject, a better scorer under another name.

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
  inserts U+034F. Both sides of a comparison go through the same function, so matching is unaffected.
  `TestNormalizeLongText`.
- **Cherokee** folds to capitals in Unicode (the capitals were encoded first). `foldRune` handles it; the folding
  of a set of code points is always one member of the set (`TestFoldRuneIsOneFoldingPerSet`, exhaustive).

### Q3. Alternative scorers: confirmed

The response carries `scoring: "baseline"`. The engine has one scorer.

### Q4. A unit with no estimate: confirmed, one addition

Cost is `token_estimate`, else `size_bytes / 4` rounded up, else 0 with `budget_exact: false`.
`on_missing_estimate: exclude` leaves such a unit out with the new code `estimate_missing`.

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

### Q7. Dates and time: confirmed, three additions

- **Added: staleness is judged on today, not on `as_of`.** `SPEC.md:4181` says "today − validated_date". A unit
  does not become fresh because the caller asks about a day in the past. `TestStalenessIsJudgedToday`. The spec
  should say this in §15.13, where `as_of` is defined only against the validity window.
- **Added: the conflict rule for an `as_of` with a time.** See E4.
- **Added: a wrong-typed bound, and a wrong-typed block.** `temporal: {valid_from: [2026]}` and `temporal: "2026"`
  both make the unit never active (R3). The same for a wrong-typed root `temporal` block: every unit that does not
  replace the field is never active. `TestLimitingFieldOfWrongType`, `TestRootTemporalOfWrongType`.

### Q8. Undeclared sensitivity: confirmed, corrected in one point

Unknown is excluded under a ceiling with the code `sensitivity_unknown`.

- **Corrected: the finding's order leaves out `visibility`.** See E1. A unit with `sensitivity: public` and
  `visibility.default: confidential` passed a ceiling of `public` in the first version of the engine.
- **Added: an unknown ceiling is an error.** `sensitivity_max: secret` is refused with `sensitivity_max_unknown`.
  The reference tools let every unit through (record `probe-sensitivity/ceiling-unknown`).

### Q9. `not_for` matching: confirmed, and the rule measured

Direction (the entry contains the term), halving with a floor of 1, the first matching entry, and the tie rule
are implemented as the finding says. The guard is in Q12 below, because it was measured with the question terms.

- **Added: the common-word problem remains, and it is not a matter of length.** The spec's own strict example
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

**The guard for `not_for`: whole words.** A term fires an entry when the entry contains it beginning and ending
at word boundaries of the entry. A multi-word term such as `end-user login` still fires "End-user login and
session management"; `log` does not fire "login page styling"; `i` does not fire anything but the word "I".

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
| Substring (the reference tools) | 345 | 29 | `i` 224, `a` 126, `do` 32, `an` 24, `how` 20, `the` 18, `in` 12, ... |
| Substring, terms of 2 or more | 130 | 29 | `do` 32, `an` 24, `how` 20, `the` 18, `in` 12, ... |
| Substring, terms of 3 or more | 61 | 28 | `how` 20, `the` 18, `and` 6, `for` 4, `kcp` 3, ... |
| Substring, terms of 4 or more | 11 | 8 | content words 8, `from`, and `work` 2 (inside "workflows") |
| **Whole words** | **43** | **25** | `how` 20, `and` 6, `for` 4, `to` 3, `kcp` 3, `from`, `v2`, content words 8 |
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
  higher); else the root `visibility.default`; else the root `compliance.sensitivity`. `ceilingRank` in
  `query/index.go`, `TestSensitivityUnderACeiling` (26 cases).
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
(`request_invalid`), and input over 64 KiB. A filter that is misspelled must not be a filter that is silently
off: `sensitivty_max: public` would return restricted units. Further codes, one per cause: `now_missing`,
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
and `format`. `TestKindAndFormatFilters`. The design should list them or the engine should drop them.

### E6. `on_missing_estimate` and the code `estimate_missing`

Q4 proposes the field. Implemented: `include` (default) or `exclude`. No fixture sets it.
`TestOnMissingEstimateExclude`.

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
consumer still has to answer (R1). With `a` superseded by `b` and `b` by `a`, judging both against one candidate
list removes both, and the query returns neither version. Recovery: walking the units in declaration order, the
`superseded_by` entry that closes a cycle is dropped, and the response carries the warning
`temporal_superseded_cycle`. In the example `b` loses its entry, `a` is superseded and `b` is returned.
`TestSupersessionCycle`. `superseded_by` is inherited from the root field by field like the bounds
(`SPEC.md:3567`, `TestSupersededByRootDefault`).

### E9. Limiting fields of a wrong type (R3 applied)

| Field written with a wrong type | Read as |
|---|---|
| `requires_capabilities` | requires a capability nobody has: fails every capability filter, passes without one |
| `sensitivity`, `compliance`, `visibility` | unknown sensitivity (E1) |
| `temporal`, `valid_from`, `valid_until` | never active |
| `validated`, with a `max_age_days` in force | stale (`temporal.Stale` already does this) |
| `freshness_policy` or its `max_age_days`, on a unit with a `validated` date | stale; the root policy does not stand in for an unreadable unit policy |
| `token_estimate`, `size_bytes` (also negative) | not declared: cost unknown |

`TestLimitingFieldOfWrongType`.

### E10. Units without an identity

A unit without `id` cannot be named in a result or in `excluded`, so it is not a unit for a query. A later unit
with an id already seen is dropped (P5, first wins). Each kind gives one warning for the whole manifest
(`unit_id_missing`, `duplicate_unit_id`) with the count, not one per unit, so a manifest of 10,000 bad units
does not make a response of 10,000 warnings. `TestUnitsWithoutIdentity`. The invariant "every unit is a result
or excluded, once" is stated over the first unit of each id.

### E11. Trigger limits are applied by the query (P8)

`SPEC.md:2550-2554`: at most 20 triggers of at most 60 characters; parsers SHOULD truncate and ignore the rest.
`manifest.Parse` keeps what was written, so the index applies the recovery itself: the first 20 triggers, each
cut to 60 code points. A term that only the 21st trigger or the 61st character contains does not match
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
`c` before `a`. Among units with no order between them, rank order is kept. The walk is iterative; a chain of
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
- **Bounds.** `MaxTerms` 64, `MaxTermLength` 256 code points, `MaxCapabilities` 1024, `MaxRequestBytes` 64 KiB.
  The text of a manifest is normalised once, in `NewIndex`. A query costs the size of that text times the number
  of terms, plus one sort.
- **Measured** (Apple M5 Ultra, `go test -bench . ./query`): 10,000 units with eight terms, every filter and a
  budget, 6.5 ms; three terms and the first five, 3.2 ms; `NewIndex` on 10,000 units, 11 ms.
  `TestTenThousandUnits` bounds each at 5 s. `TestCostGrowsWithTheManifest` checks that ten times the units do
  not cost more than forty times the time.
- **Invariants.** `checkInvariants` (`query/invariants_test.go`) states seven: an error and nothing else, or an
  answer; every unit a result or excluded, once, with a known code, in declaration order; the results sorted by
  the rule (score, uncautioned first, declaration order, a substitute at its original's place); the limit; the
  budget (`budget_used` is the cost of the results and never above the budget, whether or not `budget_exact`);
  the load order respects the dependencies; a second run gives the same bytes. It runs on every fixture under
  eight requests and in `FuzzRun`, on arbitrary request JSON and manifests of up to 16 KiB. `FuzzRun` ran for 105
  seconds in two runs (28 million executions) and `FuzzSplitQuestion` for 25 seconds (3.2 million) without a
  failure.
- **Two defects the invariants found in the engine**, both fixed: `budget_used` and `budget_exact` were computed
  before the cap (seen on the fixture `budget-with-limit`, whose `expected.json` has no `budget_used` to catch
  it); and the substitute's own caution, described in E7.

## 7. Fixture cases this work shows are missing

The case directories are not mine to add to. Each of these is pinned by a unit test in `query/` today and should
become a case, because another implementation will not read Go tests.

| Proposed case | Rule | Pinned today by |
|---|---|---|
| `not-for-one-letter-term` | The term `i` does not fire "End-user login and session management" | `TestNotForWholeWords` |
| `not-for-term-inside-word` | `log` does not fire "login page styling" | `TestNotForWholeWords` |
| `not-for-multi-word-term` | `session management` fires the entry; `and session manage` does not | `TestNotForWholeWords` |
| `not-for-unspaced-script` | In Han text a term fires inside a run of characters; in Katakana it does not | `TestContainsWord` |
| `not-for-root-warning` | A root `not_for` match changes no result and gives a warning | `TestNotForRuleIsUsedEverywhere` |
| `score-fold-then-compose` | `J` + U+030C in a field, U+01F0 in the term | `TestNormalizeComposesAfterFolding` |
| `score-trigger-21st`, `score-trigger-61st-character` | The trigger limits | `TestTriggerLimits` |
| `score-matched-alias` | `matched_alias` and the reason `alias` | `TestMatchedAlias` |
| `filter-sensitivity-visibility-default` (and the root form) | E1 | `TestSensitivityUnderACeiling` |
| `filter-capabilities-wrong-type`, `filter-stale-policy-wrong-type`, `temporal-bound-wrong-type` | E9 | `TestLimitingFieldOfWrongType` |
| `filter-stale-with-as-of` | Staleness is judged on today | `TestStalenessIsJudgedToday` |
| `temporal-as-of-today-include-all`, `temporal-as-of-datetime-today-conflict` | E4 | `TestAsOfTodayIsNoConflict` |
| `temporal-superseded-cycle` | E8 | `TestSupersessionCycle` |
| `budget-summary-strict-not-for`, `budget-summary-superseded` | E7 | `TestSummaryIsNeverReturnedPastAFilter` |
| `budget-substitute-carries-caution` | E7 | `TestSubstituteCarriesCaution` |
| `budget-negative-estimate` | Q4 | `TestNegativeEstimateIsNotACost` |
| `budget-missing-estimate-excluded` | E6 | `TestOnMissingEstimateExclude` |
| `error-*`, one per request error code | E2 | `TestRequestRefused` |
| `load-order-*` | E14 | `TestLoadOrder` |

Two additions to the format would let the existing cases pin more: `budget_used` beside `budget_exact`, and
`warnings` as a list of codes. The runner already compares an optional `warning_count`.

## 8. What this needs from others

- **`manifest`: the trigger limits.** The proposed fixtures `conformance/proposed/fixtures/triggers/*` expect the
  parser to truncate. Until the model does, the query applies the limits itself (E11). When `manifest` does it,
  `maxTriggers` and `maxTriggerLength` in `query/index.go` become dead code and should go.
- **`manifest`: the invalid state is lost in four helpers.** `EffectiveTemporal`, `EffectiveSensitivity`,
  `EffectiveVisibility` and `EffectiveFreshnessPolicy` treat a field written with a wrong type as not set and
  return the root value. For a field that limits that is fail-open: `sensitivity: [public]` under a root
  `compliance.sensitivity: public` comes back as `public`. The query reads the unit and root blocks directly
  instead (`ceilingRank`, `setTemporal`, the freshness policy in `newUnit`). A helper that returns "set, absent
  or invalid" for these four would let every consumer get it right.
- **`manifest` or `governance`: one function for the sensitivity of a unit**, with `visibility` (E1). The query
  has it now; a renderer and the MCP server will need the same answer.
- **Files outside my set that this work owes a line.** `CHANGELOG.md` (the `query` package, `SplitQuestion`, the
  new dependency). `conformance/proposed/vectors/README.md` (a row for `question-terms.json`).
  `conformance/proposed/query/README.md` (the codes `kind`, `format`, `estimate_missing`; "contains a term as
  whole words" in step 3 of the baseline; "passed the predicates" for a summary becomes the rule of E7).
  `docs/spec-findings.md` Q12 ("Fixture. Pending" and "`query.SplitQuestion` will implement") and Q9 (the measured
  answer).

## 9. The dependency

`golang.org/x/text` v0.45.0 is added to the root `go.mod`. The query imports one package of it,
`golang.org/x/text/unicode/norm`, which brings `golang.org/x/text/transform` with it. `go list -deps ./query`
shows the standard library, this module, the YAML parser and those two packages. The Go standard library has
case mapping (`unicode.SimpleFold`) and no normalisation, which is why the dependency is needed.
