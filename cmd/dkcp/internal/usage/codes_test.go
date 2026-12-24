package usage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Every error an exported function returns carries a code. The cases are
// one failing input for each way a function can fail; a new error path
// without a code fails here once it has a case.
func TestEveryErrorHasACode(t *testing.T) {
	ctx := context.Background()
	done, cancel := context.WithCancel(ctx)
	cancel()

	notADatabase := func(t *testing.T) string {
		path := filepath.Join(t.TempDir(), "usage.db")
		if err := os.WriteFile(path, []byte(strings.Repeat("this is not a database\n", 100)), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	withVersion := func(t *testing.T, statements ...string) string {
		path := filepath.Join(t.TempDir(), "usage.db")
		db := rawDB(t, path)
		for _, stmt := range statements {
			if _, err := db.Exec(stmt); err != nil {
				t.Fatal(err)
			}
		}
		db.Close()
		return path
	}
	// locked returns a database that is not in WAL mode and is locked whole
	// until the test ends.
	locked := func(t *testing.T) string {
		path := tempPath(t)
		buildLegacyIn(t, path, "kcp-dashboard.sql", "DELETE")
		conn, err := rawDB(t, path).Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		if _, err := conn.ExecContext(ctx, "BEGIN EXCLUSIVE"); err != nil {
			t.Fatal(err)
		}
		return path
	}
	openErr := func(c context.Context, cfg Config) error {
		l, err := Open(c, cfg)
		if err == nil {
			l.Close()
		}
		return err
	}
	newErr := func(cfg Config) error {
		cfg.Enabled = true
		r, err := New(ctx, cfg)
		if err == nil {
			r.Close()
		}
		return err
	}
	statsErr := func(c context.Context, path string, q StatsQuery) error {
		_, err := ReadStats(c, path, q)
		return err
	}
	parseErr := func(line string) error {
		_, err := ParseJSONLine([]byte(line))
		return err
	}
	lineErr := func(e Event) error {
		_, err := JSONLine(e)
		return err
	}
	valid := Event{Type: Search, Project: "p", Time: testTime}

	cases := []struct {
		name string
		want Code
		err  func(t *testing.T) error
	}{
		{"Open without a path", CodeConfigInvalid, func(*testing.T) error { return openErr(ctx, Config{}) }},
		{"Open with a negative size", CodeConfigInvalid, func(t *testing.T) error { return openErr(ctx, Config{Path: tempPath(t), QueueSize: -1}) }},
		{"Open with a size out of range", CodeConfigInvalid, func(t *testing.T) error { return openErr(ctx, Config{Path: tempPath(t), QueueSize: MaxQueueSize + 1}) }},
		{"Open with a short salt", CodeConfigInvalid, func(t *testing.T) error {
			return openErr(ctx, Config{Path: tempPath(t), HashQueries: true, Salt: []byte("short")})
		}},
		{"Open with a damaged salt file", CodeConfigInvalid, func(t *testing.T) error {
			path := filepath.Join(t.TempDir(), "usage.db")
			if err := os.WriteFile(path+SaltSuffix, []byte("not hex\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			return openErr(ctx, Config{Path: path, HashQueries: true})
		}},
		{"Open with a context that has ended", CodeCancelled, func(t *testing.T) error { return openErr(done, Config{Path: tempPath(t)}) }},
		{"Open where the directory cannot be made", CodeDatabaseUnusable, func(t *testing.T) error {
			return openErr(ctx, Config{Path: filepath.Join(notADatabase(t), "kcp", "usage.db")})
		}},
		{"Open of a directory", CodeDatabaseUnusable, func(t *testing.T) error { return openErr(ctx, Config{Path: t.TempDir()}) }},
		{"Open of a file that is not a database", CodeDatabaseUnusable, func(t *testing.T) error { return openErr(ctx, Config{Path: notADatabase(t)}) }},
		{"Open of a newer version", CodeSchemaNewer, func(t *testing.T) error {
			return openErr(ctx, Config{Path: withVersion(t, "PRAGMA user_version = 3")})
		}},
		{"Open of a table that cannot be migrated", CodeSchemaMismatch, func(t *testing.T) error {
			return openErr(ctx, Config{Path: withVersion(t, "CREATE TABLE prohibited_attempt_events (id INTEGER PRIMARY KEY)")})
		}},
		{"Open of a usage_events table without the columns", CodeSchemaMismatch, func(t *testing.T) error {
			return openErr(ctx, Config{Path: withVersion(t, "CREATE TABLE usage_events (id INTEGER PRIMARY KEY, timestamp TEXT)", "CREATE VIEW grant_request_events AS SELECT 1")})
		}},
		{"Open of a locked database", CodeDatabaseBusy, func(t *testing.T) error {
			return openErr(ctx, Config{Path: locked(t), BusyTimeout: 20 * time.Millisecond})
		}},
		{"Open of a locked database with a deadline", CodeCancelled, func(t *testing.T) error {
			limited, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
			defer cancel()
			return openErr(limited, Config{Path: locked(t), BusyTimeout: time.Minute})
		}},
		{"New without a path", CodeConfigInvalid, func(*testing.T) error { return newErr(Config{}) }},
		{"New of a file that is not a database", CodeDatabaseUnusable, func(t *testing.T) error { return newErr(Config{Path: notADatabase(t)}) }},

		{"Record of an unknown type", CodeEventInvalid, func(t *testing.T) error {
			return openLog(t, Config{Path: tempPath(t)}).Record(ctx, Event{Type: "other", Project: "p"})
		}},
		{"Record without a project", CodeEventInvalid, func(t *testing.T) error {
			return openLog(t, Config{Path: tempPath(t)}).Record(ctx, Event{Type: Search})
		}},
		{"Record with a context that has ended", CodeCancelled, func(t *testing.T) error {
			return openLog(t, Config{Path: tempPath(t)}).Record(done, valid)
		}},
		{"Record after Close", CodeClosed, func(t *testing.T) error {
			l := openLog(t, Config{Path: tempPath(t)})
			l.Close()
			return l.Record(ctx, valid)
		}},
		{"Record into a full queue", CodeQueueFull, func(t *testing.T) error {
			path := tempPath(t)
			l := openLog(t, Config{Path: path, QueueSize: 1, BusyTimeout: 30 * time.Second})
			// Hold the write lock, so that the writer cannot empty the queue.
			conn, err := rawDB(t, path).Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
				t.Fatal(err)
			}
			defer conn.ExecContext(ctx, "ROLLBACK")
			for i := 0; i < 10; i++ {
				if err := l.Record(ctx, valid); err != nil {
					return err
				}
			}
			return nil
		}},
		{"Close after a write that failed", CodeDatabaseUnusable, func(t *testing.T) error {
			path := tempPath(t)
			l := openLog(t, Config{Path: path, BusyTimeout: 10 * time.Millisecond})
			conn, err := rawDB(t, path).Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
				t.Fatal(err)
			}
			defer conn.ExecContext(ctx, "ROLLBACK")
			if err := l.Record(ctx, valid); err != nil {
				t.Fatal(err)
			}
			return l.Close()
		}},

		{"ReadStats without a file", CodeNoData, func(t *testing.T) error { return statsErr(ctx, tempPath(t), StatsQuery{}) }},
		{"ReadStats of a file that is not a database", CodeDatabaseUnusable, func(t *testing.T) error { return statsErr(ctx, notADatabase(t), StatsQuery{}) }},
		{"ReadStats of a directory", CodeDatabaseUnusable, func(t *testing.T) error { return statsErr(ctx, t.TempDir(), StatsQuery{}) }},
		{"ReadStats below a file", CodeDatabaseUnusable, func(t *testing.T) error {
			if runtime.GOOS == "windows" {
				t.Skip("on Windows a path below a file is a missing file, which is no_data")
			}
			return statsErr(ctx, filepath.Join(notADatabase(t), "usage.db"), StatsQuery{})
		}},
		{"ReadStats with a timeout out of range", CodeConfigInvalid, func(t *testing.T) error {
			return statsErr(ctx, tempPath(t), StatsQuery{BusyTimeout: -1})
		}},
		{"ReadStats with a context that has ended", CodeCancelled, func(t *testing.T) error {
			return statsErr(done, writeEvents(t, valid), StatsQuery{})
		}},
		{"ReadStats of a locked database", CodeDatabaseBusy, func(t *testing.T) error {
			return statsErr(ctx, locked(t), StatsQuery{BusyTimeout: 20 * time.Millisecond})
		}},
		{"ReadStats of a table without the columns", CodeDatabaseUnusable, func(t *testing.T) error {
			return statsErr(ctx, withVersion(t, "CREATE TABLE usage_events (id INTEGER PRIMARY KEY)"), StatsQuery{})
		}},

		{"JSONLine without a time", CodeEventInvalid, func(*testing.T) error { return lineErr(Event{Type: Search, Project: "p"}) }},
		{"JSONLine of an invalid event", CodeEventInvalid, func(*testing.T) error { return lineErr(Event{Type: Search, Time: testTime}) }},
		{"ParseJSONLine of text", CodeEventInvalid, func(*testing.T) error { return parseErr("not JSON") }},
		{"ParseJSONLine of an unknown key", CodeEventInvalid, func(*testing.T) error { return parseErr(`{"kind":"usage","extra":1}`) }},
		{"ParseJSONLine of another kind", CodeEventInvalid, func(*testing.T) error { return parseErr(`{"kind":"render"}`) }},
		{"ParseJSONLine of a bad timestamp", CodeEventInvalid, func(*testing.T) error {
			return parseErr(`{"kind":"usage","timestamp":"yesterday","event_type":"search","project":"p"}`)
		}},
		{"ParseJSONLine of two values", CodeEventInvalid, func(*testing.T) error { return parseErr(`{"kind":"usage"} {}`) }},

		{"DefaultPath without a home directory", CodeConfigInvalid, func(t *testing.T) error {
			if runtime.GOOS == "plan9" {
				t.Skip("the home directory has another variable there")
			}
			t.Setenv(EnvPath, "")
			t.Setenv("HOME", "")
			t.Setenv("USERPROFILE", "")
			_, err := DefaultPath()
			return err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.err(t)
			if err == nil {
				t.Fatal("no error")
			}
			if got := CodeOf(err); got == "" || got != tc.want {
				t.Errorf("code %q, want %q: %v", got, tc.want, err)
			}
			if !strings.HasPrefix(err.Error(), "usage: ") {
				t.Errorf("the message does not name the package: %q", err)
			}
		})
	}
}

// TestNilErrorHasNoCode gives CodeOf a nil *Error in an error value, alone
// and wrapped. errors.As and errors.Is find it; it has no code, matches no
// sentinel and is never dereferenced.
func TestNilErrorHasNoCode(t *testing.T) {
	var none *Error
	for _, err := range []error{none, fmt.Errorf("open the log: %w", none)} {
		if got := CodeOf(err); got != "" {
			t.Errorf("CodeOf(%v) = %q", err, got)
		}
		if errors.Is(err, ErrNoData) || errors.Is(ErrNoData, err) {
			t.Errorf("%v matches a sentinel", err)
		}
		if err.Error() == "" || errors.Unwrap(none) != nil {
			t.Errorf("the text %q, the cause %v", err, errors.Unwrap(none))
		}
	}
	if CodeOf(nil) != "" {
		t.Error("no error has a code")
	}
}
