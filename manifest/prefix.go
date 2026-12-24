package manifest

// maxPrefixLength is the longest "as" prefix. The prefix is written onto
// every id and every reference of the include, so without a limit a small
// file could be multiplied into any amount of memory.
const maxPrefixLength = 64

// IsIncludePrefix reports whether s can be the "as" prefix of an include:
// 1 to 64 lowercase letters, digits, dots and hyphens, the characters of a
// unit id (SPEC §4.2). A prefix without a colon keeps the mapping from a
// prefix and an id to "prefix:id" free of collisions between two prefixes.
func IsIncludePrefix(s string) bool {
	if s == "" || len(s) > maxPrefixLength {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z') && !(c >= '0' && c <= '9') && c != '.' && c != '-' {
			return false
		}
	}
	return true
}
