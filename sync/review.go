package sync

import (
	"fmt"
	"strconv"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
)

// Marker returns the text of the review marker of a unit, and whether the
// unit has one. A marker that is written as null is none. One that is not a
// scalar is a marker with the name of its kind as the text: a person wrote
// something there, and it does not say that the unit is confirmed.
func Marker(u *manifest.Unit) (text string, marked bool) {
	node := u.Extra[ReviewField]
	switch {
	case node == nil || node.IsNull():
		return "", false
	case node.Kind != document.ScalarKind:
		return node.Kind.String(), true
	}
	return node.Text, true
}

// Unreviewed returns one diagnostic for every unit with a review marker, in
// declaration order: diag.UnitContentChanged when the content changed after
// a person confirmed the unit, and diag.UnitNotReviewed for every other
// marker, one this package does not know included. NewAcceptance removes the
// marker.
func Unreviewed(m *manifest.Manifest) []diag.Diagnostic {
	if m == nil {
		return nil
	}
	var out []diag.Diagnostic
	units := m.Units.Value()
	for i := range units {
		u := &units[i]
		text, marked := Marker(u)
		if !marked {
			continue
		}
		code, message := diag.UnitNotReviewed, ""
		switch text {
		case ReviewScaffold:
			message = "the fields come from the name and the headings of the file, and no person has confirmed them"
		case ReviewDraft:
			message = "a model wrote the fields, and no person has confirmed them"
		case ReviewChanged:
			code, message = diag.UnitContentChanged, "the content changed after the unit was confirmed"
			if day, ok := u.Validated.Get(); ok {
				message += " (validated " + diag.Clip(day, diag.MaxValueLength) + ")"
			}
		default:
			message = fmt.Sprintf("the unit has the unknown review marker %q", diag.Clip(text, diag.MaxValueLength))
		}
		node := u.Extra[ReviewField]
		out = append(out, diag.Diagnostic{
			Code: code, Severity: diag.SeverityWarning, Message: message,
			Path: "units[" + strconv.Itoa(i) + "]." + ReviewField, Unit: diag.Clip(u.ID.Value(), diag.MaxValueLength),
			Line: node.Line, Column: node.Column,
		})
	}
	return out
}
