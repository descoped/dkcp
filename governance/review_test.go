package governance_test

// Findings of an independent review of the governance package, one test for
// each. A comment states the defect as the review found it: the input, what
// the package returned and what it should return. Every test failed on the
// package that was reviewed; the defects are fixed, and the tests hold them
// fixed. The entries R1 to R11 are in docs/findings-inbox/governance-review.md.
// The model, the tables and the fuzz targets are in review_model_test.go.

import (
	"fmt"
	"slices"
	"testing"

	g "github.com/descoped/dkcp/governance"
)

func errorCodes(ds []g.Diagnostic) []g.Code {
	var out []g.Code
	for _, d := range ds {
		if d.Severity == g.SeverityError {
			out = append(out, d.Code)
		}
	}
	return out
}

// TestReviewCeilingThatBindsNothingIsNotAnError (R1, major).
//
// Input: a grant_ceiling in which no source resolves to a level (an empty
// sources list, or sources that cite entities with no authority_level), and
// a request with one more ceiling, a playbook step at commit.
//
// The package returns level commit with no diagnostic. The grant_ceiling
// has stopped binding and nothing says so.
//
// It should return none with grant_ceiling_no_binding_source. Evaluate's
// own doc comment says that "a declared grant_ceiling with no binding source"
// makes the result StatusNone, and finding GA-3 that such a block "is an
// error". The package does that only while nothing else in the request
// resolves to a level. So adding one input, the step's commit, raises the
// result from none to commit, which SPEC.md:1468-1470 says no single input
// can do ("a minimum cannot be raised by any single input").
func TestReviewCeilingThatBindsNothingIsNotAnError(t *testing.T) {
	std := g.StandardScale()
	step := g.InlineLevel{Label: "step:publish", Level: g.Level("commit")}
	cases := []struct {
		name string
		d    g.Declarations
		req  g.Request
	}{
		{"the root block has no sources",
			g.Declarations{Scale: std, Ceiling: &g.Ceiling{}},
			g.Request{}},
		{"every root source cites an entity without a level",
			g.Declarations{Scale: std, Agents: []g.Entity{{ID: "bot"}}, TaskTypes: []g.Entity{{ID: "triage"}},
				Ceiling: &g.Ceiling{Sources: []g.Source{{ID: "agent-ceiling", AgentRef: g.String("bot")}, {ID: "task-ceiling", TaskTypeRef: g.String("triage")}}}},
			g.Request{}},
		{"the block of the task type that the request names has no sources",
			g.Declarations{Scale: std, TaskTypes: []g.Entity{{ID: "triage", Ceiling: &g.Ceiling{}}}},
			g.Request{Subjects: []g.Subject{{Kind: g.RefTaskType, ID: "triage"}}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := g.Evaluate(g.Check(c.d), c.req)
			if before.Status != g.StatusNone || !slices.Contains(errorCodes(before.Diagnostics), g.CodeNoBindingSource) {
				t.Fatalf("without the step: %s %v; the package documents none", before.Status, before.Diagnostics)
			}
			with := c.req
			with.Levels = append(slices.Clone(c.req.Levels), step)
			after := g.Evaluate(g.Check(c.d), with)
			if after.Status != g.StatusNone || !slices.Contains(errorCodes(after.Diagnostics), g.CodeNoBindingSource) {
				t.Errorf("one more ceiling (a step at commit) changed the result from none to %s %q, diagnostics %v; want none with %s",
					after.Status, after.Level, after.Diagnostics, g.CodeNoBindingSource)
			}
		})
	}
}

// TestReviewCheckPassesACeilingThatBindsNothing (R1, the validator's side).
//
// Input: a manifest whose root grant_ceiling has no sources, and one whose
// task type declares such a block.
//
// Check returns no finding for either. The task type is not even warned
// about as authority_ceiling_undeclared (SPEC.md:1482-1485), because it does
// declare a grant_ceiling.
//
// It should report grant_ceiling_no_binding_source as an error. Check
// documents that it reports "every grant_ceiling block", Evaluate answers
// none for the same manifest, and RFC-0025:230 makes sources REQUIRED.
func TestReviewCheckPassesACeilingThatBindsNothing(t *testing.T) {
	std := g.StandardScale()
	for name, d := range map[string]g.Declarations{
		"root block":      {Scale: std, Ceiling: &g.Ceiling{}},
		"task type block": {Scale: std, TaskTypes: []g.Entity{{ID: "triage", Ceiling: &g.Ceiling{}}}},
		"sources that cite an agent without a level": {Scale: std, Agents: []g.Entity{{ID: "bot"}},
			Ceiling: &g.Ceiling{Sources: []g.Source{{ID: "agent-ceiling", AgentRef: g.String("bot")}}}},
	} {
		findings := g.Check(d).Findings()
		if !slices.ContainsFunc(findings, func(f g.Finding) bool { return f.Code == g.CodeNoBindingSource && f.Severity == g.SeverityError }) {
			t.Errorf("%s: Check reports %v, want an error %s", name, findings, g.CodeNoBindingSource)
		}
	}
}

// TestReviewMandatorySourcesCostQuadraticWork (R2, major).
//
// Input: 64 task types, each with a grant_ceiling of one source and 32
// mandatory_sources ids of its own: 64 entities and 2048 ids, every list far
// below MaxSources.
//
// Check returns 131072 findings: every mandatory id of the manifest is
// looked up in every block, and each miss is one finding. The output and the
// work grow with blocks times ids. Measured on this machine: 400 task types
// with 64 ids each (25600 ids, a manifest under 500 kB) give 10.24
// million findings, 1.6 s and 9.8 GB of allocation; Evaluate on the same
// shape with 256 subjects allocates 1.6 GB. A manifest inside the 1 MiB read
// limit can make Check allocate until the process is killed.
//
// It should be bounded. The package documents that "every input is bounded
// by the Max constants", and the project rule is "every graph walk a depth
// and count limit". No constant bounds the number of entities or the number
// of distinct mandatory ids across the manifest. More than MaxSources
// distinct mandatory ids can never be satisfied, since each must appear in
// every block and a block holds at most MaxSources sources, so that case can
// be refused once with grant_ceiling_too_many_sources.
func TestReviewMandatorySourcesCostQuadraticWork(t *testing.T) {
	const blocks, ids = 64, 32
	d := g.Declarations{Scale: g.StandardScale()}
	for i := range blocks {
		c := &g.Ceiling{Sources: []g.Source{{ID: "local", Level: g.Level("observe")}}}
		for j := range ids {
			c.Mandatory = append(c.Mandatory, fmt.Sprintf("policy-%d-%d", i, j))
		}
		d.TaskTypes = append(d.TaskTypes, g.Entity{ID: fmt.Sprint("t", i), Ceiling: c})
	}
	input := blocks * (2 + ids) // entities, sources and mandatory ids
	findings := g.Check(d).Findings()
	if len(findings) > 8*input {
		t.Errorf("%d entities with %d mandatory ids in all: Check returns %d findings, more than 8 times the %d things declared",
			blocks, blocks*ids, len(findings), input)
	}
}

// TestReviewEvaluateIgnoresErrorsItDoesNotReach (R3, major).
//
// Input: a manifest with a reference cycle between two task types, or with
// a task type whose grant_ceiling omits a mandatory source, and a request
// that names neither of them.
//
// Evaluate returns level commit with no diagnostic.
//
// SPEC.md:3702-3703 puts both conditions in the list that "MUST cause the
// parser to reject the manifest", and SPEC.md:1479-1480 says a mandatory
// source must appear "in every grant_ceiling block in the manifest". A
// rejected manifest gives no authority. Evaluate's doc comment says without
// a condition that "a reference cycle" and "a missing ... mandatory source"
// make the result StatusNone; it already reads every mandatory_sources list
// of the manifest, but checks only the blocks the request reaches. Check
// reports both errors, and nothing says a caller must run it first.
func TestReviewEvaluateIgnoresErrorsItDoesNotReach(t *testing.T) {
	std := g.StandardScale()
	org := g.Source{ID: "org-policy", Level: g.Level("commit")}
	cases := map[string]g.Declarations{
		"a cycle between two task types": {Scale: std,
			TaskTypes: []g.Entity{
				{ID: "a", Ceiling: &g.Ceiling{Sources: []g.Source{{ID: "via-b", TaskTypeRef: g.String("b")}}}},
				{ID: "b", Ceiling: &g.Ceiling{Sources: []g.Source{{ID: "via-a", TaskTypeRef: g.String("a")}}}},
			},
			Ceiling: &g.Ceiling{Sources: []g.Source{org}}},
		"a leaf block that omits a mandatory source": {Scale: std,
			TaskTypes: []g.Entity{
				{ID: "leaf", Ceiling: &g.Ceiling{Sources: []g.Source{{ID: "local", Level: g.Level("commit")}}}},
			},
			Ceiling: &g.Ceiling{Sources: []g.Source{org}, Mandatory: []string{"org-policy"}}},
	}
	for name, d := range cases {
		if !slices.ContainsFunc(g.Check(d).Findings(), func(f g.Finding) bool { return f.Severity == g.SeverityError }) {
			t.Fatalf("%s: Check reports no error", name)
		}
		if res := g.Evaluate(g.Check(d), g.Request{}); res.Status != g.StatusNone {
			t.Errorf("%s: Evaluate returns %s %q with diagnostics %v; the manifest must be rejected (SPEC.md:3702-3703)",
				name, res.Status, res.Level, res.Diagnostics)
		}
	}
}

// TestReviewDenyMatchHiddenByAnotherEntry (R4, minor).
//
// Input: a skill with deny.paths ["secrets/**"] and an allowlist that holds
// one entry in a refused form ("/public/**"), or more than MaxPatterns
// entries. The attempt is the path secrets/key, which the deny entry
// matches; both are in the accepted form.
//
// The package returns denied with action_scope_path_not_canonical (or
// action_scope_limit_exceeded), Prohibited() false, no source, no match.
//
// It should return the deny match: action_scope_deny_match, source skill.
// SPEC.md:2108-2110 says a token matching a deny list is denied "deny-first"
// and the matching source is named in the decision trace; DecideStep's doc
// comment says "Deny is checked first". The package checks the form and the
// size of every list before it matches the deny lists. That is finding GA-5
// working as written (one malformed entry refuses every path), and the
// verdict is right. What is lost is the kind of refusal: one slip in an
// allowlist switches off every prohibited-attempt event of the skill
// (SPEC.md:4891-4895, "one row per refused attempt"), and a runtime cannot
// tell this refusal from one that is not final.
func TestReviewDenyMatchHiddenByAnotherEntry(t *testing.T) {
	attempt := g.Attempt{Dimension: g.DimensionPaths, Token: "secrets/key"}
	deny := g.Tokens{Paths: []string{"secrets/**"}}
	long := make([]string, g.MaxPatterns+1)
	for i := range long {
		long[i] = fmt.Sprint("docs/", i)
	}
	for name, allow := range map[string][]string{
		"an allow entry with a leading slash": {"docs/**", "/public/**"},
		"an allowlist over MaxPatterns":       long,
	} {
		d := g.Decide(&g.Scope{Allow: g.Tokens{Paths: allow}, Deny: deny}, attempt)
		if d.Verdict != g.VerdictDenied {
			t.Fatalf("%s: %+v", name, d)
		}
		if d.Fault == "" {
			t.Errorf("%s: the error of the list is not reported beside the deny match: %+v", name, d)
		}
		if !d.Prohibited() || d.Source != g.DenySkill || d.Pattern != "secrets/**" {
			t.Errorf("%s: the deny entry secrets/** matches secrets/key, and the decision is %s (prohibited %v, source %q, pattern %q); want %s from the skill",
				name, d.Code, d.Prohibited(), d.Source, d.Pattern, g.CodeScopeDeny)
		}
	}
}

// TestReviewSubjectCountsAsAReference (R5, minor).
//
// Input: task types t1 to t9, each citing the next from its own
// grant_ceiling, so that 8 task_type_ref references lie below t1; t9
// declares explain. The request names t1 as its subject.
//
// The package returns none with grant_ceiling_reference_depth_exceeded.
//
// It should return level explain. MaxRefDepth is documented as "the longest
// chain of unit_ref, task_type_ref and agent_ref references that is followed
// from one source", and it is 8. Naming an entity as the subject of a
// request is not one of these references, but the package counts it as one,
// so the limit for a subject is 7. Finding GA-4 says the limit is "a
// property of the chain below an entity".
func TestReviewSubjectCountsAsAReference(t *testing.T) {
	m := chainManifest(g.MaxRefDepth, "explain")
	res := g.Evaluate(m.checked(), g.Request{Subjects: []g.Subject{{Kind: g.RefTaskType, ID: "t1"}}})
	if res.Status != g.StatusLevel || res.Level != "explain" {
		t.Errorf("a subject with %d references below it: %s %q %v; want level explain", g.MaxRefDepth, res.Status, res.Level, res.Diagnostics)
	}
	if want := modelEvaluate(m, g.Request{Subjects: []g.Subject{{Kind: g.RefTaskType, ID: "t1"}}}, nil); want.level != "explain" {
		t.Fatalf("the model disagrees with this test: %s", want)
	}
}

// TestReviewCheckLevelTakesARankFromAnotherScale (R6, minor).
//
// Input: a manifest with the scale [commit, prepare, suggest, explain,
// observe] and a ceiling of observe, its top level. The result of Evaluate
// (level observe, rank 4) is passed to CheckLevel with the fixed scale and
// the requested level commit.
//
// The package answers within_ceiling: it compares the rank of commit on the
// scale it was given (4) with the rank stored in the result (4).
//
// It should refuse. The result says its level is observe, and on the scale
// CheckLevel was given observe ranks 0, so the result was not made on that
// scale. CheckLevel and CapFor take the scale apart from the result it
// ranks; CapFor guards against this (it reads the table by name on the
// fixed scale only), CheckLevel does not, and a Result does not carry its
// scale. The fail-closed answer to a level and a rank that do not agree is
// a refusal.
func TestReviewCheckLevelTakesARankFromAnotherScale(t *testing.T) {
	reordered := g.NewScale([]string{"commit", "prepare", "suggest", "explain", "observe"})
	d := g.Declarations{Scale: reordered, Ceiling: &g.Ceiling{Sources: []g.Source{{ID: "org-policy", Level: g.Level("observe")}}}}
	res := g.Evaluate(g.Check(d), g.Request{})
	if res.Level != "observe" || res.Rank() != 4 {
		t.Fatalf("%+v", res)
	}
	if c := g.CheckLevel(g.StandardScale(), res, "commit"); c.Outcome != g.LevelRefused || c.Code != g.CodeScaleMismatch {
		t.Errorf("a result at level %q, rank %d, checked on the fixed scale for commit: %s; want refused", res.Level, res.Rank(), c.Outcome)
	}
}

// TestReviewInlineStepDropsTheSkillDeny (R7, minor).
//
// Input: a step with Inline set and a Skill whose deny.tools lists shell;
// the attempt is the tool shell. The spec does not forbid a step with both
// uses and action (SPEC.md:1984: "Either uses or action MUST be present"),
// and a caller that sets Inline from the presence of action builds exactly
// this value.
//
// The package returns unbounded: with Inline set it reads neither the
// allowlist nor the deny list of the skill.
//
// It should return the deny match. SPEC.md:2105 makes the deny list of a
// step the union of the playbook's and the used unit's, and a value that
// contradicts itself must be read as its most restrictive meaning (the
// package's own rule). The existing test TestDecideStepInlineIgnoresSkill
// pins the current behaviour and has to change with the fix.
func TestReviewInlineStepDropsTheSkillDeny(t *testing.T) {
	skill := &g.Scope{Allow: g.Tokens{Tools: []string{"git"}}, Deny: g.Tokens{Tools: []string{"shell"}}}
	d := g.DecideStep(g.Step{Inline: true, Skill: skill}, g.Attempt{Dimension: g.DimensionTools, Token: "shell"})
	if !d.Prohibited() {
		t.Errorf("the used unit denies shell, and the step is %s (%s); want %s", d.Verdict, d.Code, g.CodeScopeDeny)
	}
}

// TestReviewUnknownGrantScopeNeedsNoExpiry (R8, minor).
//
// Input: a grant scope that is not one of the three ("Standing", "standing "
// with a space, "permanent", the empty string), raising the mandatory source
// org-data-policy.
//
// GrantNeedsExpiry returns false: no expiry is needed.
//
// It should return true. SPEC.md:1594-1597 requires a forced expiry for a
// grant against a mandatory source "regardless of the declared scope", and
// a scope that cannot be read may be a standing one. The package's rule is
// that an unreadable value is read as the most restrictive one, and
// GrantScopeAllowed follows it for the same values.
func TestReviewUnknownGrantScopeNeedsNoExpiry(t *testing.T) {
	mandatory := []string{"org-risk-policy", "org-data-policy"}
	for _, scope := range []g.GrantScope{"Standing", "standing ", "permanent", ""} {
		if !g.GrantNeedsExpiry(scope, []string{"org-data-policy"}, mandatory) {
			t.Errorf("a grant of scope %q against a mandatory source needs no expiry", scope)
		}
	}
}

// TestReviewZeroSpendDecisionIsNotHeld (R9, minor).
//
// Input: the zero value of SpendDecision, which is what a caller holds when
// a code path returns before AdjudicatePurchase ran.
//
// Its Held field is false, which is the answer "the purchase may proceed".
//
// The zero value of a decision should be the refusal, as it is for
// Decision (verdict ""), LevelCheck (outcome "") and Result (status ""):
// SPEC.md:1936-1937, "Absence is not permission". A field named for the
// permissive answer (Passed or Cleared, false by default) would do it.
func TestReviewZeroSpendDecisionIsNotHeld(t *testing.T) {
	var d g.SpendDecision
	if !d.Held() {
		t.Errorf("the zero SpendDecision is not held: %+v", d)
	}
}

// TestReviewStepRefusedWithoutACode (R10, minor).
//
// Input: a playbook without load_eligible and a step that uses an eligible
// skill; and a unit of kind skill passed as the playbook.
//
// StepEnactable returns false, CheckStepEligibility and
// CheckUnitEligibility return no diagnostic, and the package has no code
// for "the playbook is not eligible".
//
// Every refusal should carry a code: the package documents "Every refusal
// carries a Code", and the project rule is "Fail closed, with a stable
// code". An enactor that refuses the step has nothing to record. The same
// holds for ValidLevelRequest and GrantScopeAllowed, which answer with a
// bare boolean.
func TestReviewStepRefusedWithoutACode(t *testing.T) {
	skill := g.Unit{ID: "run-tests", Kind: g.KindSkill, LoadEligible: g.Bool(true), HasActionScope: true}
	step := g.StepUse{StepID: "verify", Resolved: true, Target: skill}
	for name, playbook := range map[string]g.Unit{
		"a playbook without the grant":   {ID: "cut-release", Kind: g.KindPlaybook},
		"a skill passed as the playbook": {ID: "cut-release", Kind: g.KindSkill, LoadEligible: g.Bool(true), HasActionScope: true},
	} {
		if g.StepEnactable(playbook, step) {
			t.Fatalf("%s: the step is enactable", name)
		}
		if codes := g.StepRefusals(playbook, step); len(codes) == 0 || slices.Contains(codes, "") {
			t.Errorf("%s: the step is refused and no function gives a code for it", name)
		}
	}
}

// TestReviewGrantWithoutACeilingIsDroppedSilently (R11, minor).
//
// Input: a manifest with no grant_ceiling, a request with one inline level,
// and two grants: one names a source, one names a level that is not on the
// scale.
//
// EvaluateWithGrants returns no diagnostic at all.
//
// It should return grant_unknown_source and grant_unknown_level as
// warnings. Its doc comment says "a grant with an unknown level, and a
// source id the grant_ceiling does not have, are ignored with a warning",
// and it gives both warnings when a grant_ceiling exists. A caller that
// holds a grant learns nothing about why it had no effect.
func TestReviewGrantWithoutACeilingIsDroppedSilently(t *testing.T) {
	d := g.Declarations{Scale: g.StandardScale()}
	req := g.Request{Levels: []g.InlineLevel{{Label: "step", Level: g.Level("observe")}}}
	grants := []g.Grant{{Sources: []string{"org-policy"}, Level: "commit"}, {Sources: []string{"org-policy"}, Level: "execute"}}
	res := g.EvaluateWithGrants(g.Check(d), req, grants)
	var codes []g.Code
	for _, dg := range res.Diagnostics {
		codes = append(codes, dg.Code)
	}
	if !slices.Contains(codes, g.CodeGrantUnknownSource) || !slices.Contains(codes, g.CodeGrantUnknownLevel) {
		t.Errorf("two grants that raise nothing: diagnostics %v; want %s and %s", codes, g.CodeGrantUnknownSource, g.CodeGrantUnknownLevel)
	}
	// With a grant_ceiling the same grants are reported.
	d.Ceiling = &g.Ceiling{Sources: []g.Source{{ID: "other", Level: g.Level("observe")}}}
	if with := g.EvaluateWithGrants(g.Check(d), req, grants); len(with.Diagnostics) != 2 {
		t.Fatalf("with a grant_ceiling: %v", with.Diagnostics)
	}
}
