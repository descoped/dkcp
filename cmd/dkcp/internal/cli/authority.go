package cli

import (
	"flag"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/descoped/dkcp/authority"
	"github.com/descoped/dkcp/cmd/dkcp/internal/composed"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/governance"
	"github.com/descoped/dkcp/validate"
)

func authorityCommand() *Command { return newAuthorityCommand(time.Now) }

// enactsNothing is said in the help and in both forms of the output: a
// report of a permission is easily read as the permission itself.
const enactsNothing = "dkcp enacts nothing and grants nothing: this is what the manifest declares, and a runtime decides"

const authorityHelp = `The command reports what a manifest lets an agent do with each governed unit.
dkcp enacts nothing and grants nothing. It says what the manifest declares;
a runtime decides, and must enforce the bounds itself.

A unit is governed when it is a skill or a playbook, or writes
authority_level, authority, action_scope, load_eligible or steps. The other
units are counted: the root grant_ceiling and the root authority hold for
them too. The root authority of an included manifest counts as written on
its units. --unit reports on any unit; it may be repeated.

For each unit the report has:

  level          the effective authority level (SPEC 3.13): the lowest of the
                 unit's own authority_level and every source of the root
                 grant_ceiling. "unconstrained" means that nothing sets a
                 ceiling, which is not a grant. "none" means that a
                 declaration is in error, so there is no authority
  bound by       what holds the level down: its own level, the root
                 grant_ceiling, or both. The sources of the root
                 grant_ceiling that do are named once, at the top
  permissions    for each standard action the value the authority block gives
                 it, the cap of the level, and the lower of the two (SPEC 4.17)
  load_eligible  for a skill and a playbook: whether the declarations allow
                 enacting it, and if not, why. An error that takes the
                 authority away is a reason
  allowed,       the action_scope and its deny lists. A prohibition is final:
  prohibited     no grant and no approval lifts it

A task type, an agent or a playbook step can lower a level further; none can
raise it. The report does not include them.

A field that is written and cannot be read is never taken for a field that
is not there: it takes authority away, and the report names it. A field
under a misspelled name cannot be seen this way. It is ignored, as the
specification demands, and reported on standard error as near_miss_field.

The command makes no trust decision and does not look at the signature of
the manifest.

A manifest that includes others is composed first (SPEC 3.11), and the report
is on the composed manifest; "included from" names the manifest that declares
a unit. An include is read from the directory of the manifest, or from the
one --root names, and never from outside it. The load_eligible of an included
skill or playbook does not count (unit_include_grant), and no step can use
it. When the composition fails there is no report. The exit code is then 1
when the manifests themselves rule it out (a wrong manifest_hash, a cycle, a
composed manifest that is invalid), and 2 when it could not be read.

Errors and warnings of "dkcp validate" about the manifest are printed on
standard error. With --json they are in the one document:

  {"file", "verdict": "ok" or "withheld", "notice", "scale": [...],
   "ceiling_binding": [source ids],
   "units": [{"index", "id", "kind", "included_from", "declared_level",
     "status", "level",
     "binding": ["subject", "grant_ceiling"], "reasons": [...],
     "permissions": [{"action", "declared", "written", "cap", "effective"}],
     "eligible", "refusals": [...], "allow", "deny", "spend",
     "steps", "inline_steps",
     "diagnostics": [{"code", "severity", "step", "subject"}]}],
   "units_not_governed", "findings": [{"code", "severity", "kind", "id",
   "subject"}], "diagnostics": [...]}

A level that is repeated for a unit, and the id and the subject of a finding
or a diagnostic, are cut after 120 bytes and then end in "...".

`

// authorityReport is the --json output of authority.
type authorityReport struct {
	// File is the manifest as named.
	File string `json:"file"`
	// Verdict is "ok" (exit code 0), or "withheld" (exit code 1): an error
	// in the manifest took authority away.
	Verdict string `json:"verdict"`
	// Notice says that dkcp enacts nothing.
	Notice string `json:"notice"`
	// Scale is the authority_level_scale, lowest level first. It is empty
	// when the manifest declares none that can be used.
	Scale []string `json:"scale"`
	// CeilingBinding are the ids of the sources that hold the root
	// grant_ceiling down, or that cannot be read. They bind each unit whose
	// Binding has "grant_ceiling".
	CeilingBinding []string `json:"ceiling_binding"`
	// Units are the reported units in the order of the manifest, and
	// UnitsNotGoverned the number left out because they say nothing about
	// authority. It is 0 with --unit.
	Units            []authorityUnit `json:"units"`
	UnitsNotGoverned int             `json:"units_not_governed"`
	// Findings are about the authority declarations of the whole manifest.
	Findings []authorityFinding `json:"findings"`
	// Diagnostics are the errors and warnings of validation.
	Diagnostics []diag.Diagnostic `json:"diagnostics"`
}

type authorityUnit struct {
	// Index is the position in units, which tells apart units with one id.
	// With a composition it is the position in the composed manifest.
	Index int    `json:"index"`
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	// IncludedFrom is the manifest that declares the unit, relative to the
	// directory of the reported one. It is left out for a unit of its own.
	IncludedFrom string `json:"included_from,omitempty"`
	// DeclaredLevel is the unit's own authority_level, null when it has none
	// and "" when it cannot be read.
	DeclaredLevel *string `json:"declared_level"`
	// Status is "level", "none" or "unconstrained", and Level the effective
	// level when it is "level", cut as every repeated value.
	Status string `json:"status"`
	Level  string `json:"level,omitempty"`
	// Binding says what holds the level, or cannot be read: "subject" for
	// the unit's own level, "grant_ceiling" for the root block, whose
	// sources are in the ceiling_binding of the document.
	Binding []governance.Origin `json:"binding"`
	// Reasons are the codes of the errors behind the status "none".
	Reasons     []governance.Code     `json:"reasons"`
	Permissions []authorityPermission `json:"permissions"`
	// Eligible says whether the declarations allow enacting a skill or a
	// playbook, and Refusals why not. Eligible is null for another kind.
	Eligible *bool             `json:"eligible"`
	Refusals []governance.Code `json:"refusals"`
	// Allow and Deny are the action_scope, null when the unit has none.
	Allow *authorityTokens `json:"allow"`
	Deny  *authorityTokens `json:"deny"`
	Spend *authoritySpend  `json:"spend"`
	// Steps and InlineSteps count the steps, and those that name no unit.
	Steps       int `json:"steps"`
	InlineSteps int `json:"inline_steps"`
	// StepsUnreadable is set when steps is written and is not a list.
	StepsUnreadable bool                  `json:"steps_unreadable,omitempty"`
	Diagnostics     []authorityDiagnostic `json:"diagnostics"`
}

type authorityPermission struct {
	Action string `json:"action"`
	// Declared is the value of the authority block after the defaults of
	// SPEC §4.17, and Written whether the block names the action.
	Declared governance.Permission `json:"declared"`
	Written  bool                  `json:"written"`
	// Cap is the most the level allows, Effective the lower of the two.
	Cap       governance.Permission `json:"cap"`
	Effective governance.Permission `json:"effective"`
}

type authorityTokens struct {
	Tools        []string `json:"tools"`
	Paths        []string `json:"paths"`
	Capabilities []string `json:"capabilities"`
	// Unreadable names the lists that could not be read in full. Every
	// attempt on one is refused.
	Unreadable []governance.Dimension `json:"unreadable"`
}

type authoritySpend struct {
	// MaxSpend is null when it is not declared or cannot be used, and then
	// every purchase is held.
	MaxSpend       *float64 `json:"max_spend"`
	Currency       string   `json:"currency"`
	AllowedVendors []string `json:"allowed_vendors"`
}

type authorityDiagnostic struct {
	Code     governance.Code     `json:"code"`
	Severity governance.Severity `json:"severity"`
	// Step is the index of the step, null for a finding on the unit.
	Step    *int   `json:"step"`
	Subject string `json:"subject"`
}

type authorityFinding struct {
	Code     governance.Code     `json:"code"`
	Severity governance.Severity `json:"severity"`
	// Kind and ID name the unit, task type or agent; both are "" for the
	// scale and the root grant_ceiling.
	Kind    governance.RefKind `json:"kind"`
	ID      string             `json:"id"`
	Subject string             `json:"subject"`
}

// The verdicts of authority.
const (
	verdictOK       = "ok"
	verdictWithheld = "withheld"
)

// newAuthorityCommand returns the authority command with its clock, so that a
// test can fix "now". The clock is only for the diagnostics of validation; no
// rule of authority reads a time.
func newAuthorityCommand(now func() time.Time) *Command {
	return &Command{
		Name:    "authority",
		Summary: "Report what a manifest lets an agent do with each governed unit. It enacts nothing.",
		Usage:   "[--unit <id>]... [--root <directory>] [--json] [--now <time>] [knowledge.yaml]",
		Run: func(app *App, fs *flag.FlagSet, args []string) int {
			return runAuthority(app, fs, args, now)
		},
	}
}

func runAuthority(app *App, flags *flag.FlagSet, args []string, now func() time.Time) int {
	var ids listFlag
	flags.Var(&ids, "unit", "report on the unit with this `id`, governed or not; may be repeated (default: every governed unit)")
	rootDir := flags.String("root", "", "the `directory` that holds the manifest and the manifests it includes (default: the directory of the manifest)")
	asJSON := flags.Bool("json", false, "print one JSON document")
	nowFlag := flags.String("now", "", "the `time` the diagnostics on validity windows are judged against, in RFC 3339 (2026-12-01T08:00:00Z); default: the current time. No authority depends on it")
	withHelp(flags, authorityHelp+exitCodesHelp(
		"no declaration is in error, however little it grants",
		"an error took authority away: the manifest is invalid, or a declaration about authority cannot be read or resolved; or no unit has the id given with --unit"))
	positional, exit, stop := app.parseInterleaved(flags, args)
	if stop {
		return exit
	}
	fail := func(r *refusal) int { return app.fail("authority", *asJSON, r) }
	path := defaultManifest
	switch {
	case len(positional) > 1:
		return fail(refuse(ExitUsage, CodeUsage, "one manifest at most, got %d; name a unit with --unit", len(positional)))
	case len(positional) == 1:
		path = positional[0]
	}
	switch {
	case slices.Contains(ids, ""):
		return fail(refuse(ExitUsage, CodeUsage, "--unit is empty"))
	case setFlags(flags)["root"] && *rootDir == "":
		return fail(refuse(ExitUsage, CodeUsage, "--root is empty; leave it out for the directory of the manifest"))
	case setFlags(flags)["now"] && *nowFlag == "":
		return fail(refuse(ExitUsage, CodeUsage, "--now is empty; leave it out to judge by the current time"))
	}
	at, r := evaluationTime(now, *nowFlag)
	if r != nil {
		return fail(r)
	}
	data, r := readManifest(path)
	if r != nil {
		return fail(r)
	}
	c := checkManifest(data, validate.Options{Now: at})
	if c.m == nil {
		return fail(refuse(ExitFindings, CodeManifestInvalid, "%s cannot be read as a manifest: %s", path, firstError(c.diags)))
	}

	report := authorityReport{
		File: path, Verdict: verdictOK, Notice: enactsNothing,
		Units: []authorityUnit{}, Findings: []authorityFinding{}, Diagnostics: []diag.Diagnostic{},
	}
	for _, d := range c.diags {
		if d.Severity != diag.SeverityInfo {
			report.Diagnostics = append(report.Diagnostics, d)
		}
	}
	m, includedFrom := c.m, func(int) string { return "" }
	if composed.Needed(m) || *rootDir != "" {
		root, name, r := openManifestRoot(path, *rootDir)
		if r != nil {
			return fail(r)
		}
		defer root.Close()
		if composed.Needed(m) {
			ctx, cancel := interruptContext()
			defer cancel()
			resolved, failed := composed.Resolve(ctx, root, name, data, at)
			if failed != nil {
				exit := ExitUsage
				if failed.Code == composed.CodeInvalid || composed.Forbids(failed.Code) {
					exit = ExitFindings
				}
				return fail(refuse(exit, failed.Code, "the composition of %s cannot be used, so there is no report: %s", path, failed.Message))
			}
			m, includedFrom = resolved.Manifest, resolved.IncludedFrom
			report.Diagnostics = append(report.Diagnostics, resolved.Warnings()...)
		}
	}

	reading := authority.ReadComposed(m, func(i int) bool { return includedFrom(i) != "" })
	report.Scale, report.CeilingBinding = listOf(reading.Checked().Scale().Levels()), listOf(reading.CeilingBinding())
	withheld := c.invalid()
	for _, f := range reading.Findings() {
		withheld = withheld || f.Severity == governance.SeverityError
		report.Findings = append(report.Findings, authorityFinding{Code: f.Code, Severity: f.Severity, Kind: f.Entity.Kind, ID: repeated(f.Entity.ID), Subject: repeated(f.Subject)})
	}
	units := m.Units.Value()
	// The composition writes the root defaults of a manifest, authority among
	// them, onto its units. The manifest's own units are judged as written:
	// its root blocks are not a reason to list them. Those of an included
	// manifest are, because they are not the ones the reader sees at the root.
	written := map[string]bool{}
	for i := range c.m.Units.Value() {
		u := &c.m.Units.Value()[i]
		written[u.ID.Value()] = written[u.ID.Value()] || authority.Governs(u)
	}
	governs := func(i int) bool {
		if includedFrom(i) == "" {
			return written[units[i].ID.Value()]
		}
		return authority.Governs(&units[i])
	}
	found := map[string]bool{}
	var details []authority.UnitReport
	for i := range units {
		id := units[i].ID.Value()
		found[id] = true
		switch {
		case len(ids) > 0 && !slices.Contains(ids, id):
			continue
		case len(ids) == 0 && !governs(i):
			report.UnitsNotGoverned++
			continue
		}
		u := reading.Unit(i)
		withheld = withheld || u.Denied()
		details = append(details, u)
		one := authorityUnitOf(u)
		one.IncludedFrom = includedFrom(i)
		report.Units = append(report.Units, one)
	}
	for _, id := range ids {
		if !found[id] {
			return fail(refuse(ExitFindings, CodeUnitUnknown, "%s has no unit %q", path, id))
		}
	}
	exit = ExitOK
	if withheld {
		report.Verdict, exit = verdictWithheld, ExitFindings
	}
	if *asJSON {
		if err := app.writeJSON(report, "  "); err != nil {
			return app.fail("authority", false, refuse(ExitUsage, CodeWriteFailed, "%v", err))
		}
		return exit
	}
	writeDiagnostics(app.err(), path, report.Diagnostics)
	writeAuthority(app, report, details, reading.Checked().Scale(), c.invalid())
	return exit
}

// repeated cuts a value of the manifest that the report says once for each
// unit or finding. The manifest writes it once, so without the cut a small
// file with one long value would give a report of any size.
func repeated(value string) string { return diag.Clip(value, diag.MaxValueLength) }

// authorityUnitOf gives the report on a unit its JSON form.
func authorityUnitOf(u authority.UnitReport) authorityUnit {
	out := authorityUnit{
		Index: u.Index, ID: u.ID, Kind: u.Kind, Status: string(u.Status), Level: repeated(u.Level),
		Binding: listOf(u.BoundBy), Reasons: listOf(u.Reasons), Refusals: listOf(u.Refusals),
		Steps: u.Steps, InlineSteps: u.InlineSteps, StepsUnreadable: u.StepsUnreadable, Diagnostics: []authorityDiagnostic{},
	}
	if u.Declared.Set {
		out.DeclaredLevel = &u.Declared.Name
	}
	for _, a := range u.Actions {
		out.Permissions = append(out.Permissions, authorityPermission{Action: a.Name, Declared: a.Declared, Written: a.Written, Cap: a.Cap, Effective: a.Effective})
	}
	if u.Governed {
		eligible := len(u.Refusals) == 0
		out.Eligible = &eligible
	}
	if u.Scope != nil {
		tokens := func(t governance.Tokens) *authorityTokens {
			return &authorityTokens{Tools: listOf(t.Tools), Paths: listOf(t.Paths), Capabilities: listOf(t.Capabilities), Unreadable: listOf(t.Unreadable)}
		}
		out.Allow, out.Deny = tokens(u.Scope.Allow), tokens(u.Scope.Deny)
	}
	if u.Spend != nil {
		out.Spend = &authoritySpend{Currency: u.Spend.Currency, AllowedVendors: listOf(u.Spend.AllowedVendors)}
		if limit, ok := u.SpendLimit(); ok {
			out.Spend.MaxSpend = &limit
		}
	}
	for _, d := range u.Diagnostics {
		one := authorityDiagnostic{Code: d.Code, Severity: d.Severity, Subject: repeated(d.Subject)}
		if d.Step >= 0 {
			one.Step = &d.Step
		}
		out.Diagnostics = append(out.Diagnostics, one)
	}
	return out
}

// writeAuthority prints the report for a person.
func writeAuthority(app *App, report authorityReport, details []authority.UnitReport, scale governance.Scale, invalid bool) {
	app.outf("%s: %s reported", report.File, plural(len(report.Units), "unit"))
	if report.UnitsNotGoverned > 0 {
		app.outf(", %d not governed and left out", report.UnitsNotGoverned)
	}
	app.outf("\n%s\n", trusted(enactsNothing))
	switch {
	case scale.Usable():
		app.outf("scale: %s\n", strings.Join(report.Scale, " < "))
	default:
		app.outf("scale: no level is known [%s]\n", scale.Problem())
	}
	if len(report.CeilingBinding) > 0 {
		app.outf("root grant_ceiling bound by: %s\n", quotedList(report.CeilingBinding))
	}
	if invalid {
		app.outf("the manifest is invalid; a consumer that refuses it gives no unit any authority [%s]\n", CodeManifestInvalid)
	}
	for _, f := range report.Findings {
		app.outf("%s %s", f.Severity, f.Code)
		if f.Subject != "" && f.Subject != f.ID {
			app.outf(": %s", f.Subject)
		}
		if f.Kind != "" {
			app.outf(" (%s %s)", f.Kind, f.ID)
		}
		app.outf("\n")
	}
	for i, u := range details {
		writeAuthorityUnit(app, u, report.Units[i].IncludedFrom)
	}
}

func writeAuthorityUnit(app *App, u authority.UnitReport, includedFrom string) {
	name, kind := u.ID, u.Kind
	if name == "" {
		name = fmt.Sprintf("units[%d]", u.Index)
	}
	if kind == "" {
		kind = "kind unreadable"
	}
	app.outf("\n%s (%s)\n", name, kind)
	field := func(name, value string) { app.outf("  %-15s %s\n", trusted(name+":"), value) }

	if includedFrom != "" {
		field("included from", includedFrom)
	}
	level := repeated(u.Level)
	switch u.Status {
	case governance.StatusUnconstrained:
		level = "unconstrained: nothing sets a ceiling, which is not a grant"
	case governance.StatusLevel:
	default:
		level = "none: no authority" + codeList(u.Reasons)
	}
	field("level", level)
	switch {
	case !u.Declared.Set:
		field("declared level", "not declared")
	case u.Declared.Name == "":
		field("declared level", "unreadable or empty")
	default:
		field("declared level", u.Declared.Name)
	}
	if len(u.BoundBy) > 0 {
		var by []string
		for _, origin := range u.BoundBy {
			if origin == governance.OriginSubject {
				by = append(by, "its own level")
			} else {
				by = append(by, "the root grant_ceiling")
			}
		}
		field("bound by", strings.Join(by, ", "))
	}
	app.outf("  permissions:\n")
	for _, a := range u.Actions {
		from := "declared"
		if !a.Written {
			from = "default"
		}
		app.outf("    %-17s %-18s (%s %s, cap %s)\n", a.Name, a.Effective, from, a.Declared, a.Cap)
	}
	if u.Governed {
		if len(u.Refusals) == 0 {
			field("load_eligible", "granted by the declarations")
		} else {
			field("load_eligible", "not granted"+codeList(u.Refusals))
		}
	}
	if u.Scope != nil {
		field("allowed", scopeText(u.Scope.Allow))
		field("prohibited", scopeText(u.Scope.Deny))
	} else if u.Governed {
		field("allowed", "no action_scope is declared")
	}
	if s := u.Spend; s != nil {
		limit := "every purchase is held"
		if amount, ok := u.SpendLimit(); ok && s.Currency != "" && len(s.AllowedVendors) > 0 {
			limit = "at most " + strconv.FormatFloat(amount, 'f', -1, 64) + " " + s.Currency + " a purchase, from " + quotedList(s.AllowedVendors)
		}
		field("spend", limit)
	}
	if u.StepsUnreadable {
		field("steps", "unreadable")
	} else if u.Steps > 0 {
		field("steps", fmt.Sprintf("%d, %d inline", u.Steps, u.InlineSteps))
	}
	for _, d := range u.Diagnostics {
		app.outf("  %s %s", d.Severity, d.Code)
		if d.Step >= 0 {
			app.outf(" at steps[%d]", d.Step)
		}
		if d.Subject != "" {
			app.outf(": %s", repeated(d.Subject))
		}
		app.outf("\n")
	}
}

// codeList returns codes in square brackets after a space, "" for none.
func codeList(codes []governance.Code) string {
	if len(codes) == 0 {
		return ""
	}
	text := make([]string, len(codes))
	for i, c := range codes {
		text[i] = string(c)
	}
	return " [" + strings.Join(text, ", ") + "]"
}

// quotedList returns values from the manifest in quotes, because a value may
// hold the comma that separates two of them.
func quotedList(values []string) string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = quoted(v)
	}
	return strings.Join(out, ", ")
}

// scopeText lists one side of an action_scope.
func scopeText(t governance.Tokens) string {
	var parts []string
	for _, list := range []struct {
		dim     governance.Dimension
		entries []string
	}{{governance.DimensionTools, t.Tools}, {governance.DimensionPaths, t.Paths}, {governance.DimensionCapabilities, t.Capabilities}} {
		text := quotedList(list.entries)
		if slices.Contains(t.Unreadable, list.dim) {
			text = strings.TrimPrefix(text+", unreadable in part or whole", ", ")
		}
		if text != "" {
			parts = append(parts, string(list.dim)+" "+text)
		}
	}
	if len(parts) == 0 {
		return "nothing"
	}
	return strings.Join(parts, "; ")
}
