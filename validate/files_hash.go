package validate

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
)

// hashRun is what package integrity found at a path.
type hashRun struct {
	// observed is the digest of the content; zero when the run failed.
	observed integrity.Digest
	// code and detail are integrity's, for a run that failed.
	code   string
	detail string
	// crlf is true when the content holds a text file with CRLF line
	// endings and does not have the digest it was compared with.
	crlf bool
	// size is the number of bytes hashed: the size of the file, or of all
	// the files the digest of a directory covers. It is set only when
	// observed is.
	size int64
}

// declaredDigest is a content_hash that the static rules accepted: both fields
// are written, the algorithm is one of the three and the value is
// hexadecimal. Anything less is already an error there.
type declaredDigest struct {
	hash             manifest.Hash
	algorithm, value string
}

func declaredHash(u *manifest.Unit) (declaredDigest, bool) {
	hash, ok := u.ContentHash.Get()
	if !ok {
		return declaredDigest{}, false
	}
	algorithm, hasAlgorithm := hash.Algorithm.Get()
	value, hasValue := hash.Value.Get()
	if !hasAlgorithm || !hasValue || !contains(hashAlgorithms, algorithm) || !isHex(value) {
		return declaredDigest{}, false
	}
	return declaredDigest{hash: hash, algorithm: algorithm, value: value}, true
}

// notVerified reports a declared hash that was not compared with content,
// because of something about this unit. A declared hash is verified,
// reported as a mismatch, or reported as not verified; it is never passed
// over in silence. The one exception is a run that a limit or the context
// ended, which the notice file_checks_skipped counts.
func (f *fileChecker) notVerified(u *manifest.Unit, where loc, reason ownText) {
	f.withhold(reason)
	if d, ok := declaredHash(u); ok {
		f.c.errorf(diag.ContentHashNotVerified, atBlock(d.hash.Block), where.field("content_hash"),
			"the declared hash was not verified: %s", reason)
	}
}

// checkHash compares the declared hash of a unit with the content at its
// path, which exists and can be read. SPEC.md:3508: "kcp validate
// recomputes and compares." A mismatch is an error: SPEC.md:3498 fails the
// unit at render time, and a validator that passed it would pass a manifest
// no renderer accepts in full.
func (f *fileChecker) checkHash(u *manifest.Unit, where loc, e *entry, clean string) {
	c := f.c
	d, ok := declaredHash(u)
	if !ok {
		return
	}
	hashLoc := where.field("content_hash")
	// A value of the wrong length is a warning for the static rules,
	// because an upstream fixture requires it (finding V5). It cannot be
	// the digest of any content, so with content to compare it is an error.
	want, err := integrity.Parse(d.algorithm, d.value)
	if err != nil {
		c.errorf(diag.ContentHashNotVerified, at(d.hash.Value), hashLoc.field("value"),
			"the declared hash was not verified: %s", ownText(detail(err)))
		return
	}
	if e.info.IsDir() {
		if name := f.vcsMetadata(e, clean); name != "" {
			// SPEC.md:3490: "no exclusions". The digest then covers the
			// repository's own records, which change with every commit
			// (finding T4).
			c.warnf(diag.HashCoversVCSMetadata, atBlock(d.hash.Block), hashLoc,
				"the directory holds %q, and a directory digest has no exclusions: the hash changes with every commit", name)
		}
	}
	run := f.hash(e, clean, want)
	switch {
	case run == nil:
		f.skippedHashes++
	case run.code == integrity.CodeCoversManifest:
		c.errorf(diag.HashCoversManifest, atBlock(d.hash.Block), hashLoc,
			"the content at %q includes the manifest or its signature file, so the hash would have to cover itself", clean)
	case run.code != "":
		c.errorf(diag.ContentHashNotVerified, atBlock(d.hash.Block), hashLoc,
			"the declared hash was not verified: %s", ownText(run.detail))
	case run.observed != want:
		hint := ""
		if run.crlf {
			hint = "; the content has CRLF line endings, which version control may have written (" + integrity.HintCRLFSuspected + ")"
		}
		c.errorf(diag.ContentHashMismatch, at(d.hash.Value), hashLoc.field("value"),
			"the content has the %s digest %s, and the manifest declares %s%s",
			d.algorithm, ownText(run.observed.Value), ownText(want.Value), ownText(hint))
	}
}

// codeChanged is the code of a hash run that read another file than the
// lookup examined. It is not a code of package integrity and never leaves
// this package: the diagnostic is content_hash_not_verified.
const codeChanged = "changed"

// hash returns the outcome of hashing the content at a path. It returns nil
// when the content was not hashed because the budget of the run is spent or
// the context ended.
//
// The budget and the results of the run are in integrity.Budget. It keeps
// two limits apart. The limit for one unit (FileLimits.Hasher) is a fact
// about the unit: content over it is an error, in every order of the units.
// The budget (FileLimits.MaxHashBytes and MaxHashEntries) is a fact about
// the run: content that does not fit in what is left is skipped and counted.
// A unit is therefore either decided, and then as it would be with no budget
// at all, or skipped; the budget never turns one outcome into another.
//
// The lookup and the hash are two reads of the path, and the tree can
// change between them: a directory can be replaced by a symbolic link to
// another one. The lookup decides what the diagnostics say about the path
// (a link, a directory, its name). Package integrity decides which bytes
// are hashed: it resolves the path once and reads everything through the
// handle it opened. The digest counts only when that handle is the file or
// the directory the lookup examined. When it is another one, the hash is
// not verified, whatever its value: a digest that matches would otherwise
// vouch for a file the other rules never saw.
func (f *fileChecker) hash(e *entry, clean string, want integrity.Digest) *hashRun {
	r := f.lim.Hasher.Verify(f.ctx, f.root, clean, want)
	switch r.Code {
	case integrity.CodeCancelled:
		f.done()
		return nil
	case integrity.CodeBudgetExceeded:
		limit, most := f.lim.Hasher.Budget.Exceeded()
		f.stop(fmt.Sprintf("the limit on %s hashed (%d) was reached", limit, most))
		return nil
	}
	switch {
	case r.Opened != nil && !os.SameFile(r.Opened, e.info), r.Opened == nil && r.Status != integrity.StatusError:
		return &hashRun{code: codeChanged, detail: "the path changed while it was examined: what was hashed is not the file or the directory the other rules looked at"}
	case r.Status == integrity.StatusError:
		return &hashRun{code: r.Code, detail: detail(r.Err)}
	}
	return &hashRun{observed: r.Observed, size: r.Size, crlf: slices.Contains(r.Hints, integrity.HintCRLFSuspected)}
}

// vcsMetadata returns the name of the version control directory at the top
// level of a directory unit, or "". Only the top level is looked at: a
// repository's own metadata is at its root, and looking deeper would mean a
// walk of the tree for every hashed unit.
func (f *fileChecker) vcsMetadata(e *entry, clean string) string {
	if e.vcsChecked {
		return e.vcs
	}
	e.vcsChecked = true
	for _, name := range []string{".git", ".hg", ".svn"} {
		if _, err := f.root.Lstat(filepath.FromSlash(path.Join(clean, name))); err == nil {
			e.vcs = name
			break
		}
	}
	return e.vcs
}

// detail is the text of an integrity error: its code, the path below the
// unit that failed and the reason.
func detail(err error) string {
	var e *integrity.Error
	if !errors.As(err, &e) {
		return err.Error()
	}
	text := e.Code
	if e.Path != "" {
		text += fmt.Sprintf(" at %q", diag.Clip(e.Path, diag.MaxValueLength))
	}
	switch {
	case e.Detail != "":
		text += ": " + e.Detail
	case e.Err != nil:
		text += ": " + cause(e.Err)
	}
	return text
}
