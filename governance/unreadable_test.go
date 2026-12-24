package governance

import (
	"slices"
	"testing"
)

// Rule: a list that was written and could not be read is not an absent one
// (rule R3). In a deny object it refuses every attempt on its dimension that
// no readable entry matches, on a unit, on a playbook and for an inline
// step, and leaves the other dimensions alone.
func TestDecideUnreadableDeny(t *testing.T) {
	allow := Tokens{Tools: []string{"git", "sh"}, Paths: []string{"docs/**"}, Capabilities: []string{"net"}}
	token := map[Dimension]string{DimensionTools: "git", DimensionPaths: "docs/a.md", DimensionCapabilities: "net"}
	for _, broken := range dimensions {
		deny := Tokens{Tools: []string{"sh"}, Unreadable: []Dimension{broken}}
		for _, dim := range dimensions {
			a := Attempt{Dimension: dim, Token: token[dim]}
			steps := map[string]Step{
				"the unit":            {Skill: &Scope{Allow: allow, Deny: deny}},
				"the playbook":        {PlaybookDeny: &deny, Skill: &Scope{Allow: allow}},
				"an inline step":      {PlaybookDeny: &deny, Inline: true},
				"inline with a skill": {PlaybookDeny: &deny, Inline: true, Skill: &Scope{Allow: allow}},
			}
			for name, s := range steps {
				d := DecideStep(s, a)
				if refused := d.Verdict == VerdictDenied; refused != (dim == broken) {
					t.Errorf("%s, %s unreadable, attempt on %s: %+v", name, broken, dim, d)
				}
				if dim == broken && (d.Code != CodeScopeUnreadable || d.Fault != CodeScopeUnreadable || d.Prohibited()) {
					t.Errorf("%s, %s unreadable: %+v, want %s", name, broken, d, CodeScopeUnreadable)
				}
			}
		}
	}

	// A deny entry that can be read is still reported as the prohibition it is.
	d := Decide(&Scope{Allow: allow, Deny: Tokens{Tools: []string{"sh"}, Unreadable: []Dimension{DimensionTools}}}, Attempt{Dimension: DimensionTools, Token: "sh"})
	if !d.Prohibited() || d.Pattern != "sh" || d.Fault != CodeScopeUnreadable {
		t.Errorf("a match beside an unreadable entry: %+v", d)
	}
	// An allowlist too: the lost entry may be the one that makes the list an
	// error, as a path in another form does.
	allow.Unreadable = []Dimension{DimensionTools}
	if d := Decide(&Scope{Allow: allow}, Attempt{Dimension: DimensionTools, Token: "git"}); d.Code != CodeScopeUnreadable {
		t.Errorf("an unreadable allowlist allows: %+v", d)
	}
	if d := Decide(&Scope{Allow: allow}, Attempt{Dimension: DimensionPaths, Token: "docs/a.md"}); d.Verdict != VerdictAllowed {
		t.Errorf("an unreadable list of tools refuses a path: %+v", d)
	}
}

// Rule: a playbook whose deny, or that of a unit it uses, cannot be read is
// reported as an error (SPEC.md:2143).
func TestCheckPlaybookUnreadableDeny(t *testing.T) {
	broken := &Scope{Allow: Tokens{Tools: []string{"git"}}, Deny: Tokens{Unreadable: []Dimension{DimensionTools}}}
	whole := &Scope{Allow: Tokens{Tools: []string{"git"}}}
	for _, row := range []struct {
		name            string
		playbook, skill *Scope
		index           int
	}{{"the playbook", broken, whole, -1}, {"the used unit", whole, broken, 0}} {
		pl := CheckPlaybook(Playbook{
			Unit:    Unit{ID: "pb", Kind: KindPlaybook, LoadEligible: Bool(true)},
			Scope:   row.playbook,
			Steps:   []StepDecl{{ID: "a", Uses: String("s"), SuccessCondition: true}},
			Targets: map[string]StepTarget{"s": {Unit: Unit{ID: "s", Kind: KindSkill, LoadEligible: Bool(true)}, Scope: row.skill}},
		}, Check(Declarations{Units: []Entity{{ID: "pb"}, {ID: "s"}}}))
		var at []int
		for _, d := range pl.Diagnostics() {
			if d.Code == CodeScopeUnreadable && d.Severity == SeverityError {
				at = append(at, d.Index)
			}
		}
		if !slices.Equal(at, []int{row.index}) {
			t.Errorf("%s: %s at %v, want [%d]", row.name, CodeScopeUnreadable, at, row.index)
		}
		e := pl.Enactment(StepQuery{Step: "a", Attempts: []Attempt{{Dimension: DimensionTools, Token: "git"}}})
		if e.Enactable() || len(e.Reasons) != 1 || e.Reasons[0].Code != CodeScopeUnreadable {
			t.Errorf("%s: the attempt gives %+v", row.name, e.Reasons)
		}
	}
}

// Rule: a grant_ceiling that is written and cannot be read is in error,
// whatever its readable sources say, at the root and on an entity.
func TestCheckUnreadableCeiling(t *testing.T) {
	source := Source{ID: "org", Level: Level("commit")}
	for _, row := range []struct {
		name string
		d    Declarations
	}{
		{"the root block, nothing read", Declarations{Ceiling: &Ceiling{Unreadable: true}}},
		{"the root block, a source read", Declarations{Ceiling: &Ceiling{Sources: []Source{source}, Unreadable: true}}},
		{"the block of a task type", Declarations{TaskTypes: []Entity{{ID: "t", Ceiling: &Ceiling{Sources: []Source{source}, Unreadable: true}}}}},
	} {
		row.d.Scale, row.d.Units = StandardScale(), []Entity{{ID: "u", Level: Level("commit")}}
		res := Evaluate(Check(row.d), Request{Subjects: []Subject{{Kind: RefUnit, ID: "u"}}})
		if res.Status != StatusNone || !slices.Equal(diagCodes(res.Diagnostics), []Code{CodeCeilingUnreadable}) {
			t.Errorf("%s: %s, codes %v", row.name, res.Status, diagCodes(res.Diagnostics))
		}
	}
}

// Rule: a collection with an entry that cannot be read refuses every request:
// the entry may have set a ceiling, made a source mandatory, or repeated the
// id of an entry that can be read.
func TestCheckUnreadableEntity(t *testing.T) {
	for _, kind := range []RefKind{RefUnit, RefTaskType, RefAgent} {
		c := Check(Declarations{Scale: StandardScale(), Units: []Entity{{ID: "u", Level: Level("commit")}}, Unreadable: []RefKind{kind, kind}})
		res := Evaluate(c, Request{Subjects: []Subject{{Kind: RefUnit, ID: "u"}}})
		if res.Status != StatusNone || !slices.Equal(diagCodes(res.Diagnostics), []Code{CodeEntityUnreadable}) {
			t.Errorf("%s: %s, codes %v", kind, res.Status, diagCodes(res.Diagnostics))
		}
		if fs := c.Findings(); len(fs) != 1 || fs[0].Subject != string(kind) {
			t.Errorf("%s: findings %+v, want one that names the collection", kind, fs)
		}
	}
}
