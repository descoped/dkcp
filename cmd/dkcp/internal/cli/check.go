package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"time"

	"github.com/descoped/dkcp/cmd/dkcp/internal/composed"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/drift"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/scaffold"
)

func checkCommand() *Command { return newCheckCommand(time.Now) }

const checkHelp = `The command reports where the manifest and the files in its directory no
longer agree. It is made for CI, and it writes nothing. Drift is

  - a content_hash that is not the hash of the content, and every other field
    that "dkcp sync" would change;
  - a unit whose path names no file, or names it in a way that only some
    systems find, such as in another letter case;
  - a file that the scan patterns of "dkcp init" find and no unit covers. The
    patterns can be changed with --include and --exclude;
  - a unit whose validated is older than its freshness_policy allows;
  - a reference to a unit that does not exist, in a manifest without
    composition;
  - an included manifest that does not match its manifest_hash or does not
    exist, and every other error in the composition that the manifests cause
    themselves. An override or an exclude that names no included unit is a
    warning. An include is read from the directory of the manifest, or
    from the one --root names. The files of an included manifest are not
    compared: run the check on that manifest too;
  - a signature file that is declared and missing, that is malformed, or that
    does not cover the manifest as it is now. Who signed is not judged:
    "dkcp verify" does that, with a key.

A review marker (x-dkcp-review) is a warning. So are the other findings that
no sync can settle. The verdict is then "warnings" and not "clean", with exit
code 0. With --strict a warning is drift too.

Text output is one line for each finding, as in "dkcp validate", and then one
summary line. With --json the output is one JSON document:

  {"file": ..., "verdict": "clean", "warnings", "drift" or "incomplete",
   "strict": false,
   "counts": {"error": 0, "warning": 1, "info": 0},
   "diagnostics": [{"code", "severity", "message", "path", "unit", "line", "column", "source"}]}

"counts" is about everything that was found, also when the list is so long that
its end is left out (diagnostics_truncated).

A file that was not read, because of a limit or because it cannot be opened,
or an included manifest that could not be read, was not compared, and neither was a signature in an algorithm this command
does not have. When no drift was found, the question is then not answered: the
verdict is "incomplete", with the code file_checks_skipped or
signature_not_checked and exit code 2, never "clean". Drift that was found is
drift whatever was left out.

`

// The verdicts of check, with verdictIncomplete.
const (
	verdictClean = "clean"
	// No drift, and there are warnings: "clean" would hide them from a
	// reader who takes the one word.
	verdictWarnings = "warnings"
	verdictDrift    = "drift"
)

// newCheckCommand returns the check command with its clock, which the age of
// validated is judged by.
func newCheckCommand(now func() time.Time) *Command {
	return &Command{
		Name:    "check",
		Summary: "Report where a manifest is out of date, for CI.",
		Usage:   "[--strict] [--json] [--hashes all|existing] [--include <pattern>]... [--exclude <pattern>]... [--now <time>]\n       [--root <directory>] [--max-dir-entries <n>] [--max-hash-bytes <n>] [--max-hash-entries <n>] [--max-file-bytes <n>] [--max-unit-entries <n>] [knowledge.yaml]",
		Run: func(app *App, fs *flag.FlagSet, args []string) int {
			return runCheck(app, fs, args, now)
		},
	}
}

// checkJSON is the --json output of check. The names and the order of its
// members are part of the command's contract.
type checkJSON struct {
	File string `json:"file"`
	// Verdict is "clean" or "warnings" (exit code 0), "drift" (exit code
	// 1) or "incomplete" (exit code 2).
	Verdict string `json:"verdict"`
	// Strict says whether --strict was given.
	Strict      bool              `json:"strict"`
	Counts      severityCounts    `json:"counts"`
	Diagnostics []diag.Diagnostic `json:"diagnostics"`
}

// scanFlags declares the patterns of a scan, for check and init alike.
func scanFlags(fs *flag.FlagSet) func() scaffold.ScanOptions {
	var include, exclude listFlag
	fs.Var(&include, "include", "a `pattern` for the files to find, such as \"docs/**/*.md\"; may be repeated. It replaces the default patterns")
	fs.Var(&exclude, "exclude", "a `pattern` for files and directories to leave out; may be repeated")
	return func() scaffold.ScanOptions { return scaffold.ScanOptions{Include: include, Exclude: exclude} }
}

func runCheck(app *App, fs *flag.FlagSet, args []string, clock func() time.Time) int {
	strict := fs.Bool("strict", false, "a warning is drift too: a unit nobody has reviewed, for one")
	asJSON := fs.Bool("json", false, "print one JSON document")
	hashes := hashesFlag(fs)
	scan := scanFlags(fs)
	nowFlag := fs.String("now", "", "the `time` the age of validated is judged against, in RFC 3339 (2026-12-01T08:00:00Z); default: the current time")
	rootDir := fs.String("root", "", "the `directory` that holds the manifest and the manifests it includes (default: the directory of the manifest)")
	limits := limitFlags(fs)
	withHelp(fs, checkHelp+exitCodesHelp(
		"no drift, and everything was compared",
		"drift, or with --strict a warning; or the manifest is invalid"))
	positional, exit, stop := app.parseInterleaved(fs, args)
	if stop {
		return exit
	}
	fail := func(r *refusal) int { return app.fail("check", *asJSON, r) }
	path, r := manifestArgument(positional)
	if r != nil {
		return fail(r)
	}
	if setFlags(fs)["root"] && *rootDir == "" {
		return fail(refuse(ExitUsage, CodeUsage, "--root is empty; leave it out for the directory of the manifest"))
	}
	policy, r := hashes()
	if r != nil {
		return fail(r)
	}
	files, r := limits()
	if r != nil {
		return fail(r)
	}
	at, r := evaluationTime(clock, *nowFlag)
	if r != nil {
		return fail(r)
	}
	p, r := openProject(path)
	if r != nil {
		return fail(r)
	}
	defer p.root.Close()
	ctx, cancel := interruptContext()
	defer cancel()
	patterns := scan()
	patterns.MaxEntries = files.MaxDirEntries
	report, err := drift.Check(ctx, p.data, drift.Options{Root: p.root, ManifestPath: p.name, Now: at, Hashes: policy, Files: files, Scan: patterns})
	if err != nil {
		var pattern *scaffold.Error
		if errors.As(err, &pattern) {
			return fail(scaffoldRefusal(path, pattern))
		}
		r, ds := syncRefusal(path, err)
		return app.failWith("check", *asJSON, path, r, ds)
	}
	if r := checkComposition(ctx, report, p, *rootDir, at); r != nil {
		return fail(r)
	}

	out := checkJSON{File: path, Verdict: verdictClean, Strict: *strict, Counts: severityCounts(report.Counts), Diagnostics: report.Diagnostics}
	exit = ExitOK
	switch {
	case report.Drifted(*strict):
		out.Verdict, exit = verdictDrift, ExitFindings
	case !report.Complete:
		out.Verdict, exit = verdictIncomplete, ExitUsage
	case report.Counts.Warning > 0:
		out.Verdict = verdictWarnings
	}
	if *asJSON {
		if out.Diagnostics == nil {
			out.Diagnostics = []diag.Diagnostic{}
		}
		if err := app.writeJSON(out, "  "); err != nil {
			return app.fail("check", false, refuse(ExitUsage, CodeWriteFailed, "%v", err))
		}
		return exit
	}
	tally := fmt.Sprintf("%s, %s, %s", plural(out.Counts.Error, "error"), plural(out.Counts.Warning, "warning"), plural(out.Counts.Info, "info"))
	if out.Verdict == verdictIncomplete {
		writeDiagnostics(app.err(), path, report.Diagnostics)
		if diag.Has(report.Diagnostics, diag.FileChecksSkipped) {
			return fail(refuse(exit, string(diag.FileChecksSkipped), "%s: no drift found, and not every file was compared (%s); %s", path, tally, notReadHelp))
		}
		if diag.Has(report.Diagnostics, diag.SignatureNotChecked) {
			return fail(refuse(exit, string(diag.SignatureNotChecked), "%s: no drift found, and the signature file was not compared (%s)", path, tally))
		}
		return fail(refuse(exit, string(diag.DiagnosticsTruncated), "%s: no drift found, and there is more than was examined (%s)", path, tally))
	}
	writeDiagnostics(app.out(), path, report.Diagnostics)
	verdict := out.Verdict
	if verdict == verdictWarnings {
		verdict = "no drift, with warnings"
	}
	app.outf("%s: %s (%s)\n", path, verdict, tally)
	return exit
}

// checkComposition adds the errors of the composition to the report. One that
// the manifests cause themselves is drift, and so is an included manifest that
// does not exist: "dkcp query" has no answer until it is settled. After any
// other error, such as an include outside the root, the included manifests
// were not compared.
func checkComposition(ctx context.Context, report *drift.Report, p *projectFiles, rootDir string, now time.Time) *refusal {
	m, _ := manifest.Parse(p.data, document.Limits{}) // drift.Check read the same bytes
	needed := composed.Needed(m)
	if !needed && rootDir == "" {
		return nil
	}
	root, name, r := openManifestRoot(p.path, rootDir)
	if r != nil {
		return r
	}
	defer root.Close()
	if !needed {
		return nil
	}
	resolved, failed := composed.Resolve(ctx, root, name, p.data, now)
	var found []diag.Diagnostic
	switch {
	case failed == nil:
		// The other warnings are about how the manifests are combined, and
		// "dkcp query" prints them. One of them, composition_root_not_carried,
		// is there for every manifest with the unit_count that a sync writes.
		for _, d := range resolved.Warnings() {
			if d.Code == diag.CompositionTargetUnknown {
				found = append(found, d)
			}
		}
		report.Counts.Warning += len(found)
	case failed.Code == composed.CodeInvalid, composed.Forbids(failed.Code),
		// For a query a missing include is no answer. Here it is the finding,
		// as a unit whose path names no file is.
		failed.Code == string(diag.CompositionSourceNotFound):
		found = failed.Diagnostics
		report.Counts.Error += len(found)
	default:
		hint := ""
		if failed.Code == string(diag.PathEscapesRoot) {
			hint = "; --root allows a larger directory"
		}
		found = []diag.Diagnostic{{Code: diag.FileChecksSkipped, Severity: diag.SeverityInfo, Path: "composition",
			Message: fmt.Sprintf("the included manifests were not compared: %s [%s]%s", failed.Message, failed.Code, hint)}}
		report.Counts.Info++
		report.Complete = false
	}
	// First in the list: the notice of truncation, when there is one, stays last.
	report.Diagnostics = append(found, report.Diagnostics...)
	return nil
}

// scaffoldRefusal gives an error of package scaffold its exit code. That
// there is nothing to describe is a "no" about the directory; the others
// say that there is no answer.
func scaffoldRefusal(what string, e *scaffold.Error) *refusal {
	exit := ExitUsage
	if e.Code == scaffold.CodeNoFiles {
		exit = ExitFindings
	}
	text := e.Detail
	if e.Err != nil {
		if text != "" {
			text += ": "
		}
		text += underlying(e.Err).Error()
	}
	return refuse(exit, string(e.Code), "%s: %s", what, text)
}
