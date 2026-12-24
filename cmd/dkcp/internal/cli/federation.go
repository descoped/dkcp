package cli

import (
	"context"
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/descoped/dkcp/cmd/dkcp/internal/federated"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/federation"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/temporal"
	"github.com/descoped/dkcp/trust"
	"github.com/descoped/dkcp/validate"
)

func federationCommand() *Command { return newFederationCommand(time.Now, networkFetcher) }

// openFetcher makes the fetcher of --fetch, and the function that closes it.
// It is called only when the flag was given. A test gives one that reaches its
// own server.
type openFetcher func() (federation.Fetcher, func())

// networkFetcher is the one place where the commands open the network for a
// federated manifest. Every connection goes through the guard of package
// netguard.
func networkFetcher() (federation.Fetcher, func()) {
	f := federation.NewHTTPFetcher(federation.FetchOptions{})
	return f, f.Close
}

// fetchTimeout bounds all fetches of one command together. Each of them has
// ten seconds of its own.
const fetchTimeout = 2 * time.Minute

const federationHelp = `Reads the manifests block of a manifest (SPEC 3.6) and reports for each federated
manifest: state, validity window, version pin, location, version, number of units
and trust tier.

Without --fetch, the command makes no network request. It reads an entry with an
existing local_mirror from that file and reports every other entry as not_fetched.
A mirror must be inside the directory of the manifest, or inside --root. It is
read in every trust tier of the manifest.

--fetch requests the url and the signature envelope of each entry without a
mirror, over HTTPS and from public addresses only. The manifest determines which
hosts are contacted, so it must have the trust tier trusted (--allowlist,
--origin) and no validation error. Otherwise no request is made, and its entries
are not_fetched with the cause fetch_not_allowed.

By default, the command reads one level: the manifests that this manifest
declares. Their own entries are listed as not_followed. --depth sets up to 5
levels. The requirements of --fetch then apply to each declaring manifest. Limits:
50 manifests, with 1 MiB and 10 seconds per manifest. The report counts the
entries that a limit excluded.

The trust tier of each manifest is evaluated from its own signature, never from
the declaring manifest. The origin of a mirror is an unverified claim of its
entry, so a key with a scope does not give a mirror the tier trusted.

A federated manifest with the relationship governs can require attestation of the
manifest that declares it (propagate_to_governed). If that manifest requires less,
the entry has the warning governed_attestation_weaker. The warning does not change
the verdict or the exit code.

An entry that is superseded or outside its validity window on the date of --as-of
is not read. This is not a finding.

With --json, the output is one JSON document:

  {"file", "verdict": "ok", "findings" or "incomplete", "reason", "fetch",
   "as_of", "depth", "tier", "tier_reasons": [...],
   "manifests": [{"id", "declared_by", "depth", "label", "relation", "url",
     "state", "cause", "detail", "outcome": "ok", "finding" or "incomplete",
     "window": {"valid_from", "valid_until", "superseded_by"},
     "pin": {"version", "policy", "result"}, "same_as", "mirror",
     "retrieved_from", "digest", "project", "version", "units", "tier",
     "tier_reasons", "refusal", "diagnostics": [...]}],
   "limits": {"entries", "manifests", "depth"}, "unreadable", "requests",
   "warnings": [{"code", "message"}]}

"mirror" is relative to --root. "declared_by" and "same_as" are positions in
"manifests". An entry without "declared_by" is declared by the manifest itself. A
"same_as" of -1 refers to that manifest.

`

// verdictFindings is the verdict of federation beside verdictOK and
// verdictIncomplete.
const verdictFindings = "findings"

// The outcomes of one entry.
const (
	outcomeOK         = "ok"
	outcomeFinding    = "finding"
	outcomeIncomplete = "incomplete"
)

// federationReport is the --json output of federation.
type federationReport struct {
	// File is the manifest as named.
	File string `json:"file"`
	// Verdict is "ok" (exit code 0), "findings" (1) or "incomplete" (2), and
	// Reason the code of the first thing that made it one of the last two.
	Verdict string `json:"verdict"`
	Reason  string `json:"reason,omitempty"`
	// refused is the code when the manifest itself cannot be used; Reason can
	// be about one of the manifests it declares.
	refused string
	// Fetch says whether --fetch was given.
	Fetch       bool             `json:"fetch"`
	AsOf        string           `json:"as_of"`
	Depth       int              `json:"depth"`
	Tier        string           `json:"tier"`
	TierReasons []string         `json:"tier_reasons"`
	Manifests   []federationItem `json:"manifests"`
	Limits      federationLimits `json:"limits"`
	// Unreadable is the number of entries that cannot be read
	// (entry_unreadable).
	Unreadable int             `json:"unreadable"`
	Requests   int             `json:"requests"`
	Warnings   []renderWarning `json:"warnings"`
}

// federationLimits counts what a limit left out.
type federationLimits struct {
	// Entries are not listed (limit_entries).
	Entries int `json:"entries"`
	// Manifests were not read because the session had read its limit
	// (limit_count).
	Manifests int `json:"manifests"`
	// Depth is the entries deeper than the depth limit (limit_depth).
	Depth int `json:"depth"`
}

// federationItem is one declared manifest.
type federationItem struct {
	ID         string            `json:"id"`
	DeclaredBy *int              `json:"declared_by,omitempty"`
	Depth      int               `json:"depth"`
	Label      string            `json:"label,omitempty"`
	Relation   string            `json:"relation,omitempty"`
	URL        string            `json:"url"`
	State      string            `json:"state"`
	Cause      string            `json:"cause,omitempty"`
	Detail     string            `json:"detail,omitempty"`
	Outcome    string            `json:"outcome"`
	Window     *federationWindow `json:"window,omitempty"`
	Pin        *federationPin    `json:"pin,omitempty"`
	// SameAs is the entry that was given the read of the same manifest.
	SameAs        *int   `json:"same_as,omitempty"`
	Mirror        string `json:"mirror,omitempty"`
	RetrievedFrom string `json:"retrieved_from,omitempty"`
	Digest        string `json:"digest,omitempty"`
	// Project, Version and Units are those of the manifest that was read.
	Project string `json:"project,omitempty"`
	Version string `json:"version,omitempty"`
	Units   *int   `json:"units,omitempty"`
	// Tier is the trust tier of the manifest that was read, by its own
	// signature.
	Tier        string   `json:"tier,omitempty"`
	TierReasons []string `json:"tier_reasons,omitempty"`
	// Refusal is why a manifest that was read must not be used.
	Refusal     string            `json:"refusal,omitempty"`
	Diagnostics []diag.Diagnostic `json:"diagnostics,omitempty"`

	// reason is the code of an outcome that is not ok.
	reason string
}

// federationWindow is the temporal block of an entry as written.
type federationWindow struct {
	ValidFrom    string `json:"valid_from,omitempty"`
	ValidUntil   string `json:"valid_until,omitempty"`
	SupersededBy string `json:"superseded_by,omitempty"`
}

type federationPin struct {
	Version string `json:"version"`
	Policy  string `json:"policy"`
	// Result is the outcome of the comparison, "" when no version was read.
	Result string `json:"result,omitempty"`
}

// trustFlags are the flags that say which manifest may name what is fetched.
type trustFlags struct {
	fetch             *bool
	allowlist, origin *string
}

func addTrustFlags(fs *flag.FlagSet) trustFlags {
	return trustFlags{
		fetch:     fs.Bool("fetch", false, "request the url of each federated manifest without a local mirror; requires the trust tier trusted"),
		allowlist: fs.String("allowlist", "", "allowlist `file` with trusted public keys (default: ~/.kcp/trusted-keys.yaml, if it exists)"),
		origin:    fs.String("origin", "", "`origin` of the manifest, such as github.com/acme/handbook"),
	}
}

func newFederationCommand(now func() time.Time, fetcher openFetcher) *Command {
	return &Command{
		Name:    "federation",
		Summary: "Report the status of federated manifests.",
		Usage:   "[--fetch] [--depth <n>] [--allowlist <file>] [--origin <origin>] [--root <dir>] [--as-of <date>] [--include-all-temporal] [--now <time>] [--json] [knowledge.yaml]",
		Run: func(app *App, fs *flag.FlagSet, args []string) int {
			return runFederation(app, fs, args, now, fetcher)
		},
	}
}

func runFederation(app *App, fs *flag.FlagSet, args []string, clock func() time.Time, fetcher openFetcher) int {
	tf := addTrustFlags(fs)
	depth := fs.Int("depth", 1, fmt.Sprintf("number of levels to read, from 1 to %d", federation.DefaultMaxDepth))
	rootDir := fs.String("root", "", "root `directory` that contains the manifest and the local mirrors (default: the directory of the manifest)")
	asOf := fs.String("as-of", "", "evaluation `date` (YYYY-MM-DD) or RFC 3339 time for validity windows (default: today, UTC)")
	allTemporal := fs.Bool("include-all-temporal", false, "include superseded entries and entries outside their validity window")
	nowFlag := fs.String("now", "", "evaluation `time`, in RFC 3339, such as 2026-12-01T08:00:00Z (default: the current time)")
	asJSON := fs.Bool("json", false, "print one JSON document")
	withHelp(fs, federationHelp+exitCodesHelp(
		"no findings; without --fetch, an entry with the state not_fetched is not a finding",
		"an entry has an invalid url, an unusable mirror or an unsatisfied version pin; or a federated manifest\n     or the manifest itself is malformed, is invalid or has the trust tier failed")+
		"\nIf a federated manifest was not fetched or read, or a limit excluded it, the exit code\nis 2, unless there is a finding.\n")
	positional, exit, stop := app.parseInterleaved(fs, args)
	if stop {
		return exit
	}
	fail := func(r *refusal) int { return app.fail("federation", *asJSON, r) }
	path, r := manifestArgument(positional)
	if r != nil {
		return fail(r)
	}
	set := setFlags(fs)
	for _, name := range []string{"allowlist", "origin", "root", "as-of", "now"} {
		if set[name] && fs.Lookup(name).Value.String() == "" {
			return fail(refuse(ExitUsage, CodeUsage, "--%s is empty; set a value or omit the flag", name))
		}
	}
	if *depth < 1 || *depth > federation.DefaultMaxDepth {
		return fail(refuse(ExitUsage, CodeUsage, "--depth is %d, but must be from 1 to %d", *depth, federation.DefaultMaxDepth))
	}
	if *allTemporal && set["as-of"] {
		return fail(refuse(ExitUsage, CodeUsage, "--as-of and --include-all-temporal are mutually exclusive"))
	}
	now, r := evaluationTime(clock, *nowFlag)
	if r != nil {
		return fail(r)
	}
	at := temporal.Day(now)
	if set["as-of"] {
		var err error
		if at, err = temporal.ParseBound(*asOf); err != nil {
			return fail(refuse(ExitUsage, CodeTimeInvalid, "--as-of %q is neither a date (YYYY-MM-DD) nor an RFC 3339 time", *asOf))
		}
	}
	data, r := readManifest(path)
	if r != nil {
		return fail(r)
	}
	c := checkManifest(data, validate.Options{Now: now})
	if c.m == nil || !c.ruled {
		return fail(refuse(ExitFindings, CodeManifestInvalid, "%s cannot be parsed as a manifest: %s", path, firstError(c.diags)))
	}
	ctx, cancel := interruptContext()
	defer cancel()
	res, decision, r := readFederation(ctx, federationRequest{
		path: path, rootDir: *rootDir, checked: c, flags: tf, fetcher: fetcher,
		at: at, now: now, includeAllTemporal: *allTemporal, depth: *depth,
	})
	if r != nil {
		return fail(r)
	}

	report := federationReport{
		File: path, Fetch: *tf.fetch, AsOf: at.String(), Depth: *depth,
		Tier: string(decision.Tier), TierReasons: tierReasons(decision),
		Manifests: []federationItem{}, Unreadable: res.Unreadable, Requests: res.Requests, Warnings: []renderWarning{},
	}
	if *allTemporal {
		report.AsOf = ""
	}
	report.Limits.Entries = res.Omitted
	for i := range res.Sources {
		item := federationItemOf(&res.Sources[i], *tf.fetch)
		if text := res.WeakerThanFloor(i, path); text != "" {
			// No finding (CL19): the entry and its manifest are as declared. The
			// manifest that declares it is the one that asks for less.
			item.Diagnostics = append(item.Diagnostics, diag.Diagnostic{Code: diag.GovernedAttestationWeaker, Severity: diag.SeverityWarning, Message: text})
		}
		switch res.Sources[i].State {
		case federation.StateLimitCount:
			report.Limits.Manifests++
		case federation.StateLimitDepth:
			report.Limits.Depth++
		}
		report.Manifests = append(report.Manifests, item)
	}
	for _, w := range decision.Warnings {
		report.Warnings = append(report.Warnings, renderWarning{Code: w.Code, Message: w.Detail})
	}
	exit = report.judge(c, decision)
	if *asJSON {
		if err := app.writeJSON(report, "  "); err != nil {
			return app.fail("federation", false, refuse(ExitUsage, CodeWriteFailed, "%v", err))
		}
		return exit
	}
	for _, w := range report.Warnings {
		app.warn("federation", w.Code, "%s", w.Message)
	}
	if report.Verdict == verdictIncomplete {
		report.text(app.err())
		return fail(refuse(exit, report.Reason, "%s: no findings, but not all federated manifests were read", path))
	}
	report.text(app.out())
	return exit
}

// federationRequest is what a command asks of the manifests block.
type federationRequest struct {
	path, rootDir      string
	checked            checked
	flags              trustFlags
	fetcher            openFetcher
	at                 temporal.Bound
	now                time.Time
	includeAllTemporal bool
	depth              int
}

// readFederation decides the trust tier of the manifest and reads the
// manifests it declares. Without --fetch there is no fetcher, so nothing here
// can open a connection; with it, package federated decides which manifest may
// name what is fetched.
func readFederation(ctx context.Context, q federationRequest) (*federated.Resolution, trust.Decision, *refusal) {
	var none trust.Decision
	root, name, r := openManifestRoot(q.path, q.rootDir)
	if r != nil {
		return nil, none, r
	}
	defer root.Close()
	allowlist, _, r := readAllowlist(*q.flags.allowlist, root.Name())
	if r != nil {
		return nil, none, r
	}
	in := federated.Input{
		Manifest: q.checked.m, Root: root, Name: name, Invalid: q.checked.invalid(), Allowlist: allowlist,
		Decision: trust.Decide(trustInput(root, name, q.checked, allowlist, *q.flags.origin)),
		At:       q.at, Now: q.now, IncludeAllTemporal: q.includeAllTemporal, Depth: q.depth,
	}
	if *q.flags.fetch {
		f, done := q.fetcher()
		defer done()
		in.Fetcher = f
		var stop context.CancelFunc
		ctx, stop = context.WithTimeout(ctx, fetchTimeout)
		defer stop()
	}
	res, err := federated.Resolve(ctx, in)
	if err != nil {
		return nil, none, refuse(ExitUsage, CodeUsage, "%v", err)
	}
	return res, in.Decision, nil
}

// tierReasons returns the codes of a decision.
func tierReasons(d trust.Decision) []string {
	out := []string{}
	for _, reason := range d.Reasons {
		out = append(out, string(reason))
	}
	return out
}

// federationItemOf reports one source.
func federationItemOf(s *federated.Source, fetch bool) federationItem {
	e := s.Entry
	item := federationItem{
		ID: e.ID, Depth: s.Depth, Label: e.Label, Relation: e.RelationText, URL: e.URL,
		State: string(s.State), Cause: s.Cause, Detail: s.Detail, Outcome: outcomeOK,
		Mirror: s.MirrorPath, RetrievedFrom: s.RetrievedFrom, Refusal: s.Refusal,
	}
	if s.Parent != federation.PrimaryIndex {
		item.DeclaredBy = &s.Parent
	}
	if s.State == federation.StateAlreadyResolved || s.State == federation.StateCycle {
		item.SameAs = &s.SameAs
	}
	if e.HasWindow {
		w := e.Ref.Temporal.Value()
		item.Window = &federationWindow{ValidFrom: asWritten(w.ValidFrom), ValidUntil: asWritten(w.ValidUntil), SupersededBy: asWritten(w.SupersededBy)}
	}
	if !e.Pin.IsZero() {
		item.Pin = &federationPin{Version: e.Pin.Version, Policy: string(e.Pin.Policy), Result: string(s.Pin.Code)}
	}
	if !s.Digest.IsZero() {
		item.Digest = s.Digest.String()
	}
	if m := s.Manifest; m != nil && s.State.Resolved() {
		units := len(s.Units())
		item.Project, item.Version, item.Units = m.Project.Value(), m.Version.Value(), &units
		item.Tier, item.TierReasons = string(s.Decision.Tier), tierReasons(s.Decision)
	}
	if s.State.Resolved() {
		// Errors holds those of reading the manifest as well.
		item.Diagnostics = append(diag.WithSeverity(s.Diagnostics, diag.SeverityWarning), s.Errors...)
	} else {
		item.Diagnostics = append(item.Diagnostics, s.Diagnostics...)
	}
	for _, w := range s.Decision.Warnings {
		item.Diagnostics = append(item.Diagnostics, diag.Diagnostic{Code: diag.Code(w.Code), Severity: diag.SeverityWarning, Message: w.Detail})
	}
	item.Outcome, item.reason = outcomeOf(s, fetch)
	return item
}

// asWritten is the text of a field, also of one that cannot be read.
func asWritten(o manifest.Opt[string]) string {
	if o.IsInvalid() {
		return o.Raw()
	}
	return o.Or("")
}

// outcomeOf says what a source is for the exit code (finding CL19): a finding
// when the entry, or the manifest that was read for it, is not what it has to
// be; incomplete when it was asked for and could not be read; and ok otherwise.
func outcomeOf(s *federated.Source, fetch bool) (outcome, code string) {
	switch s.State {
	case federation.StateIDInvalid, federation.StateDuplicateID, federation.StateEntryMalformed,
		federation.StateURLInvalid, federation.StateURLNotHTTPS,
		federation.StateMirrorRefused, federation.StateMalformed, federation.StateTooLarge, federation.StateTooManyUnits,
		federation.StateRefusedAddress, federation.StateRefusedScheme, federation.StateRefusedRedirects,
		federation.StatePinNotSatisfied:
		return outcomeFinding, string(s.State)
	case federation.StateRefusedTLS, federation.StateTimedOut, federation.StateNotFound, federation.StateUnauthorized,
		federation.StateFetchFailed, federation.StateCancelled, federation.StateMirrorUnreadable,
		federation.StateLimitCount, federation.StateLimitDepth:
		return outcomeIncomplete, string(s.State)
	case federation.StateNotFetched:
		if fetch {
			return outcomeIncomplete, s.Reason()
		}
	case federation.StateInactiveWindow, federation.StateInactiveSuperseded, federation.StateSkippedContext, federation.StateSkippedArchive,
		federation.StateNotFollowed, federation.StateCycle, federation.StateAlreadyResolved,
		federation.StateResolvedMirror, federation.StateResolvedURL:
	default:
		// A state this command does not know is not reported as good.
		return outcomeIncomplete, string(s.State)
	}
	switch {
	case s.Refusal != "" && s.SignatureState == federation.SignatureUnavailable:
		// Whether the manifest is signed is not known, so the tier says
		// nothing about it.
		return outcomeIncomplete, string(federation.SignatureUnavailable)
	case s.Refusal != "":
		return outcomeFinding, s.Refusal
	case !s.Pin.Satisfied():
		return outcomeFinding, string(s.Pin.Code)
	}
	return outcomeOK, ""
}

// judge sets the verdict and returns the exit code. Something found is a "no"
// also when other manifests were not read.
func (r *federationReport) judge(c checked, d trust.Decision) int {
	found, missing := "", ""
	first := func(code *string, reason string) {
		if *code == "" {
			*code = reason
		}
	}
	if !d.ServingAllowed() {
		first(&found, trust.CodeManifestFailed)
		first(&r.refused, trust.CodeManifestFailed)
	}
	for _, item := range r.Manifests {
		switch item.Outcome {
		case outcomeFinding:
			first(&found, item.reason)
		case outcomeIncomplete:
			first(&missing, item.reason)
		}
	}
	if r.Unreadable > 0 {
		first(&found, federation.CodeEntryUnreadable)
	}
	if c.invalid() {
		first(&found, CodeManifestInvalid)
		first(&r.refused, CodeManifestInvalid)
		r.Warnings = append(r.Warnings, renderWarning{Code: CodeManifestInvalid,
			Message: fmt.Sprintf("%s is invalid (%s); see dkcp validate", r.File, plural(countSeverities(c.diags).Error, "error"))})
	}
	if r.Limits.Entries > 0 {
		first(&missing, federation.CodeLimitEntries)
	}
	switch {
	case found != "":
		r.Verdict, r.Reason = verdictFindings, found
		return ExitFindings
	case missing != "":
		r.Verdict, r.Reason = verdictIncomplete, missing
		return ExitUsage
	}
	r.Verdict = verdictOK
	return ExitOK
}

// text prints the report for a person.
func (r *federationReport) text(t terminal) {
	read, below, notFetched := 0, 0, 0
	for _, item := range r.Manifests {
		if item.DeclaredBy != nil {
			below++
		}
		if item.Units != nil {
			read++
		}
		if item.State == string(federation.StateNotFetched) {
			notFetched++
		}
	}
	more := ""
	if below > 0 {
		more = fmt.Sprintf(", and %d by federated manifests", below)
	}
	t.printf("%s: %s declared%s, %d read; trust tier of this manifest: %s%s\n", r.File,
		plural(len(r.Manifests)-below+r.Limits.Entries+r.Unreadable, "manifest"), more, read, r.Tier, reasonList(r.TierReasons))
	for i, item := range r.Manifests {
		relation := ""
		if item.Relation != "" {
			relation = " (" + item.Relation + ")"
		}
		t.printf("\n%d. %s%s", i+1, item.ID, relation)
		if item.DeclaredBy != nil {
			t.printf(", declared by %d", *item.DeclaredBy+1)
		}
		t.printf(": %s", item.State)
		if item.Cause != "" {
			t.printf(", %s", item.Cause)
		}
		if item.Outcome != outcomeOK {
			t.printf(" [%s]", item.reason)
		}
		t.printf("\n")
		field := func(name, value string) {
			if value != "" {
				t.printf("   %-14s %s\n", trusted(name+":"), value)
			}
		}
		field("label", item.Label)
		field("url", item.URL)
		if item.SameAs != nil {
			same := "this manifest"
			if *item.SameAs != federation.PrimaryIndex {
				same = fmt.Sprint(*item.SameAs + 1)
			}
			field("same as", same)
		}
		if w := item.Window; w != nil {
			field("valid from", w.ValidFrom)
			field("valid until", w.ValidUntil)
			field("superseded by", w.SupersededBy)
		}
		if p := item.Pin; p != nil {
			text := p.Version + " (" + p.Policy + ")"
			if p.Result != "" {
				text += ", " + p.Result
			}
			field("version pin", text)
		}
		field("mirror", item.Mirror)
		field("fetched from", item.RetrievedFrom)
		if item.Units != nil {
			version := item.Version
			if version == "" {
				version = "not declared"
			}
			field("version", version)
			t.printf("   %-14s %d\n", trusted("units:"), *item.Units)
			field("tier", item.Tier+reasonList(item.TierReasons))
		}
		field("refused", item.Refusal)
		for _, d := range item.Diagnostics {
			t.printf("   %s %s: %s\n", d.Severity, string(d.Code), d.Message)
		}
	}
	if len(r.Manifests) > 0 {
		t.printf("\n")
	}
	if !r.Fetch && notFetched > 0 {
		t.printf("not fetched: %d; without --fetch, only local mirrors are read\n", notFetched)
	}
	for _, left := range []struct {
		n    int
		what string
		code string
	}{
		{r.Limits.Entries, "over the limit of listed entries", federation.CodeLimitEntries},
		{r.Limits.Manifests, "over the limit of manifests", string(federation.StateLimitCount)},
		{r.Limits.Depth, "over the depth limit", string(federation.StateLimitDepth)},
		{r.Unreadable, "with an unreadable entry", federation.CodeEntryUnreadable},
	} {
		if left.n > 0 {
			t.printf("excluded: %d %s [%s]\n", left.n, trusted(left.what), left.code)
		}
	}
	if r.refused != "" {
		t.printf("consumers refuse this manifest [%s]\n", r.refused)
	}
}

// reasonList returns codes in parentheses after a space, "" for none.
func reasonList(codes []string) string {
	if len(codes) == 0 {
		return ""
	}
	return " (" + strings.Join(codes, ", ") + ")"
}
