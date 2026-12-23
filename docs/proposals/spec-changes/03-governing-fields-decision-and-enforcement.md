# 03. Governing fields: split each MUST into a decision and its enforcement

| | |
|---|---|
| Register ids | G1, G3; GA-9 to GA-14, GA-17, GA-20 and GA-21 through the vectors |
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

**Fifteen MUST clauses bind an actor that a validator never sees.** `docs/findings-inbox/governance.md`
(section 6) lists them; the table in Change D below repeats the list with each line checked against the tag. Each
clause has a part that is a function of the manifest and a part that needs a running system, and the text writes
both as one MUST. At the same time `action_scope` is "advisory metadata at the parser level" (`SPEC.md:1820`).

**The decisions are deterministic and upstream has almost no vectors for them (G3).** The effective authority
level is a minimum over sources with the binding sources named (`SPEC.md:1468-1473`). An `action_scope` verdict
follows "`deny` wins", with glob matching where `**` crosses segments (`SPEC.md:1857-1858`, `SPEC.md:1870-1872`).
The step graph of a playbook has a default edge and must be acyclic (`SPEC.md:2010-2014`). The upstream suite
covers one eligibility case (`conformance/upstream/fixtures/eligibility/composition.yaml`) and the validity of
manifests that declare these fields. No upstream fixture gives an input and the expected decision. The governance
package of this implementation computes every decision as a pure function, and 282 hand-derived vectors pin them
(section 4).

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
  implementation. An implementation of the Checker class (§8.2) computes it without
  enacting anything, and conformance vectors pin it.
- **Enforcement** is acting on the decision: refusing, holding, or asking for approval. An
  enforcement requirement binds an implementation that claims the Runtime class (§8.2), or
  the Bridge class where the requirement names a bridge. It names the decision it enforces.

| Decision | Input | Result | Defined in |
|----------|-------|--------|------------|
| Eligibility | a unit; for a playbook step, the step | eligible or not eligible, with the rule that decided | §4.3c, §16.3 |
| Scope | a unit or step; a dimension (`tools`, `paths`, `capabilities`); a token | allowed or denied, with the entry that decided and the binding source; unbounded for an inline step that no `deny` refuses | §4.3a, §4.3b |
| Purchase | a unit; vendor, amount, currency | allowed or held, with the rule that decided | §4.3a.1 |
| Effective authority level | a task type, an agent, and for a playbook the step | a level of `authority_level_scale`, or none, or unconstrained; the binding sources | §3.13, §4.3b |
| Permission | a unit; an action; the effective authority level | `initiative`, `requires_approval` or `denied` | §4.17, §3.13 |
| Escalation | the effective level and its binding sources; a requested level; grants | within the ceiling, escalate or refused; the sources a request must name; the level after a grant | §3.14 |

A runtime MUST NOT enact what a decision denies or holds, and MUST compute each decision as
this specification defines it. An implementation that only reads, validates, queries or
renders manifests has no enforcement requirement.
```

Without proposal 02 the three references to §8.2 are left out: the first sentence reads "A conformance checker
computes it", the term §4.3a and §4.3b already use, and the second reads "binds an implementation that enacts
governed procedures".

"Unbounded", "none" and "unconstrained" are words of the text: an inline step is "scope-*unbounded*"
(`SPEC.md:2057-2059`), and a task type with no ceiling is "unconstrained" (`SPEC.md:1482-1485`). The vectors give
each a result of its own, so that a caller cannot take "no ceiling" or "no allowlist" for a grant (register GA-11,
GA-21).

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

### Change D. The fifteen clauses

No rewrite of each sentence is proposed here. Each of these clauses states a decision and an enforcement in one
MUST and is split the same way as Changes B and C when its section is next edited. "None" in the Decision column
means that the clause has no part a static tool can compute.

| # | Clause | Line | Decision (Checker) | Enforcement (Runtime) |
|---|---|---|---|---|
| 1 | The evaluator MUST record which sources produced the binding value | `SPEC.md:1471-1473` | the binding sources of the effective level | keeping the record |
| 2 | An agent that reports confidence below `confidence_threshold` MUST raise a request | `SPEC.md:1579-1581` | whether a reported value is below the threshold | raising the request before the output is surfaced |
| 3 | A partial grant of a tie MUST NOT change the level; the level MUST be recomputed | `SPEC.md:1585-1591` | the level after a grant | holding grants and applying them |
| 4 | A request whose level does not exceed the current one MUST be rejected | `SPEC.md:1592-1593` | the comparison | rejecting the request before it reaches a grantor |
| 5 | A standing grant against a mandatory source MUST carry a forced expiry; a confidence grant MUST be `single_use` | `SPEC.md:1594-1599` | whether a grant needs an expiry; which scopes a trigger allows | issuing and expiring grants |
| 6 | `denied`: the agent MUST NOT take the action | `SPEC.md:3187` | the permission for the action | not taking it |
| 7 | `deny` entries: the skill MUST NOT invoke, read, write or exercise | `SPEC.md:1850-1852` | whether a `deny` entry holds the token | intercepting the call or the file access |
| 8 | MUST NOT convert currencies; MUST NOT treat a passing adjudication as evidence of payment; MUST apply a session budget too | `SPEC.md:1933-1935`, `SPEC.md:1942`, `SPEC.md:1945-1946` | whether a purchase is held | the purchase, the wallet and the session |
| 9 | Without concurrency, steps MUST be enacted in declaration order | `SPEC.md:2015-2016` | the step graph and its order | scheduling |
| 10 | MUST record which kind of failure; MUST record `confirmed`, `not_confirmed` or `not_evaluated` | `SPEC.md:2021`, `SPEC.md:2028-2029` | none: a `success_condition` is prose (`SPEC.md:2023`) | evaluating and recording |
| 11 | A step MUST NOT be enacted unless every step it depends on completed; no further step after an abort | `SPEC.md:2038-2039`, `SPEC.md:2043-2044` | which steps may still be enacted, given the recorded outcomes | not beginning them |
| 12 | An orchestrator MUST NOT perform step work itself | `SPEC.md:2067-2068` | none; the text says so (`SPEC.md:2074`) | the orchestrator's conduct |
| 13 | A checker MUST apply a playbook `deny` to every step | `SPEC.md:2139-2141` | the effective denylist of a step | being called at every step |
| 14 | A grant resolved against a prohibited attempt MUST NOT cause enactment | `SPEC.md:2127-2128`, `SPEC.md:2146-2147` | whether a refusal is final | not enacting |
| 15 | A step MUST NOT be enacted unless the playbook and the used unit are eligible, also without a renderer | `SPEC.md:2175-2176`, `SPEC.md:2208-2210` | whether a step is eligible | not enacting it |

One sentence is the opposite case: `SPEC.md:1500-1501` states a decision (the cap of an authority level on a §4.17
action) as a requirement on "bridges". It needs no enforcement half; it needs the Checker class as its subject.

## 4. Conformance

- **Existing fixtures that already agree.** `conformance/upstream/fixtures/eligibility/composition.yaml` (an
  eligibility decision, checked at validation), the pairs `valid-skill-action-scope`,
  `valid-skill-action-scope-spend`, `valid-authority-level-inline` and
  `valid-authority-ceiling-undeclared-warning` in `conformance/upstream/fixtures/level2/`, the `grant-ceiling`
  pairs in `conformance/upstream/fixtures/level3/`, and
  `conformance/upstream/fixtures/observability/prohibited-attempt.json`. None changes verdict.
- **Proposed vectors.** `conformance/proposed/vectors/governance/` has six files with 282 cases. Every expected
  value was derived by hand from the text at the tag; the derivation is in each vector's `why`.

  | Decision | File | Cases |
  |---|---|---|
  | Effective authority level | `conformance/proposed/vectors/governance/authority-level.json` | 44 |
  | Permission | `conformance/proposed/vectors/governance/authority-cap.json` | the 25 cells of the capping table, and 22 cases |
  | Scope | `conformance/proposed/vectors/governance/action-scope.json` | 47 for the pattern language, 53 decisions |
  | Purchase | `conformance/proposed/vectors/governance/spend.json` | 13 |
  | Eligibility | `conformance/proposed/vectors/governance/eligibility.json` | 10 units, 14 steps |
  | Escalation | `conformance/proposed/vectors/governance/escalation.json` | 11 level checks, 10 recomputations, 33 rows of small tables |

- **The vectors decide cases the text leaves open.** A vector that does so names its entry (GA-n) of
  `docs/findings-inbox/governance.md` in its `why`. Accepting a file accepts those readings. The ones that need
  text of their own are in proposal 26 (the form of a path and the pattern language) and proposal 27 (the scale,
  the capping table, where a `grant_ceiling` block may stand, the empty minimum). The others are reporting
  rules: which entry is reported when several match (GA-9, GA-10), which sources apply to a request (GA-12),
  source rules that only fixtures state (GA-13), tie order (GA-14), what a grant cannot raise (GA-17), `spend`
  with an absent sub-field (GA-20).
- **Still needed.** The step graph has no vectors: default edges from declaration order; a branch; a cycle
  (error); a step whose dependency failed under `on_failure: continue`. Enforcement has no test at all; it needs
  a harness that runs a runtime.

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
- **Three classes of field without the split** (the register's G1 as first written). The split is what the
  register's sharpened G1 now asks for: the decision is a pure function and gets vectors; the enforcement is the
  only part that needs a running system.
- **The decision as half of the Runtime class, with no Checker class** (my analysis). Not chosen. A validator, a
  renderer and a policy tool compute decisions without enacting anything, and the text already has the word:
  "conformance checker" in §4.3a and §4.3b.

## 7. Open questions

1. Is `authority` (§4.17) governing? `denied` is a MUST (`SPEC.md:3187`) and `requires_approval` is a SHOULD
   (`SPEC.md:3186`). This proposal lists it as governing because the capping table of §3.13 is normative.
2. Are `access`, `sensitivity` and `compliance.restrictions` describing? §15.9 says the sensitivity filter is
   "advisory, not access control" (`SPEC.md:4219`), yet the restriction vocabulary uses MUST NOT
   (`SPEC.md:680-685`) and §14.1 says restrictions "MUST be evaluated before content is loaded"
   (`SPEC.md:3984-3985`).
3. A runtime calls the checker with a path. Which path? The checker compares text; whether two paths name one
   file (letter case, Unicode normal form, a symbolic link) is known only to the file system. Proposal 26 puts
   that duty on the runtime.
4. Does `within the ceiling` with no ceiling declared authorise anything? The vectors mark that answer
   (`escalation_no_ceiling_declared`); the text says only that absence "is not itself a grant"
   (`SPEC.md:1465-1467`). Register GA-21.
