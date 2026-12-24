package manifest

import (
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
)

// Options are what ParseWith and FromDocumentWith read a manifest under.
// The zero value is what Parse and FromDocument apply.
type Options struct {
	// Limits bound the document: its size, its nodes and its depth. The
	// zero value means the defaults of package document. FromDocumentWith
	// does not use them: its document is read already.
	Limits document.Limits
	// MaxDiagnostics is the most diagnostics the model stage returns, the
	// notice of truncation included. Zero means MaxDiagnostics, the
	// constant; the smallest limit is diag.MinLimit. When there are more,
	// the first MaxDiagnostics-1 are listed and the last entry, with the
	// code diagnostics_truncated, says how many are not. If any diagnostic
	// is an error, an error is among those listed, so whether the file is
	// refused never depends on the limit.
	//
	// A file the document stage refuses has the few diagnostics of that
	// stage, whatever the limit.
	MaxDiagnostics int
}

// ParseWith is Parse with every limit a caller can set: document.Parse
// under opts.Limits, then FromDocumentWith. A tool that lets its user bound
// the output, such as a validator with a flag for it, passes the bound here
// and to the validation stage alike.
func ParseWith(data []byte, opts Options) (*Manifest, []diag.Diagnostic) {
	doc, ds := document.Parse(data, opts.Limits)
	if doc == nil {
		return nil, ds
	}
	return FromDocumentWith(doc, opts)
}

// FromDocumentWith is FromDocument with a limit on the diagnostics it
// returns, opts.MaxDiagnostics.
func FromDocumentWith(doc *document.Document, opts Options) (*Manifest, []diag.Diagnostic) {
	return fromDocument(doc, opts.MaxDiagnostics)
}
