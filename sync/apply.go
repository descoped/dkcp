package sync

import (
	"bytes"
	"reflect"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/validate"
)

// Apply makes the planned changes and returns the new bytes of the manifest.
// A plan with no changes returns the bytes as they were. The caller writes
// the file.
//
// The result is read and validated again before it is returned. A result
// that the static rules refuse, or that is not the original manifest with
// the changes of the plan and nothing else, is the error
// diag.SyncResultInvalid. That includes a result over the size a manifest may
// have (document.DefaultMaxBytes): what Apply returns, NewPlan accepts. Edits
// that can be made one by one and not together, which takes an unusual file,
// are the error diag.SyncNotEditable. The files are not read a second time:
// the hashes are those of the bytes NewPlan read. Every error is an *Error.
func (p *Plan) Apply() ([]byte, error) {
	if len(p.changes) == 0 {
		return bytes.Clone(p.src), nil
	}
	out, err := p.file.Apply(p.edits...)
	if err != nil {
		return nil, &Error{Code: diag.SyncNotEditable, Err: err}
	}
	p.restoreDirective(out)
	if err := p.verify(out); err != nil {
		return nil, err
	}
	return out, nil
}

// restoreDirective puts back a "%YAML 1.2" directive, which the edited bytes
// have as 1.1. A directive stands before the document, and every edit is
// inside it, so the bytes are where they were. If they were not, verify
// would find another document.
func (p *Plan) restoreDirective(out []byte) {
	edited := p.doc.Directive11()
	for i := range min(len(edited), len(out)) {
		if edited[i] != p.src[i] {
			out[i] = p.src[i]
		}
	}
}

// verify reads the result as any consumer would and compares it with the
// original manifest after the changes the plan lists. Package yamledit
// checked its own edits; this checks that the edits are the changes that the
// caller was shown.
func (p *Plan) verify(out []byte) error {
	m, ds := manifest.Parse(out, document.Limits{})
	if m != nil {
		ds = append(ds, validate.Validate(m, validate.Options{Now: p.now})...)
	}
	if m == nil || diag.HasErrors(ds) {
		return &Error{Code: diag.SyncResultInvalid, Detail: "the validator refuses the result", Diagnostics: ds}
	}
	if !reflect.DeepEqual(p.expected(), m.Document().Root().Value()) {
		return &Error{Code: diag.SyncResultInvalid, Detail: "the result is not the manifest the plan describes"}
	}
	return nil
}

// expected returns the plain values of the original manifest with the
// changes made to them.
func (p *Plan) expected() any {
	root, _ := p.doc.Root().Value().(map[string]any)
	units, _ := root["units"].([]any)
	for _, c := range p.changes {
		at := root
		if c.Index >= 0 {
			if c.Index == len(units) { // the first field of a unit that is added
				units = append(units, map[string]any{})
				root["units"] = units
			}
			at, _ = units[c.Index].(map[string]any)
		}
		for _, key := range c.path[:len(c.path)-1] {
			inner, ok := at[key].(map[string]any)
			if !ok {
				inner = map[string]any{}
				at[key] = inner
			}
			at = inner
		}
		if last := c.path[len(c.path)-1]; c.remove {
			delete(at, last)
		} else {
			at[last] = c.value
		}
	}
	return root
}
