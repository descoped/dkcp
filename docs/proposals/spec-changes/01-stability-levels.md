# 01. Stability levels, and the status of text promoted from Draft RFCs

| | |
|---|---|
| Register ids | S1, G2 |
| Priority | 1 |
| Sections of SPEC.md | Status of This Document; a status line under each section heading; §4.3a, §4.3b, §4.3d |
| Breaks a valid manifest | No |
| Breaks an implementation | No |
| Adoption | Needs a decision first; then a patch release, because no field changes |

## 1. Summary

The specification has one status for all of its text: Draft. This proposal gives every section one of three
stability levels, states the rule by which a section becomes Stable, and gives the sections whose source RFC is
still Draft the level Provisional, and §4.3d the level Experimental. No field and no rule changes.

## 2. Problem

**One status for everything.** The header and the status section say Draft, for the whole document.

`SPEC.md:3-5`

```text
**Version:** 0.34
**Status:** Draft
**Date:** 2026-07-24
```

`SPEC.md:24-26`

```text
This is a draft specification. The format is intentionally minimal and subject to revision based
on implementation feedback. Implementations SHOULD declare which version of this specification
they conform to using the `kcp_version` field.
```

An implementer cannot tell from the text which sections are settled and which were added last week. §8 already
uses the word "provisional" for one part, with no definition:

`SPEC.md:3771-3774`

```text
resolution with a named, auditable binding constraint, and escalation/grant-request semantics
(§3.14) — trigger vocabulary, tied-source atomicity, and forced expiry on standing grants
against mandatory sources — independent of the still-provisional wire format for the
`grant_request` object itself.
```

**Draft RFCs carry normative text (G2).** Three RFCs have `**Status:** Draft` in their third line (`RFC-0027:3`,
`RFC-0029:3`, `RFC-0030:3`), and their content is in numbered sections with validator MUSTs:

| RFC (status Draft) | Where its text is in SPEC.md | MUSTs there |
|---|---|---|
| RFC-0027, playbooks | §4.3b, heading at `SPEC.md:1960`; cited at `SPEC.md:2084` | `SPEC.md:2078-2087` |
| RFC-0029, skill authority ceiling and `deny` | §4.3a subsection, `SPEC.md:1827-1832` | `SPEC.md:1870-1875` |
| RFC-0030, playbook prohibitions | §4.3b subsection, `SPEC.md:2092-2096` | `SPEC.md:2139-2147` |

`SPEC.md:1829-1832`

```text
> **Added in v0.31 (RFC-0029).** This subsection extends the `kind: skill`
> envelope with two capabilities a downstream KCP consumer needs to enforce a skill's
> own limits at run time. It reuses the existing `authority_level` field and the existing
> `action_scope` shape; no existing gate is weakened. It is fail-closed by construction.
```

`SPEC.md:2094-2096`

```text
> **Added in v0.32 (RFC-0030).** This subsection makes one sub-object of the
> playbook `action_scope` envelope normative and clarifies one §4.3a sentence. No existing
> gate is weakened; fail-closed by construction.
```

The upstream fixture `conformance/upstream/fixtures/eligibility/composition.yaml` tests a rule of these sections
(a granted playbook that names an ungranted skill is a manifest error).

**A PROPOSED subsection inside a numbered chapter.** §4.3d is marked PROPOSED, its RFC is Draft (`RFC-0031:3`), it
has validator MUSTs (`SPEC.md:2282-2288`), and the JSON Schema at the tag has no `charter` property.

`SPEC.md:2217-2222`

```text
### 4.3d `charter` — the agent charter on a knowledge unit (PROPOSED, v0.33)

> **PROPOSED (RFC-0031), for design review.** This subsection adds one OPTIONAL structured
> object to `kind: knowledge`. It seals no new `kind`, weakens no existing gate, and grants
> nothing — a charter declares limits and names an accountable office. It is fail-closed by
> construction: absent, the unit is an ordinary knowledge unit.
```

A reader cannot tell whether a validator that does not implement `charter` conforms to 0.34.

## 3. Proposed text

### Change A. Replace the status paragraph

**Before** (`SPEC.md:24-26`):

```text
This is a draft specification. The format is intentionally minimal and subject to revision based
on implementation feedback. Implementations SHOULD declare which version of this specification
they conform to using the `kcp_version` field.
```

**After:**

```text
This specification is under development. Every section has a stability level. The level is
stated in a status line under the section heading and in the table below.

| Level | Meaning | When it may change |
|-------|---------|--------------------|
| Stable | Implemented by at least two independent implementations that pass the shared conformance fixtures for the section. | Only in a new major version. |
| Provisional | Complete, and implemented at least once. | In a minor version, with a migration note in `CHANGELOG.md`. |
| Experimental | Published for review. | In any version. It may be removed. |

A section becomes Stable when two independent implementations pass the conformance fixtures
for it. A section without fixtures cannot be Stable.

Normative text promoted from an RFC is at most Provisional while the status of that RFC is
Draft.

A conformance claim (§8) covers the Stable sections of the conformance class claimed. An
implementation MAY also name the Provisional sections it implements. An implementation that
does not implement a Provisional or Experimental section still conforms; it ignores the
fields of that section as it ignores unknown fields (§2).

Implementations SHOULD declare which version of this specification they conform to using the
`kcp_version` field.
```

### Change B. A status table after the status paragraph

The initial levels are a starting point for the maintainer. The rule in Change A decides; the rows follow from it.

**After** (new, directly below the text of Change A):

```text
| Sections | Level |
|----------|-------|
| §1.1 to §1.3, §2, §3.1, §4.1 to §4.3, §4.3a (the `kind` vocabulary), §4.4 to §4.10, §5, §6, §7, §13 | Stable |
| §1.4, §1.5, §3.2 to §3.14, §4.2a, §4.3a (`kind: skill`, `action_scope`), §4.3b, §4.3c, §4.11 to §4.23, §8 to §12, §14 to §17 | Provisional |
| §4.3d | Experimental |
```

### Change C. Status lines for the sections that come from Draft RFCs

Insert one line under each heading. Nothing else in these sections changes.

| Under the heading at | Insert |
|---|---|
| `SPEC.md:1827` (§4.3a, skill authority ceiling and negative scope) | `**Stability:** Provisional. RFC-0029 is Draft.` |
| `SPEC.md:1960` (§4.3b, `steps`) | `**Stability:** Provisional. RFC-0027 is Draft.` |
| `SPEC.md:2092` (§4.3b, playbook-level prohibitions) | `**Stability:** Provisional. RFC-0030 is Draft.` |

**Before** (`SPEC.md:2217-2219`):

```text
### 4.3d `charter` — the agent charter on a knowledge unit (PROPOSED, v0.33)

> **PROPOSED (RFC-0031), for design review.** This subsection adds one OPTIONAL structured
```

**After:**

```text
### 4.3d `charter` — the agent charter on a knowledge unit (Experimental, v0.33)

**Stability:** Experimental. RFC-0031 is Draft. A validator that does not implement this
subsection conforms; it ignores `charter` as an unknown field (§2).

> **Experimental (RFC-0031), for design review.** This subsection adds one OPTIONAL structured
```

## 4. Conformance

- No fixture changes verdict.
- The upstream families `eligibility/` and the `valid-skill-*` pairs in `level2/` test Provisional sections. A
  runner that checks a claim for Stable sections only needs a way to leave them out. The register's C5 proposes a
  `since` field per fixture; a `section` field would serve both purposes.
- Fixtures needed: none for manifests. One process check is needed: every section marked Stable has at least one
  fixture or vector that names it.

## 5. Compatibility

- **Manifests.** None changes meaning or validity.
- **Implementations.** Nothing to change in a parser, validator or bridge. An implementation's documentation
  states which Provisional sections it implements.
- **Migration.** None.

## 6. Alternatives considered

- **Keep one status until 1.0.** Not chosen. The register's grounding (S1): the core fields have not changed for
  months and carry the same "Draft" as last week's addition, so an implementer cannot tell what is safe to build
  on.
- **Mark only the new parts ("Added in v0.31", "PROPOSED").** This is what the text does today. Not chosen: the
  marks say when a part was added, not whether it may change, and `SPEC.md:1829` and `SPEC.md:2094` introduce
  MUSTs with the same weight as the core.
- **A level per field instead of per section** (my analysis; the register does not discuss it). Not chosen: the
  conformance clauses and fixtures are organised by section, and a per-field level would need a second table for
  rules that span fields (the query pipeline, the trust tiers).
- **Remove the Draft RFC material from SPEC.md until the RFCs are accepted** (my analysis). Not chosen: the text is
  implemented and has a fixture; marking it Provisional keeps it and tells the reader its status.

## 7. Open questions

1. Do the three reference implementations count as independent of each other for the rule in Change A, or does
   "independent" mean a separate code base and a separate author? The answer decides which sections are Stable
   today.
2. §15.1 to §15.7 are in the core that dkcp builds on, but the upstream suite has no query fixture (register C1).
   Under the rule they are Provisional until proposals 10 to 13 and their fixtures are adopted. Is that the
   intended reading?
3. May a Stable section change before version 1.0, or does "a new major version" include the step from 0.x to 1.0
   only?

## Corrections to the register

- **S1, the interim core.** The register treats "§15.1 to §15.7" as part of the core. Under the register's own
  rule (Stable when two independent implementations pass shared fixtures) the query sections cannot be Stable:
  the upstream suite has no query fixture (register C1). Change B lists them as Provisional.
