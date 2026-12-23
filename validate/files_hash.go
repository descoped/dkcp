package validate

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
)

// hashKey names one hash run: the content at a path under one algorithm.
type hashKey struct {
	path      string
	algorithm integrity.Algorithm
}

// hashRun is the outcome of one run, kept so that every unit that declares
// a hash for the same content is judged without reading it again.
type hashRun struct {
	// observed is the digest of the content; zero when the run failed.
	observed integrity.Digest
	// code and detail are integrity's, for a run that failed.
	code   string
	detail string
	// crlf is true when the content holds a text file with CRLF line
	// endings and did not have the digest the run was started with.
	crlf bool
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
	run := f.hash(clean, want)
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

// hash returns the outcome of hashing the content at a path, from an
// earlier run or a new one. It returns nil when the content was not hashed
// because the limit on bytes was reached or the context ended.
func (f *fileChecker) hash(clean string, want integrity.Digest) *hashRun {
	key := hashKey{clean, want.Algorithm}
	if run, ok := f.hashes[key]; ok {
		return run
	}
	if f.hashStopped || f.done() {
		return nil
	}
	limit := fmt.Sprintf("the limit on bytes hashed (%d) was reached", f.lim.MaxHashBytes)
	remaining := f.lim.MaxHashBytes - f.hashed
	if remaining <= 0 {
		f.hashStopped = true
		f.stop(limit)
		return nil
	}
	// The run may read what is left of the limit and no more.
	h, bounded := f.lim.Hasher, false
	if remaining < h.MaxFileSize {
		h.MaxFileSize, bounded = remaining, true
	}
	if remaining < h.MaxTotalSize {
		h.MaxTotalSize, bounded = remaining, true
	}
	r := h.Verify(f.ctx, f.root, clean, want)
	f.hashed += r.Bytes
	switch {
	case r.Code == integrity.CodeCancelled:
		f.done()
		return nil
	case r.Code == integrity.CodeTooLarge && bounded:
		// Too large for what was left, not for a unit. No later content is
		// hashed, so that what is verified does not depend on its size.
		f.hashStopped = true
		f.stop(limit)
		return nil
	}
	run := &hashRun{observed: r.Observed}
	if r.Status == integrity.StatusError {
		run.observed, run.code, run.detail = integrity.Digest{}, r.Code, detail(r.Err)
	}
	for _, hint := range r.Hints {
		run.crlf = run.crlf || hint == integrity.HintCRLFSuspected
	}
	f.hashes[key] = run
	return run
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
