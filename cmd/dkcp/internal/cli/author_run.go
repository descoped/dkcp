package cli

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"flag"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/descoped/dkcp/author"
	"github.com/descoped/dkcp/cmd/dkcp/internal/composed"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/eval"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/internal/rootfs"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/sync"
	"github.com/descoped/dkcp/trust"
	"github.com/descoped/dkcp/validate"
)

// What became of one unit.
const (
	outcomeDrafted    = "drafted"
	outcomeAccurate   = "accurate"
	outcomeSummarized = "summarized"
	outcomeGenerated  = "generated"
	outcomeTuned      = "tuned"
	outcomeEmbedded   = "embedded"
	// outcomeCurrent: the index has a vector of the text as it is now.
	outcomeCurrent = "current"
	// outcomeNotNeeded: tune has no question left that is misrouted at the unit.
	outcomeNotNeeded = "not_needed"
	outcomeWouldSend = "would_send"
	// The next four leave a unit as it is, exit code 1.
	outcomeHeldBack = "held_back"
	outcomeLeft     = "left"
	outcomeRefused  = "refused"
	// outcomeNotKept: the measurement spoke against what the model proposed.
	outcomeNotKept = "not_kept"
	// The last two are no answer, exit code 2.
	outcomeFailed  = "failed"
	outcomeNotSent = "not_sent"
)

// authorProblem is one reason why a unit has no answer.
type authorProblem struct {
	Code  string `json:"code"`
	Field string `json:"field,omitempty"`
	// Case is the id of the eval case that spoke against a tuning.
	Case    string `json:"case,omitempty"`
	Message string `json:"message"`
}

// authorUnit is one unit of a run.
type authorUnit struct {
	ID       string          `json:"id"`
	Path     string          `json:"path"`
	Outcome  string          `json:"outcome"`
	Problems []authorProblem `json:"problems,omitempty"`
	// Overridden are the codes of what the manifest says against sending the
	// unit, when --include-sensitive named it.
	Overridden []author.Code `json:"overridden,omitempty"`
	// Comment is the reason that the model gives for its answer.
	Comment string `json:"comment,omitempty"`
	Summary string `json:"summary,omitempty"`
	// ContentHash is the digest of the content the model was shown. "dkcp
	// accept --hash" takes it.
	ContentHash string `json:"content_hash,omitempty"`
	ShownBytes  int    `json:"shown_bytes,omitempty"`
	TotalBytes  int    `json:"total_bytes,omitempty"`
	// Cached is true when the answer came from the cache.
	Cached bool `json:"cached,omitempty"`
	// Cases are the new cases of "dkcp eval generate", and RepeatedQuestions
	// what the model wrote and the file has already.
	Cases             []newCase `json:"cases,omitempty"`
	RepeatedQuestions []string  `json:"repeated_questions,omitempty"`
	// Proposed are the lists that the model proposed to "dkcp tune", kept or
	// not. WasConfirmed says that the unit had no review marker and has one now.
	Proposed     *proposedTerms `json:"proposed,omitempty"`
	WasConfirmed bool           `json:"was_confirmed,omitempty"`

	index   int
	unit    *manifest.Unit
	digest  integrity.Digest
	content []byte
	fields  *manifest.Unit // the draft, when there is one
	file    []byte         // the summary file, when there is one
}

// authorJSON is the --json output of the six commands. The names and the
// order of its members are part of their contract.
type authorJSON struct {
	File    string `json:"file"`
	Command string `json:"command"`
	// Verdict is "nothing_to_do" (no unit was chosen), "dry_run",
	// "unchanged", "changes" (not written) or "written".
	Verdict string `json:"verdict"`
	// Complete is false when a call failed or was not made.
	Complete    bool              `json:"complete"`
	Provider    string            `json:"provider"`
	Model       string            `json:"model"`
	BaseURL     string            `json:"base_url,omitempty"`
	Units       []*authorUnit     `json:"units"`
	Changes     []sync.Change     `json:"changes"`
	Files       []string          `json:"files"`
	Diagnostics []diag.Diagnostic `json:"diagnostics"`
	Usage       authorUsageJSON   `json:"usage"`
	// EvalFile is the file of cases of "dkcp eval generate" and "dkcp tune".
	EvalFile string `json:"eval_file,omitempty"`
	// missing is the code of the first unit without an answer when Complete is
	// false.
	missing string
	// Measurement is what "dkcp tune" measured.
	Measurement *measurement `json:"measurement,omitempty"`
	// Index is the file of "dkcp index".
	Index *indexJSON `json:"index,omitempty"`
}

type authorUsageJSON struct {
	Calls int   `json:"calls"`
	Bytes int64 `json:"bytes"`
	// InputTokens and OutputTokens are null when the provider reported none.
	InputTokens  *uint64 `json:"input_tokens"`
	OutputTokens *uint64 `json:"output_tokens"`
	CacheHits    int     `json:"cache_hits"`
}

const (
	verdictNothingToDo = "nothing_to_do"
	verdictUnchanged   = "unchanged"
)

// authorRun is the state of one run.
type authorRun struct {
	authorCommand
	app      *App
	ctx      context.Context
	path     string
	rootDir  string
	p        *projectFiles
	settings authorSettings
	now      time.Time
	m        *manifest.Manifest
	// all is the manifest with what it includes, and own says which of its
	// units are not from an included one.
	all *manifest.Manifest
	own func(int) bool
	// resolved is the composition, nil for a manifest that includes nothing.
	resolved *composed.Resolution
	// warnings are those of the composition as the run found it.
	warnings []diag.Diagnostic
	// others are the units a model is told about, those of the included
	// manifests too.
	others []author.Other
	// serve knows the files that no unit may name.
	serve  trust.ServeOptions
	client *author.Client
	units  []*authorUnit
	// cases is the file of cases, for eval generate and tune.
	cases *caseFile
	// measured is the report about the manifest with what was kept, for tune,
	// and before the one about the manifest as it is.
	before, measured *eval.Report
	// shown says for each case whether a request may have its question, for tune.
	shown []bool
	// vectors is the index, for index.
	vectors *vectorFile
	// broken ends the run: there is no answer, whatever a unit has.
	broken *refusal
}

func (c authorCommand) run(app *App, fs *flag.FlagSet, args []string) int {
	path := fs.String("manifest", defaultManifest, "manifest `file`")
	rootDir := fs.String("root", "", "root `directory` of the manifest and its included manifests (default: the directory of the manifest)")
	write := fs.Bool("write", false, "write the changes")
	dryRun := fs.Bool("dry-run", false, "print the number of calls and bytes, and send nothing")
	asJSON := fs.Bool("json", false, "print one JSON document")
	var evalFlag *string
	if c.op == author.OpEvalGenerate || c.op == author.OpTune {
		evalFlag = fs.String("eval", "", "test case `file` (default: "+eval.DefaultFile+" in the directory of the manifest)")
	}
	settings := authorFlags(fs, c.op)
	limits := func() (validate.FileLimits, *refusal) { return validate.FileLimits{}, nil }
	if c.op != author.OpIndex {
		// The texts of an index are those that a query compares with, so they are
		// read under the default limits, always.
		limits = limitFlags(fs)
	}
	withHelp(fs, c.help())
	ids, exit, stop := app.parseInterleaved(fs, args)
	if stop {
		return exit
	}
	fail := func(r *refusal) int { return app.fail(c.name, *asJSON, r) }
	switch {
	case *write && *dryRun:
		return fail(refuse(ExitUsage, CodeUsage, "--write and --dry-run are mutually exclusive"))
	case slices.Contains(ids, ""):
		return fail(refuse(ExitUsage, CodeUsage, "a unit id is empty"))
	case setFlags(fs)["root"] && *rootDir == "":
		return fail(refuse(ExitUsage, CodeUsage, "--root is empty; omit the flag to use the directory of the manifest"))
	case setFlags(fs)["eval"] && *evalFlag == "":
		return fail(refuse(ExitUsage, CodeUsage, "--eval is empty; omit the flag to use the default file"))
	}
	s, r := settings(*dryRun)
	if r != nil {
		return fail(r)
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

	run := &authorRun{authorCommand: c, app: app, ctx: ctx, path: *path, rootDir: *rootDir, p: p, settings: s, now: c.now()}
	// ended returns the exit code when a step of the run was refused. After an
	// interrupt that is the reason, whatever the step says.
	ended := func(file string, r *refusal, ds []diag.Diagnostic) (exit int, yes bool) {
		switch {
		case ctx.Err() != nil:
			return fail(refuse(ExitUsage, string(author.CodeCallCancelled), "interrupted; nothing was written")), true
		case r != nil:
			if *asJSON {
				ds = append(append([]diag.Diagnostic{}, run.warnings...), ds...)
			}
			return app.failWith(c.name, *asJSON, file, r, ds), true
		}
		return 0, false
	}
	r, ds := run.load()
	if exit, yes := ended(*path, r, ds); yes {
		return exit
	}
	// An exclude or an override that names no unit can be what was to hold one
	// back, so a person sees it before the first call, and also when the run is
	// refused for another reason. With --json it is in the document too.
	writeSourced(app.err(), run.path, run.warnings)
	if evalFlag != nil {
		r, ds := run.openCases(*evalFlag)
		if r == nil {
			defer run.cases.close()
		}
		if exit, yes := ended(run.casesPath(*evalFlag), r, ds); yes {
			return exit
		}
	}
	if run.client, r = openAuthor(s); r != nil {
		return fail(r)
	}
	defer run.client.Close()
	r, ds = run.choose(ids, files)
	if exit, yes := ended(*path, r, ds); yes {
		return exit
	}
	run.announce()
	run.ask()
	if exit, yes := ended(*path, nil, nil); yes {
		return exit
	}
	if run.broken != nil {
		return fail(run.broken)
	}
	return run.finish(*write, *asJSON)
}

// load reads the manifest and what it includes.
func (r *authorRun) load() (*refusal, []diag.Diagnostic) {
	if r.op == author.OpIndex {
		// The manifest is not changed, so it need not be one that can be edited.
		if c := checkManifest(r.p.data, validate.Options{Now: r.now}); c.invalid() {
			errs := diag.WithSeverity(c.diags, diag.SeverityError)
			return manifestInvalid(r.path, errs), errs
		}
	} else if _, err := sync.NewDrafting(r.p.data, r.now, nil); err != nil {
		// A plan without drafts refuses what no draft could be written to.
		return syncRefusal(r.path, err)
	}
	r.m, _ = manifest.Parse(r.p.data, document.Limits{})
	all, own, refused, ds := r.whole(r.p.data)
	if refused != nil {
		return refused, ds
	}
	r.all, r.own = all, own
	if r.resolved != nil {
		r.warnings = r.resolved.Warnings()
	}
	if r.op == author.OpIndex {
		// A question is asked of the composed manifest, so all of it is indexed.
		r.m = all
		return nil, nil
	}
	for i := range all.Units.Value() {
		u := &all.Units.Value()[i]
		other := author.Other{ID: u.ID.Value(), DependsOn: u.DependsOn.Value()}
		// The intent is a text about the content, so the policy of the unit
		// covers it. The id has to go along: a draft may depend on it.
		if r.maySend(i) {
			other.Intent = u.Intent.Value()
		}
		r.others = append(r.others, other)
	}
	return nil, nil
}

// maySend reports whether what the manifest says about a unit may go along with
// a request about another one.
func (r *authorRun) maySend(i int) bool {
	u := &r.all.Units.Value()[i]
	return author.MaySend(author.PolicyOf(r.all, u), r.own(i) && slices.Contains(r.settings.include, u.ID.Value())).Send
}

// whole returns data, the bytes of the manifest, with the units it includes,
// and the function that says which units are its own.
func (r *authorRun) whole(data []byte) (all *manifest.Manifest, own func(int) bool, refused *refusal, ds []diag.Diagnostic) {
	own = func(int) bool { return true }
	all, ds = manifest.Parse(data, document.Limits{})
	if all == nil {
		// Cannot happen: a plan reads the bytes before this.
		return nil, nil, refuse(ExitUsage, CodeManifestInvalid, "%s cannot be read", r.path), ds
	}
	r.serve = trust.ServeOptions{Hasher: integrity.Hasher{Manifest: r.p.name}}
	if !composed.Needed(all) && r.rootDir == "" {
		return all, own, nil, nil
	}
	root, name, refused := openManifestRoot(r.path, r.rootDir)
	if refused != nil {
		return nil, nil, refused, nil
	}
	defer root.Close()
	if !composed.Needed(all) {
		return all, own, nil, nil
	}
	resolved, failed := composed.Resolve(r.ctx, root, name, data, r.now)
	if failed != nil {
		exit := ExitUsage
		if failed.Code == composed.CodeInvalid || composed.Forbids(failed.Code) {
			exit = ExitFindings
		}
		return nil, nil, refuse(exit, failed.Code, "the composition of %s cannot be resolved; no unit was sent: %s", r.path, failed.Message), failed.Diagnostics
	}
	var manifests []string
	for _, source := range resolved.Sources {
		manifests = append(manifests, source.ID.Name)
	}
	r.serve.Manifests = trust.ManifestFiles(root, manifests)
	r.resolved = resolved
	return resolved.Manifest, func(i int) bool { return resolved.IncludedFrom(i) == "" }, nil, nil
}

// choose lists the units of the run and reads those that are sent. After an
// interrupt the list is not complete.
func (r *authorRun) choose(ids []string, files validate.FileLimits) (*refusal, []diag.Diagnostic) {
	units := r.m.Units.Value()
	count := map[string]int{}
	for i := range units {
		count[units[i].ID.Value()]++
	}
	for _, id := range slices.Concat(ids, r.settings.include) {
		if count[id] == 0 {
			return refuse(ExitFindings, CodeUnitUnknown, "%s has no unit with the id %q; nothing was sent", r.path, diag.Clip(id, diag.MaxValueLength)), nil
		}
	}
	for i := range units {
		if r.ctx.Err() != nil {
			return nil, nil
		}
		u := &units[i]
		id := u.ID.Value()
		wanted := slices.Contains(ids, id)
		if len(ids) == 0 {
			wanted = r.wants(u)
		}
		if !wanted {
			continue
		}
		unit := &authorUnit{ID: id, Path: u.Path.Value(), index: i, unit: u}
		if r.op == author.OpTune && !r.misrouted(id) {
			unit.Outcome = outcomeNotNeeded
		}
		if count[id] > 1 {
			unit.leave(CodeUnitRepeated, "id", "the id is not unique; assign a unique id to each unit")
		}
		r.units = append(r.units, unit)
	}

	if r.op == author.OpIndex {
		return r.chooseTexts(), nil
	}

	// The content is read through a manifest that has these units only, as
	// for an acceptance, so the rules for a path are those of every run.
	some := make([]manifest.Unit, len(r.units))
	for at, unit := range r.units {
		some[at] = *unit.unit
	}
	reduced := *r.m
	reduced.Units = manifest.Some(some)
	contents, found := validate.Contents(&reduced, validate.Options{Root: r.p.root, ManifestPath: r.p.name, Context: r.ctx, Files: files})
	if contents == nil && len(some) > 0 {
		return refuse(ExitUsage, string(diag.RootUnusable), "%s: %s", r.path, messageOf(found, diag.RootUnusable)), nil
	}
	kept := r.units[:0]
	for at, unit := range r.units {
		if r.ctx.Err() != nil {
			return nil, nil
		}
		if len(ids) == 0 && r.op == author.OpSummarize && !r.wantsSummary(unit, contents[at]) {
			continue
		}
		kept = append(kept, unit)
		if unit.Outcome == "" {
			r.gate(unit)
		}
		if unit.Outcome == "" {
			r.read(unit, contents[at])
		}
	}
	r.units = kept
	if r.op == author.OpTune {
		r.orderForTuning()
	}
	return r.probe()
}

// wants reports whether a unit is taken when none is named.
func (r *authorRun) wants(u *manifest.Unit) bool {
	switch r.op {
	case author.OpDraft, author.OpReview:
		marker, _ := sync.Marker(u)
		return marker == r.marker
	case author.OpTune:
		return r.misrouted(u.ID.Value())
	case author.OpIndex:
		return true
	}
	if r.op == author.OpSummarize && r.m.EffectiveDiscovery(u).VerificationStatus.Value() == "deprecated" {
		return false // it is withdrawn, and has no summary (diag.SummaryNotSupported)
	}
	// A summary is not summarized and gets no questions, and neither does what
	// no agent reads as a document.
	return u.Hints.Value().SummaryOf.IsAbsent() &&
		slices.Contains([]string{manifest.KindKnowledge, manifest.KindSchema, manifest.KindPolicy}, u.KindOrDefault()) &&
		(r.op != author.OpEvalGenerate || !r.cases.expects(u.ID.Value()))
}

// wantsSummary reports whether a unit that was not named gets a summary.
func (r *authorRun) wantsSummary(unit *authorUnit, content validate.UnitContent) bool {
	if content.Unread {
		return true // and read reports it
	}
	if content.Digest.IsZero() || content.Directory || (content.Size+3)/4 < r.settings.minTokens {
		return false
	}
	name, ok := sync.SummaryPath(unit.ID)
	if !ok || unit.unit.Hints.Value().SummaryUnit.Value() != sync.SummaryID(unit.ID) {
		return true
	}
	state, source := lookAtSummary(r.p.root, r.beside(name))
	return state != summaryOurs || source != content.Digest
}

// beside returns the path in the root of a path that is relative to the
// manifest.
func (r *authorRun) beside(name string) string { return path.Join(path.Dir(r.p.name), name) }

// gate asks what the manifest says against sending a unit.
func (r *authorRun) gate(unit *authorUnit) {
	policy, named := author.PolicyOf(r.m, unit.unit), slices.Contains(r.settings.include, unit.ID)
	decision := author.MaySend(policy, named)
	if r.op == author.OpSummarize {
		decision = author.MaySummarize(policy, named)
	}
	if decision.Send {
		unit.Overridden = decision.Reasons
		return
	}
	unit.Outcome = outcomeHeldBack
	for _, code := range decision.Reasons {
		unit.Problems = append(unit.Problems, authorProblem{Code: string(code), Message: "the manifest does not allow sending the content to an LLM provider"})
	}
}

// read reads the content of a unit that may be sent. The bytes have the
// digest that the rules about files found, so they are those of the file that
// passed the rules, and those that the manifest declares.
func (r *authorRun) read(unit *authorUnit, content validate.UnitContent) {
	data, problem := readContent(r.p.root, r.beside(unit.Path), r.serve, unit.unit, content)
	if problem != nil {
		unit.leave(problem.Code, problem.Field, problem.Message)
		return
	}
	unit.content, unit.digest, unit.ContentHash = data, content.Digest, content.Digest.String()
	if r.op == author.OpSummarize {
		if name, ok := sync.SummaryPath(unit.ID); ok {
			if state, _ := lookAtSummary(r.p.root, r.beside(name)); state == summaryForeign {
				unit.leave(CodeSummaryFileForeign, "", name+" exists and was not written by dkcp summarize")
			}
		}
	}
}

// readContent is the rule of read for the unit u, whose file is name in root.
func readContent(root *os.Root, name string, serve trust.ServeOptions, u *manifest.Unit, content validate.UnitContent) ([]byte, *authorProblem) {
	left := func(code, field, message string) ([]byte, *authorProblem) {
		return nil, &authorProblem{Code: code, Field: field, Message: message}
	}
	declared, hashed := u.ContentHash.Get()
	size, sized := u.Hints.Value().SizeBytes.Get()
	const synced = "the content does not match the manifest; run \"dkcp sync --write\" first"
	switch {
	case serve.NamesManifest(root, filepath.FromSlash(name)):
		return left(trust.CodeUnitNamesManifest, "path", "the path refers to a manifest or a signature envelope")
	case content.Digest.IsZero():
		return left(CodeContentUnreadable, "path", content.Reason)
	case content.Directory:
		return left(CodeContentUnreadable, "path", "the path is a directory; only files are supported")
	case hashed && !strings.EqualFold(declared.Value.Value(), content.Digest.Value):
		return left(string(diag.ContentHashMismatch), "content_hash", synced)
	case !hashed && sized && size != content.Size:
		return left(string(diag.SizeBytesMismatch), "hints.size_bytes", synced)
	}
	data, err := readUnitFile(root, filepath.FromSlash(name), content.Size)
	if err != nil {
		return left(CodeContentUnreadable, "path", underlying(err).Error())
	}
	if digest, err := integrity.Sum(content.Digest.Algorithm, data); err != nil || digest.Value != content.Digest.Value {
		return left(CodeContentUnreadable, "path", "the file changed while it was read")
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return left(CodeContentNotText, "path", "the content is not text")
	}
	return data, nil
}

func readUnitFile(root *os.Root, name string, max int64) ([]byte, error) {
	f, err := rootfs.OpenRead(root, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return rootfs.ReadRegular(f, max)
}

// leave records that a unit stays as it is.
func (u *authorUnit) leave(code, field, message string) {
	u.Outcome = outcomeLeft
	u.Problems = append(u.Problems, authorProblem{Code: code, Field: field, Message: message})
}

// open returns the units that have no outcome yet.
func (r *authorRun) open() []*authorUnit {
	var out []*authorUnit
	for _, unit := range r.units {
		if unit.Outcome == "" {
			out = append(out, unit)
		}
	}
	return out
}

// probe plans an answer for each unit before one is asked for, so that no
// document is sent whose answer could not be written.
func (r *authorRun) probe() (*refusal, []diag.Diagnostic) {
	if r.op == author.OpEvalGenerate {
		return nil, nil // the manifest is not changed, and openCases has tried the file
	}
	list := func(s string) manifest.Opt[[]string] { return manifest.Some([]string{s}) }
	for _, unit := range r.open() {
		if r.op == author.OpSummarize {
			unit.file = sync.SummaryFile(unit.digest, "A summary.")
		} else {
			// Every field that can change is another one than it is.
			other := func(is, a, b string) manifest.Opt[string] {
				if is == a {
					return manifest.Some(b)
				}
				return manifest.Some(a)
			}
			u := unit.unit
			audience := u.Audience.Value()
			unit.fields = &manifest.Unit{Intent: manifest.Some("A probe?"), Triggers: list("a probe"), NotFor: list("a probe"), DependsOn: list("a-probe"),
				Kind:     other(u.KindOrDefault(), manifest.KindSchema, manifest.KindPolicy),
				Scope:    other(u.ScopeOrDefault(), manifest.ScopeModule, manifest.ScopeProject),
				Audience: manifest.Some(audience[:min(len(audience), 1)])}
		}
	}
	plan, err := r.plan()
	if err != nil {
		return syncRefusal(r.path, err)
	}
	left := plan.Left()
	for _, unit := range r.open() {
		unit.fields, unit.file = nil, nil
		if slices.Contains(left, unit.index) {
			r.leaveFor(unit, plan)
		}
	}
	return nil, nil
}

// leaveFor leaves a unit for the reasons the plan has. What stands in the way
// of a summary may be in the unit of the summary.
func (r *authorRun) leaveFor(unit *authorUnit, plan *sync.Plan) {
	inSummary := []diag.Code{diag.SummaryLimitsDiffer, diag.DraftDiscoveryKept, diag.SyncReviewMarkerUnknown, diag.SyncNotEditable}
	for _, d := range plan.Diagnostics() {
		if d.Unit == diag.Clip(unit.ID, diag.MaxValueLength) && d.Severity != diag.SeverityInfo ||
			r.op == author.OpSummarize && d.Unit == diag.Clip(sync.SummaryID(unit.ID), diag.MaxValueLength) && slices.Contains(inSummary, d.Code) {
			unit.leave(string(d.Code), d.Path, d.Message)
		}
	}
	if unit.Outcome == "" {
		unit.leave(string(diag.SyncNotEditable), "", "the unit cannot be edited exactly")
	}
}

// plan plans the changes of the answers there are.
func (r *authorRun) plan() (*sync.Plan, error) {
	var drafts []sync.Drafted
	var summaries []sync.Summarized
	for _, unit := range r.units {
		if unit.fields != nil {
			drafts = append(drafts, sync.Drafted{Unit: unit.index, Fields: *unit.fields})
		}
		if unit.file != nil {
			summaries = append(summaries, sync.Summarized{Unit: unit.index, Content: unit.file})
		}
	}
	switch r.op {
	case author.OpSummarize:
		return sync.NewSummaries(r.p.data, r.now, summaries)
	case author.OpTune:
		return sync.NewTuning(r.p.data, r.now, drafts)
	}
	return sync.NewDrafting(r.p.data, r.now, drafts)
}

// announce says on standard error, also with --json, what is about to be sent
// to whom. A run that sends nothing says nothing here.
func (r *authorRun) announce() {
	open := r.open()
	if len(open) == 0 || r.settings.config.DryRun {
		return
	}
	what := "document"
	if r.op == author.OpIndex {
		what = "text"
	}
	r.app.errf("dkcp %s: sending %s to %s, model %s, at most %s\n", r.name, plural(len(open), what), providerName(r.settings.config), r.settings.model(), plural(r.settings.maxCalls, "call"))
	if r.op == author.OpTune {
		held, shown := len(r.heldOut()), 0
		for _, may := range r.shown {
			if may {
				shown++
			}
		}
		r.app.errf("  queries sent: %s; held out: %s\n", plural(shown, "case"), plural(held, "case"))
		if rest := len(r.measured.Cases) - held - shown; rest > 0 {
			r.app.errf("  queries not sent, because a test case with the query references an excluded unit: %s\n", plural(rest, "case"))
		}
	}
	for _, unit := range r.units {
		switch {
		case unit.Outcome == outcomeCurrent:
		case unit.Outcome == "" && len(unit.Overridden) > 0:
			r.app.errf("  to send: %s (%s, %d bytes), overriding %s [--include-sensitive]\n", unit.ID, unit.Path, len(unit.content), joinCodes(unit.Overridden))
		case unit.Outcome == "":
			r.app.errf("  to send: %s (%s, %d bytes)\n", unit.ID, unit.Path, len(unit.content))
		default:
			r.app.errf("  not to send: %s (%s): %s [%s]\n", unit.ID, unit.Path, outcomeText(unit.Outcome), problemCodes(unit.Problems))
		}
	}
}

// outcomeText is an outcome for a person.
func outcomeText(outcome string) string {
	switch outcome {
	case outcomeHeldBack:
		return "excluded"
	case outcomeLeft:
		return "skipped"
	case outcomeRefused:
		return "response rejected"
	case outcomeNotKept:
		return "proposal not kept"
	}
	return strings.ReplaceAll(outcome, "_", " ")
}

func joinCodes(codes []author.Code) string {
	texts := make([]string, len(codes))
	for i, code := range codes {
		texts[i] = string(code)
	}
	return strings.Join(texts, ", ")
}

func problemCodes(problems []authorProblem) string {
	var codes []string
	for _, p := range problems {
		if !slices.Contains(codes, p.Code) {
			codes = append(codes, p.Code)
		}
	}
	return strings.Join(codes, ", ")
}

// ask makes the calls, one after the other: an accepted draft is among the
// facts for the next one, so two drafts of one run cannot depend on each
// other in a circle.
func (r *authorRun) ask() {
	if r.op == author.OpIndex {
		r.embed()
		return
	}
	var ended *authorProblem
	for _, unit := range r.open() {
		if r.ctx.Err() != nil || r.broken != nil {
			return
		}
		if ended != nil {
			unit.Outcome, unit.Problems = outcomeNotSent, []authorProblem{*ended}
			continue
		}
		// The client asks about the policy too, and for this unit only.
		r.client.IncludeSensitive = slices.Contains(r.settings.include, unit.ID)
		hits := r.client.Usage().CacheHits
		err := r.askOne(unit)
		unit.Cached = r.client.Usage().CacheHits > hits
		var refused *author.RefusedError
		var notSent *author.NotSentError
		var call *author.CallError
		switch {
		case err == nil:
		case author.IsDryRun(err):
			unit.Outcome = outcomeWouldSend
		case errors.As(err, &refused):
			unit.Outcome = outcomeRefused
			for _, v := range refused.Violations {
				message := v.Message
				if v.Rule != "" {
					message += " (rule " + v.Rule + ")"
				}
				unit.Problems = append(unit.Problems, authorProblem{Code: string(v.Code), Field: v.Field, Message: message})
			}
		case errors.As(err, &notSent) && notSent.Code == author.CodeMaxCalls:
			ended = &authorProblem{Code: string(notSent.Code), Message: notSent.Message + "; increase --max-calls"}
			unit.Outcome, unit.Problems = outcomeNotSent, []authorProblem{*ended}
		case errors.As(err, &notSent):
			unit.leave(string(notSent.Code), "", notSent.Message)
			for _, code := range notSent.Reasons {
				unit.Problems = append(unit.Problems, authorProblem{Code: string(code), Message: notSent.Message})
			}
		case errors.As(err, &call):
			unit.Outcome, unit.Problems = outcomeFailed, []authorProblem{{Code: string(call.Code), Message: strings.TrimPrefix(call.Error(), "author: ")}}
			if !aboutOneRequest(call) {
				ended = &authorProblem{Code: string(call.Code), Message: "not sent, because the previous call failed"}
			}
		default:
			unit.Outcome, unit.Problems = outcomeFailed, []authorProblem{{Code: string(author.CodeProviderError), Message: err.Error()}}
			ended = &unit.Problems[0]
		}
	}
}

// aboutOneRequest reports whether a failed call says something about its
// document only. After any other failure the next call would fail too, and
// would send one more document for nothing.
func aboutOneRequest(e *author.CallError) bool {
	switch e.Code {
	case author.CodeRequestFiltered, author.CodeContextExceeded, author.CodeProviderParse:
		return true
	}
	return false
}

// askOne asks the model about one unit and keeps the answer.
func (r *authorRun) askOne(unit *authorUnit) error {
	u := unit.unit
	project := r.m.Project.Value()
	in := author.Unit{ID: unit.ID, Path: unit.Path, Content: unit.content, Policy: author.PolicyOf(r.m, u)}
	var others []author.Other
	self := -1
	for i, other := range r.others {
		if other.ID == unit.ID {
			self = i
			continue
		}
		others = append(others, other)
	}
	shown := func(s author.Source) { unit.ShownBytes, unit.TotalBytes = s.ShownBytes, s.TotalBytes }
	keep := func(d *author.Draft) {
		unit.Outcome, unit.fields = outcomeDrafted, &d.Parsed
		if self >= 0 {
			r.others[self].DependsOn = d.DependsOn
			if r.others[self].Intent != "" {
				r.others[self].Intent = d.Intent
			}
		}
	}
	current := author.Fields{Intent: u.Intent.Value(), Triggers: u.Triggers.Value(), NotFor: u.NotFor.Value(), Kind: u.KindOrDefault(),
		Audience: u.Audience.Value(), Scope: u.ScopeOrDefault(), DependsOn: u.DependsOn.Value()}
	switch r.op {
	case author.OpDraft:
		d, err := r.client.Draft(r.ctx, author.DraftInput{Project: project, Unit: in, Others: others})
		if err != nil {
			return err
		}
		shown(d.Source)
		unit.Comment = d.Rationale
		keep(d)
	case author.OpReview:
		review, err := r.client.Review(r.ctx, author.ReviewInput{Project: project, Unit: in, Current: current, Others: others})
		if err != nil {
			return err
		}
		shown(review.Source)
		unit.Comment, unit.Outcome = review.Reason, outcomeAccurate
		if review.Draft != nil {
			keep(review.Draft)
		}
	case author.OpEvalGenerate:
		q, err := r.client.GenerateEval(r.ctx, author.EvalInput{Project: project, Unit: in, Current: current, Others: others})
		if err != nil {
			return err
		}
		shown(q.Source)
		r.addCases(unit, q)
	case author.OpTune:
		missed, wrong := r.questionsAbout(unit.ID)
		if len(missed)+len(wrong) == 0 {
			unit.Outcome = outcomeNotNeeded
			return nil
		}
		t, err := r.client.Tune(r.ctx, author.TuneInput{Project: project, Unit: in, Current: current, Others: others, Missed: missed, Wrong: wrong})
		if err != nil {
			return err
		}
		shown(t.Source)
		r.judge(unit, t)
	case author.OpSummarize:
		s, err := r.client.Summarize(r.ctx, author.SummarizeInput{Project: project, Unit: in})
		if err != nil {
			return err
		}
		shown(s.Source)
		unit.Outcome, unit.Summary, unit.file = outcomeSummarized, s.Text, sync.SummaryFile(unit.digest, s.Text)
	}
	return nil
}

// finish plans the changes, writes them when it is asked to, and prints the
// result.
func (r *authorRun) finish(write, asJSON bool) int {
	if r.op == author.OpIndex {
		return r.finishIndex(write, asJSON)
	}
	plan, err := r.plan()
	if err != nil {
		refused, ds := syncRefusal(r.path, err)
		return r.app.failWith(r.name, asJSON, r.path, refused, ds)
	}
	for _, unit := range r.units {
		if (unit.fields != nil || unit.file != nil) && slices.Contains(plan.Left(), unit.index) {
			r.leaveFor(unit, plan)
			unit.fields, unit.file = nil, nil
		}
	}
	changes := plan.Changes()
	out, exit := r.result()
	out.Changes, out.Diagnostics = changes, plan.Diagnostics()
	added := 0
	if r.cases != nil {
		out.EvalFile, added = r.cases.path, r.cases.added
	}
	if r.op == author.OpTune {
		out.Measurement = r.measurement()
	}
	switch {
	case len(r.units) == 0:
		out.Verdict = verdictNothingToDo
	case r.settings.config.DryRun:
		out.Verdict = verdictDryRun
	case added > 0 && !write:
		out.Verdict = verdictChanges
	case added > 0:
		if refused := r.cases.write(); refused != nil {
			return r.app.fail(r.name, asJSON, refused)
		}
		out.Files, out.Verdict = append(out.Files, r.cases.path), verdictWritten
	case len(changes) > 0 && !write:
		out.Verdict = verdictChanges
		out.Diagnostics = append(out.Diagnostics, r.p.signatureStale(false)...)
	case write && slices.ContainsFunc(r.units, func(u *authorUnit) bool { return u.fields != nil || u.file != nil }):
		changed, err := plan.Apply()
		if err != nil {
			refused, ds := syncRefusal(r.path, err)
			return r.app.failWith(r.name, asJSON, r.path, refused, ds)
		}
		var refused *refusal
		if out.Files, refused = r.writeSummaries(); refused == nil && len(changes) > 0 {
			refused = r.p.replaceManifest(changed)
			if refused != nil && len(out.Files) > 0 {
				refused.message += "; these summaries were written, but the manifest was not updated: " + strings.Join(out.Files, ", ")
			}
		}
		if refused != nil {
			return r.app.fail(r.name, asJSON, refused)
		}
		if len(changes) > 0 {
			out.Diagnostics = append(out.Diagnostics, r.p.signatureStale(true)...)
		}
		if len(changes) > 0 || len(out.Files) > 0 {
			out.Verdict = verdictWritten
		}
	}
	return r.show(out, exit, asJSON)
}

// result is the outcome of the units, and the exit code that follows from it.
func (r *authorRun) result() (authorJSON, int) {
	out := authorJSON{File: r.path, Command: r.name, Verdict: verdictUnchanged, Complete: true, Provider: r.settings.config.Provider,
		Model: r.settings.model(), BaseURL: r.settings.config.BaseURL, Units: r.units, Files: []string{}, Usage: usageOf(r.client.Usage())}
	exit := ExitOK
	for _, unit := range r.units {
		switch unit.Outcome {
		case outcomeHeldBack, outcomeLeft, outcomeRefused, outcomeNotKept:
			exit = ExitFindings
		case outcomeFailed, outcomeNotSent:
			if out.Complete {
				out.Complete, out.missing = false, unit.Problems[0].Code
			}
		}
	}
	if exit == ExitOK && !out.Complete {
		exit = ExitUsage
	}
	return out, exit
}

// show prints the result and returns the exit code.
func (r *authorRun) show(out authorJSON, exit int, asJSON bool) int {
	if asJSON {
		if out.Units == nil {
			out.Units = []*authorUnit{}
		}
		if out.Changes == nil {
			out.Changes = []sync.Change{}
		}
		// run has printed those of the composition for a person.
		out.Diagnostics = append(append([]diag.Diagnostic{}, r.warnings...), out.Diagnostics...)
		if err := r.app.writeJSON(out, "  "); err != nil {
			return r.app.fail(r.name, false, refuse(ExitUsage, CodeWriteFailed, "%v", err))
		}
		return exit
	}
	r.print(out)
	if !out.Complete {
		// The last line of a run without all its answers has the code of the
		// first one that is missing, as every refusal ends in its code.
		r.app.errf("dkcp %s: incomplete: not every unit was processed [%s]\n", r.name, out.missing)
	}
	return exit
}

// writeSummaries writes the files of the summaries and returns their paths.
func (r *authorRun) writeSummaries() ([]string, *refusal) {
	files := []string{}
	for _, unit := range r.units {
		if unit.file == nil {
			continue
		}
		name, _ := sync.SummaryPath(unit.ID)
		if refused := writeSummary(r.p.root, r.beside(name), unit.file); refused != nil {
			return files, refused
		}
		files = append(files, name)
	}
	return files, nil
}

func usageOf(u author.Usage) authorUsageJSON {
	count := func(t author.TokenCount) *uint64 {
		if !t.Known() {
			return nil
		}
		return &t.Sum
	}
	return authorUsageJSON{Calls: u.Calls, Bytes: u.Bytes, InputTokens: count(u.InputTokens), OutputTokens: count(u.OutputTokens), CacheHits: u.CacheHits}
}

// print writes the result for a person.
func (r *authorRun) print(out authorJSON) {
	for _, unit := range out.Units {
		cached := ""
		if unit.Cached {
			cached = ", cached"
		}
		r.app.outf("%s: unit %s (%s): %s%s\n", r.path, unit.ID, unit.Path, outcomeText(unit.Outcome), cached)
		for _, p := range unit.Problems {
			if at := cmp.Or(p.Field, p.Case); at != "" {
				r.app.outf("  %s: %s [%s]\n", at, p.Message, p.Code)
			} else {
				r.app.outf("  %s [%s]\n", p.Message, p.Code)
			}
		}
		if unit.Comment != "" {
			r.app.outf("  LLM comment: %s\n", unit.Comment)
		}
		if unit.ShownBytes < unit.TotalBytes {
			r.app.outf("  document truncated: %d of %d bytes sent to the LLM\n", unit.ShownBytes, unit.TotalBytes)
		}
		if unit.Summary != "" {
			for line := range strings.Lines(unit.Summary) {
				r.app.outf("  | %s\n", strings.TrimSuffix(line, "\n"))
			}
		}
		r.printCases(unit)
		r.printProposal(unit)
		if unit.Outcome == outcomeAccurate {
			r.app.outf("  no change; read the document, then run: %s\n", acceptLine(r.path, reviewJSON{Unit: unit.ID, ContentHash: unit.ContentHash}))
		}
	}
	writeChanges(r.app.out(), r.path, out.Changes)
	writeDiagnostics(r.app.out(), r.path, out.Diagnostics)
	for _, name := range out.Files {
		r.app.outf("%s: written\n", name)
	}
	if out.Measurement != nil {
		r.printMeasurement(out.Measurement)
	}
	u := out.Usage
	// What the run changes: fields of the manifest, or cases.
	where, what, next := r.path, plural(len(out.Changes), "change"), "review each unit, then run \"dkcp accept\""
	if r.op == author.OpEvalGenerate {
		where, what, next = r.cases.path, plural(r.cases.added, "case"), "review each case, then delete its "+eval.ReviewField+" line"
	}
	if out.Index != nil {
		where, what, next = out.Index.File, plural(out.Index.Vectors, "embedding"), "query with \"dkcp query --scorer hybrid\""
	}
	switch out.Verdict {
	case verdictNothingToDo:
		r.app.outf("%s: no unit to %s\n", r.path, r.does)
		return
	case verdictDryRun:
		r.app.outf("%s: dry run: %s with %d bytes would be sent to %s, model %s\n", r.path, plural(u.Calls, "call"), u.Bytes, providerName(r.settings.config), out.Model)
		if u.Calls > r.settings.maxCalls {
			r.app.outf("%s: the run would exceed --max-calls %d\n", r.path, r.settings.maxCalls)
		}
		return
	case verdictChanges:
		r.app.outf("%s: %s, not written; write with --write\n", where, what)
	case verdictWritten:
		r.app.outf("%s: %s written; %s\n", where, what, next)
	default:
		r.app.outf("%s: nothing to change\n", r.path)
	}
	tokens := ""
	if u.InputTokens != nil && u.OutputTokens != nil {
		tokens = " (" + plural(int(*u.InputTokens), "input token") + ", " + plural(int(*u.OutputTokens), "output token") + ")"
	}
	if r.op == author.OpIndex && u.InputTokens != nil {
		tokens = " (" + plural(int(*u.InputTokens), "input token") + ")"
	}
	r.app.outf("%s: %s, %d bytes sent%s, %s\n", r.path, plural(u.Calls, "call"), u.Bytes, tokens, plural(u.CacheHits, "cached response"))
}
