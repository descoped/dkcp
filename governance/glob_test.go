package governance

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// referenceMatch is a second matcher, written straight from the rule of
// SPEC.md:1871-1873 as a recursion with a memo. The tests compare MatchPath
// with it.
func referenceMatch(p, t string) bool {
	memo := map[[2]int]bool{}
	var rec func(i, j int) bool
	rec = func(i, j int) (r bool) {
		k := [2]int{i, j}
		if v, ok := memo[k]; ok {
			return v
		}
		defer func() { memo[k] = r }()
		switch {
		case i == len(p):
			return j == len(t)
		case strings.HasPrefix(p[i:], "**"):
			return rec(i+2, j) || j < len(t) && rec(i, j+1)
		case p[i] == '*':
			return rec(i+1, j) || j < len(t) && t[j] != '/' && rec(i, j+1)
		}
		return j < len(t) && p[i] == t[j] && rec(i+1, j+1)
	}
	return rec(0, 0)
}

// TestMatchPathLimits: input over a limit never matches, even "**".
func TestMatchPathLimits(t *testing.T) {
	longPath := strings.Repeat("a", MaxTokenLength+1)
	if MatchPath("**", longPath) {
		t.Error("a path over MaxTokenLength matched")
	}
	if !MatchPath("**", longPath[1:]) {
		t.Error("a path of MaxTokenLength did not match **")
	}
	longPattern := strings.Repeat("*", MaxPatternLength+1)
	if MatchPath(longPattern, "a") {
		t.Error("a pattern over MaxPatternLength matched")
	}
	if !MatchPath(longPattern[1:], "a") {
		t.Error("a pattern of MaxPatternLength did not match")
	}
}

// TestMatchPathAdversarialAtLimits runs the patterns that make a
// backtracking matcher exponential, at the largest sizes the package
// accepts. The matcher has no backtracking, so each finishes in one step of
// a few words for each byte of the path.
func TestMatchPathAdversarialAtLimits(t *testing.T) {
	path := strings.Repeat("a", MaxTokenLength)
	for _, tc := range []struct {
		name, pattern string
		want          bool
	}{
		{"single stars, no tail", strings.Repeat("*a", MaxPatternLength/2-1) + "*b", false},
		{"double stars, no tail", strings.Repeat("**a", MaxPatternLength/3-1) + "**b", false},
		{"double stars, match", strings.Repeat("**a", MaxPatternLength/3), true},
		{"long literal tail", "**" + strings.Repeat("a", MaxPatternLength-3) + "b", false},
		{"mixed", "**" + strings.Repeat("*a", MaxPatternLength/2-2) + "b", false},
	} {
		if len(tc.pattern) > MaxPatternLength {
			t.Fatalf("%s: pattern of %d bytes", tc.name, len(tc.pattern))
		}
		for range MaxPatterns {
			if got := MatchPath(tc.pattern, path); got != tc.want {
				t.Fatalf("%s: got %v", tc.name, got)
			}
		}
	}
}

// TestMatchPathAgreesWithReference walks every pattern and path over a small
// alphabet, up to a length, and compares the two matchers.
func TestMatchPathAgreesWithReference(t *testing.T) {
	const alphabet = "a/*"
	var all func(n int, prefix string, visit func(string))
	all = func(n int, prefix string, visit func(string)) {
		visit(prefix)
		if n == 0 {
			return
		}
		for _, c := range alphabet {
			all(n-1, prefix+string(c), visit)
		}
	}
	n := 0
	all(5, "", func(pattern string) {
		all(5, "", func(path string) {
			n++
			if got, want := MatchPath(pattern, path), referenceMatch(pattern, path); got != want {
				t.Fatalf("MatchPath(%q, %q) = %v, reference %v", pattern, path, got, want)
			}
		})
	})
	if n != 364*364 {
		t.Fatalf("%d pairs", n)
	}
}

// TestMatchPathAcrossWords compares the matchers on patterns longer than one
// machine word, where a set of positions spans several, on paths built from
// the pattern so that many of them match or nearly match.
func TestMatchPathAcrossWords(t *testing.T) {
	r := rand.New(rand.NewPCG(11, 12))
	pick := func(s string) string { return string(s[r.IntN(len(s))]) }
	matched, long := 0, 0
	for range 4_000 {
		var pattern, path strings.Builder
		n := 40 + r.IntN(MaxPatternLength-41)
		for pattern.Len() < n {
			switch r.IntN(8) {
			case 0:
				pattern.WriteString("*")
				for range r.IntN(3) {
					path.WriteString(pick("ab"))
				}
			case 1:
				pattern.WriteString("**")
				for range r.IntN(3) {
					path.WriteString(pick("a/"))
				}
			default:
				c := pick("aab/")
				pattern.WriteString(c)
				path.WriteString(c)
			}
		}
		text := path.String()
		if i := r.IntN(len(text) * 2); i < len(text) {
			text = text[:i] + pick("ab/") + text[i+1:]
		}
		got, want := MatchPath(pattern.String(), text), referenceMatch(pattern.String(), text)
		if got != want {
			t.Fatalf("MatchPath(%q, %q) = %v, reference %v", pattern.String(), text, got, want)
		}
		if got {
			matched++
		}
		if pattern.Len() > 192 {
			long++
		}
	}
	if matched < 1_000 || matched > 3_900 || long < 500 {
		t.Errorf("%d of 4000 match, %d patterns over three words: the walk is too narrow", matched, long)
	}
}

// slowestDecision is a path decision that reads all three lists to their end
// with every limit reached: no entry matches, and each is alive to the last
// byte of the path.
func slowestDecision() (Step, Attempt) {
	list := func(tail string) []string {
		return slices.Repeat([]string{"**" + strings.Repeat("a", MaxPatternLength-2-len(tail)) + tail}, MaxPatterns)
	}
	return Step{PlaybookDeny: &Tokens{Paths: list("b")}, Skill: &Scope{Allow: Tokens{Paths: list("c")}, Deny: Tokens{Paths: list("d")}}},
		Attempt{DimensionPaths, strings.Repeat("a", MaxTokenLength)}
}

func TestDecideAtTheLimits(t *testing.T) {
	step, attempt := slowestDecision()
	if d := DecideStep(step, attempt); d.Code != CodeScopeNoMatch {
		t.Errorf("%+v", d)
	}
}

func BenchmarkDecideAtTheLimits(b *testing.B) {
	step, attempt := slowestDecision()
	for b.Loop() {
		DecideStep(step, attempt)
	}
}

// TestCanonicalPath: the forms of a path that are refused before matching.
func TestCanonicalPath(t *testing.T) {
	for path, want := range map[string]bool{
		"a":                 true,
		"a/b.txt":           true,
		".hidden/..data":    true,
		"a/...":             true,
		"a/b:c":             true,
		"100%":              true,
		"50%off/%zz/%4":     true,
		"":                  false,
		"/":                 false,
		"/abs/path":         false,
		"//a":               false,
		"a//b":              false,
		"a/":                false,
		".":                 false,
		"..":                false,
		"a/./b":             false,
		"a/../b":            false,
		"a/..":              false,
		"a\\b":              false,
		"a\x00b":            false,
		"schema/../../etc":  false,
		"schema/x/../y":     false,
		"./schema":          false,
		"schema/secrets/.":  false,
		"schema/secrets/..": false,
		"%73ecrets/key":     false,
		"secrets%2Fkey":     false,
		"a/%2e%2e/b":        false,
		"a/%2E%2E/b":        false,
		"a/b%00":            false,
		"a%252fb":           false,
		"C:/secrets/key":    false,
		"C:secrets":         false,
		"file:/etc/passwd":  false,
		"a:b":               false,
	} {
		if got := canonicalPath(path); got != want {
			t.Errorf("canonicalPath(%q) = %v, want %v", path, got, want)
		}
	}
}

// TestCanonicalPattern: a paths entry has the form of a path, with one
// difference for a ":" after "**".
func TestCanonicalPattern(t *testing.T) {
	for pattern, want := range map[string]bool{
		"**":           true,
		"*":            true,
		"schema/**":    true,
		"**/*.md":      true,
		".*/..*":       true,
		"**..":         true,
		"**:x":         true,
		"a**:x/y":      true,
		"a/*:x":        true,
		"%*":           true,
		"":             false,
		"/secrets/**":  false,
		"/**":          false,
		"secrets/":     false,
		"a//b":         false,
		"./secrets/**": false,
		"**/..":        false,
		"../**":        false,
		"a/./**":       false,
		"a\\**":        false,
		"a\x00*":       false,
		"**%2e":        false,
		"secrets%2F**": false,
		"C:/**":        false,
		"*:x/y":        false,
		"a*:**":        false,
		"file:**":      false,
	} {
		if got := canonicalPattern(pattern); got != want {
			t.Errorf("canonicalPattern(%q) = %v, want %v", pattern, got, want)
		}
	}
}

// TestCheckPathPattern: the check a validator runs on each paths entry.
func TestCheckPathPattern(t *testing.T) {
	for pattern, want := range map[string]Code{
		"schema/**":                                 "",
		"/schema/**":                                CodeScopePathNotCanonical,
		"schema/../x":                               CodeScopePathNotCanonical,
		strings.Repeat("x", MaxPatternLength):       "",
		strings.Repeat("x", MaxPatternLength+1):     CodeScopeLimit,
		"/" + strings.Repeat("x", MaxPatternLength): CodeScopeLimit,
	} {
		if got := CheckPathPattern(pattern); got != want {
			t.Errorf("CheckPathPattern(%q) = %q, want %q", pattern, got, want)
		}
	}
}

// TestHasWildcard: the lint for a tool or capability entry.
func TestHasWildcard(t *testing.T) {
	if !HasWildcard("git*") || HasWildcard("git") || HasWildcard("a?b") {
		t.Error("HasWildcard")
	}
}

// FuzzMatchPath checks that the matcher never panics, agrees with the
// reference matcher, and keeps three properties of the rule. It also checks
// what makes it safe to refuse a paths entry that is not canonical: such an
// entry matches no canonical path, so refusing it takes no match away.
func FuzzMatchPath(f *testing.F) {
	for _, s := range [][2]string{
		{"schema/**", "schema/a/b.json"}, {"**/*.md", "docs/a.md"}, {"a/**/b", "a/b"},
		{"*a*a*a*b", "aaaaaaaa"}, {"**a**a**b", "aaaa/aaaa"}, {"", ""}, {"***", "/"},
		{"a\\*b", "a*b"}, {"[ab]?", "[ab]?"}, {"*/*", "å/ø"}, {"**", "\xff\xfe"},
		{"**:x", "a/b:x"}, {"*:x", "a:x"}, {"/**", "/a"}, {"**/..", "a/.."}, {"**%2e", "a%2e"}, {"**..", "a.."},
	} {
		f.Add(s[0], s[1])
	}
	f.Fuzz(func(t *testing.T, pattern, path string) {
		got := MatchPath(pattern, path)
		if len(pattern) > MaxPatternLength || len(path) > MaxTokenLength {
			if got {
				t.Fatal("input over a limit matched")
			}
			return
		}
		if len(pattern)*len(path) <= 1<<16 {
			if want := referenceMatch(pattern, path); got != want {
				t.Fatalf("MatchPath(%q, %q) = %v, reference %v", pattern, path, got, want)
			}
		}
		if !strings.Contains(pattern, "*") && got != (pattern == path) {
			t.Fatalf("a pattern with no wildcard matches only itself: %q %q", pattern, path)
		}
		if got && canonicalPath(path) && !canonicalPattern(pattern) {
			t.Fatalf("an entry that is refused matches a path that is accepted: %q %q", pattern, path)
		}
		if !MatchPath(pattern, pattern) {
			t.Fatalf("a pattern matches its own text: %q", pattern)
		}
		if !MatchPath("**", path) {
			t.Fatalf("** matches every path: %q", path)
		}
		if got && !strings.Contains(pattern, "**") && strings.Count(pattern, "/") != strings.Count(path, "/") {
			t.Fatalf("without ** the number of segments is fixed: %q %q", pattern, path)
		}
	})
}
