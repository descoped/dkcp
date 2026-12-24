package integrity

import (
	"context"
	"errors"
	"io/fs"
	"os"
)

// Status is the outcome of Verify.
type Status string

const (
	// StatusVerified: the content has the declared digest.
	StatusVerified Status = "verified"
	// StatusMismatch: the content has another digest, in Result.Observed.
	StatusMismatch Status = "mismatch"
	// StatusError: the content could not be verified. Result.Code says why.
	// A caller treats it as it treats a mismatch: the unit is not verified.
	StatusError Status = "error"
)

// Result is what Verify found.
type Result struct {
	// Status is the outcome.
	Status Status
	// Code is "" when verified, CodeMismatch for a mismatch, and the code
	// of the error otherwise.
	Code string
	// Declared is the declared digest, with its value in lower case. It is
	// the zero Digest when the declaration itself was refused.
	Declared Digest
	// Observed is the digest of the content: equal to Declared when
	// verified, the other digest for a mismatch, and for
	// CodeCoversManifest the digest with no exclusion. It is the zero
	// Digest for every other error.
	Observed Digest
	// Hints are codes that name a likely cause of a mismatch, such as
	// HintCRLFSuspected.
	Hints []string
	// Err is the *Error when Status is StatusError, and nil otherwise.
	Err error
	// Bytes is the number of bytes read from files during the run, and
	// Entries the number of directory entries it listed, whether it ended
	// in a digest or in an error. Both are 0 when Hasher.Budget had the
	// result of an earlier run.
	Bytes   int64
	Entries int
	// Size is the number of bytes the digest covers: the size of the file,
	// or the sum for a directory. It is set for StatusVerified and
	// StatusMismatch.
	Size int64
	// Opened describes the file or the directory the run hashed, taken from
	// the handle it was read through. It is nil when the run ended before
	// the unit was opened. For a result that Hasher.Budget had kept it is
	// what the earlier run opened, the same file or directory.
	//
	// The run resolves the unit path once, when it opens it. A caller that
	// has looked at the path itself made another read of the file system,
	// and compares what it saw with Opened, with os.SameFile, to learn
	// whether both are the same file.
	Opened fs.FileInfo
}

// Verified reports whether the content has the declared digest.
func (r Result) Verified() bool { return r.Status == StatusVerified }

// Verify computes the digest of the unit content at unitPath, a regular file
// or a directory, and compares it with the declared digest. unitPath is
// relative to root, with forward slashes.
//
// It returns StatusError, never a wrong StatusVerified, when the declared
// digest is not well formed, when the content is missing, leaves the root or
// exceeds a limit, when the content includes the manifest or its signature
// file (CodeCoversManifest), when ctx is cancelled before the digest is
// complete (CodeCancelled), and when Hasher.Budget is spent
// (CodeBudgetExceeded). It does not panic on any input.
//
// A mismatch carries HintCRLFSuspected when the content holds a text file
// with CRLF line endings. For a directory the hint means some file under it
// does; the digest cannot tell which file changed.
func (h Hasher) Verify(ctx context.Context, root *os.Root, unitPath string, declared Digest) Result {
	// A Digest may have been built by hand; read it again as a declaration.
	declared, err := Parse(string(declared.Algorithm), declared.Value)
	if err != nil {
		return failed(Digest{}, err)
	}
	out := h.hash(ctx, root, unitPath, declared.Algorithm, wantEither)
	r := Result{Status: StatusVerified, Declared: declared, Observed: out.digest}
	switch {
	case out.err != nil:
		r = failed(declared, out.err)
	case out.digest != declared:
		r.Status, r.Code = StatusMismatch, CodeMismatch
		if out.crlf {
			r.Hints = append(r.Hints, HintCRLFSuspected)
		}
	}
	r.Bytes, r.Entries, r.Size, r.Opened = out.bytes, out.entries, out.size, out.opened
	return r
}

// Verify is Hasher.Verify with the default limits.
func Verify(ctx context.Context, root *os.Root, unitPath string, declared Digest) Result {
	return Hasher{}.Verify(ctx, root, unitPath, declared)
}

func failed(declared Digest, err error) Result {
	r := Result{Status: StatusError, Code: CodeUnreadable, Declared: declared, Err: err}
	var e *Error
	if errors.As(err, &e) && e != nil {
		r.Code = e.Code
		r.Observed = e.Observed
	}
	return r
}
