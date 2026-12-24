package cli

import (
	"flag"

	"github.com/descoped/dkcp/cmd/dkcp/internal/codes"
)

const explainHelp = `Prints the entry of a code in docs/diagnostics.md: the severity, the package that
declares the code, a description, and the referenced sections of the specification
or findings. A code that several packages declare has one entry per package.

`

func explainCommand() *Command {
	return &Command{
		Name:    "explain",
		Summary: "Describe a diagnostic code.",
		Usage:   "<code>",
		Run: func(app *App, fs *flag.FlagSet, args []string) int {
			withHelp(fs, explainHelp+exitCodesHelp("the code exists", "the code does not exist"))
			positional, exit, stop := app.parseInterleaved(fs, args)
			if stop {
				return exit
			}
			if len(positional) != 1 {
				return app.fail("explain", false, refuse(ExitUsage, CodeUsage, "exactly one code is required, got %d arguments", len(positional)))
			}
			entries := codes.Lookup(positional[0])
			if len(entries) == 0 {
				return app.fail("explain", false, refuse(ExitFindings, CodeUnknownCode,
					"%q is not a dkcp code; docs/diagnostics.md lists all codes", positional[0]))
			}
			for i, e := range entries {
				if i > 0 {
					app.outf("\n")
				}
				// The description is generated from this program's own source.
				app.outf("%s", trusted(e.Format()))
			}
			return ExitOK
		},
	}
}
