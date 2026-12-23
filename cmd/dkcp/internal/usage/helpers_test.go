package usage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// openerEnv, when set, makes the test binary act as one server process: see
// openerProcess. Its value is the path of the database.
const openerEnv = "DKCP_USAGE_TEST_OPENER"

// noLinkEnv, when set beside openerEnv, makes that process work as on a file
// system without hard links.
const noLinkEnv = "DKCP_USAGE_TEST_NO_LINK"

func TestMain(m *testing.M) {
	if path := os.Getenv(openerEnv); path != "" {
		if os.Getenv(noLinkEnv) != "" {
			linkFile = func(string, string) error { return errors.ErrUnsupported }
		}
		os.Exit(openerProcess(path))
	}
	os.Exit(m.Run())
}

// openerProcess is the body of a child process of
// TestSeparateProcessesOpenOneDatabase. It says "ready", waits until the
// parent closes its standard input, so that all children start their work
// at one moment, then opens the database, records one search and closes.
func openerProcess(path string) int {
	fmt.Println("ready")
	_, _ = io.Copy(io.Discard, os.Stdin)
	ctx := context.Background()
	l, err := Open(ctx, Config{Path: path, HashQueries: true})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Open [%s]: %v\n", CodeOf(err), err)
		return 1
	}
	code := 0
	if err := l.Record(ctx, Event{Type: Search, Project: "opener", Query: "same"}); err != nil {
		fmt.Fprintf(os.Stderr, "Record [%s]: %v\n", CodeOf(err), err)
		code = 1
	}
	if err := l.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "Close [%s]: %v\n", CodeOf(err), err)
		code = 1
	}
	if c := l.Counters(); c != (Counters{Accepted: 1, Written: 1}) {
		fmt.Fprintf(os.Stderr, "counters %+v\n", c)
		code = 1
	}
	return code
}

// Paths from this package to files elsewhere in the repository.
const (
	proposalDir     = "../../../../docs/proposals/usage-schema"
	upstreamFixture = "../../../../conformance/upstream/fixtures/observability/prohibited-attempt.json"
)

// testTime is the clock of the tests.
var testTime = time.Date(2026, 12, 23, 9, 15, 30, 123_000_000, time.UTC)

func fixedClock() time.Time { return testTime }

// tempPath returns a database path in a directory that does not exist yet,
// inside the test's temporary directory. No test uses the real ~/.kcp.
func tempPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "kcp", "usage.db")
}

// openLog opens a recorder at path and closes it when the test ends.
func openLog(t *testing.T, cfg Config) *Log {
	t.Helper()
	if cfg.Now == nil {
		cfg.Now = fixedClock
	}
	l, err := Open(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

// rawDB opens the file with the plain driver, as another program would.
func rawDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open(driverName, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// buildLegacy creates a database at path from a file in testdata/legacy, in
// WAL mode as the Java writers set it.
func buildLegacy(t *testing.T, path, name string) {
	t.Helper()
	buildLegacyIn(t, path, name, "WAL")
}

// buildLegacyIn is buildLegacy with a journal mode: "DELETE" is SQLite's
// default, which kcp-dashboard's writer leaves in place.
func buildLegacyIn(t *testing.T, path, name, journal string) {
	t.Helper()
	ddl, err := os.ReadFile(filepath.Join("testdata", "legacy", name))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open(driverName, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("PRAGMA journal_mode = " + journal); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(ddl)); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}

func count(t *testing.T, db *sql.DB, query string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

// master returns the schema objects of a database as "type name: sql" lines
// in name order.
func master(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.Query(`SELECT type || ' ' || name || ': ' || COALESCE(sql, '')
	                         FROM sqlite_master WHERE name NOT LIKE 'sqlite_%' ORDER BY type, name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode().Perm()
}
