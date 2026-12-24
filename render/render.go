package render

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"

	"github.com/descoped/dkcp/compose"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/temporal"
	"github.com/descoped/dkcp/trust"
)

const (
	// Renderer names this renderer and the version of its rules in render.renderer. It changes whenever the output
	// for some input changes, so that equal inputs and an equal Renderer always mean equal bytes (C1).
	Renderer = "dkcp-render 2"
	// Schema is the render schema the whitelist follows: the $id of schema/render-schema.json of the
	// specification at v0.34.0.
	Schema = "kcp-render-schema-0.3"
)

// The limits a zero [Options] applies. The specification gives none.
const (
	// DefaultMaxOutputBytes is the largest output, 16 MiB.
	DefaultMaxOutputBytes = 16 << 20
	// DefaultMaxHashBytes is the most bytes read to verify the content hashes of all units together, 4 GiB.
	DefaultMaxHashBytes = integrity.DefaultMaxRunBytes
	// DefaultMaxHashEntries is the most directory entries listed to verify them.
	DefaultMaxHashEntries = integrity.DefaultMaxRunEntries
)

// Options are the consumer's settings. The zero value applies the defaults.
type Options struct {
	// AsOf is the day or the instant that validity windows are judged at, made with temporal.ParseBound,
	// temporal.Day or temporal.Instant. The zero Bound is no instant: a unit whose window would have to be judged
	// is then a pointer.
	AsOf temporal.Bound
	// SensitivityMax leaves out every unit above this level, and every unit whose sensitivity is not declared or
	// cannot be read. Empty means no ceiling: a unit marked confidential or restricted is then a pointer.
	SensitivityMax string
	// ApprovedUnits are the ids of the units for which the consumer states that a person approved that agents load
	// them. It lifts the reason unit_approval_required and no other. An id that names no unit of the output refuses
	// the render.
	ApprovedUnits []string
	// RequireUnitHashes makes a verified content hash a condition of load_eligible true (SPEC.md §4.21.2).
	RequireUnitHashes bool
	// Hasher holds the limits for the content of one unit. Its Manifest and Budget fields are not read.
	Hasher integrity.Hasher
	// MaxHashBytes is the budget of bytes read to verify all content hashes, and MaxHashEntries the budget of
	// directory entries listed for that. When content does not fit in one of them the render is refused. Content
	// that several units name is read once, see integrity.Budget.
	MaxHashBytes   int64
	MaxHashEntries int
	// MaxOutputBytes is the largest output.
	MaxOutputBytes int
}

// Input is everything a render depends on. Render reads nothing else.
type Input struct {
	// Manifest is the manifest, parsed from the bytes that Decision judged: the value of trust.Input.Model.
	Manifest *manifest.Manifest
	// Decision is the trust decision for Manifest.
	Decision trust.Decision
	// Composition is the result of compose.ComposeBytes for the same bytes. It is required when the manifest has a
	// composition block and is not read when it has none.
	Composition *compose.Result
	// Root is the directory tree the manifest sits in; an included manifest must be in it too. The content of the
	// units is read through it to verify hashes. Without a root every unit is a pointer. Render does not close it.
	Root *os.Root
	// ManifestPath is the path of the manifest in Root, with forward slashes. Empty means "knowledge.yaml". Only
	// its last element is written to the output, so the render does not depend on where the tree lies.
	ManifestPath string
	// AllowlistName names the consumer's allowlist file in trust.signature.key_source. Only its last element is
	// written, because the output is read by agents and a path names the consumer's home directory.
	AllowlistName string
	// Options are the consumer's settings.
	Options Options
}

// Error is the refusal to render. No output exists.
type Error struct {
	// Code is stable: one of the first group of the codes in diag/codes_render.go.
	Code diag.Code
	// Detail is text for people.
	Detail string
	// Diagnostics are the errors of the composition, for the code render_composition_unresolved.
	Diagnostics []diag.Diagnostic
}

// Error implements the error interface.
func (e *Error) Error() string { return string(e.Code) + ": " + e.Detail }

// CodeOf returns the code of a refusal, or "" for any other error.
func CodeOf(err error) diag.Code {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func refuse(code diag.Code, format string, args ...any) error {
	return &Error{Code: code, Detail: fmt.Sprintf(format, args...)}
}

// Result is a finished render.
type Result struct {
	// Output is the artifact: UTF-8 YAML that ends in a line feed.
	Output []byte
	// Units has one entry for each unit in the output, in the same order.
	Units []Unit
	// Pointers counts the units with load_eligible false by the first of their reasons, sorted by reason.
	Pointers []Count
	// Dropped and Quarantined are the records of the output.
	Dropped     []Drop
	Quarantined []Quarantine
	// Stats are the leaf counts of the output.
	Stats Stats
}

// Unit is what was decided for one unit in the output.
type Unit struct {
	// ID is the id as it is in the output. It is empty when the id was withheld.
	ID string `json:"id,omitempty"`
	// Index is the position of the unit in the manifest, or in the composed manifest.
	Index int `json:"index"`
	// Included says the unit comes from an included manifest.
	Included bool `json:"included,omitempty"`
	// LoadEligible is the value of load_eligible.
	LoadEligible bool `json:"load_eligible"`
	// Reasons are the codes that make the unit a pointer, in the fixed order of the rules. It is empty exactly when
	// LoadEligible is true.
	Reasons []string `json:"reasons,omitempty"`
	// Restrictions are the processing restrictions behind the reason unit_restriction_not_cleared. A name the
	// specification does not define is given as "unknown".
	Restrictions []string `json:"restrictions,omitempty"`
}

// Count is a number of units with one reason.
type Count struct {
	Reason string `json:"reason"`
	Units  int    `json:"units"`
}

// The confidence of the manifest's claims by tier (SPEC.md §16.3).
var confidence = map[trust.Tier]float64{trust.TierTrusted: 0.7, trust.TierKnown: 0.6, trust.TierUnsigned: 0.5}

// Render returns the trusted render, or an *Error and no output. It never panics on any manifest.
func Render(ctx context.Context, in Input) (*Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	r, err := newRenderer(ctx, in)
	if err != nil {
		return nil, err
	}
	project, trustBlock, blocks := r.head()
	units, err := r.units()
	if err != nil {
		return nil, err
	}
	doc := object{
		{"render", r.renderBlock()},
		{"trust", trustBlock},
		{"discovery", object{
			{"verification_status", "declared"},
			{"source", "manifest-self-description"},
			{"confidence", confidence[in.Decision.Tier]},
		}},
		{"project", project},
	}
	doc = append(doc, blocks...)
	doc = append(doc, member{"units", units})
	doc = append(doc, r.edges()...)
	doc = append(doc, member{"sanitization", r.sanitization()})

	limit := in.Options.MaxOutputBytes
	if limit <= 0 {
		limit = DefaultMaxOutputBytes
	}
	w := writer{limit: limit}
	w.raw("# Generated by dkcp render. Do not edit: render the manifest again.\n")
	w.object(doc, 0)
	if w.full {
		return nil, refuse(diag.RenderTooLarge, "the render exceeds the limit of %d bytes", limit)
	}
	return &Result{Output: w.buf.Bytes(), Units: r.outUnits, Pointers: r.pointers(), Dropped: r.drops,
		Quarantined: r.quarantines, Stats: r.stats}, nil
}

// renderer holds the state of one render.
type renderer struct {
	sanitizer
	ctx context.Context
	in  Input
	// written is the manifest as written, and m the manifest whose units are rendered: the composed one, or the
	// same as written.
	written, m *manifest.Manifest
	// composed is the composition that was used, or nil.
	composed *compose.Result
	// source is the digest of the manifest bytes.
	source string
	// root is Input.Root, base the directory of the manifest in it, and name the manifest's own name in base.
	root, base *os.Root
	name       string
	// bases are the opened directories of the manifests of the composition, by their index in its sources.
	bases map[int]*os.Root
	// sources are the files of the manifests of the composition; nil until they are looked up.
	sources []fs.FileInfo
	// first is the index of the first unit with each id.
	first map[string]int
	// withheld holds the ids of the units above the ceiling.
	withheld map[string]bool
	// approved holds the ids of the units that needed an approval and have one in Options.ApprovedUnits.
	approved []string
	// hasher has the limits for one unit and the budget of the render.
	hasher   integrity.Hasher
	attest   bool
	outUnits []Unit
}

func newRenderer(ctx context.Context, in Input) (*renderer, error) {
	d, m := in.Decision, in.Manifest
	if d.Tier == trust.TierFailed {
		return nil, refuse(diag.RenderTierFailed, "the trust tier is failed: %s", d.Detail)
	}
	if m == nil || !d.DecidedFor(m) || !d.ServingAllowed() {
		return nil, refuse(diag.RenderDecisionMismatch, "the trust decision was not made for this parsed manifest")
	}
	if !in.Options.AsOf.IsZero() && !in.Options.AsOf.Valid() {
		return nil, refuse(diag.RenderOptionInvalid, "the evaluation time is invalid (%s)", in.Options.AsOf.Code())
	}
	if level := in.Options.SensitivityMax; level != "" {
		if _, ok := manifest.SensitivityRank(level); !ok {
			return nil, refuse(diag.RenderOptionInvalid, "%q is not a sensitivity level", diag.Clip(level, 64))
		}
	}
	r := &renderer{ctx: ctx, in: in, written: m, m: m, root: in.Root, withheld: map[string]bool{}, hasher: in.Options.Hasher}
	r.hasher.Budget = &integrity.Budget{MaxBytes: in.Options.MaxHashBytes, MaxEntries: in.Options.MaxHashEntries}
	data := m.Document().Bytes()
	sum := sha256.Sum256(data)
	r.source = hex.EncodeToString(sum[:])

	full := in.ManifestPath
	if full == "" {
		full = integrity.DefaultManifest
	}
	r.name = path.Base(full)

	if !m.Composition.IsAbsent() {
		c := in.Composition
		if c == nil {
			return nil, refuse(diag.RenderCompositionUnresolved, "the manifest has a composition block that was not resolved")
		}
		if c.Manifest == nil {
			return nil, &Error{Code: diag.RenderCompositionUnresolved, Detail: "the composition of the manifest failed",
				Diagnostics: errorsOf(c.Diagnostics)}
		}
		if len(c.Sources) == 0 || c.Sources[0].Manifest == nil || len(c.Units) != len(c.Manifest.Units.Value()) ||
			!bytes.Equal(c.Sources[0].Manifest.Document().Bytes(), data) {
			return nil, refuse(diag.RenderCompositionUnresolved, "the composition and the trust decision are based on different manifest bytes")
		}
		r.composed, r.m = c, c.Manifest
	}
	if r.m.Units.Dropped() > 0 || r.m.Units.IsInvalid() || m.Units.Dropped() > 0 || m.Units.IsInvalid() {
		return nil, refuse(diag.RenderManifestInvalid, "the units list has an invalid entry")
	}

	r.first = make(map[string]int, len(r.m.Units.Value()))
	units := r.m.Units.Value()
	for i := range units {
		id, ok := units[i].ID.Get()
		if !ok || id == "" {
			continue
		}
		if _, seen := r.first[id]; !seen {
			r.first[id] = i
			if r.aboveCeiling(&units[i]) {
				r.withheld[id] = true
			}
		}
	}
	for _, id := range in.Options.ApprovedUnits {
		if _, known := r.first[id]; !known || r.withheld[id] {
			return nil, refuse(diag.RenderOptionInvalid, "the approved unit %q is not in the render", diag.Clip(id, 64))
		}
	}
	// The requirement limits, so a value that cannot be read counts as true.
	requirement := r.m.Trust.Value().AgentRequirements
	attest := requirement.Value().RequireAttestation
	r.attest = attest.Or(false) || attest.IsInvalid() || requirement.IsInvalid()
	return r, nil
}

func errorsOf(ds []diag.Diagnostic) []diag.Diagnostic {
	var out []diag.Diagnostic
	for _, d := range ds {
		if d.Severity == diag.SeverityError {
			out = append(out, d)
		}
	}
	return out
}
