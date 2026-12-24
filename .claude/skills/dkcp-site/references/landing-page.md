# The landing page

The visitor is a developer with a repository full of documentation, and an AI agent that should read the right part of
it. They have probably not heard of KCP. After one screen they know what dkcp is. After the page they know whether to
try it.

## Hero

- **Says:** dkcp is a command-line tool, an MCP server and a Go library for Knowledge Context Protocol manifests. A
  manifest tells an AI agent which documents a project has and which question each one answers.
- **Shows:** the figure: a question, the entries in `knowledge.yaml`, and the selected document.
- **Buttons:** Get started, View on GitHub.
- **Avoid:** "knowledge layer", "supercharge", "AI-ready", and every claim about saved tokens or cost.

## Sections

The section contract in `site/krantho.collections.ts` uses these headings in this order. If you change one here,
change it there too.

| # | Heading | Answers | Shows | Verify in |
|---|---|---|---|---|
| 1 | What a manifest contains | What do I add to my project? | a `knowledge.yaml` with two units | `scaffold/`, `manifest/` |
| 2 | Select documents by question | How does an agent find the right document? | `dkcp query` with a token budget, and why each unit matched | `query/` |
| 3 | MCP server | How do I connect my AI assistant? | the client configuration; the tools `search_knowledge` and `get_unit` | `cmd/dkcp/internal/mcpserver/` |
| 4 | Keep the manifest up to date | What happens when documents change? | `dkcp sync` and a CI step with `dkcp check` | `sync/`, `drift/` |
| 5 | AI-assisted authoring | Do I have to write it all by hand? | `dkcp draft`, a review, `dkcp accept`; the provider is your choice | `author/`, `cmd/dkcp/internal/cli/author*.go` |
| 6 | Retrieval evaluation | Does it find the right documents? | an evaluation case and the output of `dkcp eval` | `eval/` |
| 7 | Signatures and trust | Can I trust a manifest from another team? | `dkcp sign` and `dkcp verify`; Ed25519, and the hybrid ML-DSA-65 with Ed25519 | `signature/`, `trust/` |
| 8 | Go library | Can I build it into my own program? | a short program that queries a manifest | the package examples, `examples/agentcontext/` |
| 9 | Built from the specification | Does it work with other KCP tools? | the upstream conformance suite and the interoperability report | `conformance/`, `docs/interop.md` |
| 10 | Get started | How do I try it? | build or install, then three commands | run it |

Sections 1 to 4 are the core of dkcp and need no AI provider. Say so. Sections 5 and 6 are optional to use.

## Text

- A heading, two or three sentences, one code block and one link. A section that needs more belongs in the docs.
- The first sentence says what the feature does.
- The language rules apply here too, without exception for a landing page.

## Layout

Use the three row types of the reference site, one type for each section:

- `row-wide`: text beside code or a figure. Most sections.
- `row-halves`: two short sections side by side. Sections 8 and 9 fit.
- `row-thirds`: a heading and three options.

No cards and no tinted boxes. Colour only for the primary button, links and what a figure highlights. One column on a
phone.

One figure is enough, in the hero (`site/components/figures.tsx`): the question of an agent, the entries in
`knowledge.yaml`, and the selected document. Its text must be readable on a phone without scrolling. A
developer who does not know KCP must understand it without the text.

## One section at a time

1. Write the text and run its commands. Put the draft in the site plan.
2. Build the section into `site/content/landing/home.md`.
3. Run the checks in `SKILL.md`.
4. Show it to the owner on localhost. When the owner approves it, mark it as done in the plan and start the next one.
