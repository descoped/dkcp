---
title: "Overview"
description: "All pages of the dkcp documentation, for users and for contributors."
order: 10
---

# dkcp documentation

dkcp is a command-line tool, an MCP server and a Go library for Knowledge Context Protocol (KCP) manifests. If you are
new to KCP, read [Concepts](concepts.md), then [Getting started](user/getting-started.md).

## Using dkcp

| Page | Explains |
|---|---|
| [Getting started](user/getting-started.md) | building dkcp and creating a first manifest |
| [Write a manifest](user/manifest.md) | the fields that help an agent to find the right document |
| [Query](user/query.md) | finding documents by question, with filters and a token budget |
| [MCP server](user/mcp-server.md) | giving an AI assistant access to the documents |
| [CI](user/ci.md) | keeping the manifest up to date |
| [AI-assisted authoring](user/ai-authoring.md) | generating fields and summaries with an AI model |
| [Retrieval evaluation](user/evaluation.md) | measuring whether questions return the right document |
| [Semantic search](user/semantic-search.md) | the experimental scorer that uses embeddings |
| [Sign and verify](user/signing.md) | keys, signatures, trust tiers and rollback protection |
| [Trusted render](user/trusted-render.md) | a checked version of the manifest for agents |
| [Access control](user/access-control.md) | sensitivity, restrictions and permissions |
| [Composition and federation](user/composition-and-federation.md) | using several manifests together |
| [Usage log](user/usage-log.md) | local usage statistics |
| [Go library](user/go-library.md) | using dkcp in a Go program |

## Developing dkcp

| Page | Explains |
|---|---|
| [Architecture](developer/architecture.md) | the modules, the packages and their dependencies |
| [Conformance](developer/conformance.md) | the test suites, and how to record a finding |
| [Interoperability tests](interop.md) | comparing dkcp with other implementations |
| [Packaging](packaging.md) | building archives and packages |

## Reference

| Page | Explains |
|---|---|
| [Concepts](concepts.md) | what KCP is and where dkcp fits |
| [Glossary](glossary.md) | the terms used in these pages |
| [Diagnostic codes](diagnostics.md) | every code that dkcp prints |
| [KCP specification findings](spec-findings.md) | open questions in the specification, with proposals |
| [Interoperability report](interop-report.md) | where implementations give different answers |
