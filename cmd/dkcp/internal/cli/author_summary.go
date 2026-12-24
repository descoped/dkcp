package cli

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path"

	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/internal/rootfs"
	"github.com/descoped/dkcp/sync"
)

// maxSummaryBytes bounds the reading of a summary file. The author module
// allows 6,000 characters.
const maxSummaryBytes = 64 << 10

// summaryState is what is at the path of a summary.
type summaryState uint8

const (
	summaryAbsent summaryState = iota
	// summaryOurs: a file that "dkcp summarize" wrote.
	summaryOurs
	// summaryForeign: anything else, a symbolic link on the way included. It
	// is never replaced.
	summaryForeign
)

// lookAtSummary examines the path of a summary in the directory of the
// manifest, and returns the digest that the file was written from.
func lookAtSummary(root *os.Root, name string) (summaryState, integrity.Digest) {
	content, there, err := readOwnFile(root, name, maxSummaryBytes)
	switch {
	case err != nil:
		return summaryForeign, integrity.Digest{}
	case !there:
		return summaryAbsent, integrity.Digest{}
	}
	source, ok := sync.SummarySource(content)
	if !ok {
		return summaryForeign, integrity.Digest{}
	}
	return summaryOurs, source
}

// readOwnFile reads a file that a command writes in a directory below .kcp.
// there is false when nothing is at the path.
//
// Nothing on the way may be a symbolic link. An os.Root keeps a link inside
// the project, and inside it a link could still lead the write to a document.
// The error is rootfs.ErrNotRegular for a link and for a directory.
func readOwnFile(root *os.Root, name string, max int64) (content []byte, there bool, err error) {
	for _, dir := range []string{path.Dir(path.Dir(name)), path.Dir(name)} {
		info, err := root.Lstat(dir)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil, false, nil
		case err != nil:
			return nil, true, err
		case !info.IsDir():
			return nil, true, rootfs.ErrNotRegular
		}
	}
	info, err := root.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, false, nil
	case err != nil:
		return nil, true, err
	case !info.Mode().IsRegular():
		return nil, true, rootfs.ErrNotRegular
	}
	f, err := rootfs.OpenRead(root, name)
	if err != nil {
		return nil, true, err
	}
	defer f.Close()
	content, err = rootfs.ReadRegular(f, max)
	return content, true, err
}

// writeSummary puts a summary in its place. The place is examined again: the
// model took its time.
func writeSummary(root *os.Root, name string, content []byte) *refusal {
	refused := writeOwnFile(root, name, content, func() *refusal {
		if state, _ := lookAtSummary(root, name); state == summaryForeign {
			return refuse(ExitUsage, CodeSummaryFileForeign, "%s exists and was not written by dkcp summarize; the file was not changed", name)
		}
		return nil
	})
	if refused != nil && refused.code == CodeWriteFailed {
		refused.message += "; the manifest was not written"
	}
	return refused
}

// writeOwnFile writes a file in a directory below .kcp, through a temporary file
// and a rename. foreign refuses what is at the path and must stay; it is asked
// before the directory is made and after.
func writeOwnFile(root *os.Root, name string, content []byte, foreign func() *refusal) *refusal {
	failed := func(err error) *refusal {
		return refuse(ExitUsage, CodeWriteFailed, "%s: %v", name, underlying(err))
	}
	for _, made := range []bool{false, true} {
		if refused := foreign(); refused != nil {
			return refused
		}
		if made {
			break
		}
		if err := root.MkdirAll(path.Dir(name), 0o755); err != nil {
			return failed(err)
		}
	}
	temp := path.Join(path.Dir(name), "."+rand.Text()+".tmp")
	f, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return failed(err)
	}
	_, err = f.Write(content)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = root.Rename(temp, name)
	}
	if err != nil {
		root.Remove(temp)
		return failed(err)
	}
	return nil
}
