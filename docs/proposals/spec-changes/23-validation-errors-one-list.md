# 23. §7 as the complete list of errors

| | |
|---|---|
| Register ids | V1, V2, V8, V9 (adds to S4 and P4) |
| Priority | None given in the register (adds to S4, priority 2, and P4, priority 1) |
| Sections of SPEC.md | §7; §3.3; §4.3b; §4.3c |
| Breaks a valid manifest | No. Every condition added to §7 is an error in another section or in an upstream fixture today |
| Breaks an implementation | Only one that reads §7 as the definition of an invalid manifest; it fails thirteen upstream fixtures today |
| Adoption | Patch release for Changes A and C (they restate what is normative elsewhere). Minor version for B and D |

## 1. Summary

§7 lists eight conditions that reject a manifest. At least twenty sentences in other sections say "a validator MUST
error" or "a manifest error", the upstream suite expects an error for conditions no sentence states, and one
fixture expects a warning that §7 does not list. This proposal makes §7 the one complete list of errors and
warnings, with a reference from each entry to the section that defines it, states once what a missing REQUIRED
field inside an optional block means, and replaces two rules about one case by one rule.

## 2. Problem

**The list.**

`SPEC.md:3695-3704`

```text
The following conditions MUST cause the parser to reject the manifest:

- The file is not valid YAML
- The file is not UTF-8 encoded
- The `project` field is absent or empty
- The `units` field is absent or empty
- A unit is missing its `id`, `path`, `intent`, `scope`, or `audience` field
- A `grant_ceiling.sources[]` reference chain (`unit_ref`/`task_type_ref`/`agent_ref`) contains a cycle (§3.13)
- A `grant_ceiling.sources[]` list omits a source `id` declared in `grant_ceiling.mandatory_sources` (§3.13)
- Duplicate `id` values within `task_types[]` or within `agents[]` (§3.13)
```

Proposal 07 covers the first five entries (the REQUIRED fields). This proposal covers what is not in the list.

**Errors that other sections declare.** Each of these is normative and absent from §7:

| Where | Condition |
|---|---|
| `SPEC.md:803`, `SPEC.md:839` | a `superseded_by` cycle among `manifests[]` entries |
| `SPEC.md:1263` | circular includes |
| `SPEC.md:1321-1322` | an `http://` entry in `serving` |
| `SPEC.md:2078-2083` | six playbook rules: no steps; a step with neither `uses` nor `action`; step ids not unique; a cycle or an unknown step in a step's `depends_on`; `uses` that does not resolve; `uses` that names a playbook |
| `SPEC.md:2143` | a malformed playbook `deny` |
| `SPEC.md:2169-2171` | `load_eligible` on a kind that is never eligible |
| `SPEC.md:2193-2207` | five eligibility rules |
| `SPEC.md:2282-2288` | the charter rules |
| `SPEC.md:3568` | a `superseded_by` cycle among units |
| `SPEC.md:4010` | a remote manifest URL that is not HTTPS ("MUST be rejected") |

The text itself treats §7 as the place for them: `SPEC.md:1322` says "a manifest validation error (§7)", and §7
has no such entry.

**Errors that only a fixture states.** The upstream suite expects `valid: false` for these, and no sentence
gives the consequence:

| Upstream fixture | Condition | What the text says |
|---|---|---|
| `edge-cases/invalid-federation-bad-manifest-id` | a `manifests[].id` outside the pattern | "MUST match" (`SPEC.md:755`), no consequence |
| `edge-cases/invalid-federation-duplicate-manifest-id` | two `manifests[]` entries with one `id` | "MUST be unique" (`SPEC.md:755`), no consequence |
| `level1/invalid-bad-scope-value` | a `scope` outside the vocabulary | nothing (register P3) |
| `level2/invalid-content-hash-algorithm` | a `content_hash.algorithm` outside the three | the three are named in a comment (`SPEC.md:3481`) |
| `level2/invalid-rumored-high-confidence` | `rumored` with `confidence >= 0.5` | §7 lists it as a **warning** (`SPEC.md:3681`) |
| `level3/invalid-compliance-sensitivity-bad-value` | a `compliance.sensitivity` outside the vocabulary | nothing (register P3) |
| `level3/invalid-delegation-depth-unit-exceeds-root` | a unit `max_depth` above the root's | "MUST NOT exceed" (`SPEC.md:566-567`), no consequence |
| `level3/invalid-grant-ceiling-mutually-exclusive` | a source with two of the four fields | nothing |
| `level3/invalid-grant-ceiling-unknown-refs` | a source that names an unknown unit, task type or agent | nothing |
| `level3/invalid-hitl-bad-value` | an `approval_mechanism` outside the vocabulary | nothing |

With `eligibility/composition`, `edge-cases/invalid-federation-http-url` and
`level2/invalid-temporal-superseded-cycle`, whose rules are in the first table, that is thirteen upstream
fixtures that an implementation built from §7 alone fails. The register counts twelve (V1); the difference is
`level1/invalid-bad-scope-value`, which is in this list because an unknown `scope` is not a missing one.

One of the ten contradicts §7. The list of warnings has:

`SPEC.md:3681`

```text
- `discovery.verification_status: rumored` with `confidence >= 0.5` (violates normative rule §4.18)
```

under the heading "SHOULD produce warnings but MUST NOT cause the parser to reject the manifest"
(`SPEC.md:3665-3666`), and `level2/invalid-rumored-high-confidence` expects an invalid manifest.

**A warning that only a fixture states.** `level3/valid-with-payment` has a unit with `access: restricted`, no
`auth` block, and expects a warning for that. The text says only what a parser must not do:

`SPEC.md:498-499`

```text
- Parsers MUST NOT reject a manifest because `auth` is absent, even if units declare
  `access: authenticated` or `access: restricted`.
```

**REQUIRED inside an optional block.** The field tables mark fields REQUIRED inside blocks that are themselves
optional: `issuer` for an `oauth2` method, `header` for `api_key`, `currency` for `x402`, `from`, `to` and `type`
of a relationship, `source` of an include. No sentence says what a parser does when one is missing
(`docs/findings-inbox/core-read.md`, N8). §7 opens with "A conformant parser MUST accept any manifest that
satisfies the REQUIRED fields in §3 and §4" (`SPEC.md:3664`), which reads as if a missing `issuer` made the
manifest unacceptable; four of upstream's 26 example manifests declare `oauth2` without `issuer` (register V7).

**One case, two rules.** A playbook step whose `uses` names a unit that is not a skill:

`SPEC.md:2088`

```text
- A validator SHOULD warn when `uses` resolves to a unit that is not `kind: skill`.
```

`SPEC.md:2207`

```text
- A validator MUST error when a step's `uses` names a kind that can never be eligible.
```

A `uses` that names a `kind: executable` unit is "not `kind: skill`" (a warning) and "a kind that can never be
eligible" (an error).

## 3. Proposed text

### Change A. §7 is the list

**Before** (`SPEC.md:3695`):

```text
The following conditions MUST cause the parser to reject the manifest:
```

**After:**

```text
This section is the complete list of the conditions that make a manifest invalid. A condition
that another section calls "a manifest error" or "a validator MUST error" is listed here with
a reference; if a section and this list disagree, that is a defect of the specification. An
implementation MUST NOT reject a manifest for a condition that is not in this list.

The following conditions MUST cause the parser to reject the manifest:
```

and these entries are added to the list at `SPEC.md:3697-3704`:

```text
- A `manifests[]` entry whose `id` does not match its pattern or repeats another entry's
  `id`, or whose `url` is not an HTTPS URL (§3.6, §14)
- A `superseded_by` cycle among `manifests[]` entries (§3.6) or among units (§4.22)
- Circular includes (§3.11)
- A `serving` entry that is not an HTTPS URL (§3.12)
- A `grant_ceiling.sources[]` entry that declares none or more than one of
  `authority_level`, `unit_ref`, `task_type_ref`, `agent_ref`, or whose reference names no
  declared unit, task type or agent (§3.13)
- A unit `delegation.max_depth` greater than the root `delegation.max_depth` (§3.4)
- A `scope`, a `compliance.sensitivity`, a `content_hash.algorithm` or a
  `delegation.human_in_the_loop.approval_mechanism` outside its vocabulary
- `discovery.verification_status: rumored` with `confidence >= 0.5` (§4.18)
- A playbook that breaks a rule of §4.3b: no steps; a step with neither `uses` nor `action`;
  step ids that are not unique; a cycle or an unknown step in a step's `depends_on`; a `uses`
  that names no declared unit, or names a playbook; a malformed `deny`
- An eligibility rule of §4.3c that says "MUST error"
- A charter rule of §4.3d that says "MUST error"
```

The entry at `SPEC.md:3681` is removed from the list of warnings.

### Change B. The missing warning

Add to the list of warnings (`SPEC.md:3668-3693`):

```text
- A unit with `access: authenticated` or `access: restricted` in a manifest with no `auth`
  block, or whose only `auth` method is `none` (§3.3)
```

### Change C. REQUIRED inside an optional block

Insert after `SPEC.md:3664`:

```text
"REQUIRED" in a field table of §3 or §4 is relative to the block the field is in. A manifest
is invalid for a missing REQUIRED field only where this section lists it. When any other
REQUIRED field is missing, the entry or block that needs it is unusable: a parser MUST ignore
that entry (the method, the relationship, the include), MUST keep the rest of the manifest,
and a validator SHOULD warn.
```

### Change D. One rule for `uses`

**Before** (`SPEC.md:2088`):

```text
- A validator SHOULD warn when `uses` resolves to a unit that is not `kind: skill`.
```

**After:**

```text
- A validator SHOULD warn when `uses` resolves to a unit of kind `knowledge`, `schema` or
  `policy`. (A unit of kind `executable`, `service` or an unknown kind is an error, §4.3c.)
```

**Before** (`SPEC.md:2207`):

```text
- A validator MUST error when a step's `uses` names a kind that can never be eligible.
```

**After:**

```text
- A validator MUST error when a step's `uses` names a unit of kind `executable` or `service`,
  or of an unknown kind: such a unit can never be eligible. This holds for every playbook,
  eligible or not.
```

## 4. Conformance

- **Upstream fixtures that already agree.** All thirteen named in section 2 keep their verdict; Change A states
  what they expect. `level3/valid-with-payment` keeps its warning (Change B).
- **Proposed fixtures.** `conformance/proposed/fixtures/grant-ceiling/task-type-missing-mandatory-source`
  (proposal 27) and the pairs of `conformance/proposed/fixtures/list-entries/` (proposal 22) add conditions to
  the same list.
- **Needed.**
  - One invalid pair for each entry of Change A that has no upstream fixture: circular includes; an `http://`
    entry in `serving`; a `superseded_by` cycle among `manifests[]`; each of the six playbook rules; each
    charter rule.
  - Change C: an `oauth2` method without `issuer` (valid, with a warning, the method ignored); a relationship
    without `to` (valid, with a warning).
  - Change D: a step whose `uses` names an `executable` unit in an ineligible playbook (invalid); one that names
    a `knowledge` unit (valid, with a warning).
  - An expected diagnostic code per fixture. Today a fixture that expects `valid: false` passes on any error, so
    a runner cannot tell the intended rule from another one (register C3).

## 5. Compatibility

- **Manifests.** None changes validity under Changes A and B: each condition is an error or a warning in the
  suite today. Under Change C a manifest with an incomplete `auth` method stays valid, as it is in all three
  reference validators. Under Change D a playbook whose step uses an `executable` unit is invalid whether or not
  the playbook is eligible; `SPEC.md:2207` already says so without the qualification.
- **Validator.** An implementation that passes the upstream suite already has every condition of Change A. This
  implementation has one diagnostic code for each (`diag/codes.go`).
- **Parser, bridge.** No change.
- **The specification.** A rule added in a later version has to be added to §7 in the same change. That is the
  cost, and the point.

## 6. Alternatives considered

- **Say that §7 is not complete.** One sentence ("other sections define further errors") would make the text
  true. Not chosen: an implementer still has to search 5,000 lines for the word "error", and the conditions that
  only a fixture states stay unstated.
- **Generate the list from the rules.** The register proposes this as one option (V1). It needs each rule to
  carry a code first; the list above is the manual version of the same thing and can be replaced by a generated
  one.
- **Make `rumored` with a high confidence a warning in the fixture**, as `SPEC.md:3681` says. Not chosen:
  `SPEC.md:3285` says "MUST declare `confidence < 0.5`", and the fixture is named `invalid-`. Either choice
  removes the contradiction; this one changes a sentence and no fixture.
- **Change C: a missing REQUIRED field in a block is an error.** Not chosen: four of upstream's own example
  manifests would become invalid (register V7), and an unusable `auth` method does not make the units of the
  manifest wrong.

## 7. Open questions

1. Should the list carry a stable code for each condition? Proposal 10 asks the same for query errors. This
   implementation gives every diagnostic a code that does not change.
2. A unit `delegation` flag set to `false` where the root sets `true` relaxes the root as much as a larger
   `max_depth` does (`SPEC.md:566-567` gives `max_depth` only as an example). Error or warning? This
   implementation warns (`delegation_relaxed`), because no fixture requires an error.
3. Eight upstream fixtures named `invalid-*` expect a valid manifest, and ten validation fixtures have no
   expected file (register V6, C5). Should a fixture's name follow its verdict?
