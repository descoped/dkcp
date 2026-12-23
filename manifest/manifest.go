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
// with a value of the wrong type). An invalid field counts as not declared
// and is reported with a warning; whether a missing required field makes the
// manifest invalid is decided by package validate.
//
// Fields the model does not know are kept in Block.Extra and never reported,
// except a name that is a likely misspelling of a known field.
package manifest

import (
	"reflect"

	"github.com/descoped/descoped-kcp/diag"
	"github.com/descoped/descoped-kcp/document"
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
	doc, ds := document.Parse(data, lim)
	if doc == nil {
		return nil, ds
	}
	return FromDocument(doc)
}

// FromDocument builds the model from a parsed document. It returns nil and
// an error diagnostic when the top level of the document is not a mapping.
// It never panics.
func FromDocument(doc *document.Document) (*Manifest, []diag.Diagnostic) {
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
	var d decoder
	d.decodeStruct(reflect.ValueOf(m).Elem(), root, "")
	return m, d.finish()
}

// Document returns the document the manifest was built from, or nil for a
// manifest built in code.
func (m *Manifest) Document() *document.Document { return m.doc }

// UnitByID returns the first unit with the given id, or nil. The first
// occurrence wins when an id is declared twice (SPEC §7).
func (m *Manifest) UnitByID(id string) *Unit {
	units := m.Units.Value()
	for i := range units {
		if got, ok := units[i].ID.Get(); ok && got == id {
			return &units[i]
		}
	}
	return nil
}
