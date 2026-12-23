// Command dkcp is the command-line tool of dkcp.
package main

import (
	"os"

	"github.com/descoped/dkcp/cmd/dkcp/internal/cli"
)

// version is set at release time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	app := cli.New(version, os.Stdin, os.Stdout, os.Stderr)
	os.Exit(app.Run(os.Args[1:]))
}
