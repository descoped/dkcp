# 28. Serving: a filter binds every retrieval path, and no answer names a hidden unit

| | |
|---|---|
| Register ids | M1, M2, M7 (with M4 to M6 and M11 as they bear on the rule) |
| Priority | None given in the register |
| Sections of SPEC.md | §16.5 (conformance rules C12, C18, C20; three new rules); §15.2 |
| Breaks a valid manifest | No |
| Breaks an implementation | Yes, for a bridge that applies a filter on search only, or lists unit ids in an error |
| Adoption | Minor version |

## 1. Summary

A bridge returns a unit, or says that one exists, on several paths: search, a lookup by id, a resource read, a
resource list, an index of the manifest. The specification says "every retrieval path" for two gates
(federated temporal exclusion and attestation) and defines every other filter only as a field of a query. It
says nothing about what an error or an empty result may contain. This proposal adds three rules: a filter that a
bridge applies for all its clients binds every path; no answer, error or pagination state names a unit that such
a filter hides; and the bytes whose hash is checked are the bytes that are served, from one bounded read.

## 2. Problem

**The text has the phrase twice, for two gates.**

`SPEC.md:4773-4782`

```text
- **C18** (v0.21): Bridges that implement federated temporal evaluation (§3.6
  `manifests[].temporal`) MUST: (a) compute the effective date as `as_of` if set, else today
  **in UTC**; (b) skip — never fetch — sub-manifests outside their validity window, *including*
  a source superseded by a temporally-included successor; (c) bypass manifest-level filtering
  when `include_all_temporal: true`; (d) apply manifest-level temporal before unit-level
  temporal; (e) enforce the filter on **every retrieval path** — point lookups and resource
  enumeration, not only search — so an excluded source's units are unreadable, not merely
  unsearchable; (f) reject an `as_of` that is not a valid ISO-8601 date/datetime rather than
  comparing it lexically. Parsers MUST detect `superseded_by` cycles among `manifests[]`
  entries as a manifest error.
```

`SPEC.md:4791-4793`

```text
- **C20** (v0.22): Bridges that implement attestation gating MUST refuse to serve the *content*
  of an `access: restricted` unit — on every retrieval path (search, point lookup, resource
  read) — unless the client has presented the credential type the manifest declares in
```

**Every other filter is a query field.** The audience filter, the sensitivity ceiling and the deprecated filter
are rows of the request table:

`SPEC.md:4075`

```text
| `audience` | `string` | absent | If set, only return units whose `audience` list includes this value. |
```

`SPEC.md:4077`

```text
| `sensitivity_max` | `string` | absent | Maximum sensitivity ceiling. Ordering: `public` < `internal` < `confidential` < `restricted`. Units above the ceiling are excluded. |
```

`SPEC.md:4080`

```text
| `exclude_deprecated` | `boolean` | `true` | When `true`, units with `deprecated: true` are excluded. |
```

A bridge may be started with one of these as a setting for all its clients: serve only units for agents; serve
nothing above `internal`. The text does not say that such a setting exists, and so does not say that it binds a
lookup by id or a resource read. A ceiling that holds for search and not for a lookup by id is a ceiling on
ranking, not on what a client can read (`docs/findings-inbox/mcp.md`, M1).

**What an answer may contain is not stated.** When a lookup names no unit, a helpful answer lists the ids that
exist. When a search matches nothing, a helpful answer lists what is available. Either list names every unit,
the hidden ones included, unless the rule above is applied to it too. The same holds for state a client can
read back: a pagination cursor built from the last entry of a page names that entry
(`docs/findings-inbox/mcp.md`, M2).

**C12 does not say that checking and serving are one read.**

`SPEC.md:4748-4749`

```text
- **C12** (v0.18, runtime): Re-verifies the content hash against the exact bytes being injected
  at load time; refuses to load on mismatch.
```

"The exact bytes being injected" is the requirement. An implementation that reads the file to hash it and reads
it again to serve it checks one sequence of bytes and serves another if the file changes between the two reads.
The text sets no size limit for the read either (`docs/findings-inbox/mcp.md`, M7).

## 3. Proposed text

### Change A. Three conformance rules for a bridge

Add to §16.5, after C20 (`SPEC.md:4791-4797`), with the next free numbers:

```text
- **C-A** (bridge): A **server-side filter** is a filter that a bridge applies to every
  request, whatever the request says: an audience, a sensitivity ceiling, the exclusion of
  deprecated units, the refusal of a manifest by its trust tier. A bridge MUST enforce each
  server-side filter on **every retrieval path** — search, point lookup, resource read,
  resource enumeration and any index of the manifest — so that a unit the filter excludes is
  unreadable and unlisted, not merely unranked. A query argument (§15.2) can narrow a
  search further; it MUST NOT widen what a server-side filter allows.
- **C-B** (bridge): A unit that a server-side filter excludes is **hidden**. A bridge MUST
  answer a request for a hidden unit exactly as it answers a request for an id that names
  nothing: the same code, the same message, the same shape. No answer, error message, empty
  result, warning, log line sent to the client, or pagination state may contain the id, an
  alias, the path or the URI of a hidden unit. An error or an empty result MUST NOT
  enumerate unit ids at all; the gated listing is the place for them.
- **C-C** (bridge, runtime): The bytes whose `content_hash` is verified (C12) and the bytes
  that are served or injected MUST come from one read. That read MUST be bounded: content
  above the implementation's size limit is refused, not truncated. A `content_hash` whose
  algorithm the implementation does not support, or whose value is malformed (§4.21), is a
  failed check: the content MUST NOT be served.
```

A unit that is refused for a reason the client is allowed to know is not hidden: a unit outside its validity
window that a search with `include_all_temporal` shows, a unit whose kind is not content, a restricted unit that
needs a credential. Its refusal names it and carries a code. The line between the two is: a gate that depends
only on the unit, its manifest and the server's configuration hides; a gate that depends on the time or on the
request refuses.

### Change B. C12

**Before** (`SPEC.md:4748-4749`):

```text
- **C12** (v0.18, runtime): Re-verifies the content hash against the exact bytes being injected
  at load time; refuses to load on mismatch.
```

**After:**

```text
- **C12** (v0.18, runtime): Re-verifies the content hash against the exact bytes being injected
  at load time, in one bounded read (C-C); refuses to load on mismatch.
```

### Change C. §15.2

Add below the request table, after `SPEC.md:4085`:

```text
A bridge MAY apply `audience`, `sensitivity_max` or `exclude_deprecated` as a server-side
filter for all its clients. It then binds every retrieval path (§16.5, C-A), and the same
field in a request can only narrow it.
```

## 4. Conformance

- **Upstream fixtures.** None tests a bridge path. None changes verdict.
- **Proposed fixtures.** None yet in `conformance/proposed/`. This implementation has the rule as a table test
  (`TestGateTable` in `cmd/dkcp/internal/mcpserver`): one row per gate, one column per path (resource list,
  resource read, manifest index, search, lookup by id), and the test fails when a path has no probe. Two more
  tests pin C-B: `TestHiddenAndUnknownResourceAreTheSame` and `TestResourceListCursorsNameNoHiddenUnit`.
- **Needed.** The rows of that table as fixtures: a manifest, a server-side filter, a unit, and the expected
  answer on each path. This needs the surface of a bridge to be specified first (proposal 29), because a path
  has to have a name before a fixture can probe it.

## 5. Compatibility

- **Manifests.** None changes.
- **Bridge.** One decision function for all paths. A bridge that builds its listing or its error texts from the
  unfiltered manifest has to build them from the filtered one.
- **Clients.** A client that reads a list of ids out of an error text gets none. The listing and the index are
  where ids are, and both are gated.
- **Parser, validator.** No change.
- **Migration.** None for a manifest.

## 6. Alternatives considered

- **Leave server-side filters out of the specification**, as a matter for each bridge. Not chosen: the text
  already has the rule for two gates and uses the same words; a reader concludes that the other filters need
  not bind every path.
- **Say only "MUST NOT leak"**. Not chosen: it cannot be tested. "The same answer as for an id that names
  nothing" can.
- **Allow an error to list the ids the client may see.** Not chosen: it is correct when done from the filtered
  set and it is the place where the unfiltered set gets used by mistake. The gated listing already exists.
- **C-C: hash, then read again and compare sizes or times.** Not chosen: one read is simpler and is the only
  form that needs no argument about what may happen between two reads.

## 7. Open questions

1. Is a unit outside its validity window hidden or refused? This proposal says refused, because
   `include_all_temporal` makes a bridge "return all units regardless of temporal validity" (`SPEC.md:4085`),
   which shows the unit to any client. Whether the content of such a unit may be read is not said; this
   implementation refuses it with `temporally_unavailable` (register M11).
2. Should whether restricted content is gated depend on the manifest that is being served? C20 binds only
   "bridges that implement attestation gating". The register proposes that the operator decides (M3), and
   says that the check is a protocol step and not access control (T8). Not proposed here.
3. A unit of an unknown `kind`: content or not? Proposal 06 reads an unknown kind as never load-eligible. This
   implementation lists such a unit and refuses its content (`kind_not_servable`, register M6).
4. What size limit? This implementation serves at most 1 MiB of content by default. A floor every bridge MUST
   serve and a ceiling, as in proposal 24, would make it interoperable.
