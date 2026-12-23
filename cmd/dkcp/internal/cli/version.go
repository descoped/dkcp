package cli

import (
	"flag"
)

func versionCommand() *Command {
	return &Command{
		Name:    "version",
		Summary: "Print the version of dkcp.",
		Run: func(app *App, fs *flag.FlagSet, args []string) int {
			if ok, help := app.Parse(fs, args); !ok {
				if help {
					return ExitOK
				}
				return ExitUsage
			}
			app.outf("dkcp %s\n", app.Version)
			return ExitOK
		},
	}
}
