package cli

import (
	"bytes"
	"runtime/debug"
	"strings"
	"testing"
)

// TestVersionDescribesTheBuild gives the command the build information
// itself: the one of the test program depends on how the tests were built.
func TestVersionDescribesTheBuild(t *testing.T) {
	const commit = "0123456789abcdef0123456789abcdef01234567"
	build := func(settings ...debug.BuildSetting) *debug.BuildInfo {
		return &debug.BuildInfo{GoVersion: "go1.99.1", Settings: settings}
	}
	revision := debug.BuildSetting{Key: "vcs.revision", Value: commit}
	for _, tc := range []struct {
		name       string
		info       *debug.BuildInfo
		text, json string
	}{
		{"a clean tree", build(revision, debug.BuildSetting{Key: "vcs.modified", Value: "false"}),
			"dkcp 1.2.3\n  commit:    " + commit + "\n  modified:  no\n  go:        go1.99.1\n",
			"{\n  \"version\": \"1.2.3\",\n  \"commit\": \"" + commit + "\",\n  \"modified\": false,\n  \"go_version\": \"go1.99.1\"\n}\n"},
		{"a changed tree", build(revision, debug.BuildSetting{Key: "vcs.modified", Value: "true"}),
			"dkcp 1.2.3\n  commit:    " + commit + "\n  modified:  yes\n  go:        go1.99.1\n",
			"{\n  \"version\": \"1.2.3\",\n  \"commit\": \"" + commit + "\",\n  \"modified\": true,\n  \"go_version\": \"go1.99.1\"\n}\n"},
		{"no version control", build(),
			"dkcp 1.2.3\n  commit:    unknown\n  modified:  unknown\n  go:        go1.99.1\n",
			"{\n  \"version\": \"1.2.3\",\n  \"go_version\": \"go1.99.1\"\n}\n"},
		{"no build information", nil,
			"dkcp 1.2.3\n  commit:    unknown\n  modified:  unknown\n  go:        unknown\n",
			"{\n  \"version\": \"1.2.3\"\n}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, call := range []struct {
				want string
				args []string
			}{
				{tc.text, []string{"version"}},
				{tc.text, []string{"--version"}},
				{tc.json, []string{"version", "--json"}},
			} {
				var out, errOut bytes.Buffer
				app := New("1.2.3", strings.NewReader(""), &out, &errOut)
				app.BuildInfo = func() (*debug.BuildInfo, bool) { return tc.info, tc.info != nil }
				if code := app.Run(call.args); code != ExitOK || out.String() != call.want || errOut.Len() != 0 {
					t.Errorf("%v: code %d, stderr %q, stdout\n%s\nwant\n%s", call.args, code, errOut.String(), out.String(), call.want)
				}
			}
		})
	}
}
