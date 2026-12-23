# 05. Field types come from KCP, not from YAML

| | |
|---|---|
| Register ids | P1, P2 (rules R2, R1), with what section 13 of the register added to both |
| Priority | 1 (P1), 2 (P2) |
| Sections of SPEC.md | §2; §2.1; §4.1.1; the note in §4.3c; §7 |
| Breaks a valid manifest | Yes, a few: a quoted number in an integer field becomes undeclared; a scalar in a list field becomes undeclared |
| Breaks an implementation | Yes: each parser must read scalars as text with their style, and return diagnostics |
| Adoption | Minor version |

## 1. Summary

§2.1 fixes how booleans are read and nothing else. Every other implicit YAML type still depends on the loader:
`version: 1.10` is a number in one parser and an error in another. This proposal states one rule for all fields: a
parser takes the type of a value from the type KCP declares for the field. It also says which YAML a manifest
is (one YAML 1.2 document, with five constructs refused), makes diagnostics part of parsing with three
severities, and removes the sentence that says the parse layer has no way to report them.

## 2. Problem

**Only booleans have a rule.**

`SPEC.md:149-151`

```text
- A parser MUST resolve booleans per the YAML 1.2 core schema.
- A parser MUST treat a non-boolean value in a boolean field as **undeclared**, so the
  unit falls back to that field's documented default. It MUST NOT coerce it.
```

**Dates have a different, weaker rule, for two fields only.**

`SPEC.md:1675-1677`

```text
Parsers SHOULD coerce native date objects to their ISO 8601 string representation when
reading `validated` and `updated` fields, and MUST NOT reject a manifest solely because
a date field was parsed as a native date type.
```

The `temporal` fields are also dates (`SPEC.md:3544-3546`) and have no such rule. Nothing covers a numeric
`version`, a quoted number, or a scalar where a list is expected. The spec lists `no` as a common `language` value
(`SPEC.md:2371`); it is the string "no" only under YAML 1.2.

**The reference implementations differ on each of these.** Run at the tag (`docs/findings-inbox/interop.md`, P1):

| Input | TypeScript CLI | Python parser | Java parser |
|---|---|---|---|
| `version: 1.10` | valid | valid, prints `v1.1` | parse error (a cast) |
| `kcp_version: 0.30` | valid, prints `0.3` | valid, warns "unknown kcp_version '0.3'" | parse error |
| `audience: agent` | valid, no warning | valid, reads five one-letter audiences | parse error |
| `token_estimate: "1200"` | valid, no warning | valid, no warning | valid, no warning |
| unquoted dates in `temporal` | valid, with a false "empty validity window" warning; the unit is never active in a query | valid | valid |

**The text says the parse layer cannot report anything.**

`SPEC.md:159-161`

```text
> **Authors:** write `true` and `false`. A `yes` will not be rejected loudly — it reads as
> a field you did not write, and takes that field's default. The parse layer has no
> diagnostics channel through which to tell you (RFC-0028, OQ4).
```

`SPEC.md:2212-2215`

```text
> **Note.** A value that is not a boolean is dropped by scalar resolution (§2.1) and
> becomes indistinguishable from an absent field, so a misspelled grant fails closed
> silently. Closing that requires diagnostics the parse layer does not have
> (RFC-0028, Open Question 4).
```

The upstream fixture `conformance/upstream/fixtures/diagnostics/near-miss-and-malformed.yaml` expects a warning
for a malformed boolean and for a misspelled field, and all three reference tools give both
(`docs/findings-inbox/interop.md`, P2). The two passages above are out of date.

**"Valid YAML 1.2" leaves five things to the loader.**

`SPEC.md:135`

```text
KCP manifests MUST be valid YAML 1.2. The file MUST be UTF-8 encoded without a BOM.
```

The text names no schema and says nothing about a mapping with one key twice, the merge key `<<`, a key that is
not a scalar, a second document in the file, or a tag. Loaders differ on each (`docs/findings-inbox/core-read.md`,
P1): for a duplicate key most keep the last value and some the first; a YAML 1.1 loader merges `<<` and a 1.2
loader reads a field named `<<`; a loader that reads one document ignores the rest, which a signature still
covers. The byte order mark is forbidden by the sentence above, with no stated consequence; §7 lists only "The
file is not UTF-8 encoded" (`SPEC.md:3698`). A null value (`kind:` with nothing after it, or `~`) is not mentioned.
No upstream fixture and none of upstream's 26 manifests uses a merge key, an anchor or a duplicate key, so nothing
upstream decides these.

**Two severities are one too few.** §7 has warnings and rejections. The text requires a parser to detect a
`depends_on` cycle and says "No error or warning is required" (`SPEC.md:2525-2528`); the upstream fixture
`level2/invalid-circular-dependency` expects `valid: true` with `warnings: []`. A validator that reports the
recovery at all must then either warn, which that fixture does not list, or stay silent. The same holds for a
default that was applied (`scope` absent) and for a check that could not run (no clock for `valid_until`).

## 3. Proposed text

### Change A. One typing rule, in §2.1

**Before** (`SPEC.md:149-151`):

```text
- A parser MUST resolve booleans per the YAML 1.2 core schema.
- A parser MUST treat a non-boolean value in a boolean field as **undeclared**, so the
  unit falls back to that field's documented default. It MUST NOT coerce it.
```

**After:**

```text
- A parser MUST resolve booleans per the YAML 1.2 core schema.
- A parser MUST treat a non-boolean value in a boolean field as **undeclared**, so the
  unit falls back to that field's documented default. It MUST NOT coerce it.

The same holds for every type. A parser MUST take the type of a value from the type this
specification declares for the field, not from the implicit typing of its YAML loader. To do
so it reads each scalar as its source text, together with its style: plain (unquoted) or
quoted.

| Declared type | Accepted | Value |
|---------------|----------|-------|
| string (also every date, version, identifier and vocabulary value) | a plain or a quoted scalar | the text of the scalar, unchanged |
| boolean | a plain scalar that is `true`, `True`, `TRUE`, `false`, `False` or `FALSE` | that boolean |
| integer | a plain scalar of decimal digits with no leading zero: `0`, or `[1-9][0-9]*` | that integer |
| number | a plain scalar that matches the number grammar of RFC 8259 §6 | that number |
| list | a YAML sequence | its elements, each by the element type |
| object | a YAML mapping | its fields, each by its declared type |

So `version: 1.10` is the string `1.10`, `validated: 2026-02-28` is the string `2026-02-28`
and `language: no` is the string `no`, in every implementation.

A plain scalar `null`, `Null`, `NULL` or `~`, and an empty value, mean that the field is
absent, in every field.

A value that is not accepted for the declared type is **undeclared**: the field takes its
documented default, and for a REQUIRED field undeclared means missing (§7). A parser MUST NOT
coerce it: `"12"` in an integer field is not 12, a scalar in a list field is not a list of
one, and `yes` in a boolean field is not `true`.

A field that limits or grants is the exception. There an undeclared value would widen what
the author wrote: `access: [restricted]` would read as `public`. A value that is not accepted
for the type of such a field is read as the most restrictive value of the field (§2.2). Only
a field that is not written takes its default or the root value.

Parsing returns a model and a list of diagnostics. A parser MUST report each value that is
not accepted as a diagnostic that names the field. A validator reports it as a warning, or
as the error for a missing REQUIRED field.
```

§2.2 is the section proposal 06 adds; it has the table of limiting fields. Without proposal 06 the third
paragraph is left out and the hole stays: the reference to §2.2 has no target.

### Change B. The authors' note

**Before** (`SPEC.md:159-161`):

```text
> **Authors:** write `true` and `false`. A `yes` will not be rejected loudly — it reads as
> a field you did not write, and takes that field's default. The parse layer has no
> diagnostics channel through which to tell you (RFC-0028, OQ4).
```

**After:**

```text
> **Authors:** write `true` and `false`. A `yes` reads as a field you did not write and takes
> that field's default. A validator warns about it.
```

### Change C. §4.1.1

**Before** (`SPEC.md:1667-1677`):

````text
**YAML encoding:** Date values SHOULD be quoted in YAML to prevent YAML 1.1 parsers from
coercing them to native date objects:

```yaml
validated: "2026-02-25"   # correct — stays a string
validated: 2026-02-25     # may be parsed as a date object by some YAML libraries
```

Parsers SHOULD coerce native date objects to their ISO 8601 string representation when
reading `validated` and `updated` fields, and MUST NOT reject a manifest solely because
a date field was parsed as a native date type.
````

**After:**

````text
**YAML encoding:** every date and datetime field of this specification is a string (§2.1). A
parser takes the text of the scalar, so the two lines below are the same value:

```yaml
validated: "2026-02-25"
validated: 2026-02-25
```

Authors SHOULD quote date values, because a parser that predates §2.1 may read an unquoted
date as a native date object.
````

### Change D. The note in §4.3c

**Before** (`SPEC.md:2212-2215`):

```text
> **Note.** A value that is not a boolean is dropped by scalar resolution (§2.1) and
> becomes indistinguishable from an absent field, so a misspelled grant fails closed
> silently. Closing that requires diagnostics the parse layer does not have
> (RFC-0028, Open Question 4).
```

**After:**

```text
> **Note.** A value that is not a boolean is undeclared (§2.1), so a misspelled grant fails
> closed. A parser reports it as a diagnostic, and a validator warns.
```

### Change E. Which YAML a manifest is

**Before** (`SPEC.md:135`):

```text
KCP manifests MUST be valid YAML 1.2. The file MUST be UTF-8 encoded without a BOM.
```

**After:**

```text
A KCP manifest MUST be exactly one YAML 1.2 document, read with the YAML 1.2 core schema. The
file MUST be UTF-8 encoded without a byte order mark.

A parser MUST reject a file in which any of these occurs:

- a byte order mark;
- more than one document;
- a mapping that has the same key twice;
- the merge key `<<`;
- a mapping key that is not a scalar;
- a tag other than the tags of the core schema (`!!str`, `!!bool`, `!!int`, `!!float`,
  `!!null`, `!!map`, `!!seq`).

Each of these has two readings among YAML loaders in use, so a file that contains one would
be a different manifest to different consumers. Anchors and aliases are permitted, without the
merge key.
```

and two lines are added to the list at `SPEC.md:3695-3704`: "The file starts with a byte order mark" and "The
file is not exactly one YAML document, or contains a duplicate key, a merge key, a key that is not a scalar, or
a tag outside the core schema (§2)".

Proposal 21 adds one more case to this list (three characters that break a line in YAML 1.1 only), and proposal
24 bounds the expansion of aliases.

### Change F. Three severities

Insert after `SPEC.md:3664` ("A conformant parser MUST accept any manifest that satisfies the REQUIRED fields in
§3 and §4."):

```text
A diagnostic has one of three severities.

- **Error.** The manifest is invalid. A parser or validator rejects it.
- **Warning.** The manifest is valid and something in it is probably a mistake.
- **Info.** The manifest is valid and nothing in it needs to change. An info reports what an
  implementation did where this specification requires a recovery or a default and requires
  no warning: an edge ignored to break a `depends_on` cycle (§4.7), a default applied to an
  absent `scope`, a check that could not run because no evaluation time was given.

A fixture that expects no warnings is satisfied by a manifest that produces infos.
```

## 4. Conformance

- **Upstream fixtures that already agree.** `conformance/upstream/fixtures/value-semantics/boolean-coercion.yaml`
  (the boolean rule, with `values`) and `conformance/upstream/fixtures/diagnostics/near-miss-and-malformed.yaml`
  (the diagnostics). No upstream fixture changes verdict.
- **Proposed fixtures that pin the new text**, all in `conformance/proposed/fixtures/scalar-typing/`:

  | Pair | Pins |
  |---|---|
  | `version-unquoted-decimal` | `version: 1.10` is the string `1.10` |
  | `kcp-version-unquoted` | `kcp_version: 0.30` is the string `0.30` |
  | `id-leading-zeros` | `id: 007` is the string `007` |
  | `language-no` | `language: no` is the string `no`, with no warning |
  | `date-unquoted-validated`, `date-unquoted-updated`, `date-unquoted-temporal` | an unquoted date is the string as written |
  | `integer-quoted` | `token_estimate: "12"` is undeclared, with a warning |
  | `boolean-quoted`, `boolean-yes` | a quoted `"true"` and a plain `yes` are undeclared, with a warning |
  | `list-given-scalar` | `audience: agent` is undeclared; the required field is then missing and the manifest is rejected |

- **Proposed fixtures for Change E**, in `conformance/proposed/fixtures/yaml/`:

  | Pair | Pins |
  |---|---|
  | `rejected-byte-order-mark` | a byte order mark is a parse error |
  | `rejected-two-documents` | a second document is a parse error |
  | `rejected-duplicate-key` | `scope` written twice in one unit is a parse error |
  | `rejected-merge-key` | `<<` is a parse error |
  | `rejected-non-scalar-key` | a sequence or a mapping as a key is a parse error |
  | `rejected-tag-outside-core-schema` | a tag outside the core schema is a parse error |
  | `null-is-not-written` | a null in any spelling is a field that is not written, with no warning |

- **Proposed fixtures for the exception in Change A.** The pairs in
  `conformance/proposed/fixtures/limiting-fields/` whose names end in `-wrong-type`; proposal 06 lists them.
- **Change F.** `level2/invalid-circular-dependency` already agrees: it expects no warnings and gets an info. The
  upstream format has no key for an info, so no pair can require one today; `warning_count: 0` in a proposed pair
  shows only that the report is not a warning.
- **Needed.** Pairs for the integer grammar (`010`, `0x10`, `1_000`, `+12`, `12.0`, `1e3` in `token_estimate`),
  for a mapping in a string field, and a decision on how an undeclared list shows in `values` (`null` or `[]`).
  `docs/findings-inbox/fixtures.md` (P1) lists these as gaps.

## 5. Compatibility

- **Manifests that change meaning.**
  - A quoted number in an integer or number field (`token_estimate: "1200"`) is undeclared. All three reference
    validators accept it silently today.
  - A scalar in a list field (`audience: agent`) is undeclared. For a REQUIRED field the manifest is then rejected
    (with proposal 07 `audience` is no longer required and the result is a warning). Today the CLI accepts it, the
    Python parser reads five audiences and the Java parser fails.
  - A numeric-looking `version` or `kcp_version` keeps its text. This repairs manifests; none loses meaning.
  - Unquoted dates are strings everywhere. Today the TypeScript CLI and bridge never activate a unit whose
    `temporal` bounds are unquoted.
- **Manifests that become invalid (Change E).** A manifest with a duplicate key, a merge key, a key that is not
  a scalar, a second document, a byte order mark or a tag outside the core schema. None of upstream's 26
  manifests and no upstream fixture has one. A manifest that uses `<<` to share fields between units has to
  write the fields out.
- **Change F.** No manifest and no fixture changes verdict. A validator that has two severities keeps them; it
  gains a third only if it reports what the text tells it to do silently.
- **Parser.** Each reference parser must load scalars as text with their style (the YAML failsafe schema plus the
  node style) and convert by field. The requirement at `SPEC.md:153-157` to narrow the boolean resolver is then
  met by the same change. The Java parser's cast errors for a wrong scalar type (interop N9) become diagnostics
  that name the field.
- **Validator.** Reports the parser's diagnostics. The CLI's false "empty validity window" warning for unquoted
  dates goes away.
- **Bridge.** No change beyond the parser.
- **Migration.** `kcp validate` warns about each undeclared value. An author quotes or unquotes the value.

## 6. Alternatives considered

- **One coercion rule per type, like §4.1.1** ("coerce native dates back to strings"). Not chosen. The original
  text cannot be recovered after the loader has typed it: `1.10` has become `1.1` and `0.30` has become `0.3`
  (rule R2).
- **Require quotes, and reject an unquoted date or version.** Not chosen. It rejects manifests that are valid
  today, and §4.1.1 says a parser MUST NOT reject for this reason.
- **Type by the YAML 1.2 core schema in every implementation.** Not chosen. It fixes `language: no` and leaves
  `version: 1.10` a float.
- **Convert where the text allows it** (`"12"` to 12, a scalar to a list of one). Not chosen. `SPEC.md:150-151`
  already forbids coercion for booleans, and a silent conversion hides an author's mistake (rule R1).

- **Change E: define the reading and accept the file** (for a duplicate key, "the last wins"). Not chosen. A
  loader that has already dropped one of the two values cannot apply the rule, and a signed manifest that reads
  two ways is the harm; refusing is the one behaviour every loader can be made to have.
- **Change E: allow the merge key.** Not chosen. It is a YAML 1.1 type, the text requires YAML 1.2, and a 1.2
  loader reads `<<` as a field.
- **Change F: report the recovery as a warning.** Not chosen as the primary rule, because the upstream fixture
  `level2/invalid-circular-dependency` expects no warning. Proposal 20 (Change D) gives it as the alternative
  for cycles and names the fixture that would have to change.

## 7. Open questions

1. The integer grammar (decimal digits, no leading zero) is my proposal; the register leaves it open. Every
   integer field of the specification is a count or a size, so no sign is needed. Is a leading `+`, an underscore
   or an exponent to be accepted?
2. With field-by-field inheritance of `temporal` (`SPEC.md:3567`), does a unit's `valid_until: null` clear a root
   `valid_until`, or does "absent" mean the root value applies? Proposal 09 assumes the second.
3. Is a non-plain null (`"null"`, quoted) the string `null`? Under Change A it is.
4. Is a core tag on a value of another kind (`!!int "x"`) refused? Change E does not list it; under Change A the
   field's type decides and a core tag is ignored.
5. `not_for_strict: on` reads as undeclared and therefore `false` (the upstream fixture
   `value-semantics/boolean-coercion` requires it), although the field limits and the author meant `true`.
   Should the field be in the table of §2.2, so that a value that cannot be read is `true`? That needs the
   fixture changed.
