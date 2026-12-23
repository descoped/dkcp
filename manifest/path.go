package manifest

import (
	"strings"

	"github.com/descoped/descoped-kcp/diag"
)

// CheckPath applies the lexical path rule to the value of a path field: the
// value must be a relative reference that stays inside the directory of the
// manifest. It looks only at the text; whether the file exists, and where a
// symbolic link leads, is checked by the package that opens the file.
//
// It returns an empty code when the path is acceptable, and otherwise the
// code of the rule that is broken with a short description. A path is
// refused when it
//
//   - contains a control character (path_control_character);
//   - contains a backslash (path_backslash): the separator is "/" on every
//     system, and a backslash is a separator on Windows;
//   - starts with "/" (path_absolute), which also covers "//host/share";
//   - starts with a URI scheme or a drive letter, such as "https:" or "C:"
//     (path_has_scheme);
//   - leaves the manifest's directory through ".." (path_escapes_root).
//     "a/../b" stays inside and is accepted.
//
// The percent-encoded forms of ".", "/" and "\" are decoded before the
// check, because a path is also resolved as a URL reference for a remote
// manifest, where "%2e%2e" means "..".
//
// An empty path is accepted here; a required path that is empty is reported
// by validation as missing.
func CheckPath(p string) (code diag.Code, problem string) {
	for i := 0; i < len(p); i++ {
		if p[i] < 0x20 || p[i] == 0x7f {
			return diag.PathControlCharacter, "the path contains a control character"
		}
	}
	p = decodePathOctets(p)
	if strings.ContainsRune(p, '\\') {
		return diag.PathBackslash, `the path contains a backslash; the separator is "/"`
	}
	if strings.HasPrefix(p, "/") {
		return diag.PathAbsolute, "the path is absolute; it must be relative to the manifest"
	}
	if hasScheme(p) {
		return diag.PathHasScheme, "the path starts with a URI scheme or a drive letter; it must be relative to the manifest"
	}
	depth := 0
	for _, segment := range strings.Split(p, "/") {
		switch segment {
		case "", ".":
		case "..":
			depth--
			if depth < 0 {
				return diag.PathEscapesRoot, "the path leaves the directory of the manifest"
			}
		default:
			depth++
		}
	}
	return "", ""
}

// hasScheme reports whether the text before the first "/" is a URI scheme
// (RFC 3986 §3.1) followed by a colon. In a relative reference the first
// segment cannot contain a colon (RFC 3986 §4.2), so "a:b" is a scheme and
// "./a:b" is a file name.
func hasScheme(p string) bool {
	first, _, _ := strings.Cut(p, "/")
	scheme, _, found := strings.Cut(first, ":")
	if !found || scheme == "" {
		return false
	}
	for i := 0; i < len(scheme); i++ {
		c := scheme[i]
		letter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		other := (c >= '0' && c <= '9') || c == '+' || c == '-' || c == '.'
		if !letter && (i == 0 || !other) {
			return false
		}
	}
	return true
}

// decodePathOctets decodes %2E, %2F and %5C, the three octets that change
// what a path means, and leaves every other escape as written.
func decodePathOctets(p string) string {
	if !strings.Contains(p, "%") {
		return p
	}
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		if p[i] == '%' && i+2 < len(p) {
			switch strings.ToLower(p[i+1 : i+3]) {
			case "2e":
				b.WriteByte('.')
				i += 2
				continue
			case "2f":
				b.WriteByte('/')
				i += 2
				continue
			case "5c":
				b.WriteByte('\\')
				i += 2
				continue
			}
		}
		b.WriteByte(p[i])
	}
	return b.String()
}
