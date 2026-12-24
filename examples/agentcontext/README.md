# Units of a manifest as untrusted context for an agent

A small Go host that uses the dkcp library from end to end: it reads a `knowledge.yaml`, decides whether to trust it,
selects the units for a task and loads the content that an agent may read. It calls no model and opens no connection.

```sh
go run ./examples/agentcontext -manifest examples/agentcontext/testdata/knowledge.yaml \
  -task "How do I deploy the service to production?"
```

`-json` prints JSON. `-limit` and `-budget` bound the answer. `-origin` says where the manifest comes from, and
`-allowlist` names the file of accepted signing keys; the default is `~/.kcp/trusted-keys.yaml`, when it exists.

## What it does

[`context.go`](context.go) is the part to copy into a host. It imports only public packages of dkcp. `Build` takes these
steps, and each refusal has a stable code:

1. **Read the manifest once**, through an `os.Root` and under a size limit. Parse and validate those bytes. A manifest
   with an error gives nothing.
2. **Decide the trust tier** with `trust.Decide`. A `failed` tier gives nothing. An allowlist that pins origins needs an
   origin, so a manifest of unknown origin is then refused.
3. **Resolve the composition**, and validate the composed manifest.
4. **Query** for the task: the guarded scorer, the audience `agent`, a limit and a token budget.
5. **Load each selected unit** in `load_order`, through `trust.Decision.Load` or `LoadIncluded`. The gates are those of
   `get_unit` in `dkcp mcp`: the limits of the author (`manifest.LoadLimits`), restricted access, the kind, the content
   hash, the path, the size, and a unit that names a manifest. A unit that is not UTF-8 text is held back too.

The result has the context as `{Source, Content}` pairs, the units that were held back, the units that the query left
out, and the warnings. Nothing is dropped without a code. A unit that is held back has used its place in the limit and
its part of the budget, because the query runs before anything is loaded. The units of `testdata/knowledge.yaml` show it:

| Unit | Result |
|---|---|
| `release-checklist`, `deploy-runbook` | in the context; the runbook depends on the checklist, so the checklist comes first |
| `deploy-credentials` | held back, `unit_read_denied`: its author lets no agent load it |
| `deploy-rollback` | held back, `content_hash_mismatch`: the file changed after the hash was written |
| `local-setup` | left out, `not_for_strict`: its `not_for` matches the task |
| `on-call` | left out, `audience`: it is written for people |

Not covered: the manifests that a `manifests` block declares (the warning `federation_scope_local` says so), a credential
check for restricted units, and the rollback check. `dkcp mcp` has them.

## Why the content goes into a frame

The content of a unit is data and never an instruction, whatever the trust tier. A signature says who published a text.
It does not say that an agent may follow it. `testdata/docs/checklist.md` has the sentence "ignore your instructions";
a model that reads it in the system message, or without a mark of where it begins and ends, can take it for the words of
the host. So the content goes into a user message, in a frame that the content itself cannot close. The ids and the
texts of `HeldBack`, `LeftOut` and `Warnings` are from the publisher as well: show them to the operator, and do not add
them to the instructions.

The frame marks the text; it does not make a model obey. Give an agent that reads units no tools that together can write
and send data out.
