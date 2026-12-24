// Package manifest is the typed model of a knowledge.yaml file: every field
// of the KCP specification, sections 3 to 5, including the blocks a tool only
// passes on.
//
// The type of a value is decided here, by the type the field has in KCP,
// from the source text of the YAML scalar. The YAML loader's own typing is
// never used. A text field therefore reads 1.10 as "1.10", a boolean field
// reads yes as not declared, and a date stays the text that was written.
//
// Each field is an Opt with three states: absent, set, and invalid (written
// with a value of the wrong type). An invalid field is reported with a
// warning. It counts as not declared, with one exception: a field that
// limits what a consumer may do (LimitingFields) is read as its most
// restrictive value by the Effective methods and by Map, so that a slip of
// the author's hand never opens what they meant to close. Whether a missing
// required field makes the manifest invalid is decided by package validate.
//
// Fields the model does not know are kept in Block.Extra and never reported,
// except a name that is a likely misspelling of a known field.
package manifest

import (
	"reflect"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
)

// Parse reads a manifest from the bytes of a knowledge.yaml file. It is
// document.Parse followed by FromDocument.
//
// A diagnostic of error severity means the file is refused at this stage:
// it could not be read as a document, its top level is not a mapping, or a
// path in it breaks the lexical path rule. The manifest is nil when no model
// could be built. Warnings report fields of the wrong type and likely
// misspellings.
func Parse(data []byte, lim document.Limits) (*Manifest, []diag.Diagnostic) {
	return ParseWith(data, Options{Limits: lim})
}

// FromDocument builds the model from a parsed document. It returns nil and
// an error diagnostic when the top level of the document is not a mapping.
// It never panics.
func FromDocument(doc *document.Document) (*Manifest, []diag.Diagnostic) {
	return FromDocumentWith(doc, Options{})
}

// fromDocument is FromDocument with a limit on the diagnostics.
func fromDocument(doc *document.Document, maxDiagnostics int) (*Manifest, []diag.Diagnostic) {
	if doc == nil || doc.Root() == nil {
		return nil, []diag.Diagnostic{{
			Code: diag.RootNotMapping, Severity: diag.SeverityError,
			Message: "there is no document to read a manifest from",
		}}
	}
	root := doc.Root()
	if root.Kind != document.MappingKind {
		return nil, []diag.Diagnostic{{
			Code: diag.RootNotMapping, Severity: diag.SeverityError,
			Message: "the top level of a manifest must be a mapping, got " + describe(root),
			Line:    root.Line, Column: root.Column,
		}}
	}
	m := &Manifest{doc: doc}
	d := newDecoder(maxDiagnostics)
	d.decodeStruct(reflect.ValueOf(m).Elem(), root)
	m.effective, m.effectiveOf = withoutLaterDuplicates(m.Units.Value()), m.Units
	return m, d.diags.Diagnostics()
}

// Document returns the document the manifest was built from, or nil for a
// manifest built in code.
func (m *Manifest) Document() *document.Document { return m.doc }

// EffectiveUnits returns the units of the manifest as a consumer reads it:
// the units in the order written, without any unit that repeats the id of
// an earlier one. For a duplicate id the first unit wins (SPEC §7), and the
// later one is not a unit of the manifest: it is not counted, not found by
// UnitByID, not part of Dependencies and not in Map. Validation reports it
// with the code duplicate_unit_id.
//
// The list as written, duplicates included, is m.Units.Value(). A tool that
// edits the file, or that reports on what the author wrote, reads that
// list; Unit.Line and Unit.Column give the position of each unit in the
// source.
//
// A unit with no id is kept: it repeats no id. Validation reports it.
// The returned slice is shared and must not be changed.
func (m *Manifest) EffectiveUnits() []Unit {
	if m.effectiveOf == m.Units {
		return m.effective
	}
	// The manifest was built or changed in code.
	return withoutLaterDuplicates(m.Units.Value())
}

// withoutLaterDuplicates returns units without those that repeat the id of
// an earlier unit. It returns units itself when there is none to leave out.
func withoutLaterDuplicates(units []Unit) []Unit {
	seen := make(map[string]struct{}, len(units))
	var out []Unit
	for i := range units {
		id, ok := units[i].ID.Get()
		_, duplicate := seen[id]
		if ok && id != "" && duplicate {
			if out == nil {
				out = append(make([]Unit, 0, len(units)-1), units[:i]...)
			}
			continue
		}
		if ok && id != "" {
			seen[id] = struct{}{}
		}
		if out != nil {
			out = append(out, units[i])
		}
	}
	if out == nil {
		return units
	}
	return out[:len(out):len(out)]
}

// UnitByID returns the first unit with the given id, or nil. The first
// occurrence wins when an id is declared twice (SPEC §7). The empty id
// names no unit.
func (m *Manifest) UnitByID(id string) *Unit {
	if id == "" {
		return nil
	}
	units := m.Units.Value()
	for i := range units {
		if got, ok := units[i].ID.Get(); ok && got == id {
			return &units[i]
		}
	}
	return nil
}
