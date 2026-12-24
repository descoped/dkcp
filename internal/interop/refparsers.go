package interop

import (
	"archive/zip"
	"bufio"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"
)

// Python is the reference Python parser: package kcp, installed in a virtual environment under env.Work.
type Python struct {
	valuesOnly
	env Env
}

// NewPython returns the subject for the Python parser built under env.Work.
func NewPython(env Env) *Python { return &Python{env: env} }

// Name implements Subject.
func (*Python) Name() string { return "kcp-python" }

func (p *Python) python() string {
	return filepath.Join(p.env.Work, "py", "bin", "python")
}

// Version implements Subject: the version in the installed package's metadata.
func (p *Python) Version(ctx context.Context) (string, error) {
	raw, err := p.env.run(ctx, p.python(), "-c", `import importlib.metadata as m; print(m.version("kcp"))`)
	if err != nil {
		return "", err
	}
	if raw.ExitCode == nil || *raw.ExitCode != 0 {
		return "", fmt.Errorf("python: cannot read the version of kcp: %s", firstLine(raw.Stderr))
	}
	return strings.TrimSpace(string(raw.Stdout)), nil
}

// Validate implements Subject: `python -m kcp validate <manifest>`.
func (p *Python) Validate(ctx context.Context, manifestPath string) (Validation, Raw, error) {
	raw, err := p.env.run(ctx, p.python(), "-m", "kcp", "validate", manifestPath)
	if err != nil {
		return Validation{}, Raw{}, err
	}
	v, err := normaliseParserValidate("python -m kcp", raw)
	return v, raw, err
}

// Query implements Subject. The Python parser has no query.
func (*Python) Query(context.Context, string, Request) (QueryOutcome, Raw, error) {
	return QueryOutcome{}, Raw{}, ErrUnsupported
}

// Java is the reference Java parser: artifact no.cantara.kcp:kcp-parser, built with Maven under env.Work.
type Java struct {
	valuesOnly
	env Env
}

// NewJava returns the subject for the Java parser built under env.Work.
func NewJava(env Env) *Java { return &Java{env: env} }

// Name implements Subject.
func (*Java) Name() string { return "kcp-java" }

// jars finds the parser's jar and the jar of its one dependency, SnakeYAML.
func (j *Java) jars() (parser, snakeyaml string, err error) {
	find := func(pattern string) (string, error) {
		matches, err := filepath.Glob(filepath.Join(j.env.Work, pattern))
		if err != nil {
			return "", err
		}
		if len(matches) != 1 {
			return "", fmt.Errorf("java: %d files match %s, want 1", len(matches), pattern)
		}
		return matches[0], nil
	}
	if parser, err = find("ref/parsers/java/target/kcp-parser-*.jar"); err != nil {
		return "", "", err
	}
	if snakeyaml, err = find("m2/org/yaml/snakeyaml/*/snakeyaml-*.jar"); err != nil {
		return "", "", err
	}
	return parser, snakeyaml, nil
}

// Version implements Subject: the version Maven wrote into the jar.
func (j *Java) Version(context.Context) (string, error) {
	parser, _, err := j.jars()
	if err != nil {
		return "", err
	}
	zr, err := zip.OpenReader(parser)
	if err != nil {
		return "", err
	}
	defer zr.Close()
	f, err := zr.Open("META-INF/maven/no.cantara.kcp/kcp-parser/pom.properties")
	if err != nil {
		return "", err
	}
	defer f.Close()
	sc := bufio.NewScanner(io.LimitReader(f, 1<<16))
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "version="); ok {
			return strings.TrimSpace(v), nil
		}
	}
	return "", fmt.Errorf("java: no version in %s", filepath.Base(parser))
}

// Validate implements Subject: `java -cp <jars> no.cantara.kcp.KcpCli validate <manifest>`.
func (j *Java) Validate(ctx context.Context, manifestPath string) (Validation, Raw, error) {
	parser, snakeyaml, err := j.jars()
	if err != nil {
		return Validation{}, Raw{}, err
	}
	raw, err := j.env.run(ctx, "java",
		"-Dstdout.encoding=UTF-8", "-Dstderr.encoding=UTF-8",
		"-cp", parser+string(filepath.ListSeparator)+snakeyaml,
		"no.cantara.kcp.KcpCli", "validate", manifestPath)
	if err != nil {
		return Validation{}, Raw{}, err
	}
	v, err := normaliseParserValidate("java KcpCli", raw)
	return v, raw, err
}

// Query implements Subject. The Java parser has no query.
func (*Java) Query(context.Context, string, Request) (QueryOutcome, Raw, error) {
	return QueryOutcome{}, Raw{}, ErrUnsupported
}

const (
	parserWarningBullet = "  ⚠ "
	parserErrorBullet   = "  • "
)

var (
	parserFailed = regexp.MustCompile(`^Validation failed — (\d+) error\(s\):$`)
	parserValid  = regexp.MustCompile(`(?s)^✓ .* is valid — project '.*, (\d+) unit\(s\), (\d+) relationship\(s\)$`)
	parserParse  = regexp.MustCompile(`(?s)^Parse error: (.*)$`)
)

// normaliseParserValidate reads the output of the Python and Java parsers' validate command. The two print the
// same text; they differ in the stream: Python prints the error list on standard output, Java on standard error.
//
//	  ⚠ <warning>                                   one line per warning, on standard error
//	Validation failed — <n> error(s):                then one "  • <error>" line per error
//	✓ <path> is valid — project '<p>' v<v>, <n> unit(s), <m> relationship(s)      on standard output
//	Parse error: <message>                           on standard error, when the manifest does not parse
//
// Neither tool prints the unit count of a manifest it rejects.
func normaliseParserValidate(tool string, raw Raw) (Validation, error) {
	v := Validation{Errors: []string{}, Warnings: []string{}}
	if raw.TimedOut > 0 {
		return timedOut(raw), nil
	}
	exit, err := exitCode(tool, raw)
	if err != nil {
		return v, err
	}
	stdout := strings.TrimRight(string(raw.Stdout), "\n")
	stderr := strings.TrimRight(string(raw.Stderr), "\n")

	if m := parserParse.FindStringSubmatch(stderr); m != nil && stdout == "" && exit != 0 {
		v.Verdict, v.ParseError, v.Errors, v.ErrorCount = VerdictInvalid, true, []string{m[1]}, 1
		return v, nil
	}

	// Warnings come first on standard error. In Java the error list follows on the same stream.
	var (
		section  *[]string
		wantErrs = -1
		unknown  []string
	)
	read := func(text string) {
		if text == "" {
			return
		}
		for _, line := range strings.Split(text, "\n") {
			switch {
			case strings.HasPrefix(line, parserWarningBullet) && wantErrs < 0:
				v.Warnings = append(v.Warnings, strings.TrimPrefix(line, parserWarningBullet))
				section = &v.Warnings
			case strings.HasPrefix(line, parserErrorBullet) && wantErrs >= 0:
				v.Errors = append(v.Errors, strings.TrimPrefix(line, parserErrorBullet))
				section = &v.Errors
			case parserFailed.MatchString(line):
				wantErrs = atoi(parserFailed.FindStringSubmatch(line)[1])
				section = nil
			case section != nil && len(*section) > 0:
				(*section)[len(*section)-1] += "\n" + line
			default:
				unknown = append(unknown, line)
			}
		}
	}
	read(stderr)
	if m := parserValid.FindStringSubmatch(stdout); m != nil && exit == 0 {
		units, rels := atoi(m[1]), atoi(m[2])
		v.UnitCount, v.RelationshipCount = &units, &rels
	} else {
		section = nil
		read(stdout)
	}

	v.ErrorCount, v.WarningCount = len(v.Errors), len(v.Warnings)
	switch {
	case len(unknown) > 0 && exit != 0 && wantErrs < 0:
		// Neither a verdict nor a parse error: the tool failed, typically with an uncaught exception. One
		// line names it; the transcript has the rest.
		v.Verdict = VerdictError
		v.Errors = []string{exceptionLine(unknown)}
		v.Warnings = []string{}
		v.ErrorCount, v.WarningCount = 1, 0
	case len(unknown) > 0:
		return v, fmt.Errorf("%s: unexpected line %q", tool, unknown[0])
	case wantErrs >= 0 && exit != 0 && wantErrs == len(v.Errors):
		v.Verdict = VerdictInvalid
	case wantErrs < 0 && exit == 0 && v.UnitCount != nil:
		v.Verdict = VerdictValid
	default:
		return v, fmt.Errorf("%s: exit %d, %d errors read, header says %d", tool, exit, len(v.Errors), wantErrs)
	}
	return v, nil
}

// exceptionLine picks the line that names an uncaught exception: the last line of a Python traceback, the first
// line of a Java stack trace.
func exceptionLine(lines []string) string {
	if strings.HasPrefix(lines[0], "Traceback ") {
		return lines[len(lines)-1]
	}
	return lines[0]
}
