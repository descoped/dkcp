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
// So every accessor of package manifest gives for a composed unit the answer
// it gives in the unit's own manifest, unless an override that is reported
// changed it. A value that cannot be read stays unreadable. One answer
// depends on who stated a value: a sensitivity ceiling reads the unit's own
// visibility and compliance before its sensitivity and the root defaults
// after it. The composed unit remembers which it is in memory only, and a
// composed manifest that is written to a file loses it
// (manifest.Manifest.WithRootDefaults).
//
// The exception is auth, payment and rate_limits: where the unit's own
// manifest has none, the composing manifest's apply.
//
// A requirement a manifest states at its root, and that no unit can hold,
// is not carried silently, whether the manifest declares the unit or passes
// it on from an include of its own (Provenance.Through). What it says about
// attestation for restricted units must be the same in the composing
// manifest, or it is an error; the other such blocks are named in a warning.
//
// An override that makes a unit more permissive is applied and reported. An
// override that writes a limit with a value that cannot be read is an
// error, and so is a list of units that cannot be read in full: a unit that
// is missing may have been the stricter replacement of another.
//
// A prefix is put on every unit id of the included manifest and on every
// reference to a unit id in it, also on a reference that names no unit. A
// prefix belongs to one manifest: a second manifest under the same prefix
// is an error, and so is a declared unit id with a colon, unless the unit
// replaces a unit that an include of the same manifest supplies. So a
// reference that names no unit under its prefix is never captured by a unit
// of another manifest. An include without a prefix has no such protection:
// its ids and references join those of the manifest that includes it.
//
// An alias takes no prefix, because it may hold no colon. Two manifests that
// use one alias are reported; a lookup finds a unit with that id, else the
// unit that comes first in the composed manifest.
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
// # Paths
//
// A unit path is rewritten to be relative to the composing manifest;
// Provenance keeps the path as written and the manifest it is relative to.
// When the include lies outside the directory of the composing manifest,
// the rewritten path begins with "../"; when it is remote, the path is an
// absolute URL. Neither is a path a manifest may be written with (SPEC
// §4.3), and that is intended: a consumer that knows nothing of composition
// and reads under the directory of the composing manifest is refused the
// file, and does not open another one in its place.
//
// Package validate accepts such a path when it is given the manifest alone,
// because the path rule is applied when a file is parsed. With a directory
// (validate.Options.Root) it reports path_escapes_root or path_has_scheme,
// an error, for each such unit; a composed manifest that is written to a
// file and parsed again is refused with the same codes. So validate the
// files of a composition each against its own directory, and open the
// content of a composed unit through Result.Location, which names the file
// from the root of the loader.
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
