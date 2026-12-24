package catalog

import (
	"mime"
	"path"
	"strings"
	"time"

	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/temporal"
	"github.com/descoped/dkcp/trust"
)

// describe fills what the server reads once: the manifest and its units. Of
// a manifest with the tier failed it takes the verdict and nothing else.
func (c *Catalog) describe(allowlist trust.Allowlist) {
	c.desc.Trust.Tier = string(c.decision.Tier)
	for _, r := range c.decision.Reasons {
		c.desc.Trust.Reasons = append(c.desc.Trust.Reasons, string(r))
	}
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
	c.desc.Project = m.Project.Or("")
	c.desc.Version = m.Version.Or("")
	c.desc.KCPVersion = m.KCPVersion.Or("")
	if tr := m.Trust.Value(); !tr.AgentRequirements.IsAbsent() {
		req := tr.AgentRequirements.Value()
		c.desc.Attestation = &mcpserver.Attestation{
			// A flag that limits and cannot be read limits.
			Required:         req.RequireAttestation.Or(false) || req.RequireAttestation.IsInvalid(),
			TrustedProviders: req.TrustedProviders.Value(),
			AttestationURL:   req.AttestationURL.Or(""),
		}
	}
	for _, r := range m.Relationships.Value() {
		c.desc.Relationships = append(c.desc.Relationships, mcpserver.Relationship{
			From: r.From.Or(""), To: r.To.Or(""), Type: r.Type.Or(""),
		})
	}
	for _, f := range m.Manifests.Value() {
		entry := mcpserver.FederationEntry{
			ID: f.ID.Or(""), URL: f.URL.Or(""), Label: f.Label.Or(""), Relationship: f.Relationship.Or(""),
			HasLocalMirror:  !f.LocalMirror.IsAbsent(),
			UpdateFrequency: f.UpdateFrequency.Or(""), VersionPin: f.VersionPin.Or(""), VersionPolicy: f.VersionPolicy.Or(""),
		}
		if !f.Temporal.IsAbsent() {
			t := f.Temporal.Value()
			entry.Temporal = window(t.ValidFrom, t.ValidUntil, t.SupersededBy)
			entry.Temporal.Invalid = entry.Temporal.Invalid || f.Temporal.IsInvalid()
		}
		c.desc.Federation = append(c.desc.Federation, entry)
	}

	// A client is told of these two as well. The other warnings are for the
	// operator only: one can be about a unit that the server hides.
	unresolved := func(code, field, message string) {
		c.warn(code, "%s", message)
		c.desc.Warnings = append(c.desc.Warnings, mcpserver.CatalogWarning{Code: code, Message: message, Field: field})
	}
	if Includes(m) {
		unresolved(CodeCompositionNotResolved, "composition.includes", "the manifest includes others, which this server does not resolve: "+
			"only the units the manifest declares itself are served")
	}
	if !m.Manifests.IsAbsent() {
		unresolved(CodeFederationNotResolved, "manifests", "the manifest federates others, which this server does not load: "+
			"only the units the manifest declares itself are served")
	}

	units := m.EffectiveUnits()
	ids := make(map[string]bool, len(units))
	for i := range units {
		ids[units[i].ID.Or("")] = true
	}
	c.position = make(map[string]int, len(units))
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
		c.position[id] = len(c.engine)
		c.engine = append(c.engine, u)
		c.units = append(c.units, unitOf(m, &u))
		if n := u.Hints.Value().TokenEstimate.Or(0); n > 0 {
			c.tokens += int(n)
		}
	}
}

// Includes reports whether the composed manifest can have units that this one
// does not declare (SPEC.md §3.11). Overrides and excludes change included
// units only: local units are merged last and win. A block that cannot be read
// counts.
func Includes(m *manifest.Manifest) bool {
	includes := m.Composition.Value().Includes
	return m.Composition.IsInvalid() || includes.IsInvalid() || len(includes.Value())+includes.Dropped() > 0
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
