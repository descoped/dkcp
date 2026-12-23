package author

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// TestMaySend has one case per value of the three fields that limit, and the
// combinations that matter.
func TestMaySend(t *testing.T) {
	cases := []struct {
		name    string
		policy  Policy
		reasons []Code
	}{
		{"nothing declared", Policy{}, nil},
		{"indexing open", Policy{Indexing: "open"}, nil},
		{"indexing none", Policy{Indexing: "none"}, []Code{CodeIndexingNone}},
		{"indexing no-train", Policy{Indexing: "no-train"}, []Code{CodeIndexingNoTrain}},
		{"indexing read-only", Policy{Indexing: "read-only"}, []Code{CodeIndexingReadOnly}},
		{"indexing misspelled", Policy{Indexing: "no_train"}, []Code{CodeIndexingUnknown}},
		{"indexing in capitals", Policy{Indexing: "None"}, []Code{CodeIndexingUnknown}},
		{"structured: train denied", Policy{IndexingDeny: []string{"train"}}, []Code{CodeIndexingDenied}},
		{"structured: read denied", Policy{IndexingDeny: []string{"index", "read"}}, []Code{CodeIndexingDenied}},
		{"structured: sharing denied", Policy{IndexingDeny: []string{"share-externally"}}, []Code{CodeIndexingDenied}},
		{"structured: only indexing denied", Policy{IndexingDeny: []string{"index", "cache-permanently"}}, nil},
		{
			"structured: the permissions that do not hold back",
			Policy{IndexingDeny: []string{"index", "reproduce-in-response", "cache-permanently", "summarise"}}, nil,
		},
		{"structured: empty deny list", Policy{IndexingDeny: []string{}}, nil},
		{"structured: permission misspelled", Policy{IndexingDeny: []string{"trian"}}, []Code{CodeIndexingUnknown}},
		{"structured: permission in capitals", Policy{IndexingDeny: []string{"Train"}}, []Code{CodeIndexingUnknown}},
		{
			"structured: denied and misspelled",
			Policy{IndexingDeny: []string{"read", "shareexternally"}}, []Code{CodeIndexingDenied, CodeIndexingUnknown},
		},
		{
			"shorthand and deny list both undefined: one reason",
			Policy{Indexing: "closed", IndexingDeny: []string{"everything"}}, []Code{CodeIndexingUnknown},
		},
		{"access public", Policy{Access: "public"}, nil},
		{"access authenticated", Policy{Access: "authenticated"}, nil},
		{"access restricted", Policy{Access: "restricted"}, []Code{CodeAccessRestricted}},
		{"access misspelled", Policy{Access: "restrcted"}, []Code{CodeAccessUnknown}},
		{"access in capitals", Policy{Access: "Restricted"}, []Code{CodeAccessUnknown}},
		{"access with a value of another field", Policy{Access: "internal"}, []Code{CodeAccessUnknown}},
		{"sensitivity public", Policy{Sensitivity: "public"}, nil},
		{"sensitivity internal", Policy{Sensitivity: "internal"}, nil},
		{"sensitivity confidential", Policy{Sensitivity: "confidential"}, []Code{CodeSensitivityConfidential}},
		{"sensitivity restricted", Policy{Sensitivity: "restricted"}, []Code{CodeSensitivityRestricted}},
		{"sensitivity misspelled", Policy{Sensitivity: "secret"}, []Code{CodeSensitivityUnknown}},
		{"sensitivity in capitals", Policy{Sensitivity: "Confidential"}, []Code{CodeSensitivityUnknown}},
		{
			"every field limits",
			Policy{Indexing: "none", IndexingDeny: []string{"read"}, Access: "restricted", Sensitivity: "restricted"},
			[]Code{CodeIndexingNone, CodeIndexingDenied, CodeAccessRestricted, CodeSensitivityRestricted},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := MaySend(tc.policy, false)
			if got.Send != (len(tc.reasons) == 0) || !slices.Equal(got.Reasons, tc.reasons) || got.Overridden {
				t.Errorf("MaySend = %+v, want reasons %v", got, tc.reasons)
			}
		})
	}
}

// TestMaySendOverride: the override sends what the policy would hold back,
// and still says what it overrode. It changes nothing for a unit that may be
// sent anyway.
func TestMaySendOverride(t *testing.T) {
	got := MaySend(Policy{Sensitivity: "confidential", Access: "restricted"}, true)
	if !got.Send || !got.Overridden || !slices.Equal(got.Reasons, []Code{CodeAccessRestricted, CodeSensitivityConfidential}) {
		t.Errorf("MaySend with the override = %+v", got)
	}
	got = MaySend(Policy{Indexing: "open"}, true)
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
	unit.Policy = Policy{Sensitivity: "confidential", Access: "restricted"}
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
