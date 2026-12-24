# dkcp

dkcp is a command-line tool, an MCP server and a Go library for
[Knowledge Context Protocol](https://github.com/Cantara/knowledge-context-protocol) (KCP) manifests. A manifest,
`knowledge.yaml`, lists the documents of a project and the question each one answers, so that an AI agent can find and
load only the documents it needs.

**Status:** early development, with no release yet.

## Example

```console
$ dkcp init --write
knowledge.yaml: written with 3 units, each marked x-dkcp-review: scaffold; read them and run "dkcp accept"
$ dkcp query "how do I roll back a deployment?"
knowledge.yaml: 1 result from 3 units, scorer guarded
terms: "how", "do", "i", "roll", "back", "a", "deployment"

1. docs-rollback (score 14)
   path:          docs/rollback.md
   matched:       id, intent, path
   tokens:        49

left out: 2 no_match; --show-excluded lists them
```

## Features

- **Create a manifest** from the documents of a project, and improve it by hand or with an AI model.
- **Find documents** by question, with filters and a token budget.
- **Serve documents** to AI assistants over the Model Context Protocol (MCP).
- **Check in CI** that the manifest matches its files.
- **Evaluate retrieval** with a file of test questions.
- **Sign and verify** manifests, with a list of the keys that you trust.

Validation, queries and signature checks are deterministic and use no AI model. Only the authoring commands and the
experimental semantic search call one, from the provider that you configure.

## Build

There are no packages yet. Build from source with Go 1.27 or later:

```sh
git clone https://github.com/descoped/dkcp.git
cd dkcp/cmd/dkcp
go build -o ../../bin/dkcp .
```

## Documentation

| Page | For |
|---|---|
| [Getting started](docs/user/getting-started.md) | your first manifest, in five commands |
| [Concepts](docs/concepts.md) | what KCP is and where dkcp fits |
| [MCP server](docs/user/mcp-server.md) | connecting an AI assistant |
| [CI](docs/user/ci.md) | failing a build when the manifest is out of date |
| [Go library](docs/user/go-library.md) | using dkcp in a Go program |
| [All pages](docs/README.md) | everything else |

`dkcp help <command>` describes the flags, and `dkcp explain <code>` describes a diagnostic code.

## An independent implementation

dkcp is written from the KCP specification and its conformance suite. It is not the official implementation. It reads
and writes the same format as other KCP tools. [KCP specification findings](docs/spec-findings.md) records where the
specification is unclear, and the [interoperability report](docs/interop-report.md) lists where tools give different
answers.

## Development

You need Go 1.27 and [`just`](https://just.systems). `just check` runs every check that CI runs. Start with
[Architecture](docs/developer/architecture.md) and [Conformance](docs/developer/conformance.md).

## Licence

[Apache License 2.0](LICENSE).

`conformance/upstream/` and `testdata/corpus/upstream/` are unchanged copies of test material from the Knowledge Context
Protocol repository, under the Apache License 2.0 of that project. Each directory has a `PROVENANCE.md` with the source
tag and commit. The licences of the libraries in the `dkcp` program are in
[`packaging/THIRD_PARTY_NOTICES.txt`](packaging/THIRD_PARTY_NOTICES.txt).
