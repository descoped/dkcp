# The landing page

The reader is a developer. The page is a technical summary of dkcp: one section per feature, with code.

## Hero

- **Eyebrow:** Knowledge Context Protocol (KCP). Nothing else.
- **Headline:** KCP implementation in Go.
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

| Row type | Use |
|---|---|
| `row-wide` | text beside code or the figure; default |
| `row-halves` | two short sections side by side; currently unused |
| `row-thirds` | heading and three columns, from `###` headings |

- No cards, no tinted boxes. Accent colour only for the primary button, links and the selected unit in the figure.
- One column on a phone.
- One figure, in the hero (`site/components/figures.tsx`), readable on a phone without scrolling.

## Revision

Revise one section at a time: edit `site/content/landing/home.md`, run its commands, run the checks in `SKILL.md`, show
the section to the owner on localhost, record the approval in the site plan.
