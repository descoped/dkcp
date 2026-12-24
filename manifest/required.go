package manifest

import (
	"strings"

	"github.com/descoped/dkcp/diag"
)

// Missing returns what a parsed document lacks to be a manifest, as errors in
// the order of the specification: a project, and at least one unit. SPEC §7
// has a parser reject a file without them. A manifest that includes others
// needs no units of its own: its units come from the includes (finding K18).
//
// Parse does not report these, because a tool that edits or drafts a manifest
// reads files that are not complete. Package validate reports them; packages
// compose and federation refuse a file they read for another manifest, so that
// some other document never reads as a manifest that has nothing to say
// (findings K18 and FD19).
func (m *Manifest) Missing() []diag.Diagnostic {
	var out []diag.Diagnostic
	add := func(code diag.Code, path string, line, column int, message string) {
		if line == 0 {
			line, column = m.Line, m.Column
		}
		out = append(out, diag.Diagnostic{
			Code: code, Severity: diag.SeverityError, Path: path, Line: line, Column: column, Message: message,
		})
	}
	if strings.TrimSpace(m.Project.Value()) == "" {
		line, column := m.Project.Pos()
		add(diag.ProjectMissing, "project", line, column, "the project field is missing or empty")
	}
	line, column := m.Units.Pos()
	switch {
	case len(m.Units.Value()) > 0:
	case m.Units.Dropped() > 0:
		add(diag.ListEntryMalformed, "units", line, column,
			"the units list has no valid entry; a unit must be a mapping with id, path and intent")
	case !m.Units.IsInvalid() && len(m.Composition.Value().Includes.Value()) > 0:
	case !m.Units.IsSet():
		add(diag.UnitsMissing, "units", line, column, "the units field is absent or is not a list")
	default:
		add(diag.UnitsEmpty, "units", line, column, "the units list is empty; a manifest declares at least one unit")
	}
	return out
}

// The relationship of a federation entry that gives the sub-manifest authority
// over the declaring one (SPEC §3.6).
const manifestGoverns = "governs"

// IsManifestRelationship reports whether v is one of the relationships of an
// entry of the manifests block (SPEC §3.6).
func IsManifestRelationship(v string) bool {
	switch v {
	case "child", "foundation", manifestGoverns, "peer", "archive":
		return true
	}
	return false
}

// MayGovern reports whether the relationship of the entry is governs, or is
// written and cannot be read as another one. A governing manifest can set a
// floor on the requirements of the one it governs (C21), and a misspelt
// "governs" must not remove that floor (finding FD13).
func (r ManifestRef) MayGovern() bool {
	value, ok := r.Relationship.Get()
	return !r.Relationship.IsAbsent() && (!ok || value == manifestGoverns || !IsManifestRelationship(value))
}
