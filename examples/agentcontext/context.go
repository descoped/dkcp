package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/descoped/dkcp/compose"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
	"github.com/descoped/dkcp/sync"
	"github.com/descoped/dkcp/trust"
	"github.com/descoped/dkcp/validate"
)

// The limits that hold when Request leaves them zero.
const (
	defaultLimit       = 5
	defaultTokenBudget = 8000
	defaultMaxBytes    = 128 << 10
)

// The codes of the rules that this host applies itself. They are codes of the dkcp command too, except for
// not_for_match, which only this example has: the command shows the caution of a unit without a code. Every other code
// comes from the library.
const (
	codeManifestInvalid   = "manifest_invalid"
	codeNoSearchTerm      = "no_search_term"
	codeKindNotServable   = "kind_not_servable"
	codeRestricted        = "restricted_not_served"
	codeRestrictionsApply = "restrictions_apply"
	codeSourceTrustLower  = "source_trust_lower"
	codeNotForMatch       = "not_for_match"
	codeNotText           = "content_not_text"
)

// Request is what a host decides before it reads anything.
type Request struct {
	// Root is the directory tree that everything is read from, and Manifest the path of the manifest in it, with
	// forward slashes. A manifest that includes others needs a Root that holds them too.
	Root     *os.Root
	Manifest string
	// Task is the question the units have to answer, of at most query.MaxTerms different words.
	Task string
	// Now is the time to judge validity windows at. The library reads no clock.
	Now time.Time

	// Limit is the most units, and TokenBudget the most tokens by the estimates in the manifest. An estimate is only
	// the word of the publisher, so MaxBytes bounds the text that is really returned. Zero means the default.
	Limit       int
	TokenBudget int64
	MaxBytes    int64

	// Allowlist holds the signing keys the consumer accepts, and Origin says where the manifest comes from.
	Allowlist trust.Allowlist
	Origin    trust.Origin
	// SensitivityMax leaves out units above this level and units that declare none. Empty means no ceiling.
	SensitivityMax string
	// Approved are the ids of units that a person approved for loading, and Respected the processing restrictions,
	// such as no-external-llm, that the environment of the agent respects.
	Approved, Respected []string
}

// Untrusted is the content of one unit. It is data, whatever the trust tier: a signature says who published a text and
// not that an agent may follow it. A host puts it in an untrusted frame and never in the system message.
type Untrusted struct {
	Source  string `json:"source"`
	Content string `json:"content"`
}

// Note says why a unit is not in the context, or what the host should know. Unit and Detail can hold text of the
// publisher, so a Note is for the operator and not for the system message either.
type Note struct {
	Unit   string `json:"unit,omitempty"`
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"`
}

// Result is the context for one task.
type Result struct {
	// Tier is the trust tier of the manifest. A host that accepts only trusted manifests looks at it.
	Tier trust.Tier `json:"tier"`
	// Context is in load order: a unit comes after the units it depends on.
	Context []Untrusted `json:"context"`
	// HeldBack are the selected units whose content is refused, and LeftOut the units the query did not select.
	HeldBack []Note `json:"held_back"`
	LeftOut  []Note `json:"left_out"`
	Warnings []Note `json:"warnings"`
}

// Refusal is the error of a manifest or a request that gives no context at all.
type Refusal struct{ Code, Detail string }

func (r *Refusal) Error() string { return r.Code + ": " + r.Detail }

// source is a manifest that was read, validated, judged and composed.
type source struct {
	*compose.Result
	decision trust.Decision
	names    []string // every manifest that was read, as a path in the root
}

// Build selects the units for a task and loads those that an agent may read.
func Build(ctx context.Context, req Request) (*Result, error) {
	src, err := open(ctx, req)
	if err != nil {
		return nil, err
	}
	out := &Result{Tier: src.decision.Tier, Context: []Untrusted{}, HeldBack: []Note{}, LeftOut: []Note{}, Warnings: []Note{}}
	for _, w := range src.decision.Warnings {
		out.Warnings = append(out.Warnings, Note{Code: w.Code, Detail: w.Detail})
	}
	out.warn(diag.WithSeverity(src.Diagnostics, diag.SeverityWarning))

	terms, refused := query.SplitQuestion(req.Task)
	if refused != nil {
		return nil, &Refusal{refused.Code, refused.Message}
	}
	if len(terms) == 0 {
		// A query without terms matches every unit, which is no answer to a task that was lost on the way.
		return nil, &Refusal{codeNoSearchTerm, "the task has no word to search for"}
	}
	// A limit of zero means no limit to the engine, so zero is replaced here and never passed on.
	limit, budget := cmp.Or(req.Limit, defaultLimit), cmp.Or(req.TokenBudget, defaultTokenBudget)
	resp := query.Run(src.estimated(req.Root), query.Request{
		Terms: terms, Scorer: query.ScorerGuarded, Audience: "agent", SensitivityMax: req.SensitivityMax,
		Limit: &limit, MaxTokenBudget: &budget, OnMissingEstimate: query.EstimateExclude, Now: req.Now,
	})
	if resp.Error != nil {
		return nil, &Refusal{resp.Error.Code, resp.Error.Message}
	}
	out.warn(resp.Warnings)
	if !src.Manifest.Manifests.IsAbsent() {
		out.Warnings = append(out.Warnings, Note{Code: string(diag.FederationScopeLocal), Detail: "the units of the manifests that this one declares take no part"})
	}
	for _, r := range resp.Results {
		if r.Caution != "" {
			out.Warnings = append(out.Warnings, Note{r.UnitID, codeNotForMatch, r.Caution})
		}
	}
	for _, x := range resp.Excluded {
		out.LeftOut = append(out.LeftOut, Note{Unit: x.UnitID, Code: x.Code})
	}

	left := cmp.Or(req.MaxBytes, defaultMaxBytes)
	for _, id := range resp.LoadOrder {
		i := slices.IndexFunc(src.Manifest.Units.Value(), func(u manifest.Unit) bool { return u.ID.Or("") == id })
		content, code, detail := src.load(ctx, req, i, left)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if code != "" {
			out.HeldBack = append(out.HeldBack, Note{id, code, detail})
			continue
		}
		left -= int64(len(content))
		out.Context = append(out.Context, Untrusted{Source: id, Content: content})
		out.Warnings = append(out.Warnings, src.cautions(i, id)...)
	}
	return out, nil
}

// open reads the manifest once and decides everything on those bytes: the validation, the trust tier and the
// composition. A composition is resolved only after the tier, so nothing a refused manifest names is read.
func open(ctx context.Context, req Request) (*source, error) {
	// The loader of the compose package is the bounded reader of a manifest through an os.Root.
	loader := compose.NewRootLoader(req.Root, document.Limits{})
	file, err := loader.Resolve(compose.Identity{}, req.Manifest)
	var data []byte
	if err == nil {
		data, err = loader.Read(ctx, file)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if refused := (*compose.LoadError)(nil); errors.As(err, &refused) {
		return nil, &Refusal{string(refused.Code), refused.Error()}
	} else if err != nil {
		return nil, err
	}

	// Validate does not repeat what Parse found, and says nothing about a manifest that Parse could not read.
	m, found := manifest.Parse(data, document.Limits{})
	found = append(found, validate.Validate(m, validate.Options{Now: req.Now})...)
	if m == nil || diag.HasErrors(found) {
		return nil, invalid(codeManifestInvalid, found)
	}

	d := trust.Decide(trust.Input{
		Manifest: data, Model: m, Now: req.Now,
		Envelope:  trust.ReadEnvelope(req.Root, filepath.FromSlash(file.Name)),
		Allowlist: req.Allowlist, Origin: req.Origin,
		// Without this a manifest of unknown origin passes every pin of the allowlist with no more than a warning.
		Options: trust.Options{RefuseUnknownOrigin: true},
	})
	if !d.ServingAllowed() {
		code := trust.CodeManifestFailed
		if len(d.Reasons) > 0 {
			code = string(d.Reasons[0])
		}
		return nil, &Refusal{code, d.Detail}
	}

	// A manifest without a composition is composed too: the result is its own units.
	src := &source{Result: compose.ComposeBytes(ctx, loader, file.Name, data, compose.Options{}), decision: d}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if src.Manifest == nil {
		return nil, invalid("", src.Diagnostics)
	}
	found = validate.Validate(src.Manifest, validate.Options{Now: req.Now, QualifiedIDs: true})
	if diag.HasErrors(found) {
		return nil, invalid(codeManifestInvalid, found)
	}
	for _, s := range src.Sources {
		src.names = append(src.names, s.ID.Name)
	}
	return src, nil
}

// estimated returns the manifest to query. A manifest that omits the computed fields has no token estimate, and the
// budget would exclude all its units, so their estimates come from the sizes of the files.
func (s *source) estimated(root *os.Root) *manifest.Manifest {
	return sync.WithEstimates(s.Manifest, root, func(i int) string {
		at, ok := s.Location(i)
		if !ok || !sync.OmitsComputed(s.Sources[s.Units[i].Source].Manifest) {
			return ""
		}
		return at.Name
	})
}

// load returns the content of unit i, or the code of the first gate that holds it back. The trust package reads the
// file and applies its own gates: the tier, the kind, the path, the content hash, the size and a unit that names a
// manifest. The gates before it are those that trust leaves to its caller.
func (s *source) load(ctx context.Context, req Request, i int, left int64) (content, code, detail string) {
	if i < 0 {
		return "", trust.CodeUnitMissing, "the manifest has no such unit"
	}
	u, from := &s.Manifest.Units.Value()[i], s.Units[i]
	if u.KindOrDefault() == manifest.KindSkill {
		// trust serves a skill that has a grant. A skill is instructions to follow, and this context is data.
		return "", codeKindNotServable, "a skill is a pointer here and not content"
	}
	limits := s.Manifest.LoadLimits(u)
	if codes := limits.Refusals(slices.Contains(req.Approved, u.ID.Or("")), req.Respected); len(codes) > 0 {
		return "", string(codes[0]), "the author of the unit limits who may load it"
	}
	if u.EffectiveAccess() == manifest.AccessRestricted {
		return "", codeRestricted, "the unit has access: restricted, and this host checks no credential"
	}
	if left <= 0 {
		// trust reads a MaxContentSize of zero as its default of 1 MiB.
		return "", integrity.CodeTooLarge, "the context has no room left"
	}

	// The path of a unit is relative to the manifest that wrote it.
	dir, err := req.Root.OpenRoot(filepath.FromSlash(path.Dir(s.Sources[from.PathBase].ID.Name)))
	if err != nil {
		return "", integrity.CodeUnreadable, err.Error()
	}
	defer dir.Close()
	// The files at these paths now: a manifest can have another name than knowledge.yaml, and no unit may give one out.
	opts := trust.ServeOptions{MaxContentSize: left, Manifests: trust.ManifestFiles(req.Root, s.names)}
	var data []byte
	var d trust.UnitDecision
	if from.Included {
		data, d = s.decision.LoadIncluded(ctx, dir, u, trust.Included{Verified: from.Integrity == compose.Verified, Path: from.DeclaredPath}, opts)
	} else {
		data, d = s.decision.Load(ctx, dir, u, opts)
	}
	if d.Outcome != trust.Served {
		return "", d.Code, d.Detail
	}
	if !utf8.Valid(data) {
		return "", codeNotText, "the content is not UTF-8 text"
	}
	return string(data), "", ""
}

// cautions are what the host should know about unit i, whose content is in the context.
func (s *source) cautions(i int, id string) (notes []Note) {
	if names := s.Manifest.LoadLimits(&s.Manifest.Units.Value()[i]).Restrictions; len(names) > 0 {
		notes = append(notes, Note{id, codeRestrictionsApply, strings.Join(names, ", ")})
	}
	if from := s.Units[i]; from.Included {
		// The signature covers an included manifest only through its manifest_hash.
		if tier := s.decision.IncludedTier(from.Integrity == compose.Verified); tier != s.decision.Tier {
			notes = append(notes, Note{id, codeSourceTrustLower, "the trust tier of the unit is " + string(tier)})
		}
	}
	return notes
}

func (r *Result) warn(found []diag.Diagnostic) {
	for _, d := range found {
		r.Warnings = append(r.Warnings, Note{d.Unit, string(d.Code), d.Message})
	}
}

// invalid refuses a manifest with errors. The code is that of the first error when none is given.
func invalid(code string, found []diag.Diagnostic) error {
	failed := diag.WithSeverity(found, diag.SeverityError)
	if len(failed) == 0 {
		return &Refusal{codeManifestInvalid, "no reason is known"}
	}
	if code == "" {
		code = string(failed[0].Code)
	}
	return &Refusal{code, fmt.Sprintf("%d errors; the first: %s", len(failed), failed[0])}
}
