// Package diag defines the diagnostic: one finding about a manifest, with a
// stable code that tests and other programs can match.
//
// It is a leaf package. Every other package reports through it, so it imports
// nothing but the standard library.
package diag

import (
	"fmt"
	"sort"
	"strings"
)

// Severity says how serious a diagnostic is.
type Severity uint8

const (
	// SeverityInfo is a notice: a default was applied or a recovery was made.
	// The manifest is valid and nothing needs to change.
	SeverityInfo Severity = iota
	// SeverityWarning marks something an author should fix. The manifest is
	// still valid.
	SeverityWarning
	// SeverityError makes the manifest invalid.
	SeverityError
)

// String returns "info", "warning" or "error".
func (s Severity) String() string {
	switch s {
	case SeverityInfo:
		return "info"
	case SeverityWarning:
		return "warning"
	case SeverityError:
		return "error"
	}
	return fmt.Sprintf("severity(%d)", uint8(s))
}

// MarshalText writes the severity as its name, so JSON output reads
// "severity": "error".
func (s Severity) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// Code identifies the rule behind a diagnostic. A code never changes once
// released; the message may. The codes of the reading and validation packages
// are the constants in this package.
type Code string

// Diagnostic is one finding about a manifest.
type Diagnostic struct {
	// Code is the stable identifier of the rule.
	Code Code `json:"code"`
	// Severity is error, warning or info.
	Severity Severity `json:"severity"`
	// Message explains the finding to a person. Tests never match it.
	Message string `json:"message"`
	// Path is the field the finding is about, in the form
	// "units[3].hints.token_estimate". Empty when the finding is about the
	// file as a whole.
	Path string `json:"path,omitempty"`
	// Unit is the id of the unit the finding is about, when it is known.
	Unit string `json:"unit,omitempty"`
	// Line and Column are the 1-based source position. Zero means unknown.
	Line   int `json:"line,omitempty"`
	Column int `json:"column,omitempty"`
	// Source names the file the finding is about, when a result covers more
	// than one file: a composed manifest reads its includes too, and a
	// position alone would not say in which file it lies. It is empty for a
	// result about a single file.
	Source string `json:"source,omitempty"`
}

// String formats the diagnostic on one line:
// "error project_missing 1:1 project: the project field is absent".
// A source, when there is one, comes before the position.
func (d Diagnostic) String() string {
	var b strings.Builder
	b.WriteString(d.Severity.String())
	b.WriteByte(' ')
	b.WriteString(string(d.Code))
	if d.Source != "" {
		b.WriteByte(' ')
		b.WriteString(d.Source)
	}
	if d.Line > 0 {
		fmt.Fprintf(&b, " %d:%d", d.Line, d.Column)
	}
	if d.Path != "" {
		b.WriteByte(' ')
		b.WriteString(d.Path)
	}
	if d.Unit != "" {
		fmt.Fprintf(&b, " (unit %s)", d.Unit)
	}
	b.WriteString(": ")
	b.WriteString(d.Message)
	return b.String()
}

// HasErrors reports whether any diagnostic has error severity.
func HasErrors(ds []Diagnostic) bool {
	for _, d := range ds {
		if d.Severity == SeverityError {
			return true
		}
	}
	return false
}

// WithSeverity returns the diagnostics that have the given severity, in
// their original order.
func WithSeverity(ds []Diagnostic, s Severity) []Diagnostic {
	var out []Diagnostic
	for _, d := range ds {
		if d.Severity == s {
			out = append(out, d)
		}
	}
	return out
}

// Has reports whether any diagnostic carries the code.
func Has(ds []Diagnostic, code Code) bool {
	for _, d := range ds {
		if d.Code == code {
			return true
		}
	}
	return false
}

// Sort orders diagnostics by source position, then by code, and keeps the
// original order of equal ones. Diagnostics without a position come first.
func Sort(ds []Diagnostic) {
	sort.SliceStable(ds, func(i, j int) bool {
		a, b := ds[i], ds[j]
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Column != b.Column {
			return a.Column < b.Column
		}
		return a.Code < b.Code
	})
}

// MaxValueLength is the longest piece of text from a manifest that a
// diagnostic repeats, in bytes.
const MaxValueLength = 120

// Clip shortens text taken from a manifest before it goes into a
// diagnostic. Text of at most max bytes is returned unchanged; longer text
// is cut at a character boundary and ends in "...".
//
// A diagnostic repeats what the author wrote, and a manifest can hold one
// very long value and refer to it many times through YAML aliases. Without
// the cut, the diagnostics for a small file could take any amount of memory.
func Clip(text string, max int) string {
	if len(text) <= max {
		return text
	}
	cut := max
	// Step back to the start of a UTF-8 sequence, at most three bytes.
	for i := 0; i < 3 && cut > 0 && text[cut]&0xC0 == 0x80; i++ {
		cut--
	}
	return text[:cut] + "..."
}
