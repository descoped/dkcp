// Package truststate is what dkcp remembers for the rollback check (finding T3): for each origin, signing key and
// project the version and the updated date of the newest manifest it has accepted. trust.Decide makes the decision
// and keeps nothing; this package keeps the values and runs the decision with them.
//
// The state is one SQLite file of its own. It is not part of the usage database: that is a log which other programs
// write, and which a person may delete at any time.
//
// Every rule here follows from two statements. A check that cannot be made refuses the manifest and never passes it:
// a state that cannot be read, written or understood is an error with a code, and the package never replaces, empties
// or repairs it. And only a manifest that verified changes the state: what [Store.Decide] stores is what it accepted,
// in the transaction that read what it was compared with, so that two processes at the same time cannot both accept
// and leave the older of the two behind.
//
// The state holds no text of a manifest but the version and the date: the origin, the key and the project are in it
// as one digest.
package truststate
