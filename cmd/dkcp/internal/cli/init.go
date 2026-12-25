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

var initHelp = `Generates a manifest from the documents of a directory, with one unit per file and
without an LLM. The id is derived from the path, intent from the first heading and
the description of the document, or its first paragraph, depends_on from the relative
links between the documents, and content_hash and hints from the content. Every unit
has the marker x-dkcp-review: scaffold. Edit the fields, intent first, and run
"dkcp accept" for each unit.

Without --write, the manifest is printed to standard output, and notes to standard
error. With --write, it is written to knowledge.yaml in the directory. An existing
manifest is never overwritten.

Default patterns, replaced by --include:

  ` + strings.Join(patternLines(scaffold.DefaultIncludes()), "\n  ") + `

"*" and "?" match inside one path segment, and "**" matches any number of
segments. A pattern that names a directory, such as "docs/", matches all files in
it. Matching is case-sensitive. A file of an unknown type, such as an image, is
included only by a pattern that ends in literal text ("docs/*.png").

Excluded at any depth, unless an --include pattern names the directory: every
directory whose name starts with a dot, and these:

  ` + strings.Join(patternLines(scaffold.ExcludedDirectories()), "\n  ") + `

Always excluded: symbolic links, a directory with its own knowledge.yaml, and a
name that is not a valid file name on every platform. Excluded files and
directories are listed, except directories that start with a dot and matches of
--exclude. .gitignore is not read; use --exclude. "dkcp check" scans for new files
with the same rules. The patterns of --include and --exclude are written to the
manifest (x-dkcp-scan), and "dkcp check" reads them there.

With --omit-computed, the manifest has no content_hash, no hints and no updated
date, so a change of a document does not change it. "dkcp sync" adds none, and
"dkcp check" does not report them as missing. "dkcp query" and "dkcp mcp" estimate
the tokens from the file sizes. Without a hash, "dkcp check" cannot detect that the
content changed after the review, and a signature does not cover the documents.

Hashes and signatures cover exact bytes. Disable line ending conversion by Git in
.gitattributes, and also set -text or eol=lf for the documents:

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
		Summary: "Generate a manifest from existing documents.",
		Usage:   "[--write] [--project <name>] [--omit-computed] [--include <pattern>]... [--exclude <pattern>]... [--max-hash-bytes <n>] [--max-hash-entries <n>] [--max-file-bytes <n>] [--max-unit-entries <n>] [directory]",
		Run: func(app *App, fs *flag.FlagSet, args []string) int {
			return runInit(app, fs, args, now)
		},
	}
}

func runInit(app *App, fs *flag.FlagSet, args []string, now func() time.Time) int {
	write := fs.Bool("write", false, "write the manifest to "+defaultManifest+" in the directory")
	name := fs.String("project", "", "project `name` (default: the name of the directory)")
	omit := fs.Bool("omit-computed", false, "write no hashes, sizes and token estimates, now and in later syncs (x-dkcp-computed: omit)")
	scan := scanFlags(fs)
	limits := limitFlags(fs)
	withHelp(fs, initHelp+exitCodesHelp(
		"the manifest was printed or written",
		"no file in the directory matches the patterns"))
	positional, exit, stop := app.parseInterleaved(fs, args)
	if stop {
		return exit
	}
	fail := func(r *refusal) int { return app.fail("init", false, r) }
	dir := "."
	switch {
	case len(positional) > 1:
		return fail(refuse(ExitUsage, CodeUsage, "at most one directory is allowed, got %d", len(positional)))
	case len(positional) == 1:
		dir = positional[0]
	}
	files, r := limits()
	if r != nil {
		return fail(r)
	}
	if setFlags(fs)["project"] && strings.TrimSpace(*name) == "" {
		return fail(refuse(ExitUsage, CodeUsage, "--project is empty; omit it to use the name of the directory"))
	}
	if *name == "" {
		abs, err := realPath(dir)
		if err != nil {
			return fail(refuse(ExitUsage, CodeFileUnreadable, "%s: %v", dir, underlying(err)))
		}
		if *name = filepath.Base(abs); filepath.Dir(abs) == abs {
			return fail(refuse(ExitUsage, CodeUsage, "no project name can be derived from %s; set --project", dir))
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
			return fail(refuse(ExitUsage, CodeFileExists, "%s already exists and is not overwritten", path))
		}
	}
	opts := scan()
	opts.MaxEntries = files.MaxDirEntries
	ctx, cancel := interruptContext()
	defer cancel()
	made, err := scaffold.Build(ctx, scaffold.Options{Root: root, Project: *name, Now: now(), Scan: opts, OmitComputed: *omit, Files: files})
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
		app.outf("%s: %s written, each with x-dkcp-review: scaffold; review them, then run \"dkcp accept\"\n", path, plural(made.Units, "unit"))
	} else {
		app.errf("%s: %s, not written; write with --write\n", path, plural(made.Units, "unit"))
	}
	return ExitOK
}

// maxSkippedShown is the most names listed for one reason.
const maxSkippedShown = 5

// skippedText says in words why something was left out.
var skippedText = map[scaffold.Reason]string{
	scaffold.ReasonDirectoryExcluded: "dependency and build output directories",
	scaffold.ReasonNestedManifest:    "directories with their own manifest",
	scaffold.ReasonNotRegularFile:    "symbolic links and other non-regular files",
	scaffold.ReasonNameUnusable:      "names that are not valid unit paths on every platform",
	scaffold.ReasonTypeUnknown:       "files of unknown type",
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
		t.printf("%s: excluded %s: %s%s [%s]\n", dir, skippedText[reason], strings.Join(list, ", "), more, string(reason))
	}
}
