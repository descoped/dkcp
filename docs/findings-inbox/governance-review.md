# Findings from an independent review of `governance`

A review of the package as it was on `main` at `58707eb`, by a reviewer who did not write it. The text below is the
review as written; [Status](#status) says what was done. `SPEC.md:n` is a line in the spec at tag `v0.34.0`; `GA-n` is an entry in
[`governance.md`](governance.md). No reference implementation was read or run.

Every entry R1 to R11 is **confirmed**: a test in
[`governance/review_test.go`](../../governance/review_test.go) failed because of it. The tests that passed (an
independent model, tables written from the spec text, robustness checks and two fuzz targets) are in
[`governance/review_model_test.go`](../../governance/review_model_test.go).

**Severity.** *Critical*: a decision more permissive than the spec. *Major*: a wrong decision, or a crash or a
resource exhaustion. *Minor*: the rest.

**Class.** *Code*: the package does not do what the spec, the register or its own documentation says. *Vector*:
a proposed vector expects the wrong value. *Spec gap*: the spec does not decide the case.

| | Finding | Severity | Class | Test |
|---|---|---|---|---|
| R1 | A `grant_ceiling` that binds nothing is an error only while nothing else resolves | major | code | `TestReviewCeilingThatBindsNothingIsNotAnError`, `TestReviewCheckPassesACeilingThatBindsNothing` |
| R2 | `mandatory_sources` cost work and output that grow with blocks times ids, without a limit | major | code | `TestReviewMandatorySourcesCostQuadraticWork` |
| R3 | `Evaluate` returns a level for a manifest that must be rejected | major | code | `TestReviewEvaluateIgnoresErrorsItDoesNotReach` |
| R4 | A deny match is reported as a form error when another entry is malformed | minor | code (a consequence of GA-5) | `TestReviewDenyMatchHiddenByAnotherEntry` |
| R5 | A subject counts as one reference against `MaxRefDepth` | minor | code | `TestReviewSubjectCountsAsAReference` |
| R6 | `CheckLevel` compares a rank from one scale with a rank from another | minor | code (API) | `TestReviewCheckLevelTakesARankFromAnotherScale` |
| R7 | A step with `Inline` and `Skill` drops the skill's deny list | minor | code (API) and spec gap | `TestReviewInlineStepDropsTheSkillDeny` |
| R8 | A grant scope that cannot be read needs no expiry | minor | code | `TestReviewUnknownGrantScopeNeedsNoExpiry` |
| R9 | The zero `SpendDecision` is "not held" | minor | code (API) | `TestReviewZeroSpendDecisionIsNotHeld` |
| R10 | A step can be refused without a code | minor | code (API) | `TestReviewStepRefusedWithoutACode` |
| R11 | Grants are dropped without a warning when there is no root `grant_ceiling` | minor | code | `TestReviewGrantWithoutACeilingIsDroppedSilently` |

**No critical finding.** No input was found for which a function returns a decision more permissive than the
spec text allows when the package is called as its documentation says. R3 is the nearest: the spec rejects the
manifest and `Evaluate` answers with a level. R6 and R7 give a more permissive answer than the spec, but only
for a value the caller builds against the documentation of the fields.

**No vector is wrong.** Every expected value that was examined follows from the spec text or from a GA entry
that says what was chosen.

---

## Status

Every finding is fixed, and its test passes. The entries (`GA-n`) are in section 10 of
[`governance.md`](governance.md).

| Finding | Done | Entry |
|---|---|---|
| R1 | A block that binds nothing is an error in every request, and `Check` reports it | GA-44 |
| R2 | Limits on entities and on mandatory ids, one report for each block, work counted by a test | GA-54 |
| R3 | `Evaluate` takes a value that only `Check` makes; an error anywhere refuses every request | GA-46 |
| R4 | The deny match is the reason, the error of the list is beside it | GA-47 |
| R5 | A subject is not a reference | GA-45 |
| R6 | A result knows its scale; another scale is refused | GA-55 |
| R7 | A scope that is given applies to an inline step | GA-50 (open in the spec) |
| R8, R9 | Fixed before this round; the tests confirm it | |
| R10 | `StepRefusals` returns the codes; `TestEveryRefusalHasACode` | |
| R11 | A grant that raises nothing gives a warning | GA-53 |
| Repeated id, empty reference, rank of `Result{}` | Fixed | GA-48, GA-49 |
| Token form, `secrets/**` | No change of behaviour; open vectors and a proposed rule | GA-51, GA-52 |
| The rules exist twice | A test compares the two packages; one defect in `validate` fixed | GA-56 |
| Citation of `GrantNeedsExpiry` | Corrected | |

## Findings

### R1. A `grant_ceiling` that binds nothing is an error only while nothing else resolves. Major, code

- **Evidence.** `Evaluate`'s doc comment: "a declared grant_ceiling with no binding source" makes the result
  `StatusNone`. GA-3: "a block with no binding source is an error". The code raises
  `grant_ceiling_no_binding_source` only when no source of the whole request resolves (`authority.go`, the
  `low == RankNone` branch). Three inputs:
  1. `Declarations{Scale: standard, Ceiling: &Ceiling{}}` and an empty request: `none`,
     `grant_ceiling_no_binding_source`. The same with one inline level `commit` in the request: `level commit`,
     no diagnostic.
  2. The same with a root block whose two sources cite an agent and a task type that declare no level.
  3. A task type whose own block is `&Ceiling{}`, named as the subject: `none`; with one inline level `commit`:
     `level commit`.
  In each case one more ceiling in the request raises the result from `none` to `commit`. `SPEC.md:1468-1470`:
  "a minimum cannot be raised by any single input, by construction". The existing test
  `TestEvaluateASourceNeverRaises` skips exactly these cases (it returns early on `CodeNoBindingSource`).
- **The validator's side.** `Check` never reports the code. `Check(Declarations{Scale: standard, Ceiling:
  &Ceiling{}})` returns nothing. A task type with `Ceiling: &Ceiling{}` gets neither this error nor the warning
  `authority_ceiling_undeclared` (`SPEC.md:1482-1485`), since it does declare a `grant_ceiling`. `RFC-0025:230`
  makes `sources` REQUIRED. So a manifest passes `Check`, and `Evaluate` answers `none` for it or `commit`,
  depending on what else the request holds. In 100,000 generated manifests, 9,741 requests got
  `grant_ceiling_no_binding_source` from `Evaluate` on a manifest that `Check` passed.
- **In the model test.** The independent model, built as documented, disagrees with the package on 3,829 of
  60,000 generated requests, all of this kind. `TestModelEvaluate` counts them as R1 and passes; it fails on any
  other disagreement.
- **Why major and not critical.** The spec text does not say what a block with no binding source means; GA-3
  decides it. Read literally, the minimum over the resolved sources is `commit`, which is what the package
  returns. The defect is that the package states a stricter rule and applies it to some requests only.
- **Proposed fix.** Decide the block, not the request: a `grant_ceiling` block that the request reaches (the
  root's, and the own block of each subject and of each entity in its chain) and that has no binding source
  makes the result `none`, whatever else resolves. `Check` reports the same code for every block. If the
  intended rule is the literal one (such a block constrains nothing), then say so in GA-3 and in the doc
  comment, and remove the error from the empty request too. A proposed vector should pin the chosen rule with
  an inline level beside the empty block; none of the 44 authority vectors has that shape.

### R2. `mandatory_sources` cost quadratic work and output, without a limit. Major, code

- **Evidence.** Every `mandatory_sources` list in the manifest is united, and every id of the union is looked up
  in every block; each miss is one diagnostic. `MaxSources` bounds one list. Nothing bounds the number of
  entities or the size of the union. `doc.go` says "Every input is bounded by the Max constants", and the
  project rule is "every graph walk a depth and count limit".
- **Measured** (`Check`, n task types, each with one source and 64 mandatory ids of its own):

  | n | mandatory ids | findings returned | time | allocated |
  |---|---|---|---|---|
  | 50 | 3,200 | 160,000 | 25 ms | 111 MB |
  | 100 | 6,400 | 640,000 | 105 ms | 569 MB |
  | 200 | 12,800 | 2,560,000 | 438 ms | 2.4 GB |
  | 400 | 25,600 | 10,240,000 | 1.64 s | 9.8 GB |

  The n = 400 manifest is under 500 kB of YAML, inside the 1 MiB read limit. With short ids, a manifest at that
  limit (about 8,000 blocks of 12 ids) reaches several hundred million findings, which no machine holds. `Evaluate` has the same shape per subject (up to 256 subjects):
  n = 200 with 200 subjects gave 197 ms and 584 MB, n = 400 with 256 subjects gave 0.49 s and 1.6 GB.
- **Proposed fix.** A union of more than `MaxSources` distinct mandatory ids cannot be satisfied: each id must
  appear in every block, and a block holds at most `MaxSources` sources. Refuse that once, with
  `grant_ceiling_too_many_sources`, before any block is read. Add a limit on the number of entities read
  (`MaxEntities`), and cap the diagnostics of one call. With the union at most 256 ids the work is linear in the
  number of blocks.
- **Related, not tested.** `Spend.AllowedVendors` has no length limit (a linear scan per purchase).
  `GrantNeedsExpiry` compares every reference with every mandatory id and has no limit on either list. A single
  path decision with all three lists at their limits (384 entries of 256 bytes, a path of 4096 bytes) took
  241 ms; that is bounded, but it is a quarter of a second per attempted path.

### R3. `Evaluate` returns a level for a manifest that must be rejected. Major, code

- **Evidence.** `SPEC.md:3702-3703` lists a reference cycle and a `grant_ceiling` that omits a mandatory source
  among the conditions that "MUST cause the parser to reject the manifest". `SPEC.md:1478-1479`: a mandatory
  source "MUST appear in every `grant_ceiling` block in the manifest". `Evaluate` reads the root block and the
  blocks that the subjects reach, and nothing else:
  1. Task types `a` and `b` cite each other; root block `org-policy: commit`; empty request: `level commit`, no
     diagnostic.
  2. Root block `org-policy: commit` with `mandatory_sources: [org-policy]`; a task type `leaf` whose block has
     one source `local: commit`; empty request: `level commit`, no diagnostic.
  `Check` reports both. In 100,000 generated manifests, `Evaluate` returned a level for 227,794 requests on a
  manifest for which `Check` reports an error.
- **Why major and not critical.** By the letter, the spec gives this manifest no authority and the package
  gives `commit`. But no ceiling that applies to the request is dropped: the union of the mandatory ids is
  enforced on every block the request reaches, and an entity outside the request does not enter the minimum.
  A caller that runs `Check` first, and stops on an error, is not affected. Nothing in the package says that it
  must: `Evaluate`'s doc comment lists "a reference cycle, a missing or non-binding mandatory source" as causes
  of `StatusNone` without a condition, and `governance` is imported by no other package yet, so the order is
  not fixed anywhere.
- **Proposed fix.** Either `Evaluate` checks every block of the manifest for the two conditions of
  `SPEC.md:3702-3703` (it already walks all entities to collect the mandatory ids), or the doc comments of
  `Evaluate` and `Check` state the contract: `Evaluate` decides one request and is valid only for a manifest
  that `Check` passed. The first is the fail-closed choice.

### R4. A deny match is reported as a form error when another entry is malformed. Minor, code

- **Evidence.** Skill: `paths: [docs/**, /public/**]`, `deny.paths: [secrets/**]`. Attempt: `secrets/key`. The
  package returns `denied`, `action_scope_path_not_canonical`, pattern `/public/**`, `Prohibited()` false, no
  source. The same with an allowlist of 129 entries (`action_scope_limit_exceeded`). `SPEC.md:2108-2110`: a
  token matching a deny list is denied "deny-first", and "the matching source is the binding source, named in
  the decision trace". `DecideStep`'s doc comment: "Deny is checked first".
- **This is GA-5 working as written.** GA-5 refuses every path while a list holds a malformed entry, "so that
  the same manifest gets the same answer for every path" (vector `allow-entry-with-a-leading-slash`). The
  verdict is right. What is lost is the kind of refusal: a deny hit is final and gives one
  `prohibited_attempt_events` row (`SPEC.md:4891-4895`), and a form error does neither. One slip in an
  allowlist switches off every such event of the skill.
- **Proposed fix.** Match the well-formed deny entries first. A deny match is reported as a deny match, with
  its source; the form error is reported for every other path. No vector changes its expected value: none has
  a deny entry that matches beside a malformed entry.

### R5. A subject counts as one reference against `MaxRefDepth`. Minor, code

- **Evidence.** `doc.go`: `MaxRefDepth` is "the longest chain of unit_ref, task_type_ref and agent_ref
  references that is followed from one source", and it is 8. From a root source, a chain of 8 references is
  accepted and 9 is refused. From a subject with 8 references below it (`t1` to `t9`), the result is `none`,
  `grant_ceiling_reference_depth_exceeded`; with 7 it is the level. Naming an entity in a request is not a
  `*_ref` in the manifest. GA-4 calls the limit "a property of the chain below an entity".
- **The error is to the strict side**: a chain that the documentation accepts is refused.
- **Proposed fix.** Count the references below a subject, not the subject (`m.height > MaxRefDepth` for a
  subject), or change the documentation to "the longest chain of entities". `TestModelEvaluateChains` expects
  the finding at exactly 8 references below a subject and has to change with the fix.

### R6. `CheckLevel` compares a rank from one scale with a rank from another. Minor, code (API)

- **Evidence.** `CheckLevel(scale, effective, requested)` ranks `requested` on `scale` and compares it with
  `effective.Rank`, which `Evaluate` computed on the scale of the declarations. A `Result` does not carry its
  scale. With the scale `[commit, prepare, suggest, explain, observe]` and a ceiling `observe` (rank 4),
  `CheckLevel(StandardScale(), result, "commit")` answers `within_ceiling` with `CurrentLevel: "observe"`. The
  same for a `Result` built by hand with a level and a rank that do not agree.
- **Proposed fix.** In `CheckLevel`, refuse when `scale.Rank(effective.Level) != effective.Rank`. Better: take
  the scale from the result (an unexported field set by `Evaluate`), so that the two cannot differ.
  `CapFor` and `EffectivePermission` take the level by name and are safe.

### R7. A step with `Inline` and `Skill` drops the skill's deny list. Minor, code (API) and spec gap

- **Evidence.** `DecideStep(Step{Inline: true, Skill: &Scope{Deny: {tools: [shell]}}}, tools/shell)` returns
  `unbounded`. `SPEC.md:2105`: the deny list of a step is the union of the playbook's and the used unit's. The
  field is documented as "true for a playbook step that declares action and no uses", so a caller that follows
  it never sets both. But the spec does not forbid a step with both `uses` and `action` (`SPEC.md:1984`:
  "Either `uses` or `action` MUST be present"), and a caller that sets `Inline` from the presence of `action`
  builds this value. The existing test `TestDecideStepInlineIgnoresSkill` pins the current behaviour.
- **Proposed fix.** A value that says two things is read as the stricter one: when `Skill` is set, apply its
  deny list and its allowlist whatever `Inline` says. Or make the value impossible: one field of three states.
- **Proposed spec change.** Say whether a step may declare both `uses` and `action`, and that such a step is
  bounded by the used unit.

### R8. A grant scope that cannot be read needs no expiry. Minor, code

- **Evidence.** `GrantNeedsExpiry("Standing", [org-data-policy], [org-data-policy])` is false; the same for
  `"standing "`, `"permanent"` and `""`. `SPEC.md:1594-1597` forces an expiry on a grant against a mandatory
  source "regardless of the declared scope". `doc.go` states the package rule: a value that cannot be read is
  read as the most restrictive one. `GrantScopeAllowed` follows it for the same values (it returns false).
- **Proposed fix.** Return true for every scope that is not `single_use`. Only a caller that asks
  `GrantNeedsExpiry` without `GrantScopeAllowed` is affected.

### R9. The zero `SpendDecision` is "not held". Minor, code (API)

- **Evidence.** `SpendDecision{}.Held` is false, which reads "the purchase may proceed". The zero values of
  `Decision`, `LevelCheck` and `Result` are refusals (an empty verdict, outcome and status). `SPEC.md:1936-1937`:
  "Absence is not permission".
- **Proposed fix.** Name the field for the permissive answer (`Cleared bool`), so that the zero value holds the
  purchase.

### R10. A step can be refused without a code. Minor, code (API)

- **Evidence.** For a playbook without `load_eligible: true` and a step that uses an eligible skill,
  `StepEnactable` is false, and `CheckStepEligibility` and `CheckUnitEligibility` return nothing. The package
  has no code for "the playbook is not eligible". The same when the unit passed as the playbook is a skill.
  `doc.go`: "Every refusal carries a Code". `ValidLevelRequest` and `GrantScopeAllowed` also answer with a bare
  boolean.
- **Proposed fix.** One function that returns the decision with its code (`eligibility_not_granted` for the
  playbook), and `StepEnactable` defined as "that function returned no code".

### R11. Grants are dropped without a warning when there is no root `grant_ceiling`. Minor, code

- **Evidence.** `EvaluateWithGrants`' doc comment: "a grant with an unknown level, and a source id the
  grant_ceiling does not have, are ignored with a warning". With `Declarations.Ceiling == nil` the grants are
  not read at all: a grant for an unknown source and a grant at the level `execute` give no diagnostic. With a
  root block the same grants give `grant_unknown_source` and `grant_unknown_level`.
- **Proposed fix.** Read the grants against an empty source list when there is no root block.

---

## Suspected, without a failing test

- **Tool and capability tokens have no form rule.** Paths have one accepted form (GA-5). Tools and capabilities
  are compared as exact text, so an inline step passes a playbook `deny.tools: [shell]` with `Shell`, `shell `
  (a trailing space) or `shell\x00`: the verdict is `unbounded`. For a step that uses a skill the allowlist
  refuses these, so only inline steps are open. This is the literal reading of `SPEC.md:1870-1875` and GA-6;
  what makes two tool names the same tool is not defined. Spec gap.
- **`secrets/**` does not match the path `secrets`.** Literal reading: the entry needs the `/`. A deny entry
  `secrets/**` therefore does not refuse an attempt on the directory itself (listing it, replacing it by a
  link). The spec's own example `schema/secrets/**` has the same reading. Spec gap; the register does not
  mention it.
- **`Check` does not report a repeated entity id that no source cites.** `Evaluate` answers `none`,
  `grant_ceiling_reference_ambiguous`, for a subject whose id appears twice (7,670 of the generated requests on
  a manifest that `Check` passed). `SPEC.md:3704` makes a repeated id in `task_types[]` or `agents[]` an
  error; `validate` may report it, `governance.Check` does not.
- **The rules exist twice.** `validate/rules_governance.go` implements governance rules without importing
  `governance`. It was not reviewed. Two implementations of one rule can disagree; R1 shows that `Check` and
  `Evaluate` already do inside one package.
- **A referenced entity's block that binds nothing is silently non-binding.** A source `task_type_ref: t`, where
  `t` has no level and `grant_ceiling: {sources: []}`, is excluded from the minimum without a diagnostic. This
  is R1 one reference down and gets fixed with it.
- **`{authority_level: x, unit_ref: ""}`** is read as a plain level: the package cannot tell an empty reference
  from an absent one. The caller decides.
- **`Result{}`** has `Rank` 0, the rank of `observe`, not `RankNone`. `CheckLevel` reads `Status` first, so no
  wrong decision follows today.

---

## The register's citations

All line citations of GA-1 to GA-21 in [`governance.md`](governance.md) (about 125, with the G1 table and the
editorial notes), the 6 in section 6 of [`spec-findings.md`](../spec-findings.md), the citations in the comments
of the ten source files of the package, and the `rule` and `why` citations of the vector files
`authority-level.json` and `action-scope.json` were each compared with the cited lines of the spec at the tag.

**No wrong citation was found.**

One comment cites less than it claims: `GrantNeedsExpiry` (`escalation.go`) gives `SPEC.md:1594-1597` for both
of its rules. Those lines are the rule for `standing` against a mandatory source. The expiry of a `time_bound`
grant is `RFC-0026:139` (`expires_at`, "REQUIRED if `grant_scope: time_bound`"); `SPEC.md` does not state it.

The citations in the other four vector files (`authority-cap.json`, `escalation.json`, `eligibility.json`,
`spend.json`) were read with the vectors but not checked line by line.

---

## What the review tests cover

- **An independent model of the effective level** (`TestModelEvaluate`, 60,000 generated requests with a fixed
  seed; `TestModelEvaluateChains`; `FuzzModelEvaluate`). The model is a recursive walk written from
  `SPEC.md:1458-1481` and the GA entries, with none of the package's structure (no memo, no explicit stack). It
  compares status, level, the set of binding sources, and for a refusal the set of error codes. For each
  result it also checks that a request above the ceiling names sources whose grant does raise the level
  (`SPEC.md:1585-1591`).
- **An independent model of the scope decision** (`TestModelDecide`, 300,000 generated steps;
  `TestModelMatchPath`, every pattern up to 5 bytes against every path up to 6 bytes over `a / * .`;
  `TestModelPathFormCannotBeSidestepped`; `FuzzModelDecide`). The glob model is a backtracking matcher on the
  three sentences of `SPEC.md:1870-1875`; the path form is a regular expression and a segment list.
- **Tables from the spec text**: all 25 cells of `SPEC.md:1492-1498` and the minimum with each declared value
  (`TestTableCap`), a level against a ceiling for 504 pairs (`TestTableLevelAgainstCeiling`), the scale
  (`TestTableScale`), eligibility for 112 units and 8,112 steps (`TestTableEligibility`), 23,040 purchases
  (`TestTableSpend`), the escalation rules (`TestTableEscalationRules`).
- **Robustness**: every limit at its value and one above (`TestSoundLimits`), zero values, nil pointers and a
  chain of 200,000 references (`TestSoundOddInput`), no input changed and no result shared
  (`TestSoundNothingIsShared`), 16 goroutines on shared declarations under `-race`
  (`TestSoundSharedAcrossGoroutines`).

**Planted defects.** To see that these tests can fail, 85 defects were planted in a copy of the package, one at
a time, with `go test -overlay` (the checkout was not changed): 23 in `authority.go`, 15 in `scope.go`, 14 in
`glob.go`, 11 in `escalation.go`, 9 in `permission.go`, 6 in `spend.go`, 5 in `eligibility.go`, 2 in
`scale.go`. Two of them turned out to change no behaviour (`**` extended from one cell later, where the cell
before is already set; a custom action's cap read without the `execute` column, which equals the
`share_externally` column in every row). Of the other 83:

- the review tests (`TestModel*`, `TestTable*`, `TestSound*`) fail on **83**. One of them, `MatchPath` refusing
  a pattern of exactly `MaxPatternLength`, was missed at first and is caught since `TestSoundLimits` checks that
  limit;
- the package's own tests fail on **80**. The three they miss are test gaps, not defects: a token of exactly
  `MaxTokenLength` refused; a grant that raises only the first of two sources with the same id; a purchase
  that names no currency passing the currency check.

**Fuzzing.** `FuzzModelEvaluate`, `FuzzModelDecide` and the existing `FuzzDecide` and `FuzzMatchPath` ran for 60
seconds each with `-fuzzminimizetime 1s`. None failed.
