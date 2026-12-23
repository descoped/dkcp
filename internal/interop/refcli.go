package interop

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// CLI is the reference TypeScript command-line tool: npm package @cantara.no/kcp, binary kcp.
type CLI struct {
	env Env
}

// NewCLI returns the subject for the kcp tool built under env.Work.
func NewCLI(env Env) *CLI { return &CLI{env: env} }

// Name implements Subject.
func (*CLI) Name() string { return "kcp-cli" }

func (c *CLI) script() string {
	return filepath.Join(c.env.Work, "ref", "cli", "dist", "cli.js")
}

var cliBanner = regexp.MustCompile(`(?m)^KCP Developer CLI — v(\S+)$`)

// Version implements Subject. The tool has no version command; its usage text names the version.
func (c *CLI) Version(ctx context.Context) (string, error) {
	raw, err := c.env.run(ctx, "node", c.script(), "--help")
	if err != nil {
		return "", err
	}
	m := cliBanner.FindSubmatch(raw.Stderr)
	if m == nil {
		return "", fmt.Errorf("kcp --help names no version")
	}
	return string(m[1]), nil
}

// Validate implements Subject: `kcp validate <manifest>`.
func (c *CLI) Validate(ctx context.Context, manifestPath string) (Validation, Raw, error) {
	raw, err := c.env.run(ctx, "node", c.script(), "validate", manifestPath)
	if err != nil {
		return Validation{}, Raw{}, err
	}
	v, err := normaliseCLIValidate(raw)
	return v, raw, err
}

// Query implements Subject: `kcp query <question> --file <manifest>`. The tool accepts the question, --as-of
// and --include-all-temporal; every other field of the request is reported as not accepted.
func (c *CLI) Query(ctx context.Context, manifestPath string, req Request) (QueryOutcome, Raw, error) {
	args := []string{c.script(), "query", req.Question, "--file", manifestPath}
	var notAccepted []string
	for _, field := range req.setFields() {
		switch field {
		case "as_of":
			args = append(args, "--as-of", req.AsOf)
		case "include_all_temporal":
			args = append(args, "--include-all-temporal")
		default:
			notAccepted = append(notAccepted, field)
		}
	}
	args = append(args, req.RawCLIArgs...)
	raw, err := c.env.run(ctx, "node", args...)
	if err != nil {
		return QueryOutcome{}, Raw{}, err
	}
	out, err := normaliseCLIQuery(raw)
	out.Request = req
	out.NotAccepted = orEmpty(notAccepted)
	return out, raw, err
}

// The markers the tool writes in front of each message. They carry colour codes, which is what tells a message
// line from a continuation line of a message that spans several lines.
const (
	cliErrorBullet   = "  \x1b[31m●\x1b[0m "
	cliWarningBullet = "  \x1b[33m●\x1b[0m "
)

var (
	cliHeader      = regexp.MustCompile(`^.* \((\d+) units?, kcp_version: (.*)\)$`)
	cliErrorsHead  = regexp.MustCompile(`^✗ (\d+) errors?:$`)
	cliWarnHead    = regexp.MustCompile(`^⚠ (\d+) warnings?:$`)
	cliLeadingSGR  = regexp.MustCompile("^(?:\x1b\\[0m)+")
	cliParseError  = regexp.MustCompile(`(?s)^Error: (.*)$`)
	cliFatal       = regexp.MustCompile(`(?s)^Fatal: (.*)$`)
	cliValidNotice = "✓ Valid — no errors or warnings"
)

// normaliseCLIValidate reads the output of `kcp validate`.
//
//	(blank)
//	<path> (<n> units, kcp_version: <v>)
//	(blank)
//	✓ Valid — no errors or warnings          or
//	✗ <n> errors:   then one "  ● <message>" line per error
//	⚠ <n> warnings: then one "  ● <message>" line per warning
//
// A manifest that does not parse gives no standard output and "Error: <message>" on standard error.
func normaliseCLIValidate(raw Raw) (Validation, error) {
	v := Validation{Errors: []string{}, Warnings: []string{}}
	if raw.TimedOut > 0 {
		return timedOut(raw), nil
	}
	exit, err := exitCode("kcp validate", raw)
	if err != nil {
		return v, err
	}
	if len(raw.Stdout) == 0 {
		msg := strings.TrimRight(stripANSI(string(raw.Stderr)), "\n")
		if exit == 0 {
			return v, fmt.Errorf("kcp validate: exit 0 with no output")
		}
		if m := cliParseError.FindStringSubmatch(msg); m != nil {
			v.Verdict, v.ParseError, v.Errors = VerdictInvalid, true, []string{m[1]}
		} else if m := cliFatal.FindStringSubmatch(msg); m != nil {
			v.Verdict, v.Errors = VerdictError, []string{m[1]}
		} else {
			v.Verdict, v.Errors = VerdictError, []string{msg}
		}
		v.ErrorCount = len(v.Errors)
		return v, nil
	}

	lines := strings.Split(string(raw.Stdout), "\n")
	if len(lines) < 3 || lines[0] != "" {
		return v, fmt.Errorf("kcp validate: unexpected output start %q", firstLine(raw.Stdout))
	}
	head := cliHeader.FindStringSubmatch(stripANSI(lines[1]))
	if head == nil {
		return v, fmt.Errorf("kcp validate: unexpected header %q", stripANSI(lines[1]))
	}
	units, _ := strconv.Atoi(head[1])
	v.UnitCount, v.KCPVersion = &units, head[2]

	var (
		section            *[]string
		wantErrs, wantWarn = -1, -1
		sawValid           bool
	)
	for _, line := range lines[2:] {
		line = cliLeadingSGR.ReplaceAllString(line, "")
		plain := stripANSI(line)
		switch {
		case strings.HasPrefix(line, cliErrorBullet):
			v.Errors = append(v.Errors, stripANSI(strings.TrimPrefix(line, cliErrorBullet)))
			section = &v.Errors
		case strings.HasPrefix(line, cliWarningBullet):
			v.Warnings = append(v.Warnings, stripANSI(strings.TrimPrefix(line, cliWarningBullet)))
			section = &v.Warnings
		case cliErrorsHead.MatchString(plain):
			wantErrs, _ = strconv.Atoi(cliErrorsHead.FindStringSubmatch(plain)[1])
			section = nil
		case cliWarnHead.MatchString(plain):
			wantWarn, _ = strconv.Atoi(cliWarnHead.FindStringSubmatch(plain)[1])
			section = nil
		case plain == cliValidNotice:
			sawValid = true
		case plain == "":
			// A blank line ends a section or the output.
		case section != nil && len(*section) > 0:
			// A message that spans lines: the tool prints it as it is.
			(*section)[len(*section)-1] += "\n" + plain
		default:
			return v, fmt.Errorf("kcp validate: unexpected line %q", plain)
		}
	}
	if (wantErrs >= 0 && wantErrs != len(v.Errors)) || (wantErrs < 0 && len(v.Errors) > 0) {
		return v, fmt.Errorf("kcp validate: header says %d errors, read %d", wantErrs, len(v.Errors))
	}
	if (wantWarn >= 0 && wantWarn != len(v.Warnings)) || (wantWarn < 0 && len(v.Warnings) > 0) {
		return v, fmt.Errorf("kcp validate: header says %d warnings, read %d", wantWarn, len(v.Warnings))
	}
	if sawValid && (len(v.Errors) > 0 || len(v.Warnings) > 0) {
		return v, fmt.Errorf("kcp validate: says valid and lists messages")
	}
	v.ErrorCount, v.WarningCount = len(v.Errors), len(v.Warnings)
	switch {
	case len(v.Errors) > 0 && exit != 0:
		v.Verdict = VerdictInvalid
	case len(v.Errors) == 0 && exit == 0:
		v.Verdict = VerdictValid
	default:
		return v, fmt.Errorf("kcp validate: exit %d with %d errors", exit, len(v.Errors))
	}
	return v, nil
}

var (
	// "1." in bold, the id in cyan, then the reasons, dimmed, when there are any.
	cliRank = regexp.MustCompile("^\x1b\\[1m(\\d+)\\.\x1b\\[0m \x1b\\[36m([^\x1b]*)\x1b\\[0m(?:\x1b\\[2m \\[([^\x1b]*)\\]\x1b\\[0m)?$")
	// The dimmed line under the intent: path, score and audience.
	cliMeta = regexp.MustCompile("^\x1b\\[2m   (.*) \\| score: (-?\\d+) \\| audience: (.*)$")
	// The caution line of a soft not_for match, in yellow.
	cliCaution   = regexp.MustCompile("^   \x1b\\[33m⚠ (.*)\x1b\\[0m$")
	cliSearch    = regexp.MustCompile(`(?s)^\n\x1b\[1mSearch: "(.*?)"\x1b\[0m\n`)
	cliProject   = regexp.MustCompile(`^Project: (?s:.*) \| (\d+) result\(s\)$`)
	cliNoResults = regexp.MustCompile(`(?s)^No units matched ".*"\.\n$`)
)

// normaliseCLIQuery reads the output of `kcp query`.
//
//	(blank)
//	Search: "<question>"
//	Project: <project> | <n> result(s)
//	(blank)
//	<rank>. <id> [<reason>, <reason>]
//	   <intent>
//	   <path> | score: <score> | audience: <audience>
//	   ⚠ <caution>                              (only for a soft not_for match)
//	(blank)
//
// The tool prints no JSON. The colour codes mark the rank line, the path line and the caution line, so an
// intent that spans several lines cannot be mistaken for one of them.
func normaliseCLIQuery(raw Raw) (QueryOutcome, error) {
	out := QueryOutcome{Results: []Result{}}
	if raw.TimedOut > 0 {
		out.Error = timedOut(raw).Errors[0]
		return out, nil
	}
	exit, err := exitCode("kcp query", raw)
	if err != nil {
		return out, err
	}
	stdout := string(raw.Stdout)
	if exit != 0 || stdout == "" {
		out.Error = strings.TrimRight(stripANSI(string(raw.Stderr)), "\n")
		if stdout != "" || out.Error == "" {
			return out, fmt.Errorf("kcp query: exit %d, standard output %q", exit, firstLine(raw.Stdout))
		}
		return out, nil
	}
	if cliNoResults.MatchString(stdout) {
		out.Message = strings.TrimRight(stdout, "\n")
		return out, nil
	}

	// The tool echoes the question it understood, which is the positional arguments joined by spaces.
	if m := cliSearch.FindStringSubmatch(stdout); m != nil {
		out.Echo = m[1]
	}
	// The result count is on the "Project:" line; the results follow it.
	lines := strings.Split(stdout, "\n")
	want, i := -1, 0
	for ; i < len(lines) && want < 0; i++ {
		if m := cliProject.FindStringSubmatch(stripANSI(lines[i])); m != nil {
			want = atoi(m[1])
		}
	}
	if want < 0 {
		return out, fmt.Errorf("kcp query: no result count in the output")
	}
	var cur *Result
	for ; i < len(lines); i++ {
		// A line that follows a dimmed line starts with the code that ends the dimming.
		line := cliLeadingSGR.ReplaceAllString(lines[i], "")
		if m := cliRank.FindStringSubmatch(line); m != nil && atoi(m[1]) == len(out.Results)+1 {
			out.Results = append(out.Results, Result{Rank: atoi(m[1]), ID: m[2], MatchReason: splitList(m[3])})
			cur = &out.Results[len(out.Results)-1]
			continue
		}
		if cur == nil {
			continue
		}
		if m := cliMeta.FindStringSubmatch(line); m != nil {
			cur.Path, cur.Score = m[1], atoi(m[2])
			continue
		}
		if m := cliCaution.FindStringSubmatch(line); m != nil {
			cur.Caution = m[1]
		}
	}
	if len(out.Results) != want {
		return out, fmt.Errorf("kcp query: header says %d results, read %d", want, len(out.Results))
	}
	return out, nil
}

// timedOut is the validation of a tool that did not finish.
// exitCode is the exit status in the raw output of a process. Raw output with neither an exit status nor a
// timeout is not something a run writes: it is damaged or incomplete, and reading on would invent a result.
func exitCode(tool string, raw Raw) (int, error) {
	if raw.ExitCode == nil {
		return 0, fmt.Errorf("%s: the raw output has neither an exit code nor a timeout", tool)
	}
	return *raw.ExitCode, nil
}

func timedOut(raw Raw) Validation {
	return Validation{
		Verdict:    VerdictError,
		Errors:     []string{fmt.Sprintf("no result within %s", raw.TimedOut)},
		Warnings:   []string{},
		ErrorCount: 1,
	}
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// splitList splits "a, b" into its items; an empty string gives an empty list.
func splitList(s string) []string {
	if s == "" {
		return []string{}
	}
	return strings.Split(s, ", ")
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func firstLine(b []byte) string {
	s := string(b)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}
