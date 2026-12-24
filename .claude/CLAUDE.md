# dkcp

An independent Go implementation of the Knowledge Context Protocol (KCP, the `knowledge.yaml` manifest). It is a
second implementation: written from the specification and its conformance suite, and used to give the spec feedback.

## Sources of truth

- **The spec:** `~/Code/cantara/knowledge-context-protocol` (`SPEC.md` and the `RFC-*.md` files), at tag `v0.34.0`.
  That is another repository: read it, never change it.
- **The suite:** `conformance/upstream/` in this repository, the same tag, copied unchanged.
- **Order when they disagree:** fixtures, then spec text, then reference code.
- **Reference code is not a source.** Run it to compare, read it to explain a difference, never port it.

## Rules

1. **Never edit `conformance/upstream/` or `testdata/corpus/upstream/`.** A test recomputes their checksums.
2. **A disagreement is a finding, never a workaround.** When the spec text, a fixture and the reference code do not
   agree, or the spec is silent, record it in `docs/spec-findings.md` (evidence with `SPEC.md:line`, the resolution
   and its grounding, the proposed spec change) and pin it with a fixture in `conformance/proposed/`.
3. **No model in a trust path.** The core module (the repository root) is deterministic. It never imports
   `llm-client` and never opens a network connection outside the `federation` package. Only the `author` module
   calls a model.
4. **Fail closed, with a stable code.** Every diagnostic and every refusal carries a code that tests and other
   programs can match. Messages may change; codes may not.
5. **Bounded input.** Every read has a size limit, every graph walk a depth and count limit. Unit files are read
   only through `os.Root`.
6. **Small dependency surface.** The core has two third-party dependencies: the YAML parser, and
   `golang.org/x/text/unicode/norm` for the Unicode normal form the query matches on (the standard library has no
   normalisation). Everything else is the Go standard library. A new dependency needs a reason in the pull request.
7. **Read a library's current documentation before using its API** (the YAML library, `crypto/mldsa`, `os.Root`,
   the MCP SDK).
8. **Tests come with the code:** one named test per rule, table-driven where the rule has cases, golden files in
   `testdata/` beside the package. The clock is always a parameter, never read inside the library.
9. **`CHANGELOG.md`** gets a line for every change a user can see.
10. **The licence is Apache-2.0** (`LICENSE`), the licence of KCP itself. Files have no licence header. The vendored
    upstream material keeps its own notice in `PROVENANCE.md`. A new dependency has a licence that allows
    distribution under Apache-2.0.

## Layout

Three Go modules. The split is by what may be imported.

| Module | Path | May import |
|---|---|---|
| core | `.` (package `dkcp`) | standard library, the YAML parser, `golang.org/x/text` |
| author | `author/` | core, `github.com/descoped/llm-client/go` |
| command | `cmd/dkcp/` | core, author, the MCP Go SDK, SQLite |

Core packages, one feature each: `diag` (the diagnostic type and every code), `document` (bytes, YAML nodes,
positions), `manifest` (typed model), `validate`, `query`, `temporal`, `integrity` (content hashes), `signature`
(envelope, registry, verify, sign), `trust` (allowlist, tiers), `governance`, `authority` (reads a manifest into the inputs of `governance`, and
reports), `compose`, `render`, `federation`,
`yamledit` (byte-exact edits of a YAML file), `sync`, `scaffold` (a first manifest from the files of a directory),
`drift` (does a manifest still match its files), `eval` (measures the routing of a manifest with a file of questions).
Dependencies point one way: `diag`, `integrity`, `temporal`,
`governance`, `signature` and `yamledit` know nothing above them; `document` knows only `diag`; `manifest` knows
only `document`, `diag` and `internal/textform` (the one normal form for comparing text); `validate` adds
`temporal`, `federation/netguard`, `integrity` and `signature` (the envelope parser only, never a trust decision);
`query` adds `temporal`; `eval` adds `query` and `yamledit` and gets each request from its caller, so a case is asked as
`dkcp query` asks it; `Request.Semantic` is
the input of the experimental scorer `hybrid`, so `query` never calls a model; `Case.HeldOut` is the one rule for the cases that `dkcp tune` never shows a model; `authority`
knows `manifest`, `document`, `diag` and `governance`; `trust` adds `temporal`,
`integrity`, `signature`, `governance` and `authority`; `sync` adds `temporal`, `validate` and `yamledit`, and reads unit files only through `validate.Contents`. `scaffold` stands on `sync`, and
`drift` on both; neither writes a file. `lint` (the imperative lint) imports only the
standard library. `render` is at the top: it uses `trust`, `compose`, `manifest`, `document`, `integrity`,
`temporal`, `lint` and `diag`, and no core package imports it. `compose` adds `diag`, `document`,
`integrity` and `temporal` to `manifest`; `federation` adds the same four and `federation/netguard`.
`sync` also plans what a model drafted (`NewDrafting`, `NewTuning`, `NewSummaries`): it takes the fields or the text and
never calls a model, and what it writes never opens a unit before a person accepts it.
`cmd/dkcp/internal/cli/author*.go` (`dkcp draft`, `review`, `summarize`, `eval generate`, `tune`, `index`) and `hybrid.go`
(`--scorer hybrid` of `query` and `eval`) are the one place where the core and `author` meet; `TestCoreImportsNoModel` holds the core to that.
`manifest.LoadLimits` is the one place that says whether the author of a unit lets an agent load it; `render`, the MCP
server and `author` ask it and never read those fields themselves.
`federation` makes no trust decision and `query` does not import it: `cmd/dkcp/internal/federated` applies trust and
validation to the declared manifests, for `dkcp federation`, `dkcp query` and `dkcp mcp`. A command fetches only with
`--fetch`, and the server never does.
`integrity.Budget` is the one budget of a run for the content hashes of all units; whatever reads unit files for a hash
takes it.
`trust.Decide` holds no state: the rollback check gets what was seen before as an input, and
`cmd/dkcp/internal/truststate` keeps it in a file of its own. `internal/semver` is the one rule for versions.
`internal/rootfs` holds the file-system helpers that `integrity`, `validate`, `compose` and `federation` share.
`packaging/` holds the scripts and texts for the packages and a test of `.goreleaser.yaml`; it is not part of the
library.

## Commands

```sh
just check        # gofmt, go vet, staticcheck, go test -race in every module
just conformance  # upstream suite and proposed fixtures
just fmt          # format
just generate     # the list of diagnostic codes, and the licence notices of the linked modules
just docs-check   # links, front matter and language of README.md, docs/ and site/
just manifest     # after a change to a document: its hash and size in knowledge.yaml
just package      # every archive and package into dist/, unsigned; it uploads nothing (docs/packaging.md)
```

Run `just check` before every commit.

## Writing

Direct, concrete, technical English for developers, in code comments, documentation, command help and commit messages:
"Manifest format", never "What a manifest contains". No circumlocution. The rules, the terms and the page titles are in
`.claude/skills/dkcp-site/references/language.md` and `pages.md`. They apply to `README.md`, `docs/` and `site/`, and
`just docs-check` enforces them in CI.
Go doc comments on every exported name. Comments explain why, not what.
