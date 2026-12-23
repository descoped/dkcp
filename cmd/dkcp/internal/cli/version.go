package cli

import (
	"flag"
	"fmt"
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
			fmt.Fprintln(app.Stdout, "dkcp", app.Version)
			return ExitOK
		},
	}
}
