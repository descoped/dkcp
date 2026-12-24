package cli

import (
	"flag"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/sync"
)

func syncCommand() *Command { return newSyncCommand(time.Now) }

const syncHelp = `The fields that follow from the files are compared with the files: the
content_hash and hints (size_bytes, token_estimate, token_estimate_method) of
each unit, and the sums in the hints of the manifest. The date in updated
follows when something else changes. No model is used and no other field is
touched. Every other byte of the file stays as it is, comments and line
endings included, and a second run changes nothing.

Without --write the command prints the plan and writes nothing, one line for
each field:

  file: unit id: field: old value -> new value [reason]

A unit whose content is not the content of its declared hash is also marked
x-dkcp-review: changed. validated is never written: it says that a person
confirmed the unit, and "dkcp accept" records that.

With --write the file is replaced through a temporary file and a rename, and
keeps its permission bits. Nothing is written when the file was changed by
something else in the meantime, when it is read-only, or when it is a
symbolic link to a file outside its directory. A signature covers the bytes
of the manifest, so it has to be made again after a change: the command warns
with the code signature_stale when there is a signature file.

With --json the output is one JSON document:

  {"file": ..., "verdict": "in_sync", "changes" or "written",
   "changes": [{"index", "unit", "field", "old", "new", "reason"}],
   "diagnostics": [...]}

`

// The verdicts of sync.
const (
	verdictInSync  = "in_sync"
	verdictChanges = "changes"
	verdictWritten = "written"
)

// newSyncCommand returns the sync command with its clock, which gives the
// date of updated.
func newSyncCommand(now func() time.Time) *Command {
	return &Command{
		Name:    "sync",
		Summary: "Bring the hashes, sizes and token estimates of a manifest up to date.",
		Usage:   "[--write] [--hashes all|existing] [--json] [--max-dir-entries <n>] [--max-hash-bytes <n>] [knowledge.yaml]",
		Run: func(app *App, fs *flag.FlagSet, args []string) int {
			return runSync(app, fs, args, now)
		},
	}
}

// syncJSON is the --json output of sync. The names and the order of its
// members are part of the command's contract.
type syncJSON struct {
	File string `json:"file"`
	// Verdict is "in_sync" or "written" (exit code 0) or "changes" (exit
	// code 1: there are changes and --write was not given).
	Verdict     string            `json:"verdict"`
	Changes     []sync.Change     `json:"changes"`
	Diagnostics []diag.Diagnostic `json:"diagnostics"`
}

func runSync(app *App, fs *flag.FlagSet, args []string, now func() time.Time) int {
	write := fs.Bool("write", false, "write the changes to the manifest")
	hashes := hashesFlag(fs)
	asJSON := fs.Bool("json", false, "print one JSON document")
	limits := limitFlags(fs)
	withHelp(fs, syncHelp+exitCodesHelp(
		"there is nothing to change, or the changes were written",
		"there are changes and --write was not given, which is how a CI job finds a manifest that was\n     not synced; or the manifest is invalid"))
	positional, exit, stop := app.parseInterleaved(fs, args)
	if stop {
		return exit
	}
	fail := func(r *refusal) int { return app.fail("sync", *asJSON, r) }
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
	p, r := openProject(path)
	if r != nil {
		return fail(r)
	}
	defer p.root.Close()
	ctx, cancel := interruptContext()
	defer cancel()
	plan, err := sync.NewPlan(ctx, p.data, sync.Options{Root: p.root, ManifestPath: p.name, Now: now(), Hashes: policy, Files: files})
	if err != nil {
		r, ds := syncRefusal(path, err)
		return app.failWith("sync", *asJSON, path, r, ds)
	}

	changes, ds := plan.Changes(), plan.Diagnostics()
	partial := diag.Has(ds, diag.FileChecksSkipped)
	// The changes found are true also when a limit left out some units, so
	// they are an answer. Writing them would leave a manifest that is in
	// part of today, and no change found says nothing.
	if partial && (*write || len(changes) == 0) {
		return app.failWith("sync", *asJSON, path, refuse(ExitUsage, string(diag.FileChecksSkipped),
			"%s: not every file was read, so the manifest was not synced", path), ds)
	}
	out := syncJSON{File: path, Verdict: verdictInSync, Changes: changes, Diagnostics: ds}
	exit = ExitOK
	if len(changes) > 0 {
		out.Diagnostics = append(p.signatureStale(*write), ds...)
		out.Verdict, exit = verdictChanges, ExitFindings
		if *write {
			changed, err := plan.Apply()
			if err != nil {
				r, ds := syncRefusal(path, err)
				return app.failWith("sync", *asJSON, path, r, ds)
			}
			if r := p.replaceManifest(changed); r != nil {
				return fail(r)
			}
			out.Verdict, exit = verdictWritten, ExitOK
		}
	}
	if *asJSON {
		if out.Changes == nil {
			out.Changes = []sync.Change{}
		}
		if out.Diagnostics == nil {
			out.Diagnostics = []diag.Diagnostic{}
		}
		if err := app.writeJSON(out, "  "); err != nil {
			return app.fail("sync", false, refuse(ExitUsage, CodeWriteFailed, "%v", err))
		}
		return exit
	}
	writeChanges(app.out(), path, changes)
	writeDiagnostics(app.out(), path, out.Diagnostics)
	switch out.Verdict {
	case verdictInSync:
		app.outf("%s: in sync, nothing to change\n", path)
	case verdictChanges:
		app.outf("%s: %s, not written; write with --write\n", path, plural(len(changes), "change"))
	case verdictWritten:
		app.outf("%s: %s written\n", path, plural(len(changes), "change"))
	}
	return exit
}
