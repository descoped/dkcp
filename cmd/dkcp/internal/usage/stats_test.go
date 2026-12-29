package usage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
)

// writeEvents stores events in a new database and returns its path.
func writeEvents(t *testing.T, events ...Event) string {
	t.Helper()
	path := tempPath(t)
	l := openLog(t, Config{Path: path, QueueSize: len(events) + 1})
	for _, e := range events {
		if err := l.Record(context.Background(), e); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func at(day, second int) time.Time {
	return time.Date(2026, 12, day, 10, 0, second, 0, time.UTC)
}

// The counters of the stats, named and computed as the readers compute them.
func TestReadStatsCounts(t *testing.T) {
	get := func(day int, project, unit string, estimate, total *int64) Event {
		return Event{Type: GetUnit, Time: at(day, 0), Project: project, UnitID: unit, TokenEstimate: estimate, ManifestTokenTotal: total}
	}
	path := writeEvents(t,
		Event{Type: Search, Time: at(10, 0), Project: "alpha", Query: "deploy", ResultCount: Int(2)},
		Event{Type: Search, Time: at(11, 0), Project: "alpha", Query: "deploy", ResultCount: Int(2)},
		Event{Type: Search, Time: at(11, 1), Project: "beta", Query: "auth", ResultCount: Int(0)},
		Event{Type: Search, Time: at(11, 2), Project: "beta"}, // no query text: counted, not listed
		get(10, "alpha", "guide", Int(1000), Int(5000)),
		get(11, "alpha", "guide", Int(1000), Int(5000)),
		get(11, "alpha", "overview", nil, Int(5000)), // no declared estimate: no saving
		get(11, "beta", "api", Int(300), nil),        // no manifest total: no saving
		get(12, "beta", "api", Int(300), Int(1000)),
		Event{Type: Inject, Time: at(12, 0), Project: "alpha", UnitID: "git-log", TokenEstimate: Int(50)},
		Event{Type: Filter, Time: at(12, 1), Project: "alpha", UnitID: "git-log"},
		Event{Type: Search, Time: at(1, 0), Project: "old", Query: "before the period"},
	)
	since := at(10, 0)

	t.Run("all projects", func(t *testing.T) {
		got, err := ReadStats(context.Background(), path, StatsQuery{Since: since})
		if err != nil {
			t.Fatal(err)
		}
		want := Stats{
			TotalSearches: 4, TotalGets: 5, TotalEvents: 11, TokensSaved: 4000 + 4000 + 700,
			SearchesWithoutResult: 1, // the one of beta without a result count is unknown and not counted
			TopUnits: []UnitCount{
				{UnitID: "api", AccessCount: 2, TokensSaved: 700},
				{UnitID: "guide", AccessCount: 2, TokensSaved: 8000},
				{UnitID: "overview", AccessCount: 1, TokensSaved: 0},
			},
			TopQueries: []QueryCount{{Query: "deploy", Count: 2}, {Query: "auth", Count: 1}},
			Projects:   []string{"alpha", "beta"},
			Grants:     GrantStats{ByTrigger: []TriggerCount{}},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("\n got %+v\nwant %+v", got, want)
		}
	})
	t.Run("one project", func(t *testing.T) {
		got, err := ReadStats(context.Background(), path, StatsQuery{Since: since, Project: "beta"})
		if err != nil {
			t.Fatal(err)
		}
		want := Stats{
			TotalSearches: 2, TotalGets: 2, TotalEvents: 4, TokensSaved: 700, SearchesWithoutResult: 1,
			TopUnits:   []UnitCount{{UnitID: "api", AccessCount: 2, TokensSaved: 700}},
			TopQueries: []QueryCount{{Query: "auth", Count: 1}},
			Projects:   []string{"beta"},
			Grants:     GrantStats{ByTrigger: []TriggerCount{}},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("\n got %+v\nwant %+v", got, want)
		}
	})
	t.Run("the start of the period is inclusive", func(t *testing.T) {
		for _, tc := range []struct {
			since time.Time
			want  int64
		}{
			{at(12, 1), 1},                               // exactly the last event
			{at(12, 1).Add(time.Millisecond), 0},         // one millisecond later
			{at(12, 1).Add(-time.Millisecond), 1},        // one millisecond earlier
			{at(12, 0), 3},                               // the read, the inject and the filter of the 12th
			{at(1, 0), 12},                               // everything
			{at(12, 1).In(time.FixedZone("x", 7200)), 1}, // the zone of Since does not matter
		} {
			got, err := ReadStats(context.Background(), path, StatsQuery{Since: tc.since})
			if err != nil {
				t.Fatal(err)
			}
			if got.TotalEvents != tc.want {
				t.Errorf("since %s: %d events, want %d", FormatTimestamp(tc.since), got.TotalEvents, tc.want)
			}
		}
	})
}

// The lists are cut at ten, and equal counts are in ascending order of the
// id, so the cut is the same on every run.
func TestReadStatsTopTenAndTies(t *testing.T) {
	var events []Event
	for i := 12; i >= 1; i-- { // written in descending order of the name
		events = append(events,
			Event{Type: GetUnit, Time: at(10, i), Project: "p", UnitID: fmt.Sprintf("unit-%02d", i)},
			Event{Type: Search, Time: at(10, i), Project: "p", Query: fmt.Sprintf("query %02d", i)})
	}
	events = append(events,
		Event{Type: GetUnit, Time: at(11, 0), Project: "p", UnitID: "unit-12"},
		Event{Type: Search, Time: at(11, 0), Project: "p", Query: "query 12"})
	path := writeEvents(t, events...)

	got, err := ReadStats(context.Background(), path, StatsQuery{Since: at(1, 0)})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.TopUnits) != TopLimit || len(got.TopQueries) != TopLimit {
		t.Fatalf("%d units and %d queries, want %d of each", len(got.TopUnits), len(got.TopQueries), TopLimit)
	}
	if got.TopUnits[0] != (UnitCount{UnitID: "unit-12", AccessCount: 2}) || got.TopQueries[0] != (QueryCount{Query: "query 12", Count: 2}) {
		t.Errorf("first entries %+v and %+v", got.TopUnits[0], got.TopQueries[0])
	}
	for i := 1; i < TopLimit; i++ {
		if want := fmt.Sprintf("unit-%02d", i); got.TopUnits[i].UnitID != want {
			t.Errorf("unit %d is %s, want %s", i, got.TopUnits[i].UnitID, want)
		}
		if want := fmt.Sprintf("query %02d", i); got.TopQueries[i].Query != want {
			t.Errorf("query %d is %s, want %s", i, got.TopQueries[i].Query, want)
		}
	}

	all, err := ReadStats(context.Background(), path, StatsQuery{Since: at(1, 0), Limit: -1})
	if err != nil {
		t.Fatal(err)
	}
	if len(all.TopUnits) != 12 || len(all.TopQueries) != 12 {
		t.Errorf("without a limit: %d units and %d queries, want 12 of each", len(all.TopUnits), len(all.TopQueries))
	}
	three, err := ReadStats(context.Background(), path, StatsQuery{Since: at(1, 0), Limit: 3})
	if err != nil || len(three.TopUnits) != 3 {
		t.Errorf("limit 3: %d units (%v)", len(three.TopUnits), err)
	}
}

// Grant requests are counted per request id; pending is what has no
// resolution row in the period.
func TestReadStatsGrantRequests(t *testing.T) {
	path := tempPath(t)
	buildLegacy(t, path, "kcp-mcp-java.sql")
	got, err := ReadStats(context.Background(), path, StatsQuery{Since: at(1, 0)})
	if err != nil {
		t.Fatal(err)
	}
	want := GrantStats{Requests: 2, Granted: 1, Pending: 1, ByTrigger: []TriggerCount{
		{Trigger: "insufficient_authority_level", Count: 1},
		{Trigger: "requires_approval", Count: 1},
	}}
	if !reflect.DeepEqual(got.Grants, want) {
		t.Errorf("\n got %+v\nwant %+v", got.Grants, want)
	}
	// The Java bridge's timestamps have six fractional digits; they are
	// still inside the period.
	if got.TotalSearches != 1 || got.TotalGets != 2 || got.TokensSaved != 7500 {
		t.Errorf("usage of the Java database: %+v", got)
	}
}

// A database of any upstream writer is read as it is, without a migration.
func TestReadStatsOfUpstreamDatabases(t *testing.T) {
	for file, wantEvents := range map[string]int64{"kcp-mcp-java.sql": 3, "kcp-commands.sql": 2, "kcp-dashboard.sql": 2} {
		path := tempPath(t)
		buildLegacy(t, path, file)
		before := master(t, rawDB(t, path))
		got, err := ReadStats(context.Background(), path, StatsQuery{Since: at(1, 0)})
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if got.TotalEvents != wantEvents {
			t.Errorf("%s: %d events, want %d", file, got.TotalEvents, wantEvents)
		}
		if after := master(t, rawDB(t, path)); !reflect.DeepEqual(before, after) {
			t.Errorf("%s: reading changed the schema", file)
		}
	}
}

// Reading never creates the file, and a file without the tables is a
// database with no events. Upstream's reader stops with "no such table" on
// the second and third.
func TestReadStatsWithoutData(t *testing.T) {
	ctx := context.Background()
	t.Run("no file", func(t *testing.T) {
		path := tempPath(t)
		_, err := ReadStats(ctx, path, StatsQuery{Since: at(1, 0)})
		if !errors.Is(err, ErrNoData) || CodeOf(err) != CodeNoData {
			t.Errorf("error %v, want ErrNoData", err)
		}
		if _, err := os.Stat(filepath.Dir(path)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("reading created the directory: %v", err)
		}
	})
	t.Run("empty file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "usage.db")
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := ReadStats(ctx, path, StatsQuery{Since: at(1, 0)})
		if err != nil || got.TotalEvents != 0 || got.TopUnits == nil || got.Projects == nil || got.Grants.ByTrigger == nil {
			t.Errorf("stats %+v, error %v", got, err)
		}
		if fi, err := os.Stat(path); err != nil || fi.Size() != 0 {
			t.Errorf("reading wrote to the empty file: %v", err)
		}
	})
	t.Run("only the grant table", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "usage.db")
		db := rawDB(t, path)
		for _, stmt := range []string{
			`CREATE TABLE grant_request_events (row_id INTEGER PRIMARY KEY, id TEXT NOT NULL, timestamp TEXT NOT NULL, event_type TEXT NOT NULL, trigger TEXT)`,
			`INSERT INTO grant_request_events (id, timestamp, event_type, trigger) VALUES ('g1', '2026-12-20T00:00:00.000Z', 'created', 'requires_approval')`,
		} {
			if _, err := db.Exec(stmt); err != nil {
				t.Fatal(err)
			}
		}
		db.Close()
		got, err := ReadStats(ctx, path, StatsQuery{Since: at(1, 0)})
		if err != nil || got.TotalEvents != 0 || got.Grants.Requests != 1 || got.Grants.Pending != 1 {
			t.Errorf("stats %+v, error %v", got, err)
		}
	})
	t.Run("not a database", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "usage.db")
		if err := os.WriteFile(path, []byte("this file is plain text, a hundred bytes or more of it, so that it cannot pass for an empty database file"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadStats(ctx, path, StatsQuery{Since: at(1, 0)}); CodeOf(err) != CodeDatabaseUnusable {
			t.Errorf("error %v, want code %s", err, CodeDatabaseUnusable)
		}
	})
	t.Run("cancelled context", func(t *testing.T) {
		path := writeEvents(t, Event{Type: Search, Time: at(10, 0), Project: "p"})
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := ReadStats(cancelled, path, StatsQuery{Since: at(1, 0)}); !errors.Is(err, context.Canceled) {
			t.Errorf("error %v, want context.Canceled", err)
		}
	})
}

// A path with characters that mean something in a URI is opened as a path.
func TestPathsWithURICharacters(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a b#c%20d")
	name := "usage?x=1.db"
	if runtime.GOOS == "windows" {
		name = "usage&x=1.db" // a file name cannot contain "?" there
	}
	path := filepath.Join(dir, name)
	l := openLog(t, Config{Path: path})
	if err := l.Record(context.Background(), Event{Type: Search, Project: "p", Query: "q"}); err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the database is not at its path: %v", err)
	}
	got, err := ReadStats(context.Background(), path, StatsQuery{Since: testTime.Add(-time.Hour)})
	if err != nil || got.TotalSearches != 1 {
		t.Errorf("stats %+v, error %v", got, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != name && e.Name() != name+"-wal" && e.Name() != name+"-shm" {
			t.Errorf("unexpected file %q", e.Name())
		}
	}
}
