// Package integrity computes and verifies the content hash of a unit
// (SPEC §4.21, RFC-0019 §3).
//
// The digest of a file is the hash of its raw bytes. The digest of a
// directory is the hash of one line per regular file under it, sorted. Both
// are computed exactly as SPEC §4.21.1 defines them, with no exclusions and
// no conversion of the bytes, so the digests equal those of any other
// conforming implementation.
//
// Every file is read through an os.Root opened at the manifest's directory.
// A path or a symbolic link that leaves that directory is refused by the
// operating system, not by a check on the path string. Every read is
// bounded by the limits of a Hasher.
package integrity

import (
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"hash"
	"strings"
)

// Codes of this package. They are stable; tests and other programs may match
// them. Messages may change.
const (
	// CodeAlgorithmUnsupported: content_hash.algorithm is not sha256, sha384
	// or sha512.
	CodeAlgorithmUnsupported = "content_hash_algorithm_unsupported"
	// CodeValueMalformed: content_hash.value is not the hex digest of the
	// declared algorithm.
	CodeValueMalformed = "content_hash_value_malformed"
	// CodeMismatch: the digest of the content differs from the declared
	// content_hash. The specification defines the code (SPEC §4.21.2).
	CodeMismatch = "content_hash_mismatch"
	// CodeCoversManifest: the content of the unit includes the manifest or its
	// signature file, so the hash would cover itself.
	CodeCoversManifest = "hash_covers_manifest"
	// CodeNotFound: no file or directory exists at the path.
	CodeNotFound = "content_not_found"
	// CodeEscapesRoot: the path, or a symbolic link on it, leaves the manifest
	// directory.
	CodeEscapesRoot = "content_escapes_root"
	// CodeTooLarge: a file exceeds MaxFileSize (default 64 MiB), or the files of
	// a directory together exceed MaxTotalSize (default 1 GiB).
	CodeTooLarge = "content_too_large"
	// CodeTooManyFiles: a directory has more than MaxEntries entries (default
	// 10,000).
	CodeTooManyFiles = "content_too_many_files"
	// CodeTreeTooDeep: the nesting depth of a directory exceeds MaxDepth
	// (default 64).
	CodeTreeTooDeep = "content_tree_too_deep"
	// CodeNotRegular: the path is neither a regular file nor a directory, or
	// HashFile was given a directory.
	CodeNotRegular = "content_not_regular"
	// CodeNotDirectory: the path given to HashDir is not a directory.
	CodeNotDirectory = "content_not_directory"
	// CodeNameNotUTF8: a file or directory name under a directory unit is not
	// valid UTF-8, so the directory digest is undefined.
	CodeNameNotUTF8 = "content_name_not_utf8"
	// CodeCancelled: the context of the run was cancelled or its deadline
	// passed before the digest was complete. The error wraps ctx.Err().
	CodeCancelled = "content_hash_cancelled"
	// CodeBudgetExceeded: the content was not hashed, because the units of the
	// run together exceed Hasher.Budget. The code gives no result for the
	// content.
	CodeBudgetExceeded = "content_hash_budget_exceeded"
	// CodeUnreadable: the content cannot be read, and no other code covers the
	// cause.
	CodeUnreadable = "content_unreadable"
)

// HintCRLFSuspected: the digest does not match, and the content includes a text
// file with CRLF line endings. The likely cause is end-of-line conversion by
// version control (finding T2 in docs/spec-findings.md).
const HintCRLFSuspected = "crlf_suspected"

// Algorithm is a hash algorithm name as written in content_hash.algorithm.
type Algorithm string

// The algorithms SPEC §4.21 allows.
const (
	SHA256 Algorithm = "sha256"
	SHA384 Algorithm = "sha384"
	SHA512 Algorithm = "sha512"
)

// Supported reports whether a is one of the three algorithms of the spec.
// The name is matched exactly: "SHA256" is not supported.
func (a Algorithm) Supported() bool {
	return a == SHA256 || a == SHA384 || a == SHA512
}

// newHash returns a new hash, or nil for an unsupported algorithm.
func (a Algorithm) newHash() hash.Hash {
	switch a {
	case SHA256:
		return sha256.New()
	case SHA384:
		return sha512.New384()
	case SHA512:
		return sha512.New()
	default:
		return nil
	}
}

// hexLen is the number of hex digits of a digest.
func (a Algorithm) hexLen() int {
	switch a {
	case SHA256:
		return 2 * sha256.Size
	case SHA384:
		return 2 * sha512.Size384
	case SHA512:
		return 2 * sha512.Size
	default:
		return 0
	}
}

// Digest is a content hash: the two fields of a content_hash block. A Digest
// from Parse or from a hash function of this package has a supported
// algorithm and a lower-case value of the right length, so two of them are
// equal exactly when == says so.
//
// As JSON a Digest has the two members of a content_hash block. Reading
// one from JSON checks nothing: pass what was read through Parse.
type Digest struct {
	// Algorithm is content_hash.algorithm.
	Algorithm Algorithm `json:"algorithm"`
	// Value is content_hash.value: the digest in lower-case hex.
	Value string `json:"value"`
}

// Parse reads a declared content_hash. The algorithm must be sha256, sha384
// or sha512, written exactly so. The value must be the hex digest of that
// algorithm: hex digits only, of the algorithm's length. Upper-case hex is
// accepted and returned in lower case, because a digest has one value
// however it is written.
//
// The error is an *Error with CodeAlgorithmUnsupported or CodeValueMalformed.
func Parse(algorithm, value string) (Digest, error) {
	a := Algorithm(algorithm)
	if !a.Supported() {
		return Digest{}, &Error{Code: CodeAlgorithmUnsupported, Detail: fmt.Sprintf("unsupported algorithm %q; must be sha256, sha384 or sha512", algorithm)}
	}
	if len(value) != a.hexLen() {
		return Digest{}, &Error{Code: CodeValueMalformed, Detail: fmt.Sprintf("a %s digest has %d hex digits, but the value has %d characters", a, a.hexLen(), len(value))}
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return Digest{}, &Error{Code: CodeValueMalformed, Detail: "the value is not hex"}
		}
	}
	return Digest{Algorithm: a, Value: strings.ToLower(value)}, nil
}

// Sum returns the digest of data. A runtime uses it to verify the exact
// bytes it is about to hand over (SPEC §4.21.2, at load time). The error is
// an *Error with CodeAlgorithmUnsupported.
func Sum(algorithm Algorithm, data []byte) (Digest, error) {
	h := algorithm.newHash()
	if h == nil {
		return Digest{}, unsupported(algorithm)
	}
	h.Write(data)
	return Digest{Algorithm: algorithm, Value: hex.EncodeToString(h.Sum(nil))}, nil
}

// IsZero reports whether d is the zero Digest: no digest.
func (d Digest) IsZero() bool { return d == Digest{} }

// String returns "algorithm:value", for messages. The manifest keeps the two
// as separate fields.
func (d Digest) String() string {
	if d.IsZero() {
		return ""
	}
	return string(d.Algorithm) + ":" + d.Value
}

// Error is a failure to parse, compute or verify a content hash. Code is
// stable; the message may change.
type Error struct {
	// Code is one of the Code constants.
	Code string
	// Path is the unit path, or the path of the file under it that failed,
	// with forward slashes. The unit path is kept as it was given and is
	// never cleaned as text, so "./a" gives "./a/x.md": cleaning would
	// misread a path such as "link/..".
	Path string
	// Detail says more for a person. It is never matched by tests.
	Detail string
	// Observed is set only with CodeCoversManifest: the digest as the spec
	// defines it, with no exclusion, which is what another implementation
	// computes for the same content.
	Observed Digest
	// Err is the underlying error, when there is one.
	Err error
}

// Error implements the error interface.
func (e *Error) Error() string {
	var b strings.Builder
	b.WriteString(e.Code)
	if e.Path != "" {
		fmt.Fprintf(&b, ": %q", e.Path)
	}
	if e.Detail != "" {
		b.WriteString(": " + e.Detail)
	}
	if e.Err != nil {
		b.WriteString(": " + e.Err.Error())
	}
	return b.String()
}

// Unwrap returns the underlying error.
func (e *Error) Unwrap() error { return e.Err }

func unsupported(a Algorithm) *Error {
	return &Error{Code: CodeAlgorithmUnsupported, Detail: fmt.Sprintf("unsupported algorithm %q; must be sha256, sha384 or sha512", string(a))}
}
