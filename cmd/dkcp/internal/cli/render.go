package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/descoped/dkcp/cmd/dkcp/internal/composed"
	"github.com/descoped/dkcp/cmd/dkcp/internal/truststate"
	"github.com/descoped/dkcp/cmd/dkcp/internal/usage"
	"github.com/descoped/dkcp/compose"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/lint"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/render"
	"github.com/descoped/dkcp/temporal"
	"github.com/descoped/dkcp/trust"
	"github.com/descoped/dkcp/validate"
)

const renderHelp = `The render is what an agent reads in place of the manifest (SPEC §16): the
fields of the render schema and no others, every text checked, and for each
unit whether its content may be loaded into standing context. No model and
no network connection is used. The same files and flags give the same bytes.

The trust tier comes from the signature envelope beside the manifest, the
allowlist and the origin:

  --allowlist  your own list of trusted keys. The default is
               ~/.kcp/trusted-keys.yaml, when that file exists. A file inside
               the directory of the manifest, or inside --root, is refused:
               a repository cannot say who is trusted. Only these directories
               are looked at, so do not name a file from another place in the
               same repository.
  --origin     where the manifest was loaded from, as you know it, such as
               github.com/acme/handbook or the URL of a git remote. Without it
               the origin is unknown: no key with a scope gives the tier
               trusted, and no scope can demand a signature.

An older manifest with a valid signature still verifies. With --rollback-check
the command remembers the version and the updated date of the newest signed
manifest it accepted, for each origin, key and project, and refuses an older
one (rollback_suspected). The memory is ~/.kcp/dkcp-trust-state.db, or the file
that $DKCP_TRUST_STATE names; setting that variable turns the check on, here
and in dkcp mcp. A signed manifest without --origin, or without a version and a
date, cannot be checked and is not above the tier known. A state that cannot be
read or written stops the command. A manifest counts as accepted when its
signature and the trust rules accept it, also with --check, and when the render
then stops at a limit. When a publisher went back to an older
manifest on purpose, --accept-rollback with the digest of that manifest sets
the memory back to it. That run needs --origin; dkcp mcp, which can read the
origin from the checkout, uses the same memory.

At the tier failed nothing is rendered and no file is written; a file that
an earlier render wrote stays as it is. A unit has load_eligible: true only
in a trusted manifest, and only when nothing prevents it: its kind,
its content hash, its validity window, a successor, deprecated, a sensitivity
nobody cleared, a text held back for review, or its author: a unit that no
agent may read, that a person must approve first, or that has a processing
restriction such as no-external-llm. Any other unit is a pointer, and
the output counts the pointers by reason.

Without --as-of a unit with a validity window is a pointer, because the
render never reads the clock. Without --sensitivity-max a unit marked
confidential or restricted is a pointer; with it, a unit above the level is
left out as a whole. A unit that needs the approval of a person is a pointer
unless --approved-unit names it. No flag clears a processing restriction,
because nobody knows where a render will be read.

A manifest that includes others is rendered with their units. Each included
manifest must lie below the directory of the manifest, or below --root. A unit
of an include without a verified pin is a pointer.

The content of a unit with a content_hash is read to verify the hash. When the
units together need more than --max-hash-bytes or --max-hash-entries allow,
nothing is rendered, with render_hash_budget_exceeded and exit code 2.

With --usage-log each render is one row in the local usage database that
dkcp stats reads: when it ran, the name and the digest of the manifest, its
origin and tier, the four counters, and the place and the reason of each field
held back. No text of the manifest is stored. A manifest refused with the tier
failed is recorded too. A log that cannot be written gives a warning and
changes nothing else.

With --check nothing is written: the render is compared with a file, byte for
byte. With --json the command prints a report in place of the render.

`

// renderReport is the --json output of render.
type renderReport struct {
	// File is the manifest as named.
	File string `json:"file"`
	// Verdict is "rendered", or with --check "same" or "different".
	Verdict string `json:"verdict"`
	// Reason is the stable code for the verdict "different".
	Reason string `json:"reason,omitempty"`
	// Out is the file that was written, and Check the file that was compared.
	Out   string `json:"out,omitempty"`
	Check string `json:"check,omitempty"`
	// Trust is the decision the render rests on.
	Trust       renderTrust         `json:"trust"`
	Units       []render.Unit       `json:"units"`
	Pointers    []render.Count      `json:"pointers"`
	Dropped     []render.Drop       `json:"dropped"`
	Quarantined []render.Quarantine `json:"quarantined"`
	Stats       render.Stats        `json:"stats"`
	Warnings    []renderWarning     `json:"warnings"`
}

type renderTrust struct {
	Tier           string   `json:"tier"`
	Reasons        []string `json:"reasons"`
	Origin         string   `json:"origin"`
	OriginEvidence string   `json:"origin_evidence"`
	Pinned         bool     `json:"pinned"`
	// Rollback is the answer of the rollback check: off, not_checked, first_seen or not_older. An older manifest has
	// no report.
	Rollback string `json:"rollback"`
}

type renderWarning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

const (
	verdictRendered  = "rendered"
	verdictSame      = "same"
	verdictDifferent = "different"
)

func renderCommand() *Command { return newRenderCommand(time.Now) }

// newRenderCommand returns the render command with its clock, so that a test can fix "now". Only the usage log reads
// the clock; the render never does.
func newRenderCommand(now func() time.Time) *Command {
	return &Command{
		Name:    "render",
		Summary: "Write the trusted render of a manifest: a checked version for agents.",
		Usage:   "[--allowlist <file>] [--origin <origin>] [--as-of <date>] [--rollback-check] [--out <file> | --check <file>] [--json] [flags] [knowledge.yaml]",
		Run:     func(app *App, flags *flag.FlagSet, args []string) int { return runRender(app, now, flags, args) },
	}
}

func runRender(app *App, now func() time.Time, flags *flag.FlagSet, args []string) int {
	allowlistFile := flags.String("allowlist", "", "the allowlist `file` with the keys you trust (default: ~/.kcp/trusted-keys.yaml, when it exists)")
	origin := flags.String("origin", "", "the `origin` the manifest was loaded from")
	asOf := flags.String("as-of", "", "the `date` (YYYY-MM-DD) or RFC 3339 time that validity windows are judged at")
	sensitivity := flags.String("sensitivity-max", "", "leave out units above this `level`: public, internal, confidential or restricted. A unit whose level is not known is left out too")
	hashes := flags.Bool("require-unit-hashes", false, "make a verified content_hash a condition of load_eligible: true")
	var approved listFlag
	flags.Var(&approved, "approved-unit", "the `id` of a unit that a person approved for the agents that read this render; may be repeated")
	rollback := flags.Bool("rollback-check", false, "refuse a signed manifest that is older than one accepted before, and remember this one (default: on when $"+truststate.EnvPath+" is set)")
	acceptRollback := flags.String("accept-rollback", "", "with the rollback check: accept the manifest with this `digest` (sha256:<hex>) although it is older, and remember it as the newest")
	usageLog := flags.Bool("usage-log", false, "record the render in the local usage database that dkcp stats reads (default: on when $"+usage.EnvPath+" is set, which also names the file; else ~/.kcp/usage.db)")
	rootDir := flags.String("root", "", "the `directory` that holds the manifest and the manifests it includes (default: the directory of the manifest)")
	outFile := flags.String("out", "", "write the render to this `file` (default: standard output)")
	checkFile := flags.String("check", "", "compare the render with this `file` and exit with 1 when it differs")
	asJSON := flags.Bool("json", false, "print a report of the render as one JSON document, not the render")
	budget, oneUnit := budgetFlags(flags, ""), maxFileFlag(flags, "")
	withHelp(flags, renderHelp+exitCodesHelp(
		"the render was written; with --check, the file is the render",
		"the manifest is refused: its trust tier is failed, it cannot be read, or an include does not match its pin; with --check also: the file differs"))
	positional, exit, stop := app.parseInterleaved(flags, args)
	if stop {
		return exit
	}
	fail := func(r *refusal) int { return app.fail("render", *asJSON, r) }
	set := setFlags(flags)

	path := defaultManifest
	switch {
	case len(positional) > 1:
		return fail(refuse(ExitUsage, CodeUsage, "one manifest at most, got %d", len(positional)))
	case len(positional) == 1:
		path = positional[0]
	}
	for _, name := range []string{"allowlist", "origin", "as-of", "sensitivity-max", "root", "out", "check", "accept-rollback"} {
		if set[name] && flags.Lookup(name).Value.String() == "" {
			return fail(refuse(ExitUsage, CodeUsage, "--%s is empty", name))
		}
	}
	switch {
	case set["out"] && set["check"]:
		return fail(refuse(ExitUsage, CodeUsage, "--out and --check exclude each other"))
	case sameTarget(*outFile, path) || sameTarget(*outFile, path+".sig"):
		return fail(refuse(ExitUsage, CodeUsage, "--out names the manifest or its signature envelope"))
	case set["allowlist"] && sameTarget(*outFile, *allowlistFile):
		return fail(refuse(ExitUsage, CodeUsage, "--out names the allowlist"))
	}
	all, r := budget()
	if r != nil {
		return fail(r)
	}
	hasher, r := oneUnit()
	if r != nil {
		return fail(r)
	}
	checkRollback := *rollback || !set["rollback-check"] && truststate.Enabled()
	var accepted integrity.Digest
	if set["accept-rollback"] {
		if !checkRollback {
			return fail(refuse(ExitUsage, CodeUsage, "--accept-rollback needs --rollback-check"))
		}
		algorithm, value, _ := strings.Cut(*acceptRollback, ":")
		var err error
		if accepted, err = integrity.Parse(algorithm, value); err != nil {
			return fail(refuse(ExitUsage, integrityCode(err), "--accept-rollback %q is not a digest such as sha256:<64 hex digits>", *acceptRollback))
		}
	}
	var instant temporal.Bound
	if set["as-of"] {
		var err error
		if instant, err = temporal.ParseBound(*asOf); err != nil {
			return fail(refuse(ExitUsage, CodeTimeInvalid, "--as-of %q is neither a date (YYYY-MM-DD) nor an RFC 3339 time", *asOf))
		}
	}

	data, r := readManifest(path)
	if r != nil {
		return fail(r)
	}
	// The digest names the bytes that a person looked at. Without it the flag would accept whatever is there now.
	if digest := truststate.Digest(data); set["accept-rollback"] && accepted.String() != digest {
		return fail(refuse(ExitFindings, CodeRollbackAcceptMismatch, "%s has the digest %s and not the one of --accept-rollback, %s", path, digest, accepted))
	}
	root, name, r := openManifestRoot(path, *rootDir)
	if r != nil {
		return fail(r)
	}
	defer root.Close()
	allowlist, allowlistName, r := readAllowlist(*allowlistFile, root.Name())
	if r != nil {
		return fail(r)
	}

	// Without the time, because a render reads no clock.
	checked := checkManifest(data, validate.Options{})
	if checked.m == nil || !checked.ruled {
		return fail(refuse(ExitFindings, CodeManifestInvalid, "%s cannot be read as a manifest: %s", path, firstError(checked.diags)))
	}
	var warnings []renderWarning
	warn := func(code, format string, args ...any) {
		warnings = append(warnings, renderWarning{Code: code, Message: fmt.Sprintf(format, args...)})
	}
	if n := countSeverities(checked.diags).Error; n > 0 {
		warn(CodeManifestInvalid, "%s is invalid (%s); see dkcp validate", path, plural(n, "error"))
	}

	ctx, cancel := interruptContext()
	defer cancel()
	judged := trustInput(root, name, checked, allowlist, *origin)
	var decision trust.Decision
	if checkRollback {
		store, err := truststate.Default()
		var outcome truststate.Outcome
		if err == nil {
			outcome, err = store.Decide(ctx, root.Name(), judged, set["accept-rollback"])
		}
		if err != nil {
			return fail(refuse(ExitUsage, string(truststate.CodeOf(err)), "%s is not judged: %v", path, err))
		}
		if outcome.Created {
			warn(string(truststate.CodeCreated), "%s", outcome.CreatedText(store))
		}
		decision = outcome.Decision
	} else {
		decision = trust.Decide(judged)
	}
	for _, w := range decision.Warnings {
		warn(w.Code, "%s", w.Detail)
	}
	in := render.Input{Manifest: checked.m, Decision: decision, Root: root, ManifestPath: name, AllowlistName: allowlistName,
		Options: render.Options{AsOf: instant, SensitivityMax: *sensitivity, ApprovedUnits: approved, RequireUnitHashes: *hashes,
			Hasher: hasher, MaxHashBytes: all.MaxBytes, MaxHashEntries: all.MaxEntries}}
	if decision.ServingAllowed() && composed.Needed(checked.m) {
		in.Composition = composed.Compose(ctx, root, name, data)
		for _, d := range in.Composition.Diagnostics {
			if d.Severity == diag.SeverityWarning {
				warn(string(d.Code), "%s", d.Message)
			}
		}
	}
	if set["out"] {
		if r := outputTarget(*outFile, path, root.Name(), checked.m, in.Composition); r != nil {
			return fail(r)
		}
	}
	record := *usageLog || !set["usage-log"] && os.Getenv(usage.EnvPath) != ""
	result, err := render.Render(ctx, in)
	if err != nil {
		if record && decision.Tier == trust.TierFailed {
			defer recordRender(app, now(), name, data, decision, nil)
		}
		return fail(renderRefusal(path, data, decision, err))
	}

	report := renderReport{
		File: path, Verdict: verdictRendered, Out: *outFile, Check: *checkFile,
		Trust: renderTrust{Tier: string(decision.Tier), Reasons: []string{}, Origin: decision.Origin.Value,
			OriginEvidence: string(decision.Origin.Evidence), Pinned: decision.Pinned,
			Rollback: string(decision.Rollback)},
		Units: listOf(result.Units), Pointers: listOf(result.Pointers), Dropped: listOf(result.Dropped),
		Quarantined: listOf(result.Quarantined), Stats: result.Stats, Warnings: listOf(warnings),
	}
	for _, reason := range decision.Reasons {
		report.Trust.Reasons = append(report.Trust.Reasons, string(reason))
	}
	exit = ExitOK
	line := 0
	switch {
	case set["check"]:
		written, over, r := readBounded(*checkFile, render.DefaultMaxOutputBytes)
		if r != nil {
			return fail(r)
		}
		report.Verdict = verdictSame
		if over || !bytes.Equal(written, result.Output) {
			report.Verdict, report.Reason, exit = verdictDifferent, CodeRenderDiffers, ExitFindings
			line = firstDifference(written, result.Output)
		}
	case set["out"]:
		if r := writeAtomic(*outFile, result.Output, 0o644); r != nil {
			return fail(r)
		}
	}
	if record {
		// Deferred until after the output, so that a database that is slow or locked holds nothing back.
		defer recordRender(app, now(), name, data, decision, result)
	}
	if *asJSON {
		if err := app.writeJSON(report, "  "); err != nil {
			return app.fail("render", false, refuse(ExitUsage, CodeWriteFailed, "%v", err))
		}
		return exit
	}
	for _, w := range warnings {
		app.warn("render", w.Code, "%s", w.Message)
	}
	switch {
	case report.Verdict == verdictDifferent:
		app.outf("%s: not the render of %s; the first difference is in line %d [%s]\n", *checkFile, path, line, CodeRenderDiffers)
	case report.Verdict == verdictSame:
		app.outf("%s: the render of %s\n", *checkFile, path)
	case set["out"]:
		eligible := 0
		for _, u := range result.Units {
			if u.LoadEligible {
				eligible++
			}
		}
		app.outf("%s: rendered from %s, tier %s, %s, %d load eligible, %s dropped, %s quarantined\n", *outFile, path, decision.Tier,
			plural(len(result.Units), "unit"), eligible, plural(result.Stats.Dropped, "field"), plural(result.Stats.Quarantined, "field"))
	default:
		// The renderer wrote every value of the manifest in quotes and with escapes.
		// A render that was cut is a file that another program loads, so the write is checked.
		if _, err := app.outText().Write(result.Output); err != nil {
			return fail(refuse(ExitUsage, CodeWriteFailed, "%v", err))
		}
	}
	return exit
}

// trustInput is what the trust tier of the manifest at name in root is decided by: the bytes that were checked and the
// envelope beside it. origin is the value of an --origin flag.
func trustInput(root *os.Root, name string, c checked, allowlist trust.Allowlist, origin string) trust.Input {
	return trust.Input{
		Manifest: c.data, Envelope: trust.ReadEnvelope(root, filepath.FromSlash(name)), Allowlist: allowlist,
		Origin: originFlag(origin), Model: c.m,
	}
}

// recordRender writes one render to the usage log; result is nil for a manifest that was refused with the tier failed.
// The render is done by now, so whatever goes wrong here is a warning.
func recordRender(app *App, at time.Time, name string, data []byte, d trust.Decision, result *render.Result) {
	sum := sha256.Sum256(data)
	event := usage.RenderEvent{
		Time: at, SourcePath: path.Base(name), SourceSHA256: hex.EncodeToString(sum[:]), Tier: string(d.Tier), Pinned: d.Pinned,
		RendererVersion: render.Renderer, LintRules: lint.Version,
	}
	if d.Origin.Known() {
		event.Origin = d.Origin.Value
	}
	if result != nil {
		event.FieldsIn, event.FieldsRendered = int64(result.Stats.In), int64(result.Stats.Rendered)
		event.FieldsDropped, event.FieldsQuarantined = int64(result.Stats.Dropped), int64(result.Stats.Quarantined)
		for _, q := range result.Quarantined {
			event.Quarantined = append(event.Quarantined, usage.QuarantinedField{Path: q.Path, Reason: string(q.Reason), OriginalSHA256: q.OriginalSHA256})
		}
	}
	// Not the context of the render: an interrupt that ends the render must not lose the record of one that is done.
	// The busy timeout bounds the wait.
	ctx := context.Background()
	file, err := usage.DefaultPath()
	if err == nil {
		var log *usage.Log
		if log, err = usage.Open(ctx, usage.Config{Path: file, BusyTimeout: usageBusyTimeout, QueueSize: 1}); err == nil {
			err = errors.Join(log.RecordRender(ctx, event), log.Close())
		}
	}
	if err != nil {
		app.warn("render", string(usage.CodeOf(err)), "the render is not in the usage log: %v", err)
	}
}

// renderRefusal says why there is no render. A manifest that the trust rules, its pins or its own form refuse is the
// answer "no"; a limit, an option or an include that cannot be reached is no answer.
func renderRefusal(path string, data []byte, d trust.Decision, err error) *refusal {
	var e *render.Error
	if !errors.As(err, &e) {
		return refuse(ExitUsage, CodeWriteFailed, "%v", err)
	}
	switch e.Code {
	case diag.RenderTierFailed:
		reasons := make([]string, len(d.Reasons))
		for i, reason := range d.Reasons {
			reasons[i] = string(reason)
		}
		advice := truststate.Advice(d, data)
		if advice != "" {
			advice = ". " + advice
		}
		return refuse(ExitFindings, string(e.Code), "%s is refused and nothing is rendered: %s (%s)%s", path, d.Detail, strings.Join(reasons, ", "), advice)
	case diag.RenderHashBudgetExceeded:
		return refuse(ExitUsage, string(e.Code), "%s: %s; raise %s or %s", path, e.Detail, budgetFlag(integrity.LimitBytes), budgetFlag(integrity.LimitEntries))
	case diag.RenderManifestInvalid:
		return refuse(ExitFindings, string(e.Code), "%s: %s", path, e.Detail)
	case diag.RenderCompositionUnresolved:
		exit := ExitUsage
		for _, d := range diag.WithSeverity(e.Diagnostics, diag.SeverityError) {
			if composed.Forbids(string(d.Code)) {
				exit = ExitFindings
			}
		}
		return refuse(exit, string(e.Code), "%s: %s: %s", path, e.Detail, firstError(e.Diagnostics))
	}
	return refuse(ExitUsage, string(e.Code), "%s: %s", path, e.Detail)
}

// outputTarget refuses an output file whose writing would change what was rendered: an included manifest, or the
// content of a unit that declares a content_hash, in the manifest or in an included one.
func outputTarget(out, path, root string, m *manifest.Manifest, composition *compose.Result) *refusal {
	inUnit := func(path string, m *manifest.Manifest) *refusal {
		if unit, inside := hashedUnitAt(path, m, out); inside {
			return refuse(ExitUsage, CodeOutputInHashedUnit,
				"the output file %s is in the content of unit %s, which declares a content_hash: writing it would make that hash wrong; give another place with --out", out, unit)
		}
		return nil
	}
	if r := inUnit(path, m); r != nil {
		return r
	}
	if composition == nil {
		return nil
	}
	for _, source := range composition.Sources {
		if source.Entry || source.ID.Remote {
			continue
		}
		included := filepath.Join(root, filepath.FromSlash(source.ID.String()))
		if sameTarget(out, included) {
			return refuse(ExitUsage, CodeUsage, "--out names the included manifest %s", included)
		}
		if source.Manifest != nil {
			if r := inUnit(included, source.Manifest); r != nil {
				return r
			}
		}
	}
	return nil
}

// firstError returns the first error of a list with its code.
func firstError(ds []diag.Diagnostic) string {
	for _, d := range ds {
		if d.Severity == diag.SeverityError {
			return string(d.Code) + ": " + d.Message
		}
	}
	return "no reason is known"
}

// originFlag reads the --origin flag: the URL of a git remote or of a fetch, or an origin in its normal form. What
// the user states is asserted evidence. A value that is neither stays as it is, and the trust rules refuse it.
func originFlag(value string) trust.Origin {
	if value == "" {
		return trust.Origin{}
	}
	if o := trust.NormalizeOrigin(value); o != "" {
		value = o
	}
	return trust.Origin{Value: value, Evidence: trust.EvidenceAsserted}
}

// readAllowlist reads the consumer's allowlist. root is the directory of the manifest, which must not hold a file that
// was named with the flag: whoever writes the manifest would then choose the keys it is judged with. The default file is
// the consumer's own by its place.
func readAllowlist(file, root string) (trust.Allowlist, string, *refusal) {
	named := file != ""
	if !named {
		home, err := os.UserHomeDir()
		if err != nil {
			return trust.Allowlist{}, "", nil
		}
		file = filepath.Join(home, ".kcp", trust.AllowlistFileName)
		if _, err := os.Lstat(file); errors.Is(err, fs.ErrNotExist) {
			return trust.Allowlist{}, "", nil
		}
	} else {
		if _, err := os.Stat(file); err != nil {
			return trust.Allowlist{}, "", refuse(ExitUsage, CodeFileUnreadable, "%s: %v", file, underlying(err))
		}
		real, err := filepath.EvalSymlinks(file)
		if err != nil {
			return trust.Allowlist{}, "", refuse(ExitUsage, CodeFileUnreadable, "%s: %v", file, underlying(err))
		}
		if r := allowlistOutside(file, real, root); r != nil {
			return trust.Allowlist{}, "", r
		}
		file = real
	}
	dir, err := os.OpenRoot(filepath.Dir(file))
	if err != nil {
		return trust.Allowlist{}, "", refuse(ExitUsage, CodeFileUnreadable, "%s: %v", file, underlying(err))
	}
	defer dir.Close()
	allowlist, ds := trust.ReadAllowlist(dir, filepath.Base(file))
	if !allowlist.Valid() {
		return trust.Allowlist{}, "", refuse(ExitUsage, string(allowlist.InvalidCode()), "%s is refused: %s", file, firstError(ds))
	}
	return allowlist, filepath.Base(file), nil
}

// allowlistOutside refuses an allowlist in the directory of the manifest: whoever writes the manifest would then choose
// the keys it is judged with. file is the path as given, and real the same with its links resolved.
func allowlistOutside(file, real, root string) *refusal {
	for _, place := range []string{file, real} {
		if _, err := composed.Below(root, filepath.Dir(place)); err == nil {
			return refuse(ExitUsage, CodeAllowlistInManifestTree,
				"the allowlist %s is inside the directory of the manifest; keep it in a directory of your own", file)
		} else if !errors.Is(err, composed.ErrOutsideRoot) {
			return rootRefusal(err)
		}
	}
	return nil
}

// firstDifference returns the number of the first line that differs.
func firstDifference(a, b []byte) int {
	line := 1
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			break
		}
		if a[i] == '\n' {
			line++
		}
	}
	return line
}

// listOf gives an empty list for a nil one, which JSON would write as null.
func listOf[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
