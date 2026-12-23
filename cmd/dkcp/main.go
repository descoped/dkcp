// Command dkcp is the command-line tool of dkcp.
package main

import (
	"fmt"
	"os"
)

// version is set at release time with -ldflags.
var version = "dev"

func main() {
	if len(os.Args) == 2 && (os.Args[1] == "version" || os.Args[1] == "--version") {
		fmt.Println("dkcp", version)
		return
	}
	fmt.Fprintln(os.Stderr, "dkcp: no commands yet; see CHANGELOG.md")
	os.Exit(2)
}
