// Package cli is the command dispatcher of dkcp. Each command lives in its
// own file and registers itself in commands.
package cli

import (
	"flag"
	"io"
	"runtime/debug"
	"sort"
	"strings"
	"text/tabwriter"
	"time"
)

// Exit codes. They are part of the tool's contract with CI scripts.
const (
	// ExitOK means the command ran and found nothing to report.
	ExitOK = 0
	// ExitFindings means the command ran and the answer is negative: an
	// invalid manifest, drift, a failed signature, a missed threshold, a
	// question that no unit answers.
	ExitFindings = 1
	// ExitUsage means the command could not run: bad arguments, a file that
	// cannot be read, an internal error.
	ExitUsage = 2
)

// Command is one subcommand of dkcp.
type Command struct {
	// Name is the word after "dkcp".
	Name string
	// Summary is one line for the command list.
	Summary string
	// Usage is the argument synopsis shown after the command name.
	Usage string
	// Run executes the command with the arguments after its name and returns
	// an exit code. Flags are declared on fs before parsing.
	Run func(app *App, fs *flag.FlagSet, args []string) int
}

// App holds what every command needs: the streams and the version.
type App struct {
	Version string
	Stdin   io.Reader
	Stdout  io.Writer
	Stderr  io.Writer
	// BuildInfo returns what the Go toolchain recorded about this program.
	// It is debug.ReadBuildInfo, except in a test.
	BuildInfo func() (*debug.BuildInfo, bool)

	commands map[string]*Command
}

// New returns an App with every built-in command registered.
func New(version string, stdin io.Reader, stdout, stderr io.Writer) *App {
	app := &App{Version: version, Stdin: stdin, Stdout: stdout, Stderr: stderr, BuildInfo: debug.ReadBuildInfo, commands: map[string]*Command{}}
	for _, c := range commands() {
		app.commands[c.Name] = c
	}
	return app
}

// commands lists the built-in commands. A new command is added here.
func commands() []*Command {
	return []*Command{
		acceptCommand(),
		authorityCommand(),
		checkCommand(),
		draftCommand(),
		evalCommand(),
		explainCommand(),
		federationCommand(),
		hashCommand(),
		indexCommand(),
		initCommand(),
		keygenCommand(),
		mcpCommand(),
		queryCommand(),
		renderCommand(),
		reviewCommand(),
		signCommand(),
		statsCommand(),
		summarizeCommand(),
		syncCommand(),
		tuneCommand(),
		validateCommand(),
		verifyCommand(),
		versionCommand(),
	}
}

// Run dispatches args (without the program name) and returns the exit code.
func (a *App) Run(args []string) int {
	if len(args) == 0 {
		a.usage(a.err())
		return ExitUsage
	}
	switch args[0] {
	case "help", "-h", "--help":
		if len(args) > 1 {
			return a.commandHelp(args[1], args[2:]...)
		}
		a.usage(a.out())
		return ExitOK
	case "--version":
		args[0] = "version"
	}
	cmd, ok := a.commands[args[0]]
	if !ok {
		a.errf("dkcp: unknown command %q\n\n", args[0])
		a.usage(a.err())
		return ExitUsage
	}
	fs := a.flagSet(cmd)
	return cmd.Run(a, fs, args[1:])
}

// Parse parses args with fs and reports a usage error in the tool's own
// format. It returns false when the command must stop with ExitUsage, and
// sets help when the user asked for the command's help text.
func (a *App) Parse(fs *flag.FlagSet, args []string) (ok, help bool) {
	// The flag package prints its error as it is, and the error repeats
	// the argument it could not read. It is silenced while it parses; the
	// error is then printed on one line, and the usage after it.
	out, usage := fs.Output(), fs.Usage
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	err := fs.Parse(args)
	fs.SetOutput(out)
	fs.Usage = usage
	switch err {
	case nil:
		return true, false
	case flag.ErrHelp:
		fs.Usage()
		return false, true
	default:
		a.errf("%v\n", err)
		fs.Usage()
		return false, false
	}
}

func (a *App) flagSet(cmd *Command) *flag.FlagSet {
	fs := flag.NewFlagSet("dkcp "+cmd.Name, flag.ContinueOnError)
	// The flag package prints the arguments it could not read; they go
	// through the same escaping as everything else.
	fs.SetOutput(a.errText())
	fs.Usage = func() { commandUsage(a.err(), cmd, fs) }
	return fs
}

func hasFlags(fs *flag.FlagSet) bool {
	n := 0
	fs.VisitAll(func(*flag.Flag) { n++ })
	return n > 0
}

func (a *App) commandHelp(name string, more ...string) int {
	cmd, ok := a.commands[name]
	if !ok {
		a.errf("dkcp: unknown command %q\n", name)
		return ExitUsage
	}
	if name == "eval" && len(more) > 0 && more[0] == evalGenerateWord {
		cmd = newEvalGenerateCommand(time.Now)
	}
	// Running the command with -h lets it declare its flags before the help
	// text is printed, so the two can never disagree.
	fs := a.flagSet(cmd)
	fs.SetOutput(a.outText())
	fs.Usage = func() { commandUsage(a.out(), cmd, fs) }
	cmd.Run(a, fs, []string{"-h"})
	return ExitOK
}

// commandUsage prints the synopsis of a command and its flags. The flags
// are printed by the flag package, on the output the flag set has.
func commandUsage(t terminal, cmd *Command, fs *flag.FlagSet) {
	t.printf("usage: dkcp %s %s\n\n%s\n", cmd.Name, trusted(cmd.Usage), trusted(cmd.Summary))
	if hasFlags(fs) {
		t.printf("\nflags:\n")
		fs.PrintDefaults()
	}
}

func (a *App) usage(t terminal) {
	t.printf("dkcp validates, queries, signs and serves Knowledge Context Protocol manifests.\n")
	t.printf("\nusage: dkcp <command> [arguments]\n\ncommands:\n")
	names := make([]string, 0, len(a.commands))
	for name := range a.commands {
		names = append(names, name)
	}
	sort.Strings(names)
	var table strings.Builder
	tw := tabwriter.NewWriter(&table, 0, 0, 2, ' ', 0)
	for _, name := range names {
		tw.Write([]byte("  " + name + "\t" + a.commands[name].Summary + "\n"))
	}
	tw.Flush()
	t.printf("%s", trusted(table.String()))
	t.printf("\nRun \"dkcp help <command>\" for the arguments and flags of a command.\n")
}
