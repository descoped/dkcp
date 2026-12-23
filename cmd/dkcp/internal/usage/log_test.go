package usage

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// With the log off, nothing is created: not the file, not its directory.
func TestDisabledLogWritesNothing(t *testing.T) {
	dir := t.TempDir()
	for _, cfg := range []Config{
		{},
		{Path: filepath.Join(dir, "kcp", "usage.db"), HashQueries: true},
	} {
		r, err := New(context.Background(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := r.(Nop); !ok {
			t.Fatalf("New returned %T for a disabled log, want Nop", r)
		}
		if err := r.Record(context.Background(), Event{Type: Search, Project: "p", Query: "secret"}); err != nil {
			t.Errorf("Record: %v", err)
		}
		if err := r.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("a disabled log created %v", entries)
	}
}

// An enabled log needs a path.
func TestEnabledLogNeedsAPath(t *testing.T) {
	_, err := New(context.Background(), Config{Enabled: true})
	if CodeOf(err) != CodeConfigInvalid {
		t.Errorf("error %v, want code %s", err, CodeConfigInvalid)
	}
}

// A new database is readable by its owner only, and so are the directory
// and the WAL files. An existing directory keeps its mode.
func TestPermissionBits(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no permission bits; access there is by the ACL the file inherits from its directory")
	}
	t.Run("new directory and file", func(t *testing.T) {
		path := tempPath(t)
		l := openLog(t, Config{Path: path, HashQueries: true})
		if err := l.Record(context.Background(), Event{Type: Search, Project: "p", Query: "q"}); err != nil {
			t.Fatal(err)
		}
		// The WAL files exist while the database is open.
		waitFor(t, func() bool { return l.Counters().Written == 1 })
		for _, f := range []struct {
			path string
			want os.FileMode
		}{
			{filepath.Dir(path), 0o700},
			{path, 0o600},
			{path + "-wal", 0o600},
			{path + "-shm", 0o600},
			{path + SaltSuffix, 0o600},
		} {
			if got := mode(t, f.path); got != f.want {
				t.Errorf("%s has mode %o, want %o", filepath.Base(f.path), got, f.want)
			}
		}
	})
	t.Run("existing directory", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "kcp")
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "usage.db")
		openLog(t, Config{Path: path}).Close()
		if got := mode(t, dir); got != 0o755 {
			t.Errorf("the existing directory changed to mode %o", got)
		}
		if got := mode(t, path); got != 0o600 {
			t.Errorf("the database has mode %o, want 600", got)
		}
	})
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not reached in 10s")
		}
		time.Sleep(time.Millisecond)
	}
}

// An event is stored column for column, with NULL for what is not set and
// the timestamp in the fixed form.
func TestRecordStoresTheEvent(t *testing.T) {
	path := tempPath(t)
	l := openLog(t, Config{Path: path})
	ctx := context.Background()
	explicit := time.Date(2026, 1, 2, 3, 4, 5, 6_700_000, time.FixedZone("CET", 3600))
	events := []Event{
		{Type: Search, Project: "alpha", Query: "how do I deploy?", ResultCount: Int(0), ManifestTokenTotal: Int(9000)},
		{Type: GetUnit, Time: explicit, Project: "alpha", UnitID: "deploy-guide", TokenEstimate: Int(1500), ManifestTokenTotal: Int(9000),
			CorrelationID: "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01", SessionID: "s-1"},
	}
	for _, e := range events {
		if err := l.Record(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if c := l.Counters(); c != (Counters{Accepted: 2, Written: 2}) {
		t.Errorf("counters %+v", c)
	}

	rows, err := rawDB(t, path).Query(`SELECT id, timestamp, event_type, project, query, unit_id, result_count,
		token_estimate, manifest_token_total, correlation_id, session_id FROM usage_events ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	type stored struct {
		id                          int64
		timestamp, eventType, proj  string
		query, unit, corr, session  sql.NullString
		results, estimate, manifest sql.NullInt64
	}
	var got []stored
	for rows.Next() {
		var s stored
		if err := rows.Scan(&s.id, &s.timestamp, &s.eventType, &s.proj, &s.query, &s.unit, &s.results,
			&s.estimate, &s.manifest, &s.corr, &s.session); err != nil {
			t.Fatal(err)
		}
		got = append(got, s)
	}
	str := func(s string) sql.NullString { return sql.NullString{String: s, Valid: true} }
	num := func(n int64) sql.NullInt64 { return sql.NullInt64{Int64: n, Valid: true} }
	want := []stored{
		{id: 1, timestamp: "2026-12-23T09:15:30.123Z", eventType: "search", proj: "alpha",
			query: str("how do I deploy?"), results: num(0), manifest: num(9000)},
		{id: 2, timestamp: "2026-01-02T02:04:05.006Z", eventType: "get_unit", proj: "alpha",
			unit: str("deploy-guide"), estimate: num(1500), manifest: num(9000),
			corr: str("00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"), session: str("s-1")},
	}
	if len(got) != len(want) {
		t.Fatalf("%d rows, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row %d:\n got %+v\nwant %+v", i+1, got[i], want[i])
		}
	}
}

// Many goroutines, and two recorders on one file as two servers would be,
// lose no event.
func TestConcurrentWriters(t *testing.T) {
	path := tempPath(t)
	const recorders, goroutines, perGoroutine = 2, 8, 150
	logs := make([]*Log, recorders)
	for i := range logs {
		logs[i] = openLog(t, Config{Path: path, QueueSize: goroutines * perGoroutine})
	}
	var wg sync.WaitGroup
	for _, l := range logs {
		for g := 0; g < goroutines; g++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := 0; i < perGoroutine; i++ {
					if err := l.Record(context.Background(), Event{Type: Search, Project: "p", Query: "q", ResultCount: Int(i)}); err != nil {
						t.Errorf("Record: %v", err)
						return
					}
				}
			}()
		}
	}
	wg.Wait()
	for _, l := range logs {
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
		if c := l.Counters(); c.Written != goroutines*perGoroutine || c.Dropped != 0 || c.Failed != 0 {
			t.Errorf("counters %+v", c)
		}
	}
	if n := count(t, rawDB(t, path), "SELECT COUNT(*) FROM usage_events"); n != recorders*goroutines*perGoroutine {
		t.Errorf("%d rows, want %d", n, recorders*goroutines*perGoroutine)
	}
}

// When the writer cannot keep up, Record returns at once, drops what does
// not fit, counts it, and what was accepted is written in the end.
func TestFullQueueDropsAndCounts(t *testing.T) {
	path := tempPath(t)
	const queue, sent = 8, 40
	l := openLog(t, Config{Path: path, QueueSize: queue, BusyTimeout: 30 * time.Second})

	// Another connection holds the write lock, so the writer goroutine
	// waits in its transaction and the queue fills.
	blocker := rawDB(t, path)
	conn, err := blocker.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(context.Background(), "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	var accepted, dropped int
	for i := 0; i < sent; i++ {
		switch err := l.Record(context.Background(), Event{Type: Search, Project: "p", Query: "q"}); {
		case err == nil:
			accepted++
		case errors.Is(err, ErrQueueFull) && CodeOf(err) == CodeQueueFull:
			dropped++
		default:
			t.Fatalf("Record: %v", err)
		}
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("Record waited %v with a blocked writer", elapsed)
	}
	// The writer moves what is queued into its batch before it meets the
	// lock, so between one and two queues' worth was accepted.
	if accepted < queue || accepted > 2*queue || accepted+dropped != sent {
		t.Errorf("accepted %d, dropped %d of %d with a queue of %d", accepted, dropped, sent, queue)
	}
	if c := l.Counters(); c.Accepted != int64(accepted) || c.Dropped != int64(dropped) {
		t.Errorf("counters %+v, want accepted %d and dropped %d", c, accepted, dropped)
	}

	if _, err := conn.ExecContext(context.Background(), "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if c := l.Counters(); c.Written != int64(accepted) || c.Failed != 0 {
		t.Errorf("counters after Close %+v, want %d written", c, accepted)
	}
	if n := count(t, blocker, "SELECT COUNT(*) FROM usage_events"); n != int64(accepted) {
		t.Errorf("%d rows, want %d", n, accepted)
	}
}

// A write that cannot get the lock in time is lost, counted, and reported by
// Close; it does not stop the recorder.
func TestWriteFailureIsCountedAndReported(t *testing.T) {
	path := tempPath(t)
	l := openLog(t, Config{Path: path, BusyTimeout: 20 * time.Millisecond})
	blocker := rawDB(t, path)
	conn, err := blocker.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(context.Background(), "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	if err := l.Record(context.Background(), Event{Type: Search, Project: "p", Query: "lost"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return l.Counters().Failed == 1 })
	if _, err := conn.ExecContext(context.Background(), "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	if err := l.Record(context.Background(), Event{Type: Search, Project: "p", Query: "kept"}); err != nil {
		t.Fatal(err)
	}
	err = l.Close()
	if CodeOf(err) != CodeDatabaseUnusable || !strings.Contains(err.Error(), "1 usage events were not written") {
		t.Errorf("Close: %v", err)
	}
	if c := l.Counters(); c != (Counters{Accepted: 2, Written: 1, Failed: 1}) {
		t.Errorf("counters %+v", c)
	}
}

// kcp stats can read while a server writes: every read succeeds and sees
// one consistent state.
func TestReaderDuringWrites(t *testing.T) {
	path := tempPath(t)
	l := openLog(t, Config{Path: path})
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			// One search and one get_unit per step; a full queue only
			// means fewer rows.
			_ = l.Record(context.Background(), Event{Type: Search, Project: "p", Query: "q", ResultCount: Int(1)})
			_ = l.Record(context.Background(), Event{Type: GetUnit, Project: "p", UnitID: "u", TokenEstimate: Int(1), ManifestTokenTotal: Int(5)})
			time.Sleep(200 * time.Microsecond)
		}
	}()

	var last int64
	for i := 0; i < 25; i++ {
		s, err := ReadStats(context.Background(), path, StatsQuery{Since: testTime.Add(-time.Hour)})
		if err != nil {
			t.Fatalf("read %d: %v", i, err)
		}
		if s.TotalEvents != s.TotalSearches+s.TotalGets {
			t.Fatalf("read %d is not one snapshot: %d events, %d searches, %d gets", i, s.TotalEvents, s.TotalSearches, s.TotalGets)
		}
		if s.TokensSaved != 4*s.TotalGets {
			t.Fatalf("read %d: %d tokens saved for %d gets", i, s.TokensSaved, s.TotalGets)
		}
		if s.TotalEvents < last {
			t.Fatalf("read %d went back from %d to %d events", i, last, s.TotalEvents)
		}
		last = s.TotalEvents
	}
	close(stop)
	wg.Wait()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if last == 0 {
		t.Error("no read saw an event")
	}
	c := l.Counters()
	if n := count(t, rawDB(t, path), "SELECT COUNT(*) FROM usage_events"); n != c.Written || c.Failed != 0 {
		t.Errorf("%d rows, counters %+v", n, c)
	}
}

// In hashed mode the query text is not in the database; equal queries have
// equal hashes, and the salt survives a restart.
func TestHashedQueryMode(t *testing.T) {
	const secret = "why is customer 4711 on legal hold"
	path := tempPath(t)
	ctx := context.Background()

	l := openLog(t, Config{Path: path, HashQueries: true})
	for _, q := range []string{secret, secret, "something else"} {
		if err := l.Record(ctx, Event{Type: Search, Project: "p", Query: q}); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	// A second run with the same salt file adds to the same count.
	l = openLog(t, Config{Path: path, HashQueries: true})
	if err := l.Record(ctx, Event{Type: Search, Project: "p", Query: secret}); err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}

	salt, err := readSalt(path + SaltSuffix)
	if err != nil {
		t.Fatal(err)
	}
	if len(salt) != saltBytes {
		t.Errorf("salt of %d bytes, want %d", len(salt), saltBytes)
	}
	s, err := ReadStats(ctx, path, StatsQuery{Since: testTime.Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	want := []QueryCount{{Query: hashQuery(salt, secret), Count: 3}, {Query: hashQuery(salt, "something else"), Count: 1}}
	if len(s.TopQueries) != 2 || s.TopQueries[0] != want[0] || s.TopQueries[1] != want[1] {
		t.Errorf("top queries %+v, want %+v", s.TopQueries, want)
	}
	if q := s.TopQueries[0].Query; !strings.HasPrefix(q, HashPrefix) || len(q) != len(HashPrefix)+64 {
		t.Errorf("stored query %q is not %s and 64 hex digits", q, HashPrefix)
	}
	// The text is in no file of the directory.
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(filepath.Dir(path), e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte("legal hold")) {
			t.Errorf("%s contains the query text", e.Name())
		}
	}

	t.Run("a given salt needs no file", func(t *testing.T) {
		path := tempPath(t)
		key := bytes.Repeat([]byte{7}, 16)
		l := openLog(t, Config{Path: path, HashQueries: true, Salt: key})
		if err := l.Record(ctx, Event{Type: Search, Project: "p", Query: secret}); err != nil {
			t.Fatal(err)
		}
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path + SaltSuffix); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("a salt file exists: %v", err)
		}
		var stored string
		if err := rawDB(t, path).QueryRow("SELECT query FROM usage_events").Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if stored != hashQuery(key, secret) {
			t.Errorf("stored %q", stored)
		}
	})
	t.Run("a short salt is refused", func(t *testing.T) {
		path := tempPath(t)
		_, err := Open(ctx, Config{Path: path, HashQueries: true, Salt: []byte("short")})
		if CodeOf(err) != CodeConfigInvalid {
			t.Errorf("error %v, want code %s", err, CodeConfigInvalid)
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("a refused open left a database behind: %v", err)
		}
	})
	t.Run("a damaged salt file is refused", func(t *testing.T) {
		path := tempPath(t)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path+SaltSuffix, []byte("not hex\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(ctx, Config{Path: path, HashQueries: true}); CodeOf(err) != CodeConfigInvalid {
			t.Errorf("error %v, want code %s", err, CodeConfigInvalid)
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("a refused open left a database behind: %v", err)
		}
	})
}

// In text mode a long query is cut at a character boundary.
func TestLongQueryIsCut(t *testing.T) {
	path := tempPath(t)
	l := openLog(t, Config{Path: path, MaxQueryBytes: 10})
	// Nine bytes of ASCII and a two-byte character: the cut falls inside it.
	if err := l.Record(context.Background(), Event{Type: Search, Project: "p", Query: "123456789ø and more"}); err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := rawDB(t, path).QueryRow("SELECT query FROM usage_events").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != "123456789" {
		t.Errorf("stored %q", stored)
	}
}

// Record refuses after Close, and with a context that has ended; Close can
// be called again.
func TestRecordAfterCloseAndCancelledContext(t *testing.T) {
	l := openLog(t, Config{Path: tempPath(t)})
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := l.Record(cancelled, Event{Type: Search, Project: "p"}); !errors.Is(err, context.Canceled) {
		t.Errorf("Record with a cancelled context: %v", err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Errorf("second Close: %v", err)
	}
	err := l.Record(context.Background(), Event{Type: Search, Project: "p"})
	if !errors.Is(err, ErrClosed) || CodeOf(err) != CodeClosed {
		t.Errorf("Record after Close: %v", err)
	}
	if c := l.Counters(); c != (Counters{}) {
		t.Errorf("counters %+v, want none", c)
	}
}

// Open honours its context.
func TestOpenWithCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	path := tempPath(t)
	if _, err := Open(ctx, Config{Path: path}); !errors.Is(err, context.Canceled) {
		t.Errorf("Open: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(path)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a cancelled Open created the directory: %v", err)
	}
}

// A file that is not a database is refused with a code, and not replaced.
func TestOpenRefusesAFileThatIsNotADatabase(t *testing.T) {
	path := tempPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	content := []byte(strings.Repeat("this is not a database\n", 100))
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(context.Background(), Config{Path: path}); CodeOf(err) != CodeDatabaseUnusable {
		t.Errorf("Open: %v, want code %s", err, CodeDatabaseUnusable)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, content) {
		t.Errorf("the file was changed or removed: %v", err)
	}
}

// Several servers in one process that start at the same moment on a file
// that does not exist yet all open it, and no event is lost.
func TestConcurrentOpenOfANewDatabase(t *testing.T) {
	path := tempPath(t)
	const servers = 6
	logs := make([]*Log, servers)
	errs := make([]error, servers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range logs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			logs[i], errs[i] = Open(context.Background(), Config{Path: path, HashQueries: true, Now: fixedClock})
			if errs[i] == nil {
				errs[i] = logs[i].Record(context.Background(), Event{Type: Search, Project: "p", Query: "same"})
			}
		}()
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("server %d: [%s] %v", i, CodeOf(err), err)
		}
		if logs[i] != nil {
			if err := logs[i].Close(); err != nil {
				t.Errorf("server %d: Close: %v", i, err)
			}
			if c := logs[i].Counters(); c != (Counters{Accepted: 1, Written: 1}) {
				t.Errorf("server %d: counters %+v", i, c)
			}
		}
	}
	db := rawDB(t, path)
	if v := count(t, db, "PRAGMA user_version"); v != SchemaVersion {
		t.Errorf("user_version %d", v)
	}
	// One salt for all: the six equal queries have one stored form.
	if n := count(t, db, "SELECT COUNT(DISTINCT query) FROM usage_events"); n != 1 {
		t.Errorf("%d distinct stored queries, want 1", n)
	}
	if n := count(t, db, "SELECT COUNT(*) FROM usage_events"); n != servers {
		t.Errorf("%d rows, want %d", n, servers)
	}
}

// Server processes that start at the same moment on one file all open it,
// whatever state the file is in, and every event of every process is in the
// file afterwards. File locks between processes are not the locks between
// connections of one process, so this runs real processes: the test binary
// itself, as openerProcess.
func TestSeparateProcessesOpenOneDatabase(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	const processes = 8
	cases := []struct {
		name    string
		prepare func(t *testing.T, path string)
		oldRows int64
		env     string // one more variable for the processes
	}{
		{name: "no file", prepare: func(*testing.T, string) {}},
		// The salt file is then created under its name and written after.
		{name: "no file, no hard links", prepare: func(*testing.T, string) {}, env: noLinkEnv + "=1"},
		{name: "empty file", prepare: func(t *testing.T, path string) {
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		// kcp-dashboard's file: no WAL, no version, a table without id.
		{name: "file of another writer, not in WAL mode", oldRows: 2, prepare: func(t *testing.T, path string) {
			buildLegacyIn(t, path, "kcp-dashboard.sql", "DELETE")
		}},
		{name: "file of the Java bridge", oldRows: 3, prepare: func(t *testing.T, path string) {
			buildLegacy(t, path, "kcp-mcp-java.sql")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := tempPath(t)
			tc.prepare(t, path)

			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			type child struct {
				cmd    *exec.Cmd
				stdin  io.WriteCloser
				stdout *bufio.Reader
				stderr bytes.Buffer
			}
			children := make([]*child, processes)
			for i := range children {
				c := &child{cmd: exec.CommandContext(ctx, exe)}
				c.cmd.Env = append(os.Environ(), openerEnv+"="+path)
				if tc.env != "" {
					c.cmd.Env = append(c.cmd.Env, tc.env)
				}
				c.cmd.Stderr = &c.stderr
				if c.stdin, err = c.cmd.StdinPipe(); err != nil {
					t.Fatal(err)
				}
				out, err := c.cmd.StdoutPipe()
				if err != nil {
					t.Fatal(err)
				}
				c.stdout = bufio.NewReader(out)
				if err := c.cmd.Start(); err != nil {
					t.Fatal(err)
				}
				children[i] = c
			}
			// Wait until every process runs, then let them all go at once.
			for i, c := range children {
				if line, err := c.stdout.ReadString('\n'); err != nil || strings.TrimSpace(line) != "ready" {
					t.Errorf("process %d did not start: %q, %v", i, line, err)
				}
			}
			for _, c := range children {
				c.stdin.Close()
			}
			for i, c := range children {
				if err := c.cmd.Wait(); err != nil {
					t.Errorf("process %d: %v\n%s", i, err, c.stderr.String())
				}
			}

			// No temporary salt file is left. The WAL files may be: the
			// last connection removes them, and two processes that close
			// together can each see the other still there.
			entries, err := os.ReadDir(filepath.Dir(path))
			if err != nil {
				t.Fatal(err)
			}
			allowed := []string{"usage.db", "usage.db-wal", "usage.db-shm", "usage.db" + SaltSuffix}
			for _, e := range entries {
				if !slices.Contains(allowed, e.Name()) {
					t.Errorf("unexpected file %q after every process has closed", e.Name())
				}
			}
			db := rawDB(t, path)
			if v := count(t, db, "PRAGMA user_version"); v != SchemaVersion {
				t.Errorf("user_version %d", v)
			}
			var journal string
			if err := db.QueryRow("PRAGMA journal_mode").Scan(&journal); err != nil || journal != "wal" {
				t.Errorf("journal_mode %q (%v), want wal", journal, err)
			}
			if n := count(t, db, "SELECT COUNT(*) FROM usage_events WHERE project = 'opener'"); n != processes {
				t.Errorf("%d rows of the processes, want %d", n, processes)
			}
			if n := count(t, db, "SELECT COUNT(DISTINCT query) FROM usage_events WHERE project = 'opener'"); n != 1 {
				t.Errorf("%d distinct stored queries, want 1: the processes did not agree on one salt", n)
			}
			if n := count(t, db, "SELECT COUNT(*) FROM usage_events WHERE project <> 'opener'"); n != tc.oldRows {
				t.Errorf("%d rows from before, want %d", n, tc.oldRows)
			}
		})
	}
}

// Open waits for a lock that SQLite itself does not wait for. Changing a
// file to WAL mode reads the file and then writes it, and when another
// connection holds the write lock SQLite answers "busy" at once, whatever
// the busy timeout: two connections that both read and then want to write
// would wait for each other.
func TestOpenWaitsForAWriterOfAFileNotInWALMode(t *testing.T) {
	path := tempPath(t)
	buildLegacyIn(t, path, "kcp-dashboard.sql", "DELETE")
	ctx := context.Background()
	writer, err := rawDB(t, path).Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	// The write lock of a file that is not in WAL mode; readers still read.
	if _, err := writer.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	const held = 300 * time.Millisecond
	released := make(chan error, 1)
	go func() {
		time.Sleep(held)
		_, err := writer.ExecContext(ctx, "ROLLBACK")
		released <- err
	}()

	start := time.Now()
	l, err := Open(ctx, Config{Path: path, BusyTimeout: 30 * time.Second})
	if err != nil {
		t.Fatalf("Open while another connection holds the write lock: [%s] %v", CodeOf(err), err)
	}
	if elapsed := time.Since(start); elapsed < held/2 {
		t.Errorf("Open returned after %v, before the writer let go", elapsed)
	}
	if err := <-released; err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
}

// A file that stays locked is given up after a bounded wait, with a code,
// and is as it was: the next Open finds every row.
func TestOpenGivesUpOnALockedDatabase(t *testing.T) {
	for _, journal := range []string{"DELETE", "WAL"} {
		t.Run(journal, func(t *testing.T) {
			path := tempPath(t)
			buildLegacyIn(t, path, "kcp-dashboard.sql", journal)
			ctx := context.Background()
			blocker, err := rawDB(t, path).Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer blocker.Close()
			// In WAL mode this is the write lock; otherwise it locks the
			// whole file, readers included.
			if _, err := blocker.ExecContext(ctx, "BEGIN EXCLUSIVE"); err != nil {
				t.Fatal(err)
			}

			const timeout = 100 * time.Millisecond
			start := time.Now()
			_, err = Open(ctx, Config{Path: path, BusyTimeout: timeout})
			elapsed := time.Since(start)
			if CodeOf(err) != CodeDatabaseBusy {
				t.Fatalf("Open of a locked database: [%s] %v, want code %s", CodeOf(err), err, CodeDatabaseBusy)
			}
			// Less than twice the timeout by design; the margin is for a
			// slow machine.
			if elapsed < timeout || elapsed > 10*time.Second {
				t.Errorf("Open gave up after %v with a busy timeout of %v", elapsed, timeout)
			}

			if _, err := blocker.ExecContext(ctx, "ROLLBACK"); err != nil {
				t.Fatal(err)
			}
			l, err := Open(ctx, Config{Path: path, BusyTimeout: timeout})
			if err != nil {
				t.Fatalf("Open after the lock was released: %v", err)
			}
			if err := l.Close(); err != nil {
				t.Fatal(err)
			}
			if n := count(t, rawDB(t, path), "SELECT COUNT(*) FROM usage_events"); n != 2 {
				t.Errorf("%d rows, want the 2 from before", n)
			}
		})
	}
}

// A context that ends stops the wait for a locked database: the wait inside
// SQLite (a reader keeps the file from being changed to WAL mode, and an
// exclusive lock keeps it from being read at all) and the wait between two
// tries (a writer does).
func TestOpenOfALockedDatabaseHonoursItsContext(t *testing.T) {
	for _, lock := range []string{"BEGIN", "BEGIN IMMEDIATE", "BEGIN EXCLUSIVE"} {
		t.Run(lock, func(t *testing.T) {
			path := tempPath(t)
			buildLegacyIn(t, path, "kcp-dashboard.sql", "DELETE")
			ctx := context.Background()
			other, err := rawDB(t, path).Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer other.Close()
			if _, err := other.ExecContext(ctx, lock); err != nil {
				t.Fatal(err)
			}
			// A read inside the transaction takes the shared lock.
			var n int
			if err := other.QueryRowContext(ctx, "SELECT COUNT(*) FROM usage_events").Scan(&n); err != nil {
				t.Fatal(err)
			}
			limited, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
			defer cancel()
			start := time.Now()
			_, err = Open(limited, Config{Path: path, BusyTimeout: time.Minute})
			if !errors.Is(err, context.DeadlineExceeded) || CodeOf(err) != CodeCancelled {
				t.Errorf("Open: [%s] %v, want the context's error with code %s", CodeOf(err), err, CodeCancelled)
			}
			if elapsed := time.Since(start); elapsed > 20*time.Second {
				t.Errorf("Open returned after %v", elapsed)
			}
		})
	}
}

// Open never removes the database file, also not one it created a moment
// ago and could not finish: another process may have opened the file since,
// and its events would go to a file without a name. What stays is an empty
// file, which the next Open completes.
func TestFailedOpenLeavesTheFileItCreated(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the test makes SQLite fail with a directory in the journal's place; what SQLite's Windows layer answers to that is not this package's to rely on")
	}
	path := tempPath(t)
	// A directory where SQLite wants its journal file: the file cannot be
	// changed, so the opening fails after the database file exists.
	obstacle := path + "-journal"
	if err := os.MkdirAll(obstacle, 0o700); err != nil {
		t.Fatal(err)
	}
	_, err := Open(context.Background(), Config{Path: path, BusyTimeout: 100 * time.Millisecond})
	if CodeOf(err) != CodeDatabaseUnusable {
		t.Fatalf("Open: [%s] %v, want code %s", CodeOf(err), err, CodeDatabaseUnusable)
	}
	if fi, err := os.Stat(path); err != nil || fi.Size() != 0 {
		t.Fatalf("the database file after a failed open: %v, want an empty file", err)
	}

	if err := os.Remove(obstacle); err != nil {
		t.Fatal(err)
	}
	l, err := Open(context.Background(), Config{Path: path})
	if err != nil {
		t.Fatalf("Open of the file the failed open left: %v", err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if v := count(t, rawDB(t, path), "PRAGMA user_version"); v != SchemaVersion {
		t.Errorf("user_version %d", v)
	}
}

// The writer's connection runs with synchronous = NORMAL and waits for a
// lock, for a new file and for one that exists. The setting is made by the
// opening and not by the data source name, so a test holds it in place.
func TestWriterConnectionSettings(t *testing.T) {
	path := tempPath(t)
	for _, name := range []string{"new file", "existing file"} {
		t.Run(name, func(t *testing.T) {
			l, err := Open(context.Background(), Config{Path: path, Now: fixedClock, BusyTimeout: 1500 * time.Millisecond})
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			for pragma, want := range map[string]string{
				"synchronous":  "1", // NORMAL
				"busy_timeout": "1500",
				"journal_mode": "wal",
			} {
				var got string
				if err := l.db.QueryRow("PRAGMA " + pragma).Scan(&got); err != nil {
					t.Fatal(err)
				}
				if got != want {
					t.Errorf("PRAGMA %s is %s, want %s", pragma, got, want)
				}
			}
		})
	}
}
