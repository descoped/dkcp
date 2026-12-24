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
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/descoped/dkcp/internal/rootfs"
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
	// looks for: a file under the unit is one of them when it is the same
	// file, by whatever path it was reached. A Manifest that does not exist
	// is no manifest; one that cannot be looked up for another reason (it
	// leaves the root) ends every run with an error.
	Manifest string
	// Budget, when it is set, bounds the bytes and the directory entries
	// that all runs with it read together, and keeps their results. Set one
	// for the units of a manifest. The other limits hold for one unit.
	Budget *Budget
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
// The root resolves name as the operating system does and never as text, so
// "link/../a.md" is the file a.md beside the target of link. (Windows
// resolves ".." before it follows a link.)
//
// The file is streamed, never held in memory. ctx is checked between the
// chunks read, and a run that is cancelled returns an error with
// CodeCancelled that wraps ctx.Err(). The error is an *Error.
func (h Hasher) HashFile(ctx context.Context, root *os.Root, name string, algorithm Algorithm) (Digest, error) {
	out := h.hash(ctx, root, name, algorithm, wantFile)
	return out.digest, out.err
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
// name is resolved once, as HashFile resolves it, and may be or pass
// through a symbolic link that stays inside root. The directory it opens is
// then walked through directory handles: every entry is opened by its own
// name in the directory it was listed in, so the names and the bytes come
// from the same directory and a path that changes during the run cannot
// redirect a later open. One handle is open for each level of the walk.
//
// When the directory holds the manifest or its signature file the error has
// CodeCoversManifest; see Error.Observed. ctx is checked between files and
// between the chunks of a file; a cancelled run has CodeCancelled. The error
// is always an *Error.
func (h Hasher) HashDir(ctx context.Context, root *os.Root, name string, algorithm Algorithm) (Digest, error) {
	out := h.hash(ctx, root, name, algorithm, wantDir)
	return out.digest, out.err
}

// Hash returns the digest of the unit content at name: HashFile for a
// regular file and HashDir for a directory. What is on disk decides, not a
// trailing slash in the path.
func (h Hasher) Hash(ctx context.Context, root *os.Root, name string, algorithm Algorithm) (Digest, error) {
	out := h.hash(ctx, root, name, algorithm, wantEither)
	return out.digest, out.err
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

// outcome is what one hash run found: the digest, or the error it ended in.
type outcome struct {
	digest Digest
	err    error
	// size is the number of bytes the digest covers, and crlf says that a
	// text file with CRLF line endings is among them. Both are set with the
	// digest only.
	size int64
	crlf bool
	// bytes and entries are what the run read and listed, also a run that
	// ended in an error. They are 0 for a result that a Budget had kept.
	bytes   int64
	entries int
	// opened describes the unit as it was opened, nil when it was not.
	opened fs.FileInfo
}

// walker is the state of one hash run.
type walker struct {
	ctx       context.Context
	lim       Hasher
	root      *os.Root
	algorithm Algorithm
	// unit is the unit path as it was given, without trailing slashes. It is
	// for messages only: no file is opened by a path built from it.
	unit string

	// The manifest and its signature file, nil when the file does not
	// exist. A file is one of them when it is the same file, not when its
	// path is spelled the same.
	manifestInfo, signatureInfo fs.FileInfo

	// escapeErr is the error the root gives for a path that leaves it,
	// looked up at the first failure and kept for the run.
	escapeErr    error
	escapeProbed bool

	// beforeOpen is a seam for the tests: it runs just before each file or
	// directory is opened, with the path At would give in the form of the
	// operating system, where a test can replace the entry. It is nil
	// outside tests.
	beforeOpen func(osName string)

	entries int
	total   int64
	// listed counts every directory entry listed, also in a run that fails.
	// entries counts only the directories that were listed to their end.
	listed int
	// read counts every byte read from a file, also in a run that fails.
	// total counts only the files that were read to their end.
	read int64
	// opened describes the unit as it was opened: the handle of the unit
	// directory or of the unit file. Everything the run reads comes through
	// that handle.
	opened fs.FileInfo
	crlf   bool
	covers bool
	buf    []byte
	lines  []string
}

// hash is the one way to a digest: a result the budget has, or a new run.
func (h Hasher) hash(ctx context.Context, root *os.Root, name string, algorithm Algorithm, wanted want) outcome {
	w, err := h.newWalker(ctx, root, name, algorithm)
	if err != nil {
		return outcome{err: err}
	}
	if err := w.cancelled(w.unit); err != nil {
		return outcome{err: err}
	}
	// A run that accepts only a file, or only a directory, can fail where
	// another one does not, so its result is not kept.
	b := w.lim.Budget
	if b == nil || wanted != wantEither {
		return w.outcome(name, wanted)
	}
	key := contentKey{root: root, manifest: w.lim.Manifest, path: name, algorithm: algorithm}
	if out, ok := b.lookup(key, w.unit, filepath.FromSlash(name)); ok {
		return out
	}
	out := w.outcome(name, wanted)
	b.keep(key, out)
	return out
}

// outcome hashes the unit content at name and adds what the run read.
func (w *walker) outcome(name string, wanted want) outcome {
	digest, err := w.run(name, wanted)
	out := outcome{digest: digest, err: err, bytes: w.read, entries: w.listed, opened: w.opened}
	if err == nil {
		out.size, out.crlf = w.total, w.crlf
	}
	return out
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
		unit:      unitForMessages(name),
	}
	var err error
	if w.manifestInfo, err = w.identity(w.lim.Manifest); err != nil {
		return nil, err
	}
	if w.signatureInfo, err = w.identity(w.lim.Manifest + ".sig"); err != nil {
		return nil, err
	}
	return w, nil
}

// identity returns the FileInfo that identifies the manifest or its
// signature file, and nil when the file does not exist: a file that does not
// exist cannot be under the unit.
//
// Any other failure ends the run. The check that a unit does not hold the
// manifest compares files, so a manifest path that cannot be looked up (one
// that leaves the root, for one) would switch the check off without a word.
func (w *walker) identity(name string) (fs.FileInfo, error) {
	info, err := w.root.Stat(filepath.FromSlash(name))
	if err == nil {
		return info, nil
	}
	if e := w.failure(err, name); e.Code != CodeNotFound {
		e.Detail = "the manifest path of the Hasher cannot be looked up"
		return nil, e
	}
	return nil, nil
}

// unitForMessages returns the unit path for the Path of an Error: as given,
// without trailing slashes. It is not cleaned. path.Clean reads "link/.." as
// ".", and when link is a symbolic link that names another directory than
// the one the operating system opens.
func unitForMessages(name string) string {
	if trimmed := strings.TrimRight(name, "/"); trimmed != "" {
		return trimmed
	}
	return name
}

// at returns the path, for messages, of the entry at rel under the unit.
func (w *walker) at(rel string) string {
	switch {
	case rel == "":
		return w.unit
	case w.unit == ".":
		return rel
	}
	return w.unit + "/" + rel
}

// run hashes the unit content at name.
func (w *walker) run(name string, wanted want) (Digest, error) {
	algorithm := w.algorithm
	// The path is handed to the root as it was given. The root resolves it
	// the way the operating system does, links and ".." included, and that
	// one resolution decides which file or directory the unit is.
	osName := filepath.FromSlash(name)
	info, err := w.root.Stat(osName)
	if err != nil {
		return Digest{}, w.failure(err, w.unit)
	}
	var value string
	switch {
	case info.IsDir():
		if wanted == wantFile {
			return Digest{}, &Error{Code: CodeNotRegular, Path: w.unit, Detail: "a directory, not a file"}
		}
		if err := w.affordable(true); err != nil {
			return Digest{}, err
		}
		// The unit path itself may be a symbolic link; nothing below it may.
		dir, err := w.openDir(w.root, osName, "")
		if err != nil {
			return Digest{}, err
		}
		if w.opened, err = dir.Stat("."); err != nil {
			dir.Close()
			return Digest{}, w.failure(err, w.unit)
		}
		err = w.walk(dir, "", 0)
		dir.Close()
		if err != nil {
			return Digest{}, err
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
			return Digest{}, &Error{Code: CodeNotDirectory, Path: w.unit, Detail: "a file, not a directory"}
		}
		if value, err = w.file(w.root, osName, "", false); err != nil {
			return Digest{}, err
		}
	default:
		return Digest{}, &Error{Code: CodeNotRegular, Path: w.unit, Detail: "neither a regular file nor a directory"}
	}
	digest := Digest{Algorithm: algorithm, Value: value}
	if w.covers {
		return Digest{}, &Error{
			Code:     CodeCoversManifest,
			Path:     w.unit,
			Detail:   "the content includes the manifest or its signature file, so the declared hash would have to cover itself",
			Observed: digest,
		}
	}
	return digest, nil
}

// walk adds an entry line for every regular file under the directory.
//
// dir is a handle of the directory, and every entry is opened by its own
// name through that handle: the names that are listed and the bytes that
// are read come from the same directory, whatever happens to the path that
// led to it. A walk that opened each file by its path from the root would
// follow a directory that was replaced by a symbolic link after it was
// listed.
//
// rel is the directory relative to the unit, with forward slashes, "" for
// the unit itself. One handle is open for each level of the walk, so their
// number is bounded by MaxDepth.
func (w *walker) walk(dir *os.Root, rel string, depth int) error {
	entries, err := w.readDir(dir, rel)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := w.cancelled(w.at(rel)); err != nil {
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
			return &Error{Code: CodeNameNotUTF8, Path: w.at(rel), Detail: fmt.Sprintf("the name %q is not valid UTF-8", name)}
		}
		if !entry.IsDir() {
			value, err := w.file(dir, name, childRel, true)
			if err != nil {
				return err
			}
			w.lines = append(w.lines, childRel+"\x00"+value+"\n")
			continue
		}
		if depth >= w.lim.MaxDepth {
			return &Error{Code: CodeTreeTooDeep, Path: w.at(childRel), Detail: fmt.Sprintf("nested deeper than %d directories", w.lim.MaxDepth)}
		}
		if err := w.walkChild(dir, name, childRel, depth+1); err != nil {
			return err
		}
	}
	return nil
}

// walkChild walks the subdirectory name of parent and closes its handle.
func (w *walker) walkChild(parent *os.Root, name, rel string, depth int) error {
	dir, err := w.openDir(parent, name, rel)
	if err != nil {
		return w.changedOr(parent, name, rel, err)
	}
	defer dir.Close()
	opened, err := dir.Stat(".")
	if err != nil {
		return w.failure(err, w.at(rel))
	}
	if err := w.sameEntry(parent, name, rel, opened); err != nil {
		return err
	}
	return w.walk(dir, rel, depth)
}

// openDir opens the directory name of parent as a handle for walk. rel is
// its path relative to the unit, for messages. The caller closes the handle.
//
// The name is opened as "name/.". os.Root.OpenRoot opens the last element
// of a path as it would a file, and waits for a writer when that element is
// a named pipe; an element before the last is opened as a directory, which
// fails at once on anything else. With "." as the last element the name is
// never opened as a file, so an entry that became a pipe after its type was
// read cannot hang the run. (Windows cleans the path to the name alone and
// has no pipes in the file system.)
//
// A symbolic link is followed while it stays inside parent. That is right
// for the unit path; for an entry below it the caller refuses the link with
// sameEntry.
func (w *walker) openDir(parent *os.Root, name, rel string) (*os.Root, error) {
	if w.beforeOpen != nil {
		w.beforeOpen(filepath.FromSlash(w.at(rel)))
	}
	dir, err := parent.OpenRoot(name + string(filepath.Separator) + ".")
	switch {
	case err == nil:
		return dir, nil
	case errors.Is(err, syscall.ENOTDIR):
		// It was a directory a moment ago; the tree is changing.
		return nil, &Error{Code: CodeNotDirectory, Path: w.at(rel), Detail: "not a directory", Err: err}
	}
	return nil, w.failure(err, w.at(rel))
}

// readDir reads the entries of one directory, within what is left of
// MaxEntries and of the budget, and returns them sorted by name. The listing
// is closed before the walk goes deeper.
func (w *walker) readDir(dir *os.Root, rel string) ([]fs.DirEntry, error) {
	dirPath := w.at(rel)
	list, err := rootfs.OpenRead(dir, ".")
	if err != nil {
		return nil, w.failure(err, dirPath)
	}
	defer list.Close()
	room, budgeted := w.lim.MaxEntries-w.entries, false
	if b := w.lim.Budget; b != nil && b.entriesLeft() < room {
		room, budgeted = b.entriesLeft(), true
	}
	var all []fs.DirEntry
	for {
		if err := w.cancelled(dirPath); err != nil {
			return nil, err
		}
		// One more than there is room for, to tell a full tree from one
		// that is too large without reading all of a huge directory.
		// Written so that a limit of the largest int does not overflow: a
		// count of zero or less would make ReadDir return every entry and
		// never io.EOF, and an empty directory would be read for ever.
		want := 1024
		if left := room - len(all); left < want {
			want = left + 1
		}
		batch, err := list.ReadDir(want)
		all = append(all, batch...)
		w.listed += len(batch)
		if w.lim.Budget != nil {
			w.lim.Budget.entries += len(batch)
		}
		if len(all) > room {
			if budgeted {
				return nil, w.overBudget(LimitEntries)
			}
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
	// A file system lists a directory in an order of its own. Walking in
	// name order makes a run that fails do so at the same entry, with the
	// same error and after the same bytes read, on every one of them.
	sort.Slice(all, func(i, j int) bool { return all[i].Name() < all[j].Name() })
	return all, nil
}

// sameEntry checks that what was opened as name in dir is the directory
// entry of that name itself and was not reached through a symbolic link.
// An open follows links, and an entry that was a file or a directory when
// the directory was listed can be replaced by a link before it is opened.
func (w *walker) sameEntry(dir *os.Root, name, rel string, opened fs.FileInfo) error {
	entry, err := dir.Lstat(name)
	if err != nil {
		return w.failure(err, w.at(rel))
	}
	if entry.Mode()&fs.ModeSymlink != 0 || !os.SameFile(entry, opened) {
		return w.changed(rel)
	}
	return nil
}

func (w *walker) changed(rel string) *Error {
	return &Error{Code: CodeUnreadable, Path: w.at(rel), Detail: "the entry changed while the directory was being hashed"}
}

// changedOr returns err, or the error of a changed entry when name in dir
// is a symbolic link now. An entry below the unit was a file or a directory
// when it was listed; a link in its place may fail to open for reasons of
// its own (it leaves the directory, it points at nothing), and the cause to
// report is that the entry changed.
func (w *walker) changedOr(dir *os.Root, name, rel string, err error) error {
	if entry, lerr := dir.Lstat(name); lerr == nil && entry.Mode()&fs.ModeSymlink != 0 {
		return w.changed(rel)
	}
	return err
}

// file streams one regular file through the hash and returns the digest in
// hex. The file is opened as name in dir; rel is its path relative to the
// unit, for messages. noLink is true for a file found in a directory walk,
// which must not be reached through a link.
//
// The open never waits, so an entry that became a named pipe after its type
// was read cannot hang the run; the type of what was opened is checked
// before anything is read.
func (w *walker) file(dir *os.Root, name, rel string, noLink bool) (string, error) {
	rootPath := w.at(rel)
	if w.beforeOpen != nil {
		w.beforeOpen(filepath.FromSlash(rootPath))
	}
	f, err := rootfs.OpenRead(dir, name)
	if err != nil {
		err = w.failure(err, rootPath)
		if noLink {
			err = w.changedOr(dir, name, rel, err)
		}
		return "", err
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
		if err := w.sameEntry(dir, name, rel, info); err != nil {
			return "", err
		}
	} else {
		// The unit file itself.
		w.opened = info
	}
	if info.Size() > w.lim.MaxFileSize {
		return "", w.tooLarge(rootPath, "the file", w.lim.MaxFileSize)
	}
	if (w.manifestInfo != nil && os.SameFile(info, w.manifestInfo)) ||
		(w.signatureInfo != nil && os.SameFile(info, w.signatureInfo)) {
		w.covers = true
	}
	// A file that does not fit is not read. The limits for one unit come
	// first: the size of a file is known without reading it, so content over
	// one of them is an error of its unit also after the budget is spent.
	if info.Size() > w.lim.MaxTotalSize-w.total {
		return "", w.tooLarge(w.unit, "the content", w.lim.MaxTotalSize)
	}
	if !noLink {
		if err := w.affordable(false); err != nil {
			return "", err
		}
	}
	most, budgeted := w.lim.MaxFileSize, false
	if b := w.lim.Budget; b != nil && b.bytesLeft() < most {
		most, budgeted = b.bytesLeft(), true
	}
	if budgeted && info.Size() > most {
		return "", w.overBudget(LimitBytes)
	}
	if w.buf == nil {
		w.buf = make([]byte, 64<<10)
	}
	sum := w.algorithm.newHash()
	var scan textScan
	// Read one byte more than the limit, in case the file grew after Stat.
	var n int64
	for n <= most {
		if err := w.cancelled(rootPath); err != nil {
			return "", err
		}
		chunk := w.buf
		// Written so that a limit of the largest int64 does not overflow.
		if left := most - n; left < int64(len(chunk)) {
			chunk = chunk[:left+1]
		}
		m, err := f.Read(chunk)
		if m > 0 {
			sum.Write(chunk[:m])
			scan.Write(chunk[:m])
			n += int64(m)
			w.read += int64(m)
			if w.lim.Budget != nil {
				w.lim.Budget.bytes += int64(m)
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", w.failure(err, rootPath)
		}
	}
	if n > most {
		if budgeted {
			return "", w.overBudget(LimitBytes)
		}
		return "", w.tooLarge(rootPath, "the file", w.lim.MaxFileSize)
	}
	// Compared before the sum is made, so that the sum cannot overflow.
	if n > w.lim.MaxTotalSize-w.total {
		return "", w.tooLarge(w.unit, "the content", w.lim.MaxTotalSize)
	}
	w.total += n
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

// affordable returns the error of a budget that is spent before the unit is
// opened, and nil while there is something left.
func (w *walker) affordable(dir bool) error {
	if b := w.lim.Budget; b != nil {
		if limit := b.spent(dir); limit != "" {
			return w.overBudget(limit)
		}
	}
	return nil
}

// overBudget ends the run, and with it every later run of the budget that
// would have to read.
func (w *walker) overBudget(limit Limit) *Error {
	w.lim.Budget.exceeded = limit
	_, most := w.lim.Budget.Exceeded()
	return &Error{Code: CodeBudgetExceeded, Path: w.unit, Detail: fmt.Sprintf("the units together need more than %d %s", most, limit)}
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
// symbolic link that leaves the root. Every handle of a walk gives the same
// error, so the root of the run is asked, once.
func (w *walker) escapes(err error) bool {
	if !w.escapeProbed {
		w.escapeProbed = true
		w.escapeErr = rootfs.EscapeError(w.root)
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
