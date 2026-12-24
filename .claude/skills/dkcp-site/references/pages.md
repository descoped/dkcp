# Pages

Each topic has one page. Other pages link to it.

## Folders

| Folder | Reader | In the sidebar |
|---|---|---|
| `docs/` | everyone | Start here, and KCP specification |
| `docs/user/` | developers who use the command, the MCP server or the library | Using dkcp |
| `docs/developer/` | developers who change dkcp | Developing dkcp |

Pages in `docs/user/` do not name internal Go packages, except on the Go library page.

## The pages

The third column says where the text is today. Move it, check it and rewrite it; do not copy it.

| Page | Explains | Source today |
|---|---|---|
| `docs/README.md` | index of all pages | new |
| `docs/concepts.md` | what KCP is, what a manifest and a unit are, how an agent uses them, where dkcp fits | `README.md` "What it is" |
| `docs/glossary.md` | each KCP and dkcp term, defined once | new; start from `language.md` |
| `docs/diagnostics.md` | every diagnostic code | generated |
| `docs/spec-findings.md` | open questions in the specification, with proposals | exists |
| `docs/interop-report.md` | differences from other implementations | generated |
| `docs/user/getting-started.md` | build, `init`, `accept`, `query`, `check` on a small project | `README.md` "Commands" |
| `docs/user/manifest.md` | writing good units: `intent`, `triggers`, `not_for`, `depends_on` | new |
| `docs/user/query.md` | `dkcp query`: scoring, filters, token budget, dates | `dkcp help query` |
| `docs/user/mcp-server.md` | `dkcp mcp`: client configuration, tools, HTTP transport, what is served | `README.md` "Serving a manifest to an MCP client" |
| `docs/user/ci.md` | `sync`, `check` and `accept`; a complete GitHub Actions example | `README.md` "Commands" |
| `docs/user/ai-authoring.md` | `draft`, `review`, `summarize`: providers, what is sent, review | `README.md` "Drafting with a model" |
| `docs/user/evaluation.md` | `eval`, `eval generate`, `tune`: the case file, the metrics, thresholds | `README.md` "Measuring the routing" |
| `docs/user/semantic-search.md` | `index` and the `hybrid` scorer, marked as experimental | `README.md` "Searching by meaning, an experiment" |
| `docs/user/signing.md` | `keygen`, `sign`, `verify`, the allowlist, trust tiers, rollback protection | `README.md` "Refusing an older manifest" |
| `docs/user/trusted-render.md` | `dkcp render` and what it leaves out | `dkcp help render` |
| `docs/user/access-control.md` | sensitivity, restrictions, approvals, attestation, `dkcp authority` | `README.md`, `dkcp help authority` |
| `docs/user/composition-and-federation.md` | including and referring to other manifests | `dkcp help federation` |
| `docs/user/usage-log.md` | the local usage database and `dkcp stats` | `README.md` "Usage log of the render" |
| `docs/user/go-library.md` | the packages, one example that reads and queries a manifest | the package examples |
| `docs/developer/architecture.md` | the three modules and which package may import which | `.claude/CLAUDE.md` "Layout" |
| `docs/developer/conformance.md` | the upstream suite, the proposed fixtures, how a finding is recorded | `conformance/proposed/README.md` |
| `docs/interop.md`, `docs/packaging.md` | the interoperability harness; building packages | exist; developer pages |

Leave existing files where they are when code or tests name their path (`docs/spec-findings.md`, `docs/diagnostics.md`,
`docs/interop-report.md`, `docs/interop.md`, `docs/packaging.md`). Put them in the right sidebar group with front
matter. A generated page gets its front matter from its generator, because a test compares the file with the output.

`docs/findings-inbox/` and `docs/proposals/` are working material. They are not on the site and need no front matter.

## The root README

The README is for somebody who decides whether to use dkcp. It fits on about two screens:

1. what dkcp is, in two sentences
2. a short example with real output
3. installation, or how to build it before the first release
4. a table of links to the pages
5. status, development and licence

Move everything else to `docs/user/`.

## A user page

1. **Title and first sentence:** what the command or feature does.
2. **Example:** the shortest command that is useful, and its output.
3. **Common tasks**, one heading each.
4. **Options** that need explaining, in a table. `dkcp help <command>` has the complete list, so do not copy it.
5. **Errors** that a reader is likely to meet: the code, the cause and the fix.
6. **Limits**, and links to related pages.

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
