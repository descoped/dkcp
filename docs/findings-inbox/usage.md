# Findings inbox: the usage log

What building the usage log (`cmd/dkcp/internal/usage`, `dkcp stats`) showed about finding O1 in
[`docs/spec-findings.md`](../spec-findings.md) and about SPEC.md §17. The proposal that follows from it is in
[`docs/proposals/usage-schema/`](../proposals/usage-schema/README.md).

**Sources, all read and none changed.** `SPEC.md:n`, `RFC-0017:n`, `RFC-0018:n`, `RFC-0026:n` and paths under
`bridge/` and `cli/` are `Cantara/knowledge-context-protocol` at tag `v0.34.0`. `kcp-commands:` is
`Cantara/kcp-commands` at `08ae2c7`, file `java/src/main/java/com/cantara/kcp/commands/UsageLogger.java`.
`kcp-dashboard:` is `Cantara/kcp-dashboard` at `306388e` (its tags stop at `v0.32.1`). Java paths are shortened:
`UsageLogger.java` and `GrantRequestLogger.java` are in `bridge/java/src/main/java/no/cantara/kcp/mcp/`.

"Measured" means run here: upstream's CLI built from the tag (`@cantara.no/kcp` 0.34.0, better-sqlite3 13.0.3,
SQLite 3.53.4) against databases in a temporary `HOME`, or the `sqlite3` 3.54.0 command line on a copy.

## 1. Finding O1: confirmed, with corrections

**Confirmed.** §17 (SPEC.md:4860-4913) gives table names and column names in prose, no types, keys or indexes,
and no reference to a DDL file. Of upstream's three bridges only the Java one writes the database; the TypeScript
and Python bridges contain no SQLite code. `kcp stats` tells the user "Use kcp-mcp v0.15.0+ to start collecting"
(`cli/src/stats.ts:35`, `:39`), and `kcp-mcp` is the name of all three.

**Corrections to the finding's evidence.**

| O1 says | What the sources say |
|---|---|
| The spec gives no column types | True of SPEC.md. The RFCs it was promoted from have DDL for three of the five tables: `usage_events` (RFC-0017:68-86), `render_events` and `quarantine_events` (RFC-0018:626-651). RFC-0026:293-306 has a typed column list for `grant_request_events` without keys. Only `prohibited_attempt_events` has no DDL anywhere. |
| "The four stats counters" are not named (`:4878`) | Not named in §17. They are `fields_in`, `fields_rendered`, `fields_dropped`, `fields_quarantined`: SPEC.md:4721 (§16) and RFC-0018:636-639. |
| "five lifecycle events" appear in a list of eight (`:4874`) | The text is consistent: the list at SPEC.md:4869-4870 has three request events and five lifecycle events, and SPEC.md:4874 marks the five by their first and last. They are named one by one only in RFC-0017:115. |
| Only the Java bridge writes the database | Only it in the spec repository. Two more upstream programs write the same file: `kcp-commands` and `kcp-dashboard serve`. This is what makes the missing schema a defect and not a gap; see U1. |

## 2. What O1 missed

### U1. Three writers create three different `usage_events` tables (priority 1)

Each writer runs its own `CREATE TABLE IF NOT EXISTS`, so the first one to run decides the shape of the file, and
the others silently keep it.

| | RFC-0017:68-86 | Java bridge `UsageLogger.java:78-96` | `kcp-commands:90-105` | `kcp-dashboard: serve.go:85-94` |
|---|---|---|---|---|
| columns | 11 | 10 | 10 | 8 |
| `id` | yes | yes | yes | **no** |
| `correlation_id` | yes | **no** | **no** | **no** |
| `session_id` | yes | yes (never written) | yes | **no** |
| `NOT NULL` | timestamp, event_type, project | same | timestamp, event_type (**project nullable**) | **none** |
| indexes | timestamp, project, unit_id, correlation_id | timestamp, project, unit_id | timestamp, **event_type** | **none** |
| `user_version` | 1 | 1 | not set | not set |
| WAL | SHOULD | set | set | **not set** |

Consequences, each following from the table:

- `kcp-dashboard` reads `session_id` (`db.go:203-235`), which its own writer's table does not have. `kcp-commands`
  knows the problem and adds the column on every start, ignoring the error (`kcp-commands:106-109`).
- On a table created by `kcp-dashboard`, the Java bridge's inserts still work (they name eight columns that
  exist) and `kcp-commands`' work after it has added `session_id`, but nothing has `NOT NULL` or an index.
- `kcp-dashboard` reads with the data source name `mode=ro&_journal_mode=WAL` (`db.go:90`). With the driver it
  pins (modernc.org/sqlite v1.62.0, which interprets `_journal_mode` since v1.55.0) that open fails on a file that
  is not already in WAL mode, and its own writer does not set WAL (`serve.go:81`). Checked here with v1.64.0 of the
  driver ("attempt to write a readonly database"); the dashboard itself was not run.

**Resolution in dkcp.** One schema file. Opening an existing file adds what is missing in one transaction and never
rewrites a row (R1: the recovery is defined). Tests migrate a database in each of the three forms
(`testdata/legacy/`). **Proposed spec change:** proposal sections 2 and 3.1.

### U2. `user_version` identifies nothing (priority 1)

RFC-0017:165 asks writers to set version 1 "to support future schema migrations", and RFC-0017:232 leaves the
migration path open. In the code: the Java bridge sets 1 for a 10-column table, RFC-0017's version 1 has 11
columns, and the other two writers leave 0 for two more shapes. The Java bridge runs `PRAGMA user_version=1` on
every start without reading the value (`UsageLogger.java:77`), so it would also reset a higher version. No reader
checks the version. Tables are created lazily, one per component (`GrantRequestLogger.java:102`, RFC-0018:623), so
even a correct number could not say which tables exist.

**Resolution in dkcp.** The proposal file is version 2, the first number with one meaning. dkcp refuses to write
to a file with a version above 2 (code `usage_schema_newer`, nothing changed, tested) and migrates 0 and 1. It
creates all five tables. **Open:** until the Java bridge reads the version before it sets it, a shared file goes
back to 1 whenever the bridge starts; dkcp's next open sets 2 again and adds nothing.

### U3. `correlation_id` exists in no writer; `session_id` is missing from the spec (priority 2)

SPEC.md:4871 and RFC-0017:62 define `correlation_id` (v0.26) and RFC-0017:85 indexes it. No writer creates or
writes the column (U1). `session_id` is the reverse: in RFC-0017:63 and :79 and in two writers, read by
`kcp-dashboard`, and absent from SPEC.md:4868-4873. **Resolution in dkcp:** both columns, as RFC-0017's DDL has
them. `correlation_id` is stored only when it is a version-00 `traceparent`; anything else is refused with
`usage_event_invalid`, since the value comes from a client.

### U4. An event type that is not in the spec, and a spec text that calls the list closed (priority 2)

`filter` is written by `kcp-commands:74` and `kcp-dashboard: serve.go:124` and counted by `kcp-dashboard`
(`db.go:113`, `:171`). SPEC.md:4869 and RFC-0017:55 list eight types without it. RFC-0018:620 says the list is
"closed" with three values, which §17's eight already contradict. Nothing writes the five lifecycle events: a code
search of the Cantara organisation finds `skill_selected` only in SPEC.md and RFC-0017. **Resolution in dkcp:**
the recorder accepts the eight and `filter`; the JSON Schema lists nine. `total_events` counts every type, as
upstream's does.

### U5. Four timestamp forms, compared as strings (priority 2)

| Writer | Form | Source |
|---|---|---|
| RFC-0017:54 example | `2026-03-27T14:30:00Z` | |
| Java bridge, `kcp-commands` | `Instant.toString()`: 0, 3, 6 or 9 fractional digits | `UsageLogger.java:115`, `kcp-commands:128` |
| `kcp-dashboard serve` | whole seconds | `serve.go:114`, `:126` |
| conformance fixture | whole seconds | `conformance/fixtures/observability/prohibited-attempt.json` |

Every reader filters with `timestamp >= ?` on text: `kcp stats` against `toISOString()`, three digits
(`cli/src/stats.ts:59`, `:70`); `kcp-dashboard` against whole seconds (`db.go:96`). Text order is time order only
at one width: `"…T10:00:00Z" > "…T10:00:00.500Z"` because `Z` sorts after `.`, so a whole-second event up to a
second older than the start of the period is counted, and `ORDER BY timestamp` (`db_events.go:30`) misplaces it.
The error is at most one second, at the edge of the period. **Resolution in dkcp:** writes
`YYYY-MM-DDTHH:MM:SS.sssZ` always (a test checks string order against time order); reads any of the forms. The
JSON Schema accepts zero to nine digits because the fixture has none.

### U6. The prohibited-attempt table has two names and two column sets, and no writer for the spec's (priority 2)

SPEC.md:4891 names `prohibited_attempt_events` with `timestamp`, `playbook_id`, `step_id`. The only code that
stores these events, `kcp-dashboard: trace.go:135-151`, uses the table `prohibited_attempts` with `ts`, `playbook`,
`step`, four columns the spec does not have (`session_id`, `project`, `manifest`, `ingested_at`) and a uniqueness
rule; `db_trace.go:170` reads that name. Its ingest accepts the spec's JSON names and the older ones
(`trace.go:55-88`). The same file holds `decision_traces` and `trace_units` (`trace.go:94-120`), which §17 does not
mention. **Resolution in dkcp:** the proposal file defines the spec's table from the spec's column list; dkcp
creates it and writes nothing to it. **For upstream to decide:** which name stands.

### U7. `grant_request_events`: `id` is not the key (priority 3)

In four tables `id` is the row id. In this one `id` is the request's id and repeats, and the row id is `row_id`
(`GrantRequestLogger.java:104-105`), a column SPEC.md:4883-4888 does not list. RFC-0026:293-306 has no key at all.

### U8. `kcp stats` stops on a database it is required to handle (priority 2)

RFC-0017:207: "`kcp stats` MUST handle a missing or empty database gracefully (no crash, helpful message)."
Measured: on an empty file, and on a file that holds only `grant_request_events` (what `GrantRequestLogger` creates
when it runs first), it prints `Fatal: no such table: usage_events` and exits 1. The grant table is guarded
(`cli/src/stats.ts:115-117`); `usage_events` is not. **Resolution in dkcp:** a missing table counts as no events
(tested with both files).

### U9. The order of the top lists is undefined and changes with the indexes (priority 2)

The "top units", "top queries" and trigger queries sort by the count only (`cli/src/stats.ts:91`, `:102`, `:138`;
the same in `kcp-dashboard: db.go:173`, `:191`). Among equal counts SQLite returns whatever the query plan gives,
and with `LIMIT 10` that also decides which entries are listed. Measured on one set of rows (the `recorder`
database of the comparison, top units, 30 days):

| Indexes of the file | Plan | Units with one fetch, as listed |
|---|---|---|
| RFC-0017's four (the Java bridge's three behave the same) | walk `idx_usage_unit_id` | `a-unit-id-…`, `blåbær-🫐`, `rounds-down-1150`, `rounds-up-1250`: ascending |
| plus an index on `event_type`, as `kcp-commands` creates, or on `(event_type, timestamp)` | that index, then a temporary B-tree for the grouping | `unit-z`, `single-unit-06`, `-05`, `-04`: descending, and other units |

So upstream's reader lists different units for the same events depending on which upstream writer created the
file. A flag changes it too: with `--project` the plan reads through `idx_usage_project`, and on the same file
the units come out descending (run `recorder-beta-json` of the comparison). Top queries have no index to walk and
come out descending in every case.

**Resolution in dkcp.** `dkcp stats` sorts by count, then by id, query or trigger in ascending byte order. The
proposal's schema has exactly RFC-0017's four indexes; a fifth on `(event_type, timestamp)` was removed when this
was measured, so that upstream's reader behaves on a dkcp-written file as on a Java-written one.
**Proposed spec change:** state the second sort key.

### U10. Smaller differences between `kcp stats` and its RFC (priority 3)

- `--project` does not filter the grant numbers (`cli/src/stats.ts:128-130`); the table has no project column.
- `pending` is `requests - granted - denied - expired` (`:157`). A request created before the period and resolved
  inside it gives 1 request and 1 resolution, pending 0, which is right by luck; a request that was denied and
  then granted, a history `GrantRequestLogger.java:19-20` names as a reason for the table's shape, gives -1.
- `--days 0` and `--days x` silently become 30 (`cli/src/cli.ts:217`). dkcp refuses them (exit 2).
- The period is `days` calendar days in local time (`cli/src/stats.ts:57-58`), not `days × 24h`. dkcp does the
  same for `--days`.
- Colour codes are written even when the output is not a terminal (`:19-22`). dkcp writes none.
- A stored query is what a client sent, and the spec does not say how a reader prints one. dkcp writes control
  characters as `\xNN` in the text output (tested); JSON escapes them itself.
- The path is fixed to `~/.kcp/usage.db` (`:17`). RFC-0017:91 promises `KCP_USAGE_DB` "or bridge flag"; no upstream
  program reads the variable (`UsageLogger.java:26`, `kcp-dashboard: main.go:28`). dkcp reads it and has `--db`.
- The numbers come from six statements without a transaction, so they can disagree while a bridge writes. dkcp
  reads in one snapshot (tested during writes).
- The text output does not show the grant numbers at all; only `--json` does.
- A `NULL` project would be listed as `null` in `projects` (`:106-109`); `kcp-commands`' table allows it. dkcp and
  `kcp-dashboard` (`db.go:249`) leave it out.

### U11. "Local-only" data in a world-readable file (priority 2)

SPEC.md:4875 and RFC-0017:150-153 forbid sending the data off the machine and argue that queries are "the same
strings already visible in the user's MCP tool-call logs". Nothing says who on the machine may read the file. The
writers create the directory and the file with the process's default mode (`UsageLogger.java:73`, `:130`), usually
`0755` and `0644`, and nothing ever deletes a row. **Resolution in dkcp:** the log is off by default (D13); new
file `0600`, new directory `0700` (tested, with the WAL files); an option stores queries as a keyed hash.
**Proposed spec change:** state the mode; say whether a writer may store a hash; consider a retention rule.

### U12. `token_estimate` has two definitions (priority 3)

RFC-0017:60: "Token estimate of the fetched/injected content (chars / 4)". RFC-0017:144-146 and the Java bridge
(`KcpServer.java:893-898`): the unit's declared `hints.token_estimate`, NULL when absent. The second is what makes
"tokens saved" a subtraction of like from like. dkcp's recorder stores what the caller gives; the caller should
give the declared value. `chars / 4` is right only for `inject` (RFC-0017:110).

### U13. What the Java bridge records, for the server to match

- `search`: project of the primary manifest, the query, the number of results returned after the cut to five, the
  manifest total (`KcpServer.java:758`, `:813`).
- `get_unit`: only after the content was read successfully, with the canonical unit id after alias resolution
  (`KcpServer.java:838-841`, `:898`). Refusals (not found, outside the validity window, attestation required) are
  not recorded.
- A missing project becomes `unknown` (`UsageLogger.java:117`). dkcp refuses an event without a project.
- Errors are swallowed and the work is handed to the common pool without a bound (`UsageLogger.java:42-47`). "Never
  block" holds; nothing counts what was lost. dkcp's queue is bounded and counts drops and failed writes.

### U14. Two of the five tables exist nowhere

`render_events` and `quarantine_events` are normative since v0.16 and no code creates them. Upstream records this
itself (`CHANGELOG.md:515`, `docs/PARITY.md:134`), and that RFC-0026 justified a third table by "mirroring" a
pattern that was never built (`docs/PARITY.md:127`). Not new; listed so that "five tables" is read correctly: two
are written, one has a writer nobody calls, two are text. dkcp writes both since `dkcp render --usage-log`.

### U15. Writers that start together: SQLite refuses one at once, and the spec only says "WAL" (priority 2)

SPEC.md:4864 requires WAL mode and RFC-0017:163 gives the statement, `PRAGMA journal_mode=WAL`. Neither says that
several writers open the file, and what the statement does then.

**Measured** (modernc.org/sqlite 1.64.0, on macOS). Six connections with a busy timeout of five seconds run the
statement on a new file at the same moment: one of them gets `database is locked (SQLITE_BUSY)` after about one
millisecond. With one connection holding the write lock (`BEGIN IMMEDIATE`) on a file that is not in WAL mode, the
statement fails in under 10 ms with a busy timeout of 30 seconds, every time
(`TestOpenWaitsForAWriterOfAFileNotInWALMode` is that case). The cause is SQLite's rule against deadlock: a
statement that has read the file and then finds the write lock taken is not made to wait, and changing the
journal mode reads the header before it writes it. A plain reader does not cause it; SQLite waits for readers.

**Upstream** (read, not run). Every writer runs the statement when it starts (`UsageLogger.java:76`,
`GrantRequestLogger.java:101`, `kcp-commands:88`). In the Java bridge a failure there is swallowed with the event
(`UsageLogger.java:46`, `:64`) and `initialized` stays false (`:98` is not reached), so the bridge tries again at
the next event: the first event of the writer that lost is gone, and nothing counts it.

**In dkcp, first version.** The recorder failed to open (`usage_database_unusable`) for the writer that lost,
about one run in four of the test with six writers. It also had a second defect that this exposed: a writer whose
opening failed removed the database file if it had created it. Another writer had opened the file by then, kept
writing to a file without a name, and reported every event as written.

**Resolution in dkcp.** The opening is repeated while SQLite answers "busy", for the busy timeout, then fails with
the code `usage_database_busy`; the schema is created in one `BEGIN IMMEDIATE` transaction; a failed opening
never removes the file. Tests: six writers in one process (200 runs under the race detector), eight separate
processes on a missing file, an empty file, a file of `kcp-dashboard` not in WAL mode and a file of the Java
bridge, and the two locked-file cases. **Proposed spec change:** proposal section 2.1.

## 3. The compatibility check

Recorded in `cmd/dkcp/internal/usage/testdata/upstream/` (`transcript.txt`, one `.stdout` file per run, the script
that makes them). Upstream's `kcp stats` at `v0.34.0` read:

- a database written by dkcp's recorder from 59 events (twelve runs: 30, 365 and 36500 days, two single projects
  and one day, each as JSON and as text);
- a database in the Java bridge's form, before and after dkcp's migration (four runs);
- a database in `kcp-dashboard`'s form (two runs).

In all 18 runs every number equals `dkcp stats`. Eight runs are byte-identical (the text after removing
upstream's colour codes). The other ten differ only in the order among equal counts (U9): in `top_queries` in
six, in `top_units` in the two runs with `--project beta`, in `by_trigger` in two.
`TestStatsMatchesRecordedUpstreamOutput` repeats the comparison without Node, with the recording time as its
clock: byte for byte in the eight, and in the ten every number, the count at each position of each list, and that
each entry upstream lists is in dkcp's full ranking with the same numbers.

**Not done: the Java bridge was not built or run.** Its dependencies (the MCP SDK, sqlite-jdbc 3.55.0.0,
`kcp-parser` 0.34.0) are not in the local Maven repository, and this task may only download from the npm registry.
The Java-form database is built from the bridge's own `CREATE` and `INSERT` statements instead
(`testdata/legacy/kcp-mcp-java.sql`, with the source lines). What that cannot show is the exact text of
`Instant.toString()` on a given JDK; the fixture uses 0, 1 and 6 fractional digits. `kcp-dashboard` was read, not
run.

### U16, U17, U18. What a render event holds where the text is silent (priority 3)

- **U16.** `SPEC.md:4877` names `source_path` and nothing defines it. dkcp stores the name that the render output has as
  `source.path`: the two records of one render agree, and no directory of the user is stored.
- **U17.** `RFC-0018:632` lists `failed` among the tiers of a render event, and at that tier nothing is rendered
  (`SPEC.md:4531`). dkcp records the refusal with four zeros: it is the event an operator looks for, and the identity of
  `SPEC.md:4721` holds. An unknown origin is NULL, which the column allows, and not the text `unknown` of
  `SPEC.md:4544`. A render that ends for another reason, such as an include that is missing, is not recorded.
- **U18.** `SPEC.md:4879` asks for one row for each quarantined field, without a limit. dkcp stores at most 1,000 rows
  for one render; the counter `fields_quarantined` keeps the full number.

`dkcp stats` shows the renders of the period as `renders` in its JSON output, and leaves the member out when there are
none: the output for such a file stays that of `kcp stats`.

## 4. Decisions recorded here because the spec is silent

| Decision | Grounding |
|---|---|
| Schema version 2, all five tables created together | U2: versions 0 and 1 each name two shapes; a version must name one |
| Migration only adds, in one transaction | A user's file may be shared with three upstream writers; rewriting rows would be a guess |
| RFC-0017's four indexes, no more | U9: a fifth changes upstream's output |
| Ties in ascending byte order | Deterministic, and equal to what upstream prints for units on its own bridge's files without `--project` |
| A missing table is zero events | RFC-0017:207 |
| Opening waits for other writers, for the busy timeout, then fails with `usage_database_busy` | U15: SQLite does not wait there, and a server that starts beside another must not lose its log |
| A failed opening never removes the file | U15: another writer may have it open |
| A reader keeps at most 1000 entries of a list and 4096 characters of a value, and names what it cut | Rule 5 of this repository: any program may have written the file |
| A reader waits for a locked file as a writer does, then answers `usage_database_busy` | "Busy" means try again; "unusable" means the file is wrong |
| A salt file ends with a line end | Without hard links the file is written after it has its name; the line end tells a whole file from a partial one |
| Empty project refused, not replaced by `unknown` | `project` is a required root field (SPEC.md:206); `unknown` hides a caller's defect |
| Query cut at 2048 bytes in text mode | Rule 5 of this repository: bounded input |
| The JSON form's `kind` values and `quarantined` array | The pattern §17 already uses for `prohibited_attempt` (SPEC.md:4906) |

## 5. For the register

- **O1** becomes *confirmed*, with the evidence line corrected as in section 1 and the proposal attached.
- **New, to add under "Observability":** U1 with U2 (one finding: writers disagree and the version cannot tell
  them apart), U5 (timestamps), U6 (prohibited-attempt table), U8 (`kcp stats` on a file without the table),
  U9 (undefined order), U11 (file mode and retention), U15 (writers that start together). U3, U4, U7, U10, U12
  fit as evidence under those or as priority 3 notes.
- **Vectors:** `conformance/proposed/vectors/usage/` pins U3 (`traceparent.json`), U5 (`timestamp-format.json`,
  `timestamp-compare.json`) and U9 (`tie-order.json`). The compare vectors add evidence to U5: a timestamp with
  more than three fractional digits, as `java.time.Instant` prints it, is *missed* when it falls in the
  millisecond in which the period starts, and a whole-second one is counted when it is up to a second too old.
- **Fixture to propose:** `conformance/proposed/observability/` with `usage-schema.sql`, the JSON Schema and
  `examples.jsonl`, once the register accepts the finding. They are in `docs/proposals/usage-schema/` until then.
