// Package temporal evaluates validity windows and staleness: the temporal
// block of a unit (SPEC §4.22), the as_of query parameter (§15.12, §15.13)
// and the freshness filter (§15.7).
//
// Every value is evaluated in UTC. A date such as 2026-06-01 means the whole
// UTC day; an RFC 3339 datetime means one instant. Values are compared as
// intervals of time, never as strings (finding Q7 in docs/spec-findings.md).
//
// No function reads the clock. The evaluation date is always a parameter, so
// every result can be reproduced. A parameter can be forgotten, so the zero
// time.Time is not an evaluation date: Day and Instant refuse it, and every
// function then gives its fail-safe answer (not active, stale).
package temporal

import (
	"errors"
	"fmt"
	"time"
)

const (
	// CodeBoundInvalid is the code of a written value that is neither a
	// date (YYYY-MM-DD) nor an RFC 3339 datetime.
	CodeBoundInvalid = "temporal_bound_invalid"
	// CodeClockInvalid is the code of a time.Time that cannot be an
	// evaluation date: the zero time.Time, which is what a forgotten clock
	// parameter holds, or a time outside the years 0000 to 9999.
	CodeClockInvalid = "temporal_clock_invalid"
)

// Error is a refused temporal value. Code is stable; the message may change.
type Error struct {
	// Code is the stable code, CodeBoundInvalid.
	Code string
	// Value is the text that was refused. It is empty for a field that
	// was written with a value that is not text.
	Value string
	// Err is the underlying parse error, when there is one.
	Err error
}

// Error implements the error interface.
func (e *Error) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %q: %v", e.Code, e.Value, e.Err)
	}
	return fmt.Sprintf("%s: %q", e.Code, e.Value)
}

// Unwrap returns the underlying parse error.
func (e *Error) Unwrap() error { return e.Err }

type kind uint8

const (
	kindAbsent kind = iota
	kindDate
	kindInstant
	kindInvalid
)

// Bound is one end of a validity window, or an evaluation date: a UTC day,
// an instant, or nothing. The zero Bound is absent, which as an end of a
// Window means that end is open.
//
// A Bound that failed to parse is kept as invalid, and a window with an
// invalid end is never active: an invalid value in a field that limits is
// read as the most restrictive value (rule R3). Code says why a Bound is
// invalid.
//
// A valid Bound lies in the years 0000 to 9999, the years RFC 3339 can
// write. Two Bounds can be compared with ==.
type Bound struct {
	kind  kind
	first time.Time // first instant covered, UTC
	last  time.Time // last instant covered, UTC
	// code is the reason an invalid Bound is invalid, and "" otherwise.
	code string
}

// invalidBound returns the invalid Bound with the given reason.
func invalidBound(code string) Bound { return Bound{kind: kindInvalid, code: code} }

const dateLayout = "2006-01-02"

// ParseBound parses a date (YYYY-MM-DD) or an RFC 3339 datetime with a
// required offset (2026-06-01T12:00:00Z, 2026-06-01T14:00:00+02:00).
//
// The forms are strict: no surrounding space, an upper-case T, two digits in
// every field, a "." before at most nine fraction digits, and Z or a numeric
// offset. On an error the returned Bound is invalid, so a caller that
// ignores the error still fails closed.
func ParseBound(s string) (Bound, error) {
	invalid := func(err error) (Bound, error) {
		return invalidBound(CodeBoundInvalid), &Error{Code: CodeBoundInvalid, Value: s, Err: err}
	}
	if len(s) == len(dateLayout) {
		t, err := time.Parse(dateLayout, s)
		if err != nil {
			return invalid(err)
		}
		// Not Day: the date 0001-01-01 is the zero time.Time, which Day
		// refuses as a clock. Written in a manifest it is a date like any
		// other.
		return day(t), nil
	}
	// The parser of the standard library accepts forms RFC 3339 does not
	// (a one-digit hour, a comma before the fraction, an offset of 24 hours),
	// so the shape is checked here and the library only computes the value.
	if !rfc3339Shape(s) {
		return invalid(nil)
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return invalid(err)
	}
	// An offset can move the instant out of the years RFC 3339 can write
	// (0000 to 9999). Such a value has no canonical form, so it is refused.
	if !inRange(t) {
		return invalid(nil)
	}
	return instant(t), nil
}

// rfc3339Shape reports whether s has the form of an RFC 3339 date-time:
//
//	YYYY-MM-DD "T" HH:MM:SS [ "." 1*9DIGIT ] ( "Z" | ("+" | "-") HH:MM )
//
// It checks the offset range. The date and the time of day are left to
// time.Parse, which refuses a month 13, a day 30 in February and an hour 24.
func rfc3339Shape(s string) bool {
	const head = "0000-00-00T00:00:00"
	if len(s) < len(head)+1 {
		return false
	}
	for i := 0; i < len(head); i++ {
		if head[i] == '0' {
			if !isDigit(s[i]) {
				return false
			}
		} else if s[i] != head[i] {
			return false
		}
	}
	rest := s[len(head):]
	if rest[0] == '.' {
		n := 1
		for n < len(rest) && isDigit(rest[n]) {
			n++
		}
		if n == 1 || n > 10 {
			return false
		}
		rest = rest[n:]
	}
	if rest == "Z" {
		return true
	}
	if len(rest) != len("+00:00") || (rest[0] != '+' && rest[0] != '-') || rest[3] != ':' {
		return false
	}
	for _, i := range []int{1, 2, 4, 5} {
		if !isDigit(rest[i]) {
			return false
		}
	}
	hours := int(rest[1]-'0')*10 + int(rest[2]-'0')
	minutes := int(rest[4]-'0')*10 + int(rest[5]-'0')
	return hours <= 23 && minutes <= 59
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// The first and the last instant a Bound can hold: the years RFC 3339 can
// write.
var (
	minTime = time.Date(0, time.January, 1, 0, 0, 0, 0, time.UTC)
	maxTime = time.Date(9999, time.December, 31, 23, 59, 59, 999999999, time.UTC)
)

// inRange reports whether t lies in the years 0000 to 9999.
//
// The comparison with the two ends is the check that matters: a time.Time
// far enough out wraps inside the standard library (time.Unix(math.MaxInt64,
// 0) compares as earlier than every other time), and the functions of this
// package compare times the same way. The year is checked as well, because
// the standard library computes it by another route.
func inRange(t time.Time) bool {
	if t.Before(minTime) || t.After(maxTime) {
		return false
	}
	y := t.UTC().Year()
	return y >= 0 && y <= 9999
}

// usableClock reports whether t can be an evaluation date.
func usableClock(t time.Time) bool { return !t.IsZero() && inRange(t) }

// Day returns the Bound for the UTC day that contains t. It is how a caller
// turns its clock into the default evaluation date ("today").
//
// The Bound is invalid, with the code CodeClockInvalid, when t is the zero
// time.Time or lies outside the years 0000 to 9999. The zero time.Time is
// what a clock parameter holds when the caller forgot to set it; read as the
// date 0001-01-01 it would make every expired window active and every old
// validation fresh. A caller that means that date writes it:
// ParseBound("0001-01-01").
func Day(t time.Time) Bound {
	if !usableClock(t) {
		return invalidBound(CodeClockInvalid)
	}
	return day(t)
}

// Instant returns the Bound for the single instant t. Like Day, it returns
// an invalid Bound with the code CodeClockInvalid for the zero time.Time and
// for a time outside the years 0000 to 9999.
func Instant(t time.Time) Bound {
	if !usableClock(t) {
		return invalidBound(CodeClockInvalid)
	}
	return instant(t)
}

// day is Day for a time that is known to be in range.
func day(t time.Time) Bound {
	y, m, d := t.UTC().Date()
	first := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	// time.Time has nanosecond resolution, so the last nanosecond of the day
	// makes the closed interval [first, last] exactly the day.
	last := first.AddDate(0, 0, 1).Add(-time.Nanosecond)
	return Bound{kind: kindDate, first: first, last: last}
}

// instant is Instant for a time that is known to be in range.
func instant(t time.Time) Bound {
	u := t.UTC()
	return Bound{kind: kindInstant, first: u, last: u}
}

// IsZero reports whether b is absent.
func (b Bound) IsZero() bool { return b.kind == kindAbsent }

// Valid reports whether b is a date or an instant: present and parsed.
func (b Bound) Valid() bool { return b.kind == kindDate || b.kind == kindInstant }

// Code returns the stable code that says why b is invalid: CodeBoundInvalid
// for a written value that could not be read, CodeClockInvalid for a time
// that Day or Instant refused. It is "" for a valid and for an absent Bound.
//
// It is how a caller that got "not active" or "stale" sees that the answer
// comes from its evaluation date and not from the manifest.
func (b Bound) Code() string { return b.code }

// IsDate reports whether b is a whole UTC day.
func (b Bound) IsDate() bool { return b.kind == kindDate }

// First returns the first instant b covers, in UTC: the start of the day for
// a date, the instant itself for a datetime. It is the zero time when b is
// not valid.
func (b Bound) First() time.Time { return b.first }

// Last returns the last instant b covers, in UTC: the last nanosecond of the
// day for a date, the instant itself for a datetime. It is the zero time
// when b is not valid.
func (b Bound) Last() time.Time { return b.last }

// String returns the date as YYYY-MM-DD, the instant as RFC 3339 in UTC, and
// "" for an absent bound.
func (b Bound) String() string {
	switch b.kind {
	case kindDate:
		return b.first.Format(dateLayout)
	case kindInstant:
		return b.first.Format(time.RFC3339Nano)
	case kindInvalid:
		return "invalid"
	default:
		return ""
	}
}

// Window is a validity window: valid_from and valid_until of a temporal
// block. Either end may be absent, which leaves that end open. The zero
// Window is always active.
type Window struct {
	// From is valid_from. Absent means valid from an unbounded past.
	From Bound
	// Until is valid_until. Absent means valid indefinitely.
	Until Bound
}

// Field is a field of a manifest that may hold a date: whether it was
// written, and its text. It is how a caller hands a field to this package
// without losing whether the field was written. manifest.Opt[string] is a
// Field, and Text is one for a caller that holds plain text.
//
// The three states are the states of a manifest field:
//
//   - absent (IsAbsent is true): not written, or written as null;
//   - text (Get returns the text and true): written as text, also when the
//     text is empty;
//   - unreadable (IsAbsent is false and Get returns false): written with a
//     value that is not text.
type Field interface {
	// IsAbsent reports whether the field was not written, or was written
	// as null.
	IsAbsent() bool
	// Get returns the text and true when the field was written as text.
	Get() (string, bool)
}

// Text is the Field for a value that was written as text. Text("") is a
// field written with the empty string, not an absent field: an absent field
// is a nil Field.
type Text string

// IsAbsent implements Field. A Text was written.
func (s Text) IsAbsent() bool { return false }

// Get implements Field.
func (s Text) Get() (string, bool) { return string(s), true }

// ParseField parses a field that holds a date or a datetime.
//
// A nil or absent field gives the absent Bound and no error. A field that
// was written is parsed with ParseBound, so one written as the empty string
// is invalid, like any other text that is not a date. A field written with
// a value that is not text is invalid too. The field was written to say
// something, and a reader that cannot tell what must not take it as nothing
// (rule R3).
func ParseField(f Field) (Bound, error) {
	if f == nil || f.IsAbsent() {
		return Bound{}, nil
	}
	text, ok := f.Get()
	if !ok {
		return invalidBound(CodeBoundInvalid), &Error{Code: CodeBoundInvalid, Err: errNotText}
	}
	return ParseBound(text)
}

var errNotText = errors.New("the value is not text")

// ParseWindow parses valid_from and valid_until with ParseField: a nil or
// absent field is an open end, and a field written as the empty string is
// an end that cannot be read, not an open end. The errors of both ends are
// joined; an end that failed is invalid in the returned Window, which is
// then never active.
func ParseWindow(validFrom, validUntil Field) (Window, error) {
	var w Window
	var errFrom, errUntil error
	w.From, errFrom = ParseField(validFrom)
	w.Until, errUntil = ParseField(validUntil)
	return w, errors.Join(errFrom, errUntil)
}

// WithDefaults fills each absent end of w from defaults: the root-level
// temporal block applies field by field (SPEC §4.22). An invalid end of w is
// present and is kept.
func (w Window) WithDefaults(defaults Window) Window {
	if w.From.IsZero() {
		w.From = defaults.From
	}
	if w.Until.IsZero() {
		w.Until = defaults.Until
	}
	return w
}

// ActiveOn reports whether the window is active on asOf. Both ends are
// inclusive. The window and asOf are compared as intervals and the window is
// active when they share at least one instant, so:
//
//   - as_of 2026-06-01 is active against valid_from 2026-06-01T12:00:00Z;
//   - a window that ends on a date is active for the whole of that UTC day.
//
// It reports false when asOf is absent or invalid, when either end is
// invalid, and when the window is empty. The Code of asOf and of the two
// ends says which value could not be read: for an asOf made by Day or
// Instant from an unusable clock it is CodeClockInvalid.
func (w Window) ActiveOn(asOf Bound) bool {
	if !asOf.Valid() || w.From.kind == kindInvalid || w.Until.kind == kindInvalid {
		return false
	}
	// The intersection of [From.first, Until.last] and [asOf.first, asOf.last].
	lo, hi := asOf.first, asOf.last
	if w.From.Valid() && w.From.first.After(lo) {
		lo = w.From.first
	}
	if w.Until.Valid() && w.Until.last.Before(hi) {
		hi = w.Until.last
	}
	return !lo.After(hi)
}

// Empty reports whether valid_until is earlier than valid_from, so that the
// window can never be active (the advisory warning of SPEC §4.22).
func (w Window) Empty() bool {
	return w.From.Valid() && w.Until.Valid() && w.From.first.After(w.Until.last)
}

const secondsPerDay = 24 * 60 * 60

// utcDay numbers the UTC day of t, counted from 1970-01-01. Subtracting two
// times directly would overflow time.Duration beyond about 292 years.
func utcDay(t time.Time) int64 {
	s := t.Unix()
	d := s / secondsPerDay
	if s%secondsPerDay < 0 {
		d-- // floor, for times before 1970
	}
	return d
}

// AgeDays returns the number of whole UTC days from validated to on: the
// difference of their UTC calendar days. It is negative when validated is
// later than on. ok is false when either value is absent or invalid; the
// Code of the value says why.
//
// A valid Bound lies in the years 0000 to 9999, so the result is between
// -3652424 and 3652424 and the subtraction cannot overflow.
func AgeDays(validated, on Bound) (days int64, ok bool) {
	if !validated.Valid() || !on.Valid() {
		return 0, false
	}
	return utcDay(on.first) - utcDay(validated.first), true
}

// Stale reports whether a unit validated on the given date is stale on the
// evaluation date: AgeDays is greater than maxAgeDays (SPEC §15.7).
// maxAgeDays is an int64 because the manifest field is one: no caller has
// to narrow the number, which on a 32-bit platform would change it.
//
// An absent validated is never stale, as the spec requires. An invalid
// validated, or an evaluation date that is absent or invalid, is stale: a
// value that cannot be read does not prove freshness (rule R3). The Code of
// the value says why; for an evaluation date made by Day or Instant from an
// unusable clock it is CodeClockInvalid.
func Stale(validated, on Bound, maxAgeDays int64) bool {
	if validated.IsZero() {
		return false
	}
	age, ok := AgeDays(validated, on)
	if !ok {
		return true
	}
	return age > maxAgeDays
}
