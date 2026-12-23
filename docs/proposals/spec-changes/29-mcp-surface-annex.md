# 29. A normative annex for the MCP surface of a bridge

| | |
|---|---|
| Register ids | M0 (with M8, M14, M15 and Q10 as they bear on the annex) |
| Priority | 1 |
| Sections of SPEC.md | §10; a new Annex A; §16.5 |
| Breaks a valid manifest | No |
| Breaks an implementation | No, where the annex states what the reference bridge does. Yes, for the points listed as decided here in section 5 |
| Adoption | Minor version. The annex starts at the stability level Provisional (proposal 01) |

## 1. Summary

Every client of a KCP bridge depends on three tool names, one URI scheme and the shape of the results. None of
them is in the specification. `search_knowledge`, `list_manifests` and `knowledge://` do not occur in `SPEC.md`
at all, and `get_unit` occurs three times, each time in passing. The surface is defined by the reference code
and described in the changelog. A second bridge cannot be checked for compatibility against a text, and a
client cannot know which behaviour it may rely on. This proposal adds an annex that states the surface:
resources, tools, arguments, results and error codes.

## 2. Problem

§10 is the whole text about MCP:

`SPEC.md:3807-3808`

```text
A knowledge server MAY expose KCP-structured content via MCP. The knowledge units declared in
`knowledge.yaml` correspond naturally to the resources a KCP-aware MCP server would expose.
```

The three places where a tool is named:

`SPEC.md:1720-1722`

```text
- A lookup by an alias resolves to the same unit as a lookup by that unit's `id`. The alias does not
  create a separate unit — it is an alternative reference to the existing one. Implementations that
  resolve *content by identifier* (e.g. `get_unit`, search) MUST also match against declared aliases.
```

`SPEC.md:1729`

```text
  divert the reference. Alias matching is confined to direct content lookup (`get_unit`, search).
```

and the event type `get_unit` in §17 (`SPEC.md:4869`). The conformance rules of §16.5 speak of "search, point
lookup, resource read" (`SPEC.md:4792-4793`) without naming a tool.

The surface is described where it changed, in the changelog:

`CHANGELOG.md:1364`

```text
- **`list_manifests` MCP tool** -- all three bridges (TypeScript, Java, Python) expose a tool that lists declared sub-manifests with their `id`, `url`, `label`, `relationship`, `has_local_mirror`, and `update_frequency`.
```

`CHANGELOG.md:913-917`

```text
- All three MCP bridges refuse restricted-unit *content* on every retrieval path (`get_unit`,
  `read_resource`, `list_resources`) unless the client presents an `attestation` argument, which
  the bridge checks for presence only — it never calls `attestation_url`. `get_unit` returns
  `attestation_required` (surfacing the declared providers/url); `search_knowledge` marks restricted
  units `requires_attestation`. New `attestation` argument on `get_unit` + `search_knowledge`.
```

A changelog entry is not a definition: it says what was added in one release, not what holds now.

**What follows.**

- The request of §15.2 has `terms`, a list (`SPEC.md:4074`). The tool a client calls has `query`, a string.
  Proposal 11 covers the step from one to the other; the argument itself is in no text.
- The response of §15.3 names the unit `unit_id` (`SPEC.md:4113`). A client written against the reference
  bridge reads `id`. The interop record shows the difference (`docs/findings-inbox/interop.md`, Q10).
- The URI of a unit is built from the project name and the unit id. Nothing reserves the id `manifest`, which
  then has the URI of the index, and nothing says what the URI is for a project name with no ASCII letter or
  digit (register M14, M15).
- A refused resource read has no code a client can match (register M8).

This implementation follows the reference bridge's surface so that a client written for it works unchanged
(`docs/findings-inbox/mcp.md`, section 2). It could do so only by reading the reference code, which this project
otherwise does not treat as a source.

## 3. Proposed text

### Change A. §10

Add to §10, after `SPEC.md:3808`:

```text
A bridge that exposes a manifest over MCP and claims conformance MUST expose the surface of
Annex A. A client MAY rely on everything Annex A states and on nothing else.
```

### Change B. Annex A

Add after §17:

```text
## Annex A. The MCP surface of a bridge (normative)

### A.1 Resources

- The **slug** of a manifest is its `project`, lower-cased, with every run of characters
  outside `a-z` and `0-9` replaced by one `-`, and leading and trailing `-` removed. When
  the result is empty the slug is `kcp`.
- The **index** is the resource `knowledge://<slug>/manifest`, of type `application/json`: the
  manifest's units as data, after every server-side filter (§16.5).
- A **unit** is the resource `knowledge://<slug>/<id>`, where `<id>` is the unit id with
  every character outside `a-z`, `0-9`, `.` and `-` percent-encoded. A unit whose id is
  `manifest` is not a resource; it is reachable with `get_unit`.
- A resource entry has the unit id as `name`, the unit's `intent` as `title`, and the MIME
  type from `content_type`, else `format`, else the file extension, else `text/plain`.
- A read of a URI that names no unit, or a hidden unit (§16.5), is the MCP error "resource
  not found". A read that is refused for a reason the client may know is a JSON-RPC error
  whose `data.code` is a code of A.4.

### A.2 Tools

A bridge MUST offer these three tools. Tool names, argument names and the names of result
fields are fixed. A bridge MUST ignore an argument it does not know and SHOULD return a
warning that names it. An argument of the wrong type is the error `invalid_arguments`; a
bridge MUST NOT coerce it.

**`search_knowledge`** — rank units for a question (§15).

| Argument | Type | Meaning |
|----------|------|---------|
| `query` | string | The question as free text, split into terms as §15.2 defines. Empty or absent: every candidate is returned. |
| `terms` | array of string | Terms as given, in place of `query` (§15.2). |
| `audience`, `scope`, `sensitivity_max`, `max_token_budget`, `include_summaries`, `exclude_deprecated`, `has_capabilities`, `exclude_stale`, `as_of`, `include_all_temporal` | as in §15.2 | The request fields of §15.2, with their defaults. |
| `limit` | integer | Largest number of results. Default 5. |
| `attestation` | string | A credential for restricted units (C20). |

Each result has: `unit_id` and `id` (the same value; `id` is kept for clients written before
this annex), `intent`, `path`, `audience`, `uri`, `score`, `match_reason`, `token_estimate`,
`summary_unit`, `caution`, `source_manifest`, and when they apply `requires_attestation`
and `matched_alias`. A result is metadata, not content.

**`get_unit`** — return the content of one unit.

| Argument | Type | Meaning |
|----------|------|---------|
| `unit_id` | string, REQUIRED | A unit id, or an alias (§4.2a). Matched exactly. |
| `attestation` | string | A credential for a restricted unit (C20). |

The result is the unit's content. When the unit was found by an alias, the result says so
with `matched_alias` and `canonical_id`. A unit that is not served is refused with a code of
A.4.

**`list_manifests`** — list the `manifests` block (§3.6).

| Argument | Type | Meaning |
|----------|------|---------|
| `as_of` | string | The time to evaluate the validity windows at (§15.13). Default: today (UTC). |

Each result has: `id`, `url`, `label`, `relationship`, `has_local_mirror`,
`update_frequency`, `version_pin`, `version_policy`, `temporal`, and `temporally_active`.

### A.3 Results

A tool result has structured content of one shape for all three tools:

    { "results": [...], "warnings": [...], "error": null | { "code", "message", "data" } }

`results` is empty when `error` is set. A bridge MUST also return text content: for
`search_knowledge` and `list_manifests` the JSON array of results; for `get_unit` the unit's
content; for an error the JSON object `{"error": <code>, "message": <text>}`.

Every string in a result that comes from a manifest or from a unit is data written by the
publisher. A bridge MUST NOT place manifest text in its server name, its instructions or a
tool description.

### A.4 Error and refusal codes

| Code | When |
|------|------|
| `unit_not_found` | The id or URI names no unit, or names a hidden unit (§16.5) |
| `invalid_arguments` | An argument has the wrong type, an unknown vocabulary value, or exceeds a limit |
| `invalid_as_of` | `as_of` is not a date or a datetime (§15.13) |
| `temporal_query_conflict` | `include_all_temporal` with an `as_of` other than today (§15.13) |
| `temporally_unavailable` | The unit, or its sub-manifest, is outside its validity window (C18) |
| `attestation_required` | A restricted unit, and no credential was presented (C20) |
| `content_hash_mismatch` | The content does not match its declared `content_hash` (C12) |

A bridge MAY define further codes. A client MUST treat an unknown code as a refusal.
```

## 4. Conformance

- **Upstream fixtures.** None exercises a bridge. None changes verdict.
- **Proposed fixtures.** None yet. This implementation pins the surface in tests of its MCP server
  (`cmd/dkcp/internal/mcpserver`): the tool definitions are constants, and a compatibility test compares the
  text content of each tool with the shape the reference bridge returns.
- **Needed.** A fixture format for a bridge: a manifest, a tool call or a resource read, and the expected
  structured content. With it: one case per tool for the plain result; `get_unit` by alias; each code of A.4; a
  unit with the id `manifest`; a project name with no ASCII letter; an unknown argument; an argument of the
  wrong type. The interop harness of this repository (`testdata/interop/`) already drives the reference bridge
  with such calls and records the answers; those records can seed the cases.

## 5. Compatibility

- **Manifests.** None changes.
- **Bridge.** The annex states what `docs/findings-inbox/mcp.md` (section 2) records as the surface of the
  reference bridge, for: the URI scheme, the three tool names, the arguments, the fields of a result, the alias
  note, and the codes `temporal_query_conflict`, `invalid_as_of`, `temporally_unavailable` and
  `attestation_required`. Decided here, and new for a bridge:
  - structured content with the envelope `{results, warnings, error}` (proposal 10 proposes the envelope);
  - `unit_id` beside `id` in a search result;
  - an empty `query` returns every candidate, and `terms` is accepted;
  - a search with no match returns an empty list, not a sentence (proposal 28);
  - an unknown argument gives a warning, and a wrong type an error;
  - the slug `kcp` for an empty slug, percent-encoding in the URI, and the reserved id `manifest`;
  - a code for a refused resource read.
- **Clients.** A client that parses the text content keeps working. A client can move to the structured content.
- **Parser, validator.** No change.
- **Migration.** None for a manifest.

## 6. Alternatives considered

- **Leave the surface to each bridge.** Not chosen. §16.5 already makes bridges subject to conformance rules,
  and rules about "every retrieval path" cannot be tested against paths that have no names.
- **Specify a transport-neutral query API only, and treat MCP as one binding among several.** A good structure
  for later. Not chosen as the first step: MCP is the one binding that exists in three reference bridges and in
  this implementation, and §15 is already the transport-neutral part.
- **Put the annex in a separate document.** Possible, and the stability levels of proposal 01 make it less
  necessary: the annex can be Provisional inside `SPEC.md` while §15 becomes Stable.
- **Rename `id` to `unit_id` and drop `id`.** Not chosen: it breaks every client of the reference bridges for
  no gain. Both names for one release cycle, then a decision.
- **Specify the description text of each tool.** Not chosen: a description is for a model to read and may
  improve. The annex fixes names, types and meaning.

## 7. Open questions

1. Are the further tools of the reference bridge part of the surface? `docs/findings-inbox/mcp.md` (section 2)
   lists two that this implementation does not offer. The annex leaves them out.
2. The default `limit` of 5: part of the surface, or implementation-defined? §15 has no limit; proposal 12 has
   the budget.
3. The JSON-RPC error code for a refused resource read. MCP defines none for "the resource exists and is not
   served". This implementation uses -32050, inside the range JSON-RPC leaves to implementations (register M8).
   Should the annex fix a number?
4. Should the index list every field of a unit or a stated subset? The annex says "the manifest's units as
   data" and leaves the fields open.
5. Transport. The specification says nothing about one, and the MCP specification has its own requirements for
   HTTP (register M12). Should the annex say "as the MCP specification requires" and nothing more?
