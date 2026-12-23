//go:build unix

package integrity

import (
	"os"
	"path/filepath"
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
