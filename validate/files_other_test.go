//go:build !unix

package validate_test

import "testing"

// makePipe skips the test: this platform has no named pipes in the file
// system.
func makePipe(t *testing.T, name string) {
	t.Helper()
	t.Skip("this platform has no named pipes in the file system")
}
