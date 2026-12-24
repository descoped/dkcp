package rootfs

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"math"
	"testing"
	"testing/fstest"
	"time"
)

// growing is a file that is longer when it is read than when it was examined.
type growing struct {
	size    int64
	mode    fs.FileMode
	statErr error
	io.Reader
}

func (g growing) Stat() (fs.FileInfo, error) { return growingInfo{g}, g.statErr }
func (growing) Close() error                 { return nil }

type growingInfo struct{ g growing }

func (growingInfo) Name() string        { return "f" }
func (i growingInfo) Size() int64       { return i.g.size }
func (i growingInfo) Mode() fs.FileMode { return i.g.mode }
func (growingInfo) ModTime() time.Time  { return time.Time{} }
func (i growingInfo) IsDir() bool       { return i.g.mode.IsDir() }
func (growingInfo) Sys() any            { return nil }

type failing struct{ err error }

func (f failing) Read([]byte) (int, error) { return 0, f.err }

// Rule: a regular file up to the limit is read whole, and everything else is
// refused with its own error, also a file that grows after it was examined.
func TestReadRegular(t *testing.T) {
	broken := errors.New("broken")
	for name, c := range map[string]struct {
		file growing
		max  int64
		want string
		err  error
	}{
		"empty":                {growing{Reader: bytes.NewReader(nil)}, 0, "", nil},
		"exactly the limit":    {growing{size: 3, Reader: bytes.NewReader([]byte("abc"))}, 3, "abc", nil},
		"one over":             {growing{size: 4, Reader: bytes.NewReader([]byte("abcd"))}, 3, "", ErrTooLarge},
		"grows past the limit": {growing{size: 1, Reader: bytes.NewReader([]byte("abcd"))}, 3, "", ErrTooLarge},
		"grows below it":       {growing{size: 1, Reader: bytes.NewReader([]byte("abc"))}, 3, "abc", nil},
		"the largest limit":    {growing{size: 3, Reader: bytes.NewReader([]byte("abc"))}, math.MaxInt64, "abc", nil},
		"a directory":          {growing{mode: fs.ModeDir, Reader: bytes.NewReader(nil)}, 3, "", ErrNotRegular},
		"a named pipe":         {growing{mode: fs.ModeNamedPipe, Reader: bytes.NewReader(nil)}, 3, "", ErrNotRegular},
		"stat fails":           {growing{statErr: broken, Reader: bytes.NewReader(nil)}, 3, "", broken},
		"the read fails":       {growing{size: 1, Reader: failing{broken}}, 3, "", broken},
	} {
		data, err := ReadRegular(c.file, c.max)
		if string(data) != c.want || !errors.Is(err, c.err) || (c.err == nil) != (err == nil) {
			t.Errorf("%s: got %q, %v; want %q, %v", name, data, err, c.want, c.err)
		}
	}
	f, err := fstest.MapFS{"a": {Data: []byte("x")}}.Open("a")
	if err != nil {
		t.Fatal(err)
	}
	if data, err := ReadRegular(f, 1); string(data) != "x" || err != nil {
		t.Errorf("got %q, %v", data, err)
	}
}
