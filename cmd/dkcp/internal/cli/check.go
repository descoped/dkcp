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

const checkHelp = `Detects drift between a manifest and the files in its directory, for CI. The
command is read-only. Drift is:

  - a content_hash that does not match the content, or any other field that
    "dkcp sync" would change
  - a unit path without a file, or a path that resolves only on some platforms,
    for example because of its letter case
  - a file that matches the scan patterns of "dkcp init" and has no unit.
    --include and --exclude replace the patterns of the manifest (x-dkcp-scan)
  - a unit that is stale by its freshness_policy
  - a reference to a unit that does not exist, in a manifest without composition
  - an included manifest that is missing or does not match its manifest_hash, and
    every other composition error in the manifests
  - a signature file that is declared and missing, is malformed or does not match
    the manifest

An unreviewed unit (x-dkcp-review), an override or exclude that matches no
included unit, and the other findings that a sync cannot fix are warnings. Without
drift, the verdict is then "warnings", with exit code 0. With --strict, a warning
is drift.

In a manifest with x-dkcp-computed: omit, a missing hash, size or estimate is not
drift.

The command does not compare the files of an included manifest; run it on that
manifest. It does not verify the signer; run "dkcp verify". Included manifests must
be inside the directory of the manifest, or inside --root.

The text output has one line per finding, as in "dkcp validate", and a summary
line. With --json, the output is one JSON document:

  {"file": ..., "verdict": "clean", "warnings", "drift" or "incomplete",
   "strict": false,
   "counts": {"error": 0, "warning": 1, "info": 0},
   "diagnostics": [{"code", "severity", "message", "path", "unit", "line", "column", "source"}]}

"counts" covers all findings, even if the list is truncated
(diagnostics_truncated).

If a file, an included manifest or a signature was not compared, because of a
limit, a read error or an unsupported signature algorithm, and no drift was found,
the verdict is "incomplete", with the code file_checks_skipped or
signature_not_checked and exit code 2. If drift was found, the verdict is "drift".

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
		Summary: "Detect drift between a manifest and the file system.",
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
	fs.Var(&include, "include", "`pattern` of the files to scan, such as \"docs/**/*.md\"; repeatable. Replaces the default patterns")
	fs.Var(&exclude, "exclude", "`pattern` of files and directories to exclude; repeatable")
	return func() scaffold.ScanOptions { return scaffold.ScanOptions{Include: include, Exclude: exclude} }
}

func runCheck(app *App, fs *flag.FlagSet, args []string, clock func() time.Time) int {
	strict := fs.Bool("strict", false, "treat warnings as drift, for example unreviewed units")
	asJSON := fs.Bool("json", false, "print one JSON document")
	hashes := hashesFlag(fs)
	scan := scanFlags(fs)
	nowFlag := fs.String("now", "", "evaluation `time` for freshness_policy, in RFC 3339, such as 2026-12-01T08:00:00Z (default: the current time)")
	rootDir := fs.String("root", "", "root `directory` that contains the manifest and its included manifests (default: the directory of the manifest)")
	limits := limitFlags(fs)
	withHelp(fs, checkHelp+exitCodesHelp(
		"no drift, and everything was compared; warnings are possible",
		"drift, a warning with --strict, or an invalid manifest"))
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
		return fail(refuse(ExitUsage, CodeUsage, "--root is empty; omit it to use the directory of the manifest"))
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
			return fail(refuse(exit, string(diag.FileChecksSkipped), "%s: no drift found, but not all files were compared (%s); %s", path, tally, notReadHelp))
		}
		if diag.Has(report.Diagnostics, diag.SignatureNotChecked) {
			return fail(refuse(exit, string(diag.SignatureNotChecked), "%s: no drift found, but the signature file was not checked (%s)", path, tally))
		}
		return fail(refuse(exit, string(diag.DiagnosticsTruncated), "%s: no drift found, but the number of findings exceeds the limit (%s)", path, tally))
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
			hint = "; set --root to a parent directory"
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
