# The dkcp website

The source of https://dkcp.descoped.io, a static site: a landing page, and the documentation in `../docs`. It is built
with [krantho](https://krantho.com) and Next.js. On each push to `main` that changes the documentation or the site,
`.github/workflows/site.yml` deploys it to GitHub Pages.

```sh
cd site
pnpm install
pnpm dev           # http://localhost:3000
pnpm build         # static files in out/, with the search index
pnpm check-links   # every link and anchor in out/
pnpm check:screens # layout, menu and search on phones, tablets and desktops
```

`pnpm check:screens` tests the files in `out/` in portrait and landscape, in WebKit (the engine of Safari) and Chromium.
Install the browsers once with `pnpm exec playwright-core install --only-shell chromium webkit`. `pnpm check:screens
<directory>` also writes screenshots.

`pnpm dev` caches the Markdown files. Restart it after a change in `docs/` or `content/`.

| Address | Source |
|---|---|
| `/` | `content/landing/home.md`; the front matter is the hero, and each `##` section is a row |
| `/docs/` | `../docs/README.md` |
| `/docs/<name>/` | `../docs/<name>.md` |
| `/docs/user/<name>/`, `/docs/developer/<name>/` | the files in `../docs/user` and `../docs/developer` |
| `/llms.txt`, `/sitemap.xml`, `/robots.txt` | generated from the pages |

- `krantho.collections.ts` lists the sections of the landing page. A heading in `home.md` must match it exactly.
- `lib/krantho.ts` sets the sidebar groups. The order within a group is the `order` in the front matter of a page.
- `components/figures.tsx` renders the landing page figure.
- `app/globals.css` defines colours and sizes for the light and dark themes.

Style guide: `.claude/skills/dkcp-site/references/language.md`. `just docs-check` enforces it.
