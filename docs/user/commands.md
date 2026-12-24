---
title: "Commands"
description: "All dkcp commands, their exit codes and their JSON output."
order: 15
---

# Commands

`dkcp <command>` works on `knowledge.yaml`, the Knowledge Context Protocol (KCP) manifest in the current directory.
`dkcp help <command>` describes the flags.

## Create and update

| Command | Purpose | Page |
|---|---|---|
| `dkcp init` | create a manifest from the documents of a directory | [Getting started](getting-started.md) |
| `dkcp sync` | update hashes, sizes and token estimates | [CI](ci.md) |
| `dkcp accept` | record that you have reviewed a unit | [CI](ci.md) |
| `dkcp draft` | generate `intent`, `triggers` and `not_for` with an AI model | [AI-assisted authoring](ai-authoring.md) |
| `dkcp review` | generate new fields for units whose document changed | [AI-assisted authoring](ai-authoring.md) |
| `dkcp summarize` | generate summaries of long documents | [AI-assisted authoring](ai-authoring.md) |

## Check

| Command | Purpose | Page |
|---|---|---|
| `dkcp validate` | check a manifest against the rules of the specification | [Write a manifest](manifest.md) |
| `dkcp check` | compare the manifest with its files | [CI](ci.md) |
| `dkcp hash` | print or verify content hashes | |
| `dkcp authority` | report the permissions of skills, playbooks and other governed units | [Access control](access-control.md) |
| `dkcp explain` | describe a diagnostic code | [Diagnostic codes](../diagnostics.md) |

## Find and serve

| Command | Purpose | Page |
|---|---|---|
| `dkcp query` | find the units that answer a question | [Query](query.md) |
| `dkcp mcp` | serve the units to MCP clients | [MCP server](mcp-server.md) |
| `dkcp render` | write the trusted render of a manifest | [Trusted render](trusted-render.md) |
| `dkcp federation` | report the manifests of other projects that this one refers to | [Composition and federation](composition-and-federation.md) |
| `dkcp stats` | show local usage statistics | [Usage log](usage-log.md) |

## Evaluate and improve

| Command | Purpose | Page |
|---|---|---|
| `dkcp eval` | measure whether questions return the right unit | [Retrieval evaluation](evaluation.md) |
| `dkcp eval generate` | generate test questions with an AI model | [Retrieval evaluation](evaluation.md) |
| `dkcp tune` | generate better `triggers` and `not_for` with an AI model | [Retrieval evaluation](evaluation.md) |
| `dkcp index` | compute embeddings for semantic search | [Semantic search](semantic-search.md) |

## Sign

| Command | Purpose | Page |
|---|---|---|
| `dkcp keygen` | generate a key pair | [Sign and verify](signing.md) |
| `dkcp sign` | sign a manifest | [Sign and verify](signing.md) |
| `dkcp verify` | verify a signature | [Sign and verify](signing.md) |

`dkcp version` prints the version and the commit it was built from.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | the check passed, or the command did its work |
| 1 | the check failed: for example an invalid manifest, an invalid signature, no result, or changes that `sync` did not write |
| 2 | the command could not run: for example wrong arguments, a missing file, or a limit that was reached |

A CI job can use the exit code alone. Treat 2 as a failure too, because nothing was checked.

## JSON output

Most commands have `--json`, which prints one JSON document. Match on the `code` of a diagnostic, not on its message:
messages can change, codes cannot.
