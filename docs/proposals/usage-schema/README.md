# Proposal: one schema for the KCP usage log

**For:** finding O1 in [`docs/spec-findings.md`](../../spec-findings.md) ("The usage database has no schema in the
spec"). **Against:** `Cantara/knowledge-context-protocol` at tag `v0.34.0`; `SPEC.md:n` and `RFC-0017:n` are lines
at that tag. The evidence for every statement about upstream code is in
[`docs/findings-inbox/usage.md`](../../findings-inbox/usage.md).

SPEC.md §17 names five tables in `~/.kcp/usage.db` and lists their columns in prose. It has no DDL. Three upstream
programs create the database today, each with its own `CREATE TABLE IF NOT EXISTS`, so the shape of a user's file
depends on which program ran first. This proposal is one schema file, a version rule that makes `user_version`
mean something, and the same events as JSON for an implementation without SQLite.

| File | What it is |
|---|---|
| [`usage-schema.sql`](usage-schema.sql) | The DDL: five tables, thirteen indexes, `PRAGMA user_version = 2`. |
| [`usage-event.schema.json`](usage-event.schema.json) | JSON Schema (2020-12) of one event as a JSON object. |
| [`examples.jsonl`](examples.jsonl) | One line per kind of event; the tests validate them against the schema. |

dkcp implements the proposal: its recorder runs `usage-schema.sql` as it stands (a test compares `sqlite_master`
of the two), and upstream's `kcp stats` at `v0.34.0` reads the result
([transcript](../../../cmd/dkcp/internal/usage/testdata/upstream/transcript.txt)).

## 1. The file

- **Path.** `~/.kcp/usage.db`. `KCP_USAGE_DB` names another file (RFC-0017:91). No upstream program reads that
  variable today; dkcp does, in the recorder's default and in `dkcp stats`.
- **Format.** SQLite 3 in WAL journal mode, so that a reader does not block the writer (SPEC.md:4864).
- **Access.** A writer creates the file with mode `0600` and its directory with `0700`. The spec says the data is
  local-only but nothing about who on the machine can read it; upstream's writers leave the mode to the umask,
  usually `0644`. A writer does not change the mode of a file or directory that exists. Windows has no permission
  bits; there the file inherits the access list of the user's profile directory.
- **Text** is UTF-8.
- **Timestamps** are UTC in the fixed form `YYYY-MM-DDTHH:MM:SS.sssZ`: 24 characters, always three fractional
  digits. Every reader compares timestamps as strings (`timestamp >= ?`), and string order is time order only when
  the width is fixed. JavaScript's `Date.toISOString()`, which `kcp stats` uses for the start of its period,
  produces exactly this form. A reader accepts zero to nine fractional digits, because files in use contain them.
- **Writes never block a request** (SPEC.md:4864). The proposal adds what follows from that: a writer that cannot
  write drops the event and counts the drop; it does not queue without bound and does not fail the request.
- **Several programs open the file, also at the same moment and also before it exists.** Section 2.1 says what a
  writer must do then; "set WAL mode" alone loses writers.

## 2. The version

`PRAGMA user_version` is the schema version. **Version 2 is this file.** What it promises a reader: every table,
column and index of `usage-schema.sql` exists.

| `user_version` | What it identifies today |
|---|---|
| 0 | Nothing. `kcp-commands` and `kcp-dashboard` never set it, and create different tables (8 and 10 columns in `usage_events`). |
| 1 | Nothing. RFC-0017:165 asks for it with an 11-column table; the Java bridge sets it with a 10-column table (no `correlation_id`), and sets it again on every start, whatever the value was. |
| 2 | This file. |

Rules for a writer:

1. **Newer version: do not write.** If `user_version` is greater than the version the writer knows, it refuses with
   an error and changes nothing, not even the journal mode.
2. **Older version: migrate in one transaction.** Add what is missing (tables, nullable columns, indexes), set
   `user_version`, commit. Never rewrite or delete a row. A table that another writer created keeps its looser
   form: `kcp-dashboard`'s `usage_events` has no `id` column (SQLite's `rowid` serves) and no `NOT NULL`. So
   `NOT NULL` in this file is a promise by writers of version 2; a reader tolerates `NULL` in a migrated file, as
   `kcp-dashboard` already does with `COALESCE`.
3. **All tables at once.** A writer creates every table of its version, not only the one it writes. Upstream creates
   tables lazily, one per component; then one number cannot say which tables exist, and `kcp stats` stops with
   "no such table" on a file that only the grant logger has touched.
4. **A later change that only adds** a nullable column or an index does not need a new number if readers select
   columns by name; anything else gets version 3.

Until upstream's Java bridge stops setting version 1 unconditionally, a file that both it and a version-2 writer
use goes back to 1 when the bridge starts and to 2 when the other writer opens it. The migration finds nothing to
add, so this costs one transaction and loses nothing.

### 2.1 Opening a file that others are opening

A user's editor can start several servers at once, each a writer of the same file, and on a new machine the file
does not exist yet. Three rules make that safe. Each one answers a defect that was measured (finding U15).

1. **Expect "busy" from `PRAGMA journal_mode=WAL` without any wait, and try again for a bounded time.** A busy
   timeout makes SQLite wait for a lock, with one exception: a statement that has read the file and then finds the
   write lock taken is refused at once (`SQLITE_BUSY`), because two connections in that position would wait for
   each other. Changing a file to WAL mode is such a statement: it reads the file header, then changes it. Writers
   that start together all read "not WAL"; one changes the mode and the others are refused within a millisecond,
   whatever their timeout. The first read after another program's crash is refused the same way. Every step of
   the opening (read the version, set WAL, create or migrate the schema) is safe to repeat, so the writer repeats
   the opening until it succeeds or its timeout has passed.
2. **Create or migrate the schema in one transaction that takes the write lock when it begins**
   (`BEGIN IMMEDIATE`), and read `user_version` again inside it. That lock is waited for. The writer that comes
   second finds the version set and adds nothing. A writer that is stopped halfway leaves no partial schema.
3. **Never delete the file because opening it failed**, also not a file the writer created a moment ago. Another
   program may have opened it since; on a system where an open file can be deleted, that program then writes its
   events to a file without a name, and gets no error. An empty file is a valid database with version 0, and the
   next writer completes it.

In hashed mode (section 6) the salt file has the same problem and a simpler answer: write it under a temporary
name and link it to its name, which fails when the name exists. The file is complete from the moment it has its
name, and every writer reads the winner's salt. On a file system without hard links (FAT, some network shares) a
writer creates the file under its name, exclusively, and writes it then; a reader must not take a file that is
still being written for a short salt. So a salt file is hex digits followed by a line end, and a reader waits a
bounded time for the line end.

## 3. The tables

`W` = written by, `R` = read by, at the versions named in the findings file. "Nobody" means no code in the upstream
repositories creates or reads the table.

### 3.1 `usage_events`: what a server served, and the steps of a procedural run

W: the Java bridge `kcp-mcp` (`search`, `get_unit`), `kcp-commands` (`inject`, `filter`), `kcp-dashboard serve`
(`inject`, `filter`), dkcp (`search`, `get_unit`). R: `kcp stats`, `kcp-dashboard`, `dkcp stats`.

| Column | Type | Null | Meaning |
|---|---|---|---|
| `id` | INTEGER PRIMARY KEY AUTOINCREMENT | no | Row id. Absent in a table that `kcp-dashboard` created; `rowid` is the same number. |
| `timestamp` | TEXT | no | When the event happened (section 1). |
| `event_type` | TEXT | no | One of the nine values below. |
| `project` | TEXT | no | The manifest's `project`. For `inject` and `filter`: the name of the working directory. Upstream's writers store `unknown` when they have none. |
| `query` | TEXT | yes | `search` only: the query text, or `hmac-sha256:` and 64 hex digits (section 6). |
| `unit_id` | TEXT | yes | `get_unit`: the canonical id of the unit returned, after alias resolution. `inject`, `filter`: the command manifest's key. Lifecycle events: the skill's id. |
| `result_count` | INTEGER | yes | `search` only: the number of results returned. 0 is a search that found nothing; `kcp-dashboard` counts searches with a count above 0 as successful. |
| `token_estimate` | INTEGER | yes | `get_unit`: the unit's declared `hints.token_estimate`, NULL when it declares none. `inject`: `max(1, characters / 4)` of the injected text. |
| `manifest_token_total` | INTEGER | yes | `search`, `get_unit`: the sum of `hints.token_estimate` over all units of the manifest. |
| `correlation_id` | TEXT | yes | A W3C Trace Context `traceparent`. All events of one procedural run share it. |
| `session_id` | TEXT | yes | An opaque session identifier. `kcp-dashboard` groups `inject` events by it. |

**`event_type`.** SPEC.md:4869 lists eight values. The spec's "five lifecycle events" (SPEC.md:4874) are five of
those eight, named in RFC-0017:115: `skill_selected`, `plan_formed`, `conclusion`, `action_trace`,
`verdict_emitted`, in the order a run emits them. The other three are `search`, `get_unit` and `inject`. A ninth,
`filter`, is written by `kcp-commands` and `kcp-dashboard` and counted by `kcp-dashboard`, and is in no spec text;
the proposal adds it to the list. No code in the Cantara organisation writes the five lifecycle events yet.

**Tokens saved** is the one derived number: for a `get_unit` row with both numbers present,
`manifest_token_total - token_estimate` (RFC-0017:138).

**Where the texts disagree.**

- `session_id` is in RFC-0017's table and DDL and in every writer's table, and missing from SPEC.md:4868-4873.
  It stays.
- `correlation_id` is in SPEC.md and RFC-0017 and in no writer's table.
- RFC-0017:60 describes `token_estimate` as "chars / 4" of the fetched content; RFC-0017:144 and the Java bridge
  use the declared estimate and NULL. The proposal follows the second, because the saving is defined against
  declared estimates on both sides of the subtraction.
- RFC-0018:620 calls the `event_type` list closed with three values; §17 has eight.

**Indexes.** The four of RFC-0017's DDL, with its names: `idx_usage_timestamp`, `idx_usage_project`,
`idx_usage_unit_id`, `idx_usage_correlation_id`. Every reader query starts from `timestamp >= ?`, and each is
answered through one of them (a test checks the query plans). An index on `(event_type, timestamp)` would serve
the readers better and was in an earlier draft. It is left out for a measured reason: it changes the query plan of
upstream's "top units" query, and with the plan the order among units with equal counts, which that query does not
define (section 7). `kcp-commands` creates `idx_usage_type` on `event_type` alone, which has the same effect.

### 3.2 `render_events`: one row per render (§16)

W: `dkcp render --usage-log`. R: `dkcp stats`, which counts the rows. The DDL is RFC-0018:626-640 unchanged.

| Column | Type | Null | Meaning |
|---|---|---|---|
| `id` | INTEGER PRIMARY KEY AUTOINCREMENT | no | Row id; `quarantine_events.render_event_id` refers to it. |
| `timestamp` | TEXT | no | When the render ran. |
| `source_path` | TEXT | no | The manifest that was rendered, by the name in the render output (`source.path`). |
| `source_sha256` | TEXT | no | SHA-256 of the manifest's bytes. |
| `origin` | TEXT | yes | The origin string of RFC-0018 §4.1; NULL when it is unknown. |
| `tier` | TEXT | no | `trusted`, `known`, `unsigned` or `failed`. |
| `pinned` | INTEGER | no, default 0 | 1 when the origin is pinned in the allowlist. |
| `renderer_version` | TEXT | no | The version of the renderer. |
| `lint_rules` | TEXT | no | The lint rule set, as the render output records it (`render.lint_rules`, SPEC.md:4709). |
| `fields_in` | INTEGER | no | Leaf fields in the source. At the tier `failed` nothing is rendered, and the four counters are 0. |
| `fields_rendered` | INTEGER | no | Leaf fields passed to the output. |
| `fields_dropped` | INTEGER | no | Leaf fields dropped. |
| `fields_quarantined` | INTEGER | no | Leaf fields held for review. |

The spec's **"four stats counters"** (SPEC.md:4878) are the last four columns. They are the `stats` block of the
render output, and `fields_in = fields_rendered + fields_dropped + fields_quarantined` (SPEC.md:4721).

### 3.3 `quarantine_events`: one row per quarantined field

W: `dkcp render --usage-log`, at most 1,000 rows for one render. R: nobody. The DDL is RFC-0018:642-648 unchanged,
plus an index on `render_event_id`, the column every query on this table joins on.

| Column | Type | Null | Meaning |
|---|---|---|---|
| `id` | INTEGER PRIMARY KEY AUTOINCREMENT | no | Row id. |
| `render_event_id` | INTEGER | no | The render (`render_events.id`). SQLite enforces the reference only on a connection with `PRAGMA foreign_keys = ON`. |
| `field_path` | TEXT | no | The field, for example `units[1].intent`. |
| `reason` | TEXT | no | Why it was quarantined, for example `imperative_mood`. |
| `original_sha256` | TEXT | no | SHA-256 of the field's original value. |

### 3.4 `grant_request_events`: one row per state transition of a grant request (§3.14)

W: the Java bridge's `GrantRequestLogger`, which nothing calls yet. R: `kcp stats --json`, `dkcp stats --json`.
The DDL is the Java bridge's.

| Column | Type | Null | Meaning |
|---|---|---|---|
| `row_id` | INTEGER PRIMARY KEY AUTOINCREMENT | no | Row id. Not in SPEC.md's column list. |
| `id` | TEXT | no | The grant request's id. Rows that share it are one request's history. |
| `timestamp` | TEXT | no | When this transition happened. |
| `event_type` | TEXT | no | `created`, `granted`, `denied` or `expired`. |
| `trigger` | TEXT | yes | `requires_approval`, `insufficient_authority_level` or `confidence_below_threshold`; NULL on resolution rows. |
| `task_type_ref` | TEXT | yes | The task type the request concerns. |
| `agent_ref` | TEXT | yes | The agent that raised it. |
| `binding_source_refs` | TEXT | yes | A JSON array of strings, for `insufficient_authority_level`. |
| `current_effective_level` | TEXT | yes | The level in force when the request was raised. |
| `requested_level` | TEXT | yes | The level asked for. |
| `grantor_role` | TEXT | yes | The role that may resolve it. |
| `resolved_by` | TEXT | yes | Who resolved it, on `granted` and `denied` rows. |
| `correlation_id` | TEXT | yes | A `traceparent`. |

In this table `id` is not the row's key, unlike in the other four; the row's key is `row_id`, which the spec does
not mention. A reader that assumes `id` is unique per row is wrong here.

### 3.5 `prohibited_attempt_events`: one row per refused attempt (§4.3a, §4.3b)

W: nobody under this name. R: nobody under this name. `kcp-dashboard serve` stores the same events in a table named
`prohibited_attempts` with the columns `ts`, `playbook` and `step`, a `session_id`, `project`, `manifest` and
`ingested_at` that the spec does not list, and a uniqueness rule over
`(session_id, ts, playbook, step, token, dimension)`. No DDL for the spec's table exists anywhere; this one is
written from SPEC.md:4891-4904.

| Column | Type | Null | Meaning |
|---|---|---|---|
| `id` | INTEGER PRIMARY KEY AUTOINCREMENT | no | Row id. |
| `timestamp` | TEXT | no | When the attempt was refused. |
| `unit_id` | TEXT | no | The skill whose enactment was refused. |
| `playbook_id` | TEXT | yes | The playbook, when the refusal happened inside one. |
| `step_id` | TEXT | yes | The step of the playbook. |
| `dimension` | TEXT | no | `tools`, `paths` or `capabilities`. |
| `token` | TEXT | no | The tool, path or capability that was requested. |
| `matched_pattern` | TEXT | no | The `deny` entry that matched; differs from `token` when a path glob matched. |
| `binding_source` | TEXT | no | `skill`, `playbook` or `both`. |
| `acknowledged_by` | TEXT | yes | Who acknowledged the notification. Acknowledgement never enacts. |
| `correlation_id` | TEXT | yes | A `traceparent`. |

The index `idx_prohibited_signal` on `(unit_id, dimension, token)` is the grouping the spec calls "the governance
signal this table exists for" (SPEC.md:4902).

### 3.6 Tables in the file that the spec does not have

`kcp-dashboard serve` also creates `decision_traces` and `trace_units` in `usage.db`. They are outside §17 and
outside this proposal. A writer that migrates a file leaves them alone.

## 4. The event as JSON

An implementation in a language without a bundled SQLite can keep the same log as JSON Lines: a UTF-8 text file
with one JSON object per line, appended. [`usage-event.schema.json`](usage-event.schema.json) defines the object.

- `kind` names the table: `usage`, `render`, `grant_request`, `prohibited_attempt`.
- The other keys are the table's column names, without the row id. Every key is present; a value that is not set is
  `null`.
- A `render` object carries its quarantined fields in a `quarantined` array, which replaces `render_event_id`.
- `binding_source_refs` is a JSON array, not a string that contains one. `pinned` is a boolean.

This generalises what §17 already does for one table: SPEC.md:4906 defines the wire format of a prohibited attempt
as "a JSON object with `kind: "prohibited_attempt"` and the same field names", with a fixture. That fixture
(`conformance/fixtures/observability/prohibited-attempt.json`) satisfies the schema here; a test checks it. Its
timestamp has no fractional digits, which is why the schema accepts zero to nine and only asks writers for three.

The suggested file is `~/.kcp/usage.jsonl`. It is not `~/.kcp/events.jsonl`, which `kcp-commands` already writes
with another content (SPEC.md:5180).

## 5. What a reader reports

`kcp stats` is "the reference consumer" (RFC-0017:171). Its numbers are stated here so that a second reader can
produce them. For a period that starts at `since` (inclusive), optionally one `project`:

| Number | Definition |
|---|---|
| `total_searches` | rows with `event_type = 'search'` |
| `total_gets` | rows with `event_type = 'get_unit'` |
| `total_events` | all rows, of every type |
| `tokens_saved` | sum of `manifest_token_total - token_estimate` over `get_unit` rows where both are present |
| `top_units` | per `unit_id` of the `get_unit` rows: the count, and its part of `tokens_saved`; the ten highest counts |
| `top_queries` | per `query` of the `search` rows that have one: the count; the ten highest counts |
| `projects` | the distinct `project` values, sorted |
| `grant_requests.requests` | distinct `id` in `grant_request_events` in the period; not filtered by project |
| `grant_requests.granted`, `denied`, `expired` | rows with that `event_type` |
| `grant_requests.pending` | `requests - granted - denied - expired` |
| `grant_requests.by_trigger` | distinct `id` per `trigger` |

Three things the reference reader leaves open, and what the proposal says:

1. **Order among equal counts.** Upstream's queries sort by the count only, so the order among ties, and which of
   them the limit of ten keeps, is whatever SQLite's query plan gives. It changes with the indexes of the file:
   the same rows give two different top-ten lists with and without an index that starts with `event_type`
   (measured; see the findings). **Proposed:** sort by count descending, then by the id, query or trigger in ascending byte order.
2. **A missing table** is a database with no such events, not an error.
3. **One snapshot.** A reader takes all numbers in one read transaction, so that they agree while a writer runs.
4. **Bounds.** Any program may have written the file, so a reader bounds what it reads: the number of entries of
   every list (also `projects` and `by_trigger`, which have no limit upstream) and the length of every text value.
   The cut is at a defined place, the first entries in the list's order, and the reader says which lists it cut.
   dkcp keeps 1000 entries and 4096 characters and names the lists in a `truncated` key, which is absent when
   nothing was cut.
5. **A locked file** is waited for, for a bounded time, and then reported as busy, which is another answer than
   "not a usage database". A writer in WAL mode never locks a reader out; a file that is not in WAL mode can be
   locked whole.
6. **Printing.** A stored value is data from outside. A reader that prints one to a terminal escapes what a
   terminal acts on: bytes that are not valid UTF-8, control characters, and the characters that reorder text.

Vectors for the timestamp form, the reader's comparison, the order among equal counts and the `correlation_id`
are in [`conformance/proposed/vectors/usage/`](../../../conformance/proposed/vectors/README.md).

## 6. Privacy: what is stored

The log is off unless the user turns it on. When it is on, each row holds a time, the manifest's project name, the
unit id, counts and token numbers, and, for a search, the query.

| Mode | `query` holds | A reader of the file learns |
|---|---|---|
| text (default when on) | the query, cut to 2048 bytes at a character boundary | what was asked |
| hashed | `hmac-sha256:` and the 64 hex digits of HMAC-SHA-256(salt, query bytes) | how often the same query came back, not its text |

In hashed mode the salt is 32 random bytes in the file `<database>.salt`, created with mode `0600` on first use,
or a value the caller supplies. The file holds the salt as hex digits and ends with a line end. The hash is of the whole query, exactly as given: no case folding and no trimming,
as text mode counts exact strings too. The hash keeps the text out of the database and of backups of it. It does
not protect against someone who holds both the database and the salt: they can test guesses. Unit ids and project
names are stored as they are in both modes; they come from the manifest, not from the user.

There is no retention rule in the spec and none here: the file grows until the user deletes it.

## 7. What this asks of the spec

1. Put the DDL in the repository as a file, and have §17 refer to it.
2. Define `user_version` by the rules of section 2, and have the Java bridge stop setting it to 1 unconditionally.
   Say how a writer opens a file that other writers are opening (section 2.1).
3. Add `session_id` to §17's column list and `filter` to its event types; name `row_id` in
   `grant_request_events`; name the four counters and the five lifecycle events where §17 mentions them.
4. Fix the timestamp form, and the file mode.
5. Define the event as JSON for all five tables, as §17 does for one.
6. Define the reader's numbers and the order among ties.
7. Decide the name of the prohibited-attempt table: the spec's, or `kcp-dashboard`'s.
