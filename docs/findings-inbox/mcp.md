# Findings inbox: the MCP server

What building `cmd/dkcp/internal/mcpserver` showed about serving a manifest over MCP. Three sources are compared:
the reference server `kcp-mcp` (`bridge/typescript/src/` in the specification's repository), the specification
text, and the gates of dkcp's design (section 9). `SPEC.md:n` and every `server.ts:n`, `mapper.ts:n`,
`content.ts:n` and `cli.ts:n` is a line at tag `v0.34.0`.

Each entry says what the sources say, what dkcp does, and the test that pins it. M1, M2, M7 and M12 give the
specification and dkcp only: how the reference code behaves there is a matter of that code, not of the
specification, and is not recorded in this repository. Section 5 lists what should move
into [`docs/spec-findings.md`](../spec-findings.md).

## 1. Where the reference server, the specification and the gates disagree

### M1. A server-side filter must bind every path

- **Specification:** silent. `SPEC.md` has no rule for an audience gate in a server; the words `agent-only` do not
  occur in it. A server has five paths that return a unit or say that one exists: the resource list, the resource
  read, the manifest index, `search_knowledge` and `get_unit`. Nothing says a filter binds them all.
- **dkcp:** with `--agent-only`, a unit whose audience does not include `agent` does not exist for the client on
  any path. A read answers exactly as for an id that names nothing. Test: `TestGateTable`, rows "audience: ...";
  `TestHiddenAndUnknownResourceAreTheSame`.

### M2. An answer must not list unit ids

- **Specification:** silent on what an error or an empty result may contain.
- **dkcp:** a search with no match returns an empty result list. `get_unit` answers `unit_not_found` and names no
  other unit. An answer that lists ids would name units that a gate hides. Test: `TestGetUnit/not_found`.
- **Effect on a client:** a client that reads an id list out of an error text gets none. The resource list and
  the manifest index are the listings, and both are gated.

### M3. Restricted units: the gate depends on a field of the manifest being served

- **Reference:** a restricted unit is gated only when the manifest itself sets
  `trust.agent_requirements.require_attestation: true` (`server.ts:407-409`). Without that field,
  `access: restricted` content is served to everyone, on every path.
- **Specification:** C20 (`SPEC.md:4791-4797`) binds only "bridges that implement attestation gating" and ties the
  gate to "the credential type the manifest declares". §4.11 says `access` "does not constitute an access control
  mechanism" (`SPEC.md:2765-2767`). So the publisher of a manifest decides whether its own restricted units are
  gated, and a manifest that omits the requirement is served in full.
- **dkcp:** the operator decides, not the manifest. `access: restricted` content is never served unless the
  operator configures a credential check (`--accept-attestation`). Without one the refusal is
  `restricted_not_served`; with one and no `attestation` argument it is `attestation_required`, with the
  declared requirement as data. The check that ships accepts any credential that is not empty, which is what C20
  describes; every refusal and every served restricted unit says in its message that this is a protocol step and
  not access control (finding T8). Test: `TestGateTable`, rows "restricted: ..."; `TestRestrictedUnit`.

### M4. An unknown `access` value

- **Specification:** "Unknown `access` values MUST be silently ignored by parsers" (`SPEC.md:2769`).
- **Reference:** compares with the string `restricted` (`server.ts:409`), so `access: restrictd` is served as
  public.
- **dkcp:** rule R3: a field that limits is read as its most restrictive value when it is not understood. An
  access value other than `public`, `authenticated` and absent is gated as `restricted`. The parser may still
  "ignore" the value for validation; the server may not. Test: `TestGateTable`, row "restricted: an unknown
  access value is read as restricted".

### M5. Sensitivity: undeclared and unknown values pass every ceiling

- **Reference:** `SENSITIVITY_ORDER[unit.sensitivity ?? "public"] ?? 0` (`server.ts:705`): a unit with no declared
  sensitivity, and a unit with a value outside the vocabulary, rank as `public`. An unknown `sensitivity_max`
  ranks 99 (`server.ts:704`) and lets everything through. The ceiling exists only as a search argument; the
  resource list, the resource read, the index and `get_unit` have none.
- **Specification:** "Units above the ceiling are excluded" (`SPEC.md:4077`); unknown `sensitivity` values "MUST be
  silently ignored by parsers" (`SPEC.md:2816`). Finding Q8 already covers the undeclared case for queries.
- **dkcp:** `--sensitivity-max` is a server ceiling on every path. A unit with no declared sensitivity or an
  unknown one is above every ceiling and is hidden. An unknown `sensitivity_max` argument is `invalid_arguments`;
  an unknown `--sensitivity-max` stops the server at start. Test: `TestGateTable`, rows "sensitivity: ...";
  `TestSearchErrors`.

### M6. Unknown kinds are served

- **Reference:** refuses the content of `skill`, `service` and `executable` (`content.ts:49-54`) and serves every
  other kind, including one it does not know.
- **Specification:** "Unknown `kind` values MUST be silently ignored by parsers" (`SPEC.md:1782`).
- **dkcp:** content is served for `knowledge`, `schema`, `policy`, `playbook` and an absent kind. Every other kind
  is a pointer: listed, with `kind_not_servable` on a read. A kind added by a later version of the specification
  may be an executable one, so an unknown kind is not content. Test: `TestGateTable`, rows "kind: ...".

### M7. The bytes hashed and the bytes served must be one read

- **Specification:** C12 requires the hash to be verified "against the exact bytes being injected"
  (`SPEC.md:4748-4749`). It does not say that this takes one read, and it sets no size limit. The path rule is
  `SPEC.md:3943`; symbolic links are not mentioned there (finding T4).
- **dkcp:** `Catalog.Read` returns the bytes once, with a size limit, and the gate hashes those bytes and serves
  those bytes. A mismatch is `content_hash_mismatch` with the algorithm and both digests as data; an algorithm
  other than SHA-256, SHA-384 and SHA-512, or a value that is not a digest of its algorithm, is
  `content_hash_unsupported` (the content is not served: a hash the server cannot check is not a passed check).
  The size limit is checked by the catalog and again by the server. Test: `TestGateTable`, rows "hash: ..." and
  "size: ...". Reading through `os.Root` is the catalog's task (project rule 5).

### M8. A read refusal has no code

- **Reference:** every refused resource read is a thrown `Error` with a sentence (`server.ts:474`, `479`, `485`,
  `490`; `content.ts:42`, `50`, `61`). The MCP SDK turns each into the same JSON-RPC internal error. The sentences
  differ, so a client can tell "no such unit" from "outside its window" from "requires attestation", but only by
  matching English text.
- **dkcp:** a hidden or unknown unit is the SDK's own "Resource not found" error (code -32602), byte for byte the
  same as for a URI that was never registered. A unit the client may know about and may not read is JSON-RPC
  error -32050 with `data.code` set to the stable code and `data.uri` to the URI. MCP defines no error code for
  "the resource exists and is not served", so -32050 is dkcp's own choice inside the range the JSON-RPC
  specification leaves to implementations. Test: `TestGateTable` (column `resource_read`),
  `TestHiddenAndUnknownResourceAreTheSame`.

### M9. `temporal_query_conflict` on today's date

- **Specification:** the conflict is `as_of` "a date other than today" together with `include_all_temporal`
  (`SPEC.md:4463-4465`; "non-default `as_of`" at `SPEC.md:4085` and `SPEC.md:4765`).
- **Reference:** `if (asOf && includeAllTemporal)` (`server.ts:654`): any `as_of`, today's included, is a
  conflict.
- **dkcp:** follows the text. `as_of` naming the current UTC day with `include_all_temporal: true` is accepted; a
  datetime, which names an instant and not the day, is a conflict. Test: `TestSearchErrors`,
  `TestSearchTodayAsOfWithAllTemporalIsNotAConflict`.
- **Gap:** "today" needs a time zone. C18 says UTC for federation (`SPEC.md:4774-4775`); §15.13 does not say it
  for the conflict rule. dkcp uses UTC for both.

### M10. `as_of`: a date in one place, a date or datetime in another

- **Specification:** the request table types `as_of` as "ISO 8601 date" (`SPEC.md:4084`); C18(f) says "a valid
  ISO-8601 date/datetime" (`SPEC.md:4780`).
- **Reference:** accepts a date followed by anything made of digits and `:.+-Z` (`server.ts:177`), then lets
  `Date` parse it. Its error message says "must be an ISO-8601 date (YYYY-MM-DD)" (`server.ts:663`).
- **dkcp:** a date is the whole UTC day; an RFC 3339 datetime with an offset is an instant, and one without an
  offset is refused (finding Q7). Anything else, including `2026-02-30`, is `invalid_as_of`. Test:
  `TestSearchErrors`, `TestSearchAsOfMovesTheWindow`.

### M11. `include_all_temporal` and the content of an expired unit

- **Specification:** `include_all_temporal` returns "all units regardless of temporal validity" (`SPEC.md:4085`).
  It is a search flag; whether the content of a unit found this way may then be read is not said.
- **Reference:** `get_unit` and the resource read have no such flag and refuse the unit with
  `temporally_unavailable` (`server.ts:817-829`, `server.ts:484-486`).
- **dkcp:** the same, stated in the result: a hit outside its window carries its `temporal` block,
  `content_refusal: temporally_unavailable` and a warning `temporal_filter_bypassed`. An audit can see that the
  unit exists and when it was valid, and cannot read it. Test: `TestSearchIncludeAllTemporalShowsTheWindow`.
- **What follows for the other paths.** A unit outside its window is unlisted, not hidden: any client can see its
  id, its URI and its metadata by searching with `include_all_temporal`. So a read of such a unit may answer
  `temporally_unavailable` instead of "not found", and a page cursor of `resources/list` may hold its URI (the
  SDK builds the cursor from the last registered resource of a page, before the list filter runs). Neither tells
  a client anything the search does not. A hidden unit is different: it is never registered and has no id, alias
  or URI in the server (section 4, item 10). Test: `TestResourceListCursorsNameNoHiddenUnit`, which checks that
  the unit a cursor names is one the search shows.

### M12. The HTTP transport: loopback, Origin, Host and a token

- **Specification:** `SPEC.md` says nothing about a transport.
- **MCP specification (2025-11-25, transports):** a server "MUST validate the `Origin` header on all incoming
  connections", "SHOULD bind only to localhost" when run locally and "SHOULD implement proper authentication".
- **dkcp:** the default address is `127.0.0.1:8000`. An address that is not loopback is not bound without a
  bearer token of at least 32 characters, read from an environment variable or a file and compared in constant
  time. Every `Origin` not on the operator's allow list is refused with 403, and a `Host` that is not a loopback
  name is refused on a loopback connection. Tests: `TestHTTPRefusesToStartWithoutToken`,
  `TestHTTPTokenRuleUsesTheBoundAddress`, `TestHTTPBearerToken`, `TestHTTPOrigin`, `TestHTTPHost`.
- **Not covered:** the transport is plain HTTP. On another address than loopback the token crosses the network
  readable unless a proxy with TLS is in front. The command says so at start.
- **The token file.** On Unix the command warns when the file given with `--bearer-token-file` can be read by
  other users. On Windows the permission bits Go reports (0666 or 0444) do not say who can read a file, so the
  command cannot tell and warns about nothing: the operator protects the file with an ACL. The help text says
  so.

### M13. Manifest text in the server's name

- **Reference:** the server is named `kcp-<project slug>` (`server.ts:435`). The slug is manifest text with
  everything but `a-z0-9` replaced (`mapper.ts:66-71`), so it cannot carry a sentence, but it is still chosen by
  the publisher and shown to the model as the server's identity. The prompts `sdd-review` and `kcp-explore` build
  their text from an argument of the client (`server.ts:1052-1166`).
- **dkcp:** the name is the constant `dkcp`. The instructions are a constant plus the trust tier, which is one of
  four fixed words. The tool descriptions and schemas are constants. Manifest text reaches a client only inside
  results and resource entries, cut to a length and with control characters removed in listings. Test:
  `TestNoManifestTextInDescriptions`, with a catalog whose every field is an injection.

### M14. The unit id `manifest`

- **Reference and dkcp:** the index is `knowledge://<slug>/manifest` (`mapper.ts:78`) and a unit is
  `knowledge://<slug>/<id>` (`mapper.ts:74`). A unit with the id `manifest` has the URI of the index. In the
  reference the index wins on a read (`server.ts:459`) and the list has two entries with one URI.
- **Specification:** the URI scheme is not in `SPEC.md`, so nothing reserves the id.
- **dkcp:** the index keeps the URI; the unit is not a resource and is still reachable with `get_unit`. Ids
  outside `[a-z0-9.-]` are percent-encoded in the URI; the reference concatenates them. Test:
  `TestUnitIDsThatAreNotPlain`.

### M15. The project slug can be empty

- **Reference:** a project name with no ASCII letter or digit gives the slug `""` and the URIs
  `knowledge:///manifest` (`mapper.ts:66-71`).
- **dkcp:** the same rule, character for character, and the slug `kcp` when the result is empty. Test:
  `TestProjectSlug`.

## 2. Where dkcp's surface departs from the reference on purpose

A client written for `kcp-mcp` works unchanged in these respects: the resource URIs, the resource entries (name,
title, description lines, MIME type, audience and priority annotations), the tool names, every argument of the
three tools, the text content of every tool result (a JSON array of results; the unit's text; the alias note
`{"matched_alias", "canonical_id"}`; the binary placeholder; an error as `{"error": code, "message": ...}`), and the
error codes `temporal_query_conflict`, `invalid_as_of`, `temporally_unavailable` and `attestation_required`.

It sees a difference here:

| What | Reference | dkcp | Why |
|---|---|---|---|
| Structured content | none | the envelope `{results, warnings, error}` of finding Q10, with `trust` | Q10; the text content keeps the reference shape |
| A search result | `id` | `id` and `unit_id`, `source_manifest` | Q10: the specification says `unit_id` (`SPEC.md:4101`), the reference says `id` (`server.ts:141`) |
| Empty `query` | text "Please provide a search query." (`server.ts:668-677`), `query` required (`server.ts:555`) | every candidate is returned, `query` optional | §15.2: `terms` defaults to `[]` (`SPEC.md:4074`) |
| No match | a sentence | `[]` | M2 |
| Unknown argument | ignored | ignored, with a warning `unknown_argument` | a client learns that `federation_scope` did nothing |
| Wrong argument type | coerced (`String(args.query)`, `server.ts:645`) | `invalid_arguments` | a stable code, no guess |
| Number of results | 5, fixed (`server.ts:769`) | the engine's default, or `limit` | design §5 |
| Server name | `kcp-<slug>`, version `0.6.0` | `dkcp`, its own version | M13 |
| Resource read of a refused unit | internal error with a sentence | not found, or -32050 with a code | M8 |
| Resource `_meta` | none | `io.descoped.dkcp/unit_id`, `content_hash`, `content_verified`, `trust_tier`, `warnings` | content comes with its id and its hash |
| The index | every field of a unit (`mapper.ts:252-374`) | the fields the catalog port carries, gated | M1; see section 6 |
| `list_manifests` | the federation entries | the same, plus `served`: every manifest loaded, its tier and whether it is served | a refused source is named with its reason |
| Trust | none | `trust_tier` on every result, the tier of the unit's own manifest | M22 |
| Limits | none | a batch, a message, a call and an answer are bounded, each with a code | M18 to M21 |
| Tools | also `get_command_syntax`, `resolve_grant_ceiling` | not present | outside this task |
| Prompts | `sdd-review`, `kcp-explore` | none | M13; outside this task |
| HTTP | one shared session | loopback by default, Host, Origin and token checks, no session | M12 |

The text content and the structured content of one result differ on purpose: MCP says a tool that returns
structured content SHOULD also return the serialised JSON as text. dkcp returns the reference server's text
instead, because the text is what an existing client parses. When there are warnings, a second text block
`{"warnings": [...]}` follows; the first block is unchanged.

## 3. What the specification does not say about serving

1. **The MCP surface is not specified.** `search_knowledge`, `list_manifests` and the scheme `knowledge://` do not
   occur in `SPEC.md`. `get_unit` occurs three times, each time as an example (`SPEC.md:1722`, `1729`, `4869`).
   The surface a client depends on is defined only by the reference code. A second server cannot be checked for
   compatibility against a text. Proposed: a normative annex with the resource URIs, the three tools, their
   arguments and their result shapes.
2. **`query` against `terms`.** The specification's request has `terms`, a list (`SPEC.md:4074`). The reference
   tool has `query`, a string split on white space (`server.ts:680`). This is finding Q12. dkcp accepts both and
   passes both to the engine; the engine applies `query.SplitQuestion`.
3. **Which paths a filter binds.** C18 and C20 name "every retrieval path" (`SPEC.md:4778-4779`,
   `SPEC.md:4792-4793`). The sensitivity ceiling, the deprecated filter and the audience filter are defined only as
   query fields (`SPEC.md:4075-4080`). Whether a server-wide ceiling exists, and whether it binds a point lookup,
   is not said. dkcp: a server setting binds every path; a query argument narrows a search further.
4. **What a refusal may reveal.** No rule says whether a server may confirm that a unit exists when it refuses
   its content. dkcp splits the gates in two: a unit hidden by audience, by the ceiling, by a refused manifest or
   by `--no-deprecated` does not exist for the client; a unit refused for its window, its kind, its access, its
   hash or its size is listed and its refusal has a code. A unit outside its window is not in a default listing,
   and `include_all_temporal` shows it, so its refusal is `temporally_unavailable` and not "not found".
5. **A failed federation source.** §16.2 gives the tiers; nothing says what a server does with a federation source
   whose tier is `failed` while the primary manifest is good. dkcp serves the primary manifest, hides every unit
   of the failed source, and names the source in `list_manifests` by its id in the primary manifest's `manifests`
   block, its tier and the verifier's reasons. Nothing the refused manifest says about itself is shown, its
   project name included. Its units claim no id and no alias, so they cannot take one from a served unit.
6. **Ids across manifests.** The reference merges every manifest into one id namespace and the first loaded
   wins. The specification does not say that a federation source may not redefine an id of the primary manifest.
   dkcp keeps the merged namespace for compatibility and returns `source_manifest` with every result. Only a unit
   that is not hidden claims an id or an alias, in load order; an id wins over an alias. So when the primary
   manifest's unit `x` is hidden (by audience, by the ceiling, as deprecated) and a federation source has a
   visible `x`, the client gets the source's `x`, marked with its `source_manifest`. The other choice, letting
   the hidden unit keep the id, would tell a client who knows the source that the primary manifest hides an `x`.
7. **Limits.** No size limit for served content, no limit on the number of results and none on the length of a
   query. dkcp: 1 MiB of content by default, 1 MiB per request, and bounds on every argument, on a batch, on a
   call's time, on the calls in flight and on the size of an answer (M18 to M21).
8. **`Content-Type` of a unit.** The reference derives the MIME type from `content_type`, then `format`, then the
   file extension. The specification lists the fields and gives no order. The catalog port leaves the decision to
   the parser (`Unit.MIMEType`); the server falls back on `text/plain` and serves bytes that are not UTF-8 as a
   binary resource whatever the type says.

## 4. The Go SDK (`github.com/modelcontextprotocol/go-sdk` v1.9.1)

1. **The typed `AddTool` cannot return a coded error with structured content.** It validates the arguments
   itself with messages that have no stable code, refuses undeclared arguments for a struct (the schema gets
   `additionalProperties: false`), and drops the structured content when the handler sets `IsError`. dkcp uses
   the low-level `Server.AddTool` with constant schemas and its own argument decoding.
2. **`Server.AddResource` panics on a URI it cannot parse.** A unit id is manifest text. dkcp percent-encodes the
   id and checks the URI with `url.Parse` before registering.
3. **The resource list is static.** Resources are registered once; `resources/list` cannot be filtered per
   request. dkcp registers every unit that is not hidden and filters the list for validity windows in a receiving
   middleware, which type-asserts the result and answers with an error when the type is not the expected one.
4. **No error code for a refused resource.** `ResourceNotFoundError` is the only helper. See M8.
5. **A line that is not a JSON-RPC message ends a stdio session, and the SDK writes no answer.** dkcp reads each
   line before the SDK does and answers it with -32700 or -32600 and a code; the session still ends, because after
   such a line the two sides may not agree where a message starts. A message that is well formed and breaks a rule
   (a repeated key, more than 64 levels, a batch over 16) is answered and the session goes on. A caller of
   `Server.Run` with a transport of its own has only the SDK's behaviour, pinned by
   `TestTooDeepMessageEndsTheSession`: 1000 levels end the session.
6. **Stateless HTTP mode is documented as "still being defined".** dkcp uses it (`Stateless: true`,
   `JSONResponse: true`) because the server keeps nothing per client and sends nothing on its own. A client that
   insists on a session id will not get one. `GET` and `DELETE` answer 405.
7. **The SDK's DNS rebinding protection has no allow list.** It refuses every `Host` that is not loopback on a
   loopback connection. A proxy on the same machine that forwards the public name is refused. dkcp applies the
   same rule in its own middleware with `--allow-host`, and turns the SDK's check off only when an allowed host
   is configured.
8. **The SDK sets `Cache-Control` on its responses** and overwrites a value set by a middleware in front of it.
   dkcp sets `no-store` on its own refusals only.
9. **A tool call is not cancelled when the HTTP request is**, for protocol versions before 2026-07-28
   (`PropagateRequestCancellation` applies from that version). The SDK also has no option for a deadline, for the
   number of requests at a time, for the size of a batch or of an answer, and it does not recover a panic. dkcp
   does all of these in a receiving middleware (`calls.go`) and in front of the SDK (`message.go`).
10. **A middleware filters a result after the SDK has built it from registered state.** The page cursor of
    `resources/list` is base64 of a gob-encoded struct holding the URI of the last registered resource of the
    page (`mcp/server.go:2530-2565`). A filter that removes a resource from a page does not remove it from the
    cursor, and a page whose resources are all filtered out comes back empty with a cursor. The rule dkcp draws
    from it: what must not be seen must not be registered. A filter at request time is only for what a client
    may know and is not shown now. Every other answer the SDK builds from its own state was checked the same
    way (the tool list, resource templates, prompts, `server/discover`, the `initialize` result, subscribe and
    unsubscribe, completion, errors that repeat a URI or a name, and notifications):
    `TestNothingTheSDKBuildsNamesAHiddenUnit`.
11. **Every list and every resource read is marked cacheable by anyone.** From protocol version 2026-07-28 these
    results carry `ttlMs` and `cacheScope`, and the SDK fills in `cacheScope: "public"`: "any client or
    intermediary MAY cache and serve the response". For a server whose answers depend on gates, on the day and on
    a bearer token that default is wrong. dkcp sets `cacheScope: "private"` and `ttlMs: 0` on all of them with
    `ServerOptions.SetCacheable`. Test: `TestNoAnswerMayBeCachedForOthers`.
12. **The in-memory client negotiates protocol 2026-07-28**, where `ping` is not supported and logging
    (`logging/setLevel`, `notifications/message`) is deprecated. dkcp sends no log message to a client on any
    version; its log is the operator's.
13. **Tool arguments reach the handler as the bytes the client sent**, repeated keys included, and
    `encoding/json` keeps the last value of a repeated key. dkcp reads the message token by token first and
    refuses a repeated key anywhere in it (M19). Tests: `TestScreen`, `TestDuplicateKeysAreRefused`.

## 5. For `docs/spec-findings.md`

Candidates for a finding of their own, each with a proposed change to the specification:

- **M1 (new, trust or query group).** A filter a server applies must bind every retrieval path. Proposed: a
  conformance rule next to C18 and C20: "a server-side audience or sensitivity filter MUST be enforced on
  resource enumeration, resource read, point lookup and search alike".
- **M2 (new).** An error or an empty result MUST NOT enumerate unit ids.
- **M3 (extends T8).** Whether restricted content is gated should not depend on the manifest that is being
  gated. Proposed: C20 binds every server that serves `access: restricted` content; `require_attestation` only
  says which credential.
- **M4 and M5 (extend R3 and Q8).** "Silently ignored by parsers" for `access` and `sensitivity` needs the
  sentence that a consumer applying a gate reads an unknown value as the most restrictive one.
- **M7 (extends the integrity findings).** C12 should say that the bytes hashed and the bytes served are one
  read, and that a server follows no symbolic link out of the manifest's directory.
- **M9 and M10 (extend Q7).** One definition of `as_of` (date or datetime, time zone) and of "today" for the
  conflict rule.
- **Section 3, item 1 (new, priority 1).** The MCP surface belongs in the specification or in an annex.

**Fixtures.** The formats of `conformance/proposed/` hold a manifest and what a parser, a validator, the query engine
or the federation resolver makes of it. None holds a request to a server and its answer.

- **M1 to M17** need the real catalog and are not written here. The cases are the rows of `TestGateTable`: each row is
  one manifest, one unit and the expected result on five paths.
- **M23** (a unit id twice): the pair `identifiers/duplicate-unit-id`. The parsed manifest has the first unit only, so a
  catalog that follows it never gives the server the id twice.
- **M24** (a source and its entry): the vectors `duplicate-id-first-wins` and `superseded-by-a-duplicated-id` in
  `vectors/federation/declared-entries.json` pin two entries with one id. A source without an entry has no case: the
  resolver takes its sources from the entries, so no manifest can produce one. Only a catalog that is wrong can.
- **M26** (`content_type`): the pair `content-type/not-a-media-type`. What the server serves instead is not in the format.
- **M18 to M21, M28** are about a JSON-RPC message and the limits of a server, and no manifest is involved. **M22, M25,
  M27 and M29** are about what a server writes in an answer. All of them are pinned by the tests of
  `cmd/dkcp/internal/mcpserver`: `message_test.go`, `calls_test.go`, `engine_test.go`, `intake_test.go`, `text_test.go`.
  A format for a server, with a manifest, a request and its answer, is part of the annex that M0 proposes.

## 6. Decisions the real catalog has to honour

- `Catalog.Units` returns the effective `Access` and `Sensitivity`, with the root defaults merged, and `""` only
  when neither the unit nor the root declares one. The gate reads `""` access as public and `""` sensitivity as
  unknown.
- `Catalog.Read` reads through `os.Root`, stops at the limit and returns `ErrTooLarge`, `ErrOutsideRoot` or
  `ErrNoContent`, or an `*Error` with one of dkcp's codes, which the client gets. Any other error becomes
  `content_unavailable`. The text of an error goes to the log only.
- A unit that is hidden (its manifest is refused, or the audience, the ceiling or `--no-deprecated` hides it) is
  decided once, when the server is built, from the unit, its manifest and the configuration. It gets no id, no
  alias and no resource URI. The rules that hide must therefore never depend on the time or on a request; a
  rule that does belongs after them in `gate.decide`.
- `Catalog.Search` scores only `SearchRequest.Candidates`. The server drops every result, exclusion, substitution
  and load order entry that is not a candidate, and logs it as an error of the engine.
- `Temporal.NotBefore` and `NotAfter` are inclusive instants; a date bound covers its whole UTC day; `Invalid`
  marks a bound that cannot be read, and such a unit is never inside its window.
- The index carries the unit fields of the port. The reference index carries more (`action_scope`,
  `load_eligible`, `steps`, `format`, `content_type`, `language`, `validated`, `update_frequency`, `supersedes`,
  `auth_scope`, `payment`, and the root blocks). When the manifest model exists, the port needs those fields, or
  a JSON form of the unit that the server can filter.
- `Catalog.Units` returns no id twice, `Catalog.Manifests` no manifest id twice and no source without its entry in
  the `manifests` block. The server refuses a manifest that breaks this (M23, M24).
- `Unit.NotFor` holds the unit's `not_for` list. A caution of the engine is returned only when it is
  `not_for match: '<entry>'` with an entry of that list (M27).
- Every method of the catalog returns when its context ends. One that does not keeps one of 32 places until it
  returns, and the server answers `server_busy` when all are taken.
- A panic in a goroutine that the catalog starts itself ends the process: the server can recover only its own.

## 7. The ten observations of the review

Section 4 of [`mcp-review.md`](mcp-review.md) lists behaviour that is no defect. What was decided:

1. **Start errors without a code:** fixed. Every start failure has a code (`config_invalid`, `catalog_failed`,
   `catalog_invalid`, `catalog_too_large` and others).
2. **A refused source that cannot be read stops the server:** stays. Without its units the server does not know
   which ids it must not name.
3. **One-line inputs that end a session:** each is answered with a code now; the session still ends (section 4,
   item 5).
4. **No limit on units, manifests or connections:** fixed: 20,000 units, 51 manifests, 256 HTTP connections.
5. **The separator in a description:** stays. The description is text for a person, in the shape of the reference
   server; the index has the lists.
6. **Ids that cannot be asked for:** fixed. A unit whose id is longer than 512 bytes or not UTF-8 is not listed.
7. **A declared hash compared without regard to case and white space:** stays. Hexadecimal has no case, and the
   digest must still be equal.
8. **The token file:** stays, with the warning. Who may read the file is the operator's decision.
9. **Two SHOULD rules:** the caution on a bypassed window is given (M29). Supersession between units stays with the
   query engine, which knows the other filters of the query.
10. **Filters of one query:** fixed. `audience`, `scope` and `sensitivity_max` are checked on the results.
