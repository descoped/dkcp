package integrity

import (
	"errors"
	"io/fs"
	"os"
)

// The limits of a zero Budget: what one run may read to hash the content of
// all units together. The spec gives none (finding P7).
const (
	// DefaultMaxRunBytes is the most bytes read from files, 4 GiB.
	DefaultMaxRunBytes int64 = 4 << 30
	// DefaultMaxRunEntries is the most entries of directories listed.
	DefaultMaxRunEntries = 100_000
)

// Limit names one of the two limits of a Budget.
type Limit string

const (
	// LimitBytes is Budget.MaxBytes.
	LimitBytes Limit = "bytes"
	// LimitEntries is Budget.MaxEntries.
	LimitEntries Limit = "directory entries"
)

// maxShareComparisons bounds the search for content that was hashed under
// another path. Files are compared only when their size, modification time
// and mode agree, so only a tree of very many such files meets it. After it
// the content is hashed again, which costs the budget and changes no answer.
const maxShareComparisons = 1 << 20

// Budget bounds what the hashes of many units cost together, and keeps
// their results. The limits of a Hasher hold for the content of one unit,
// so without a Budget the work grows with units times content: a manifest
// of a few kilobytes can name one large directory a thousand times.
//
// Set Hasher.Budget to one Budget for every unit of a run. It counts the
// bytes read and the directory entries listed, also those of a run that
// failed. Entries count on their own, because an empty file has no bytes
// and still has to be opened. Content that does not fit in what is left is
// CodeBudgetExceeded, and so is everything after it that has no result yet:
// which content is hashed then depends on the order of the units and not on
// the size of what comes later. Content over a limit for one unit has the
// code of that limit, whatever is left, when that is known before it is
// read. In a directory, a file or a total over a limit that the walk would
// reach after the budget ran out is not reported: the content is skipped.
//
// A result is kept for each root, manifest, path and algorithm. A digest is
// also used for another path to the same file or directory, a symbolic or a
// hard link: what a digest depends on (the bytes of a file, the tree below
// a directory, whether the manifest is in it) does not depend on the path
// that led there. Content is therefore read once in a run, and a change to
// it during the run may not be seen. A failure is kept for its own path
// only, because it names one.
//
// The zero value is ready to use and applies the defaults. A Budget is for
// one run and is not safe for concurrent use.
type Budget struct {
	// MaxBytes is the most bytes read, and MaxEntries the most directory
	// entries listed. Zero or less means the default.
	MaxBytes   int64
	MaxEntries int

	bytes       int64
	entries     int
	exceeded    Limit
	results     map[contentKey]outcome
	files       map[fileKey][]sharedContent
	comparisons int
}

// Exceeded returns the limit that content did not fit in and its value, and
// "" while everything asked for was hashed.
func (b *Budget) Exceeded() (limit Limit, most int64) {
	switch b.exceeded {
	case LimitBytes:
		return LimitBytes, b.maxBytes()
	case LimitEntries:
		return LimitEntries, int64(b.maxEntries())
	}
	return "", 0
}

// contentKey names one hash run: the content at a path. The manifest is part
// of it, because CodeCoversManifest depends on it.
type contentKey struct {
	root      *os.Root
	manifest  string
	path      string
	algorithm Algorithm
}

// fileKey is what two paths to one file or directory always share. It only
// narrows the candidates; os.SameFile decides.
type fileKey struct {
	root      *os.Root
	manifest  string
	algorithm Algorithm
	size      int64
	modTime   int64
	mode      fs.FileMode
}

type sharedContent struct {
	info fs.FileInfo
	out  outcome
}

func (k contentKey) of(info fs.FileInfo) fileKey {
	return fileKey{root: k.root, manifest: k.manifest, algorithm: k.algorithm,
		size: info.Size(), modTime: info.ModTime().UnixNano(), mode: info.Mode()}
}

func (b *Budget) maxBytes() int64 {
	if b.MaxBytes <= 0 {
		return DefaultMaxRunBytes
	}
	return b.MaxBytes
}

func (b *Budget) maxEntries() int {
	if b.MaxEntries <= 0 {
		return DefaultMaxRunEntries
	}
	return b.MaxEntries
}

func (b *Budget) bytesLeft() int64 { return b.maxBytes() - b.bytes }
func (b *Budget) entriesLeft() int { return b.maxEntries() - b.entries }

// spent returns the limit that keeps new content from being hashed, "" for
// none. Only a directory needs entries.
func (b *Budget) spent(dir bool) Limit {
	switch {
	case b.exceeded != "":
		return b.exceeded
	case b.bytesLeft() <= 0:
		return LimitBytes
	case dir && b.entriesLeft() <= 0:
		return LimitEntries
	}
	return ""
}

// lookup returns the result kept for the content at a path, or for the file
// or directory that is there.
func (b *Budget) lookup(key contentKey, unit, osName string) (outcome, bool) {
	if out, ok := b.results[key]; ok {
		return out, true
	}
	info, err := key.root.Stat(osName)
	if err != nil {
		return outcome{}, false
	}
	for _, known := range b.files[key.of(info)] {
		if b.comparisons >= maxShareComparisons {
			break
		}
		b.comparisons++
		if !os.SameFile(known.info, info) {
			continue
		}
		out := known.out
		var e *Error
		if errors.As(out.err, &e) {
			named := *e
			named.Path = unit
			out.err = &named
		}
		b.results[key] = out
		return out, true
	}
	return outcome{}, false
}

// keep stores the result of a run for the paths that follow. A run that was
// cancelled, or that the budget ended, says nothing about the content.
func (b *Budget) keep(key contentKey, out outcome) {
	var e *Error
	if errors.As(out.err, &e) && (e.Code == CodeCancelled || e.Code == CodeBudgetExceeded) {
		return
	}
	// What was read is told once, by the run that read it.
	out.bytes, out.entries = 0, 0
	if b.results == nil {
		b.results, b.files = map[contentKey]outcome{}, map[fileKey][]sharedContent{}
	}
	b.results[key] = out
	if out.opened != nil && (e == nil || e.Code == CodeCoversManifest) {
		file := key.of(out.opened)
		b.files[file] = append(b.files[file], sharedContent{out.opened, out})
	}
}
