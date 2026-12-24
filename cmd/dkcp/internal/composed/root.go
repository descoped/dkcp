package composed

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// CodeManifestOutsideRoot: the manifest is not in the directory --root
// names, nor in a directory below it.
const CodeManifestOutsideRoot = "manifest_outside_root"

// ErrOutsideRoot is in the error of [OpenRoot] and [Below] for a directory
// that is not inside the root. Every other error of the two is one of the
// operating system.
var ErrOutsideRoot = errors.New("the directory is not inside the root")

// OpenRoot opens the directory tree a manifest and the manifests it includes
// are read from: rootDir, or the directory of the manifest when rootDir is
// empty. It returns the path of the manifest in that tree, with forward
// slashes. The caller closes the root.
func OpenRoot(manifestPath, rootDir string) (*os.Root, string, error) {
	// Split does not clean the path: "link/../x" is what the operating
	// system makes of it, as when the manifest was read.
	dir, name := filepath.Split(manifestPath)
	if dir == "" {
		dir = "."
	}
	open := dir
	if rootDir != "" {
		below, err := Below(rootDir, dir)
		if err != nil {
			return nil, "", err
		}
		open, name = rootDir, filepath.Join(below, name)
	}
	root, err := os.OpenRoot(open)
	if err != nil {
		return nil, "", err
	}
	return root, filepath.ToSlash(name), nil
}

// Below returns the path of dir relative to root. dir is resolved through its
// symbolic links, and each of its parents is compared with root as a file and
// not as text, so another spelling of the same directory is the same
// directory.
func Below(root, dir string) (string, error) {
	rootInfo, err := os.Stat(root)
	if err != nil {
		return "", err
	}
	if !rootInfo.IsDir() {
		return "", &fs.PathError{Op: "open", Path: root, Err: syscall.ENOTDIR}
	}
	real, err := filepath.EvalSymlinks(dir)
	if err == nil {
		real, err = filepath.Abs(real)
	}
	if err != nil {
		return "", &fs.PathError{Op: "open", Path: dir, Err: underlying(err)}
	}
	for at := real; ; at = filepath.Dir(at) {
		info, err := os.Stat(at)
		if err == nil && os.SameFile(info, rootInfo) {
			rel, err := filepath.Rel(at, real)
			if err != nil {
				return "", &fs.PathError{Op: "open", Path: dir, Err: err}
			}
			return rel, nil
		}
		if filepath.Dir(at) == at {
			return "", fmt.Errorf("%w: %s is not in %s", ErrOutsideRoot, dir, root)
		}
	}
}

// underlying is the error without the operation and the path that a
// *fs.PathError puts before it.
func underlying(err error) error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err
	}
	return err
}
