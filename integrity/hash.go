package integrity

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"syscall"
	"unicode/utf8"
)

// The limits a zero Hasher applies. The spec gives none for local files
// (finding P7).
const (
	// DefaultMaxFileSize is the largest file hashed, 64 MiB.
	DefaultMaxFileSize int64 = 64 << 20
	// DefaultMaxTotalSize is the largest sum of file sizes under one
	// directory unit, 1 GiB.
	DefaultMaxTotalSize int64 = 1 << 30
	// DefaultMaxEntries is the largest number of entries (files,
	// directories and anything else) under one directory unit.
	DefaultMaxEntries = 10000
	// DefaultMaxDepth is the deepest nesting of directories under one
	// directory unit.
	DefaultMaxDepth = 64
	// DefaultManifest is the manifest's file name.
	DefaultManifest = "knowledge.yaml"
)

// Hasher computes and verifies content hashes within limits. The zero value
// is ready to use and applies the defaults; a zero or negative limit means
// the default.
type Hasher struct {
	// MaxFileSize is the largest file hashed, in bytes.
	MaxFileSize int64
	// MaxTotalSize is the largest sum of file sizes under one directory
	// unit, in bytes.
	MaxTotalSize int64
	// MaxEntries is the largest number of entries under one directory unit,
	// counted through all its subdirectories. Files, directories and
	// entries that are skipped (symbolic links, devices) all count, so a
	// tree of empty directories is bounded too.
	MaxEntries int
	// MaxDepth is the deepest nesting of directories under one directory
	// unit. The unit's own directory is depth 0.
	MaxDepth int
	// Manifest is the path of the manifest relative to the root, with
	// forward slashes. Empty means DefaultManifest. It and its signature
	// file (the same path with ".sig" added) are what CodeCoversManifest
	// looks for.
	Manifest string
}

func (h Hasher) withDefaults() Hasher {
	if h.MaxFileSize <= 0 {
		h.MaxFileSize = DefaultMaxFileSize
	}
	if h.MaxTotalSize <= 0 {
		h.MaxTotalSize = DefaultMaxTotalSize
	}
	if h.MaxEntries <= 0 {
		h.MaxEntries = DefaultMaxEntries
	}
	if h.MaxDepth <= 0 {
		h.MaxDepth = DefaultMaxDepth
	}
	if h.Manifest == "" {
		h.Manifest = DefaultManifest
	}
	return h
}

// HashFile returns the digest of the regular file at name: the hash of its
// raw bytes (SPEC §4.21.1). name is relative to root, with forward slashes.
// A symbolic link is followed while it stays inside root.
//
// The file is streamed, never held in memory. ctx is checked between the
// chunks read, and a run that is cancelled returns an error with
// CodeCancelled that wraps ctx.Err(). The error is an *Error.
func (h Hasher) HashFile(ctx context.Context, root *os.Root, name string, algorithm Algorithm) (Digest, error) {
	d, _, err := h.hash(ctx, root, name, algorithm, wantFile)
	return d, err
}

// HashDir returns the digest of the directory at name (SPEC §4.21.1): for
// every regular file under it, through all subdirectories, the entry
//
//	relative_path + "\0" + lowercase_hex(hash(file_bytes)) + "\n"
//
// with relative_path relative to name and separated by "/". The entries are
// sorted bytewise and the digest is the hash of their concatenation.
// Symbolic links inside the directory are not followed and contribute
// nothing; nor do empty directories. Nothing is excluded.
//
// When the directory holds the manifest or its signature file the error has
// CodeCoversManifest; see Error.Observed. ctx is checked between files and
// between the chunks of a file; a cancelled run has CodeCancelled. The error
// is always an *Error.
func (h Hasher) HashDir(ctx context.Context, root *os.Root, name string, algorithm Algorithm) (Digest, error) {
	d, _, err := h.hash(ctx, root, name, algorithm, wantDir)
	return d, err
}

// Hash returns the digest of the unit content at name: HashFile for a
// regular file and HashDir for a directory. What is on disk decides, not a
// trailing slash in the path.
func (h Hasher) Hash(ctx context.Context, root *os.Root, name string, algorithm Algorithm) (Digest, error) {
	d, _, err := h.hash(ctx, root, name, algorithm, wantEither)
	return d, err
}

// HashFile is Hasher.HashFile with the default limits.
func HashFile(ctx context.Context, root *os.Root, name string, algorithm Algorithm) (Digest, error) {
	return Hasher{}.HashFile(ctx, root, name, algorithm)
}

// HashDir is Hasher.HashDir with the default limits.
func HashDir(ctx context.Context, root *os.Root, name string, algorithm Algorithm) (Digest, error) {
	return Hasher{}.HashDir(ctx, root, name, algorithm)
}

// Hash is Hasher.Hash with the default limits.
func Hash(ctx context.Context, root *os.Root, name string, algorithm Algorithm) (Digest, error) {
	return Hasher{}.Hash(ctx, root, name, algorithm)
}

type want uint8

const (
	wantEither want = iota
	wantFile
	wantDir
)

// facts is what a hash run saw beside the digest.
type facts struct {
	// crlf: a text file with CRLF line endings was read.
	crlf bool
}

// walker is the state of one hash run.
type walker struct {
	ctx       context.Context
	lim       Hasher
	root      *os.Root
	algorithm Algorithm
	unit      string // the unit path, cleaned, with forward slashes

	manifest, signature         string      // root-relative, cleaned
	manifestInfo, signatureInfo fs.FileInfo // nil when the file does not exist

	// escapeErr is the error the root gives for a path that leaves it,
	// looked up at the first failure and kept for the run.
	escapeErr    error
	escapeProbed bool

	// beforeOpen is a seam for the tests: it runs just before each file or
	// directory is opened, where a test can replace the entry. It is nil
	// outside tests.
	beforeOpen func(osName string)

	entries int
	total   int64
	crlf    bool
	covers  bool
	buf     []byte
	lines   []string
}

func (h Hasher) hash(ctx context.Context, root *os.Root, name string, algorithm Algorithm, wanted want) (Digest, facts, error) {
	w, err := h.newWalker(ctx, root, name, algorithm)
	if err != nil {
		return Digest{}, facts{}, err
	}
	return w.run(name, wanted)
}

// newWalker checks the arguments of a hash run and prepares its state.
func (h Hasher) newWalker(ctx context.Context, root *os.Root, name string, algorithm Algorithm) (*walker, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if !algorithm.Supported() {
		return nil, unsupported(algorithm)
	}
	if root == nil {
		return nil, &Error{Code: CodeUnreadable, Path: name, Detail: "no root directory"}
	}
	if name == "" {
		return nil, &Error{Code: CodeNotFound, Detail: "the path is empty"}
	}
	w := &walker{
		ctx:       ctx,
		lim:       h.withDefaults(),
		root:      root,
		algorithm: algorithm,
		unit:      path.Clean(name),
		buf:       make([]byte, 64<<10),
	}
	w.manifest = path.Clean(w.lim.Manifest)
	w.signature = w.manifest + ".sig"
	// A manifest or signature that does not exist cannot be under the unit;
	// the error is not one.
	w.manifestInfo, _ = root.Stat(filepath.FromSlash(w.manifest))
	w.signatureInfo, _ = root.Stat(filepath.FromSlash(w.signature))
	return w, nil
}

// run hashes the unit content at name.
func (w *walker) run(name string, wanted want) (Digest, facts, error) {
	if err := w.cancelled(w.unit); err != nil {
		return Digest{}, facts{}, err
	}
	algorithm := w.algorithm
	osName := filepath.FromSlash(name)
	info, err := w.root.Stat(osName)
	if err != nil {
		return Digest{}, facts{}, w.failure(err, w.unit)
	}
	var value string
	switch {
	case info.IsDir():
		if wanted == wantFile {
			return Digest{}, facts{}, &Error{Code: CodeNotRegular, Path: w.unit, Detail: "a directory, not a file"}
		}
		if err := w.walk(osName, "", 0); err != nil {
			return Digest{}, facts{}, err
		}
		// Sorting the whole entries bytewise is what the spec says. It gives
		// the order of the paths, because "\0" sorts before every byte a
		// path can hold.
		sort.Strings(w.lines)
		sum := algorithm.newHash()
		for _, line := range w.lines {
			io.WriteString(sum, line)
		}
		value = hex.EncodeToString(sum.Sum(nil))
	case info.Mode().IsRegular():
		if wanted == wantDir {
			return Digest{}, facts{}, &Error{Code: CodeNotDirectory, Path: w.unit, Detail: "a file, not a directory"}
		}
		if value, err = w.file(osName, w.unit, false); err != nil {
			return Digest{}, facts{}, err
		}
	default:
		return Digest{}, facts{}, &Error{Code: CodeNotRegular, Path: w.unit, Detail: "neither a regular file nor a directory"}
	}
	digest := Digest{Algorithm: algorithm, Value: value}
	if w.covers {
		return Digest{}, facts{}, &Error{
			Code:     CodeCoversManifest,
			Path:     w.unit,
			Detail:   "the content includes the manifest or its signature file, so the declared hash would have to cover itself",
			Observed: digest,
		}
	}
	return digest, facts{crlf: w.crlf}, nil
}

// walk adds an entry line for every regular file under the directory.
// osDir is the directory as a path for the root; rel is the same directory
// relative to the unit, with forward slashes, "" for the unit itself.
func (w *walker) walk(osDir, rel string, depth int) error {
	if depth > w.lim.MaxDepth {
		return &Error{Code: CodeTreeTooDeep, Path: path.Join(w.unit, rel), Detail: fmt.Sprintf("nested deeper than %d directories", w.lim.MaxDepth)}
	}
	// The unit path itself may be a symbolic link; a directory below it may
	// not.
	entries, err := w.readDir(osDir, rel, depth > 0)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := w.cancelled(path.Join(w.unit, rel)); err != nil {
			return err
		}
		name := entry.Name()
		childRel := name
		if rel != "" {
			childRel = rel + "/" + name
		}
		regular := entry.Type()&fs.ModeType == 0
		if !regular && !entry.IsDir() {
			// A symbolic link, a device, a pipe or a socket: not a regular
			// file, so not part of the digest (SPEC §4.21.1).
			continue
		}
		if !utf8.ValidString(name) {
			return &Error{Code: CodeNameNotUTF8, Path: path.Join(w.unit, rel), Detail: fmt.Sprintf("the name %q is not valid UTF-8", name)}
		}
		osChild := filepath.Join(osDir, name)
		if entry.IsDir() {
			if err := w.walk(osChild, childRel, depth+1); err != nil {
				return err
			}
			continue
		}
		value, err := w.file(osChild, path.Join(w.unit, childRel), true)
		if err != nil {
			return err
		}
		w.lines = append(w.lines, childRel+"\x00"+value+"\n")
	}
	return nil
}

// readDir reads the entries of one directory, within what is left of
// MaxEntries. The directory is closed before the walk goes deeper, so the
// number of open files does not grow with the depth. noLink is true for a
// directory below the unit path, which must not be reached through a link.
func (w *walker) readDir(osDir, rel string, noLink bool) ([]fs.DirEntry, error) {
	dirPath := path.Join(w.unit, rel)
	dir, err := w.open(osDir)
	if err != nil {
		return nil, w.failure(err, dirPath)
	}
	defer dir.Close()
	info, err := dir.Stat()
	if err != nil {
		return nil, w.failure(err, dirPath)
	}
	if !info.IsDir() {
		// It was a directory a moment ago; the tree is changing.
		return nil, &Error{Code: CodeNotDirectory, Path: dirPath, Detail: "not a directory"}
	}
	if noLink {
		if err := w.sameEntry(osDir, dirPath, info); err != nil {
			return nil, err
		}
	}
	room := w.lim.MaxEntries - w.entries
	var all []fs.DirEntry
	for {
		if err := w.cancelled(dirPath); err != nil {
			return nil, err
		}
		// One more than there is room for, to tell a full tree from one
		// that is too large without reading all of a huge directory.
		batch, err := dir.ReadDir(min(room-len(all)+1, 1024))
		all = append(all, batch...)
		if len(all) > room {
			return nil, &Error{Code: CodeTooManyFiles, Path: w.unit, Detail: fmt.Sprintf("more than %d entries", w.lim.MaxEntries)}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, w.failure(err, dirPath)
		}
	}
	w.entries += len(all)
	return all, nil
}

// open opens a file or a directory for reading. The open never waits, so an
// entry that became a named pipe after its type was read cannot hang the
// run; the caller checks the type of what was opened before it reads.
func (w *walker) open(osName string) (*os.File, error) {
	if w.beforeOpen != nil {
		w.beforeOpen(osName)
	}
	return openRead(w.root, osName)
}

// sameEntry checks that the file just opened at osName is the directory
// entry of that name itself and was not reached through a symbolic link.
// Open follows links, and an entry that was a file or a directory when the
// directory was listed can be replaced by a link before it is opened.
func (w *walker) sameEntry(osName, rootPath string, opened fs.FileInfo) error {
	entry, err := w.root.Lstat(osName)
	if err != nil {
		return w.failure(err, rootPath)
	}
	if entry.Mode()&fs.ModeSymlink != 0 || !os.SameFile(entry, opened) {
		return &Error{Code: CodeUnreadable, Path: rootPath, Detail: "the entry changed while the directory was being hashed"}
	}
	return nil
}

// file streams one regular file through the hash and returns the digest in
// hex. rootPath is the file's path relative to the root, with forward
// slashes. noLink is true for a file found in a directory walk, which must
// not be reached through a link.
func (w *walker) file(osName, rootPath string, noLink bool) (string, error) {
	f, err := w.open(osName)
	if err != nil {
		return "", w.failure(err, rootPath)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", w.failure(err, rootPath)
	}
	if !info.Mode().IsRegular() {
		// It was a regular file a moment ago; the tree is changing. Nothing
		// is read from what it is now.
		return "", &Error{Code: CodeNotRegular, Path: rootPath, Detail: "not a regular file"}
	}
	if noLink {
		if err := w.sameEntry(osName, rootPath, info); err != nil {
			return "", err
		}
	}
	if info.Size() > w.lim.MaxFileSize {
		return "", w.tooLarge(rootPath, "the file", w.lim.MaxFileSize)
	}
	if rootPath == w.manifest || rootPath == w.signature ||
		(w.manifestInfo != nil && os.SameFile(info, w.manifestInfo)) ||
		(w.signatureInfo != nil && os.SameFile(info, w.signatureInfo)) {
		w.covers = true
	}
	sum := w.algorithm.newHash()
	var scan textScan
	// Read one byte more than the limit, in case the file grew after Stat.
	var n int64
	for n <= w.lim.MaxFileSize {
		if err := w.cancelled(rootPath); err != nil {
			return "", err
		}
		chunk := w.buf
		// Written so that a limit of the largest int64 does not overflow.
		if left := w.lim.MaxFileSize - n; left < int64(len(chunk)) {
			chunk = chunk[:left+1]
		}
		m, err := f.Read(chunk)
		if m > 0 {
			sum.Write(chunk[:m])
			scan.Write(chunk[:m])
			n += int64(m)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", w.failure(err, rootPath)
		}
	}
	if n > w.lim.MaxFileSize {
		return "", w.tooLarge(rootPath, "the file", w.lim.MaxFileSize)
	}
	if w.total += n; w.total > w.lim.MaxTotalSize {
		return "", w.tooLarge(w.unit, "the directory", w.lim.MaxTotalSize)
	}
	if scan.crlfText() {
		w.crlf = true
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// cancelled returns the error of a run whose context is done, and nil while
// the run may go on. name is what the run was working on.
func (w *walker) cancelled(name string) error {
	if err := w.ctx.Err(); err != nil {
		return &Error{Code: CodeCancelled, Path: name, Err: err}
	}
	return nil
}

func (w *walker) tooLarge(name, what string, limit int64) *Error {
	return &Error{Code: CodeTooLarge, Path: name, Detail: fmt.Sprintf("%s is larger than %d bytes", what, limit)}
}

// failure turns an error of the operating system into an *Error with a code.
func (w *walker) failure(err error, name string) *Error {
	e := &Error{Path: name, Err: err}
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR):
		// ENOTDIR: a component of the path is a file, so nothing is there.
		e.Code = CodeNotFound
	case w.escapes(err):
		e.Code = CodeEscapesRoot
	default:
		e.Code = CodeUnreadable
	}
	return e
}

// escapes reports whether err is the error os.Root gives for a path or a
// symbolic link that leaves the root. The standard library does not export
// that error, so it is obtained from the root itself: ".." always escapes.
// The answer is the same for every failure of a run, so the root is asked
// once.
func (w *walker) escapes(err error) bool {
	if !w.escapeProbed {
		w.escapeProbed = true
		_, probe := w.root.Lstat("..")
		var pathErr *fs.PathError
		// If a platform reported the probe as a plain system error,
		// comparing with it would match unrelated failures.
		var errno syscall.Errno
		if errors.As(probe, &pathErr) && !errors.As(pathErr.Err, &errno) {
			w.escapeErr = pathErr.Err
		}
	}
	return w.escapeErr != nil && errors.Is(err, w.escapeErr)
}

// textHead is the number of bytes Git examines to decide whether a file is
// text: a NUL byte within them makes it binary, and Git converts the line
// endings of text files only.
const textHead = 8000

// textScan watches the bytes of a file for CRLF line endings.
type textScan struct {
	seen   int64
	binary bool
	crlf   bool
	lastCR bool
}

// Write implements io.Writer. It never fails.
func (s *textScan) Write(p []byte) (int, error) {
	if !s.binary && s.seen < textHead {
		head := p[:min(int64(len(p)), textHead-s.seen)]
		if bytes.IndexByte(head, 0) >= 0 {
			s.binary = true
		}
	}
	if !s.crlf && len(p) > 0 {
		if (s.lastCR && p[0] == '\n') || bytes.Contains(p, []byte("\r\n")) {
			s.crlf = true
		}
		s.lastCR = p[len(p)-1] == '\r'
	}
	s.seen += int64(len(p))
	return len(p), nil
}

// crlfText reports whether the file is text, by Git's test, and has a CRLF.
func (s *textScan) crlfText() bool { return s.crlf && !s.binary }
