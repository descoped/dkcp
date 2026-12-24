package catalog

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/cmd/dkcp/internal/terms"
	"github.com/descoped/dkcp/cmd/dkcp/internal/usage"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
)

// maxIndexes is the number of candidate sets whose index is kept. A server
// has a few: the set changes with the day, with as_of and with the
// deprecated and temporal arguments.
const maxIndexes = 8

// Search runs the query over req.Candidates. The engine sees a manifest that
// holds those units and no other, so a unit that is not a candidate changes
// neither the limit nor the budget, supersedes nothing and is named nowhere.
//
// A request the engine refuses is returned as an *mcpserver.Error with the
// engine's code.
func (c *Catalog) Search(ctx context.Context, req mcpserver.SearchRequest) (mcpserver.SearchResponse, error) {
	resp, err := await(ctx, c.slots, func() (mcpserver.SearchResponse, error) {
		c.checkFiles()
		return c.search(req)
	})
	if err != nil {
		return mcpserver.SearchResponse{}, err
	}
	text := req.Query
	if len(req.Terms) > 0 {
		text = strings.Join(req.Terms, " ")
	}
	c.record(ctx, usage.Event{
		Type: usage.Search, Query: text,
		ResultCount: usage.Int(len(resp.Results)), ManifestTokenTotal: usage.Int(c.tokens),
	})
	return resp, nil
}

func (c *Catalog) search(req mcpserver.SearchRequest) (mcpserver.SearchResponse, error) {
	var none mcpserver.SearchResponse
	q := query.Request{
		Scorer:             c.scorer,
		Audience:           req.Audience,
		Scope:              req.Scope,
		SensitivityMax:     req.SensitivityMax,
		IncludeSummaries:   &req.IncludeSummaries,
		ExcludeDeprecated:  &req.ExcludeDeprecated,
		HasCapabilities:    req.HasCapabilities,
		ExcludeStale:       req.ExcludeStale,
		AsOf:               req.AsOf,
		IncludeAllTemporal: req.IncludeAllTemporal,
		Limit:              req.Limit,
		Now:                req.Now,
	}
	if q.Now.IsZero() {
		q.Now = c.now()
	}
	if req.MaxTokenBudget != nil {
		budget := int64(*req.MaxTokenBudget)
		q.MaxTokenBudget = &budget
	}
	var question *string
	if req.Query != "" {
		question = &req.Query
	}
	words, scorer, refused := terms.Of(question, req.Terms)
	if refused != nil {
		return none, &mcpserver.Error{Code: refused.Code, Message: refused.Message}
	}
	q.Terms = words
	if q.Scorer == terms.ScorerAuto {
		q.Scorer = scorer
	}

	resp := c.index(req.Candidates).Run(q)
	if resp.Error != nil {
		return none, &mcpserver.Error{Code: resp.Error.Code, Message: resp.Error.Message}
	}
	out := mcpserver.SearchResponse{
		Scoring:       resp.Scoring,
		BudgetInexact: resp.BudgetExact != nil && !*resp.BudgetExact,
	}
	for _, r := range resp.Results {
		out.Results = append(out.Results, mcpserver.SearchResult{
			Ref: mcpserver.UnitRef{Unit: r.UnitID}, Score: r.Score, MatchReason: r.MatchReason,
			MatchedAlias: r.MatchedAlias, Caution: r.Caution, SubstitutedFor: r.SubstitutedFor,
		})
	}
	for _, x := range resp.Excluded {
		out.Excluded = append(out.Excluded, mcpserver.Exclusion{Ref: mcpserver.UnitRef{Unit: x.UnitID}, Code: x.Code})
	}
	for _, id := range resp.LoadOrder {
		out.LoadOrder = append(out.LoadOrder, mcpserver.UnitRef{Unit: id})
	}
	for _, w := range resp.Warnings {
		warning := mcpserver.CatalogWarning{Code: string(w.Code), Message: w.Message, Field: fieldOf(w.Path)}
		// A diagnostic shortens a long id. The engine has seen candidates only,
		// so its warning can be shown without the unit.
		if _, ok := c.position[w.Unit]; ok {
			warning.Ref.Unit = w.Unit
		}
		out.Warnings = append(out.Warnings, warning)
	}
	// An answer that can miss a unit says so, as that of dkcp query does.
	for _, w := range c.desc.Warnings {
		if w.Code == CodeCompositionNotResolved {
			out.Warnings = append(out.Warnings, w)
		}
	}
	return out, nil
}

// fieldOf is the field in the path of a diagnostic: depends_on for
// "units[3].depends_on", and nothing for a whole unit. The position counts
// candidates, so it means nothing to a client.
func fieldOf(path string) string {
	if _, field, ok := strings.Cut(path, "]."); ok {
		return field
	}
	if strings.HasSuffix(path, "]") {
		return ""
	}
	return path
}

// indexCache keeps the newest indexes by candidate set.
type indexCache struct {
	mu    sync.Mutex
	order []string
	byKey map[string]*query.Index
}

// index returns the query index of the candidates. A candidate that is no
// unit of the catalog is ignored.
func (c *Catalog) index(candidates []mcpserver.UnitRef) *query.Index {
	set := make([]byte, (len(c.engine)+7)/8)
	for _, ref := range candidates {
		if i, ok := c.position[ref.Unit]; ok && ref.Manifest == "" {
			set[i/8] |= 1 << (i % 8)
		}
	}
	key := string(set)

	cache := &c.indexes
	cache.mu.Lock()
	ix := cache.byKey[key]
	cache.mu.Unlock()
	if ix != nil {
		return ix
	}

	units := make([]manifest.Unit, 0, len(candidates))
	for i := range c.engine {
		if set[i/8]&(1<<(i%8)) != 0 {
			units = append(units, c.engine[i])
		}
	}
	m := *c.model
	m.Units = manifest.Some(units)
	ix = query.NewIndex(&m)

	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.byKey == nil {
		cache.byKey = make(map[string]*query.Index, maxIndexes)
	}
	if cache.byKey[key] == nil {
		if len(cache.order) == maxIndexes {
			delete(cache.byKey, cache.order[0])
			cache.order = cache.order[1:]
		}
		cache.order = append(cache.order, key)
		cache.byKey[key] = ix
	}
	return ix
}

// String names the catalog in a log line without text of the manifest.
func (c *Catalog) String() string {
	return fmt.Sprintf("catalog of %d units, tier %s", len(c.units), c.desc.Trust.Tier)
}
