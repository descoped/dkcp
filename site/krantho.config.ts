import { defineKranthoConfig } from '@krantho/config'

const description =
  'CLI, MCP server and Go library for Knowledge Context Protocol (KCP) manifests: validation, document retrieval, drift ' +
  'detection, retrieval evaluation and signature verification.'

/**
 * The site of dkcp: a landing page and the documentation. The documentation pages are the markdown files
 * in ../docs, the same files GitHub shows in the repository. A build for publishing sets KRANTHO_SITE_BASE_URL
 * to the address of the site; its path is the path every page is served under.
 */
export default defineKranthoConfig({
  site: {
    domain: 'localhost',
    name: 'dkcp',
    description,
    language: 'en',
    baseUrl: 'http://localhost:3000',
  },
  // The folder whose git history dates each page
  paths: { contentDir: '../docs' },
  // The markdown files are the content: no database, every page written at build
  persistence: { provider: 'filesystem' },
  cache: { pages: 'none' },
  // The docs may hold @-names (a package version, @main): no @field substitution
  content: { atNotation: false },
  // The structured data each page carries
  seo: {
    identity: 'SoftwareApplication',
    // What the site is about, with only what the repository says; on every page's graph
    site: {
      entities: [
        {
          '@type': 'SoftwareApplication',
          properties: {
            name: 'dkcp',
            description,
            applicationCategory: 'DeveloperApplication',
            programmingLanguage: ['Go'],
            license: 'https://github.com/descoped/dkcp/blob/main/LICENSE',
            author: { '@type': 'Organization', name: 'Descoped', url: 'https://descoped.io' },
          },
        },
      ],
    },
    collections: { docs: ['TechArticle'], user: ['TechArticle'], developer: ['TechArticle'] },
  },
})
