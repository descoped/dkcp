package validate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/internal/rootfs"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/signature"
)

// The limits a zero FileLimits applies. The specification gives none for
// local files (finding P7).
const (
	// DefaultMaxFileEntries is the most file system entries examined. It
	// equals the ceiling on units, so with the defaults every unit of a
	// manifest that was accepted is looked at.
	DefaultMaxFileEntries = 100_000
	// DefaultMaxDirEntries is the most directory entries listed to compare
	// unit paths with the names on disk.
	DefaultMaxDirEntries = 100_000
	// DefaultMaxHashBytes is the most bytes hashed for all units together,
	// 4 GiB.
	DefaultMaxHashBytes = integrity.DefaultMaxRunBytes
	// DefaultMaxHashEntries is the most directory entries listed to hash
	// the directories of all units together.
	DefaultMaxHashEntries = integrity.DefaultMaxRunEntries
)

// FileLimits bound the work of the file system rules, so that a manifest
// cannot make a validator read without end (finding P7). A zero or negative
// limit means its default.
//
// When a limit is reached the rest is not checked, and one info notice with
// the code file_checks_skipped counts the units it left out and the hashes
// that were not verified. A manifest with that notice and no error is valid
// as far as it was looked at, and the notice says how far.
//
// A limit skips; it never changes an answer. Every diagnostic a run with
// limits gives for a unit is one the run without limits gives for it, with
// the same code and severity, wherever the unit stands in the list. A check
// that was skipped is counted in the notice: its unit is never taken as
// verified, and the skipped check makes the manifest neither valid nor
// invalid.
//
// What depends on the order of the units, by design:
//
//   - Which units a spent limit skips. Units are checked in the order they
//     are declared. MaxEntries and MaxDirEntries are used up by the paths
//     of the earlier units, and MaxHashBytes and MaxHashEntries by their
//     content: units are hashed up to the first whose content does not fit
//     in what is left, and no later content is hashed. Because a unit that would be an
//     error can be among the skipped, two orders of the same units can
//     give a valid and an invalid manifest; the one with skipped units
//     says so in its notice.
//   - duplicate_unit_path is reported on every unit after the first, in
//     declaration order, that names a path or a file, and names that first
//     unit.
//
// Nothing depends on the order a file system lists a directory in, or on
// the iteration order of a map. A context that ends is the one limit that
// is not repeatable.
type FileLimits struct {
	// MaxEntries is the most file system entries examined: every distinct
	// path a unit names and every directory on the way to it. Each is
	// looked up once and opened at most once, however many units name it,
	// so this is also the limit on files opened.
	MaxEntries int
	// MaxDirEntries is the most directory entries listed, over all the
	// directories that hold a unit path. The listings are what a path is
	// compared with to find a name that differs only in letter case. A
	// unit whose path passes through a directory that was not listed is
	// skipped: without the names, one file system finds a name in another
	// letter case and another does not.
	MaxDirEntries int
	// MaxHashBytes is the budget of bytes read to verify the declared
	// hashes of all units together, and MaxHashEntries the budget of
	// directory entries listed for that: an empty file has no bytes, and it
	// still has to be opened. A file or directory is hashed once for each
	// algorithm, however many units declare a hash for it and by whatever
	// path. A file that does not fit in what is left is not read. See
	// integrity.Budget.
	MaxHashBytes   int64
	MaxHashEntries int
	// Hasher holds the limits for the content of one unit: the size of a
	// file, and the size, the number of entries and the depth of a
	// directory. Content beyond them is the error
	// content_hash_not_verified, whatever is left of the budget: the size
	// of a file is known before it is read, and a directory unit is an
	// error as soon as the walk has seen that it is over a limit. A
	// directory that the budget ends before that is known is skipped. Its
	// Manifest and Budget fields are not read; the manifest is the one
	// Options.ManifestPath names.
	Hasher integrity.Hasher
}

func (l FileLimits) withDefaults() FileLimits {
	if l.MaxEntries <= 0 {
		l.MaxEntries = DefaultMaxFileEntries
	}
	if l.MaxDirEntries <= 0 {
		l.MaxDirEntries = DefaultMaxDirEntries
	}
	if l.MaxHashBytes <= 0 {
		l.MaxHashBytes = DefaultMaxHashBytes
	}
	if l.MaxHashEntries <= 0 {
		l.MaxHashEntries = DefaultMaxHashEntries
	}
	l.Hasher.Budget = &integrity.Budget{MaxBytes: l.MaxHashBytes, MaxEntries: l.MaxHashEntries}
	return l
}

// maxIdentityComparisons bounds the comparisons of the rule that finds two
// paths to one file. Files are compared only when their size, modification
// time and mode agree, so the bound is met only by a tree made of very many
// such files. Like the other limits of a run it is used up in declaration
// order and skips: a unit that is not compared is counted in the notice,
// and a duplicate that is reported is a true one.
const maxIdentityComparisons = 1 << 20

// fileChecker is the state of one run of the file system rules.
type fileChecker struct {
	c   *checker
	ctx context.Context
	// root is the directory of the manifest. Every file is reached through
	// it and through nothing else.
	root *os.Root
	// manifest is the file name of the manifest in root.
	manifest string
	lim      FileLimits
	// escape is the error the root gives for a path that leaves it, or nil.
	escape error

	// entries holds what was found at each path looked up, by the cleaned
	// path. A path that fails shares the entry of the component it failed
	// at.
	entries  map[string]*entry
	examined int
	// dirs holds the listing of each directory read, by its cleaned path;
	// nil for a directory that could not be listed.
	dirs   map[string]*listing
	listed int

	// firstUnit maps a cleaned path to the first unit that names it.
	firstUnit map[string]int
	// identity groups the files found by what is cheap to compare, so that
	// os.SameFile is asked only about files that could be the same one.
	identity    map[identityKey][]identityMember
	comparisons int

	// contents is set for a run of Contents, which reads the content of
	// every unit instead of comparing it with what the unit declares. It
	// has one element for each unit; current is the one being filled.
	contents []UnitContent
	current  int

	// What was not checked, and why.
	reasons         []string
	skippedPaths    int
	skippedNames    int
	skippedHashes   int
	skippedIdentity int
	skippedContents int
}

// checkFiles applies the file system rules. It runs only when Options.Root
// is set.
//
// The rules start from the manifest: they look at the paths it names and
// at the signature file its own name implies, and at nothing else. A file
// in the directory that no unit names is not found and not reported; that
// comparison starts from the tree and belongs to package sync.
func checkFiles(c *checker) {
	f, problem := newFileChecker(c)
	if problem != "" {
		// The caller asked for the rules and none could run. Saying nothing
		// would read as "the tree agrees with the manifest".
		c.notice(diag.SeverityError, diag.RootUnusable, pos{}, loc{}, "the file system rules did not run: %s", problem)
		return
	}
	if f.root != c.opts.Root {
		defer f.root.Close()
	}
	f.checkSignatureFile()
	c.eachUnit(f.checkUnit)
	f.reportSkipped()
}

// newFileChecker prepares a run. It returns a description of the problem
// when the root or the manifest path cannot be used.
func newFileChecker(c *checker) (*fileChecker, ownText) {
	name := c.opts.ManifestPath
	if name == "" {
		name = integrity.DefaultManifest
	}
	if _, problem := manifest.CheckPath(name); problem != "" {
		return nil, ownText("the manifest path must be a relative path inside the root: " + problem)
	}
	// A ".." is not removed as text: after a symbolic link the file system
	// reads it another way (finding L1). The caller knows where the manifest
	// is and can say so without one.
	for segment := range strings.SplitSeq(name, "/") {
		if segment == ".." {
			return nil, `the manifest path has a ".." segment`
		}
	}
	dir, base := path.Split(path.Clean(name))
	if base == "." || strings.HasSuffix(name, "/") {
		return nil, "the manifest path names a directory"
	}
	if _, reason := notPortable(name); reason != "" {
		return nil, "the manifest path has " + reason
	}
	root := c.opts.Root
	if dir != "" {
		// Unit paths are relative to the manifest (SPEC §4.3) and must stay
		// inside its directory (§14). Opening that directory as a root of
		// its own makes the operating system hold them to it.
		sub, err := root.OpenRoot(filepath.FromSlash(path.Clean(dir)))
		if err != nil {
			return nil, ownText("the directory of the manifest cannot be opened: " + cause(err))
		}
		root = sub
	}
	info, err := root.Stat(".")
	if err != nil {
		if root != c.opts.Root {
			root.Close()
		}
		return nil, ownText("the root directory cannot be read: " + cause(err))
	}
	// The manifest need not exist. One that is there and cannot be looked
	// up (a link that leaves the root) would end every hash with an error
	// of its own, because "is this file the manifest" could not be decided.
	if _, err := root.Stat(base); err != nil && !notExist(err) {
		if root != c.opts.Root {
			root.Close()
		}
		return nil, ownText("the manifest cannot be looked up in the root: " + cause(err))
	}
	ctx := c.opts.Context
	if ctx == nil {
		ctx = context.Background()
	}
	f := &fileChecker{
		c:         c,
		ctx:       ctx,
		root:      root,
		manifest:  base,
		lim:       c.opts.Files.withDefaults(),
		escape:    rootfs.EscapeError(root),
		entries:   map[string]*entry{".": {state: entryFound, info: info, at: "."}},
		dirs:      map[string]*listing{},
		firstUnit: map[string]int{},
		identity:  map[identityKey][]identityMember{},
	}
	f.lim.Hasher.Manifest = base
	return f, ""
}

// checkUnit applies the rules to the path of one unit and to what the unit
// declares about the file there.
func (f *fileChecker) checkUnit(i int, u *manifest.Unit, where loc) {
	c := f.c
	written, ok := u.Path.Get()
	if !ok || blank(written) {
		// The static rules report a unit without a path.
		return
	}
	here, pathLoc := at(u.Path), where.field("path")

	// A manifest that was parsed cannot hold such a path: Parse refuses it.
	// One built in code can, and nothing is looked up for it.
	if code, problem := manifest.CheckPath(written); code != "" {
		c.errorf(code, here, pathLoc, "%s", problem)
		f.notVerified(u, where, "the path is refused")
		return
	}
	// Windows cannot hold some names, and what os.Root says about them
	// there differs. They are judged as text, also the ones a ".." takes
	// back, and never looked up.
	segment, unportable := notPortable(written)
	if unportable != "" {
		c.warnf(diag.PathNotPortable, here, pathLoc,
			"the path segment %q has %s; whether the file exists was not checked", segment, unportable)
	}

	// The file a path names is the one the operating system opens for it,
	// and package integrity hands the path to the root as written (finding
	// L1). The rules below work on the cleaned path, so that two spellings
	// of one path are one entry. Cleaning is text, and it is used only
	// where it gives the same file: see resolve.
	clean := path.Clean(written)
	var e *entry
	if hasParentSegment(written) {
		if unportable != "" {
			f.notVerified(u, where, "the path is not a file name on every platform")
			return
		}
		if f.done() {
			f.skipUnit(u)
			return
		}
		var from, what ownText
		clean, e, from, what = f.resolve(written)
		if what != "" {
			c.warnf(diag.PathAmbiguous, here, pathLoc,
				`the path goes up ("..") from %q, %s: the file system and a reader that removes ".." as text do not agree on what the path names; it was not checked further`,
				string(from), what)
			f.notVerified(u, where, `the path does not name one file: it goes up ("..") from a symbolic link, a file or a name that does not exist`)
			return
		}
	}
	first, repeated := 0, false
	if e == nil {
		first, repeated = f.firstUnit[clean]
		if repeated {
			// The specification does not say that two units may not share a
			// file. They can then disagree about it: one access level and
			// one sensitivity for one file is what a consumer needs
			// (finding F7).
			c.warnf(diag.DuplicateUnitPath, here, pathLoc,
				"the path %q is already named by units[%d]", written, first)
		} else {
			f.firstUnit[clean] = i
		}
		if unportable != "" {
			f.notVerified(u, where, "the path is not a file name on every platform")
			return
		}
		if f.done() {
			f.skipUnit(u)
			return
		}
		e = f.lookup(clean)
	}
	switch e.state {
	case entrySkipped:
		f.skipUnit(u)
		return
	case entryUncompared:
		f.skippedNames++
		f.limited()
		if _, ok := declaredHash(u); ok {
			f.skippedHashes++
		}
		return
	case entryMissing:
		// SPEC.md:1758: "Parsers SHOULD warn if a declared path does not
		// exist, but MUST NOT treat a missing file as a parse error."
		// SPEC.md:3668 lists it among the warnings.
		f.symlink(here, pathLoc, e)
		switch {
		case e.dangling:
			c.warnf(diag.PathNotFound, here, pathLoc, "the symbolic link %q leads to nothing", e.at)
		case e.parentIsFile:
			c.warnf(diag.PathNotFound, here, pathLoc, "the path %q does not exist: %q is a file, not a directory", written, path.Dir(e.at))
		default:
			c.warnf(diag.PathNotFound, here, pathLoc, "the path %q does not exist: nothing is at %q", written, e.at)
		}
		f.notVerified(u, where, "the path does not exist")
		return
	case entryCaseMismatch:
		// The same answer on every platform: where case is ignored the file
		// is found, where it is not the path names nothing, and both are
		// reported as this warning (finding F3).
		c.warnf(diag.PathCaseMismatch, here, pathLoc,
			"the path %q differs from the name on disk only in letter case: %q is stored as %q; the file was not checked further",
			written, path.Base(e.at), e.real)
		f.notVerified(u, where, "the path does not name the file exactly")
		return
	case entryNameMismatch:
		c.warnf(diag.PathNameMismatch, here, pathLoc,
			"the file system finds %q, and no entry of its directory has exactly that name: the name on disk is written another way, such as in another Unicode normal form; the file was not checked further",
			e.at)
		f.notVerified(u, where, "the path does not name the file exactly")
		return
	case entryEscapes:
		// SPEC.md:3943: "Parsers MUST NOT resolve path values that traverse
		// outside the manifest's root directory". A link does what ".."
		// does (finding P6).
		c.errorf(diag.PathSymlinkEscapesRoot, here, pathLoc,
			"%q is a symbolic link that leaves the directory of the manifest", e.at)
		f.notVerified(u, where, "the path leaves the directory of the manifest")
		return
	case entryUnreadable:
		f.symlink(here, pathLoc, e)
		c.warnf(diag.PathUnreadable, here, pathLoc, "%q cannot be examined: %s", e.at, e.cause)
		f.unread(u, where, "the path cannot be read", unreadError)
		return
	}

	f.symlink(here, pathLoc, e)
	// The unit says a directory is meant by a trailing slash, as the one
	// directory unit of the specification does (SPEC.md:3478), or by
	// naming the manifest's own directory.
	saysDirectory := clean == "." || strings.HasSuffix(written, "/") || strings.HasSuffix(written, "/.") || strings.HasSuffix(written, "/..")
	switch {
	case e.info.IsDir():
		// SPEC.md:1751 calls the target "the content file"; a directory is
		// defined only for content_hash (SPEC.md:3490). So a directory is
		// accepted when the unit says so or declares a hash (finding F2).
		if !saysDirectory && !u.ContentHash.IsSet() {
			c.warnf(diag.PathIsDirectory, here, pathLoc,
				"the path %q names a directory; write a trailing slash if a directory is meant", written)
			if f.contents != nil {
				f.withholdExisting("the path names a directory, and the unit does not say that a directory is meant")
				return
			}
		}
	case e.info.Mode().IsRegular():
		if saysDirectory {
			c.warnf(diag.PathNotDirectory, here, pathLoc,
				"the path %q ends in a slash and names a file", written)
		}
	default:
		// A named pipe, a device or a socket. Reading one can block or
		// never end, so it is not opened, and no reading of the
		// specification makes it content (finding F4).
		c.errorf(diag.PathNotRegular, here, pathLoc,
			"the path %q names neither a regular file nor a directory", written)
		f.notVerified(u, where, "the path is not a regular file or a directory")
		return
	}

	f.open(e, clean)
	switch {
	case e.changed:
		c.warnf(diag.PathUnreadable, here, pathLoc,
			"the path %q changed while it was examined; nothing was read from what it is now", written)
		f.unread(u, where, "the path changed while it was examined", unreadError)
		return
	case e.cause != "":
		c.warnf(diag.PathUnreadable, here, pathLoc, "the path %q cannot be opened for reading: %s", written, e.cause)
		f.unread(u, where, "the path cannot be read", unreadError)
		return
	}

	if !repeated {
		if other, same := f.sameFile(e, i, clean); same {
			c.warnf(diag.DuplicateUnitPath, here, pathLoc,
				"the path %q is the same file as %q, which units[%d] names", written, other.path, other.unit)
		}
	}
	if f.contents != nil {
		f.readContent(u, where, e, clean)
		return
	}
	if !u.ContentHash.IsSet() && f.isManifest(e) {
		// With a hash it is an error already: the hash covers itself.
		c.warnf(diag.UnitNamesManifest, here, pathLoc,
			"the path %q names the manifest or its signature file; the raw manifest is not content for an agent, and its content is not served", written)
	}
	f.checkSize(u, where, e)
	f.checkHash(u, where, e, clean)
}

// isManifest reports whether the entry is the manifest that is validated or
// its signature envelope, also under another name (finding TR22).
func (f *fileChecker) isManifest(e *entry) bool {
	for _, name := range []string{f.manifest, f.manifest + signature.EnvelopeSuffix} {
		if info, err := f.root.Stat(name); err == nil && os.SameFile(info, e.info) {
			return true
		}
	}
	return false
}

// hasParentSegment reports whether a path has a ".." segment.
func hasParentSegment(p string) bool {
	return p == ".." || strings.HasPrefix(p, "../") || strings.HasSuffix(p, "/..") || strings.Contains(p, "/../")
}

// resolve cleans a unit path that has ".." segments, where cleaning it as
// text gives the file the operating system opens, and says where it does
// not.
//
// The operating system resolves a path one segment at a time, and ".." is
// the parent of the directory it has reached. Removing "name/.." from the
// text gives the same directory exactly when name is a directory there and
// not a symbolic link. After a link, ".." is the parent of the link's
// target; after a file or a name that does not exist, the file system finds
// nothing, and the text reads on. Windows removes ".." from the text before
// it opens anything, so on such a path two platforms open two files
// (finding L1). The rules cannot describe "the file" of such a path, so it
// is reported and not looked at: from is the path the ".." goes up from and
// what says what is there.
//
// Each segment a ".." takes back is looked up, by a path that has no ".."
// in it, so the answer is the same on every platform. When that lookup
// ends in something the caller reports anyway (a link that leaves the
// root, a name in another letter case, the limit on entries), its entry is
// returned as stopped, and clean is not complete.
func (f *fileChecker) resolve(written string) (clean string, stopped *entry, from, what ownText) {
	var kept []string
	for segment := range strings.SplitSeq(written, "/") {
		switch segment {
		case "", ".":
			continue
		case "..":
		default:
			kept = append(kept, segment)
			continue
		}
		// manifest.CheckPath refused a path that goes above the root.
		below := strings.Join(kept, "/")
		e := f.lookup(below)
		switch {
		case e.state == entryMissing && e.dangling && e.at == below:
			return "", nil, ownText(below), "which is a symbolic link"
		case e.state == entryMissing:
			return "", nil, ownText(below), "which does not exist"
		case e.state != entryFound:
			return "", e, "", ""
		case e.isLink:
			return "", nil, ownText(below), "which is a symbolic link"
		case !e.info.IsDir():
			return "", nil, ownText(below), "which is not a directory"
		}
		kept = kept[:len(kept)-1]
	}
	if len(kept) == 0 {
		return ".", nil, "", ""
	}
	return strings.Join(kept, "/"), nil, "", ""
}

// symlink reports a symbolic link on the way to an entry. The specification
// does not say what a unit path that is a link means (findings T4, F4). The link
// is followed while it stays inside the root, as package integrity does,
// and reported: a checkout without link support holds a small text file in
// its place, and a link inside a directory unit is not followed at all.
func (f *fileChecker) symlink(here pos, pathLoc loc, e *entry) {
	if e.link {
		f.c.warnf(diag.PathSymlink, here, pathLoc, "the path is, or passes through, the symbolic link %q", e.linkAt)
	}
}

// checkSize compares hints.size_bytes with the file. SPEC.md:2581 defines
// the field as the "Raw file size in bytes", and SPEC.md:2560 says the
// hints block "does not change whether a manifest is valid", so a wrong
// size is a warning. The size of a directory is not defined and not
// compared. The other hints, format, content_type and validated have no
// rule that a file can contradict (finding F8).
func (f *fileChecker) checkSize(u *manifest.Unit, where loc, e *entry) {
	hints, ok := u.Hints.Get()
	if !ok || !e.info.Mode().IsRegular() {
		return
	}
	if declared, ok := hints.SizeBytes.Get(); ok && declared != e.size {
		f.c.warnf(diag.SizeBytesMismatch, at(hints.SizeBytes), where.field("hints.size_bytes"),
			"size_bytes is %d and the file has %d bytes", declared, e.size)
	}
}

// sameFile reports whether the entry is a file that an earlier unit names
// by another path: a hard link, or a symbolic link to it. The file is
// recognised by what os.SameFile compares, which every supported platform
// gives.
func (f *fileChecker) sameFile(e *entry, unit int, clean string) (identityMember, bool) {
	key := identityKey{e.info.Size(), e.info.ModTime().UnixNano(), e.info.Mode()}
	for _, member := range f.identity[key] {
		if f.comparisons >= maxIdentityComparisons {
			f.stop("the limit on file comparisons was reached")
			f.skippedIdentity++
			return identityMember{}, false
		}
		f.comparisons++
		if os.SameFile(member.info, e.info) {
			return member, true
		}
	}
	f.identity[key] = append(f.identity[key], identityMember{info: e.info, unit: unit, path: clean})
	return identityMember{}, false
}

// identityKey is what two paths to one file always share. It only narrows
// the candidates; os.SameFile decides.
type identityKey struct {
	size    int64
	modTime int64
	mode    fs.FileMode
}

type identityMember struct {
	info fs.FileInfo
	unit int
	path string
}

// done reports whether the context has ended, and records that as the
// reason the rest is not checked.
func (f *fileChecker) done() bool {
	err := f.ctx.Err()
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		f.stop("the deadline of the context passed")
	} else {
		f.stop("the context was cancelled")
	}
	return true
}

// stop records why something was not checked. Each reason is kept once, in
// the order met.
func (f *fileChecker) stop(reason string) {
	for _, known := range f.reasons {
		if known == reason {
			return
		}
	}
	f.reasons = append(f.reasons, reason)
}

// skipUnit counts a unit whose path was not examined.
func (f *fileChecker) skipUnit(u *manifest.Unit) {
	f.limited()
	f.skippedPaths++
	if _, ok := declaredHash(u); ok {
		f.skippedHashes++
	}
}

// reportSkipped says what the run did not check, so that a caller never
// reads a run that stopped early as a tree that agrees with the manifest.
func (f *fileChecker) reportSkipped() {
	var counts []string
	add := func(what string, n int) {
		if n > 0 {
			counts = append(counts, fmt.Sprintf("%s: %d", what, n))
		}
	}
	add("units whose path was not examined", f.skippedPaths)
	add("units whose path could not be compared with the names on disk and was not checked further", f.skippedNames)
	add("declared hashes not verified", f.skippedHashes)
	add("units whose content was not read", f.skippedContents)
	add("units not compared with the files of the other units", f.skippedIdentity)
	if len(counts) == 0 {
		return
	}
	f.c.notice(diag.SeverityInfo, diag.FileChecksSkipped, pos{}, field("units"), "%s; %s",
		ownText(strings.Join(f.reasons, ", ")), ownText(strings.Join(counts, ", ")))
}

// cause is the reason inside an error of the operating system, without the
// operation and the path, which the diagnostic already names.
func cause(err error) string {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err.Error()
	}
	return err.Error()
}
