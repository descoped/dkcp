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
// The work is one step of a few machine words for each byte of the path,
// with no backtracking. It reports false when the pattern is over MaxPatternLength
// or the path over MaxTokenLength; [Decide] refuses such input before it
// matches, so that an oversized deny entry cannot fail open.
func MatchPath(pattern, path string) bool {
	if len(pattern) > MaxPatternLength || len(path) > MaxTokenLength {
		return false
	}
	var m matcher
	return m.match(pattern, path)
}

// matchWords is the number of words that hold one bit for each position in a
// pattern of MaxPatternLength bytes and one for its end.
const matchWords = MaxPatternLength/64 + 1

// positions is a set of positions in a pattern.
type positions [matchWords]uint64

// matcher holds the table of a match, so that one decision over many
// patterns clears it once. It is all zero between two matches.
type matcher struct {
	// literal holds, for each byte, the positions that match exactly it.
	literal [256]positions
}

// match reads the path once and keeps the set of positions in the pattern
// that the bytes read so far can have led to, one bit each. A position is a
// literal byte or a run of stars, so no two wildcards are neighbours and a
// wildcard that matches nothing leads to a literal or to the end.
func (m *matcher) match(p, t string) bool {
	var wild, across positions // every wildcard, and those that match "/"
	n := 0
	for i := 0; i < len(p); n++ {
		word, bit := n/64, uint64(1)<<(n%64)
		if p[i] != '*' {
			m.literal[p[i]][word] |= bit
			i++
			continue
		}
		start := i
		for i < len(p) && p[i] == '*' {
			i++
		}
		wild[word] |= bit
		if i-start >= 2 {
			across[word] |= bit
		}
	}
	matched := m.run(t, n, &wild, &across)
	for i := 0; i < len(p); i++ {
		m.literal[p[i]] = positions{}
	}
	return matched
}

// run is the loop of match for a pattern of n positions.
func (m *matcher) run(t string, n int, wild, across *positions) bool {
	var at positions
	at[0] = 1 | (wild[0]&1)<<1
	words := n/64 + 1
	for i := 0; i < len(t); i++ {
		literal, stay := &m.literal[t[i]], wild
		if t[i] == '/' {
			stay = across
		}
		// The byte is matched by a literal, which leads to the next
		// position, or by a wildcard, which stays. The carries take a bit
		// from the end of one word to the start of the next.
		var alive, fromLiteral, fromWild uint64
		for w := range words {
			hit := at[w] & literal[w]
			next := hit<<1 | fromLiteral | at[w]&stay[w]
			empty := next & wild[w] // a wildcard may match nothing
			next |= empty<<1 | fromWild
			fromLiteral, fromWild = hit>>63, empty>>63
			at[w] = next
			alive |= next
		}
		if alive == 0 {
			return false
		}
	}
	return at[n/64]>>(n%64)&1 == 1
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
