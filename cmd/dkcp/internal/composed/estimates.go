package composed

import (
	"os"
	"path"

	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/sync"
)

// WithEstimates returns the manifest to query: m, with a token estimate for
// the units of each manifest that omits the computed fields
// (sync.ComputedField). m is the manifest at name in root, or its composition
// r. Without such a manifest, m is returned as it is.
func WithEstimates(root *os.Root, name string, m *manifest.Manifest, r *Resolution) *manifest.Manifest {
	if r == nil {
		if !sync.OmitsComputed(m) {
			return m
		}
		units := m.Units.Value()
		return sync.WithEstimates(m, root, func(i int) string { return in(path.Dir(name), units[i].Path.Value()) })
	}
	omits := make([]bool, len(r.Sources))
	some := false
	for i := range r.Sources {
		omits[i] = sync.OmitsComputed(r.Sources[i].Manifest)
		some = some || omits[i]
	}
	if !some {
		return m
	}
	return sync.WithEstimates(m, root, func(i int) string {
		if i >= len(r.Units) || !omits[r.Units[i].Source] {
			return ""
		}
		at, ok := r.Location(i)
		if !ok {
			return ""
		}
		return at.Name
	})
}

func in(dir, file string) string {
	if file == "" {
		return ""
	}
	return path.Join(dir, file)
}
