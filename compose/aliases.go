package compose

import (
	"strings"

	"github.com/descoped/dkcp/diag"
)

// checkAliases warns for each alias of the composed manifest that another
// manifest of the composition uses too, as an alias or as an id.
//
// An alias is unique in a manifest "after composition resolution" (SPEC
// §4.2a), and it takes no prefix: a colon is not allowed in an alias. So
// two files that are right on their own can collide, and so can one file
// included under two prefixes. The alias is kept on both units. A lookup
// follows the rule of §4.2a on the composed manifest: a unit with that id,
// else the unit that declares the alias first in the order of the units.
// That order puts the units of an earlier include before those of a later
// one, and the composing manifest's own units last, so for an alias the
// earlier manifest wins where for an id the later one does.
//
// A collision between two units of one file is not reported here. It is in
// the file as written, and the validator reports it.
func (c *composer) checkAliases(r *resolved) {
	if c.res.Sources[0].Manifest.Composition.IsAbsent() {
		return
	}
	byID := make(map[string]int, len(r.units))
	for i := range r.units {
		if id := r.units[i].ID.Value(); id != "" {
			byID[id] = i
		}
	}
	// together reports whether two units come from one file under one
	// prefix.
	together := func(a, b int) bool {
		return r.prov[a].Source == r.prov[b].Source && r.prefixOf(a) == r.prefixOf(b)
	}
	first := map[string]int{}
	for i := range r.units {
		u, p := &r.units[i], &r.prov[i]
		for _, alias := range u.Aliases.Value() {
			at := where{source: p.Source, path: "units", unit: u.ID.Value(), line: u.Line, column: u.Column}
			if owner, taken := byID[alias]; taken {
				if !together(i, owner) {
					c.warnf(diag.CompositionAliasCollision, at,
						"the alias %q of unit %q is the id of a unit from %q; a lookup finds the unit with that id",
						alias, u.ID.Value(), c.res.Sources[r.prov[owner].Source].ID.Name)
				}
				continue
			}
			owner, taken := first[alias]
			if !taken {
				first[alias] = i
				continue
			}
			if !together(i, owner) {
				c.warnf(diag.CompositionAliasCollision, at,
					"the alias %q of unit %q is already an alias of unit %q from %q; a lookup finds that unit, which comes first",
					alias, u.ID.Value(), r.units[owner].ID.Value(), c.res.Sources[r.prov[owner].Source].ID.Name)
			}
		}
	}
}

// prefixOf returns what stands in front of the declared id of unit i.
func (r *resolved) prefixOf(i int) string {
	return strings.TrimSuffix(r.units[i].ID.Value(), r.prov[i].DeclaredID)
}
