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
	// CodeUnusable means the state cannot be opened, read or written: a directory that cannot be made, a file
	// without permission, a full disk, or a path in $DKCP_TRUST_STATE that is not absolute.
	CodeUnusable Code = "trust_state_unusable"
	// CodeDamaged means the file is not a state of the rollback check, or is one that is damaged: another database,
	// a file that is no database, a value that cannot be compared, or a size above the limit. The command changes
	// nothing in it. Restore it from a backup, or move it away to start with an empty state.
	CodeDamaged Code = "trust_state_damaged"
	// CodeNewer means the file was written by a newer version of dkcp, whose rules this one does not know.
	CodeNewer Code = "trust_state_newer"
	// CodeBusy means another process held the state locked for longer than the command waits. Trying again can
	// succeed.
	CodeBusy Code = "trust_state_busy"
	// CodeFull means the state has the largest number of histories it may hold: 10,000, and 5,000 when the new one is
	// of a key without standing in the allowlist, so that strangers' keys leave room for the keys you trust. The command never drops one to make
	// room, because a dropped history is a manifest that can be rolled back.
	CodeFull Code = "trust_state_full"
	// CodeInManifestTree means the file that $DKCP_TRUST_STATE names is inside the directory of the manifest.
	// Whoever writes the manifest would then choose what it is compared with.
	CodeInManifestTree Code = "trust_state_in_manifest_tree"
	// CodeCancelled means the command was interrupted before the decision was stored.
	CodeCancelled Code = "trust_state_cancelled"
	// CodeCreated is a warning: there was no state, and an empty one was created. This manifest was compared with
	// nothing. When it is not the first run with the check, the state was lost.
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
	e := &Error{Code: CodeUnusable, Msg: "cannot " + step + " the trust state " + path, Err: err}
	switch code := sqlitefile.PrimaryCode(err); {
	case errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded):
		e.Code = CodeCancelled
	case sqlitefile.IsBusy(err):
		e.Code, e.Msg = CodeBusy, "another process holds the trust state "+path+" locked"
	case code == sqliteCorrupt || code == sqliteNotADB:
		e.Code = CodeDamaged
	}
	return e
}

func damaged(path, what string) error {
	return &Error{Code: CodeDamaged, Msg: "the trust state " + path + " " + what}
}
