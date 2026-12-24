package cli

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/descoped/dkcp/scaffold"
)

func initCommand() *Command { return newInitCommand(time.Now) }

var initHelp = `The command writes a first manifest for the documents of a directory, without
a model: one unit for each file found. The id comes from the path, the intent
from the first heading, depends_on from the relative links between the
documents, and the hashes and sizes from the content. Every unit is marked
x-dkcp-review: scaffold, because no person has confirmed any of this. Improve
the fields, the intent first, and confirm each unit with "dkcp accept".

Without --write the manifest is printed on standard output and no file is
written; notes go to standard error. With --write it becomes knowledge.yaml
in the directory. A manifest that is there already is never overwritten.

Without --include these patterns apply:

  ` + strings.Join(patternLines(scaffold.DefaultIncludes()), "\n  ") + `

"*" and "?" match inside one path segment, and "**" any number of segments.
A pattern that names a directory, such as "docs/", means everything in it.
Letter case counts. A file whose type is not known, such as an image, is
taken only for a pattern that ends in literal text ("docs/*.png").

Left out, unless a pattern of --include writes the directory out: every
directory whose name starts with a dot, and these, at any depth:

  ` + strings.Join(patternLines(scaffold.ExcludedDirectories()), "\n  ") + `

Always left out: symbolic links, a directory with a knowledge.yaml of its
own, and a name that is not a file name on every system. What was left out is
listed. A .gitignore file is not read: use --exclude. "dkcp check" looks for
new files with the same rules, so give it the same patterns.

The hashes and a signature cover exact bytes. In a git repository, keep git
from changing line endings, with these lines in .gitattributes:

  knowledge.yaml -text
  *.sig -text

`

// patternLines breaks a list of names into lines for a help text.
func patternLines(names []string) []string {
	lines := []string{""}
	for _, name := range names {
		last := &lines[len(lines)-1]
		switch {
		case *last == "":
			*last = name
		case len(*last)+2+len(name) > 74:
			*last += ","
			lines = append(lines, name)
		default:
			*last += ", " + name
		}
	}
	return lines
}

// newInitCommand returns the init command with its clock, which gives the
// date of updated.
func newInitCommand(now func() time.Time) *Command {
	return &Command{
		Name:    "init",
		Summary: "Make a first manifest from the documents of a directory.",
		Usage:   "[--write] [--project <name>] [--include <pattern>]... [--exclude <pattern>]... [--max-hash-bytes <n>] [--max-hash-entries <n>] [--max-file-bytes <n>] [--max-unit-entries <n>] [directory]",
		Run: func(app *App, fs *flag.FlagSet, args []string) int {
			return runInit(app, fs, args, now)
		},
	}
}

func runInit(app *App, fs *flag.FlagSet, args []string, now func() time.Time) int {
	write := fs.Bool("write", false, "write the manifest to "+defaultManifest+" in the directory")
	name := fs.String("project", "", "the `name` of the project (default: the name of the directory)")
	scan := scanFlags(fs)
	limits := limitFlags(fs)
	withHelp(fs, initHelp+exitCodesHelp(
		"the manifest was printed or written",
		"no file in the directory matches the patterns, so there is nothing to describe"))
	positional, exit, stop := app.parseInterleaved(fs, args)
	if stop {
		return exit
	}
	fail := func(r *refusal) int { return app.fail("init", false, r) }
	dir := "."
	switch {
	case len(positional) > 1:
		return fail(refuse(ExitUsage, CodeUsage, "one directory at most, got %d", len(positional)))
	case len(positional) == 1:
		dir = positional[0]
	}
	files, r := limits()
	if r != nil {
		return fail(r)
	}
	if setFlags(fs)["project"] && strings.TrimSpace(*name) == "" {
		return fail(refuse(ExitUsage, CodeUsage, "--project is empty; leave it out for the name of the directory"))
	}
	if *name == "" {
		abs, err := realPath(dir)
		if err != nil {
			return fail(refuse(ExitUsage, CodeFileUnreadable, "%s: %v", dir, underlying(err)))
		}
		if *name = filepath.Base(abs); filepath.Dir(abs) == abs {
			return fail(refuse(ExitUsage, CodeUsage, "%s has no name to call the project by; give one with --project", dir))
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fail(refuse(ExitUsage, CodeFileUnreadable, "%s: %v", dir, underlying(err)))
	}
	defer root.Close()
	path := filepath.Join(dir, defaultManifest)
	if *write {
		// Said before the work, and once more when the file is created.
		if _, err := root.Lstat(defaultManifest); err == nil {
			return fail(refuse(ExitUsage, CodeFileExists, "%s exists already and is not overwritten", path))
		}
	}
	opts := scan()
	opts.MaxEntries = files.MaxDirEntries
	ctx, cancel := interruptContext()
	defer cancel()
	made, err := scaffold.Build(ctx, scaffold.Options{Root: root, Project: *name, Now: now(), Scan: opts, Files: files})
	if err != nil {
		var e *scaffold.Error
		if !errors.As(err, &e) {
			e = &scaffold.Error{Code: scaffold.CodeNotWritten, Err: err}
		}
		return fail(scaffoldRefusal(dir, e))
	}

	if !*write {
		// The manifest holds no character that acts on a terminal: names
		// and headings with one do not get in, and the YAML writer escapes
		// what a project name can hold.
		if _, err := app.outText().Write(made.Manifest); err != nil {
			return fail(refuse(ExitUsage, CodeWriteFailed, "%v", err))
		}
	} else if r := createExclusive(path, made.Manifest, 0o644); r != nil {
		return fail(r)
	}
	writeSkipped(app.err(), dir, made.Skipped)
	writeDiagnostics(app.err(), path, made.Diagnostics)
	if *write {
		app.outf("%s: written with %s, each marked x-dkcp-review: scaffold; read them and run \"dkcp accept\"\n", path, plural(made.Units, "unit"))
	} else {
		app.errf("%s: %s, not written; write with --write\n", path, plural(made.Units, "unit"))
	}
	return ExitOK
}

// maxSkippedShown is the most names listed for one reason.
const maxSkippedShown = 5

// skippedText says in words why something was left out.
var skippedText = map[scaffold.Reason]string{
	scaffold.ReasonDirectoryExcluded: "directories of dependencies and build output",
	scaffold.ReasonNestedManifest:    "directories with a manifest of their own",
	scaffold.ReasonNotRegularFile:    "symbolic links and other things that are not regular files",
	scaffold.ReasonNameUnusable:      "names that cannot be a unit path everywhere",
	scaffold.ReasonTypeUnknown:       "files of a type that is not known",
}

// writeSkipped prints one line for each reason, with the first names.
func writeSkipped(t terminal, dir string, skipped []scaffold.Skipped) {
	var order []scaffold.Reason
	names := map[scaffold.Reason][]string{}
	for _, s := range skipped {
		if names[s.Reason] == nil {
			order = append(order, s.Reason)
		}
		names[s.Reason] = append(names[s.Reason], quoted(s.Path))
	}
	for _, reason := range order {
		list, more := names[reason], ""
		if n := len(list) - maxSkippedShown; n > 0 {
			list, more = list[:maxSkippedShown], fmt.Sprintf(" and %d more", n)
		}
		t.printf("%s: left out, %s: %s%s [%s]\n", dir, skippedText[reason], strings.Join(list, ", "), more, string(reason))
	}
}
