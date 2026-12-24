package cli

import (
	"errors"
	"flag"
	"strings"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/sync"
)

func acceptCommand() *Command { return newAcceptCommand(time.Now) }

const acceptHelp = `The command records that a person read a unit and its fields and confirms
them. For each unit named, it removes the review marker (x-dkcp-review), and
with it the discovery block "a model drafted this" that dkcp added, and sets
validated to the date of today (UTC). A discovery block that somebody changed
is not that block any more: it stays, with a notice. No other unit is
touched, and no other line but updated.

The units are named, or --all takes every unit that has a review marker and
lists them. Nothing is accepted without one of the two. A unit without a
marker may be named: it is confirmed again. --dry-run lists the units and
writes nothing.

All units are accepted or none is. The command refuses an id that no unit
has, an id that more than one unit has, and a unit whose content is not the
content of its declared hash, or for a file without one not of its declared
size: run "dkcp sync --write" and read it first. The file is written as "dkcp
sync --write" writes it, and a signature has to be made again.

The command cannot see which version of a file was read. --hash says it: with
one unit and the digest that "dkcp sync", "dkcp check" or "dkcp hash" showed
when it was read, the unit is refused if its content is another one now
(accept_digest_mismatch).

With --json the output is one JSON document:

  {"file": ..., "verdict": "accepted", "nothing_to_accept" or "dry_run",
   "units": [{"id", "path", "intent", "marker"}],
   "changes": [{"index", "unit", "field", "old", "new", "reason"}],
   "diagnostics": [...]}

`

// The verdicts of accept.
const (
	verdictAccepted        = "accepted"
	verdictNothingToAccept = "nothing_to_accept"
	verdictDryRun          = "dry_run"
)

// newAcceptCommand returns the accept command with its clock, which gives
// the date of validated.
func newAcceptCommand(now func() time.Time) *Command {
	return &Command{
		Name:    "accept",
		Summary: "Record that units were reviewed: remove the review marker and set the validated date.",
		Usage:   "[--manifest <file>] [--dry-run] [--json] <unit id>...\n       dkcp accept --hash <algorithm:hex> [--manifest <file>] [--dry-run] [--json] <unit id>\n       dkcp accept --all [--manifest <file>] [--dry-run] [--json]",
		Run: func(app *App, fs *flag.FlagSet, args []string) int {
			return runAccept(app, fs, args, now)
		},
	}
}

// acceptedUnit is one unit that was accepted, with what a person sees of it.
type acceptedUnit struct {
	ID     string `json:"id"`
	Path   string `json:"path"`
	Intent string `json:"intent"`
	// Marker is the review marker the unit had, or "".
	Marker string `json:"marker"`
}

// acceptJSON is the --json output of accept. The names and the order of its
// members are part of the command's contract.
type acceptJSON struct {
	File string `json:"file"`
	// Verdict is "accepted", "nothing_to_accept" or "dry_run", all with exit
	// code 0.
	Verdict     string            `json:"verdict"`
	Units       []acceptedUnit    `json:"units"`
	Changes     []sync.Change     `json:"changes"`
	Diagnostics []diag.Diagnostic `json:"diagnostics"`
}

func runAccept(app *App, fs *flag.FlagSet, args []string, now func() time.Time) int {
	path := fs.String("manifest", defaultManifest, "the manifest `file`")
	all := fs.Bool("all", false, "accept every unit with a review marker")
	dryRun := fs.Bool("dry-run", false, "list the units and write nothing")
	asJSON := fs.Bool("json", false, "print one JSON document")
	hash := fs.String("hash", "", "the `digest` of the content that was read, such as sha256:0f3a...; the unit is refused when its content is another one now")
	limits := limitFlags(fs)
	withHelp(fs, acceptHelp+exitCodesHelp(
		"the units were accepted, or --all found none with a marker",
		"refused, and nothing was written: a unit does not exist, or its content is not what the\n     manifest declares; or the manifest is invalid"))
	ids, exit, stop := app.parseInterleaved(fs, args)
	if stop {
		return exit
	}
	fail := func(r *refusal) int { return app.fail("accept", *asJSON, r) }
	switch {
	case len(ids) == 0 && !*all:
		return fail(refuse(ExitUsage, CodeUsage, "name the units to accept, or give --all for every unit with a review marker"))
	case len(ids) > 0 && *all:
		return fail(refuse(ExitUsage, CodeUsage, "give units or --all, not both"))
	}
	var read integrity.Digest
	if setFlags(fs)["hash"] {
		if len(ids) != 1 {
			return fail(refuse(ExitUsage, CodeUsage, "--hash is the digest of the content of one unit; name that unit"))
		}
		algorithm, value, _ := strings.Cut(*hash, ":")
		var err error
		if read, err = integrity.Parse(algorithm, value); err != nil {
			return fail(refuse(ExitUsage, integrityCode(err), "--hash %q is not a digest such as sha256:<64 hex digits>", *hash))
		}
	}
	files, r := limits()
	if r != nil {
		return fail(r)
	}
	p, r := openProject(*path)
	if r != nil {
		return fail(r)
	}
	defer p.root.Close()
	ctx, cancel := interruptContext()
	defer cancel()
	plan, err := sync.NewAcceptance(ctx, p.data, sync.AcceptOptions{
		Root: p.root, ManifestPath: p.name, Now: now(), Units: ids, All: *all, Digest: read, Files: files,
	})
	if err != nil {
		r, ds := acceptRefusal(*path, err)
		return app.failWith("accept", *asJSON, *path, r, ds)
	}

	changes := plan.Changes()
	out := acceptJSON{File: *path, Verdict: verdictNothingToAccept, Units: acceptedUnits(p.data, ids, *all), Changes: changes, Diagnostics: plan.Diagnostics()}
	switch {
	case len(out.Units) == 0:
	case *dryRun:
		out.Verdict = verdictDryRun
	default:
		out.Verdict = verdictAccepted
	}
	if len(changes) > 0 {
		out.Diagnostics = append(out.Diagnostics, p.signatureStale(!*dryRun)...)
		if !*dryRun {
			changed, err := plan.Apply()
			if err != nil {
				r, ds := syncRefusal(*path, err)
				return app.failWith("accept", *asJSON, *path, r, ds)
			}
			if r := p.replaceManifest(changed); r != nil {
				return fail(r)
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
			return app.fail("accept", false, refuse(ExitUsage, CodeWriteFailed, "%v", err))
		}
		return ExitOK
	}
	for _, u := range out.Units {
		marker := u.Marker
		if marker == "" {
			marker = "no marker"
		}
		app.outf("%s: unit %s (%s, %s): %s\n", *path, u.ID, u.Path, marker, u.Intent)
	}
	writeDiagnostics(app.out(), *path, out.Diagnostics)
	switch out.Verdict {
	case verdictNothingToAccept:
		app.outf("%s: no unit has a review marker, nothing to accept\n", *path)
	case verdictDryRun:
		app.outf("%s: %s to accept, not written because of --dry-run\n", *path, plural(len(out.Units), "unit"))
	default:
		app.outf("%s: %s accepted\n", *path, plural(len(out.Units), "unit"))
	}
	return ExitOK
}

// acceptRefusal gives an error of sync.NewAcceptance its exit code. That
// content was not read is no answer; every other refusal is a "no", whatever
// else was not read.
func acceptRefusal(path string, err error) (*refusal, []diag.Diagnostic) {
	var e *sync.Error
	if !errors.As(err, &e) || e.Code != diag.AcceptRefused {
		return syncRefusal(path, err)
	}
	problems, skipped := 0, 0
	for _, d := range e.Diagnostics {
		switch d.Code {
		case diag.DiagnosticsTruncated:
		case diag.FileChecksSkipped:
			skipped++
			problems++
		default:
			problems++
		}
	}
	if problems == skipped {
		return refuse(ExitUsage, string(diag.FileChecksSkipped), "%s: not every unit was read, so none was accepted; %s", path, notReadHelp), e.Diagnostics
	}
	count := plural(problems, "problem")
	if diag.Has(e.Diagnostics, diag.DiagnosticsTruncated) {
		count = "more than " + count
	}
	return refuse(ExitFindings, string(diag.AcceptRefused), "%s: %s, so no unit was accepted", path, count), e.Diagnostics
}

// acceptedUnits lists the units a run accepts, in declaration order. It
// follows the choice of sync.NewAcceptance, which has refused every id that
// does not name one unit.
func acceptedUnits(data []byte, ids []string, all bool) []acceptedUnit {
	out := []acceptedUnit{}
	m, _ := manifest.Parse(data, document.Limits{})
	if m == nil {
		return out
	}
	named := make(map[string]bool, len(ids))
	for _, id := range ids {
		named[id] = true
	}
	units := m.Units.Value()
	for i := range units {
		u := &units[i]
		marker, marked := sync.Marker(u)
		if named[u.ID.Value()] || all && marked {
			out = append(out, acceptedUnit{ID: u.ID.Value(), Path: u.Path.Value(), Intent: strings.TrimSpace(u.Intent.Value()), Marker: marker})
		}
	}
	return out
}
