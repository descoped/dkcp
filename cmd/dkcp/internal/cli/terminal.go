package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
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
// that came from outside is never converted to it. The output of package
// render is generated text too: it writes every value in quotes, with an
// escape for each character that acts on a terminal, and a test holds it to that.
type trusted string

// maxLineBytes bounds one line on standard error, without its line feed.
const maxLineBytes = 8 << 10

// keptTailBytes is how much of the end of a line that is too long is kept:
// a refusal ends in its code, and a script matches the code.
const keptTailBytes = 256

// terminal writes text for a person to one stream of a command.
type terminal struct {
	w io.Writer
	// maxLine is the longest line in bytes; zero means no limit. Standard
	// error has one: its lines are messages, and a message that repeats a
	// value of any size hides the others. Standard output has none: it is
	// the result of the command, and a result is not cut.
	maxLine int
}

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
	text := fmt.Sprintf(format, args...)
	if t.maxLine > 0 && len(text) > t.maxLine {
		// Every line feed left is the program's own.
		lines := strings.Split(text, "\n")
		for i, line := range lines {
			lines[i] = cutLine(line, t.maxLine)
		}
		text = strings.Join(lines, "\n")
	}
	io.WriteString(t.w, text)
}

// cutLine returns a line of at most limit bytes: a longer one loses its
// middle, which " ... " replaces. No character is cut in two.
func cutLine(line string, limit int) string {
	if len(line) <= limit {
		return line
	}
	const mark = " ... "
	head, tail := limit-len(mark)-keptTailBytes, len(line)-keptTailBytes
	for head > 0 && !utf8.RuneStart(line[head]) {
		head--
	}
	for tail < len(line) && !utf8.RuneStart(line[tail]) {
		tail++
	}
	return line[:head] + mark + line[tail:]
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
func (a *App) out() terminal { return terminal{w: a.Stdout} }

// err returns the terminal on standard error.
func (a *App) err() terminal { return errTerminal(a.Stderr) }

// errTerminal returns the terminal on w, which is standard error: its lines
// are bounded.
func errTerminal(w io.Writer) terminal { return terminal{w: w, maxLine: maxLineBytes} }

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
// lines: the flag package and a logger. See textWriter. A line of the log is
// not cut here: the server bounds what it logs, and a stack trace is long.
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
