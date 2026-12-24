package compose

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
)

// Identity names one manifest file. Two include entries that resolve to the
// same Identity name the same manifest: it is read once, and an include that
// leads back to it is a cycle.
type Identity struct {
	// Name is the path of the file relative to the root of the Loader, with
	// "/" as the separator and no "." or ".." segment, or the absolute URL
	// of a remote manifest.
	Name string
	// Remote is true when Name is a URL.
	Remote bool
}

// String returns the name.
func (id Identity) String() string { return id.Name }

// Loader gives the composition its manifests. Resolve turns the source of
// an include into an Identity without reading anything; Read returns the
// bytes. The two are separate so that a manifest reached twice is read
// once, whatever the Loader does.
//
// An error of either method should be a *LoadError, whose code becomes the
// code of the diagnostic. Any other error is reported as
// composition_source_unreadable.
type Loader interface {
	// Resolve returns the Identity of the manifest that ref names. ref is
	// the source of an include as written, and from is the manifest that
	// declares the include: a relative ref is relative to it. from is the
	// zero Identity when ref names the manifest the composition starts at.
	Resolve(from Identity, ref string) (Identity, error)
	// Read returns the bytes of the manifest. It must bound what it reads.
	Read(ctx context.Context, id Identity) ([]byte, error)
}

// LoadError is the refusal of a Loader, with a stable code.
type LoadError struct {
	// Code is a code of package diag: one of the path codes, too_large, or
	// a composition code.
	Code diag.Code
	// Ref is the reference or the name that was refused.
	Ref string
	// Detail says more for a person. Tests never match it.
	Detail string
	// Err is the underlying error, when there is one.
	Err error
}

// Error implements the error interface.
func (e *LoadError) Error() string {
	return fmt.Sprintf("%s: %q: %s", e.Code, diag.Clip(e.Ref, diag.MaxValueLength), e.Detail)
}

// Unwrap returns the underlying error.
func (e *LoadError) Unwrap() error { return e.Err }

// RootLoader reads included manifests from a directory tree through an
// os.Root. The root is the boundary of the composition: a source may name a
// manifest in a directory beside the manifest that includes it, as in
// "../platform/knowledge.yaml", and never one outside the root. A symbolic
// link that leaves the root is refused by the operating system.
//
// A source is a relative reference and follows the lexical rule of
// manifest.CheckPath: no control character, no backslash, no encoded
// separator or dot segment, not absolute, no scheme. It is resolved against
// the directory of the manifest that declares it, and the result must stay
// inside the root. A URL is refused with composition_remote_unsupported:
// this loader fetches nothing.
//
// The name of a file is its identity. Two names for one file, through a
// symbolic link or on a file system that ignores letter case, are two
// manifests to the composition; the limits bound what that can cost.
type RootLoader struct {
	root     *os.Root
	maxBytes int

	// escapeErr is the error os.Root gives for a path that leaves the root.
	escapeOnce sync.Once
	escapeErr  error
}

// NewRootLoader returns a Loader over root. A file larger than
// lim.MaxBytes is refused with too_large; zero means
// document.DefaultMaxBytes. The caller keeps ownership of root and closes
// it.
func NewRootLoader(root *os.Root, lim document.Limits) *RootLoader {
	maxBytes := lim.MaxBytes
	if maxBytes <= 0 {
		maxBytes = document.DefaultMaxBytes
	}
	return &RootLoader{root: root, maxBytes: maxBytes}
}

// Resolve implements Loader. It looks only at the text of the reference.
func (l *RootLoader) Resolve(from Identity, ref string) (Identity, error) {
	if from.Remote {
		return Identity{}, &LoadError{Code: diag.CompositionRemoteUnsupported, Ref: from.Name,
			Detail: "the including manifest is remote; this loader reads local files only"}
	}
	switch code, problem := manifest.CheckPath(ref); code {
	case "", diag.PathEscapesRoot:
		// ".." is judged below, against the root and not against the
		// directory of the including manifest.
	case diag.PathHasScheme:
		if strings.Contains(ref, "://") {
			return Identity{}, &LoadError{Code: diag.CompositionRemoteUnsupported, Ref: ref,
				Detail: "the source is a URL; this loader reads local files only"}
		}
		return Identity{}, &LoadError{Code: code, Ref: ref, Detail: problem}
	default:
		return Identity{}, &LoadError{Code: code, Ref: ref, Detail: problem}
	}
	joined := ref
	if dir := path.Dir(from.Name); from.Name != "" && dir != "." {
		joined = dir + "/" + ref
	}
	if code, _ := manifest.CheckPath(joined); code != "" {
		return Identity{}, &LoadError{Code: code, Ref: ref, Detail: "the source leaves the root of the composition"}
	}
	name := path.Clean(joined)
	if name == "." || ref == "" || strings.HasSuffix(ref, "/") {
		return Identity{}, &LoadError{Code: diag.CompositionSourceUnreadable, Ref: ref,
			Detail: "the source names a directory, not a manifest file"}
	}
	return Identity{Name: name}, nil
}

// Read implements Loader. Only a regular file is read, and never more than
// the size limit.
func (l *RootLoader) Read(ctx context.Context, id Identity) ([]byte, error) {
	if id.Remote {
		return nil, &LoadError{Code: diag.CompositionRemoteUnsupported, Ref: id.Name,
			Detail: "this loader reads local files only"}
	}
	if err := ctx.Err(); err != nil {
		return nil, &LoadError{Code: diag.CompositionCancelled, Ref: id.Name, Detail: "the run was cancelled", Err: err}
	}
	f, err := openRead(l.root, filepath.FromSlash(id.Name))
	if err != nil {
		return nil, l.failure(err, id.Name)
	}
	// The file is closed before Read returns, so a caller that removes the
	// directory afterwards can do so on every system.
	defer f.Close()
	return l.readOpen(f, id.Name)
}

// readOpen reads an open file. It takes the interface so that a test can
// give it a file that changes between Stat and the read.
func (l *RootLoader) readOpen(f fs.File, name string) ([]byte, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, l.failure(err, name)
	}
	if !info.Mode().IsRegular() {
		return nil, &LoadError{Code: diag.CompositionSourceUnreadable, Ref: name, Detail: "the source is not a regular file"}
	}
	if info.Size() > int64(l.maxBytes) {
		return nil, l.tooLarge(name)
	}
	// The size can change after Stat, so the read itself is bounded too.
	data, err := io.ReadAll(io.LimitReader(f, int64(l.maxBytes)+1))
	if err != nil {
		return nil, l.failure(err, name)
	}
	if len(data) > l.maxBytes {
		return nil, l.tooLarge(name)
	}
	return data, nil
}

func (l *RootLoader) tooLarge(name string) *LoadError {
	return &LoadError{Code: diag.TooLarge, Ref: name,
		Detail: fmt.Sprintf("the file is larger than %d bytes", l.maxBytes)}
}

// failure turns an error of the operating system into a *LoadError.
func (l *RootLoader) failure(err error, name string) *LoadError {
	e := &LoadError{Ref: name, Err: err}
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR):
		// ENOTDIR: a component of the path is a file, so nothing is there.
		e.Code, e.Detail = diag.CompositionSourceNotFound, "no such file"
	case l.escapes(err):
		e.Code, e.Detail = diag.PathEscapesRoot, "the source, or a symbolic link on it, leaves the root of the composition"
	default:
		e.Code, e.Detail = diag.CompositionSourceUnreadable, "the file cannot be read"
	}
	return e
}

// escapes reports whether err is the error os.Root gives for a path or a
// symbolic link that leaves the root. The standard library does not export
// that error, so it is obtained from the root itself: ".." always escapes.
func (l *RootLoader) escapes(err error) bool {
	l.escapeOnce.Do(func() {
		_, probe := l.root.Lstat("..")
		var pathErr *fs.PathError
		// If a platform reported the probe as a plain system error,
		// comparing with it would match unrelated failures.
		var errno syscall.Errno
		if errors.As(probe, &pathErr) && !errors.As(pathErr.Err, &errno) {
			l.escapeErr = pathErr.Err
		}
	})
	return l.escapeErr != nil && errors.Is(err, l.escapeErr)
}
