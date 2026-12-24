# 18. Federation traversal and remote fetches

| | |
|---|---|
| Register ids | T6, T7 (with the fetch points of P7); the federation points of V6 and V10; FD19 to FD36 |
| Priority | 1 |
| Sections of SPEC.md | §3.2 (`propagate_to_governed`); §3.6 (transitive resolution, fetch limits, `governs`); §14.3; §15.3; §15.8; §16.4; §16.5 (C21) |
| Breaks a valid manifest | No |
| Breaks an implementation | Yes, for a parser that resolves the transitive graph by itself, and for a fetcher that checks the address before connecting |
| Adoption | Minor version |

## 1. Summary

The specification makes four statements about when federated manifests are fetched, and they do not agree. Its
limits for fetching are written twice, with different strengths. Its address rule for remote fetches lists four
ranges and places the check "after DNS resolution". This proposal makes traversal explicit (never implicit, one
hop, and only from a `trusted` manifest), states each limit once as a MUST with a value, and replaces the address
list with a rule checked on the address a connection is made to.

## 2. Problem

### 2.1 Four statements about traversal (T6)

`SPEC.md:934-935`

```text
A manifest declared in a `manifests` block MAY itself contain a `manifests` block.
Parsers MUST resolve the full transitive graph of `manifests` declarations.
```

`SPEC.md:1020-1023`

```text
A manifest with a `manifests` block MUST remain valid and parseable when loaded in
isolation without fetching any remote manifests. The `manifests` block is metadata
for federation-capable tools; tools that do not support federation MUST silently
ignore it (per §2, forward compatibility).
```

`SPEC.md:4198-4201`

```text
`recursive` scope (transitively following sub-manifests across multiple hops) is deferred.
Performance and SSRF amplification characteristics require empirical validation against real
federation graphs before standardising. `declared` covers the vast majority of hub+leaf
topologies.
```

`SPEC.md:4729-4730`

```text
Every federated manifest is rendered and tiered independently — trust is never inherited in
either direction. Renderers MUST NOT auto-traverse federation edges from manifests below
[...]
```

A parser "MUST resolve the full transitive graph"; a tool without federation "MUST silently ignore" the block; a
query may go one hop and no further because recursion is deferred; a renderer must not traverse from a manifest
below `trusted`. A parser that follows the first statement fetches from hosts named by a manifest it has not
tiered, to any depth.

### 2.2 Limits stated twice (P7)

§3.6:

`SPEC.md:945-952`

```text
**Fetch limits:**
- Parsers MUST enforce a maximum of unique manifests per session. RECOMMENDED default: 50.
- Parsers SHOULD emit a warning when this limit is reached.
- Remote manifests larger than 1 MB SHOULD be rejected with a warning.
- Remote manifests containing more than 10,000 units SHOULD be rejected with a warning.

**Fetch timeout:** Parsers MUST enforce a timeout on remote manifest fetches.
RECOMMENDED default: 10 seconds. A timed-out fetch is treated as a network error.
```

§14.3:

`SPEC.md:4018`

```text
- Parsers SHOULD enforce a maximum remote fetch depth. The RECOMMENDED default is 5.
```

`SPEC.md:4023-4027`

```text
- Parsers MUST enforce a maximum of 50 unique manifests per federation resolution session
  (RECOMMENDED default). Exceeding this limit SHOULD produce a warning.
- Remote manifests larger than 1 MB SHOULD be rejected with a warning.
- Remote manifests containing more than 10,000 units SHOULD be rejected with a warning.
- Fetch timeout: RECOMMENDED default of 10 seconds per remote manifest.
```

The limit of 50 manifests is a MUST, a "RECOMMENDED default" and, when exceeded, a SHOULD warn, in one sentence.
The timeout is a MUST in §3.6 and a recommendation in §14.3. The depth limit is a SHOULD. "1 MB" has no defined
size and no rule for a compressed body. Composition (§3.11) has no depth limit.

### 2.3 The address rule (T7)

`SPEC.md:4011-4014`

```text
- Parsers MUST NOT resolve URLs that target private address ranges (RFC 1918: 10.0.0.0/8,
  172.16.0.0/12, 192.168.0.0/16), link-local addresses (169.254.0.0/16), or loopback
  addresses (127.0.0.0/8, ::1). This check MUST be performed after DNS resolution to
  guard against DNS rebinding attacks.
```

- **The list is short.** Not listed: IPv6 unique local (`fc00::/7`) and link-local (`fe80::/10`) addresses,
  IPv4-mapped IPv6 addresses (`::ffff:0:0/96`), `0.0.0.0/8`, the shared address space of RFC 6598
  (`100.64.0.0/10`), multicast, and addresses that embed an IPv4 address (NAT64, `64:ff9b::/96`).
- **"After DNS resolution" is not enough.** A fetcher that resolves a name, checks the result, and then connects
  by name resolves twice. The second answer may differ. The check has to be on the address of the connection.
- **Redirects are not mentioned** in §14.3. The "maximum remote fetch depth" (`SPEC.md:4018`) is about the chain of
  manifest references.
- **A proxy.** Through an HTTP proxy, the proxy resolves the name, and the fetcher cannot check the address.

## 3. Proposed text

### Change A. Traversal is explicit

**Before** (`SPEC.md:934-935`):

```text
A manifest declared in a `manifests` block MAY itself contain a `manifests` block.
Parsers MUST resolve the full transitive graph of `manifests` declarations.
```

**After:**

```text
A manifest declared in a `manifests` block MAY itself contain a `manifests` block.

Parsing a manifest never fetches another manifest. A consumer fetches a federated manifest
only when a request asks for it (`federation_scope: declared`, §15.8, or an explicit
command), and only from a declaring manifest whose tier is `trusted` (§16.4). One request
follows one hop: the manifests the declaring manifest lists. A fetched manifest's own
`manifests` block is exposed and is not followed by that request.
```

In §16.4 (`SPEC.md:4730-4731`), "Renderers MUST NOT auto-traverse federation edges from manifests below `trusted`
tier" becomes "A renderer or a bridge MUST NOT fetch a federation edge of a manifest below `trusted` tier, and
never fetches one without a request (§3.6)".

### Change B. One list of limits

**Before** (`SPEC.md:945-952`):

```text
**Fetch limits:**
- Parsers MUST enforce a maximum of unique manifests per session. RECOMMENDED default: 50.
- Parsers SHOULD emit a warning when this limit is reached.
- Remote manifests larger than 1 MB SHOULD be rejected with a warning.
- Remote manifests containing more than 10,000 units SHOULD be rejected with a warning.

**Fetch timeout:** Parsers MUST enforce a timeout on remote manifest fetches.
RECOMMENDED default: 10 seconds. A timed-out fetch is treated as a network error.
```

**After:**

```text
**Fetch limits.** A consumer that fetches remote manifests MUST enforce every limit below. A
limit that is exceeded is an error for that fetch, reported with a warning; the declaring
manifest stays usable.

| Limit | Value |
|-------|-------|
| Unique manifests per resolution session | 50 |
| Depth of the chain of manifest references | 5 |
| Depth of `composition.includes` (§3.11) | 5 |
| Size of one remote manifest | 1 048 576 bytes, counted on the bytes as served. A fetcher MUST NOT request a compressed transfer and MUST NOT hand over a truncated body. |
| Units in one remote manifest | 10 000 |
| Time for one fetch, redirects and body included | 10 seconds |
| Redirects per fetch | 5 |

An implementation MAY be configured with lower values. It MUST NOT exceed these values by
default.
```

**Before** (`SPEC.md:4018`):

```text
- Parsers SHOULD enforce a maximum remote fetch depth. The RECOMMENDED default is 5.
```

**After:**

```text
- Parsers MUST enforce the fetch limits of §3.6.
```

**Before** (`SPEC.md:4023-4027`):

```text
- Parsers MUST enforce a maximum of 50 unique manifests per federation resolution session
  (RECOMMENDED default). Exceeding this limit SHOULD produce a warning.
- Remote manifests larger than 1 MB SHOULD be rejected with a warning.
- Remote manifests containing more than 10,000 units SHOULD be rejected with a warning.
- Fetch timeout: RECOMMENDED default of 10 seconds per remote manifest.
```

**After:**

```text
- The fetch limits of §3.6 apply (manifests per session, depth, size, units, time, redirects).
```

### Change C. The address rule

**Before** (`SPEC.md:4011-4014`):

```text
- Parsers MUST NOT resolve URLs that target private address ranges (RFC 1918: 10.0.0.0/8,
  172.16.0.0/12, 192.168.0.0/16), link-local addresses (169.254.0.0/16), or loopback
  addresses (127.0.0.0/8, ::1). This check MUST be performed after DNS resolution to
  guard against DNS rebinding attacks.
```

**After:**

```text
- A fetcher MUST connect only to a globally routable unicast address. It MUST refuse:
  every range of the IANA IPv4 and IPv6 Special-Purpose Address Registries (RFC 6890),
  whatever the registry says about its reachability; multicast (`224.0.0.0/4`, `ff00::/8`);
  `240.0.0.0/4`; every IPv6 address outside `2000::/3`; and an address with a zone
  identifier. An IPv4-mapped address (`::ffff:0:0/96`) and an address under `64:ff9b::/96`
  are classified by the IPv4 address they embed.
- The check MUST be made on the address the connection is made to, at connect time, for
  every connection of the fetch. A check on the result of a DNS lookup that is followed by a
  second lookup does not meet this requirement.
- A redirect is a new connection: its URL MUST use HTTPS, and its address MUST pass the same
  check. A fetcher MUST NOT follow more redirects than §3.6 allows.
- A fetcher that reaches its target through a proxy cannot make this check. It MUST NOT
  fetch remote manifests through a proxy unless the proxy applies the same rule.
- A validator SHOULD warn when the host of a `manifests[].url` is `localhost`, or an address
  literal that this rule refuses, or an IPv4 address in any spelling other than four decimal
  numbers (`127.1`, `2130706433`, `0x7f.0.0.1`). This warning tells the author; it is not the
  control. The control is the check at connect time.
```

### Change D. What an entry and an answer mean

The implementation of §3.6 met eight questions the text does not answer (register FD19 to FD26). Added to §3.6, after
the resolution order (`SPEC.md:955-957`):

```text
- A fetched document that §7 rejects because it has no `project` or no `units` is a failed
  fetch. It is never a manifest with no units.
- An entry whose `version_pin`, `version_policy`, `local_mirror` or `temporal.superseded_by`
  is present and is empty or not text is invalid. A resolver MUST NOT fetch it. `null` reads
  as absent.
- A manifest that several entries name is fetched once. The `version_pin` of each entry is
  compared with the version that was read. A consumer that enforces pins MUST NOT use the
  manifest when one of them does not hold, whatever the order of the entries.
- The set of visited manifests holds the URL of the entry and the final URL after redirects.
  An entry that redirects to a visited manifest gives no second copy of it.
- A resolver reports an entry it could not read, and a `manifests` value that is not a list.
- A redirected request carries no `Referer` and no credential. A redirect to a URL with user
  information MUST be refused.
- `composition.includes` of a fetched manifest are not resolved in the same request. The
  consumer reports that the manifest declares includes that were not read.
```

### Change E. The answer to a federated query

The implementation of `federation_scope: declared` met six more (register FD27 to FD32).

Added to §3.6, after the rule of Change A:

```text
The limit on the tier is a limit on the network. A consumer MUST NOT contact a host that is
named only by a manifest below `trusted`, for a query as for a render. A `local_mirror` is a
file of the declaring project and MAY be read at any tier.
```

Added to §16.4:

```text
The origin of a manifest read from a `local_mirror` is the origin of the entry's `url`, as
derived evidence: the declaring manifest states it, and nothing confirms it. A pin on that
origin holds for the mirror. A key whose allowlist entry has a scope does not make the mirror
`trusted` on derived evidence alone.
```

Added to §15.8:

```text
- A sub-manifest that is refused when it is used by itself (its tier is `failed`, or it is
  not valid) takes no part in the answer. None of its units is a candidate, and its own
  `manifests` are not read.
- An answer in which a declared manifest took no part carries the warning
  `federation_scope_partial`, with the `id` of the manifest and the reason. An answer in
  which none took part carries `federation_scope_local`. An entry that the manifest-level
  temporal filter leaves out (§3.6) is not named.
- A unit is identified by the pair (`source_manifest`, `unit_id`). `depends_on`,
  `superseded_by` and `summary_unit` name a unit of the same manifest. Where a list has only
  ids, as `load_order`, a federated unit is written `<manifest id>#<unit id>`.
- At equal score, the units of the declaring manifest come first, then those of each
  sub-manifest in the order of `manifests`, each in declaration order.
- `max_token_budget` and `limit` apply once, to the whole answer.
```

§15.3 gets a `warnings` list with the two codes, and for the marker of §3.6 (`SPEC.md:826-827`) the text of
`caution`: `source_manifest inactive_window` or `source_manifest inactive_superseded`. With a `not_for` match too, it
follows that text after "; ".

### Change F. Serving the units of a mirror

A server that serves the declared manifests from their mirrors met three more (register FD33 to FD35).

Added to §3.6, after "Local mirror resolution order":

```text
A `local_mirror` is a copy of the remote manifest and not of the files its units name. A file
found at the `path` of such a unit, relative to the mirror, is the content of the unit only
when the unit declares a `content_hash` and the file has it. A consumer MUST NOT load or serve
any other file as its content, and MUST NOT serve a file that a unit of the declaring manifest
names under the terms of a unit of the mirror. The unit MAY still be listed.

Two entries MAY have the same `url` when their `temporal` blocks differ. The visited set holds
the URLs of the entries that remain after the manifest-level temporal filter. When two of them
have the same `url`, the first one in the list has the manifest.
```

Added to §15.8:

```text
Where a unit is requested by one name (`get_unit`), the names are given in this order: the
declaring manifest, then each sub-manifest in the order of `manifests`. In one manifest an `id`
wins over an alias (§4.2a). A sub-manifest MUST NOT take an `id` or an alias from an earlier
manifest, and one that the manifest-level temporal filter leaves out has no names.
```

### Change G. The attestation floor of a governing manifest

C21 puts a floor on "the governed source" and does not say which of two manifests that is, or which requirements are
weaker (register FD36). §3.6 has the direction (`SPEC.md:774`); the description of `propagate_to_governed`
(`SPEC.md:355`) can be read the other way round, and the attestation guide shows the edge in the governing manifest.

Replaces the text of `propagate_to_governed` in §3.2:

```text
If `true`, the attestation requirements of this manifest are a floor for every manifest that
declares it in its `manifests` block with `relationship: governs` (§3.6). The governing
manifest needs no relationship of its own. Default: `false`.
```

Added to §3.6, after the table of `relationship` values:

```text
A consumer that resolves an active entry with `relationship: governs` compares the
`trust.agent_requirements` of the declaring (governed) manifest with those of the declared
(governing) one when the latter sets `propagate_to_governed: true`. The governed manifest
declares weaker requirements when one of these holds:

- the governing manifest has `require_attestation: true` and the governed one does not;
- the governing manifest names `trusted_providers` or `attestation_url` and the governed one
  names neither;
- the governed manifest lists a provider that the governing one does not list;
- the governed manifest names an `attestation_url` that the governing one does not name, or
  names the same one with another `attestation_jwks`, or only one of the two has it.

A governed manifest that names one of two ways, or fewer providers, is not weaker. A value of
the governing manifest that cannot be read is read as its most restrictive value; one of the
governed manifest is read as not declared. The floor only adds requirements, so it holds at
every trust tier of the governing manifest but `failed`.
```

C21 then says "the governed manifest (the one that declares the entry)" for "the governed source", and refers to that
list for "weaker".

## 4. Conformance

- **Upstream fixtures.** None fetches. The federation pairs in `conformance/upstream/fixtures/edge-cases/` (for
  example `invalid-federation-http-url`) test the validity of a `manifests` block and keep their verdict.
- **Proposed vectors that pin the new text.** `conformance/proposed/vectors/address-classification.json`: 105
  addresses, each with `allowed`, a reason code and the range that decides it. It has at least one address on
  each side of every boundary (for example `100.63.255.255` and `100.64.0.0`), the embedded forms
  (`::ffff:10.0.0.1`, `64:ff9b::a00:1`), an address with a zone, and allowed addresses in `2000::/3`.
- **An upstream fixture with no expected file.** `level3/valid-with-freshness-and-capabilities` has
  `manifests[].url: /security/knowledge.yaml`, which is not an HTTPS URL. By the rule that
  `edge-cases/invalid-federation-http-url` tests (`SPEC.md:4010`) it is invalid, against its name; no runner
  sees this because the pair has no `.expected.json` (register V6). The fixture needs an HTTPS URL or an
  expected file that says invalid.
- **Needed.**
  - Traversal: a hub whose sub-manifest declares a further manifest; expected: the request fetches one hop.
  - A hub below `trusted` with `federation_scope: declared`; expected: no fetch, and the response says so.
  - Limits: 51 manifests; a manifest of 1 048 577 bytes; a sixth redirect; a redirect to `http:`.
  - The rules of Change D: an answer with no `units`; an empty `version_pin`; two entries for one manifest of which
    one has a pin that does not hold; a redirect to a manifest that was visited. This implementation has a test for
    each, with a local server.
  - The rules of Change E: a hub with one sub-manifest that is good, one whose signature fails and one outside its
    window; expected: units of the first, a warning that names the second, nothing about the third. Two manifests
    with one unit id and one score; expected: both, the hub's first.
  - The rule of Change G: a hub and a governing manifest for each item of the list, expected: the warning; and for fewer
    providers, for one of two ways and for a peer, expected: none. This implementation has a test for each.
  - The rules of Change F: a mirror with a unit that has the hash of the file beside it, one with the hash of another
    file and one with no hash; expected: the content of the first only. Two entries with one `url` and two windows;
    expected: the units of the entry that is active. This implementation has a test for each.
  - A name that resolves to an allowed address first and to a refused one at connect time. This needs a test
    server, not a vector; the register records such a test in this implementation.

## 5. Compatibility

- **Manifests.** None changes meaning or validity.
- **Parser.** A parser that resolves the transitive graph while parsing stops doing so; resolution moves behind a
  request. This is the change with the largest effect on an implementation.
- **Bridge.** `federation_scope: declared` keeps its meaning (one hop). New: no fetch from a hub below `trusted`.
  §15.8 says "Implementations MUST fetch all `manifests[]` entries before scoring" (`SPEC.md:4205`); that
  sentence gets "subject to §3.6 and §16.4".
- **Fetcher.** The address check moves into the connection step; redirects are counted and checked; a proxy from
  the environment is not used.
- **Deployments.** A federation inside a private network, with manifests at private addresses, is refused by the
  rule of Change C as it is by `SPEC.md:4011-4014` today. `local_mirror` (`SPEC.md:761`) is the supported way to
  use such manifests.
- **Answers.** A client that takes `unit_id` for unique in a federated answer has to read `source_manifest` too. The
  warnings are new fields; no field changes its meaning.
- **Content.** A unit of a mirror without a `content_hash` is listed and its content is not served. A publisher who wants
  it served from mirrors declares the hash, which `kcp sign` writes.
- **Entries.** An entry with an empty `version_pin`, `version_policy`, `local_mirror` or `superseded_by` is no longer
  fetched. No example or fixture has one.
- **Migration.** A tool that relied on implicit transitive resolution asks for it one hop at a time.

## 6. Alternatives considered

- **Keep "MUST resolve the full transitive graph".** Not chosen. It contradicts `SPEC.md:1020-1023` and
  `SPEC.md:4198-4201`, and the specification itself defers recursive scope for its "SSRF amplification
  characteristics".
- **Limits as recommended defaults.** Not chosen. A limit that an implementation may raise without bound is not a
  limit another party can rely on (rule R4), and the text already says MUST for two of them.
- **Refer to the IANA registries only** (the register's first recommendation). Not chosen; the register corrects
  itself. The registries mark NAT64 (`64:ff9b::/96`) as globally reachable, although a translator forwards
  `64:ff9b::a00:1` to `10.0.0.1`; they do not list multicast or undelegated IPv6 space
  (`docs/findings-inbox/leaf-packages.md`, N1).
- **Extend the list of ranges in place.** Not chosen: a list in the specification goes out of date; a rule with a
  reference to the registries does not.
- **Allow private addresses when the consumer opts in** (my analysis). Not proposed. It is a reasonable
  configuration for a closed network, and the specification does not have it today; see open question 2.

## 7. Open questions

1. A minimum TLS version. `SPEC.md:4010` says HTTPS only. This implementation requires TLS 1.3, which is stricter
   than the text.
2. Should a consumer be able to allow named private ranges for a federation inside its own network?
3. Must a fetched manifest also be `trusted` before its units are returned? §16.4 tiers each manifest independently
   and does not say what a bridge returns from an `unsigned` sub-manifest. Change E leaves out only the one that is
   refused by itself.
4. `caution` holds one text for two causes (FD32). Should it be a list?
5. What does a bridge serve when a sub-manifest's tier is `failed` and the declaring manifest is good? §16.2
   gives the tiers and not this case. This implementation serves the declaring manifest, serves no unit of the
   failed sub-manifest, and names it only by its id in the `manifests` block, with its tier
   (`docs/findings-inbox/mcp.md`, open point 5).
6. A sub-manifest may define a unit id that the declaring manifest also defines. Change E tells the two apart in a
   result, and Change F gives the name to the earlier manifest. How does a lookup by id (`get_unit`) reach the other
   unit? The form `<manifest id>#<unit id>` of `load_order` is a candidate. This implementation does not accept it yet.
7. Change D leaves the includes of a fetched manifest unread, because no text says which base a relative `source`
   has there and which limits count. Should a later version resolve them (FD26)?

## Corrections to the register

- **T7's recommendation ("refer to the IANA special-purpose registries") is corrected by the same entry** further
  down. Change C follows the correction.
