---
name: dkcp-site
description: >-
  How to write and build the dkcp website: the documentation in docs/, the krantho static site in site/ and its landing
  page. Covers who the pages are for, which page explains what, the technical terms to use and the awkward phrases to
  avoid, how every statement and command is checked, the sections of the landing page, and the checks before
  publishing. Use this whenever a task writes, revises, shortens, reviews or translates dkcp documentation, the root
  README.md, a glossary entry, a diagram, a code example or the landing page, touches site/ or
  .github/workflows/site.yml, or asks to build, design, reword or publish the dkcp site or landing page. Use it also
  when somebody says that dkcp's text is hard to read, wordy or awkward, even if they do not mention a site.
---

# The dkcp site

dkcp is a Go library, a command-line tool and an MCP server for Knowledge Context Protocol (KCP) manifests. This skill
says how its documentation and website are written.

- `docs/` holds the documentation as plain GitHub Markdown. The site shows the same files.
- `site/` holds the krantho static site (Next.js, `output: 'export'`). `site/README.md` describes its files. It is
  not published yet.
- `site/content/landing/home.md` holds the text of the landing page. Text is content, layout is code.

| Read this | Before you |
|---|---|
| [references/language.md](references/language.md) | write or edit any text |
| [references/pages.md](references/pages.md) | add, move or revise a page in `docs/`, or the root `README.md` |
| [references/landing-page.md](references/landing-page.md) | work on the landing page |

The general method is in the skill `krantho-docs-site`, with its reference site and the krantho guides it names. Load
it before you change `site/`. Where it differs from this page, this page applies. `.claude/CLAUDE.md` applies over both.

## Decisions

Made by the owner:

1. **Direct, concrete, technical English for developers.** The established technical term in every heading and sentence.
   No circumlocution. The owner rejected the first version of the site for "What a manifest contains" (now "Manifest
   format"). Read `references/language.md` before you write one line.
2. **dkcp is open source under Apache-2.0**, the licence of KCP itself.

Defaults, which the owner can change:

3. **Address:** `https://dkcp.descoped.io`, on GitHub Pages, after the owner approves it. Until then
   `.github/workflows/site.yml` builds the site and checks its links, and publishes nothing.
4. **Readers:** developers who use dkcp (`docs/user/`), and developers who change it (`docs/developer/`). AI assistants
   read the same pages.
5. **Describe the product, do not pitch it.** Say what dkcp does, how to use it and what its limits are. No "The
   problem" and "Our solution" sections.
6. **Two buttons in the hero:** Get started, and View on GitHub. No closing call to action.
7. **No analytics** and no text about it.

## Five rules for every page

1. **Start with what the reader can do.** The first sentence says what the command or feature does. The first code
   block works. Limits and special cases come later.
2. **Use the technical term, in headings too.** "Manifest format", "Drift detection", "Data sent to the provider".
   `references/language.md` has the terms, and `scripts/check-language.py` reports known faults.
3. **Define a KCP term once.** Link to the glossary where a term such as "unit" or "trust tier" first appears on a
   page. Do not paraphrase it.
4. **Explain each topic on one page.** Other pages have one sentence and a link.
5. **Write only what you have checked.** Run the command and copy its output, or find the behaviour in the code.

## Facts

- **The code is the source.** The README, a comment and an older page can be out of date. Check them.
- **Run every command shown.** `just build` writes `bin/dkcp`. Use a small example project in a temporary directory,
  not this repository. Show the output the command gave, shortened only with a line `...`.
- **Until the first release, there is nothing to install.** Show how to build from source. Do not show a Homebrew,
  `go install` or download command that does not work yet. After the first release, pages describe the released version.
- **AI features need a provider.** A page that shows `dkcp draft` or `dkcp index` says which provider was used, or uses
  a local server. Never show output that did not come from a run, and never show a key.
- **Do not overstate signatures.** A valid signature shows who signed the manifest and that it has not changed since.
  It does not show that the content is correct or current.
- **Do not overstate measurements.** The retrieval results in this repository come from small sets of questions. Give
  the number of questions with every number, and never use one as a headline.
- **dkcp is an independent implementation.** It is not the official one, and nobody has endorsed it. Link to the
  [KCP repository](https://github.com/Cantara/knowledge-context-protocol) for the specification.
- **Be neutral about other implementations.** `docs/interop-report.md` lists differences. Say what differs and which
  part of the specification applies. Never say that another tool is wrong or insecure. If you find a security problem in
  one, do not write about it anywhere in this repository. Tell the owner.
- **Leave out** private repositories, local paths, people, internal plans and how the repository is worked on.
- **Say what is missing** where the reader needs it, in a paragraph that starts with `Not supported:`.

Write "Knowledge Context Protocol (KCP)" at the first mention on a page and in its description. Other projects are
called KCP too, and a reader from a search engine must see which one this is.

## Writing or revising a page

1. Read `references/pages.md` to find which page owns the topic.
2. List what the page says, and check each statement against the code or by running it.
3. Write the example first, then the text around it.
4. Remove what the reader does not need. If a sentence repeats the one before it, delete one.
5. Compare each heading and sentence with the documentation of Go, Kubernetes or Terraform. Rewrite what they would not
   print.
6. Run the checks below, and look at the page on GitHub.

## Building the site

Do this in order. Each step ends with something the owner can look at.

1. **Documentation.** The pages in `references/pages.md` exist. Before the site is built, read each one again as a new
   reader. The site is only as good as these pages.
2. **Framework.** `site/` exists, with one collection for each folder: `docs`, `docs/user` and `docs/developer`.
   `docs/findings-inbox/` and `docs/proposals/` are not on the site.
3. **Landing page.** All ten sections have a first version. Revise one section at a time, as
   `references/landing-page.md` says.
4. **Publish** when the owner says so. The DNS record is made in another repository. GitHub Pages and the domain follow
   the owner's notes for Pages sites, which `krantho-docs-site` names.

The owner's site plan is kept outside the repository (`site-plan-*.md`). Read it first when you have it: it says which
section is in progress and what was agreed.

## Checks

Run from the root of the repository, before you show the work:

```sh
python3 -I .claude/skills/dkcp-site/scripts/check-md.py docs --skip findings-inbox --skip proposals
python3 -I .claude/skills/dkcp-site/scripts/check-language.py README.md docs/README.md docs/concepts.md docs/user
just generate && just manifest    # the generated pages, and the hashes in knowledge.yaml
just check
pnpm --dir site build && pnpm --dir site check-links
```

- `check-md.py` checks links, anchors, front matter and line length. It also reports long lines in the generated pages
  and in older ones. Those can stay.
- `check-language.py` finds phrases from the list in `references/language.md`. It cannot tell whether a text is good. A
  file without findings still has to be read.
- **Landing page:** paste `scripts/measure.js` into the browser at 1657, 1280, 820 and 390 pixels. `over` must be 0, and
  every code block must say `fits` on the three wide sizes.
- **Every changed page:** look at it in light and dark, on a wide and a narrow window.
- **A new page:** add a row to `docs/README.md` and a unit to `knowledge.yaml` with the question that the page answers.
  Then ask that question with `bin/dkcp query` and see that the page is the first result.

Report what you checked and what does not hold yet.
