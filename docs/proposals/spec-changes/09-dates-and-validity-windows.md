# 09. Dates, datetimes and what a validity bound means

| | |
|---|---|
| Register ids | Q7; T9 (the null `valid_from` point); M9, M10; V12 |
| Priority | 2 |
| Sections of SPEC.md | §4.1.1; §4.22; §15.2; §15.7; §15.12; §15.13; §3.6; C18 |
| Breaks a valid manifest | A bound that is not an RFC 3339 date or datetime makes its unit never active |
| Breaks an implementation | Yes: the reference tools compare bounds as strings |
| Adoption | Minor version |

## 1. Summary

The temporal fields are "ISO 8601 date or datetime", the filter is written as `valid_from <= today`, and nothing
says how a date compares with a datetime. This proposal fixes the grammar (RFC 3339), says that a date means a
whole UTC day and a datetime means an instant, and defines "active" as one test: the validity window and the
evaluation time intersect. It also defines the age used for staleness, which the text calls "semver date
comparison".

## 2. Problem

**The grammar is "ISO 8601".**

`SPEC.md:3544-3545`

```text
| `valid_from` | OPTIONAL | ISO 8601 date or datetime | When the knowledge became true in the real world. If absent, the knowledge is treated as valid from an unbounded past. |
| `valid_until` | OPTIONAL | ISO 8601 date or datetime | When the knowledge ceases to be true in the real world. If absent, the knowledge is treated as valid indefinitely. |
```

ISO 8601 includes week dates, ordinal dates, basic format without separators and local time without an offset.
RFC-0010 names two forms (`RFC-0010:148-149`: "`YYYY-MM-DD`" and "`YYYY-MM-DDTHH:MM:SSZ`") and that sentence was
not carried into the specification.

**The filter compares a bound with "today", and omits a null `valid_from`.**

`SPEC.md:3556-3561`

```text
- Bridges that implement temporal evaluation MUST filter at query time:
  `valid_from <= today AND (valid_until IS NULL OR valid_until >= today)`.
  Temporal filtering is applied after `not_for` filtering and before the top-N cut (§15.4).
- `valid_from` and `valid_until` are **inclusive** boundaries — a unit is active for any
  evaluation date `d` where `valid_from <= d <= valid_until` (this is exactly what the
  query-time filter above encodes). A date-granularity value covers the whole named day.
```

`valid_from <= today` is false or undefined when `valid_from` is absent, although the field table says an absent
`valid_from` means "an unbounded past" (`SPEC.md:3544`). §15.13 has the null case (`SPEC.md:4445`).

The last sentence, "A date-granularity value covers the whole named day", is the only statement about granularity.
It does not say how a date `as_of` compares with a datetime bound, and RFC-0010 recommends the opposite reading
in its open question 6:

`RFC-0010:515-516`

```text
[...] Recommendation:
treat all date-only values as UTC midnight unless a timezone offset is explicitly appended.
```

Under "UTC midnight", `valid_until: 2026-06-30` ends at 00:00 on 30 June and the unit is not active during that
day. Under "the whole named day" it is active until the day ends.

**"Today" has a time zone in one section only.** §3.6 says "Today" MUST be computed in UTC (`SPEC.md:809-810`).
§4.22, §15.7 and §15.12 use "today" without a zone.

**`as_of` is a date in one place and a date or datetime in another.**

`SPEC.md:4440`

```text
#### `as_of` (ISO 8601 date, default: current date)
```

The request table also types it "ISO 8601 date" (`SPEC.md:4084`). C18 says "a valid ISO-8601 date/datetime"
(`SPEC.md:4780`).

**Staleness.**

`SPEC.md:4181`

```text
- `(today − validated_date) > max_age_days` (using semver date comparison).
```

There is no "semver date comparison"; semantic versioning does not define dates. The unit of the subtraction is
not stated.

**The reference tools compare the strings.** With `valid_from: 2026-06-01T12:00:00Z` and `as_of: 2026-06-01` the
unit is excluded on its first day, because the shorter string sorts first
(`docs/findings-inbox/interop.md`, Q7; `testdata/interop/queries/probe-temporal-date-datetime`). C18 (f) forbids
exactly this for federation: "rather than comparing it lexically" (`SPEC.md:4780-4781`).

**`as_of` has two types and "today" has no time zone.** The request table types `as_of` as "ISO 8601 date"
(`SPEC.md:4084`); C18 (f) requires "a valid ISO-8601 date/datetime" (`SPEC.md:4780`). The conflict rule depends
on the day:

`SPEC.md:4463-4465`

```text
If both `as_of` (a date other than today) and `include_all_temporal: true` are
present in the same request, the bridge MUST return an error with code
`temporal_query_conflict`. It MUST NOT silently ignore either parameter.
```

"Today" needs a time zone, and only C18 (a) names one, for federation: "today **in UTC**"
(`SPEC.md:4774-4775`). Two bridges in two time zones answer the same request differently for some hours of each
day (register M9, M10).

**A root `superseded_by` makes a unit supersede itself.** Root-level `temporal` "provides defaults"
(`SPEC.md:3567`), field by field. A root `temporal.superseded_by: alpha` is then inherited by every unit that
declares none, and by `alpha` itself (register V12).

## 3. Proposed text

### Change A. One grammar, in §4.1.1

Insert after `SPEC.md:1665`:

```text
**Date and datetime values.** Wherever this specification says "date", the value is an
RFC 3339 `full-date` (`2026-06-30`). Wherever it says "date or datetime", the value is a
`full-date` or an RFC 3339 `date-time` with upper-case `T` and a time offset (`Z` or
`+hh:mm`): `2026-06-30T08:00:00Z`. No other ISO 8601 form is valid: no week date, no ordinal
date, no local time without an offset, no space in place of `T`, no leap second.

- A **date** names the whole UTC day: from 00:00:00 inclusive to 00:00:00 of the next day
  exclusive.
- A **datetime** names one instant.
- **Today** is the current UTC date.

Values are compared as times, never as strings.
```

### Change B. The temporal field table

**Before** (`SPEC.md:3544-3545`):

```text
| `valid_from` | OPTIONAL | ISO 8601 date or datetime | When the knowledge became true in the real world. If absent, the knowledge is treated as valid from an unbounded past. |
| `valid_until` | OPTIONAL | ISO 8601 date or datetime | When the knowledge ceases to be true in the real world. If absent, the knowledge is treated as valid indefinitely. |
```

**After:**

```text
| `valid_from` | OPTIONAL | date or datetime (§4.1.1) | When the knowledge became true in the real world. A date means the start of that UTC day. If absent, the knowledge is treated as valid from an unbounded past. |
| `valid_until` | OPTIONAL | date or datetime (§4.1.1) | When the knowledge ceases to be true in the real world. A date means the end of that UTC day. If absent, the knowledge is treated as valid indefinitely. |
```

### Change C. The filter rule

**Before** (`SPEC.md:3556-3561`):

```text
- Bridges that implement temporal evaluation MUST filter at query time:
  `valid_from <= today AND (valid_until IS NULL OR valid_until >= today)`.
  Temporal filtering is applied after `not_for` filtering and before the top-N cut (§15.4).
- `valid_from` and `valid_until` are **inclusive** boundaries — a unit is active for any
  evaluation date `d` where `valid_from <= d <= valid_until` (this is exactly what the
  query-time filter above encodes). A date-granularity value covers the whole named day.
```

**After:**

```text
- A unit's **validity window** runs from `valid_from` to `valid_until`, both inclusive. An
  absent bound is unbounded. The **evaluation time** is `as_of` (§15.13) if set, else today;
  it is a whole UTC day when it is a date and one instant when it is a datetime.
- A unit is **active** if and only if its validity window and the evaluation time have at
  least one instant in common. So a unit with `valid_until: 2026-06-30` is active on all of
  30 June, and a unit with `valid_from: 2026-06-01T12:00:00Z` is active for the evaluation
  date `2026-06-01`.
- A window whose `valid_until` is earlier than its `valid_from` is empty: the unit is never
  active.
- A bound that is not a valid date or datetime (§4.1.1) makes the unit never active, and a
  validator MUST report it as an error on the unit. It MUST NOT be compared as a string.
- Bridges that implement temporal evaluation MUST exclude units that are not active at query
  time (§15.12).
```

The sentence about the position of the temporal filter (`SPEC.md:3558`) moves to §15.12; proposal 13 covers the
order.

### Change D. §15.12

**Before** (`SPEC.md:4419-4424`):

```text
A unit is **temporally excluded** when both of the following hold:

- The unit (or its root-level default) declares a `temporal` block.
- At least one of: `valid_from > today` (not yet valid) or `valid_until < today` (expired).

Units without a `temporal` block are **not** excluded — absence means "always valid".
```

**After:**

```text
A unit is **temporally excluded** when it is not active (§4.22) at the evaluation time. The
unit's `temporal` fields are its own, and field by field the root-level default where the
unit declares none.

Units with no `valid_from` and no `valid_until` are **not** excluded — absence means "always
valid".
```

### Change E. `as_of`

**Before** (`SPEC.md:4440-4446`):

```text
#### `as_of` (ISO 8601 date, default: current date)

When `as_of` is set, a unit is **temporally included** if and only if:

- The unit has no `temporal` block, **or**
- `valid_from` is null **or** `valid_from ≤ as_of`, **and**
- `valid_until` is null **or** `valid_until ≥ as_of`
```

**After:**

```text
#### `as_of` (date or datetime, default: today)

When `as_of` is set, it is the evaluation time: a unit is **temporally included** if and only
if it is active (§4.22) at `as_of`. A date `as_of` is the whole UTC day; a datetime `as_of`
is one instant.

A bridge MUST reject a request whose `as_of` is not a valid date or datetime (§4.1.1), with
the error code `invalid_as_of`. It MUST NOT fall back to today.
```

and in the conflict rule (`SPEC.md:4463`) "a date other than today" becomes "a value other than today's UTC
date". An `as_of` that is a datetime is always a value other than today's date, also when its instant is today.

In the request table (`SPEC.md:4084`) the type "ISO 8601 date" becomes "date or datetime" and the default becomes
"today (UTC)". In §3.6 (`SPEC.md:811-813`) the three lines that restate the comparison become "A sub-manifest is
*temporally included* iff it is active (§4.22) at the effective date."

### Change F. Root-level `superseded_by`

**Before** (`SPEC.md:3567`):

```text
- Root-level `temporal` provides defaults. Unit-level overrides are field-by-field (not block-level).
```

**After:**

```text
- Root-level `temporal` provides defaults for `valid_from`, `valid_until` and `recorded_at`.
  Unit-level overrides are field-by-field (not block-level). `superseded_by` is not
  inherited: a unit is superseded only by a `superseded_by` of its own. A root-level
  `temporal.superseded_by` has no effect, and a validator SHOULD warn about it.
```

### Change G. Staleness

**Before** (`SPEC.md:4181`):

```text
- `(today − validated_date) > max_age_days` (using semver date comparison).
```

**After:**

```text
- The age of the unit is greater than `max_age_days`. The **age** is the number of whole UTC
  calendar days from `validated` to the evaluation date: 0 on the day of validation, 1 on the
  next day.
```

and, after `SPEC.md:4184`:

```text
A `validated` value that is present and is not a valid date is an error on the unit; under
`exclude_stale: true` the unit is excluded.
```

## 4. Conformance

- **Upstream fixtures that already agree.** The pairs in `conformance/upstream/fixtures/level3/` that declare
  `temporal` blocks test validity only and keep their verdict. No upstream fixture evaluates a window.
- **Proposed vectors that pin the new text.**
  - `conformance/proposed/vectors/temporal-window.json` (43 vectors). Among them:
    `date-as-of-against-datetime-from-same-day` and `date-as-of-against-datetime-until-same-day` (a date `as_of`
    against a datetime bound), `last-day` and `instant-late-on-end-date` (a date bound covers its whole day),
    `offset-as-of-is-next-utc-day` (offsets are converted to UTC), `empty-window-datetimes-same-day` (the test is
    one intersection, not two comparisons), `datetime-without-offset`, `space-separator`, `lower-case-t-and-z`,
    `leap-second` and `not-iso-8601` (the grammar), `invalid-as-of`.
  - `conformance/proposed/vectors/temporal-staleness.json` (16 vectors): `age-equals-max`, `age-one-over-max`,
    `evaluation-offset-is-next-utc-day`, `validated-in-the-future`, `absent-validated`, `invalid-validated`.
  - Query cases in `conformance/proposed/query/`: `temporal-boundary-valid-from`, `temporal-boundary-valid-until`,
    `temporal-date-as-of-datetime-valid-from`, `temporal-date-as-of-datetime-valid-until`,
    `temporal-as-of-datetime`, `temporal-datetime-offset-utc`, `temporal-valid-from-absent`,
    `temporal-valid-from-explicit-null`, `temporal-root-default-field-by-field`, `filter-stale`,
    `filter-stale-no-policy`.
- **Would change verdict.** None upstream.
- **Needed.** A request with a datetime `as_of` of today and `include_all_temporal: true` (the conflict); the
  same with a date `as_of` equal to today's UTC date (no conflict), which needs a harness that sets the clock;
  a manifest with a root `temporal.superseded_by` (Change F).

## 5. Compatibility

- **Manifests that change meaning.**
  - A unit whose bound is a datetime, queried with a date: active on the day of the bound. The reference tools
    exclude it on that day today.
  - A unit whose bound is not in the grammar of Change A (a datetime without an offset, a space separator, a
    week date): never active, with an error. Today such a bound is compared as a string, with a result that
    depends on the characters.
  - Unquoted dates are covered by proposal 05.
- **Parser.** Exposes the bounds as strings, as now.
- **Validator.** Checks the grammar. The warning for an empty window (`SPEC.md:3573`) compares times, not strings.
- **Bridge.** Parses bounds and `as_of`, evaluates in UTC, and returns an error for an invalid `as_of`. This
  implementation's MCP server does so (register M9, M10). Change F: this implementation inherits the root
  `superseded_by` today and reports the result as `temporal_superseded_cycle` (register V12); it would stop
  inheriting it.
- **Migration.** A datetime without an offset gets `Z` appended if UTC was meant.

## 6. Alternatives considered

- **A date bound is UTC midnight** (RFC-0010 open question 6). Not chosen. `SPEC.md:3559-3561` says the bounds
  are inclusive and a date "covers the whole named day"; under the midnight reading a unit with
  `valid_until: 2026-06-30` would stop being active as that day begins.
- **Two comparisons, `valid_from <= as_of` and `valid_until >= as_of`, each with a date widened to a day.** Not
  chosen. The register records why (Q7): an empty window whose two datetime bounds both fall inside the `as_of`
  day passes both comparisons. One intersection test does not have that case.
- **Dates only; no datetime bounds.** Not chosen. RFC-0010 requires both forms (`RFC-0010:149`) and gives the
  maintenance window as the use (`RFC-0010:478-480`).
- **The manifest author's local day.** Not chosen. §3.6 and C18 already require UTC so that two implementations
  agree at a time zone boundary (`SPEC.md:809-810`).
- **An invalid bound means "no bound"** (my analysis). Not chosen. An invalid `valid_until` would make an expired
  unit valid indefinitely (rule R3).

## 7. Open questions

1. Should an invalid bound reject the manifest instead of making one unit inactive? This proposal keeps the
   manifest, because one bad date should not take down the other units.
2. `updated`, `validated` and `recorded_at`: the first two "MUST" be `YYYY-MM-DD` (`SPEC.md:1664-1665`) and
   `recorded_at` is "date or datetime" (`SPEC.md:3546`). Is a datetime in `validated` an error or accepted?
3. Is a fractional second allowed in a datetime? RFC 3339 allows it; the proposed vectors accept it.
4. Change F: should a root `temporal.superseded_by` be an error instead of a warning? §4.22 lists the field
   for a unit and §3.6 for a `manifests[]` entry; the text gives it no meaning at the root.
5. Is a datetime `as_of` without an offset an error or UTC? Change A makes it an error, as it does for a bound.

## Corrections to the register

- **Q7 says an invalid `validated` "counts as stale".** That goes against `SPEC.md:1081` only in appearance:
  line 1081 covers an absent `validated`. The proposal keeps both: absent is never stale; present and invalid is
  an error and is excluded under `exclude_stale`.
