package catalog

import (
	"mime"
	"path"
	"strings"
	"time"

	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/compose"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/temporal"
	"github.com/descoped/dkcp/trust"
)

// describe fills what the server reads once: the manifest and its units. Of
// a manifest with the tier failed it takes the verdict and the ids, which Read
// refuses, and nothing else. federated says that the declared manifests are
// read, which federate does afterwards.
func (c *Catalog) describe(allowlist trust.Allowlist, federated bool) {
	written := c.model.Units.Value()
	c.index = make(map[string]int, len(written))
	for i := range written {
		// The first unit with an id is the unit (SPEC.md §7).
		id := written[i].ID.Or("")
		if _, taken := c.index[id]; !taken && id != "" {
			c.index[id] = i
		}
	}
	c.desc.Trust = tierOf(c.decision)
	if !allowlist.Valid() {
		c.desc.Trust.Reasons = append(c.desc.Trust.Reasons, string(allowlist.InvalidCode()))
	}
	if !c.decision.ServingAllowed() {
		if len(c.decision.Reasons) > 0 {
			c.warn(string(c.decision.Reasons[0]), "%s", c.decision.Detail)
		}
		return
	}

	m := c.model
	describeRoot(&c.desc, m)
	for _, r := range m.Relationships.Value() {
		c.desc.Relationships = append(c.desc.Relationships, mcpserver.Relationship{
			From: r.From.Or(""), To: r.To.Or(""), Type: r.Type.Or(""),
		})
	}
	for _, f := range m.Manifests.Value() {
		entry := mcpserver.FederationEntry{
			ID: f.ID.Or(""), URL: f.URL.Or(""), Label: f.Label.Or(""), Relationship: f.Relationship.Or(""),
			MayGovern:       f.MayGovern(),
			HasLocalMirror:  !f.LocalMirror.IsAbsent(),
			UpdateFrequency: f.UpdateFrequency.Or(""), VersionPin: f.VersionPin.Or(""), VersionPolicy: f.VersionPolicy.Or(""),
		}
		if !f.Temporal.IsAbsent() {
			t := f.Temporal.Value()
			entry.Temporal = window(t.ValidFrom, t.ValidUntil, t.SupersededBy)
			next, written := t.SupersededBy.Get()
			entry.Temporal.Invalid = entry.Temporal.Invalid || f.Temporal.IsInvalid() ||
				t.SupersededBy.IsInvalid() || written && strings.TrimSpace(next) == ""
		}
		c.desc.Federation = append(c.desc.Federation, entry)
	}

	// A client is told of this one as well. The other warnings are for the
	// operator only: one can be about a unit that the server hides.
	if !m.Manifests.IsAbsent() && !federated {
		const message = "the manifest declares federated manifests, which this server does not load; only the units of this manifest are served"
		c.warn(CodeFederationNotResolved, message)
		c.desc.Warnings = append(c.desc.Warnings, mcpserver.CatalogWarning{Code: CodeFederationNotResolved, Message: message, Field: "manifests"})
	}

	c.position = map[mcpserver.UnitRef]int{}
	c.units = c.addUnits("", m, func(unit *mcpserver.Unit, u *manifest.Unit) {
		unit.Included = c.includedUnit(unit.ID, u)
	})
}

// tierOf is a trust decision as the server reports it.
func tierOf(d trust.Decision) mcpserver.Trust {
	t := mcpserver.Trust{Tier: string(d.Tier)}
	for _, r := range d.Reasons {
		t.Reasons = append(t.Reasons, string(r))
	}
	return t
}

// describeRoot fills desc with the root fields that the server shows or decides
// on, for the manifest itself and for a source.
func describeRoot(desc *mcpserver.Manifest, m *manifest.Manifest) {
	desc.Project = m.Project.Or("")
	desc.Version = m.Version.Or("")
	desc.KCPVersion = m.KCPVersion.Or("")
	if tr := m.Trust.Value(); !tr.AgentRequirements.IsAbsent() {
		req := tr.AgentRequirements.Value()
		desc.Attestation = &mcpserver.Attestation{
			// A flag that limits and cannot be read limits.
			Required:         req.RequireAttestation.Or(false) || req.RequireAttestation.IsInvalid(),
			TrustedProviders: req.TrustedProviders.Value(),
			AttestationURL:   req.AttestationURL.Or(""),
			AttestationJWKS:  req.AttestationJWKS.Or(""),
		}
	}
}

// addUnits puts the units of a manifest in the list of the query engine and
// returns them as the server's gate reads them. complete fills what depends on
// where the manifest comes from.
func (c *Catalog) addUnits(manifestID string, m *manifest.Manifest, complete func(*mcpserver.Unit, *manifest.Unit)) []mcpserver.Unit {
	units := m.EffectiveUnits()
	ids := make(map[string]bool, len(units))
	for i := range units {
		ids[units[i].ID.Or("")] = true
	}
	out := make([]mcpserver.Unit, 0, len(units))
	for i := range units {
		// The copy gets the aliases a client can use; the model stays as it
		// was judged.
		u := units[i]
		id := u.ID.Or("")
		if id == "" {
			continue
		}
		// An id always wins over an alias (SPEC.md §4.2a), so an alias that is
		// the id of a unit names that unit and never this one. That unit can
		// be hidden, and its id must not come back as this unit's alias.
		var aliases []string
		for _, a := range u.Aliases.Value() {
			if a != "" && !ids[a] {
				aliases = append(aliases, a)
			}
		}
		if !u.Aliases.IsAbsent() {
			u.Aliases = manifest.Some(aliases)
		}
		c.position[mcpserver.UnitRef{Manifest: manifestID, Unit: id}] = len(c.engine)
		c.engine = append(c.engine, u)
		unit := unitOf(m, &u)
		complete(&unit, &u)
		out = append(out, unit)
		if n := u.Hints.Value().TokenEstimate.Or(0); n > 0 {
			c.tokens += int(n)
		}
	}
	return out
}

// includedUnit is the origin of a unit that another manifest declares, with
// what package trust says about it, or nil for a unit of the manifest itself.
func (c *Catalog) includedUnit(id string, u *manifest.Unit) *mcpserver.Included {
	from, ok := c.provenance(id)
	if !ok {
		return nil
	}
	verified := from.Integrity == compose.Verified
	refusal, _ := c.decision.IncludedRefusal(u, verified)
	return &mcpserver.Included{
		From:     c.composed.IncludedFrom(c.index[id]),
		Verified: verified,
		Tier:     string(c.decision.IncludedTier(verified)),
		Refusal:  refusal,
	}
}

// provenance is where the unit with the id comes from. ok is false for a unit
// that the manifest declares itself.
func (c *Catalog) provenance(id string) (from compose.Provenance, ok bool) {
	i, known := c.index[id]
	if c.composed == nil || !known || !c.composed.Units[i].Included {
		return compose.Provenance{}, false
	}
	return c.composed.Units[i], true
}

// unitOf returns the unit as the server's gate reads it, with the root
// defaults merged in.
func unitOf(m *manifest.Manifest, u *manifest.Unit) mcpserver.Unit {
	hints := u.Hints.Value()
	out := mcpserver.Unit{
		ID:          u.ID.Or(""),
		Aliases:     u.Aliases.Value(),
		Path:        u.Path.Or(""),
		Intent:      u.Intent.Or(""),
		Kind:        u.KindOrDefault(),
		Scope:       u.ScopeOrDefault(),
		Audience:    u.Audience.Value(),
		NotFor:      u.NotFor.Value(),
		Triggers:    u.EffectiveTriggers(),
		DependsOn:   u.DependsOn.Value(),
		Access:      u.EffectiveAccess(),
		Deprecated:  u.IsDeprecated(),
		Withdrawn:   m.EffectiveDiscovery(u).VerificationStatus.Value() == "deprecated",
		Load:        m.LoadLimits(u),
		SummaryUnit: hints.SummaryUnit.Or(""),
		MIMEType:    mimeType(u),
	}
	// The server compares this value with a ceiling. The label of the unit
	// (EffectiveSensitivity) would let one with an unreadable level pass a
	// ceiling of restricted.
	if level, known := m.SensitivityForCeiling(u); known {
		out.Sensitivity = level
	}
	if n, ok := hints.TokenEstimate.Get(); ok {
		estimate := int(n)
		out.TokenEstimate = &estimate
	}
	if t := m.EffectiveTemporal(u); !t.ValidFrom.IsAbsent() || !t.ValidUntil.IsAbsent() || !t.SupersededBy.IsAbsent() {
		out.Temporal = window(t.ValidFrom, t.ValidUntil, t.SupersededBy)
	}
	if !u.ContentHash.IsAbsent() {
		h := u.ContentHash.Value()
		out.Hash = &mcpserver.Hash{Algorithm: h.Algorithm.Or(""), Value: h.Value.Or("")}
	}
	return out
}

// window converts a validity window. A date covers its whole UTC day.
func window(from, until, supersededBy manifest.Opt[string]) *mcpserver.Temporal {
	w, err := temporal.ParseWindow(from, until)
	t := &mcpserver.Temporal{
		ValidFrom: written(from), ValidUntil: written(until), SupersededBy: supersededBy.Or(""),
		Invalid: err != nil,
	}
	bound := func(b temporal.Bound, at func(temporal.Bound) time.Time) time.Time {
		if !b.Valid() {
			return time.Time{}
		}
		return at(b)
	}
	t.NotBefore = bound(w.From, temporal.Bound.First)
	t.NotAfter = bound(w.Until, temporal.Bound.Last)
	return t
}

// written returns the text of a field, also of one that cannot be read.
func written(o manifest.Opt[string]) string {
	if o.IsInvalid() {
		return o.Raw()
	}
	return o.Or("")
}

// formatTypes gives the MIME type of each format of SPEC.md §4.4a.
var formatTypes = map[string]string{
	"markdown":    "text/markdown",
	"pdf":         "application/pdf",
	"openapi":     "application/vnd.oai.openapi",
	"json-schema": "application/schema+json",
	"jupyter":     "application/x-ipynb+json",
	"html":        "text/html",
	"asciidoc":    "text/asciidoc",
	"rst":         "text/x-rst",
	"vtt":         "text/vtt",
	"yaml":        "application/yaml",
	"json":        "application/json",
	"csv":         "text/csv",
	"text":        "text/plain",
}

// extensionTypes infers the type from the file extension. The table is fixed:
// mime.TypeByExtension reads the tables of the machine, and the answer of the
// server would depend on where it runs.
var extensionTypes = map[string]string{
	".md": "text/markdown", ".markdown": "text/markdown", ".pdf": "application/pdf",
	".ipynb": "application/x-ipynb+json", ".html": "text/html", ".htm": "text/html",
	".adoc": "text/asciidoc", ".asciidoc": "text/asciidoc", ".rst": "text/x-rst", ".vtt": "text/vtt",
	".yaml": "application/yaml", ".yml": "application/yaml", ".json": "application/json",
	".csv": "text/csv", ".txt": "text/plain", ".xml": "application/xml", ".svg": "image/svg+xml",
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
	".zip": "application/zip",
}

// mimeType resolves content_type, then format, then the file extension
// (SPEC.md §4.4b: content_type takes precedence). It is empty, which the
// server reads as text/plain, when none of them says.
func mimeType(u *manifest.Unit) string {
	if declared := u.ContentType.Or(""); declared != "" {
		if base, _, err := mime.ParseMediaType(declared); err == nil {
			return base
		}
	}
	if t := formatTypes[u.Format.Or("")]; t != "" {
		return t
	}
	return extensionTypes[strings.ToLower(path.Ext(u.Path.Or("")))]
}
