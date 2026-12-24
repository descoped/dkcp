package compose

import (
	"context"
	"path"
	"strings"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
)

// The default limits. The specification gives none for composition
// (finding K10 in docs/spec-findings.md).
const (
	// DefaultMaxDepth is the longest chain of includes: a manifest five
	// includes away from the one the composition starts at is read, and a
	// sixth level is refused. It is the depth the findings propose for
	// federation too.
	DefaultMaxDepth = 5
	// DefaultMaxIncludes is the most include entries, counted over every
	// manifest of the composition.
	DefaultMaxIncludes = 50
	// DefaultMaxUnits is the most units the resolution handles. A unit
	// counts each time it is merged into a manifest, so the composed
	// manifest never holds more.
	DefaultMaxUnits = manifest.MaxUnits
	// DefaultMaxReferences is the most relationships, references between
	// units and aliases the resolution handles. Each counts every time it is
	// merged into a manifest, as a unit does.
	DefaultMaxReferences = 1_000_000
	// DefaultMaxBytes is the most bytes read, over every manifest of the
	// composition.
	DefaultMaxBytes = 16 << 20
)

// Limits bound what a composition may cost. A zero field takes its default.
type Limits struct {
	// MaxDepth is the longest chain of includes below the starting manifest.
	MaxDepth int
	// MaxIncludes is the most include entries in all manifests together.
	MaxIncludes int
	// MaxUnits is the most units handled; see DefaultMaxUnits.
	MaxUnits int
	// MaxReferences is the most relationships, references between units
	// (depends_on entries and steps) and aliases handled; see
	// DefaultMaxReferences.
	MaxReferences int
	// MaxBytes is the most bytes read in all manifests together.
	MaxBytes int64
}

func (l Limits) withDefaults() Limits {
	if l.MaxDepth <= 0 {
		l.MaxDepth = DefaultMaxDepth
	}
	if l.MaxIncludes <= 0 {
		l.MaxIncludes = DefaultMaxIncludes
	}
	if l.MaxUnits <= 0 {
		l.MaxUnits = DefaultMaxUnits
	}
	if l.MaxReferences <= 0 {
		l.MaxReferences = DefaultMaxReferences
	}
	if l.MaxBytes <= 0 {
		l.MaxBytes = DefaultMaxBytes
	}
	return l
}

// SignerCheck reports whether data, the bytes of the included manifest id,
// carries a valid signature made by the key with the given id. It is the
// seam for the expected_signer pin of an include: this package verifies no
// signature itself. An error counts as no valid signature.
type SignerCheck func(ctx context.Context, id Identity, data []byte, keyID string) (bool, error)

// Options configure Compose. The zero value applies the default limits and
// checks no signer.
type Options struct {
	// Limits bound the composition.
	Limits Limits
	// Document are the limits for parsing each manifest.
	Document document.Limits
	// Signer checks an expected_signer pin. When it is nil, an include that
	// declares one stays unverified and a warning says so.
	Signer SignerCheck
	// KeepFailedIncludesAsPointers lets a composition go on past an include
	// whose pin does not hold. The default is false: the composition fails.
	//
	// The specification keeps the units of a failed include as pointers
	// that are never loaded (SPEC §3.11). The ids of those units are known
	// only by parsing the bytes that failed the pin, and a plain manifest
	// cannot mark a unit as a pointer, so this package does not go that
	// far. With the option set, the pointer is the include entry: it is
	// listed in Result.Includes with Integrity Failed and Pointer set, a
	// warning records the pin, the declared value and the value found, the
	// bytes are not parsed, and no unit of them is in the composed
	// manifest.
	//
	// An include is kept this way only when leaving its units out cannot
	// bring back a unit that they would have replaced: it must have an
	// "as" prefix, which belongs to it alone, and its bytes must not be part
	// of the composition through another entry. In every other case the
	// composition fails as it does without the option.
	KeepFailedIncludesAsPointers bool
}

// Integrity is the state of an include (SPEC §3.11). The zero value is
// Unverified.
type Integrity uint8

const (
	// Unverified: the include declares no pin, or declares one that could
	// not be checked.
	Unverified Integrity = iota
	// Verified: every pin the include declares matches the bytes read.
	Verified
	// Failed: a declared pin does not match, or cannot be read. The bytes
	// are not parsed. The composition fails, unless
	// Options.KeepFailedIncludesAsPointers keeps the entry as a pointer.
	Failed
)

// String returns "unverified", "verified" or "failed", the words of the
// specification.
func (i Integrity) String() string {
	switch i {
	case Verified:
		return "verified"
	case Failed:
		return "failed"
	}
	return "unverified"
}

// MarshalText writes the state as its name.
func (i Integrity) MarshalText() ([]byte, error) { return []byte(i.String()), nil }

// weakest combines the states of two includes a unit passed through: it is
// verified only when both are.
func weakest(a, b Integrity) Integrity {
	switch {
	case a == Failed || b == Failed:
		return Failed
	case a == Verified && b == Verified:
		return Verified
	}
	return Unverified
}

// Source is one manifest the composition read.
type Source struct {
	// ID names the manifest.
	ID Identity
	// Entry is true for the manifest the composition starts at. It is
	// always the first source.
	Entry bool
	// Size is the number of bytes read.
	Size int
	// Digest is the SHA-256 of those bytes, whether or not a pin asked
	// for it.
	Digest integrity.Digest
	// Integrity is the weakest state among the include entries that name
	// this manifest. It says nothing for the entry manifest, which no
	// include names.
	Integrity Integrity
	// Manifest is the manifest as written. It is nil when the bytes were
	// not parsed: a pin had failed before they were needed, or they are
	// not a manifest.
	Manifest *manifest.Manifest
	// Diagnostics are the diagnostics of reading this file. Their
	// positions are positions in this file.
	Diagnostics []diag.Diagnostic

	data   []byte
	parsed bool
}

// Include is one include entry as it was resolved.
type Include struct {
	// From is the index in Result.Sources of the manifest that declares
	// the entry, and Index its position in composition.includes.
	From, Index int
	// Ref is the source as written.
	Ref string
	// Source is the index in Result.Sources of the manifest the entry
	// names, or -1 when it could not be read.
	Source int
	// As is the prefix, or empty.
	As string
	// Integrity is the state of the entry.
	Integrity Integrity
	// Field, Expected and Observed are set when a pin of this entry
	// failed: the pin, the declared value and the value found (SPEC §3.11).
	// They are empty when Integrity is Failed because the same bytes failed
	// the pin of another entry.
	Field, Expected, Observed string
	// Pointer is true when Integrity is Failed and the composition went on
	// (Options.KeepFailedIncludesAsPointers): the entry is all that is
	// carried of the include, and no unit of it is in the composed
	// manifest.
	Pointer bool
}

// Provenance says where one unit of the composed manifest came from.
type Provenance struct {
	// Source is the index in Result.Sources of the manifest that declares
	// the unit.
	Source int
	// Included is false for a unit the entry manifest declares itself.
	Included bool
	// Through lists the included manifests the unit passed through on its
	// way to the entry manifest, as indices in Result.Sources in ascending
	// order: neither the declaring manifest nor the entry manifest is in it.
	// A unit that arrived by two paths has the manifests of both. The slice
	// is shared between units and must not be changed.
	Through []int
	// DeclaredID is the id as that manifest wrote it, before any prefix.
	DeclaredID string
	// PathBase and DeclaredPath locate the content of the unit: the path as
	// written, relative to the directory of Result.Sources[PathBase]. That
	// is the declaring manifest, or the manifest whose override replaced
	// the path.
	PathBase     int
	DeclaredPath string
	// Integrity is the weakest state of the include entries the unit
	// passed through. It says nothing for a unit that is not Included.
	Integrity Integrity
	// Overridden lists the fields that overrides replaced on the unit, by
	// their names in the specification, in the order they were applied.
	Overridden []string
}

// Result is the outcome of a composition.
type Result struct {
	// Manifest is the composed manifest. It is nil exactly when
	// Diagnostics holds an error.
	//
	// It has no composition block. Its units are the included units that
	// remain, in the order of their includes, followed by the entry
	// manifest's own units. When the entry manifest has includes, the
	// content defaults of its root are written onto its own units and are
	// absent from the root, so that no default of the composing manifest
	// applies to an included unit.
	Manifest *manifest.Manifest
	// Units has one entry for each unit of Manifest.Units, in the same
	// order.
	Units []Provenance
	// Sources lists every manifest that was read, the entry manifest
	// first, then in the order they were first reached.
	Sources []Source
	// Includes lists every include entry that was resolved, in the order
	// of the resolution.
	Includes []Include
	// Cycle names the members of an include cycle, when one was found: the
	// manifests in the order they include each other, starting with the
	// name that sorts first.
	Cycle []string
	// Diagnostics are the findings of the composition, in the order of the
	// resolution. Source names the file a finding is about.
	Diagnostics []diag.Diagnostic
}

// Location returns where the content of unit i of the composed manifest
// lies, in the names of the loader: the path the unit declares, resolved
// against the manifest that declares it. It is the way to open the content
// of an included unit; the path in the composed manifest is relative to the
// composing manifest and is not a file under its directory when the include
// lies outside it. The second result is false when i is out of range or the
// unit has no path.
func (r *Result) Location(i int) (Identity, bool) {
	if i < 0 || i >= len(r.Units) {
		return Identity{}, false
	}
	p := r.Units[i]
	if p.DeclaredPath == "" || p.PathBase < 0 || p.PathBase >= len(r.Sources) {
		return Identity{}, false
	}
	base := r.Sources[p.PathBase].ID
	if base.Remote {
		name, ok := remoteLocation(base.Name, p.DeclaredPath)
		return Identity{Name: name, Remote: ok}, ok
	}
	name := path.Join(path.Dir(base.Name), p.DeclaredPath)
	if strings.HasSuffix(p.DeclaredPath, "/") && name != "." {
		name += "/"
	}
	return Identity{Name: name}, true
}

// Compose reads the manifest that ref names through the loader and resolves
// its composition. It never panics on any input and always returns a
// Result.
func Compose(ctx context.Context, loader Loader, ref string, opts Options) *Result {
	c := newComposer(ctx, loader, opts)
	id, err := loader.Resolve(Identity{}, ref)
	if err != nil {
		c.loadFailure(Identity{Name: ref}, diag.Diagnostic{}, err)
		return c.finish(nil)
	}
	data, err := loader.Read(ctx, id)
	if err != nil {
		c.loadFailure(id, diag.Diagnostic{}, err)
		return c.finish(nil)
	}
	return c.run(id, data)
}

// ComposeBytes resolves the composition of a manifest the caller already
// holds. ref names it for the loader, so that its relative sources can be
// resolved, and data are its bytes: the loader does not read them again. A
// caller that has verified a signature over the bytes composes exactly
// those bytes this way.
func ComposeBytes(ctx context.Context, loader Loader, ref string, data []byte, opts Options) *Result {
	c := newComposer(ctx, loader, opts)
	id, err := loader.Resolve(Identity{}, ref)
	if err != nil {
		c.loadFailure(Identity{Name: ref}, diag.Diagnostic{}, err)
		return c.finish(nil)
	}
	return c.run(id, data)
}
