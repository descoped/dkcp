# Pages

Each topic has one page. Other pages link to it.

## Folders

| Folder | Reader | In the sidebar |
|---|---|---|
| `docs/` | everyone | Introduction, Reference, Development, KCP specification |
| `docs/user/` | developers who use the command, the MCP server or the library | User guide |
| `docs/developer/` | developers who change dkcp | Development |

Pages in `docs/user/` do not name internal Go packages, except on the Go library page.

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

Leave existing files where they are when code or tests name their path (`docs/spec-findings.md`, `docs/diagnostics.md`,
`docs/interop-report.md`, `docs/interop.md`, `docs/packaging.md`). The site puts them in the right sidebar group. A generated page gets its front matter from its generator, because a test compares the file with the output.

`docs/findings-inbox/` and `docs/proposals/` are working material. They are not on the site and need no front matter.

## The root README

The README is for somebody who decides whether to use dkcp. Keep it to about two screens:

1. what dkcp is, in two sentences
2. a short example with real output
3. installation, or how to build it before the first release
4. a table of links to the pages
5. status, development and licence

Everything else belongs in `docs/user/`.

## A user page

1. **Title and first sentence:** the command or feature, a technical verb and its object.
2. **Example:** the shortest command that is useful, and its output.
3. **Topic sections**, one heading each, a noun phrase.
4. **Options** in a table: name, value, default. `dkcp help <command>` has the complete list, so do not copy it.
5. **Errors** in a table: code, cause, fix.
6. **Limitations**.

Aim for less than 150 lines. If a page needs more, it probably covers two topics.

An AI assistant copies examples as they are. So write complete commands, exact field names and closed lists of values,
and never "and so on".

## Front matter

```yaml
---
title: "Semantic search"
description: "Add embedding-based search to dkcp query with the experimental hybrid scorer."
order: 80
---
```

`title` is the name in the sidebar. `description` is one sentence for search results and `llms.txt`. The page then
starts with its own `# Title`.

## Examples

- Use one fictional project, Acme, on all pages: `docs/deploy.md`, `docs/rollback.md`, `docs/api.md`.
- Put commands in a `console` block with `$` before each command, followed by the output.
- Name the language of each code block. Format JSON with two spaces.
- Use an environment variable for a key, and a placeholder such as `<model>` for a model name that gets old.

## Diagrams

Use a diagram when it is faster to read than text: how a question becomes a selection of documents, how the three
modules depend on each other, how a signature is checked. Use Mermaid for a flow and SVG with light and dark colours
for a structure. One idea in a diagram, twelve boxes at most, and the same terms as the text.
