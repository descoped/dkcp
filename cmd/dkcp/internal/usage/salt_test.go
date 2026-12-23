package usage

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// noHardLinks makes the package behave as on a file system without hard
// links (FAT, some network shares) until the test ends.
func noHardLinks(t *testing.T) {
	t.Helper()
	old := linkFile
	linkFile = func(string, string) error { return errors.ErrUnsupported }
	t.Cleanup(func() { linkFile = old })
}

// shortSaltWait shortens the wait for an incomplete salt file.
func shortSaltWait(t *testing.T, d time.Duration) {
	t.Helper()
	old := saltWait
	saltWait = d
	t.Cleanup(func() { saltWait = old })
}

func saltDir(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "usage.db"+SaltSuffix)
}

// Without hard links the salt file is created under its name, exclusively:
// the result is the same file, and no temporary file stays behind.
func TestSaltWithoutHardLinks(t *testing.T) {
	noHardLinks(t)
	ctx := context.Background()
	path := saltDir(t)
	first, err := loadOrCreateSalt(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	second, err := loadOrCreateSalt(ctx, path)
	if err != nil || !bytes.Equal(first, second) || len(first) != saltBytes {
		t.Errorf("second read: %d bytes, equal %v, error %v", len(second), bytes.Equal(first, second), err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Errorf("files beside the salt: %v, %v", entries, err)
	}
	if runtime.GOOS != "windows" {
		if got := mode(t, path); got != 0o600 {
			t.Errorf("the salt file has mode %o, want 600", got)
		}
	}
}

// Many starts at once end with one salt, with hard links and without.
func TestSaltCreatedOnceByManyAtOnce(t *testing.T) {
	for _, links := range []bool{true, false} {
		name := "hard links"
		if !links {
			name = "no hard links"
		}
		t.Run(name, func(t *testing.T) {
			if !links {
				noHardLinks(t)
			}
			path := saltDir(t)
			const starts = 16
			salts := make([][]byte, starts)
			errs := make([]error, starts)
			begin := make(chan struct{})
			var wg sync.WaitGroup
			for i := range salts {
				wg.Add(1)
				go func() {
					defer wg.Done()
					<-begin
					salts[i], errs[i] = loadOrCreateSalt(context.Background(), path)
				}()
			}
			close(begin)
			wg.Wait()
			for i := range salts {
				if errs[i] != nil || !bytes.Equal(salts[i], salts[0]) || len(salts[i]) != saltBytes {
					t.Errorf("start %d: %d bytes, error %v", i, len(salts[i]), errs[i])
				}
			}
			entries, err := os.ReadDir(filepath.Dir(path))
			if err != nil || len(entries) != 1 {
				t.Errorf("files beside the salt: %v, %v", entries, err)
			}
		})
	}
}

// A salt file without its line end is one that another process is still
// writing: the reader waits for it, and gives up with a code.
func TestSaltFileThatIsNotWhole(t *testing.T) {
	ctx := context.Background()
	digits := strings.Repeat("ab", saltBytes)

	t.Run("completed while waiting", func(t *testing.T) {
		path := saltDir(t)
		// Half of the digits would pass for a shorter salt, if the line
		// end were not required.
		if err := os.WriteFile(path, []byte(digits[:saltBytes]), 0o600); err != nil {
			t.Fatal(err)
		}
		written := make(chan error, 1)
		go func() {
			time.Sleep(50 * time.Millisecond)
			written <- os.WriteFile(path, []byte(digits+"\n"), 0o600)
		}()
		salt, err := loadOrCreateSalt(ctx, path)
		if err != nil || len(salt) != saltBytes {
			t.Errorf("salt of %d bytes, error %v; want the whole salt", len(salt), err)
		}
		if err := <-written; err != nil {
			t.Fatal(err)
		}
	})
	t.Run("never completed", func(t *testing.T) {
		shortSaltWait(t, 30*time.Millisecond)
		for name, content := range map[string]string{"empty": "", "no line end": digits} {
			path := saltDir(t)
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := loadOrCreateSalt(ctx, path); CodeOf(err) != CodeConfigInvalid || !strings.Contains(err.Error(), "incomplete") {
				t.Errorf("%s: error %v, want code %s", name, err, CodeConfigInvalid)
			}
			after, err := os.ReadFile(path)
			if err != nil || string(after) != content {
				t.Errorf("%s: the file was changed: %q, %v", name, after, err)
			}
		}
	})
	t.Run("the wait honours the context", func(t *testing.T) {
		path := saltDir(t)
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		limited, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
		defer cancel()
		_, err := loadOrCreateSalt(limited, path)
		if CodeOf(err) != CodeCancelled || !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("error %v, want code %s", err, CodeCancelled)
		}
	})
	t.Run("a Windows line end", func(t *testing.T) {
		path := saltDir(t)
		if err := os.WriteFile(path, []byte(digits+"\r\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if salt, err := loadOrCreateSalt(ctx, path); err != nil || len(salt) != saltBytes {
			t.Errorf("salt of %d bytes, error %v", len(salt), err)
		}
	})
}

// Every way the salt file can fail has a code, also the file that is gone
// again between its creation and the read.
func TestSaltErrorsHaveACode(t *testing.T) {
	ctx := context.Background()
	t.Run("removed after it was created", func(t *testing.T) {
		old := linkFile
		linkFile = func(string, string) error { return nil } // "created", and gone
		t.Cleanup(func() { linkFile = old })
		_, err := loadOrCreateSalt(ctx, saltDir(t))
		if CodeOf(err) != CodeConfigInvalid || !strings.Contains(err.Error(), "removed") {
			t.Errorf("error %v, want code %s", err, CodeConfigInvalid)
		}
	})
	t.Run("the directory does not exist", func(t *testing.T) {
		_, err := loadOrCreateSalt(ctx, filepath.Join(t.TempDir(), "missing", "usage.db.salt"))
		if CodeOf(err) != CodeConfigInvalid {
			t.Errorf("error %v, want code %s", err, CodeConfigInvalid)
		}
	})
	t.Run("the salt path is a directory", func(t *testing.T) {
		path := saltDir(t)
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := loadOrCreateSalt(ctx, path); CodeOf(err) != CodeConfigInvalid {
			t.Errorf("error %v, want code %s", err, CodeConfigInvalid)
		}
	})
	for name, content := range map[string]string{
		"not hex":         "not hex\n",
		"too short":       "abcdef\n",
		"too long":        strings.Repeat("ab", maxSaltFileBytes) + "\n",
		"only a line end": "\n",
	} {
		t.Run(name, func(t *testing.T) {
			path := saltDir(t)
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := loadOrCreateSalt(ctx, path); CodeOf(err) != CodeConfigInvalid {
				t.Errorf("error %v, want code %s", err, CodeConfigInvalid)
			}
		})
	}
}
