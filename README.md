# dkcp

An independent Go implementation of the [Knowledge Context Protocol](https://github.com/Cantara/knowledge-context-protocol)
(KCP): the `knowledge.yaml` manifest that tells an AI agent which knowledge a project has, what question each piece
answers, and which pieces to load within a token budget.

**Status:** early development. Nothing is released.

## What it is

- **A Go library** that reads, validates, queries and verifies KCP manifests.
- **`dkcp`**, a command-line tool, and later an MCP server.
- **A second implementation.** It is written from the specification and its conformance suite, not ported from the
  reference code. Where the specification, its fixtures and the reference code disagree, the difference is recorded
  with a proposed resolution in [`docs/spec-findings.md`](docs/spec-findings.md) and pinned by a fixture in
  [`conformance/proposed/`](conformance/proposed/).

It implements the upstream format and does not fork it: a manifest written by dkcp is a valid
`knowledge.yaml` for every other KCP tool, and the reverse.

## What it adds

- **A manifest that stays true.** Every field a machine can compute is computed, and one command fails the build
  when the manifest and the files disagree.
- **AI authoring of the fields that take judgement** (`intent`, `triggers`, `not_for`, summaries), as a reviewable
  change to the file. No model is ever part of validation, selection or a trust decision.
- **One static binary and one Go library.**

## Commands

| Command | What it does |
|---|---|
| `dkcp validate [file]` | Applies every static rule of the specification. `--strict` fails on a warning too. `--check-files` compares the manifest with the files in its directory: paths, content hashes, sizes. |
| `dkcp query <question>` | Finds the units that answer a question, best first, and says why each matched. Filters, a token budget and explicit terms (`--term`) are flags. |
| `dkcp hash <path>...` | Prints the content hash of files and directories. `--check [file]` verifies every `content_hash` a manifest declares. |
| `dkcp keygen --algorithm <name> --out <file>` | Generates a signing key pair. |
| `dkcp sign [file] --key <file>` | Writes the signature envelope `<file>.sig`. Refuses an invalid manifest and a stale `content_hash`. |
| `dkcp verify [file] --key <file>` | Verifies the signature envelope against the public keys given. |
| `dkcp explain <code>` | Says what a diagnostic code means. |
| `dkcp stats` | Shows usage statistics from the usage log. |
| `dkcp mcp` | Serves a manifest's units to MCP clients. |

The file defaults to `knowledge.yaml`; `dkcp query` takes another one with `--manifest`. Exit code 0 means yes, 1
means no (invalid, not verified, refused, no unit answers) and 2 means the command could not do what was asked.
`validate`, `query`, `hash`, `verify` and `stats` print one JSON document with `--json`.
`dkcp help <command>` describes the flags and the output; [`docs/diagnostics.md`](docs/diagnostics.md) lists every
code.

## Layout

| Module | Path | Holds |
|---|---|---|
| core | `github.com/descoped/dkcp` | everything deterministic; no model client, no network |
| author | `github.com/descoped/dkcp/author` | everything that calls a model |
| command | `github.com/descoped/dkcp/cmd/dkcp` | the CLI and the MCP server |

`conformance/upstream/` is the upstream conformance suite at spec tag `v0.34.0`, copied unchanged.

## Development

Requires Go 1.27 and [`just`](https://just.systems).

```sh
just check        # format, vet, lint, tests with the race detector
just conformance  # the upstream suite and the proposed fixtures
```

`docs/diagnostics.md` is generated from the declarations of the codes: run `just generate` after
a code is added or its comment changes. A test fails when the file is stale.

## Licence

No licence has been chosen yet; until one is, all rights are reserved. The test material copied from the Knowledge
Context Protocol repository (`conformance/upstream/` and `testdata/corpus/upstream/`) is under the Apache License 2.0
of that project; each directory has a `PROVENANCE.md` with the source tag and commit.
