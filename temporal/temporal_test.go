package temporal

import (
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"
)

const vectorDir = "../conformance/proposed/vectors/"

// The numbers of vectors the files hold. A test that reads fewer has lost
// cases, so each test asserts its count.
const (
	wantWindowVectors    = 45
	wantStalenessVectors = 20
	// The staleness vectors that pin today's answer to a question the
	// spec leaves open (L7 and L8 in docs/findings-inbox/leaf-review.md).
	wantOpenStalenessVectors = 5
)

func readVectors(t *testing.T, name string, into any) {
	t.Helper()
	data, err := os.ReadFile(vectorDir + name)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, into); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}

// field turns a vector's value into a Field: null is an absent field, and
// a string, also the empty string, is a field written as text.
func field(p *string) Field {
	if p == nil {
		return nil
	}
	return Text(*p)
}

func code(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// Rule: a unit is active when its window and the as_of value share an
// instant, with both bounds inclusive and everything in UTC (finding Q7).
func TestConformanceWindowVectors(t *testing.T) {
	var file struct {
		Vectors []struct {
			Name       string  `json:"name"`
			ValidFrom  *string `json:"valid_from"`
			ValidUntil *string `json:"valid_until"`
			AsOf       string  `json:"as_of"`
			Active     bool    `json:"active"`
			Error      string  `json:"error"`
		} `json:"vectors"`
	}
	readVectors(t, "temporal-window.json", &file)
	ran := 0
	for _, v := range file.Vectors {
		t.Run(v.Name, func(t *testing.T) {
			w, werr := ParseWindow(field(v.ValidFrom), field(v.ValidUntil))
			asOf, aerr := ParseBound(v.AsOf)
			if got := code(errors.Join(werr, aerr)); got != v.Error {
				t.Errorf("error code = %q, want %q", got, v.Error)
			}
			if got := w.ActiveOn(asOf); got != v.Active {
				t.Errorf("ActiveOn = %v, want %v", got, v.Active)
			}
		})
		ran++
	}
	if ran != wantWindowVectors {
		t.Fatalf("ran %d vectors, want %d", ran, wantWindowVectors)
	}
}

// Rule: staleness is the count of whole UTC days from validated to the
// evaluation date, compared with max_age_days (SPEC §15.7, finding Q7).
func TestConformanceStalenessVectors(t *testing.T) {
	var file struct {
		Vectors []struct {
			Name       string  `json:"name"`
			Validated  *string `json:"validated"`
			On         string  `json:"on"`
			MaxAgeDays int64   `json:"max_age_days"`
			AgeDays    *int64  `json:"age_days"`
			Stale      bool    `json:"stale"`
			Error      string  `json:"error"`
			Open       bool    `json:"open"`
		} `json:"vectors"`
	}
	readVectors(t, "temporal-staleness.json", &file)
	ran, open := 0, 0
	for _, v := range file.Vectors {
		if v.Open {
			open++
		}
		t.Run(v.Name, func(t *testing.T) {
			validated, verr := ParseField(field(v.Validated))
			on, oerr := ParseBound(v.On)
			if got := code(errors.Join(verr, oerr)); got != v.Error {
				t.Errorf("error code = %q, want %q", got, v.Error)
			}
			age, ok := AgeDays(validated, on)
			switch {
			case v.AgeDays == nil && ok:
				t.Errorf("AgeDays = %d, want none", age)
			case v.AgeDays != nil && (!ok || age != *v.AgeDays):
				t.Errorf("AgeDays = %d, %v, want %d", age, ok, *v.AgeDays)
			}
			if got := Stale(validated, on, v.MaxAgeDays); got != v.Stale {
				t.Errorf("Stale = %v, want %v", got, v.Stale)
			}
		})
		ran++
	}
	if ran != wantStalenessVectors || open != wantOpenStalenessVectors {
		t.Fatalf("ran %d vectors, %d of them open, want %d and %d", ran, open, wantStalenessVectors, wantOpenStalenessVectors)
	}
}

// Rule: a bound is a date or a strict RFC 3339 datetime and nothing else.
func TestParseBoundForms(t *testing.T) {
	valid := []struct {
		in     string
		isDate bool
		first  string
		last   string
	}{
		{"2026-06-01", true, "2026-06-01T00:00:00Z", "2026-06-01T23:59:59.999999999Z"},
		{"2028-02-29", true, "2028-02-29T00:00:00Z", "2028-02-29T23:59:59.999999999Z"},
		{"0001-01-01", true, "0001-01-01T00:00:00Z", "0001-01-01T23:59:59.999999999Z"},
		{"9999-12-31", true, "9999-12-31T00:00:00Z", "9999-12-31T23:59:59.999999999Z"},
		{"2026-06-01T12:00:00Z", false, "2026-06-01T12:00:00Z", "2026-06-01T12:00:00Z"},
		{"2026-06-01T12:00:00+02:00", false, "2026-06-01T10:00:00Z", "2026-06-01T10:00:00Z"},
		{"2026-06-01T12:00:00-23:59", false, "2026-06-02T11:59:00Z", "2026-06-02T11:59:00Z"},
		{"2026-06-01T12:00:00.5Z", false, "2026-06-01T12:00:00.5Z", "2026-06-01T12:00:00.5Z"},
		{"2026-06-01T12:00:00.123456789Z", false, "2026-06-01T12:00:00.123456789Z", "2026-06-01T12:00:00.123456789Z"},
		{"2026-06-01T12:00:00-00:00", false, "2026-06-01T12:00:00Z", "2026-06-01T12:00:00Z"},
	}
	for _, c := range valid {
		t.Run(c.in, func(t *testing.T) {
			b, err := ParseBound(c.in)
			if err != nil {
				t.Fatal(err)
			}
			if !b.Valid() || b.IsZero() || b.IsDate() != c.isDate {
				t.Errorf("Valid=%v IsZero=%v IsDate=%v", b.Valid(), b.IsZero(), b.IsDate())
			}
			if got := b.First().Format(time.RFC3339Nano); got != c.first {
				t.Errorf("First = %s, want %s", got, c.first)
			}
			if got := b.Last().Format(time.RFC3339Nano); got != c.last {
				t.Errorf("Last = %s, want %s", got, c.last)
			}
		})
	}

	invalid := []string{
		"",
		" ",
		"2026-06-01 ",
		" 2026-06-01",
		"2026-6-1",
		"2026-06",
		"20260601",
		"2026-06-1x",
		"2026-00-10",
		"2026-02-30",
		"2026-13-01",
		"２０２６-06-01",
		"2026-06-01T12:00:00",
		"2026-06-01T12:00Z",
		"2026-06-01T1:00:00Z",
		"2026-06-01T24:00:00Z",
		"2026-06-01T12:60:00Z",
		"2026-06-01T23:59:60Z",
		"2026-06-01T12:00:00,5Z",
		"2026-06-01T12:00:00.Z",
		"2026-06-01T12:00:00.1234567891Z",
		"2026-06-01T12:00:00+0200",
		"2026-06-01T12:00:00+2:00",
		"2026-06-01T12:00:00+24:00",
		"2026-06-01T12:00:00+02:60",
		"2026-06-01T12:00:00 +02:00",
		"2026-06-01t12:00:00Z",
		"2026-06-01T12:00:00z",
		"2026-06-01T12:00:00ZZ",
		"2026-02-30T12:00:00Z",
		"+2026-06-01T12:00:00Z",
		"10000-01-01T00:00:00Z",
		"9999-12-31T23:59:59-00:01",
		"0000-01-01T00:00:00+00:01",
		"2026-W23-1",
		"today",
		"2026-06-01T12:00:00Z\n",
		"\x00\xff",
	}
	for _, in := range invalid {
		t.Run("invalid/"+in, func(t *testing.T) {
			b, err := ParseBound(in)
			if code(err) != CodeBoundInvalid {
				t.Fatalf("error = %v, want code %s", err, CodeBoundInvalid)
			}
			var e *Error
			if !errors.As(err, &e) || e.Value != in || e.Error() == "" {
				t.Errorf("error does not carry the value: %v", err)
			}
			if b.Valid() || b.IsZero() {
				t.Errorf("a refused value must be an invalid bound, got Valid=%v IsZero=%v", b.Valid(), b.IsZero())
			}
		})
	}
}

// Rule: an invalid bound never opens a window, whichever end it is on, and
// an absent or invalid as_of never matches (rule R3).
func TestInvalidValuesFailClosed(t *testing.T) {
	day := mustBound(t, "2026-06-01")
	bad, err := ParseBound("soon")
	if err == nil {
		t.Fatal("want an error")
	}
	cases := map[string]struct {
		w    Window
		asOf Bound
	}{
		"invalid from":        {Window{From: bad}, day},
		"invalid until":       {Window{Until: bad}, day},
		"invalid from, valid": {Window{From: bad, Until: day}, day},
		"absent as_of":        {Window{}, Bound{}},
		"invalid as_of":       {Window{}, bad},
	}
	for name, c := range cases {
		if c.w.ActiveOn(c.asOf) {
			t.Errorf("%s: active, want not active", name)
		}
	}
	if !(Window{}).ActiveOn(day) {
		t.Error("the zero Window must be active on a valid date")
	}
}

// Rule: ParseWindow reports both ends and leaves a failed end invalid. An
// end that was not written is open.
func TestParseWindow(t *testing.T) {
	w, err := ParseWindow(nil, nil)
	if err != nil || !w.From.IsZero() || !w.Until.IsZero() {
		t.Fatalf("absent fields must give open ends: %+v, %v", w, err)
	}
	w, err = ParseWindow(Text("nope"), Text("2026-13-40"))
	if err == nil {
		t.Fatal("want an error")
	}
	var joined interface{ Unwrap() []error }
	if !errors.As(err, &joined) || len(joined.Unwrap()) != 2 {
		t.Errorf("want both ends reported, got %v", err)
	}
	if w.From.Valid() || w.Until.Valid() || w.From.IsZero() || w.Until.IsZero() {
		t.Errorf("failed ends must be invalid: %+v", w)
	}
	w, err = ParseWindow(Text("2026-04-01"), Text("bad"))
	if code(err) != CodeBoundInvalid || !w.From.Valid() || w.Until.Valid() {
		t.Errorf("one bad end: %+v, %v", w, err)
	}
	w, err = ParseWindow(Text("2026-04-01"), nil)
	if err != nil || w.From.String() != "2026-04-01" || !w.Until.IsZero() {
		t.Errorf("one end written: %+v, %v", w, err)
	}
}

// Rule: root-level temporal defaults apply field by field (SPEC §4.22).
func TestWithDefaults(t *testing.T) {
	root := Window{From: mustBound(t, "2026-01-01"), Until: mustBound(t, "2026-12-31")}
	bad, _ := ParseBound("bad")

	unit := Window{Until: mustBound(t, "2026-06-30")}.WithDefaults(root)
	if unit.From != root.From || unit.Until.String() != "2026-06-30" {
		t.Errorf("unit until must win, from must come from the root: %+v", unit)
	}
	if got := (Window{}).WithDefaults(root); got != root {
		t.Errorf("an empty unit window takes both defaults: %+v", got)
	}
	// An invalid end is present: the default must not replace it.
	kept := Window{From: bad}.WithDefaults(root)
	if kept.From.Valid() || kept.ActiveOn(mustBound(t, "2026-06-01")) {
		t.Errorf("an invalid end must be kept and stay inactive: %+v", kept)
	}
}

// Rule: valid_until earlier than valid_from is an empty window.
func TestEmpty(t *testing.T) {
	cases := []struct {
		from, until string
		want        bool
	}{
		{"2026-06-10", "2026-06-01", true},
		{"2026-06-01", "2026-06-01", false},
		{"2026-06-01", "2026-06-10", false},
		{"2026-06-01T18:00:00Z", "2026-06-01T06:00:00Z", true},
		{"2026-06-01T18:00:00Z", "2026-06-01", false},
		{"2026-06-02", "2026-06-01T23:59:59Z", true},
		{"", "2026-06-01", false},
		{"2026-06-01", "", false},
		{"", "", false},
	}
	// In this table "" is an end that was not written.
	written := func(s string) Field {
		if s == "" {
			return nil
		}
		return Text(s)
	}
	for _, c := range cases {
		w, err := ParseWindow(written(c.from), written(c.until))
		if err != nil {
			t.Fatal(err)
		}
		if got := w.Empty(); got != c.want {
			t.Errorf("Empty(%q, %q) = %v, want %v", c.from, c.until, got, c.want)
		}
	}
}

// Rule: the clock is a parameter. Day turns it into the UTC day.
func TestDayAndInstantUseUTC(t *testing.T) {
	oslo := time.FixedZone("CEST", 2*60*60)
	// 00:30 on 2 June in Oslo is 22:30 on 1 June in UTC.
	now := time.Date(2026, 6, 2, 0, 30, 0, 0, oslo)
	if got := Day(now).String(); got != "2026-06-01" {
		t.Errorf("Day = %s, want 2026-06-01", got)
	}
	if got := Instant(now).String(); got != "2026-06-01T22:30:00Z" {
		t.Errorf("Instant = %s, want 2026-06-01T22:30:00Z", got)
	}
	if !Day(now).IsDate() || Instant(now).IsDate() {
		t.Error("Day must be a date and Instant must not")
	}
	w := Window{Until: mustBound(t, "2026-06-01")}
	if !w.ActiveOn(Day(now)) || !w.ActiveOn(Instant(now)) {
		t.Error("a window that ends on 2026-06-01 is active at 22:30 UTC that day")
	}
}

// Rule: String gives the value back in its canonical form.
func TestBoundString(t *testing.T) {
	bad, _ := ParseBound("bad")
	cases := map[string]Bound{
		"":                       {},
		"invalid":                bad,
		"2026-06-01":             mustBound(t, "2026-06-01"),
		"2026-06-01T10:00:00Z":   mustBound(t, "2026-06-01T12:00:00+02:00"),
		"2026-06-01T10:00:00.5Z": mustBound(t, "2026-06-01T10:00:00.500Z"),
	}
	for want, b := range cases {
		if got := b.String(); got != want {
			t.Errorf("String = %q, want %q", got, want)
		}
	}
}

// Rule: staleness fails closed on values that cannot be read, and an absent
// validated is never stale (SPEC §3.7).
func TestStaleEdges(t *testing.T) {
	day := mustBound(t, "2026-06-01")
	bad, _ := ParseBound("bad")
	if Stale(Bound{}, day, 0) {
		t.Error("absent validated must not be stale")
	}
	if Stale(Bound{}, bad, 0) {
		t.Error("absent validated must not be stale, whatever the evaluation date")
	}
	if !Stale(bad, day, 1000) {
		t.Error("invalid validated must be stale")
	}
	if !Stale(day, Bound{}, 1000) || !Stale(day, bad, 1000) {
		t.Error("an evaluation date that is absent or invalid must be stale")
	}
	if !Stale(day, day, -1) {
		t.Error("a negative max_age_days is stale on the day itself")
	}
	if _, ok := AgeDays(Bound{}, day); ok {
		t.Error("AgeDays of an absent validated must not be ok")
	}
}

// Rule: no input panics.
func FuzzParseBound(f *testing.F) {
	for _, s := range []string{"2026-06-01", "2026-06-01T12:00:00Z", "2026-06-01T12:00:00.123+02:00", "", "x", "9999-12-31T23:59:59.999999999-23:59"} {
		f.Add(s, s)
	}
	f.Fuzz(func(t *testing.T, a, b string) {
		w, werr := ParseWindow(Text(a), Text(b))
		if (werr == nil) != (w.From.Valid() && w.Until.Valid()) {
			t.Fatalf("ParseWindow(%q, %q): error %v, window %+v", a, b, werr, w)
		}
		asOf, err := ParseBound(b)
		if err == nil && !asOf.Valid() {
			t.Fatalf("no error and not valid: %q", b)
		}
		if err != nil && asOf.Valid() {
			t.Fatalf("error and valid: %q", b)
		}
		_ = w.ActiveOn(asOf)
		_ = w.Empty()
		_ = Stale(w.From, asOf, 1)
		if asOf.Valid() {
			// The canonical form parses back to the same bound.
			again, err := ParseBound(asOf.String())
			if err != nil || again != asOf {
				t.Fatalf("round trip of %q: %v, %v", b, again, err)
			}
		}
	})
}

func mustBound(t *testing.T, s string) Bound {
	t.Helper()
	b, err := ParseBound(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
