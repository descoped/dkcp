# 07. Required unit fields, defaulted filters, and an empty `units`

| | |
|---|---|
| Register ids | P4 |
| Priority | 1 |
| Sections of SPEC.md | §3 (example), §3.1, §4.1, §4.6, §7, §8, §15.2; the JSON Schema |
| Breaks a valid manifest | No. It only loosens |
| Breaks an implementation | The TypeScript CLI and bridge stop rejecting a unit without `audience`; the Python and Java validators accept a hub manifest without units |
| Adoption | Minor version |

## 1. Summary

§4.1 and §7 make five unit fields required. §8 tells parsers to supply defaults for two of them, the reference
parsers do so for one, and the specification's own query example has units without them. This proposal makes
three fields required (`id`, `path`, `intent`) and makes `scope` and `audience` optional filters with stated
defaults. It also lets a manifest that only federates or composes have no units of its own.

## 2. Problem

**§4.1 and §7: five required fields.**

`SPEC.md:1636-1637`

```text
| `scope` | REQUIRED | string | Breadth of applicability. One of: `global`, `project`, `module`. |
| `audience` | REQUIRED | list of strings | Who this unit is for. See §4.6. |
```

`SPEC.md:3699-3701`

```text
- The `project` field is absent or empty
- The `units` field is absent or empty
- A unit is missing its `id`, `path`, `intent`, `scope`, or `audience` field
```

**§8: defaults for two of the five.**

`SPEC.md:3734-3737`

```text
The manifest contains `project`, `units`, and for each unit: `id`, `path`, `intent`, `scope`,
and `audience`. A Level 1 manifest answers the question: "what knowledge exists, what does
each piece answer, and who is it for?" Parsers SHOULD supply default values when `scope` or
`audience` are absent (`scope` defaults to `global`; `audience` defaults to an empty list).
```

A field that a parser defaults when absent cannot also be a field whose absence rejects the manifest.

**The fixtures and the reference tools.**

- The upstream fixture for a missing `scope` cannot leave the field out. Its second line says: "Note: parsers
  default scope to "global" if absent, so we set it explicitly to empty"
  (`conformance/upstream/fixtures/level1/invalid-missing-scope.yaml`).
- A unit without `scope` is valid in all three reference validators. A unit without `audience` is rejected by the
  TypeScript CLI and is valid, with no warning, in the Python and Java validators
  (`docs/findings-inbox/interop.md`, P4).
- The two units of the worked example in §15.10.2 (`SPEC.md:4288-4301`) have neither `scope` nor `audience`. The
  CLI's `validate` calls that manifest invalid and the TypeScript bridge does not start on it; the Python and
  Java validators call it valid (same file, N5).
- The README's Level 1 names three fields: "Add `id`, `path`, and `intent` for your key pages" (`README.md:308`).

**Empty `units`.** §3.1 and §7 reject it:

`SPEC.md:228`

```text
| `units` | REQUIRED | list | Ordered list of knowledge unit declarations. MUST contain at least one unit. |
```

The upstream fixture `edge-cases/valid-empty-units` expects `valid: false`, and its note says "TypeScript treats it
as a warning. Conformance runners should accept either behaviour." The CLI reports the manifest valid with a
warning; the Python and Java validators report it invalid (`docs/findings-inbox/interop.md`, P4). A manifest that
only declares `manifests` (an organisation hub, §3.6) has no unit to list.

## 3. Proposed text

### Change A. §4.1

**Before** (`SPEC.md:1636-1637`):

```text
| `scope` | REQUIRED | string | Breadth of applicability. One of: `global`, `project`, `module`. |
| `audience` | REQUIRED | list of strings | Who this unit is for. See §4.6. |
```

**After:**

```text
| `scope` | OPTIONAL | string | Breadth of applicability. One of: `global`, `project`, `module`. Default: `global`. |
| `audience` | OPTIONAL | list of strings | Who this unit is for. See §4.6. Absent means every audience. |
```

### Change B. §4.6

Insert after `SPEC.md:2401`:

```text
A unit that declares no `audience` is for every audience: an `audience` filter in a query
(§15.2) does not exclude it. An `audience` that is present and empty (`[]`) matches no
audience filter and is a §7 warning; declare no `audience` to mean "every audience".
```

This is the pattern the specification already uses for `manifests[].context`: "Absent = valid in **all**
environments" (`SPEC.md:867`), and a present but empty list is a §7 warning (`SPEC.md:878-879`).

**Before** (`SPEC.md:4075`):

```text
| `audience` | `string` | absent | If set, only return units whose `audience` list includes this value. |
```

**After:**

```text
| `audience` | `string` | absent | If set, only return units whose `audience` list includes this value, and units that declare no `audience`. |
```

### Change C. §7

**Before** (`SPEC.md:3700-3701`):

```text
- The `units` field is absent or empty
- A unit is missing its `id`, `path`, `intent`, `scope`, or `audience` field
```

**After:**

```text
- The `units` field is absent or empty, unless `manifests` or `composition.includes` is present and not empty
- A unit is missing its `id`, `path`, or `intent` field
- A unit's `scope` is present and is empty or is not one of `global`, `project`, `module`
```

and one line is added to the warnings list of §7 (after `SPEC.md:3672`):

```text
- An `audience` that is present and empty
```

### Change D. §3.1 and the root example

**Before** (`SPEC.md:228`):

```text
| `units` | REQUIRED | list | Ordered list of knowledge unit declarations. MUST contain at least one unit. |
```

**After:**

```text
| `units` | REQUIRED, unless `manifests` or `composition.includes` is present and not empty | list | Ordered list of knowledge unit declarations. MUST contain at least one unit when it is required. |
```

**Before** (`SPEC.md:194`):

```text
units:                       # REQUIRED; list of knowledge units
```

**After:**

```text
units:                       # REQUIRED unless the manifest federates or composes (see §3.1)
```

### Change E. §8, Level 1

**Before** (`SPEC.md:3734-3737`):

```text
The manifest contains `project`, `units`, and for each unit: `id`, `path`, `intent`, `scope`,
and `audience`. A Level 1 manifest answers the question: "what knowledge exists, what does
each piece answer, and who is it for?" Parsers SHOULD supply default values when `scope` or
`audience` are absent (`scope` defaults to `global`; `audience` defaults to an empty list).
```

**After:**

```text
The manifest contains `project`, `units`, and for each unit: `id`, `path`, and `intent`. A
Level 1 manifest answers the question: "what knowledge exists and what does each piece
answer?" `scope` and `audience` are optional filters; §4.1 gives their defaults.
```

### Change F. The JSON Schema

In `schema/knowledge-schema.json`, the `required` list of a unit becomes `["id", "path", "intent"]`.

## 4. Conformance

- **Upstream fixtures that already agree.** `level1/invalid-missing-scope` (`scope: ""` is still an error),
  `level1/invalid-bad-scope-value`, `level1/invalid-missing-id`, `level1/invalid-missing-intent`,
  `level1/valid-minimal`, and `edge-cases/valid-empty-units` (a manifest with nothing but an empty `units` is
  still invalid). No upstream fixture changes verdict.
- **Proposed fixtures.** None exist for this proposal (`docs/findings-inbox/fixtures.md`: "P4 and P7 have no
  fixture here"). One proposed pair depends on it: `conformance/proposed/fixtures/scalar-typing/list-given-scalar`
  expects `valid: false` because `audience` is required today; with this proposal the expected result is valid
  with a warning.
- **Cases needed.**
  - A unit with `id`, `path` and `intent` only: valid, `scope` reads as `global`, no warning.
  - A unit without `audience` under a query with `audience: agent`: returned.
  - A unit with `audience: []`: valid with a warning; not returned under an `audience` filter.
  - A unit without `scope` under a query with `scope: module`: not returned; with `scope: global`: returned.
  - A manifest with `manifests` and no `units` field: valid.
  - A manifest with `composition.includes` and `units: []`: valid.
  - A manifest with `manifests: []` and `units: []`: invalid.

  The interop harness has inputs for three of these: `testdata/interop/validation/unit-without-scope.yaml`,
  `testdata/interop/validation/unit-without-audience.yaml` and `testdata/interop/validation/units-absent.yaml`.

## 5. Compatibility

- **Manifests.** No valid manifest becomes invalid. One case changes meaning in a query: a unit without
  `audience`. By `SPEC.md:3737` it has an empty list, which no audience filter includes; after Change B it passes
  every audience filter.
- **Parser and validator.** The CLI stops rejecting a unit without `audience`. The Python and Java validators
  accept a manifest that has `manifests` or `composition.includes` and no units. All three already default
  `scope`.
- **Bridge.** The TypeScript bridge starts on a manifest whose units have no `audience`, including the units of
  §15.10.2 as printed.
- **Schema.** The `required` list shrinks; no manifest starts to fail.
- **Migration.** None.

## 6. Alternatives considered

- **Five required fields and no defaults** (register option a). Not chosen. Every reference parser defaults
  `scope`, two of three accept a missing `audience`, and the specification's own example would stay invalid. The
  register's grounding: a required field is one the unit cannot work without (identity, location, what it
  answers); a filter has a natural absent value.
- **Keep the default "`audience` defaults to an empty list" of `SPEC.md:3737`** (my analysis). Not chosen. An empty list
  is included by no audience filter, so a unit whose author left the field out would be hidden from every
  filtered query.
- **Accept an empty `units` always, with a warning** (the CLI's behaviour). Not chosen. A manifest with no units,
  no federation and no composition describes nothing, and the upstream fixture expects it to be invalid.

## 7. Open questions

1. A unit without `scope` reads as `global`, so a query with `scope: module` excludes it. For `audience` the
   absent value means "no restriction". Should an absent `scope` also pass every scope filter? This proposal
   keeps `global`, because that is what `SPEC.md:3737` and all three parsers do today.
2. Is a hub manifest written with `units: []` or with no `units` field? Change C accepts both.
