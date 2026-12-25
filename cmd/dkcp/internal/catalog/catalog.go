package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/descoped/dkcp/cmd/dkcp/internal/composed"
	"github.com/descoped/dkcp/cmd/dkcp/internal/federated"
	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/cmd/dkcp/internal/terms"
	"github.com/descoped/dkcp/cmd/dkcp/internal/truststate"
	"github.com/descoped/dkcp/cmd/dkcp/internal/usage"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
	"github.com/descoped/dkcp/signature"
	"github.com/descoped/dkcp/temporal"
	"github.com/descoped/dkcp/trust"
	"github.com/descoped/dkcp/validate"
)

// Codes of the *mcpserver.StartError that Open returns. An allowlist that
// exists and cannot be read has the code trust.CodeAllowlistUnreadable, an
// unknown scorer query.CodeScorerUnknown, and a manifest above
// document.DefaultMaxBytes diag.TooLarge, as in every other command.
const (
	// CodeManifestNotFound: no file exists at the path of the manifest.
	CodeManifestNotFound = "manifest_not_found"
	// CodeManifestUnreadable: the manifest file cannot be read, is not a regular
	// file, or is a symbolic link to a file outside its directory.
	CodeManifestUnreadable = "manifest_unreadable"
	// CodeManifestInvalid: the manifest has at least one validation error. The
	// reasons list the first errors.
	CodeManifestInvalid = "manifest_invalid"
	// CodeAllowlistNotFound: the configured allowlist file does not exist.
	CodeAllowlistNotFound = "allowlist_not_found"
)

// Codes of a [Warning], besides the codes of package trust.
const (
	// CodeFederationNotResolved (warning): the manifest has a manifests block,
	// and the units of the declared manifests are not served. --federation-scope
	// declared serves them from their local mirrors.
	CodeFederationNotResolved = "federation_not_resolved"
	// CodeOriginUnreadable (warning): the manifest is in a Git checkout, and its
	// origin cannot be read. The origin is unknown, and the manifest is refused
	// when the allowlist has a scope.
	CodeOriginUnreadable = "origin_unreadable"
)

// Codes in the log when a file that the verdict was made from changes.
const (
	// CodeManifestChanged (warning): the manifest file, an included manifest or
	// the local mirror of a declared manifest changed after the server read it.
	// The server continues to serve the version that it validated until a
	// restart.
	CodeManifestChanged = "manifest_changed"
	// CodeEnvelopeChanged (warning): the signature envelope changed after the
	// trust evaluation. The result of the evaluation applies until a restart.
	CodeEnvelopeChanged = "envelope_changed"
	// CodeAllowlistChanged (warning): the allowlist changed after the trust
	// evaluation. A removed or revoked key remains accepted until a restart.
	CodeAllowlistChanged = "allowlist_changed"
)

// maxListedErrors is the number of validation errors a refusal names.
const maxListedErrors = 10

// recordTimeout bounds one write to the usage log.
const recordTimeout = 5 * time.Second

// Options configure Open. The zero value reads no allowlist, takes the origin
// from the checkout, chooses the scorer by the request and records nothing.
type Options struct {
	// Root is the directory that holds the manifest and the manifests it
	// includes. Empty means the directory of the manifest. An include outside
	// it is refused.
	Root string
	// Allowlist is the path of the operator's allowlist file; empty means no
	// allowlist. A file that does not exist is refused, unless
	// AllowlistOptional is set: it then is an allowlist with no keys.
	Allowlist         string
	AllowlistOptional bool
	// Origin is where the operator says the manifest comes from, such as
	// "github.com/Acme/lib" (asserted evidence). When it is empty the origin
	// is that of the checkout the manifest is in (derived evidence), or
	// unknown. It is never fetched: the catalog opens no connection.
	Origin string
	// AllowDerivedOrigin accepts derived evidence for the tier trusted. See
	// trust.Options.
	AllowDerivedOrigin bool
	// Federated also serves the manifests that the manifest declares in its
	// manifests block, from their local mirrors. The catalog reads each mirror
	// once, when it is opened, and opens no connection. Without it the block is
	// listed and not read.
	Federated bool
	// Rollback is the state of the rollback check; nil means that the check is
	// off. With it, a manifest that is older than one accepted before has the
	// tier failed, and a state that cannot be used refuses the manifest. The check
	// is not made for a declared manifest, which is therefore at most known.
	Rollback *truststate.Store
	// Scorer is terms.ScorerAuto, query.ScorerBaseline or query.ScorerGuarded;
	// empty means terms.ScorerAuto.
	Scorer string
	// Recorder receives a usage event for each search and each unit read; nil
	// records nothing. The caller closes it.
	Recorder usage.Recorder
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	// Logger receives what an operator should know while the server runs; nil
	// discards it.
	Logger *slog.Logger

	// input lets a test set what the command has no flag for, and unchecked
	// lets it open a fixture about a unit declaration that does not validate.
	input     func(*trust.Input)
	unchecked bool
}

// Warning is something the operator should know about a manifest that is
// served. Message can hold text of the manifest.
type Warning struct {
	Code    string
	Message string
}

// Catalog is the catalog of one manifest and, when Options.Federated is set, of
// those it declares. It is safe for concurrent use.
type Catalog struct {
	// tree is the directory tree that the manifests are read from, and root
	// the directory of the manifest in it, for its own units.
	tree, root *os.Root
	// model is the manifest that is served: the composed one when the
	// manifest has a composition. decision is about the bytes of the manifest
	// itself, and holds its own model.
	model    *manifest.Manifest
	decision trust.Decision
	// composed is the resolved composition, or nil, and dirs the directory of
	// each manifest of it that a unit is read from, by its index in the
	// sources of the composition.
	composed *composed.Resolution
	dirs     map[int]*os.Root
	desc     mcpserver.Manifest
	units    []mcpserver.Unit
	// sources are the declared manifests that are served or refused by their
	// tier, in declaration order.
	sources  []*source
	warnings []Warning
	files    []*watched
	// manifests are the paths in tree of every manifest that was read, and of
	// every local mirror that was asked for.
	manifests []string

	scorer   string
	recorder usage.Recorder
	now      func() time.Time
	log      *slog.Logger

	// index is the index of each unit in the units of model, by its id.
	index map[string]int
	// position is the index of each served unit in engine, which holds the
	// same units prepared for the query engine: those of the manifest itself,
	// then those of each source.
	position map[mcpserver.UnitRef]int
	engine   []manifest.Unit
	indexes  indexCache
	// tokens is the sum of the token estimates of all units, those of the
	// sources included.
	tokens int
	// slots bounds the file reads and the queries that run at one time,
	// those of a cancelled call that still run included.
	slots chan struct{}
	// logged holds the codes of the recorder that are in the log.
	logged sync.Map
}

var _ mcpserver.Catalog = (*Catalog)(nil)

// Open opens the manifest at manifestPath. Every error but that of a cancelled
// context is a *mcpserver.StartError with a stable code.
//
// A manifest whose trust tier is failed is opened without an error, so that
// the server refuses it with its own code and names the reasons. Such a
// catalog has no units and its Read refuses everything.
func Open(ctx context.Context, manifestPath string, opts Options) (*Catalog, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c := &Catalog{
		scorer:   opts.Scorer,
		recorder: opts.Recorder,
		now:      opts.Now,
		log:      opts.Logger,
		slots:    make(chan struct{}, 4*max(4, runtime.GOMAXPROCS(0))),
	}
	switch c.scorer {
	case "":
		c.scorer = terms.ScorerAuto
	case terms.ScorerAuto, query.ScorerBaseline, query.ScorerGuarded:
	default:
		return nil, refuse(query.CodeScorerUnknown, "unknown scorer %q; expected %s, %s or %s",
			c.scorer, terms.ScorerAuto, query.ScorerBaseline, query.ScorerGuarded)
	}
	if c.recorder == nil {
		c.recorder = usage.Nop{}
	}
	if c.now == nil {
		c.now = time.Now
	}
	if c.log == nil {
		c.log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}

	tree, full, err := composed.OpenRoot(manifestPath, opts.Root)
	switch {
	case errors.Is(err, composed.ErrOutsideRoot):
		return nil, refuse(composed.CodeManifestOutsideRoot, "%v", err)
	case err != nil:
		return nil, unreadable(err)
	}
	c.tree = tree
	if err := c.open(ctx, filepath.Dir(manifestPath), full, opts); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// open reads and judges the manifest at full, its path in the tree. dir is
// its directory as the operator named it.
func (c *Catalog) open(ctx context.Context, dir, full string, opts Options) error {
	name := path.Base(full)
	var err error
	if c.root, err = c.tree.OpenRoot(filepath.FromSlash(path.Dir(full))); err != nil {
		return unreadable(err)
	}
	// Everything below is about these bytes: the manifest is read once.
	written, info, err := readFile(c.root, name, int64(document.DefaultMaxBytes))
	if err != nil {
		return unreadable(err)
	}
	c.manifests = []string{full}
	c.watch(CodeManifestChanged, name, int64(document.DefaultMaxBytes), written, info, nil)

	now := c.now()
	doc, diags := document.Parse(written, document.Limits{})
	if doc != nil {
		var found []diag.Diagnostic
		c.model, found = manifest.FromDocument(doc)
		diags = append(diags, found...)
	}
	if c.model != nil {
		// Without a root: a unit whose file is missing or has another hash is
		// refused when it is read, and takes no other unit with it.
		diags = append(diags, validate.Validate(c.model, validate.Options{Now: now})...)
	}
	if c.model == nil || diag.HasErrors(diags) && !opts.unchecked {
		return invalid(diags)
	}
	for _, d := range diags {
		if d.Code == diag.DuplicateUnitID {
			c.warn(string(d.Code), "%s", d)
		}
	}

	in := trust.Input{
		Manifest: written,
		Model:    c.model,
		Now:      now,
		Options:  trust.Options{AllowDerivedOrigin: opts.AllowDerivedOrigin},
	}
	// The state to compare with later is read first. When the file changes
	// between the two reads, the next request reports it.
	envelope := name + signature.EnvelopeSuffix
	data, info, err := readFile(c.root, envelope, signature.MaxEnvelopeSize)
	c.watch(CodeEnvelopeChanged, envelope, signature.MaxEnvelopeSize, data, info, err)
	in.Envelope = trust.ReadEnvelope(c.root, name)
	if in.Allowlist, err = c.readAllowlist(opts); err != nil {
		return err
	}
	if opts.Origin != "" {
		in.Origin = trust.Origin{Value: opts.Origin, Evidence: trust.EvidenceAsserted}
	} else if in.Origin, err = checkoutOrigin(dir); err != nil {
		// Where the origin is known to exist and cannot be told, a pin could
		// apply that nobody would see.
		in.Options.RefuseUnknownOrigin = true
		c.warn(CodeOriginUnreadable, "the origin remote of the git checkout cannot be read; set the origin with --origin")
	}
	if opts.input != nil {
		opts.input(&in)
	}
	if c.decision, err = c.decide(ctx, in, opts.Rollback); err != nil {
		return err
	}
	for _, w := range c.decision.Warnings {
		c.warn(w.Code, "%s", w.Detail)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	declaring := c.model
	// The composition is resolved from the bytes that were judged, and before
	// any unit gets a tier (SPEC.md:1237). A manifest that is refused is not
	// composed: nothing it names is read.
	if c.decision.ServingAllowed() && composed.Needed(c.model) {
		if err := c.compose(ctx, full, written, now); err != nil {
			return err
		}
	}
	if c.decision.ServingAllowed() {
		c.model = composed.WithEstimates(c.tree, full, c.model, c.composed)
	}
	c.describe(in.Allowlist, opts.Federated)
	if !opts.Federated || !c.decision.ServingAllowed() {
		return nil
	}
	return c.federate(ctx, federated.Input{
		// As written: the manifests block of an included manifest is not carried.
		Manifest: declaring, Root: c.tree, Name: full, Decision: c.decision,
		Allowlist: in.Allowlist, RollbackCheck: opts.Rollback != nil, At: temporal.Day(now), Now: now,
	})
}

// decide judges the manifest, with the rollback check when there is a state for it.
func (c *Catalog) decide(ctx context.Context, in trust.Input, store *truststate.Store) (trust.Decision, error) {
	if store == nil {
		return trust.Decide(in), nil
	}
	out, err := store.Decide(ctx, c.tree.Name(), in, false)
	if ctxErr := ctx.Err(); err != nil && ctxErr != nil {
		return trust.Decision{}, ctxErr
	}
	if err != nil {
		return trust.Decision{}, refuse(string(truststate.CodeOf(err)), "the rollback check failed: %v", err)
	}
	if out.Created {
		c.warn(string(truststate.CodeCreated), "%s", out.CreatedText(*store))
	}
	if advice := truststate.Advice(out.Decision, in.Manifest); advice != "" {
		out.Decision.Detail += ". " + advice
	}
	return out.Decision, nil
}

// compose resolves the composition of data and puts the composed manifest in
// the place of the manifest as written. Part of a composition is never served:
// without an exclude or an override the client would see a unit that the
// author took out or limited.
func (c *Catalog) compose(ctx context.Context, full string, data []byte, now time.Time) error {
	resolved, failed := composed.Resolve(ctx, c.tree, full, data, now)
	if err := ctx.Err(); err != nil {
		return err
	}
	if failed != nil {
		if failed.Code == composed.CodeInvalid {
			return invalid(failed.Diagnostics)
		}
		return uncomposed(failed)
	}
	for _, d := range resolved.Warnings() {
		c.warn(string(d.Code), "%s", d)
	}
	c.composed, c.model, c.dirs = resolved, resolved.Manifest, map[int]*os.Root{}
	for _, from := range resolved.Units {
		if !from.Included || c.dirs[from.PathBase] != nil {
			continue
		}
		dir, err := c.tree.OpenRoot(filepath.FromSlash(path.Dir(resolved.Sources[from.PathBase].ID.Name)))
		if err != nil {
			return unreadable(err)
		}
		c.dirs[from.PathBase] = dir
	}
	for i := range resolved.Sources {
		if source := &resolved.Sources[i]; !source.Entry {
			c.manifests = append(c.manifests, source.ID.Name)
			c.watchTree(CodeManifestChanged, source.ID.Name, int64(document.DefaultMaxBytes), stateRead(source.Digest))
		}
	}
	return nil
}

// readAllowlist reads the operator's allowlist. A file that exists and
// cannot be parsed is not an error here: trust gives every manifest the tier
// failed for it, with the reason.
func (c *Catalog) readAllowlist(opts Options) (trust.Allowlist, error) {
	if opts.Allowlist == "" {
		return trust.Allowlist{}, nil
	}
	dir, name := filepath.Dir(opts.Allowlist), filepath.Base(opts.Allowlist)
	data, info, err := readPath(opts.Allowlist, trust.MaxAllowlistSize)
	c.files = append(c.files, newWatched(CodeAllowlistChanged, name,
		func() (fs.FileInfo, error) { return os.Stat(opts.Allowlist) },
		func() ([]byte, fs.FileInfo, error) { return readPath(opts.Allowlist, trust.MaxAllowlistSize) },
		data, info, err))

	root, err := os.OpenRoot(dir)
	if err != nil {
		// A dangling link in the place of the directory is a directory that
		// cannot be read, not the absence of one.
		if _, linkErr := os.Lstat(dir); errors.Is(linkErr, fs.ErrNotExist) {
			if opts.AllowlistOptional {
				return trust.Allowlist{}, nil
			}
			return trust.Allowlist{}, refuse(CodeAllowlistNotFound, "the allowlist %s does not exist", opts.Allowlist)
		}
		return trust.Allowlist{}, refuse(string(trust.CodeAllowlistUnreadable), "the allowlist cannot be read: %v", err)
	}
	defer root.Close()
	if _, err := root.Lstat(name); errors.Is(err, fs.ErrNotExist) && !opts.AllowlistOptional {
		return trust.Allowlist{}, refuse(CodeAllowlistNotFound, "the allowlist %s does not exist", opts.Allowlist)
	}
	list, _ := trust.ReadAllowlist(root, name)
	return list, nil
}

// watch adds a file of the manifest's directory to the files whose change is
// reported.
func (c *Catalog) watch(code, name string, limit int64, data []byte, info fs.FileInfo, err error) {
	c.files = append(c.files, newWatched(code, name,
		func() (fs.FileInfo, error) { return c.root.Stat(name) },
		func() ([]byte, fs.FileInfo, error) { return readFile(c.root, name, limit) },
		data, info, err))
}

// watchTree adds a file of the tree that another package read, with the state it
// had then. There is no information about the file, so the first request reads it
// once more.
func (c *Catalog) watchTree(code, name string, limit int64, state fileState) {
	w := newWatched(code, name,
		func() (fs.FileInfo, error) { return c.tree.Stat(filepath.FromSlash(name)) },
		func() ([]byte, fs.FileInfo, error) { return readFile(c.tree, filepath.FromSlash(name), limit) },
		nil, nil, nil)
	w.state = state
	c.files = append(c.files, w)
}

// stateRead is the state of a file with a SHA-256 digest.
func stateRead(d integrity.Digest) fileState {
	state := fileState{kind: "read"}
	if n, err := hex.Decode(state.digest[:], []byte(d.Value)); err != nil || n != sha256.Size {
		state.kind = "unreadable" // Cannot happen: the digest is a SHA-256.
	}
	return state
}

func (c *Catalog) checkFiles() {
	for _, f := range c.files {
		f.check(c.log)
	}
}

func (c *Catalog) warn(code, format string, args ...any) {
	c.warnings = append(c.warnings, Warning{Code: code, Message: fmt.Sprintf(format, args...)})
}

// Warnings returns what the operator should know about the manifest, in the
// order it was found. It does not change while the catalog is open.
func (c *Catalog) Warnings() []Warning { return slices.Clone(c.warnings) }

// Close releases the directories of the manifests. A Read after Close fails.
func (c *Catalog) Close() error {
	var errs []error
	for _, dir := range c.dirs {
		errs = append(errs, dir.Close())
	}
	for _, s := range c.sources {
		if s.root != nil {
			errs = append(errs, s.root.Close())
		}
	}
	if c.root != nil {
		errs = append(errs, c.root.Close())
	}
	return errors.Join(append(errs, c.tree.Close())...)
}

// Manifests returns the manifest of the catalog and the declared ones that it
// has read, in declaration order.
func (c *Catalog) Manifests(ctx context.Context) ([]mcpserver.Manifest, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	manifests := []mcpserver.Manifest{c.desc}
	for _, s := range c.sources {
		manifests = append(manifests, s.desc)
	}
	return manifests, nil
}

// Units returns the units of a manifest in declaration order. A unit that
// repeats an id is left out, and so is one without an id. Those of a manifest
// with the tier failed are none.
func (c *Catalog) Units(ctx context.Context, manifestID string) ([]mcpserver.Unit, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if manifestID == "" {
		return slices.Clone(c.units), nil
	}
	if s := c.sourceOf(manifestID); s != nil {
		return slices.Clone(s.units), nil
	}
	return nil, fmt.Errorf("the catalog has no manifest %q", manifestID)
}

// await runs f and returns its result, or the context's error as soon as the
// context ends. A read of a file cannot be cancelled, so f then runs on
// without a caller and keeps its slot until it ends.
func await[T any](ctx context.Context, slots chan struct{}, f func() (T, error)) (T, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	select {
	case slots <- struct{}{}:
	case <-ctx.Done():
		return zero, ctx.Err()
	}
	type result struct {
		value T
		err   error
	}
	done := make(chan result, 1)
	go func() {
		defer func() { <-slots }()
		defer func() {
			// A panic here would end the process: the server recovers in the
			// goroutine of the call only.
			if p := recover(); p != nil {
				done <- result{err: fmt.Errorf("panic in the catalog: %v", p)}
			}
		}()
		value, err := f()
		done <- result{value, err}
	}()
	select {
	case r := <-done:
		return r.value, r.err
	case <-ctx.Done():
		return zero, ctx.Err()
	}
}

// record hands an event to the usage recorder. Whatever the recorder says,
// the answer to the client stands; each kind of failure is logged once.
func (c *Catalog) record(ctx context.Context, e usage.Event) {
	e.Time = c.now()
	e.Project = c.desc.Project
	// The work is done and its result is on the way to the client, so the event
	// counts also when the client goes away now.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	err := c.recorder.Record(ctx, e)
	if err == nil {
		return
	}
	code := usage.CodeOf(err)
	if _, seen := c.logged.LoadOrStore(code, true); !seen {
		c.log.Warn("writing to the usage log failed; further errors with this code are not logged", "code", code, "error", err)
	}
}

func refuse(code, format string, args ...any) error {
	return &mcpserver.StartError{Code: code, Message: fmt.Sprintf(format, args...)}
}

func unreadable(err error) error {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return refuse(CodeManifestNotFound, "%v", err)
	case errors.Is(err, errFileTooLarge):
		return refuse(string(diag.TooLarge), "the manifest exceeds %d bytes", document.DefaultMaxBytes)
	}
	return refuse(CodeManifestUnreadable, "the manifest cannot be read: %v", err)
}

// uncomposed is the refusal of a manifest whose composition fails. It has the
// code of the composition error and names the first errors.
func uncomposed(f *composed.Failure) error {
	e := &mcpserver.StartError{Code: f.Code, Message: "the composition of the manifest cannot be resolved; errors:"}
	for i, d := range f.Diagnostics {
		if i == maxListedErrors {
			break
		}
		e.Reasons = append(e.Reasons, d.String())
	}
	return e
}

// invalid is the refusal of a manifest with errors. It names the first ones.
func invalid(diags []diag.Diagnostic) error {
	e := &mcpserver.StartError{Code: CodeManifestInvalid}
	count := 0
	for _, d := range diags {
		if d.Severity != diag.SeverityError {
			continue
		}
		if count++; count <= maxListedErrors {
			e.Reasons = append(e.Reasons, d.String())
		}
	}
	if count == 0 {
		e.Message = "the manifest cannot be parsed"
		return e
	}
	e.Message = fmt.Sprintf("the manifest has %d errors; first errors:", count)
	return e
}
