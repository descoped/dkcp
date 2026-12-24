package usage

import (
	"context"
	"errors"
)

// Code is a stable identifier of a refusal. Messages may change; codes may
// not.
type Code string

// The codes of this package.
const (
	// CodeNoData means the database file does not exist. It is the word
	// upstream's kcp stats uses in its JSON output.
	CodeNoData Code = "no_data"
	// CodeConfigInvalid means the configuration cannot be used: the log is
	// enabled without a path, or a size is negative.
	CodeConfigInvalid Code = "usage_config_invalid"
	// CodeSchemaNewer means the database has a user_version above
	// [SchemaVersion]. The recorder does not write to it.
	CodeSchemaNewer Code = "usage_schema_newer"
	// CodeSchemaMismatch means an existing table cannot be brought to the
	// schema by adding columns.
	CodeSchemaMismatch Code = "usage_schema_mismatch"
	// CodeDatabaseUnusable means the file cannot be opened, read or written
	// as a usage database.
	CodeDatabaseUnusable Code = "usage_database_unusable"
	// CodeDatabaseBusy means another program held the database locked for
	// longer than the busy timeout. Trying again later can succeed.
	CodeDatabaseBusy Code = "usage_database_busy"
	// CodeCancelled means the caller's context ended, by cancellation or by
	// its deadline, before the operation finished. The error wraps the
	// context's error.
	CodeCancelled Code = "usage_cancelled"
	// CodeEventInvalid means an event lacks a required value or holds a
	// value outside its range.
	CodeEventInvalid Code = "usage_event_invalid"
	// CodeQueueFull means the event was dropped because the queue was full.
	CodeQueueFull Code = "usage_queue_full"
	// CodeClosed means the recorder was closed before the event arrived.
	CodeClosed Code = "usage_closed"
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
	if e == nil {
		return "usage: a nil *Error returned as an error"
	}
	if e.Err != nil {
		return "usage: " + e.Msg + ": " + e.Err.Error()
	}
	return "usage: " + e.Msg
}

// Unwrap returns the cause.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Is reports whether target is an *Error with the same code, so that
// errors.Is(err, ErrQueueFull) matches any error with that code.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t != nil && e != nil && t.Code == e.Code
}

// Sentinel errors, for errors.Is. An error returned by this package may carry
// more detail than the sentinel; it matches by code.
var (
	// ErrNoData is returned when the database file does not exist.
	ErrNoData = &Error{Code: CodeNoData, Msg: "no usage database"}
	// ErrSchemaNewer is returned when the database was written by a newer
	// schema version than this program knows.
	ErrSchemaNewer = &Error{Code: CodeSchemaNewer, Msg: "the usage database has a newer schema version"}
	// ErrQueueFull is returned by Record when the event was dropped.
	ErrQueueFull = &Error{Code: CodeQueueFull, Msg: "the usage queue is full; the event was dropped"}
	// ErrClosed is returned by Record after Close.
	ErrClosed = &Error{Code: CodeClosed, Msg: "the usage log is closed"}
	// ErrEventInvalid is returned by Record for an event that cannot be
	// stored.
	ErrEventInvalid = &Error{Code: CodeEventInvalid, Msg: "invalid usage event"}
)

// CodeOf returns the code of err, or "" when err carries none. A nil *Error
// in an error value carries none: errors.As finds it, and it has no fields.
func CodeOf(err error) Code {
	var e *Error
	if errors.As(err, &e) && e != nil {
		return e.Code
	}
	return ""
}

// errorf returns an error with a code. When the cause is the end of the
// caller's context, the code is [CodeCancelled] whatever step met it: the
// step did not fail, it was stopped.
func errorf(code Code, cause error, msg string) *Error {
	if cause != nil && (errors.Is(cause, context.Canceled) || errors.Is(cause, context.DeadlineExceeded)) {
		code = CodeCancelled
	}
	return &Error{Code: code, Msg: msg, Err: cause}
}

// cancelled wraps the error of a context that has ended. errors.Is still
// finds context.Canceled or context.DeadlineExceeded in it.
func cancelled(cause error) *Error {
	return &Error{Code: CodeCancelled, Msg: "stopped", Err: cause}
}
