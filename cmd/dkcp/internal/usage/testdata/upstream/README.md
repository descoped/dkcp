# What upstream's `kcp stats` prints for these databases

This directory holds the output of upstream's reader, recorded once, so that the tests can compare `dkcp stats`
with it without Node.

| File | What it is |
|---|---|
| `events.jsonl` | 59 usage events in the JSON Lines form of the proposal (`docs/proposals/usage-schema/`). The recorder writes them to the `recorder` database. |
| `cases.tsv` | The runs: a name, a database, how exactly dkcp must agree, and the flags. |
| `<name>.stdout` | Upstream's standard output for the run, byte for byte (the text runs contain terminal colour codes). |
| `recorded-at.txt` | When the runs were made. The test uses it as "now", so `--days` selects the same events. |
| `transcript.txt` | All runs for a reader: upstream's output, and whether dkcp's is identical. |
| `record.sh` | Makes all of the above again. |

## The databases

| Name | How it is made |
|---|---|
| `recorder` | dkcp's recorder writes `events.jsonl` to a new database. This is the case the usage log exists for. |
| `java` | `../legacy/kcp-mcp-java.sql`: the tables, version and rows of upstream's Java bridge. |
| `java-migrated` | The `java` database after dkcp's recorder opened it (migration to version 2) and added one event. |
| `dashboard` | `../legacy/kcp-dashboard.sql`: the tables and rows of `kcp-dashboard serve`. |

The Java bridge itself was not run: building it downloads its dependencies from Maven Central, and none of them was
in the local Maven repository. The `java` database is built from the bridge's own statements instead; the file
names the source lines.

## What agrees

Every number agrees in every run. The JSON is the same bytes and the text the same lines (upstream's has colour
codes), with one exception that `cases.tsv` marks as `ties`: among units, queries or triggers with equal counts,
upstream's order is whatever SQLite's query plan gives, because its queries sort by the count only. The plan
changes with the indexes of the file and with `--project`. dkcp sorts by the count and then by the id, query or
trigger in ascending byte order. Where more than ten entries tie across the limit, the two list different ones,
each correct. For the `ties` runs the test checks every number, the count at
every position of each list, and that each entry upstream lists is in dkcp's full ranking with the same numbers.

dkcp adds one number that upstream does not print: the searches without a result, if there are any. The test takes it
out before the comparison.

## Recording again

Upstream's CLI is built in `.interop/`, which git ignores. From the repository root:

```sh
mkdir -p .interop/ref
git -C ~/Code/cantara/knowledge-context-protocol archive v0.34.0 cli shared | tar -x -C .interop/ref
(cd .interop/ref/cli && npm ci && npm run build)
cmd/dkcp/internal/usage/testdata/upstream/record.sh .interop/ref/cli/dist/cli.js
```

`shared` is needed because four files of `cli/src` are links into it. `kcp stats` reads `$HOME/.kcp/usage.db` and
has no flag for another path, so the script gives every run a temporary `HOME`. It never touches the real one.
