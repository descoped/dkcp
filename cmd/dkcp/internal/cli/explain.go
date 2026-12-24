package cli

import (
	"flag"

	"github.com/descoped/dkcp/cmd/dkcp/internal/codes"
)

const explainHelp = `The entry is the one docs/diagnostics.md has for the code: its severity, the
package that declares it, what it means, and the section of the
specification or the finding its declaration cites. A code that two
packages declare has two entries.

`

func explainCommand() *Command {
	return &Command{
		Name:    "explain",
		Summary: "Say what a diagnostic, refusal or warning code means.",
		Usage:   "<code>",
		Run: func(app *App, fs *flag.FlagSet, args []string) int {
			withHelp(fs, explainHelp+exitCodesHelp("the code is known", "no package declares the code"))
			positional, exit, stop := app.parseInterleaved(fs, args)
			if stop {
				return exit
			}
			if len(positional) != 1 {
				return app.fail("explain", false, refuse(ExitUsage, CodeUsage, "name one code, got %d arguments", len(positional)))
			}
			entries := codes.Lookup(positional[0])
			if len(entries) == 0 {
				return app.fail("explain", false, refuse(ExitFindings, CodeUnknownCode,
					"%q is not a code of dkcp; docs/diagnostics.md lists them all", positional[0]))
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
