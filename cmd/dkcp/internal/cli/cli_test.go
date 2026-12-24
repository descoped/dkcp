package cli

import (
	"bytes"
	"strings"
	"testing"
)

func run(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	app := New("1.2.3", strings.NewReader(""), &out, &errOut)
	return app.Run(args), out.String(), errOut.String()
}

// TestVersion holds the first line, which scripts read. The lines after it
// depend on the build, see TestVersionDescribesTheBuild.
func TestVersion(t *testing.T) {
	for _, arg := range []string{"version", "--version"} {
		code, out, errOut := run(t, arg)
		if code != ExitOK || !strings.HasPrefix(out, "dkcp 1.2.3\n") || errOut != "" {
			t.Errorf("%s: code %d, stdout %q, stderr %q", arg, code, out, errOut)
		}
	}
}

func TestNoArgumentsIsAUsageError(t *testing.T) {
	code, out, errOut := run(t)
	if code != ExitUsage || out != "" || !strings.Contains(errOut, "usage: dkcp <command>") {
		t.Errorf("code %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestUnknownCommandIsAUsageError(t *testing.T) {
	code, _, errOut := run(t, "frobnicate")
	if code != ExitUsage || !strings.Contains(errOut, `unknown command "frobnicate"`) {
		t.Errorf("code %d, stderr %q", code, errOut)
	}
}

func TestHelpListsEveryCommand(t *testing.T) {
	code, out, _ := run(t, "help")
	if code != ExitOK {
		t.Fatalf("code %d", code)
	}
	for _, c := range commands() {
		if !strings.Contains(out, c.Name) || !strings.Contains(out, c.Summary) {
			t.Errorf("help does not list %q", c.Name)
		}
	}
}

func TestCommandHelpGoesToStdout(t *testing.T) {
	code, out, errOut := run(t, "help", "version")
	if code != ExitOK || !strings.Contains(out, "usage: dkcp version") || errOut != "" {
		t.Errorf("code %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestUnknownFlagIsAUsageError(t *testing.T) {
	code, _, errOut := run(t, "version", "--nope")
	if code != ExitUsage || !strings.Contains(errOut, "flag provided but not defined") {
		t.Errorf("code %d, stderr %q", code, errOut)
	}
}
