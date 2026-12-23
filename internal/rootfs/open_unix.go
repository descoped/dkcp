//go:build unix

package rootfs

import (
	"os"
	"syscall"
)

// OpenRead opens name in root for reading without waiting.
//
// A plain open of a named pipe blocks until a writer appears. The type of an
// entry is known before it is opened, but the entry can be replaced by a
// pipe in between, and the reader would then hang. With O_NONBLOCK the open
// returns at once, and the caller refuses whatever is not a regular file or
// a directory before reading it. Reading a regular file is not affected by
// the flag.
func OpenRead(root *os.Root, name string) (*os.File, error) {
	return root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
