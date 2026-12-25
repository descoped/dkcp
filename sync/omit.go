package sync

import (
	"os"
	"path/filepath"

	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
)

// ComputedField is the extension field at the root of a manifest that says
// whether the computed fields are written in it. With the value ComputedOmit
// they are not: the manifest then holds only what a person writes, a change
// of a document does not change it, and two branches that change documents
// have no conflict in it. Any other value counts as the field that is absent.
const ComputedField = "x-dkcp-computed"

// ComputedOmit is the value of ComputedField for a manifest that leaves out
// the computed fields. A computed field that is written all the same is kept
// true like in any other manifest. None is added.
const ComputedOmit = "omit"

// OmitsComputed reports whether a manifest leaves out the computed fields.
func OmitsComputed(m *manifest.Manifest) bool {
	if m == nil {
		return false
	}
	node := m.Extra[ComputedField]
	return node != nil && node.Kind == document.ScalarKind && node.Text == ComputedOmit
}

// WithEstimates returns a copy of m in which the units that declare neither a
// size nor a token estimate have the estimate a sync would write, from the
// size of the file. It is for a query with a token budget over a manifest
// that omits the computed fields.
//
// file returns the name of the content of unit i under root, with forward
// slashes, or "" for a unit to leave as it is. No content is read, only the
// size of the file. A directory, a file that is not there and one outside
// the root give no estimate.
func WithEstimates(m *manifest.Manifest, root *os.Root, file func(i int) string) *manifest.Manifest {
	declared := m.Units.Value()
	units := make([]manifest.Unit, len(declared))
	copy(units, declared)
	for i := range units {
		u := &units[i]
		hints := u.Hints.Value()
		if u.Hints.IsInvalid() || !hints.TokenEstimate.IsAbsent() || !hints.SizeBytes.IsAbsent() {
			continue
		}
		name := file(i)
		if name == "" {
			continue
		}
		info, err := root.Stat(filepath.FromSlash(name))
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		hints.TokenEstimate = manifest.Some(estimate(info.Size()))
		hints.TokenEstimateMethod = manifest.Some(MethodEstimated)
		u.Hints = u.Hints.With(hints)
	}
	out := *m
	out.Units = m.Units.With(units)
	return &out
}
