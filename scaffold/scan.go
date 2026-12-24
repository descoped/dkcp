package scaffold

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/internal/rootfs"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/signature"
	"github.com/descoped/dkcp/validate"
)

// DefaultIncludes returns the include patterns that apply when none are
// given: the documents at the top of a project, everything in docs, and
// OpenAPI descriptions anywhere.
func DefaultIncludes() []string {
	return []string{
		"README*", "*.md", "AGENTS.md", "CLAUDE.md", "llms.txt", "docs/**",
		"**/openapi.yaml", "**/openapi.yml", "**/openapi.json", "**/*.openapi.yaml", "**/*.openapi.yml", "**/*.openapi.json",
		"**/swagger.yaml", "**/swagger.yml", "**/swagger.json",
	}
}

// ExcludedDirectories returns the names of the directories that are not
// scanned, at any depth, besides those that start with a dot: dependencies
// and build output.
func ExcludedDirectories() []string {
	return slices.Clone(excludedDirectories)
}

var excludedDirectories = []string{
	"__pycache__", "_build", "bin", "bower_components", "build", "coverage", "dist", "node_modules", "obj", "out",
	"target", "vendor", "venv",
}

// The limits a zero ScanOptions applies.
const (
	// DefaultMaxEntries is the most directory entries listed.
	DefaultMaxEntries = 100_000
	// DefaultMaxFiles is the most files found. A manifest has a size limit
	// of 1 MiB, which about 2,000 scaffolded units fill.
	DefaultMaxFiles = 10_000
	// DefaultMaxDepth is the most directories on the way to a file.
	DefaultMaxDepth = 64
)

// ScanOptions say which files a scan is for.
type ScanOptions struct {
	// Manifest is the file name of the manifest in the root; empty means
	// "knowledge.yaml". It and its signature file are never found.
	Manifest string
	// Include and Exclude are patterns, see the package documentation. No
	// Include means DefaultIncludes. An exclude pattern that matches a
	// directory leaves out everything in it.
	Include, Exclude []string
	// MaxEntries, MaxFiles and MaxDepth bound the scan; zero or less means
	// the default. A scan that reaches one has no result.
	MaxEntries, MaxFiles, MaxDepth int
}

// Reason says why something the patterns could have found was left out.
type Reason string

const (
	// ReasonDirectoryExcluded: the directory has the name of dependencies or
	// build output.
	ReasonDirectoryExcluded Reason = "directory_excluded"
	// ReasonNestedManifest: the directory has a manifest of its own, called
	// knowledge.yaml or by the name of the manifest in the root.
	ReasonNestedManifest Reason = "nested_manifest"
	// ReasonNotRegularFile: a symbolic link, or something else that is not a
	// regular file. Links are not followed.
	ReasonNotRegularFile Reason = "not_a_regular_file"
	// ReasonNameUnusable: the name cannot be written as a unit path, is not
	// a file name on every platform, or holds a character that is not shown.
	ReasonNameUnusable Reason = "name_not_usable"
	// ReasonTypeUnknown: the extension is not that of a document, and no
	// pattern asks for it by its ending.
	ReasonTypeUnknown Reason = "file_type_unknown"
)

// Skipped is a file or a directory that was left out.
type Skipped struct {
	// Path is relative to the root, with forward slashes.
	Path string `json:"path"`
	// Reason says why.
	Reason Reason `json:"reason"`
}

// Found is the result of a scan.
type Found struct {
	// Files are the paths of the files, relative to the root, with forward
	// slashes, in byte order.
	Files []string
	// Skipped lists what a pattern could have found and what was left out
	// all the same, in the order of the paths. Files that an exclude pattern
	// leaves out, and directories that start with a dot, are not in it.
	Skipped []Skipped
}

type scanner struct {
	ctx              context.Context
	root             *os.Root
	include, exclude []pattern
	manifest         string
	entries          int
	opts             ScanOptions
	found            Found
}

// Scan finds the files the options ask for under root, which is the
// directory of the manifest. Every read goes through root, and no symbolic
// link is followed. The result depends on nothing but the tree and the
// options. ctx may be nil, which is context.Background(). Every error is an
// *Error.
func Scan(ctx context.Context, root *os.Root, opts ScanOptions) (*Found, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	orDefault := func(n *int, def int) {
		if *n <= 0 {
			*n = def
		}
	}
	orDefault(&opts.MaxEntries, DefaultMaxEntries)
	orDefault(&opts.MaxFiles, DefaultMaxFiles)
	orDefault(&opts.MaxDepth, DefaultMaxDepth)
	if opts.Manifest == "" {
		opts.Manifest = integrity.DefaultManifest
	}
	if len(opts.Include) == 0 {
		opts.Include = DefaultIncludes()
	}
	include, err := compile(opts.Include)
	if err != nil {
		return nil, err
	}
	exclude, err := compile(opts.Exclude)
	if err != nil {
		return nil, err
	}
	if root == nil {
		return nil, &Error{Code: CodeScanUnreadable, Detail: "no root directory was given"}
	}
	s := &scanner{ctx: ctx, root: root, include: include, exclude: exclude, manifest: opts.Manifest, opts: opts}
	if err := s.directory(nil); err != nil {
		return nil, err
	}
	slices.Sort(s.found.Files)
	slices.SortFunc(s.found.Skipped, func(a, b Skipped) int { return strings.Compare(a.Path, b.Path) })
	return &s.found, nil
}

func limitReached(format string, args ...any) *Error {
	return &Error{Code: CodeScanLimit, Detail: fmt.Sprintf(format, args...)}
}

// directory scans the directory with the given path segments.
func (s *scanner) directory(dir []string) *Error {
	if len(dir) > s.opts.MaxDepth {
		return limitReached("a directory lies more than %d directories deep", s.opts.MaxDepth)
	}
	entries, err := s.list(dir)
	if err != nil {
		return err
	}
	if len(dir) > 0 {
		for _, e := range entries {
			if !e.IsDir() && (e.Name() == integrity.DefaultManifest || e.Name() == s.opts.Manifest) {
				s.skip(dir, ReasonNestedManifest)
				return nil
			}
		}
	}
	for _, e := range entries {
		at := append(dir[:len(dir):len(dir)], e.Name())
		if anyMatch(s.exclude, at) {
			continue
		}
		if e.IsDir() {
			if !s.enter(at) {
				continue
			}
			if err := s.directory(at); err != nil {
				return err
			}
			continue
		}
		if err := s.file(at, e.Type()); err != nil {
			return err
		}
	}
	return nil
}

// enter reports whether a directory is scanned.
func (s *scanner) enter(dir []string) bool {
	wanted, named := false, false
	for _, p := range s.include {
		wanted = wanted || p.below(dir)
		named = named || p.names(dir)
	}
	name := dir[len(dir)-1]
	switch {
	case !wanted:
		return false
	case !usable(strings.Join(dir, "/")):
		// No file below it can be a unit path either, and Windows refuses to
		// open a directory with the name of a device.
		s.skip(dir, ReasonNameUnusable)
		return false
	case named:
		return true
	case strings.HasPrefix(name, "."):
		return false
	case slices.Contains(excludedDirectories, name):
		s.skip(dir, ReasonDirectoryExcluded)
		return false
	}
	return true
}

// file decides about one entry that is not a directory.
func (s *scanner) file(at []string, mode fs.FileMode) *Error {
	name := strings.Join(at, "/")
	if name == s.manifest || name == s.manifest+signature.EnvelopeSuffix {
		return nil
	}
	matched, byEnding := false, false
	for _, p := range s.include {
		if p.match(at) {
			matched = true
			byEnding = byEnding || p.literalEnd()
		}
	}
	switch {
	case !matched:
	case mode&fs.ModeType != 0:
		s.skip(at, ReasonNotRegularFile)
	case !usable(name):
		s.skip(at, ReasonNameUnusable)
	case !byEnding && !knownType(name):
		s.skip(at, ReasonTypeUnknown)
	case len(s.found.Files) >= s.opts.MaxFiles:
		return limitReached("there are more than %d files", s.opts.MaxFiles)
	default:
		s.found.Files = append(s.found.Files, name)
	}
	return nil
}

func (s *scanner) skip(at []string, reason Reason) {
	s.found.Skipped = append(s.found.Skipped, Skipped{Path: strings.Join(at, "/"), Reason: reason})
}

// usable reports whether a name can be a unit path, and can be printed as it
// is: a path with a character that is not shown cannot be reviewed.
func usable(name string) bool {
	if _, problem := manifest.CheckPath(name); problem != "" || !utf8.ValidString(name) || !validate.PortablePath(name) {
		return false
	}
	return !strings.ContainsFunc(name, hidden)
}

// hidden reports whether r is a control character, a format character (the
// bidirectional controls are among them), or the line or paragraph
// separator.
func hidden(r rune) bool { return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) }

// list returns the entries of a directory in byte order.
func (s *scanner) list(dir []string) ([]fs.DirEntry, *Error) {
	name := "."
	if len(dir) > 0 {
		name = path.Join(dir...)
	}
	unreadable := func(err error) *Error {
		var pathErr *fs.PathError
		if errors.As(err, &pathErr) {
			err = pathErr.Err
		}
		return &Error{Code: CodeScanUnreadable, Detail: fmt.Sprintf("%q", name), Err: err}
	}
	d, err := rootfs.OpenRead(s.root, filepath.FromSlash(name))
	if err != nil {
		return nil, unreadable(err)
	}
	defer d.Close()
	var entries []fs.DirEntry
	for {
		if err := s.ctx.Err(); err != nil {
			return nil, &Error{Code: CodeScanLimit, Detail: "the scan was ended", Err: err}
		}
		batch, err := d.ReadDir(1024)
		if len(batch) > s.opts.MaxEntries-s.entries {
			return nil, limitReached("the directories hold more than %d entries", s.opts.MaxEntries)
		}
		s.entries += len(batch)
		entries = append(entries, batch...)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, unreadable(err)
		}
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return entries, nil
}

// readUpTo reads at most limit bytes of a regular file.
func readUpTo(root *os.Root, name string, limit int64) ([]byte, error) {
	f, err := rootfs.OpenRead(root, filepath.FromSlash(name))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%q is not a regular file any more", name)
	}
	return io.ReadAll(io.LimitReader(f, limit))
}
