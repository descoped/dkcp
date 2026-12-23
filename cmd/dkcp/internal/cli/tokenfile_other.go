//go:build !unix

package cli

import "io/fs"

// tokenFileIsPrivate reports whether only the owner of the bearer token
// file can read it. known is false on a system where the permission bits
// of a file do not say who can read it.
//
// This is such a system. On Windows, Go reports the mode 0666 or 0444 for
// every file, and who can read a file is decided by its access control
// list, which this command does not read. The answer is "cannot tell", and
// the caller warns about nothing: the operator protects the file with an
// ACL.
func tokenFileIsPrivate(fs.FileInfo) (private, known bool) {
	return false, false
}
