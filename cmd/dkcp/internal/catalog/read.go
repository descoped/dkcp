package catalog

import (
	"context"
	"fmt"

	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/cmd/dkcp/internal/usage"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/trust"
)

// Read returns the content of a unit through trust.Decision.Load: the bytes
// returned are the bytes that were hashed. The unit is the first with the id,
// the one that Units describes (SPEC.md §7). A unit that package trust refuses
// to load is an *mcpserver.Error with the code of the trust.UnitDecision, such
// as content_hash_mismatch or kind_requires_grant.
func (c *Catalog) Read(ctx context.Context, ref mcpserver.UnitRef, limit int64) (mcpserver.Content, error) {
	var none mcpserver.Content
	var u *manifest.Unit
	if ref.Manifest == "" {
		u = c.model.UnitByID(ref.Unit)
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
		data, d := c.decision.Load(ctx, c.root, u, trust.ServeOptions{MaxContentSize: limit})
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
	event := usage.Event{Type: usage.GetUnit, UnitID: ref.Unit, ManifestTokenTotal: usage.Int(c.tokens)}
	if n, ok := u.Hints.Value().TokenEstimate.Get(); ok {
		event.TokenEstimate = &n
	}
	c.record(ctx, event)
	return mcpserver.Content{Data: data}, nil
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
