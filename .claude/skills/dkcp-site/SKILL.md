---
name: dkcp-site
description: >-
  Style guide and build instructions for the dkcp developer website: README.md, the documentation in docs/, the krantho
  static site in site/ and its landing page. Defines the language (direct, concrete, technical; no circumlocution), the
  terms, the heading rules, the page titles, the landing page sections, the fact checks and the CI checks. Use it for
  every task that writes, revises, shortens, reviews or translates dkcp documentation, README.md, a heading, a glossary
  entry, a diagram, a code example, a diagnostic code description, command help or the landing page, that touches site/
  or .github/workflows/site.yml, or that designs or publishes the site. Use it also for a complaint that dkcp's text is
  wordy, awkward, vague or indirect, even without a mention of the site.
---

# dkcp site

| File | Content |
|---|---|
| [references/language.md](references/language.md) | language rules, headings, terms, rejected phrases. **Read it in full before writing any text.** |
| [references/pages.md](references/pages.md) | page list, fixed titles, page structure, examples, diagrams |
| [references/landing-page.md](references/landing-page.md) | hero, sections, layout |

Sources: `docs/` (plain GitHub Markdown, rendered unchanged), `site/content/landing/home.md` (landing page text),
`site/` (krantho, Next.js static export; see `site/README.md`). General method: skill `krantho-docs-site`. Precedence:
`.claude/CLAUDE.md`, this skill, `krantho-docs-site`.

## Owner decisions

1. **Language:** direct, concrete, technical English for developers. The established technical term in every heading and
   sentence. The owner rejected the first version of the site for headings such as "What a manifest contains". The
   correct heading is "Manifest format".
2. **Licence:** Apache-2.0.
3. **Hero eyebrow:** exactly "Knowledge Context Protocol (KCP)". No licence, status or slogan.
4. **Footer:** exactly "© 2026 Descoped · APL2". "Descoped" links to `https://descoped.io/`, "APL2" to `LICENSE` on
   GitHub.
5. **Logo:** the Descoped mark `|>o|` with the name "dkcp".
6. **URL:** `https://dkcp.descoped.io` on GitHub Pages. A push to `main` that changes the documentation or the site
   deploys it (`.github/workflows/site.yml`). A pull request builds the site and does not deploy it.

Defaults, open to change by the owner:

7. **Audience:** developers who use dkcp (`docs/user/`) and developers who change it (`docs/developer/`).
8. **Tone:** technical reference. No problem statement, no benefits, no call to action beyond the two hero buttons.
9. **No analytics.**

## Page rules

1. **First sentence:** command or feature, technical verb, object. Then a working example.
2. **Headings:** noun phrases. The same heading for the same kind of section on every page.
3. **Terms:** only those in the terms table of `references/language.md`. Link the first use of a KCP term to the glossary.
4. **One page per topic.** Other pages link to it.
5. **Verified statements only.** Run each command and copy its output, or find the behaviour in the code.

## Accuracy

- **The code is the source.** README, comments and existing pages may be stale.
- **Examples:** run every command with `bin/dkcp` (`just build`) in a temporary project, not in this repository. Shorten
  output only with a line `...`.
- **Releases:** document the latest published release. After each release, change the version in `getting-started.md`,
  `go-library.md` and `ci.md` (there also the checksum). `go install` does not work.
- **LLM features:** state the provider of the example, or use a local server. Never publish invented output or a key.
- **Signatures:** a signature authenticates the signer and the manifest bytes. It does not cover the correctness of the
  documents.
- **Benchmarks:** state the number of queries with every retrieval metric. No metric in a headline.
- **Independence:** dkcp is not the official KCP implementation. Link to the
  [KCP repository](https://github.com/Cantara/knowledge-context-protocol).
- **Other implementations:** state the difference and the section of the specification. Never call a tool wrong or
  insecure. Report a security problem in one to the owner only, never in this repository.
- **Excluded:** private repositories, local paths, people, internal plans.
- **Missing features:** list them under "Limitations".
- **First mention on a page and in its description:** "Knowledge Context Protocol (KCP)". Other projects use the name
  KCP.

## Workflow

1. Identify the page in `references/pages.md`.
2. Verify each existing statement against the code.
3. Write the example, then the text.
4. Delete every sentence that carries no fact.
5. Apply "The test" in `references/language.md` to each heading and sentence.
6. Run the checks. View the page in the site.

Landing page: revise one section at a time and show it to the owner on localhost. The owner's site plan
(`site-plan-*.md`) is outside the repository.

## Checks

```sh
just docs-check                  # language, headings, page titles, links, front matter
just generate && just manifest   # generated pages, hashes in knowledge.yaml
just check
pnpm --dir site build && pnpm --dir site check-links
pnpm --dir site check:screens   # phones, tablets and desktops, portrait and landscape, WebKit and Chromium
```

CI runs `just docs-check` for each pull request that changes `README.md`, `docs/`, `site/` or this skill. It fails on:

- a phrase in the "Rejected phrases" table of `references/language.md`
- a heading or title that starts with an interrogative or a vague verb
- a page title that differs from `references/pages.md`
- a broken link or anchor, or missing front matter

The scripts detect known faults only. Consistency rule: **when the owner rejects a phrase, add it to "Rejected phrases"
in the same pull request and correct every page with the same pattern.**

- **Safari on an iPhone:** the WebKit of `check:screens` has no notch and does not enlarge text. After a change of the
  header, the menu or the page width, also look at the page in an iPhone simulator, in portrait and landscape.
- **Landing page:** run `scripts/measure.js` in the browser at 1657, 1280, 820 and 390 pixels. `over` must be 0. Every
  code block must report `fits` at the three wide sizes.
- **Changed pages:** view in light and dark, wide and narrow.
- **New page:** add it to `references/pages.md`, `docs/README.md` and `knowledge.yaml`. Its `intent` must return it as
  the first result of `bin/dkcp query`.
