package cli

import (
	"flag"
	"regexp"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/sync"
)

func syncCommand() *Command { return newSyncCommand(time.Now) }

const syncHelp = `Compares the computed fields of a manifest with the files and updates them:
content_hash and hints (size_bytes, token_estimate, token_estimate_method) of each
unit, and the totals in the hints of the manifest. The updated date changes if
another field changes. No other field is changed, and all other bytes of the file
stay the same, including comments and line endings. A second run changes nothing.
The command uses no LLM. In a manifest with x-dkcp-computed: omit, it adds no field
and updates only those that are present.

Without --write, the command prints one line for each change and writes nothing:

  file: unit id: field: old value -> new value [reason]

A unit whose content does not match its declared hash, or its declared size if a
file has no hash, also gets the marker x-dkcp-review: changed. For each such unit,
the output has the digest of the content. After the review, pass the digest to
"dkcp accept --hash", which accepts only this content. The command never sets
validated; only "dkcp accept" does.

With --write, the manifest is replaced through a temporary file and a rename and
keeps its permission bits. Nothing is written if another process changed the file
in the meantime, if the file is read-only, or if it is a symbolic link to a file
outside its directory. A signature covers the bytes of the manifest, so sign it
again after a change. If a signature file exists, the command prints the warning
signature_stale.

With --json, the output is one JSON document:

  {"file": ..., "verdict": "in_sync", "changes", "written", "not_synced" or
   "written_in_part",
   "changes": [{"index", "unit", "field", "old", "new", "reason"}],
   "to_review": [{"unit", "content_hash"}],
   "diagnostics": [...]}

If a file was not read, because of a limit or a read error, the verdict is never
"in_sync". With --write, nothing is written and the exit code is 2
(file_checks_skipped).

Some incorrect fields cannot be updated: the hash of a file that does not exist, or
a line that cannot be edited exactly. The verdict is then "not_synced", or
"written_in_part" if other changes were written, and the exit code is 1.

`

// The verdicts of sync.
const (
	verdictInSync  = "in_sync"
	verdictChanges = "changes"
	verdictWritten = "written"
	// A field that is not true was left as it is.
	verdictNotSynced     = "not_synced"
	verdictWrittenInPart = "written_in_part"
)

// newSyncCommand returns the sync command with its clock, which gives the
// date of updated.
func newSyncCommand(now func() time.Time) *Command {
	return &Command{
		Name:    "sync",
		Summary: "Update the hashes, sizes and token estimates of a manifest.",
		Usage:   "[--write] [--hashes all|existing] [--json] [--max-dir-entries <n>] [--max-hash-bytes <n>] [--max-hash-entries <n>] [--max-file-bytes <n>] [--max-unit-entries <n>] [knowledge.yaml]",
		Run: func(app *App, fs *flag.FlagSet, args []string) int {
			return runSync(app, fs, args, now)
		},
	}
}

// syncJSON is the --json output of sync. The names and the order of its
// members are part of the command's contract.
type syncJSON struct {
	File string `json:"file"`
	// Verdict is "in_sync" or "written" (exit code 0), "changes" (exit code
	// 1: there are changes and --write was not given), or "not_synced" or
	// "written_in_part" (exit code 1: a field that is not true was left).
	Verdict string        `json:"verdict"`
	Changes []sync.Change `json:"changes"`
	// ToReview names the units whose content changed, each with the digest
	// of the content. "dkcp accept --hash" takes it.
	ToReview    []reviewJSON      `json:"to_review"`
	Diagnostics []diag.Diagnostic `json:"diagnostics"`
}

type reviewJSON struct {
	Unit        string `json:"unit"`
	ContentHash string `json:"content_hash"`
}

// toReview returns the units that the plan marks as changed.
func toReview(plan *sync.Plan) []reviewJSON {
	units := []reviewJSON{}
	for _, c := range plan.Changes() {
		if digest := plan.Digest(c.Index); c.Field == sync.ReviewField && !digest.IsZero() {
			units = append(units, reviewJSON{Unit: c.Unit, ContentHash: digest.String()})
		}
	}
	return units
}

// plainArgument matches a text that a shell passes on as it is, and that is
// not a flag.
var plainArgument = regexp.MustCompile(`^[A-Za-z0-9_./][A-Za-z0-9_./-]*$`)

// acceptLine returns the command that confirms the content of a unit. The
// id comes from the manifest and people copy the line into a shell, so an id
// or a path with any other character is not part of it.
func acceptLine(path string, r reviewJSON) string {
	command := "dkcp accept --hash " + r.ContentHash
	if path != defaultManifest {
		if !plainArgument.MatchString(path) {
			path = "<file>"
		}
		command += " --manifest " + path
	}
	if !plainArgument.MatchString(r.Unit) {
		return command + " <unit id>"
	}
	return command + " " + r.Unit
}

func runSync(app *App, fs *flag.FlagSet, args []string, now func() time.Time) int {
	write := fs.Bool("write", false, "write the changes to the manifest")
	hashes := hashesFlag(fs)
	asJSON := fs.Bool("json", false, "print one JSON document")
	limits := limitFlags(fs)
	withHelp(fs, syncHelp+exitCodesHelp(
		"the manifest is in sync, or the changes were written",
		"there are changes and --write is not set, an incorrect field cannot be updated, or the manifest\n     is invalid"))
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
	// What was found is true also when some files were not read, so it is an
	// answer. Writing it would leave a manifest that is in part of today,
	// and finding nothing says nothing.
	if !plan.Complete() && (*write || len(changes) == 0 && plan.Settled()) {
		return app.failWith("sync", *asJSON, path, refuse(ExitUsage, string(diag.FileChecksSkipped),
			"%s: the manifest was not synced, because some files were not read; %s", path, notReadHelp), ds)
	}
	out := syncJSON{File: path, Verdict: verdictInSync, Changes: changes, ToReview: toReview(plan), Diagnostics: ds}
	exit = ExitOK
	if !plan.Settled() {
		out.Verdict, exit = verdictNotSynced, ExitFindings
	}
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
			if !plan.Settled() {
				out.Verdict, exit = verdictWrittenInPart, ExitFindings
			}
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
	for _, r := range out.ToReview {
		app.outf("%s: unit %s: the content changed; review it, then run: %s\n", path, r.Unit, acceptLine(path, r))
	}
	switch out.Verdict {
	case verdictInSync:
		app.outf("%s: in sync\n", path)
	case verdictChanges:
		app.outf("%s: %s, not written; write with --write\n", path, plural(len(changes), "change"))
	case verdictWritten:
		app.outf("%s: %s written\n", path, plural(len(changes), "change"))
	case verdictNotSynced:
		app.outf("%s: not in sync: an incorrect field cannot be updated\n", path)
	case verdictWrittenInPart:
		app.outf("%s: %s written; not in sync: an incorrect field cannot be updated\n", path, plural(len(changes), "change"))
	}
	return exit
}
