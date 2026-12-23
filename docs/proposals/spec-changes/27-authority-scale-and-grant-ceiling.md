# 27. Authority: the scale, the capping table, and where a `grant_ceiling` may stand

| | |
|---|---|
| Register ids | GA-1, GA-3, GA-4, GA-15, GA-18 (with GA-2); V3; adds to G3 |
| Priority | None given in the register (adds to G3, priority 2) |
| Sections of SPEC.md | §3.13; §4.17 (extensibility); §4.3b (one paragraph); §7; RFC-0026 (worked example) |
| Breaks a valid manifest | Yes: a manifest that declares another scale than the five levels; a `grant_ceiling` in which no source resolves to a level |
| Breaks an implementation | Yes, for a checker that looks up the capping table by name on any scale, or that reads an empty minimum as no ceiling |
| Adoption | Minor version. Change E is an erratum to an RFC and can go at any time |

## 1. Summary

§3.13 defines an agent's effective authority level as the minimum over the sources of a `grant_ceiling`. Five
points in it cannot be implemented from the text: the scale is called fixed and is also a field; the capping
table has no row for another level and no column for a custom action; three rules speak of `grant_ceiling`
blocks that the grammar does not have, among them the REQUIRED cycle detection; the minimum over no source is
undefined; and the worked example of RFC-0026 counts its own tie wrongly. This proposal decides each, in the
direction the text already points.

## 2. Problem

**A. The scale is fixed, and a manifest declares it.**

`SPEC.md:1399`

```text
**The ordinal scale.** Declared once, manifest-wide:
```

followed by `authority_level_scale` as a list in the manifest, and then:

`SPEC.md:1410-1413`

```text
The scale is fixed and total — not per-manifest extensible, unlike §4.17's action vocabulary.
This is deliberate: `grant_ceiling`'s minimum computation (below) only means something if
every source, however declared, shares the same total order. Declaring `authority_level`
anywhere in this section means "at most this level."
```

Nothing says what a manifest means that declares another list (shorter, longer, reordered), or that uses
`authority_level` and declares no scale. The capping table works by level name and knows no order:

`SPEC.md:1492-1498`

```text
| Effective `authority_level` | `read` cap | `summarize` cap | `modify` cap | `share_externally` cap | `execute` cap |
|---|---|---|---|---|---|
| `observe` | initiative | requires_approval | denied | denied | denied |
| `explain` | initiative | initiative | denied | denied | denied |
| `suggest` | initiative | initiative | requires_approval | denied | denied |
| `prepare` | initiative | initiative | requires_approval | requires_approval | requires_approval |
| `commit` | initiative | initiative | initiative | initiative | initiative |
```

On a manifest that declares `[commit, prepare, suggest, explain, observe]`, `commit` is the lowest level for the
minimum and has the most permissive row of the table. A checker that takes the minimum in the declared order and
then reads the table by name gives the most restricted request `initiative` on every action
(`docs/findings-inbox/governance.md`, GA-1).

**B. The table has five columns and §4.17 allows more actions.** Authors "MAY declare additional custom
actions" (`SPEC.md:3207`). The table says nothing about the cap for `export_to_pdf` under `suggest`.

**C. Three rules need a `grant_ceiling` block that the grammar does not have.** The text shows the block once,
at the root (`SPEC.md:1444`), and a source resolves to an entity's level:

`SPEC.md:1463-1467`

```text
- Each source resolves to one `authority_level` value, either inline or via `unit_ref` /
  `task_type_ref` / `agent_ref` lookup against that entity's own declared `authority_level`.
  A referenced entity with no `authority_level` declared makes that source non-binding
  (excluded from the minimum) — absence of a declared ceiling on the referenced entity is not
  itself a grant.
```

That is one hop to a scalar. No cycle can be written. But:

`SPEC.md:1474-1483`

```text
- **Cycle detection is REQUIRED.** Resolving `unit_ref` / `task_type_ref` / `agent_ref` MUST
  maintain a visited-set across the resolution chain, the same discipline already normative
  for `composition.includes` (§3.11) and `superseded_by` (§4.22). A reference chain that would
  revisit an already-visited entity MUST be detected and reported as a manifest error.
- **`grant_ceiling.mandatory_sources`** (OPTIONAL, list of source `id`s) pins source ids that
  MUST appear in every `grant_ceiling` block in the manifest. A `grant_ceiling` missing a
  mandatory source MUST be reported as a manifest error — this closes the gap where an org-wide
  policy ceiling could otherwise be silently dropped by a leaf task-type simply not citing it.
- If a manifest declares `authority_level_scale` at the root but a `task_types[]` entry
  declares neither `authority_level` nor `grant_ceiling`, implementations SHOULD emit a §7
```

The phrases "every `grant_ceiling` block in the manifest" and "a leaf task-type simply not citing it", and a task
type that "declares neither `authority_level` nor `grant_ceiling`" all assume a block on an entity. RFC-0025 says
so in the sentence §3.13 was promoted from: "directly, or transitively through that entity's own `grant_ceiling`"
(`RFC-0025:200-201`), leaves the placement open in its open question 2a (`RFC-0025:347-348`), and requires a test
the suite does not have: "A conformance test for `grant_ceiling` MUST include at least one cycle case"
(`RFC-0025:428`). §7 rejects a manifest for a cycle (`SPEC.md:3702`) that the field tables give no way to write.
No depth limit is given for the chain.

**D. The minimum over no source.** A source whose entity declares no level is "excluded from the minimum"
(`SPEC.md:1465-1466`). A block whose sources are all excluded, or whose `sources` list is empty, has a minimum
over nothing. §4.3b argues that this cannot happen:

`SPEC.md:1998-2001`

```text
An omitted source is dropped from the minimum rather than defaulted to the most
restrictive value. This is safe because the enacting agent's own granted authority is
never absent, so every minimum has at least one real bound. What omission costs is
precision, not safety.
```

but `agents[].authority_level` is OPTIONAL (`SPEC.md:1436`), and a source that cites such an agent is excluded
like any other. Two readings exist. "No ceiling" follows the arithmetic and turns two missing levels into the
top level. "No authority" follows "absence of a declared ceiling [...] is not itself a grant" and breaks
another sentence, "a minimum cannot be raised by any single input" (`SPEC.md:1469`), because giving such a block
its first binding source raises the result (`docs/findings-inbox/governance.md`, GA-3).

**E. RFC-0026's worked example.**

`RFC-0026:261-269`

```text
**Recomputation:** `task-type-ceiling` is raised to `suggest` for this single task instance
only. Recomputing the minimum across RFC-0025's six sources (`org-risk-policy: prepare`,
`org-data-policy: suggest`, `regulatory-constraint: suggest`, `task-type-ceiling: suggest` [was
`explain`, now raised], `agent-capability-ceiling: prepare`, `customer-setting: prepare`) — new
effective level: `suggest`, now bound **jointly** by `org-data-policy` and
`regulatory-constraint` (both at `suggest`, tied for the new minimum).

If the agent's task later needed `prepare`, the *new* `GrantRequest` must name **both** tied
sources: `binding_source_refs: [org-data-policy, regulatory-constraint]`. Per the atomicity
```

The list in the first paragraph has three sources at `suggest`: `org-data-policy`, `regulatory-constraint` and
the raised `task-type-ceiling`. The text names two as tied. A grant that raises the two named sources to
`prepare` leaves the level at `suggest`, held by the third. That is the failure the atomicity rule exists to
prevent (`SPEC.md:1585-1588`), shown in the example that explains the rule.

## 3. Proposed text

### Change A. One statement about the scale

**Before** (`SPEC.md:1410-1413`):

```text
The scale is fixed and total — not per-manifest extensible, unlike §4.17's action vocabulary.
This is deliberate: `grant_ceiling`'s minimum computation (below) only means something if
every source, however declared, shares the same total order. Declaring `authority_level`
anywhere in this section means "at most this level."
```

**After:**

```text
The scale is fixed and total: these five levels, in this order, in every manifest. It is not
per-manifest extensible, unlike §4.17's action vocabulary. This is deliberate:
`grant_ceiling`'s minimum computation (below) only means something if every source, however
declared, shares the same total order. `authority_level_scale` is a declaration that the
manifest uses the scale, not a definition of it:

- A manifest that declares `authority_level` or `grant_ceiling` anywhere MUST declare
  `authority_level_scale`. Without the declaration no level is known: every declared level
  is an unknown value (§7).
- `authority_level_scale` MUST be exactly the five names above, in that order. Any other
  list is a manifest error (§7).
- A checker that is given a manifest with another scale MUST NOT read the capping table for
  it: the table is keyed by name, and on another order a name has another rank. Under such a
  scale every action is `denied`.

Level names are compared as exact strings. Declaring `authority_level` anywhere in this
section means "at most this level."
```

and one entry is added to the list at `SPEC.md:3695-3704`: "`authority_level_scale` is declared and is not the
five levels of §3.13 in order".

An unknown `authority_level` ranks below every level (`RFC-0029:48`: "it ranks below everything (blocks every
action)"). Proposal 06 changes `SPEC.md:3693` to say so.

### Change B. The capping table: what it does not list

Insert after `SPEC.md:1498`:

```text
- A **custom action** (§4.17) has no column. Its cap is the lowest value in the row of the
  effective level, which is the `execute` column.
- With **no effective level** (no ceiling is declared for the request), the table does not
  apply and the unit's own value stands.
- When the effective level is **none** (an unknown level, or a `grant_ceiling` in error),
  every action is `denied`.
```

### Change C. Where a `grant_ceiling` block may stand

Insert after `SPEC.md:1473`, before the cycle rule:

```text
**Where a block may stand.** A `grant_ceiling` block may be declared at the root and on a
`task_types[]` entry, an `agents[]` entry or a unit. Every block has the same fields:

| Field | Required | Type | Description |
|-------|----------|------|-------------|
| `sources` | REQUIRED | array of object | Each source has an `id` (REQUIRED, string) and exactly one of `authority_level`, `unit_ref`, `task_type_ref`, `agent_ref`. |
| `mandatory_sources` | OPTIONAL | array of string | Source ids that every block in the manifest MUST cite. |

A reference to an entity resolves to the lower of the entity's own `authority_level` and the
minimum of the entity's own block, when it has one. The root block is the ceiling of every
request; an entity's block takes part only through a reference to that entity.
```

**Before** (`SPEC.md:1474-1481`):

```text
- **Cycle detection is REQUIRED.** Resolving `unit_ref` / `task_type_ref` / `agent_ref` MUST
  maintain a visited-set across the resolution chain, the same discipline already normative
  for `composition.includes` (§3.11) and `superseded_by` (§4.22). A reference chain that would
  revisit an already-visited entity MUST be detected and reported as a manifest error.
- **`grant_ceiling.mandatory_sources`** (OPTIONAL, list of source `id`s) pins source ids that
  MUST appear in every `grant_ceiling` block in the manifest. A `grant_ceiling` missing a
  mandatory source MUST be reported as a manifest error — this closes the gap where an org-wide
  policy ceiling could otherwise be silently dropped by a leaf task-type simply not citing it.
```

**After:**

```text
- **Cycle detection is REQUIRED.** Resolving `unit_ref` / `task_type_ref` / `agent_ref` MUST
  maintain a visited-set across the resolution chain, the same discipline already normative
  for `composition.includes` (§3.11) and `superseded_by` (§4.22). An entity is identified by
  its collection and its id: a unit and a task type with the same id are two entities. A
  reference chain that would revisit an already-visited entity MUST be detected and reported
  as a manifest error; every source that reaches the cycle resolves to no authority.
- **Depth.** A chain of more than 8 references MUST be refused as a manifest error. It MUST
  NOT be cut short and evaluated.
- **`grant_ceiling.mandatory_sources`** (OPTIONAL, list of source `id`s) pins source ids that
  MUST appear in every `grant_ceiling` block in the manifest, whichever block declares the
  list. A `grant_ceiling` missing a mandatory source MUST be reported as a manifest error —
  this closes the gap where an org-wide policy ceiling could otherwise be silently dropped by
  a leaf task-type simply not citing it. A mandatory source that is cited and resolves to no
  level drops the policy in the same way and is the same error.
```

### Change D. The empty minimum

Insert after `SPEC.md:1470`:

```text
- A `grant_ceiling` MUST have at least one source that resolves to a level. A block whose
  `sources` list is empty, or in which every source is non-binding, is a manifest error, and
  its result is no authority: every action is `denied`. It is not "no ceiling".
- A manifest with no `grant_ceiling` and no declared level for the request has no effective
  level. That is not a grant of the top level; §4.17 applies alone.
```

**Before** (`SPEC.md:1998-2001`):

```text
An omitted source is dropped from the minimum rather than defaulted to the most
restrictive value. This is safe because the enacting agent's own granted authority is
never absent, so every minimum has at least one real bound. What omission costs is
precision, not safety.
```

**After:**

```text
An omitted source is dropped from the minimum rather than defaulted to the most
restrictive value. What omission costs is precision. It is safe only while at least one
source binds; a minimum over no source is a manifest error (§3.13), not an absent ceiling.
```

### Change E. Erratum to RFC-0026

**Before** (`RFC-0026:265-269`):

```text
effective level: `suggest`, now bound **jointly** by `org-data-policy` and
`regulatory-constraint` (both at `suggest`, tied for the new minimum).

If the agent's task later needed `prepare`, the *new* `GrantRequest` must name **both** tied
sources: `binding_source_refs: [org-data-policy, regulatory-constraint]`. Per the atomicity
```

**After:**

```text
effective level: `suggest`, now bound **jointly** by `org-data-policy`,
`regulatory-constraint` and `task-type-ceiling` (all three at `suggest`, tied for the new
minimum).

If the agent's task later needed `prepare`, the *new* `GrantRequest` must name **all three**
tied sources: `binding_source_refs: [org-data-policy, regulatory-constraint,
task-type-ceiling]`. Per the atomicity
```

The sentence that follows in the RFC (a grant that raised only `org-data-policy`) stays true.

## 4. Conformance

- **Upstream fixtures that already agree.** `level3/invalid-grant-ceiling-missing-mandatory-source`,
  `level3/invalid-grant-ceiling-mutually-exclusive`, `level3/invalid-grant-ceiling-unknown-refs` and
  `edge-cases/duplicate-task-type-and-agent-ids` keep their verdict. Every upstream fixture that declares a scale
  declares the five names in order. The suite has no cycle case, which `RFC-0025:428-430` requires.
- **Proposed fixture.** `conformance/proposed/fixtures/grant-ceiling/task-type-missing-mandatory-source` (marked
  open): a task type carries a block of the root's shape, and the mandatory source rule reaches it.
- **Proposed vectors that pin the new text**, in `conformance/proposed/vectors/governance/`:

  | Change | File | Vectors |
  |---|---|---|
  | A | `authority-level.json` | `levels-without-a-scale`, `empty-scale`, `scale-with-a-repeated-level`, `standard-name-off-a-declared-scale`, `level-names-are-case-sensitive` |
  | A, the table on another scale | `authority-cap.json` | `reordered-scale-lowest-level-is-named-commit`, `reordered-scale-highest-level-is-named-observe`, `scale-with-a-sixth-level`, `scale-with-fewer-levels`, `other-scale-no-authority` |
  | B | `authority-cap.json` | the 25 cells of the table; `custom-action-at-commit`, `custom-action-at-suggest`, `custom-action-at-prepare`, `custom-action-undeclared`, `no-ceiling-no-cap`, `no-authority-denies-read`, `level-outside-the-table` |
  | C | `authority-level.json` | `chain-through-an-entity-ceiling`, `chain-entity-level-above-its-ceiling`, `chain-entity-level-below-its-ceiling`, `cycle-of-two`, `cycle-of-one`, `cycle-across-kinds`, `reference-into-a-cycle`, `same-id-in-two-collections-is-no-cycle`, `mandatory-sources-bind-every-block`, `chain-of-eight-references`, `chain-of-nine-references` |
  | D | `authority-level.json` | `no-source-binds`, `empty-sources-list`, `mandatory-source-that-sets-no-ceiling`, `scale-declared-nothing-else`, `manifest-without-any-of-it` |
  | E | `escalation.json` | `rfc-example-first-grant`, `after-the-first-grant-three-sources-are-tied`, `the-two-sources-the-rfc-names-are-not-enough` |

- **A proposed vector that Change A changes.** `declared-scale-of-two-levels` in `authority-level.json`
  evaluates a scale of `[low, high]` in its own order and expects a level. Under Change A that manifest is in
  error and the result is none. `other-scale-no-ceiling` in `authority-cap.json` is in the same position. This
  implementation reports such a scale (`authority_scale_nonstandard`) and still evaluates it; it would refuse
  it.
- **Needed.** Validation pairs for: a scale that is not the five (invalid); a level with no scale declared; a
  cycle through two task types (invalid), which is the case RFC-0025 requires; a chain of nine (invalid); a
  block in which no source binds (invalid).

## 5. Compatibility

- **Manifests that become invalid.** One that declares another scale; one whose `grant_ceiling` binds nothing;
  one with a chain of more than eight references. None of upstream's manifests or fixtures is among them.
- **Manifests that change meaning.** One with `authority_level` and no `authority_level_scale`: its levels are
  unknown, so they deny. The alternative reading (the fixed scale applies without a declaration) is open
  question 1.
- **Validator.** New errors for the scale, the empty minimum and the depth. Blocks on entities are checked like
  the root block.
- **Checker.** Resolves a reference through the entity's block; refuses to read the table on another scale.
- **Parser, bridge.** No change: the fields stay passthrough for a parser that does not check.
- **Migration.** A manifest with a custom scale has no migration inside 0.x: the text has always said the scale
  is fixed.

## 6. Alternatives considered

- **A: the scale is per manifest.** The other consistent choice. Not chosen: `SPEC.md:1410-1413` gives the
  reason against it, and it needs a capping rule for arbitrary names and a rule that forbids comparing levels
  across manifests in a federation. RFC-0025 keeps the question open (`RFC-0025:336-345`).
- **A: drop `authority_level_scale`.** With a fixed scale the field carries no information. Not chosen for now:
  the warning `authority_ceiling_undeclared` (`SPEC.md:1482-1485`) uses the declaration as the sign that a
  manifest has opted in, and every fixture declares it.
- **B: a custom action is not capped.** Not chosen: a level that denies `execute` would then allow an action
  named `run_job` (rule R3).
- **C: delete the three sentences and the cycle rule**, and keep one root block. Simpler, and consistent. Not
  chosen: the mandatory source rule exists for "a leaf task-type", RFC-0025 describes the transitive case, and
  §7 already rejects a manifest for the cycle.
- **C: no depth limit, only cycle detection.** Not chosen: a long chain without a cycle is legal and its cost
  should be bounded like every other walk (register P7, T6).
- **D: an empty minimum is "no ceiling".** Not chosen: two entities that forgot to declare a level would then
  give the top level.
- **D: an empty minimum is "no authority", without an error.** Not chosen: it breaks the property that adding
  a source never raises the result. A property test in this implementation found that.

## 7. Open questions

1. A manifest with `authority_level` and no `authority_level_scale`: unknown levels (Change A) or the fixed
   scale? With a fixed scale the second is the natural reading; Change A takes the first because the text speaks
   of "the declared `authority_level_scale`" (`SPEC.md:3693`).
2. Which sources apply to a request? The root block's sources all take part. For the task type and the agent of
   the request, this implementation adds each one's own level (register GA-12); the text does not say whether a
   caller names them.
3. May a unit carry a `grant_ceiling` block, or only a task type and an agent? Change C allows all three
   because a source may refer to all three.
4. Should the cap for a custom action be declared by the manifest, with the `execute` column as the default?
5. In a tie, in which order are the binding sources reported, and may two sources share an `id`? This
   implementation reports declaration order and lets both take part (register GA-14).
