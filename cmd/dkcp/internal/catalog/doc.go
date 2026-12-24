// Package catalog connects the MCP server to a manifest on disk: it is the
// [mcpserver.Catalog] of one knowledge.yaml.
//
// [Open] reads the manifest once, with a size limit, and decides everything
// on those bytes: it parses and validates them and asks package trust for the
// trust tier. The catalog then serves the version it judged. The units, the
// tier and the declared hashes do not change while the server runs, whatever
// happens to the file. A changed manifest, envelope or allowlist is noticed at
// the next request and logged once ([CodeManifestChanged]); it takes effect at
// a restart.
//
// The content of a unit is read at the request, by trust.Decision.Load only,
// which hashes the bytes it returns. So a unit with a declared hash is
// refused as soon as its file no longer has that hash. A unit without one is
// served with the bytes its file has at the time of the request.
//
// The composition of the manifest (SPEC.md §3.11) is resolved once, when the
// catalog is opened, from the bytes that were judged. When it fails, nothing is
// served. The units are those of the composed manifest, and the content of an
// included unit is read below the directory of the manifest that wrote its
// path. What such a unit may do is the rule of package trust
// (trust.Decision.IncludedRefusal): the tier of the manifest covers an included
// one only through a verified manifest_hash. The included manifests are watched
// as the manifest itself is.
//
// Federation is not resolved: a manifest with a manifests block is served
// without the units of the manifests it names, and [Catalog.Warnings] says so.
//
// The catalog has no gate of its own beyond trust: which units a client may
// know of is decided by package mcpserver, which passes the units of a search
// as its candidates. The query engine is given a manifest that holds the
// candidates and nothing else, so nothing it returns can be about another
// unit.
package catalog
