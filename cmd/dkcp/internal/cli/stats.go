package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"math"
	"math/big"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/descoped/dkcp/cmd/dkcp/internal/usage"
)

// defaultStatsDays is the period when neither --days nor --since is given,
// as in upstream's kcp stats.
const defaultStatsDays = 30

func statsCommand() *Command { return newStatsCommand(time.Now) }

// newStatsCommand returns the stats command with its clock, so that a test
// can fix "now".
//
// The command reports what upstream's kcp stats reports, from the same
// database: with --days its --json output is the same text, and its plain
// output is the same lines without the terminal colours. Two facts are
// additions of dkcp, printed only if they are not zero: the renders and the
// searches without a result. Characters in stored values that act on a terminal
// are escaped in both, see [printable].
func newStatsCommand(now func() time.Time) *Command {
	const statsHelp = `Reports statistics from the local usage database, which "dkcp mcp" and "dkcp render"
write if the usage log is enabled. The command is read-only. Renders and searches
without a result are listed only if there are any. Renders have no project, so
--project does not filter them.

If the usage database does not exist, no usage was recorded: the exit code is 1
(no_data). If it cannot be read or is not a usage database, or if --days or --since
is invalid, the exit code is 2.

With --json, an error is an object with "error" (the code) and "message", and
"db_path" for an error of the database.

`
	return &Command{
		Name:    "stats",
		Summary: "Report local usage statistics (queries, fetched units, saved tokens).",
		Usage:   "[--db <path>] [--days <n> | --since <when>] [--project <name>] [--json]",
		Run: func(app *App, fs *flag.FlagSet, args []string) int {
			db := fs.String("db", "", "usage database (default: $"+usage.EnvPath+", or ~/.kcp/usage.db)")
			days := fs.Int("days", defaultStatsDays, "report the last `n` days")
			since := fs.String("since", "", "start of the period: `when` is a time (2026-12-01T08:00:00Z), a date (2026-12-01, UTC) or an age (36h, 7d)")
			project := fs.String("project", "", "report only the project with this `name`")
			asJSON := fs.Bool("json", false, "print JSON")
			withHelp(fs, statsHelp+exitCodesHelp(
				"the statistics were printed, also for a period without events",
				"the usage database does not exist (no_data)"))
			positional, exit, stop := app.parseInterleaved(fs, args)
			if stop {
				return exit
			}
			fail := func(r *refusal) int { return app.fail("stats", *asJSON, r) }
			if len(positional) > 0 {
				return fail(refuse(ExitUsage, CodeUsage, "unexpected argument %q", positional[0]))
			}
			daysSet := false
			fs.Visit(func(f *flag.Flag) { daysSet = daysSet || f.Name == "days" })

			period, r := periodOf(now(), *days, daysSet, *since)
			if r != nil {
				return fail(r)
			}
			path := *db
			if path == "" {
				var err error
				if path, err = usage.DefaultPath(); err != nil {
					return fail(refuse(ExitUsage, CodeUsage, "%v; set the usage database with --db", err))
				}
			}
			// A database that does not exist is an answer: nothing has been
			// recorded. A symbolic link to nothing is not that: a database
			// was set up there and cannot be read.
			if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
				if _, err := os.Stat(path); err != nil {
					return fail(refuse(ExitUsage, CodeFileUnreadable, "%s is a symbolic link to a file that cannot be read", path))
				}
			}

			stats, err := usage.ReadStats(context.Background(), path, usage.StatsQuery{Since: period.since, Project: *project})
			if err != nil {
				return statsFailure(app, path, *asJSON, err)
			}
			if *asJSON {
				return writeStatsJSON(app, period, stats)
			}
			writeStatsText(app.out(), period, stats)
			return ExitOK
		},
	}
}

// statsPeriod is the reporting period: its start, and how it was asked for.
type statsPeriod struct {
	since time.Time
	// days is the --days value; zero when the period came from --since.
	days int
}

// maxPeriodDays is the longest period in days. A time.Duration holds about
// 292 years; a larger day count would wrap around when it is multiplied
// out, and give a start in the future.
const maxPeriodDays = int(math.MaxInt64 / (24 * time.Hour))

// periodError is a refused --days or --since value.
func periodError(format string, a ...any) *refusal {
	return refuse(ExitUsage, CodePeriodInvalid, format, a...)
}

func periodOf(now time.Time, days int, daysSet bool, since string) (statsPeriod, *refusal) {
	if since == "" {
		if days < 1 {
			return statsPeriod{}, periodError("--days must be at least 1, got %d", days)
		}
		if days > maxPeriodDays {
			return statsPeriod{}, periodError("--days %d exceeds the maximum of %d days", days, maxPeriodDays)
		}
		// Calendar days in the local time zone, as upstream counts them.
		start := now.AddDate(0, 0, -days)
		if err := checkStart(now, start); err != nil {
			return statsPeriod{}, periodError("--days %d %v", days, err)
		}
		return statsPeriod{since: start, days: days}, nil
	}
	if daysSet {
		return statsPeriod{}, periodError("--days and --since are mutually exclusive")
	}
	t, err := parseSince(now, since)
	if err != nil {
		return statsPeriod{}, err
	}
	return statsPeriod{since: t}, nil
}

// checkStart refuses a start computed from an age that is not a time between
// year 1 and now: the sign that the arithmetic left the range of time.Time,
// or that the stored form of the timestamp could not hold it.
func checkStart(now, start time.Time) error {
	switch {
	case start.After(now):
		return errors.New("starts after the current time")
	case start.UTC().Year() < 1:
		return errors.New("starts before the year 1")
	}
	return nil
}

// parseSince reads the value of --since: an RFC 3339 time, a date (midnight
// UTC, the zone of the stored timestamps), or an age such as 90m, 36h or 7d,
// where a day is 24 hours. An age is at most [maxPeriodDays] days.
func parseSince(now time.Time, s string) (time.Time, *refusal) {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, nil
	}
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		return t, nil
	}
	age, isAge := time.Duration(0), false
	if n, ok := strings.CutSuffix(s, "d"); ok {
		// Digits only: Atoi would also take a sign.
		if d, err := strconv.Atoi(n); err == nil && d >= 0 && !strings.ContainsAny(n, "+-") {
			if d > maxPeriodDays {
				return time.Time{}, periodError("--since %q exceeds the maximum of %d days", s, maxPeriodDays)
			}
			age, isAge = time.Duration(d)*24*time.Hour, true
		}
	}
	if !isAge {
		// ParseDuration refuses a value that does not fit a time.Duration.
		if d, err := time.ParseDuration(s); err == nil && d >= 0 {
			age, isAge = d, true
		}
	}
	if !isAge {
		return time.Time{}, periodError("--since %q is not a time (2026-12-01T08:00:00Z), a date (2026-12-01) or an age (36h, 7d)", s)
	}
	start := now.Add(-age)
	if err := checkStart(now, start); err != nil {
		return time.Time{}, periodError("--since %q %v", s, err)
	}
	return start, nil
}

// statsError is the JSON printed when there is nothing to report. Its keys
// are upstream's.
type statsError struct {
	Error   string `json:"error"`
	DBPath  string `json:"db_path"`
	Message string `json:"message"`
}

// statsFailure reports why there are no statistics. A database that does
// not exist is the answer "nothing has been recorded" (ExitFindings, as
// upstream exits 1); anything else means the command could not run. With
// --json the report is one line on standard output with upstream's keys.
func statsFailure(app *App, path string, asJSON bool, err error) int {
	code, message, exit := string(usage.CodeOf(err)), err.Error(), ExitUsage
	text := message
	if errors.Is(err, usage.ErrNoData) || code == string(usage.CodeNoData) {
		message, exit = "No usage data found. Run \"dkcp mcp\" with --usage-log to collect it.", ExitFindings
		text = "No usage data at " + path + ". Run \"dkcp mcp\" with --usage-log to collect it."
	}
	if code == "" {
		code = string(usage.CodeDatabaseUnusable)
	}
	if asJSON {
		if app.writeJSON(statsError{Error: code, DBPath: path, Message: message}, "") == nil {
			return exit
		}
	}
	return app.fail("stats", false, refuse(exit, code, "%s", text))
}

// statsJSON is the --json output: upstream's keys in upstream's order. With
// --since, "since" replaces "period_days".
type statsJSON struct {
	PeriodDays *int   `json:"period_days,omitempty"`
	Since      string `json:"since,omitempty"`
	usage.Stats
}

func writeStatsJSON(app *App, period statsPeriod, stats usage.Stats) int {
	out := statsJSON{Stats: stats}
	if period.days > 0 {
		out.PeriodDays = &period.days
	} else {
		out.Since = usage.FormatTimestamp(period.since)
	}
	if err := app.writeJSON(out, "  "); err != nil {
		return app.fail("stats", false, refuse(ExitUsage, CodeWriteFailed, "%v", err))
	}
	return ExitOK
}

// writeStatsText prints the statistics as upstream's kcp stats does, without
// the colours.
func writeStatsText(t terminal, period statsPeriod, s usage.Stats) {
	label := "since " + usage.FormatTimestamp(period.since)
	if period.days == 1 {
		label = "last 1 day"
	} else if period.days > 1 {
		label = fmt.Sprintf("last %d days", period.days)
	}
	t.printf("\nKCP Usage Statistics (%s)\n\n", label)
	if s.TotalEvents == 0 && s.Grants.Requests == 0 && s.Renders == nil {
		t.printf("  No usage events in this period.\n\n")
		return
	}
	t.printf("  Queries served:  %d\n", s.TotalSearches)
	if s.SearchesWithoutResult > 0 {
		t.printf("  Without result:  %d\n", s.SearchesWithoutResult)
	}
	t.printf("  Units fetched:   %d\n", s.TotalGets)
	if s.TokensSaved > 0 {
		t.printf("  Tokens saved:    %s\n", shortCount(s.TokensSaved))
	} else {
		t.printf("  Tokens saved:    N/A (add hints.token_estimate to knowledge.yaml)\n")
	}
	if r := s.Renders; r != nil {
		t.printf("  Renders:         %d (%d refused, %s held back)\n", r.Total, r.Failed, plural(int(r.FieldsQuarantined), "field"))
	}
	if len(s.Projects) > 1 {
		t.printf("  Projects:        %s\n", printable(strings.Join(s.Projects, ", ")))
	}
	if len(s.TopUnits) > 0 {
		t.printf("\nTop Units\n")
		for _, u := range s.TopUnits {
			saved := ""
			if u.TokensSaved > 0 {
				saved = " (" + shortCount(u.TokensSaved) + " tokens saved)"
			}
			t.printf("  %s%s fetches%s\n", padEnd(printable(u.UnitID), 32), padStart(strconv.FormatInt(u.AccessCount, 10), 4), saved)
		}
	}
	if len(s.TopQueries) > 0 {
		t.printf("\nTop Queries\n")
		for _, q := range s.TopQueries {
			t.printf("  %sx \"%s\"\n", padStart(strconv.FormatInt(q.Count, 10), 4), printable(q.Query))
		}
	}
	if len(s.Truncated) > 0 {
		t.printf("\nIncomplete: %s (more than %d entries, or a value longer than %d characters)\n",
			strings.Join(s.Truncated, ", "), usage.MaxListRows, usage.MaxValueChars)
	}
	t.printf("\n")
}

// shortCount prints n as upstream does: 1234 as "1.2k", 2300000 as "2.3M",
// below a thousand as it is. The rounding is JavaScript's toFixed(1): the
// nearest tenth of the floating-point quotient, and the larger tenth when two
// are equally near. So 1150 prints as "1.1k", because 1150/1000 as a double
// is slightly below 1.15, and 1250 prints as "1.3k".
func shortCount(n int64) string {
	switch {
	case n >= 1_000_000:
		return fixed1(float64(n)/1_000_000) + "M"
	case n >= 1_000:
		return fixed1(float64(n)/1_000) + "k"
	default:
		return strconv.FormatInt(n, 10)
	}
}

// fixed1 formats a non-negative x with one fractional digit: floor(10x + ½)
// computed exactly on the value the double holds.
func fixed1(x float64) string {
	f := new(big.Float).SetPrec(128).SetFloat64(x)
	f.Mul(f, big.NewFloat(10))
	f.Add(f, big.NewFloat(0.5))
	tenths, _ := f.Int(nil)
	whole, frac := new(big.Int).QuoRem(tenths, big.NewInt(10), new(big.Int))
	return whole.String() + "." + frac.String()
}

// padEnd and padStart pad with spaces to a width counted in UTF-16 code
// units, as JavaScript's String.prototype.padEnd and padStart count.
func padEnd(s string, width int) string {
	return s + strings.Repeat(" ", max(0, width-utf16Len(s)))
}

func padStart(s string, width int) string {
	return strings.Repeat(" ", max(0, width-utf16Len(s))) + s
}

func utf16Len(s string) int {
	return len(utf16.Encode([]rune(s)))
}
