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

const acceptHelp = `Accepts reviewed units. For each unit, the command removes the review marker
(x-dkcp-review) and sets validated to the current date (UTC). It also removes the
discovery block of an LLM draft; a discovery block that was edited stays, with a
notice. The updated date of the manifest is set. Nothing else changes.

Set the ids of the units, or --all for every unit with a review marker. A unit
without a marker can be accepted again.

Either all units are accepted or none. The command refuses an id that matches no
unit or more than one, a unit whose file is missing, and a unit whose content does
not match its declared hash, or its declared size if a file has no hash. After a
content change, run "dkcp sync --write" and review the content first. The manifest
is replaced in the same way as with "dkcp sync --write". Sign it again afterwards.

--hash limits the acceptance to the reviewed content. Set the digest that "dkcp
sync", "dkcp check" or "dkcp hash" printed. If the content now has another digest,
the unit is refused (accept_digest_mismatch).

With --json, the output is one JSON document:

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
		Summary: "Mark units as reviewed: remove the review marker and set the validated date.",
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
	path := fs.String("manifest", defaultManifest, "manifest `file`")
	all := fs.Bool("all", false, "accept every unit with a review marker")
	dryRun := fs.Bool("dry-run", false, "list the units without writing the manifest")
	asJSON := fs.Bool("json", false, "print one JSON document")
	hash := fs.String("hash", "", "expected `digest` of the content, such as sha256:0f3a...; the unit is refused on a mismatch")
	limits := limitFlags(fs)
	withHelp(fs, acceptHelp+exitCodesHelp(
		"the units were accepted, or --all found no unit with a review marker",
		"refused, nothing was written: an unknown unit id, content that does not match the manifest,\n     or an invalid manifest"))
	ids, exit, stop := app.parseInterleaved(fs, args)
	if stop {
		return exit
	}
	fail := func(r *refusal) int { return app.fail("accept", *asJSON, r) }
	switch {
	case len(ids) == 0 && !*all:
		return fail(refuse(ExitUsage, CodeUsage, "no unit id; set the ids of the units to accept, or --all for every unit with a review marker"))
	case len(ids) > 0 && *all:
		return fail(refuse(ExitUsage, CodeUsage, "unit ids and --all are mutually exclusive"))
	}
	var read integrity.Digest
	if setFlags(fs)["hash"] {
		if len(ids) != 1 {
			return fail(refuse(ExitUsage, CodeUsage, "--hash requires exactly one unit id"))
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
		app.outf("%s: nothing to accept, no unit has a review marker\n", *path)
	case verdictDryRun:
		app.outf("%s: %s to accept, not written (--dry-run)\n", *path, plural(len(out.Units), "unit"))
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
		return refuse(ExitUsage, string(diag.FileChecksSkipped), "%s: no unit was accepted, because some content was not read; %s", path, notReadHelp), e.Diagnostics
	}
	count := plural(problems, "problem")
	if diag.Has(e.Diagnostics, diag.DiagnosticsTruncated) {
		count = "more than " + count
	}
	return refuse(ExitFindings, string(diag.AcceptRefused), "%s: no unit was accepted (%s)", path, count), e.Diagnostics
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
