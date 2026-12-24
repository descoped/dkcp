package catalog

import (
	"context"
	"fmt"

	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/cmd/dkcp/internal/usage"
	"github.com/descoped/dkcp/compose"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/trust"
)

// Read returns the content of a unit through trust.Decision.Load: the bytes
// returned are the bytes that were hashed. The unit is the first with the id,
// the one that Units describes (SPEC.md §7). The content of an included unit is
// read below the directory of the manifest that wrote its path, and has the
// content_hash of the composed unit. A unit that package trust refuses
// to load is an *mcpserver.Error with the code of the trust.UnitDecision, such
// as content_hash_mismatch or kind_requires_grant.
func (c *Catalog) Read(ctx context.Context, ref mcpserver.UnitRef, limit int64) (mcpserver.Content, error) {
	var none mcpserver.Content
	var u *manifest.Unit
	if i, ok := c.index[ref.Unit]; ok && ref.Manifest == "" {
		u = &c.model.Units.Value()[i]
	}
	switch {
	case u == nil:
		return none, &mcpserver.Error{Code: trust.CodeUnitMissing, Message: "the catalog has no such unit"}
	case limit <= 0:
		// Load takes a limit of zero for its default.
		return none, fmt.Errorf("%w: the limit is not above zero", mcpserver.ErrTooLarge)
	}
	data, err := await(ctx, c.slots, func() ([]byte, error) {
		c.checkFiles()
		data, d := c.load(ctx, u, trust.ServeOptions{MaxContentSize: limit})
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
	if !c.model.LoadLimits(u).MayLog() {
		// no-logging: the usage log is a persistent log (SPEC.md §3.5).
		return mcpserver.Content{Data: data}, nil
	}
	event := usage.Event{Type: usage.GetUnit, UnitID: ref.Unit, ManifestTokenTotal: usage.Int(c.tokens)}
	if n, ok := u.Hints.Value().TokenEstimate.Get(); ok {
		event.TokenEstimate = &n
	}
	c.record(ctx, event)
	return mcpserver.Content{Data: data}, nil
}

// load reads a unit from the manifest it comes from.
func (c *Catalog) load(ctx context.Context, u *manifest.Unit, opts trust.ServeOptions) ([]byte, trust.UnitDecision) {
	// Every manifest that was read, by the file at its path now: an editor can have replaced it since.
	for _, f := range c.files {
		if f.code == CodeAllowlistChanged {
			continue
		}
		if info, err := f.stat(); err == nil {
			opts.Manifests = append(opts.Manifests, info)
		}
	}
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
