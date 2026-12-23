package usage

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"modernc.org/sqlite" // registers the "sqlite" database/sql driver, pure Go
)

// SchemaVersion is the user_version this package writes, and the newest it
// writes to. It equals the version in the proposal file.
const SchemaVersion = 2

// schemaSQL is a copy of docs/proposals/usage-schema/usage-schema.sql. A
// test keeps the two files equal. Every statement is safe to repeat, and the
// last one sets user_version.
//
//go:embed schema.sql
var schemaSQL string

// SchemaSQL returns the DDL of the usage database, the text of the proposal
// file.
func SchemaSQL() string { return schemaSQL }

const driverName = "sqlite"

// dsn returns the database/sql data source name for the file at path. The
// path is made absolute and percent-encoded, because in a "file:" name SQLite
// reads "?" and "#" as the end of the path.
func dsn(path string, params ...string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", errorf(CodeConfigInvalid, err, "cannot resolve the path "+path)
	}
	return "file:" + uriPath(filepath.ToSlash(abs)) + "?" + strings.Join(params, "&"), nil
}

// uriPath returns the path part of a SQLite "file:" URI for an absolute path
// with forward slashes. SQLite reads "/C:/dir" as drive C, and reads what
// follows "file://" as a host name, so a Windows drive path gets a leading
// slash and a network path ("//server/share") two more.
func uriPath(slashed string) string {
	switch {
	case strings.HasPrefix(slashed, "//"):
		slashed = "//" + slashed
	case !strings.HasPrefix(slashed, "/"):
		slashed = "/" + slashed
	}
	u := url.URL{Path: slashed}
	return u.EscapedPath()
}

// sqliteBusy is SQLITE_BUSY, the primary result code for "another connection
// holds a lock". The extended codes (SQLITE_BUSY_RECOVERY, _SNAPSHOT,
// _TIMEOUT) carry it in their low byte.
const sqliteBusy = 5

// isBusy reports whether err is, or wraps, SQLite's answer that another
// connection holds a lock.
func isBusy(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code()&0xff == sqliteBusy
}

func busyParam(d time.Duration) string {
	return "_pragma=busy_timeout(" + strconv.FormatInt(d.Milliseconds(), 10) + ")"
}

// queryer is the read side of *sql.DB and *sql.Tx.
type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func userVersion(ctx context.Context, q queryer) (int, error) {
	var v int
	if err := q.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return 0, err
	}
	return v, nil
}

// column is one column of a table, as PRAGMA table_info reports it.
type column struct {
	table, name, typ string
	notNull          bool
	hasDefault       bool
	defaultSQL       string
	primaryKey       bool
}

// columns returns the columns of every table of the database, in table and
// column order.
func columns(ctx context.Context, q queryer) ([]column, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT m.name, p.name, p.type, p."notnull", p.dflt_value, p.pk
		  FROM sqlite_master AS m, pragma_table_info(m.name) AS p
		 WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%'
		 ORDER BY m.name, p.cid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []column
	for rows.Next() {
		var c column
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&c.table, &c.name, &c.typ, &c.notNull, &dflt, &pk); err != nil {
			return nil, err
		}
		c.hasDefault, c.defaultSQL, c.primaryKey = dflt.Valid, dflt.String, pk > 0
		out = append(out, c)
	}
	return out, rows.Err()
}

// schemaColumns returns the columns the schema file defines, by building the
// schema in a private in-memory database. The file stays the one definition:
// no column list is repeated in Go.
func schemaColumns(ctx context.Context) ([]column, error) {
	mem, err := sql.Open(driverName, ":memory:")
	if err != nil {
		return nil, err
	}
	defer mem.Close()
	// One connection, or a second one would see a different empty database.
	mem.SetMaxOpenConns(1)
	if _, err := mem.ExecContext(ctx, schemaSQL); err != nil {
		return nil, err
	}
	return columns(ctx, mem)
}

// migrate brings a database of an older version to [SchemaVersion] inside
// tx. It only adds: missing tables, missing columns, missing indexes. Rows
// are never rewritten, so a table that an upstream writer created keeps its
// looser form (kcp-dashboard's usage_events has no id column and no NOT NULL;
// SQLite's rowid stands in for the id).
func migrate(ctx context.Context, tx *sql.Tx) error {
	want, err := schemaColumns(ctx)
	if err != nil {
		return errorf(CodeDatabaseUnusable, err, "cannot build the schema")
	}
	have, err := columns(ctx, tx)
	if err != nil {
		return errorf(CodeDatabaseUnusable, err, "cannot read the tables")
	}
	present := map[string]bool{} // "table" and "table.column"
	for _, c := range have {
		present[c.table] = true
		present[c.table+"."+c.name] = true
	}
	for _, c := range want {
		// A missing table is created whole by the schema file below.
		if !present[c.table] || present[c.table+"."+c.name] || c.primaryKey {
			continue
		}
		if c.notNull && !c.hasDefault {
			return errorf(CodeSchemaMismatch, nil, fmt.Sprintf(
				"table %s has no column %s, and a required column cannot be added to a table with rows", c.table, c.name))
		}
		add := fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", quoteIdent(c.table), quoteIdent(c.name), c.typ)
		if c.notNull {
			add += " NOT NULL"
		}
		if c.hasDefault {
			add += " DEFAULT " + c.defaultSQL
		}
		if _, err := tx.ExecContext(ctx, add); err != nil {
			return errorf(CodeSchemaMismatch, err, "cannot add column "+c.table+"."+c.name)
		}
	}
	if _, err := tx.ExecContext(ctx, schemaSQL); err != nil {
		return errorf(CodeSchemaMismatch, err, "cannot apply the schema")
	}
	return nil
}

func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
