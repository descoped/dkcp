---
title: "Architecture"
description: "The three Go modules of dkcp, the packages of the core, and the dependency rules that tests enforce."
order: 10
---

# Architecture

dkcp has three Go modules. The core is deterministic, and code that calls an AI model is kept outside it.

| Module | Path | Contains | May import |
|---|---|---|---|
| `github.com/descoped/dkcp` | `.` | parsing, validation, queries, hashes, signatures, trust | standard library, a YAML parser, `golang.org/x/text` |
| `github.com/descoped/dkcp/author` | `author/` | everything that calls an AI model | the core, `llm-client` |
| `github.com/descoped/dkcp/cmd/dkcp` | `cmd/dkcp/` | the command and the MCP server | the core, `author`, the MCP SDK, SQLite |

```mermaid
flowchart TD
  cmd[cmd/dkcp: command and MCP server] --> author[author: AI models]
  cmd --> core[core library]
  author --> core
```

A test fails if the core imports an LLM client.

## Core packages

| Package | Responsibility |
|---|---|
| `diag` | the diagnostic type and every code |
| `document` | bytes, YAML nodes and positions |
| `manifest` | the typed model of a manifest |
| `validate` | the validation rules of the specification |
| `query` | scoring, filters and the token budget |
| `temporal` | validity periods and staleness |
| `integrity` | content hashes |
| `signature` | signature envelopes, keys, signing and verification |
| `trust` | the allowlist, trust tiers and rollback protection |
| `governance`, `authority` | permissions of skills, playbooks and other governed units |
| `compose` | manifests that include other manifests |
| `federation` | reading manifests of other projects |
| `render`, `lint` | the trusted render, and the check for instructions in its text |
| `yamledit` | edits of a YAML file that leave all other bytes unchanged |
| `scaffold`, `sync`, `drift` | `dkcp init`, `dkcp sync` and `dkcp check` |
| `eval` | retrieval evaluation |

Dependencies go one way. `diag`, `integrity`, `temporal`, `governance`, `signature` and `yamledit` import no package
above them. `render` is at the top, and no core package imports it. `.claude/CLAUDE.md` has the complete list.

## Rules

- **The same input gives the same result.** The library never reads the clock. Time is always a parameter.
- **Only `federation` makes network requests**, and only through a fetcher that the caller supplies.
- **Every read has a size limit**, and every graph traversal has depth and count limits.
- **Unit files are opened through `os.Root`**, so a path cannot leave the project directory.
- **Every diagnostic has a stable code.** Messages can change, codes cannot.
- **Bytes stay unchanged.** Hashes and signatures cover the file as it is, and commands edit single lines instead of
  writing the YAML again.

## Commands for development

```sh
just check        # format, vet, staticcheck, manifest check, tests with the race detector
just conformance  # the upstream suite and the proposed fixtures
just generate     # docs/diagnostics.md and the third-party notices
just manifest     # hashes in knowledge.yaml, after a change of a document
just build        # bin/dkcp
```

Run `just check` before a commit. CI runs the same checks on Linux and Windows.

`docs/diagnostics.md` is generated from the declarations of the codes. A test fails when it is out of date.

[`examples/agentcontext`](../../examples/agentcontext/README.md) is a small program that uses the core from end to end.
