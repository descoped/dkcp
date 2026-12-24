package cli

import (
	"flag"
	"regexp"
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

A unit whose content is not the content of its declared hash, or for a file
without one not of its declared size, is also marked x-dkcp-review: changed.
A line for each such unit gives the digest of the content: a person who has
read it passes that to "dkcp accept --hash", which then confirms this content
and no later one. validated is never written: it says that a person
confirmed the unit, and "dkcp accept" records that.

With --write the file is replaced through a temporary file and a rename, and
keeps its permission bits. Nothing is written when the file was changed by
something else in the meantime, when it is read-only, or when it is a
symbolic link to a file outside its directory. A signature covers the bytes
of the manifest, so it has to be made again after a change: the command warns
with the code signature_stale when there is a signature file.

With --json the output is one JSON document:

  {"file": ..., "verdict": "in_sync", "changes", "written", "not_synced" or
   "written_in_part",
   "changes": [{"index", "unit", "field", "old", "new", "reason"}],
   "to_review": [{"unit", "content_hash"}],
   "diagnostics": [...]}

A file that was not read, because of a limit or because it cannot be opened,
was not compared: "in_sync" is then never the verdict. With --write nothing
is written, and the exit code is 2 (file_checks_skipped).

A declared value that is not true can be one that the command must leave: the
hash of a file that does not exist, or a line that cannot be edited exactly.
The verdict is then "not_synced", or "written_in_part" when other changes were
written, and the exit code is 1.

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
		Summary: "Bring the hashes, sizes and token estimates of a manifest up to date.",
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
		"there is nothing to change, or the changes were written",
		"there are changes and --write was not given, which is how a CI job finds a manifest that was\n     not synced; or a field that is not true was left as it is; or the manifest is invalid"))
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
			"%s: not every file was read, so the manifest was not synced; %s", path, notReadHelp), ds)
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
		app.outf("%s: unit %s: the content changed; read it, then: %s\n", path, r.Unit, acceptLine(path, r))
	}
	switch out.Verdict {
	case verdictInSync:
		app.outf("%s: in sync, nothing to change\n", path)
	case verdictChanges:
		app.outf("%s: %s, not written; write with --write\n", path, plural(len(changes), "change"))
	case verdictWritten:
		app.outf("%s: %s written\n", path, plural(len(changes), "change"))
	case verdictNotSynced:
		app.outf("%s: not in sync: a field that is not true was left as it is\n", path)
	case verdictWrittenInPart:
		app.outf("%s: %s written; not in sync: a field that is not true was left as it is\n", path, plural(len(changes), "change"))
	}
	return exit
}
