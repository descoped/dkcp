// Package usage is the usage log of dkcp: the local SQLite database that
// SPEC.md §17 calls ~/.kcp/usage.db, in which a server records which units
// were searched and read, and in which dkcp render records its renders
// ([RenderEvent]).
//
// The database file is the interface. Upstream's kcp stats and kcp-dashboard
// read it, and three upstream programs write it, each with its own CREATE
// TABLE statement. The schema this package writes is the proposal in
// docs/proposals/usage-schema/ (a copy is embedded here and a test keeps the
// two equal); the differences between the upstream writers are recorded in
// docs/findings-inbox/usage.md.
//
// A server holds a [Recorder]. [New] returns a recorder that does nothing
// unless the configuration enables the log, because the log stores queries.
// The SQLite recorder never makes a request wait: [Recorder.Record] puts the
// event in a bounded queue and returns, one goroutine owned by the recorder
// writes the queue to the database, and Close drains it. When the queue is
// full the event is dropped and counted.
//
// [ReadStats] reads a database for the stats command. It opens the file
// read-only and never creates it.
package usage
