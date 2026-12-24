// Package codes is the list of every stable code dkcp can print: the
// diagnostic codes of reading and validating a manifest, and the refusal
// and reason codes of the packages the commands call.
//
// The list is generated from the doc comments of the constants that
// declare the codes, so it cannot name a code that does not exist or miss
// one that does. The generator, in the directory gen, writes table_gen.go
// here and docs/diagnostics.md at the root of the repository; a test fails
// when either is stale.
package codes

//go:generate go run ./gen

import "strings"

// Entry describes one code as one package declares it.
type Entry struct {
	// Code is the stable text a program matches.
	Code string
	// Package is the directory of the package that declares the code,
	// relative to the root of the repository.
	Package string
	// Name is the Go constant that holds the code.
	Name string
	// Severity is "error", "warning", "info" or "hint" where the
	// declaration says so. It is empty for a code that is the reason of a
	// refusal or of a decision and has no severity of its own.
	Severity string
	// Strict says that strict validation raises the warning to an error.
	Strict bool
	// Text is what the code means, from the doc comment of the constant.
	Text string
	// Refs are the places the doc comment cites: a section or a line of
	// SPEC.md, a KCP RFC, or a finding of docs/spec-findings.md.
	Refs []string
}

// All returns every entry, by package in the order of the generator and by
// declaration within a package. The slice is shared and must not be
// changed.
func All() []Entry { return table }

// Lookup returns the entries with the given code. A code can have more
// than one: two packages may use one word for the same thing, such as
// content_hash_mismatch.
func Lookup(code string) []Entry {
	var out []Entry
	for _, e := range table {
		if e.Code == code {
			out = append(out, e)
		}
	}
	return out
}

// SeverityText returns the severity as a person reads it: "warning (error
// with --strict)", or "-" for a code without one.
func (e Entry) SeverityText() string {
	switch {
	case e.Severity == "":
		return "-"
	case e.Strict:
		return e.Severity + " (error with --strict)"
	}
	return e.Severity
}

// Format returns the entry as the lines "dkcp explain" prints.
func (e Entry) Format() string {
	var b strings.Builder
	b.WriteString(e.Code + "\n")
	b.WriteString("  severity:  " + e.SeverityText() + "\n")
	b.WriteString("  declared:  " + e.Package + " (" + e.Name + ")\n")
	if len(e.Refs) > 0 {
		b.WriteString("  see:       " + strings.Join(e.Refs, "; ") + "\n")
	}
	b.WriteString("  " + e.Text + "\n")
	return b.String()
}
