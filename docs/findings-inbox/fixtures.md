# Findings inbox: the proposed fixtures

What writing the fixtures in `conformance/proposed/query/` (112 cases) and `conformance/proposed/fixtures/`
(31 pairs) showed about the findings in [`docs/spec-findings.md`](../spec-findings.md). `SPEC.md:n` is a line at
tag `v0.34.0`.

Every expected value was derived by hand from a stated rule; the derivation is in each `expected.json`. Each
finding below is **confirmed** (the fixtures bear it out), **corrected** (the finding needs a change, stated
here) or has a **gap** (a case the finding does not settle). A gap that a fixture had to decide is an open case;
section 3 lists them all.

## 1. Query findings

### Q1. Scoring: confirmed, three claims made exact, two more discrepancies, four gaps

The three claimed discrepancies, checked character by character:

- **§15.10.2 (`SPEC.md:4310`): confirmed.** The intent at `SPEC.md:4298` contains `deploy` (in "deployment"), so
  the table gives 5 + 3 + 1 = 9, not 6. Also: `match_reason` at `SPEC.md:4313` omits `intent` and `id` (the id
  `deploy-overview` contains the term as well as the path). Case `spec-15-10-2-capabilities`.
- **§15.10.3 (`SPEC.md:4355-4359`): confirmed.** Neither the path `docs/getting-started.md` nor the id
  `portal-getting-started` contains `api-key` or `authentication`. The unit cannot score through id or path. Case
  `spec-15-10-3-federation-flattened`.
- **§15.10.1 (`SPEC.md:4269`): confirmed, with a narrower statement.** The printed response is reachable under
  the table when the original's intent contains the whole term `expense report`. What is wrong is the comment
  `intent("expense")=3`: `expense` is not a query term (`SPEC.md:4242`). The spec does not print the unit, so the
  example is either mislabelled or assumes word splitting. Two cases pin both readings:
  `spec-15-10-1-budget-summary` (intent with the whole term: the printed response is the baseline's) and
  `spec-15-10-1-term-not-split` (intent with only the word: the third result is gone).

Found while reconstructing:

- **The examples support "id and path are one field".** In §15.10.2 the id and the path both contain the term
  and the example counts 1 (`SPEC.md:4310`). In §15.10.3 the id `api-key-rotation` and the path `docs/api-keys.md`
  (`SPEC.md:4343`) both contain `api-key` and the example counts 1 (`SPEC.md:4342`). The reference code gives 10
  and 7. This is evidence for the table that the finding can cite.
- **The examples disagree on the reason.** With the term in both id and path, `SPEC.md:4313` reports `path` only
  and `SPEC.md:4345` reports `id` only.
- **Fourth discrepancy, §15.3 (`SPEC.md:4101-4105`).** The response-shape example has `score: 8` with
  `match_reason: [intent]`. An intent match is 3 points per term, so a score from intent alone is a multiple of 3.
  8 cannot arise under the table or under the reference code.
- **Fifth discrepancy, §15.11 (`SPEC.md:4386-4394`).** The example returns `api-security` with reason `intent` for
  the term `end-user login`. The unit is the one at `SPEC.md:3419-3425`; its intent, "How do we authenticate API
  clients?", contains neither the term nor either of its words. The unit scores 0 and is never a candidate. Case
  `spec-15-11-not-for-example`.

Gaps:

- **Direction of the trigger match.** `SPEC.md:4131` says a term "matches any entry in `triggers` ...,
  case-insensitive substring" without saying which string contains the other; the intent and id rules say it
  (`SPEC.md:4132-4133`). Finding Q9 raises this for `not_for`, not for triggers. Open case
  `score-trigger-direction`.
- **`match_reason` when the term is in both id and path.** The score is one award; the reasons are not stated.
  Open case `score-id-and-path-one-award`.
- **Alias and the maximum of 9.** "An alias match scores 1" and "a per-term maximum of 9" both hold only if the
  alias shares the award of id and path. Whether an alias matches by substring or as a whole is not stated either;
  substring is used, as for every other field. Open case `score-alias-and-id-one-award`.
- **A repeated term and an empty term.** Open cases `score-duplicate-terms` and `score-empty-term-ignored`. The
  empty string is a substring of everything, so an empty term read literally gives every unit up to 9 points.

### Q2. Case folding: confirmed

Cases: `score-case-insensitive-non-ascii`, `score-case-fold-final-sigma` (folding, not lower-casing),
`score-case-fold-simple-not-full` (`STRASSE` does not match `straße`), `score-case-fold-locale-independent`,
`score-nfc-normalisation`.

For the implementer: NFC is not in the Go standard library (`golang.org/x/text/unicode/norm`), and the core is
allowed one third-party dependency. `score-nfc-normalisation` needs either that package with a reason or a
composition table in the core. Simple case folding is in the standard library (`unicode.SimpleFold`).

### Q3. Alternative scorers: not a fixture

Every case assumes the baseline scorer. `expected.json` has no `scoring` key; a runner asks for the baseline.

### Q4. Missing estimate: confirmed, one correction, two gaps

- **Corrected.** The finding says a unit with no estimate "is taken after all estimated units". The design takes
  it in the sorted walk at cost 0. Both give the same results in the same order, because a cost of 0 always fits
  and the order is by score. The finding's wording describes no observable difference and can go.
- **Confirmed, and the spec contradicts itself.** `SPEC.md:4152` stops the walk "when the budget is exhausted";
  `SPEC.md:4154` says a unit without an estimate is "always included". Only a walk that continues at 0 satisfies
  the second. Case `budget-no-estimate-costs-zero`.
- **Gap: rounding.** The finding says `size_bytes / 4`. The fixtures round up (`budget-size-bytes-rounded-up`:
  1001 bytes cost 251, not 250).
- **Gap: `on_missing_estimate: exclude`.** No case. The design names no exclusion code for it.

### Q5. Budget selection: confirmed, one conflict with the design, three gaps

- **Conflict.** The finding: the cap applies "only when the caller sets one, since the budget is already a limit".
  The design: an unconditional "Cap at `Limit`" with a default of 5. The finding is pinned
  (`budget-no-default-limit`, open). One of the two documents must change.
- **Gap: the summary ranks below its original.** The finding covers a summary already in the results. In the other
  order the summary is used as the substitute and is not returned again. Open case
  `budget-summary-is-later-candidate`.
- **Gap: the substitute and the filters.** Nothing says the summary unit must pass the request's predicates.
  Without that, a summary above `sensitivity_max`, for another audience or outside its window is returned through
  its original. Open case `budget-summary-fails-predicate`.
- **Gap: budget 0.** Read as the most restrictive budget, not as "no budget". Open cases `budget-zero` and
  `budget-zero-no-estimate`.
- Not covered: a summary unit with no estimate of its own; a summary that has a summary (one hop is used).

### Q6. Filter order: confirmed, two gaps

- **Gap: "selectable".** `SPEC.md:3563-3566` defines a selectable successor as "active as of the evaluation date
  and audience/access-eligible", which depends on predicates only. The finding calls supersession order-sensitive
  and places it after `not_for`, which is true only if selectable means "still a candidate at that step". The
  federation rule at `SPEC.md:814-818` uses the narrower meaning ("itself temporally included"). The candidate
  reading is pinned (`temporal-superseded-successor-no-match`, open). The difference: a query that matches the old
  unit and not its successor returns the old unit (pinned) or nothing (spec text).
- **Gap: a chain.** Whether a unit that is itself superseded counts as a selectable successor. Open case
  `temporal-superseded-chain`.
- `include_all_temporal` returns units "regardless of `valid_from`, `valid_until`, or `superseded_by`"
  (`SPEC.md:4456-4457`). The design's supersession step has no such exception. Open case
  `temporal-include-all-superseded` follows the spec.
- Because the order of predicates is not fixed, no case has a unit that fails two predicates; the exclusion code
  would not be determined. If the engine reports one code per unit, it needs a fixed order for the code only.

### Q7. Dates: confirmed, three gaps

Cases: boundary days, a date `as_of` against a datetime bound on the same day (both bounds), datetimes with
offsets, `as_of` in the past, staleness at exactly `max_age_days` and one day over.

- **Gap: `as_of` with a time.** `SPEC.md:4084` types it "ISO 8601 date"; clause C18 (`SPEC.md:4780`) says
  "ISO-8601 date/datetime". Read as an instant. Open case `temporal-as-of-datetime`.
- **Gap: staleness and `as_of`.** The finding says "the evaluation date". `SPEC.md:4181` says "today". No case
  combines `exclude_stale` with `as_of`.
- **Gap: a null bound.** `SPEC.md:4445-4446` speaks of a null `valid_from`. See P1. With field-by-field
  inheritance (`SPEC.md:3567`), null is also the only way a unit could clear a root `valid_until`, and the spec
  does not say whether it does. Not covered.
- Finding T9 (`SPEC.md:3557` omits a null `valid_from`): confirmed, case `temporal-valid-from-absent`.

### Q8. Sensitivity: confirmed for undeclared, corrected for precedence

- **Corrected.** The finding gives the effective sensitivity as "the unit's, else the root
  `compliance.sensitivity`". `SPEC.md:641` says the opposite: the root value "Overrides `sensitivity` declared at
  the unit level (§4.11) when used in a root compliance block". The finding does not cite it. `SPEC.md:709` shows
  a unit loosening the root default, so the spec disagrees with itself. The finding's order is pinned
  (`filter-sensitivity-unit-overrides-root`, open); the finding should name `SPEC.md:641` as the line to change.
- **Gap: three places.** A unit can also declare `compliance.sensitivity` (`SPEC.md:698-709`), "equivalent" to
  its `sensitivity`. Which wins when both are set is not stated. Not covered.
- **Gap: an unknown `sensitivity_max` in the request.** Not covered.
- An unknown unit value is ignored (`SPEC.md:2816`), so it is undeclared and left out under a ceiling:
  `filter-sensitivity-unknown-value`.

### Q9. `not_for`: confirmed, three gaps

- **Gap: which entry `caution` names** when several match, and that the demotion applies once. Open case
  `not-for-first-matching-entry`.
- **Gap: the form of `caution`.** `SPEC.md:4119` shows the query phrase (`'end-user login'`); `SPEC.md:4394`
  shows the entry (`'End-user login and session management'`). The entry is used.
- **Conflict with a SHOULD.** Halving with a floor of 1 leaves a unit that scored 1 at 1. With the sort of
  `SPEC.md:4135-4136` it can then rank above an equal unit with no `not_for` match, which `SPEC.md:4379-4380` says
  it SHOULD NOT. Open case `not-for-soft-tie-uncautioned-first` pins the design's sort. The fix is a middle sort
  key (no caution before caution) or dropping the SHOULD.

### Q10. Response shape: confirmed where covered

Pinned: the reason `alias` and the error code `temporal_query_conflict` (and that `as_of` equal to today is no
conflict). Not covered: `source_manifest`, `matched_alias`, the `temporal` block in results under
`include_all_temporal`, the envelope.

### Q11. Editorial: confirmed, one addition

- Addition: `SPEC.md:641` cites "§4.11" for unit-level `sensitivity`; it is §4.12.
- `filter-capabilities-tool-prefix` needs the bare and `tool:` forms to be equal, so it needs the MUST.
- `SPEC.md:2398` calls the audience value `devops` "Equivalent to `operator`". No rule says the audience filter
  applies that. Open case `filter-audience-devops-operator` compares literally.

## 2. Parsing findings

### P1. Scalar typing: confirmed, one correction, three gaps

- **Corrected.** "A parser takes the source text of every scalar and converts by the field's declared type" is
  not enough. `token_estimate: "12"` and `token_estimate: 12` have the same source text, and the finding's own
  fixture wants the first undeclared. The rule needs the scalar's style: a quoted scalar is always a string; only
  a plain scalar is converted by the field's type. Pairs `integer-quoted` and `boolean-quoted`.
- **Gap: null.** A plain `null`, `~` or empty value must mean absent in every field, or `valid_until: null` is
  the string "null". Open case `temporal-valid-from-explicit-null`.
- **Gap: the integer grammar.** `010`, `0x10`, `0o10`, `1_000`, `+12`, `12.0` and `1e3` in an integer field are
  not settled. No pair.
- **Gap: an undeclared list.** Whether it projects as `null` or `[]` in `values`. No pair asserts either.

### P2 and P3

P2: `integer-quoted`, `boolean-yes` and `boolean-quoted` expect a warning, which needs the diagnostics channel.
P3: only the query-side effect of an unknown `sensitivity` is pinned. P4 and P7 have no fixture here.

### P5. Identifiers: confirmed, one conflict, two gaps

- **Conflict.** The finding makes a bad or duplicate id a validator error. `SPEC.md:3678` says a duplicate MUST
  NOT reject, and the design warns (error only with `--strict`). The pairs `id-outside-pattern` and
  `duplicate-unit-id` expect `valid: true` with a warning and are open; the recovery in `values` holds either way.
- **Gap: the recovery for an id outside the pattern** is not named. The unit is kept with its id as written.
- **Gap: what "first wins" does to the unit list.** Pinned: the later duplicate is dropped when the manifest is
  read (`unit_count` 2 of 3 written; query case `duplicate-id-first-wins`). Upstream's Python parser has no
  duplicate handling and its validator only warns, so upstream reports 3 units.
- Not pinned: an id that starts with a dot or hyphen, which `SPEC.md:1681-1682` allows and the finding would not.

### P6. Paths: confirmed, one gap

- **Gap: percent-encoded dot segments.** The finding refuses `a/%2e%2e/b` and defines the rule by RFC 3986
  resolution. Under RFC 3986 section 6.2.2 that path is equivalent to `a/../b`, which resolves inside the
  directory and is allowed. The refusal needs its own rule: a segment that percent-decodes to `.` or `..` is
  refused. Pair `rejected-percent-encoded-dot-segment`, open.
- The spec gives the forward-slash MUST (`SPEC.md:1752`) no consequence; pinned as a parse error.
- Not covered: the symlink case (needs a file system); a first segment with a colon (`notes:2026/x.md`).

### P8. Trigger limits: confirmed

Pairs: 60 code points of U+10348 (120 UTF-16 code units, 240 bytes) with no warning; 61 code points in ASCII, in
U+10348 and with a combining mark (60 grapheme clusters); 20 and 21 entries. The recovery is pinned in `values`:
the first 60 code points, the first 20 entries. Truncation can cut a combining mark from its base; that follows
from counting code points and is pinned.

### S2. Versions

`kcp-version-absent` expects a warning. That is the design's rule; `SPEC.md:3677` lists only the unrecognised
value. `kcp-version-current` expects no warning for "0.34", against `SPEC.md:205` read literally.

## 3. Open cases and the choice made

Each has `_open: true` and a `_note`.

| Case | Question | Choice |
|---|---|---|
| `score-id-and-path-one-award` | Reasons when the term is in id and path | Both `id` and `path` |
| `score-trigger-direction` | Which string contains the other for a trigger | The trigger contains the term |
| `score-alias-and-id-one-award` | Alias award beside an id or path award | One shared award |
| `score-limit-zero-no-cap` | Meaning of `limit: 0` | No cap (the design) |
| `score-duplicate-terms` | A term given twice | Counted once (R1: first wins) |
| `score-empty-term-ignored` | An empty term | Dropped (R1: treated as absent) |
| `filter-audience-devops-operator` | `devops` "equivalent to" `operator` | Literal comparison |
| `filter-sensitivity-unit-overrides-root` | Unit against root sensitivity | The unit wins (Q8, against `SPEC.md:641`) |
| `filter-capabilities-empty-list` | `has_capabilities: []` | A set filter with no capabilities (R3) |
| `not-for-first-matching-entry` | Several entries match | First in list order, one demotion |
| `not-for-soft-tie-uncautioned-first` | Demoted unit tied with an untouched one | Declaration order (the design, against `SPEC.md:4380`) |
| `temporal-valid-from-explicit-null` | `valid_from: null` | Absent |
| `temporal-as-of-datetime` | `as_of` with a time | An instant |
| `temporal-include-all-superseded` | Supersession under `include_all_temporal` | Not applied (`SPEC.md:4456-4457`) |
| `temporal-superseded-successor-no-match` | Meaning of "selectable" | Still a candidate at that step (Q6) |
| `temporal-superseded-chain` | A superseded successor | Judged against one candidate list; only the last stays |
| `budget-summary-is-later-candidate` | Summary ranks below its original | Substituted once, at the original's rank |
| `budget-summary-fails-predicate` | Summary removed by a predicate | Not substituted (R3) |
| `budget-zero` | `max_token_budget: 0` | A budget of 0 (R3) |
| `budget-zero-no-estimate` | The same, with a unit of unknown cost | Taken at cost 0, `budget_exact: false` |
| `budget-no-default-limit` | Default cap under a budget | No cap (Q5, against the design) |
| `duplicate-id-first-wins` | A duplicate id in a query | The later unit does not exist |
| `identifiers/id-outside-pattern` | Verdict and recovery | Valid with a warning; unit kept as written |
| `identifiers/duplicate-unit-id` | Verdict and the unit list | Valid with a warning; the duplicate is dropped |
| `paths/rejected-percent-encoded-dot-segment` | Why it is refused | Its own rule; refused |

`spec-15-10-2-capabilities` and `spec-15-10-3-federation-flattened` report `id` and `path` together and so depend
on the first row.

## 4. Decisions the fixtures made that are not in a finding

- **Exclusion codes.** The design's list ends with an ellipsis. Added: `scope`, `sensitivity` (a known value above
  the ceiling), `capabilities`, `no_match`, `limit`. A unit gets the code of the first pipeline step that removes
  it (`pipeline-exclusion-code-first-step`).
- **A unit replaced by its summary** is listed in `excluded` with `over_budget`; the summary's result names it in
  `substituted_for`. Every unit is in `results` or in `excluded`, exactly once.
- **`budget_exact`** is false only when a unit was taken that declares neither `token_estimate` nor `size_bytes`.
- **`caution`** is the string `not_for match: '<entry as written>'`.
- **`warning_count`** is added to the validation format so a pair can require that no warning is produced.
