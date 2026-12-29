# Changelog

All notable changes to this project are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project follows
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.2.0] - 2026-12-29

### Added

- `search_knowledge` of `dkcp mcp` returns a `hint` if a search has no result. It has a code (`no_match`, `filtered` or
  `over_budget`) and a text for the MCP client.
- `dkcp stats` reports the number of searches without a result, if there are any: `Without result` in the text and
  `searches_without_result` with `--json`.

### Changed

- **Breaking:** `excluded` in the result of `search_knowledge` is an object with the number of units by code, such as
  `{"no_match": 336, "limit": 11}`. Before, it was a list with one entry for each excluded unit, and it was most of the answer for a
  large manifest. A client that needs the units runs `dkcp query --json`, which returns the list as before.
- The `dkcp` command uses `jsonschema-go` 0.4.4 and `llm-client` 0.5.0. The Go module `author` uses `llm-client` 0.5.0 too.

## [0.1.1] - 2026-12-28

### Changed

- `dkcp init` writes a more specific `intent`: the first heading and one sentence from the description in the front
  matter, the OpenAPI `info` or the JSON Schema, or from the first paragraph. Before, it used only the heading, as in
  "What does Safety cover?".
- Website: the menu button on phones in landscape, margins for a notch, normal text size in Safari on an iPhone in
  landscape, and larger targets in the header.
- Documentation: installation with Homebrew, `.deb`, `.apk` and `.tar.gz`, and a GitHub Actions workflow that downloads
  a release.

### Fixed

- `dkcp mcp --sensitivity-max` no longer shows the name and address of a federated manifest whose units are all above the
  level. Before, `list_manifests`, the manifest index and the attestation messages included them.

## [0.1.0] - 2026-12-24

The first release: a command-line tool, an MCP server and a Go library for Knowledge Context Protocol (KCP) manifests,
written from the KCP specification 0.34. Documentation: https://dkcp.descoped.io

### Added

- **Authoring:** `dkcp init` generates a manifest from existing documents, `dkcp sync` updates content hashes, sizes and
  token estimates, and `dkcp accept` marks units as reviewed. Edits keep the comments and the formatting of the file.
- **Validation:** `dkcp validate` checks a manifest against the specification, and `dkcp check` detects drift between
  the manifest and the files. Every diagnostic has a stable code; `dkcp explain` describes it.
- **Retrieval:** `dkcp query` ranks units by keywords, with filters and a token budget. `dkcp mcp` serves the units to
  MCP clients over stdio or HTTP, read-only.
- **Composition and federation:** `includes`, `overrides` and `excludes` are resolved. Federated manifests are fetched
  only with `--fetch`.
- **Signing:** `dkcp keygen`, `sign` and `verify` with Ed25519 or the hybrid ML-DSA-65 with Ed25519, an allowlist of
  keys and rollback protection. `dkcp render` writes the trusted render of a manifest.
- **Governance:** `dkcp authority` reports the permissions of skills, playbooks and other governed units.
- **Evaluation:** `dkcp eval` measures hit rate and MRR over test cases.
- **LLM-assisted commands:** `dkcp draft`, `review`, `summarize`, `eval generate` and `tune`. They need a configured
  provider; there is no default. A unit whose access rules prohibit it is not sent.
- **Semantic search (experimental):** `dkcp index` computes embeddings for the `hybrid` scorer.
- **Usage log:** an optional local log of queries, and `dkcp stats`.
- **Go library:** `github.com/descoped/dkcp`. It requires Go 1.27 or later. The API can change before version 1.0.
- **Conformance:** the KCP conformance suite at `v0.34.0`, additional test fixtures, and a register of
  [specification findings](https://dkcp.descoped.io/docs/spec-findings/).

### Installation

- **macOS on Apple silicon:** `dkcp_0.1.0_darwin_arm64.tar.gz`, signed with a Developer ID and notarised by Apple.
- **Linux on amd64 and arm64:** `.deb` for Debian and Ubuntu, `.apk` for Alpine, `.tar.gz` for other distributions.
- **Homebrew,** on macOS and Linux: `brew install --cask descoped/tap/dkcp`

To verify the origin of a file: `gh attestation verify <file> --repo descoped/dkcp`

### Known limitations

- `go install` of the command does not work.
- The `.apk` has no signature; `apk add` requires `--allow-untrusted`.
