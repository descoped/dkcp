package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/descoped/dkcp/diag"
)

// refusal is why a command stops without its result: the exit code, a
// stable code a script can match, and a message for a person.
type refusal struct {
	exit    int
	code    string
	message string
}

// Error implements the error interface.
func (r *refusal) Error() string { return r.message + " [" + r.code + "]" }

func refuse(exit int, code, format string, a ...any) *refusal {
	return &refusal{exit: exit, code: code, message: fmt.Sprintf(format, a...)}
}

// refusalJSON is what a command with --json prints on standard output when
// it stops without its result. The member names are those of the stats
// command.
type refusalJSON struct {
	// Error is the stable code.
	Error string `json:"error"`
	// Message is text for a person. It may change.
	Message string `json:"message"`
}

// fail reports a refusal and returns its exit code. With asJSON the report
// is one JSON document on standard output, so that a program that reads the
// output of a command never has to read standard error too. Otherwise it is
// one line on standard error that ends in the code.
func (a *App) fail(command string, asJSON bool, r *refusal) int {
	if asJSON {
		if err := writeJSON(a.Stdout, refusalJSON{Error: r.code, Message: r.message}); err == nil {
			return r.exit
		}
	}
	fmt.Fprintf(a.Stderr, "dkcp %s: %s [%s]\n", command, safeText(r.message), r.code)
	return r.exit
}

// warn prints a warning with its code on standard error. A warning never
// changes the exit code.
func (a *App) warn(command, code, format string, args ...any) {
	fmt.Fprintf(a.Stderr, "dkcp %s: warning: %s [%s]\n", command, safeText(fmt.Sprintf(format, args...)), code)
}

// parseInterleaved parses args with flags and returns the arguments that are
// not flags. Flags may stand before, between and after them, as in the mcp
// command: the flag package stops at the first argument that is not a flag,
// so the rest is parsed again. Everything after a "--" is positional.
//
// stop is true when the command must return exit at once: the help text was
// printed, or the flags could not be parsed. Such a refusal is always text
// on standard error, also with --json: a command line that cannot be read
// does not say which output was asked for.
func (a *App) parseInterleaved(flags *flag.FlagSet, args []string) (positional []string, exit int, stop bool) {
	var tail []string
	for i, arg := range args {
		if arg == "--" {
			args, tail = args[:i], args[i+1:]
			break
		}
	}
	for rest := args; ; {
		if ok, help := a.Parse(flags, rest); !ok {
			if help {
				return nil, ExitOK, true
			}
			// The flag package has said what is wrong and printed the
			// usage. This line adds the code a script matches.
			fmt.Fprintf(a.Stderr, "%s: the arguments could not be read [%s]\n", flags.Name(), CodeUsage)
			return nil, ExitUsage, true
		}
		if flags.NArg() == 0 {
			break
		}
		positional = append(positional, flags.Arg(0))
		rest = flags.Args()[1:]
	}
	return append(positional, tail...), ExitOK, false
}

// withHelp adds text to the help of a command, after its flags. The text
// goes where the usage goes: standard output for "dkcp help <command>",
// standard error after a wrong flag.
func withHelp(flags *flag.FlagSet, text string) {
	usage := flags.Usage
	flags.Usage = func() {
		usage()
		fmt.Fprint(flags.Output(), "\n"+text)
	}
}

// exitCodeRule is the rule every command follows, printed in the help of
// each. A script relies on it: 1 always says something about the input, 2
// never does.
const exitCodeRule = `
Exit code 1 is the answer "no" to what the command was asked about: the
manifest, its signature envelope, the content its hashes cover, a code. A
manifest or an envelope that is over its size limit is refused as such, so
it is a "no" too, with the code too_large or envelope_too_large. Exit code 2
is no answer: the arguments are wrong, a file is missing or cannot be read
at all, a key file cannot be used, or a file cannot be written.
`

// exitCodesHelp is the paragraph on exit codes in the help of a command.
// found says what exit code 1 means for the command; it is empty for a
// command that asks no question of its input and so never answers "no".
func exitCodesHelp(ok, found string) string {
	text := "exit codes:\n  0  " + ok + "\n"
	if found != "" {
		text += "  1  " + found + "\n"
	}
	text += "  2  the command could not do what was asked: wrong arguments, or a file that cannot be read or written\n"
	if found == "" {
		return text + "\nThis command asks no question of its input, so it never exits with 1.\n"
	}
	return text + exitCodeRule
}

// safeText returns s with its control characters written as \xNN (and as
// \u{N} above one byte), for text that goes to a terminal. A manifest, an
// envelope and a file name are input from somewhere else; printed as they
// are, an escape sequence in them would reach the terminal of whoever runs
// the command, and a line break would start a line that looks like the
// command's own. JSON output needs no such step: JSON escapes control
// characters itself.
func safeText(s string) string {
	if !strings.ContainsFunc(s, unsafeRune) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case !unsafeRune(r):
			b.WriteRune(r)
		case r <= 0xFF:
			fmt.Fprintf(&b, `\x%02x`, r)
		default:
			fmt.Fprintf(&b, `\u{%x}`, r)
		}
	}
	return b.String()
}

// unsafeRune reports whether r must not reach a terminal as it is: the C0
// and C1 control characters, and the characters that change the direction
// or the layout of the text around them (the bidirectional controls and the
// line and paragraph separators), which can make a line read as something
// it is not.
func unsafeRune(r rune) bool {
	if unicode.IsControl(r) {
		return true
	}
	switch {
	case r == 0x061C, r == 0x200E, r == 0x200F, r == 0x2028, r == 0x2029:
		return true
	case r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069:
		return true
	}
	return false
}

// writeJSON writes v as one JSON document with two-space indentation and a
// final newline. The characters <, > and & are written as they are: the
// output is read by programs and terminals, not embedded in HTML.
func writeJSON(w io.Writer, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	_, err := w.Write(buf.Bytes())
	return err
}

// readBounded reads the regular file at path, at most limit bytes of it.
// over is true when the file is larger; data then holds limit+1 bytes, which
// is enough for a caller that passes the bytes on to a parser with the same
// limit and lets it name the problem.
//
// Only the file the user named is read: a directory, a device or a pipe is
// refused before anything is read from it, so the command cannot block on a
// pipe or read a device without end.
func readBounded(path string, limit int64) (data []byte, over bool, r *refusal) {
	unreadable := func(err error) *refusal {
		if errors.Is(err, fs.ErrNotExist) {
			// Something is at the path and nothing is behind it: a
			// symbolic link to a file that is gone. The file is unreadable,
			// which is another answer than "there is no file".
			if _, lerr := os.Lstat(path); lerr == nil {
				return refuse(ExitUsage, CodeFileUnreadable, "%s: a symbolic link to a file that does not exist", path)
			}
			return refuse(ExitUsage, CodeFileUnreadable, "%s: the file does not exist", path)
		}
		return refuse(ExitUsage, CodeFileUnreadable, "%s: %v", path, underlying(err))
	}
	notRegular := refuse(ExitUsage, CodeFileNotRegular, "%s: not a regular file", path)

	info, err := os.Stat(path)
	if err != nil {
		return nil, false, unreadable(err)
	}
	if !info.Mode().IsRegular() {
		return nil, false, notRegular
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false, unreadable(err)
	}
	defer f.Close()
	// The path can name something else by now; the open file cannot.
	if info, err = f.Stat(); err != nil {
		return nil, false, unreadable(err)
	}
	if !info.Mode().IsRegular() {
		return nil, false, notRegular
	}
	data, err = io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, false, unreadable(err)
	}
	return data, int64(len(data)) > limit, nil
}

// readManifest reads a manifest file for a command that cannot work on
// part of one. A file over the limit is refused with the code the reader of
// package document gives it, too_large, and exit code 1: it is a manifest
// that every reader refuses, which is a verdict about the manifest and not
// a failure to read it.
func readManifest(path string) ([]byte, *refusal) {
	data, over, r := readBounded(path, maxManifestBytes)
	if r != nil {
		return nil, r
	}
	if over {
		return nil, refuse(ExitFindings, string(diag.TooLarge), "%s is larger than %d bytes, the limit for a manifest", path, maxManifestBytes)
	}
	return data, nil
}

// sameTarget reports whether a file written at a would take the place of
// the file at b. The paths are compared as text, then by the identity of
// the files when both exist, then by the identity of their directories and
// the name in them: two spellings of one place, through a symbolic link or
// "..", are one place also when no file is there yet. Names are compared
// without regard to case, because the file system may not regard it; on a
// file system that does, two names that differ only in case are refused
// without need, which costs a rename.
func sameTarget(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	if errA == nil && errB == nil {
		return os.SameFile(ia, ib)
	}
	if !strings.EqualFold(filepath.Base(a), filepath.Base(b)) {
		return false
	}
	da, errA := os.Stat(filepath.Dir(a))
	db, errB := os.Stat(filepath.Dir(b))
	return errA == nil && errB == nil && os.SameFile(da, db)
}

// underlying returns the cause inside a *fs.PathError, so that a message
// that already names the file does not name it twice.
func underlying(err error) error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err
	}
	return err
}

// createExclusive creates the file at path with the given mode and content.
// It never opens a file that exists (O_EXCL), so it cannot overwrite one and
// cannot be made to write through a symbolic link that was put in its place.
// A file that could not be written in full is removed again: this call
// created it.
func createExclusive(path string, data []byte, perm fs.FileMode) *refusal {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return refuse(ExitUsage, CodeFileExists, "%s exists already and is not overwritten", path)
		}
		return refuse(ExitUsage, CodeWriteFailed, "%s: %v", path, underlying(err))
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(path)
		return refuse(ExitUsage, CodeWriteFailed, "%s: %v", path, underlying(err))
	}
	return nil
}

// writeAtomic writes data to path through a temporary file in the same
// directory and a rename, so that a reader sees the old file or the new one
// and never half of one. A file at path is replaced.
func writeAtomic(path string, data []byte, perm fs.FileMode) *refusal {
	failed := func(err error) *refusal {
		return refuse(ExitUsage, CodeWriteFailed, "%s: %v", path, underlying(err))
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return failed(err)
	}
	name := tmp.Name()
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		// CreateTemp gives the mode 0600. On Windows the mode is not a
		// permission and Chmod only sets or clears the read-only flag.
		err = os.Chmod(name, perm)
	}
	if err == nil {
		err = os.Rename(name, path)
	}
	if err != nil {
		os.Remove(name)
		return failed(err)
	}
	return nil
}

// interruptContext returns a context that ends when the user interrupts the
// command (Ctrl+C), so that hashing a large tree stops at the next file.
func interruptContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt)
}

// plural returns "1 error" or "3 errors".
func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}
