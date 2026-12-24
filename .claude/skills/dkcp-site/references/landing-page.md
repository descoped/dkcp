# The landing page

The reader is a developer. The page is a technical summary of dkcp: one section per feature, with code.

## Hero

- **Headline:** Knowledge Context Protocol implementation in Go.
- **Subline:** the three deliverables (CLI, MCP server, Go library) and the main functions.
- **Shows:** the retrieval figure: query, units in `knowledge.yaml`, selected document.
- **Buttons:** Get started, View on GitHub.
- **Avoid:** slogans, benefits, "AI-ready", and every claim about saved tokens or cost.

## Sections

The section contract in `site/krantho.collections.ts` uses these headings in this order. If you change one here,
change it there too.

| # | Heading | Shows | Verify in |
|---|---|---|---|
| 1 | Manifest format | a `knowledge.yaml` with two units | `scaffold/`, `manifest/` |
| 2 | Document retrieval | `dkcp query` with output | `query/` |
| 3 | MCP server | client configuration; tools `search_knowledge` and `get_unit` | `cmd/dkcp/internal/mcpserver/` |
| 4 | Drift detection | `dkcp check`, `dkcp sync`, `dkcp accept` | `sync/`, `drift/` |
| 5 | LLM-assisted authoring | `dkcp draft`, `dkcp accept` | `author/`, `cmd/dkcp/internal/cli/author*.go` |
| 6 | Retrieval evaluation | a case file and the output of `dkcp eval` | `eval/` |
| 7 | Manifest signing | `dkcp sign`, `dkcp verify` | `signature/`, `trust/` |
| 8 | Go library | parse and query a manifest | `examples/agentcontext/` |
| 9 | Specification conformance | conformance suite, interoperability tests, specification findings | `conformance/`, `docs/interop.md` |
| 10 | Installation | build from source, or install after the first release | run it |

## Text

- A heading, two or three sentences, one or two code blocks and one link.
- First sentence: command or feature, technical verb, object.
- `references/language.md` applies without exception.

## Layout

Use the three row types of the reference site, one type for each section:

- `row-wide`: text beside code or a figure. Most sections.
- `row-halves`: two short sections side by side. No section uses it now.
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
