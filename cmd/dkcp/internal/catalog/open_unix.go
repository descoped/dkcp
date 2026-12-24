//go:build unix

package catalog

import (
	"os"
	"syscall"
)

// openRead opens name in root for reading without waiting: a plain open of a
// named pipe blocks until a writer appears.
func openRead(root *os.Root, name string) (*os.File, error) {
	return root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
