package mcpserver

import (
	"context"
	"fmt"
	"slices"
	"unicode/utf8"
)

// The server trusts no promise of the Catalog contract that it can check
// itself, because a promise that does not hold could show what a gate hides.
// This file holds the checks made once, on what the catalog returns when the
// server is built. A manifest that breaks one is not served; for the primary
// manifest the server does not start.
//
// Checked here:
//
//   - a unit id occurs once in a manifest. A unit is read by its manifest and
//     its id, so with two units of one id the gate could decide on one and
//     the catalog return the bytes of the other;
//   - a manifest id occurs once, for the same reason, and the primary
//     manifest is the first one and has the empty id;
//   - a federation source has exactly one entry in the primary manifest's
//     manifests block. The entry holds the source's validity window (C18):
//     without it a source that has expired would be served;
//   - the lists have a bounded length.
//
// Checked elsewhere: an unknown trust tier, access, kind or sensitivity
// value is read as the most restrictive one (gate.go); a validity bound that
// is declared and has no instant never holds (Temporal.activeIn); the size
// and the hash of the bytes Read returns (gate.read); everything Search
// returns (gate.search).
//
// Not checkable, because the server never sees the manifest file: that root
// defaults are merged into each unit, that an undeclared access or
// sensitivity is reported as "", and that an unreadable bound is marked
// Invalid when its text is left out.

// Limits on what a catalog may hold.
const (
	// maxManifests is the primary manifest and 50 sources, the number of
	// manifests of one federation in SPEC.md §14.3 (SPEC.md:4023).
	maxManifests = 51
	// maxUnits is the number of units of all manifests together. Each one is
	// a registered resource that stays in memory while the server runs.
	maxUnits = 20000
)

// source is one manifest with its units, as the server keeps them.
type source struct {
	manifest Manifest
	units    []Unit
	// refusal is why nothing of the manifest is served, or nil.
	refusal *Refusal
}

// readCatalog reads every manifest and every unit, once, and checks them.
// The first source is the primary manifest. The result shares no memory with
// what the catalog returned, so a catalog that changes its own lists later
// changes nothing the gate decides on.
//
// Each call of the catalog runs as a request does: under the call timeout,
// and a panic is an error.
func readCatalog(ctx context.Context, catalog Catalog, pol policy, c *calls) ([]*source, error) {
	conn := &connection{life: ctx, slots: make(chan struct{}, 1)}
	manifests, err := bounded(ctx, c, conn, "Catalog.Manifests", catalog.Manifests)
	if err != nil {
		return nil, &StartError{Code: CodeCatalogFailed, Message: "the manifests cannot be read: " + err.Error(), cause: err}
	}
	sources, err := checkManifests(manifests, pol)
	if err != nil {
		return nil, err
	}

	total := 0
	for _, s := range sources {
		// The units of a refused manifest are read too: the server has to
		// know their ids to keep them out of what it shows.
		units, err := bounded(ctx, c, conn, "Catalog.Units", func(ctx context.Context) ([]Unit, error) {
			return catalog.Units(ctx, s.manifest.ID)
		})
		if err != nil {
			return nil, &StartError{Code: CodeCatalogFailed, cause: err,
				Message: fmt.Sprintf("the units of manifest %q cannot be read: %v", s.manifest.ID, err)}
		}
		if total += len(units); total > maxUnits {
			return nil, &StartError{Code: CodeCatalogTooLarge, Message: fmt.Sprintf("the catalog has more than %d units", maxUnits)}
		}
		s.units = make([]Unit, len(units))
		for i := range units {
			s.units[i] = cloneUnit(&units[i])
		}
		if id, dup := duplicateUnit(s.units); dup && s.refusal == nil {
			r := &Refusal{Code: CodeDuplicateUnitID, Message: fmt.Sprintf("two units of the manifest have the id %q; none of its units is served", clean(id, 200))}
			if s == sources[0] {
				return nil, &StartError{Code: r.Code, Message: r.Message}
			}
			s.refusal = r
		}
	}
	for _, s := range sources {
		if s.refusal != nil {
			c.log.Warn("manifest refused", "manifest", logged(s.manifest.ID), "code", s.refusal.Code,
				"reasons", cleanList(s.manifest.Trust.Reasons, maxReasonRunes))
		}
	}
	return sources, nil
}

// checkManifests applies the rules on the list of manifests. The error is a
// *StartError.
func checkManifests(manifests []Manifest, pol policy) ([]*source, error) {
	switch {
	case len(manifests) == 0:
		return nil, &StartError{Code: CodeCatalogInvalid, Message: "the catalog has no manifest"}
	case len(manifests) > maxManifests:
		return nil, &StartError{Code: CodeCatalogTooLarge, Message: fmt.Sprintf("the catalog has more than %d manifests", maxManifests)}
	case manifests[0].ID != "":
		return nil, &StartError{Code: CodeCatalogInvalid, Message: "the first manifest of the catalog is not the primary manifest: it has an id"}
	}
	primary := &manifests[0]
	if r := pol.manifestRefusal(primary); r != nil {
		start := &StartError{Code: r.Code, Message: r.Message}
		if len(primary.Trust.Reasons) > 0 {
			start.Reasons = cleanList(primary.Trust.Reasons, maxReasonRunes)
		}
		return nil, start
	}
	declared := map[string]int{}
	for _, f := range primary.Federation {
		declared[f.ID]++
	}
	byID := map[string]*source{}
	var out []*source
	for i := range manifests {
		m := &manifests[i]
		if first := byID[m.ID]; first != nil {
			if first == out[0] {
				return nil, &StartError{Code: CodeDuplicateManifestID, Message: "two manifests of the catalog have the empty id of the primary manifest"}
			}
			// Which of the two a name means cannot be known, so neither is
			// served and nothing that either says is shown.
			first.manifest = Manifest{ID: m.ID, Trust: Trust{Tier: TierFailed, Reasons: []string{CodeDuplicateManifestID}}}
			first.refusal = &Refusal{Code: CodeDuplicateManifestID, Message: "two manifests have this id; neither is served"}
			continue
		}
		s := &source{manifest: cloneManifest(m), refusal: pol.manifestRefusal(m)}
		if i > 0 && s.refusal == nil {
			switch declared[m.ID] {
			case 1:
			case 0:
				s.refusal = &Refusal{Code: CodeManifestUndeclared,
					Message: "the primary manifest does not declare this manifest in its manifests block, so the validity window is unknown"}
			default:
				s.refusal = &Refusal{Code: CodeDuplicateManifestID,
					Message: "the primary manifest declares more than one manifest with this id, so the validity window is unknown"}
			}
		}
		byID[m.ID] = s
		out = append(out, s)
	}
	return out, nil
}

// duplicateUnit returns the first id that two units have. Units without an
// id are not served and do not count.
func duplicateUnit(units []Unit) (id string, dup bool) {
	seen := make(map[string]bool, len(units))
	for i := range units {
		if id := units[i].ID; id != "" {
			if seen[id] {
				return id, true
			}
			seen[id] = true
		}
	}
	return "", false
}

// usableID reports whether a client can ask for a unit with this id: it is
// not empty, it is UTF-8 and it is no longer than get_unit accepts.
func usableID(id string) bool {
	return id != "" && len(id) <= maxUnitIDBytes && utf8.ValidString(id)
}

func cloneManifest(m *Manifest) Manifest {
	c := *m
	c.Trust.Reasons = slices.Clone(m.Trust.Reasons)
	if m.Attestation != nil {
		a := *m.Attestation
		a.TrustedProviders = slices.Clone(a.TrustedProviders)
		c.Attestation = &a
	}
	if m.Floor != nil {
		f := *m.Floor
		f.TrustedProviders = slices.Clone(f.TrustedProviders)
		c.Floor = &f
	}
	c.Federation = slices.Clone(m.Federation)
	for i := range c.Federation {
		c.Federation[i].Temporal = clonePointer(c.Federation[i].Temporal)
	}
	c.Relationships = slices.Clone(m.Relationships)
	c.Warnings = slices.Clone(m.Warnings)
	return c
}

func cloneUnit(u *Unit) Unit {
	c := *u
	c.Aliases = slices.Clone(u.Aliases)
	c.Audience = slices.Clone(u.Audience)
	c.Triggers = slices.Clone(u.Triggers)
	c.DependsOn = slices.Clone(u.DependsOn)
	c.NotFor = slices.Clone(u.NotFor)
	c.TokenEstimate = clonePointer(u.TokenEstimate)
	c.Temporal = clonePointer(u.Temporal)
	c.Hash = clonePointer(u.Hash)
	return c
}

// clonePointer copies what p points to, one level deep.
func clonePointer[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
