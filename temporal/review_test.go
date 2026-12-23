package temporal

import (
	"math"
	"testing"
	"time"
)

// fieldState is a Field in any of its three states, as a manifest field is.
type fieldState struct {
	absent bool
	text   string
	isText bool
}

func (f fieldState) IsAbsent() bool      { return f.absent }
func (f fieldState) Get() (string, bool) { return f.text, f.isText }

// clockCases are the evaluation times that are not usable, and the usable
// ones nearest to them.
var clockCases = []struct {
	name   string
	at     time.Time
	usable bool
}{
	{"the zero time.Time", time.Time{}, false},
	{"the zero time.Time in another zone", time.Time{}.In(time.FixedZone("east", 3600)), false},
	{"time.Unix(math.MaxInt64, 0)", time.Unix(math.MaxInt64, 0), false},
	{"time.Unix(math.MaxInt64, 999999999)", time.Unix(math.MaxInt64, 999999999), false},
	{"time.Unix(math.MinInt64, 0)", time.Unix(math.MinInt64, 0), false},
	{"the year 10000", time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC), false},
	{"the year 10000 in UTC, 9999 on the local clock", time.Date(9999, 12, 31, 23, 30, 0, 0, time.FixedZone("west", -3600)), false},
	{"the year -1", time.Date(-1, 12, 31, 23, 59, 59, 999999999, time.UTC), false},
	{"the year -1 in UTC, 0000 on the local clock", time.Date(0, 1, 1, 0, 30, 0, 0, time.FixedZone("east", 3600)), false},
	{"one nanosecond after the zero time.Time", time.Time{}.Add(time.Nanosecond), true},
	{"the first instant of the year 0000", time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC), true},
	{"the last instant of the year 9999", time.Date(9999, 12, 31, 23, 59, 59, 999999999, time.UTC), true},
	{"the year 9999 in UTC, 10000 on the local clock", time.Date(10000, 1, 1, 0, 30, 0, 0, time.FixedZone("east", 3600)), true},
	{"the review's date", time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC), true},
}

// TestUnusableClockFailsClosed is the review's two inputs and their
// neighbours.
//
// The first: ParseBound refused an instant outside the years 0000 to 9999,
// but Day and Instant accepted any time.Time. A time.Time far enough out
// wraps inside the standard library: time.Unix(math.MaxInt64, 0), the usual
// "end of time" value, compares as earlier than every other time. As an
// evaluation date it was "before" every valid_until, so an expired window
// was active and an old validation fresh.
//
// The second: the clock is a parameter, and a parameter can be forgotten.
// The zero time.Time is what a caller passes then. Day and Instant turned
// it into the valid evaluation date 0001-01-01, on which every window with
// only a valid_until is active and nothing is stale.
//
// Rule: Day and Instant return an invalid Bound, with the code
// temporal_clock_invalid, for the zero time.Time and for a time outside the
// years 0000 to 9999. On such an evaluation date no window is active, every
// validated unit is stale, and no age is computed.
func TestUnusableClockFailsClosed(t *testing.T) {
	expired := Window{Until: mustBound(t, "2020-01-01")}
	open := Window{}
	old := mustBound(t, "2020-01-01")
	for _, c := range clockCases {
		for kind, asOf := range map[string]Bound{"Instant": Instant(c.at), "Day": Day(c.at)} {
			name := kind + "(" + c.name + ")"
			if asOf.Valid() != c.usable {
				t.Errorf("%s = %s: Valid = %v, want %v", name, asOf, asOf.Valid(), c.usable)
				continue
			}
			if c.usable {
				if asOf.Code() != "" {
					t.Errorf("%s: Code = %q, want none", name, asOf.Code())
				}
				if !open.ActiveOn(asOf) {
					t.Errorf("%s = %s: a window with no ends is not active", name, asOf)
				}
				if _, ok := AgeDays(old, asOf); !ok {
					t.Errorf("%s = %s: no age", name, asOf)
				}
				continue
			}
			if asOf.IsZero() || asOf.Code() != CodeClockInvalid || asOf.String() != "invalid" {
				t.Errorf("%s = %s: IsZero %v, Code %q, want an invalid Bound with code %q", name, asOf, asOf.IsZero(), asOf.Code(), CodeClockInvalid)
			}
			if !asOf.First().IsZero() || !asOf.Last().IsZero() {
				t.Errorf("%s: an invalid Bound holds the times %v and %v", name, asOf.First(), asOf.Last())
			}
			if expired.ActiveOn(asOf) || open.ActiveOn(asOf) {
				t.Errorf("%s: a window is active on an evaluation date that is not usable", name)
			}
			for _, max := range []int64{30, math.MaxInt64, math.MinInt64} {
				if !Stale(old, asOf, max) {
					t.Errorf("%s: validated 2020-01-01 with max_age_days %d is not stale", name, max)
				}
			}
			if age, ok := AgeDays(old, asOf); ok || age != 0 {
				t.Errorf("%s: AgeDays = %d, %v, want 0 and false", name, age, ok)
			}
			// An absent validated is never stale, whatever the clock: the
			// spec's rule, and nothing was claimed that a clock could
			// disprove.
			if Stale(Bound{}, asOf, 30) {
				t.Errorf("%s: a unit with no validated is stale", name)
			}
		}
	}
}

// Rule: the date 0001-01-01 written in a manifest or an as_of parameter is
// a date like any other, although its first instant is the zero time.Time.
// Only a clock is refused for being zero.
func TestWrittenFirstDayOfYearOneIsValid(t *testing.T) {
	for _, in := range []string{"0001-01-01", "0001-01-01T00:00:00Z", "0000-01-01", "0000-01-01T00:00:00Z", "9999-12-31T23:59:59.999999999Z"} {
		b, err := ParseBound(in)
		if err != nil || !b.Valid() || b.Code() != "" || b.String() != in {
			t.Errorf("ParseBound(%q) = %s, %v (code %q)", in, b, err, b.Code())
		}
		if !(Window{}).ActiveOn(b) {
			t.Errorf("as_of %s: a window with no ends is not active", in)
		}
		if f, err := ParseField(Text(in)); err != nil || f != b {
			t.Errorf("ParseField(%q) = %s, %v", in, f, err)
		}
	}
	first := mustBound(t, "0001-01-01")
	if !first.First().IsZero() {
		t.Fatal("the test needs the date whose first instant is the zero time.Time")
	}
	w := Window{From: first, Until: first}
	if !w.ActiveOn(first) || w.ActiveOn(mustBound(t, "0001-01-02")) || w.ActiveOn(mustBound(t, "0000-12-31")) {
		t.Error("a window of the one day 0001-01-01 is active on that day only")
	}
	if Stale(first, first, 0) || !Stale(first, mustBound(t, "0001-01-02"), 0) {
		t.Error("validated 0001-01-01 is fresh that day and stale the next with max_age_days 0")
	}
}

// Rule: an invalid Bound says why. A written value that cannot be read has
// the code temporal_bound_invalid, a clock that is not usable has
// temporal_clock_invalid, and a valid or an absent Bound has none.
func TestInvalidBoundSaysWhy(t *testing.T) {
	bad, err := ParseBound("soon")
	if code(err) != CodeBoundInvalid || bad.Code() != CodeBoundInvalid {
		t.Errorf("a value that is not a date: error %v, Code %q", err, bad.Code())
	}
	if got := Day(time.Time{}).Code(); got != CodeClockInvalid {
		t.Errorf("Day(time.Time{}).Code() = %q", got)
	}
	if got := Instant(time.Time{}).Code(); got != CodeClockInvalid {
		t.Errorf("Instant(time.Time{}).Code() = %q", got)
	}
	if (Bound{}).Code() != "" || mustBound(t, "2026-06-01").Code() != "" {
		t.Error("an absent and a valid Bound have no code")
	}
	// The two kinds of invalid Bound are different values, and each equals
	// itself: a caller may compare Bounds.
	if bad == Day(time.Time{}) || bad != mustInvalid(t, "later") || Day(time.Time{}) != Instant(time.Time{}) {
		t.Error("invalid Bounds do not compare by their reason")
	}
}

func mustInvalid(t *testing.T, s string) Bound {
	t.Helper()
	b, err := ParseBound(s)
	if err == nil {
		t.Fatalf("ParseBound(%q) succeeded", s)
	}
	return b
}

// TestWrittenEmptyBoundIsNotAnOpenEnd: ParseWindow took two strings and read
// "" as an end that was not written. A manifest can hold valid_until: "",
// and the caller that passed the text on lost the fact that the field was
// written: the window was open at that end.
//
// Rule: an end is open only when the field was not written (or written as
// null). A field that was written and cannot be read as a date, the empty
// string included, is an invalid end, and the window is never active
// (rule R3).
func TestWrittenEmptyBoundIsNotAnOpenEnd(t *testing.T) {
	day := mustBound(t, "2026-06-01")
	absent := fieldState{absent: true}
	notText := fieldState{}
	cases := []struct {
		name        string
		from, until Field
		wantErr     bool
		fromValid   bool
		untilValid  bool
		active      bool
	}{
		{"nothing written", nil, nil, false, false, false, true},
		{"both absent", absent, absent, false, false, false, true},
		{"valid_until written as empty text", nil, Text(""), true, false, false, false},
		{"valid_from written as empty text", Text(""), nil, true, false, false, false},
		{"valid_from empty, valid_until later", Text(""), Text("2099-12-31"), true, false, true, false},
		{"valid_from earlier, valid_until empty", Text("2020-01-01"), Text(""), true, true, false, false},
		{"valid_until written as one space", nil, Text(" "), true, false, false, false},
		{"valid_until written with a value that is not text", nil, notText, true, false, false, false},
		{"valid_from written with a value that is not text", notText, absent, true, false, false, false},
		{"both written and readable", Text("2026-01-01"), Text("2026-12-31"), false, true, true, true},
		{"absent and readable", absent, fieldState{text: "2026-12-31", isText: true}, false, false, true, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, err := ParseWindow(c.from, c.until)
			if (err != nil) != c.wantErr {
				t.Fatalf("error = %v, want an error: %v", err, c.wantErr)
			}
			if c.wantErr && code(err) != CodeBoundInvalid {
				t.Errorf("error = %v, want code %s", err, CodeBoundInvalid)
			}
			if w.From.Valid() != c.fromValid || w.Until.Valid() != c.untilValid {
				t.Errorf("window %+v: From valid %v, Until valid %v", w, w.From.Valid(), w.Until.Valid())
			}
			if got := w.ActiveOn(day); got != c.active {
				t.Errorf("ActiveOn(2026-06-01) = %v, want %v", got, c.active)
			}
			// A window that is not active here is not active on any day:
			// the end that cannot be read is not a date in the past either.
			if !c.active {
				for _, on := range []string{"0000-01-01", "1970-01-01", "9999-12-31"} {
					if w.ActiveOn(mustBound(t, on)) {
						t.Errorf("active on %s", on)
					}
				}
				if w.Empty() {
					t.Error("a window with an end that cannot be read is not judged empty")
				}
			}
		})
	}

	// The same for the one field of the freshness check.
	if b, err := ParseField(Text("")); code(err) != CodeBoundInvalid || !Stale(b, day, math.MaxInt64) {
		t.Errorf("validated written as empty text: %s, %v; it must be stale", b, err)
	}
	if b, err := ParseField(notText); code(err) != CodeBoundInvalid || b.Code() != CodeBoundInvalid || !Stale(b, day, math.MaxInt64) {
		t.Errorf("validated written with a value that is not text: %s, %v; it must be stale", b, err)
	}
	if b, err := ParseField(nil); err != nil || !b.IsZero() || Stale(b, day, 0) {
		t.Errorf("validated not written: %s, %v; it is never stale", b, err)
	}
}

// Rule: the age is the difference of two UTC calendar days, exact over the
// whole range a Bound can hold and on both sides of 1970, and it does not
// overflow. The expected numbers are from Python's datetime.date for the
// years 0001 to 9999; the year 0000 is a leap year of 366 days before that.
func TestAgeDaysAtTheExtremes(t *testing.T) {
	const yearOneToEnd = 3652058 // date(9999,12,31) - date(1,1,1)
	cases := []struct {
		validated, on string
		want          int64
	}{
		{"0001-01-01", "9999-12-31", yearOneToEnd},
		{"9999-12-31", "0001-01-01", -yearOneToEnd},
		{"0000-01-01", "9999-12-31", yearOneToEnd + 366},
		{"9999-12-31", "0000-01-01", -yearOneToEnd - 366},
		{"0000-01-01T00:00:00Z", "9999-12-31T23:59:59.999999999Z", yearOneToEnd + 366},
		{"9999-12-31T23:59:59.999999999Z", "0000-01-01T00:00:00Z", -yearOneToEnd - 366},
		{"0000-12-31", "0001-01-01", 1},
		// Around 1970, where a count of seconds changes sign.
		{"1969-12-31", "1970-01-01", 1},
		{"1969-12-31T23:59:59.999999999Z", "1970-01-01T00:00:00Z", 1},
		{"1970-01-01T00:00:00Z", "1969-12-31T23:59:59.999999999Z", -1},
		{"1969-12-31T00:00:00Z", "1969-12-31T23:59:59.999999999Z", 0},
		{"1969-12-30T23:59:59Z", "1969-12-31T00:00:00Z", 1},
		{"1969-01-01", "1971-01-01", 730},
		{"1600-02-29", "1600-03-01", 1},
		{"1900-02-28", "1900-03-01", 1},
	}
	for _, c := range cases {
		got, ok := AgeDays(mustBound(t, c.validated), mustBound(t, c.on))
		if !ok || got != c.want {
			t.Errorf("AgeDays(%s, %s) = %d, %v, want %d", c.validated, c.on, got, ok, c.want)
		}
	}

	// The limit is compared as an int64, at both of its ends.
	first, last := mustBound(t, "0000-01-01"), mustBound(t, "9999-12-31")
	if Stale(first, last, math.MaxInt64) || !Stale(first, last, math.MinInt64) || !Stale(last, first, math.MinInt64) || Stale(last, first, math.MaxInt64) {
		t.Error("max_age_days at the ends of int64")
	}
	if Stale(first, last, yearOneToEnd+366) || !Stale(first, last, yearOneToEnd+365) {
		t.Error("the largest age is stale only against a smaller max_age_days")
	}
	// A max_age_days that does not fit in 32 bits is not narrowed.
	if Stale(first, last, 1<<32) || !Stale(last, first, -(1<<32)) {
		t.Error("max_age_days beyond 32 bits")
	}
}
