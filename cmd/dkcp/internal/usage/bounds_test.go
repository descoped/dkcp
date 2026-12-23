package usage

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// foreignDB creates a database with the proposal's schema and runs
// statements on it, as a program other than the recorder would write it.
func foreignDB(t *testing.T, statements ...string) string {
	t.Helper()
	path := tempPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	db := rawDB(t, path)
	for _, stmt := range append([]string{"PRAGMA journal_mode = WAL", SchemaSQL()}, statements...) {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt[:min(len(stmt), 60)], err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// numbered is a SQL fragment that yields the integers 1 to n as column i.
func numbered(n string) string {
	return `WITH RECURSIVE seq(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM seq WHERE i < ` + n + `) `
}

// Every list of the stats has a bound, the cut is at a defined place, and a
// list that was cut is named.
func TestReadStatsBoundsItsLists(t *testing.T) {
	ctx := context.Background()
	since := at(1, 0)
	// 1003 projects, units, queries and triggers, each seen once, named so
	// that byte order is number order. The grant ids are distinct.
	path := foreignDB(t,
		numbered("1003")+`INSERT INTO usage_events (timestamp, event_type, project, unit_id)
			SELECT '2026-12-20T10:00:00.000Z', 'get_unit', printf('p%04d', i), printf('u%04d', i) FROM seq`,
		numbered("1003")+`INSERT INTO usage_events (timestamp, event_type, project, query)
			SELECT '2026-12-20T10:00:00.000Z', 'search', 'p0001', printf('q%04d', i) FROM seq`,
		numbered("1003")+`INSERT INTO grant_request_events (id, timestamp, event_type, trigger)
			SELECT printf('g%d', i), '2026-12-20T10:00:00.000Z', 'created', printf('t%04d', i) FROM seq`,
	)

	t.Run("projects and triggers", func(t *testing.T) {
		got, err := ReadStats(ctx, path, StatsQuery{Since: since})
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Projects) != MaxListRows || got.Projects[0] != "p0001" || got.Projects[MaxListRows-1] != "p1000" {
			t.Errorf("%d projects from %q to %q, want the first %d in byte order", len(got.Projects), got.Projects[0], got.Projects[len(got.Projects)-1], MaxListRows)
		}
		tr := got.Grants.ByTrigger
		if len(tr) != MaxListRows || tr[0].Trigger != "t0001" || tr[MaxListRows-1].Trigger != "t1000" {
			t.Errorf("%d triggers, want the first %d in byte order", len(tr), MaxListRows)
		}
		// The top lists were cut at the limit that was asked for: no mark.
		if want := []string{ListProjects, ListByTrigger}; !slices.Equal(got.Truncated, want) {
			t.Errorf("truncated %v, want %v", got.Truncated, want)
		}
		if got.TotalEvents != 2006 || got.Grants.Requests != 1003 {
			t.Errorf("the counts are cut too: %d events, %d requests", got.TotalEvents, got.Grants.Requests)
		}
	})
	t.Run("all units and queries", func(t *testing.T) {
		for _, limit := range []int{-1, MaxListRows + 1, 1 << 40} {
			got, err := ReadStats(ctx, path, StatsQuery{Since: since, Limit: limit})
			if err != nil {
				t.Fatal(err)
			}
			if len(got.TopUnits) != MaxListRows || got.TopUnits[MaxListRows-1].UnitID != "u1000" ||
				len(got.TopQueries) != MaxListRows || got.TopQueries[MaxListRows-1].Query != "q1000" {
				t.Errorf("limit %d: %d units, %d queries", limit, len(got.TopUnits), len(got.TopQueries))
			}
			if want := []string{ListTopUnits, ListTopQueries, ListProjects, ListByTrigger}; !slices.Equal(got.Truncated, want) {
				t.Errorf("limit %d: truncated %v, want %v", limit, got.Truncated, want)
			}
		}
	})
	t.Run("a list that fits is not marked", func(t *testing.T) {
		got, err := ReadStats(ctx, path, StatsQuery{Since: since, Project: "p0002", Limit: MaxListRows})
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Projects) != 1 || len(got.TopUnits) != 1 || slices.Contains(got.Truncated, ListProjects) || slices.Contains(got.Truncated, ListTopUnits) {
			t.Errorf("projects %v, units %v, truncated %v", got.Projects, got.TopUnits, got.Truncated)
		}
	})
}

// A text value of any length in a file another program wrote is read up to
// MaxValueChars characters; values that agree that far count as one.
func TestReadStatsBoundsItsValues(t *testing.T) {
	// Two megabytes of text each, and two values that differ only after the bound.
	const huge = "1048576"
	path := foreignDB(t,
		`INSERT INTO usage_events (timestamp, event_type, project, query) VALUES
			('2026-12-20T10:00:00.000Z', 'search', 'p', 'q' || hex(zeroblob(`+huge+`)) || 'first'),
			('2026-12-20T10:00:01.000Z', 'search', 'p', 'q' || hex(zeroblob(`+huge+`)) || 'second'),
			('2026-12-20T10:00:02.000Z', 'search', 'p', 'short')`,
		`INSERT INTO usage_events (timestamp, event_type, project, unit_id) VALUES
			('2026-12-20T10:00:00.000Z', 'get_unit', 'p' || hex(zeroblob(4096)), 'ø' || hex(zeroblob(4096)))`,
		`INSERT INTO grant_request_events (id, timestamp, event_type, trigger) VALUES
			('g1', '2026-12-20T10:00:00.000Z', 'created', 't' || hex(zeroblob(4096)))`,
	)
	got, err := ReadStats(context.Background(), path, StatsQuery{Since: at(1, 0)})
	if err != nil {
		t.Fatal(err)
	}
	cut := "q" + strings.Repeat("0", MaxValueChars-1)
	if len(got.TopQueries) != 2 || got.TopQueries[0] != (QueryCount{Query: cut, Count: 2}) || got.TopQueries[1].Query != "short" {
		t.Errorf("top queries: %d entries, first of %d bytes counted %d times", len(got.TopQueries), len(got.TopQueries[0].Query), got.TopQueries[0].Count)
	}
	// The bound is in characters: "ø" is two bytes and one character.
	if u := got.TopUnits[0].UnitID; u != "ø"+strings.Repeat("0", MaxValueChars-1) {
		t.Errorf("unit id of %d bytes", len(u))
	}
	if p := got.Projects; len(p) != 2 || len(p[0]) != 1 || len(p[1]) != MaxValueChars {
		t.Errorf("projects of %d entries", len(p))
	}
	if tr := got.Grants.ByTrigger; len(tr) != 1 || len(tr[0].Trigger) != MaxValueChars {
		t.Errorf("triggers %d", len(tr))
	}
	if want := []string{ListTopUnits, ListTopQueries, ListProjects, ListByTrigger}; !slices.Equal(got.Truncated, want) {
		t.Errorf("truncated %v, want %v", got.Truncated, want)
	}
}

// Token numbers whose sum does not fit 64 bits are an error with a code,
// never a total that wrapped around.
func TestReadStatsRefusesASumThatOverflows(t *testing.T) {
	path := foreignDB(t,
		`INSERT INTO usage_events (timestamp, event_type, project, unit_id, token_estimate, manifest_token_total) VALUES
			('2026-12-20T10:00:00.000Z', 'get_unit', 'p', 'u', 0, 9223372036854775807),
			('2026-12-20T10:00:01.000Z', 'get_unit', 'p', 'u', 0, 9223372036854775807)`,
	)
	got, err := ReadStats(context.Background(), path, StatsQuery{Since: at(1, 0)})
	if CodeOf(err) != CodeDatabaseUnusable {
		t.Fatalf("stats %+v, error %v, want code %s", got, err, CodeDatabaseUnusable)
	}
	if got.TokensSaved != 0 || got.TotalEvents != 0 {
		t.Errorf("a failed read returned numbers: %+v", got)
	}
}

// A reader that finds the file locked waits, and then says "busy", the code
// that means "try again". In WAL mode a writer never locks a reader out
// (TestReaderDuringWrites); a file that is not in WAL mode can be locked
// whole.
func TestReadStatsOfALockedDatabase(t *testing.T) {
	ctx := context.Background()
	path := tempPath(t)
	buildLegacyIn(t, path, "kcp-dashboard.sql", "DELETE")
	writer, err := rawDB(t, path).Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	if _, err := writer.ExecContext(ctx, "BEGIN EXCLUSIVE"); err != nil {
		t.Fatal(err)
	}

	const timeout = 100 * time.Millisecond
	start := time.Now()
	_, err = ReadStats(ctx, path, StatsQuery{Since: at(1, 0), BusyTimeout: timeout})
	if CodeOf(err) != CodeDatabaseBusy {
		t.Fatalf("ReadStats of a locked database: [%s] %v, want code %s", CodeOf(err), err, CodeDatabaseBusy)
	}
	if elapsed := time.Since(start); elapsed < timeout || elapsed > 10*time.Second {
		t.Errorf("ReadStats gave up after %v with a busy timeout of %v", elapsed, timeout)
	}

	// With time enough, the read waits until the writer lets go.
	released := make(chan error, 1)
	go func() {
		time.Sleep(200 * time.Millisecond)
		_, err := writer.ExecContext(ctx, "ROLLBACK")
		released <- err
	}()
	got, err := ReadStats(ctx, path, StatsQuery{Since: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), BusyTimeout: 30 * time.Second})
	if err != nil || got.TotalEvents != 2 {
		t.Errorf("ReadStats after the lock was released: %+v, %v", got, err)
	}
	if err := <-released; err != nil {
		t.Fatal(err)
	}
}

// A size or a timeout outside its range is refused before anything is
// allocated or opened: a queue size is an allocation, and SQLite keeps the
// timeout as milliseconds in 32 bits.
func TestConfigurationLimits(t *testing.T) {
	ctx := context.Background()
	for name, cfg := range map[string]Config{
		"queue too large":    {QueueSize: MaxQueueSize + 1},
		"queue at max int":   {QueueSize: int(^uint(0) >> 1)},
		"query too large":    {MaxQueryBytes: MaxQueryBytesLimit + 1},
		"timeout too long":   {BusyTimeout: MaxBusyTimeout + 1},
		"timeout that wraps": {BusyTimeout: 1<<63 - 1},
		"negative queue":     {QueueSize: -1},
		"negative timeout":   {BusyTimeout: -1},
	} {
		t.Run(name, func(t *testing.T) {
			cfg.Path = tempPath(t)
			if _, err := Open(ctx, cfg); CodeOf(err) != CodeConfigInvalid {
				t.Errorf("Open: %v, want code %s", err, CodeConfigInvalid)
			}
		})
	}
	t.Run("the limits themselves", func(t *testing.T) {
		l, err := Open(ctx, Config{Path: tempPath(t), QueueSize: MaxQueueSize, MaxQueryBytes: MaxQueryBytesLimit, BusyTimeout: MaxBusyTimeout})
		if err != nil {
			t.Fatal(err)
		}
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
	})
	for name, q := range map[string]StatsQuery{
		"reader timeout too long": {BusyTimeout: MaxBusyTimeout + 1},
		"reader timeout negative": {BusyTimeout: -1},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ReadStats(ctx, tempPath(t), q); CodeOf(err) != CodeConfigInvalid {
				t.Errorf("ReadStats: %v, want code %s", err, CodeConfigInvalid)
			}
		})
	}
}
