---
title: "Architecture"
description: "The Go modules of dkcp, the core packages and their dependency rules."
order: 10
---

# Architecture

dkcp consists of three Go modules: a deterministic core library, an LLM module and the command.

## Modules

| Module | Path | Contents | Allowed imports |
|---|---|---|---|
| `github.com/descoped/dkcp` | `.` | parsing, validation, queries, hashes, signatures, trust | standard library, a YAML parser, `golang.org/x/text` |
| `github.com/descoped/dkcp/author` | `author/` | all LLM calls | the core, `llm-client` |
| `github.com/descoped/dkcp/cmd/dkcp` | `cmd/dkcp/` | the command and the MCP server | the core, `author`, the MCP SDK, SQLite |

```mermaid
flowchart TD
  cmd[cmd/dkcp: command and MCP server] --> author[author: LLM calls]
  cmd --> core[core library]
  author --> core
```

`TestCoreImportsNoModel` fails if the core imports `author`, `cmd/dkcp` or an LLM client.

## Core packages

| Package | Responsibility |
|---|---|
| `diag` | diagnostic type and all diagnostic codes |
| `document` | bytes, YAML nodes and positions |
| `manifest` | typed manifest model |
| `validate` | validation rules of the specification |
| `query` | scoring, filters and token budget |
| `temporal` | validity periods and staleness |
| `integrity` | content hashes |
| `signature` | signature envelopes, keys, signing and verification |
| `trust` | allowlist, trust tiers and rollback protection |
| `governance`, `authority` | permissions of skills, playbooks and other governed units |
| `compose` | composition |
| `federation` | federation |
| `render`, `lint` | trusted render, and detection of instructions in manifest text |
| `yamledit` | byte-exact edits of YAML files |
| `scaffold`, `sync`, `drift` | `dkcp init`, `dkcp sync` and `dkcp check` |
| `eval` | retrieval evaluation |

Dependencies are one-way. `diag`, `integrity`, `temporal`, `governance`, `signature` and `yamledit` import no other
public core package. `render` is the top-level package; no core package imports it. `.claude/CLAUDE.md` lists the
allowed dependencies of each package.

## Invariants

- **Deterministic results.** The library never reads the clock. Time is a parameter.
- **Network access only in `federation`**, through a fetcher that the caller supplies.
- **Bounded input.** Every read has a size limit. Every graph traversal has depth and count limits.
- **Confined file access.** Unit files are opened through `os.Root`, so a path cannot escape the project directory.
- **Stable diagnostic codes.** Every diagnostic has a code. Messages can change, codes cannot.
- **Byte-exact files.** Hashes and signatures cover the raw file bytes. Commands edit individual lines and do not
  reserialise the YAML.

## Development commands

```sh
just check        # gofmt, go vet, staticcheck, manifest check, tests with the race detector
just conformance  # upstream suite and proposed fixtures
just generate     # docs/diagnostics.md and the third-party notices
just docs-check   # links, front matter and language of the documentation
just manifest     # content hashes and sizes in knowledge.yaml, after a document change
just build        # bin/dkcp
```

Run `just check` before each commit. CI runs the same checks on Linux and Windows.

`docs/diagnostics.md` is generated from the code declarations. A test fails if it is out of date.

[`examples/agentcontext`](../../examples/agentcontext/README.md) is an end-to-end example program for the core library.
