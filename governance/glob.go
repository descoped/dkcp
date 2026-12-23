package governance

import "strings"

// MatchPath reports whether an action_scope path pattern matches a path, by
// the rule of SPEC.md:1871-1873: "**" matches any run of characters and
// crosses segment boundaries, "*" matches any run of characters within one
// segment (it does not match "/"), and every other character matches itself.
// Either wildcard may match nothing. A run of two or more "*" is "**". The
// whole path must match.
//
// Nothing else is special: "?", "[", "{", "!" and "\" are ordinary
// characters. Matching is on bytes and is case-sensitive.
//
// The work is at most len(pattern) times len(path) steps, with no
// backtracking. It reports false when the pattern is over MaxPatternLength
// or the path over MaxTokenLength; [Decide] refuses such input before it
// matches, so that an oversized deny entry cannot fail open.
func MatchPath(pattern, path string) bool {
	if len(pattern) > MaxPatternLength || len(path) > MaxTokenLength {
		return false
	}
	var m matcher
	return m.match(pattern, path)
}

// matcher holds the two rows of the match table, so that one decision over
// many patterns allocates once.
type matcher struct {
	cur, next []bool
}

// match walks the pattern once. cur[k] is true when the pattern read so far
// matches the first k bytes of the path. Only cells lo to hi can be true.
func (m *matcher) match(p, t string) bool {
	n := len(t)
	if cap(m.cur) < n+1 {
		m.cur, m.next = make([]bool, n+1), make([]bool, n+1)
	}
	cur, next := m.cur[:n+1], m.next[:n+1]
	clear(cur)
	clear(next)
	cur[0] = true
	lo, hi := 0, 0
	for i := 0; i < len(p); {
		if p[i] == '*' {
			stars := i
			for i < len(p) && p[i] == '*' {
				i++
			}
			if i-stars >= 2 {
				// "**": every position from the first match on.
				for k := lo; k <= n; k++ {
					cur[k] = true
				}
				hi = n
				continue
			}
			// "*": extend each match to the end of its segment.
			for k := lo + 1; k <= n; k++ {
				if cur[k-1] && t[k-1] != '/' {
					cur[k] = true
					hi = max(hi, k)
				} else if k > hi {
					break // no match further right to extend
				}
			}
			continue
		}
		c := p[i]
		i++
		newLo, newHi := -1, -1
		for k := lo; k <= hi && k < n; k++ {
			if cur[k] && t[k] == c {
				next[k+1] = true
				if newLo < 0 {
					newLo = k + 1
				}
				newHi = k + 1
			}
		}
		if newLo < 0 {
			return false
		}
		clear(cur[lo : hi+1])
		cur, next = next, cur
		lo, hi = newLo, newHi
	}
	return cur[n]
}

// canonicalPath reports whether an attempted path is in the one form the
// matcher accepts. A pattern is matched against the path as text, so a
// second spelling of the same file would pass a deny entry or reach outside
// an allowed region: "schema/../etc/passwd" matches "schema/**", and
// "/secrets/key" does not match "secrets/**". Such a path is refused instead
// of being normalised, since the spec defines no normalisation.
//
// A canonical path is relative to the manifest's directory and has all of:
//
//   - at least one character, and no leading "/";
//   - no empty, "." or ".." segment, so no "//" and no trailing "/";
//   - no backslash and no NUL byte;
//   - no percent-encoded byte ("%" and two hexadecimal digits), which names
//     one file as a file path and another as a URL reference;
//   - no ":" in the first segment, which is a drive letter or a URL scheme
//     in front of an absolute path (RFC 3986 section 4.2 forbids it in a
//     relative reference for the same reason).
//
// Two accepted paths that differ as text can still name one file where the
// file system folds case, compares by Unicode normal form, follows links or
// has its own equivalent names. That is not decidable from the text; the
// caller resolves it before it asks (see the package documentation).
func canonicalPath(p string) bool { return canonical(p, false) }

// canonicalPattern reports whether a paths entry can match any canonical
// path. The rules are those of canonicalPath, read on the pattern: each
// refused form is made of literal characters, which the path would have to
// repeat. One difference: a ":" in the first segment is harmless after
// "**", which can cross a "/" and so put the colon in a later segment.
func canonicalPattern(p string) bool { return canonical(p, true) }

func canonical(p string, pattern bool) bool {
	if p == "" || strings.ContainsAny(p, "\\\x00") || hasPercentEncoding(p) {
		return false
	}
	first := true
	for seg := range strings.SplitSeq(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
		if first {
			before, _, colon := strings.Cut(seg, ":")
			if colon && !(pattern && strings.Contains(before, "**")) {
				return false
			}
			first = false
		}
	}
	return true
}

// hasPercentEncoding reports whether s holds "%" followed by two
// hexadecimal digits.
func hasPercentEncoding(s string) bool {
	for i := 0; i+2 < len(s); i++ {
		if s[i] == '%' && isHex(s[i+1]) && isHex(s[i+2]) {
			return true
		}
	}
	return false
}

func isHex(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}

// CheckPathPattern reports why a paths entry of an action_scope or of its
// deny object cannot be used, or "" when it can: CodeScopeLimit when the
// entry is over MaxPatternLength, CodeScopePathNotCanonical when it is not
// in canonical form. An entry that is not canonical can match no path that
// [Decide] accepts, so in a deny list it is a prohibition that does not
// exist; a validator reports it, and [Decide] refuses every path attempt
// against a list that holds one.
func CheckPathPattern(pattern string) Code {
	switch {
	case len(pattern) > MaxPatternLength:
		return CodeScopeLimit
	case !canonicalPattern(pattern):
		return CodeScopePathNotCanonical
	}
	return ""
}

// HasWildcard reports whether an entry contains "*". Wildcards have a
// meaning in paths only; in tools and capabilities an entry is compared as
// an exact string, so a validator can warn that such an entry reads wider
// than it enforces.
func HasWildcard(entry string) bool { return strings.Contains(entry, "*") }
