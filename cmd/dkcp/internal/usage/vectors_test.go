package usage

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// The proposed vectors of the usage log. They live with the other proposed
// vectors of the repository; this package is in the command's module, which
// `just conformance` does not reach, so `just check` runs them.
const vectorDir = "../../../../conformance/proposed/vectors/usage"

// The number of vectors in each file. A test that reads fewer has lost
// cases without failing; a new vector changes the number here.
const (
	wantTraceparentVectors      = 27
	wantTimestampFormatVectors  = 15
	wantTimestampCompareVectors = 18
	wantTieOrderVectors         = 13
)

func readVectors(t *testing.T, name string, into any) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(vectorDir, name))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, into); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}

// Rule: correlation_id holds a version-00 W3C traceparent in its exact form,
// or nothing (finding U3).
func TestConformanceTraceparentVectors(t *testing.T) {
	var file struct {
		Vectors []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
			Valid bool   `json:"valid"`
		} `json:"vectors"`
	}
	readVectors(t, "traceparent.json", &file)
	ran := 0
	for _, v := range file.Vectors {
		t.Run(v.Name, func(t *testing.T) {
			if got := ValidTraceparent(v.Value); got != v.Valid {
				t.Errorf("ValidTraceparent(%q) = %v, want %v", v.Value, got, v.Valid)
			}
			// The recorder stores a valid value and refuses the event of an
			// invalid one. The empty string is "no correlation id".
			err := Event{Type: Search, Project: "p", CorrelationID: v.Value}.validate()
			if stored := err == nil; stored != (v.Valid || v.Value == "") {
				t.Errorf("an event with correlation id %q: error %v", v.Value, err)
			}
		})
		ran++
	}
	if ran != wantTraceparentVectors {
		t.Fatalf("ran %d vectors, want %d", ran, wantTraceparentVectors)
	}
}

// Rule: a timestamp is stored in UTC with exactly three fractional digits,
// and the order of the stored texts is the order of the instants (finding
// U5).
func TestConformanceTimestampFormatVectors(t *testing.T) {
	var file struct {
		Vectors []struct {
			Name    string `json:"name"`
			Instant string `json:"instant"`
			Stored  string `json:"stored"`
		} `json:"vectors"`
	}
	readVectors(t, "timestamp-format.json", &file)
	ran := 0
	var prev time.Time
	var prevStored string
	for _, v := range file.Vectors {
		instant, err := time.Parse(time.RFC3339Nano, v.Instant)
		if err != nil {
			t.Fatalf("%s: %v", v.Name, err)
		}
		t.Run(v.Name, func(t *testing.T) {
			got := FormatTimestamp(instant)
			if got != v.Stored {
				t.Errorf("FormatTimestamp(%s) = %q, want %q", v.Instant, got, v.Stored)
			}
			if len(v.Stored) != len(TimestampLayout) {
				t.Errorf("%q has %d characters, want %d", v.Stored, len(v.Stored), len(TimestampLayout))
			}
			// The stored form reads back as the instant cut to its millisecond.
			back, err := time.Parse(time.RFC3339Nano, v.Stored)
			if err != nil || !back.Equal(instant.Truncate(time.Millisecond)) {
				t.Errorf("%q reads back as %v (%v), want %v", v.Stored, back, err, instant.Truncate(time.Millisecond))
			}
			if ran > 0 {
				if !instant.After(prev) {
					t.Fatalf("the vectors are not in ascending order of their instants at %s", v.Name)
				}
				sameMilli := instant.Truncate(time.Millisecond).Equal(prev.Truncate(time.Millisecond))
				if sameMilli && v.Stored != prevStored || !sameMilli && !(prevStored < v.Stored) {
					t.Errorf("text order is not time order: %q, then %q", prevStored, v.Stored)
				}
			}
		})
		prev, prevStored = instant, v.Stored
		ran++
	}
	if ran != wantTimestampFormatVectors {
		t.Fatalf("ran %d vectors, want %d", ran, wantTimestampFormatVectors)
	}
}

// Rule: a reader counts an event when its stored text is not less than the
// text of the start of the period, byte by byte. For the fixed form that is
// the comparison of the instants; for the other forms in use it is not, at
// the edge of the period (finding U5).
func TestConformanceTimestampCompareVectors(t *testing.T) {
	var file struct {
		Vectors []struct {
			Name     string `json:"name"`
			Stored   string `json:"stored"`
			Since    string `json:"since"`
			Counted  bool   `json:"counted"`
			InPeriod bool   `json:"in_period"`
		} `json:"vectors"`
	}
	readVectors(t, "timestamp-compare.json", &file)

	// The reader itself: a database with one event per vector, and ReadStats
	// with the vector's start.
	path := tempPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	db := rawDB(t, path)
	if _, err := db.Exec(SchemaSQL()); err != nil {
		t.Fatal(err)
	}
	for _, v := range file.Vectors {
		if _, err := db.Exec(`INSERT INTO usage_events (timestamp, event_type, project) VALUES (?, 'search', ?)`, v.Stored, v.Name); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	ran := 0
	for _, v := range file.Vectors {
		t.Run(v.Name, func(t *testing.T) {
			since, err := time.Parse(time.RFC3339Nano, v.Since)
			if err != nil {
				t.Fatal(err)
			}
			if FormatTimestamp(since) != v.Since {
				t.Fatalf("since %q is not in the fixed form", v.Since)
			}
			stored, err := time.Parse(time.RFC3339Nano, v.Stored)
			if err != nil {
				t.Fatal(err)
			}
			if got := !stored.Before(since); got != v.InPeriod {
				t.Errorf("in_period: the instants give %v, the vector says %v", got, v.InPeriod)
			}
			if got := v.Stored >= v.Since; got != v.Counted {
				t.Errorf("counted: the byte comparison gives %v, the vector says %v", got, v.Counted)
			}
			// A stored value in the fixed form is never counted wrongly.
			if FormatTimestamp(stored) == v.Stored && v.Counted != v.InPeriod {
				t.Errorf("a timestamp in the fixed form is counted %v and in the period %v", v.Counted, v.InPeriod)
			}
			got, err := ReadStats(context.Background(), path, StatsQuery{Since: since, Project: v.Name})
			if err != nil {
				t.Fatal(err)
			}
			if counted := got.TotalEvents == 1; counted != v.Counted {
				t.Errorf("ReadStats counted %d events, want counted = %v", got.TotalEvents, v.Counted)
			}
		})
		ran++
	}
	if ran != wantTimestampCompareVectors {
		t.Fatalf("ran %d vectors, want %d", ran, wantTimestampCompareVectors)
	}
}

// Rule: a list is in descending order of its counts, and among equal counts
// in ascending order of the key's bytes; a limit keeps the first entries of
// that order (finding U9).
func TestConformanceTieOrderVectors(t *testing.T) {
	var file struct {
		Vectors []struct {
			Name   string `json:"name"`
			Counts []struct {
				Key   string `json:"key"`
				Count int    `json:"count"`
			} `json:"counts"`
			Limit   int      `json:"limit"`
			Ranking []string `json:"ranking"`
		} `json:"vectors"`
	}
	readVectors(t, "tie-order.json", &file)
	ran := 0
	for _, v := range file.Vectors {
		t.Run(v.Name, func(t *testing.T) {
			if len(v.Ranking) != len(v.Counts) || v.Limit < 1 {
				t.Fatalf("the vector has %d counts, %d ranked keys and limit %d", len(v.Counts), len(v.Ranking), v.Limit)
			}
			// Every key occurs `count` times as a unit, as a query and as
			// the trigger of that many grant requests, written in the
			// vector's order.
			path := tempPath(t)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			db := rawDB(t, path)
			if _, err := db.Exec(SchemaSQL()); err != nil {
				t.Fatal(err)
			}
			grant := 0
			for _, c := range v.Counts {
				for i := 0; i < c.Count; i++ {
					grant++
					for _, stmt := range []struct {
						sql  string
						args []any
					}{
						{`INSERT INTO usage_events (timestamp, event_type, project, unit_id) VALUES ('2026-12-20T10:00:00.000Z', 'get_unit', 'p', ?)`, []any{c.Key}},
						{`INSERT INTO usage_events (timestamp, event_type, project, query) VALUES ('2026-12-20T10:00:00.000Z', 'search', 'p', ?)`, []any{c.Key}},
						{`INSERT INTO grant_request_events (id, timestamp, event_type, trigger) VALUES (?, '2026-12-20T10:00:00.000Z', 'created', ?)`, []any{grant, c.Key}},
					} {
						if _, err := db.Exec(stmt.sql, stmt.args...); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}

			got, err := ReadStats(context.Background(), path, StatsQuery{Since: at(1, 0), Limit: v.Limit})
			if err != nil {
				t.Fatal(err)
			}
			top := v.Ranking[:min(v.Limit, len(v.Ranking))]
			var units, queries, triggers []string
			for _, u := range got.TopUnits {
				units = append(units, u.UnitID)
			}
			for _, q := range got.TopQueries {
				queries = append(queries, q.Query)
			}
			for _, tr := range got.Grants.ByTrigger {
				triggers = append(triggers, tr.Trigger)
			}
			if !slices.Equal(units, top) {
				t.Errorf("top units %q, want %q", units, top)
			}
			if !slices.Equal(queries, top) {
				t.Errorf("top queries %q, want %q", queries, top)
			}
			if !slices.Equal(triggers, v.Ranking) {
				t.Errorf("triggers %q, want %q", triggers, v.Ranking)
			}
			if len(got.Truncated) != 0 {
				t.Errorf("truncated %v", got.Truncated)
			}
		})
		ran++
	}
	if ran != wantTieOrderVectors {
		t.Fatalf("ran %d vectors, want %d", ran, wantTieOrderVectors)
	}
}
