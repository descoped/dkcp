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

// canonicalPath reports whether an attempted path can be matched safely. A
// pattern is matched against the path as text, so a path with another
// spelling of the same file would pass a deny entry or reach outside an
// allowed region: "schema/../etc/passwd" matches "schema/**". Such a path is
// refused instead of being normalised, since the spec defines no
// normalisation.
//
// Canonical means: not empty; no empty, "." or ".." segment, so no "//" and
// no trailing "/"; no backslash and no NUL byte. One leading "/" is allowed.
func canonicalPath(p string) bool {
	if strings.ContainsAny(p, "\\\x00") {
		return false
	}
	p = strings.TrimPrefix(p, "/")
	if p == "" {
		return false
	}
	for seg := range strings.SplitSeq(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

// HasWildcard reports whether an entry contains "*". Wildcards have a
// meaning in paths only; in tools and capabilities an entry is compared as
// an exact string, so a validator can warn that such an entry reads wider
// than it enforces.
func HasWildcard(entry string) bool { return strings.Contains(entry, "*") }
