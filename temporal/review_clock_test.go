package temporal

import (
	"math"
	"testing"
	"time"
)

// Review finding: ParseBound refuses an instant outside the years 0000 to
// 9999, but Day and Instant accept any time.Time. A time.Time far enough out
// wraps inside the standard library (time.Unix(math.MaxInt64, 0) is the
// usual "end of time" value, and it compares as earlier than every other
// time). As an evaluation date it is then "before" every valid_until, so an
// expired window is active and an old validation is fresh.
func TestReviewEvaluationTimeOutOfRangeFailsClosed(t *testing.T) {
	expired := Window{Until: mustBound(t, "2020-01-01")}
	validated := mustBound(t, "2020-01-01")
	for _, c := range []struct {
		name string
		at   time.Time
	}{
		{"time.Unix(math.MaxInt64, 0)", time.Unix(math.MaxInt64, 0)},
		{"time.Unix(math.MaxInt64, 999999999)", time.Unix(math.MaxInt64, 999999999)},
	} {
		if c.at.UTC().Year() <= 9999 {
			t.Fatalf("%s: year %d, the test needs a time after the year 9999", c.name, c.at.UTC().Year())
		}
		for kind, asOf := range map[string]Bound{"Instant": Instant(c.at), "Day": Day(c.at)} {
			if expired.ActiveOn(asOf) {
				t.Errorf("%s(%s) = %s: a window that ended on 2020-01-01 is active", kind, c.name, asOf)
			}
			if !Stale(validated, asOf, 30) {
				age, _ := AgeDays(validated, asOf)
				t.Errorf("%s(%s) = %s: validated 2020-01-01 with max_age_days 30 is not stale (age %d days)", kind, c.name, asOf, age)
			}
		}
	}
}

// Review finding: the clock is a parameter (rule 8), and a parameter can be
// forgotten. The zero time.Time is what a caller passes then. Day and
// Instant turn it into the valid evaluation date 0001-01-01, on which every
// window with only a valid_until is active and nothing is stale: the check
// fails open. time.Time.IsZero exists to tell this case apart.
//
// The date 0001-01-01 written in a manifest or an as_of parameter is a
// different thing and may stay valid: ParseBound can build its Bound
// without going through the check.
func TestReviewZeroClockFailsClosed(t *testing.T) {
	var forgotten time.Time
	expired := Window{Until: mustBound(t, "2020-01-01")}
	validated := mustBound(t, "2020-01-01")
	for kind, asOf := range map[string]Bound{"Instant": Instant(forgotten), "Day": Day(forgotten)} {
		if expired.ActiveOn(asOf) {
			t.Errorf("%s(time.Time{}): a window that ended on 2020-01-01 is active", kind)
		}
		if !Stale(validated, asOf, 30) {
			t.Errorf("%s(time.Time{}): validated 2020-01-01 with max_age_days 30 is not stale", kind)
		}
	}
}
