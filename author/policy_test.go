package author

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
)

// policyFrom reads the policy of a unit from a manifest with the root fields
// and the unit fields, which are written as the entries of a YAML mapping.
func policyFrom(t testing.TB, root, unit string) Policy {
	t.Helper()
	m, ds := manifest.Parse([]byte("project: demo\n"+root+"units:\n  - {id: u, path: a.md, "+unit+"}\n"), document.Limits{})
	if m == nil || len(m.Units.Value()) != 1 {
		t.Fatalf("no unit: %v", ds)
	}
	return PolicyOf(m, &m.Units.Value()[0])
}

// openPolicy is the policy of a unit that declares no limit.
func openPolicy() Policy { return PolicyOf(&manifest.Manifest{}, &manifest.Unit{}) }

// TestMaySend has one case per value of each field that limits, in the unit
// and at the root, and the combinations that matter.
func TestMaySend(t *testing.T) {
	everyRestriction := []Code{CodeApprovalRequired, CodeNoExternalLLM, CodeNoLogging, CodeNoCrossBorder, CodeNoAITraining, CodeAuditRequired}
	cases := []struct {
		root, unit string
		reasons    []Code
	}{
		{"", "", nil},

		{"", "authority: {read: initiative}", nil},
		{"", "authority: {share_externally: denied, modify: denied}", nil},
		{"", "authority: {read: denied}", []Code{CodeReadDenied}},
		{"", "authority: {read: Denied}", []Code{CodeReadDenied}},
		{"", "authority: {read: requires_approval}", []Code{CodeApprovalRequired}},
		{"authority: {read: denied}\n", "", []Code{CodeReadDenied}},
		{"", "delegation: {max_depth: 0}", []Code{CodeReadDenied}},
		{"", "delegation: {human_in_the_loop: {required: true}}", []Code{CodeApprovalRequired}},

		{"", "compliance: {restrictions: [human-approval-required]}", []Code{CodeApprovalRequired}},
		{"", "compliance: {restrictions: [no-external-llm]}", []Code{CodeNoExternalLLM}},
		{"", "compliance: {restrictions: [no-logging]}", []Code{CodeNoLogging}},
		{"", "compliance: {restrictions: [no-cross-border]}", []Code{CodeNoCrossBorder}},
		{"", "compliance: {restrictions: [no-ai-training]}", []Code{CodeNoAITraining}},
		{"", "compliance: {restrictions: [audit-required]}", []Code{CodeAuditRequired}},
		{"", "compliance: {restrictions: [no-external-lm, no-training]}", []Code{CodeRestrictionUnknown}},
		{"", "compliance: {restrictions: no-logging}", everyRestriction},
		{"compliance: {restrictions: [no-external-llm]}\n", "compliance: {sensitivity: public}", []Code{CodeNoExternalLLM}},
		{"", "compliance: {data_residency: [EU]}", nil},

		{"", "indexing: open", nil},
		{"", "indexing: none", []Code{CodeReadDenied, CodeIndexingNone}},
		{"", "indexing: no-train", []Code{CodeIndexingNoTrain}},
		{"", "indexing: read-only", []Code{CodeIndexingReadOnly}},
		{"", "indexing: no_train", []Code{CodeReadDenied, CodeIndexingUnknown}},
		{"", "indexing: None", []Code{CodeReadDenied, CodeIndexingUnknown}},
		{"", "indexing: 7", []Code{CodeReadDenied, CodeIndexingUnknown}},
		{"indexing: no-train\n", "", []Code{CodeIndexingNoTrain}},
		{"indexing: no-train\n", "indexing: open", nil},
		{"", "indexing: {deny: [train]}", []Code{CodeIndexingDenied}},
		{"", "indexing: {deny: [index, read, train]}", []Code{CodeReadDenied, CodeIndexingDenied}},
		{"", "indexing: {deny: [share-externally]}", []Code{CodeIndexingDenied}},
		{"", "indexing: {deny: [index, reproduce-in-response, cache-permanently, summarise]}", nil},
		{"", "indexing: {deny: []}", nil},
		{"", "indexing: {allow: [index]}", nil},
		{"", "indexing: {deny: [trian]}", []Code{CodeReadDenied, CodeIndexingUnknown}},

		{"", "access: public", nil},
		{"", "access: authenticated", nil},
		{"", "access: restricted", []Code{CodeAccessRestricted}},
		{"", "access: restrcted", []Code{CodeAccessUnknown}},
		{"", "access: Restricted", []Code{CodeAccessUnknown}},
		{"", "access: [public]", []Code{CodeAccessUnknown}},

		{"", "sensitivity: public", nil},
		{"", "sensitivity: internal", nil},
		{"", "sensitivity: confidential", []Code{CodeSensitivityConfidential}},
		{"", "sensitivity: restricted", []Code{CodeSensitivityRestricted}},
		{"", "sensitivity: secret", []Code{CodeSensitivityUnknown}},
		{"", "sensitivity: Confidential", []Code{CodeSensitivityUnknown}},
		{"", "compliance: {sensitivity: confidential}", []Code{CodeSensitivityConfidential}},
		{"compliance: {sensitivity: restricted}\n", "", []Code{CodeSensitivityRestricted}},
		{"visibility: {default: confidential}\n", "sensitivity: public", []Code{CodeSensitivityConfidential}},
		{"visibility: {default: secret}\n", "", []Code{CodeSensitivityUnknown}},

		{"", "authority: {read: denied}, indexing: none, access: restricted, sensitivity: restricted, compliance: {restrictions: [no-logging]}",
			[]Code{CodeReadDenied, CodeNoLogging, CodeIndexingNone, CodeAccessRestricted, CodeSensitivityRestricted}},
	}
	for _, tc := range cases {
		t.Run(tc.root+tc.unit, func(t *testing.T) {
			got := MaySend(policyFrom(t, tc.root, tc.unit), false)
			if got.Send != (len(tc.reasons) == 0) || !slices.Equal(got.Reasons, tc.reasons) || got.Overridden {
				t.Errorf("MaySend = %+v, want reasons %v", got, tc.reasons)
			}
		})
	}
}

// TestPolicyIsReadFromAManifest: a policy that nobody read holds the unit
// back, and a unit that the manifest does not have yet gets the root defaults.
func TestPolicyIsReadFromAManifest(t *testing.T) {
	var m manifest.Manifest
	for name, p := range map[string]Policy{"zero": {}, "no manifest": PolicyOf(nil, &manifest.Unit{}), "no unit": PolicyOf(&m, nil)} {
		for _, override := range []bool{false, true} {
			if got := MaySend(p, override); got.Send || got.Overridden || !slices.Equal(got.Reasons, []Code{CodePolicyMissing}) {
				t.Errorf("%s, override %t: %+v, want %s", name, override, got, CodePolicyMissing)
			}
		}
	}
	limited, _ := manifest.Parse([]byte("project: demo\nauthority: {read: denied}\nunits: []\n"), document.Limits{})
	if got := MaySend(PolicyOf(limited, &manifest.Unit{}), false); !slices.Equal(got.Reasons, []Code{CodeReadDenied}) {
		t.Errorf("a new unit under a root that denies reading: %+v", got)
	}

	client, chat := scripted(encode(t, validDraft()))
	unit := testUnit
	unit.Policy = Policy{}
	_, err := client.Draft(context.Background(), DraftInput{Unit: unit, Others: testOthers})
	var notSent *NotSentError
	if !errors.As(err, &notSent) || !slices.Equal(notSent.Reasons, []Code{CodePolicyMissing}) || chat.calls() != 0 {
		t.Errorf("a unit without a policy: %v after %d calls", err, chat.calls())
	}
}

// TestMaySendOverride: the override sends what the policy would hold back,
// and still says what it overrode. It changes nothing for a unit that may be
// sent anyway, and it does not lift a denial.
func TestMaySendOverride(t *testing.T) {
	got := MaySend(policyFrom(t, "", "authority: {read: requires_approval}, access: restricted"), true)
	if !got.Send || !got.Overridden || !slices.Equal(got.Reasons, []Code{CodeApprovalRequired, CodeAccessRestricted}) {
		t.Errorf("MaySend with the override = %+v", got)
	}
	for _, denied := range []string{"authority: {read: denied}", "indexing: none", "indexing: {deny: [read]}", "delegation: {max_depth: 0}"} {
		got = MaySend(policyFrom(t, "", denied+", access: restricted"), true)
		if got.Send || got.Overridden || !slices.Contains(got.Reasons, CodeReadDenied) || !slices.Contains(got.Reasons, CodeAccessRestricted) {
			t.Errorf("MaySend for %s with the override = %+v", denied, got)
		}
	}
	got = MaySend(policyFrom(t, "", "indexing: open"), true)
	if !got.Send || got.Overridden || got.Reasons != nil {
		t.Errorf("MaySend for an open unit with the override = %+v", got)
	}
}

// TestOperationsObeyThePolicy: every operation holds back a unit that its
// own policy does not let out, without a call, a cache read or a count as a
// call; the override sends it.
func TestOperationsObeyThePolicy(t *testing.T) {
	cache, _ := openCache(t)
	client, chat := scripted(encode(t, validDraft()))
	client.Cache = cache
	ctx := context.Background()

	// The answer is in the cache from a run with the override.
	unit := testUnit
	unit.Policy = policyFrom(t, "", "sensitivity: confidential, access: restricted")
	client.IncludeSensitive = true
	if _, err := client.Draft(ctx, DraftInput{Unit: unit, Others: testOthers}); err != nil {
		t.Fatal(err)
	}
	if chat.calls() != 1 {
		t.Fatalf("%d calls with the override, want 1", chat.calls())
	}

	client.IncludeSensitive = false
	_, draftErr := client.Draft(ctx, DraftInput{Unit: unit, Others: testOthers})
	_, reviewErr := client.Review(ctx, ReviewInput{Unit: unit, Current: testFields})
	_, summaryErr := client.Summarize(ctx, SummarizeInput{Unit: unit})
	_, evalErr := client.GenerateEval(ctx, EvalInput{Unit: unit, Current: testFields})
	for name, err := range map[string]error{"draft": draftErr, "review": reviewErr, "summarize": summaryErr, "eval generate": evalErr} {
		var notSent *NotSentError
		if !errors.As(err, &notSent) || notSent.Code != CodeHeldBack ||
			!slices.Equal(notSent.Reasons, []Code{CodeAccessRestricted, CodeSensitivityConfidential}) {
			t.Errorf("%s: %v, want held_back with the two reasons", name, err)
		}
	}
	if chat.calls() != 1 {
		t.Errorf("%d calls, want 1: a unit that is held back must not be sent", chat.calls())
	}
	if usage := client.Usage(); usage.HeldBack != 4 || usage.Calls != 1 || usage.CacheHits != 0 {
		t.Errorf("usage = %+v", usage)
	}

	// A dry run does not count a unit that would not be sent.
	client.DryRun = true
	if _, err := client.Draft(ctx, DraftInput{Unit: unit}); IsDryRun(err) {
		t.Error("a held-back unit was counted by the dry run")
	}
}
