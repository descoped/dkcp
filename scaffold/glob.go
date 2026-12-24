package scaffold

import (
	"fmt"
	"path"
	"strings"
)

// anyDepth is the pattern segment that matches any number of segments.
const anyDepth = "**"

// pattern is a compiled include or exclude pattern: its segments.
type pattern []string

func compile(texts []string) ([]pattern, error) {
	out := make([]pattern, 0, len(texts))
	for _, text := range texts {
		p, problem := compileOne(text)
		if problem != "" {
			return nil, &Error{Code: CodePatternInvalid, Detail: fmt.Sprintf("%q: %s", text, problem)}
		}
		out = append(out, p)
	}
	return out, nil
}

func compileOne(text string) (p pattern, problem string) {
	switch {
	case strings.Contains(text, `\`):
		return nil, `a pattern must not contain a backslash; the separator is "/"`
	case strings.HasPrefix(text, "/"):
		return nil, "a pattern must be relative to the scanned directory"
	}
	clean := strings.TrimPrefix(text, "./")
	if strings.HasSuffix(clean, "/") {
		clean += anyDepth // a directory means everything in it
	}
	for segment := range strings.SplitSeq(clean, "/") {
		switch segment {
		case "":
			return nil, "a pattern must not contain an empty segment"
		case ".", "..":
			return nil, `a pattern must not contain a "." or ".." segment`
		}
		// Match stops at the first difference from the name, so the pattern
		// is also tried on itself: a "[" that is not closed is then reached.
		if _, err := path.Match(segment, ""); err != nil {
			return nil, "invalid pattern"
		}
		if _, err := path.Match(segment, segment); err != nil {
			return nil, "invalid pattern"
		}
		// Two in a row say what one says.
		if segment == anyDepth && len(p) > 0 && p[len(p)-1] == anyDepth {
			continue
		}
		p = append(p, segment)
	}
	return p, ""
}

// after returns, for each number of segments of the pattern, whether that
// many can match exactly the given path segments. The work is the product
// of the two lengths, whatever the pattern.
func (p pattern) after(segments []string) []bool {
	reach := make([]bool, len(p)+1)
	reach[0] = true
	skipAnyDepth := func() {
		for i, segment := range p {
			if reach[i] && segment == anyDepth {
				reach[i+1] = true
			}
		}
	}
	skipAnyDepth()
	for _, segment := range segments {
		next := make([]bool, len(p)+1)
		for i, want := range p {
			if !reach[i] {
				continue
			}
			if want == anyDepth {
				next[i] = true
			} else if ok, err := path.Match(want, segment); err == nil && ok {
				next[i+1] = true
			}
		}
		reach = next
		skipAnyDepth()
	}
	return reach
}

func (p pattern) match(segments []string) bool { return p.after(segments)[len(p)] }

// below reports whether the pattern can match a path under the directory.
func (p pattern) below(dir []string) bool {
	for _, ok := range p.after(dir)[:len(p)] {
		if ok {
			return true
		}
	}
	return false
}

// names reports whether the pattern writes out the path of the directory
// and goes on below it.
func (p pattern) names(dir []string) bool {
	if len(p) <= len(dir) {
		return false
	}
	for i, segment := range dir {
		if p[i] != segment {
			return false
		}
	}
	return true
}

// literalEnd reports whether the pattern ends in literal text, and so says
// itself which type of file it wants.
func (p pattern) literalEnd() bool {
	last := p[len(p)-1]
	return !strings.ContainsAny(last[len(last)-1:], "*?]")
}

func anyMatch(patterns []pattern, segments []string) bool {
	for _, p := range patterns {
		if p.match(segments) {
			return true
		}
	}
	return false
}
