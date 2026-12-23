package manifest

import (
	"strings"

	"github.com/descoped/dkcp/diag"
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
//   - writes a separator or a dot segment with percent-encoding
//     (path_percent_encoded): "%2F" or "%5C" anywhere, or a segment that
//     decodes to "." or "..", such as "%2e%2e", in any letter case;
//   - contains a backslash (path_backslash): the separator is "/" on every
//     system, and a backslash is a separator on Windows;
//   - starts with "/" (path_absolute), which also covers "//host/share";
//   - starts with a URI scheme or a drive letter, such as "https:" or "C:"
//     (path_has_scheme);
//   - leaves the manifest's directory through ".." (path_escapes_root).
//     "a/../b" stays inside and is accepted.
//
// A path is read twice: as a file path, where "%2e%2e" is a directory with
// that name and "a%2fb" is one file name, and as a URL reference for a
// remote manifest, where a server may decode them to ".." and "a/b". One
// text must not name two targets, so the encoded forms are refused outright,
// also where the decoded path would stay inside the directory. Any other
// percent-encoding is left alone.
//
// An empty path is accepted here; a required path that is empty is reported
// by validation as missing.
func CheckPath(p string) (code diag.Code, problem string) {
	for i := 0; i < len(p); i++ {
		if p[i] < 0x20 || p[i] == 0x7f {
			return diag.PathControlCharacter, "the path contains a control character"
		}
	}
	if problem := encodedStructure(p); problem != "" {
		return diag.PathPercentEncoded, problem
	}
	if strings.ContainsRune(p, '\\') {
		return diag.PathBackslash, `the path contains a backslash; the separator is "/"`
	}
	if strings.HasPrefix(p, "/") {
		return diag.PathAbsolute, "the path is absolute; it must be relative to the manifest"
	}
	if hasScheme(p) {
		return diag.PathHasScheme, "the path starts with a URI scheme or a drive letter; it must be relative to the manifest"
	}
	// The depth walk reads the text as written. No encoded form of a
	// separator or of a dot segment reaches it.
	depth := 0
	for len(p) > 0 {
		segment, rest, _ := strings.Cut(p, "/")
		p = rest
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

// encodedStructure reports a percent-encoded separator, or a segment that is
// "." or ".." once its percent-encoded dots are decoded. It returns the
// description of the problem, or "" when there is none.
func encodedStructure(p string) string {
	if !strings.Contains(p, "%") {
		return ""
	}
	// dots counts the dots of the current segment, written or encoded;
	// other is true when the segment holds anything else.
	dots, encoded, other := 0, false, false
	endSegment := func() bool {
		dotSegment := encoded && !other && (dots == 1 || dots == 2)
		dots, encoded, other = 0, false, false
		return dotSegment
	}
	for i := 0; i < len(p); i++ {
		switch {
		case p[i] == '/':
			if endSegment() {
				return "the path has a percent-encoded dot segment"
			}
		case p[i] == '.':
			dots++
		case p[i] == '%' && i+2 < len(p) && isOctet(p[i+1:i+3], "2e"):
			dots++
			encoded = true
			i += 2
		case p[i] == '%' && i+2 < len(p) && (isOctet(p[i+1:i+3], "2f") || isOctet(p[i+1:i+3], "5c")):
			return "the path has a percent-encoded separator"
		default:
			other = true
		}
	}
	if endSegment() {
		return "the path has a percent-encoded dot segment"
	}
	return ""
}

// isOctet reports whether the two hexadecimal digits are the given octet,
// in either letter case.
func isOctet(digits, octet string) bool { return strings.EqualFold(digits, octet) }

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
