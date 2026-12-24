# dkcp

An independent Go implementation of the [Knowledge Context Protocol](https://github.com/Cantara/knowledge-context-protocol)
(KCP): the `knowledge.yaml` manifest that tells an AI agent which knowledge a project has, what question each piece
answers, and which pieces to load within a token budget.

**Status:** early development. Nothing is released.

## What it is

- **A Go library** that reads, validates, queries and verifies KCP manifests.
- **`dkcp`**, a command-line tool and an MCP server.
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
| `dkcp init [directory]` | Makes a first manifest from the documents of a directory, without a model. Every unit is marked as not reviewed. `--write` writes `knowledge.yaml`. |
| `dkcp validate [file]` | Applies every static rule of the specification. `--strict` fails on a warning too. `--check-files` compares the manifest with the files in its directory: paths, content hashes, sizes. |
| `dkcp query <question>` | Finds the units that answer a question, best first, and says why each matched. Filters, a token budget and explicit terms (`--term`) are flags. |
| `dkcp authority [file]` | Reports what the manifest lets an agent do with each skill, playbook and other governed unit: the authority level and what binds it, the permissions under it, the scope, the prohibitions and every error. It enacts nothing. `--unit <id>` names a unit. |
| `dkcp hash <path>...` | Prints the content hash of files and directories. `--check [file]` verifies every `content_hash` a manifest declares. |
| `dkcp sync [file]` | Compares the hashes, sizes and token estimates of a manifest with the files, and prints what is not up to date. `--write` writes it. |
| `dkcp check [file]` | Fails when the manifest and the files disagree: a field that is not up to date, a missing file, a file no unit covers, a stale unit, a stale signature. For CI. `--strict` fails on an unreviewed unit too. |
| `dkcp accept <unit>...` | Records that a person confirmed units: removes the review marker and sets `validated` to today. `--all` takes every unit with a marker. `--hash <digest>` confirms only the content that was read. |
| `dkcp keygen --algorithm <name> --out <file>` | Generates a signing key pair. |
| `dkcp sign [file] --key <file>` | Writes the signature envelope `<file>.sig`. Refuses an invalid manifest, a stale `content_hash` and a unit nobody has reviewed. |
| `dkcp verify [file] --key <file>` | Verifies the signature envelope against the public keys given. |
| `dkcp render [file]` | Writes the trusted render: what an agent reads in place of the manifest, with every text checked and each unit marked load eligible or not. `--check <file>` compares with an earlier render. `--rollback-check` refuses an older manifest. |
| `dkcp federation [file]` | Reports the manifests that the `manifests` block declares: the state of each, its version pin, where it was read from and its own trust tier. Reads local mirrors only; `--fetch` opens the network, for a manifest that you trust. |
| `dkcp explain <code>` | Says what a diagnostic code means. |
| `dkcp stats` | Shows usage statistics from the usage log. |
| `dkcp mcp` | Serves a manifest's units to MCP clients. |

The file defaults to `knowledge.yaml`; `dkcp query` and `dkcp accept` take another one with `--manifest`. Exit code 0
means yes, 1 means no (invalid, not verified, refused, a render that differs, no unit answers, an error that takes
authority away) and 2 means the command could not do what was asked. `validate`, `query`, `authority`, `render`,
`federation`, `hash`, `sync`, `check`, `accept`, `verify`, `stats` and `version` print one JSON document with `--json`.
`dkcp help <command>` describes the flags and the output; [`docs/diagnostics.md`](docs/diagnostics.md) lists every
code.

A new project starts with `dkcp init --write`. Improve the fields, then confirm each unit with `dkcp accept`. After a
change of a document, `dkcp sync --write` brings the manifest up to date and marks the unit until somebody accepts it
again. `dkcp check` in CI finds what was forgotten. Sign last: a signature covers the bytes of the manifest.

## Serving a manifest to an MCP client

`dkcp mcp` serves the units of one `knowledge.yaml` over the Model Context Protocol. A client searches them with
`search_knowledge`, reads one with `get_unit`, and lists them as resources.

```sh
just build                                       # writes bin/dkcp
bin/dkcp mcp path/to/knowledge.yaml              # standard input and output
bin/dkcp mcp --transport http --port 8787 path/to/knowledge.yaml
```

Most MCP clients start the server themselves and take a configuration of this form. Use absolute paths, because a
client starts the server in a directory of its own choice:

```json
{
  "mcpServers": {
    "project-knowledge": {
      "command": "/absolute/path/to/dkcp",
      "args": ["mcp", "--agent-only", "/absolute/path/to/knowledge.yaml"]
    }
  }
}
```

What the server does:

- **It judges the manifest at the start.** A manifest with a validation error, or with a signature that is not
  valid, is not served. Every answer names the trust tier: `trusted`, `known` or `unsigned`. Trust comes from your own
  allowlist of signing keys, `~/.kcp/trusted-keys.yaml` or `--allowlist`. `--require-trusted` refuses the other tiers.
- **It serves the version it judged.** A unit whose file no longer has its declared `content_hash` is refused. After a
  change to the manifest, restart the server; until then it logs `manifest_changed`.
- **It serves the composed manifest.** The manifests that `composition` includes are read once, at the start, from the
  directory of the manifest or from the one `--root` names. When the composition fails, the server does not start. A unit
  of an include names its manifest in `included_from`. When the include has no `manifest_hash`, a `trusted` manifest does
  not serve the content of its units, and any other manifest serves it with the trust tier `unsigned`. Units from
  `manifests` (federation) are not served yet; the server says so when it starts and in the warnings of
  `list_manifests`. `dkcp query --federation-scope declared` answers from them.
- **It keeps to what the author of a unit says about loading.** The unit stays listed with the reason, and its content
  is refused: `unit_read_denied` for `authority.read: denied`, `indexing: none` or a denied `read`;
  `unit_approval_required` when a person must approve first, until `--approved-unit <id>` says that one did; and
  `unit_restriction_not_cleared` for a restriction such as `no-external-llm`, until `--respects-restriction <name>` says
  that the environment of the clients respects it.
- **It hides what you tell it to**, on every path: `--agent-only`, `--sensitivity-max` and `--no-deprecated`.
- **It can refuse an older manifest.** With `--rollback-check` it does not start on a signed manifest that is older than
  one it accepted before; see below.
- **It records nothing by default.** `--usage-log`, or the variable `KCP_USAGE_DB`, records searches and units read in
  a local database for `dkcp stats`. The text of a search is stored as a keyed hash unless you add `--usage-log-text`.
  A read of a unit with the restriction `no-logging` is not recorded.

Over HTTP the server listens on loopback, and binds another address only with a bearer token. `dkcp help mcp` lists
every flag.

## Refusing an older manifest

A valid signature says who published a manifest, not that it is the current one. With `--rollback-check`, `dkcp render`
and `dkcp mcp` remember the version and the date of the newest signed manifest they accepted, for each origin, key and
project, and refuse an older one with `rollback_suspected`.

```sh
dkcp render --rollback-check --origin github.com/acme/handbook
```

- **It is off by default**, because it writes `~/.kcp/dkcp-trust-state.db`. The variable `DKCP_TRUST_STATE` names another
  file, by an absolute path, and turns the check on for both commands.
- **It says when it could not check**: a manifest that is unsigned, has no known origin, or has neither a version nor a
  date gives the warning `rollback_not_checked` and is not trusted. A new state gives `trust_state_created`.
- **It never goes on without its state.** A state that is damaged, locked or not writable stops the command.
- **To accept a publisher's step back**, repeat the command with `--accept-rollback sha256:<digest>`; the refusal prints
  the digest. It accepts that one manifest, once.
- **It does not see** two manifests with the same version and date, nor an old manifest signed with an earlier key.

## Usage log of the render

`dkcp render --usage-log`, or the variable `KCP_USAGE_DB`, adds one row for each render to the usage database: the
digest, origin and tier of the manifest, the counters, and where a field was held back and why. It stores no text of the
manifest. `dkcp stats` counts the renders.

## Layout

| Module | Path | Holds |
|---|---|---|
| core | `github.com/descoped/dkcp` | everything deterministic; no model client; only `federation` opens the network, for a caller that gives it a fetcher |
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
a code is added or its comment changes. A test fails when the file is stale. The same command and the same rule hold for
the third-party notices, after a dependency changes.

`just package` builds the archives and packages for every platform, and `just package-check` installs and runs them.
Nothing is published. [`docs/packaging.md`](docs/packaging.md) has the platforms and what is missing.

## Interoperability

[`docs/interop-report.md`](docs/interop-report.md) compares dkcp with the reference implementations: the TypeScript
command-line tool and MCP bridge, the Python parser and the Java parser, all at the pinned upstream tag. It asks them
the same questions about validation, parsed values, queries, signatures, content hashes and composition, and lists
every answer that differs with the finding that explains it.

```sh
just interop-setup  # once: build the reference tools under .interop/ (Node; Python, Java and Maven for the parsers)
just interop        # ask dkcp and the tools everything again and write the report
```

`just interop` fails when an answer differs and nobody has classified the difference, when a classified difference no
longer occurs, and when the records or the report are not the committed ones. The records are committed, so the tests
in `just check` hold dkcp and the report to them without any reference tool. How it works, and how to classify a
difference, is in [`docs/interop.md`](docs/interop.md).

## Licence

No licence has been chosen yet; until one is, all rights are reserved. The test material copied from the Knowledge
Context Protocol repository (`conformance/upstream/` and `testdata/corpus/upstream/`) is under the Apache License 2.0
of that project; each directory has a `PROVENANCE.md` with the source tag and commit.
