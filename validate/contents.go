package validate

import (
	"strings"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
)

// UnitContent is what Contents read at the path of one unit: the digest and
// the size of the content, or the reason there is neither.
type UnitContent struct {
	// Digest is the digest of the file or directory, with the algorithm of
	// the unit's content_hash and with SHA-256 for a unit that declares
	// none. It is the zero Digest when the content was not read in full;
	// Reason then says why, and the other fields are not set.
	Digest integrity.Digest
	// Size is the number of bytes the digest was computed over: the size
	// of the file, or the sum of the sizes of the files that the digest of
	// a directory covers. Digest and Size come from one read.
	Size int64
	// Directory is true when the path names a directory.
	Directory bool
	// CRLF is true when the content holds a text file with CRLF line
	// endings, which version control may have written (finding T2).
	CRLF bool

	// Reason says in words why the content was not read.
	Reason string
	// Exists is true when the path names a file or a directory that could be
	// opened, also when Reason says why it has no digest: a directory that
	// holds the manifest is there, and no hash of it could be right.
	Exists bool
	// Unread is true when there is content to read, as far as the run could
	// tell, and it was not read in full: a limit of the run or of one unit,
	// the end of the context, or an error of the file system. Nothing is
	// then known about the content, so a caller must not take the unit as
	// compared. The notice file_checks_skipped counts these units.
	Unread bool
	// Limited is true when the reason is a limit of the whole run or its
	// context, and not the unit: the units after it may not have been read
	// either. Such a unit is Unread too.
	Limited bool
}

// Contents reads the content of every unit under the file system rules and
// returns one UnitContent for each unit of m.Units, in that order. It is
// for a tool that writes the computed fields of a manifest: the tool and
// the validator then agree on which file a path names, on what is refused
// and on the limits, because one walk decides both.
//
// Options.Root must be set. Options.Files bounds the run as it bounds
// Validate, with the content of every unit counted against MaxHashBytes and
// not only that of the units that declare a hash. A unit whose content is
// there and was not read has Unread set.
//
// The diagnostics are those of Validate about the paths of the units. The
// declared hashes and sizes are not compared with the content: that is the
// caller's work, and content_hash_mismatch and size_bytes_mismatch are never
// among them. When the root cannot be used at all, the contents are nil and
// the diagnostics hold the error root_unusable.
//
// A unit has no content also when a digest of it could not be stable: its
// content includes the manifest or the signature file, or it is a directory
// with version control metadata at its top level and declares no hash. A
// directory the unit does not declare as one (path_is_directory) has none
// either: a hash written for it would silence that warning.
func Contents(m *manifest.Manifest, opts Options) ([]UnitContent, []diag.Diagnostic) {
	if m == nil {
		return nil, nil
	}
	c := newChecker(m, opts)
	var f *fileChecker
	problem := ownText("no root directory was given")
	if opts.Root != nil {
		f, problem = newFileChecker(c)
	}
	if problem != "" {
		c.errorf(diag.RootUnusable, pos{}, loc{}, "the content of the units was not read: %s", problem)
		return nil, c.diags.Diagnostics()
	}
	if f.root != opts.Root {
		defer f.root.Close()
	}
	f.contents = make([]UnitContent, len(c.units))
	c.eachUnit(func(i int, u *manifest.Unit, where loc) {
		f.current = i
		f.checkUnit(i, u, where)
		if got := &f.contents[i]; got.Digest.IsZero() && got.Reason == "" {
			got.Reason = "the unit has no path"
		}
	})
	f.reportSkipped()
	c.diags.Sort()
	return f.contents, c.diags.Diagnostics()
}

// withhold records why the unit being read has no content. It does nothing
// in a run of Validate.
func (f *fileChecker) withhold(reason ownText) {
	if f.contents != nil {
		f.contents[f.current] = UnitContent{Reason: string(reason)}
	}
}

// withholdExisting is withhold for content that is there and could be read,
// and of which no digest would be stable.
func (f *fileChecker) withholdExisting(reason ownText) {
	if f.contents != nil {
		f.contents[f.current] = UnitContent{Reason: string(reason), Exists: true}
	}
}

// limited records that a limit or the context kept the unit from being read.
func (f *fileChecker) limited() {
	if f.contents != nil {
		f.contents[f.current] = UnitContent{Reason: strings.Join(f.reasons, ", "), Unread: true, Limited: true}
	}
}

// unread is notVerified for content that is there and was not read, because
// of a limit for one unit or an error of the file system. A run of Contents
// counts the unit in its notice. A run of Validate reports the declared hash
// as not verified, which is an error there, and nothing else.
func (f *fileChecker) unread(u *manifest.Unit, where loc, reason ownText, notice string) {
	f.notVerified(u, where, reason)
	if f.contents != nil {
		f.contents[f.current].Unread = true
		f.stop(notice)
		f.skippedContents++
	}
}

// Why the content of one unit was not read, for the notice.
const (
	unreadError = "the content of a unit could not be read"
	unreadLimit = "a limit for one unit was reached"
)

// readContent reads the content of a unit whose path passed every check.
func (f *fileChecker) readContent(u *manifest.Unit, where loc, e *entry, clean string) {
	algorithm := integrity.SHA256
	declared, hasHash := declaredHash(u)
	if hasHash {
		algorithm = integrity.Algorithm(declared.algorithm)
	}
	if e.info.IsDir() {
		if name := f.vcsMetadata(e, clean); name != "" {
			// The declared hash is the author's decision and is kept true.
			// None is added: RFC-0019 §3.2 calls such a directory "not a
			// suitable hash target", and its size is as volatile.
			if !hasHash {
				f.withholdExisting(ownText("the directory holds " + name + ", so its hash and its size change with every commit"))
				return
			}
			f.c.warnf(diag.HashCoversVCSMetadata, atBlock(declared.hash.Block), where.field("content_hash"),
				"the directory holds %q, and a directory digest has no exclusions: the hash changes with every commit", name)
		}
	}
	// Package integrity compares, and here there is nothing to compare
	// with yet. No content has the digest of zeros, so every run ends in a
	// mismatch, and that is the outcome that says whether the content has
	// CRLF line endings.
	run := f.hash(e, clean, unknownDigest(algorithm))
	switch {
	case run == nil:
		f.skippedContents++
		f.limited()
	case run.code == integrity.CodeCoversManifest:
		if hasHash {
			f.c.errorf(diag.HashCoversManifest, atBlock(declared.hash.Block), where.field("content_hash"),
				"the content at %q includes the manifest or its signature file, so the hash would have to cover itself", clean)
		}
		f.withholdExisting("the content includes the manifest or its signature file, so a hash or a size would have to cover itself")
	case run.code != "":
		notice := unreadError
		switch run.code {
		case integrity.CodeTooLarge, integrity.CodeTooManyFiles, integrity.CodeTreeTooDeep:
			notice = unreadLimit
		}
		f.unread(u, where, ownText(run.detail), notice)
	default:
		f.contents[f.current] = UnitContent{Digest: run.observed, Size: run.size, Directory: e.info.IsDir(), CRLF: run.crlf, Exists: true}
	}
}

// unknownDigest is a well-formed digest that no content is known to have.
func unknownDigest(a integrity.Algorithm) integrity.Digest {
	empty, err := integrity.Sum(a, nil)
	if err != nil {
		return integrity.Digest{Algorithm: a}
	}
	return integrity.Digest{Algorithm: a, Value: strings.Repeat("0", len(empty.Value))}
}

// SignatureFile applies the rules about the signature file beside the
// manifest, those of Validate with a root, and returns the content of the
// file when it is a well-formed envelope and nil otherwise. It is for a tool
// that goes on to compare the envelope with the bytes of the manifest: the
// tool and the validator then agree on which file that is and on its limits.
//
// Options.Root must be set. When it cannot be used, the diagnostics hold the
// error root_unusable.
func SignatureFile(m *manifest.Manifest, opts Options) (envelope []byte, ds []diag.Diagnostic) {
	if m == nil {
		return nil, nil
	}
	c := newChecker(m, opts)
	var f *fileChecker
	problem := ownText("no root directory was given")
	if opts.Root != nil {
		f, problem = newFileChecker(c)
	}
	if problem != "" {
		c.errorf(diag.RootUnusable, pos{}, loc{}, "the signature file was not looked for: %s", problem)
		return nil, c.diags.Diagnostics()
	}
	if f.root != opts.Root {
		defer f.root.Close()
	}
	envelope = f.checkSignatureFile()
	return envelope, c.diags.Diagnostics()
}

// PortablePath reports whether every segment of a path is a file name on
// every platform. The rules about files do not look up a path that is not,
// so a tool that writes unit paths leaves such a file out.
func PortablePath(p string) bool {
	_, problem := notPortable(p)
	return problem == ""
}
