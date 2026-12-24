import { createStaticSite } from '@krantho/static'
import { initServerLoader } from '@krantho/ui-react/server'
import config from '../krantho.config'
import { collections } from '../krantho.collections'

// Pages read the markdown in ../docs through the site's loader. A link to another file of docs/
// (glossary.md#query) becomes that page's address, under the path the site is served under, so the files
// read the same on GitHub and on the site. An image with copies in public/_krantho/images/ is shown as a <picture>,
// and `sizes` is how wide the page shows it: the width of the text of a docs page (about 54rem on a wide window) once the window has room for the sidebar
// beside it, else the window's width.
export const site = createStaticSite({
  config,
  collections,
  images: { sizes: '(min-width: 65rem) 54rem, 100vw' },
})
initServerLoader(site.loader, site.rendering)

/** The collections that hold documentation pages, in the order the sidebar shows them */
export const docCollections = ['docs', 'user', 'developer'] as const
export type DocCollection = (typeof docCollections)[number]

/** The sidebar's heading of each collection */
const groupOf: Record<DocCollection, string> = {
  docs: 'Introduction',
  user: 'User guide',
  developer: 'Development',
}

/** The pages of docs/ itself that belong to another group than "Introduction", by slug */
const groupOfPage: Record<string, string> = {
  glossary: 'Reference',
  diagnostics: 'Reference',
  interop: 'Development',
  packaging: 'Development',
  'spec-findings': 'KCP specification',
  'interop-report': 'KCP specification',
}

/** The groups in the order of the sidebar */
const groupOrder = ['Introduction', 'User guide', 'Reference', 'Development', 'KCP specification']

/** A docs page as the sidebar and the pager list it */
export interface DocLink {
  collection: DocCollection
  slug: string
  title: string
  href: string
  group: string
  /** The sidebar's subgroup the page is indented under, from its front matter; none for a page on its own */
  section?: string
}

/** The address of a docs page: docs/README.md is the documentation's home page */
export function docHref(collection: DocCollection, slug: string): string {
  if (collection === 'docs') return slug === 'index' ? '/docs/' : `/docs/${slug}/`
  return `/docs/${collection}/${slug}/`
}

const orderOf = (fields: Record<string, unknown>): number =>
  typeof fields.order === 'number' ? fields.order : Number.MAX_SAFE_INTEGER

/** The published docs pages in reading order: each group in turn, its pages by `order`, then title */
export async function docLinks(): Promise<DocLink[]> {
  const links: (DocLink & { order: number })[] = []
  for (const collection of docCollections) {
    const docs = await site.loader.listPublishedSummaries(collection)
    const sorted = [...docs].sort(
      (a, b) =>
        orderOf(a.fields) - orderOf(b.fields) || String(a.fields.title).localeCompare(String(b.fields.title)),
    )
    for (const doc of sorted) {
      links.push({
        collection,
        slug: doc.slug,
        title: String(doc.fields.title),
        href: docHref(collection, doc.slug),
        order: orderOf(doc.fields),
        group: (collection === 'docs' && groupOfPage[doc.slug]) || groupOf[collection],
        ...(typeof doc.fields.section === 'string' ? { section: doc.fields.section } : {}),
      })
    }
  }
  // The sort is stable. A group can have pages of two collections, so `order` counts within the whole group.
  return links.sort((a, b) => groupOrder.indexOf(a.group) - groupOrder.indexOf(b.group) || a.order - b.order)
}
