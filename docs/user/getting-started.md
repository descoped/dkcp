---
title: "Getting started"
description: "Install dkcp, generate a Knowledge Context Protocol (KCP) manifest, query it and check it for drift."
order: 10
---

# Getting started

Install dkcp, generate a Knowledge Context Protocol (KCP) manifest for a project and query it. An LLM provider is not
required.

## Installation

### Homebrew

On macOS (Apple silicon) and Linux:

```sh
brew install --cask descoped/tap/dkcp
```

`brew upgrade --cask dkcp` installs a new version.

### Debian and Ubuntu

Replace `amd64` with `arm64` on ARM processors.

```sh
curl -fLO https://github.com/descoped/dkcp/releases/download/v0.1.0/dkcp_0.1.0_linux_amd64.deb
sudo apt install ./dkcp_0.1.0_linux_amd64.deb
```

### Alpine

The package has no signature, so `apk` requires `--allow-untrusted`. [Verify the file](#verify-a-download) first.

```sh
wget https://github.com/descoped/dkcp/releases/download/v0.1.0/dkcp_0.1.0_linux_amd64.apk
apk add --allow-untrusted ./dkcp_0.1.0_linux_amd64.apk
```

### Archive

The `.tar.gz` files in the [releases](https://github.com/descoped/dkcp/releases) contain the binary for macOS on Apple
silicon and for Linux on amd64 and arm64. Extract `dkcp` to a directory in `PATH`, for example `~/.local/bin`:

```sh
curl -fLO https://github.com/descoped/dkcp/releases/download/v0.1.0/dkcp_0.1.0_linux_amd64.tar.gz
mkdir -p ~/.local/bin
tar -xzf dkcp_0.1.0_linux_amd64.tar.gz -C ~/.local/bin dkcp
```

### Verify a download

Each file has a build provenance attestation. The [GitHub CLI](https://cli.github.com) verifies that a workflow of the
dkcp repository built the file:

```sh
gh attestation verify dkcp_0.1.0_linux_amd64.deb --repo descoped/dkcp
```

`SHA256SUMS` in the release contains the checksums. The macOS binary is signed with a Developer ID and notarised by
Apple.

### Build from source

Requirements: Git and Go 1.27 or later.

```sh
git clone https://github.com/descoped/dkcp.git
cd dkcp/cmd/dkcp
go build -o ../../bin/dkcp .
```

Add the `bin` directory to `PATH`. Not supported: `go install`.

## Create a manifest

Run `dkcp init` in the root directory of the project. The example project Acme has three documents: `docs/api.md`,
`docs/deploy.md` and `docs/rollback.md`.

```console
$ dkcp init --write
knowledge.yaml: 3 units written, each with x-dkcp-review: scaffold; review them, then run "dkcp accept"
```

`dkcp init` writes one [unit](../glossary.md) per document to `knowledge.yaml`. By default, it includes `README*`,
`*.md` and `llms.txt` in the root directory, all files in `docs/`, and OpenAPI files. `--include` and `--exclude` change
the patterns. It derives `intent` from the first heading and the `description` in the front matter, or the first
paragraph if there is no description. It derives `depends_on` from relative links, and computes the content hash, size
and token estimate:

```yaml
  - id: docs-rollback
    path: docs/rollback.md
    intent: "Roll back a deployment: Run make rollback REGION=eu to return to the previous version"
    format: markdown
    scope: project
    audience:
      - human
      - agent
    depends_on:
      - docs-deploy
    x-dkcp-review: scaffold
    content_hash:
      algorithm: sha256
      value: c819f57edecbf34d8ab8494f58502dd01d474f2f76844c9460f5b44ac23443d5
    hints:
      size_bytes: 227
      token_estimate: 57
      token_estimate_method: estimated
```

Without `--write`, `dkcp init` prints the manifest to standard output. It does not overwrite an existing manifest.

## Edit unit fields

1. Replace the generated `intent` with a specific question, and add `triggers`:

   ```yaml
       intent: How do I return to the previous version after a bad deployment?
       triggers: [rollback, roll back, undo]
   ```

   [Manifest format](manifest.md) specifies the fields. `dkcp draft` [generates them with an LLM](ai-authoring.md).

2. Accept the reviewed unit:

   ```console
   $ dkcp accept docs-rollback
   knowledge.yaml: unit docs-rollback (docs/rollback.md, scaffold): How do I return to the previous version after a bad deployment?
   knowledge.yaml: 1 unit accepted
   ```

`dkcp accept` removes the review marker `x-dkcp-review` and sets `validated` to the current date.

## Query the manifest

```console
$ dkcp query "how do I undo a deployment?"
knowledge.yaml: 2 results from 3 units, scorer guarded
terms: "how", "do", "i", "undo", "a", "deployment"

1. docs-rollback (score 20)
   path:          docs/rollback.md
   matched:       intent, trigger
   tokens:        57

2. docs-api (score 3)
   path:          docs/api.md
   matched:       intent
   tokens:        33

excluded: 1 no_match; --show-excluded lists them
```

Results are sorted by score. [Query](query.md) specifies scoring, filters and the token budget.

## Check for drift

`dkcp check` compares the manifest with the files:

```console
$ dkcp check
...
knowledge.yaml: no drift, with warnings (0 errors, 2 warnings, 0 infos)
```

The warnings have the code `unit_not_reviewed`. `docs-api` and `docs-deploy` still have a review marker. Edit and accept
them:

```console
$ dkcp accept docs-api docs-deploy
...
knowledge.yaml: 2 units accepted
$ dkcp check
knowledge.yaml: clean (0 errors, 0 warnings, 0 infos)
```

After a change to a document, run `dkcp sync --write` to update the content hash, size and token estimate, then review
and accept the unit. Run `dkcp check` in [CI](ci.md): it exits with code 1 on drift.

## Next steps

- [MCP server](mcp-server.md): serve the manifest to MCP clients.
- [Retrieval evaluation](evaluation.md): measure hit rate and MRR with test queries.
- [Signing and verification](signing.md): sign the manifest and configure an allowlist.
