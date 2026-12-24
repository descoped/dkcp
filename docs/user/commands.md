---
title: "CLI reference"
description: "All dkcp commands for Knowledge Context Protocol (KCP) manifests, with exit codes and JSON output."
order: 15
---

# CLI reference

By default, `dkcp` commands use `knowledge.yaml`, the Knowledge Context Protocol (KCP) manifest in the current
directory. `dkcp help <command>` lists the arguments and flags.

## Authoring

| Command | Description | Page |
|---|---|---|
| `dkcp init` | generate a manifest from existing documents | [Getting started](getting-started.md) |
| `dkcp sync` | update content hashes, sizes and token estimates | [Drift detection and CI](ci.md) |
| `dkcp accept` | mark units as reviewed | [Drift detection and CI](ci.md) |
| `dkcp draft` | generate `intent`, `triggers` and `not_for` with an LLM | [LLM-assisted authoring](ai-authoring.md) |
| `dkcp review` | regenerate the fields of units with changed content, with an LLM | [LLM-assisted authoring](ai-authoring.md) |
| `dkcp summarize` | generate summaries of long documents with an LLM | [LLM-assisted authoring](ai-authoring.md) |

## Validation

| Command | Description | Page |
|---|---|---|
| `dkcp validate` | validate a manifest against the KCP specification | [Manifest format](manifest.md) |
| `dkcp check` | detect drift between the manifest and the file system | [Drift detection and CI](ci.md) |
| `dkcp hash` | compute or verify content hashes | |
| `dkcp authority` | report the permissions of governed units, such as skills and playbooks | [Access control](access-control.md) |
| `dkcp explain` | describe a diagnostic code | [Diagnostic codes](../diagnostics.md) |

## Retrieval and serving

| Command | Description | Page |
|---|---|---|
| `dkcp query` | rank units against a query | [Query](query.md) |
| `dkcp mcp` | serve units to MCP clients over stdio or HTTP | [MCP server](mcp-server.md) |
| `dkcp render` | write the trusted render of a manifest | [Trusted render](trusted-render.md) |
| `dkcp federation` | report the status of federated manifests | [Composition and federation](composition-and-federation.md) |
| `dkcp stats` | report local usage statistics | [Usage log](usage-log.md) |

## Evaluation

| Command | Description | Page |
|---|---|---|
| `dkcp eval` | measure hit rate and MRR over test cases | [Retrieval evaluation](evaluation.md) |
| `dkcp eval generate` | generate test cases with an LLM | [Retrieval evaluation](evaluation.md) |
| `dkcp tune` | optimise `triggers` and `not_for` with an LLM | [Retrieval evaluation](evaluation.md) |
| `dkcp index` | compute embeddings for semantic search | [Semantic search](semantic-search.md) |

## Signing

| Command | Description | Page |
|---|---|---|
| `dkcp keygen` | generate a signing key pair | [Signing and verification](signing.md) |
| `dkcp sign` | sign a manifest | [Signing and verification](signing.md) |
| `dkcp verify` | verify a manifest signature | [Signing and verification](signing.md) |

`dkcp version` prints the version and the build commit.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | success |
| 1 | negative result, such as an invalid manifest, an invalid signature, no match, or pending changes in `dkcp sync` without `--write` |
| 2 | execution error, such as invalid arguments, a missing file or an exceeded limit |

`dkcp query` and `dkcp eval` exit with code 2 for an invalid manifest. In CI, treat code 2 as a failure: the check did
not complete.

## JSON output

`--json` prints one JSON document. All commands support it except `init`, `keygen`, `sign`, `mcp` and `explain`. Match
diagnostics by `code`. Codes are stable; messages can change.
