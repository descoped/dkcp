import { defineKranthoConfig } from '@krantho/config'

const description =
  'A command-line tool, an MCP server and a Go library for Knowledge Context Protocol (KCP) manifests, so that AI ' +
  'agents find and load only the documents they need.'

/**
 * The site of dkcp: a landing page and the documentation. The documentation pages are the markdown files
 * in ../docs, the same files GitHub shows in the repository. The Pages workflow sets KRANTHO_SITE_BASE_URL to the
 * address Pages serves the site at; its path is the path every page is served under.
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
