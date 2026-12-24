package cli

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/descoped/dkcp/cmd/dkcp/internal/composed"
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
Without --check-files nothing but the named file is read: no unit file, no
include, no network. The manifest is always a file: this command does not
read standard input, because unit paths are relative to where the manifest
is.

A manifest that includes others is judged as written, not composed. A
reference that an include may supply is reported as not checked
(included_reference_unchecked), so a misspelled one shows only in a command
that composes the manifest, such as "dkcp query" or "dkcp render".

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

With --check-files the manifest is also compared with the directory it is
in: every unit path, every declared content_hash and size_bytes, and the
signature file beside the manifest (its form; "dkcp verify" checks the
signature). Unit paths are relative to the directory of the manifest, and no
read leaves that directory, also not through a symbolic link. --root names a
directory above it: the manifest must then be inside that directory. A file
that no unit names is not reported.

The summary line then says "files checked", and the JSON output has the
member "file_checks": "complete", "partial" or "not_run". It is "not_run"
when the file could not be read as a manifest. The work has limits. When one
is reached and no error was found, the question is not answered: the verdict
is "incomplete", with the code file_checks_skipped and exit code 2, never
"valid". An error that was found is an error whatever was left out.

`

// newValidateCommand returns the validate command with its clock, so that a
// test can fix "now". The clock is read once, here, and passed to the
// library, which never reads it.
func newValidateCommand(now func() time.Time) *Command {
	return &Command{
		Name:    "validate",
		Summary: "Validate a manifest against the rules of the specification.",
		Usage:   "[--strict] [--json] [--max-diagnostics <n>] [--now <time>] [knowledge.yaml]\n       dkcp validate --check-files [--root <dir>] [--max-dir-entries <n>] [--max-hash-bytes <n>] [--max-file-bytes <n>] [--max-unit-entries <n>] [flags] [knowledge.yaml]",
		Run: func(app *App, fs *flag.FlagSet, args []string) int {
			strict := fs.Bool("strict", false, "fail on a warning too, and raise to an error the warnings for input that breaks a MUST of the specification (a duplicate unit id, an id or alias outside its pattern, a trigger list over its limits)")
			asJSON := fs.Bool("json", false, "print one JSON document")
			maxDiags := fs.Int("max-diagnostics", validate.DefaultMaxDiagnostics, "the most diagnostics listed, the notice of what is left out included; at least 2, and 3 with --check-files. The errors are listed first. The counts and the verdict do not depend on it")
			nowFlag := fs.String("now", "", "the `time` validity windows are judged against, in RFC 3339 (2026-12-01T08:00:00Z); default: the current time")
			checkFiles := fs.Bool("check-files", false, "compare the manifest with the files in its directory")
			rootDir := fs.String("root", "", "with --check-files: the `directory` that holds the manifest, directly or below it (default: the directory of the manifest)")
			// A limit has a flag when a real project can meet it, because the
			// answer is then "incomplete" until it is raised: the size of a
			// directory and the amount of hashed content are the project's, not
			// the manifest's. The limit on paths examined has none: 100,000
			// paths do not fit a manifest of at most 1 MiB that a person keeps.
			// The limit on one file has one too, although content over it is an
			// error here and not a skipped check: "dkcp sync" can write the hash
			// of a larger file, and it has to verify.
			maxDirEntries := fs.Int("max-dir-entries", validate.DefaultMaxDirEntries, "with --check-files: the most directory entries listed. Raise it for a unit in a very large directory")
			maxHashBytes := fs.Int64("max-hash-bytes", validate.DefaultMaxHashBytes, "with --check-files: the most `bytes` hashed for all units together. Raise it for a project with more hashed content")
			maxFile := maxFileFlag(fs, "with --check-files: ")
			withHelp(fs, validateHelp+exitCodesHelp(
				"the manifest is valid; with --check-files, and every file was checked",
				"the manifest is invalid: it has an error (a file over the size limit is one), or with --strict a warning"))
			positional, exit, stop := app.parseInterleaved(fs, args)
			if stop {
				return exit
			}
			set := setFlags(fs)
			path := defaultManifest
			switch {
			case len(positional) > 1:
				return app.fail("validate", *asJSON, refuse(ExitUsage, CodeUsage, "one manifest at most, got %d", len(positional)))
			case len(positional) == 1:
				path = positional[0]
			}
			minDiags := diag.MinLimit
			if *checkFiles {
				// Room for the first error, the notice that not every file was
				// checked, and the notice that diagnostics were left out.
				minDiags = 3
			}
			switch {
			case *maxDiags < minDiags:
				return app.fail("validate", *asJSON, refuse(ExitUsage, CodeUsage, "--max-diagnostics must be at least %d", minDiags))
			case !*checkFiles && (set["root"] || set["max-dir-entries"] || set["max-hash-bytes"] || set["max-file-bytes"] || set["max-unit-entries"]):
				return app.fail("validate", *asJSON, refuse(ExitUsage, CodeUsage, "--root, --max-dir-entries, --max-hash-bytes, --max-file-bytes and --max-unit-entries need --check-files"))
			case set["root"] && *rootDir == "":
				return app.fail("validate", *asJSON, refuse(ExitUsage, CodeUsage, "--root is empty; leave it out for the directory of the manifest"))
			case *maxDirEntries < 1 || *maxHashBytes < 1:
				return app.fail("validate", *asJSON, refuse(ExitUsage, CodeUsage, "--max-dir-entries and --max-hash-bytes must be at least 1"))
			case set["now"] && *nowFlag == "":
				return app.fail("validate", *asJSON, refuse(ExitUsage, CodeUsage, "--now is empty; leave it out to judge by the current time"))
			}
			hasher, r := maxFile()
			if r != nil {
				return app.fail("validate", *asJSON, r)
			}
			at, r := evaluationTime(now, *nowFlag)
			if r != nil {
				return app.fail("validate", *asJSON, r)
			}
			opts := validate.Options{Now: at, Strict: *strict, MaxDiagnostics: maxFindings}

			data, _, r := readBounded(path, maxManifestBytes)
			if r != nil {
				return app.fail("validate", *asJSON, r)
			}
			if *checkFiles {
				root, name, r := openManifestRoot(path, *rootDir)
				if r != nil {
					return app.fail("validate", *asJSON, r)
				}
				defer root.Close()
				ctx, cancel := interruptContext()
				defer cancel()
				opts.Root, opts.ManifestPath, opts.Context = root, name, ctx
				opts.Files = validate.FileLimits{MaxDirEntries: *maxDirEntries, MaxHashBytes: *maxHashBytes, Hasher: hasher}
			}
			// A file over the limit is passed on one byte too long: the
			// reader refuses it with the diagnostic too_large.
			c := checkManifest(data, opts)

			files := fileChecksOf(c, *checkFiles)
			if files == fileChecksUnusable {
				// The files were to be compared and could not be: that says
				// nothing about the manifest.
				return app.fail("validate", *asJSON, refuse(ExitUsage, string(diag.RootUnusable), "%s: %s", path, messageOf(c.diags, diag.RootUnusable)))
			}
			counts := countSeverities(c.diags)
			// More findings than are held in memory: a warning may be among
			// those that were not counted.
			all := !diag.Has(c.diags, diag.DiagnosticsTruncated)
			verdict, exit := verdictOf(counts, *strict, all && files != fileChecksPartial)
			c.diags = shortened(c.diags, *maxDiags)
			if *asJSON {
				out := validateJSON{File: path, Verdict: verdict, Strict: *strict, FileChecks: files, Counts: counts, Diagnostics: c.diags}
				if out.Diagnostics == nil {
					out.Diagnostics = []diag.Diagnostic{}
				}
				if err := app.writeJSON(out, "  "); err != nil {
					return app.fail("validate", false, refuse(ExitUsage, CodeWriteFailed, "%v", err))
				}
				return exit
			}
			tally := fmt.Sprintf("%s, %s, %s", plural(counts.Error, "error"), plural(counts.Warning, "warning"), plural(counts.Info, "info"))
			if verdict == verdictIncomplete {
				// No answer, so nothing on standard output that a reader
				// could take for one.
				writeDiagnostics(app.err(), path, c.diags)
				if !all {
					return app.fail("validate", false, refuse(exit, string(diag.DiagnosticsTruncated),
						"%s: no error found, and there is more than the %d findings that are examined (%s)", path, maxFindings, tally))
				}
				return app.fail("validate", false, refuse(exit, string(diag.FileChecksSkipped),
					"%s: no error found, and not every file was checked (%s)", path, tally))
			}
			writeDiagnostics(app.out(), path, c.diags)
			app.outf("%s: %s%s (%s)\n", path, verdict, trusted(fileChecksText[files]), tally)
			return exit
		},
	}
}

// What --check-files did, the "file_checks" member of the JSON output.
const (
	// fileChecksOff: the flag was not given; the member is left out.
	fileChecksOff = ""
	// fileChecksComplete: every rule ran on every unit.
	fileChecksComplete = "complete"
	// fileChecksPartial: a limit or an interrupt ended the rules early.
	fileChecksPartial = "partial"
	// fileChecksNotRun: the file could not be read as a manifest, so there
	// was nothing to compare.
	fileChecksNotRun = "not_run"
	// fileChecksUnusable: the directory could not be used. The command
	// refuses, so this is never printed.
	fileChecksUnusable = "unusable"
)

// fileChecksText follows the verdict in the summary line.
var fileChecksText = map[string]string{
	fileChecksOff:      "",
	fileChecksComplete: ", files checked",
	fileChecksPartial:  ", files checked in part",
	fileChecksNotRun:   ", files not checked",
}

func fileChecksOf(c checked, asked bool) string {
	switch {
	case !asked:
		return fileChecksOff
	case !c.ruled:
		return fileChecksNotRun
	case diag.Has(c.diags, diag.RootUnusable):
		return fileChecksUnusable
	case diag.Has(c.diags, diag.FileChecksSkipped):
		return fileChecksPartial
	}
	return fileChecksComplete
}

// messageOf returns the message of the first diagnostic with the code.
func messageOf(ds []diag.Diagnostic, code diag.Code) string {
	for _, d := range ds {
		if d.Code == code {
			return d.Message
		}
	}
	return ""
}

// openManifestRoot opens the directory the file system rules are confined
// to and returns it with the path of the manifest in it, with forward
// slashes.
//
// Without rootDir that is the directory of the manifest. With it, the
// manifest must be inside rootDir. That is decided by the identity of the
// directories and not by the text of the two paths, so two spellings of one
// place, through a symbolic link or "..", are one place. The caller closes
// the root.
//
// The manifest has been read by its path before this, so a directory that is
// renamed in between can give the root of another manifest. The command takes
// the files to be still while it runs.
func openManifestRoot(manifestPath, rootDir string) (*os.Root, string, *refusal) {
	root, name, err := composed.OpenRoot(manifestPath, rootDir)
	if err != nil {
		return nil, "", rootRefusal(err)
	}
	return root, name, nil
}

// rootRefusal is an error of composed.OpenRoot or composed.Below as a refusal.
func rootRefusal(err error) *refusal {
	var pathErr *fs.PathError
	switch {
	case errors.Is(err, composed.ErrOutsideRoot):
		return refuse(ExitUsage, composed.CodeManifestOutsideRoot, "%v", err)
	case errors.As(err, &pathErr):
		return refuse(ExitUsage, CodeFileUnreadable, "%s: %v", pathErr.Path, pathErr.Err)
	}
	return refuse(ExitUsage, CodeFileUnreadable, "%v", err)
}

// validateJSON is the --json output of validate. The names and the order of
// its members are part of the command's contract.
type validateJSON struct {
	// File is the manifest as it was named on the command line.
	File string `json:"file"`
	// Verdict is "valid" (exit code 0), "invalid" (exit code 1: an error,
	// or with --strict a warning) or "incomplete" (exit code 2: neither,
	// and --check-files did not check every file).
	Verdict string `json:"verdict"`
	// Strict says whether --strict was given.
	Strict bool `json:"strict"`
	// FileChecks says what --check-files did: "complete", "partial" or
	// "not_run". It is left out without the flag.
	FileChecks string `json:"file_checks,omitempty"`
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

// The verdicts of validate.
const (
	verdictValid      = "valid"
	verdictInvalid    = "invalid"
	verdictIncomplete = "incomplete"
)

// verdictOf returns the verdict and its exit code. What was found decides
// first: a manifest with an error is invalid however much was left out. A
// manifest without one is valid only when nothing was left out.
func verdictOf(counts severityCounts, strict, complete bool) (string, int) {
	switch {
	case counts.Error > 0 || strict && counts.Warning > 0:
		return verdictInvalid, ExitFindings
	case !complete:
		return verdictIncomplete, ExitUsage
	}
	return verdictValid, ExitOK
}

// maxFindings is the most diagnostics validate holds in memory, as sync and
// drift do. The answer is worked out from them, and then the list is cut to
// what a person asked for.
const maxFindings = 1 << 18

// shortened returns at most limit of the diagnostics.
func shortened(ds []diag.Diagnostic, limit int) []diag.Diagnostic {
	all := diag.NewCollector(len(ds) + diag.MinLimit)
	for _, d := range ds {
		all.Add(d)
	}
	return all.Shortened(limit)
}

// checked is a manifest file after reading and validation.
type checked struct {
	// data is the exact content of the file.
	data []byte
	// m is the model, or nil when the file was refused before one existed.
	m *manifest.Manifest
	// diags are the diagnostics of reading and of validation together.
	diags []diag.Diagnostic
	// ruled is true when the rules ran: the file could be read.
	ruled bool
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
		c.ruled = true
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
func writeDiagnostics(t terminal, file string, ds []diag.Diagnostic) {
	for _, d := range ds {
		var b strings.Builder
		b.WriteString(printable(file))
		if d.Line > 0 {
			fmt.Fprintf(&b, ":%d", d.Line)
			if d.Column > 0 {
				fmt.Fprintf(&b, ":%d", d.Column)
			}
		}
		fmt.Fprintf(&b, ": %s %s: %s", d.Severity, d.Code, printable(d.Message))
		switch {
		case d.Path != "" && d.Unit != "":
			fmt.Fprintf(&b, " (%s, unit %s)", printable(d.Path), printable(d.Unit))
		case d.Path != "":
			fmt.Fprintf(&b, " (%s)", printable(d.Path))
		case d.Unit != "":
			fmt.Fprintf(&b, " (unit %s)", printable(d.Unit))
		}
		t.printf("%s\n", b.String())
	}
}
