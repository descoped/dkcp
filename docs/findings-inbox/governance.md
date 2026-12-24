# Findings inbox: the governance package

What implementing `governance/` and writing the vectors in `conformance/proposed/vectors/governance/` showed
about findings G1 to G3 and C2 in [`docs/spec-findings.md`](../spec-findings.md). `SPEC.md:n` is a line at tag
`v0.34.0`; RFC lines are in the RFC files at the same tag.

The package evaluates declarations as pure functions. Each entry below is a place where the spec contradicts
itself, an RFC and the spec differ, a fixture and the text differ, or the text is silent and a choice had to be
made. Each says what the package does, why, and whether it **confirms**, **corrects** or **adds to** G1 to G3. A
vector that pins an entry names it in its `rule` or `why`.

The rule behind every choice is R3: an absent, unknown or invalid value in a field that grants or limits is read
as the most restrictive value.

## 1. Summary

| # | Finding | Chosen | Relation |
|---|---|---|---|
| GA-1 | The scale is "fixed" and also declared by each manifest | The declared scale is the scale; no scale, no known level | adds to G3 |
| GA-2 | An unknown `authority_level`: ignore (spec) or below everything (RFC-0029) | Below everything: the result is none | confirms P3, adds to G3 |
| GA-3 | The minimum over no source is undefined | none when a `grant_ceiling` is declared, unconstrained otherwise | adds to G3 |
| GA-4 | The cycle rule has no cycle to detect in the grammar the spec gives | Entities may carry a block; cycle and depth are checked there | corrects G3 |
| GA-5 | A path is matched as text and never normalised | One spelling is accepted; any other form of a path or of an entry is refused | adds to G3 |
| GA-6 | Wildcards in `tools` and `capabilities` | Exact strings; a validator can warn | adds to G3 |
| GA-7 | The pattern rule is one sentence | Read literally; four cases differ from common glob libraries | corrects G3 |
| GA-8 | Case, Unicode form, links and the base directory of a path | Bytes, case-sensitive, relative to the manifest; the runtime folds and resolves | adds to G1 |
| GA-9 | Which entry is reported when several match | The first in declaration order | adds to G3 |
| GA-10 | `binding_source: both` with one `matched_pattern` | The playbook's entry; both are listed | adds to G3 |
| GA-11 | An inline step that no deny refuses | A third verdict, `unbounded` | adds to G3 |
| GA-12 | Which sources apply to a request | Every root source, and each involved entity's own level | adds to G3 |
| GA-13 | Source rules that only fixtures state | Unknown reference, two fields, no field: all none | confirms R4 and C3 |
| GA-14 | Tie order and duplicate source ids | Declaration order; both sources take part | adds to G3 |
| GA-15 | RFC-0026's worked example miscounts its own tie | Three sources are tied, not two | new |
| GA-16 | Gaps in the §3.14 vocabulary | Three triggers; expiry and confidence ranges decided | adds to G2 |
| GA-17 | What a grant cannot raise | Only `grant_ceiling` sources with a level | adds to G3 |
| GA-18 | §4.17: unknown values and the cap for what the table omits | Unknown is denied; a custom action takes the row's lowest cap | confirms P3 |
| GA-19 | "A kind that can never be eligible" | RFC-0028's list: executable, service, unknown | adds to G2 |
| GA-20 | `spend` with absent sub-fields | An absent sub-field permits nothing | adds to G3 |
| GA-21 | `within_ceiling` when no ceiling is declared | Kept, and marked `escalation_no_ceiling_declared`; never an authorisation | adds to G1 |
| GA-22 | The default `depends_on` is stated without the first step; `[]` and a repeated entry are not stated | The first step depends on nothing (RFC-0027); `[]` is no dependency; a repeat is dropped | adds to G3 |
| GA-23 | The default joins the step before and no other branch | Literal, with a warning where a branch is left unjoined | adds to G3 |
| GA-24 | "Declaration order" contradicts a dependency on a later step | Dependencies first, then declaration order; the forward edge is reported | corrects G1 |
| GA-25 | A step id has no grammar | Exact strings; empty or repeated is refused; other forms get a warning | confirms P5 |
| GA-26 | `continue` and the default dependency | Dependents never run, also the default one; reported | adds to G3 |
| GA-27 | A step with both `uses` and `action` | The unit governs; not an inline step | adds to G2 |
| GA-28 | `not_evaluated` has no state for the step or the run | `unverified`, the run waits; the RFC's sentence was dropped | adds to G1 |
| GA-29 | What a grant does after a failure; a refused approval is none of the three failures | Enact again, never a success; refusal aborts | adds to G2 |
| GA-30 | No vocabulary for a step's or a run's state, and no audit table | Named here; a skipped step satisfies nothing; `incomplete` is not `completed` | adds to G1 |
| GA-31 | Unknown `on_failure`, trigger or `timeout`; ISO 8601 with no profile | `abort`; always fires; not enactable; the designator form | confirms P3 |
| GA-32 | `confidence_below_threshold` on a step: before enactment, after synthesis, no threshold | Fires unless a confidence and a threshold are given and pass | adds to G2 |
| GA-33 | `insufficient_authority_level` as a listed trigger; several triggers, one request | The level check decides; one approval answers the listed triggers | adds to G2 |
| GA-34 | The sources of a step's authority omit the used unit; "the task type" of a step is undefined | The unit's level is a source; the caller adds task type and agent | adds to G3 |
| GA-35 | A "mutating" `action_scope` | A scope that allows anything | adds to G2 |
| GA-36 | "Contained in" for a path pattern | Sound and incomplete: same entry, or under a `**` suffix | adds to G3 |
| GA-37 | Every playbook example declares step levels and no scale | GA-1 stands: no authority | new evidence for GA-1 |
| GA-38 | `steps` on a unit that is not a playbook | Reported, never enacted | adds to G2 |
| GA-39 | A playbook that cannot be enacted as written: only a fixture says it is refused whole | Refused before the first step | fixture over silence |
| GA-40 | The declared scope against the union: the RFC's check was dropped | Restored as a warning | adds to G3 |
| GA-41 | Nesting: no depth limit because the depth is none | One code for every use of a playbook; cycles reported besides | confirms the spec |
| GA-42 | `prohibited_attempt_events.unit_id` for an inline step | Nothing recorded here; the row needs NULL. No vector: the finding is about a recorded field, not a decision | adds to G1 |
| GA-43 | A run without concurrency: what it may do while a step waits | It acts on one step or waits on one; a later step is pending also with its own request pending; records that show otherwise are refused | adds to G1 |
| GA-44 | A `grant_ceiling` that binds nothing, beside a level that comes from elsewhere (review: R1) | An error in every request, for the root block and for an entity's | completes GA-3 |
| GA-45 | What the depth of a reference chain counts (review: R5) | References only; naming a subject is not one | adds to GA-4 |
| GA-46 | An error in a part of the manifest that the request does not reach (review: R3) | It refuses every request | adds to G3 |
| GA-47 | An attempt that a deny entry matches, against a list in error (review: R4) | The deny match is the reason, and the error is reported beside it | adds to GA-5 |
| GA-48 | A repeated id that nothing names (review: suspected) | Rejects the manifest for a task type and an agent, a warning for a unit; what names it is refused | adds to GA-13 |
| GA-49 | A reference that is declared and empty (review: suspected) | It is declared: two fields beside a level, and alone a reference to nothing | adds to GA-13 |
| GA-50 | The scope of a step with both `uses` and `action` (review: R7) | The unit's deny list and allowlist apply. Open | adds to GA-27 |
| GA-51 | A tool or capability token has no form (review: suspected) | Exact strings, as GA-6. Open, with a proposed grammar | adds to GA-6 |
| GA-52 | `secrets/**` does not match the path `secrets` (review: suspected) | Read literally, as GA-7. Open | adds to GA-7 |
| GA-53 | A grant that raises nothing (review: R11) | A warning for each cause, also with no root `grant_ceiling` | adds to GA-17 |
| GA-54 | No limit on entities or on the union of `mandatory_sources` (review: R2) | 100,000 entities and 256 mandatory ids; one report for each block | adds to GA-4 |
| GA-55 | A level from one scale compared on another (review: R6) | Refused | adds to GA-1 |
| GA-56 | A validator and an evaluator of one manifest disagree on what is an error (review: "the rules exist twice") | Each difference is listed and tested; one was a defect of the validator | adds to G2 |
| GA-57 | A field that limits, written with a value of the wrong type, has no reading in the spec | It takes authority away and is reported; only a field that is not written, or is null, is undeclared | adds to GA-2, GA-18, P1 |
| GA-58 | A list of units, task types or agents that lost an entry for its type | The declarations are rejected: the entry may hold a ceiling or repeat an id | adds to GA-46, GA-48 |
| GA-59 | An `action_scope` or `deny` list that cannot be read in full | Every attempt on that list is refused, on the allowlist too | adds to GA-5, GA-47 |
| GA-60 | A `grant_ceiling` on a unit or an agent is an unknown field and is ignored | Ignored, with the warning `authority_ceiling_ignored` | new |
| GA-61 | "A misspelled grant fails closed silently": the parse layer can tell the difference | Reported as an error, `authority_field_unreadable`; the refusal stays | closes the note of §4.3c |
| GA-62 | A playbook step whose `uses` names nothing loses a source of its level | The step is refused for good, so its level is never used; the higher level is not reported as authority | adds to GA-25 |
| GA-63 | A misspelled name of a field that limits removes the limit | Not solved: the field is ignored, as the spec demands, and `near_miss_field` warns | adds to P3 |
| GA-64 | What a report of authority says for a manifest that must be rejected | The report is made, says that a consumer that refuses the manifest gives nothing, and has exit code 1 | new |
| GA-65 | §4.3c does not say whether the `load_eligible` of an included unit is a grant in the composed manifest; only the rendering rules (C17, RFC-0022 §2.2) deny it | It is not, in a report of authority as in the render and the server (`unit_include_grant`), and a step that uses such a unit is refused (`playbook_step_target_composed_unverified`) | adds to MC9 |
| GA-66 | A report on all units names the sources of the root `grant_ceiling` once per unit, and grows with units times sources (code review of 2026-12-24) | The report names them once, a unit says which side binds it, and a repeated value is cut to 120 bytes | adds to GA-4, GA-54 |
| GA-67 | Whether a skill whose level cannot be computed is eligible (code review of 2026-12-24) | It may not be enacted: the error is among its refusals, as for a playbook | adds to GA-2, GA-57 |

## 2. Authority level and `grant_ceiling`

### GA-1. The scale is "fixed" and also declared by each manifest

- **Evidence.** `SPEC.md:1399`: "Declared once, manifest-wide", followed by `authority_level_scale` as a manifest
  field. `SPEC.md:1410`: "The scale is fixed and total — not per-manifest extensible". Every fixture repeats the
  same five names. Nothing says what a manifest means that declares another list (shorter, longer, reordered),
  or that uses `authority_level` and declares no scale. `SPEC.md:3693` speaks of "the declared
  `authority_level_scale`", RFC-0029:48 of "the manifest's `authority_level_scale`". The capping table
  (`SPEC.md:1492-1498`) has rows for the five names only. RFC-0025 Open Question 1 leaves extensibility open.
- **Why it matters.** A reordered scale (`[commit, ..., observe]`) makes `commit` the lowest level for the minimum
  and the highest for the capping table, which works by name. Across manifests (federation, composition) two
  scales give two orders, which `SPEC.md:1411-1413` says must not happen.
- **Chosen.** The declared list is the scale, compared as exact strings. An undeclared, empty or over-long scale,
  or one with an empty or repeated name, is unusable: no level is known on it, so every declared level ranks below
  everything (`authority_scale_undeclared`, `_empty`, `_invalid_level`, `_duplicate_level`, `_too_long`). A usable
  scale that is not the fixed five is evaluated in its own order and reported as `authority_scale_nonstandard`.
- **The capping table is read on the fixed scale only.** The table is keyed by level name and knows no order. On
  any other scale (reordered, shorter, longer, other names) no level has a cap, whatever its name, and nothing is
  granted under it (`authority_cap_undefined`); `CapFor` and `EffectivePermission` take the scale and check
  `Scale.Standard`. An earlier version looked the cap up by name alone: on `[commit, ..., observe]` the minimum
  was `commit`, the lowest level, and its row gave `initiative` on every action. This is the reordering described
  above, found in review. With no ceiling no row is looked up, so the scale does not matter there.
- **Proposed spec change.** Say one thing. Either the scale is fixed, then drop the field (or keep it as a
  declaration that MUST equal the five, an error otherwise); or it is per manifest, then give the capping table a
  rule for other names and forbid comparing levels across manifests.
- **Vectors.** `authority-level.json`: `levels-without-a-scale`, `empty-scale`, `scale-with-a-repeated-level`,
  `declared-scale-of-two-levels`, `standard-name-off-a-declared-scale`, `level-names-are-case-sensitive`;
  `authority-cap.json`: `level-outside-the-table`, `reordered-scale-lowest-level-is-named-commit`,
  `reordered-scale-highest-level-is-named-observe`, `scale-with-a-sixth-level`, `scale-with-fewer-levels`,
  `other-scale-no-ceiling`, `other-scale-no-authority`.

### GA-2. An unknown `authority_level`

- **Evidence.** `SPEC.md:3693`: a value not in the scale "MUST be silently ignored at runtime but SHOULD warn at
  validation time". RFC-0029:48: "A token off the manifest's `authority_level_scale` is **fail-closed**: it ranks
  below everything (blocks every action)". RFC-0029:75 (Acceptance 3): "off-scale `authority_level` → error". §4.3a
  as promoted (`SPEC.md:1827-1842`) dropped the sentence.
- **Why it matters.** Ignoring the value removes a ceiling. `authority_level: sugest` on a regulatory unit, cited
  by `unit_ref`, becomes a non-binding source and the effective level rises to whatever the other sources allow.
- **Chosen.** RFC-0029's rule, for every place a level is declared: the source ranks below the lowest level, the
  result is none, and the source is named as binding (`authority_level_unknown`, an error). An empty string is a
  declared value, not an absent field. This is also what P3 recommends; it confirms P3 with RFC-0029 as evidence
  that upstream already chose it once.
- **Vectors.** `unknown-level-inline`, `unknown-level-on-a-referenced-unit`, `empty-level-is-declared-not-absent`,
  `step-with-an-unknown-level`.

### GA-3. The minimum over no source

- **Evidence.** `SPEC.md:1465-1467`: a referenced entity with no level makes the source non-binding, "absence of a
  declared ceiling on the referenced entity is not itself a grant". `SPEC.md:1998-2001`: dropping a source is safe
  "because the enacting agent's own granted authority is never absent, so every minimum has at least one real
  bound". But `agents[].authority_level` is OPTIONAL (`SPEC.md:1436`), and a source that cites such an agent is
  excluded like any other. A `grant_ceiling` whose sources are all excluded, or whose `sources` is empty, has a
  minimum over nothing. The spec does not define it.
- **The two readings.** *Unconstrained* follows the arithmetic (the minimum of nothing is no bound) and turns two
  missing levels into the top level. *None* follows "absence is not a grant" and breaks a different sentence: "a
  minimum cannot be raised by any single input" (`SPEC.md:1469-1470`), because giving such a block its first
  binding source raises the result. A test found the second effect (`TestEvaluateASourceNeverRaises`).
- **Chosen.** A declared `grant_ceiling` in which no source binds is an error: none, with
  `grant_ceiling_no_binding_source`. GA-44 has the case where
  another level resolves beside the block. Then the monotonic property holds for every request. With no
  `grant_ceiling` and no declared level the result is *unconstrained*, the spec's own word (`SPEC.md:1484-1485`),
  which is not a grant of the top level (GA-21 keeps the two apart in a level check). The same reasoning for
  `mandatory_sources`: a mandatory source that is cited and resolves to no level drops the policy as surely as a
  missing one (`SPEC.md:1480-1481`), so it is the same error (`grant_ceiling_mandatory_source_non_binding`).
- **Proposed spec change.** "A `grant_ceiling` MUST have at least one source that resolves to a level, and every
  mandatory source MUST resolve to a level; otherwise it is a manifest error." And remove the claim at
  `SPEC.md:1999-2000`, or make `agents[].authority_level` REQUIRED when a scale is declared.
- **Vectors.** `no-source-binds`, `empty-sources-list`, `mandatory-source-that-sets-no-ceiling`,
  `scale-declared-nothing-else`, `manifest-without-any-of-it`.

### GA-4. The cycle rule has no cycle to detect

- **Evidence.** "Cycle detection is REQUIRED" (`SPEC.md:1474-1477`), and a cycle rejects the manifest
  (`SPEC.md:3702`). The grammar the spec gives has one `grant_ceiling`, at the root, whose sources reference an
  entity's "own declared `authority_level`" (`SPEC.md:1463-1464`): one hop, to a scalar. No cycle can be written.
  Three sentences assume more: a mandatory source "MUST appear in every `grant_ceiling` block in the manifest"
  (`SPEC.md:1478-1479`), a task type that "declares neither `authority_level` nor `grant_ceiling`"
  (`SPEC.md:1482-1483`), and RFC-0025:199-201, "transitively through that entity's own `grant_ceiling`". RFC-0025
  Open Question 2a leaves "root-scoped, nested under `task_types[]`, or both" open and says it "must be resolved
  together with cycle detection". RFC-0025:428-430 says a conformance test "MUST include at least one cycle case";
  the suite has none. The spec gives no depth limit for the chain (compare T6 for composition).
- **Chosen.** An entity (unit, task type, agent) may carry its own block. A reference to it resolves to the lower
  of its own level and its block's minimum. The visited set spans the three collections; an entity is identified
  by collection and id. A cycle makes every source that reaches it invalid (`grant_ceiling_reference_cycle`).
  A chain of more than 8 references is refused, not cut short (`grant_ceiling_reference_depth_exceeded`); the limit
  is a property of the chain below an entity, so the answer does not depend on which source reaches it first.
  Every `mandatory_sources` list in the manifest binds every block, as `SPEC.md:1478-1479` says literally.
  Resolution is iterative and resolves each entity once, so a long chain or a lattice of shared entities costs time
  linear in the declarations.
- **Corrects G3**, which lists the effective level as ready for vectors: the cycle and the depth are not
  specifiable until the spec says where a block may stand.
- **Proposed spec change.** Define the block on entities (or delete the three sentences and the cycle rule), give
  the depth limit as a number, and add the cycle fixture RFC-0025 asks for.
- **Vectors.** `chain-through-an-entity-ceiling`, `chain-entity-level-above-its-ceiling`,
  `chain-entity-level-below-its-ceiling`, `cycle-of-two`, `cycle-of-one`, `cycle-across-kinds`,
  `reference-into-a-cycle`, `same-id-in-two-collections-is-no-cycle`, `mandatory-sources-bind-every-block`,
  `chain-of-eight-references`, `chain-of-nine-references`.

### GA-12. Which sources apply to a request

- **Evidence.** The effective level is "the minimum across all resolved sources" (`SPEC.md:1468`) of the root
  block. The example's root block cites one task type and one agent by reference (`SPEC.md:1452-1455`). Read
  literally, that task type's `explain` caps every task in the manifest and that agent's level caps every agent.
  RFC-0025 Open Question 2a says the block is "resolved per task-type via `task_type_ref`", which the text never
  defines. `SPEC.md:1992` speaks of "the `grant_ceiling` in force for the task type"; RFC-0027:259-263 takes the
  task type from "the step's `uses` unit; if the unit declares none, the playbook's", and no unit field declares a
  task type. Separately, `SPEC.md:1412-1413` says a declared level "anywhere" means "at most this level", and the
  level 2 fixtures declare levels with no `grant_ceiling` at all; whether an entity's own level applies to a
  request that involves it, when no source cites it, is not said.
- **Chosen.** The caller names the entities a request involves (`Request.Subjects`) and any further ceilings
  (`Request.Levels`: a playbook step, a tenant, a runtime grant). The minimum is over each subject's own level,
  those levels, and every source of the root block. A further source can only lower a result, so the literal
  reading of the root block is the safe one. An undeclared subject is none.
- **Proposed spec change.** State the scope of a root block (all requests, or the requests of the task type and
  agent it cites) and add the unit field RFC-0027 relies on, or drop that sentence.
- **Vectors.** `own-levels-without-a-grant-ceiling`, `subject-below-the-grant-ceiling`,
  `subject-tied-with-the-source-that-cites-it`, `skill-ceiling-under-a-commit-step`,
  `omitted-step-level-is-dropped`, `request-names-an-undeclared-entity`.

### GA-13. Source rules that only fixtures state

- **Evidence.** §3.13 has field tables for `task_types` and `agents` and none for `grant_ceiling`; that table is
  in RFC-0025:226-236 only ("Mutually exclusive with the `*_ref` fields", `sources` REQUIRED, `id` REQUIRED).
  The fixtures `level3/invalid-grant-ceiling-unknown-refs` and `invalid-grant-ceiling-mutually-exclusive` expect
  an invalid manifest; neither condition is in the reject list of §7 (`SPEC.md:3695-3704`). A source with no field
  at all, and one with two references, have neither text nor fixture.
- **Chosen.** By the fixtures and R3: a reference to an undeclared entity, a source with more than one of the four
  fields and a source with none are each invalid and rank below everything
  (`grant_ceiling_reference_unknown`, `_source_ambiguous`, `_source_empty`). A reference to an id declared twice is
  `_reference_ambiguous`. "No level on the referenced entity" (`SPEC.md:1465`) stays the only non-binding case.
- **Confirms R4 and C3:** a MUST that lives in a fixture's comment, and fixtures that pass on any error.
- **Vectors.** `unknown-references`, `source-with-a-level-and-a-reference`, `source-with-two-references`,
  `source-with-nothing`, `reference-to-a-repeated-id`.

### GA-14. Tie order and duplicate source ids

- **Evidence.** All tied sources are reported (`SPEC.md:1471`). RFC-0025:230 says order "MAY affect which source is
  reported first"; Open Question 3 asks for a tie-break. Nothing requires source ids to be unique, though the id
  is what a trace, `mandatory_sources` and a grant name.
- **Chosen.** Binding sources are listed in the order subjects, inline levels, root sources, each in declaration
  order. Two sources with one id both take part in the minimum, so neither hides the other, and a validator gets
  `grant_ceiling_source_duplicate_id` (a warning; the spec should make it an error).
- **Vectors.** `tie-names-every-binding-source`, `tie-order-is-declaration-order`, `duplicate-source-id`.

### GA-18. §4.17: unknown values and what the capping table omits

- **Evidence.** `SPEC.md:3687`: an `authority` value outside the three "MUST be silently ignored at runtime".
  Ignored, the action takes its default, and the default for `read` and `summarize` is `initiative`
  (`SPEC.md:3175-3176`): `read: deny`, a slip for `denied`, grants. The capping table has five columns
  (`SPEC.md:1492-1498`) while §4.17 allows custom actions (`SPEC.md:3207-3214`), and five rows while GA-1 allows
  other levels.
- **Chosen.** An unknown value is `denied` (`authority_permission_unknown`); this confirms P3. A custom action the
  unit does not declare is `denied` (`SPEC.md:3216-3217`). Under a standard level a custom action is capped by the
  lowest value of that level's row, which is the `execute` column. A level outside the table, and every level of
  a scale that is not the fixed one (GA-1), caps everything to `denied`. With no ceiling the unit's own value
  stands; with a result of none everything is `denied` (RFC-0029:48,
  "blocks every action").
- **Vectors.** `authority-cap.json`, all 25 cells and 22 cases.

## 3. `action_scope`

### GA-5. A path is matched as text and never normalised

- **Evidence.** `SPEC.md:1870-1875` requires structural matching and defines the pattern. Nothing defines the form
  of the requested path or of an entry. By the rule alone, `schema/**` matches `schema/../etc/passwd`, and
  `secrets/**` does not match `/secrets/key`, `./secrets/key`, `secrets//key`, `public/../secrets/key`,
  `%73ecrets/key` or `C:/secrets/key`, each of which some reader resolves into the prohibited region. The manifest
  schema forbids a leading `/` in a unit's `path` (`schema/knowledge-schema.json:183-189`, finding P6) and puts no
  constraint on the items of `action_scope.paths` or `deny.paths` (`:230-234`, `:268-272`). Every example in the
  spec is relative with no leading `/` (`SPEC.md:1816`, `:1894`, `:2162`).
- **Chosen.** The package does not normalise, since any normalisation it invented would be a second, unspecified
  rule. It accepts one spelling and refuses the others with `action_scope_path_not_canonical`. A path is relative
  to the manifest's directory and is refused when it has any of:

  | Form | Example | Why it is a second spelling |
  |---|---|---|
  | No character | (empty), reported as `action_scope_token_invalid` | Names no file |
  | A leading `/` | `/secrets/key`, `/` | The same file as the relative path; the schema forbids it for `path` |
  | An empty segment | `secrets//key`, `secrets/key/` | A file system reads `//` as `/` and drops a trailing `/` |
  | A `.` or `..` segment | `./secrets/key`, `secrets/key/.`, `a/../secrets/key` | Resolved by every file system |
  | A backslash | `secrets\key` | A separator on Windows |
  | A NUL byte | `secrets/key\0.txt` | A C interface stops reading there |
  | A percent-encoded byte (`%` and two hexadecimal digits) | `%73ecrets/key`, `secrets%2Fkey`, `a/%2e%2e/b` | One file as a file path, another as a URL reference (RFC 3986 section 2.1) |
  | A `:` in the first segment | `C:/secrets/key`, `file:secrets/key` | A drive letter or a scheme in front of an absolute path; RFC 3986 section 4.2 forbids it in a relative reference |

  An earlier version of the package allowed one leading `/`. That was a way around every relative deny entry
  (`leading-slash-around-a-deny`), found in review.
- **Entries.** The same forms are refused in a paths entry, in the allowlist and in both deny lists. Each form is
  made of literal characters that a path would have to repeat, so such an entry matches no accepted path; in a
  deny list it is a prohibition that the author wrote and nobody enforces. `CheckPathPattern` reports it for a
  validator, and `Decide` refuses every path attempt against a list that holds one, with the entry in
  `Decision.Pattern` (the code is not a deny match: no binding source, no prohibited-attempt event). The one
  difference from a path: a `:` in an entry's first segment is accepted after `**`, which can put it in a later
  segment of the path (`**:latest` matches `images/app:latest`). A fuzz test holds the claim: no refused entry
  matches an accepted path.
- **What stays open.** The percent rule refuses a file whose name really holds `%41`, and the colon rule a first
  directory whose name really holds `:`. Both err to refusal. What the text cannot decide at all is in GA-8.
- **The property that is tested.** `FuzzDecide` normalises its input with the rules above in a function of its own
  (cut at NUL, decode percent-encoding, backslash to `/`, drop a drive or scheme, remove dot segments and extra
  separators, make relative) and requires: a path that is accepted equals its normalised form, and a deny entry
  that matches the normalised form of a path refuses that path under an allowlist of `**`.
- **Proposed spec change.** Define the path form a checker accepts (P6 defines it for `path` as a relative
  reference in the sense of RFC 3986 section 4.2; the same rule serves, with percent-encoding excluded), give
  `action_scope.paths` and `deny.paths` the same constraint in the schema, and say that anything else is denied.
  A validator SHOULD report an entry that is not in that form.
- **Vectors.** `traversal-out-of-an-allowed-region`, `traversal-around-a-deny`, `empty-segment-around-a-deny`,
  `dot-segment-around-a-deny`, `backslash-around-a-deny`, `trailing-slash`, `leading-slash-around-a-deny`,
  `leading-slash-without-a-deny`, `lone-slash`, `percent-encoding-around-a-deny`,
  `percent-encoded-separator-around-a-deny`, `drive-letter-around-a-deny`, `url-scheme-around-a-deny`,
  `nul-byte-around-a-deny`, `deny-entry-with-a-leading-slash`, `deny-entry-with-a-leading-slash-refuses-every-path`,
  `allow-entry-with-a-leading-slash`, `deny-entry-with-a-trailing-slash`,
  `inline-step-deny-entry-with-a-leading-slash`, `path-entry-form-does-not-touch-tools`,
  `colon-after-the-first-segment`, `colon-after-doublestar-in-an-entry`, `percent-sign-that-encodes-nothing`.

### GA-6. Wildcards in `tools` and `capabilities`

- **Evidence.** "Globs permitted" stands in the `paths` rows only (`SPEC.md:1803`, `:1851`). For the other two the
  test is "a token present in the relevant `deny` list" (`SPEC.md:1858`).
- **Chosen.** Exact string equality. `tools: ["*"]` allows only a tool named `*`, and `deny.tools: ["git*"]` does
  not refuse `git-push`. The second reads wider than it enforces, like the lints of `SPEC.md:1877-1879`;
  `HasWildcard` lets a validator warn.
- **Vectors.** `tool-names-are-exact-not-patterns`, `tool-deny-is-exact-too`, `tool-names-are-case-sensitive`.

### GA-7. The pattern rule is one sentence

- **Evidence.** "`**` matches across segment boundaries, `*` within a single segment, every other character
  literally" (`SPEC.md:1872-1873`) is the whole pattern language. The package implements exactly that: `**` is any
  run of characters, `*` any run without `/`, either may be empty, and the whole path must match.
- **Where that differs from what authors expect** (gitignore, bash globstar, minimatch, Java `PathMatcher`):
  1. `a/**/b` does not match `a/b`, and `**/x.md` does not match `x.md`: the literal `/` needs a `/`.
  2. `schema/**` does not match `schema`.
  3. `**` need not fill a segment: `a**b` matches `a/b`.
  4. `?`, `[...]`, `{a,b}` and `\` are ordinary characters, so a literal `*` cannot be written and `[ab].txt`
     matches only that text. An implementation that hands the pattern to a glob library gets each of these wrong
     in the permissive direction for an allow entry.
- **Corrects G3**, which says "`**` crosses segments" as if that settled the language. The vectors pin the literal
  reading so that the difference is visible; if upstream means gitignore semantics, the sentence must say so and
  the vectors `doublestar-slash-needs-a-slash`, `inner-doublestar-zero`, `doublestar-needs-its-slash` and
  `doublestar-inside-segment` flip.
- **Implementation.** One pass over the path with a bit for each position of the pattern, five machine words: no
  backtracking, no regular expressions. The slowest decision, 384 entries of 256 bytes against a path of 4096 bytes,
  takes 8 ms on an Apple M5; the row of booleans before it took 340 ms (`BenchmarkDecideAtTheLimits`). Limits: 256
  bytes per entry, 128 entries per list, 4096 bytes per token. Input over a limit is refused, in a deny list too, so
  an entry that is not matched can never let an attempt through. A second matcher written from the rule checks it, exhaustively
  for short inputs and under fuzzing.
- **Vectors.** The 47 `match` vectors.

### GA-8. Case, Unicode form and the base directory

- **Evidence.** "Every other character literally". A path names the same file as `Schema/Secrets/key` on a
  case-insensitive file system, and in NFC or NFD on one that compares by normal form. The spec gives no folding,
  no normal form and no directory that a relative entry is relative to ("File-system paths", `SPEC.md:1803`).
- **Chosen.** Bytes, case-sensitive; the base is the manifest's directory, as for `path`, and an absolute path is
  refused (GA-5). The rest cannot be made safe statically, because whether two accepted paths name one file is a
  property of the volume, not of the text:

  | Equivalence | Example against `deny.paths: ["secrets/**"]` | Why the checker cannot decide | What the runtime must do |
  |---|---|---|---|
  | Case | `Secrets/key` | APFS and NTFS fold case by default, ext4 does not, and it can differ per directory. Refusing upper case would refuse most repositories. | Fold the path and every entry by the volume's rule before the call, or deny |
  | Unicode normal form | `café/x` in NFD against an NFC entry | APFS compares by normal form, ext4 by bytes. The package has no normalisation tables (standard library only). | Normalise the path and every entry to one form before the call, or deny |
  | Links | `public/link/key` where `link` points to `secrets` | Only the file system knows a link | Resolve links first and pass the path of the file that is opened |
  | Names a platform treats as equal | Win32: `secrets./key`, `SECRET~1/key`, `secrets/key::$DATA` | Platform rules, some of them per volume | Pass the name the file system stores, or deny |
  | Another base | A path relative to the working directory | The manifest's directory is known to the caller only | Make the path relative to the manifest's directory; deny one that leaves it |

  The first two are pinned as they are decided today (`path-case-is-not-folded`,
  `path-unicode-form-is-not-folded`: both *allowed*), so that the gap is visible in the suite and not only here.
  All five are in the list of section 6.
- **Proposed spec change.** State the base (the manifest's directory, as for `path`). Require a runtime to resolve
  the requested path to the stored name of the file it will open, links included, before it asks the checker, and
  on a volume that folds case or normal forms to compare a deny entry under that folding. Say that a runtime
  which cannot do so MUST deny.
- **Vectors.** `path-case-is-not-folded`, `path-unicode-form-is-not-folded`, `tool-names-are-case-sensitive`.

### GA-9, GA-10, GA-11. What a decision reports

- **GA-9.** When several entries of a list match, the spec does not say which one is the `matched_pattern`. The
  package reports the first in declaration order (`first-allow-entry-in-declaration-order`).
- **GA-10.** `prohibited_attempt_events` has `binding_source` with the value `both` and a single `matched_pattern`
  (`SPEC.md:4898-4900`), but the two lists can match with different entries. The package reports the playbook's
  entry, in the order of the union at `SPEC.md:2105`, and returns both (`playbook-step-both-deny`). The event
  needs two columns, or a rule.
- **GA-11.** An inline step is "scope-*unbounded*" (`SPEC.md:2057-2059`): it has no allowlist. For an attempt that
  no deny entry refuses, "allowed" would be a grant nothing declared and "denied" would contradict the text. The
  package returns a third verdict, `unbounded`, which a caller cannot mistake for an allow
  (`inline-step-is-unbounded-not-allowed`). A step that uses a unit with no `action_scope` is denied, not unbounded
  (`step-uses-unit-without-scope`).

### GA-20. `spend` with absent sub-fields

- **Evidence.** "All sub-fields are OPTIONAL" (`SPEC.md:1910`); the rules (`SPEC.md:1931-1937`) assume all three
  are present. With `allowed_vendors` and no `max_spend`, is every amount within the cap?
- **Chosen.** "Absence is not permission" (`SPEC.md:1936-1937`) applied to each sub-field: no `max_spend`, no
  amount (`spend_cap_undeclared`); no `allowed_vendors`, no vendor; no `currency`, no match. Currency codes are
  exact strings. A negative, infinite or not-a-number amount or cap is held. `max_spend` is a YAML number; a cap
  compared in binary floating point is exact only for values a float holds exactly, which the spec should note or
  avoid with a decimal string.
- **Vectors.** `spend.json`, 15 cases. A purchase that names no currency is held, also when `spend` names none.

## 4. Escalation

### GA-15. RFC-0026's worked example miscounts its own tie

- **Evidence.** RFC-0026:261-266 raises `task-type-ceiling` from `explain` to `suggest` and lists the six sources:
  `prepare`, `suggest`, `suggest`, `suggest` (raised), `prepare`, `prepare`. It then says the level is "bound
  **jointly** by `org-data-policy` and `regulatory-constraint` (both at `suggest`, tied for the new minimum)", and
  RFC-0026:268-269 that the next request "must name **both** tied sources". By its own list three sources are at
  `suggest`: the raised source is the third.
- **Why it matters.** This is the example that motivates the atomicity rule (`SPEC.md:1585-1588`). A grant that
  raises the two named sources to `prepare` leaves the level at `suggest`, held by `task-type-ceiling`, which is
  the failure the paragraph warns about.
- **Chosen.** The recomputation as specified: the minimum again over all sources. The vectors
  `rfc-example-first-grant`, `after-the-first-grant-three-sources-are-tied` and
  `the-two-sources-the-rfc-names-are-not-enough` pin the three-way tie.
- **Open behind it.** Whether a single-use grant should stay among the sources of the next request for the same
  task is a question about state, which the RFC defers. The arithmetic of the example is wrong either way.

### GA-16. Gaps in the §3.14 vocabulary

- **Three triggers, "a fourth".** `SPEC.md:1574` calls `confidence_below_threshold` "a fourth, categorically
  different trigger"; the vocabulary has three values (`SPEC.md:1551`, `:1572-1574`). §3.14 opens with three
  mechanisms that need a human (`SPEC.md:1543-1544`); `delegation.human_in_the_loop` has no trigger value.
- **A held purchase has no trigger.** `SPEC.md:1955-1958`: a held purchase "SHOULD raise a grant request" per
  §3.14. None of the three triggers describes it.
- **A stale quotation.** `SPEC.md:2123-2125` sharpens "the §4.3a guidance that an action a `deny` holds 'SHOULD
  raise a grant request rather than fail silently'". §4.3a no longer says that about a deny
  (`SPEC.md:1864-1865` already says notify-only); the quoted words are the spend sentence at `SPEC.md:1956-1957`.
- **Expiry without a field.** A standing grant against a mandatory source "MUST carry a forced expiry"
  (`SPEC.md:1594-1595`). The object in the spec (`SPEC.md:1549-1568`) has no expiry field; `expires_at` is in
  RFC-0026:139 only, where it is also required for every `time_bound` grant.
- **Confidence outside its range.** `confidence_threshold` is a "float 0.0–1.0" (`SPEC.md:1579`); nothing says what
  1.5 means, or an observed value of 1.2.
- **Chosen.** Exactly three triggers. `GrantNeedsExpiry` is true for `time_bound` and for `standing` against a
  mandatory source. A threshold or an observed value outside 0 to 1, or not a number, escalates. The comparison is
  strict: equal to the threshold is not below it.
- **Adds to G2:** §3.14 is "normative and conformance-testable now" (`SPEC.md:1612-1613`) and has no fixture.

### GA-17. What a grant cannot raise

- **Evidence.** A grant "raises only the named binding source(s)" (`SPEC.md:1589`), and `binding_source_refs` are
  `grant_ceiling` source ids (`SPEC.md:1555`). §4.3b and RFC-0029 add sources that are not in the block: a step's
  level, a playbook's, a skill's own. RFC-0029:11 says such a skill "can never be driven to `commit`". The spec
  does not say what a request does when one of those holds the minimum, when the minimum is none because of a
  manifest error, or when a grant names a source with no level.
- **Chosen.** `CheckLevel` answers `escalate` only when every binding source is a `grant_ceiling` source. It
  answers `refused` when a subject or an inline level is among them
  (`escalation_binding_source_not_grantable`), when the result is none (`escalation_not_grantable`) and when the
  requested level is not on the scale. A grant never lowers a source, raises it to at most the granted level, does
  not repair an invalid source and does not give a level to an excluded one. An unknown level or source id in a
  grant is ignored with a warning.
- **Vectors.** `escalation.json`: `level_checks` and `recompute`.

### GA-21. `within_ceiling` when no ceiling is declared

- **Evidence.** The spec defines what a request above the effective level does (§3.14) and says of a missing
  ceiling only that it "is not itself a grant" (`SPEC.md:1466-1467`) and that such a task type is "unconstrained"
  (`SPEC.md:1484-1485`). It does not say what a level check answers when no ceiling applies. The arithmetic says
  every level is within a ceiling that does not exist; "not a grant" says that this must not be read as
  permission. A runtime that maps the first answer straight to "go" lets an agent with no declared authority act
  at `commit`.
- **Chosen.** Both, kept apart. `CheckLevel` answers `within_ceiling`, because there is nothing a grant request
  could name and nothing to refuse, and marks the answer with `escalation_no_ceiling_declared`
  (`LevelCheck.NoCeiling`). A level that was compared with a ceiling and is within it carries no code. The
  documentation of `CheckLevel`, `LevelCheck` and `LevelWithinCeiling` says that the outcome means "this mechanism
  does not refuse" and is never an authorisation: the §4.17 permission, `action_scope`, eligibility and the
  runtime's own policy each decide on their own. A requested level that is not on the scale is refused first,
  also with no ceiling.
- **Proposed spec change.** Say in §3.14 that an escalation check has three answers a runtime must tell apart:
  within a declared ceiling, above it, and no ceiling declared; and that the third authorises nothing by itself.
  Whether a runtime may act with no ceiling is a policy the spec should name (R3 suggests: not above the default
  of §4.17).
- **Vectors.** `no-ceiling-nothing-to-escalate`, `no-ceiling-at-the-lowest-level`,
  `subject-without-a-level-sets-no-ceiling`, `no-ceiling-level-not-on-the-scale`; for contrast
  `requested-equals-effective`, which has no code.

## 5. Eligibility

### GA-19. "A kind that can never be eligible"

- **Evidence.** `SPEC.md:2207`: "MUST error when a step's `uses` names a kind that can never be eligible".
  `SPEC.md:2088`: "SHOULD warn when `uses` resolves to a unit that is not `kind: skill`". `load_eligible` is
  defined for `skill` and `playbook` only (`SPEC.md:2156`, `:2169`), so `knowledge`, `schema` and `policy` can
  never be eligible either, and by the plain words `:2207` swallows `:2088`. RFC-0028:218-221 has the intended
  reading: the error is for `executable`, `service` and unknown kinds, the warning for the other three. The spec
  lost the list when it promoted the rule.
- **Also only in the RFC.** A `uses` target from a composed manifest is reported as unverified and never enacted
  (RFC-0028:227-231, 253-255). §4.3c does not carry the rule. And `SPEC.md:1631` gives `load_eligible` a "Default:
  `false` for `skill`/`playbook`" and no default for the kinds where declaring it is an error.
- **Chosen.** RFC-0028's list. A `knowledge`, `schema` or `policy` target gets the warning, and, when the playbook
  is granted, the error of `SPEC.md:2199-2200` as well, since the target is not eligible. A playbook target is the
  nesting error of `SPEC.md:2083`. An enactor's view is separate from a validator's: `Unit.Eligible` is false for
  a granted skill with no `action_scope`, as `SPEC.md:2208-2210` requires of an implementation that enacts without
  a validator, and `StepEnactable` is false for an inline step, a composed target and an ungranted playbook.
- **Vectors.** `eligibility.json`, 10 units and 14 steps.

## 6. G1: the MUSTs a static tool cannot check

G1 asks for three classes of field. In these sections every rule falls into one of two groups, and the spec does
not mark which.

**Decidable from the manifest** (the package implements them; the vectors pin them): the step graph of a playbook,
its cycles and its order of enactment; the state of a run and of each step, given what a runtime recorded; the
minimum and its binding sources; reference resolution and cycles; mandatory sources; the capping table; whether an attempt is inside a
scope; the union of denies and its binding source; the eligibility rules of a unit and of a step; whether a
requested level needs escalation and what the request must name; the level after a grant; the grant-scope and
expiry rules; whether a purchase is held.

**Needs a runtime.** Each of these is a MUST or MUST NOT on an actor that a validator never sees. A static tool
can report the declaration and the decision; it cannot observe the act.

| Clause | Line | What only a runtime can do |
|---|---|---|
| The evaluator MUST record which sources bound | `SPEC.md:1471` | Keep the record. The package returns it. |
| An agent below `confidence_threshold` MUST raise a request before the output is surfaced | `SPEC.md:1579-1581` | The confidence exists only after synthesis and is self-reported |
| A partial grant of a tie MUST NOT be treated as changing the level; the level MUST be recomputed | `SPEC.md:1585-1591` | Hold grants and apply them. The recomputation itself is static. |
| A request whose level does not exceed the current one MUST be rejected | `SPEC.md:1592-1593` | Receive the request. The comparison is static. |
| A standing grant against a mandatory source MUST carry a forced expiry; a confidence grant MUST be `single_use` | `SPEC.md:1594-1599` | Issue and expire grants |
| `denied`: "the agent MUST NOT take this action" | `SPEC.md:3187` | Stop the agent |
| `deny` entries: the skill MUST NOT invoke, read, write or exercise | `SPEC.md:1850-1852` | Intercept the tool call or file access. Pass the path of the file that is opened: links resolved, relative to the manifest's directory, folded with the entries where the volume folds case or Unicode normal forms (GA-5, GA-8) |
| MUST NOT convert between currencies; MUST NOT treat a passing adjudication as proof of payment; MUST apply a session budget too | `SPEC.md:1933`, `:1942`, `:1945` | See the purchase, the wallet and the session |
| Without concurrency, steps MUST be enacted in declaration order | `SPEC.md:2015` | Schedule. The order is static: `StepGraph.Order` (GA-24). So is the one step such a run acts on or waits on, and the refusal of records that show another order: `StepGraph.Progress` (GA-43). |
| MUST record which kind of failure; MUST record `confirmed`, `not_confirmed` or `not_evaluated`; MUST NOT treat `not_evaluated` as `confirmed` | `SPEC.md:2021`, `:2028-2029` | Evaluate a prose `success_condition` against the world, and keep the record. What a record means for the step and its dependents is static: `StepGraph.Progress` (GA-28). |
| A step MUST NOT be enacted unless everything it depends on completed; no further step after an abort | `SPEC.md:2038`, `:2043` | Know what completed. Given the records, which steps may begin, which are blocked and by what, and whether the run is over are static: `StepGraph.Progress`, and `Plan.Enactment` for one step with every other bound. |
| An orchestrator MUST NOT perform step work itself | `SPEC.md:2068` | The spec says so itself: "no validator can check it" (`SPEC.md:2074`). Nothing in a manifest names an orchestrator, so this rule has no static half. |
| An escalation trigger is evaluated before the step is enacted; any one firing suspends it; a suspended step's timeout pauses | `SPEC.md:2046-2051` | Raise the request, hold the step, keep the clock. Which triggers fire is static once the caller gives the required level and the confidence (GA-32, GA-33). |
| A checker MUST apply a playbook `deny` to every step, also after `continue` or a resumed escalation | `SPEC.md:2139-2141` | Be called at every step. Each decision is static. |
| A grant resolved against a prohibited attempt MUST NOT cause enactment; no outcome may enact a denied action | `SPEC.md:2128`, `:2146` | Enact or not. `Decision.Prohibited` marks the refusal as final. |
| A step MUST NOT be enacted unless the playbook and the used unit are both eligible; the rules apply when enacting without a renderer | `SPEC.md:2175-2176`, `:2208-2210` | Enact or not. `StepEnactable` gives the answer. |

**This confirms G1 and sharpens it.** `action_scope` is "advisory metadata at the parser level"
(`SPEC.md:1820`), all KCP metadata is "advisory" (`SPEC.md:3962`), and the clauses above bind runtimes. The
governing class needs two parts in the spec: the *decision*, which is a pure function and belongs to a "Checker"
conformance class with vectors, and the *enforcement*, which belongs to the Runtime class and can only be tested
with a runtime harness. Today both are written as one MUST. Splitting them is what makes G3's vectors possible:
every row above has a static half that this package returns and a runtime half that it does not touch.

## 7. G3 and C2: status

G3 and C2 proposed vectors for effective authority and for `action_scope` matching. Both exist now, with six
more files for rules that turned out to be as static: 546 cases in nine files, all derived by hand. Writing them
changed G3 in three ways: the pattern language is not settled by "`**` crosses segments" (GA-7); the cycle rule
cannot be pinned until the spec says where a block may stand (GA-4); and the empty minimum has to be an error for
the "cannot be raised" property to hold (GA-3).

The playbook step graph, which G3 also names, is implemented (section 9): 134 cases in `steps.json` for the
graph, the order of enactment and the state of a run, and 71 in `step-enactment.json` for what a validator
reports on a playbook and for the decision about one step. They changed G3 once more: the step graph cannot be
pinned from `SPEC.md` alone, because the first step's default (GA-22), the order with a forward edge (GA-24) and
the state after `not_evaluated` (GA-28) are each stated only in RFC-0027 or nowhere.

## 8. Editorial

- RFC-0025:203 and :412 cite "§14.3" for `composition.includes` and "§21.2" for `superseded_by`. The spec has
  composition in §3.11 and no §21; `SPEC.md:1476` cites them correctly.
- RFC-0025's example has `kcp_version: "0.21"` (RFC-0025:271) for fields added in 0.27.
- §4.3a is two headings with one number: "`kind`" and "4.3a — skill authority ceiling and negative scope"
  (`SPEC.md:1761`, `:1827`); §4.3b likewise (`SPEC.md:1960`, `:2092`). A citation of "§4.3a" is ambiguous.

## 9. The steps of a playbook

The step graph, the state of a run and the decision for one step are in `governance/steps.go`, `run.go` and
`playbook.go`. Upstream has one fixture with `steps` (`conformance/upstream/fixtures/eligibility/composition.yaml`)
and it checks only that some error exists; nothing upstream pins the default `depends_on`, a cycle, the order of
enactment, `on_failure` or the three outcomes of a `success_condition`. The vectors are `steps.json` and
`step-enactment.json`.

Two more rules of [`docs/spec-findings.md`](../spec-findings.md) are used here besides R3: R1 (the spec defines the
recovery; a validator is strict and a consumer applies the recovery) and the order of sources (fixtures, then spec
text, then reference code).

### GA-22. The default `depends_on`: the first step, an empty list, a repeated entry

- **Evidence.** `SPEC.md:2010-2012`: "Absent `depends_on` means the step depends on the step immediately preceding
  it in declaration order. Declaration order is total, so this default is always well-defined". For the first step
  no step precedes it, so by the spec's own words the default is not defined there. RFC-0027:176-177 has the
  sentence the spec dropped: "The first step, if it declares no `depends_on`, depends on nothing." The field table
  says it a second way, with no default at all: "Step ids that must complete successfully first"
  (`SPEC.md:1977`). Neither place says what `depends_on: []` means, though it is the only way to write a step,
  other than the first, that depends on nothing. Neither says what a repeated entry is.
- **Chosen.** The first step depends on nothing (the RFC). An absent field and a declared empty list are different
  values: absent is the step before, `[]` is no dependency (`OptList`). A repeated entry is dropped with
  `playbook_step_depends_on_duplicate` (warning): `depends_on` is a set of steps that must complete. An entry that
  is the empty string names an unknown step.
- **Rule.** R1 for the recovery of the first step; the absent-or-empty distinction follows the spec's own word
  "absent".
- **Proposed spec change.** In §4.3b *Execution order*: "The first step, if it declares no `depends_on`, depends
  on nothing. `depends_on: []` declares that a step depends on nothing. A step id MUST NOT appear twice in one
  `depends_on`." Add a fixture for each.
- **Vectors.** `steps.json` graphs `default-is-the-step-before`, `first-step-depends-on-nothing`,
  `explicit-empty-list-is-no-dependency`, `duplicate-entry-in-depends-on`, `empty-string-in-depends-on`.

### GA-23. The default joins the step before and nothing else

- **Evidence.** `SPEC.md:2011-2012` says the default is well-defined "including where explicit edges form a
  branching graph". It is, and it does something an author does not expect there. In `build`, `test-a` (after
  `build`), `test-b` (after `build`), `publish` (no `depends_on`), `publish` depends on `test-b` only. It runs
  without `test-a`, may run concurrently with it (`SPEC.md:2014-2015`), and is not stopped by a failure of
  `test-a` unless that step aborts the run. The text reads as if a fan-in came for free.
- **Chosen.** The text, literally: one edge to the step before. A warning, `playbook_step_default_skips_branch`,
  where a step with no `depends_on` follows a step that declares one and an earlier step that nothing depends on
  is not among the steps it waits for. The warning names that step. It is given once, where the default resumes.
- **Rule.** R1: the reading is the spec's; the warning is what a validator adds.
- **Proposed spec change.** Either make the mix an error ("once a step of a playbook declares `depends_on`, every
  later step MUST declare it"), which costs nothing in the linear case and removes the trap, or keep the default
  and add the SHOULD-warning above to the conformance list.
- **Vectors.** `default-takes-one-branch-only`, `default-after-an-explicit-join`,
  `explicit-empty-list-is-no-dependency`; `independent[]`: `test-a` and `publish`.

### GA-24. Declaration order against a dependency on a later step

- **Evidence.** `SPEC.md:2015-2016`: "an implementation that does not support concurrency MUST enact steps in
  declaration order." `SPEC.md:2038-2039`: "A step MUST NOT be enacted unless every step it transitively depends
  on completed successfully." Nothing forbids a `depends_on` that names a step declared later; the conformance
  list asks only for no cycle and no unknown step (`SPEC.md:2081`). With `a: depends_on [c]`, `b`, `c` the two
  MUSTs contradict each other: declaration order enacts `a` first, and `a` may not be enacted before `c`.
  The default makes it worse: in `a: depends_on [b]`, `b` (no `depends_on`), `b` depends on `a` by default, so
  the one edge the author wrote is a cycle.
- **Chosen.** `SPEC.md:2038` wins, because it is the safety rule. The order of enactment (`StepGraph.Order`) is:
  every step after all it depends on, and among the steps that can come next, the one declared first. Where no
  edge points forward this is declaration order, as `SPEC.md:2015` asks. A dependency on a later step is reported
  (`playbook_step_depends_on_later_step`, warning). The cycle through the default is a cycle
  (`playbook_steps_cycle`).
- **Rule.** Between two MUSTs that cannot both hold, the one that refuses more is kept (R3).
- **Proposed spec change.** Say "in an order in which every step follows the steps it depends on; where several
  steps qualify, in declaration order". Or forbid forward references ("`depends_on` MUST name steps declared
  earlier"): declaration order is then always a valid order and no cycle can be written.
- **Vectors.** `depends-on-a-later-step`, `forward-edge-moves-one-step`, `forward-edge-with-a-default-is-a-cycle`,
  `three-step-cycle-through-defaults`; run `enactment-order-with-a-forward-edge`.

### GA-25. A step id has no grammar

- **Evidence.** `SPEC.md:1974`: "`id` | REQUIRED | string | Unique within the playbook." The schema has
  `{"type": "string"}`. Unit ids, aliases and manifest ids each have a rule (`SPEC.md:1681-1682`, `:1709`,
  `:755`, three rules that differ); a step id has none, and it is written into an audit table
  (`prohibited_attempt_events.step_id`, §17). This is finding P5 again, for one more identifier.
- **Chosen.** Ids are compared as exact strings, so `Verify` is not `verify`. An empty id, an id over 256 bytes
  and a repeated id make the graph unusable (`playbook_step_id_empty`, `_too_long`, `_duplicate`): a reference
  would be ambiguous. Any other string is read, and one outside the form of a unit id (lowercase ASCII letters,
  digits, hyphens and dots, `SPEC.md:1681-1682`) is reported as `playbook_step_id_nonstandard` (warning).
- **Rule.** P5; R1 (strict validator, tolerant reader).
- **Proposed spec change.** Give `steps[].id` the rule of §4.2 and put the pattern in the schema.
- **Vectors.** `step-ids-are-case-sensitive`, `nonstandard-id-is-usable`, `duplicate-step-ids`, `empty-step-id`.

### GA-26. `on_failure: continue` and the default dependency

- **Evidence.** `SPEC.md:2037-2038`: `continue` "means the run continues past this step, not that steps depending
  on it may proceed." `SPEC.md:2010`: a step with no `depends_on` depends on the step before. Together: in a
  playbook written without `depends_on`, `continue` on any step but the last stops every later step, exactly as
  `abort` does, and without the abort. RFC-0027:307-309 names the one use that is left: "a best-effort
  notification step that nothing depends on". An author gets that only by writing `depends_on` on the next step.
  The answer to "does `continue` let dependents run" is in the text and is no; that the default makes the next
  step a dependent is not.
- **Chosen.** The text. A failed step with `continue` blocks every step that requires it, also through other
  steps, and leaves independent steps enactable. A step with `continue` that has dependents is reported
  (`playbook_step_continue_has_dependents`, warning, naming the first dependent).
- **Rule.** The spec's own MUST NOT (`SPEC.md:2038`).
- **Proposed spec change.** Add the RFC's sentence about the legitimate use to §4.3b, and a SHOULD-warning for
  `continue` on a step that another step depends on, by default or by name.
- **Vectors.** `continue-blocks-the-default-successor`, `best-effort`, `continue-chain`; runs
  `continue-lets-the-other-branch-run`, `continue-blocks-through-a-chain`; enactments
  `dependent-of-a-continued-failure`, `continue-lets-an-independent-step-run`.

### GA-27. A step with both `uses` and `action`

- **Evidence.** `SPEC.md:1984`: "Either `uses` or `action` MUST be present." The schema is `anyOf`, so both may be
  present. The rules then split on a word the spec does not define for this case: an "inline (`action`) step"
  is scope-unbounded (`SPEC.md:2057-2059`), is counted (`SPEC.md:2086`) and is an error on an eligible playbook
  (`SPEC.md:2204-2205`), while a step with `uses` is bounded by its unit.
- **Chosen.** The unit governs. A step is inline only when it declares `action` and no `uses`
  (`StepDecl.Inline`). With both, the step is checked against the unit's eligibility and `action_scope`, the
  `action` text is a description, and the step is reported (`playbook_step_uses_and_action`, warning).
- **Rule.** R3: of the two readings, the unit's allowlist bounds the step and "inline" leaves it unbounded.
- **Proposed spec change.** "Exactly one of `uses` and `action` MUST be present" and `oneOf` in the schema; or
  state that `uses` governs.
- **Vectors.** `uses-and-action`.

### GA-28. `not_evaluated`: the state of the step, and of the run

- **Evidence.** `SPEC.md:2028-2033` gives three outcomes, forbids reading `not_evaluated` as `confirmed`, and says
  it "does not satisfy a dependency". `SPEC.md:2020-2021` makes a step failed only when the condition "was
  evaluated and not confirmed". So a step that terminated normally with `not_evaluated` has neither failed nor
  completed: `on_failure` does not apply, nothing aborts, and its dependents can never run. The spec names no
  state for the step or for the run. RFC-0027:243-244 did: "the run suspends as if the predecessor had
  escalated". The sentence was not promoted, and RFC-0027:331 ("The run does not proceed past a suspended step,
  nor past any step depending on it") was not either. Three smaller gaps: the outcome MUST be recorded "per
  step", also for a step with no `success_condition`, where only `not_evaluated` is honest and
  `SPEC.md:2031` ("confirmed or absent") decides by the declaration; a record that says `not_confirmed` for a step
  that declares no condition contradicts the manifest; and a missing record has no reading.
- **Chosen.** The step is `unverified` (`playbook_step_success_condition_not_evaluated`): not failed, not
  completed, satisfies nothing, and is not enacted again. The run is `waiting`: an evaluation is outstanding, as
  a grant is for a suspended step. Without concurrency the run does not go past the step (the RFC's reading).
  With concurrency only the steps that require it are held (`SPEC.md:2031-2033` says no more than that, and
  `SPEC.md:2014-2015` lets independent steps run). A step with no declared condition completes on normal
  termination whatever outcome is recorded, except `not_confirmed`, which is a failure: a recorded refusal is not
  ignored. A missing outcome on a step that declares a condition is `not_evaluated`.
- **Rule.** R3 for the missing record and for the contradicting record.
- **Proposed spec change.** Restore the RFC's two sentences, or name the state ("unverified") and say what moves
  a step out of it: a later evaluation, and by whom. Say what is recorded for a step with no `success_condition`.
- **Vectors.** Runs `not-evaluated-satisfies-nothing`, `outcome-not-recorded-is-not-evaluated`,
  `dependent-enacted-on-an-unevaluated-step`, `unverified-step-holds-a-sequential-run`,
  `unverified-step-does-not-hold-the-other-branch`, `no-condition-normal-termination-completes`,
  `no-condition-recorded-as-not-evaluated-completes`, `no-condition-recorded-as-not-confirmed-fails`.

### GA-29. What a grant does after a failure, and what a refused approval is

- **Evidence.** `SPEC.md:2048-2050`: "`on_failure: escalate` fires after enactment, on failure. Both raise a grant
  request per §3.14; a granted request enacts the step, a denied or expired one is treated as `abort`." Four
  things are open. (1) "Enacts the step" was written for a trigger that fires before enactment
  (RFC-0027:327: "the step is enacted at the granted level; the run proceeds normally"). For a step that already
  ran and failed it can mean "enact it again" or "accept it and go on"; the second would let a grant turn
  `not_confirmed` into a satisfied dependency, against `SPEC.md:2038-2039`. (2) A grant request carries a
  `trigger` from a vocabulary of three (`SPEC.md:1572-1578`); none of them is "the step failed". (3) Nothing bounds
  how often a step may fail and be granted again, and nothing says whether the approval given before the first
  enactment covers the second. (4) A denied approval before enactment "is treated as `abort`", but the step was
  never enacted: it is none of the three failures that an implementation "MUST record" (`SPEC.md:2020-2021`).
- **Chosen.** A granted request after a failure lets the step be enacted again
  (`playbook_step_reenactment_granted`); the failed enactment stays a failure and satisfies nothing until an
  enactment completes. Until a request is recorded the step is suspended with `playbook_step_grant_required`,
  then `playbook_step_grant_pending`. A denied or expired request, before enactment or after a failure, aborts
  the run, and the step carries `playbook_step_grant_refused`: a step that was never enacted is `blocked`, one
  that failed is `failed`. The package reads what the runtime recorded: `StepRecord.Approval` is the request in
  force for the next enactment, so a runtime that issued a single-use approval clears it after the first one, and
  it clears `FailureGrant` when it enacts the step again. Each failure needs a new grant, so a person bounds the
  retries.
- **Rule.** R3: a grant is permission to try again, never a substitute for `confirmed`.
- **Proposed spec change.** Say "a granted request lets the step be enacted again"; add a trigger for a failed
  step to §3.14 (or say which of the three is used); say whether an approval covers one enactment; give the
  refused approval a recorded outcome of its own.
- **Vectors.** Runs `failure-with-escalate-suspends`, `failure-grant-pending`,
  `failure-grant-granted-enacts-again`, `failure-grant-denied-aborts`, `approval-denied-aborts`,
  `approval-expired-aborts`, `granted-retry-does-not-satisfy-a-dependent`, `suspended-failure-holds-its-dependents`,
  `enacted-while-approval-pending`; the same cases in `step-enactment.json`.

### GA-30. No vocabulary for the state of a step or of a run, and no place to record it

- **Evidence.** The spec requires records: which failure (`SPEC.md:2021`), one of three outcomes
  (`SPEC.md:2028`), in-flight steps "as either cancelled or superseded" (`SPEC.md:2043-2044`). It names values
  only for the outcome. §17 has no table for any of it (RFC-0027 Open Question 3, "Where does per-step evidence
  live?", is still open). There is no word for a step that was never enacted because a step it depends on failed
  with `continue` (a "skipped" step, in common usage), and no word for the run that ends that way: every step
  that could run has run, one failed, some never ran. RFC-0027:306-307 calls a "partially-failed run reports
  success" the failure to prevent, so it is not a success; the spec does not call it anything.
- **Chosen.** The package defines the distinctions its rules need and no more. Phases a runtime records:
  `not_begun`, `running`, `terminated_normally`, `terminated_abnormally`, `timed_out`, `cancelled`, `superseded`.
  Derived step states: `completed`, `ready`, `pending`, `running`, `suspended`, `unverified`, `failed`, `blocked`,
  `cancelled`, `superseded`. Run states: `active`, `waiting`, `completed`, `incomplete`, `aborted`, `refused`.
  A step that was never enacted and can no longer be is `blocked` and satisfies nothing: "completed successfully"
  (`SPEC.md:2038`) is the only state that does, so a skipped step does not satisfy a dependency, and what depends
  on it is blocked in turn (`playbook_step_dependency_blocked`). A run with a continued failure ends
  `incomplete`, never `completed`. When several steps abort a run, the first in the order of enactment is named:
  the records carry no times. A record that shows a step enacted against the rules (before its dependencies,
  while its request was unresolved, or cancelled with no abort) refuses the run with a code.
- **Rule.** R3 for the blocked step; the names are this package's and are offered as a proposal.
- **Proposed spec change.** A `step_events` table in §17 with the failure kind, the outcome and the terminal state
  of each step, and a short vocabulary for the state of a run, with "incomplete" distinct from "completed".
- **Vectors.** Runs `run-with-a-continued-failure-ends-incomplete`, `continue-chain-ends-incomplete`,
  `continue-blocks-through-a-chain`, `abort-halts-the-other-branch`, `in-flight-step-superseded-by-the-abort`,
  `in-flight-step-cancelled-by-the-abort`, `cancelled-step-in-a-run-that-did-not-abort`,
  `step-enacted-before-its-dependency`, `unknown-phase`.

### GA-31. A step field with a value outside its vocabulary, and the form of `timeout`

- **Evidence.** `on_failure` is "`abort` | `continue` | `escalate`" (`SPEC.md:1981`), `escalation` is "§3.14
  trigger(s)" (`SPEC.md:1979`), `timeout` is an "ISO 8601 duration" (`SPEC.md:1982`). None says what a consumer
  does with another value; §4.3b's conformance list has no line for them. For `on_failure` the three readings of
  an unknown value differ by a whole run. ISO 8601 has several duration forms (designators, weeks, the
  alternative `P0003-06-04T12:30:05`, a decimal fraction with `.` or `,`); the spec picks none.
- **Chosen.** Each is reported as an error and read as its most restrictive value. An unknown `on_failure` is
  `abort` (`playbook_step_on_failure_unknown`). An unknown trigger is a trigger that always fires
  (`playbook_step_escalation_unknown`). A `timeout` that is not a duration bounds nothing that can be measured,
  so the step is not enactable (`playbook_step_timeout_invalid`). Values are exact strings: `Abort` is unknown.
  The accepted duration is the designator form, `P[nY][nM][nD][T[nH][nM][nS]]` or `PnW`, upper case, at least one
  component, a fraction with `.` or `,` on the last component only, no sign, at most 64 bytes. `PT0S` is valid.
- **Rule.** R3.
- **Proposed spec change.** One sentence in §4.3b: "An unrecognised `on_failure` is `abort`; an unrecognised
  `escalation` trigger suspends the step; a `timeout` that is not a duration makes the step unenactable; a
  validator MUST error on each." Name the duration profile (RFC 3339 Appendix A `duration` would do).
- **Vectors.** `on-failure-default-and-unknown`, `unknown-escalation-trigger`, `invalid-timeout`; tables
  `on_failure` (7) and `timeouts` (23); playbook `timeout-not-a-duration`; enactment
  `unknown-trigger-always-fires`.

### GA-32. `confidence_below_threshold` as a step's trigger

- **Evidence.** `SPEC.md:2046`: "An `escalation` trigger is evaluated **before** the step is enacted".
  `SPEC.md:1574-1578`: `confidence_below_threshold` "is evaluated **after** synthesis, from the agent's own
  reported confidence in its output". A step may declare it (`SPEC.md:1979`). The threshold is a field of a task
  type (`SPEC.md:1579`), and "absence means no confidence-based escalation applies" (`SPEC.md:1581-1582`); a step
  has no threshold field and no task type (RFC-0027 Open Question 5: "no field carries the threshold value, so
  each implementation would supply its own").
- **Chosen.** The caller passes the reported confidence and the threshold when it has them. The trigger does not
  fire only when both are given and the confidence is not below the threshold. With either missing it fires: the
  author wrote a gate and nothing can test it. This differs on purpose from `ConfidenceEscalates`, where an absent
  threshold on a task type means no escalation: there nobody asked for one.
- **Rule.** R3.
- **Proposed spec change.** Resolve Open Question 5: a `confidence_threshold` on the step, or a `task_type_ref`
  on the step from which it is taken. Say that for this trigger "before the step is enacted" means "before the
  step's output is acted on".
- **Vectors.** Enactments `confidence-not-reported`, `confidence-above-the-threshold`,
  `confidence-at-the-threshold`, `confidence-below-the-threshold`, `confidence-with-no-threshold-declared`.

### GA-33. `insufficient_authority_level` as a step's trigger, and several triggers at once

- **Evidence.** The trigger means that "§3.13 `grant_ceiling` computed a ceiling lower than the task needs"
  (`SPEC.md:1572-1573`). It is a computed condition; a step can list it (`SPEC.md:1979`), and nothing says what
  listing it adds. The manifest has no field for the level a step needs: its `authority_level` is "a cap, not a
  description of what the step does" (`SPEC.md:2005-2006`). "Multiple triggers are disjunctive: any one firing
  suspends the step" (`SPEC.md:2047-2048`), and a grant request has one `trigger` field (`SPEC.md:1551`), so
  whether two fired triggers need one request or two is open. "Before the step is enacted" (`SPEC.md:2046`) does
  not say how long before: a request could be raised for every gated step when the run starts, or for each step
  when the steps it depends on have completed.
- **Chosen.** The caller passes the level the work needs (`StepQuery.Required`) when it knows it. With it, the
  level check decides for every step, listed trigger or not: within the ceiling, or a suspension that names the
  `grant_ceiling` sources to raise, or a refusal when the binding source is one no grant can name (the step's own
  cap, the agent). A listed trigger with no required level fires, since it cannot be evaluated. One granted
  approval answers every listed trigger of the step: the step is suspended once. It does not answer a level
  shortfall that was computed, because that needs a grant naming the binding sources (`SPEC.md:1589-1591`).
  A step's listed triggers are evaluated when the run lets the step begin, not while it waits for another step:
  an approval given before the steps it depends on ran would approve work nobody has seen. So a waiting step
  gets the verdict `wait`, never `suspend`; a level shortfall that is already known is listed as a reason all the
  same.
- **Rule.** R3 for the trigger that cannot be evaluated; `SPEC.md:1589-1591` for the level; `SPEC.md:2038-2039`
  for the time of the request.
- **Proposed spec change.** Say what a listed `insufficient_authority_level` means (suggested: nothing; the
  trigger is always evaluated), whether a step with several fired triggers raises one request or one each, and
  that a trigger is evaluated when the steps the step depends on have completed.
- **Vectors.** `level-trigger-without-a-required-level`, `level-trigger-with-the-level-within`,
  `level-trigger-with-the-level-above`, `approval-does-not-raise-the-level`, `one-approval-answers-every-trigger`,
  `step-level-is-a-cap-no-grant-raises`, `approval-is-not-asked-before-the-step's-turn`,
  `level-shortfall-on-a-waiting-step`.

### GA-34. The sources of a step's authority

- **Evidence.** `SPEC.md:1991-1993` lists five: the step's level, the playbook's, "the `grant_ceiling` in force
  for the task type", a tenant ceiling, the enacting agent's authority. (1) The used unit's own `authority_level`
  is not in the list, though `SPEC.md:1834-1842` says a skill's level "names the skill's *own capability
  ceiling*" and "the effective level can never exceed it". (2) "The task type" of a step is not defined in the
  spec. RFC-0027:260-263 defined it: "the one declared by the step's `uses` unit; if the unit declares none, the
  playbook's"; units have no field that declares a task type, and the sentence was not promoted. (3)
  `SPEC.md:1998-2000` rests the safety of dropping omitted sources on "the enacting agent's own granted authority
  is never absent". That is a fact about a runtime; no manifest field states it for a given enactment.
- **Chosen.** The used unit's level is a source (it can only lower the result; this is GA-12 for a step). The
  playbook's level and the step's are sources. The task type, the agent and a tenant ceiling are the caller's to
  add (`StepQuery.Subjects`, `.Levels`), since the manifest does not bind them to a step. A step whose own
  sources cannot be read (a level that is not on the scale, a unit that is not declared) has no authority
  whoever enacts it, and that blocks the playbook. When nothing declares a level the result is `unconstrained`,
  visible in `Enactment.Authority`, and the step is not refused for it: levels are optional in a manifest.
- **Rule.** R3 for the unit's level; GA-3 and GA-21 for the unconstrained case.
- **Proposed spec change.** Add the used unit's `authority_level` to the list. Define the task type of a step
  with a field (a `task_type_ref` on the step or the playbook) or drop source 3 from the list. Say that an
  enactor MUST supply the agent's authority and MUST NOT enact a step whose minimum has no source.
- **Vectors.** Enactments `first-step`, `dependency-not-complete`, `agent-authority-bounds-the-step`,
  `grant-raises-the-binding-source`; playbook `step-level-off-the-scale`.

### GA-35. A "mutating" `action_scope`

- **Evidence.** `SPEC.md:2089-2090`: "SHOULD warn when a step omits `authority_level` while its `uses` unit
  declares a mutating `action_scope`" (RFC-0027:595-596: "capable of mutation"). An `action_scope` lists tools,
  paths and capabilities; nothing in it says whether a tool reads or writes.
- **Chosen.** A scope that allows anything at all: at least one entry in `tools`, `paths` or `capabilities`
  (`playbook_step_authority_level_omitted`, warning). A unit with an empty scope allows nothing and is not
  reported.
- **Rule.** R3: when "mutating" cannot be told, every scope that can act is treated as one that can mutate.
- **Proposed spec change.** Drop "mutating", or define it (for example by a `capabilities` entry).
- **Vectors.** Playbook `step-omits-its-level`.

### GA-36. "Contained in" for a pattern

- **Evidence.** `SPEC.md:2144-2145`: "SHOULD warn when every token a step's used unit allows on a dimension is
  contained in the step's effective deny". For tools and capabilities a token is a string. For paths an entry is
  a pattern, and the spec defines matching a path against a pattern (GA-7), not containment of one pattern in
  another.
- **Chosen.** Exact for tools and capabilities. For paths, sound and incomplete: an allow entry is contained when
  a deny entry is the same string, or ends in `**` with no wildcard before it and that text starts the allow
  entry (`secrets/prod/**` under `secrets/**`). The warning is never wrong; it can be missing. A step that is
  self-nullified stays enactable: it can be enacted and touch nothing on that dimension.
- **Rule.** A lint may miss; it may not mislead.
- **Proposed spec change.** Define containment for the pattern language, or limit the lint to identical entries
  and a `**` suffix.
- **Vectors.** Playbook `self-nullified-dimension`.

### GA-37. Every playbook example declares step levels and no scale

- **Evidence.** RFC-0027:18-43 (the RFC's example) and `conformance/upstream/fixtures/eligibility/composition.yaml`
  (the only upstream fixture with `steps`) give steps `authority_level: observe` and `commit`. Neither manifest
  declares `authority_level_scale`. `SPEC.md:1399` says the scale is "declared once, manifest-wide". Under GA-1 a
  level has no rank without a declared scale, so in both examples every step has no authority.
- **Chosen.** GA-1 stands: the steps are refused with `authority_scale_undeclared`, and the playbook is not
  enactable. The fixture is expected invalid for another reason, so it does not decide the question; the vector
  file has it both as written and with the scale added.
- **Rule.** R3. This is new evidence for GA-1: the spec's authors write manifests as if the scale were fixed.
- **Proposed spec change.** Decide GA-1. If the scale is fixed, drop the field and both examples are right. If it
  is declared, add it to the fixture and to the RFC's example.
- **Vectors.** Playbooks `upstream-cut-release`, `upstream-cut-release-as-written`; enactment
  `levels-without-a-scale`.

### GA-38. `steps` on a unit that is not a playbook

- **Evidence.** `SPEC.md:1960-1963`: `steps` is "the composition a `kind: playbook` declares", and a playbook MUST
  declare it. Nothing says what `steps` on a skill or a knowledge unit means, and the schema allows it on every
  unit. A parser from before 0.29 reads `kind: playbook` as `knowledge` (RFC-0027:574-575), so such a unit with
  steps exists in practice.
- **Chosen.** Reported (`playbook_steps_on_other_kind`, warning) and never enacted as steps: every step is
  blocked with the same code. The unit keeps its own kind and rules.
- **Rule.** R3.
- **Proposed spec change.** "A validator SHOULD warn when a unit whose `kind` is not `playbook` declares `steps`;
  such steps are never enacted."
- **Vectors.** Playbook `steps-on-a-skill`.

### GA-39. A playbook that cannot be enacted as written is refused whole: only a fixture says so

- **Evidence.** The spec gives a validator errors for a step that can never be enacted (`SPEC.md:2079`, `:2082`,
  `:2083`, `:2199-2207`) and gives an enactor a MUST NOT per step (`SPEC.md:2175-2176`). It does not say what an
  enactor does with the *other* steps of such a playbook. Read step by step, `verify` of the upstream fixture is
  eligible and may run, and the defect in `publish` is met when the run arrives there. The fixture's note says
  the opposite: the playbook "cannot be enacted as written, and that is an error rather than something
  discovered at step 2". `SPEC.md:2208-2210` asks an implementation to apply the rules "even when enacting
  directly from a manifest", so an enactor cannot rely on a validator having run.
- **Chosen.** The fixture. `Plan.Enactable` is false when any step is statically blocked, and then every step of
  the playbook is refused with `playbook_not_enactable`, naming the blocked step, before the first one is begun.
  Statically blocked means: neither `uses` nor `action`; a `timeout` that is not a duration; not enactable under
  §4.3c (the playbook or the used unit is not eligible, an inline step, a target that does not resolve, is a
  playbook, is of a kind that is never eligible, or comes from a composed manifest); or no authority from the
  step's own sources.
- **Rule.** Order of sources: a fixture outranks the silence of the text. R3 agrees: half a release is worse
  than none.
- **Proposed spec change.** In §4.3b or §4.3c: "An implementation MUST NOT begin a playbook any of whose steps
  can never be enacted."
- **Vectors.** Playbooks `upstream-cut-release`, `inline-step-on-an-eligible-playbook`,
  `inline-step-on-an-ineligible-playbook`, `uses-does-not-resolve`, `neither-uses-nor-action`; enactments
  `not-discovered-at-step-2`, `the-step-that-names-an-ungranted-skill`, `no-step-of-an-ineligible-playbook`.

### GA-40. The declared scope of a playbook: the check the RFC had

- **Evidence.** `SPEC.md:2055-2056`: the declared `action_scope` "is expected to be the union of its steps'
  scopes". RFC-0027:393-394 and :597-598 asked a validator to flag a declared scope that exceeds a computable
  union, "because that is the shape of an over-broad request". The spec kept the expectation and has no rule
  that checks it; only the unverifiable case is covered (`SPEC.md:2061-2063`, `:2087`). `SPEC.md:2087` says
  "MUST report", not "MUST error": the manifest is valid.
- **Chosen.** Both. Where the union is not computable the declared scope is reported as
  `playbook_action_scope_unverified` (a warning, since the spec says "report"). Where it is, each declared entry
  that no step's unit allows is reported as `playbook_action_scope_exceeds_union` (warning), with the containment
  of GA-36 for paths, so an entry can be reported though a wider pattern covers it in fact. A playbook `deny`
  never makes the scope verified (`SPEC.md:2142`). The declaration grants nothing either way.
- **Rule.** An RFC sentence lost in promotion is restored when it only adds a warning (as in GA-19).
- **Proposed spec change.** Restore the SHOULD-warning in §4.3b's conformance list.
- **Vectors.** Playbooks `declared-scope-is-within-the-union`, `declared-scope-exceeds-the-union`,
  `inline-step-on-an-eligible-playbook`.

### GA-41. Nesting: the depth allowed is none

- **Evidence.** `SPEC.md:2083-2085`: a `uses` that names a playbook is an error, "nesting is not yet specified".
  RFC-0027 Open Question 1 (:506-513): "A depth limit and a cross-playbook cycle check would be required". The
  spec has neither, because it forbids the first level. It does not single out a playbook that uses itself.
  RFC-0027:589-590 resolved `uses` "within the manifest or its composed manifests"; `SPEC.md:2082` says "a
  declared unit" and RFC-0028 treats a composed target as unverified (GA-19).
- **Chosen.** Every `uses` of a playbook keeps the one code `playbook_step_target_playbook`, and the step is
  never enactable: the depth limit is zero. `NestingCycles` additionally reports the cycles among playbooks that
  use each other (`playbook_nesting_cycle`), a playbook that uses itself being a cycle of one, so that an author
  sees the worse defect. It is bounded (4096 playbooks) and does not recurse.
- **Rule.** The spec's MUST; the cycle report is diagnostic only.
- **Proposed spec change.** None until Open Question 1 is settled. When it is: a depth limit, a cycle check over
  the combined graph, and a statement that authority is the minimum along the whole chain.
- **Vectors.** `steps.json` `nesting` (5); playbook `uses-names-a-playbook`.

### GA-42. `prohibited_attempt_events.unit_id` for an inline step

- **Evidence.** A playbook `deny` applies to "inline (`action`) steps" (`SPEC.md:2139-2141`). The audit row for a
  refused attempt has `unit_id`, "the `kind: skill` whose enactment was refused", and marks only `playbook_id`
  and `step_id` as nullable (§17, `SPEC.md:4895-4897`). An inline step uses no skill.
- **Chosen.** The package records nothing. A refused attempt comes back with the step, the binding source and
  the matched entry (`Reason`, `Decision`), which is everything the row needs except a unit id that does not
  exist.
- **Proposed spec change.** "`unit_id` is NULL for an inline step."
- **Vectors.** None, and none is possible. The finding is about a field a runtime records, not about a decision:
  a vector pins what a function returns for an input, and no function of this package returns a `unit_id`. The
  decision beside it, that a playbook `deny` refuses an attempt of an inline step, is pinned by the vector
  `inline-step-playbook-deny` in `action-scope.json` and by `TestEnactmentPlaybookDenyReachesAnInlineStep`.

### GA-43. A run without concurrency: what it may do while a step waits

- **Evidence.** `SPEC.md:2015-2016` is the whole rule: "an implementation that does not support concurrency MUST
  enact steps in declaration order." It does not say what such an implementation does while the step it has
  reached cannot go on: suspended for a grant (`SPEC.md:2046-2048`), failed with `on_failure: escalate`
  (`SPEC.md:2048-2049`), or terminated with its `success_condition` `not_evaluated` (`SPEC.md:2031-2033`). Two
  readings fit the words. It waits there. Or it goes on to the next step in declaration order that does not
  depend on the waiting one, since each step is still begun after the one declared before it has begun.
  RFC-0027:331 chose: "The run does not proceed past a suspended step, nor past any step depending on it"; the
  sentence was not promoted (as in GA-28). The text is also silent on a grant request raised early: a step
  later in the order whose request is already pending.
- **Chosen.** A run without concurrency acts on one step or waits on one step, the first in the order of
  enactment (GA-24) that is not settled; settled means completed, failed with `continue`, or never enactable.
  `RunState.Enactable` and `WaitingOn` then hold one step between them. Every later step is `pending` behind it
  with `playbook_step_not_next`, also a step whose own grant request is pending: its request is not acted on
  until the run reaches it, and the steps that depend on it are told it has not completed, not that it is
  suspended. Records in which a later step has begun are not those of a run without concurrency and are refused
  (`playbook_run_not_sequential`). For a step that began before the one declared before it, or beside it, the
  refusal is the spec's MUST. For a step that began after an unverified or suspended one it rests on this
  resolution; the vector says so. With concurrency the same records are read, not refused.
- **Rule.** `SPEC.md:2015-2016`; R3 for the two cases the text leaves open.
- **Proposed spec change.** "An implementation that does not support concurrency MUST NOT begin a step, and
  SHOULD NOT raise a grant request for it, until every step declared before it has completed successfully,
  failed with `on_failure: continue`, or can no longer be enacted." Restore RFC-0027:331 for both kinds of
  implementation, or say that it holds for this kind only.
- **Vectors.** Runs `sequential-run-holds-a-later-approval`, `concurrent-run-waits-on-a-later-approval`,
  `sequential-run-passes-a-continued-failure`, `sequential-run-enacted-out-of-order`,
  `sequential-run-with-two-steps-in-flight`, `sequential-run-went-past-an-unverified-step`,
  `concurrent-run-past-an-unverified-step`; before them `one-step-at-a-time-without-concurrency`,
  `sequential-run-does-not-pass-a-running-step`, `unverified-step-holds-a-sequential-run`.

## 10. From the independent review

Entries that the review in [`governance-review.md`](governance-review.md) led to. Each names the review's own id.
R8, R9 and R10 were defects of the package alone and have no entry here.

### GA-44. A `grant_ceiling` that binds nothing, beside another level (R1)

- **Evidence.** GA-3 makes such a block an error. The package applied that only while nothing else resolved: with
  a step level of `explain` beside an empty block it answered `explain`, and without the step level `none`. One
  added input raised the result, which `SPEC.md:1469-1470` says cannot happen.
- **Chosen.** The error does not depend on the request: none, with `grant_ceiling_no_binding_source`, whatever
  else resolves. `Check` reports it. The same holds for a block on an entity. Every added subject and inline level
  now lowers a result or leaves it (`TestEvaluateASourceNeverRaises`). One edit can still raise it, and it is an
  edit of the manifest: the first binding source of a block that had none repairs the error.
- **Vectors.** `authority-level.json`: `empty-block-beside-an-inline-level`,
  `non-binding-block-beside-a-subject-level`, `entity-block-that-binds-nothing`.

### GA-45. What the depth of a reference chain counts (R5)

- **Evidence.** The limit of 8 is dkcp's (GA-4). The package counted the subject of a request as the first
  reference, so a chain that was accepted below a root source was refused below a subject.
- **Chosen.** The limit counts references between declarations. Naming a subject is not one.
- **Vectors.** `subject-with-eight-references-below-it`, `subject-with-nine-references-below-it`.

### GA-46. An error that the request does not reach (R3)

- **Evidence.** `SPEC.md:3695-3704` rejects a manifest with a reference cycle, a missing mandatory source or a
  repeated task type or agent id. A rejected manifest has no effective level for any request. The other errors of
  §3.13 (GA-2, GA-13) have no such sentence, and nothing says what a request gets that does not touch the error.
- **Chosen.** Every error in the authority declarations refuses every request, with that error's code. `Check`
  makes the value that `Evaluate` takes, so declarations that were not checked cannot be evaluated: the zero value
  gives none with `authority_declarations_not_checked`.
- **What it costs.** One misspelt `authority_level` on a unit that no block cites takes the authority of the whole
  manifest away. `SPEC.md:3693` only warns about that value, so this is stricter than the spec. The other choice,
  to refuse only the requests that reach it, makes the answer depend on which entities the caller remembered to
  name, and a ceiling the caller did not know about is the one that goes unseen.
- **Proposed spec change.** "A manifest that has an error in its authority declarations grants no authority", with
  an unknown `authority_level` listed as an error at `SPEC.md:3695-3704` and not as a warning at `:3693`.
- **Vectors.** `unknown-level-the-request-does-not-reach`, `cycle-the-request-does-not-reach`.

### GA-47. A deny match against a list in error (R4)

- **Evidence.** GA-5 refuses every path attempt against a list with a malformed entry. The code of that refusal
  took the place of `action_scope_deny_match`, so a prohibited attempt was reported as a repairable form error,
  without a `binding_source` for `prohibited_attempt_events`. `SPEC.md:2128` and `:2146` make the refusal final.
- **Chosen.** The deny entries that can be read are matched first. A match is the reason; the error of a list is
  reported beside it (`Decision.Fault`, `Decision.FaultPattern`). With no match the error is the reason, as before.
  The attempt is refused either way.
- **Vectors.** `action-scope.json`: `deny-match-beside-a-malformed-allow-entry`,
  `deny-match-after-a-malformed-deny-entry`.

### GA-48. A repeated id that nothing names (review, suspected)

- **Evidence.** `SPEC.md:3704` rejects a manifest that repeats an id in `task_types[]` or `agents[]`. For a unit
  `SPEC.md:3678` lists it as a warning: "parsers SHOULD use the first occurrence". `SPEC.md:1431` says the two rules
  match. The package reported the id only when a source cited it.
- **Chosen.** Reported whether or not anything names it: an error for a task type and an agent, a warning for a
  unit. A source or a request that names a repeated id is refused for all three kinds. For a unit this differs from
  "use the first occurrence": the first may say `commit` and the second `observe`, and a ceiling is not guessed.
- **Proposed spec change.** Say at `SPEC.md:3678` that the first occurrence serves reading only, and that a
  reference in a `grant_ceiling` to a repeated unit id is an error.
- **Vectors.** `repeated-id-that-no-source-names`, `repeated-unit-id-that-no-source-names`,
  `source-that-names-a-repeated-unit-id`.

### GA-49. A reference that is declared and empty (review, suspected)

- **Evidence.** RFC-0025:232 allows one of the four fields. `{authority_level: commit, unit_ref: ""}` has two, one
  of them empty. The package could not tell an empty reference from an absent one and read a plain `commit`.
- **Chosen.** A field that is written is declared (R3; the same reading as an empty `authority_level`, GA-2). Beside a
  level it is a second field (`grant_ceiling_source_ambiguous`), alone it names nothing
  (`grant_ceiling_reference_unknown`).
- **Vectors.** `empty-reference-beside-a-level`, `empty-reference-alone`.

### GA-50. The scope of a step with both `uses` and `action` (R7). Open

- **Evidence.** `SPEC.md:1984` requires `uses` or `action` and does not forbid both (GA-27). An inline step is
  scope-unbounded (`SPEC.md:2057-2059`); the effective deny of a step is the union with the used unit's
  (`SPEC.md:2105-2110`). `CheckPlaybook` lets the unit govern. `DecideStep`, asked directly about an inline step
  with a skill, read the step as inline and dropped the skill's deny list.
- **Chosen.** A scope that is given applies, its deny list and its allowlist. A step is unbounded only when it has
  no scope at all.
- **Proposed spec change.** As GA-27: "Exactly one of `uses` and `action` MUST be present."
- **Vectors.** `inline-step-with-a-unit-scope-deny`, `inline-step-with-a-unit-scope-not-listed`.

### GA-51. A tool or capability token has no form (review, suspected). Open

- **Evidence.** Tools and capabilities are compared as exact strings (GA-6), and nothing says which strings are
  tokens. A playbook with `deny.tools: [shell]` does not refuse `Shell`, `shell ` with a trailing space, or `shell`
  followed by a NUL byte on an inline step, where no allowlist stands behind the deny. A path has one accepted form
  (GA-5); a tool does not.
- **Chosen.** No change of behaviour. The three vectors pin the literal reading, so that a change is visible.
- **Proposed rule.** Three parts:
  1. *A grammar.* A token is 1 to 128 characters: a letter or a digit of ASCII, then letters, digits and
     `. _ - : / @ +`. No space, no control character, nothing outside ASCII.
  2. *Outside it, refused and never compared.* An attempted token outside the grammar is refused
     (`action_scope_token_invalid`). An entry outside it is a validator error, and refuses every attempt on its
     dimension, as a malformed `paths` entry does.
  3. *Case.* A deny entry matches without regard to ASCII case. An allow entry matches exactly. A grammar of small
     letters only would be simpler and does not work: the upstream manifests use both `Bash` and `bash`.
- **What it would break.** Of the 594 manifests read here (the vendored suite and corpus, the proposed fixtures and
  the upstream repository), none: all 20 distinct tokens are in the grammar. Outside them: a tool whose name has a
  space or a character outside ASCII needs another name in the manifest; an entry with `*`, which matches nothing
  today (GA-6), becomes an error; a manifest that denies `shell` and allows `Shell` as two tools loses the second.
  Vectors that flip: the three below, `tool-names-are-exact-not-patterns` and `tool-deny-is-exact-too` (the reason
  changes, the verdict stays denied or becomes denied).
- **Vectors.** `tool-deny-and-another-case`, `tool-deny-and-a-trailing-space`, `tool-deny-and-a-nul-byte`.

### GA-52. `secrets/**` does not match the path `secrets` (review, suspected). Open

- **Evidence.** The entry has a literal `/` (`SPEC.md:1871-1873`), so a deny of `secrets/**` does not refuse an
  attempt on the directory itself, such as deleting it, renaming it or replacing it with a link. The example of the
  spec, `schema/secrets/**` (`SPEC.md:1861`), has the same gap.
- **Chosen.** No change of behaviour: GA-7's literal reading. An author who means both writes `secrets` and
  `secrets/**`.
- **Proposed spec change.** "In a deny entry, `X/**` also matches `X`." In an allow entry it should not, since that
  would allow more than was written.
- **Vectors.** `deny-of-a-directory-content-and-the-directory`.

### GA-53. A grant that raises nothing (R11)

- **Evidence.** GA-17 ignores an unknown source or level in a grant with a warning. With no root `grant_ceiling` the
  package returned before it read the grants, and gave no warning.
- **Chosen.** The same warnings with and without a root block (`grant_unknown_source`, `grant_unknown_level`), and
  `grant_without_source` for a grant that names no source.
- **Vectors.** `escalation.json`: `grant-without-a-root-ceiling`, `grant-that-names-no-source`.

### GA-54. Limits on the authority declarations (R2)

- **Evidence.** A mandatory source must appear in every block (`SPEC.md:1478-1479`), so a check costs the number of
  blocks times the number of mandatory ids, and so does a report that lists each one. The spec gives no limit.
- **Chosen.** At most 100,000 entities together (`authority_entities_limit_exceeded`) and 256 distinct mandatory
  ids (`grant_ceiling_too_many_sources`); over a limit the declarations are refused before anything is resolved. A
  block reports the first mandatory source it lacks, and `MissingMandatory` lists them all. The work of `Check` is
  linear in the declarations, which a test counts (`TestCheckStaysLinear`). `allowed_vendors` is limited to 256
  (`spend_vendors_limit_exceeded`). These are limits of an implementation, so no vector pins them.
- **Proposed spec change.** Name a number that every implementation accepts for each list, as for the depth (GA-4).

### GA-55. A level from one scale compared on another (R6)

- **Evidence.** `SPEC.md:1411-1413`: the minimum has a meaning only when every source shares one order. `CheckLevel`
  took a scale and a result, and compared a rank from one with a rank from the other.
- **Chosen.** A result knows its scale. Another scale is refused (`escalation_scale_mismatch`). Two scales are one
  when they have the same names in the same order.
- **Vectors.** None: the vectors give one manifest, so a mismatch cannot be written.

### GA-56. A validator and an evaluator of one manifest (review, "the rules exist twice")

- **Evidence.** The spec gives a severity to a validator (`SPEC.md:3662-3704`) and decisions to a runtime (§3.13 to
  §4.3c), and does not say that a manifest a validator accepts is one the runtime can use. In dkcp the rules are in
  two packages, `validate` and `governance`. `TestGovernanceRulesAgree` runs both on the same 6,000 generated
  manifests and fails on a difference that is not in its list.
- **A defect found.** `validate` read only the declared `depends_on` of a step. A step without one depends on the
  step before it (`SPEC.md:2010-2012`), so `one` depending on `two`, where `two` declares nothing, is a cycle that a
  validator MUST report (`SPEC.md:2081`). Fixed.
- **Differences that stay.** Where the validator says less than the evaluator refuses:

  | Difference | `validate` | `governance` |
  |---|---|---|
  | A level off the scale | warning (`SPEC.md:3693`) | error, no authority (GA-2) |
  | Levels and no `authority_level_scale` | judged on the five standard levels | no level is known (GA-1) |
  | A scale that is empty, repeats a name or has an empty one | not reported | error (GA-1) |
  | A block that binds nothing; a mandatory source without a level; a chain that is too long | not reported | error |
  | A `timeout` that is no duration | not reported | error (GA-31) |
  | An unknown `on_failure` or trigger; a step without an id | warning | error (GA-31, GA-25) |
  | A step that uses a granted skill without an `action_scope` | error on the skill only | error on the skill and the step |
  | A `paths` entry contained in another | the same text only | also below a `**` (GA-36) |

  Where they say the same in another way: a scope that cannot be verified is a notice or a warning; an error of an
  entity is repeated on each source that names it by `governance` only; a source with two fields, one of them an
  unknown reference, has two errors or one; a cycle through an id, a source or a dependency in error is reported by
  `validate` only; a step with neither `uses` nor `action` is not asked about its level by `governance`; a playbook
  without steps has an unverified scope only in `governance`. And `governance` has warnings that `validate` has not:
  a scale that is not the standard one, a repeated source id, and nine about the steps of a playbook.
- **Proposed spec change.** A validator MUST report as an error everything for which a runtime refuses to act.

## 11. From reading a manifest

Found while writing the `authority` package, which reads a manifest into the inputs of `governance`. Its package
documentation has a table of every field: where it comes from, what absent means and what unreadable means.

### GA-57. A field that limits and cannot be read

- **Evidence.** §2.1 says that a value that is no boolean is undeclared (`SPEC.md:150-151`), and has no sentence for a
  text, a number, a list or a mapping. For a grant, undeclared is the strict reading. For a limit it is the free one:
  `authority_level: [observe]`, `grant_ceiling: observe` and `mandatory_sources: tenant` would each set no ceiling. An
  undeclared level is non-binding (`SPEC.md:1465-1467`), and a level that is not on the scale "MUST be silently
  ignored at runtime" (`SPEC.md:3693`), which GA-2 reads as no authority.
- **Chosen.** A field that is not written, or is null, is undeclared. A field with a value of the wrong type is
  declared and unreadable, and so is a list that lost an entry for its type:

  | Field | Unreadable means |
  |---|---|
  | `authority_level` of an entity, a source or a step | a level that is not on the scale: no authority |
  | `authority_level_scale`, or an entry of it | an empty scale, or a level without a name: no authority |
  | `grant_ceiling`, `sources`, a source, its `id`, `mandatory_sources` | `grant_ceiling_unreadable`: no authority |
  | `unit_ref`, `task_type_ref`, `agent_ref` | a reference that names nothing (GA-49): no authority |
  | `authority`, or an action in it | an unknown permission: `denied` (GA-18). A unit's block still replaces the root's |
  | `confidence_threshold` | a threshold that nothing reaches: every output escalates |
  | `load_eligible`, `kind` | not granted; not a kind that can be enacted |
  | `spend` and its parts | every purchase is held |

  `TestDamageNeverRaises` damages every one of these fields in generated manifests and compares every decision with
  the one before the damage.
- **Proposed spec change.** In §2.1: "A value of the wrong type in a field that limits or grants takes the field's most
  restrictive meaning. It MUST NOT be read as undeclared." This is the rule of proposal 06, with one more sentence:
  "An entry that is dropped from a list for its type makes the list unreadable."
- **Vectors.** `unreadable.json`: `vectors[]` and `permissions[]`.

### GA-58. An entity that was lost

- **Evidence.** A task type can hold a `grant_ceiling` with `mandatory_sources`, which bind every block of the
  manifest (`SPEC.md:1478-1481`), and a repeated id rejects the manifest (`SPEC.md:3704`). A reader that drops an entry
  it cannot read loses both facts.
- **Chosen.** An entry of `units`, `task_types` or `agents` that is no mapping, and an `id` that is no text, reject the
  declarations (`authority_entity_unreadable`).
- **Proposed spec change.** Add to the list of §7 that rejects a manifest: "An entry of `units[]`, `task_types[]` or
  `agents[]` that is not a mapping, or has an `id` that is not a string."
- **Vectors.** `task-types-lost-an-entry`, `an-unreadable-id-may-repeat-another`, `agents-is-a-string`,
  `units-lost-an-entry`.

### GA-59. A scope list that cannot be read in full

- **Evidence.** A malformed `deny` of a playbook is an error for a validator (`SPEC.md:2143`). The spec says nothing of
  a skill's, nor of what a runtime does with either.
- **Chosen.** Every attempt on that dimension is refused (`action_scope_unreadable`), unless a readable deny entry
  matches: then it is the final refusal of a prohibition. The allowlist follows the same rule. An entry that is
  dropped from it seems harmless, but an allowlist with one entry in a refused form, or with one entry over the limit,
  is refused as a whole (GA-5), and losing just that entry would repair it.
- **Proposed spec change.** "An `action_scope` list with an entry that is not a string permits nothing on that
  dimension", and extend `SPEC.md:2143` to `deny` on every unit.
- **Vectors.** `unreadable.json`: `decisions[]`.

### GA-60. A `grant_ceiling` where the spec has none

- **Evidence.** The block belongs to the manifest and to a task type (§3.13). A unit and an agent can declare an
  `authority_level`, so an author can expect the block there too. It is an unknown field, which a parser MUST silently
  ignore (`SPEC.md:163`), and the ceiling the author wrote does not exist.
- **Chosen.** It is ignored, and `dkcp authority` warns (`authority_ceiling_ignored`).
- **Proposed spec change.** "A validator SHOULD warn about a field that this specification defines on another object
  and that limits what an agent may do."
- **Vectors.** None: the outcome is a warning of a tool.

### GA-61. A grant that fails closed silently

- **Evidence.** The note in §4.3c (`SPEC.md:2212-2215`) says that a `load_eligible` that is no boolean cannot be told
  from an absent one, for want of diagnostics in the parse layer. A parser that keeps "written and unreadable" apart
  from "absent" can tell.
- **Chosen.** Not granted, as `SPEC.md:150-151` demands, and an error that names the field
  (`authority_field_unreadable`). The same code covers `kind`, `spend`, a step's `action` and `success_condition`, and
  `confidence_threshold`.
- **Proposed spec change.** Replace the note: "A validator MUST report a `load_eligible` that is not a boolean."
- **Vectors.** None: the grant itself is in `eligibility.json`.

### GA-62. The level of a step whose `uses` names nothing

- **Evidence.** dkcp takes the used unit's own `authority_level` as a source of the step's level. When `uses` cannot be
  resolved or read, that source is gone and the computed level of the step can be higher than before. "An omitted
  source is dropped from the minimum" (`SPEC.md:1998`) speaks of a source nobody declared.
- **Chosen.** No change in `governance`: such a step is refused for good (`playbook_step_target_unresolved`), so nothing is
  enacted at that level. The damage test counts the level of such a step as none.
- **Proposed spec change.** "A step whose `uses` does not resolve has no effective authority."
- **Vectors.** None yet: the refusal is in `step-enactment.json`, and the level of a refused step has no format.

### GA-63. A misspelled name

- **Evidence.** `authority_levle: observe` is an unknown field and MUST be silently ignored (`SPEC.md:163`), so the
  unit has no ceiling. A misspelled `read: denied` leaves `read` at its default, `initiative` (§4.17). The rule of
  GA-57 cannot help, because the field that limits is absent.
- **Chosen.** Ignored. `validate` warns (`near_miss_field`), `dkcp authority` prints that warning and its help names
  the gap. The damage test does not count a misspelled name as damage.
- **Proposed spec change.** The near-miss warning of P3, as a SHOULD for every field that limits.
- **Vectors.** None beyond those of P3.

### GA-64. The authority in a manifest that must be rejected

- **Evidence.** §7 lists what makes a parser reject a manifest. A report on authority is most useful for just such a
  manifest, and must not suggest that its remaining levels are in force.
- **Chosen.** `dkcp authority` reports on every manifest that can be modelled. For an invalid one it prints that a
  consumer that refuses it gives no unit any authority, and exits with 1. Exit code 1 means that an error took
  authority away. A manifest that grants little without an error has exit code 0.
- **Proposed spec change.** None: this is about a tool.
- **Vectors.** None.

### GA-65. The grant of an included unit

- **Evidence.** §4.3c makes `load_eligible: true` a grant in "the manifest". C17 (`SPEC.md:1274-1282`) and RFC-0022 §2.2
  deny it for a render when the include is not verified, and RFC-0028:253-255 forbids enacting a step whose `uses`
  resolves into a composed manifest. No text says what a report of the authority in a composed manifest shows.
- **Chosen.** No grant, whatever the hash of the include says: `unit_include_grant`, the code of the render and the
  server (MC9). A step that uses such a unit is refused with `playbook_step_target_composed_unverified`. The root
  `grant_ceiling` and the root `authority` hold for an included unit as for the manifest's own.
- **Proposed spec change.** §4.3c: "`load_eligible` in an included manifest is not a grant in the composed manifest."
- **Vectors.** `trust/included-units.json` (MC9) for the refusal; none for the report.

There is no field for an expiry in a manifest: `expires` and a forced expiry belong to a grant at runtime
(`SPEC.md:1594-1598`), and `governance` decides on them from the request.
