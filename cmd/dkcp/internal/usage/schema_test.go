package usage

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The embedded DDL is the proposal file, byte for byte.
func TestEmbeddedSchemaIsTheProposalFile(t *testing.T) {
	proposal, err := os.ReadFile(filepath.Join(proposalDir, "usage-schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(proposal, []byte(SchemaSQL())) {
		t.Fatal("cmd/dkcp/internal/usage/schema.sql differs from docs/proposals/usage-schema/usage-schema.sql; copy the proposal file over it")
	}
}

// A database the recorder creates has exactly the objects that running the
// proposal file creates, and the version the file sets.
func TestOpenCreatesTheProposedSchema(t *testing.T) {
	proposal, err := os.ReadFile(filepath.Join(proposalDir, "usage-schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	reference := rawDB(t, filepath.Join(t.TempDir(), "reference.db"))
	if _, err := reference.Exec(string(proposal)); err != nil {
		t.Fatalf("the proposal file does not run: %v", err)
	}

	path := tempPath(t)
	l := openLog(t, Config{Path: path})
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	created := rawDB(t, path)

	want, got := master(t, reference), master(t, created)
	if !slices.Equal(want, got) {
		t.Errorf("sqlite_master differs.\nproposal file:\n%s\nrecorder:\n%s", strings.Join(want, "\n"), strings.Join(got, "\n"))
	}
	if len(want) != 5+13 {
		t.Errorf("the proposal defines %d objects, want 5 tables and 13 indexes", len(want))
	}
	for _, db := range []struct {
		name string
		n    int64
	}{{"proposal file", count(t, reference, "PRAGMA user_version")}, {"recorder", count(t, created, "PRAGMA user_version")}} {
		if db.n != SchemaVersion {
			t.Errorf("%s: user_version %d, want %d", db.name, db.n, SchemaVersion)
		}
	}
	var journal string
	if err := created.QueryRow("PRAGMA journal_mode").Scan(&journal); err != nil || journal != "wal" {
		t.Errorf("journal_mode %q (%v), want wal", journal, err)
	}
}

// Opening a database of the current version changes nothing in its schema.
func TestOpenIsIdempotent(t *testing.T) {
	path := tempPath(t)
	openLog(t, Config{Path: path}).Close()
	first := master(t, rawDB(t, path))
	openLog(t, Config{Path: path}).Close()
	if second := master(t, rawDB(t, path)); !slices.Equal(first, second) {
		t.Errorf("the schema changed on the second open:\n%s", strings.Join(second, "\n"))
	}
}

// Each upstream writer's database is brought to the current version without
// losing a row, and then takes a full event.
func TestMigrationOfUpstreamDatabases(t *testing.T) {
	cases := []struct {
		file         string
		version      int64
		usageRows    int64
		keepsNoIDCol bool     // the table has no id column and keeps none
		extraTables  []string // tables outside the schema that must survive
	}{
		{file: "kcp-mcp-java.sql", version: 1, usageRows: 3},
		{file: "kcp-commands.sql", version: 0, usageRows: 2},
		{file: "kcp-dashboard.sql", version: 0, usageRows: 2, keepsNoIDCol: true,
			extraTables: []string{"decision_traces", "trace_units", "prohibited_attempts"}},
	}
	want, err := schemaColumns(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			path := tempPath(t)
			buildLegacy(t, path, tc.file)
			before := rawDB(t, path)
			if v := count(t, before, "PRAGMA user_version"); v != tc.version {
				t.Fatalf("fixture has user_version %d, want %d", v, tc.version)
			}
			before.Close()

			l := openLog(t, Config{Path: path})
			err := l.Record(context.Background(), Event{
				Type: GetUnit, Project: "gamma", UnitID: "overview", TokenEstimate: Int(10), ManifestTokenTotal: Int(100),
				CorrelationID: "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01", SessionID: "s-9",
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := l.Close(); err != nil {
				t.Fatal(err)
			}

			db := rawDB(t, path)
			if v := count(t, db, "PRAGMA user_version"); v != SchemaVersion {
				t.Errorf("user_version %d after migration, want %d", v, SchemaVersion)
			}
			have, err := columns(context.Background(), db)
			if err != nil {
				t.Fatal(err)
			}
			present := map[string]bool{}
			for _, c := range have {
				present[c.table+"."+c.name] = true
			}
			for _, c := range want {
				missing := !present[c.table+"."+c.name]
				if c.table == "usage_events" && c.name == "id" && tc.keepsNoIDCol {
					if !missing {
						t.Error("usage_events gained an id column; the migration must not rebuild a table")
					}
					continue
				}
				if missing {
					t.Errorf("column %s.%s is missing after migration", c.table, c.name)
				}
			}
			// Every index of the schema exists.
			for _, idx := range schemaIndexes(t) {
				if count(t, db, "SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name=?", idx) != 1 {
					t.Errorf("index %s is missing after migration", idx)
				}
			}
			for _, table := range tc.extraTables {
				if count(t, db, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?", table) != 1 {
					t.Errorf("table %s was lost", table)
				}
			}
			if n := count(t, db, "SELECT COUNT(*) FROM usage_events"); n != tc.usageRows+1 {
				t.Errorf("%d usage rows, want the %d old ones and the new one", n, tc.usageRows)
			}
			// The new row is whole, and reachable by rowid whatever the table's form.
			var corr, session string
			err = db.QueryRow(`SELECT correlation_id, session_id FROM usage_events
			                    WHERE project = 'gamma' ORDER BY rowid DESC LIMIT 1`).Scan(&corr, &session)
			if err != nil || corr == "" || session != "s-9" {
				t.Errorf("new row: correlation_id %q, session_id %q, err %v", corr, session, err)
			}
		})
	}
}

// schemaIndexes returns the index names the schema file creates.
func schemaIndexes(t *testing.T) []string {
	t.Helper()
	db := rawDB(t, filepath.Join(t.TempDir(), "indexes.db"))
	if _, err := db.Exec(SchemaSQL()); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query("SELECT name FROM sqlite_master WHERE type='index' AND name NOT LIKE 'sqlite_%' ORDER BY name")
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
	return out
}

// A migration that cannot finish leaves the database as it was: the column
// it had already added is gone again and the version is unchanged.
func TestMigrationIsOneTransaction(t *testing.T) {
	path := tempPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	seed := rawDB(t, path)
	// grant_request_events lacks the optional column "trigger", which the
	// migration adds first. prohibited_attempt_events lacks the required
	// column "unit_id", which cannot be added: the migration stops there.
	for _, stmt := range []string{
		`CREATE TABLE grant_request_events (row_id INTEGER PRIMARY KEY, id TEXT NOT NULL, timestamp TEXT NOT NULL, event_type TEXT NOT NULL)`,
		`CREATE TABLE prohibited_attempt_events (id INTEGER PRIMARY KEY, timestamp TEXT NOT NULL)`,
		`PRAGMA user_version = 1`,
	} {
		if _, err := seed.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	before := master(t, seed)
	seed.Close()

	_, err := Open(context.Background(), Config{Path: path})
	if CodeOf(err) != CodeSchemaMismatch {
		t.Fatalf("Open: %v, want code %s", err, CodeSchemaMismatch)
	}
	db := rawDB(t, path)
	if after := master(t, db); !slices.Equal(before, after) {
		t.Errorf("the failed migration changed the schema:\n%s", strings.Join(after, "\n"))
	}
	if v := count(t, db, "PRAGMA user_version"); v != 1 {
		t.Errorf("user_version %d after a failed migration, want 1", v)
	}
}

// A database with a version this program does not know is refused, and not
// one byte of it changes.
func TestNewerVersionIsRefusedAndUntouched(t *testing.T) {
	path := tempPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	seed := rawDB(t, path)
	for _, stmt := range []string{
		`CREATE TABLE usage_events (id INTEGER PRIMARY KEY, something_new TEXT)`,
		`PRAGMA user_version = 3`,
	} {
		if _, err := seed.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	seed.Close()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	for _, open := range []func() error{
		func() error { _, err := Open(context.Background(), Config{Path: path}); return err },
		func() error { _, err := New(context.Background(), Config{Enabled: true, Path: path}); return err },
	} {
		err := open()
		if !errors.Is(err, ErrSchemaNewer) || CodeOf(err) != CodeSchemaNewer {
			t.Fatalf("error %v, want ErrSchemaNewer", err)
		}
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Error("the database file changed")
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("files beside the database after a refusal: %v", entries)
	}
}

// The reader queries of upstream's kcp stats and kcp-dashboard are answered
// from an index of the schema, not by scanning the table.
func TestReaderQueryShapesUseAnIndex(t *testing.T) {
	db := rawDB(t, filepath.Join(t.TempDir(), "plan.db"))
	if _, err := db.Exec(SchemaSQL()); err != nil {
		t.Fatal(err)
	}
	cases := []struct{ name, query, index string }{
		{"window", `SELECT COUNT(*) FROM usage_events WHERE timestamp >= ?`, "idx_usage_timestamp"},
		{"type in window", `SELECT COUNT(*) FROM usage_events WHERE event_type = 'get_unit' AND timestamp >= ?`, "idx_usage_timestamp"},
		{"saving", `SELECT SUM(manifest_token_total - token_estimate) FROM usage_events
		             WHERE event_type = 'get_unit' AND token_estimate IS NOT NULL AND timestamp >= ?`, "idx_usage_timestamp"},
		{"top units", `SELECT unit_id, COUNT(*) FROM usage_events
		                WHERE event_type = 'get_unit' AND unit_id IS NOT NULL AND timestamp >= ? GROUP BY unit_id`, "idx_usage_unit_id"},
		{"top queries", `SELECT query, COUNT(*) FROM usage_events
		                  WHERE event_type = 'search' AND query IS NOT NULL AND timestamp >= ? GROUP BY query`, "idx_usage_timestamp"},
		{"one run", `SELECT * FROM usage_events WHERE correlation_id = ? ORDER BY timestamp`, "idx_usage_correlation_id"},
		{"one unit", `SELECT COUNT(*) FROM usage_events WHERE unit_id = ?`, "idx_usage_unit_id"},
		{"one project", `SELECT COUNT(*) FROM usage_events WHERE project = ?`, "idx_usage_project"},
		// Counting distinct ids walks the id index, which is in id order.
		{"grant summary", `SELECT COUNT(DISTINCT id) FROM grant_request_events WHERE timestamp >= ?`, "idx_grant_id"},
		{"grant window", `SELECT * FROM grant_request_events WHERE timestamp >= ?`, "idx_grant_timestamp"},
		{"grant history", `SELECT * FROM grant_request_events WHERE id = ? ORDER BY timestamp`, "idx_grant_id"},
		{"repeat count", `SELECT COUNT(*) FROM prohibited_attempt_events WHERE unit_id = ? AND dimension = ? AND token = ?`, "idx_prohibited_signal"},
		{"quarantines of a render", `SELECT * FROM quarantine_events WHERE render_event_id = ?`, "idx_quarantine_render"},
		{"renders of a source", `SELECT * FROM render_events WHERE source_sha256 = ?`, "idx_render_source"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := make([]any, strings.Count(tc.query, "?"))
			for i := range args {
				args[i] = "x"
			}
			rows, err := db.Query("EXPLAIN QUERY PLAN "+tc.query, args...)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			var plan []string
			for rows.Next() {
				var id, parent, notUsed int
				var detail string
				if err := rows.Scan(&id, &parent, &notUsed, &detail); err != nil {
					t.Fatal(err)
				}
				plan = append(plan, detail)
			}
			if got := strings.Join(plan, "; "); !strings.Contains(got, "INDEX "+tc.index) {
				t.Errorf("plan %q does not use %s", got, tc.index)
			}
		})
	}
}
