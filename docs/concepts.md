---
title: "Concepts"
description: "What the Knowledge Context Protocol (KCP) is, what a manifest contains, and what dkcp does with it."
order: 20
---

# Concepts

The Knowledge Context Protocol (KCP) is a file format that describes the documents of a project for AI agents. The file
is called `knowledge.yaml`, and it is the **manifest** of the project. dkcp creates, checks, queries and serves
manifests.

## Why a manifest

An agent has limited context, so it cannot load all documentation for every task. File names and full-text search do not
say which document answers a question, whether it is current, or who may read it. A manifest states this for each
document, and an agent can read it before it opens any file.

## Units

A manifest is a list of **units**. A unit is usually one document:

```yaml
units:
  - id: docs-rollback
    path: docs/rollback.md
    intent: How do I return to the previous version after a bad deployment?
    triggers: [rollback, roll back, undo]
    scope: project
    audience: [human, agent]
    depends_on: [docs-deploy]
```

`intent` is the question that the document answers. `triggers` are search terms. `depends_on` names documents to read
first. [Write a manifest](user/manifest.md) describes the fields.

## How an agent uses it

```mermaid
flowchart LR
  Q[Question] --> D[dkcp]
  M[knowledge.yaml] --> D
  D --> R[Ranked list of documents]
  R --> L[Agent loads the first ones]
```

An AI assistant normally does this through the [MCP server](user/mcp-server.md). A script or a CI job uses the
[command line](user/query.md), and a Go program uses the [library](user/go-library.md).

## Keeping it correct

- **Hashes and sizes** are computed. `dkcp sync` updates them, and `dkcp check` fails a [CI](user/ci.md) build when the
  manifest does not match its files.
- **`intent`, `triggers` and `not_for`** need a person who knows the document. An AI model can
  [generate a draft](user/ai-authoring.md), and a person reviews it.
- **[Retrieval evaluation](user/evaluation.md)** shows whether real questions return the right document.

## Trust

A manifest can come from another team or another company. Its author can [sign it](user/signing.md), and you decide
which keys you trust. A valid signature shows who signed the manifest and that it has not changed since. It does not
show that the documents are correct.

## Where dkcp uses an AI model

Validation, queries, hashes, signatures and trust decisions use no AI model, and the same input gives the same result.
Only `draft`, `review`, `summarize`, `eval generate`, `tune`, `index` and the `hybrid` scorer call one. There is no
default provider, so nothing is sent before you configure one.

## dkcp and other KCP tools

KCP has a [specification](https://github.com/Cantara/knowledge-context-protocol) and reference implementations by its
authors. dkcp is an independent implementation, written from the specification, currently version 0.34. It uses the same
file format, so you can use it together with other KCP tools.
