package author

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// TestIndexObeysTheIndexingField: an index of vectors is the searchable index
// that the permission index is about (SPEC.md §4.6c). A denial holds the unit
// back from the index, no override lifts it, and nothing else is held back. The
// file is a lasting copy, so cache-permanently counts too.
func TestIndexObeysTheIndexingField(t *testing.T) {
	for _, tc := range []struct {
		root, unit string
		reasons    []Code
	}{
		{"", "indexing: {deny: [index]}", []Code{CodeIndexDenied}},
		{"indexing: {deny: [index]}\n", "", []Code{CodeIndexDenied}},
		{"", "indexing: {deny: [cache-permanently]}", []Code{CodeCachePermanentlyDenied}},
		{"", "indexing: {deny: [cache-permanently, index]}", []Code{CodeIndexDenied, CodeCachePermanentlyDenied}},
		{"", "indexing: read-only", []Code{CodeIndexingReadOnly, CodeIndexDenied}},
		{"", "indexing: {deny: [index]}, sensitivity: confidential", []Code{CodeSensitivityConfidential, CodeIndexDenied}},
		// A deny list that cannot be read is the strictest value.
		{"", "indexing: {deny: [idnex]}", []Code{CodeReadDenied, CodeIndexingUnknown}},
		{"", "indexing: {deny: index}", []Code{CodeReadDenied, CodeIndexingUnknown}},
	} {
		p := policyFrom(t, tc.root, tc.unit)
		if got := MayIndex([]Policy{openPolicy(), p}, true); got.Send || got.Overridden || !slices.Equal(got.Reasons, tc.reasons) {
			t.Errorf("%s%s: %+v, want %v", tc.root, tc.unit, got, tc.reasons)
		}
		f := &fakeEmbedder{}
		c := &Client{Embedder: f, EmbedModel: "e"}
		_, err := c.EmbedUnits(context.Background(), []UnitText{{Text: "x", Policies: []Policy{openPolicy(), p}, IncludeSensitive: true}})
		var notSent *NotSentError
		if !errors.As(err, &notSent) || notSent.Code != CodeHeldBack || len(f.requests) != 0 {
			t.Errorf("%s%s: %v after %d calls", tc.root, tc.unit, err, len(f.requests))
		}
	}
	for _, unit := range []string{"indexing: {deny: [index, cache-permanently]}", "indexing: {allow: [read]}"} {
		p := policyFrom(t, "", unit)
		if send, sum := MaySend(p, false), MaySummarize(p, false); !send.Send || !sum.Send {
			t.Errorf("%s: a draft or a summary is held back: %+v %+v", unit, send, sum)
		}
	}
	if got := MayIndex([]Policy{policyFrom(t, "", "indexing: {deny: [reproduce-in-response, summarise], allow: [read]}")}, false); !got.Send || got.Reasons != nil {
		t.Errorf("other permissions: %+v", got)
	}
}
