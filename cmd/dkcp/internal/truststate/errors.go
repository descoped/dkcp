package truststate

import (
	"context"
	"errors"

	"github.com/descoped/dkcp/cmd/dkcp/internal/sqlitefile"
)

// Code is a stable identifier of a refusal or a warning. Messages may change; codes may not.
type Code string

// The codes of this package. Each but CodeCreated is a refusal: no tier is decided and nothing is served or rendered.
const (
	// CodeUnusable: the state file cannot be opened, read or written: its
	// directory cannot be created, permission is missing, the disk is full, or
	// the path in $DKCP_TRUST_STATE is not absolute.
	CodeUnusable Code = "trust_state_unusable"
	// CodeDamaged: the file is not a rollback protection state, or it is
	// damaged: another database, a file that is not a database, a value that
	// cannot be compared, or a size over 16 MiB. The command does not change it.
	// Restore it from a backup, or move it to start with an empty state.
	CodeDamaged Code = "trust_state_damaged"
	// CodeNewer: a newer version of dkcp wrote the file, and this version does
	// not support its schema.
	CodeNewer Code = "trust_state_newer"
	// CodeBusy: another process locked the state for longer than the command
	// waits. A retry can succeed.
	CodeBusy Code = "trust_state_busy"
	// CodeFull: the state contains the maximum number of histories: 10,000, or
	// 5,000 when the new history is for a key that the allowlist does not trust,
	// which reserves space for trusted keys. The command never deletes a history
	// to make room, because the manifest of a deleted history could be rolled
	// back.
	CodeFull Code = "trust_state_full"
	// CodeInManifestTree: the file in $DKCP_TRUST_STATE is inside the manifest
	// directory. The author of the manifest could change the state that the
	// manifest is compared with.
	CodeInManifestTree Code = "trust_state_in_manifest_tree"
	// CodeCancelled means the command was interrupted before the decision was stored.
	CodeCancelled Code = "trust_state_cancelled"
	// CodeCreated: a warning: no state existed, and an empty one was created.
	// The manifest was not compared with an earlier version. If this is not the
	// first run with the check, the state was lost.
	CodeCreated Code = "trust_state_created"
)

// Error is an error of this package with its code.
type Error struct {
	// Code identifies the refusal.
	Code Code
	// Msg says what was refused, for a person.
	Msg string
	// Err is the cause, when there is one.
	Err error
}

// Error returns the message, with the cause when there is one.
func (e *Error) Error() string {
	if e.Err != nil {
		return e.Msg + ": " + e.Err.Error()
	}
	return e.Msg
}

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.Err }

// CodeOf returns the code of err, or CodeUnusable when it has none.
func CodeOf(err error) Code {
	var e *Error
	if errors.As(err, &e) && e != nil {
		return e.Code
	}
	return CodeUnusable
}

// Primary result codes of SQLite that say the file itself is wrong.
const (
	sqliteCorrupt = 11
	sqliteNotADB  = 26
)

// failure is the error of a step on the file at path. The cause decides the code.
func failure(path, step string, err error) error {
	var known *Error
	if errors.As(err, &known) {
		return err
	}
	e := &Error{Code: CodeUnusable, Msg: "cannot " + step + " the rollback protection state " + path, Err: err}
	switch code := sqlitefile.PrimaryCode(err); {
	case errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded):
		e.Code = CodeCancelled
	case sqlitefile.IsBusy(err):
		e.Code, e.Msg = CodeBusy, "another process has locked the rollback protection state "+path
	case code == sqliteCorrupt || code == sqliteNotADB:
		e.Code = CodeDamaged
	}
	return e
}

func damaged(path, what string) error {
	return &Error{Code: CodeDamaged, Msg: "the rollback protection state " + path + " " + what}
}
