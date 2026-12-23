# Governance vectors

Vectors for the governance rules of KCP that a static tool can decide: the effective authority level, the
permission cap, `action_scope` matching, the eligibility grant, purchase adjudication and the static part of
escalation. Upstream's suite has none ([findings G3 and C2](../../../../docs/spec-findings.md)).

Every expected value was derived by hand from the spec text at tag `v0.34.0`. The derivation is in each vector's
`why`. No KCP implementation produced any of them. Where a vector decides a case the spec leaves open, or decides
against a sentence of the spec, `why` says so and names an entry (`GA-n`) in
[`docs/findings-inbox/governance.md`](../../../../docs/findings-inbox/governance.md).

Each file starts with `_note` (what the file pins and how its values were derived), `_finding` and `spec`. The
tests in `governance/conformance_test.go` use the files as their tables and assert the number of cases.

| File | Cases | Function |
|---|---|---|
| `authority-level.json` | 44 | Effective authority level and its binding sources |
| `action-scope.json` | 47 + 53 | Path pattern matching; the decision for one attempt |
| `authority-cap.json` | 25 + 22 | The capping table; the effective §4.17 permission |
| `escalation.json` | 11 + 10 + 33 | Whether a level needs escalation; the level after a grant; small tables |
| `eligibility.json` | 10 + 14 | The eligibility grant on a unit and on a playbook step |
| `spend.json` | 13 | Whether a purchase is held |

## `authority-level.json`

`vectors[]`, each with:

| Key | Meaning |
|---|---|
| `manifest` | The authority declarations, with the manifest's field names: `authority_level_scale`, `units`, `task_types`, `agents` (each entry has `id`, and optionally `authority_level` and its own `grant_ceiling`) and the root `grant_ceiling` (`sources`, `mandatory_sources`). A key that is absent is an absent field: no scale, no level, no block. |
| `request` | `subjects`: the entities the request involves, each `{kind, id}` with `kind` one of `unit`, `task_type`, `agent`. `levels`: further ceilings, each `{label, authority_level}`, such as a playbook step's. Both may be absent. |
| `expect.status` | `level`, `none` (no authority: an error, or a source that cannot be read) or `unconstrained` (nothing declares a ceiling). |
| `expect.level` | The effective level when `status` is `level`. |
| `expect.binding` | Every source that holds the result, each `{origin, id}`. `origin` is `subject`, `inline` or `grant_ceiling`; `id` is the entity id, the label or the source id. The order is subjects, inline levels, `grant_ceiling` sources, each in declaration order. For `none` these are the sources that could not be read or resolved. |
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
| `step.inline` | True for a step that declares `action` and no `uses`. |
| `attempt` | `dimension` (`tools`, `paths` or `capabilities`) and `token`. |
| `expect.verdict` | `allowed`, `denied` or `unbounded` (an inline step that no deny entry refuses). |
| `expect.code` | The reason. `action_scope_deny_match` is the final refusal of a prohibition. |
| `expect.pattern` | The entry that decided; absent when none did. With `action_scope_path_not_canonical` it is the `paths` entry whose form is refused, and absent when the attempted path is the one refused. |
| `expect.source` | For a deny match: `skill`, `playbook` or `both`, the `binding_source` of `prohibited_attempt_events`. |
| `expect.matches` | For a deny match: the first matching entry of each source, the playbook's first. |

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
