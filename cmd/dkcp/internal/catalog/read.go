package catalog

import (
	"context"
	"errors"

	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/cmd/dkcp/internal/usage"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/trust"
)

// ReadError is a unit that package trust refused to load. It unwraps to the
// error of package mcpserver that its code corresponds to, where there is one.
type ReadError struct {
	// Code is the code of the trust.UnitDecision, such as
	// content_hash_mismatch or kind_requires_grant.
	Code string
	// Detail is for the operator's log. It can name a path.
	Detail string
	kind   error
}

// Error implements the error interface.
func (e *ReadError) Error() string { return e.Code + ": " + e.Detail }

// Unwrap returns mcpserver.ErrTooLarge, ErrOutsideRoot, ErrNoContent or nil.
func (e *ReadError) Unwrap() error { return e.kind }

// Read returns the content of a unit through trust.Decision.Load: the bytes
// returned are the bytes that were hashed. The unit is the first with the id,
// the one that Units describes (SPEC.md §7).
func (c *Catalog) Read(ctx context.Context, ref mcpserver.UnitRef, limit int64) (mcpserver.Content, error) {
	var none mcpserver.Content
	var u *manifest.Unit
	if ref.Manifest == "" {
		u = c.model.UnitByID(ref.Unit)
	}
	switch {
	case u == nil:
		return none, &ReadError{Code: trust.CodeUnitMissing, Detail: "the catalog has no such unit", kind: mcpserver.ErrNoContent}
	case limit <= 0:
		// Load takes a limit of zero for its default.
		return none, &ReadError{Code: integrity.CodeTooLarge, Detail: "the limit is not above zero", kind: mcpserver.ErrTooLarge}
	}
	data, err := await(ctx, c.slots, func() ([]byte, error) {
		c.checkFiles()
		data, d := c.decision.Load(ctx, c.root, u, trust.ServeOptions{MaxContentSize: limit})
		if d.Outcome != trust.Served {
			return nil, &ReadError{Code: d.Code, Detail: d.Detail, kind: kindOf(d.Code)}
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

func kindOf(code string) error {
	switch code {
	case integrity.CodeTooLarge:
		return mcpserver.ErrTooLarge
	case integrity.CodeEscapesRoot:
		return mcpserver.ErrOutsideRoot
	case integrity.CodeNotFound, integrity.CodeNotRegular:
		return mcpserver.ErrNoContent
	}
	return nil
}

// CodeOf returns the code of a ReadError in err, or "".
func CodeOf(err error) string {
	var e *ReadError
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}
