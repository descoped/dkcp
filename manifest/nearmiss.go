package manifest

import "strings"

// nearMiss returns the known field name that key is most likely a misspelling
// of, or "" when there is none.
//
// The spec tells a parser to ignore an unknown field, which is what lets a
// manifest written for a later version load. A misspelled name is the other
// way to get an unknown field, and there the field the author meant silently
// takes its default. A warning for a name close to a known one tells the
// author without breaking forward compatibility.
//
// Close means an edit distance of at most 2, where an edit is an insertion,
// a deletion, a substitution or a swap of two neighbouring letters. Short
// names are held to a stricter limit, because two unrelated short names are
// often two edits apart: names under 4 letters never match, and names under
// 8 letters match at distance 1 only. A name with the extension prefix "x-"
// (SPEC §13) never matches.
func nearMiss(key string, known []string) string {
	if strings.HasPrefix(key, "x-") || strings.HasPrefix(key, "x_") {
		return ""
	}
	best, bestDistance := "", 3
	for _, name := range known {
		shorter := min(len(key), len(name))
		if shorter < 4 {
			continue
		}
		limit := 2
		if shorter < 8 {
			limit = 1
		}
		if diff := len(key) - len(name); diff > limit || -diff > limit {
			continue
		}
		if d := editDistance(key, name); d > 0 && d <= limit && d < bestDistance {
			best, bestDistance = name, d
		}
	}
	return best
}

// editDistance is the optimal string alignment distance: Levenshtein with a
// swap of two neighbouring bytes counted as one edit. Field names are ASCII,
// so it works on bytes.
func editDistance(a, b string) int {
	prev2 := make([]int, len(b)+1)
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				cur[j] = min(cur[j], prev2[j-2]+1)
			}
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[len(b)]
}
