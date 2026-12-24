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

const renderHelp = `Writes the trusted render of a manifest (SPEC 16): a validated version for agents.
It contains only the fields of the render schema, with every text checked, and
states for each unit whether its content may be loaded into standing context
(load_eligible). The render is deterministic and uses no LLM and no network.

The trust tier is evaluated from the signature envelope beside the manifest, the
allowlist and the origin:

  --allowlist  file with trusted public keys. The default is
               ~/.kcp/trusted-keys.yaml, if it exists. A file inside the directory
               of the manifest, or inside --root, is refused, because a repository
               must not define its own trusted keys. Other directories are not
               checked, so do not use a file from the same repository.
  --origin     location that the manifest was loaded from, such as
               github.com/acme/handbook or the URL of a git remote. Without it, the
               origin is unknown: a key with a scope cannot give the tier trusted,
               and no scope can require a signature.

Rollback protection: an outdated manifest with a valid signature still passes
verification. With --rollback-check, the command stores the version and the updated
date of the newest accepted signed manifest per origin, key and project, and
refuses an older one (rollback_suspected). The database is
~/.kcp/dkcp-trust-state.db, or the file in $DKCP_TRUST_STATE. That variable also
enables rollback protection, here and in "dkcp mcp". A signed manifest cannot be
checked without --origin, or if it has neither version nor updated; its tier is
then at most known. If the database cannot be read or written, the command fails.
A manifest counts as accepted if its signature and the trust rules accept it, also
with --check and if the render then exceeds a limit. If a publisher intentionally
reverted to an older manifest, --accept-rollback with the digest of that manifest
resets the stored version. That run requires --origin. "dkcp mcp" uses the same
database and can detect the origin from the checkout.

A manifest with the tier failed is refused: no render is written, and an existing
output file is not changed. A unit has load_eligible: true only if the tier is
trusted and none of these conditions applies:

  - a kind that cannot be loaded, or a deprecated or superseded unit
  - a content hash that does not match the content
  - outside the validity window, or a validity window without --as-of
  - sensitivity confidential or restricted without --sensitivity-max
  - a quarantined text
  - denied read access, or a required approval without --approved-unit
  - a processing restriction, such as no-external-llm. No flag overrides it
  - an included manifest without a verified manifest_hash

Every other unit is a pointer. The report of --json counts the pointers by reason.
With --sensitivity-max, units above the level are excluded.

If a manifest includes others, their units are part of the render. Included
manifests must be inside the directory of the manifest, or inside --root.

The content of a unit with a content_hash is read to verify the hash. If the units
exceed --max-hash-bytes or --max-hash-entries, no render is written and the exit
code is 2 (render_hash_budget_exceeded).

--usage-log records each render in the local usage database of "dkcp stats": time,
file name and digest of the manifest, origin, tier, four counters, and the path and
reason of each quarantined field. No text of the manifest is stored. A manifest
that is refused with the tier failed is also recorded. If the log cannot be
written, the command prints a warning and continues.

--check writes nothing and compares the render with a file, byte for byte. --json
prints a report instead of the render.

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
		Summary: "Write the trusted render of a manifest, a validated version for agents.",
		Usage:   "[--allowlist <file>] [--origin <origin>] [--as-of <date>] [--rollback-check] [--out <file> | --check <file>] [--json] [flags] [knowledge.yaml]",
		Run:     func(app *App, flags *flag.FlagSet, args []string) int { return runRender(app, now, flags, args) },
	}
}

func runRender(app *App, now func() time.Time, flags *flag.FlagSet, args []string) int {
	allowlistFile := flags.String("allowlist", "", "allowlist `file` with trusted public keys (default: ~/.kcp/trusted-keys.yaml, if it exists)")
	origin := flags.String("origin", "", "`origin` of the manifest, such as github.com/acme/handbook")
	asOf := flags.String("as-of", "", "evaluation `date` (YYYY-MM-DD) or RFC 3339 time for validity windows")
	sensitivity := flags.String("sensitivity-max", "", "exclude units above this sensitivity `level`: public, internal, confidential or restricted. Units with an unknown level are also excluded")
	hashes := flags.Bool("require-unit-hashes", false, "require a verified content_hash for load_eligible: true")
	var approved listFlag
	flags.Var(&approved, "approved-unit", "`id` of a unit that is approved for the agents that read this render; repeatable")
	rollback := flags.Bool("rollback-check", false, "enable rollback protection: refuse a signed manifest that is older than the newest accepted one (default: enabled if $"+truststate.EnvPath+" is set)")
	acceptRollback := flags.String("accept-rollback", "", "with rollback protection: accept the older manifest with this `digest` (sha256:<hex>) and store it as the newest")
	usageLog := flags.Bool("usage-log", false, "record the render in the usage database (default: enabled if $"+usage.EnvPath+" is set). The database is the file in $"+usage.EnvPath+", or ~/.kcp/usage.db")
	rootDir := flags.String("root", "", "root `directory` that contains the manifest and its included manifests (default: the directory of the manifest)")
	outFile := flags.String("out", "", "output `file` for the render (default: standard output)")
	checkFile := flags.String("check", "", "compare the render with this `file`; exit code 1 if it differs")
	asJSON := flags.Bool("json", false, "print a report as one JSON document instead of the render")
	budget, oneUnit := budgetFlags(flags, ""), maxFileFlag(flags, "")
	withHelp(flags, renderHelp+exitCodesHelp(
		"the render was written; with --check, the file matches the render",
		"the manifest is refused: its trust tier is failed, it cannot be parsed, or an include does not\n     match its manifest_hash; with --check also: the file differs"))
	positional, exit, stop := app.parseInterleaved(flags, args)
	if stop {
		return exit
	}
	fail := func(r *refusal) int { return app.fail("render", *asJSON, r) }
	set := setFlags(flags)

	path := defaultManifest
	switch {
	case len(positional) > 1:
		return fail(refuse(ExitUsage, CodeUsage, "at most one manifest is allowed, got %d", len(positional)))
	case len(positional) == 1:
		path = positional[0]
	}
	for _, name := range []string{"allowlist", "origin", "as-of", "sensitivity-max", "root", "out", "check", "accept-rollback"} {
		if set[name] && flags.Lookup(name).Value.String() == "" {
			return fail(refuse(ExitUsage, CodeUsage, "--%s is empty; set a value or omit the flag", name))
		}
	}
	switch {
	case set["out"] && set["check"]:
		return fail(refuse(ExitUsage, CodeUsage, "--out and --check are mutually exclusive"))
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
			return fail(refuse(ExitUsage, CodeUsage, "--accept-rollback requires --rollback-check"))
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
		return fail(refuse(ExitFindings, CodeRollbackAcceptMismatch, "%s has the digest %s, but --accept-rollback is %s", path, digest, accepted))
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
		return fail(refuse(ExitFindings, CodeManifestInvalid, "%s cannot be parsed as a manifest: %s", path, firstError(checked.diags)))
	}
	var warnings []renderWarning
	warn := func(code, format string, args ...any) {
		warnings = append(warnings, renderWarning{Code: code, Message: fmt.Sprintf(format, args...)})
	}
	if n := countSeverities(checked.diags).Error; n > 0 {
		warn(CodeManifestInvalid, "%s is invalid (%s); run \"dkcp validate\" for the diagnostics", path, plural(n, "error"))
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
			return fail(refuse(ExitUsage, string(truststate.CodeOf(err)), "%s: rollback protection failed: %v", path, err))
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
		app.outf("%s: differs from the render of %s; first difference in line %d [%s]\n", *checkFile, path, line, CodeRenderDiffers)
	case report.Verdict == verdictSame:
		app.outf("%s: matches the render of %s\n", *checkFile, path)
	case set["out"]:
		eligible := 0
		for _, u := range result.Units {
			if u.LoadEligible {
				eligible++
			}
		}
		app.outf("%s: rendered from %s, tier %s, %s, %d load-eligible, %s dropped, %s quarantined\n", *outFile, path, decision.Tier,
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
		app.warn("render", string(usage.CodeOf(err)), "the render was not recorded in the usage log: %v", err)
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
		return refuse(ExitFindings, string(e.Code), "%s is refused, no render was written: %s (%s)%s", path, d.Detail, strings.Join(reasons, ", "), advice)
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
				"the output file %s is inside the content of unit %s, which has a content_hash; writing it would invalidate the hash. Set another path with --out", out, unit)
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
	return "unknown error"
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
		return trust.Allowlist{}, "", refuse(ExitUsage, string(allowlist.InvalidCode()), "the allowlist %s is invalid: %s", file, firstError(ds))
	}
	return allowlist, filepath.Base(file), nil
}

// allowlistOutside refuses an allowlist in the directory of the manifest: whoever writes the manifest would then choose
// the keys it is judged with. file is the path as given, and real the same with its links resolved.
func allowlistOutside(file, real, root string) *refusal {
	for _, place := range []string{file, real} {
		if _, err := composed.Below(root, filepath.Dir(place)); err == nil {
			return refuse(ExitUsage, CodeAllowlistInManifestTree,
				"the allowlist %s is inside the directory of the manifest; store it outside the repository", file)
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
