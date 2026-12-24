---
title: "dkcp: Knowledge Context Protocol manifests for AI agents"
description: >-
  A command-line tool, an MCP server and a Go library for Knowledge Context Protocol (KCP) manifests, so that AI agents
  find and load only the documents they need.
eyebrow: "Knowledge Context Protocol (KCP) · Open source, Apache-2.0"
headline: "Tell AI agents which document answers which question"
subline: >-
  dkcp is a command-line tool, an MCP server and a Go library for KCP manifests. A manifest lists the documents of a
  project and the question each one answers. An agent searches it and loads only the documents it needs.
primary-label: "Get started"
primary-href: "/docs/user/getting-started/"
secondary-label: "View on GitHub"
secondary-href: "https://github.com/descoped/dkcp"
---

## What a manifest contains

A manifest is one file, `knowledge.yaml`, in your repository. It has an entry for each document: the question the
document answers, search terms, who it is for and what to read first.

`dkcp init` creates it from the documents you already have. You then improve the questions.

[Write a manifest](/docs/user/manifest/)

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

## Select documents by question

`dkcp query` ranks the documents for a question and shows why each one matched. You can filter by audience, date or
sensitivity, and set a token budget.

The search uses keywords and no AI model, so the same question always gives the same result.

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

`dkcp mcp` gives an AI assistant access to the documents over the Model Context Protocol. The assistant searches with
`search_knowledge` and reads a document with `get_unit`.

The server is read-only. It checks each document against the hash in the manifest, and follows the access rules that
the manifest declares.

[Connect an assistant](/docs/user/mcp-server/)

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

## Keep the manifest up to date

The manifest has a hash of each document. `dkcp check` fails a build when a document has changed, is missing or has no
entry. `dkcp sync` updates the hashes and marks the entries that need a review.

[Use dkcp in CI](/docs/user/ci/)

```console
$ dkcp check
knowledge.yaml: clean (0 errors, 0 warnings, 0 infos)
```

<!-- label: After you change a document -->
```sh
dkcp sync --write         # update hashes and sizes
dkcp accept docs-api      # after you have reviewed the entry
```

## AI-assisted authoring

`dkcp draft` generates the question and the search terms for each document with an AI model. The entries are marked as
drafts until you accept them.

This is optional. You choose the provider: OpenAI, Anthropic, Gemini, OpenRouter or a local server. Nothing is sent
before you configure one, and documents that the manifest marks as confidential are excluded.

[AI-assisted authoring](/docs/user/ai-authoring/)

```sh
export DKCP_PROVIDER=anthropic DKCP_MODEL=<model>

dkcp draft --dry-run      # show what would be sent
dkcp draft --write        # write the drafts
dkcp accept docs-deploy   # after you have reviewed the entry
```

## Retrieval evaluation

Write down questions that people ask, and the document that should answer each one. `dkcp eval` measures how often the
right document comes first, and can fail a build when the result gets worse.

[Evaluate retrieval](/docs/user/evaluation/)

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

## Signatures and trust

A team can sign its manifest, with Ed25519 or with a combination of Ed25519 and the post-quantum algorithm ML-DSA-65.
You keep a list of the keys that you trust.

A valid signature shows who signed the manifest and that it has not changed since. It does not show that the documents
are correct.

[Sign and verify](/docs/user/signing/)

```console
$ dkcp sign --key acme.key
...
$ dkcp verify --key acme.pub
...
knowledge.yaml: verified: 1 of 1 signature is by a key given with --key
```

## Go library

The packages behind the command are a Go library. Use them to read, validate, query and verify manifests in your own
program. The library uses no AI model, and makes no network requests unless you ask it to fetch a manifest.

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

## Built from the specification

dkcp is an independent implementation of the
[Knowledge Context Protocol](https://github.com/Cantara/knowledge-context-protocol), written from version 0.34 of its
specification.

### Conformance suite

Every change is tested with the conformance suite of the specification, copied unchanged.
[Conformance](/docs/developer/conformance/)

### Interoperability

The same inputs run through dkcp and other KCP tools. The report lists each answer that differs.
[Interoperability report](/docs/interop-report/)

### Feedback to the specification

Where the specification is unclear, dkcp records the question with a proposal and a test.
[Specification findings](/docs/spec-findings/)

## Get started

There is no release yet. Build dkcp from source with Go 1.27, then create a manifest in your project. You need no
account and no AI provider.

[Getting started](/docs/user/getting-started/)

```sh
git clone https://github.com/descoped/dkcp.git
cd dkcp/cmd/dkcp
go build -o ../../bin/dkcp .
```

<!-- label: In your project -->
```sh
dkcp init --write
dkcp query "how do I deploy?"
dkcp check
```
