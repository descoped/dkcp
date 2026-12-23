package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"math/big"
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
// output is the same lines without the terminal colours. Characters in
// stored values that act on a terminal are escaped in both, see [printable].
func newStatsCommand(now func() time.Time) *Command {
	return &Command{
		Name:    "stats",
		Summary: "Show usage statistics from the usage log (searches, units read, tokens saved).",
		Usage:   "[--db <path>] [--days <n> | --since <when>] [--project <name>] [--json]",
		Run: func(app *App, fs *flag.FlagSet, args []string) int {
			db := fs.String("db", "", "the usage database (default: $"+usage.EnvPath+", else ~/.kcp/usage.db)")
			days := fs.Int("days", defaultStatsDays, "count the events of the last `n` days")
			since := fs.String("since", "", "count the events since `when`: a time (2026-12-01T08:00:00Z), a date (2026-12-01, UTC) or an age (36h, 7d)")
			project := fs.String("project", "", "count the events of one project `name`")
			asJSON := fs.Bool("json", false, "print JSON")
			if ok, help := app.Parse(fs, args); !ok {
				if help {
					return ExitOK
				}
				return ExitUsage
			}
			if fs.NArg() > 0 {
				fmt.Fprintf(app.Stderr, "dkcp stats: unexpected argument %q\n", fs.Arg(0))
				return ExitUsage
			}
			daysSet := false
			fs.Visit(func(f *flag.Flag) { daysSet = daysSet || f.Name == "days" })

			period, err := periodOf(now(), *days, daysSet, *since)
			if err != nil {
				fmt.Fprintf(app.Stderr, "dkcp stats: %v\n", err)
				return ExitUsage
			}
			path := *db
			if path == "" {
				if path, err = usage.DefaultPath(); err != nil {
					fmt.Fprintf(app.Stderr, "dkcp stats: %v\n", err)
					return ExitUsage
				}
			}

			stats, err := usage.ReadStats(context.Background(), path, usage.StatsQuery{Since: period.since, Project: *project})
			if err != nil {
				return statsFailure(app, path, *asJSON, err)
			}
			if *asJSON {
				return writeStatsJSON(app, period, stats)
			}
			writeStatsText(app.Stdout, period, stats)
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

// codePeriodInvalid is the stable code of a --days or --since value that
// names no usable period. It is printed in brackets after the message.
const codePeriodInvalid = "stats_period_invalid"

// maxPeriodDays is the longest period in days. A time.Duration holds about
// 292 years; a larger day count would wrap around when it is multiplied
// out, and give a start in the future.
const maxPeriodDays = int(math.MaxInt64 / (24 * time.Hour))

// periodError is a refused --days or --since value.
func periodError(format string, a ...any) error {
	return fmt.Errorf(format+" ["+codePeriodInvalid+"]", a...)
}

func periodOf(now time.Time, days int, daysSet bool, since string) (statsPeriod, error) {
	if since == "" {
		if days < 1 {
			return statsPeriod{}, periodError("--days must be 1 or more, got %d", days)
		}
		if days > maxPeriodDays {
			return statsPeriod{}, periodError("--days %d is more than %d days", days, maxPeriodDays)
		}
		// Calendar days in the local time zone, as upstream counts them.
		start := now.AddDate(0, 0, -days)
		if err := checkStart(now, start); err != nil {
			return statsPeriod{}, periodError("--days %d %v", days, err)
		}
		return statsPeriod{since: start, days: days}, nil
	}
	if daysSet {
		return statsPeriod{}, periodError("--days and --since cannot be used together")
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
		return errors.New("starts after the present time")
	case start.UTC().Year() < 1:
		return errors.New("starts before the year 1")
	}
	return nil
}

// parseSince reads the value of --since: an RFC 3339 time, a date (midnight
// UTC, the zone of the stored timestamps), or an age such as 90m, 36h or 7d,
// where a day is 24 hours. An age is at most [maxPeriodDays] days.
func parseSince(now time.Time, s string) (time.Time, error) {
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
				return time.Time{}, periodError("--since %q is more than %d days", s, maxPeriodDays)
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

// statsFailure reports err. A missing database is a negative answer
// (ExitFindings, as upstream exits 1); anything else means the command could
// not run.
func statsFailure(app *App, path string, asJSON bool, err error) int {
	code, message, exit := string(usage.CodeOf(err)), err.Error(), ExitUsage
	if errors.Is(err, usage.ErrNoData) {
		message, exit = "No usage data found. Start a server with its usage log on to collect it.", ExitFindings
	}
	if asJSON {
		line, merr := marshalJSON(statsError{Error: code, DBPath: path, Message: message}, "")
		if merr != nil {
			fmt.Fprintf(app.Stderr, "dkcp stats: %v\n", merr)
			return ExitUsage
		}
		app.Stdout.Write(line)
		return exit
	}
	if exit == ExitFindings {
		fmt.Fprintf(app.Stderr, "No usage data at %s\n%s\n", path, message)
		return exit
	}
	fmt.Fprintf(app.Stderr, "dkcp stats: %s [%s]\n", message, code)
	return exit
}

// statsJSON is the --json output: upstream's keys in upstream's order. With
// --since, "since" takes the place of "period_days".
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
	text, err := marshalJSON(out, "  ")
	if err != nil {
		fmt.Fprintf(app.Stderr, "dkcp stats: %v\n", err)
		return ExitUsage
	}
	app.Stdout.Write(text)
	return ExitOK
}

// marshalJSON encodes v followed by a newline, without escaping <, > and &,
// which JavaScript's JSON.stringify leaves as they are. Characters that act
// on a terminal are written as JSON escapes, see [terminalSafeJSON].
func marshalJSON(v any, indent string) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", indent)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return terminalSafeJSON(buf.Bytes()), nil
}

func writeStatsText(w io.Writer, period statsPeriod, s usage.Stats) {
	label := "since " + usage.FormatTimestamp(period.since)
	if period.days == 1 {
		label = "last 1 day"
	} else if period.days > 1 {
		label = fmt.Sprintf("last %d days", period.days)
	}
	fmt.Fprintf(w, "\nKCP Usage Statistics (%s)\n\n", label)
	if s.TotalEvents == 0 && s.Grants.Requests == 0 {
		fmt.Fprint(w, "  No usage events in this period.\n\n")
		return
	}
	fmt.Fprintf(w, "  Queries served:  %d\n", s.TotalSearches)
	fmt.Fprintf(w, "  Units fetched:   %d\n", s.TotalGets)
	if s.TokensSaved > 0 {
		fmt.Fprintf(w, "  Tokens saved:    %s\n", shortCount(s.TokensSaved))
	} else {
		fmt.Fprint(w, "  Tokens saved:    N/A (add hints.token_estimate to knowledge.yaml)\n")
	}
	if len(s.Projects) > 1 {
		fmt.Fprintf(w, "  Projects:        %s\n", printable(strings.Join(s.Projects, ", ")))
	}
	if len(s.TopUnits) > 0 {
		fmt.Fprint(w, "\nTop Units\n")
		for _, u := range s.TopUnits {
			saved := ""
			if u.TokensSaved > 0 {
				saved = " (" + shortCount(u.TokensSaved) + " tokens saved)"
			}
			fmt.Fprintf(w, "  %s%s fetches%s\n", padEnd(printable(u.UnitID), 32), padStart(strconv.FormatInt(u.AccessCount, 10), 4), saved)
		}
	}
	if len(s.TopQueries) > 0 {
		fmt.Fprint(w, "\nTop Queries\n")
		for _, q := range s.TopQueries {
			fmt.Fprintf(w, "  %sx \"%s\"\n", padStart(strconv.FormatInt(q.Count, 10), 4), printable(q.Query))
		}
	}
	if len(s.Truncated) > 0 {
		fmt.Fprintf(w, "\nIncomplete: %s (more than %d entries, or a value longer than %d characters)\n",
			strings.Join(s.Truncated, ", "), usage.MaxListRows, usage.MaxValueChars)
	}
	fmt.Fprint(w, "\n")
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
