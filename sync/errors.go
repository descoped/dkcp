package sync

import (
	"strings"

	"github.com/descoped/dkcp/diag"
)

// Error is the failure of a run as a whole: there is no plan, or a plan has
// no result. What concerns one unit is a diagnostic of the plan instead.
type Error struct {
	// Code is stable: diag.SyncManifestInvalid, diag.SyncClockInvalid,
	// diag.SyncNotEditable, diag.SyncResultInvalid, diag.RootUnusable or, for
	// NewAcceptance, diag.AcceptRefused.
	Code diag.Code
	// Detail says more for a person. Tests never match it.
	Detail string
	// Diagnostics are the findings behind the failure, when a rule of the
	// reader or the validator caused it.
	Diagnostics []diag.Diagnostic
	// Err is the underlying error, when there is one, such as the
	// *yamledit.Error of a file that cannot be edited.
	Err error
}

// Error implements the error interface.
func (e *Error) Error() string {
	var b strings.Builder
	b.WriteString(string(e.Code))
	if e.Detail != "" {
		b.WriteString(": " + e.Detail)
	}
	if e.Err != nil {
		b.WriteString(": " + e.Err.Error())
	}
	for _, d := range e.Diagnostics {
		if d.Severity == diag.SeverityError {
			b.WriteString(": " + d.String())
			break
		}
	}
	return b.String()
}

// Unwrap returns the underlying error.
func (e *Error) Unwrap() error { return e.Err }
