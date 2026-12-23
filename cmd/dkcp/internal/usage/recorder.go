package usage

import (
	"context"
	"os"
	"path/filepath"
	"time"
)

// Recorder receives the usage events of a server.
//
// Record never waits for the disk. Its error is information for a log line:
// a caller must not fail or delay its request because of it. The errors are
// [ErrEventInvalid], [ErrQueueFull], [ErrClosed] and, with [CodeCancelled],
// the context's error.
//
// Close writes what is still queued and releases the database. It is safe to
// call more than once.
type Recorder interface {
	// Record queues e to be written.
	Record(ctx context.Context, e Event) error
	// Close drains the queue and closes the store.
	Close() error
}

// Nop is the recorder of a server whose usage log is off. It stores nothing
// and touches no file.
type Nop struct{}

// Record does nothing and returns nil.
func (Nop) Record(context.Context, Event) error { return nil }

// Close does nothing and returns nil.
func (Nop) Close() error { return nil }

// Defaults of a [Config].
const (
	// DefaultQueueSize is the number of events that can wait to be written.
	DefaultQueueSize = 1024
	// DefaultBusyTimeout is how long a write waits for another process's
	// lock on the database.
	DefaultBusyTimeout = 5 * time.Second
	// DefaultMaxQueryBytes is the longest query stored as text. A longer
	// query is cut at a character boundary.
	DefaultMaxQueryBytes = 2048
)

// Limits of a [Config]. A value above one of them is refused with
// [CodeConfigInvalid].
const (
	// MaxQueueSize is the largest QueueSize.
	MaxQueueSize = 1 << 14
	// MaxQueryBytesLimit is the largest MaxQueryBytes.
	MaxQueryBytesLimit = 64 << 10
	// MaxBusyTimeout is the longest BusyTimeout, of a [Config] and of a
	// [StatsQuery].
	MaxBusyTimeout = time.Hour
)

// Config configures the usage log. The zero value is a log that is off.
type Config struct {
	// Enabled turns the log on. It is false unless the user asked for the
	// log, because the log stores what was searched for.
	Enabled bool
	// Path is the database file. Required when Enabled; see [DefaultPath].
	Path string
	// HashQueries stores each query as a keyed hash ([HashPrefix]) and not
	// as text. Equal queries still count together; the text cannot be read
	// from the database.
	HashQueries bool
	// Salt is the key of the query hash, at least 16 bytes. When it is
	// empty and HashQueries is set, the salt is read from the file Path +
	// [SaltSuffix], which is created with random bytes on first use. A salt
	// file holds hex digits and ends with a line end.
	Salt []byte
	// MaxQueryBytes is the longest query stored as text; zero means
	// [DefaultMaxQueryBytes], and [MaxQueryBytesLimit] is the most. A hash
	// is always of the whole query.
	MaxQueryBytes int
	// QueueSize is the number of events that can wait to be written; zero
	// means [DefaultQueueSize], and [MaxQueueSize] is the most. The writer
	// moves the queue into one batch, so at most twice this many events are
	// in memory.
	QueueSize int
	// BusyTimeout is how long a write waits for another process's lock;
	// zero means [DefaultBusyTimeout], and [MaxBusyTimeout] is the most.
	// Opening waits less than twice as long before it fails with
	// [CodeDatabaseBusy].
	BusyTimeout time.Duration
	// Now is the clock for events without a time; nil means time.Now.
	Now func() time.Time
}

// New returns the recorder for cfg: a [Nop] when the log is off, and the
// SQLite recorder of [Open] when it is on. With the log off no file or
// directory is read, created or changed.
func New(ctx context.Context, cfg Config) (Recorder, error) {
	if !cfg.Enabled {
		return Nop{}, nil
	}
	l, err := Open(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return l, nil
}

// EnvPath is the environment variable that names the database file
// (RFC-0017, "Storage convention").
const EnvPath = "KCP_USAGE_DB"

// DefaultPath returns the database file to use when the user names none: the
// value of KCP_USAGE_DB when it is set, otherwise .kcp/usage.db in the home
// directory.
func DefaultPath() (string, error) {
	if p := os.Getenv(EnvPath); p != "" {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", errorf(CodeConfigInvalid, err, "cannot find the home directory")
	}
	return filepath.Join(home, ".kcp", "usage.db"), nil
}
