package rootfs

import (
	"errors"
	"io"
	"io/fs"
	"math"
)

// The refusals of ReadRegular, for use with errors.Is.
var (
	// ErrNotRegular: the entry is a directory, a named pipe or a device.
	ErrNotRegular = errors.New("not a regular file")
	// ErrTooLarge: the file has more bytes than the limit.
	ErrTooLarge = errors.New("the file is larger than the limit")
)

// ReadRegular reads an open file to its end. It refuses anything but a
// regular file, and a file of more than max bytes; no part of a file is ever
// returned as the whole. Any other error is the one of the file system.
//
// It takes the interface and not an *os.File, so that a test can give it a
// file that changes between Stat and the read.
func ReadRegular(f fs.File, max int64) ([]byte, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, ErrNotRegular
	}
	if info.Size() > max {
		return nil, ErrTooLarge
	}
	// The size can change after Stat, so the read is bounded too. One byte
	// more than the limit tells a file of exactly the limit from a longer
	// one; one more than the largest number would be a negative one.
	bound := max
	if bound < math.MaxInt64 {
		bound++
	}
	data, err := io.ReadAll(io.LimitReader(f, bound))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, ErrTooLarge
	}
	return data, nil
}
