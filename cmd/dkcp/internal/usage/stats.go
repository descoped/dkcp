package usage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/descoped/dkcp/cmd/dkcp/internal/sqlitefile"
)

// TopLimit is the number of units and of queries in a [Stats], unless the
// query asks for another.
const TopLimit = 10

// Limits of what [ReadStats] reads. The file may have been written by any
// program, so nothing read from it is unbounded.
const (
	// MaxListRows is the most entries of any list in a [Stats].
	MaxListRows = 1000
	// MaxValueChars is the most characters read of one stored text value (a
	// unit id, a query, a project, a trigger). Longer values are cut there,
	// and values with the same first MaxValueChars characters count as one.
	MaxValueChars = 4096
)

// The names [Stats.Truncated] uses for the lists.
const (
	ListTopUnits   = "top_units"
	ListTopQueries = "top_queries"
	ListProjects   = "projects"
	ListByTrigger  = "grant_requests.by_trigger"
)

// StatsQuery selects the events a [Stats] counts.
type StatsQuery struct {
	// Since is the start of the period, inclusive. Events are compared by
	// their timestamp text against [FormatTimestamp] of Since.
	Since time.Time
	// Project limits the usage events to one project when it is not empty.
	// It does not limit the grant requests and the renders, which carry no
	// project.
	Project string
	// Limit is the number of units and of queries to list; zero means
	// [TopLimit]. A negative number, or one above [MaxListRows], means
	// MaxListRows; when there are more, the list is named in
	// [Stats.Truncated].
	Limit int
	// BusyTimeout is how long a read waits for a writer's lock; zero means
	// [DefaultBusyTimeout], and [MaxBusyTimeout] is the most. A file that
	// stays locked is given up after less than twice this, with
	// [CodeDatabaseBusy].
	BusyTimeout time.Duration
}

// Stats is what the stats command reports. The JSON names are those of
// upstream's kcp stats --json.
type Stats struct {
	// TotalSearches is the number of search events.
	TotalSearches int64 `json:"total_searches"`
	// TotalGets is the number of get_unit events.
	TotalGets int64 `json:"total_gets"`
	// TotalEvents is the number of events of every type.
	TotalEvents int64 `json:"total_events"`
	// TokensSaved is the sum of manifest_token_total - token_estimate over
	// the get_unit events that have both.
	TokensSaved int64 `json:"tokens_saved"`
	// TopUnits are the most fetched units: most fetched first, and units
	// fetched equally often in ascending order of their id's bytes.
	TopUnits []UnitCount `json:"top_units"`
	// TopQueries are the most repeated queries: most repeated first, and
	// queries repeated equally often in ascending order of their bytes.
	TopQueries []QueryCount `json:"top_queries"`
	// Projects are the distinct projects of the counted events, in
	// ascending order of their bytes; at most [MaxListRows].
	Projects []string `json:"projects"`
	// Grants summarises grant_request_events.
	Grants GrantStats `json:"grant_requests"`
	// Truncated names the lists that are not complete, by the List
	// constants: a list that had more entries than [MaxListRows] (the first
	// MaxListRows in its order are kept), or one with a value that was cut
	// at [MaxValueChars]. It is absent from the JSON when nothing was cut.
	Truncated []string `json:"truncated,omitempty"`
	// Renders summarises render_events. It is nil, and absent from the JSON, when the period has no render: upstream's
	// kcp stats has no such member, and without a render the two outputs stay the same.
	Renders *RenderStats `json:"renders,omitempty"`
	// SearchesWithoutResult is the number of search events with a result count of zero. An event without a result count is
	// not in it. It is absent from the JSON when it is zero, for the same reason as Renders.
	SearchesWithoutResult int64 `json:"searches_without_result,omitempty"`
}

// UnitCount is one unit's share of the get_unit events.
type UnitCount struct {
	// UnitID is the unit.
	UnitID string `json:"unit_id"`
	// AccessCount is the number of get_unit events for the unit.
	AccessCount int64 `json:"access_count"`
	// TokensSaved is the unit's part of [Stats.TokensSaved].
	TokensSaved int64 `json:"tokens_saved"`
}

// QueryCount is one query's share of the search events.
type QueryCount struct {
	// Query is the stored query: text, or a hash that starts with
	// [HashPrefix].
	Query string `json:"query"`
	// Count is the number of search events with this query.
	Count int64 `json:"count"`
}

// GrantStats summarises the grant request transitions of the period.
type GrantStats struct {
	// Requests is the number of distinct request ids with any row.
	Requests int64 `json:"requests"`
	// Granted is the number of granted rows.
	Granted int64 `json:"granted"`
	// Denied is the number of denied rows.
	Denied int64 `json:"denied"`
	// Expired is the number of expired rows.
	Expired int64 `json:"expired"`
	// Pending is Requests minus the three resolutions.
	Pending int64 `json:"pending"`
	// ByTrigger counts distinct request ids per trigger, most first, then
	// in ascending order of the trigger's bytes; at most [MaxListRows].
	ByTrigger []TriggerCount `json:"by_trigger"`
}

// TriggerCount is the number of grant requests raised by one trigger.
type TriggerCount struct {
	// Trigger is the reason escalation was raised.
	Trigger string `json:"trigger"`
	// Count is the number of distinct request ids.
	Count int64 `json:"count"`
}

// RenderStats summarises the renders of the period, by the trust tier of the manifest.
type RenderStats struct {
	// Total is the number of renders, those at the tier failed included.
	Total int64 `json:"total"`
	// Failed is the number of manifests that were refused with the tier failed, for which nothing was rendered.
	Failed int64 `json:"failed"`
	// FieldsQuarantined is the number of fields that the renders held back for review.
	FieldsQuarantined int64 `json:"fields_quarantined"`
}

// ReadStats reads the usage database at path and counts the events since
// q.Since. The file is opened read-only and is never created: a missing file
// gives [ErrNoData]. All numbers come from one snapshot, so they agree with
// each other while a server is writing. A database without a usage_events,
// grant_request_events or render_events table counts as having no such events.
//
// Every list is bounded by [MaxListRows] and every text value by
// [MaxValueChars]; what was cut is named in [Stats.Truncated]. A file that
// another program keeps locked is waited for and then refused with
// [CodeDatabaseBusy]; a server that writes in WAL mode never locks a reader
// out.
func ReadStats(ctx context.Context, path string, q StatsQuery) (Stats, error) {
	if q.BusyTimeout < 0 || q.BusyTimeout > MaxBusyTimeout {
		return emptyStats(), errorf(CodeConfigInvalid, nil, fmt.Sprintf("the busy timeout is not between 0 and %s", MaxBusyTimeout))
	}
	if err := ctx.Err(); err != nil {
		return emptyStats(), cancelled(err)
	}
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return emptyStats(), &Error{Code: CodeNoData, Msg: "no usage database at " + path}
		}
		return emptyStats(), errorf(CodeDatabaseUnusable, err, "cannot read the usage database")
	}
	timeout := q.BusyTimeout
	if timeout == 0 {
		timeout = DefaultBusyTimeout
	}
	// mode=ro makes SQLite refuse to create the file and refuse every write.
	name, err := dsn(path, "mode=ro", sqlitefile.BusyTimeout(timeout))
	if err != nil {
		return emptyStats(), err
	}
	db, err := sql.Open(driverName, name)
	if err != nil {
		return emptyStats(), errorf(CodeDatabaseUnusable, err, "cannot open the usage database")
	}
	defer db.Close()

	// A read changes nothing, so it is safe to repeat when SQLite answers
	// "busy" without waiting; see retryBusy.
	var s Stats
	err = retryBusy(ctx, timeout, func() (err error) {
		s, err = readSnapshot(ctx, db, q)
		return err
	})
	if err != nil {
		return emptyStats(), err
	}
	return s, nil
}

// emptyStats returns a Stats without events. Its slices are not nil, so
// that they encode as [] like upstream's.
func emptyStats() Stats {
	s := Stats{TopUnits: []UnitCount{}, TopQueries: []QueryCount{}, Projects: []string{}}
	s.Grants.ByTrigger = []TriggerCount{}
	return s
}

// readSnapshot reads every number in one read transaction.
func readSnapshot(ctx context.Context, db *sql.DB, q StatsQuery) (Stats, error) {
	s := emptyStats()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return s, errorf(CodeDatabaseUnusable, err, "cannot read the usage database")
	}
	defer tx.Rollback() // a read transaction has nothing to commit

	since := FormatTimestamp(q.Since)
	// The top lists are cut at the caller's limit without a mark: that is
	// what was asked for. A caller that asks for everything is told when
	// everything was more than MaxListRows.
	limit, mark := q.Limit, false
	switch {
	case limit == 0:
		limit = TopLimit
	case limit < 0 || limit > MaxListRows:
		limit, mark = MaxListRows, true
	}
	if err := readUsage(ctx, tx, since, q.Project, limit, mark, &s); err != nil {
		return s, errorf(CodeDatabaseUnusable, err, "cannot read usage_events")
	}
	if err := readGrants(ctx, tx, since, &s); err != nil {
		return s, errorf(CodeDatabaseUnusable, err, "cannot read grant_request_events")
	}
	if err := readRenders(ctx, tx, since, &s); err != nil {
		return s, errorf(CodeDatabaseUnusable, err, "cannot read render_events")
	}
	return s, nil
}

func tableExists(ctx context.Context, q queryer, name string) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&n)
	return n > 0, err
}

// The list queries below share one shape. The first column is the entry's
// text value cut to [MaxValueChars] with substr, and the rows are grouped
// by that cut value; the last column says whether a value of the group was
// longer. The LIMIT is one more than the rows wanted, which is how a longer
// list is noticed without reading it.

// readUsage fills the numbers that come from usage_events. markTop says
// that the caller asked for every unit and query, so that a top list cut at
// limit is named in s.Truncated.
func readUsage(ctx context.Context, tx *sql.Tx, since, project string, limit int, markTop bool, s *Stats) error {
	if ok, err := tableExists(ctx, tx, "usage_events"); err != nil || !ok {
		return err
	}
	where, args := "timestamp >= ?", []any{since}
	if project != "" {
		where += " AND project = ?"
		args = append(args, project)
	}
	// listArgs are the arguments of a list query: the two for the cut, the
	// period and project, and the LIMIT.
	listArgs := func(rows int) []any {
		a := []any{MaxValueChars, MaxValueChars}
		a = append(a, args...)
		return append(a, rows+1)
	}

	err := tx.QueryRowContext(ctx, `
		SELECT COUNT(CASE WHEN event_type = 'search'   THEN 1 END),
		       COUNT(CASE WHEN event_type = 'get_unit' THEN 1 END),
		       COUNT(CASE WHEN event_type = 'search' AND result_count = 0 THEN 1 END),
		       COUNT(*)
		  FROM usage_events
		 WHERE `+where, args...).Scan(&s.TotalSearches, &s.TotalGets, &s.SearchesWithoutResult, &s.TotalEvents)
	if err != nil {
		return err
	}

	// A get_unit event counts towards the saving only when both numbers are
	// known; a unit without a declared estimate saves an unknown amount.
	// SQLite refuses a sum that does not fit 64 bits, so a file with absurd
	// numbers is an error and never a wrapped total.
	const saved = `COALESCE(SUM(CASE WHEN token_estimate IS NOT NULL AND manifest_token_total IS NOT NULL
	                              THEN manifest_token_total - token_estimate END), 0)`
	err = tx.QueryRowContext(ctx, `
		SELECT `+saved+`
		  FROM usage_events
		 WHERE event_type = 'get_unit' AND `+where, args...).Scan(&s.TokensSaved)
	if err != nil {
		return err
	}

	// The second sort key defines the order among units fetched equally
	// often, and so which of them the limit keeps. Without it the order is
	// whatever the query plan gives, and the plan depends on which indexes
	// the file has.
	units, err := tx.QueryContext(ctx, `
		SELECT substr(unit_id, 1, ?) AS k, COUNT(*) AS n, `+saved+`, MAX(length(unit_id)) > ?
		  FROM usage_events
		 WHERE event_type = 'get_unit' AND unit_id IS NOT NULL AND `+where+`
		 GROUP BY k
		 ORDER BY n DESC, k ASC
		 LIMIT ?`, listArgs(limit)...)
	if err != nil {
		return err
	}
	defer units.Close()
	cut := false
	for units.Next() {
		if len(s.TopUnits) == limit {
			cut = cut || markTop
			break
		}
		var u UnitCount
		var long bool
		if err := units.Scan(&u.UnitID, &u.AccessCount, &u.TokensSaved, &long); err != nil {
			return err
		}
		s.TopUnits = append(s.TopUnits, u)
		cut = cut || long
	}
	if err := units.Err(); err != nil {
		return err
	}
	s.markTruncated(ListTopUnits, cut)

	queries, err := tx.QueryContext(ctx, `
		SELECT substr(query, 1, ?) AS k, COUNT(*) AS n, MAX(length(query)) > ?
		  FROM usage_events
		 WHERE event_type = 'search' AND query IS NOT NULL AND `+where+`
		 GROUP BY k
		 ORDER BY n DESC, k ASC
		 LIMIT ?`, listArgs(limit)...)
	if err != nil {
		return err
	}
	defer queries.Close()
	cut = false
	for queries.Next() {
		if len(s.TopQueries) == limit {
			cut = cut || markTop
			break
		}
		var c QueryCount
		var long bool
		if err := queries.Scan(&c.Query, &c.Count, &long); err != nil {
			return err
		}
		s.TopQueries = append(s.TopQueries, c)
		cut = cut || long
	}
	if err := queries.Err(); err != nil {
		return err
	}
	s.markTruncated(ListTopQueries, cut)

	projects, err := tx.QueryContext(ctx, `
		SELECT substr(project, 1, ?) AS k, MAX(length(project)) > ?
		  FROM usage_events
		 WHERE project IS NOT NULL AND `+where+`
		 GROUP BY k
		 ORDER BY k ASC
		 LIMIT ?`, listArgs(MaxListRows)...)
	if err != nil {
		return err
	}
	defer projects.Close()
	cut = false
	for projects.Next() {
		if len(s.Projects) == MaxListRows {
			cut = true
			break
		}
		var p string
		var long bool
		if err := projects.Scan(&p, &long); err != nil {
			return err
		}
		s.Projects = append(s.Projects, p)
		cut = cut || long
	}
	if err := projects.Err(); err != nil {
		return err
	}
	s.markTruncated(ListProjects, cut)
	return nil
}

// readGrants fills s.Grants from grant_request_events.
func readGrants(ctx context.Context, tx *sql.Tx, since string, s *Stats) error {
	if ok, err := tableExists(ctx, tx, "grant_request_events"); err != nil || !ok {
		return err
	}
	g := &s.Grants
	err := tx.QueryRowContext(ctx, `
		SELECT COUNT(DISTINCT id),
		       COUNT(CASE WHEN event_type = 'granted' THEN 1 END),
		       COUNT(CASE WHEN event_type = 'denied'  THEN 1 END),
		       COUNT(CASE WHEN event_type = 'expired' THEN 1 END)
		  FROM grant_request_events
		 WHERE timestamp >= ?`, since).Scan(&g.Requests, &g.Granted, &g.Denied, &g.Expired)
	if err != nil {
		return err
	}
	// Four row counts of one table: the difference cannot leave 64 bits.
	g.Pending = g.Requests - g.Granted - g.Denied - g.Expired

	triggers, err := tx.QueryContext(ctx, `
		SELECT substr(trigger, 1, ?) AS k, COUNT(DISTINCT id) AS n, MAX(length(trigger)) > ?
		  FROM grant_request_events
		 WHERE timestamp >= ? AND trigger IS NOT NULL
		 GROUP BY k
		 ORDER BY n DESC, k ASC
		 LIMIT ?`, MaxValueChars, MaxValueChars, since, MaxListRows+1)
	if err != nil {
		return err
	}
	defer triggers.Close()
	cut := false
	for triggers.Next() {
		if len(g.ByTrigger) == MaxListRows {
			cut = true
			break
		}
		var c TriggerCount
		var long bool
		if err := triggers.Scan(&c.Trigger, &c.Count, &long); err != nil {
			return err
		}
		g.ByTrigger = append(g.ByTrigger, c)
		cut = cut || long
	}
	if err := triggers.Err(); err != nil {
		return err
	}
	s.markTruncated(ListByTrigger, cut)
	return nil
}

// readRenders fills s.Renders from render_events.
func readRenders(ctx context.Context, tx *sql.Tx, since string, s *Stats) error {
	if ok, err := tableExists(ctx, tx, "render_events"); err != nil || !ok {
		return err
	}
	var r RenderStats
	err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*), COUNT(CASE WHEN tier = 'failed' THEN 1 END), COALESCE(SUM(fields_quarantined), 0)
		  FROM render_events
		 WHERE timestamp >= ?`, since).Scan(&r.Total, &r.Failed, &r.FieldsQuarantined)
	if err != nil {
		return err
	}
	if r.Total > 0 {
		s.Renders = &r
	}
	return nil
}

// markTruncated names list in s.Truncated when cut is set.
func (s *Stats) markTruncated(list string, cut bool) {
	if cut {
		s.Truncated = append(s.Truncated, list)
	}
}
