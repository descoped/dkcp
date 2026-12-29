---
title: "MCP server"
description: "Serve Knowledge Context Protocol (KCP) units to MCP clients with dkcp mcp, over stdio or HTTP."
order: 40
---

# MCP server

`dkcp mcp` serves the [units](../glossary.md) of a Knowledge Context Protocol (KCP) manifest to Model Context Protocol
(MCP) clients. It provides tools for keyword search and content retrieval, over stdio or HTTP.

## Client configuration

Most MCP clients start a stdio server as a child process and use this configuration format:

```json
{
  "mcpServers": {
    "acme-docs": {
      "command": "/absolute/path/to/dkcp",
      "args": ["mcp", "--agent-only", "/absolute/path/to/knowledge.yaml"]
    }
  }
}
```

Use absolute paths: the client sets the working directory. `--agent-only` hides units whose `audience` does not include
`agent`.

The server reads the manifest once, at startup. After a change to the file, it logs `manifest_changed` and continues to
serve the loaded version. Restart the server to load the new version.

## Tools and resources

| Tool | Returns |
|---|---|
| `search_knowledge` | the units that match a query, with scores and without content |
| `get_unit` | the content of one unit, by `id` or alias |
| `list_manifests` | the [federated manifests](composition-and-federation.md) and whether each one is served |

`search_knowledge` uses the keyword search of [`dkcp query`](query.md) and supports a token budget and most of its
filters. It returns at most 5 units by default, or all matches within the budget if `max_token_budget` is set. It
excludes deprecated units unless `exclude_deprecated` is `false`.

`excluded` in the result is the number of excluded units by code. `dkcp explain <code>` describes a code, and
`dkcp query --show-excluded` lists the units. If there is no result, `hint` contains the reason:

```json
{
  "results": [],
  "hint": {
    "code": "no_match",
    "message": "No unit matches the query. Search again with other keywords. If the field excluded has the code of a filter of the request, search without this filter."
  },
  "excluded": {
    "no_match": 2
  }
}
```

| `hint.code` | Reason |
|---|---|
| `no_match` | no unit matches the query |
| `filtered` | a filter or a rule of the manifest, such as `not_for_strict`, excludes every unit that can match |
| `over_budget` | units match, but none fits `max_token_budget` |

Units that the server hides are not in `excluded` and do not change `hint`.

Each unit is also an MCP resource, such as `knowledge://acme/docs-rollback`. The resource `knowledge://acme/manifest` is
a JSON index of the units.

## HTTP transport

```console
$ dkcp mcp --transport http --port 8787 knowledge.yaml
dkcp mcp: listening on http://127.0.0.1:8787/mcp
```

Example request:

```sh
curl -s http://127.0.0.1:8787/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/call",
       "params":{"name":"get_unit","arguments":{"unit_id":"docs-rollback"}}}' \
  | jq '.result.structuredContent.results[0] | {id, trust_tier, content_verified}'
```

```json
{
  "id": "docs-rollback",
  "trust_tier": "unsigned",
  "content_verified": "verified"
}
```

`content_verified` is `verified` if the content matches the content hash in the manifest, and `absent` if the unit has
no content hash.

The default address is `127.0.0.1:8000`. To listen on a non-loopback address:

1. Set the address with `--listen <host:port>`.
2. Store a random token of at least 32 characters in an environment variable or a file, and set
   `--bearer-token-env <variable>` or `--bearer-token-file <file>`. The server does not start without a token.
3. Terminate TLS in a reverse proxy. The server uses plain HTTP.
4. Allow the public host name with `--allow-host`, and the origin of each browser client with `--allow-origin`.

## Content access rules

At startup the server validates the manifest and verifies its [signature](signing.md). It does not start if either
fails. It serves unsigned manifests unless `--require-trusted` is set. Every result contains the trust tier.

These flags hide units from all tools and resources. `get_unit` returns `unit_not_found` for a hidden unit:

| Flag | Hidden units |
|---|---|
| `--agent-only` | `audience` does not include `agent` |
| `--sensitivity-max <level>` | `sensitivity` is above the level or not set |
| `--no-deprecated` | deprecated units |

With `--sensitivity-max`, `list_manifests` and the index also exclude federated manifests without a unit within the
level, because the name and address of a manifest can identify a private project. A federated manifest that cannot be
loaded is excluded too. The server logs the `id` of each one at startup.

Search results include the following units, but the server refuses to return their content. `content_refusal` in the
search result contains the code:

| Condition | Code |
|---|---|
| `kind` is `skill`, `service`, `executable` or unknown | `kind_not_servable` |
| the manifest denies read access | `unit_read_denied` |
| the manifest requires an approval | `unit_approval_required` |
| the unit has a processing restriction other than `no-ai-training` | `unit_restriction_not_cleared` |
| `access` is `restricted` | `restricted_not_served` |

[Access control](access-control.md) describes these fields and the flags for approvals, restrictions and attestation.

The server checks these conditions only when a client requests the content:

| Condition | Code | Fix |
|---|---|---|
| content hash mismatch | `content_hash_mismatch` | review the change, run `dkcp sync --write` and restart the server |
| content larger than 1 MiB | `content_too_large` | increase `--max-content-bytes` |
| playbook without `load_eligible: true` | `kind_requires_grant` | set `load_eligible: true` |
| playbook, trust tier below `trusted` | `grant_requires_trusted_tier` | [sign](signing.md) with an allowlisted key |

Search results exclude units outside their validity period unless `include_all_temporal` is `true`. `get_unit` returns
`temporally_unavailable` for them.

## Startup errors

| Code | Cause | Fix |
|---|---|---|
| `manifest_not_found` | no file at the path | use an absolute path |
| `manifest_invalid` | validation errors in the manifest | run `dkcp validate` |
| `manifest_refused` | trust tier `failed`, for example after a change to a signed manifest | sign the manifest again |
| `manifest_untrusted` | `--require-trusted` is set and the trust tier is below `trusted` | see [Signing](signing.md) |
| `bearer_token_required` | non-loopback address without a token | set `--bearer-token-env` or `--bearer-token-file` |

## Limitations

- The server is read-only. It sends no requests to other hosts and calls no LLM.
- MCP clients usually send the returned content to an LLM. The server cannot detect or prevent this.
- The server also serves unreviewed units. Run `dkcp check --strict` in [CI](ci.md) to detect them.
- Usage logging is disabled by default. `--usage-log` enables the local [usage log](usage-log.md).
- Not supported: semantic search.
- Not supported: more than one manifest per server, except through
  [composition and federation](composition-and-federation.md).
- Not supported: permissions per user. Every client with the token has access to all served units.
