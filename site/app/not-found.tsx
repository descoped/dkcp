import Link from 'next/link'

// 404.html: GitHub Pages serves it for an address the site has no page for
export default function NotFound(): React.ReactElement {
  return (
    <main className="not-found">
      <h1>Page not found</h1>
      <p className="lead">404: no page at this URL.</p>
      <p>
        <Link href="/">Home</Link> · <Link href="/docs/">Documentation</Link>
      </p>
    </main>
  )
}
