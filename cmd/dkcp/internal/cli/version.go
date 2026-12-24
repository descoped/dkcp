package cli

import (
	"flag"
	"runtime/debug"
)

const versionHelp = `The first line is "dkcp" and the version. The lines after it say which build
this is, as the Go toolchain recorded it in the program:

  commit    the commit it was built from
  modified  whether the working tree had changes that are not in that commit
  go        the version of Go that built it

What the build did not record is "unknown": a build outside a git checkout has
no commit.

With --json the output is one JSON document, and a member that is unknown is
left out:

  {"version": ..., "commit": ..., "modified": false, "go_version": ...}

`

// versionJSON is what "dkcp version --json" prints. A member the build did
// not record is left out, so that a program never reads "unknown" as a
// commit or a missing answer as "not modified".
type versionJSON struct {
	Version   string `json:"version"`
	Commit    string `json:"commit,omitempty"`
	Modified  *bool  `json:"modified,omitempty"`
	GoVersion string `json:"go_version,omitempty"`
}

func versionCommand() *Command {
	return &Command{
		Name:    "version",
		Summary: "Print the version of dkcp and the commit it was built from.",
		Usage:   "[--json]",
		Run: func(app *App, fs *flag.FlagSet, args []string) int {
			asJSON := fs.Bool("json", false, "print one JSON document")
			withHelp(fs, versionHelp+exitCodesHelp("the version was printed", ""))
			if ok, help := app.Parse(fs, args); !ok {
				if help {
					return ExitOK
				}
				return ExitUsage
			}
			out := describeBuild(app.Version, app.BuildInfo)
			if *asJSON {
				if err := app.writeJSON(out, "  "); err != nil {
					return app.fail("version", false, refuse(ExitUsage, CodeWriteFailed, "%v", err))
				}
				return ExitOK
			}
			modified := ""
			if out.Modified != nil {
				modified = "no"
				if *out.Modified {
					modified = "yes"
				}
			}
			// The first line stays as it is: scripts read it.
			app.outf("dkcp %s\n", out.Version)
			app.outf("  commit:    %s\n", orUnknown(out.Commit))
			app.outf("  modified:  %s\n", orUnknown(modified))
			app.outf("  go:        %s\n", orUnknown(out.GoVersion))
			return ExitOK
		},
	}
}

// describeBuild takes the facts about a build from the information the Go
// toolchain puts in the program.
func describeBuild(version string, read func() (*debug.BuildInfo, bool)) versionJSON {
	out := versionJSON{Version: version}
	info, ok := read()
	if !ok {
		return out
	}
	out.GoVersion = info.GoVersion
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			out.Commit = s.Value
		case "vcs.modified":
			if s.Value == "true" || s.Value == "false" {
				modified := s.Value == "true"
				out.Modified = &modified
			}
		}
	}
	return out
}

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}
