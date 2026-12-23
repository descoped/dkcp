//go:build unix

package trust

import (
	"os"
	"syscall"
)

// openRead opens name in root for reading without waiting. A plain open of a named pipe blocks until a writer
// appears; with O_NONBLOCK the open returns at once and the caller refuses whatever is not a regular file before
// reading it.
func openRead(root *os.Root, name string) (*os.File, error) {
	return root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
