// Package compose resolves the composition block of a manifest (SPEC §3.11,
// RFC-0014): it reads the manifests a manifest includes, applies the
// overrides and the excludes, adds the manifest's own units and returns one
// composed manifest with the origin of every unit.
//
// The package is pure. It reads no clock, opens no network connection and
// calls no model. It reads files only through a Loader; RootLoader is the
// Loader over an os.Root. A remote include is not fetched here: a source
// that is a URL is refused with a code unless the Loader accepts it.
//
// # The order
//
// For each manifest, in the order the specification gives (SPEC §3.11,
// "Resolution order"):
//
//  1. The includes, in the order written. An included manifest that has a
//     composition block of its own is resolved first. Where two includes
//     supply the same id, the later one wins.
//  2. The overrides, in the order written. A field written on an override
//     replaces that field of the unit with the same id.
//  3. The excludes. The named units are removed.
//  4. The manifest's own units. A unit with the id of an included unit
//     replaces it as a whole.
//
// An override and an exclude name a unit by its id in the composed result,
// so with the prefix of its include.
//
// # What the specification leaves open
//
// The specification settles the order and little else. Each choice below is
// a finding in docs/spec-findings.md (section 16) with a proposed fixture.
//
// A root default applies to the units of the file it is written in. Every
// unit of an included manifest carries, in the composed manifest, the values
// its own root gave it. The composing manifest's defaults for content
// (language, license, indexing, delegation, compliance, freshness_policy,
// visibility, authority, discovery, temporal) are written onto its own units
// and are not in the root of the composed manifest, so an included unit can
// never take one of them. The blocks that describe the source that serves
// the manifest (trust, auth, payment, rate_limits) stay in the root.
//
// A requirement an included manifest states at its root, and that no unit
// can hold, is not carried silently: a lost attestation requirement is an
// error, and the other such blocks are named in a warning.
//
// A prefix is put on every unit id of the included manifest and on every
// reference to a unit id in it, so a reference never binds to a unit of
// another manifest. A unit path is rewritten to be relative to the composing
// manifest; Provenance keeps the path as written and the manifest it is
// relative to.
//
// The computed hints at the root of the composing manifest (unit_count,
// total_token_estimate, has_summaries, has_chunks) are carried only when
// they hold for the composed units. A value that does not hold is left out
// and named in a warning.
//
// An include whose declared pin does not match fails the composition, and
// its bytes are not parsed. A cycle, a chain of includes deeper than the
// limit and input over a limit fail it too. Result.Manifest is nil exactly
// when a diagnostic is an error.
//
// Options.KeepFailedIncludesAsPointers lets a caller go on past a failed
// include. The bytes are still not parsed: the include entry is carried as
// a pointer and none of its units is in the composed manifest. The
// composition goes on only when a unit that was left out could not have
// replaced a unit that is in the result.
//
// # Trust
//
// Composition never raises trust. The package verifies no signature and
// decides no tier. It states, for every unit, which manifest declared it and
// whether the includes it came through were pinned, so that a later trust
// decision can be made for each source. The signature of a composing
// manifest covers the bytes of that file, and so its source lines, not the
// bytes the sources resolve to (SPEC §3.11, C17).
package compose
