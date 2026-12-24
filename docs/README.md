---
title: "Overview"
description: "Index of the dkcp documentation: user guide, reference, development and KCP specification."
order: 10
---

# dkcp documentation

dkcp is a CLI, an MCP server and a Go library for Knowledge Context Protocol (KCP) manifests.

## Introduction

| Page | Content |
|---|---|
| [Concepts](concepts.md) | manifest, unit, retrieval flow, trust model |
| [Getting started](user/getting-started.md) | installation, first manifest, first query |

## User guide

| Page | Content |
|---|---|
| [CLI reference](user/commands.md) | commands, exit codes, JSON output |
| [Manifest format](user/manifest.md) | unit fields: types, values, defaults, limits |
| [Query](user/query.md) | scoring, filters, token budget |
| [MCP server](user/mcp-server.md) | client configuration, tools, HTTP transport, content access rules |
| [Drift detection and CI](user/ci.md) | `sync`, `check`, `accept`; GitHub Actions workflow |
| [LLM-assisted authoring](user/ai-authoring.md) | `draft`, `review`, `summarize`; provider configuration |
| [Retrieval evaluation](user/evaluation.md) | test cases, hit rate, MRR, CI thresholds |
| [Semantic search](user/semantic-search.md) | embedding index, experimental `hybrid` scorer |
| [Signing and verification](user/signing.md) | signature envelope, allowlist, trust tiers, rollback protection |
| [Trusted render](user/trusted-render.md) | load eligibility, text sanitisation |
| [Access control](user/access-control.md) | sensitivity, processing restrictions, approvals, attestation |
| [Composition and federation](user/composition-and-federation.md) | includes, overrides, federated manifests |
| [Usage log](user/usage-log.md) | local SQLite log, `dkcp stats` |
| [Go library](user/go-library.md) | packages, example, error handling |

## Reference

| Page | Content |
|---|---|
| [Glossary](glossary.md) | definitions of KCP and dkcp terms |
| [Diagnostic codes](diagnostics.md) | code, severity and condition of each diagnostic |

## Development

| Page | Content |
|---|---|
| [Architecture](developer/architecture.md) | modules, packages, dependency rules |
| [Conformance](developer/conformance.md) | upstream suite, proposed fixtures, findings |
| [Interoperability tests](interop.md) | harness for comparison with other implementations |
| [Packaging](packaging.md) | archives, Linux packages, reproducible builds |

## KCP specification

| Page | Content |
|---|---|
| [KCP specification findings](spec-findings.md) | ambiguities in the specification, with proposed changes |
| [Interoperability report](interop-report.md) | differences between implementations, per input |
