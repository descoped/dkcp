package usage

import (
	"errors"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

const validTraceparent = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"

// Record refuses an event that the schema could not hold, each with the
// code usage_event_invalid.
func TestInvalidEventsAreRefused(t *testing.T) {
	long := strings.Repeat("x", maxFieldBytes+1)
	cases := []struct {
		name  string
		event Event
		want  string
	}{
		{"no type", Event{Project: "p"}, "unknown event type"},
		{"unknown type", Event{Type: "fetch", Project: "p"}, "unknown event type"},
		{"no project", Event{Type: Search}, "project is empty"},
		{"long project", Event{Type: Search, Project: long}, "project is longer"},
		{"long unit id", Event{Type: GetUnit, Project: "p", UnitID: long}, "unit_id is longer"},
		{"long session id", Event{Type: Search, Project: "p", SessionID: long}, "session_id is longer"},
		{"query not UTF-8", Event{Type: Search, Project: "p", Query: "a\xffb"}, "query is not valid UTF-8"},
		{"unit id not UTF-8", Event{Type: GetUnit, Project: "p", UnitID: "a\xffb"}, "unit_id is not valid UTF-8"},
		{"negative result count", Event{Type: Search, Project: "p", ResultCount: Int(-1)}, "result_count is negative"},
		{"negative estimate", Event{Type: GetUnit, Project: "p", TokenEstimate: Int(-1)}, "token_estimate is negative"},
		{"negative total", Event{Type: GetUnit, Project: "p", ManifestTokenTotal: Int(-1)}, "manifest_token_total is negative"},
		{"bad correlation id", Event{Type: Search, Project: "p", CorrelationID: "trace-1"}, "not a W3C traceparent"},
	}
	l := openLog(t, Config{Path: tempPath(t)})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := l.Record(t.Context(), tc.event)
			if !errors.Is(err, ErrEventInvalid) || CodeOf(err) != CodeEventInvalid || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %v, want %s with %q", err, CodeEventInvalid, tc.want)
			}
		})
	}
	if c := l.Counters(); c != (Counters{}) {
		t.Errorf("refused events were counted: %+v", c)
	}
}

func TestValidTraceparent(t *testing.T) {
	cases := map[string]bool{
		validTraceparent: true,
		"00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-00": true,
		"": false,
		"01-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01":  false, // another version
		"00-4BF92F3577B34DA6A3CE929D0E0E4736-00f067aa0ba902b7-01":  false, // upper case
		"00-00000000000000000000000000000000-00f067aa0ba902b7-01":  false, // zero trace id
		"00-4bf92f3577b34da6a3ce929d0e0e4736-0000000000000000-01":  false, // zero parent id
		"00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-0g":  false,
		"00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-011": false,
		"00_4bf92f3577b34da6a3ce929d0e0e4736_00f067aa0ba902b7_01":  false,
	}
	for s, want := range cases {
		if got := ValidTraceparent(s); got != want {
			t.Errorf("ValidTraceparent(%q) = %v, want %v", s, got, want)
		}
	}
}

// Timestamps have one width, so sorting the strings sorts the times. The
// forms upstream's writers produce do not have this property.
func TestTimestampOrderIsTimeOrder(t *testing.T) {
	base := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	times := []time.Time{
		base, base.Add(time.Millisecond), base.Add(500 * time.Millisecond), base.Add(999 * time.Millisecond),
		base.Add(time.Second), base.Add(time.Minute), base.Add(-time.Millisecond),
		base.In(time.FixedZone("CET", 3600)).Add(2 * time.Second),
	}
	var stamps []string
	for _, tm := range times {
		s := FormatTimestamp(tm)
		if len(s) != len(TimestampLayout) || !strings.HasSuffix(s, "Z") {
			t.Fatalf("timestamp %q is not %d characters ending in Z", s, len(TimestampLayout))
		}
		stamps = append(stamps, s)
	}
	sort.Strings(stamps)
	slices.SortFunc(times, func(a, b time.Time) int { return a.Compare(b) })
	for i, tm := range times {
		if stamps[i] != FormatTimestamp(tm) {
			t.Errorf("position %d: string order gives %s, time order %s", i, stamps[i], FormatTimestamp(tm))
		}
	}
	// The same instant in the whole-second form sorts after a later one
	// with a fraction: "Z" is greater than ".".
	wholeSecond, withFraction := "2026-12-23T10:00:00Z", "2026-12-23T10:00:00.500Z"
	if wholeSecond < withFraction {
		t.Error("the example of the anomaly no longer holds")
	}
}

// An event survives the JSON Lines form, and every key is present in it.
func TestJSONLineRoundTrip(t *testing.T) {
	events := []Event{
		{Type: Search, Time: testTime, Project: "alpha", Query: `how <do> I "deploy" & why?`, ResultCount: Int(0), ManifestTokenTotal: Int(9000)},
		{Type: GetUnit, Time: testTime, Project: "alpha", UnitID: "deploy-guide", TokenEstimate: Int(1500),
			ManifestTokenTotal: Int(9000), CorrelationID: validTraceparent, SessionID: "s-1"},
		{Type: Filter, Time: testTime, Project: "alpha", UnitID: "git-log"},
	}
	keys := []string{`"kind":"usage"`, `"timestamp":"2026-12-23T09:15:30.123Z"`, `"event_type":`, `"project":`, `"query":`,
		`"unit_id":`, `"result_count":`, `"token_estimate":`, `"manifest_token_total":`, `"correlation_id":`, `"session_id":`}
	for _, e := range events {
		line, err := JSONLine(e)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(line), "\n") {
			t.Errorf("the line contains a newline: %s", line)
		}
		for _, k := range keys {
			if !strings.Contains(string(line), k) {
				t.Errorf("%s lacks %s", line, k)
			}
		}
		back, err := ParseJSONLine(line)
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		again, err := JSONLine(back)
		if err != nil || string(again) != string(line) {
			t.Errorf("round trip changed the line:\n%s\n%s (%v)", line, again, err)
		}
	}
	if _, err := JSONLine(Event{Type: Search, Project: "p"}); CodeOf(err) != CodeEventInvalid {
		t.Errorf("an event without a time: %v", err)
	}
}

func TestParseJSONLineRefusals(t *testing.T) {
	const ok = `{"kind":"usage","timestamp":"2026-12-23T09:15:30.123Z","event_type":"search","project":"p","query":null,"unit_id":null,"result_count":null,"token_estimate":null,"manifest_token_total":null,"correlation_id":null,"session_id":null}`
	if _, err := ParseJSONLine([]byte(ok)); err != nil {
		t.Fatalf("the valid line is refused: %v", err)
	}
	// The timestamp forms of upstream's writers are read too.
	for _, stamp := range []string{"2026-12-23T09:15:30Z", "2026-12-23T09:15:30.5Z", "2026-12-23T09:15:30.123456Z", "2026-12-23T09:15:30.123456789Z"} {
		e, err := ParseJSONLine([]byte(strings.Replace(ok, "2026-12-23T09:15:30.123Z", stamp, 1)))
		if err != nil || e.Time.Year() != 2026 {
			t.Errorf("timestamp %s: %v", stamp, err)
		}
	}
	cases := map[string]string{
		"not JSON":       `{"kind":`,
		"another kind":   strings.Replace(ok, `"usage"`, `"render"`, 1),
		"unknown key":    strings.Replace(ok, `"session_id":null`, `"session_id":null,"extra":1`, 1),
		"unknown type":   strings.Replace(ok, `"search"`, `"fetch"`, 1),
		"local time":     strings.Replace(ok, "30.123Z", "30.123+01:00", 1),
		"no time":        strings.Replace(ok, "2026-12-23T09:15:30.123Z", "", 1),
		"two values":     ok + ok,
		"negative count": strings.Replace(ok, `"result_count":null`, `"result_count":-1`, 1),
	}
	for name, line := range cases {
		if _, err := ParseJSONLine([]byte(line)); CodeOf(err) != CodeEventInvalid {
			t.Errorf("%s: error %v, want code %s", name, err, CodeEventInvalid)
		}
	}
}

func TestTruncateQuery(t *testing.T) {
	cases := []struct {
		in    string
		limit int
		want  string
	}{
		{"short", 10, "short"},
		{"exactly10!", 10, "exactly10!"},
		{"abcdefghijk", 10, "abcdefghij"},
		{"abcdefghiøk", 10, "abcdefghi"}, // ø is two bytes and straddles the limit
		{"🫐🫐🫐", 5, "🫐"},                  // four bytes each
		{"🫐", 3, ""},
	}
	for _, tc := range cases {
		if got := truncateQuery(tc.in, tc.limit); got != tc.want {
			t.Errorf("truncateQuery(%q, %d) = %q, want %q", tc.in, tc.limit, got, tc.want)
		}
	}
}

// The error codes are part of the contract; a rename breaks callers.
func TestErrorCodesAreStable(t *testing.T) {
	want := map[Code]string{
		CodeNoData: "no_data", CodeConfigInvalid: "usage_config_invalid", CodeSchemaNewer: "usage_schema_newer",
		CodeSchemaMismatch: "usage_schema_mismatch", CodeDatabaseUnusable: "usage_database_unusable",
		CodeEventInvalid: "usage_event_invalid", CodeQueueFull: "usage_queue_full", CodeClosed: "usage_closed",
		CodeDatabaseBusy: "usage_database_busy", CodeCancelled: "usage_cancelled",
	}
	for code, text := range want {
		if string(code) != text {
			t.Errorf("code %q, want %q", code, text)
		}
	}
	for _, err := range []*Error{ErrNoData, ErrSchemaNewer, ErrQueueFull, ErrClosed, ErrEventInvalid} {
		if CodeOf(err) != err.Code || !strings.HasPrefix(err.Error(), "usage: ") {
			t.Errorf("sentinel %v", err)
		}
	}
	if CodeOf(errors.New("other")) != "" {
		t.Error("a foreign error has a code")
	}
}
