// Package composed resolves the composition of a manifest (SPEC.md §3.11)
// for the commands that answer from it: dkcp query, dkcp mcp and dkcp
// render. What the commands must do alike is here once: which bytes are
// composed, what makes a composition unusable and with which code, and what
// they call the manifest a unit comes from.
package composed

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"time"

	"github.com/descoped/dkcp/compose"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/validate"
)

// CodeInvalid is the code of a composed manifest with a validation error: the
// one that a manifest with an error has in every command.
const CodeInvalid = "manifest_invalid"

// Needed reports whether the manifest has a composition to resolve. A block
// that cannot be read counts: resolving it gives the error.
func Needed(m *manifest.Manifest) bool { return !m.Composition.IsAbsent() }

// Compose resolves the composition of data, the bytes of the manifest at name
// in root. The bytes are those the caller has read and judged; only the
// included manifests are read here, through root.
func Compose(ctx context.Context, root *os.Root, name string, data []byte) *compose.Result {
	return compose.ComposeBytes(ctx, compose.NewRootLoader(root, document.Limits{}), name, data, compose.Options{})
}

// Resolution is a composition that a command can answer from.
type Resolution struct {
	*compose.Result
}

// Failure says why there is no answer from a manifest with a composition.
type Failure struct {
	// Code is the code of the first error that the manifests cause
	// themselves, or of the first error when they cause none.
	Code string
	// Message is the text of that error for a person, with the file it is in.
	Message string
	// Diagnostics are all errors.
	Diagnostics []diag.Diagnostic
}

// Resolve resolves the composition of data, as [Compose] does, and validates
// the composed manifest at the time now. A composition or a composed manifest
// with an error gives a Failure and no Resolution: a part of the composed
// manifest is no answer, because an exclude or an override that is missing
// shows a unit that the author took out or limited.
//
// An error about a unit of an included manifest names that manifest in
// Source, relative to the directory of the composing manifest.
func Resolve(ctx context.Context, root *os.Root, name string, data []byte, now time.Time) (*Resolution, *Failure) {
	r := &Resolution{Compose(ctx, root, name, data)}
	ds := r.Result.Diagnostics
	for i := range ds {
		ds[i].Source = r.relative(ds[i].Source)
	}
	if r.Manifest == nil {
		return nil, failure("", ds)
	}
	if found := r.validate(now); diag.HasErrors(found) {
		return nil, failure(CodeInvalid, found)
	}
	return r, nil
}

// failure is the Failure of a list with an error. code, when it is set, is
// the code of the failure as a whole.
func failure(code string, ds []diag.Diagnostic) *Failure {
	f := &Failure{Code: code, Diagnostics: diag.WithSeverity(ds, diag.SeverityError)}
	if len(f.Diagnostics) == 0 {
		// Cannot happen: a composition without a manifest has an error.
		f.Code, f.Message = string(diag.CompositionSourceInvalid), "no reason is known"
		return f
	}
	first := f.Diagnostics[0]
	for _, d := range f.Diagnostics {
		if Forbids(string(d.Code)) {
			first = d
			break
		}
	}
	if f.Code == "" {
		f.Code = string(first.Code)
	}
	f.Message = first.Message
	if first.Source != "" {
		f.Message = first.Source + ": " + f.Message
	}
	return f
}

// Forbids reports whether code is that of a composition that the manifests
// themselves rule out: an include that does not match its pin, a cycle, an
// entry that cannot be read. Such an error is the answer "no". Every other
// one is no answer: an included manifest that is not there or cannot be
// read, or a limit that ended the work.
func Forbids(code string) bool {
	switch diag.Code(code) {
	case diag.CompositionIntegrityFailed, diag.CompositionCycle, diag.CompositionSourceInvalid,
		diag.CompositionEntryMalformed, diag.CompositionAttestationLost, diag.CompositionPrefixInvalid,
		diag.CompositionPrefixConflict, diag.CompositionIDInvalid:
		return true
	}
	return false
}

// validate returns the diagnostics of the composed manifest. The position of
// one about an included unit is a position in the manifest that declares the
// unit, so that manifest is its source.
func (r *Resolution) validate(now time.Time) []diag.Diagnostic {
	ds := validate.Validate(r.Manifest, validate.Options{Now: now, QualifiedIDs: true})
	units := r.Manifest.Units.Value()
	byID := make(map[string]int, len(units))
	for i := range units {
		byID[units[i].ID.Or("")] = i
	}
	for i := range ds {
		d := &ds[i]
		at, ok := byID[d.Unit]
		if !ok || d.Unit == "" || !r.Units[at].Included {
			continue
		}
		d.Source = r.IncludedFrom(at)
		if len(r.Units[at].Overridden) > 0 {
			// The field can be the one of an override, in another file.
			d.Line, d.Column = 0, 0
		}
	}
	return ds
}

// Warnings returns the warnings of the resolution, such as an override that
// names no unit. They are about the manifests and not about a request.
func (r *Resolution) Warnings() []diag.Diagnostic {
	return diag.WithSeverity(r.Result.Diagnostics, diag.SeverityWarning)
}

// IncludedFrom names the manifest that declares unit i of the composed
// manifest: its path relative to the directory of the composing manifest, as
// the paths of the units are, such as "../platform/knowledge.yaml". It is
// empty for a unit that the composing manifest declares itself.
func (r *Resolution) IncludedFrom(i int) string {
	p := r.Units[i]
	if !p.Included {
		return ""
	}
	return r.relative(r.Sources[p.Source].ID.Name)
}

// relative turns the name of a manifest in the root into its path relative to
// the directory of the composing manifest. It is empty for the composing
// manifest.
func (r *Resolution) relative(name string) string {
	if name == "" || len(r.Sources) == 0 || name == r.Sources[0].ID.Name {
		return ""
	}
	from := filepath.FromSlash(path.Dir(r.Sources[0].ID.Name))
	rel, err := filepath.Rel(from, filepath.FromSlash(name))
	if err != nil {
		// Cannot happen: both are clean paths relative to one root.
		return name
	}
	return filepath.ToSlash(rel)
}
