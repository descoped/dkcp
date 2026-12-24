package truststate

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/descoped/dkcp/cmd/dkcp/internal/composed"
	"github.com/descoped/dkcp/cmd/dkcp/internal/sqlitefile"
	"github.com/descoped/dkcp/trust"
)

// EnvPath is the environment variable that names the state file. Setting it turns the rollback check on.
const EnvPath = "DKCP_TRUST_STATE"

// FileName is the name of the state file in the directory .kcp of the home directory. It starts with the name of the
// program: the directory is shared with other programs of the protocol, and the specification defines no such file.
const FileName = "dkcp-trust-state.db"

// Limits. The file is the user's own, and still nothing read from it is unbounded.
const (
	// MaxHistories is the most histories a state holds. A key without standing gets a new one only while the state is
	// less than half full: anyone can make such keys, and they must not stop the manifests of the keys that the user
	// trusts.
	MaxHistories = 10_000
	// MaxFileSize is the largest state file that is opened. A state with MaxHistories histories whose versions all
	// have the largest length is below it.
	MaxFileSize = 16 << 20
	// DefaultBusyTimeout is how long a decision waits for another process.
	DefaultBusyTimeout = 5 * time.Second
)

// applicationID marks the file as a state of this package, in SQLite's header field for it: "dkTS" as a number.
const applicationID = 0x646b5453

// SchemaVersion is the user_version of the file.
const SchemaVersion = 1

// tableSQL is the schema. The file must hold this text and nothing else, so a view or a trigger is never run.
const tableSQL = `CREATE TABLE histories (history TEXT NOT NULL PRIMARY KEY, version TEXT NOT NULL, updated TEXT NOT NULL) STRICT, WITHOUT ROWID`

// Store is a state file. The zero value has no path and refuses every decision.
type Store struct {
	// Path is the file. It is created when it does not exist, with its directory.
	Path string
	// Named says that the user named the file. A named file must not lie in the directory of the manifest. The
	// default place is the user's own, also when a manifest is in the home directory.
	Named bool
	// BusyTimeout is how long to wait for another process; zero means DefaultBusyTimeout.
	BusyTimeout time.Duration

	// maxHistories replaces MaxHistories in a test.
	maxHistories int
}

// Enabled reports whether the environment asks for the rollback check.
func Enabled() bool { return os.Getenv(EnvPath) != "" }

// Default returns the state file to use: the one $DKCP_TRUST_STATE names, or [FileName] in the directory .kcp of the
// home directory.
func Default() (Store, error) {
	if path := os.Getenv(EnvPath); path != "" {
		// A relative path would be another file in every directory, and each new one an empty state.
		if !filepath.IsAbs(path) {
			return Store{}, &Error{Code: CodeUnusable, Msg: "$" + EnvPath + " is not an absolute path: " + path}
		}
		return Store{Path: path, Named: true}, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Store{}, &Error{Code: CodeUnusable, Msg: "no home directory for the rollback protection state; set a file with $" + EnvPath, Err: err}
	}
	return Store{Path: filepath.Join(home, ".kcp", FileName)}, nil
}

// Outcome is a decision made with the state.
type Outcome struct {
	// Decision is the decision of trust.Decide with the rollback check on.
	Decision trust.Decision
	// Created says that there was no state and an empty one was created.
	Created bool
}

// CreatedText says to a person what CodeCreated means.
func (o Outcome) CreatedText(s Store) string {
	return "no rollback protection state existed; created " + s.Path + ". This manifest was not compared with an earlier version"
}

// Decide is trust.Decide with the rollback check, against this state. root is the directory that holds the manifest.
//
// The state is not opened for a manifest that fails without the check, nor for one that has no history, such as an
// unsigned one. Otherwise the decision is made and stored in one transaction, which no other process can come
// between. A manifest that the check refuses changes nothing.
//
// With accept, a history that this manifest is older than is set back to this manifest first: the user has decided
// that the older manifest is the right one. The other rules stay as they are.
//
// An error means that no decision was made. It has a code of this package, and the caller must not go on without the
// check.
func (s Store) Decide(ctx context.Context, root string, in trust.Input, accept bool) (Outcome, error) {
	in.Options.CheckRollback, in.Seen = false, nil
	first := trust.Decide(in)
	in.Options.CheckRollback = true
	if first.Tier == trust.TierFailed {
		first.Rollback = trust.RecencyNotChecked // The check was asked for, and there was nothing left to check.
		return Outcome{Decision: first}, nil
	}
	histories := first.Histories()
	if len(histories) == 0 {
		return Outcome{Decision: trust.Decide(in)}, nil
	}
	if err := s.checkPlace(root); err != nil {
		return Outcome{}, err
	}
	var out Outcome
	err := s.update(ctx, func(t *table) error {
		out.Created = t.created
		in.Seen = make(map[string]trust.Seen, len(histories))
		stored := make(map[string]trust.Seen, len(histories))
		for _, h := range histories {
			last, err := t.get(h.ID)
			if err != nil {
				return err
			}
			stored[h.ID] = last
			if accept && last.Compare(h.Presented) == trust.RecencyOlder {
				last = h.Presented
			}
			in.Seen[h.ID] = last
		}
		out.Decision = trust.Decide(in)
		if out.Decision.Tier == trust.TierFailed {
			return nil
		}
		for _, h := range histories {
			next := in.Seen[h.ID].Next(h.Presented)
			if next == stored[h.ID] {
				continue
			}
			if err := t.set(h, next); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return Outcome{}, err
	}
	return out, nil
}

// checkPlace refuses a named file inside root.
func (s Store) checkPlace(root string) error {
	if !s.Named {
		return nil
	}
	places := []string{s.Path}
	if real, err := filepath.EvalSymlinks(s.Path); err == nil {
		places = append(places, real)
	}
	for _, place := range places {
		// The directory may not exist yet. Then the nearest one that does says where it will be.
		dir := filepath.Dir(place)
		for {
			if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) || filepath.Dir(dir) == dir {
				break
			}
			dir = filepath.Dir(dir)
		}
		_, err := composed.Below(root, dir)
		if err == nil {
			return &Error{Code: CodeInManifestTree, Msg: "the rollback protection state " + s.Path + " is inside the directory of the manifest; " +
				"store it outside the repository"}
		}
		if !errors.Is(err, composed.ErrOutsideRoot) {
			return failure(s.Path, "resolve the path of", err)
		}
	}
	return nil
}

// table is the state inside one transaction.
type table struct {
	ctx     context.Context
	path    string
	tx      *sql.Tx
	limit   int
	created bool
}

// update runs change in one transaction that holds the write lock from its start, and commits when change returns
// nil. A process that ends halfway leaves the state as it was: SQLite rolls its journal back.
func (s Store) update(ctx context.Context, change func(*table) error) error {
	if s.Path == "" {
		return &Error{Code: CodeUnusable, Msg: "the rollback protection state has no path"}
	}
	if err := ctx.Err(); err != nil {
		return failure(s.Path, "open", err)
	}
	wait := s.BusyTimeout
	if wait == 0 {
		wait = DefaultBusyTimeout
	}
	if err := os.MkdirAll(filepath.Dir(s.Path), sqlitefile.DirMode); err != nil {
		return failure(s.Path, "create the directory of", err)
	}
	if err := sqlitefile.Create(s.Path); err != nil {
		return failure(s.Path, "create", err)
	}
	info, err := os.Stat(s.Path)
	switch {
	case err != nil:
		return failure(s.Path, "read", err)
	case !info.Mode().IsRegular():
		return damaged(s.Path, "is not a regular file")
	case info.Size() > MaxFileSize:
		return damaged(s.Path, fmt.Sprintf("is larger than %d bytes", int64(MaxFileSize)))
	}
	// mode=rw: a file that is gone by now is an error, not a new state. EXTRA also syncs the directory of the
	// journal, so that a power failure does not undo a commit.
	name, err := sqlitefile.DSN(s.Path, "mode=rw", sqlitefile.BusyTimeout(wait), "_pragma=synchronous(EXTRA)",
		"_pragma=trusted_schema(0)", "_pragma=cell_size_check(1)", "_txlock=immediate")
	if err != nil {
		return failure(s.Path, "resolve the path of", err)
	}
	db, err := sql.Open(sqlitefile.Driver, name)
	if err != nil {
		return failure(s.Path, "open", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	// A try that SQLite refused as busy has changed nothing, so it is safe to repeat.
	err = sqlitefile.Retry(ctx, wait, func() error {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback() // no effect after Commit
		t := &table{ctx: ctx, path: s.Path, tx: tx, limit: s.maxHistories}
		if t.limit == 0 {
			t.limit = MaxHistories
		}
		if err := t.prepare(); err != nil {
			return err
		}
		if err := change(t); err != nil {
			return err
		}
		return tx.Commit()
	})
	if err != nil {
		return failure(s.Path, "update", err)
	}
	return nil
}

// prepare checks that the file is a state of this version and that it is whole, and writes the schema into an empty
// one.
func (t *table) prepare() error {
	var app, version, objects int
	err := t.tx.QueryRowContext(t.ctx, `SELECT (SELECT application_id FROM pragma_application_id),
		(SELECT user_version FROM pragma_user_version), (SELECT count(*) FROM sqlite_schema)`).Scan(&app, &version, &objects)
	if err != nil {
		return err
	}
	if app == 0 && version == 0 && objects == 0 {
		t.created = true
		_, err := t.tx.ExecContext(t.ctx, fmt.Sprintf("%s; PRAGMA application_id = %d; PRAGMA user_version = %d",
			tableSQL, applicationID, SchemaVersion))
		return err
	}
	switch {
	case app != applicationID:
		return damaged(t.path, "is the database of another program")
	case version > SchemaVersion:
		return &Error{Code: CodeNewer, Msg: fmt.Sprintf("the rollback protection state %s has schema version %d, but this version of dkcp supports only version %d; update dkcp",
			t.path, version, SchemaVersion)}
	}
	var expected int
	if err := t.tx.QueryRowContext(t.ctx, `SELECT count(*) FROM sqlite_schema WHERE sql = ?`, tableSQL).Scan(&expected); err != nil {
		return err
	}
	if version != SchemaVersion || objects != 1 || expected != 1 {
		return damaged(t.path, "has an unexpected schema")
	}
	var check string
	if err := t.tx.QueryRowContext(t.ctx, "PRAGMA quick_check(1)").Scan(&check); err != nil {
		return err
	}
	if check != "ok" {
		return damaged(t.path, "is corrupt: "+check)
	}
	return nil
}

// get returns what is stored for a history, and the zero value for one that is not there.
func (t *table) get(history string) (trust.Seen, error) {
	var s trust.Seen
	err := t.tx.QueryRowContext(t.ctx, "SELECT version, updated FROM histories WHERE history = ?", history).Scan(&s.Version, &s.Updated)
	if errors.Is(err, sql.ErrNoRows) {
		return trust.Seen{}, nil
	}
	if err != nil {
		return trust.Seen{}, err
	}
	// A row with nothing in it is never written, and would be read as "not seen before".
	if !s.Valid() || s == (trust.Seen{}) {
		return trust.Seen{}, damaged(t.path, "contains an invalid version or date")
	}
	return s, nil
}

// set stores s for a history. The zero value takes the history away.
func (t *table) set(h trust.History, s trust.Seen) error {
	if s == (trust.Seen{}) {
		_, err := t.tx.ExecContext(t.ctx, "DELETE FROM histories WHERE history = ?", h.ID)
		return err
	}
	changed, err := t.tx.ExecContext(t.ctx, "UPDATE histories SET version = ?, updated = ? WHERE history = ?", s.Version, s.Updated, h.ID)
	if err != nil {
		return err
	}
	if n, err := changed.RowsAffected(); err != nil || n > 0 {
		return err
	}
	if _, err := t.tx.ExecContext(t.ctx, `INSERT INTO histories (history, version, updated) VALUES (?, ?, ?)`,
		h.ID, s.Version, s.Updated); err != nil {
		return err
	}
	var n int
	if err := t.tx.QueryRowContext(t.ctx, "SELECT count(*) FROM histories").Scan(&n); err != nil {
		return err
	}
	limit, whose := t.limit, "a manifest"
	if !h.Standing {
		limit, whose = t.limit/2, "a key that the allowlist does not trust"
	}
	if n > limit {
		return &Error{Code: CodeFull, Msg: fmt.Sprintf("the rollback protection state %s contains %d histories, the maximum for a new one of %s; "+
			"add the key to the allowlist, or move the file to start with an empty state", t.path, n-1, whose)}
	}
	return nil
}

// Digest is the digest of a manifest as --accept-rollback takes it: "sha256:" and 64 hex digits.
func Digest(manifest []byte) string {
	sum := sha256.Sum256(manifest)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Advice says how a person accepts a manifest that the check refused, and is empty for any other decision.
func Advice(d trust.Decision, manifest []byte) string {
	if !d.HasReason(trust.ReasonRollbackSuspected) {
		return ""
	}
	origin := d.Origin.Value
	if !plainOrigin.MatchString(origin) {
		origin = "<origin>"
	}
	return fmt.Sprintf("If the publisher intentionally reverted to this version, accept it with the same manifest file and allowlist: "+
		"dkcp render --rollback-check --origin %s --accept-rollback %s", origin, Digest(manifest))
}

// plainOrigin is an origin that a shell reads as one word and nothing else. The advice is a command to paste, and an
// origin can come from the .git/config of a checkout, whose author is the party that is judged.
var plainOrigin = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/:@%+-]*$`)
