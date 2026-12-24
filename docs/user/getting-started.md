---
title: "Getting started"
description: "Build dkcp, create a knowledge.yaml manifest for a project, and find a document by question."
order: 10
---

# Getting started

This page creates a Knowledge Context Protocol (KCP) manifest for a small project and uses it to find a document. You
need Go 1.27 or later. No AI provider is needed.

## Build dkcp

There are no packages yet, so build from source:

```sh
git clone https://github.com/descoped/dkcp.git
cd dkcp/cmd/dkcp
go build -o ../../bin/dkcp .
```

Add the `bin` directory to your `PATH`. `go install` does not work yet.

## Create a manifest

Run this in the root of your project. The example project, Acme, has three documents in `docs/`.

```console
$ dkcp init --write
knowledge.yaml: written with 3 units, each marked x-dkcp-review: scaffold; read them and run "dkcp accept"
```

`knowledge.yaml` now has one unit for each document. dkcp found the documents, read their headings and links, and
computed their hashes:

```yaml
  - id: docs-rollback
    path: docs/rollback.md
    intent: What does Roll back a deployment cover?
    format: markdown
    scope: project
    audience:
      - human
      - agent
    depends_on:
      - docs-deploy
    x-dkcp-review: scaffold
```

## Improve the units

The generated `intent` is only a start. Replace it with the question that the document answers, and add search terms:

```yaml
    intent: How do I return to the previous version after a bad deployment?
    triggers: [rollback, roll back, undo]
```

[Write a manifest](manifest.md) has more advice. An AI model can also
[generate a draft](ai-authoring.md) of these fields.

`x-dkcp-review: scaffold` marks a unit that nobody has reviewed. When you have reviewed a unit, remove the marker with:

```sh
dkcp accept docs-rollback
```

## Ask a question

```console
$ dkcp query "how do I undo a deployment?"
knowledge.yaml: 3 results from 3 units, scorer guarded
terms: "how", "do", "i", "undo", "a", "deployment"

1. docs-rollback (score 20)
   path:          docs/rollback.md
   matched:       intent, trigger
   tokens:        57
...
```

The best match is first. [Query](query.md) explains the score, the filters and the token budget.

## Check the manifest

```console
$ dkcp check
knowledge.yaml: clean (0 errors, 0 warnings, 0 infos)
```

After you change a document, run `dkcp sync --write` to update its hash and size. Run `dkcp check` in [CI](ci.md) to
find a manifest that is out of date.

## Next

- Connect an AI assistant with the [MCP server](mcp-server.md).
- Test real questions with [retrieval evaluation](evaluation.md).
