package catalog

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/cmd/dkcp/internal/terms"
	"github.com/descoped/dkcp/cmd/dkcp/internal/usage"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
	"github.com/descoped/dkcp/signature"
	"github.com/descoped/dkcp/trust"
	"github.com/descoped/dkcp/validate"
)

// Codes of the *mcpserver.StartError that Open returns. An allowlist that
// exists and cannot be read has the code trust.CodeAllowlistUnreadable, an
// unknown scorer query.CodeScorerUnknown, and a manifest above
// document.DefaultMaxBytes diag.TooLarge, as in every other command.
const (
	// CodeManifestNotFound means there is no file at the manifest's path.
	CodeManifestNotFound = "manifest_not_found"
	// CodeManifestUnreadable means the file cannot be read, is not a regular
	// file, or is a symbolic link that leaves its directory.
	CodeManifestUnreadable = "manifest_unreadable"
	// CodeManifestInvalid means the manifest has at least one validation
	// error. The reasons name the first of them.
	CodeManifestInvalid = "manifest_invalid"
	// CodeAllowlistNotFound means the operator named an allowlist file that
	// does not exist.
	CodeAllowlistNotFound = "allowlist_not_found"
)

// Codes of a [Warning], besides the codes of package trust.
const (
	// CodeCompositionNotResolved (warning): the manifest includes other
	// manifests (SPEC §3.11), and this one only is read. The units the includes
	// supply are not served, and a search neither finds them nor lists them as
	// left out.
	CodeCompositionNotResolved = "composition_not_resolved"
	// CodeFederationNotResolved (warning): the manifest has a manifests block: the
	// units of the manifests it names are not served.
	CodeFederationNotResolved = "federation_not_resolved"
	// CodeOriginUnreadable (warning): the manifest is in a checkout whose origin
	// cannot be read. The origin is then unknown, and the manifest is refused
	// when the allowlist has a scope.
	CodeOriginUnreadable = "origin_unreadable"
)

// Codes in the log when a file that the verdict was made from changes.
const (
	// CodeManifestChanged (warning): the manifest file changed after the
	// server read it. The version that was judged stays served until a restart.
	CodeManifestChanged = "manifest_changed"
	// CodeEnvelopeChanged (warning): the signature envelope changed after the
	// manifest was judged. The verdict stays as it was until a restart.
	CodeEnvelopeChanged = "envelope_changed"
	// CodeAllowlistChanged (warning): the allowlist changed after the manifest
	// was judged. A key that was removed or revoked counts until a restart.
	CodeAllowlistChanged = "allowlist_changed"
)

// maxListedErrors is the number of validation errors a refusal names.
const maxListedErrors = 10

// recordTimeout bounds one write to the usage log.
const recordTimeout = 5 * time.Second

// Options configure Open. The zero value reads no allowlist, takes the origin
// from the checkout, chooses the scorer by the request and records nothing.
type Options struct {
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

// Catalog is the catalog of one manifest. It is safe for concurrent use.
type Catalog struct {
	root     *os.Root
	model    *manifest.Manifest
	decision trust.Decision
	desc     mcpserver.Manifest
	units    []mcpserver.Unit
	warnings []Warning
	files    []*watched

	scorer   string
	recorder usage.Recorder
	now      func() time.Time
	log      *slog.Logger

	// position is the index of each served unit in engine, which holds the
	// same units prepared for the query engine.
	position map[string]int
	engine   []manifest.Unit
	indexes  indexCache
	// tokens is the sum of the token estimates of all units.
	tokens int
	// slots bounds the file reads and the queries that run at one time,
	// those of a cancelled call that still run included.
	slots chan struct{}
	// logged holds the codes of the recorder that are in the log.
	logged sync.Map
}

var _ mcpserver.Catalog = (*Catalog)(nil)

// Open opens the manifest at path. Every error but that of a cancelled
// context is a *mcpserver.StartError with a stable code.
//
// A manifest whose trust tier is failed is opened without an error, so that
// the server refuses it with its own code and names the reasons. Such a
// catalog has no units and its Read refuses everything.
func Open(ctx context.Context, path string, opts Options) (*Catalog, error) {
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
		return nil, refuse(query.CodeScorerUnknown, "the scorer is %q; want %s, %s or %s",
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

	dir, name := filepath.Dir(path), filepath.Base(path)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, unreadable(err)
	}
	c.root = root
	if err := c.open(ctx, dir, name, opts); err != nil {
		root.Close()
		return nil, err
	}
	return c, nil
}

func (c *Catalog) open(ctx context.Context, dir, name string, opts Options) error {
	data, info, err := readFile(c.root, name, int64(document.DefaultMaxBytes))
	if err != nil {
		return unreadable(err)
	}
	c.watch(CodeManifestChanged, name, int64(document.DefaultMaxBytes), data, info, nil)

	now := c.now()
	doc, diags := document.Parse(data, document.Limits{})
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
		Manifest: data,
		Model:    c.model,
		Now:      now,
		Options:  trust.Options{AllowDerivedOrigin: opts.AllowDerivedOrigin},
	}
	// The state to compare with later is read first. When the file changes
	// between the two reads, the next request reports it.
	envelope := name + signature.EnvelopeSuffix
	data, info, err = readFile(c.root, envelope, signature.MaxEnvelopeSize)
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
		c.warn(CodeOriginUnreadable, "the manifest is in a git checkout whose origin remote cannot be read; name the origin with --origin")
	}
	if opts.input != nil {
		opts.input(&in)
	}
	c.decision = trust.Decide(in)
	for _, w := range c.decision.Warnings {
		c.warn(w.Code, "%s", w.Detail)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	c.describe(in.Allowlist)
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
			return trust.Allowlist{}, refuse(CodeAllowlistNotFound, "there is no allowlist file at %s", opts.Allowlist)
		}
		return trust.Allowlist{}, refuse(string(trust.CodeAllowlistUnreadable), "the allowlist cannot be read: %v", err)
	}
	defer root.Close()
	if _, err := root.Lstat(name); errors.Is(err, fs.ErrNotExist) && !opts.AllowlistOptional {
		return trust.Allowlist{}, refuse(CodeAllowlistNotFound, "there is no allowlist file at %s", opts.Allowlist)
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

// Close releases the manifest's directory. A Read after Close fails.
func (c *Catalog) Close() error { return c.root.Close() }

// Manifests returns the one manifest of the catalog.
func (c *Catalog) Manifests(ctx context.Context) ([]mcpserver.Manifest, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return []mcpserver.Manifest{c.desc}, nil
}

// Units returns the units of the manifest in declaration order. A unit that
// repeats an id is left out, and so is one without an id. Those of a manifest
// with the tier failed are none.
func (c *Catalog) Units(ctx context.Context, manifestID string) ([]mcpserver.Unit, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if manifestID != "" {
		return nil, fmt.Errorf("the catalog has no manifest %q", manifestID)
	}
	return slices.Clone(c.units), nil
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
		c.log.Warn("the usage log did not take an event; this is logged once", "code", code, "error", err)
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
		return refuse(string(diag.TooLarge), "the manifest is larger than %d bytes", document.DefaultMaxBytes)
	}
	return refuse(CodeManifestUnreadable, "the manifest cannot be read: %v", err)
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
		e.Message = "the manifest cannot be read as a manifest"
		return e
	}
	e.Message = fmt.Sprintf("the manifest has %d errors; the first:", count)
	return e
}
