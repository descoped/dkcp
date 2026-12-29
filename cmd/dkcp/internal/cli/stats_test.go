package cli

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/cmd/dkcp/internal/usage"
)

// upstreamDir holds the recorded output of upstream's kcp stats and the
// events it was recorded from; see its README.md.
const upstreamDir = "../usage/testdata/upstream"

// legacyDir holds databases as upstream's writers create them.
const legacyDir = "../usage/testdata/legacy"

// runStats runs "dkcp stats" with a fixed clock.
func runStats(t *testing.T, now time.Time, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	app := New("test", strings.NewReader(""), &out, &errOut)
	cmd := newStatsCommand(func() time.Time { return now })
	app.commands[cmd.Name] = cmd
	code = app.Run(append([]string{"stats"}, args...))
	return code, out.String(), errOut.String()
}

// recorderDB writes the events of events.jsonl to a new database at path
// through the recorder.
func recorderDB(t *testing.T, path string) {
	t.Helper()
	f, err := os.Open(filepath.Join(upstreamDir, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	log, err := usage.Open(context.Background(), usage.Config{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		e, err := usage.ParseJSONLine(lines.Bytes())
		if err != nil {
			t.Fatalf("events.jsonl: %v", err)
		}
		if err := log.Record(context.Background(), e); err != nil {
			t.Fatal(err)
		}
	}
	if err := lines.Err(); err != nil {
		t.Fatal(err)
	}
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
}

// legacyDB builds a database at path from a file of testdata/legacy, in WAL
// mode as upstream's Java writers leave it.
func legacyDB(t *testing.T, path, name string) {
	t.Helper()
	ddl, err := os.ReadFile(filepath.Join(legacyDir, name))
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, stmt := range []string{"PRAGMA journal_mode = WAL", string(ddl)} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

// migratedDB is legacyDB after the recorder has opened it and added one
// event.
func migratedDB(t *testing.T, path, name string) {
	t.Helper()
	legacyDB(t, path, name)
	log, err := usage.Open(context.Background(), usage.Config{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	err = log.Record(context.Background(), usage.Event{
		Type: usage.GetUnit, Time: time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC), Project: "alpha",
		UnitID: "deploy-guide", TokenEstimate: usage.Int(1500), ManifestTokenTotal: usage.Int(9000),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
}

// interopDatabases are the databases the recorded upstream runs read, by
// the name used in cases.tsv.
var interopDatabases = map[string]func(t *testing.T, path string){
	"recorder":      recorderDB,
	"java":          func(t *testing.T, path string) { legacyDB(t, path, "kcp-mcp-java.sql") },
	"java-migrated": func(t *testing.T, path string) { migratedDB(t, path, "kcp-mcp-java.sql") },
	"dashboard":     func(t *testing.T, path string) { legacyDB(t, path, "kcp-dashboard.sql") },
}

// TestWriteInteropDatabases is the tool half of testdata/upstream/record.sh:
// with DKCP_INTEROP_HOMES set to a directory, it writes each database to
// <directory>/<name>/.kcp/usage.db, where upstream's kcp stats finds it when
// HOME is <directory>/<name>. It never runs otherwise.
func TestWriteInteropDatabases(t *testing.T) {
	root := os.Getenv("DKCP_INTEROP_HOMES")
	if root == "" {
		t.Skip("DKCP_INTEROP_HOMES is not set; this test only writes databases for record.sh")
	}
	for name, build := range interopDatabases {
		dir := filepath.Join(root, name, ".kcp")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		build(t, filepath.Join(dir, "usage.db"))
	}
}

type interopCase struct {
	name, database string
	// exact means dkcp prints upstream's bytes. Otherwise the two may differ
	// in the order among entries with equal counts.
	exact bool
	args  []string
}

func interopCases(t *testing.T) []interopCase {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(upstreamDir, "cases.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []interopCase
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 4 || (f[2] != "exact" && f[2] != "ties") {
			t.Fatalf("cases.tsv: %q is not name, database, exact|ties, arguments", line)
		}
		cases = append(cases, interopCase{name: f[0], database: f[1], exact: f[2] == "exact", args: strings.Fields(f[3])})
	}
	return cases
}

var ansi = regexp.MustCompile("\x1b\\[[0-9;]*m")

// withoutResult is what dkcp adds to upstream's output when a search had no
// result: one line of the text, or the last member of the JSON.
var withoutResult = regexp.MustCompile(`(?m)^  Without result:  [1-9][0-9]*\n|,\n  "searches_without_result": [1-9][0-9]*`)

// dkcp stats prints what upstream's kcp stats printed for the same database
// and the same flags: the JSON byte for byte, the text without its colours.
// The upstream output was recorded by testdata/upstream/record.sh; the clock
// of this test is the time of that recording.
//
// The number of searches without a result is an addition of dkcp. It is taken
// out before the comparison, see [withoutResult].
//
// One thing may differ, in the cases marked "ties": the order among units,
// queries or triggers with equal counts, and so which of them the limit of
// ten keeps. Upstream's queries have no second sort key, and its order
// changes with the indexes of the file. There the test checks what is
// defined: every number, the counts position by position, and that each
// entry upstream lists is in dkcp's full ranking with the same numbers.
func TestStatsMatchesRecordedUpstreamOutput(t *testing.T) {
	stamp, err := os.ReadFile(filepath.Join(upstreamDir, "recorded-at.txt"))
	if err != nil {
		t.Fatal(err)
	}
	now, err := time.Parse(time.RFC3339, strings.TrimSpace(string(stamp)))
	if err != nil {
		t.Fatal(err)
	}
	// Each database is built once, on first use, and read by several cases.
	root, paths := t.TempDir(), map[string]string{}
	for _, tc := range interopCases(t) {
		t.Run(tc.name, func(t *testing.T) {
			build, ok := interopDatabases[tc.database]
			if !ok {
				t.Fatalf("cases.tsv names an unknown database %q", tc.database)
			}
			path, ok := paths[tc.database]
			if !ok {
				path = filepath.Join(root, tc.database+".db")
				build(t, path)
				paths[tc.database] = path
			}
			recorded, err := os.ReadFile(filepath.Join(upstreamDir, tc.name+".stdout"))
			if err != nil {
				t.Fatal(err)
			}
			want := ansi.ReplaceAllString(string(recorded), "")

			code, got, errOut := runStats(t, now, append([]string{"--db", path}, tc.args...)...)
			if code != ExitOK || errOut != "" {
				t.Fatalf("code %d, stderr %q", code, errOut)
			}
			got = withoutResult.ReplaceAllString(got, "")
			switch {
			case got == want:
			case tc.exact:
				t.Errorf("dkcp stats %v differs from upstream.\n--- upstream\n%s--- dkcp\n%s", tc.args, want, got)
			default:
				sameUpToTies(t, now, path, tc.args, want, got)
			}
		})
	}
}

// sameUpToTies fails the test unless want (upstream) and got (dkcp) differ
// only in the order among entries with equal counts.
func sameUpToTies(t *testing.T, now time.Time, path string, args []string, want, got string) {
	t.Helper()
	// The flags of the case, to read the full ranking for the same period.
	fs := flag.NewFlagSet("case", flag.ContinueOnError)
	days := fs.Int("days", defaultStatsDays, "")
	project := fs.String("project", "", "")
	asJSON := fs.Bool("json", false, "")
	if err := fs.Parse(args); err != nil {
		t.Fatal(err)
	}
	period, refused := periodOf(now, *days, true, "")
	if refused != nil {
		t.Fatal(refused)
	}
	full, err := usage.ReadStats(context.Background(), path, usage.StatsQuery{Since: period.since, Project: *project, Limit: -1})
	if err != nil {
		t.Fatal(err)
	}

	if !*asJSON {
		// Every line upstream prints is a line dkcp prints for the full
		// ranking, and the two outputs have the same lines outside the lists.
		var all bytes.Buffer
		writeStatsText(terminal{w: &all}, period, full)
		allowed := map[string]bool{}
		for _, line := range strings.Split(all.String(), "\n") {
			allowed[line] = true
		}
		wantLines, gotLines := strings.Split(want, "\n"), strings.Split(got, "\n")
		if len(wantLines) != len(gotLines) {
			t.Fatalf("upstream prints %d lines, dkcp %d", len(wantLines), len(gotLines))
		}
		for i := range wantLines {
			if wantLines[i] == gotLines[i] {
				continue
			}
			listLine := strings.Contains(wantLines[i], " fetches") || strings.Contains(wantLines[i], "x \"")
			if !listLine || !allowed[wantLines[i]] {
				t.Errorf("line %d: upstream %q, dkcp %q", i+1, wantLines[i], gotLines[i])
			}
		}
		return
	}

	full.SearchesWithoutResult = 0
	var up, own statsJSON
	for _, d := range []struct {
		text string
		into *statsJSON
	}{{want, &up}, {got, &own}} {
		dec := json.NewDecoder(strings.NewReader(d.text))
		dec.DisallowUnknownFields()
		if err := dec.Decode(d.into); err != nil {
			t.Fatalf("not the stats JSON: %v", err)
		}
	}
	// Everything but the three ranked lists is equal.
	upRest, ownRest := up, own
	for _, s := range []*statsJSON{&upRest, &ownRest} {
		s.TopUnits, s.TopQueries, s.Grants.ByTrigger = nil, nil, nil
	}
	if !reflect.DeepEqual(upRest, ownRest) {
		t.Errorf("the numbers differ.\nupstream %+v\ndkcp     %+v", upRest, ownRest)
	}
	sameRanking(t, "top_units", up.TopUnits, own.TopUnits, full.TopUnits, func(u usage.UnitCount) int64 { return u.AccessCount })
	sameRanking(t, "top_queries", up.TopQueries, own.TopQueries, full.TopQueries, func(q usage.QueryCount) int64 { return q.Count })
	sameRanking(t, "by_trigger", up.Grants.ByTrigger, own.Grants.ByTrigger, full.Grants.ByTrigger, func(c usage.TriggerCount) int64 { return c.Count })
}

// sameRanking checks that two top lists agree wherever the ranking is
// defined: the same length, the same count at every position, and every
// entry of the upstream list present in the full ranking with its numbers.
func sameRanking[E comparable](t *testing.T, name string, upstream, own, full []E, count func(E) int64) {
	t.Helper()
	if len(upstream) != len(own) {
		t.Errorf("%s: upstream lists %d entries, dkcp %d", name, len(upstream), len(own))
		return
	}
	seen := map[E]bool{}
	for i, e := range upstream {
		if count(e) != count(own[i]) {
			t.Errorf("%s[%d]: upstream count %d, dkcp %d", name, i, count(e), count(own[i]))
		}
		if !slices.Contains(full, e) || seen[e] {
			t.Errorf("%s[%d]: upstream's entry %+v is not one entry of dkcp's full ranking", name, i, e)
		}
		seen[e] = true
	}
}

// The rounding of the short counts is JavaScript's, tie by tie.
// TestStatsCountsSearchesWithoutResult: the text and the JSON have the number, and neither has it when it is zero.
func TestStatsCountsSearchesWithoutResult(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.db")
	recorderDB(t, path)
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		project    string
		text, json bool
	}{{"beta", true, true}, {"epsilon", false, false}} {
		_, text, _ := runStats(t, now, "--db", path, "--project", tc.project)
		_, asJSON, _ := runStats(t, now, "--db", path, "--project", tc.project, "--json")
		if strings.Contains(text, "\n  Without result:  2\n") != tc.text || strings.Contains(text, "Without result") != tc.text {
			t.Errorf("%s: the text is\n%s", tc.project, text)
		}
		if strings.Contains(asJSON, `"searches_without_result": 2`) != tc.json || strings.Contains(asJSON, "searches_without_result") != tc.json {
			t.Errorf("%s: the JSON is\n%s", tc.project, asJSON)
		}
	}
}

func TestShortCount(t *testing.T) {
	cases := map[int64]string{
		0: "0", 999: "999", 1000: "1.0k", 1049: "1.0k", 1050: "1.1k", 1150: "1.1k", 1250: "1.3k",
		1949: "1.9k", 1950: "1.9k", 999_949: "999.9k", 999_950: "1000.0k", 999_999: "1000.0k",
		1_000_000: "1.0M", 2_437_500: "2.4M", 2_450_000: "2.5M", 2_350_000: "2.4M", 9_007_199_254_740_993: "9007199254.7M",
	}
	for n, want := range cases {
		if got := shortCount(n); got != want {
			t.Errorf("shortCount(%d) = %q, want %q", n, got, want)
		}
	}
}

// Padding counts UTF-16 code units, as upstream's padEnd does.
func TestPadding(t *testing.T) {
	if got := padEnd("blåbær-🫐", 12); got != "blåbær-🫐   " {
		t.Errorf("padEnd: %q", got)
	}
	if got := padStart("12345", 4); got != "12345" {
		t.Errorf("padStart: %q", got)
	}
}

func TestStatsPeriod(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	earlyClock := time.Date(100, 6, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name    string
		clock   time.Time // zero means now
		days    int
		daysSet bool
		since   string
		want    time.Time
		wantErr string
	}{
		{name: "default", days: 30, want: time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)},
		{name: "days", days: 7, daysSet: true, want: time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)},
		{name: "zero days", days: 0, daysSet: true, wantErr: "--days must be at least 1"},
		{name: "negative days", days: -3, daysSet: true, wantErr: "--days must be at least 1"},
		{name: "time", days: 30, since: "2026-12-01T08:00:00Z", want: time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)},
		{name: "time with offset", days: 30, since: "2026-12-01T08:00:00+02:00", want: time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC)},
		{name: "date", days: 30, since: "2026-12-01", want: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)},
		{name: "hours", days: 30, since: "36h", want: time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)},
		{name: "day age", days: 30, since: "7d", want: time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)},
		{name: "both", days: 7, daysSet: true, since: "7d", wantErr: "are mutually exclusive"},
		{name: "nonsense", days: 30, since: "yesterday", wantErr: "is not a time"},
		{name: "negative age", days: 30, since: "-5h", wantErr: "is not a time"},
		{name: "signed day age", days: 30, since: "+7d", wantErr: "is not a time"},

		// The longest age is what a time.Duration holds, 106751 days. One
		// day more would wrap around to a start in the future.
		{name: "longest day age", days: 30, since: "106751d", want: now.Add(-106751 * 24 * time.Hour)},
		{name: "day age one too many", days: 30, since: "106752d", wantErr: "exceeds the maximum of 106751 days"},
		{name: "day age that wraps to the future", days: 30, since: "200000d", wantErr: "exceeds the maximum of 106751 days"},
		{name: "day age beyond int64", days: 30, since: "99999999999999999999d", wantErr: "is not a time"},
		{name: "longest hour age", days: 30, since: "2562047h", want: now.Add(-2562047 * time.Hour)},
		{name: "hour age one too many", days: 30, since: "2562048h", wantErr: "is not a time"},
		{name: "longest days", days: 106751, daysSet: true, want: now.AddDate(0, 0, -106751)},
		{name: "days one too many", days: 106752, daysSet: true, wantErr: "exceeds the maximum of 106751 days"},
		{name: "days at the largest int", days: math.MaxInt, daysSet: true, wantErr: "exceeds the maximum of 106751 days"},

		// With a clock in an early year, an age that fits still lands before
		// the year 1, which the stored form of a timestamp cannot hold.
		{name: "day age before year 1", clock: earlyClock, days: 30, since: "106751d", wantErr: "starts before the year 1"},
		{name: "hour age before year 1", clock: earlyClock, days: 30, since: "2562047h", wantErr: "starts before the year 1"},
		{name: "days before year 1", clock: earlyClock, days: 106751, daysSet: true, wantErr: "starts before the year 1"},
		{name: "days inside the early years", clock: earlyClock, days: 365, daysSet: true, want: earlyClock.AddDate(0, 0, -365)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clock := now
			if !tc.clock.IsZero() {
				clock = tc.clock
			}
			got, err := periodOf(clock, tc.days, tc.daysSet, tc.since)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error %v, want one with %q", err, tc.wantErr)
				}
				if !strings.HasSuffix(err.Error(), "["+CodePeriodInvalid+"]") {
					t.Errorf("error %q does not end with its code", err)
				}
				return
			}
			if got.since.After(clock) || got.since.Year() < 1 {
				t.Errorf("since %v is not between the year 1 and the clock", got.since)
			}
			if err != nil {
				t.Fatal(err)
			}
			if !got.since.Equal(tc.want) {
				t.Errorf("since %v, want %v", got.since, tc.want)
			}
			if (got.days != 0) != (tc.since == "") {
				t.Errorf("days %d with --since %q", got.days, tc.since)
			}
		})
	}
}

// Without a database the command says so, exits 1 as upstream does, and
// creates nothing.
func TestStatsWithoutADatabase(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "kcp", "usage.db")
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	code, out, errOut := runStats(t, now, "--db", path)
	if code != ExitFindings || out != "" || !strings.Contains(errOut, "No usage data at "+path) {
		t.Errorf("text: code %d, stdout %q, stderr %q", code, out, errOut)
	}

	code, out, errOut = runStats(t, now, "--db", path, "--json")
	var got statsError
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("stdout %q: %v", out, err)
	}
	if code != ExitFindings || errOut != "" || got.Error != "no_data" || got.DBPath != path || got.Message == "" {
		t.Errorf("json: code %d, stdout %q, stderr %q", code, out, errOut)
	}
	if strings.Count(out, "\n") != 1 {
		t.Errorf("the error is not one line: %q", out)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("stats created %v", entries)
	}
}

// The database is found through KCP_USAGE_DB, then in the home directory;
// --db comes first.
func TestStatsDefaultPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // the home directory on Windows
	t.Setenv(usage.EnvPath, "")
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	_, _, errOut := runStats(t, now)
	if want := filepath.Join(home, ".kcp", "usage.db"); !strings.Contains(errOut, "No usage data at "+want) {
		t.Errorf("stderr %q, want the path %s", errOut, want)
	}

	fromEnv := filepath.Join(t.TempDir(), "elsewhere.db")
	t.Setenv(usage.EnvPath, fromEnv)
	if _, _, errOut = runStats(t, now); !strings.Contains(errOut, "No usage data at "+fromEnv) {
		t.Errorf("stderr %q, want the path %s", errOut, fromEnv)
	}

	fromFlag := filepath.Join(t.TempDir(), "flag.db")
	if _, _, errOut = runStats(t, now, "--db", fromFlag); !strings.Contains(errOut, "No usage data at "+fromFlag) {
		t.Errorf("stderr %q, want the path %s", errOut, fromFlag)
	}
}

// --since replaces period_days with since, and counts from that instant.
func TestStatsSince(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.db")
	recorderDB(t, path)
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	code, out, errOut := runStats(t, now, "--db", path, "--since", "2026-12-17T11:00:07Z", "--json")
	if code != ExitOK || errOut != "" {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	var got map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if _, has := got["period_days"]; has {
		t.Error("period_days is present with --since")
	}
	if string(got["since"]) != `"2026-12-17T11:00:07.000Z"` {
		t.Errorf("since %s", got["since"])
	}
	// From that instant: the six reads of project epsilon, the first of them
	// half a second later, and the search of the 20th. The search one second
	// earlier is out.
	if string(got["total_events"]) != "7" || string(got["total_searches"]) != "1" || string(got["total_gets"]) != "6" {
		t.Errorf("events %s, searches %s, gets %s", got["total_events"], got["total_searches"], got["total_gets"])
	}

	_, out, _ = runStats(t, now, "--db", path, "--since", "2026-12-16")
	if !strings.HasPrefix(out, "\nKCP Usage Statistics (since 2026-12-16T00:00:00.000Z)\n") {
		t.Errorf("text %q", out)
	}
}

// Bad arguments are usage errors, and a file that is not a database is
// reported with its code.
func TestStatsErrors(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	notDB := filepath.Join(t.TempDir(), "usage.db")
	if err := os.WriteFile(notDB, []byte(strings.Repeat("not a database\n", 200)), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"positional", []string{"extra"}, `unexpected argument "extra"`},
		{"zero days", []string{"--days", "0"}, "--days must be at least 1"},
		{"days and since", []string{"--days", "3", "--since", "1h"}, "are mutually exclusive"},
		{"bad since", []string{"--since", "soon"}, "is not a time"},
		{"since too long ago", []string{"--since", "200000d"}, "[stats_period_invalid]"},
		{"days too many", []string{"--days", "200000"}, "[stats_period_invalid]"},
		{"not a database", []string{"--db", notDB}, "[usage_database_unusable]"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, out, errOut := runStats(t, now, tc.args...)
			if code != ExitUsage || out != "" || !strings.Contains(errOut, tc.want) {
				t.Errorf("code %d, stdout %q, stderr %q", code, out, errOut)
			}
		})
	}
	t.Run("not a database, json", func(t *testing.T) {
		code, out, _ := runStats(t, now, "--db", notDB, "--json")
		var got statsError
		if err := json.Unmarshal([]byte(out), &got); err != nil || code != ExitUsage || got.Error != "usage_database_unusable" {
			t.Errorf("code %d, stdout %q, err %v", code, out, err)
		}
	})
}

// A stored query or unit id cannot send control characters to the terminal:
// the text output escapes them, and the JSON output is JSON.
func TestStatsTextEscapesControlCharacters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.db")
	log, err := usage.Open(context.Background(), usage.Config{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	when := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	for _, e := range []usage.Event{
		{Type: usage.Search, Time: when, Project: "p", Query: "red\x1b[31m alert\nsecond line\u0085"},
		{Type: usage.GetUnit, Time: when, Project: "p", UnitID: "unit\x07bell"},
	} {
		if err := log.Record(context.Background(), e); err != nil {
			t.Fatal(err)
		}
	}
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	_, out, _ := runStats(t, now, "--db", path)
	// Thirteen line ends are the report's own; the one in the query is escaped.
	if strings.ContainsAny(out, "\x1b\x07\u0085") || strings.Count(out, "\n") != 13 {
		t.Errorf("control characters in the text output: %q", out)
	}
	for _, want := range []string{`"red\x1b[31m alert\x0asecond line\x85"`, `unit\x07bell`} {
		if !strings.Contains(out, want) {
			t.Errorf("the text output lacks %s:\n%s", want, out)
		}
	}

	_, out, _ = runStats(t, now, "--db", path, "--json")
	var got statsJSON
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(out, "\x1b\x07") || got.TopQueries[0].Query != "red\x1b[31m alert\nsecond line\u0085" || got.TopUnits[0].UnitID != "unit\x07bell" {
		t.Errorf("JSON output %q", out)
	}
}

// A list that was cut is named: in the JSON by the key "truncated", which
// is absent otherwise, and in the text by a last line.
func TestStatsMarksWhatWasCut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		usage.SchemaSQL(),
		// 1001 projects, one more than a list holds.
		`WITH RECURSIVE seq(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM seq WHERE i < 1001)
		 INSERT INTO usage_events (timestamp, event_type, project, query)
		 SELECT '2026-12-20T10:00:00.000Z', 'search', printf('p%04d', i), 'q' FROM seq`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	code, out, errOut := runStats(t, now, "--db", path, "--json")
	if code != ExitOK || errOut != "" {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	var got statsJSON
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Projects) != usage.MaxListRows || len(got.Truncated) != 1 || got.Truncated[0] != usage.ListProjects {
		t.Errorf("%d projects, truncated %v", len(got.Projects), got.Truncated)
	}
	if !strings.Contains(out, "\"truncated\": [\n    \"projects\"\n  ]") {
		t.Errorf("the JSON does not end with the truncated list:\n%s", out[max(0, len(out)-200):])
	}

	_, out, _ = runStats(t, now, "--db", path)
	if want := "\nIncomplete: projects (more than 1000 entries, or a value longer than 4096 characters)\n\n"; !strings.HasSuffix(out, want) {
		t.Errorf("the text does not end with the note:\n%s", out[max(0, len(out)-300):])
	}

	// One project: nothing is cut, and the key is absent.
	_, out, _ = runStats(t, now, "--db", path, "--project", "p0001", "--json")
	if strings.Contains(out, "truncated") {
		t.Errorf("the JSON has a truncated key with nothing cut:\n%s", out)
	}
}
