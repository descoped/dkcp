---
title: "Usage log"
description: "Record searches and document reads of a Knowledge Context Protocol (KCP) manifest locally, and show them with dkcp stats."
order: 130
---

# Usage log

The usage log records searches and document reads on the [MCP server](mcp-server.md) for a Knowledge Context Protocol
(KCP) manifest. `dkcp stats` shows the totals. The log is a SQLite database on your machine and is off by default. dkcp
never sends it anywhere.

Start the server with the log on:

```sh
dkcp mcp --usage-log knowledge.yaml
```

After some use, show the statistics:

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

A unit is one entry in the manifest, usually one document. "Tokens saved" compares each read with loading every
document. For each read, dkcp adds the token estimate of the whole manifest minus that of the unit.

## Turn the log on

| Setting | Effect |
|---|---|
| `--usage-log` | turns the log on for `dkcp mcp` or [`dkcp render`](trusted-render.md) |
| `KCP_USAGE_DB=<path>` | turns the log on for both commands and sets the path of the database |
| `--usage-log=false` | turns the log off for one command when `KCP_USAGE_DB` is set |

The default path is `~/.kcp/usage.db`. Other KCP tools can use the same database.

`dkcp query` and the other commands do not write to the log.

## What is recorded

| Event | Recorded |
|---|---|
| search | time, project name, a hash of the query, number of results, token estimate of the manifest |
| read of a unit | time, project name, unit id, token estimates of the unit and the manifest |
| render | time, file name, hash, origin and trust tier of the manifest, field counts, and the path of each rejected field with the reason and a hash of the value |

Documents are never stored. A read of a unit with the restriction `no-logging` is not recorded.

## Store the text of queries

By default, a query is stored as a keyed hash. The random key is in `usage.db.salt` beside the database. Equal queries
have the same hash, so dkcp can count them. To store the text, add `--usage-log-text`:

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

Queries can contain personal or confidential information. Tell the people who use the server before you store them.
Frequent queries are good [test questions](evaluation.md).

## Select a period or a project

```sh
dkcp stats --days 7
dkcp stats --since 2026-12-01
dkcp stats --since 36h
dkcp stats --project acme
dkcp stats --json
```

`--project` uses the `project` field of the manifest. It does not filter renders, because a render has no project.

## Delete the log

dkcp does not delete old events. To delete the log, stop the server and delete `usage.db`, `usage.db.salt`,
`usage.db-wal` and `usage.db-shm` in `~/.kcp`.

## Errors

| Code | Cause and fix |
|---|---|
| `no_data` | There is no database at this path. Start the server with `--usage-log`, or check `--db` and `KCP_USAGE_DB`. The exit code is 1. |
| `usage_database_unusable` | The file cannot be read, or it is not a usage database. |
| `stats_period_invalid` | `--days` or `--since` has a wrong value, or both are given. |

The log never stops a command. If the database cannot be opened, `dkcp mcp` and `dkcp render` print a warning and
continue without it. Under heavy load, the server can drop events.
