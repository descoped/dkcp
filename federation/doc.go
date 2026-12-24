// Package federation resolves the manifests a manifest declares in its
// manifests block (SPEC §3.6): which entries are active at a given instant,
// where each one is read from, and what comes back.
//
// It works in two steps. [Declare] is static: it reads the block and decides
// what the specification lets one decide without reading any other file.
// [Resolve] walks the declared graph and reads each active entry, from its
// local mirror when one exists and otherwise from its URL.
//
// # What the specification fixes
//
//   - An entry is read from its local_mirror when the file exists, and its
//     url is then not fetched (SPEC §3.6, "Local mirror resolution order").
//   - A url is fetched over HTTPS only, and never from an address that is not
//     public (§14.3). The guard is package netguard; this package is the only
//     one in the core that opens a network connection, and it does so only
//     through that guard.
//   - An entry outside its validity window, or superseded by an entry that is
//     inside its own, is not fetched (§3.6 manifests[].temporal, C18). The
//     instant is a parameter; no function here reads the clock.
//   - A visited set of manifest URLs covers the whole session, so a cycle
//     ends and a diamond is fetched once (§3.6 "Cycle detection").
//   - At most 50 manifests per session, 1 MiB per manifest, 10,000 units per
//     manifest, 10 seconds per fetch and a depth of 5 (§3.6 "Fetch limits",
//     §14.3). [Limits] says which numbers are the specification's and which
//     are this implementation's.
//   - The specification counts manifests. A session also asks for the
//     signature envelope of each manifest it fetched, so its requests are
//     bounded by one number that includes them: [Limits.MaxRequests], 100 by
//     default, 50 for manifests and 50 for envelopes.
//   - A version pin that is not satisfied is a warning and never an error
//     (§3.6 "Version pinning"). [Options.EnforcePins] is for a consumer that
//     wants more. The pin of every entry that names a manifest is compared.
//
// # What a fetched manifest may do
//
// A fetched manifest is parsed with the same limits and rules as a local
// one. It is returned as its own [Source], with its own units, the SHA-256
// digest of its bytes, the bytes of its signature file when one is found and
// the URL the bytes came from, so that it can be tiered by itself (§16.4:
// "Every federated manifest is rendered and tiered independently"). Nothing
// here merges it into the primary manifest: unit ids of two sources are
// never compared or joined, and no field of a fetched manifest changes the
// units, the defaults or the trust of the primary one. A composition block
// of a fetched manifest is not resolved; the source says so with a warning.
//
// The manifests block of a fetched manifest is followed only when the
// caller says so, one source at a time, through [Options.Follow]. The
// specification asks for the full transitive graph in one place (§3.6) and
// forbids traversal from a manifest below the trusted tier in another
// (§16.4). The tier is not known here, so the default is the safe reading:
// one hop. A local_mirror declared by a fetched manifest is never read: a
// remote file does not choose which local file is opened.
//
// # Results
//
// Every declared entry that can be read ends in exactly one [State]. An entry
// that is not a mapping has nothing to report a state for: it is counted in
// [Result.Unreadable]. The states are stable codes; messages and details may
// change. One source that fails never fails
// another. Sources are returned in declaration order, level by level,
// whatever order the fetches finished in. No goroutine started by Resolve
// outlives the call.
//
// The package keeps no cache. The specification defines none: no cache
// directory, no conditional request and no meaning for update_frequency
// beyond "agents MAY use this for cache freshness decisions". The findings
// behind each choice are in docs/findings-inbox/federation.md.
package federation
