// Package semver reads and orders version numbers by Semantic Versioning 2.0.0. It holds the one rule that the
// validator (is the manifest's version a version) and the rollback check (is it older) share.
package semver

import "strings"

// Valid reports whether v is a version by the grammar of Semantic Versioning 2.0.0 (semver.org, "Backus-Naur Form
// Grammar for Valid SemVer Versions"):
//
//	<valid semver> ::= <version core>
//	                 | <version core> "-" <pre-release>
//	                 | <version core> "+" <build>
//	                 | <version core> "-" <pre-release> "+" <build>
//
// The core is three numeric identifiers joined by dots. A pre-release and a build are one or more identifiers joined
// by dots, each of ASCII letters, digits and hyphens and never empty. A numeric identifier, in the core or in a
// pre-release, has no leading zero; a build identifier may have one.
func Valid(v string) bool {
	// The first "+" starts the build, and a build holds no "+".
	rest, build, hasBuild := strings.Cut(v, "+")
	if hasBuild && !identifiers(build, false) {
		return false
	}
	// The first "-" after the core starts the pre-release, which may hold more hyphens. The core holds none.
	core, pre, hasPre := strings.Cut(rest, "-")
	if hasPre && !identifiers(pre, true) {
		return false
	}
	parts := strings.SplitN(core, ".", 4)
	if len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		if !numeric(part) || leadingZero(part) {
			return false
		}
	}
	return true
}

// Compare gives the order of two valid versions by precedence (Semantic Versioning 2.0.0, section 11): -1 when a is
// lower than b, 0 when neither is lower, and 1 when a is higher. Build metadata has no precedence, so two versions
// that differ only in it compare as 0. The numbers may have any length. The result for a text that is not [Valid]
// means nothing.
func Compare(a, b string) int {
	a, _, _ = strings.Cut(a, "+")
	b, _, _ = strings.Cut(b, "+")
	coreA, preA, hasPreA := strings.Cut(a, "-")
	coreB, preB, hasPreB := strings.Cut(b, "-")
	if c := compareLists(coreA, coreB); c != 0 {
		return c
	}
	switch {
	case !hasPreA && !hasPreB:
		return 0
	case !hasPreA:
		return 1 // A release is higher than its pre-releases.
	case !hasPreB:
		return -1
	}
	return compareLists(preA, preB)
}

// compareLists compares identifiers joined by dots, from the left. When all that both have are equal, the longer list
// is higher.
func compareLists(a, b string) int {
	for {
		idA, restA, moreA := strings.Cut(a, ".")
		idB, restB, moreB := strings.Cut(b, ".")
		if c := compareIdentifiers(idA, idB); c != 0 {
			return c
		}
		switch {
		case !moreA && !moreB:
			return 0
		case !moreA:
			return -1
		case !moreB:
			return 1
		}
		a, b = restA, restB
	}
}

// compareIdentifiers compares two numbers as numbers and two other identifiers in ASCII order. A number is lower than
// any other identifier.
func compareIdentifiers(a, b string) int {
	numberA, numberB := numeric(a), numeric(b)
	switch {
	case numberA && !numberB:
		return -1
	case !numberA && numberB:
		return 1
	case numberA && len(a) != len(b):
		// Neither has a leading zero, so the one with more digits is the larger number.
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
}

// identifiers reports whether s is one or more identifiers joined by dots. noLeadingZero applies the rule for numeric
// pre-release identifiers.
func identifiers(s string, noLeadingZero bool) bool {
	for {
		id, rest, more := strings.Cut(s, ".")
		if id == "" {
			return false
		}
		for i := 0; i < len(id); i++ {
			ch := id[i]
			if (ch < '0' || ch > '9') && (ch < 'a' || ch > 'z') && (ch < 'A' || ch > 'Z') && ch != '-' {
				return false
			}
		}
		if noLeadingZero && numeric(id) && leadingZero(id) {
			return false
		}
		if !more {
			return true
		}
		s = rest
	}
}

// numeric reports whether s is one or more digits.
func numeric(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

func leadingZero(digits string) bool { return len(digits) > 1 && digits[0] == '0' }
