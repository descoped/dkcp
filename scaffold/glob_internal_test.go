package scaffold

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// Rule: "*" and "?" stay inside a segment, "**" matches any number of
// segments, none included, and a directory means everything in it.
func TestPatternMatch(t *testing.T) {
	for _, tc := range []struct {
		pattern   string
		yes, no   string // paths, separated by spaces
		below     string // directories a match can be under
		notBelow  string
		byLiteral bool
	}{
		{pattern: "README*", yes: "README README.md READMEs", no: "readme.md docs/README.md", notBelow: "docs", byLiteral: false},
		{pattern: "*.md", yes: "a.md .md", no: "a/b.md a.mdx", notBelow: "a", byLiteral: true},
		{pattern: "docs/**", yes: "docs/a docs/a/b docs", no: "doc/a a/docs/b", below: "docs docs/a docs/a/b", notBelow: "a a/docs"},
		{pattern: "docs/", yes: "docs/a docs/a/b", no: "docs2/a", below: "docs"},
		{pattern: "./docs/*.png", yes: "docs/a.png", no: "docs/a/b.png", below: "docs", notBelow: "docs/a", byLiteral: true},
		{pattern: "**/openapi.yaml", yes: "openapi.yaml a/openapi.yaml a/b/openapi.yaml", no: "openapi.yml openapi.yaml/a", below: "a a/b", byLiteral: true},
		{pattern: "a/**/**/b?", yes: "a/bc a/x/bc a/x/y/bc", no: "a/b a/bcd bc", below: "a a/x", notBelow: "b"},
		{pattern: "[ab]/x", yes: "a/x b/x", no: "c/x", below: "a", notBelow: "c", byLiteral: true},
	} {
		p, problem := compileOne(tc.pattern)
		if problem != "" {
			t.Errorf("%s: %s", tc.pattern, problem)
			continue
		}
		each := func(list string, want bool, f func([]string) bool, what string) {
			for name := range strings.FieldsSeq(list) {
				if got := f(strings.Split(name, "/")); got != want {
					t.Errorf("%s: %s(%s) = %v", tc.pattern, what, name, got)
				}
			}
		}
		each(tc.yes, true, p.match, "match")
		each(tc.no, false, p.match, "match")
		each(tc.below, true, p.below, "below")
		each(tc.notBelow, false, p.below, "below")
		if p.literalEnd() != tc.byLiteral {
			t.Errorf("%s: literalEnd = %v", tc.pattern, !tc.byLiteral)
		}
	}
}

func TestPatternRefused(t *testing.T) {
	for _, text := range []string{"", "/docs", "docs//a", "../a", "docs/../a", "a/.", `docs\a`, "[a", "docs/[", "/"} {
		_, err := compile([]string{"ok", text})
		var e *Error
		if !errors.As(err, &e) || e.Code != CodePatternInvalid {
			t.Errorf("%q: %v", text, err)
		}
	}
}

// Rule: a pattern full of "**" costs the product of the lengths and not
// more.
func TestPatternIsNotExponential(t *testing.T) {
	p, problem := compileOne(strings.Repeat("**/a/", 200) + "b")
	if problem != "" {
		t.Fatal(problem)
	}
	if p.match(slices.Repeat([]string{"a"}, 2000)) {
		t.Error("it matches")
	}
}
