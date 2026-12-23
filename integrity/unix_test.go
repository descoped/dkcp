//go:build unix

package integrity

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Rule: only regular files are read. A named pipe is never opened, because
// opening one blocks until a writer appears.
func TestNamedPipeIsNotOpened(t *testing.T) {
	root, dir := newTree(t, map[string]string{"unit/a.md": "a\n"})
	plain, err := HashDir(bg, root, "unit", SHA256)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "unit", "pipe"), 0o644); err != nil {
		t.Skipf("cannot create a named pipe here: %v", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		// As the unit path it is refused.
		if _, err := Hash(bg, root, "unit/pipe", SHA256); codeOf(err) != CodeNotRegular {
			t.Errorf("a named pipe as the unit path: %v, want code %s", err, CodeNotRegular)
		}
		if _, err := HashFile(bg, root, "unit/pipe", SHA256); codeOf(err) != CodeNotRegular {
			t.Errorf("HashFile of a named pipe: %v, want code %s", err, CodeNotRegular)
		}
		if r := Verify(bg, root, "unit/pipe", Digest{SHA256, emptySHA256}); r.Code != CodeNotRegular {
			t.Errorf("Verify of a named pipe: %+v", r)
		}
		// Inside a directory it is skipped, like every entry that is not a
		// regular file.
		got, err := HashDir(bg, root, "unit", SHA256)
		if err != nil || got != plain {
			t.Errorf("a named pipe inside the directory: %v, %v, want %v", got, err, plain)
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("hashing blocked on the named pipe")
	}
}

// Rule: a path the operating system refuses is an error with a code.
func TestPathWithNUL(t *testing.T) {
	root, _ := newTree(t, map[string]string{"a.md": "a\n"})
	r := Verify(bg, root, "a\x00.md", Digest{SHA256, emptySHA256})
	if r.Status != StatusError || r.Code != CodeUnreadable {
		t.Fatalf("%+v, want code %s", r, CodeUnreadable)
	}
}

// Rule: a file or directory that is replaced by a named pipe after its type
// was read, and before it is opened, ends the run with a code. A plain open
// of a pipe waits for a writer and would hang the run.
func TestEntrySwappedForNamedPipe(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		unit  string
		swap  string // the path replaced by a pipe just before it is opened
		code  string
	}{
		{"file unit", map[string]string{"a.md": "a\n"}, "a.md", "a.md", CodeNotRegular},
		{"file in a directory", map[string]string{"unit/a.md": "a\n", "unit/b.md": "b\n"}, "unit", "unit/b.md", CodeNotRegular},
		{"file in a subdirectory", map[string]string{"unit/sub/x.md": "x\n"}, "unit", "unit/sub/x.md", CodeNotRegular},
		{"subdirectory", map[string]string{"unit/a.md": "a\n", "unit/sub/x.md": "x\n"}, "unit", "unit/sub", CodeNotDirectory},
		{"directory unit", map[string]string{"unit/a.md": "a\n"}, "unit", "unit", CodeNotDirectory},
	}
	ran := 0
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root, dir := newTree(t, c.files)
			pipe := filepath.Join(dir, filepath.FromSlash(c.swap))
			w, err := Hasher{}.newWalker(bg, root, c.unit, SHA256)
			if err != nil {
				t.Fatal(err)
			}
			swapped := false
			w.beforeOpen = func(osName string) {
				if swapped || osName != filepath.FromSlash(c.swap) {
					return
				}
				swapped = true
				if err := os.RemoveAll(pipe); err != nil {
					t.Error(err)
				}
				if err := syscall.Mkfifo(pipe, 0o644); err != nil {
					t.Errorf("cannot create a named pipe here: %v", err)
				}
			}
			done := make(chan error, 1)
			go func() {
				_, _, err := w.run(c.unit, wantEither)
				done <- err
			}()
			select {
			case err := <-done:
				if !swapped {
					t.Fatal("the entry was never swapped: the test did not test anything")
				}
				if codeOf(err) != c.code {
					t.Fatalf("error = %v, want code %s", err, c.code)
				}
			case <-time.After(10 * time.Second):
				// Let the blocked open return, so the goroutine ends and
				// the directory can be removed.
				if wr, err := os.OpenFile(pipe, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
					wr.Close()
				}
				t.Fatal("the run hung on the named pipe")
			}
		})
		ran++
	}
	if ran != 5 {
		t.Fatalf("ran %d cases, want 5", ran)
	}
}

// Rule: opening without waiting does not change what is read from a regular
// file or listed from a directory.
func TestOpenReadRegularFile(t *testing.T) {
	root, _ := newTree(t, map[string]string{"d/a.md": "abc"})
	f, err := openRead(root, filepath.Join("d", "a.md"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	buf := make([]byte, 8)
	n, err := f.Read(buf)
	if err != nil || string(buf[:n]) != "abc" {
		t.Fatalf("read %q, %v", buf[:n], err)
	}
	if n, err := f.Read(buf); n != 0 || err == nil {
		t.Fatalf("at the end of the file: %d, %v, want 0 and io.EOF", n, err)
	}
	d, err := openRead(root, "d")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if entries, err := d.ReadDir(-1); err != nil || len(entries) != 1 {
		t.Fatalf("entries %v, %v", entries, err)
	}
}

// openDescriptors counts the file descriptors the process has open.
func openDescriptors(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("/dev/fd")
	if err != nil {
		t.Skipf("cannot list the open file descriptors here: %v", err)
	}
	return len(entries)
}

// Rule: a walk holds one handle for each level of directories it is in and
// nothing else, so the number of open files is bounded by MaxDepth, and
// every handle is closed when the run ends, with a digest or with an error
// at any point.
func TestOneHandlePerLevelAndNoneLeftOpen(t *testing.T) {
	const depth = 40
	chain := strings.Repeat("d/", depth)
	files := map[string]string{
		"unit/" + chain + "f.txt":   "deepest\n",
		"unit/" + chain + "g.txt":   "beside it\n",
		"unit/d/d/side/a.txt":       "a side branch\n",
		"unit/d/d/d/d/d/hollow/":    "",
		"unit/" + chain + "e/z.txt": "one level deeper\n",
	}
	deepest := filepath.FromSlash("unit/" + chain + "f.txt")
	deepestDir := filepath.Dir(deepest)

	cases := []struct {
		name string
		h    Hasher
		// at runs just before the deepest file is opened.
		at   func(t *testing.T, dir string, cancel context.CancelFunc)
		code string
	}{
		{"a digest", Hasher{}, nil, ""},
		{"a file over the size limit", Hasher{MaxFileSize: 9}, nil, CodeTooLarge},
		{"a tree over the entry limit", Hasher{MaxEntries: depth}, nil, CodeTooManyFiles},
		{"a tree over the depth limit", Hasher{MaxDepth: depth / 2}, nil, CodeTreeTooDeep},
		{"cancelled at the deepest file", Hasher{}, func(_ *testing.T, _ string, cancel context.CancelFunc) { cancel() }, CodeCancelled},
		{"the deepest file became a pipe", Hasher{}, func(t *testing.T, dir string, _ context.CancelFunc) {
			pipe := filepath.Join(dir, deepest)
			if err := os.Remove(pipe); err != nil {
				t.Error(err)
			}
			if err := syscall.Mkfifo(pipe, 0o644); err != nil {
				t.Errorf("cannot create a named pipe here: %v", err)
			}
		}, CodeNotRegular},
		{"the deepest file became a link", Hasher{}, func(t *testing.T, dir string, _ context.CancelFunc) {
			link := filepath.Join(dir, deepest)
			if err := os.Remove(link); err != nil {
				t.Error(err)
			}
			if err := os.Symlink("g.txt", link); err != nil {
				t.Error(err)
			}
		}, CodeUnreadable},
		{"the deepest file is gone", Hasher{}, func(t *testing.T, dir string, _ context.CancelFunc) {
			if err := os.Remove(filepath.Join(dir, deepest)); err != nil {
				t.Error(err)
			}
		}, CodeNotFound},
	}
	ran := 0
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root, dir := newTree(t, files)
			ctx, cancel := context.WithCancel(bg)
			defer cancel()
			w, err := c.h.newWalker(ctx, root, "unit", SHA256)
			if err != nil {
				t.Fatal(err)
			}
			before := openDescriptors(t)
			peak, reached := 0, false
			w.beforeOpen = func(osName string) {
				if n := openDescriptors(t) - before; n > peak {
					peak = n
				}
				if osName == deepest && !reached {
					reached = true
					// The unit and the directories down to this file.
					if n := openDescriptors(t) - before; n != depth+1 {
						t.Errorf("%d handles are open at depth %d (%s), want %d", n, depth, deepestDir, depth+1)
					}
					if c.at != nil {
						c.at(t, dir, cancel)
					}
				}
			}
			_, _, err = w.run("unit", wantEither)
			if codeOf(err) != c.code {
				t.Fatalf("error = %v, want code %q", err, c.code)
			}
			if c.at != nil && !reached {
				t.Fatal("the deepest file was never reached: the test did not test anything")
			}
			// One level below the deepest file there is one more directory.
			if peak > depth+2 {
				t.Errorf("%d handles were open at once, want at most %d", peak, depth+2)
			}
			if after := openDescriptors(t); after != before {
				t.Errorf("%d file descriptors are open after the run, %d before it", after, before)
			}
		})
		ran++
	}
	if ran != 8 {
		t.Fatalf("ran %d cases, want 8", ran)
	}
}

// Rule: opening a directory never waits. os.Root.OpenRoot opens the last
// element of a path as a file and blocks on a named pipe; the walk opens
// "name/." so that the name is opened as a directory.
func TestOpenDirNeverWaitsOnANamedPipe(t *testing.T) {
	root, dir := newTree(t, map[string]string{"unit/a.md": "a\n"})
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o644); err != nil {
		t.Skipf("cannot create a named pipe here: %v", err)
	}
	if err := os.Symlink("pipe", filepath.Join(dir, "link-to-pipe")); err != nil {
		t.Skip(err)
	}
	w, err := Hasher{}.newWalker(bg, root, "unit", SHA256)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, name := range []string{"pipe", "link-to-pipe"} {
			handle, err := w.openDir(root, name, name)
			if codeOf(err) != CodeNotDirectory {
				t.Errorf("openDir(%s) = %v, want code %s", name, err, CodeNotDirectory)
			}
			if handle != nil {
				handle.Close()
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		if wr, err := os.OpenFile(filepath.Join(dir, "pipe"), os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			wr.Close()
		}
		t.Fatal("opening a directory blocked on the named pipe")
	}
}
