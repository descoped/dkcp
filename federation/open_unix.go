//go:build unix

package federation

import (
	"os"
	"syscall"
)

// openRead opens name in root for reading without waiting.
//
// A plain open of a named pipe blocks until a writer appears, and a mirror
// path is taken from a manifest. With O_NONBLOCK the open returns at once,
// and the caller refuses whatever is not a regular file before reading it.
// Reading a regular file is not affected by the flag.
func openRead(root *os.Root, name string) (*os.File, error) {
	return root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
