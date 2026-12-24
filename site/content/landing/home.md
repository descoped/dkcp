---
title: "dkcp: Knowledge Context Protocol implementation in Go"
description: >-
  CLI, MCP server and Go library for Knowledge Context Protocol (KCP) manifests: validation, document retrieval, drift
  detection, retrieval evaluation and signature verification.
eyebrow: "Knowledge Context Protocol (KCP)"
headline: "KCP implementation in Go"
subline: >-
  CLI, MCP server and Go library for knowledge.yaml manifests: validation, deterministic document retrieval for AI
  agents, drift detection, retrieval evaluation and signature verification.
primary-label: "Get started"
primary-href: "/docs/user/getting-started/"
secondary-label: "View on GitHub"
secondary-href: "https://github.com/descoped/dkcp"
---

## Manifest format

`knowledge.yaml` declares one unit per document: intent, triggers, scope, audience and dependencies. `dkcp init`
generates it from the root documents, `docs/` and OpenAPI files of a project.

[Manifest format](/docs/user/manifest/)

<!-- label: knowledge.yaml -->
```yaml
units:
  - id: docs-deploy
    path: docs/deploy.md
    intent: How do I deploy a new version of the service?
    triggers: [deploy, release, region]
    scope: project
    audience: [human, agent]

  - id: docs-rollback
    path: docs/rollback.md
    intent: How do I return to the previous version after a bad deployment?
    triggers: [rollback, roll back, undo]
    scope: project
    audience: [human, agent]
    depends_on: [docs-deploy]
```

## Document retrieval

`dkcp query` ranks units by keyword matches. Each query term scores 5 points in `triggers`, 3 in `intent` and 1 in `id`,
`path` or an alias. Filters: audience, scope, kind, sensitivity and validity period. A token budget limits the total
size of the selected documents.

Ranking with the default scorer is deterministic and uses no LLM.

[Query](/docs/user/query/)

```console
$ dkcp query --limit 1 "how do I undo a deployment?"
knowledge.yaml: 1 result from 3 units, scorer guarded
terms: "how", "do", "i", "undo", "a", "deployment"

1. docs-rollback (score 20)
   path:          docs/rollback.md
   matched:       intent, trigger
   tokens:        57
...
```

## MCP server

`dkcp mcp` serves the units to Model Context Protocol (MCP) clients over stdio or HTTP. Tools: `search_knowledge` ranks
units, and `get_unit` returns the content of a unit.

The server is read-only. It verifies the content hash of each document and enforces the access rules in the manifest.

[MCP server](/docs/user/mcp-server/)

<!-- label: MCP client configuration -->
```json
{
  "mcpServers": {
    "acme-docs": {
      "command": "/absolute/path/to/dkcp",
      "args": [
        "mcp",
        "--agent-only",
        "/absolute/path/to/knowledge.yaml"
      ]
    }
  }
}
```

## Drift detection

`dkcp check` compares the manifest with the file system. It exits with code 1 on a content hash mismatch, a missing file
or an unlisted file. `dkcp sync` recomputes the hashes and marks changed units for review.

[Drift detection and CI](/docs/user/ci/)

```console
$ dkcp check
knowledge.yaml: clean (0 errors, 0 warnings, 0 infos)
```

<!-- label: Update after a document change -->
```sh
dkcp sync --write         # recompute hashes and token estimates
dkcp accept docs-api      # mark the unit as reviewed
```

## LLM-assisted authoring

`dkcp draft` generates `intent`, `triggers` and `not_for` with an LLM. Generated units have a review marker until `dkcp
accept` removes it.

Providers: OpenAI, Anthropic, Gemini, OpenRouter and OpenAI-compatible servers. There is no default provider. Units with
`sensitivity: confidential` or `restricted` are excluded by default.

[LLM-assisted authoring](/docs/user/ai-authoring/)

```sh
export DKCP_PROVIDER=anthropic DKCP_MODEL=<model>

dkcp draft --dry-run      # list the requests, send nothing
dkcp draft --write        # write the drafts
dkcp accept docs-deploy   # mark the unit as reviewed
```

## Retrieval evaluation

`dkcp eval` runs test queries against the manifest and reports hit rate and mean reciprocal rank (MRR). Thresholds set
the exit code in CI.

[Retrieval evaluation](/docs/user/evaluation/)

<!-- label: .kcp/eval.yaml -->
```yaml
cases:
  - id: undo
    question: "How do I undo a release?"
    expect: [docs-rollback]
  - id: limit
    question: "How many requests can I send per minute?"
    expect: [docs-api]
```

```console
$ dkcp eval
knowledge.yaml: 2 cases from .kcp/eval.yaml, scorer guarded
  hit rate at 1:        1.000 (2 of 2)
  hit rate at 3:        1.000 (2 of 2)
  mean reciprocal rank: 1.000
...
```

## Manifest signing

`dkcp sign` writes a detached signature envelope, `knowledge.yaml.sig`. Algorithms: Ed25519 and the hybrid
ML-DSA-65 with Ed25519. An allowlist maps trusted public keys to origins.

A signature authenticates the signer and the manifest bytes. It does not cover the correctness of the documents.

[Signing and verification](/docs/user/signing/)

```console
$ dkcp sign --key acme.key
...
$ dkcp verify --key acme.pub
...
knowledge.yaml: verified: 1 of 1 signature verified with a key from --key
```

## Go library

The core module exports the packages behind the CLI: parsing, validation, query, composition, signature verification and
trust evaluation. It has two dependencies outside the standard library, contains no LLM client, and makes network
requests only in the `federation` package.

[Go library](/docs/user/go-library/)

```go
m, problems := manifest.Parse(data, document.DefaultLimits())
if diag.HasErrors(problems) {
	log.Fatal(problems)
}
terms, refused := query.SplitQuestion("How do I undo a deployment?")
if refused != nil {
	log.Fatal(refused)
}
resp := query.Run(m, query.Request{
	Terms:  terms,
	Scorer: query.ScorerGuarded,
	Now:    time.Now(),
})
for _, r := range resp.Results {
	fmt.Println(r.Path, r.Score)
}
```

## Specification conformance

dkcp is an independent implementation of
[KCP 0.34](https://github.com/Cantara/knowledge-context-protocol).

### Conformance suite

CI runs the upstream conformance suite, vendored unchanged with checksums.
[Conformance](/docs/developer/conformance/)

### Interoperability tests

A harness runs identical inputs through dkcp and other KCP implementations and reports every difference.
[Interoperability report](/docs/interop-report/)

### Specification findings

A register of ambiguities in the specification, each with a proposed change and a test fixture.
[Specification findings](/docs/spec-findings/)

## Installation

Requires Go 1.27 or later. Binary packages are not available before the first release.

[Getting started](/docs/user/getting-started/)

```sh
git clone https://github.com/descoped/dkcp.git
cd dkcp/cmd/dkcp
go build -o ../../bin/dkcp .
```

<!-- label: Create, query and check a manifest -->
```sh
dkcp init --write
dkcp query "how do I deploy?"
dkcp check
```
