package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// A command writes to its two streams only through this file. A test reads
// the package and fails on any other write, so a value that came from
// outside (manifest text, a file name, a key id, an error of the operating
// system) cannot reach a terminal as it is:
//
//   - text for a person goes through terminal.printf, which passes every
//     argument through [printable];
//   - JSON goes through App.writeJSON, which writes the characters of
//     [printable] as JSON escapes ([terminalSafeJSON]);
//   - what the flag package and a logger write goes through App.errText and
//     App.outText, which keep line feeds and tabs and escape the rest. The
//     flag package prints only its list of flags there: App.Parse prints
//     its error, which repeats an argument, on one line.

// trusted is text of the program itself that terminal.printf writes as it
// is: a help text or a generated description with its line feeds. A value
// that came from outside is never converted to it.
type trusted string

// terminal writes text for a person to one stream of a command.
type terminal struct{ w io.Writer }

// printf is fmt.Fprintf with every argument made safe for a terminal on one
// line: the argument is formatted with its own verb and flags, and the
// result goes through [printable]. A line feed in a value therefore never
// starts a line; only the format, which is the program's own text, does.
// An int is passed as it is, so that it can be a width. Write errors are
// not reported: there is nowhere left to report them.
func (t terminal) printf(format string, args ...any) {
	for i, arg := range args {
		switch v := arg.(type) {
		case trusted:
			args[i] = string(v)
		case int:
		default:
			args[i] = printableValue{arg}
		}
	}
	fmt.Fprintf(t.w, format, args...)
}

// printableValue formats a value as fmt would and escapes the result.
type printableValue struct{ v any }

// Format implements fmt.Formatter. Text printed as text is escaped before
// it is formatted, so that a width pads the text as it is shown; every
// result is escaped after, which covers the other types and verbs.
func (p printableValue) Format(f fmt.State, verb rune) {
	v := p.v
	if verb == 's' || verb == 'v' {
		switch text := v.(type) {
		case string:
			v = printable(text)
		case []byte:
			v = printable(string(text))
		case error:
			v = printable(text.Error())
		}
	}
	io.WriteString(f, printable(fmt.Sprintf(fmt.FormatString(f, verb), v)))
}

// out returns the terminal on standard output.
func (a *App) out() terminal { return terminal{a.Stdout} }

// err returns the terminal on standard error.
func (a *App) err() terminal { return terminal{a.Stderr} }

// outf prints text for a person on standard output, see terminal.printf.
func (a *App) outf(format string, args ...any) { a.out().printf(format, args...) }

// errf prints text for a person on standard error, see terminal.printf.
func (a *App) errf(format string, args ...any) { a.err().printf(format, args...) }

// writeJSON writes v as one JSON document and a newline on standard
// output, see [marshalJSON].
func (a *App) writeJSON(v any, indent string) error {
	text, err := marshalJSON(v, indent)
	if err != nil {
		return err
	}
	_, err = a.Stdout.Write(text)
	return err
}

// marshalJSON encodes v followed by a newline, without escaping <, > and &,
// which JavaScript's JSON.stringify leaves as they are: the output is read
// by programs and terminals, not embedded in HTML. Characters that act on a
// terminal are written as JSON escapes, see [terminalSafeJSON].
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

// errText returns standard error as a writer for code that formats its own
// lines: the flag package and a logger. See textWriter.
func (a *App) errText() io.Writer { return textWriter{a.Stderr} }

// outText is errText for standard output; the help of a command goes there.
func (a *App) outText() io.Writer { return textWriter{a.Stdout} }

// textWriter escapes what is written through it as [printable] does, but
// keeps line feeds and tabs: the writer formats whole lines, and which line
// feed is its own cannot be told from one in a value. It is for text for a
// person only. It keeps no state between writes, so a character split over
// two writes is escaped byte by byte; the flag package and log/slog write
// whole lines.
type textWriter struct{ w io.Writer }

// Write implements io.Writer. It reports all of p as written when the
// escaped text was.
func (t textWriter) Write(p []byte) (int, error) {
	s := string(p)
	var b strings.Builder
	for len(s) > 0 {
		i := strings.IndexAny(s, "\n\t")
		if i < 0 {
			b.WriteString(printable(s))
			break
		}
		b.WriteString(printable(s[:i]))
		b.WriteByte(s[i])
		s = s[i+1:]
	}
	if _, err := io.WriteString(t.w, b.String()); err != nil {
		return 0, err
	}
	return len(p), nil
}
