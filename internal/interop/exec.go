package interop

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

// Env is where the tools run.
type Env struct {
	// Root is the repository root, the working directory of every tool. Absolute.
	Root string
	// Work is the build directory that `just interop-setup` fills (.interop). Absolute.
	Work string
	// Home is an empty directory given to every tool as its home directory, so that no tool reads the user's
	// trusted keys, usage database or configuration. Absolute.
	Home string
	// Timeout bounds one run of a tool.
	Timeout time.Duration
}

// maxOutput bounds what the harness keeps of one output stream of a tool.
const maxOutput = 16 << 20

// environ is the environment of every tool: the caller's PATH and a fixed locale, time zone and home.
func (e Env) environ() []string {
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + e.Home,
		"TZ=UTC",
		"LANG=en_US.UTF-8",
		"LC_ALL=en_US.UTF-8",
		"PYTHONUTF8=1",
		"PYTHONDONTWRITEBYTECODE=1",
	}
	for _, name := range []string{"JAVA_HOME", "TMPDIR", "SystemRoot"} {
		if v := os.Getenv(name); v != "" {
			env = append(env, name+"="+v)
		}
	}
	return env
}

// run starts one process in the repository root and waits for it. A non-zero exit status is a result, not an
// error.
func (e Env) run(ctx context.Context, name string, args ...string) (Raw, error) {
	return e.runIn(ctx, e.Root, name, args...)
}

// runIn is run with another working directory.
func (e Env) runIn(ctx context.Context, dir, name string, args ...string) (Raw, error) {
	return e.runWith(ctx, nil, dir, name, args...)
}

// runWith is runIn with something to read on standard input.
func (e Env) runWith(ctx context.Context, stdin io.Reader, dir, name string, args ...string) (Raw, error) {
	timeout := e.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Stdin = stdin
	cmd.Env = e.environ()
	var stdout, stderr limitedBuffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		// No answer in time is something the tool did, so it is a result. The caller's own cancellation is not.
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return Raw{TimedOut: timeout}, nil
		}
		return Raw{}, ctx.Err()
	}
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return Raw{}, fmt.Errorf("%s: %w", filepath.Base(name), err)
		}
		code = exit.ExitCode()
	}
	if stdout.over || stderr.over {
		return Raw{}, fmt.Errorf("%s: output over %d bytes", filepath.Base(name), maxOutput)
	}
	return Raw{ExitCode: &code, Stdout: e.scrub(stdout.Bytes()), Stderr: e.scrub(stderr.Bytes())}, nil
}

// scrub replaces the absolute paths of the repository root and of the temporary home by <root> and <home>, in
// both their given and their symlink-resolved forms, so that records are the same in every checkout.
func (e Env) scrub(b []byte) []byte {
	return replacePaths(b, map[string]string{e.Root: "<root>", e.Home: "<home>"})
}

// replacePaths replaces each directory, in its given and its symlink-resolved form, by its placeholder. The
// longest path goes first: one directory may lie inside another, and on macOS the resolved form of a temporary
// directory (/private/var/...) contains the given form (/var/...).
func replacePaths(b []byte, placeholders map[string]string) []byte {
	type form struct{ path, with string }
	var forms []form
	for dir, with := range placeholders {
		if dir == "" {
			continue
		}
		forms = append(forms, form{dir, with})
		if resolved, err := filepath.EvalSymlinks(dir); err == nil && resolved != dir {
			forms = append(forms, form{resolved, with})
		}
	}
	slices.SortFunc(forms, func(x, y form) int {
		return cmp.Or(cmp.Compare(len(y.path), len(x.path)), cmp.Compare(x.path, y.path))
	})
	for _, f := range forms {
		b = bytes.ReplaceAll(b, []byte(f.path), []byte(f.with))
	}
	return b
}

// limitedBuffer keeps at most maxOutput bytes and remembers whether more arrived.
type limitedBuffer struct {
	bytes.Buffer
	over bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := maxOutput - b.Len(); len(p) > room {
		b.over = true
		if room > 0 {
			b.Buffer.Write(p[:room])
		}
		return len(p), nil
	}
	return b.Buffer.Write(p)
}

// ansi matches the SGR escape sequences the reference tools colour their output with.
var ansi = regexp.MustCompile("\x1b\\[[0-9;]*m")

// stripANSI removes colour codes.
func stripANSI(s string) string {
	return ansi.ReplaceAllString(s, "")
}
