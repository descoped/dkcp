package catalog

import (
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/descoped/dkcp/internal/rootfs"
)

var (
	errFileTooLarge = errors.New("the file is larger than the limit")
	errNotRegular   = errors.New("not a regular file")
)

// readFile reads a regular file through root and refuses one larger than
// limit bytes without reading it in full. The file information is that of the
// file the bytes came from.
func readFile(root *os.Root, name string, limit int64) ([]byte, fs.FileInfo, error) {
	f, err := rootfs.OpenRead(root, name)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, errNotRegular
	}
	if info.Size() > limit {
		return nil, nil, errFileTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(data)) > limit {
		return nil, nil, errFileTooLarge
	}
	return data, info, nil
}

// readPath reads a regular file that the operator or the checkout named by a
// path of the operating system. The directory is opened as a root, so a
// symbolic link in the last element cannot leave it.
func readPath(path string, limit int64) ([]byte, fs.FileInfo, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	return readFile(root, filepath.Base(path), limit)
}

// fileState is what a watched file held: the digest of its bytes, or that it
// was absent or could not be read.
type fileState struct {
	kind   string // "read", "absent" or "unreadable"
	digest [sha256.Size]byte
}

func stateOf(data []byte, err error) fileState {
	switch {
	case err == nil:
		return fileState{kind: "read", digest: sha256.Sum256(data)}
	case errors.Is(err, fs.ErrNotExist):
		return fileState{kind: "absent"}
	default:
		return fileState{kind: "unreadable"}
	}
}

// watched is a file the verdict on the manifest was made from. It is looked
// at when a request comes in, not in the background: a server that is asked
// nothing has nothing to report.
type watched struct {
	code string
	what string
	stat func() (fs.FileInfo, error)
	read func() ([]byte, fs.FileInfo, error)

	mu       sync.Mutex
	state    fileState
	info     fs.FileInfo
	reported bool
}

// newWatched records the state of the file as the verdict saw it.
func newWatched(code, what string, stat func() (fs.FileInfo, error), read func() ([]byte, fs.FileInfo, error), data []byte, info fs.FileInfo, err error) *watched {
	return &watched{code: code, what: what, stat: stat, read: read, state: stateOf(data, err), info: info}
}

// check logs once when the file no longer holds what the verdict was made
// from. The bytes are read again only when the size, the modification time or
// the identity of the file differs, and a file that holds the same bytes has
// not changed.
func (w *watched) check(log *slog.Logger) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.reported {
		return
	}
	info, err := w.stat()
	switch {
	case err == nil && w.info != nil && os.SameFile(info, w.info) &&
		info.Size() == w.info.Size() && info.ModTime().Equal(w.info.ModTime()):
		return
	case errors.Is(err, fs.ErrNotExist) && w.state.kind == "absent":
		return
	}
	data, info, err := w.read()
	if stateOf(data, err) == w.state {
		w.info = info
		return
	}
	w.reported = true
	log.Warn("a file the trust decision was made from has changed; the server keeps serving the version it judged until it is restarted",
		"code", w.code, "file", w.what)
}
