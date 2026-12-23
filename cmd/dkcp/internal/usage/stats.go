package usage

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"time"
)

// TopLimit is the number of units and of queries in a [Stats], unless the
// query asks for another.
const TopLimit = 10

// StatsQuery selects the events a [Stats] counts.
type StatsQuery struct {
	// Since is the start of the period, inclusive. Events are compared by
	// their timestamp text against [FormatTimestamp] of Since.
	Since time.Time
	// Project limits the usage events to one project when it is not empty.
	// It does not limit the grant requests, which carry no project.
	Project string
	// Limit is the number of units and of queries to list; zero means
	// [TopLimit] and a negative number means all of them.
	Limit int
	// BusyTimeout is how long a read waits for a writer's lock; zero means
	// [DefaultBusyTimeout].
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
	// Projects are the distinct projects of the counted events, sorted.
	Projects []string `json:"projects"`
	// Grants summarises grant_request_events.
	Grants GrantStats `json:"grant_requests"`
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
	// by trigger.
	ByTrigger []TriggerCount `json:"by_trigger"`
}

// TriggerCount is the number of grant requests raised by one trigger.
type TriggerCount struct {
	// Trigger is the reason escalation was raised.
	Trigger string `json:"trigger"`
	// Count is the number of distinct request ids.
	Count int64 `json:"count"`
}

// ReadStats reads the usage database at path and counts the events since
// q.Since. The file is opened read-only and is never created: a missing file
// gives [ErrNoData]. All numbers come from one snapshot, so they agree with
// each other while a server is writing. A database without a usage_events
// or grant_request_events table counts as having no such events.
func ReadStats(ctx context.Context, path string, q StatsQuery) (Stats, error) {
	// Slices are never nil, so that they encode as [] like upstream's.
	s := Stats{TopUnits: []UnitCount{}, TopQueries: []QueryCount{}, Projects: []string{}}
	s.Grants.ByTrigger = []TriggerCount{}

	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return s, &Error{Code: CodeNoData, Msg: "no usage database at " + path}
		}
		return s, errorf(CodeDatabaseUnusable, err, "cannot read the usage database")
	}
	timeout := q.BusyTimeout
	if timeout == 0 {
		timeout = DefaultBusyTimeout
	}
	// mode=ro makes SQLite refuse to create the file and refuse every write.
	name, err := dsn(path, "mode=ro", busyParam(timeout))
	if err != nil {
		return s, err
	}
	db, err := sql.Open(driverName, name)
	if err != nil {
		return s, errorf(CodeDatabaseUnusable, err, "cannot open the usage database")
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return s, errorf(CodeDatabaseUnusable, err, "cannot read the usage database")
	}
	defer tx.Rollback() // a read transaction has nothing to commit

	since := FormatTimestamp(q.Since)
	limit := q.Limit
	switch {
	case limit == 0:
		limit = TopLimit
	case limit < 0:
		limit = -1 // SQLite reads a negative LIMIT as no limit
	}
	if err := readUsage(ctx, tx, since, q.Project, limit, &s); err != nil {
		return s, errorf(CodeDatabaseUnusable, err, "cannot read usage_events")
	}
	if err := readGrants(ctx, tx, since, &s.Grants); err != nil {
		return s, errorf(CodeDatabaseUnusable, err, "cannot read grant_request_events")
	}
	return s, nil
}

func tableExists(ctx context.Context, q queryer, name string) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&n)
	return n > 0, err
}

func readUsage(ctx context.Context, tx *sql.Tx, since, project string, limit int, s *Stats) error {
	if ok, err := tableExists(ctx, tx, "usage_events"); err != nil || !ok {
		return err
	}
	where, args := "timestamp >= ?", []any{since}
	if project != "" {
		where += " AND project = ?"
		args = append(args, project)
	}

	err := tx.QueryRowContext(ctx, `
		SELECT COUNT(CASE WHEN event_type = 'search'   THEN 1 END),
		       COUNT(CASE WHEN event_type = 'get_unit' THEN 1 END),
		       COUNT(*)
		  FROM usage_events
		 WHERE `+where, args...).Scan(&s.TotalSearches, &s.TotalGets, &s.TotalEvents)
	if err != nil {
		return err
	}

	// A get_unit event counts towards the saving only when both numbers are
	// known; a unit without a declared estimate saves an unknown amount.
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
		SELECT unit_id, COUNT(*) AS n, `+saved+`
		  FROM usage_events
		 WHERE event_type = 'get_unit' AND unit_id IS NOT NULL AND `+where+`
		 GROUP BY unit_id
		 ORDER BY n DESC, unit_id ASC
		 LIMIT ?`, append(args[:len(args):len(args)], limit)...)
	if err != nil {
		return err
	}
	defer units.Close()
	for units.Next() {
		var u UnitCount
		if err := units.Scan(&u.UnitID, &u.AccessCount, &u.TokensSaved); err != nil {
			return err
		}
		s.TopUnits = append(s.TopUnits, u)
	}
	if err := units.Err(); err != nil {
		return err
	}

	queries, err := tx.QueryContext(ctx, `
		SELECT query, COUNT(*) AS n
		  FROM usage_events
		 WHERE event_type = 'search' AND query IS NOT NULL AND `+where+`
		 GROUP BY query
		 ORDER BY n DESC, query ASC
		 LIMIT ?`, append(args[:len(args):len(args)], limit)...)
	if err != nil {
		return err
	}
	defer queries.Close()
	for queries.Next() {
		var c QueryCount
		if err := queries.Scan(&c.Query, &c.Count); err != nil {
			return err
		}
		s.TopQueries = append(s.TopQueries, c)
	}
	if err := queries.Err(); err != nil {
		return err
	}

	projects, err := tx.QueryContext(ctx, `
		SELECT DISTINCT project
		  FROM usage_events
		 WHERE project IS NOT NULL AND `+where+`
		 ORDER BY project`, args...)
	if err != nil {
		return err
	}
	defer projects.Close()
	for projects.Next() {
		var p string
		if err := projects.Scan(&p); err != nil {
			return err
		}
		s.Projects = append(s.Projects, p)
	}
	return projects.Err()
}

func readGrants(ctx context.Context, tx *sql.Tx, since string, g *GrantStats) error {
	if ok, err := tableExists(ctx, tx, "grant_request_events"); err != nil || !ok {
		return err
	}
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
	g.Pending = g.Requests - g.Granted - g.Denied - g.Expired

	triggers, err := tx.QueryContext(ctx, `
		SELECT trigger, COUNT(DISTINCT id) AS n
		  FROM grant_request_events
		 WHERE timestamp >= ? AND trigger IS NOT NULL
		 GROUP BY trigger
		 ORDER BY n DESC, trigger ASC`, since)
	if err != nil {
		return err
	}
	defer triggers.Close()
	for triggers.Next() {
		var c TriggerCount
		if err := triggers.Scan(&c.Trigger, &c.Count); err != nil {
			return err
		}
		g.ByTrigger = append(g.ByTrigger, c)
	}
	return triggers.Err()
}
