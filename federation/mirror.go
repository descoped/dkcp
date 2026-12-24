package federation

import (
	"errors"
	"io/fs"
	"os"
	"syscall"

	"github.com/descoped/dkcp/internal/rootfs"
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
	// CauseEscapesRoot: the path leaves the root directory, lexically or through
	// a symbolic link. The operating system detects the second case.
	CauseEscapesRoot = "path_escapes_root"
	// CauseMirrorNotText: the value of local_mirror is not a string, for example
	// a list.
	CauseMirrorNotText = "local_mirror_not_text"
	// CauseMirrorEmpty: the value of local_mirror is an empty string.
	CauseMirrorEmpty = "local_mirror_empty"
	// CauseNotRegular: the path is a directory, a named pipe or a device.
	CauseNotRegular = "not_regular_file"
	// CauseReadFailed: the file cannot be opened or read for any other reason.
	CauseReadFailed = "read_failed"
)

// readLocal reads the file at name under root, refusing more than max
// bytes. name uses forward slashes.
//
// The file is opened through os.Root, so a path or a symbolic link that
// leaves the root is refused by the operating system and not by a check on
// the text. escape is the error the root gives for such a path.
func readLocal(root *os.Root, name string, max int64, escape error) localFile {
	f, err := rootfs.OpenRead(root, name)
	switch {
	case err == nil:
	case isAbsent(err):
		return localFile{}
	case escape != nil && errors.Is(err, escape):
		return localFile{exists: true, state: StateMirrorRefused, cause: CauseEscapesRoot, detail: "the path is outside the root directory"}
	default:
		return localFile{exists: true, state: StateMirrorUnreadable, cause: CauseReadFailed, detail: "the file cannot be opened"}
	}
	defer f.Close()
	return readRegular(f, max)
}

// isAbsent reports whether an error to open a file says that nothing is there.
// ENOTDIR: a component of the path is a file.
func isAbsent(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// existsLocal reports whether something is at name under root, readable or
// not, by the rule of readLocal.
func existsLocal(root *os.Root, name string) bool {
	f, err := rootfs.OpenRead(root, name)
	if err == nil {
		f.Close()
	}
	return err == nil || !isAbsent(err)
}

// readRegular reads an open file, refusing anything but a regular file and
// more than max bytes.
func readRegular(f fs.File, max int64) localFile {
	data, err := rootfs.ReadRegular(f, max)
	switch {
	case err == nil:
		return localFile{exists: true, data: data}
	case errors.Is(err, rootfs.ErrNotRegular):
		return localFile{exists: true, state: StateMirrorUnreadable, cause: CauseNotRegular, detail: err.Error()}
	case errors.Is(err, rootfs.ErrTooLarge):
		return localFile{exists: true, state: StateTooLarge, detail: err.Error()}
	}
	return localFile{exists: true, state: StateMirrorUnreadable, cause: CauseReadFailed, detail: "the file cannot be read"}
}
