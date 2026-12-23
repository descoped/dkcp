package author

import (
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
		{"access public", Policy{Access: "public"}, nil},
		{"access authenticated", Policy{Access: "authenticated"}, nil},
		{"access restricted", Policy{Access: "restricted"}, []Code{CodeAccessRestricted}},
		{"access misspelled", Policy{Access: "restrcted"}, []Code{CodeAccessUnknown}},
		{"sensitivity public", Policy{Sensitivity: "public"}, nil},
		{"sensitivity internal", Policy{Sensitivity: "internal"}, nil},
		{"sensitivity confidential", Policy{Sensitivity: "confidential"}, []Code{CodeSensitivityConfidential}},
		{"sensitivity restricted", Policy{Sensitivity: "restricted"}, []Code{CodeSensitivityRestricted}},
		{"sensitivity misspelled", Policy{Sensitivity: "secret"}, []Code{CodeSensitivityUnknown}},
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
