package federation

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// localFile is the outcome of reading one file under the root.
type localFile struct {
	// exists is false when nothing is at the path. Every other outcome,
	// a refusal included, is of something that exists.
	exists bool
	// data is the whole file when state is "".
	data []byte
	// state is "" when the file was read, and the state of the refusal
	// otherwise: StateMirrorRefused, StateMirrorUnreadable or
	// StateTooLarge.
	state  State
	cause  string
	detail string
}

// Causes of a mirror that is refused or cannot be read.
const (
	// CauseEscapesRoot: the path leaves the root directory, by its text or
	// through a symbolic link. The operating system decides the second.
	CauseEscapesRoot = "path_escapes_root"
	// CauseMirrorNotText: local_mirror was written with a value that is
	// not text, such as a list.
	CauseMirrorNotText = "local_mirror_not_text"
	// CauseMirrorEmpty: local_mirror was written as an empty text.
	CauseMirrorEmpty = "local_mirror_empty"
	// CauseNotRegular: the path names a directory, a named pipe or a
	// device.
	CauseNotRegular = "not_regular_file"
	// CauseReadFailed: any other failure to open or read the file.
	CauseReadFailed = "read_failed"
)

// readLocal reads the file at name under root, refusing more than max
// bytes. name uses forward slashes.
//
// The file is opened through os.Root, so a path or a symbolic link that
// leaves the root is refused by the operating system and not by a check on
// the text. escape is the error the root gives for such a path.
func readLocal(root *os.Root, name string, max int64, escape error) localFile {
	f, err := openRead(root, name)
	switch {
	case err == nil:
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR):
		// ENOTDIR: a component of the path is a file, so nothing is there.
		return localFile{}
	case escape != nil && errors.Is(err, escape):
		return localFile{exists: true, state: StateMirrorRefused, cause: CauseEscapesRoot, detail: "the path leaves the root directory"}
	default:
		return localFile{exists: true, state: StateMirrorUnreadable, cause: CauseReadFailed, detail: "the file cannot be opened"}
	}
	defer f.Close()
	return readRegular(f, max)
}

// readRegular reads an open file, refusing anything but a regular file and
// more than max bytes.
func readRegular(f fs.File, max int64) localFile {
	info, err := f.Stat()
	if err != nil {
		return localFile{exists: true, state: StateMirrorUnreadable, cause: CauseReadFailed, detail: "the file cannot be examined"}
	}
	if !info.Mode().IsRegular() {
		return localFile{exists: true, state: StateMirrorUnreadable, cause: CauseNotRegular, detail: "not a regular file"}
	}
	if info.Size() > max {
		return localFile{exists: true, state: StateTooLarge, detail: "the file is larger than the limit"}
	}
	// The size can change between the check and the read, so the read is
	// bounded too.
	data, whole, err := readUpTo(f, max)
	if err != nil {
		return localFile{exists: true, state: StateMirrorUnreadable, cause: CauseReadFailed, detail: "the file cannot be read"}
	}
	if !whole {
		return localFile{exists: true, state: StateTooLarge, detail: "the file is larger than the limit"}
	}
	return localFile{exists: true, data: data}
}

// escapeError returns the error root gives for a path that leaves it. The
// standard library does not export that error, so it is obtained from the
// root itself: ".." always leaves.
func escapeError(root *os.Root) error {
	if root == nil {
		return nil
	}
	_, err := root.Lstat("..")
	var pathErr *fs.PathError
	// If a platform reported the probe as a plain system error, comparing
	// with it would match unrelated failures.
	var errno syscall.Errno
	if errors.As(err, &pathErr) && !errors.As(pathErr.Err, &errno) {
		return pathErr.Err
	}
	return nil
}
