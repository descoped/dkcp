package cli

import (
	"errors"
	"flag"
	"fmt"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/drift"
	"github.com/descoped/dkcp/scaffold"
)

func checkCommand() *Command { return newCheckCommand(time.Now) }

const checkHelp = `The command reports where the manifest and the files in its directory no
longer agree. It is made for CI, and it writes nothing. Drift is

  - a content_hash that is not the hash of the content, and every other field
    that "dkcp sync" would change;
  - a unit whose path names no file;
  - a file that the scan patterns of "dkcp init" find and no unit covers. The
    patterns can be changed with --include and --exclude;
  - a unit whose validated is older than its freshness_policy allows;
  - a reference to a unit that does not exist, in a manifest without
    composition;
  - a signature file that is declared and missing, that is malformed, or that
    does not cover the manifest as it is now. Who signed is not judged:
    "dkcp verify" does that, with a key.

A review marker (x-dkcp-review) is a warning. So are the other findings that
no sync can settle. With --strict a warning is drift too.

Text output is one line for each finding, as in "dkcp validate", and then one
summary line. With --json the output is one JSON document:

  {"file": ..., "verdict": "clean", "drift" or "incomplete", "strict": false,
   "counts": {"error": 0, "warning": 1, "info": 0},
   "diagnostics": [{"code", "severity", "message", "path", "unit", "line", "column", "source"}]}

When a limit ended the work and no drift was found, the question is not
answered: the verdict is "incomplete", with the code file_checks_skipped and
exit code 2.

`

// The verdicts of check, with verdictIncomplete.
const (
	verdictClean = "clean"
	verdictDrift = "drift"
)

// newCheckCommand returns the check command with its clock, which the age of
// validated is judged by.
func newCheckCommand(now func() time.Time) *Command {
	return &Command{
		Name:    "check",
		Summary: "Report where a manifest and its files no longer agree, for CI.",
		Usage:   "[--strict] [--json] [--hashes all|existing] [--include <pattern>]... [--exclude <pattern>]... [--now <time>]\n       [--max-dir-entries <n>] [--max-hash-bytes <n>] [knowledge.yaml]",
		Run: func(app *App, fs *flag.FlagSet, args []string) int {
			return runCheck(app, fs, args, now)
		},
	}
}

// checkJSON is the --json output of check. The names and the order of its
// members are part of the command's contract.
type checkJSON struct {
	File string `json:"file"`
	// Verdict is "clean" (exit code 0), "drift" (exit code 1) or
	// "incomplete" (exit code 2).
	Verdict string `json:"verdict"`
	// Strict says whether --strict was given.
	Strict      bool              `json:"strict"`
	Counts      severityCounts    `json:"counts"`
	Diagnostics []diag.Diagnostic `json:"diagnostics"`
}

// scanFlags declares the patterns of a scan, for check and init alike.
func scanFlags(fs *flag.FlagSet) func() scaffold.ScanOptions {
	var include, exclude listFlag
	fs.Var(&include, "include", "a `pattern` for the files to find, such as \"docs/**/*.md\"; may be repeated. It takes the place of the default patterns")
	fs.Var(&exclude, "exclude", "a `pattern` for files and directories to leave out; may be repeated")
	return func() scaffold.ScanOptions { return scaffold.ScanOptions{Include: include, Exclude: exclude} }
}

func runCheck(app *App, fs *flag.FlagSet, args []string, clock func() time.Time) int {
	strict := fs.Bool("strict", false, "a warning is drift too: a unit nobody has reviewed, for one")
	asJSON := fs.Bool("json", false, "print one JSON document")
	hashes := hashesFlag(fs)
	scan := scanFlags(fs)
	nowFlag := fs.String("now", "", "the `time` the age of validated is judged against, in RFC 3339 (2026-12-01T08:00:00Z); default: the current time")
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

	out := checkJSON{File: path, Verdict: verdictClean, Strict: *strict, Counts: countSeverities(report.Diagnostics), Diagnostics: report.Diagnostics}
	exit = ExitOK
	switch {
	case report.Drifted(*strict):
		out.Verdict, exit = verdictDrift, ExitFindings
	case !report.Complete:
		out.Verdict, exit = verdictIncomplete, ExitUsage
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
		return fail(refuse(exit, string(diag.FileChecksSkipped), "%s: no drift found, and not everything was compared (%s)", path, tally))
	}
	writeDiagnostics(app.out(), path, report.Diagnostics)
	app.outf("%s: %s (%s)\n", path, out.Verdict, tally)
	return exit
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
