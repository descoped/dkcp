# Databases as upstream's writers create them

Each `.sql` file builds a usage database the way one upstream writer does: the tables and indexes of its
`CREATE` statements, the `user_version` it sets or leaves at 0, and rows with the columns and the timestamp form
its `INSERT` writes. The statements are the data format of `~/.kcp/usage.db`, taken from the sources named in each
file; no upstream program was run to make them.

The tests open each one with the recorder (the migration) and read it with `dkcp stats`. They create every
file in WAL mode, as the two Java writers do; `kcp-dashboard serve` itself does not set WAL.

| File | Writer | `user_version` |
|---|---|---|
| `kcp-mcp-java.sql` | the Java bridge of `Cantara/knowledge-context-protocol` at `v0.34.0` | 1 |
| `kcp-commands.sql` | `Cantara/kcp-commands` at `08ae2c7` | 0 |
| `kcp-dashboard.sql` | `kcp-dashboard serve` of `Cantara/kcp-dashboard` at `306388e` | 0 |
