// Package rootfs holds what the readers of unit files need from an os.Root
// beyond its methods: an open that never waits, the error a root gives for a
// path that leaves it, and a bounded read of a regular file.
//
// It is below every package that reads files (integrity, validate, compose,
// federation), so they decide these questions in one place. It imports only the standard
// library.
package rootfs

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// EscapeError returns the error os.Root gives for a path or a symbolic link
// that leaves the root, for use with errors.Is. It returns nil when the
// platform does not report such a path with an error of its own.
//
// The standard library does not export that error, so it is obtained from
// the root itself: ".." always leaves it. The answer is the same for every
// call on one root; a caller that checks many errors asks once.
func EscapeError(root *os.Root) error {
	if root == nil {
		return nil
	}
	_, probe := root.Lstat("..")
	var pathErr *fs.PathError
	// If a platform reported the probe as a plain system error, comparing
	// with it would match unrelated failures.
	var errno syscall.Errno
	if errors.As(probe, &pathErr) && !errors.As(pathErr.Err, &errno) {
		return pathErr.Err
	}
	return nil
}
