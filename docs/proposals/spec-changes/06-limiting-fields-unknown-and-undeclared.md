# 06. Unknown and undeclared values in fields that limit or grant

| | |
|---|---|
| Register ids | P3, Q8, A7 (rule R3); the correction to P1 in section 13 of the register; GA-2, GA-18, M4 to M6 |
| Priority | 2 |
| Sections of SPEC.md | §2 (new §2.2); §3.5; §4.3a; §4.6c; §4.11; §4.12; §7; §15.2 |
| Breaks a valid manifest | None becomes invalid. Some change meaning, always towards the stricter value |
| Breaks an implementation | Yes: the bridge's sensitivity filter; warnings in the CLI |
| Adoption | Minor version |

## 1. Summary

The field sections say an unknown value "MUST be silently ignored"; §7 says the same values "SHOULD produce
warnings". What "ignored" does to processing is not stated, and for several fields the literal reading is the
permissive one: a misspelled `access` becomes `public`. This proposal defines "ignore" once, and states the effect
of an unknown value by what the field does: in a field that describes, the value is absent; in a field that limits
or grants, it is the most restrictive value. A value of the wrong type in such a field is read the same way. The
proposal applies the same rule to a unit with no sensitivity under a `sensitivity_max` ceiling, and removes a
contradiction about which sensitivity declaration wins.

## 2. Problem

### 2.1 "Silently ignore" against "SHOULD warn"

`SPEC.md:1782`

```text
Unknown `kind` values MUST be silently ignored by parsers.
```

`SPEC.md:3665-3666`

```text
The following conditions SHOULD produce warnings but MUST NOT cause the parser to reject the
manifest:
```

and the list that follows names "An unknown `audience` value", "An unknown `kind` value", "An unknown `format`
value" and "An unknown `update_frequency` value" (`SPEC.md:3672-3675`). The same pair of statements exists for
`format` (`SPEC.md:2341`), `audience` (`SPEC.md:2403`) and `update_frequency` (`SPEC.md:2466`).

The reference validators warn, and differ on which fields: the CLI warns for `kind`, `access` and `sensitivity`;
the Python and Java parsers also for `format`, `update_frequency` and `audience`
(`docs/findings-inbox/interop.md`, P3). The upstream fixture `level1/invalid-bad-audience-value` expects a
warning; the CLI gives none.

### 2.2 The effect of "ignore" is different per field, and is not stated

| Field | Text | Effect of an unknown value, read literally |
|---|---|---|
| `kind` | "ignored" (`SPEC.md:1782`); "unknown kinds are never eligible" (`SPEC.md:2169-2170`); "fail closed here even though parsers treat them leniently" (`SPEC.md:4713`) | restrictive, stated in two other sections |
| `access` | "ignored" (`SPEC.md:2769`); `public` is the "Default when `access` is omitted" (`SPEC.md:2726`) | `public`: permissive |
| `sensitivity` | "ignored" (`SPEC.md:2816`); omitted means "unknown rather than assuming `public`" (`SPEC.md:2813-2814`) | undeclared |
| an `authority` action value | "unknown values MUST be silently ignored at runtime" (`SPEC.md:3687`); the default of `read` is `initiative` (`SPEC.md:3175`) | the default: permissive for `read` and `summarize` |
| `authority_level` | "unknown values MUST be silently ignored at runtime" (`SPEC.md:3693`) | no ceiling from this source: permissive |
| an `indexing` permission | "Unknown permission values MUST be silently ignored." (`SPEC.md:2511`) | `deny: [trian]` denies nothing: permissive |

The rows for `authority` and `authority_level` are my reading of the text; the register names the fields (P3)
without the analysis. The `indexing` row is the register's A7. For `access` the TypeScript CLI already does the
restrictive thing: it prints "unknown 'access' value 'whispered'; treating as 'restricted'"
(`docs/findings-inbox/interop.md`, P3).

The suite is stricter than "ignore" for two limiting values, and not for a third that means the same:
`level1/invalid-bad-scope-value` expects `valid: false` for an unknown `scope`, and
`level3/invalid-compliance-sensitivity-bad-value` expects `valid: false` for an unknown `compliance.sensitivity`,
while an unknown unit-level `sensitivity` is valid with a warning in all three reference validators (same interop
record).

### 2.3 A value of the wrong type in a limiting field

§2.1 makes a non-boolean value in a boolean field "undeclared", so that the field takes its default
(`SPEC.md:150-151`), and proposal 05 extends that rule to every type. For a field that limits, undeclared is the
permissive reading (`docs/findings-inbox/core-read.md`, P1):

| Written | Read as undeclared | What the author meant |
|---|---|---|
| `access: [restricted]` | `public`, the default | restricted |
| `sensitivity: [restricted]`, with a root `compliance.sensitivity: public` | `public`, the root value | restricted |
| `indexing: [none]`, with a root `indexing: open` | `open` | no indexing |
| `authority: denied` (a scalar where a mapping belongs), with a root `execute: initiative` | the root's grant | nothing permitted |
| `delegation: {max_depth: unlimited}`, with a root `max_depth: 3` | 3 | not known |

This implementation holds the limiting fields in one table (`manifest/limiting.go`, `LimitingFields()`) and reads
each of them at its most restrictive value when it is written and cannot be read. That reading goes against three
sentences of the specification, the ones quoted in the table of 2.2 for `access` (`SPEC.md:2769`), `sensitivity`
(`SPEC.md:2816`) and `indexing` (`SPEC.md:2511`). No upstream fixture pins the effective value of an unknown
`access` or `sensitivity`, so the suite does not decide it.

### 2.4 Sensitivity: which declaration wins

The `compliance` table says the root value overrides the unit's, and cites the wrong section (§4.11 is `access`;
`sensitivity` is §4.12):

`SPEC.md:641`

```text
| `sensitivity` | OPTIONAL | string | Information sensitivity level. Overrides `sensitivity` declared at the unit level (§4.11) when used in a root compliance block; at unit level they are equivalent. |
```

Three other places say the unit's value wins. The example forty lines below:

`SPEC.md:706-709`

```text
  - id: public-overview
    path: README.md
    compliance:
      sensitivity: public     # override: less restrictive than root default
```

The conformance list of the same section:

`SPEC.md:729`

```text
- Per-unit `compliance` values override root `compliance` for that unit only.
```

And the precedence list of §4.16, which puts the root value last:

`SPEC.md:3104-3112`

````text
```
visibility.conditions[].then.sensitivity  (highest — first match)
    ↓
visibility.default
    ↓
unit-level sensitivity (§4.12)
    ↓
root compliance.sensitivity (§3.5)         (lowest)
```
````

### 2.5 Sensitivity: a unit that declares none, under a ceiling

`SPEC.md:2813-2814`

```text
`sensitivity` is omitted by default. When omitted, the sensitivity of the unit is undeclared —
agents SHOULD treat this as unknown rather than assuming `public`.
```

`SPEC.md:4077`

```text
| `sensitivity_max` | `string` | absent | Maximum sensitivity ceiling. Ordering: `public` < `internal` < `confidential` < `restricted`. Units above the ceiling are excluded. |
```

The request table does not say what happens to a unit with no sensitivity. The reference bridge returns such a
unit under `sensitivity_max: public`, does not apply the root `compliance.sensitivity` to it, and returns every
unit when the ceiling is a value outside the vocabulary (`docs/findings-inbox/interop.md`, Q8).

## 3. Proposed text

### Change A. Define "ignore", once

**Before** (`SPEC.md:163-165`):

```text
Parsers MUST silently ignore fields they do not recognise. This ensures forward compatibility:
a manifest valid for a future version of the spec remains parseable by implementations of this
version.
```

**After:**

```text
### 2.2 Unknown fields and unknown values

A parser MUST accept a manifest that contains fields or values it does not recognise. This
ensures forward compatibility: a manifest valid for a future version of the spec remains
parseable by implementations of this version.

Where this specification says an unknown field or value is "ignored", it means the field or
value has the effect stated in this section. It does not mean that no diagnostic is given.

**Unknown fields.** An unknown field does not change the meaning of any known field. A
validator SHOULD warn about an unknown field whose name is close to a known field name, and
SHOULD NOT report other unknown fields. "Close" is: one edit for a name of 4 to 7 characters,
one or two edits for a longer name; a name shorter than 4 characters and a name that starts
with `x-` are never close.

**Unknown values.** The effect of a value outside the vocabulary of a field depends on what
the field does.

- In a field that **describes** (`format`, `language`, `audience`, `update_frequency`,
  `content_structure`, `discovery.source`, a relationship `type`, a `regulations` entry),
  the value is treated as absent.
- In a field that **limits or grants**, the value is treated as the most restrictive value of
  the field. The same holds for a value of the wrong type in such a field (§2.1). Only a
  field that is not written takes its default or the root value.

| Field | A value that is unknown or of the wrong type is treated as |
|-------|------------------------------------------------------------|
| `kind` | a kind that is never load-eligible (§4.3c, §16.3) |
| `access` | `restricted` |
| `sensitivity`, `compliance.sensitivity`, and each sensitivity value inside `visibility` | `restricted`; and above every `sensitivity_max` ceiling (§15.2), because a value of a later version may rank above `restricted` |
| `authority` (the block) | every action `denied` |
| an `authority` action value | `denied` |
| `authority_level` | below every level of `authority_level_scale`: the effective level is none and every action is `denied` (§3.13) |
| `indexing` (the shorthand, or the block) | `none` |
| an entry of `indexing.allow` | absent: it allows nothing |
| an entry of `indexing.deny` | `indexing: none` for the unit |
| `delegation` (the block) | `max_depth: 0` and every flag required |
| `delegation.max_depth` | 0 |
| `delegation.require_capability_attenuation`, `require_delegation_proof`, `audit_chain`, `human_in_the_loop.required` | `true` |
| `temporal.valid_from`, `temporal.valid_until` | a bound that is never satisfied: the unit is never active (§4.22) |

Five fields limit and have no most restrictive value: `requires_capabilities`,
`visibility.conditions`, `compliance.data_residency`, `compliance.restrictions` and
`auth_scope`. When one of them is written and cannot be read, it is undeclared, and a
consumer that enforces the field MUST NOT serve or load the unit.

An unknown `scope`, an unknown `compliance.sensitivity` and an unknown
`delegation.human_in_the_loop.approval_mechanism` are errors (§7).

A validator SHOULD warn about every unknown value and every value of the wrong type.
```

`load_eligible` needs no row: an absent value means "not eligible" (`SPEC.md:2156`) and a value that is not a
boolean is undeclared (§2.1), so anything but the boolean `true` is no grant. `rate_limits` is not
in the table because §4.15 makes it advisory. The rows from `authority` (the block) down to `temporal` are the
table of `manifest/limiting.go`; the rows for `kind` and `authority_level` are stated by the text elsewhere
(`SPEC.md:2169-2170`; `RFC-0029:48`: "it ranks below everything (blocks every action)").

### Change B. The field sentences

| Line | Before | After |
|---|---|---|
| `SPEC.md:1782` | "Unknown `kind` values MUST be silently ignored by parsers." | "A parser MUST accept an unknown `kind` value. A unit with an unknown `kind` is never load-eligible (§2.2)." |
| `SPEC.md:2769` | "Unknown `access` values MUST be silently ignored by parsers." | "A parser MUST accept an unknown `access` value and MUST treat it as `restricted` (§2.2)." |
| `SPEC.md:2816` | "Unknown `sensitivity` values MUST be silently ignored by parsers." | "A parser MUST accept an unknown `sensitivity` value and MUST treat it as `restricted`; it is above every `sensitivity_max` ceiling (§2.2)." |
| `SPEC.md:2511` | "Unknown permission values MUST be silently ignored." | "An unknown permission value in `allow` is treated as absent. An unknown value in `deny`, and an unknown shorthand value, make the unit `indexing: none` (§2.2)." |
| `SPEC.md:3687` | "(unknown values MUST be silently ignored at runtime but SHOULD warn at validation time)" | "(an unknown value is treated as `denied`, §2.2; a validator SHOULD warn)" |
| `SPEC.md:3693` | "(unknown values MUST be silently ignored at runtime but SHOULD warn at validation time)" | "(an unknown value ranks below every level of the scale, §2.2; a validator SHOULD warn)" |

The sentences for `format` (`SPEC.md:2341`), `language` (`SPEC.md:2376`), `audience` (`SPEC.md:2403`) and
`update_frequency` (`SPEC.md:2466`) keep their meaning. "silently ignored" becomes "treated as absent (§2.2)".

### Change C. One precedence for sensitivity

**Before** (`SPEC.md:641`):

```text
| `sensitivity` | OPTIONAL | string | Information sensitivity level. Overrides `sensitivity` declared at the unit level (§4.11) when used in a root compliance block; at unit level they are equivalent. |
```

**After:**

```text
| `sensitivity` | OPTIONAL | string | Information sensitivity level. In a root `compliance` block it is the default for units that declare no sensitivity of their own; a unit's own declaration takes precedence (§4.16, Precedence). In a unit's `compliance` block it is equivalent to the unit's `sensitivity` field (§4.12); if a unit declares both and they differ, the more restrictive applies. |
```

### Change D. An undeclared sensitivity under a ceiling

**Before** (`SPEC.md:4077`):

```text
| `sensitivity_max` | `string` | absent | Maximum sensitivity ceiling. Ordering: `public` < `internal` < `confidential` < `restricted`. Units above the ceiling are excluded. |
```

**After:**

```text
| `sensitivity_max` | `string` | absent | Maximum sensitivity ceiling. Ordering: `public` < `internal` < `confidential` < `restricted`. A unit whose effective sensitivity (§4.16, Precedence) is above the ceiling is excluded. A unit whose effective sensitivity is undeclared is excluded too: its sensitivity is unknown, not `public` (§4.12). So is a unit whose sensitivity is written and cannot be read (§2.2). A query processor MUST reject a request whose `sensitivity_max` is not one of the four values; it MUST NOT answer as if no ceiling were set. |
```

**Before** (`SPEC.md:2813-2814`):

```text
`sensitivity` is omitted by default. When omitted, the sensitivity of the unit is undeclared —
agents SHOULD treat this as unknown rather than assuming `public`.
```

**After:**

```text
`sensitivity` is omitted by default. When omitted, the sensitivity of the unit is undeclared —
unknown, not `public`. A query with a `sensitivity_max` ceiling excludes a unit whose
effective sensitivity is undeclared (§15.2).
```

## 4. Conformance

- **Upstream fixtures that already agree.** `level1/invalid-bad-audience-value` (an unknown describing value is
  valid with a warning), `level1/invalid-bad-scope-value` and `level3/invalid-compliance-sensitivity-bad-value`
  (errors, kept as errors by Change A), `diagnostics/near-miss-and-malformed` (a near-miss field name warns). No
  upstream fixture changes verdict.
- **Proposed fixtures that pin the table of Change A**, in `conformance/proposed/fixtures/limiting-fields/`.
  Each pair has one unit that writes the field wrongly and one that does not write it, and uses the `effective`
  key to show the value that applies:

  | Pair | Pins |
  |---|---|
  | `access-unknown-value` | `access: secret` is `restricted`, with a warning |
  | `access-wrong-type` | `access: [restricted]` is `restricted`; the unit that writes none is `public` |
  | `sensitivity-wrong-type` | `sensitivity: [restricted]` is `restricted`; the root value applies only to the unit that writes none |
  | `authority-wrong-type` | `authority: denied` is every action `denied`; it does not take the root block |
  | `authority-action-wrong-type` | `execute: [initiative]` is `denied`; the other actions keep their values |
  | `indexing-wrong-type` | `indexing: [none]` is `none`; it does not take the root's `open` |
  | `delegation-constraint-wrong-type` | `max_depth: unlimited` is 0 and a flag written `yes` is `true` |

- **Proposed vectors**, in `conformance/proposed/vectors/governance/`: `unknown-level-inline`,
  `unknown-level-on-a-referenced-unit`, `empty-level-is-declared-not-absent` and `step-with-an-unknown-level` in
  `authority-level.json` (an unknown `authority_level` gives none), and the cases of `authority-cap.json` (an
  unknown `authority` value is `denied`).
- **Proposed fixtures for the sensitivity ceiling**, in `conformance/proposed/query/`:

  | Case | Pins |
  |---|---|
  | `filter-sensitivity-ceiling`, `filter-sensitivity-no-ceiling` | the ordering and the filter |
  | `filter-sensitivity-undeclared`, `filter-sensitivity-undeclared-ceiling-restricted` | an undeclared unit is excluded under every ceiling, with the code `sensitivity_unknown` |
  | `filter-sensitivity-unknown-value` | an unknown unit value is undeclared |
  | `filter-sensitivity-root-default`, `filter-sensitivity-root-default-above` | the root `compliance.sensitivity` is the default |
  | `filter-sensitivity-unit-overrides-root` | the unit's value wins over the root's (marked open in the fixture, because of `SPEC.md:641`) |

- **Needed.** No fixture exists for: an unknown entry in `indexing.deny`; a `temporal` bound that cannot be read
  (the vectors of `conformance/proposed/vectors/temporal-window.json` cover the window, not the manifest); a
  request with an unknown `sensitivity_max`; a unit that declares both `sensitivity` and
  `compliance.sensitivity`; a unit whose sensitivity comes from `visibility.default`; one of the five fields
  with no most restrictive value.

## 5. Compatibility

- **Manifests that change meaning.** None becomes invalid. Each of these gets the stricter reading:
  - an unknown `access` value: was `public` by the text, becomes `restricted`;
  - an unknown `sensitivity` value: was undeclared, becomes `restricted`;
  - an unknown `authority` action value: was the default of the action, becomes `denied`;
  - an unknown `authority_level`: was no ceiling, becomes none (every action `denied`);
  - an unknown entry in `indexing.deny`: was no denial, becomes `indexing: none`;
  - a value of the wrong type in any field of the table: was undeclared (the default or the root value), becomes
    the value of the table;
  - a unit with no effective sensitivity: was returned under a ceiling by the reference bridge, is excluded.
- **Validator.** The TypeScript CLI adds warnings for unknown `audience`, `format` and `update_frequency`; the
  Python and Java validators have them. The CLI already treats an unknown `access` as `restricted`.
- **Bridge.** The sensitivity filter excludes undeclared units, uses the root `compliance.sensitivity` as the
  default, and rejects an unknown ceiling. The interop records show all three differ today. A bridge that gates
  content by `access`, `sensitivity` or `kind` applies the readings of the table when it gates (register M4 to
  M6; proposal 28).
- **Migration.** A publisher who serves agents that set `sensitivity_max` declares a sensitivity, on each unit or
  once in the root `compliance` block. A validator SHOULD warn when a manifest declares sensitivity on some units
  and not on others.

## 6. Alternatives considered

- **"Silently" read literally: no diagnostic.** Not chosen. §7 asks for warnings, the suite expects them, and all
  three reference validators give them.
- **An unknown value in a limiting field rejects the manifest.** Not chosen as the general rule. A manifest
  written for a later version, with a new `kind`, would be rejected by every older parser, against
  `SPEC.md:163-165`. The suite does reject for `scope` and `compliance.sensitivity`, and Change A keeps that.
- **An unknown value means the default** (the literal reading today). Not chosen. For `access`, `authority` and
  `indexing.deny` the default is the permissive value, so a spelling mistake widens access (rule R3).
- **An undeclared sensitivity passes a ceiling** (the reference bridge). Not chosen. `SPEC.md:2813-2814` says it
  is unknown, not `public`.
- **The root sensitivity overrides the unit's** (`SPEC.md:641` as written). Not chosen. `SPEC.md:709`,
  `SPEC.md:729` and `SPEC.md:3104-3112` say the opposite, and every other root default in the specification can
  be overridden by a unit.

- **An unreadable `sensitivity` is simply `restricted`, also under a ceiling** (the table of
  `manifest/limiting.go` read alone). Not chosen for the ceiling. The proposed query fixture
  `filter-sensitivity-unknown-value` and this implementation's MCP server (register M5) exclude such a unit under
  `sensitivity_max: restricted`, and a value from a later version of the vocabulary may rank above `restricted`.
  The two readings differ in that one case. See open question 5.

## 7. Open questions

1. An unknown `compliance.sensitivity` is an error in the suite and an unknown unit `sensitivity` is a warning.
   Should both be warnings (forward compatible) or both errors? The same question holds for
   `approval_mechanism`: the suite makes an unknown value an error (`level3/invalid-hitl-bad-value`) and
   `SPEC.md:540` lists three values and says nothing about others.
2. For a unit with a `visibility` block, a query processor that does not know the agent's environment uses
   `visibility.default` (`SPEC.md:3099-3100`). Is that the value `sensitivity_max` filters on?
3. An unknown entry in `compliance.restrictions` is ignored (`SPEC.md:642`). A misspelled `no-external-llm`
   then restricts nothing. There is no "most restrictive" restriction to fall back to. Should a validator treat
   an unknown restriction as an error? (My question; the register does not raise it.)
4. For the five limiting fields with no most restrictive value, is "a consumer that enforces the field MUST
   NOT serve or load the unit" the right rule, or should the manifest be invalid?
5. Is a unit with an unreadable `sensitivity` returned under `sensitivity_max: restricted`? Change A says no.
6. Should an omitted `indexing` hold a unit back from a hosted model? `SPEC.md:2508-2509` says agents "SHOULD
   apply conservative defaults" and does not define them (register A7, point d). Proposal 20 covers the other
   parts of A7.

## Corrections to the register

- **Q8, the evidence for precedence, is incomplete.** The register cites `SPEC.md:641` against the example at
  `:703-709`. The line of that example that shows the override is `SPEC.md:709`. Two more places settle the
  question and are not cited: `SPEC.md:729` ("Per-unit `compliance` values override root `compliance` for that
  unit only") and the precedence list of §4.16 (`SPEC.md:3104-3112`).
- **Q8, the effective sensitivity, leaves out `visibility`.** The register gives "the unit's, else the root
  `compliance.sensitivity`, else unknown". By `SPEC.md:3104-3115` a unit's `visibility` block comes before both.
