package governance

import (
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
	// An attempted token over the limit is refused, also by "**".
	token := strings.Repeat("a", MaxTokenLength+1)
	if d := Decide(&Scope{Allow: Tokens{Paths: []string{"**"}}}, Attempt{DimensionPaths, token}); d.Code != CodeScopeTokenInvalid {
		t.Errorf("%+v", d)
	}
}

// TestDecideStepInlineIgnoresSkill: an inline step names no unit, so a
// scope passed with it is not read.
func TestDecideStepInlineIgnoresSkill(t *testing.T) {
	skill := &Scope{Allow: Tokens{Tools: []string{"git"}}, Deny: Tokens{Tools: []string{"git"}}}
	d := DecideStep(Step{Inline: true, Skill: skill}, Attempt{DimensionTools, "git"})
	if d.Verdict != VerdictUnbounded || d.Code != CodeScopeUnbounded {
		t.Errorf("%+v", d)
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
func FuzzDecide(f *testing.F) {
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
	})
}
