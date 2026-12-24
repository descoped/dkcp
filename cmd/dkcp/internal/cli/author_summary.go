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
//
// Nothing on the way may be a symbolic link. An os.Root keeps a link inside
// the project, and inside it a link could still lead the write to a document.
func lookAtSummary(root *os.Root, name string) (summaryState, integrity.Digest) {
	for _, dir := range []string{path.Dir(path.Dir(name)), path.Dir(name)} {
		info, err := root.Lstat(dir)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return summaryAbsent, integrity.Digest{}
		case err != nil || !info.IsDir():
			return summaryForeign, integrity.Digest{}
		}
	}
	info, err := root.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return summaryAbsent, integrity.Digest{}
	case err != nil || !info.Mode().IsRegular():
		return summaryForeign, integrity.Digest{}
	}
	f, err := rootfs.OpenRead(root, name)
	if err != nil {
		return summaryForeign, integrity.Digest{}
	}
	defer f.Close()
	content, err := rootfs.ReadRegular(f, maxSummaryBytes)
	if err != nil {
		return summaryForeign, integrity.Digest{}
	}
	source, ok := sync.SummarySource(content)
	if !ok {
		return summaryForeign, integrity.Digest{}
	}
	return summaryOurs, source
}

// writeSummary puts a summary in its place, through a temporary file and a
// rename. The place is examined again: the model took its time.
func writeSummary(root *os.Root, name string, content []byte) *refusal {
	failed := func(err error) *refusal {
		return refuse(ExitUsage, CodeWriteFailed, "%s: %v; the manifest was not written", name, underlying(err))
	}
	for _, made := range []bool{false, true} {
		if state, _ := lookAtSummary(root, name); state == summaryForeign {
			return refuse(ExitUsage, CodeSummaryFileForeign, "%s is not a file that dkcp summarize wrote; nothing was written to it", name)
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
