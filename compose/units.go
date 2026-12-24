package compose

import (
	"maps"
	"net/url"
	"path"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
)

// clearContentDefaults removes from the root of a composed manifest the
// defaults that manifest.WithRootDefaults has written onto the manifest's own
// units.
// Left in place they would apply to the included units as well.
func clearContentDefaults(m *manifest.Manifest) {
	m.Language = manifest.Opt[string]{}
	m.License = manifest.Opt[manifest.License]{}
	m.Indexing = manifest.Opt[manifest.Indexing]{}
	m.FreshnessPolicy = manifest.Opt[manifest.FreshnessPolicy]{}
	m.Visibility = manifest.Opt[manifest.Visibility]{}
	m.Authority = manifest.Opt[manifest.Authority]{}
	m.Discovery = manifest.Opt[manifest.Discovery]{}
	m.Temporal = manifest.Opt[manifest.Temporal]{}
	m.Delegation = manifest.Opt[manifest.Delegation]{}
	m.Compliance = manifest.Opt[manifest.Compliance]{}
}

// separator joins the prefix of an include and an id (SPEC §3.11).
const separator = ":"

// maxPrefixLength is the longest "as" prefix. The prefix is written onto
// every id and every reference of the include, so without a limit a small
// file could be multiplied into any amount of memory.
const maxPrefixLength = 64

// validPrefix reports whether s can be the "as" prefix of an include:
// lowercase letters, digits, dots and hyphens, the characters of a unit id
// (SPEC §4.2). A prefix without a colon keeps the mapping from a prefix and
// an id to "prefix:id" free of collisions between two prefixes.
func validPrefix(s string) bool {
	if s == "" || len(s) > maxPrefixLength {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z') && !(c >= '0' && c <= '9') && c != '.' && c != '-' {
			return false
		}
	}
	return true
}

// qualify puts the prefix on an id. An id that is not set, or is empty,
// names nothing and is left alone.
func qualify(o manifest.Opt[string], prefix string) manifest.Opt[string] {
	if id, ok := o.Get(); ok && id != "" {
		return o.With(prefix + separator + id)
	}
	return o
}

// prefixUnit returns the unit with the prefix on its id and on every
// reference to a unit id it holds: depends_on, supersedes,
// temporal.superseded_by, discovery.contradicted_by, the summary and chunk
// references of hints, and the uses of each step. Every reference gets the
// prefix, also one that names no unit of the included manifest. Because the
// prefix belongs to that manifest alone (claimPrefix, mergeLocal), such a
// reference does not come to name a unit of another manifest. Aliases are
// not ids and are not changed.
func prefixUnit(u manifest.Unit, prefix string) manifest.Unit {
	u.ID = qualify(u.ID, prefix)
	u.Supersedes = qualify(u.Supersedes, prefix)
	if deps, ok := u.DependsOn.Get(); ok && len(deps) > 0 {
		out := make([]string, len(deps))
		for i, dep := range deps {
			out[i] = dep
			if dep != "" {
				out[i] = prefix + separator + dep
			}
		}
		u.DependsOn = u.DependsOn.With(out)
	}
	if t, ok := u.Temporal.Get(); ok && t.SupersededBy.IsSet() {
		t.SupersededBy = qualify(t.SupersededBy, prefix)
		u.Temporal = u.Temporal.With(t)
	}
	if d, ok := u.Discovery.Get(); ok && d.ContradictedBy.IsSet() {
		d.ContradictedBy = qualify(d.ContradictedBy, prefix)
		u.Discovery = u.Discovery.With(d)
	}
	if h, ok := u.Hints.Get(); ok && (h.SummaryUnit.IsSet() || h.SummaryOf.IsSet() || h.ChunkOf.IsSet()) {
		h.SummaryUnit = qualify(h.SummaryUnit, prefix)
		h.SummaryOf = qualify(h.SummaryOf, prefix)
		h.ChunkOf = qualify(h.ChunkOf, prefix)
		u.Hints = u.Hints.With(h)
	}
	if steps, ok := u.Steps.Get(); ok {
		var out []manifest.Step
		for i := range steps {
			if !steps[i].Uses.IsSet() || steps[i].Uses.Value() == "" {
				continue
			}
			if out == nil {
				// The list is shared with the manifest as written.
				out = slices.Clone(steps)
			}
			out[i].Uses = qualify(out[i].Uses, prefix)
		}
		if out != nil {
			u.Steps = u.Steps.With(out)
		}
	}
	return u
}

// prefixRelationship returns the relationship with the prefix on both ends.
func prefixRelationship(r manifest.Relationship, prefix string) manifest.Relationship {
	r.From = qualify(r.From, prefix)
	r.To = qualify(r.To, prefix)
	return r
}

// references counts the names a unit holds in lists, which have no fixed
// size: the references that prefixing copies and the aliases that
// checkAliases reads.
func references(u *manifest.Unit) int {
	return len(u.DependsOn.Value()) + len(u.Steps.Value()) + len(u.Aliases.Value())
}

// eachReference calls fn with every unit id the unit refers to.
func eachReference(u *manifest.Unit, fn func(id string)) {
	call := func(id string) {
		if id != "" {
			fn(id)
		}
	}
	for _, dep := range u.DependsOn.Value() {
		call(dep)
	}
	call(u.Supersedes.Value())
	call(u.Temporal.Value().SupersededBy.Value())
	call(u.Discovery.Value().ContradictedBy.Value())
	hints := u.Hints.Value()
	call(hints.SummaryUnit.Value())
	call(hints.SummaryOf.Value())
	call(hints.ChunkOf.Value())
	for _, step := range u.Steps.Value() {
		call(step.Uses.Value())
	}
}

// rebase returns the unit with its path rewritten to be relative to source
// parent. A path is relative to the file it is written in, and a consumer
// of the composed manifest resolves every path against the composing
// manifest. The path is computed from the path as written and the manifest
// it is relative to, which the provenance holds, so it does not depend on
// the chain of includes the unit came through.
//
// The result leaves the directory of the composing manifest when the
// declaring manifest lies outside it, and is an absolute URL when the
// declaring manifest is remote. Neither can be opened as a file under the
// composing manifest's directory, which is the point: such a unit is found
// through Result.Location.
func (c *composer) rebase(parent int, u manifest.Unit, p Provenance) manifest.Unit {
	if p.DeclaredPath == "" || !u.Path.IsSet() {
		return u
	}
	base := c.res.Sources[p.PathBase].ID
	if base.Remote {
		// The name was parsed when the include was resolved.
		if name, ok := remoteLocation(base.Name, p.DeclaredPath); ok {
			u.Path = u.Path.With(name)
		}
		return u
	}
	joined := path.Join(relDir(path.Dir(c.res.Sources[parent].ID.Name), path.Dir(base.Name)), p.DeclaredPath)
	if strings.HasSuffix(p.DeclaredPath, "/") && !strings.HasSuffix(joined, "/") {
		joined += "/"
	}
	if code, _ := manifest.CheckPath(joined); code == diag.PathHasScheme {
		// Joining drops the "./" that makes "./a:b.md" a file name.
		joined = "./" + joined
	}
	u.Path = u.Path.With(joined)
	return u
}

// remoteLocation resolves the path of a unit against the URL of the remote
// manifest that declares it. The path is a URL reference; text that is not
// one, such as "100%.md", is taken as the name of a file and is encoded. ok
// is false when base is not a URL.
func remoteLocation(base, declared string) (name string, ok bool) {
	at, err := url.Parse(base)
	if err != nil {
		return "", false
	}
	ref, err := url.Parse(declared)
	if err != nil {
		ref = &url.URL{Path: declared}
	}
	return at.ResolveReference(ref).String(), true
}

// relDir returns the path from directory from to directory to. Both are
// clean relative paths with "/" as the separator; "." is the root.
func relDir(from, to string) string {
	split := func(dir string) []string {
		if dir == "." || dir == "" {
			return nil
		}
		return strings.Split(dir, "/")
	}
	f, t := split(from), split(to)
	common := 0
	for common < len(f) && common < len(t) && f[common] == t[common] {
		common++
	}
	parts := make([]string, 0, len(f)-common+len(t)-common)
	for range f[common:] {
		parts = append(parts, "..")
	}
	parts = append(parts, t[common:]...)
	if len(parts) == 0 {
		return "."
	}
	return strings.Join(parts, "/")
}

// unitField is one field of manifest.Unit that an override can replace.
type unitField struct {
	index int
	name  string
}

// unitFields lists the fields of manifest.Unit by their names in the
// specification. It is read from the model, so a field added there can be
// overridden without a change here.
var unitFields = sync.OnceValue(func() []unitField {
	t := reflect.TypeFor[manifest.Unit]()
	var out []unitField
	for i := 0; i < t.NumField(); i++ {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("kcp"), ",")
		if name != "" {
			out = append(out, unitField{index: i, name: name})
		}
	}
	return out
})

// optState is what every manifest.Opt answers, whatever its type.
type optState interface {
	IsAbsent() bool
	IsInvalid() bool
}

// applyOverride returns the unit with every field that the override writes
// replaced, and the names of those fields. A field is replaced as a whole:
// a block on the override takes the place of the block on the unit, and is
// not merged with it (SPEC §3.11: "Any unit field declared here replaces
// the corresponding field"). The id is the target and never changes.
//
// A field written with a value of the wrong type counts as not written, and
// the unit keeps its own. That is right for a field that describes; an
// override with an unreadable value in a field that limits does not come
// here (applyOverrides).
//
// ownExtra says that the map of unknown fields already belongs to this
// merge. Otherwise it is shared with the manifest as written and is copied:
// once for each unit, and not once for each override, whose number times
// the size of the map has no limit.
func applyOverride(u manifest.Unit, o *manifest.Unit, ownExtra bool) (manifest.Unit, []string) {
	uv := reflect.ValueOf(&u).Elem()
	ov := reflect.ValueOf(o).Elem()
	var fields []string
	for _, f := range unitFields() {
		if f.name == "id" {
			continue
		}
		written, ok := ov.Field(f.index).Interface().(optState)
		if !ok || written.IsAbsent() || written.IsInvalid() {
			continue
		}
		uv.Field(f.index).Set(ov.Field(f.index))
		fields = append(fields, f.name)
	}
	if len(o.Extra) > 0 {
		// Fields the model does not know are replaced one by one.
		extra := u.Extra
		if !ownExtra {
			extra = make(map[string]*document.Node, len(u.Extra)+len(o.Extra))
			maps.Copy(extra, u.Extra)
		}
		for _, key := range slices.Sorted(maps.Keys(o.Extra)) {
			extra[key] = o.Extra[key]
			fields = append(fields, key)
		}
		u.Extra = extra
	}
	return u, fields
}
