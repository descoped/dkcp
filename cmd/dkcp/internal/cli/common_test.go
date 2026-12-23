package cli

import (
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSafeText(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"plain text is unchanged", "units[3].path: a b", "units[3].path: a b"},
		{"non-ASCII text is unchanged", "blåbærsyltetøy 知識", "blåbærsyltetøy 知識"},
		{"escape sequence", "\x1b[31mred\x1b[0m", `\x1b[31mred\x1b[0m`},
		{"line break", "one\ntwo\r\n", `one\x0atwo\x0d\x0a`},
		{"NUL and DEL", "a\x00b\x7f", `a\x00b\x7f`},
		{"C1 control", "a\u009bb", `a\x9bb`},
		{"bidirectional override", "abc\u202edef", `abc\u{202e}def`},
		{"line separator", "a\u2028b", `a\u{2028}b`},
	} {
		if got := safeText(tc.in); got != tc.want {
			t.Errorf("%s: safeText(%q) = %q, want %q", tc.name, tc.in, got, tc.want)
		}
	}
}

func TestParseInterleaved(t *testing.T) {
	for _, tc := range []struct {
		name       string
		args       []string
		positional string
		json       bool
		key        string
	}{
		{"flags first", []string{"--json", "--key", "k", "a.yaml"}, "a.yaml", true, "k"},
		{"flags last", []string{"a.yaml", "--json", "--key", "k"}, "a.yaml", true, "k"},
		{"flags on both sides", []string{"--json", "a.yaml", "--key=k"}, "a.yaml", true, "k"},
		{"single dash", []string{"a.yaml", "-json"}, "a.yaml", true, ""},
		{"no flags", []string{"a.yaml", "b.yaml"}, "a.yaml b.yaml", false, ""},
		{"everything after -- is positional", []string{"--json", "--", "--key", "a.yaml"}, "--key a.yaml", true, ""},
		{"nothing", nil, "", false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := New("test", strings.NewReader(""), io.Discard, io.Discard)
			fs := flag.NewFlagSet("test", flag.ContinueOnError)
			fs.SetOutput(io.Discard)
			asJSON := fs.Bool("json", false, "")
			key := fs.String("key", "", "")
			positional, exit, stop := app.parseInterleaved(fs, tc.args)
			if stop || exit != ExitOK {
				t.Fatalf("stop %v, exit %d", stop, exit)
			}
			if got := strings.Join(positional, " "); got != tc.positional || *asJSON != tc.json || *key != tc.key {
				t.Errorf("positional %q, json %v, key %q", got, *asJSON, *key)
			}
		})
	}
}

func TestParseInterleavedStops(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		exit int
	}{
		{"an unknown flag is a usage error", []string{"a.yaml", "--nope"}, ExitUsage},
		{"help after a positional argument", []string{"a.yaml", "-h"}, ExitOK},
	} {
		app := New("test", strings.NewReader(""), io.Discard, io.Discard)
		fs := flag.NewFlagSet("test", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		if _, exit, stop := app.parseInterleaved(fs, tc.args); !stop || exit != tc.exit {
			t.Errorf("%s: stop %v, exit %d", tc.name, stop, exit)
		}
	}
}

// TestWrongFlagsEndInTheUsageCode: a flag a command does not have, and a
// flag value of the wrong type, are exit 2 with the code as the last thing
// on standard error, for every new command.
func TestWrongFlagsEndInTheUsageCode(t *testing.T) {
	for _, args := range [][]string{
		{"validate", "--nope"}, {"validate", "--max-diagnostics", "many"}, {"validate", "knowledge.yaml", "--nope"},
		{"hash", "--nope"}, {"keygen", "--nope"}, {"sign", "--nope"}, {"verify", "--nope"}, {"explain", "--nope"},
	} {
		code, out, errOut := run(t, args...)
		want := "dkcp " + args[0] + ": the arguments could not be read [" + CodeUsage + "]\n"
		if code != ExitUsage || out != "" || !strings.HasSuffix(errOut, want) || !strings.Contains(errOut, "usage: dkcp "+args[0]) {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out, errOut)
		}
	}
}

func TestReadBounded(t *testing.T) {
	dir := t.TempDir()
	small := filepath.Join(dir, "small")
	writeFile(t, small, "12345")

	t.Run("a file within the limit is read whole", func(t *testing.T) {
		data, over, r := readBounded(small, 5)
		if r != nil || over || string(data) != "12345" {
			t.Errorf("data %q, over %v, refusal %v", data, over, r)
		}
	})
	t.Run("a file over the limit is cut one byte after it", func(t *testing.T) {
		data, over, r := readBounded(small, 3)
		if r != nil || !over || string(data) != "1234" {
			t.Errorf("data %q, over %v, refusal %v", data, over, r)
		}
	})
	t.Run("a missing file", func(t *testing.T) {
		_, _, r := readBounded(filepath.Join(dir, "absent"), 5)
		if r == nil || r.code != CodeFileUnreadable || r.exit != ExitUsage {
			t.Errorf("refusal %v", r)
		}
	})
	t.Run("a directory is not read", func(t *testing.T) {
		_, _, r := readBounded(dir, 5)
		if r == nil || r.code != CodeFileNotRegular || r.exit != ExitUsage {
			t.Errorf("refusal %v", r)
		}
	})
}

func TestCreateExclusiveNeverOverwrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "key.pem")
	if r := createExclusive(path, []byte("first"), 0o600); r != nil {
		t.Fatal(r)
	}
	r := createExclusive(path, []byte("second"), 0o600)
	if r == nil || r.code != CodeFileExists {
		t.Fatalf("refusal %v", r)
	}
	if got := readFile(t, path); got != "first" {
		t.Errorf("the file was changed: %q", got)
	}
}

func TestCreateExclusiveDoesNotFollowASymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	link := filepath.Join(dir, "key.pem")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("this system does not let the test make a symbolic link: %v", err)
	}
	if r := createExclusive(link, []byte("secret"), 0o600); r == nil || r.code != CodeFileExists {
		t.Fatalf("refusal %v", r)
	}
	if exists(target) {
		t.Error("the file was written through the symbolic link")
	}
}

func TestWriteAtomicReplacesAndLeavesNoTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "knowledge.yaml.sig")
	for _, content := range []string{"first", "second"} {
		if r := writeAtomic(path, []byte(content), 0o644); r != nil {
			t.Fatal(r)
		}
		if got := readFile(t, path); got != content {
			t.Errorf("content %q, want %q", got, content)
		}
	}
	if left := tempFiles(t, dir); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

func TestWriteAtomicReportsAMissingDirectory(t *testing.T) {
	r := writeAtomic(filepath.Join(t.TempDir(), "absent", "x.sig"), []byte("x"), 0o644)
	if r == nil || r.code != CodeWriteFailed || r.exit != ExitUsage {
		t.Errorf("refusal %v", r)
	}
}

func TestFailPrintsTheCodeInTextAndInJSON(t *testing.T) {
	r := refuse(ExitFindings, CodeManifestInvalid, "the manifest %s is invalid", "a\x1b[2Jb")

	var out, errOut strings.Builder
	app := New("test", strings.NewReader(""), &out, &errOut)
	if exit := app.fail("sign", false, r); exit != ExitFindings {
		t.Errorf("exit %d", exit)
	}
	if want := "dkcp sign: the manifest a\\x1b[2Jb is invalid [manifest_invalid]\n"; errOut.String() != want || out.Len() != 0 {
		t.Errorf("stderr %q, stdout %q", errOut.String(), out.String())
	}

	out.Reset()
	errOut.Reset()
	if exit := app.fail("sign", true, r); exit != ExitFindings {
		t.Errorf("exit %d", exit)
	}
	want := "{\n  \"error\": \"manifest_invalid\",\n  \"message\": \"the manifest a\\u001b[2Jb is invalid\"\n}\n"
	if out.String() != want || errOut.Len() != 0 {
		t.Errorf("stdout %q, stderr %q", out.String(), errOut.String())
	}
}

// TestHelpOfEveryNewCommand checks that "dkcp help <command>" prints the
// usage, the flags and the exit codes on standard output, and nothing that
// a terminal would read as a colour code.
func TestHelpOfEveryNewCommand(t *testing.T) {
	for _, name := range []string{"validate", "hash", "keygen", "sign", "verify", "explain"} {
		code, out, errOut := run(t, "help", name)
		if code != ExitOK || errOut != "" {
			t.Errorf("%s: code %d, stderr %q", name, code, errOut)
		}
		for _, want := range []string{"usage: dkcp " + name, "exit codes:", "  0  ", "  2  "} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: the help does not contain %q", name, want)
			}
		}
		if strings.ContainsRune(out, '\x1b') {
			t.Errorf("%s: the help contains an escape character", name)
		}
		// The same text with -h after the command goes to standard error.
		code, out2, errOut2 := run(t, name, "-h")
		if code != ExitOK || out2 != "" || errOut2 != out {
			t.Errorf("%s -h: code %d, stdout %q, stderr differs from the help: %v", name, code, out2, errOut2 != out)
		}
	}
}
