// Package sqlitefile holds what the two SQLite files of dkcp share, the usage log and the state of the rollback
// check: how a path becomes a data source name, how a new file gets its mode, and how to wait for another program's
// lock.
package sqlitefile

import (
	"context"
	"errors"
	"io/fs"
	"math/rand/v2"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"modernc.org/sqlite"
)

// Driver is the name of the database/sql driver, which is pure Go.
const Driver = "sqlite"

// Modes of what [Create] makes. An existing file or directory keeps the mode it has: it may belong to another
// program's installation.
const (
	DirMode  fs.FileMode = 0o700
	FileMode fs.FileMode = 0o600
)

// Create creates an empty file with mode [FileMode] at path, unless something is there. SQLite would create the file
// itself, but with the mode the process's umask gives, usually world-readable; an empty file is a valid empty
// database, and SQLite gives the files beside it the mode of the database file.
func Create(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, FileMode)
	switch {
	case err == nil:
		return f.Close()
	case errors.Is(err, fs.ErrExist):
		return nil
	}
	// Windows says of a directory that it is one, and not that something exists.
	if _, there := os.Stat(path); there == nil {
		return nil
	}
	return err
}

// DSN returns the database/sql data source name for the file at path. The path is made absolute and
// percent-encoded, because in a "file:" name SQLite reads "?" and "#" as the end of the path.
func DSN(path string, params ...string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return "file:" + uriPath(filepath.ToSlash(abs)) + "?" + strings.Join(params, "&"), nil
}

// uriPath returns the path part of a SQLite "file:" URI for an absolute path with forward slashes. SQLite reads
// "/C:/dir" as drive C, and reads what follows "file://" as a host name, so a Windows drive path gets a leading slash
// and a network path ("//server/share") two more.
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

// BusyTimeout is the parameter of [DSN] that makes a statement wait for another connection's lock.
func BusyTimeout(d time.Duration) string {
	return "_pragma=busy_timeout(" + strconv.FormatInt(d.Milliseconds(), 10) + ")"
}

// PrimaryCode returns SQLite's primary result code in err, or 0 when err is not an error of SQLite. The extended
// codes, such as SQLITE_BUSY_RECOVERY, carry the primary one in their low byte.
func PrimaryCode(err error) int {
	var se *sqlite.Error
	if errors.As(err, &se) && se != nil {
		return se.Code() & 0xff
	}
	return 0
}

// busy is SQLITE_BUSY, the primary result code for "another connection holds a lock".
const busy = 5

// IsBusy reports whether err is, or wraps, SQLite's answer that another connection holds a lock.
func IsBusy(err error) bool { return PrimaryCode(err) == busy }

// Pauses between two tries of [Retry] while another program holds a lock.
const (
	firstPause = time.Millisecond
	maxPause   = 50 * time.Millisecond
)

// Retry calls try until it succeeds, fails with something other than SQLite's "busy", or wait has passed. It returns
// the error of the last try, so [IsBusy] of the result says that the lock was never free; when ctx ended during a
// pause it returns the error of ctx. try must be safe to repeat.
//
// The busy timeout of a connection makes a statement wait for a lock, with exceptions where SQLite answers SQLITE_BUSY
// at once, because waiting could never end. A statement that has read the file and then needs to write it does not
// wait when another connection holds the write lock: two connections in that position would wait for each other.
// "PRAGMA journal_mode = WAL" on a file that is not yet in WAL mode is such a statement: it reads the file header and
// then changes it. Programs that open a new file at the same moment all read "not WAL"; one changes the mode, and the
// others get SQLITE_BUSY without any wait. The first read after another program's crash, which must roll that
// program's journal back, is refused the same way, for a writer and for a reader.
//
// A statement that does wait is bounded by the busy timeout, so with wait equal to that timeout the whole call waits
// less than twice as long for the locks of others.
func Retry(ctx context.Context, wait time.Duration, try func() error) error {
	deadline, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	pause := firstPause
	for {
		err := try()
		if !IsBusy(err) {
			return err
		}
		// Half the pause is random, so that programs that started together do not try again together.
		timer := time.NewTimer(pause/2 + rand.N(pause/2+1))
		select {
		case <-timer.C:
		case <-deadline.Done():
			timer.Stop()
			if cerr := ctx.Err(); cerr != nil {
				return cerr
			}
			return err
		}
		if pause < maxPause {
			pause *= 2
		}
	}
}
