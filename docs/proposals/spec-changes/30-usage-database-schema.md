# 30. The usage database: one schema file, and the text of §17 that it needs

| | |
|---|---|
| Register ids | O1, U1 to U6, U15 |
| Priority | 1 (O1, as raised on the branch `usage/log`; 2 on `main`) |
| Sections of SPEC.md | §17; RFC-0017 (DDL and bridge requirements) |
| Breaks a valid manifest | No. §17 is not about manifests |
| Breaks an implementation | Yes, for a writer of `~/.kcp/usage.db`: one table shape, a version rule, one timestamp form |
| Adoption | Minor version |

## 1. Summary

§17 names five tables in `~/.kcp/usage.db` and lists their columns in prose. It has no types, no keys and no
reference to a schema file. Several programs write the same file, so the shape of a user's database depends on
which program created it. The full proposal is a schema file with a version rule, a JSON form of every event and
examples; it lives in its own directory, [`docs/proposals/usage-schema/`](../usage-schema/README.md). This file
states the changes to the text of §17 that the schema needs, in the form of the other proposals.

At the time of writing, `docs/proposals/usage-schema/` and the register entries U1 to U15 are on the branch
`usage/log` of this repository and not yet on `main`. The citations below were checked against that branch and
against the tag.

## 2. Problem

`SPEC.md:4862-4864`

```text
Promoted from [RFC-0017](./RFC-0017-Observability-Hooks.md). A local-first observability
convention: bridges and renderers MAY record events to a well-known SQLite database at
`~/.kcp/usage.db` (WAL mode required; writes MUST never block serving). `kcp stats` reads it.
```

`SPEC.md:4868-4876`

```text
- **`usage_events`** — bridge query traffic and the runtime-depth procedural lifecycle. Columns:
  `timestamp`, `event_type` (`search` | `get_unit` | `inject` | `skill_selected` |
  `plan_formed` | `conclusion` | `action_trace` | `verdict_emitted`), `project`, `query`,
  `unit_id`, `result_count`, `token_estimate`, `manifest_token_total`, `correlation_id` (the
  W3C Trace Context `traceparent` that stitches one procedural run's events into a single trace;
  reuses `trust.audit.require_trace_context`, §3.2). Defined in RFC-0017 §"Event schema". The
  five lifecycle events (`skill_selected` → `verdict_emitted`) are the observable counterpart of
  a `kind: skill` unit (§4.3a). This data remains **local-only**: implementations MUST NOT
  transmit usage events to external services without explicit user consent.
```

**No definition a writer can execute (O1).** The RFCs that §17 was promoted from have DDL for three of the five
tables: `usage_events` (`RFC-0017:68-86`), and `render_events` and `quarantine_events` (in RFC-0018 §8, from
`RFC-0018:626`). `grant_request_events` has a typed column list without keys (from `RFC-0026:293`).
`prohibited_attempt_events` has the prose of `SPEC.md:4891-4904` and nothing else. The columns behind "the four
stats counters" (`SPEC.md:4878`) are named only in §16 (`SPEC.md:4720-4721`).

**The texts disagree on the columns of `usage_events` (U3).** §17 lists nine columns and has `correlation_id`.
RFC-0017's DDL has eleven: the nine, `id`, and `session_id` (`RFC-0017:79`), which §17 does not list.

**The texts disagree on the event types (U4).** §17 lists eight (`SPEC.md:4869-4870`). RFC-0018 calls the list
closed with three:

`RFC-0018:620-621`

```text
RFC-0017's `usage_events` table has a closed column set and a closed
`event_type` enum (`search | get_unit | inject`); render events do not fit
```

The findings of the usage log record a ninth type, `filter`, that programs of the same organisation write and
read and that no text has (`docs/findings-inbox/usage.md`, U4).

**The version number identifies nothing (U2).**

`RFC-0017:165`

```text
- SHOULD set `PRAGMA user_version = 1` to support future schema migrations
```

The sentence does not say what shape version 1 is, what a writer does when it finds another number, or that a
writer reads the number before it sets it. The usage findings record that version 1 and version 0 each name two
different table shapes in files in use (`docs/findings-inbox/usage.md`, U1 and U2): each writer runs
`CREATE TABLE IF NOT EXISTS`, so the first one to run decides the shape and the others keep it.

**Timestamps have no form (U5).** The DDL types `timestamp` as `TEXT`. Every reader selects a period by comparing
strings. String order is time order only when every writer uses one form of one width.

**The name of the fifth table (U6).** The text says `prohibited_attempt_events`. The usage findings record that
the only code that stores such events uses another table name and other column names
(`docs/findings-inbox/usage.md`, U6). No DDL for the table of the text exists.

**"WAL mode required" is not enough for writers that start together (U15).** Several writers can open the file
at the same moment, also before it exists. Measured for this implementation: SQLite refuses
`PRAGMA journal_mode = WAL` at once, whatever the busy timeout, when another connection holds the write lock; one
of six openers was refused after about a millisecond with a five second timeout.

## 3. Proposed text

### Change A. §17 refers to a schema file

**Before** (`SPEC.md:4862-4864`):

```text
Promoted from [RFC-0017](./RFC-0017-Observability-Hooks.md). A local-first observability
convention: bridges and renderers MAY record events to a well-known SQLite database at
`~/.kcp/usage.db` (WAL mode required; writes MUST never block serving). `kcp stats` reads it.
```

**After:**

```text
Promoted from [RFC-0017](./RFC-0017-Observability-Hooks.md). A local-first observability
convention: bridges and renderers MAY record events to a well-known SQLite database at
`~/.kcp/usage.db`. `kcp stats` reads it.

The tables, columns, types, keys and indexes are defined by the file `schema/usage-schema.sql`
in this repository. That file is normative; the lists below describe it. A writer MUST create
every table of the schema, not only the tables it writes.

**Version.** `PRAGMA user_version` is the schema version, and version 2 is that file. A
writer MUST read the version before it writes:

- a version greater than the one the writer knows: the writer MUST NOT write and MUST NOT
  change the file;
- a lower version: the writer adds what is missing (tables, nullable columns, indexes) and
  sets the version, in one transaction, and MUST NOT rewrite or delete a row.

**Opening.** The database is in WAL mode. Several writers may open the file at the same
moment, also before it exists. A writer MUST repeat a refused opening for a bounded time,
MUST create or migrate the schema in one transaction that takes the write lock when it
begins and reads the version again inside it, and MUST NOT delete the file because opening
it failed. Writes MUST never block serving: a writer that cannot write drops the event.

**Timestamps** are UTC in the form `YYYY-MM-DDTHH:MM:SS.sssZ`, always with three fractional
digits, so that string order is time order. A reader MUST accept zero to nine fractional
digits.
```

### Change B. The columns and the event types of `usage_events`

**Before** (`SPEC.md:4868-4876`):

```text
- **`usage_events`** — bridge query traffic and the runtime-depth procedural lifecycle. Columns:
  `timestamp`, `event_type` (`search` | `get_unit` | `inject` | `skill_selected` |
  `plan_formed` | `conclusion` | `action_trace` | `verdict_emitted`), `project`, `query`,
  `unit_id`, `result_count`, `token_estimate`, `manifest_token_total`, `correlation_id` (the
  W3C Trace Context `traceparent` that stitches one procedural run's events into a single trace;
  reuses `trust.audit.require_trace_context`, §3.2). Defined in RFC-0017 §"Event schema". The
  five lifecycle events (`skill_selected` → `verdict_emitted`) are the observable counterpart of
  a `kind: skill` unit (§4.3a). This data remains **local-only**: implementations MUST NOT
  transmit usage events to external services without explicit user consent.
```

**After:**

```text
- **`usage_events`** — bridge query traffic and the runtime-depth procedural lifecycle. Columns:
  `id`, `timestamp`, `event_type` (`search` | `get_unit` | `inject` | `filter` |
  `skill_selected` | `plan_formed` | `conclusion` | `action_trace` | `verdict_emitted`),
  `project`, `query`, `unit_id`, `result_count`, `token_estimate`, `manifest_token_total`,
  `correlation_id` (the W3C Trace Context `traceparent` that stitches one procedural run's
  events into a single trace; reuses `trust.audit.require_trace_context`, §3.2), `session_id`
  (an opaque session identifier). The five lifecycle events are `skill_selected`,
  `plan_formed`, `conclusion`, `action_trace` and `verdict_emitted`, in the order a run emits
  them; they are the observable counterpart of a `kind: skill` unit (§4.3a). This data
  remains **local-only**: implementations MUST NOT transmit usage events to external services
  without explicit user consent.
```

In `SPEC.md:4878`, "and the four stats counters" becomes "and the four counters `fields_in`, `fields_rendered`,
`fields_dropped`, `fields_quarantined` (§16.3)". In the entry for `grant_request_events` (`SPEC.md:4883`) the
column list starts with "`row_id` (the row's key), ", because `id` is the request's id there and repeats.

In RFC-0018, the sentence at `RFC-0018:620-621` gets a note that §17 has since added event types.

### Change C. The event as JSON, for every table

§17 defines a JSON form for one table:

`SPEC.md:4906-4909`

```text
  Where transmission **is** consented (e.g. a dashboard `/trace` sink), the wire format is a
  JSON object with `kind: "prohibited_attempt"` and the same field names — the canonical
  example lives at `conformance/fixtures/observability/prohibited-attempt.json`, and an
  emitter and an ingester are conformant when that fixture round-trips between them.
```

Add after it:

```text
The same holds for every table. An event is a JSON object with `kind` (`usage`, `render`,
`grant_request` or `prohibited_attempt`) and the column names of its table, without the row
id; a value that is not set is `null`. `schema/usage-event.schema.json` defines the object.
An implementation without SQLite MAY keep the log as JSON Lines, one object per line.
```

## 4. Conformance

- **Upstream fixtures.** `conformance/upstream/fixtures/observability/prohibited-attempt.json` is the one fixture
  for §17. It keeps its meaning; the usage proposal states that it satisfies the proposed JSON Schema.
- **Proposed material**, in `docs/proposals/usage-schema/` (on the branch `usage/log`):

  | File | What it is |
  |---|---|
  | `usage-schema.sql` | the DDL: five tables, their indexes, `PRAGMA user_version = 2` |
  | `usage-event.schema.json` | JSON Schema of one event as a JSON object |
  | `examples.jsonl` | one line per kind of event |

  The register says these move to `conformance/proposed/observability/` when the proposal is accepted.
- **Needed.** A database in each shape found in use, with the expected result of a migration; a file with a
  newer version (the writer refuses and changes nothing); the numbers `kcp stats` reports for a given set of
  rows, with the order among equal counts defined (register U9).

## 5. Compatibility

- **Manifests, parser, validator.** No change.
- **Writers.** A writer creates all five tables, reads the version before it sets it, and writes one timestamp
  form. A file that an older writer created keeps its rows and gains what is missing.
- **Readers.** `kcp stats` at the tag reads a database written with the proposed schema; the usage findings
  record 18 runs with equal numbers.
- **Migration.** Done by the writer, in one transaction, when it opens an older file.

## 6. Alternatives considered

- **Keep the prose and add types to it.** Not chosen: a column list in a sentence cannot be run, and the
  difference between the sentence and each writer's DDL is how the shapes drifted apart.
- **Keep `user_version = 1` and define it now.** Not chosen: files with version 1 exist in two shapes, so the
  number cannot be given one meaning afterwards. A new number can.
- **Rename the table of the text to the name the storing code uses** (U6). Left open; see question 1.
- **JSON first, SQLite as one store for it.** This is the direction of the usage proposal (its section 4) and of
  Change C. The DDL stays normative for the file `usage.db`, because readers query it with SQL.

## 7. Open questions

1. The name and the columns of the prohibited-attempt table: those of the text, or those of the code that stores
   such events today? The usage proposal takes the text's.
2. Where does the schema file live: `schema/` beside `knowledge-schema.json`, or with RFC-0017?
3. Should §17 say who may read the file (its mode) and how long events are kept? The usage proposal sets a file
   mode for a new database and has no retention rule (register U11). Not part of this file.
4. `token_estimate` has two descriptions in RFC-0017 (register U12). The usage proposal takes the declared hint.
