package catalog

import (
	"context"
	"fmt"

	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/cmd/dkcp/internal/usage"
	"github.com/descoped/dkcp/compose"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
	"github.com/descoped/dkcp/trust"
)

// Read returns the content of a unit through trust.Decision.Load: the bytes
// returned are the bytes that were hashed. The unit is the first with the id,
// the one that Units describes (SPEC.md §7). The content of an included unit is
// read below the directory of the manifest that wrote its path, and has the
// content_hash of the composed unit. A unit that package trust refuses
// to load is an *mcpserver.Error with the code of the trust.UnitDecision, such
// as content_hash_mismatch or kind_requires_grant. For a unit of a source see
// loadSource.
func (c *Catalog) Read(ctx context.Context, ref mcpserver.UnitRef, limit int64) (mcpserver.Content, error) {
	var none mcpserver.Content
	var u *manifest.Unit
	model, s := c.model, c.sourceOf(ref.Manifest)
	if s != nil {
		model = s.model
	}
	if i, ok := c.index[ref.Unit]; ok && ref.Manifest == "" {
		u = &c.model.Units.Value()[i]
	} else if _, ok := c.position[ref]; ok && s != nil {
		u = s.model.UnitByID(ref.Unit)
	}
	switch {
	case u == nil:
		return none, &mcpserver.Error{Code: trust.CodeUnitMissing, Message: "the catalog has no such unit"}
	case limit <= 0:
		// Load takes a limit of zero for its default.
		return none, fmt.Errorf("%w: the limit must be above zero", mcpserver.ErrTooLarge)
	}
	data, err := await(ctx, c.slots, func() ([]byte, error) {
		c.checkFiles()
		opts := trust.ServeOptions{
			MaxContentSize: limit,
			// The files at these paths now: an editor can have replaced one since it was read.
			Manifests: trust.ManifestFiles(c.tree, c.manifests),
		}
		if s != nil {
			return c.loadSource(ctx, s, u, opts)
		}
		data, d := c.load(ctx, u, opts)
		if d.Outcome != trust.Served {
			return nil, refusal(d)
		}
		return data, nil
	})
	if err != nil {
		if ctx.Err() != nil {
			return none, ctx.Err()
		}
		return none, err
	}
	if !model.LoadLimits(u).MayLog() {
		// no-logging: the usage log is a persistent log (SPEC.md §3.5).
		return mcpserver.Content{Data: data}, nil
	}
	name := query.Result{UnitID: ref.Unit}
	if s != nil {
		name.SourceManifest = &ref.Manifest
	}
	event := usage.Event{Type: usage.GetUnit, UnitID: name.Ref(), ManifestTokenTotal: usage.Int(c.tokens)}
	if n, ok := u.Hints.Value().TokenEstimate.Get(); ok {
		event.TokenEstimate = &n
	}
	c.record(ctx, event)
	return mcpserver.Content{Data: data}, nil
}

// load reads a unit from the manifest it comes from.
func (c *Catalog) load(ctx context.Context, u *manifest.Unit, opts trust.ServeOptions) ([]byte, trust.UnitDecision) {
	from, included := c.provenance(u.ID.Or(""))
	if !included {
		return c.decision.Load(ctx, c.root, u, opts)
	}
	return c.decision.LoadIncluded(ctx, c.dirs[from.PathBase], u,
		trust.Included{Verified: from.Integrity == compose.Verified, Path: from.DeclaredPath}, opts)
}

// refusal is a decision of package trust as an error of the server's port.
// The detail is for the operator's log: it can name a path.
func refusal(d trust.UnitDecision) error {
	switch d.Code {
	case integrity.CodeTooLarge:
		return fmt.Errorf("%w: %s", mcpserver.ErrTooLarge, d.Detail)
	case integrity.CodeEscapesRoot:
		return fmt.Errorf("%w: %s", mcpserver.ErrOutsideRoot, d.Detail)
	}
	return &mcpserver.Error{Code: d.Code, Message: d.Detail}
}
