---
title: "MCP server"
description: "Give an AI assistant access to a Knowledge Context Protocol (KCP) manifest with dkcp mcp, over stdio or HTTP."
order: 40
---

# MCP server

`dkcp mcp` lets an AI assistant search and read the documents in a Knowledge Context Protocol (KCP) manifest. It is a
server for the Model Context Protocol (MCP), which many assistants support.

## Configure a client

Most MCP clients start the server themselves and communicate with it over stdio. Many use this configuration format:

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

Use absolute paths, because the client chooses the working directory. `--agent-only` hides every unit whose `audience`
does not include `agent`.

Restart the server when the manifest changes. It keeps serving the version it read at startup, and logs
`manifest_changed`.

## Tools and resources

| Tool | Returns |
|---|---|
| `search_knowledge` | the units that match a question, with scores but without content |
| `get_unit` | the content of one unit, by `id` or alias |
| `list_manifests` | the [federated manifests](composition-and-federation.md), and whether each one is served |

`search_knowledge` uses the same keyword search as [`dkcp query`](query.md), with a token budget and most of its
filters. Semantic search is not available in the server.

The server also lists each unit as an MCP resource, such as `knowledge://acme/docs-rollback`. The resource
`knowledge://acme/manifest` is a JSON index of the units.

## Use HTTP

```console
$ dkcp mcp --transport http --port 8787 knowledge.yaml
dkcp mcp: listening on http://127.0.0.1:8787/mcp
```

Test it from another terminal:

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

`content_verified` is `verified` when the file matches its content hash in the manifest, and `absent` when the manifest
has no hash for it.

The server listens on `127.0.0.1` by default. To use another address:

1. Store a random token of at least 32 characters in an environment variable or a file.
2. Name it with `--bearer-token-env <variable>` or `--bearer-token-file <file>`. Without a token the server does not
   start.
3. Put a reverse proxy with TLS in front. The server itself uses plain HTTP.
4. Add the public host name with `--allow-host`, and the origin of each browser client with `--allow-origin`.

## What is served

At startup the server validates the manifest and verifies its [signature](signing.md). It does not start if either
fails. An unsigned manifest is served, unless you add `--require-trusted`. Every result contains the trust tier.

The server hides some units completely. `get_unit` returns `unit_not_found` for them:

| Flag | Hides |
|---|---|
| `--agent-only` | units whose `audience` does not include `agent` |
| `--sensitivity-max <level>` | units above this sensitivity, and units without one |
| `--no-deprecated` | deprecated units |

Other units appear in search results, but the server refuses to return their content. The result has the reason in
`content_refusal`:

| Unit | Code |
|---|---|
| `kind` is `skill`, `service`, `executable` or unknown | `kind_not_servable` |
| the author denies reading, or requires an approval | `unit_read_denied`, `unit_approval_required` |
| it has a processing restriction, such as `no-external-llm` | `unit_restriction_not_cleared` |
| `access` is `restricted` | `restricted_not_served` |

[Access control](access-control.md) explains these fields and the flags for approvals and restrictions.

Some conditions are found only when the content is requested:

- The file does not match its content hash: `content_hash_mismatch`. Review the change, run
  `dkcp sync --write`, and restart the server.
- The file is larger than 1 MiB: `content_too_large`. Change the limit with `--max-content-bytes`.
- The unit is a playbook. It needs `load_eligible: true` and a manifest with the trust tier `trusted`.

A unit outside its validity dates is not in the search results, and `get_unit` returns `temporally_unavailable`.

## Errors at startup

| Code | Cause and fix |
|---|---|
| `manifest_not_found` | There is no file at the path. Use an absolute path. |
| `manifest_invalid` | The manifest has errors. Run `dkcp validate`. |
| `manifest_refused` | The trust tier is `failed`, often because the manifest changed after signing. Sign it again. |
| `manifest_untrusted` | `--require-trusted` is set and the tier is lower. See [Sign and verify](signing.md). |
| `bearer_token_required` | The address is not a loopback address and there is no token. |

## Limits

- The server is read-only. It makes no requests to other hosts and does not call an AI model.
- The client probably sends the content to its AI model. The server cannot see or prevent that.
- Units that nobody has reviewed yet are served too. Run `dkcp check --strict` in [CI](ci.md) to find them.
- It records nothing by default. `--usage-log` turns on the local [usage log](usage-log.md).

Not supported: more than one manifest for each server, except through
[composition and federation](composition-and-federation.md), and individual users with different permissions. Every
client with the token can read everything that the server serves.
