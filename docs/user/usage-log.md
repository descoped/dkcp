---
title: "Usage log"
description: "Log Knowledge Context Protocol (KCP) searches and content reads locally, and report them with dkcp stats."
order: 130
---

# Usage log

The usage log records the searches and content reads of the [MCP server](mcp-server.md) and the runs of
[`dkcp render`](trusted-render.md) for a Knowledge Context Protocol (KCP) manifest. It is a local SQLite database and is
disabled by default. dkcp never sends it over the network.

Enable the log:

```sh
dkcp mcp --usage-log knowledge.yaml
```

Print a report:

```console
$ dkcp stats

KCP Usage Statistics (last 30 days)

  Queries served:  3
  Units fetched:   3
  Tokens saved:    286

Top Units
  docs-rollback                      2 fetches (180 tokens saved)
  docs-api                           1 fetches (106 tokens saved)

Top Queries
     2x "hmac-sha256:ae22498894cbf0a8cebf41973331a2fb6591545b9b0391e6739a334393dd16c8"
     1x "hmac-sha256:57e3ebfd208ce5df9a9f24f4c067d88c9097c72401d2e76a39afa7b3495fbe50"
```

"Tokens saved": for each read, dkcp adds the token estimates of all units in the manifest and subtracts the estimate of
the [unit](../glossary.md) that was read.

If there were searches without a result, the report has their number:

```text
  Queries served:  3
  Without result:  1
```

A high number is a sign of missing documents, or of units whose `triggers` do not contain the words of the users.

## Configuration

| Setting | Effect |
|---|---|
| `--usage-log` | enables the log for `dkcp mcp` or `dkcp render` |
| `KCP_USAGE_DB=<path>` | enables the log for both commands and sets the database path |
| `--usage-log=false` | disables the log for one command when `KCP_USAGE_DB` is set |

Default path: `~/.kcp/usage.db`. Other KCP tools can use the same database.

`dkcp query` and the other commands do not write to the log.

## Schema

| Table | Row | Recorded fields |
|---|---|---|
| `usage_events` | one search (`event_type` = `search`) | time, project, query hash, result count, manifest token estimate |
| `usage_events` | one content read (`event_type` = `get_unit`) | time, project, unit ID, unit and manifest token estimates |
| `render_events` | `dkcp render` run | time, file name, SHA-256, origin and trust tier of the manifest, field counts |
| `quarantine_events` | quarantined field of a render | field path, reason, SHA-256 of the value |

The log never contains document content. Reads of a unit with the restriction `no-logging`, or with a restriction name
that KCP does not define, are not recorded.

## Query text

By default, the log stores each query as an HMAC-SHA-256 hash. The random key is in `usage.db.salt` in the same
directory as the database. Equal queries have equal hashes, so `dkcp stats` can count them.

`--usage-log-text` stores the query text:

```sh
dkcp mcp --usage-log --usage-log-text knowledge.yaml
```

```console
$ dkcp stats
...
Top Queries
     2x "undo a release"
     1x "rate limit"
```

Queries can contain personal or confidential data. Inform the users of the server before you enable this flag.

Frequent queries are candidates for [retrieval evaluation](evaluation.md) cases.

## Reports

```sh
dkcp stats --days 7
dkcp stats --since 2026-12-01
dkcp stats --since 36h
dkcp stats --project acme
dkcp stats --json
```

The default period is 30 days. `--project` filters by the `project` field of the manifest. It does not filter renders,
because they have no project.

## Deletion

dkcp does not delete old events. To delete the log, stop the server and delete `usage.db`, `usage.db.salt`,
`usage.db-wal` and `usage.db-shm` in `~/.kcp`, or the corresponding files at the path in `KCP_USAGE_DB`.

## Errors

| Code | Exit code | Cause | Fix |
|---|---|---|---|
| `no_data` | 1 | no database at the path | start the server with `--usage-log`, or check `--db` and `KCP_USAGE_DB` |
| `usage_database_unusable` | 2 | unreadable file, or not a usage database | check the path and the file permissions |
| `stats_period_invalid` | 2 | invalid `--days` or `--since`, or both set | set one of them to a valid value |

Logging errors do not stop `dkcp mcp` or `dkcp render`. If the database cannot be opened, they print a warning and
continue without the log. The server drops events when its write queue is full.
