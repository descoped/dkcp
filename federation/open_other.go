//go:build !unix

package federation

import "os"

// openRead opens name in root for reading. Systems that are not Unix have
// no named pipes in the file system for an open to wait on.
func openRead(root *os.Root, name string) (*os.File, error) {
	return root.Open(name)
}
