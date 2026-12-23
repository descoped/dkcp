package governance

import (
	"path"
	"slices"
	"strings"
	"testing"
)

// TestDecideDenyWinsOverAllow: SPEC.md:1857-1861.
func TestDecideDenyWinsOverAllow(t *testing.T) {
	scope := &Scope{Allow: Tokens{Paths: []string{"schema/**"}}, Deny: Tokens{Paths: []string{"schema/secrets/**"}}}
	d := Decide(scope, Attempt{DimensionPaths, "schema/secrets/k"})
	if d.Verdict != VerdictDenied || !d.Prohibited() || d.Pattern != "schema/secrets/**" || d.Source != DenySkill {
		t.Errorf("%+v", d)
	}
	if d := Decide(scope, Attempt{DimensionPaths, "schema/k"}); d.Verdict != VerdictAllowed || d.Prohibited() {
		t.Errorf("%+v", d)
	}
}

// TestDecideNoMatchIsNotProhibited: a refusal for want of an allow is not
// the final refusal of a deny.
func TestDecideNoMatchIsNotProhibited(t *testing.T) {
	for _, d := range []Decision{
		Decide(&Scope{}, Attempt{DimensionTools, "git"}),
		Decide(nil, Attempt{DimensionTools, "git"}),
		Decide(&Scope{}, Attempt{DimensionPaths, "a/../b"}),
		Decide(&Scope{}, Attempt{"", "git"}),
	} {
		if d.Verdict != VerdictDenied || d.Prohibited() || d.Pattern != "" || d.Source != "" || d.Matches != nil {
			t.Errorf("%+v", d)
		}
	}
}

// TestDecideLimits: a list or an entry over a limit refuses the attempt, in
// the deny lists and in the allowlist alike, so that an entry which is not
// matched can never let an attempt through.
func TestDecideLimits(t *testing.T) {
	many := slices.Repeat([]string{"x"}, MaxPatterns+1)
	long := []string{strings.Repeat("x", MaxPatternLength+1)}
	git := Attempt{DimensionTools, "git"}
	allowGit := Tokens{Tools: []string{"git"}}
	for name, step := range map[string]Step{
		"deny list too long":        {Skill: &Scope{Allow: allowGit, Deny: Tokens{Tools: many}}},
		"deny entry too long":       {Skill: &Scope{Allow: allowGit, Deny: Tokens{Tools: long}}},
		"allow list too long":       {Skill: &Scope{Allow: Tokens{Tools: append([]string{"git"}, many...)}}},
		"allow entry too long":      {Skill: &Scope{Allow: Tokens{Tools: append([]string{"git"}, long...)}}},
		"playbook deny too long":    {PlaybookDeny: &Tokens{Tools: many}, Skill: &Scope{Allow: allowGit}},
		"playbook deny entry":       {PlaybookDeny: &Tokens{Tools: long}, Inline: true},
		"playbook deny inline many": {PlaybookDeny: &Tokens{Tools: many}, Inline: true},
	} {
		if d := DecideStep(step, git); d.Verdict != VerdictDenied || d.Code != CodeScopeLimit {
			t.Errorf("%s: %+v", name, d)
		}
	}
	// A list of exactly MaxPatterns entries is read, and a long list in
	// another dimension does not matter.
	atLimit := append(slices.Repeat([]string{"x"}, MaxPatterns-1), "git")
	if d := Decide(&Scope{Allow: Tokens{Tools: atLimit, Paths: many}}, git); d.Verdict != VerdictAllowed {
		t.Errorf("%+v", d)
	}
	// A token of exactly MaxTokenLength bytes is adjudicated in every
	// dimension.
	exact := strings.Repeat("a", MaxTokenLength)
	if d := Decide(&Scope{Allow: Tokens{Paths: []string{"**"}}}, Attempt{DimensionPaths, exact}); d.Verdict != VerdictAllowed {
		t.Errorf("a path of MaxTokenLength bytes: %+v", d)
	}
	for _, dim := range []Dimension{DimensionTools, DimensionCapabilities} {
		if d := Decide(&Scope{}, Attempt{dim, exact}); d.Code != CodeScopeNoMatch {
			t.Errorf("%s of MaxTokenLength bytes: %+v", dim, d)
		}
	}
	// An attempted token over the limit is refused, also by "**".
	token := strings.Repeat("a", MaxTokenLength+1)
	if d := Decide(&Scope{Allow: Tokens{Paths: []string{"**"}}}, Attempt{DimensionPaths, token}); d.Code != CodeScopeTokenInvalid {
		t.Errorf("%+v", d)
	}
}

// TestDecideOneSpelling: a deny entry refuses a file under every spelling of
// its path that pure path rules give. Only the canonical spelling reaches
// the matcher; the others are refused before it. With an allowlist of "**"
// each of these was a way past the deny entry.
func TestDecideOneSpelling(t *testing.T) {
	scope := &Scope{Allow: Tokens{Paths: []string{"**"}}, Deny: Tokens{Paths: []string{"secrets/**"}}}
	if d := Decide(scope, Attempt{DimensionPaths, "secrets/key"}); !d.Prohibited() {
		t.Fatalf("the canonical spelling: %+v", d)
	}
	for _, spelling := range []string{
		"/secrets/key",
		"//secrets/key",
		"./secrets/key",
		"secrets//key",
		"secrets/./key",
		"secrets/key/",
		"secrets/key/.",
		"secrets/x/../key",
		"public/../secrets/key",
		"secrets\\key",
		"secrets/key\x00.txt",
		"%73ecrets/key",
		"secrets%2Fkey",
		"secrets%2fkey",
		"secrets/%6bey",
		"%2e/secrets/key",
		"public/%2e%2e/secrets/key",
		"%2Fsecrets/key",
		"C:/secrets/key",
		"c:secrets/key",
		"file:secrets/key",
		"file:/secrets/key",
		"file:///secrets/key",
	} {
		d := Decide(scope, Attempt{DimensionPaths, spelling})
		if d.Verdict != VerdictDenied || d.Code != CodeScopePathNotCanonical || d.Pattern != "" {
			t.Errorf("%q: %+v", spelling, d)
		}
		if got := pureForm(spelling); got != "secrets/key" {
			t.Errorf("pureForm(%q) = %q: the case is not a spelling of the denied file", spelling, got)
		}
	}
	for _, empty := range []string{"", "/", ".", "./", "//"} {
		if d := Decide(scope, Attempt{DimensionPaths, empty}); d.Verdict != VerdictDenied {
			t.Errorf("%q: %+v", empty, d)
		}
	}
}

// TestDecideRefusesAnEntryThatCanNeverMatch: a paths entry that is not
// canonical matches no accepted path. In a deny list it is a prohibition
// that does not exist, so every path attempt against the list is refused,
// and the decision names the entry.
func TestDecideRefusesAnEntryThatCanNeverMatch(t *testing.T) {
	allowAll := Tokens{Paths: []string{"**"}}
	key := Attempt{DimensionPaths, "public/readme.md"}
	for name, c := range map[string]struct {
		step    Step
		pattern string
	}{
		"skill deny":     {Step{Skill: &Scope{Allow: allowAll, Deny: Tokens{Paths: []string{"x/**", "/secrets/**"}}}}, "/secrets/**"},
		"playbook deny":  {Step{PlaybookDeny: &Tokens{Paths: []string{"secrets/"}}, Skill: &Scope{Allow: allowAll}}, "secrets/"},
		"inline step":    {Step{PlaybookDeny: &Tokens{Paths: []string{"./secrets/**"}}, Inline: true}, "./secrets/**"},
		"allowlist":      {Step{Skill: &Scope{Allow: Tokens{Paths: []string{"**", "/public/**"}}}}, "/public/**"},
		"playbook first": {Step{PlaybookDeny: &Tokens{Paths: []string{"a/../b"}}, Skill: &Scope{Allow: allowAll, Deny: Tokens{Paths: []string{"/c"}}}}, "a/../b"},
		"encoded":        {Step{Skill: &Scope{Allow: allowAll, Deny: Tokens{Paths: []string{"secrets%2F**"}}}}, "secrets%2F**"},
		"drive":          {Step{Skill: &Scope{Allow: allowAll, Deny: Tokens{Paths: []string{"C:/secrets/**"}}}}, "C:/secrets/**"},
	} {
		d := DecideStep(c.step, key)
		if d.Verdict != VerdictDenied || d.Code != CodeScopePathNotCanonical || d.Pattern != c.pattern || d.Prohibited() {
			t.Errorf("%s: %+v", name, d)
		}
	}
	// The entries of another dimension are names, not paths. The lists of a
	// skill apply to an inline step that has one.
	odd := &Scope{Allow: Tokens{Tools: []string{"/usr/bin/git"}, Paths: []string{"/x"}}}
	if d := Decide(odd, Attempt{DimensionTools, "/usr/bin/git"}); d.Verdict != VerdictAllowed {
		t.Errorf("%+v", d)
	}
	if d := DecideStep(Step{Inline: true, Skill: odd}, key); d.Code != CodeScopePathNotCanonical {
		t.Errorf("%+v", d)
	}
	// A limit is reported before the form of an entry.
	long := "/" + strings.Repeat("x", MaxPatternLength)
	if d := Decide(&Scope{Allow: Tokens{Paths: []string{"/x", long}}}, key); d.Code != CodeScopeLimit {
		t.Errorf("%+v", d)
	}
}

// TestDecideLeavesFoldingToTheCaller pins what the text of a path cannot
// decide. Whether these pairs name one file depends on the file system, so
// the package matches bytes and the caller folds (GA-8).
func TestDecideLeavesFoldingToTheCaller(t *testing.T) {
	scope := &Scope{Allow: Tokens{Paths: []string{"**"}}, Deny: Tokens{Paths: []string{"secrets/**", "caf\u00e9/**"}}}
	for _, p := range []string{
		"Secrets/key",        // another case
		"cafe\u0301/menu.md", // NFD of the NFC entry
		"secrets./key",       // Win32 drops a trailing dot
		"secrets/key::$DATA", // matches secrets/**; listed for the contrast below
	} {
		d := Decide(scope, Attempt{DimensionPaths, p})
		want := VerdictAllowed
		if strings.HasPrefix(p, "secrets/") {
			want = VerdictDenied
		}
		if d.Verdict != want {
			t.Errorf("%q: %+v", p, d)
		}
	}
}

// pureForm rewrites a path by the rules that need no file system. It cuts
// the path at a NUL byte as a C API does, decodes percent-encoding as a URL
// reader does (RFC 3986 section 2.1) until nothing is left to decode, reads
// a backslash as a separator, drops a drive letter or a URL scheme, removes
// "." and ".." segments and repeated or trailing separators, and makes the
// result relative. A path can name the file of its pure form on some
// platform, so two paths with one pure form are two spellings of one file.
//
// It is the test's oracle and shares no code with the package.
func pureForm(p string) string {
	for {
		before := p
		if i := strings.IndexByte(p, 0); i >= 0 {
			p = p[:i]
		}
		var b strings.Builder
		for i := 0; i < len(p); i++ {
			if p[i] == '%' && i+2 < len(p) {
				if hi, lo := strings.IndexByte(hexDigits, lower(p[i+1])), strings.IndexByte(hexDigits, lower(p[i+2])); hi >= 0 && lo >= 0 {
					b.WriteByte(byte(hi<<4 | lo))
					i += 2
					continue
				}
			}
			b.WriteByte(p[i])
		}
		if p = b.String(); p == before {
			break
		}
	}
	p = strings.ReplaceAll(p, "\\", "/")
	for {
		head, rest, ok := strings.Cut(p, ":")
		if !ok || strings.Contains(head, "/") {
			break
		}
		p = rest
	}
	return strings.TrimPrefix(path.Clean("/"+p), "/")
}

const hexDigits = "0123456789abcdef"

func lower(c byte) byte {
	if 'A' <= c && c <= 'F' {
		return c + 'a' - 'A'
	}
	return c
}

// TestDecideStepInlineWithASkill: a step that is marked inline and has a
// skill's scope is bounded by that scope, its deny list and its allowlist
// alike. Only a step with no scope at all is unbounded.
func TestDecideStepInlineWithASkill(t *testing.T) {
	skill := &Scope{Allow: Tokens{Tools: []string{"git", "shell"}}, Deny: Tokens{Tools: []string{"shell"}}}
	for _, c := range []struct {
		skill   *Scope
		tool    string
		verdict Verdict
		code    Code
	}{
		{skill, "git", VerdictAllowed, CodeScopeAllow},
		{skill, "shell", VerdictDenied, CodeScopeDeny},
		{skill, "curl", VerdictDenied, CodeScopeNoMatch},
		{&Scope{}, "git", VerdictDenied, CodeScopeNoMatch},
		{nil, "git", VerdictUnbounded, CodeScopeUnbounded},
	} {
		got := DecideStep(Step{Inline: true, Skill: c.skill}, Attempt{DimensionTools, c.tool})
		if got.Verdict != c.verdict || got.Code != c.code {
			t.Errorf("%s with %+v: %+v", c.tool, c.skill, got)
		}
		if used := DecideStep(Step{Skill: c.skill}, Attempt{DimensionTools, c.tool}); c.skill != nil && (used.Verdict != got.Verdict || used.Code != got.Code) {
			t.Errorf("%s: inline %+v, not inline %+v", c.tool, got, used)
		}
	}
}

// TestDecideDenyBesideAFault: a deny entry that matches is reported whatever
// is wrong with the lists, with the fault beside it. A fault with no match
// still refuses, and is then the code.
func TestDecideDenyBesideAFault(t *testing.T) {
	many := slices.Repeat([]string{"x"}, MaxPatterns+1)
	long := strings.Repeat("x", MaxPatternLength+1)
	secrets := Tokens{Paths: []string{"secrets/**"}}
	for name, c := range map[string]struct {
		step   Step
		source DenySource
		fault  Code
		entry  string
	}{
		"allow entry not canonical":             {Step{Skill: &Scope{Allow: Tokens{Paths: []string{"/public/**"}}, Deny: secrets}}, DenySkill, CodeScopePathNotCanonical, "/public/**"},
		"allowlist too long":                    {Step{Skill: &Scope{Allow: Tokens{Paths: many}, Deny: secrets}}, DenySkill, CodeScopeLimit, ""},
		"entry before it in the same deny list": {Step{Skill: &Scope{Deny: Tokens{Paths: []string{"/x", long, "secrets/**"}}}}, DenySkill, CodeScopeLimit, ""},
		"entry after it in the same deny list":  {Step{PlaybookDeny: &Tokens{Paths: []string{"secrets/**", "a//b"}}, Inline: true}, DenyPlaybook, CodeScopePathNotCanonical, "a//b"},
		"the other deny list too long":          {Step{PlaybookDeny: &Tokens{Paths: many}, Skill: &Scope{Deny: secrets}}, DenySkill, CodeScopeLimit, ""},
		"no fault":                              {Step{PlaybookDeny: &secrets, Skill: &Scope{Deny: secrets}}, DenyBoth, "", ""},
	} {
		d := DecideStep(c.step, Attempt{DimensionPaths, "secrets/key"})
		if d.Verdict != VerdictDenied || !d.Prohibited() || d.Source != c.source || d.Pattern != "secrets/**" || d.Fault != c.fault || d.FaultPattern != c.entry {
			t.Errorf("%s: %+v", name, d)
		}
		if c.fault == "" {
			continue
		}
		d = DecideStep(c.step, Attempt{DimensionPaths, "docs/readme.md"})
		if d.Verdict != VerdictDenied || d.Prohibited() || d.Code != c.fault || d.Pattern != c.entry || d.Fault != c.fault || d.FaultPattern != c.entry {
			t.Errorf("%s, no deny match: %+v", name, d)
		}
	}
}

// decideLists runs a path decision over newline-separated lists.
func decideLists(allow, deny, playbookDeny, token string) (Decision, []string, []string) {
	split := func(s string) []string {
		if s == "" {
			return nil
		}
		return strings.Split(s, "\n")
	}
	a, d, p := split(allow), split(deny), split(playbookDeny)
	dec := DecideStep(Step{PlaybookDeny: &Tokens{Paths: p}, Skill: &Scope{Allow: Tokens{Paths: a}, Deny: Tokens{Paths: d}}},
		Attempt{DimensionPaths, token})
	return dec, a, append(p, d...)
}

// FuzzDecide checks the decision against the reference matcher: an attempt
// is allowed only when an allow entry matches and no deny entry does, and
// every refusal has a code.
//
// It also checks that a path has one spelling. A path that is accepted is
// its own pure form, so no two accepted paths are spellings of one file by
// path rules alone; and a deny entry that matches the pure form of a path
// refuses that path however it is spelled, under an allowlist of "**".
func FuzzDecide(f *testing.F) {
	for _, spelling := range []string{
		"/secrets/key", "./secrets/key", "secrets//key", "secrets/key/", "secrets/x/../key", "secrets\\key",
		"secrets/key\x00", "%73ecrets/key", "secrets%2Fkey", "%252e/secrets/key", "C:/secrets/key", "file:/secrets/key",
		"secrets/key", "Secrets/key", "secrets/a:b", "secrets/100%",
	} {
		f.Add("**", "secrets/**", "", spelling)
		f.Add("**", "", "secrets/*", spelling)
	}
	f.Add("**", "/secrets/**", "", "secrets/key")
	f.Add("**", "", "secrets/", "secrets/key")
	f.Add("schema/**\n.well-known/key", "schema/secrets/**", "legal/**", "schema/secrets/k")
	f.Add("**", "", "", "a/../b")
	f.Add("*", "*", "*", "a")
	f.Add("", "**", "", "x")
	f.Fuzz(func(t *testing.T, allow, deny, playbookDeny, token string) {
		dec, allows, denies := decideLists(allow, deny, playbookDeny, token)
		if dec.Code == "" {
			t.Fatal("a decision has a code")
		}
		anyMatch := func(list []string) bool {
			return slices.ContainsFunc(list, func(p string) bool { return referenceMatch(p, token) })
		}
		switch dec.Verdict {
		case VerdictAllowed:
			if !anyMatch(allows) || anyMatch(denies) || !canonicalPath(token) {
				t.Fatalf("allowed against the rule: %q %q %q", allows, denies, token)
			}
			if !referenceMatch(dec.Pattern, token) || !slices.Contains(allows, dec.Pattern) {
				t.Fatalf("deciding pattern %q", dec.Pattern)
			}
		case VerdictDenied:
			if dec.Prohibited() {
				if !referenceMatch(dec.Pattern, token) || !slices.Contains(denies, dec.Pattern) || len(dec.Matches) == 0 {
					t.Fatalf("deny without a matching entry: %+v", dec)
				}
			} else if dec.Code == CodeScopeNoMatch && (anyMatch(allows) || anyMatch(denies)) {
				t.Fatalf("no_match although an entry matches: %q %q %q", allows, denies, token)
			}
		default:
			t.Fatalf("verdict %q for a step that uses a unit", dec.Verdict)
		}

		allowAll := Tokens{Paths: []string{"**"}}
		attempt := Attempt{DimensionPaths, token}
		pure := pureForm(token)
		if open := Decide(&Scope{Allow: allowAll}, attempt); open.Verdict == VerdictAllowed && pure != token {
			t.Fatalf("%q is accepted and is a spelling of %q", token, pure)
		}
		if pure == "" {
			return
		}
		entries := append([]string{pure}, denies...)
		if i := strings.IndexByte(pure, '/'); i > 0 {
			entries = append(entries, pure[:i]+"/**")
		}
		if i := strings.LastIndexByte(pure, '/'); i > 0 {
			entries = append(entries, pure[:i]+"/*")
		}
		for _, entry := range entries {
			if !MatchPath(entry, pure) {
				continue
			}
			if d := Decide(&Scope{Allow: allowAll, Deny: Tokens{Paths: []string{entry}}}, attempt); d.Verdict != VerdictDenied {
				t.Fatalf("deny entry %q matches %q, and its spelling %q is %s", entry, pure, token, d.Verdict)
			}
		}
	})
}
