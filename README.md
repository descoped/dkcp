# dkcp

CLI, MCP server and Go library for
[Knowledge Context Protocol](https://github.com/Cantara/knowledge-context-protocol) (KCP) manifests. A manifest,
`knowledge.yaml`, declares one unit per document with intent, triggers, audience and dependencies. AI agents query it to
select documents.

**Status:** early development. The API and the CLI can change before version 1.0.

**Documentation:** https://dkcp.descoped.io

## Example

```console
$ dkcp init --write
knowledge.yaml: 3 units written, each with x-dkcp-review: scaffold; review them, then run "dkcp accept"
$ dkcp query "how do I roll back a deployment?"
knowledge.yaml: 2 results from 3 units, scorer guarded
terms: "how", "do", "i", "roll", "back", "a", "deployment"

1. docs-rollback (score 14)
   path:          docs/rollback.md
   matched:       id, intent, path
   tokens:        57

2. docs-api (score 3)
   path:          docs/api.md
   matched:       intent
   tokens:        33

excluded: 1 no_match; --show-excluded lists them
```

## Features

- **Authoring:** manifest generation from existing files, optional LLM-assisted drafts.
- **Document retrieval:** weighted keyword ranking, filters, token budget.
- **MCP server:** read-only document access for MCP clients, over stdio or HTTP.
- **Drift detection:** content hashes, missing files and unlisted files, with exit codes for CI.
- **Retrieval evaluation:** hit rate and MRR over a set of test cases.
- **Signing and verification:** Ed25519 and hybrid ML-DSA-65 with Ed25519, key allowlist, rollback protection.

Validation, ranking and signature verification are deterministic and use no LLM. Only the LLM-assisted commands, `dkcp
index` and the experimental `hybrid` scorer send requests to a provider. There is no default provider.

## Installation

Homebrew, on macOS (Apple silicon) and Linux:

```sh
brew install --cask descoped/tap/dkcp
```

The [releases](https://github.com/descoped/dkcp/releases) contain `.deb`, `.apk` and `.tar.gz` files for Linux on amd64
and arm64, and a `.tar.gz` for macOS. The macOS binary is signed and notarised.
[Getting started](docs/user/getting-started.md) describes each installation and the build from source.

## Documentation

| Page | Content |
|---|---|
| [Getting started](docs/user/getting-started.md) | installation, first manifest, first query |
| [Concepts](docs/concepts.md) | manifest, unit, retrieval flow, trust model |
| [CLI reference](docs/user/commands.md) | commands, exit codes, JSON output |
| [MCP server](docs/user/mcp-server.md) | client configuration, tools, HTTP transport |
| [Drift detection and CI](docs/user/ci.md) | `sync`, `check`, `accept`; GitHub Actions workflow |
| [Go library](docs/user/go-library.md) | packages, example, error handling |
| [All pages](docs/README.md) | documentation index |

`dkcp help <command>` lists the flags. `dkcp explain <code>` describes a diagnostic code.

## Specification conformance

dkcp is an independent implementation, written from the KCP specification (version 0.34) and its conformance suite. It
is not the official implementation. [KCP specification findings](docs/spec-findings.md) records ambiguities in the
specification. The [interoperability report](docs/interop-report.md) lists differences between implementations.

## Development

Requires Go 1.27 or later and [`just`](https://just.systems). `just check` runs the CI checks. See
[Architecture](docs/developer/architecture.md) and [Conformance](docs/developer/conformance.md).

## Licence

[Apache License 2.0](LICENSE).

`conformance/upstream/` and `testdata/corpus/upstream/` are unchanged copies of test material from the Knowledge Context
Protocol repository, under the Apache License 2.0 of that project. Each directory has a `PROVENANCE.md` with the source
tag and commit. The licences of the libraries in the `dkcp` program are in
[`packaging/THIRD_PARTY_NOTICES.txt`](packaging/THIRD_PARTY_NOTICES.txt).
