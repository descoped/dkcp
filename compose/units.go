package compose

import (
	"maps"
	"net/url"
	"path"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
)

// applyDefaults returns the unit with the root defaults of its own manifest
// written onto it, so that it means in a composed manifest what it means in
// the file that declares it. Each value is the one the Effective method of
// the manifest gives, so the merge rule of every field is the manifest
// package's and is not repeated here.
//
// The defaults for content are always written. With source set, the blocks
// that describe the serving source (auth, payment, rate_limits) are written
// too: an included unit keeps what its own manifest said about them, where
// the composing manifest keeps its own at the root.
func applyDefaults(m *manifest.Manifest, u manifest.Unit, source bool) manifest.Unit {
	// Every default is read from the unit as written.
	w := u
	u.Language = m.EffectiveLanguage(&w)
	u.License = m.EffectiveLicense(&w)
	u.Indexing = m.EffectiveIndexing(&w)
	u.FreshnessPolicy = m.EffectiveFreshnessPolicy(&w)
	u.Visibility = m.EffectiveVisibility(&w)
	u.Authority = m.EffectiveAuthority(&w)
	// The four blocks below merge field by field. Discovery describes: where
	// neither side can be read there is nothing to write, and the unit keeps
	// what it has.
	if w.Discovery.IsSet() || m.Discovery.IsSet() {
		u.Discovery = w.Discovery.With(m.EffectiveDiscovery(&w))
	}
	// Temporal, delegation and compliance limit: a block that is written and
	// cannot be read has a restrictive reading, which is written too.
	if !w.Temporal.IsAbsent() || !m.Temporal.IsAbsent() {
		u.Temporal = w.Temporal.With(m.EffectiveTemporal(&w))
	}
	if !w.Delegation.IsAbsent() || !m.Delegation.IsAbsent() {
		u.Delegation = w.Delegation.With(m.EffectiveDelegation(&w))
	}
	if !w.Compliance.IsAbsent() || !m.Compliance.IsAbsent() {
		u.Compliance = w.Compliance.With(m.EffectiveCompliance(&w))
	}
	if source {
		u.Auth = m.EffectiveAuth(&w)
		u.Payment = m.EffectivePayment(&w)
		u.RateLimits = m.EffectiveRateLimits(&w)
	}
	return u
}

// clearContentDefaults removes from the root of a composed manifest the
// defaults that applyDefaults has written onto the manifest's own units.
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
		at, err := url.Parse(base.Name)
		if err != nil {
			return u
		}
		ref, err := url.Parse(p.DeclaredPath)
		if err != nil {
			return u
		}
		u.Path = u.Path.With(at.ResolveReference(ref).String())
		return u
	}
	joined := path.Join(relDir(path.Dir(c.res.Sources[parent].ID.Name), path.Dir(base.Name)), p.DeclaredPath)
	if strings.HasSuffix(p.DeclaredPath, "/") && !strings.HasSuffix(joined, "/") {
		joined += "/"
	}
	u.Path = u.Path.With(joined)
	return u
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

// limitingOnOverride names the unit fields whose value, written on an
// override with the wrong type, still replaces the field of the unit. They
// are the fields the manifest package reads as their most restrictive value
// when they cannot be read (manifest.LimitingFields), and load_eligible,
// where anything but true is no grant. For any other field a value of the
// wrong type counts as not written, and the unit keeps its own.
var limitingOnOverride = map[string]bool{
	"access": true, "sensitivity": true, "compliance": true, "authority": true,
	"indexing": true, "delegation": true, "load_eligible": true,
	"temporal": true, "validated": true, "freshness_policy": true, "visibility": true,
}

// applyOverride returns the unit with every field that the override writes
// replaced, and the names of those fields. A field is replaced as a whole:
// a block on the override takes the place of the block on the unit, and is
// not merged with it (SPEC §3.11: "Any unit field declared here replaces
// the corresponding field"). The id is the target and never changes.
func applyOverride(u manifest.Unit, o *manifest.Unit) (manifest.Unit, []string) {
	uv := reflect.ValueOf(&u).Elem()
	ov := reflect.ValueOf(o).Elem()
	var fields []string
	for _, f := range unitFields() {
		if f.name == "id" {
			continue
		}
		written, ok := ov.Field(f.index).Interface().(optState)
		if !ok || written.IsAbsent() {
			continue
		}
		if written.IsInvalid() && !limitingOnOverride[f.name] {
			continue
		}
		uv.Field(f.index).Set(ov.Field(f.index))
		fields = append(fields, f.name)
	}
	if len(o.Extra) > 0 {
		// Fields the model does not know are replaced one by one. The map
		// is shared with the manifest as written, so it is copied.
		extra := make(map[string]*document.Node, len(u.Extra)+len(o.Extra))
		maps.Copy(extra, u.Extra)
		for _, key := range slices.Sorted(maps.Keys(o.Extra)) {
			extra[key] = o.Extra[key]
			fields = append(fields, key)
		}
		u.Extra = extra
	}
	return u, fields
}
