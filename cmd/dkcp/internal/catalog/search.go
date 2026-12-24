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

// maxIndexes is the number of candidate sets whose index is kept. The gate of
// a server gives one set, the units it does not hide; the rest is room for a
// caller whose set changes.
const maxIndexes = 8

// Search runs the query over req.Candidates. The engine sees a manifest that
// holds those units and no other, so a unit that is not a candidate changes
// neither the limit nor the budget, supersedes nothing and is named nowhere.
// Every filter of the request is applied by the engine, so that a candidate
// that a filter leaves out supersedes as SPEC §4.22 says.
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

	if len(c.sources) > 0 {
		q.FederationScope = query.FederationDeclared
	}
	resp := c.indexOf(req.Candidates).Run(q)
	if resp.Error != nil {
		return none, &mcpserver.Error{Code: resp.Error.Code, Message: resp.Error.Message}
	}
	out := mcpserver.SearchResponse{
		Scoring:       resp.Scoring,
		BudgetInexact: resp.BudgetExact != nil && !*resp.BudgetExact,
	}
	refOf := func(source *string, unit string) mcpserver.UnitRef {
		if source == nil {
			return mcpserver.UnitRef{Unit: unit}
		}
		return mcpserver.UnitRef{Manifest: *source, Unit: unit}
	}
	// The load order has the names that Result.Ref gives, and lists results only.
	named := make(map[string]mcpserver.UnitRef, len(resp.Results))
	for i := range resp.Results {
		r := &resp.Results[i]
		ref := refOf(r.SourceManifest, r.UnitID)
		named[r.Ref()] = ref
		out.Results = append(out.Results, mcpserver.SearchResult{
			Ref: ref, Score: r.Score, MatchReason: r.MatchReason,
			MatchedAlias: r.MatchedAlias, Caution: r.Caution, SubstitutedFor: r.SubstitutedFor,
		})
	}
	for _, x := range resp.Excluded {
		out.Excluded = append(out.Excluded, mcpserver.Exclusion{Ref: refOf(x.SourceManifest, x.UnitID), Code: x.Code})
	}
	for _, name := range resp.LoadOrder {
		if ref, ok := named[name]; ok {
			out.LoadOrder = append(out.LoadOrder, ref)
		}
	}
	for _, w := range resp.Warnings {
		warning := mcpserver.CatalogWarning{Code: string(w.Code), Message: w.Message, Field: fieldOf(w.Path)}
		// A diagnostic shortens a long id. The engine has seen candidates only,
		// so its warning can be shown without the unit.
		if ref := (mcpserver.UnitRef{Manifest: w.Source, Unit: w.Unit}); w.Unit != "" {
			if _, ok := c.position[ref]; ok {
				warning.Ref = ref
			}
		} else if c.sourceOf(w.Source) != nil {
			warning.Ref.Manifest = w.Source
		}
		out.Warnings = append(out.Warnings, warning)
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

// indexOf returns the query index of the candidates. A candidate that is no
// unit of the catalog is ignored.
func (c *Catalog) indexOf(candidates []mcpserver.UnitRef) *query.Index {
	set := make([]byte, (len(c.engine)+7)/8)
	for _, ref := range candidates {
		if i, ok := c.position[ref]; ok {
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

	// only is the manifest m with those of its units that are candidates; they
	// are in engine from first on.
	only := func(m *manifest.Manifest, first, count int) (*manifest.Manifest, int) {
		var units []manifest.Unit
		for i := first; i < first+count; i++ {
			if set[i/8]&(1<<(i%8)) != 0 {
				units = append(units, c.engine[i])
			}
		}
		copied := *m
		copied.Units = manifest.Some(units)
		return &copied, len(units)
	}
	local, _ := only(c.model, 0, len(c.units))
	if len(c.sources) == 0 {
		ix = query.NewIndex(local)
	} else {
		// A source without a candidate takes no part: its own not_for would tell
		// of a manifest that is outside its window. The server says what is
		// missing (mcpserver.FederationEntry), because it knows the date and the
		// operator's configuration.
		var f query.Federation
		for _, s := range c.sources {
			if m, n := only(s.model, s.first, len(s.units)); n > 0 {
				f.Sources = append(f.Sources, query.Source{ID: s.desc.ID, Manifest: m})
			}
		}
		ix = query.NewFederatedIndex(local, f)
	}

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
