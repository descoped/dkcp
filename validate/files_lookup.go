package validate

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"

	"github.com/descoped/dkcp/internal/rootfs"
)

// ownText is text a rule wrote itself. A diagnostic cuts every string it
// takes from the manifest; text of this type is not from the manifest and
// is kept whole.
type ownText string

// entryState is what a lookup found at a path.
type entryState uint8

const (
	// entryFound: a file, a directory or something else is there, and the
	// path names it exactly, as far as that could be compared.
	entryFound entryState = iota
	// entryMissing: nothing is there.
	entryMissing
	// entryCaseMismatch: a component differs from a name on disk only in
	// letter case.
	entryCaseMismatch
	// entryNameMismatch: the file system finds a component under a name
	// that is not the one written.
	entryNameMismatch
	// entryEscapes: a symbolic link on the path leaves the root.
	entryEscapes
	// entryUnreadable: the operating system refused the lookup.
	entryUnreadable
	// entrySkipped: the limit on entries was reached before the lookup.
	entrySkipped
	// entryUncompared: the component could not be compared with the names
	// in its directory, because the limit on directory entries was reached
	// or the context ended. Whether the path names a file exactly is then
	// not known, and nothing more is said about it.
	entryUncompared
)

// entry is what was found at one path. An entry that is not found is shared
// by every longer path that passes through it.
type entry struct {
	state entryState
	// at is the path of the component the state is about.
	at string
	// info describes what is there, behind any symbolic link. Set when
	// found.
	info fs.FileInfo
	// link is true when the component, or one before it, is a symbolic
	// link; linkAt is the first such component. isLink is true when the
	// component itself is one.
	link   bool
	linkAt string
	isLink bool
	// real is the name on disk, for a case mismatch.
	real string
	// dangling is true for a missing entry that is a symbolic link to
	// nothing.
	dangling bool
	// parentIsFile is true for a missing entry whose parent is a file.
	parentIsFile bool
	// cause says why an entry is unreadable, or why a found entry could
	// not be opened.
	cause string

	// opened, size and changed are set by open, once.
	opened  bool
	size    int64
	changed bool
	// vcs is the version control directory at the top of a directory
	// entry; vcsChecked says it was looked for.
	vcs        string
	vcsChecked bool
}

// lookup returns what is at the path p, which has no dot segments and no
// empty ones. Each component is examined once in a run: the walk goes down
// from the root, uses what is cached and stops at the first component that
// is not found.
func (f *fileChecker) lookup(p string) *entry {
	if e, ok := f.entries[p]; ok {
		return e
	}
	e := f.entries["."]
	for end := 0; ; {
		prefix := p
		next := strings.IndexByte(p[end:], '/')
		if next >= 0 {
			prefix = p[:end+next]
		}
		child, ok := f.entries[prefix]
		if !ok {
			child = f.examine(e, prefix)
			f.entries[prefix] = child
		}
		e = child
		if e.state != entryFound || next < 0 {
			break
		}
		end += next + 1
	}
	f.entries[p] = e
	return e
}

// examine looks at one component, whose parent was found.
func (f *fileChecker) examine(parent *entry, p string) *entry {
	e := &entry{at: p, link: parent.link, linkAt: parent.linkAt}
	if !parent.info.IsDir() {
		e.state, e.parentIsFile = entryMissing, true
		return e
	}
	if f.examined >= f.lim.MaxEntries {
		f.stop(fmt.Sprintf("the limit on file system entries (%d) was reached", f.lim.MaxEntries))
		e.state = entrySkipped
		return e
	}
	f.examined++

	// The names in the directory come first. Without them the component
	// cannot be told from a name in another letter case: one file system
	// finds such a name and another does not. Going on would give a result
	// that depends on the platform, and on how much of the limit on
	// directory entries the earlier units left.
	dir, name := path.Split(p)
	names := f.listing(path.Clean(dir))
	switch {
	case names == nil:
		e.state = entryUncompared
		return e
	case names.cause != "":
		// A fact about the tree, not about a limit: the same in every run.
		e.state, e.cause = entryUnreadable, "its directory cannot be listed: "+names.cause
		return e
	}

	osName := filepath.FromSlash(p)
	// Lstat, so that a symbolic link is seen and not followed unseen.
	info, err := f.root.Lstat(osName)
	switch {
	case err == nil:
	case notExist(err):
		e.state = entryMissing
	case f.escapes(err):
		e.state = entryEscapes
		return e
	default:
		e.state, e.cause = entryUnreadable, cause(err)
		return e
	}

	// Compare the component with the names in its directory. A file system
	// that ignores letter case or the Unicode normal form finds a file
	// under a name that is not the one stored, and one that compares bytes
	// does not find it at all. The listing tells the two apart from a path
	// that is right, on both kinds.
	switch {
	case names.has(name):
	default:
		if real, ok := names.caseVariant(name); ok {
			e.state, e.real = entryCaseMismatch, real
			return e
		}
		if err == nil {
			// Found, and neither by its bytes nor by its letters. What the
			// file system matched it by cannot be said here: the standard
			// library has no Unicode normalisation (finding F3).
			e.state = entryNameMismatch
			return e
		}
	}
	if err != nil {
		return e
	}

	if info.Mode()&fs.ModeSymlink != 0 {
		e.isLink = true
		if !e.link {
			e.link, e.linkAt = true, p
		}
		// Stat follows the link, and the root refuses a target outside it.
		info, err = f.root.Stat(osName)
		switch {
		case err == nil:
		case notExist(err):
			e.state, e.dangling = entryMissing, true
			return e
		case f.escapes(err):
			e.state = entryEscapes
			return e
		default:
			e.state, e.cause = entryUnreadable, cause(err)
			return e
		}
	}
	e.info = info
	return e
}

// open opens a found file or directory once, to learn whether it can be
// read, and takes the size from what was opened. The open does not wait, so
// an entry that became a named pipe after it was examined cannot hang the
// run.
//
// The open is a second read of the path, after the lookup. What it opened
// must be the file the lookup examined; a path that leads somewhere else
// now is reported as changed, and nothing is taken from it.
func (f *fileChecker) open(e *entry, p string) {
	if e.opened {
		return
	}
	e.opened = true
	file, err := rootfs.OpenRead(f.root, filepath.FromSlash(p))
	if err != nil {
		e.cause = cause(err)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		e.cause = cause(err)
		return
	}
	if !os.SameFile(info, e.info) || info.IsDir() != e.info.IsDir() || info.Mode().IsRegular() != e.info.Mode().IsRegular() {
		e.changed = true
		return
	}
	e.size = info.Size()
}

// notExist reports whether a lookup failed because nothing is there.
// ENOTDIR means a component of the path is a file.
func notExist(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// escapes reports whether err is the error of a path or a symbolic link
// that leaves the root.
func (f *fileChecker) escapes(err error) bool {
	return f.escape != nil && errors.Is(err, f.escape)
}

// listing is the names in one directory.
type listing struct {
	names map[string]struct{}
	// cause is set, and names is not, when the operating system refused to
	// list the directory.
	cause string
	// folded maps the case-folded form of each name to the name, built at
	// the first use. Of two names with one folded form the bytewise
	// smaller is kept, so the answer does not depend on the order the
	// directory was read in.
	folded map[string]string
}

func (l *listing) has(name string) bool {
	_, ok := l.names[name]
	return ok
}

// caseVariant returns a name in the directory that differs from name only
// in letter case.
func (l *listing) caseVariant(name string) (string, bool) {
	if !utf8.ValidString(name) {
		return "", false
	}
	if l.folded == nil {
		l.folded = make(map[string]string, len(l.names))
		for stored := range l.names {
			// A name that is not UTF-8 has no letters to fold.
			if !utf8.ValidString(stored) {
				continue
			}
			key := foldKey(stored)
			if kept, ok := l.folded[key]; !ok || stored < kept {
				l.folded[key] = stored
			}
		}
	}
	real, ok := l.folded[foldKey(name)]
	return real, ok
}

// foldKey maps a name to a key that is equal for two names exactly when
// strings.EqualFold says they are equal: Unicode simple case folding, one
// code point at a time. That is the folding the standard library has. Full
// case folding ("ß" and "SS") and the normal forms are not applied.
func foldKey(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r < utf8.RuneSelf:
			if 'a' <= r && r <= 'z' {
				r -= 'a' - 'A'
			}
		default:
			// The smallest code point of the folding orbit stands for all
			// of them.
			least := r
			for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
				least = min(least, next)
			}
			r = least
		}
		b.WriteRune(r)
	}
	return b.String()
}

// listing returns the names in the directory at the cleaned path dir. It
// returns nil when the directory was not read, because the limit on
// directory entries was reached or the context ended, and a listing with a
// cause when the operating system refused. Each directory is read once.
func (f *fileChecker) listing(dir string) *listing {
	if names, ok := f.dirs[dir]; ok {
		return names
	}
	names := f.readDir(dir)
	f.dirs[dir] = names
	return names
}

func (f *fileChecker) readDir(dir string) *listing {
	limit := fmt.Sprintf("the limit on directory entries (%d) was reached", f.lim.MaxDirEntries)
	room := f.lim.MaxDirEntries - f.listed
	if room <= 0 {
		f.stop(limit)
		return nil
	}
	d, err := rootfs.OpenRead(f.root, filepath.FromSlash(dir))
	if err != nil {
		return &listing{cause: cause(err)}
	}
	defer d.Close()
	names := map[string]struct{}{}
	for {
		if f.done() {
			return nil
		}
		// One more than there is room for, to tell a directory that fits
		// from one that does not without reading all of a huge one. Written
		// so that a limit of the largest int does not overflow: a count of
		// zero or less makes ReadDir return every entry and never io.EOF.
		want := 1024
		if left := room - len(names); left < want {
			want = left + 1
		}
		batch, err := d.ReadDir(want)
		for _, entry := range batch {
			names[entry.Name()] = struct{}{}
		}
		if len(names) > room {
			// A directory that does not fit uses up the limit: no later
			// directory is listed either, as for every limit of the run.
			f.listed = f.lim.MaxDirEntries
			f.stop(limit)
			return nil
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return &listing{cause: cause(err)}
		}
	}
	f.listed += len(names)
	return &listing{names: names}
}

// notPortable reports the first segment of a path that is not a file name
// on every platform, with what is wrong with it. Empty segments and dot
// segments are not names and are passed over. These are the
// names Windows cannot hold or reads as something else; os.Root refuses
// some of them there with an error that is neither "not found" nor the
// same on every version. Judging the text keeps the answer the same on
// every platform (finding F5).
func notPortable(p string) (segment string, reason ownText) {
	for len(p) > 0 {
		segment, p, _ = strings.Cut(p, "/")
		if reason := segmentProblem(segment); reason != "" {
			return segment, reason
		}
	}
	return "", ""
}

func segmentProblem(segment string) ownText {
	if segment == "" || segment == "." || segment == ".." {
		return ""
	}
	if strings.ContainsAny(segment, `<>:"|?*`) {
		return `a character that Windows does not allow in a file name (one of < > : " | ? *)`
	}
	if last := segment[len(segment)-1]; last == '.' || last == ' ' {
		return "a trailing dot or space, which Windows does not keep"
	}
	// A device name is reserved with any extension, and with spaces before
	// the dot.
	base, _, _ := strings.Cut(segment, ".")
	if reservedDeviceName(strings.TrimRight(base, " ")) {
		return "a device name that Windows reserves"
	}
	return ""
}

// reservedDeviceName reports whether name, without extension, is a device
// name of Windows: CON, PRN, AUX, NUL, COM1 to COM9, LPT1 to LPT9, the
// same with a superscript digit, CONIN$ and CONOUT$, in any letter case.
func reservedDeviceName(name string) bool {
	upper := strings.ToUpper(name)
	switch upper {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	if rest, ok := strings.CutPrefix(upper, "COM"); ok {
		return deviceNumber(rest)
	}
	if rest, ok := strings.CutPrefix(upper, "LPT"); ok {
		return deviceNumber(rest)
	}
	return false
}

func deviceNumber(s string) bool {
	switch s {
	case "1", "2", "3", "4", "5", "6", "7", "8", "9", "\u00b9", "\u00b2", "\u00b3":
		return true
	}
	return false
}
