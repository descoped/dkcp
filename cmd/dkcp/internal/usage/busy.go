package usage

import (
	"context"
	"errors"
	"math/rand/v2"
	"time"

	"modernc.org/sqlite"
)

// sqliteBusy is SQLITE_BUSY, the primary result code for "another connection
// holds a lock". The extended codes (SQLITE_BUSY_RECOVERY, _SNAPSHOT,
// _TIMEOUT) carry it in their low byte.
const sqliteBusy = 5

// isBusy reports whether err is, or wraps, SQLite's answer that another
// connection holds a lock.
func isBusy(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se != nil && se.Code()&0xff == sqliteBusy
}

// Pauses between two tries of [retryBusy] while another program holds a lock.
const (
	firstPause = time.Millisecond
	maxPause   = 50 * time.Millisecond
)

// retryBusy calls try until it succeeds, fails with something other than
// SQLite's "busy", or wait has passed; then it fails with [CodeDatabaseBusy].
// try must be safe to repeat.
//
// The busy timeout of a connection makes a statement wait for a lock, with
// exceptions where SQLite answers SQLITE_BUSY at once, because waiting could
// never end. A statement that has read the file and then needs to write it
// does not wait when another connection holds the write lock: two
// connections in that position would wait for each other. "PRAGMA
// journal_mode = WAL" on a file that is not yet in WAL mode is such a
// statement: it reads the file header and then changes it. Programs that
// open a new file at the same moment all read "not WAL"; one changes the
// mode, and the others get SQLITE_BUSY without any wait. The first read
// after another program's crash, which must roll that program's journal
// back, is refused the same way, for a writer and for a reader.
//
// A statement that does wait is bounded by the busy timeout, so with wait
// equal to that timeout the whole call waits less than twice as long for
// the locks of others.
func retryBusy(ctx context.Context, wait time.Duration, try func() error) error {
	deadline, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	pause := firstPause
	for {
		err := try()
		if !isBusy(err) {
			return err
		}
		// Half the pause is random, so that programs that started together
		// do not try again together.
		timer := time.NewTimer(pause/2 + rand.N(pause/2+1))
		select {
		case <-timer.C:
		case <-deadline.Done():
			timer.Stop()
			if cerr := ctx.Err(); cerr != nil {
				return cancelled(cerr)
			}
			return errorf(CodeDatabaseBusy, err, "another program holds the usage database locked")
		}
		if pause < maxPause {
			pause *= 2
		}
	}
}
