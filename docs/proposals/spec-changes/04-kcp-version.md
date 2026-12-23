# 04. `kcp_version`: one current value, and one rule for an unknown version

| | |
|---|---|
| Register ids | S2 |
| Priority | 1 |
| Sections of SPEC.md | Header; §3 (example); §3.1; §6.1; the JSON Schema |
| Breaks a valid manifest | No |
| Breaks an implementation | No. The text of one warning changes |
| Adoption | Patch release (clarification) |

## 1. Summary

The document is version 0.34 and says in two places that the current `kcp_version` is `"0.20"`, one of them with
MUST. It tells a parser to process an unknown version as "the closest known version", which is not defined. This
proposal states the grammar of the value, removes the fixed value, and replaces "closest known version" by the
rule the text already implies: process with the rules you implement, never reject, keep the value as written.

## 2. Problem

**The header.**

`SPEC.md:3-5`

```text
**Version:** 0.34
**Status:** Draft
**Date:** 2026-07-24
```

The tag `v0.34.0` is commit `b5d39ab` of 2026-12-09, and `CHANGELOG.md:13` dates 0.34.0 to 2026-12-09.

**The root field table requires `"0.20"`.**

`SPEC.md:205`

```text
| `kcp_version` | RECOMMENDED | string | Version of this specification. MUST be `"0.20"` for conformance with this document. |
```

**§6.1 calls `"0.20"` the current valid value**, and its list of prior versions ends at `"0.19"`.

`SPEC.md:3645-3652`

```text
`kcp_version` identifies which version of this specification the manifest conforms to. Current
valid value: `"0.20"`. The values `"0.1"` through `"0.14"`, `"0.16"`, `"0.17"`, `"0.18"`, and `"0.19"`,
refer to prior drafts (January–June 2026); parsers SHOULD treat these manifests as conformant
with this version, as each release since v0.11 is a strict superset of its predecessor (new
fields only, no removals or breaking changes). There is no `"0.15"` spec version: that number
was used by the `kcp` CLI release train and skipped here to re-synchronise spec and tooling
versions. Parsers encountering an unknown `kcp_version` SHOULD process the manifest using the
closest known version and SHOULD emit a warning.
```

"The closest known version" has no definition. The interop records show the result: for the upstream fixture
`edge-cases/invalid-kcp-version-unknown` (`kcp_version: "99.0"`) the TypeScript CLI prints "processing as 0.8" and
the Python and Java parsers print "processing as 0.9" (`docs/findings-inbox/interop.md`, S2).

**No reference tool enforces `"0.20"`.** A manifest with `"0.34"` is valid with no warning in all three validators
(same record).

**The JSON Schema gives a third value.** `schema/knowledge-schema.json` at the tag describes `kcp_version` as
"Current value: \"0.31\"" (line 12) and lists the accepted values in an enum that ends at `"0.34"` (line 13). An
enum rejects `"99.0"`, which §6.1 tells a parser to accept.

**The examples.** The root structure example and both appendices write `kcp_version: "0.20"` (`SPEC.md:172`,
`SPEC.md:4920`, `SPEC.md:4936`), and so do the discovery document example (`SPEC.md:95`) and the examples of §3.10
and §3.11 (`SPEC.md:1177`, `SPEC.md:1207`).

## 3. Proposed text

### Change A. The header date

**Before** (`SPEC.md:5`):

```text
**Date:** 2026-07-24
```

**After:**

```text
**Date:** 2026-12-09
```

### Change B. The root field table

**Before** (`SPEC.md:205`):

```text
| `kcp_version` | RECOMMENDED | string | Version of this specification. MUST be `"0.20"` for conformance with this document. |
```

**After:**

```text
| `kcp_version` | RECOMMENDED | string | The version of this specification the manifest was written for, as `MAJOR.MINOR`. Quote the value: `"0.34"`. See §6.1. |
```

### Change C. §6.1

**Before** (`SPEC.md:3645-3652`):

```text
`kcp_version` identifies which version of this specification the manifest conforms to. Current
valid value: `"0.20"`. The values `"0.1"` through `"0.14"`, `"0.16"`, `"0.17"`, `"0.18"`, and `"0.19"`,
refer to prior drafts (January–June 2026); parsers SHOULD treat these manifests as conformant
with this version, as each release since v0.11 is a strict superset of its predecessor (new
fields only, no removals or breaking changes). There is no `"0.15"` spec version: that number
was used by the `kcp` CLI release train and skipped here to re-synchronise spec and tooling
versions. Parsers encountering an unknown `kcp_version` SHOULD process the manifest using the
closest known version and SHOULD emit a warning.
```

**After:**

```text
`kcp_version` identifies the version of this specification the manifest was written for. The
value is `MAJOR.MINOR`: two decimal integers without leading zeros, joined by one dot, written
as a quoted string (`"0.34"`). The version of this document is the **Version** line at its
top. No other place in this document states a current value.

Each release since v0.11 is a strict superset of its predecessor (new fields only, no
removals or breaking changes). A parser therefore processes a manifest of any version with
the rules it implements and ignores what it does not recognise (§2). A parser MUST NOT reject
a manifest because of its `kcp_version`, and MUST expose the value as written.

A validator SHOULD warn when the value is higher than the version the validator implements,
and when the value is not of the form `MAJOR.MINOR`.

There is no `"0.15"` spec version: that number was used by the `kcp` CLI release train and
skipped here to re-synchronise spec and tooling versions.
```

### Change D. The examples

In `SPEC.md:95`, `SPEC.md:172`, `SPEC.md:1177`, `SPEC.md:1207`, `SPEC.md:4920` and `SPEC.md:4936`, replace
`"0.20"` by the version of the document. The examples at `SPEC.md:1116`, `SPEC.md:1133` and `SPEC.md:1156` write
`"0.12"` in the sections that v0.12 added and can stay.

### Change E. The JSON Schema

In `schema/knowledge-schema.json`, replace the `enum` of `kcp_version` by
`"pattern": "^(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)$"` and remove "Current value" from the description.

## 4. Conformance

- **Upstream fixtures that already agree.** `conformance/upstream/fixtures/edge-cases/invalid-kcp-version-unknown`
  expects `valid: true` with a warning for `"99.0"`. No upstream fixture changes verdict.
- **Proposed fixtures that pin the new text.**
  - `conformance/proposed/fixtures/versions/kcp-version-future.yaml`: valid, a warning, and the value kept as
    `"99.0"`.
  - `conformance/proposed/fixtures/versions/kcp-version-current.yaml`: `"0.34"` gives no warning.
  - `conformance/proposed/fixtures/versions/kcp-version-absent.yaml`: valid, with a warning. This pair goes
    beyond Change C; see open question 1.
  - `conformance/proposed/fixtures/scalar-typing/kcp-version-unquoted.yaml`: `kcp_version: 0.30` without quotes is
    the string `"0.30"`. It depends on proposal 05.
- **Needed.** One test in the upstream repository that every fixture expecting `valid: true` passes the JSON
  Schema (register S5), and one check in CI that the header, the example values and the schema agree.

## 5. Compatibility

- **Manifests.** None changes meaning or validity. A manifest with `"0.34"` is no longer contrary to
  `SPEC.md:205` read literally.
- **Parser and validator.** The three reference validators already accept every version. Their warning for an
  unknown version changes: it no longer names a version "processed as". The message for an absent field
  ("assuming 0.8", same interop record) loses its version too.
- **Schema.** A manifest with a version above the newest enum entry starts to pass the schema.
- **Migration.** None.

## 6. Alternatives considered

- **Keep "MUST be" with the current number, updated at each release.** Not chosen. Every manifest written for an
  earlier version would then violate a MUST the day a release is made, and no reference tool enforces it.
- **Define "the closest known version"** (for example the highest known version not above the declared one). Not
  chosen. It only matters if behaviour differs by version, and `SPEC.md:3648-3649` says it does not: each release
  is a strict superset. The register grounds the chosen rule in the "must ignore" sentence at `SPEC.md:163`.
- **A three-part value (`MAJOR.MINOR.PATCH`)** (my analysis). Not chosen. Patch releases do not change the
  format, and every value in use has two parts.

## 7. Open questions

1. Should a validator warn when `kcp_version` is absent? The field is RECOMMENDED, the list at
   `SPEC.md:3665-3693` has only the unrecognised value (`SPEC.md:3677`), and the proposed pair
   `versions/kcp-version-absent` expects a warning.
2. What may a parser do with a higher MAJOR? The superset promise of `SPEC.md:3648-3649` covers releases "since
   v0.11". If 1.0 may remove a field, the "MUST NOT reject" of Change C needs "with the same MAJOR".
3. The repository's own `knowledge.yaml` has `version: "0.21"`, `kcp_version: "0.34"` and an undefined field
   `spec_version: 0.21.0` (register S2). Is `spec_version` meant to be a field?
