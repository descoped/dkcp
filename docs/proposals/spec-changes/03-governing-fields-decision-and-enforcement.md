# 03. Governing fields: split each MUST into a decision and its enforcement

| | |
|---|---|
| Register ids | G1, G3 |
| Priority | 1 (G1), 2 (G3) |
| Sections of SPEC.md | §14.1; §4.3c; §4.17; one sentence each in §3.13, §4.3a, §4.3b |
| Breaks a valid manifest | No |
| Breaks an implementation | No |
| Adoption | Needs a decision first; then a minor version |

## 1. Summary

§14.1 says all KCP metadata is advisory. The governance sections bind runtimes with MUST. Both are in force at
once. This proposal names three classes of field (describing, verifiable, governing) and, for the governing
fields, separates two things the text mixes: the **decision**, which is a function of the manifest and can be
tested with vectors, and its **enforcement**, which binds only an implementation that acts.

## 2. Problem

**One sentence calls everything advisory.**

`SPEC.md:3962-3964`

```text
**All KCP metadata is advisory.** The presence of a field in a manifest is a declaration by the
publisher, not a guarantee of correctness or a technical control. Agents and tools MUST NOT
treat KCP metadata as a substitute for independent verification where verification is required.
```

**The governance sections say MUST.** Examples:

`SPEC.md:2175-2176`

```text
**A playbook step MUST NOT be enacted unless both the playbook and the unit named by its
`uses` are themselves eligible.** A grant on the composition does not reach the parts.
```

`SPEC.md:2146-2147`

```text
- An implementation MUST NOT enact an action held by a `deny` in response to any grant,
  approval, or escalation outcome.
```

`SPEC.md:3187`

```text
| `denied` | The agent MUST NOT take this action. If the task requires the action, the agent SHOULD surface this constraint to its operator. |
```

`SPEC.md:1500-1501`

```text
This table is normative: two independently-conformant bridges MUST agree on how a given
`authority_level` caps a given §4.17 action for the audit guarantee above to hold. [...]
```

A reader of §14.1 concludes that a runtime may enact a step that is not eligible. A reader of §4.3c concludes that
it may not. The text does not say which reading holds.

**The text already separates the two ideas, in two places, without naming them.** For purchases:

`SPEC.md:1939-1940`

```text
**KCP governs the decision, never the settlement.** As with `payment` (§4.14), the protocol
declares what is permitted; a runtime wallet executes. [...]
```

For orchestration, after a MUST on an orchestrator:

`SPEC.md:2074`

```text
This requirement binds an actor rather than a field, so no validator can check it.
```

**The decisions are deterministic and have almost no vectors (G3).** The effective authority level is a minimum
over sources with the binding sources named (`SPEC.md:1468-1473`). An `action_scope` verdict follows "`deny` wins", with
glob matching where `**` crosses segments (`SPEC.md:1857-1858`, `SPEC.md:1870-1872`). The step graph of a playbook
has a default edge and must be acyclic (`SPEC.md:2010-2014`). The upstream suite covers one eligibility case
(`conformance/upstream/fixtures/eligibility/composition.yaml`) and the validity of manifests that declare these
fields. No fixture gives an input and the expected decision.

## 3. Proposed text

### Change A. Replace the "advisory" paragraph in §14.1

**Before** (`SPEC.md:3962-3964`):

```text
**All KCP metadata is advisory.** The presence of a field in a manifest is a declaration by the
publisher, not a guarantee of correctness or a technical control. Agents and tools MUST NOT
treat KCP metadata as a substitute for independent verification where verification is required.
```

**After:**

```text
**A manifest declares; it does not enforce.** The presence of a field in a manifest is a
declaration by the publisher, not a guarantee of correctness and not a technical control. A
verifier, a bridge or a runtime MUST NOT treat a declaration as a substitute for independent
verification where verification is required.

What a conformant implementation does with a field depends on the class of the field.

| Class | The field | Fields | What this specification requires |
|-------|-----------|--------|----------------------------------|
| Describing | informs an agent or a tool | `intent`, `triggers`, `audience`, `scope`, `format`, `language`, `license`, `update_frequency`, `hints`, `payment`, `rate_limits`, `discovery`, `content_structure`, `compliance`, `access`, `sensitivity`, `indexing` | A parser reads and exposes it. Nothing has to act on it. |
| Verifiable | can be checked against bytes or a clock | `content_hash`, `trust.content_integrity`, the signature envelope, `serving`, `temporal`, `freshness_policy` | A verifier or a bridge computes the result this specification defines. |
| Governing | limits or grants what may be enacted | `load_eligible`, `action_scope` (with `deny` and `spend`), `steps`, `authority_level`, `grant_ceiling`, `authority`, `not_for_strict` | A decision and its enforcement, as below. |

**Decision and enforcement.** For a governing field this specification defines two things.

- The **decision** is a function of the manifest and a request: a unit to enact, a tool, path
  or capability to use, a purchase, an action on a unit. Its result is the same in every
  implementation. A conformance checker computes it without enacting anything, and
  conformance vectors pin it.
- **Enforcement** is acting on the decision: refusing, holding, or asking for approval. An
  enforcement requirement binds an implementation that claims the Runtime class (§8.2), or
  the Bridge class where the requirement names a bridge. It names the decision it enforces.

| Decision | Input | Result | Defined in |
|----------|-------|--------|------------|
| Eligibility | a unit; for a playbook step, the step | eligible or not eligible, with the rule that decided | §4.3c, §16.3 |
| Scope | a unit or step; a dimension (`tools`, `paths`, `capabilities`); a token | allowed, denied or not allowed; the matched pattern; the binding source | §4.3a, §4.3b |
| Purchase | a unit; vendor, amount, currency | allowed or held, with the rule that decided | §4.3a.1 |
| Effective authority level | a task type, an agent, and for a playbook the step | a level of `authority_level_scale`; the binding sources | §3.13, §4.3b |
| Permission | a unit; an action; the effective authority level | `initiative`, `requires_approval` or `denied` | §4.17, §3.13 |

A runtime MUST NOT enact what a decision denies or holds, and MUST compute each decision as
this specification defines it. An implementation that only reads, validates, queries or
renders manifests has no enforcement requirement.
```

Without proposal 02 the two references to §8.2 are left out and the sentence reads "binds an implementation that
enacts governed procedures".

### Change B. One example of the split, in §4.3c

**Before** (`SPEC.md:2175-2176`):

```text
**A playbook step MUST NOT be enacted unless both the playbook and the unit named by its
`uses` are themselves eligible.** A grant on the composition does not reach the parts.
```

**After:**

```text
**A playbook step is eligible only if both the playbook and the unit named by its `uses` are
themselves eligible** (decision). A runtime MUST NOT enact a step that is not eligible
(enforcement). A grant on the composition does not reach the parts.
```

### Change C. One example of the split, in §4.17

**Before** (`SPEC.md:3187`):

```text
| `denied` | The agent MUST NOT take this action. If the task requires the action, the agent SHOULD surface this constraint to its operator. |
```

**After:**

```text
| `denied` | The action is denied (decision). A runtime MUST NOT take it (enforcement). If the task requires the action, the runtime SHOULD surface this constraint to its operator. |
```

### Change D. The other sentences of the same kind

No rewrite is proposed here. Each of these sentences states a decision and an enforcement in one MUST and can be
split the same way when its section is next edited:

| Line | Decision | Enforcement |
|---|---|---|
| `SPEC.md:2038-2039` | whether every step a step depends on completed successfully | not enacting the step |
| `SPEC.md:2139-2141` | the effective denylist of a step | applying it to every step |
| `SPEC.md:2146-2147` | whether a `deny` holds the action | not enacting it after a grant |
| `SPEC.md:2208-2210` | eligibility of the units a composition names | applying the rules without a renderer |
| `SPEC.md:1500-1501` | the cap of an authority level on a §4.17 action | (none stated; the sentence binds "bridges") |

## 4. Conformance

- **Existing fixtures that already agree.** `conformance/upstream/fixtures/eligibility/composition.yaml` (an
  eligibility decision, checked at validation), the pairs `valid-skill-action-scope`,
  `valid-skill-action-scope-spend`, `valid-authority-level-inline` and
  `valid-authority-ceiling-undeclared-warning` in `conformance/upstream/fixtures/level2/`, the `grant-ceiling`
  pairs in `conformance/upstream/fixtures/level3/`, and
  `conformance/upstream/fixtures/observability/prohibited-attempt.json`. None changes verdict.
- **Proposed fixtures.** None exist in `conformance/proposed/` for these decisions. The register (G3, C2) asks for
  vector files. The cases needed:
  - Effective authority level: inline sources only; a `unit_ref`, a `task_type_ref` and an `agent_ref` source; a
    referenced entity with no level (non-binding); two sources tied for the minimum (both named); a missing
    mandatory source (error); a reference cycle (error); a playbook step with its own level below the playbook's.
  - Scope: a token in the allowlist; a token in neither list; a token in both lists (denied); a path matched by
    `*` inside one segment; a path matched by `**` across segments; a path that equals a pattern only as a string;
    a playbook `deny` applied to an inline step; both sources matching (binding source `both`).
  - Purchase: vendor not listed; amount over `max_spend`; currency differs; no `spend` declared.
  - Permission: each row of the capping table at `SPEC.md:1492-1498` against each §4.17 value.
  - Step graph: default edges from declaration order; a branch; a cycle (error); a step whose dependency failed
    under `on_failure: continue`.

## 5. Compatibility

- **Manifests.** None changes meaning or validity.
- **Implementations.** A parser, validator, query processor or renderer has nothing to change. The change states
  what they were never required to do. An implementation that enacts procedures claims the Runtime class and is
  bound by the enforcement sentences, as the governance sections already say.
- **Migration.** None.

## 6. Alternatives considered

- **Keep "All KCP metadata is advisory" and lower the governance MUSTs to SHOULD.** Not chosen. The governance
  sections are written to fail closed (`SPEC.md:1832`, `SPEC.md:2096`); a SHOULD lets a runtime enact a denied
  action and still conform.
- **Drop the "advisory" sentence and bind every consumer.** Not chosen. A static file cannot bind a tool that only
  reads it, and such a MUST cannot be tested (rule R4).
- **Three classes of field without the split** (the register's G1 as written). The split is added because G3
  shows what it makes possible: the decision is a pure function and gets vectors; the enforcement is the only part
  that needs a running system.

## 7. Open questions

1. Is `authority` (§4.17) governing? `denied` is a MUST (`SPEC.md:3187`) and `requires_approval` is a SHOULD
   (`SPEC.md:3186`). This proposal lists it as governing because the capping table of §3.13 is normative.
2. Are `access`, `sensitivity` and `compliance.restrictions` describing? §15.9 says the sensitivity filter is
   "advisory, not access control" (`SPEC.md:4219`), yet the restriction vocabulary uses MUST NOT
   (`SPEC.md:680-685`) and §14.1 says restrictions "MUST be evaluated before content is loaded"
   (`SPEC.md:3984-3985`).
3. Is a "conformance checker" (the term of §4.3a and §4.3b) a class of its own in §8.2, or the decision half of
   the Runtime class?
