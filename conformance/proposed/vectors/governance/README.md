# Governance vectors

Vectors for the governance rules of KCP that a static tool can decide: the effective authority level, the
permission cap, `action_scope` matching, the eligibility grant, purchase adjudication, the static part of
escalation, and the steps of a playbook: their graph, the state of a run, and whether one step may be enacted.
Upstream's suite has none ([findings G3 and C2](../../../../docs/spec-findings.md)).

Every expected value was derived by hand from the spec text at tag `v0.34.0`. The derivation is in each vector's
`why`. No KCP implementation produced any of them. Where a vector decides a case the spec leaves open, or decides
against a sentence of the spec, `why` says so and names an entry (`GA-n`) in
[`docs/findings-inbox/governance.md`](../../../../docs/findings-inbox/governance.md).

A vector whose `rule` says *(open)* pins what the text says today where dkcp proposes another rule. It is expected to
change when the spec decides.

Each file starts with `_note` (what the file pins and how its values were derived), `_finding` and `spec`. The
tests in `governance/conformance_test.go` and `governance/steps_conformance_test.go` use the files as their tables
and assert the number of cases; `authority/conformance_test.go` does so for `unreadable.json`.

| File | Cases | Function |
|---|---|---|
| `authority-level.json` | 56 | Effective authority level and its binding sources |
| `action-scope.json` | 47 + 61 | Path pattern matching; the decision for one attempt |
| `authority-cap.json` | 25 + 22 | The capping table; the effective §4.17 permission |
| `escalation.json` | 11 + 12 + 33 | Whether a level needs escalation; the level after a grant; small tables |
| `eligibility.json` | 10 + 14 | The eligibility grant on a unit and on a playbook step |
| `spend.json` | 15 | Whether a purchase is held |
| `steps.json` | 34 + 11 + 54 + 35 | The `depends_on` graph; which steps are independent; the state of a run; small tables |
| `step-enactment.json` | 21 + 50 | What a validator reports on a playbook; whether one step may be enacted now |
| `unreadable.json` | 19 + 11 + 5 | Fields that are written and cannot be read: the level, a scope decision, a permission |

## `authority-level.json`

`vectors[]`, each with:

| Key | Meaning |
|---|---|
| `manifest` | The authority declarations, with the manifest's field names: `authority_level_scale`, `units`, `task_types`, `agents` (each entry has `id`, and optionally `authority_level` and its own `grant_ceiling`) and the root `grant_ceiling` (`sources`, `mandatory_sources`). A key that is absent is an absent field: no scale, no level, no block. |
| `request` | `subjects`: the entities the request involves, each `{kind, id}` with `kind` one of `unit`, `task_type`, `agent`. `levels`: further ceilings, each `{label, authority_level}`, such as a playbook step's. Both may be absent. |
| `expect.status` | `level`, `none` (no authority: an error, or a source that cannot be read) or `unconstrained` (nothing declares a ceiling). |
| `expect.level` | The effective level when `status` is `level`. |
| `expect.binding` | Every source that holds the result, each `{origin, id}`. `origin` is `subject`, `inline` or `grant_ceiling`; `id` is the entity id, the label or the source id. The order is subjects, inline levels, `grant_ceiling` sources, each in declaration order. For `none` these are the sources of the request and of the root block that could not be read or resolved; the list is empty when the error is elsewhere in the manifest (GA-46). |
| `expect.codes` | The distinct codes reported, in any order. |

## `action-scope.json`

`match[]`: `pattern`, `path` and `expect` (true or false) for the pattern language alone. No check of the path's form
is applied here.

`decisions[]` also pin the form of a path. A path is relative to the manifest's directory and has one spelling: a
leading `/`, an empty, `.` or `..` segment, a backslash, a NUL byte, a percent-encoded byte or a `:` in the first
segment is refused, in an attempted path and in a `paths` entry alike (GA-5). Case and Unicode normal forms are not
folded (GA-8).

`decisions[]`, each with:

| Key | Meaning |
|---|---|
| `step.action_scope` | The `action_scope` of the unit that acts: `tools`, `paths`, `capabilities` and `deny` with the same three lists. Absent means the unit declares none. |
| `step.playbook_deny` | The `action_scope.deny` of the playbook, when the attempt is made in a playbook step. |
| `step.inline` | True for a step that declares `action`. With an `action_scope` beside it the step has a unit's scope as well (GA-50). |
| `attempt` | `dimension` (`tools`, `paths` or `capabilities`) and `token`. |
| `expect.verdict` | `allowed`, `denied` or `unbounded` (an inline step that no deny entry refuses). |
| `expect.code` | The reason. `action_scope_deny_match` is the final refusal of a prohibition. |
| `expect.pattern` | The entry that decided; absent when none did. With `action_scope_path_not_canonical` it is the `paths` entry whose form is refused, and absent when the attempted path is the one refused. |
| `expect.source` | For a deny match: `skill`, `playbook` or `both`, the `binding_source` of `prohibited_attempt_events`. |
| `expect.matches` | For a deny match: the first matching entry of each source, the playbook's first. |
| `expect.fault`, `expect.fault_pattern` | For a deny match: the code of an error in one of the lists, and the entry in error. Absent when every list can be read (GA-47). |

## `authority-cap.json`

`table[]` is the capping table of SPEC §3.13, one row per level. `cases[]` have `scale` (the manifest's
`authority_level_scale`; absent means the fixed five), `action`, `declared` (the unit's §4.17 value; absent when
the unit declares none), `status` and `level` (the effective authority level, as in `authority-level.json`) and
`expect`: `declared` (after defaults), `cap`, `effective`, `trigger` (`requires_approval` when that is the
effective value) and `codes`. The table is read on the fixed scale only: on any other scale a level has no cap and
nothing is granted under it (GA-1).

## `escalation.json`

`manifests` holds named manifests in the format above; the vectors refer to them by name.

| Key | Cases |
|---|---|
| `level_checks[]` | `manifest`, optional `subjects` and `grants`, and `requested`. `expect.outcome` is `within_ceiling`, `escalate` or `refused`; with it `trigger`, `current_level`, `binding_source_refs` and `code`: the reason for a refusal, and `escalation_no_ceiling_declared` for a `within_ceiling` that found no ceiling to compare with. `within_ceiling` means that the ceiling does not refuse, never that the task is authorised. |
| `recompute[]` | `manifest` and `grants` (each `{sources, level}`: the source ids a grant raises, and to which level). `expect` has the shape of `authority-level.json`. |
| `request_validity[]` | `current`, `requested`, `valid`: does the requested level exceed the current one. |
| `grant_scopes[]` | `trigger`, `scope`, `allowed`. |
| `expiry[]` | `scope`, `binding_source_refs`, `mandatory_sources`, `needs_expiry`. |
| `confidence[]` | `threshold` (absent when the task type declares none), `observed`, `escalates`. |
| `triggers[]` | `name`, `known`. |

## `eligibility.json`

`units[]`: a `unit` (`id`, `kind`, `load_eligible` when declared, `action_scope` true when it declares one) and
`expect`: `granted` (it carries the grant), `eligible` (it may be enacted on its own declarations) and `codes`,
each `{code, severity}` in the order reported.

`steps[]`: the `playbook` (a unit as above), the `step` (`id`, and one of `inline: true`, `uses` with the target
unit, or `unresolved: true`; `composed: true` when the target comes from a composed manifest) and `expect`:
`enactable` and `codes`.

## `spend.json`

`cases[]`: `spend` (`max_spend`, `currency`, `allowed_vendors`; absent when the skill declares none), `purchase`
(`vendor`, `amount`, `currency`) and `expect`: `held` and the distinct `codes`.

## `steps.json`

A step is written with the manifest's field names: `id`, `uses`, `action`, `depends_on`, `authority_level`,
`escalation` (a list), `success_condition`, `on_failure`, `timeout`. A key that is absent is an absent field, so
a step without `depends_on` takes the default and `"depends_on": []` is a declared empty list.

`graphs[]`: `steps` and `expect`:

| Key | Meaning |
|---|---|
| `usable` | False when nothing can be enacted from the graph: no steps, an id that is empty or used twice, a `depends_on` that names an unknown step, a cycle, a list over its limit. |
| `problem` | The first code that makes the graph unusable; absent when it is usable. |
| `codes` | Every finding, each `{code, severity, step, ref}`: first those on single steps in declaration order, then one per cycle on its first step. `ref` is the value the finding is about (the step named, the unknown value) and is absent when there is none. |
| `cycles` | The cycles: each a list of the steps that reach each other along `depends_on`, in declaration order; the cycles ordered by their first step. A step that names itself is a cycle of one. |
| `order` | The order of enactment for an implementation without concurrency: every step after all it depends on, and among the steps that can come next the one declared first. Absent when the graph is not usable. |
| `depends_on` | For each step, its direct dependencies after the default, repeated entries dropped. |
| `requires` | For each step, everything it depends on directly or through other steps, in declaration order. |
| `on_failure` | For each step, the value that applies: the declared one, `abort` when it is absent or not understood. |

`independent[]`: `graph` (the name of a graph above), two steps `a` and `b`, and `expect`: true when no dependency
path joins them in either direction, so that they MAY be enacted concurrently.

`runs[]`: `graph`, `concurrent` (whether the implementation enacts independent steps concurrently; absent means
it does not) and `records`, what a runtime recorded about each step that has one:

| Key | Values |
|---|---|
| `phase` | `not_begun` (or absent), `running`, `terminated_normally`, `terminated_abnormally`, `timed_out`, `cancelled`, `superseded`. The spec requires the record and names no values (GA-30). |
| `condition` | The outcome of the `success_condition`: `confirmed`, `not_confirmed`, `not_evaluated`; absent when none was recorded. |
| `approval` | The status of the grant request raised before enactment: `pending`, `granted`, `denied`, `expired`; absent when none was raised. |
| `failure_grant` | The same for the request that `on_failure: escalate` raises after a failure. |

`expect` for a run:

| Key | Meaning |
|---|---|
| `status` | `active` (a step may begin or is running), `waiting` (nothing may begin, and a grant or an evaluation is outstanding), `completed` (every step completed successfully), `incomplete` (nothing more can happen and not every step completed), `aborted`, or `refused` (the graph is not usable, or the records cannot be read or show a step enacted against the rules; without concurrency also a step that has begun while an earlier step in the order of enactment is not settled, `playbook_run_not_sequential`). |
| `code`, `subject` | For `aborted`: `playbook_run_aborted` and the step that aborted the run. For `refused`: why, and the step whose record is refused. |
| `enactable` | The steps that may begin now, in the order of enactment. What else must hold (eligibility, authority, triggers, scope) is in `step-enactment.json`. |
| `waiting_on` | The steps that are running, suspended or unverified. Without concurrency the run acts on one step or waits on one step, the first in the order of enactment that is not settled (`SPEC.md:2015-2016`): `enactable` and `waiting_on` hold one step between them, and every later step is `pending` behind it with `playbook_step_not_next`, also a step whose own grant request is pending (GA-43). |
| `steps` | For each step: `status` (`completed`, `ready`, `pending`, `running`, `suspended`, `unverified`, `failed`, `blocked`, `cancelled`, `superseded`), `failure` (`abnormal_termination`, `success_condition_not_confirmed`, `timeout`), a `code` that refines the status, and `blocked_by`: each `{step, code}` naming what holds a pending or blocked step. Absent for a refused run. |

`on_failure[]`: `declared` (absent for an absent field), `expect` and `known`. `timeouts[]`: `value` and `valid`
(is it an ISO 8601 duration). `nesting[]`: `playbooks` (each `id` and the unit ids its steps `uses`) and `expect`:
the `cycles` among playbooks that use each other, in the form of `graphs[].expect.cycles`, and the `code`.

## `step-enactment.json`

`playbooks[]`: one playbook and what a validator reports on it.

| Key | Meaning |
|---|---|
| `manifest` | The authority declarations as in `authority-level.json`. The playbook and the units below are units of the manifest too, each with the `authority_level` it declares. |
| `playbook` | The unit: `id`, `kind`, `load_eligible`, `authority_level`, `action_scope` (the format of `action-scope.json`; its `deny` holds for every step, the rest is a declaration for review) and `steps`. |
| `units` | The units that `uses` may name: `id`, `kind`, `load_eligible`, `authority_level`, `action_scope`, and `composed: true` for a unit from a composed manifest. A `uses` with no entry does not resolve. |
| `expect.enactable` | False when the playbook cannot be enacted as written: the graph is not usable, or a step can never be enacted. |
| `expect.problem` | The graph's problem, as in `steps.json`. |
| `expect.inline_steps` | The number of inline steps (`SPEC.md:2086`). |
| `expect.scope_verifiable` | True when every step uses a unit that resolves and declares an `action_scope`, so the union of the steps' scopes is computable (`SPEC.md:2056-2058`). |
| `expect.codes` | Every finding in order, each `{code, severity, subject, ref}`: those of the graph, then those on what each step uses, then those on the playbook as a whole, where `subject` is the playbook's id. |
| `expect.blocked` | For each step that can never be enacted, the codes that say why. |

`enactments[]`: one question, "may this step be enacted now?".

| Key | Meaning |
|---|---|
| `playbook`, `step` | The name of a playbook vector above, and the step's id. |
| `records`, `concurrent` | The run, as in `steps.json`. |
| `subjects` | Further entities whose authority bounds the step: the task type, the enacting agent. |
| `grants` | The granted escalations in force, as in `escalation.json`. |
| `required` | The level the step's work needs, when the caller knows it. |
| `confidence`, `threshold` | The reported confidence and the task type's `confidence_threshold`, for a step that declares `confidence_below_threshold`. |
| `attempts` | The tools, paths and capabilities the step is about to touch, each `{dimension, token}`. |
| `expect.verdict` | `enact`, `suspend` (a grant request must be granted first), `wait`, `refused`, or `done` (the step completed and is not enacted again). A refusal decides before a wait, and a wait before a suspension: a grant request is raised when the step's turn has come. |
| `expect.run`, `expect.status` | The state of the run and of the step in it, as in `steps.json`. |
| `expect.reasons` | Every reason in order: the static ones, the run, authority, the step's triggers, the attempts. Each has `code` and `effect` (`refuse`, `suspend`, `wait`), and where they apply `final` (no grant and no later state of the run lifts it), `step` (the other step the reason points at), `binding` (the sources that hold the level), `trigger`, and for a refused attempt `attempt`, `source` and `pattern`. |
| `expect.authority` | When given: the effective authority level of the step, as `expect` in `authority-level.json` without `codes`. |
| `expect.scope` | When given: the code of the decision for each attempt. |

## `unreadable.json`

What a field says that is written with a value of the wrong type. The other files give the rules values that were
read; here the manifest fragments are raw, and an implementation must give them to its reader, because the difference
between "not written" and "cannot be read" is made there. A `null` is a field that is not written.

| Key | Cases |
|---|---|
| `vectors[]` | The format of `authority-level.json`. |
| `decisions[]` | `step.action_scope` is the raw value on the unit the step uses, `step.playbook_scope` the raw value on the playbook, and `step.inline` true for a step without a unit. `expect` has `verdict` and `code` as in `action-scope.json`. |
| `permissions[]` | `authority` is the raw root block and `unit_authority` the raw block of the unit; null means not written. `expect.declared` is the §4.17 value before any cap. |
