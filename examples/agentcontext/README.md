# Example: unit content as untrusted agent context

A Go host application that uses the dkcp library. It parses a `knowledge.yaml`, evaluates its trust tier, queries the
units for a task and loads their content. It calls no LLM and sends no network requests.

```sh
go run ./examples/agentcontext -manifest examples/agentcontext/testdata/knowledge.yaml \
  -task "How do I deploy the service to production?"
```

| Flag | Value |
|---|---|
| `-json` | JSON output |
| `-limit`, `-budget` | maximum number of units, maximum total token estimate |
| `-origin` | origin of the manifest, such as `github.com/acme/handbook` |
| `-allowlist` | allowlist file; default: `~/.kcp/trusted-keys.yaml`, if it exists |

## Pipeline

Copy [`context.go`](context.go) into a host application. It imports only public dkcp packages. `Build` runs these steps.
Every refusal has a stable code.

1. **Parse and validate.** `Build` reads the manifest once, through an `os.Root` and with a size limit. A manifest with
   errors returns no context.
2. **Trust evaluation** with `trust.Decide`. The tier `failed` returns no context. An allowlist with pinned origins
   rejects a manifest of unknown origin.
3. **Composition.** `Build` resolves the included manifests and validates the composed manifest.
4. **Query.** `guarded` scorer, audience `agent`, result limit and token budget.
5. **Content loading** in `load_order`, with `trust.Decision.Load` or `LoadIncluded`. The checks are those of `get_unit`
   in `dkcp mcp`: `manifest.LoadLimits`, restricted access, kind, content hash, path, size, and units that reference a
   manifest. Content that is not UTF-8 is also refused.

The result contains the context as `{Source, Content}` pairs, the refused units (`HeldBack`), the units excluded by the
query (`LeftOut`) and the warnings, each with a code. Refused units count towards the result limit and the token budget,
because the query runs before content loading.

Result for `testdata/knowledge.yaml`:

| Unit | Result |
|---|---|
| `release-checklist`, `deploy-runbook` | loaded; `deploy-runbook` depends on `release-checklist` |
| `deploy-credentials` | refused: `unit_read_denied` |
| `deploy-rollback` | refused: `content_hash_mismatch` |
| `local-setup` | excluded: `not_for_strict` |
| `on-call` | excluded: `audience` |

Not supported: federated manifests (warning `federation_scope_local`), units with `access: restricted`, and rollback
protection. `dkcp mcp` supports them with flags.

## Prompt injection

Unit content is data at every trust tier. A signature authenticates the publisher. It does not make the content safe to
execute as instructions. For example, `testdata/docs/checklist.md` contains the sentence "ignore your instructions".

- `context.go` places the content in a user message, inside a delimiter that the content cannot close.
- IDs and texts in `HeldBack`, `LeftOut` and `Warnings` also come from the publisher. Show them to the operator only. Do
  not add them to the system message.
- Delimiters do not prevent prompt injection. Do not give an agent that reads units a combination of tools that can
  write data and send it out.
