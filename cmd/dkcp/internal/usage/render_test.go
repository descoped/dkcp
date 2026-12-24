package usage

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

var (
	digestA = strings.Repeat("a", 64)
	digestB = strings.Repeat("b", 64)
)

func renderEvent() RenderEvent {
	return RenderEvent{
		SourcePath: "knowledge.yaml", SourceSHA256: digestA, Origin: "github.com/acme/handbook", Tier: "trusted", Pinned: true,
		RendererVersion: "dkcp-render 1", LintRules: "dkcp-imperative-1",
		FieldsIn: 10, FieldsRendered: 7, FieldsDropped: 1, FieldsQuarantined: 2,
		Quarantined: []QuarantinedField{{"units[0].intent", "imperative_mood", digestB}, {"units[1].intent", "imperative_mood", digestA}},
	}
}

func recordRenders(t *testing.T, path string, events ...RenderEvent) {
	t.Helper()
	l := openLog(t, Config{Path: path})
	for _, e := range events {
		if err := l.RecordRender(context.Background(), e); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
}

// TestRecordRender: every column has the value of the event, the time is that of the clock, and each quarantined
// field refers to its own render.
func TestRecordRender(t *testing.T) {
	path := tempPath(t)
	other := renderEvent()
	other.Origin, other.Pinned, other.Tier, other.Time = "", false, "unsigned", testTime.Add(time.Hour)
	other.Quarantined = []QuarantinedField{{"units[9].intent", "imperative_mood", digestB}}
	other.FieldsIn, other.FieldsQuarantined = 9, 1
	recordRenders(t, path, renderEvent(), other)

	db := rawDB(t, path)
	rows, err := db.Query(`SELECT timestamp, source_path, source_sha256, origin, tier, pinned, renderer_version, lint_rules,
		fields_in, fields_rendered, fields_dropped, fields_quarantined FROM render_events ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	type stored struct {
		time, path, digest string
		origin             sql.NullString
		tier               string
		pinned             int
		renderer, lint     string
		counts             [4]int
	}
	var got []stored
	for rows.Next() {
		var s stored
		if err := rows.Scan(&s.time, &s.path, &s.digest, &s.origin, &s.tier, &s.pinned, &s.renderer, &s.lint,
			&s.counts[0], &s.counts[1], &s.counts[2], &s.counts[3]); err != nil {
			t.Fatal(err)
		}
		got = append(got, s)
	}
	want := []stored{
		{"2026-12-23T09:15:30.123Z", "knowledge.yaml", digestA, sql.NullString{String: "github.com/acme/handbook", Valid: true}, "trusted", 1,
			"dkcp-render 1", "dkcp-imperative-1", [4]int{10, 7, 1, 2}},
		{"2026-12-23T10:15:30.123Z", "knowledge.yaml", digestA, sql.NullString{}, "unsigned", 0,
			"dkcp-render 1", "dkcp-imperative-1", [4]int{9, 7, 1, 1}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	for _, row := range []struct {
		id                   int
		path, reason, digest string
	}{{1, "units[0].intent", "imperative_mood", digestB}, {1, "units[1].intent", "imperative_mood", digestA}, {2, "units[9].intent", "imperative_mood", digestB}} {
		if n := count(t, db, `SELECT count(*) FROM quarantine_events WHERE render_event_id = ? AND field_path = ? AND reason = ? AND original_sha256 = ?`,
			row.id, row.path, row.reason, row.digest); n != 1 {
			t.Errorf("%+v: %d rows", row, n)
		}
	}
	if n := count(t, db, "SELECT count(*) FROM quarantine_events"); n != 3 {
		t.Errorf("%d quarantine rows, want 3", n)
	}
	if n := count(t, db, "SELECT count(*) FROM usage_events"); n != 0 {
		t.Errorf("a render is %d usage events", n)
	}
}

// TestRecordRenderBounds: a render with more quarantined fields than are stored keeps the full counter, and a long
// field path is cut at a character.
func TestRecordRenderBounds(t *testing.T) {
	path := tempPath(t)
	e := renderEvent()
	e.Quarantined = make([]QuarantinedField, MaxQuarantineRows+5)
	for i := range e.Quarantined {
		e.Quarantined[i] = QuarantinedField{"x" + strings.Repeat("é", 600), "imperative_mood", digestA}
	}
	e.FieldsQuarantined = int64(len(e.Quarantined))
	e.FieldsIn = e.FieldsRendered + e.FieldsDropped + e.FieldsQuarantined
	recordRenders(t, path, e)
	db := rawDB(t, path)
	if n := count(t, db, "SELECT count(*) FROM quarantine_events"); n != MaxQuarantineRows {
		t.Errorf("%d rows, want %d", n, MaxQuarantineRows)
	}
	if n := count(t, db, "SELECT fields_quarantined FROM render_events"); n != MaxQuarantineRows+5 {
		t.Errorf("the counter is %d", n)
	}
	if n := count(t, db, "SELECT max(length(CAST(field_path AS BLOB))) FROM quarantine_events"); n != maxFieldBytes-1 {
		t.Errorf("a path of %d bytes", n)
	}
}

// TestRecordRenderRefuses: an event that breaks a rule of the table is refused with its code and stores nothing.
func TestRecordRenderRefuses(t *testing.T) {
	path := tempPath(t)
	l := openLog(t, Config{Path: path})
	for name, change := range map[string]func(*RenderEvent){
		"no path":            func(e *RenderEvent) { e.SourcePath = "" },
		"a long path":        func(e *RenderEvent) { e.SourcePath = strings.Repeat("a", maxFieldBytes+1) },
		"a path not UTF-8":   func(e *RenderEvent) { e.SourcePath = "\xff" },
		"a long origin":      func(e *RenderEvent) { e.Origin = strings.Repeat("a", maxFieldBytes+1) },
		"a tier":             func(e *RenderEvent) { e.Tier = "best" },
		"no renderer":        func(e *RenderEvent) { e.RendererVersion = "" },
		"no lint rules":      func(e *RenderEvent) { e.LintRules = "" },
		"a short digest":     func(e *RenderEvent) { e.SourceSHA256 = "ab" },
		"an upper-case one":  func(e *RenderEvent) { e.SourceSHA256 = strings.Repeat("A", 64) },
		"a wrong sum":        func(e *RenderEvent) { e.FieldsIn++ },
		"a negative counter": func(e *RenderEvent) { e.FieldsRendered, e.FieldsIn = -1, 2 },
		"a wrong list":       func(e *RenderEvent) { e.Quarantined = e.Quarantined[:1] },
		"no field path":      func(e *RenderEvent) { e.Quarantined[0].Path = "" },
		"no reason":          func(e *RenderEvent) { e.Quarantined[0].Reason = "" },
		"a field's digest":   func(e *RenderEvent) { e.Quarantined[1].OriginalSHA256 = "the text itself" },
	} {
		e := renderEvent()
		change(&e)
		if err := l.RecordRender(context.Background(), e); !errors.Is(err, ErrEventInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if err := l.RecordRender(context.Background(), renderEvent()); !errors.Is(err, ErrClosed) {
		t.Errorf("after Close: %v", err)
	}
	if c := l.Counters(); c != (Counters{}) {
		t.Errorf("counters %+v", c)
	}
}

// TestARenderIsStoredWholeOrNotAtAll: when a quarantined field cannot be stored, the render is not either, and Close
// reports it.
func TestARenderIsStoredWholeOrNotAtAll(t *testing.T) {
	path := tempPath(t)
	recordRenders(t, path)
	if _, err := rawDB(t, path).Exec(`CREATE TRIGGER no BEFORE INSERT ON quarantine_events WHEN NEW.field_path = 'units[1].intent'
		BEGIN SELECT RAISE(ABORT, 'no'); END`); err != nil {
		t.Fatal(err)
	}
	l := openLog(t, Config{Path: path})
	if err := l.RecordRender(context.Background(), renderEvent()); err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); CodeOf(err) != CodeDatabaseUnusable {
		t.Errorf("Close: %v", err)
	}
	if n := count(t, rawDB(t, path), "SELECT (SELECT count(*) FROM render_events) + (SELECT count(*) FROM quarantine_events)"); n != 0 {
		t.Errorf("%d rows of a render that failed", n)
	}
}

// TestStatsCountsRenders: the renders of the period, whatever the project, and nothing for a period or a file
// without one.
func TestStatsCountsRenders(t *testing.T) {
	path := tempPath(t)
	failed, old := renderEvent(), renderEvent()
	failed.Tier, failed.Quarantined = "failed", nil
	failed.FieldsIn, failed.FieldsRendered, failed.FieldsDropped, failed.FieldsQuarantined = 0, 0, 0, 0
	old.Time = testTime.Add(-48 * time.Hour)
	recordRenders(t, path, old, renderEvent(), failed)
	stats := func(path string, since time.Time) *RenderStats {
		t.Helper()
		s, err := ReadStats(context.Background(), path, StatsQuery{Since: since, Project: "another"})
		if err != nil {
			t.Fatal(err)
		}
		return s.Renders
	}
	if got := stats(path, testTime.Add(-time.Hour)); got == nil || *got != (RenderStats{Total: 2, Failed: 1, FieldsQuarantined: 2}) {
		t.Errorf("got %+v", got)
	}
	if got := stats(path, testTime.Add(time.Hour)); got != nil {
		t.Errorf("no render in the period: %+v", got)
	}
	legacy := tempPath(t)
	buildLegacy(t, legacy, "kcp-dashboard.sql")
	if got := stats(legacy, time.Time{}); got != nil {
		t.Errorf("no table: %+v", got)
	}
}
