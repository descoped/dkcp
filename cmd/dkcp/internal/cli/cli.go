// Package cli is the command dispatcher of dkcp. Each command lives in its
// own file and registers itself in commands.
package cli

import (
	"flag"
	"fmt"
	"io"
	"sort"
	"text/tabwriter"
)

// Exit codes. They are part of the tool's contract with CI scripts.
const (
	// ExitOK means the command ran and found nothing to report.
	ExitOK = 0
	// ExitFindings means the command ran and the answer is negative: an
	// invalid manifest, drift, a failed signature, a missed threshold.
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

	commands map[string]*Command
}

// New returns an App with every built-in command registered.
func New(version string, stdin io.Reader, stdout, stderr io.Writer) *App {
	app := &App{Version: version, Stdin: stdin, Stdout: stdout, Stderr: stderr, commands: map[string]*Command{}}
	for _, c := range commands() {
		app.commands[c.Name] = c
	}
	return app
}

// commands lists the built-in commands. A new command is added here.
func commands() []*Command {
	return []*Command{
		explainCommand(),
		hashCommand(),
		keygenCommand(),
		mcpCommand(),
		signCommand(),
		statsCommand(),
		validateCommand(),
		verifyCommand(),
		versionCommand(),
	}
}

// Run dispatches args (without the program name) and returns the exit code.
func (a *App) Run(args []string) int {
	if len(args) == 0 {
		a.usage(a.Stderr)
		return ExitUsage
	}
	switch args[0] {
	case "help", "-h", "--help":
		if len(args) > 1 {
			return a.commandHelp(args[1])
		}
		a.usage(a.Stdout)
		return ExitOK
	case "--version":
		args[0] = "version"
	}
	cmd, ok := a.commands[args[0]]
	if !ok {
		fmt.Fprintf(a.Stderr, "dkcp: unknown command %q\n\n", args[0])
		a.usage(a.Stderr)
		return ExitUsage
	}
	fs := a.flagSet(cmd)
	return cmd.Run(a, fs, args[1:])
}

// Parse parses args with fs and reports a usage error in the tool's own
// format. It returns false when the command must stop with ExitUsage, and
// sets help when the user asked for the command's help text.
func (a *App) Parse(fs *flag.FlagSet, args []string) (ok, help bool) {
	switch err := fs.Parse(args); err {
	case nil:
		return true, false
	case flag.ErrHelp:
		return false, true
	default:
		return false, false
	}
}

func (a *App) flagSet(cmd *Command) *flag.FlagSet {
	fs := flag.NewFlagSet("dkcp "+cmd.Name, flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	fs.Usage = func() {
		fmt.Fprintf(a.Stderr, "usage: dkcp %s %s\n\n%s\n", cmd.Name, cmd.Usage, cmd.Summary)
		if hasFlags(fs) {
			fmt.Fprintln(a.Stderr, "\nflags:")
			fs.PrintDefaults()
		}
	}
	return fs
}

func hasFlags(fs *flag.FlagSet) bool {
	n := 0
	fs.VisitAll(func(*flag.Flag) { n++ })
	return n > 0
}

func (a *App) commandHelp(name string) int {
	cmd, ok := a.commands[name]
	if !ok {
		fmt.Fprintf(a.Stderr, "dkcp: unknown command %q\n", name)
		return ExitUsage
	}
	// Running the command with -h lets it declare its flags before the help
	// text is printed, so the two can never disagree.
	fs := a.flagSet(cmd)
	fs.SetOutput(a.Stdout)
	fs.Usage = func() {
		fmt.Fprintf(a.Stdout, "usage: dkcp %s %s\n\n%s\n", cmd.Name, cmd.Usage, cmd.Summary)
		if hasFlags(fs) {
			fmt.Fprintln(a.Stdout, "\nflags:")
			fs.PrintDefaults()
		}
	}
	cmd.Run(a, fs, []string{"-h"})
	return ExitOK
}

func (a *App) usage(w io.Writer) {
	fmt.Fprintln(w, "dkcp reads, validates, queries and verifies Knowledge Context Protocol manifests.")
	fmt.Fprintln(w, "\nusage: dkcp <command> [arguments]\n\ncommands:")
	names := make([]string, 0, len(a.commands))
	for name := range a.commands {
		names = append(names, name)
	}
	sort.Strings(names)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, name := range names {
		fmt.Fprintf(tw, "  %s\t%s\n", name, a.commands[name].Summary)
	}
	tw.Flush()
	fmt.Fprintln(w, "\nRun \"dkcp help <command>\" for a command's arguments and flags.")
}
