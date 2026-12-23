package temporal

import (
	"fmt"
	"math/big"
	"math/rand/v2"
	"regexp"
	"strconv"
	"testing"
)

// The model is a second statement of the rules of this package that shares
// no code with it: the forms are two regular expressions, the calendar is
// the days-from-civil arithmetic, and every instant is a count of
// nanoseconds in a big.Int, so nothing in it can overflow or wrap. A
// difference between the model and the package is a defect in one of them.

var (
	modelDate     = regexp.MustCompile(`\A([0-9]{4})-([0-9]{2})-([0-9]{2})\z`)
	modelDatetime = regexp.MustCompile(`\A([0-9]{4})-([0-9]{2})-([0-9]{2})T([0-9]{2}):([0-9]{2}):([0-9]{2})(\.[0-9]{1,9})?(Z|[+-][0-9]{2}:[0-9]{2})\z`)
)

const (
	modelAbsent = iota
	modelDay
	modelInstant
	modelInvalid
)

// modelBound is a bound of the model: its kind and the first and the last
// nanosecond it covers, counted from 1970-01-01T00:00:00Z.
type modelBound struct {
	kind        int
	first, last *big.Int
}

// civilDays returns the number of days from 1970-01-01 to the given date of
// the proleptic Gregorian calendar.
func civilDays(y, m, d int64) int64 {
	if m <= 2 {
		y--
	}
	era := y / 400
	if y < 0 {
		era = (y - 399) / 400
	}
	yoe := y - era*400
	mp := (m + 9) % 12
	doy := (153*mp+2)/5 + d - 1
	doe := yoe*365 + yoe/4 - yoe/100 + doy
	return era*146097 + doe - 719468
}

func daysInMonth(y, m int64) int64 {
	switch m {
	case 2:
		if y%4 == 0 && (y%100 != 0 || y%400 == 0) {
			return 29
		}
		return 28
	case 4, 6, 9, 11:
		return 30
	}
	return 31
}

var (
	nsPerSecond = big.NewInt(1_000_000_000)
	nsPerDay    = big.NewInt(86_400 * 1_000_000_000)
	// The first nanosecond of the year 0000 and the last of the year 9999.
	modelMin = new(big.Int).Mul(big.NewInt(civilDays(0, 1, 1)), nsPerDay)
	modelMax = new(big.Int).Sub(new(big.Int).Mul(big.NewInt(civilDays(10000, 1, 1)), nsPerDay), big.NewInt(1))
)

func atoi(s string) int64 {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		panic(err)
	}
	return n
}

// modelParse is ParseBound in the model.
func modelParse(s string) modelBound {
	invalid := modelBound{kind: modelInvalid}
	if g := modelDate.FindStringSubmatch(s); g != nil {
		y, m, d := atoi(g[1]), atoi(g[2]), atoi(g[3])
		if m < 1 || m > 12 || d < 1 || d > daysInMonth(y, m) {
			return invalid
		}
		first := new(big.Int).Mul(big.NewInt(civilDays(y, m, d)), nsPerDay)
		last := new(big.Int).Add(first, nsPerDay)
		last.Sub(last, big.NewInt(1))
		return modelBound{modelDay, first, last}
	}
	g := modelDatetime.FindStringSubmatch(s)
	if g == nil {
		return invalid
	}
	y, m, d := atoi(g[1]), atoi(g[2]), atoi(g[3])
	hh, mi, ss := atoi(g[4]), atoi(g[5]), atoi(g[6])
	if m < 1 || m > 12 || d < 1 || d > daysInMonth(y, m) || hh > 23 || mi > 59 || ss > 59 {
		return invalid
	}
	var fraction int64
	if g[7] != "" {
		digits := g[7][1:]
		for len(digits) < 9 {
			digits += "0"
		}
		fraction = atoi(digits)
	}
	var offset int64 // seconds east of UTC
	if g[8] != "Z" {
		oh, om := atoi(g[8][1:3]), atoi(g[8][4:6])
		if oh > 23 || om > 59 {
			return invalid
		}
		offset = oh*3600 + om*60
		if g[8][0] == '-' {
			offset = -offset
		}
	}
	seconds := civilDays(y, m, d)*86400 + hh*3600 + mi*60 + ss - offset
	at := new(big.Int).Mul(big.NewInt(seconds), nsPerSecond)
	at.Add(at, big.NewInt(fraction))
	if at.Cmp(modelMin) < 0 || at.Cmp(modelMax) > 0 {
		return invalid
	}
	return modelBound{modelInstant, at, at}
}

// modelField is ParseField in the model: nil is a field that was not
// written.
func modelField(s *string) modelBound {
	if s == nil {
		return modelBound{kind: modelAbsent}
	}
	return modelParse(*s)
}

func (b modelBound) valid() bool { return b.kind == modelDay || b.kind == modelInstant }

// modelActive is Window.ActiveOn in the model.
func modelActive(from, until, asOf modelBound) bool {
	if !asOf.valid() || from.kind == modelInvalid || until.kind == modelInvalid {
		return false
	}
	lo, hi := asOf.first, asOf.last
	if from.valid() && from.first.Cmp(lo) > 0 {
		lo = from.first
	}
	if until.valid() && until.last.Cmp(hi) < 0 {
		hi = until.last
	}
	return lo.Cmp(hi) <= 0
}

// modelAge is AgeDays in the model. big.Int.Div rounds toward negative
// infinity for a positive divisor, which is the UTC day of an instant.
func modelAge(validated, on modelBound) (*big.Int, bool) {
	if !validated.valid() || !on.valid() {
		return nil, false
	}
	day := func(ns *big.Int) *big.Int { return new(big.Int).Div(ns, nsPerDay) }
	return new(big.Int).Sub(day(on.first), day(validated.first)), true
}

// modelStale is Stale in the model.
func modelStale(validated, on modelBound, maxAgeDays int64) bool {
	if validated.kind == modelAbsent {
		return false
	}
	age, ok := modelAge(validated, on)
	if !ok {
		return true
	}
	return age.Cmp(big.NewInt(maxAgeDays)) > 0
}

// sameBound compares a Bound of the package with a bound of the model.
func sameBound(t *testing.T, what string, text *string, got Bound, err error, want modelBound) {
	t.Helper()
	shown := "absent"
	if text != nil {
		shown = strconv.Quote(*text)
	}
	gotKind := modelAbsent
	switch {
	case got.IsDate():
		gotKind = modelDay
	case got.Valid():
		gotKind = modelInstant
	case !got.IsZero():
		gotKind = modelInvalid
	}
	if gotKind != want.kind || (err != nil) != (want.kind == modelInvalid) {
		t.Fatalf("%s %s: kind %d, error %v; the model says kind %d", what, shown, gotKind, err, want.kind)
	}
	if !want.valid() {
		if got.Valid() || !got.First().IsZero() || !got.Last().IsZero() {
			t.Fatalf("%s %s: a Bound that is not valid holds a time", what, shown)
		}
		return
	}
	ns := func(sec int64, nsec int) *big.Int {
		n := new(big.Int).Mul(big.NewInt(sec), nsPerSecond)
		return n.Add(n, big.NewInt(int64(nsec)))
	}
	if f, l := ns(got.First().Unix(), got.First().Nanosecond()), ns(got.Last().Unix(), got.Last().Nanosecond()); f.Cmp(want.first) != 0 || l.Cmp(want.last) != 0 {
		t.Fatalf("%s %s: covers %s to %s, the model says %s to %s", what, shown, f, l, want.first, want.last)
	}
	// The canonical form parses back to the same Bound, in both.
	again, err := ParseBound(got.String())
	if back := modelParse(got.String()); err != nil || again != got || back.first.Cmp(want.first) != 0 || back.last.Cmp(want.last) != 0 {
		t.Fatalf("%s %s: the canonical form %q does not parse back to it", what, shown, got.String())
	}
}

// agreesWithModel compares the package with the model for one window, one
// evaluation date, one validated field and one max_age_days. A nil string
// is a field that was not written.
func agreesWithModel(t *testing.T, from, until *string, asOf string, validated *string, maxAgeDays int64) {
	t.Helper()
	field := func(s *string) Field {
		if s == nil {
			return nil
		}
		return Text(*s)
	}
	mFrom, mUntil, mAsOf, mValidated := modelField(from), modelField(until), modelParse(asOf), modelField(validated)

	w, werr := ParseWindow(field(from), field(until))
	gFrom, ferr := ParseField(field(from))
	gUntil, uerr := ParseField(field(until))
	if w.From != gFrom || w.Until != gUntil || (werr == nil) != (ferr == nil && uerr == nil) {
		t.Fatalf("ParseWindow and ParseField differ: %+v, %v", w, werr)
	}
	sameBound(t, "valid_from", from, gFrom, ferr, mFrom)
	sameBound(t, "valid_until", until, gUntil, uerr, mUntil)
	gAsOf, aerr := ParseBound(asOf)
	sameBound(t, "as_of", &asOf, gAsOf, aerr, mAsOf)
	gValidated, verr := ParseField(field(validated))
	sameBound(t, "validated", validated, gValidated, verr, mValidated)

	describe := func() string {
		show := func(s *string) string {
			if s == nil {
				return "absent"
			}
			return strconv.Quote(*s)
		}
		return fmt.Sprintf("window %s to %s, as_of %q, validated %s, max_age_days %d", show(from), show(until), asOf, show(validated), maxAgeDays)
	}
	if got, want := w.ActiveOn(gAsOf), modelActive(mFrom, mUntil, mAsOf); got != want {
		t.Fatalf("ActiveOn = %v, the model says %v: %s", got, want, describe())
	}
	// Empty is the case in which no evaluation date can be in the window.
	if want := mFrom.valid() && mUntil.valid() && mFrom.first.Cmp(mUntil.last) > 0; w.Empty() != want {
		t.Fatalf("Empty = %v, the model says %v: %s", w.Empty(), want, describe())
	}
	age, ok := AgeDays(gValidated, gAsOf)
	wantAge, wantOK := modelAge(mValidated, mAsOf)
	if ok != wantOK || (ok && big.NewInt(age).Cmp(wantAge) != 0) {
		t.Fatalf("AgeDays = %d, %v, the model says %v, %v: %s", age, ok, wantAge, wantOK, describe())
	}
	if got, want := Stale(gValidated, gAsOf, maxAgeDays), modelStale(mValidated, mAsOf, maxAgeDays); got != want {
		t.Fatalf("Stale = %v, the model says %v: %s", got, want, describe())
	}
}

// Rule: the package gives the answers of the model for any text: which
// values are dates and datetimes, the instants they cover, whether a window
// is active, the age in days and staleness.
func FuzzAgainstModel(f *testing.F) {
	seeds := []string{
		"2026-06-01", "2026-06-01T12:00:00Z", "2026-06-01T12:00:00.123+02:00", "", " ", "x",
		"0000-01-01", "0001-01-01", "9999-12-31", "0000-01-01T00:00:00Z", "0001-01-01T00:00:00Z",
		"9999-12-31T23:59:59.999999999Z", "9999-12-31T23:59:59-00:01", "0000-01-01T00:00:00+00:01",
		"1969-12-31T23:59:59.999999999Z", "1970-01-01", "2028-02-29", "2026-02-29", "1900-02-29", "2000-02-29",
		"2026-06-01T23:30:00-02:00", "2026-06-01T00:30:00+02:00", "2026-06-01T24:00:00Z", "2026-06-01T12:00:00+24:00",
		"2026-06-01t12:00:00z", "2026-06-01T12:00:00", "2026-06-01T12:00:00.1234567890Z", "２０２６-06-01",
	}
	for i, a := range seeds {
		b, c, d := seeds[(i+1)%len(seeds)], seeds[(i+5)%len(seeds)], seeds[(i+11)%len(seeds)]
		f.Add(a, b, c, d, int64(i-3), uint8(i))
	}
	f.Fuzz(func(t *testing.T, from, until, asOf, validated string, maxAgeDays int64, absent uint8) {
		pick := func(bit uint8, s string) *string {
			if absent&bit != 0 {
				return nil
			}
			return &s
		}
		agreesWithModel(t, pick(1, from), pick(2, until), asOf, pick(4, validated), maxAgeDays)
	})
}

// modelText draws a value that is a date or a datetime, or nearly one: the
// fields come from small sets around the limits of each, so that most
// values are valid and the invalid ones are off by one.
func modelText(rng *rand.Rand) string {
	pick := func(values ...int) int { return values[rng.IntN(len(values))] }
	year := pick(0, 1, 1899, 1900, 1969, 1970, 1971, 2000, 2025, 2026, 2027, 2028, 9998, 9999, rng.IntN(10000))
	month := pick(1, 2, 2, 3, 6, 11, 12, 12, 0, 13, 1+rng.IntN(12))
	day := pick(1, 1, 2, 27, 28, 28, 29, 30, 31, 0, 32, 1+rng.IntN(28))
	date := fmt.Sprintf("%04d-%02d-%02d", year, month, day)
	if rng.IntN(3) == 0 {
		return date
	}
	hour := pick(0, 0, 1, 12, 22, 23, 23, 24, rng.IntN(24))
	minute := pick(0, 0, 1, 30, 59, 59, 60, rng.IntN(60))
	second := pick(0, 0, 1, 59, 59, 60, rng.IntN(60))
	s := fmt.Sprintf("%sT%02d:%02d:%02d", date, hour, minute, second)
	switch rng.IntN(5) {
	case 0:
		s += "." + strconv.Itoa(rng.IntN(10))
	case 1:
		s += fmt.Sprintf(".%09d", pick(0, 1, 999999999, rng.IntN(1_000_000_000)))
	case 2:
		s += fmt.Sprintf(".%0*d", 1+rng.IntN(10), rng.IntN(10))
	}
	switch rng.IntN(6) {
	case 0, 1, 2:
		return s + "Z"
	case 3:
		return s + fmt.Sprintf("%c%02d:%02d", "+-"[rng.IntN(2)], pick(0, 0, 1, 2, 12, 14, 23, 23, 24), pick(0, 0, 30, 45, 59, 60))
	case 4:
		return s + pick3(rng, "", "z", "+0200")
	}
	return s + "+00:00"
}

func pick3(rng *rand.Rand, values ...string) string { return values[rng.IntN(len(values))] }

// TestPackageAgreesWithModel runs the comparison without the fuzzer, on
// values drawn around the limits of every field. It also asserts that the
// draw is worth something: that most values are valid, and that each answer
// occurs.
func TestPackageAgreesWithModel(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	optional := func() *string {
		switch rng.IntN(12) {
		case 0:
			return nil
		case 1:
			s := pick3(rng, "", " ", "soon")
			return &s
		}
		s := modelText(rng)
		return &s
	}
	var valid, active, stale, fresh int
	const n = 60_000
	for i := 0; i < n; i++ {
		from, until, validated := optional(), optional(), optional()
		asOf := modelText(rng)
		if rng.IntN(4) == 0 && until != nil {
			// Near the end of the window, where the answer changes.
			asOf = *until
		}
		maxAgeDays := []int64{0, 1, 30, 365, -1, 3652424, int64(rng.IntN(4_000_000)) - 2_000_000, rng.Int64(), -rng.Int64()}[rng.IntN(9)]
		agreesWithModel(t, from, until, asOf, validated, maxAgeDays)

		m := modelParse(asOf)
		if m.valid() {
			valid++
		}
		if modelActive(modelField(from), modelField(until), m) {
			active++
		}
		if v := modelField(validated); v.valid() && m.valid() {
			if modelStale(v, m, maxAgeDays) {
				stale++
			} else {
				fresh++
			}
		}
	}
	if valid < n/4 || active < n/50 || stale < n/50 || fresh < n/50 {
		t.Errorf("the draw is too thin: %d valid, %d active, %d stale, %d fresh of %d", valid, active, stale, fresh, n)
	}
}

// Rule: the calendar of the model is the calendar of Python's
// datetime.date, from which the fixed numbers here come, so the model does
// not get its days from the package it checks.
func TestModelCalendar(t *testing.T) {
	cases := []struct {
		y, m, d int64
		want    int64
	}{
		{1970, 1, 1, 0}, {1969, 12, 31, -1}, {2000, 3, 1, 11017}, {2026, 12, 23, 20810},
		{1, 1, 1, -719162}, {9999, 12, 31, 2932896}, {0, 1, 1, -719528}, {1900, 3, 1, -25508},
	}
	for _, c := range cases {
		if got := civilDays(c.y, c.m, c.d); got != c.want {
			t.Errorf("civilDays(%d, %d, %d) = %d, want %d", c.y, c.m, c.d, got, c.want)
		}
	}
}
