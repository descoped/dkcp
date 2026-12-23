package cli

import (
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/validate"
)

// maxManifestBytes is the largest manifest a command reads: the limit of
// the reader itself, so that a file the reader would refuse is never held
// in memory beyond one byte over it.
const maxManifestBytes = document.DefaultMaxBytes

func validateCommand() *Command { return newValidateCommand(time.Now) }

const validateHelp = `The manifest is read and every static rule of the specification is applied.
Nothing but the named file is read: no unit file, no include, no network.

Text output is one line for each diagnostic, in the form editors and CI
annotate, and then one summary line:

  file:line:column: severity code: message
  file: valid (0 errors, 1 warning, 2 infos)

A diagnostic about the file as a whole has no line and column. The code is
stable; "dkcp explain <code>" says what it means. With --json the output is
one JSON document:

  {"file": ..., "verdict": "valid" or "invalid", "strict": false,
   "counts": {"error": 0, "warning": 1, "info": 2},
   "diagnostics": [{"code", "severity", "message", "path", "unit", "line", "column"}]}

`

// newValidateCommand returns the validate command with its clock, so that a
// test can fix "now". The clock is read once, here, and passed to the
// library, which never reads it.
func newValidateCommand(now func() time.Time) *Command {
	return &Command{
		Name:    "validate",
		Summary: "Validate a manifest against the rules of the specification.",
		Usage:   "[--strict] [--json] [--max-diagnostics <n>] [--now <time>] [knowledge.yaml]",
		Run: func(app *App, fs *flag.FlagSet, args []string) int {
			strict := fs.Bool("strict", false, "fail on a warning too, and raise to an error the warnings for input that breaks a MUST of the specification (a duplicate unit id, an id or alias outside its pattern, a trigger list over its limits)")
			asJSON := fs.Bool("json", false, "print one JSON document")
			maxDiags := fs.Int("max-diagnostics", validate.DefaultMaxDiagnostics, "the most diagnostics each of the two stages reports, the reader of the file and then the rules; at least 2. The verdict does not depend on it")
			nowFlag := fs.String("now", "", "the `time` validity windows are judged against, in RFC 3339 (2026-12-01T08:00:00Z); default: the current time")
			withHelp(fs, validateHelp+exitCodesHelp(
				"the manifest is valid",
				"the manifest is invalid: it has an error (a file over the size limit is one), or with --strict a warning"))
			positional, exit, stop := app.parseInterleaved(fs, args)
			if stop {
				return exit
			}
			// --check-files will be declared here: it opens the directory of
			// the manifest as an os.Root and passes it in validate.Options,
			// which turns on the rules that read the file system (a path that
			// does not exist, a content hash that does not match). Until the
			// library has that field, this command reads the manifest only.

			path := defaultManifest
			switch {
			case len(positional) > 1:
				return app.fail("validate", *asJSON, refuse(ExitUsage, CodeUsage, "one manifest at most, got %d", len(positional)))
			case len(positional) == 1:
				path = positional[0]
			}
			if *maxDiags < diag.MinLimit {
				return app.fail("validate", *asJSON, refuse(ExitUsage, CodeUsage, "--max-diagnostics must be at least %d", diag.MinLimit))
			}
			at := now()
			if *nowFlag != "" {
				t, err := time.Parse(time.RFC3339, *nowFlag)
				if err != nil {
					return app.fail("validate", *asJSON, refuse(ExitUsage, CodeTimeInvalid,
						"--now %q is not an RFC 3339 time such as 2026-12-01T08:00:00Z", *nowFlag))
				}
				at = t
			}

			data, _, r := readBounded(path, maxManifestBytes)
			if r != nil {
				return app.fail("validate", *asJSON, r)
			}
			// A file over the limit is passed on one byte too long: the
			// reader refuses it with the diagnostic too_large.
			c := checkManifest(data, validate.Options{Now: at, Strict: *strict, MaxDiagnostics: *maxDiags})

			counts := countSeverities(c.diags)
			valid := counts.Error == 0 && (!*strict || counts.Warning == 0)
			if *asJSON {
				out := validateJSON{File: path, Verdict: verdictWord(valid), Strict: *strict, Counts: counts, Diagnostics: c.diags}
				if out.Diagnostics == nil {
					out.Diagnostics = []diag.Diagnostic{}
				}
				if err := writeJSON(app.Stdout, out); err != nil {
					return app.fail("validate", false, refuse(ExitUsage, CodeWriteFailed, "%v", err))
				}
			} else {
				writeDiagnostics(app.Stdout, path, c.diags)
				fmt.Fprintf(app.Stdout, "%s: %s (%s, %s, %s)\n", safeText(path), verdictWord(valid),
					plural(counts.Error, "error"), plural(counts.Warning, "warning"), plural(counts.Info, "info"))
			}
			if !valid {
				return ExitFindings
			}
			return ExitOK
		},
	}
}

// validateJSON is the --json output of validate. The names and the order of
// its members are part of the command's contract.
type validateJSON struct {
	// File is the manifest as it was named on the command line.
	File string `json:"file"`
	// Verdict is "valid" or "invalid". It is "invalid" exactly when the
	// exit code is 1: an error, or with --strict a warning.
	Verdict string `json:"verdict"`
	// Strict says whether --strict was given.
	Strict bool `json:"strict"`
	// Counts are the numbers of listed diagnostics by severity.
	Counts severityCounts `json:"counts"`
	// Diagnostics are the findings, with the member names of
	// diag.Diagnostic. The list is empty, never null, when there are none.
	Diagnostics []diag.Diagnostic `json:"diagnostics"`
}

// severityCounts counts diagnostics by severity.
type severityCounts struct {
	Error   int `json:"error"`
	Warning int `json:"warning"`
	Info    int `json:"info"`
}

func countSeverities(ds []diag.Diagnostic) severityCounts {
	var c severityCounts
	for _, d := range ds {
		switch d.Severity {
		case diag.SeverityError:
			c.Error++
		case diag.SeverityWarning:
			c.Warning++
		default:
			c.Info++
		}
	}
	return c
}

func verdictWord(valid bool) string {
	if valid {
		return "valid"
	}
	return "invalid"
}

// checked is a manifest file after reading and validation.
type checked struct {
	// data is the exact content of the file.
	data []byte
	// m is the model, or nil when the file was refused before one existed.
	m *manifest.Manifest
	// diags are the diagnostics of reading and of validation together.
	diags []diag.Diagnostic
}

// invalid reports whether the manifest has a diagnostic of error severity.
func (c checked) invalid() bool { return c.m == nil || diag.HasErrors(c.diags) }

// checkManifest reads the bytes of a manifest and applies the rules. The
// diagnostics of the two stages are returned as one list in the order of
// diag.Sort, the order validate itself returns. A notice that diagnostics
// were left out stays last, where it reads as what it is.
func checkManifest(data []byte, opts validate.Options) checked {
	// One limit for both stages: the reader of the file and the rules.
	m, ds := manifest.ParseWith(data, manifest.Options{MaxDiagnostics: opts.MaxDiagnostics})
	c := checked{data: data, m: m}
	if m != nil && !diag.HasErrors(ds) {
		ds = append(ds[:len(ds):len(ds)], validate.Validate(m, opts)...)
	}
	var notices []diag.Diagnostic
	for _, d := range ds {
		if d.Code == diag.DiagnosticsTruncated {
			notices = append(notices, d)
		} else {
			c.diags = append(c.diags, d)
		}
	}
	diag.Sort(c.diags)
	c.diags = append(c.diags, notices...)
	return c
}

// writeDiagnostics prints one line for each diagnostic:
//
//	file:line:column: severity code: message
//
// The position is left out when it is not known. The field and the unit the
// diagnostic is about follow the message in parentheses. Every piece of
// text that comes from the manifest or the command line is made safe for a
// terminal, which also keeps a diagnostic on one line.
func writeDiagnostics(w io.Writer, file string, ds []diag.Diagnostic) {
	for _, d := range ds {
		var b strings.Builder
		b.WriteString(safeText(file))
		if d.Line > 0 {
			fmt.Fprintf(&b, ":%d", d.Line)
			if d.Column > 0 {
				fmt.Fprintf(&b, ":%d", d.Column)
			}
		}
		fmt.Fprintf(&b, ": %s %s: %s", d.Severity, d.Code, safeText(d.Message))
		switch {
		case d.Path != "" && d.Unit != "":
			fmt.Fprintf(&b, " (%s, unit %s)", safeText(d.Path), safeText(d.Unit))
		case d.Path != "":
			fmt.Fprintf(&b, " (%s)", safeText(d.Path))
		case d.Unit != "":
			fmt.Fprintf(&b, " (unit %s)", safeText(d.Unit))
		}
		fmt.Fprintln(w, b.String())
	}
}
