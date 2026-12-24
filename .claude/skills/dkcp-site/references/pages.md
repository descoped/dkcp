# Pages

One page per topic. Other pages link to it.

## Folders

| Folder | Audience | Sidebar group |
|---|---|---|
| `docs/` | all | Introduction, Reference, Development, KCP specification |
| `docs/user/` | users of the CLI, the MCP server and the library | User guide |
| `docs/developer/` | contributors | Development |

`docs/user/` does not mention internal Go packages, except in `go-library.md`.

## The pages

| Page | Title | Content |
|---|---|---|
| `docs/README.md` | Overview | index of all pages |
| `docs/concepts.md` | Concepts | KCP, manifest, unit, retrieval flow, trust |
| `docs/glossary.md` | Glossary | definitions of KCP and dkcp terms |
| `docs/diagnostics.md` | Diagnostic codes | generated: every diagnostic code |
| `docs/spec-findings.md` | KCP specification findings | open points in the specification, with proposals |
| `docs/interop-report.md` | Interoperability report | generated: differences from other implementations |
| `docs/user/getting-started.md` | Getting started | build, `init`, `accept`, `query`, `check` |
| `docs/user/commands.md` | CLI reference | commands, exit codes, JSON output |
| `docs/user/manifest.md` | Manifest format | unit fields: types, values, defaults, limits |
| `docs/user/query.md` | Query | scoring, filters, token budget, validity |
| `docs/user/mcp-server.md` | MCP server | client configuration, tools, HTTP transport, content access rules |
| `docs/user/ci.md` | Drift detection and CI | `sync`, `check`, `accept`; GitHub Actions workflow |
| `docs/user/ai-authoring.md` | LLM-assisted authoring | `draft`, `review`, `summarize`: providers, data sent, review |
| `docs/user/evaluation.md` | Retrieval evaluation | `eval`, `eval generate`, `tune`: case file, metrics, thresholds |
| `docs/user/semantic-search.md` | Semantic search | `index` and the experimental `hybrid` scorer |
| `docs/user/signing.md` | Signing and verification | `keygen`, `sign`, `verify`, allowlist, trust tiers, rollback protection |
| `docs/user/trusted-render.md` | Trusted render | `dkcp render`, load eligibility, sanitisation |
| `docs/user/access-control.md` | Access control | sensitivity, restrictions, approvals, attestation, `dkcp authority` |
| `docs/user/composition-and-federation.md` | Composition and federation | includes, overrides, federated manifests |
| `docs/user/usage-log.md` | Usage log | local usage database, `dkcp stats` |
| `docs/user/go-library.md` | Go library | packages, example, error handling |
| `docs/developer/architecture.md` | Architecture | modules, packages, dependency rules |
| `docs/developer/conformance.md` | Conformance | upstream suite, proposed fixtures, findings |
| `docs/interop.md` | Interoperability tests | the interoperability harness |
| `docs/packaging.md` | Packaging | archives and packages |

Do not move `docs/spec-findings.md`, `docs/diagnostics.md`, `docs/interop-report.md`, `docs/interop.md` or
`docs/packaging.md`: code and tests refer to these paths. `site/lib/krantho.ts` maps them to sidebar groups. The front
matter of a generated page is in its generator.

`docs/findings-inbox/` and `docs/proposals/` are working material: not on the site, no front matter.

## README.md

About two screens: definition (two sentences), example with real output, features, installation, documentation table,
conformance, development, licence. Everything else belongs in `docs/user/`.

## Structure of a user page

1. **Title and first sentence:** command or feature, technical verb, object.
2. **Example:** the shortest useful command and its output.
3. **Topic sections:** noun phrases as headings.
4. **Options:** table with name, value, default. `dkcp help <command>` has the complete list; do not copy it.
5. **Errors:** table with code, cause, fix.
6. **Limitations.**

Maximum: 150 lines, or 180 for a page that consists mostly of reference tables. Split a longer page by topic.

Form, the same on every page:

- "ID" in prose, `id` for the field.
- Table cells: lower case, no full stop. This includes the columns Cause and Fix.
- Exit code tables start at 0.
- A missing feature is a bullet in Limitations: "- Not supported: semantic search."

LLM agents copy examples verbatim: write complete commands, exact field names and closed value lists. Never "and so on".

## Front matter

```yaml
---
title: "Semantic search"
description: "Embedding index and experimental hybrid scorer for Knowledge Context Protocol (KCP) queries."
order: 80
---
```

`title`: sidebar label, equal to the title in the table above. `description`: one sentence for search results and
`llms.txt`. `order`: position in the sidebar group. The page body starts with `# <title>`.

## Examples

- Project: Acme, with `docs/deploy.md`, `docs/rollback.md` and `docs/api.md`, on every page.
- Commands: `console` block, `$` before each command, followed by the output.
- Language tag on every code block. JSON with two-space indentation.
- API keys as environment variables. Placeholders such as `<model>` for model IDs.

## Diagrams

Mermaid for flows, SVG with light and dark colours for structures. One subject per diagram, at most twelve nodes, labels
from the terms table.
