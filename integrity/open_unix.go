//go:build unix

package integrity

import (
	"os"
	"syscall"
)

// openRead opens name in root for reading without waiting.
//
// A plain open of a named pipe blocks until a writer appears. The type of an
// entry is known before it is opened, but the entry can be replaced by a
// pipe in between, and a hash run would then hang. With O_NONBLOCK the open
// returns at once, and the caller refuses whatever is not a regular file or
// a directory before reading it. Reading a regular file is not affected by
// the flag.
func openRead(root *os.Root, name string) (*os.File, error) {
	return root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
