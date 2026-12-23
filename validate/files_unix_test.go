//go:build unix

package validate_test

import (
	"syscall"
	"testing"
)

// makePipe creates a named pipe, or skips the test where that fails.
func makePipe(t *testing.T, name string) {
	t.Helper()
	if err := syscall.Mkfifo(name, 0o644); err != nil {
		t.Skipf("cannot create a named pipe here: %v", err)
	}
}
