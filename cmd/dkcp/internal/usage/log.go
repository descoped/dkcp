package usage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// Modes of what the recorder creates. An existing file or directory keeps
// the mode it has: it may belong to another program's installation.
const (
	dirMode  fs.FileMode = 0o700
	fileMode fs.FileMode = 0o600
)

const insertSQL = `INSERT INTO usage_events
	(timestamp, event_type, project, query, unit_id,
	 result_count, token_estimate, manifest_token_total, correlation_id, session_id)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

// Log is the [Recorder] that writes the SQLite usage database.
//
// It owns one goroutine, started by [Open] and stopped by Close. That
// goroutine is the only writer of the database in this process: it takes
// everything that is queued, writes it in one transaction, and repeats.
type Log struct {
	db     *sql.DB
	insert *sql.Stmt
	now    func() time.Time
	query  func(string) string

	// mu guards closed and the closing of queue against Record.
	mu     sync.RWMutex
	closed bool
	queue  chan row
	done   chan struct{} // closed when the writer goroutine has returned

	accepted, written, dropped, failed atomic.Int64

	errMu    sync.Mutex
	writeErr error // the latest write failure

	closeOnce sync.Once
	closeErr  error
}

// Counters are the totals of a [Log] since it was opened.
type Counters struct {
	// Accepted is the number of events put in the queue.
	Accepted int64
	// Written is the number of events committed to the database.
	Written int64
	// Dropped is the number of events refused because the queue was full.
	Dropped int64
	// Failed is the number of accepted events lost to a write error.
	Failed int64
}

// Open opens the usage database at cfg.Path for writing, creating it when it
// does not exist, and starts the writer. cfg.Enabled is not consulted; use
// [New] to honour it.
//
// A new database file gets mode 0600 and a new directory 0700. An existing
// database is brought to [SchemaVersion] in one transaction. A database with
// a newer version is refused with [ErrSchemaNewer] and left unchanged.
//
// Several programs may open the same file at the same moment, also one that
// does not exist yet: one of them creates the schema and the others find it.
// While another program holds the file locked, Open waits, for less than
// twice cfg.BusyTimeout, and then fails with [CodeDatabaseBusy]. Open never
// removes the database file, also not one it created and could not finish.
//
// ctx bounds the opening. The writer started here runs until Close.
func Open(ctx context.Context, cfg Config) (*Log, error) {
	if cfg.Path == "" {
		return nil, errorf(CodeConfigInvalid, nil, "the usage log is enabled without a database path")
	}
	if cfg.QueueSize < 0 || cfg.MaxQueryBytes < 0 || cfg.BusyTimeout < 0 {
		return nil, errorf(CodeConfigInvalid, nil, "a size or timeout in the usage log configuration is negative")
	}
	if cfg.QueueSize == 0 {
		cfg.QueueSize = DefaultQueueSize
	}
	if cfg.MaxQueryBytes == 0 {
		cfg.MaxQueryBytes = DefaultMaxQueryBytes
	}
	if cfg.BusyTimeout == 0 {
		cfg.BusyTimeout = DefaultBusyTimeout
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if err := os.MkdirAll(filepath.Dir(cfg.Path), dirMode); err != nil {
		return nil, errorf(CodeDatabaseUnusable, err, "cannot create the directory of the usage database")
	}
	// The salt comes before the database file, so that a configuration that
	// is refused leaves no database behind.
	query, err := queryStore(cfg)
	if err != nil {
		return nil, err
	}
	if err := createFile(cfg.Path); err != nil {
		return nil, err
	}
	// From here on a failure leaves the file where it is, even when this
	// call created it: another process may have opened it since, and its
	// events would go to a file without a name. An empty file is a valid
	// empty database, and the next Open completes it.
	return open(ctx, cfg, query)
}

// createFile creates an empty file with mode 0600 at path, unless a file is
// there. SQLite would create the file itself, but with the mode the
// process's umask gives, usually world-readable; an empty file is a valid
// empty database, and SQLite gives the -wal and -shm files the mode of the
// database file.
func createFile(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, fileMode)
	switch {
	case err == nil:
		return f.Close()
	case errors.Is(err, fs.ErrExist):
		return nil
	default:
		return errorf(CodeDatabaseUnusable, err, "cannot create the usage database")
	}
}

func open(ctx context.Context, cfg Config, query func(string) string) (_ *Log, err error) {
	// BEGIN IMMEDIATE takes the write lock at the start of a transaction, so
	// a second writer waits for busy_timeout instead of failing halfway.
	name, err := dsn(cfg.Path, busyParam(cfg.BusyTimeout), "_pragma=synchronous(NORMAL)", "_txlock=immediate")
	if err != nil {
		return nil, err
	}
	db, err := sql.Open(driverName, name)
	if err != nil {
		return nil, errorf(CodeDatabaseUnusable, err, "cannot open the usage database")
	}
	defer func() {
		if err != nil {
			db.Close()
		}
	}()
	// One connection: this process has one writer, and it needs no pool.
	db.SetMaxOpenConns(1)

	insert, err := prepare(ctx, db, cfg.BusyTimeout)
	if err != nil {
		return nil, err
	}
	l := &Log{
		db:     db,
		insert: insert,
		now:    cfg.Now,
		query:  query,
		queue:  make(chan row, cfg.QueueSize),
		done:   make(chan struct{}),
	}
	go l.run()
	return l, nil
}

// queryStore returns the function that maps a query to its stored form.
func queryStore(cfg Config) (func(string) string, error) {
	if !cfg.HashQueries {
		limit := cfg.MaxQueryBytes
		return func(q string) string { return truncateQuery(q, limit) }, nil
	}
	salt := cfg.Salt
	if len(salt) == 0 {
		var err error
		if salt, err = loadOrCreateSalt(cfg.Path + SaltSuffix); err != nil {
			return nil, err
		}
	} else if len(salt) < minSaltBytes {
		return nil, errorf(CodeConfigInvalid, nil, fmt.Sprintf("the salt is shorter than %d bytes", minSaltBytes))
	}
	salt = append([]byte(nil), salt...)
	return func(q string) string { return hashQuery(salt, q) }, nil
}

// Pauses between two tries of [prepare] while another program holds a lock.
const (
	firstPause = time.Millisecond
	maxPause   = 50 * time.Millisecond
)

// prepare brings the database to [SchemaVersion] and returns the insert
// statement. It tries again while another program holds a lock that SQLite
// does not wait for, until wait has passed; then it fails with
// [CodeDatabaseBusy].
//
// The busy timeout of the connection makes a statement wait for a lock,
// with one exception. A statement that has read the file and then needs to
// write it does not wait when another connection holds the write lock: two
// connections in that position would wait for each other, so SQLite answers
// SQLITE_BUSY to the second at once. "PRAGMA journal_mode = WAL" on a file
// that is not yet in WAL mode is such a statement: it reads the file header
// and then changes it. Programs that open a new file at the same moment all
// read "not WAL"; one changes the mode, and the others get SQLITE_BUSY
// without any wait. The first read after another program's crash, which
// must roll that program's journal back, is refused the same way.
//
// Every step of [tryPrepare] is safe to repeat and the schema is created in
// one transaction, so a try that lost leaves nothing half done. A statement
// that does wait is bounded by the busy timeout, which makes the whole
// opening wait less than twice BusyTimeout for the locks of others.
func prepare(ctx context.Context, db *sql.DB, wait time.Duration) (*sql.Stmt, error) {
	deadline, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	pause := firstPause
	for {
		insert, err := tryPrepare(ctx, db)
		if !isBusy(err) {
			return insert, err
		}
		// Half the pause is random, so that programs that started together
		// do not try again together.
		timer := time.NewTimer(pause/2 + rand.N(pause/2+1))
		select {
		case <-timer.C:
		case <-deadline.Done():
			timer.Stop()
			if cerr := ctx.Err(); cerr != nil {
				return nil, cerr
			}
			return nil, errorf(CodeDatabaseBusy, err, "another program holds the usage database locked")
		}
		if pause < maxPause {
			pause *= 2
		}
	}
}

// tryPrepare is one try of [prepare].
func tryPrepare(ctx context.Context, db *sql.DB) (*sql.Stmt, error) {
	if err := prepareSchema(ctx, db); err != nil {
		return nil, err
	}
	insert, err := db.PrepareContext(ctx, insertSQL)
	switch {
	case err == nil:
		return insert, nil
	case isBusy(err):
		return nil, errorf(CodeDatabaseBusy, err, "cannot read the tables of the usage database")
	default:
		return nil, errorf(CodeSchemaMismatch, err, "the usage_events table does not accept the event's columns")
	}
}

// prepareSchema checks the version of the database and brings an older one
// to [SchemaVersion]. Nothing is written to a database with a newer version:
// the check comes before the journal mode is set, which is itself a write.
func prepareSchema(ctx context.Context, db *sql.DB) error {
	v, err := userVersion(ctx, db)
	if err != nil {
		return errorf(CodeDatabaseUnusable, err, "cannot read the usage database")
	}
	if v > SchemaVersion {
		return newer(v)
	}
	var mode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode = WAL").Scan(&mode); err != nil {
		return errorf(CodeDatabaseUnusable, err, "cannot set WAL mode")
	}
	if mode != "wal" {
		return errorf(CodeDatabaseUnusable, nil, "the usage database is in journal mode "+mode+", not WAL")
	}
	if v == SchemaVersion {
		return nil
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return errorf(CodeDatabaseUnusable, err, "cannot lock the usage database")
	}
	defer tx.Rollback() // no effect after Commit
	// Read the version again under the write lock: another process may have
	// migrated the database, or replaced it, since the first read.
	if v, err = userVersion(ctx, tx); err != nil {
		return errorf(CodeDatabaseUnusable, err, "cannot read the usage database")
	}
	if v > SchemaVersion {
		return newer(v)
	}
	if v < SchemaVersion {
		if err := migrate(ctx, tx); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return errorf(CodeDatabaseUnusable, err, "cannot commit the schema")
	}
	return nil
}

func newer(found int) *Error {
	return &Error{Code: CodeSchemaNewer, Msg: fmt.Sprintf(
		"the usage database has schema version %d; this program writes version %d and will not write to a newer one",
		found, SchemaVersion)}
}

// Record validates e, gives it its stored form and puts it in the queue. It
// does not wait: with a full queue the event is dropped, counted, and
// [ErrQueueFull] is returned.
func (l *Log) Record(ctx context.Context, e Event) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r, err := e.toRow(l.now, l.query)
	if err != nil {
		return err
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	if l.closed {
		return ErrClosed
	}
	select {
	case l.queue <- r:
		l.accepted.Add(1)
		return nil
	default:
		l.dropped.Add(1)
		return ErrQueueFull
	}
}

// run is the writer goroutine. It ends when the queue is closed and empty.
func (l *Log) run() {
	defer close(l.done)
	batch := make([]row, 0, cap(l.queue))
	for r := range l.queue {
		batch = append(batch[:0], r)
	fill:
		for len(batch) < cap(batch) {
			select {
			case r, ok := <-l.queue:
				if !ok {
					break fill
				}
				batch = append(batch, r)
			default:
				break fill
			}
		}
		l.write(batch)
	}
}

// write stores batch in one transaction. A failure loses the batch: the log
// is a record of use, not a queue of work, and retrying would hold events
// in memory without bound. The wait for another writer's lock is bounded by
// the busy timeout, which is why no context is needed here; Close must be
// able to drain after the server's own context has ended.
func (l *Log) write(batch []row) {
	err := l.writeTx(context.Background(), batch)
	if err != nil {
		l.failed.Add(int64(len(batch)))
		l.errMu.Lock()
		l.writeErr = err
		l.errMu.Unlock()
		return
	}
	l.written.Add(int64(len(batch)))
}

func (l *Log) writeTx(ctx context.Context, batch []row) error {
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // no effect after Commit
	stmt := tx.StmtContext(ctx, l.insert)
	for _, r := range batch {
		if _, err := stmt.ExecContext(ctx, r.Timestamp, r.EventType, r.Project, r.Query, r.UnitID,
			r.ResultCount, r.TokenEstimate, r.ManifestTokenTotal, r.CorrelationID, r.SessionID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Counters returns the totals so far.
func (l *Log) Counters() Counters {
	return Counters{
		Accepted: l.accepted.Load(),
		Written:  l.written.Load(),
		Dropped:  l.dropped.Load(),
		Failed:   l.failed.Load(),
	}
}

// Close stops accepting events, writes what is queued, and closes the
// database. It waits for the writer, at most two transactions of at most
// the busy timeout each. The error names events that could not be written.
// A second call returns the first call's result.
func (l *Log) Close() error {
	l.closeOnce.Do(func() {
		l.mu.Lock()
		l.closed = true
		close(l.queue)
		l.mu.Unlock()
		<-l.done

		var errs []error
		if n := l.failed.Load(); n > 0 {
			l.errMu.Lock()
			errs = append(errs, errorf(CodeDatabaseUnusable, l.writeErr, fmt.Sprintf("%d usage events were not written", n)))
			l.errMu.Unlock()
		}
		if err := l.insert.Close(); err != nil {
			errs = append(errs, err)
		}
		if err := l.db.Close(); err != nil {
			errs = append(errs, errorf(CodeDatabaseUnusable, err, "cannot close the usage database"))
		}
		l.closeErr = errors.Join(errs...)
	})
	return l.closeErr
}
