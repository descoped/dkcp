# 25. Duplicate unit ids, and an id outside the pattern

| | |
|---|---|
| Register ids | P5 (rule R1) |
| Priority | 2 |
| Sections of SPEC.md | §4.2; §7 |
| Breaks a valid manifest | No |
| Breaks an implementation | Yes: the unit list a parser returns, and which unit a query tool finds for a duplicated id |
| Adoption | Minor version |

## 1. Summary

The text says a unit `id` "MUST be unique" and "MUST contain only" four kinds of character, and gives neither
rule a consequence in §4.2. §7 makes a duplicate a warning and says parsers "SHOULD use the first occurrence".
What "use" means is not said, and the reference tools give three different answers. This proposal defines the
recovery: the first unit with an id is the unit, and a later unit with the same id is not a unit of the manifest
for any consumer. A validator warns. It also states the consequence of an id outside the pattern.

## 2. Problem

`SPEC.md:1681-1682`

```text
The `id` MUST be unique within the manifest. It MUST contain only lowercase ASCII letters
(`a-z`), digits (`0-9`), hyphens (`-`), and dots (`.`). It MUST NOT be empty.
```

`SPEC.md:3678`

```text
- Duplicate `id` values (parsers SHOULD use the first occurrence)
```

**"Use the first occurrence" does not say where.** A parser returns a list of units; a query scores units; a
lookup by id returns one unit; `depends_on` refers to an id. For a manifest with two units `guide`, the first
with the trigger `alpha` and the second with `beta` (`docs/findings-inbox/interop.md`, P5;
`testdata/interop/queries/probe-duplicate-id`):

| Tool | Result |
|---|---|
| All three reference validators | valid, with a warning; the parsers keep both units in the list |
| Reference CLI, question `alpha beta` | both units are returned, under one id |
| Reference bridge, question `alpha` | no match; question `beta` matches. The last occurrence is the unit |

So the same manifest has two units in one tool and one unit in another, and the one unit is the first by the
text and the last in the bridge. A consumer that verifies `content_hash` or applies `access` per unit id then
checks one unit and serves another.

**The severity differs from the same rule elsewhere, without a stated reason.** A duplicate `id` in `task_types`
or `agents` rejects the manifest (`SPEC.md:3704`), and a duplicate `manifests[].id` is an error in the upstream
fixture `edge-cases/invalid-federation-duplicate-manifest-id`. A duplicate unit id is a warning.

**An id outside the pattern has no consequence at all.** It is in neither list of §7. A comment in the upstream
fixture `edge-cases/valid-unicode-ids` says it is a warning; the same pattern for `manifests[].id`
(`SPEC.md:755`) is an error in `edge-cases/invalid-federation-bad-manifest-id`. Two of the three reference
validators warn and the third says nothing (same record).

## 3. Proposed text

### Change A. §4.2, duplicates

Insert after `SPEC.md:1682`:

```text
**Duplicate ids.** When two or more units have the same `id`, the first in document order is
the unit with that id. A later unit with an `id` already used is **not a unit of the
manifest**: a parser MUST leave it out of the units it returns, and a consumer MUST NOT score
it, return it, count it, resolve a reference to it, or serve its content. A parser MAY keep
the entry for a tool that edits the file, apart from the units. A validator SHOULD warn and
name both positions.

A duplicate unit id is a warning and a duplicate `task_types[].id` or `agents[].id` is an
error (§7) because those entries grant authority: for them no recovery is safe. For a unit
the recovery above is.
```

**Before** (`SPEC.md:3678`):

```text
- Duplicate `id` values (parsers SHOULD use the first occurrence)
```

**After:**

```text
- Duplicate unit `id` values (the first occurrence is the unit; a later one is not a unit of the manifest, §4.2)
```

### Change B. §4.2, an id outside the pattern

Insert after the text of Change A:

```text
**An id outside the pattern.** A validator SHOULD warn about a unit `id` that is empty after
trimming or contains a character outside the set above. A parser MUST keep the unit and MUST
keep the `id` exactly as written: it MUST NOT change the case, trim, or normalise it. Ids are
compared byte for byte. An entry with no `id` or an empty `id` is missing a REQUIRED field
(§7) and is never the target of a reference.

Two fields hold a **qualified id**, `<prefix>:<id>`, which is outside the pattern by design:
`temporal.superseded_by` (§4.22) and the id of a unit taken from a `composition.includes`
source that declares `as` (§3.11). The colon is not allowed in a unit `id` as written.
```

and one entry is added to the list of warnings (`SPEC.md:3668-3693`):

```text
- A unit `id` with a character outside `a-z`, `0-9`, `-` and `.` (§4.2)
```

## 4. Conformance

- **Upstream fixtures.** No upstream fixture has two units with one id, so nothing upstream pins the unit count
  for this case. `edge-cases/valid-unicode-ids` stays valid.
- **Proposed fixtures that pin the new text**, in `conformance/proposed/fixtures/identifiers/`:

  | Pair | Pins |
  |---|---|
  | `duplicate-unit-id` | three entries, two with the id `alpha`: valid, a warning, `unit_count` 2, and unit 0 is the first `alpha` (marked open) |
  | `id-outside-pattern` | `API_Guide`: valid, a warning, the id kept as written (marked open) |
  | `superseded-by-qualified-id` | `policies:travel-2027` in `superseded_by` is kept as written and is not a malformed id |

- **Needed.** A query case: two units with one id and different triggers; expected: only the first is scored. A
  manifest where a later duplicate declares `access: public` and the first `access: restricted`; expected: the
  unit is restricted.

## 5. Compatibility

- **Manifests.** None changes validity. A manifest with a duplicate id has one unit fewer for every consumer;
  today the number depends on the tool.
- **Parser.** Leaves the later unit out of the unit list. The three reference parsers keep it today.
- **Validator.** No new diagnostic for duplicates. One warning for an id outside the pattern, which two of the
  three reference validators already give.
- **Bridge and CLI.** The reference CLI returns both units and the reference bridge keeps the last; both would
  keep the first.
- **Migration.** An author renames one of the two units.

## 6. Alternatives considered

- **A duplicate unit id is a validation error** (the register's first recommendation for P5). Not chosen as the
  rule, for two reasons. `SPEC.md:3678` says warning, and every reference validator and every manifest that has
  the mistake today is valid; and an error does not remove the need for the recovery, because a consumer that
  does not validate still reads the file. With the recovery defined, the manifest means one thing whether or
  not anyone validated it. A validator with a strict mode can report the warning as an error.
- **The last occurrence wins.** Not chosen: the text says first, and the alias rule uses the same order ("the
  **first declared** (units in document order, then aliases in list order) wins", `SPEC.md:1718-1719`).
- **Keep both units in the list and use the first only in lookups** (what the reference parsers do). Not chosen:
  a query that scores the list returns two units with one id, and every per-unit rule then has to say which of
  the two it means.
- **An id outside the pattern is an error**, as it is for `manifests[].id`. Not chosen: the upstream fixture
  `edge-cases/valid-unicode-ids` expects a valid manifest.

## 7. Open questions

1. Should a duplicate unit id be an error in a later major version? The cost is manifests that are valid today.
2. Should a unit `id` start with a letter or digit, as an alias must (`SPEC.md:1709-1713`)? The register
   proposes it; `.hidden` and `-x` are valid ids today.
3. After composition, is a duplicate between a local unit and an included unit the same case? §3.11 has its own
   rules for `prefix` and overrides; this proposal covers one manifest's own `units` list.
