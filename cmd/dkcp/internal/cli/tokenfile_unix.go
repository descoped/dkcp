//go:build unix

package cli

import "io/fs"

// tokenFileIsPrivate reports whether only the owner of the bearer token
// file can read it. known is false on a system where the permission bits
// of a file do not say who can read it.
func tokenFileIsPrivate(info fs.FileInfo) (private, known bool) {
	return info.Mode().Perm()&0o077 == 0, true
}
