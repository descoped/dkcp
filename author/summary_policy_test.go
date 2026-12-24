package author

import (
	"context"
	"reflect"
	"testing"
)

// TestSummarizeObeysTheDenial: Summarize performs the action that
// authority.summarize and indexing are about (SPEC.md §4.17, §4.6c).
func TestSummarizeObeysTheDenial(t *testing.T) {
	for _, c := range []struct{ name, root, unit string }{
		{"unit denied", "", "authority: {summarize: denied}"},
		{"root denied", "authority: {summarize: denied}\n", ""},
		{"unit requires approval", "", "authority: {summarize: requires_approval}"},
		{"indexing denies summarise", "", "indexing: {deny: [summarise]}"},
	} {
		t.Run(c.name, func(t *testing.T) {
			client, chat := scripted(`{"summary":"The page explains how clients authenticate."}`)
			unit := testUnit
			unit.Policy = policyFrom(t, c.root, c.unit)
			got, err := client.Summarize(context.Background(), SummarizeInput{Project: "demo", Unit: unit})
			if err == nil || chat.calls() != 0 {
				t.Errorf("summary %+v, error %v, after %d calls to the model", got, err, chat.calls())
			}
		})
	}
}

// TestSummarizeNeighbours: another permission does not count, and one that
// cannot be read is the strictest.
func TestSummarizeNeighbours(t *testing.T) {
	for unit, want := range map[string]bool{
		"authority: {summarize: initiative}":                        true,
		"indexing: {deny: [index, cache-permanently]}":              true,
		"authority: {modify: denied}":                               true,
		"authority: {summarize: [denied]}":                          false,
		"authority: {summarize: denied}, sensitivity: confidential": false,
	} {
		client, chat := scripted(`{"summary":"The page explains how clients authenticate."}`)
		u := testUnit
		u.Policy = policyFrom(t, "", unit)
		_, err := client.Summarize(context.Background(), SummarizeInput{Project: "demo", Unit: u})
		if (err == nil) != want || (chat.calls() == 1) != want {
			t.Errorf("%s: error %v after %d calls", unit, err, chat.calls())
		}
	}
}

// TestSummarizeOverride: includeSensitive covers an approval and no denial, and
// a draft of a unit that denies summaries is sent.
func TestSummarizeOverride(t *testing.T) {
	for unit, want := range map[string]Decision{
		"authority: {summarize: denied}":            {Reasons: []Code{CodeSummarizeDenied}},
		"authority: {summarize: requires_approval}": {Send: true, Reasons: []Code{CodeApprovalRequired}, Overridden: true},
	} {
		p := policyFrom(t, "", unit)
		if got := MaySend(p.forSummary(), true); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want %+v", unit, got, want)
		}
		if got := MaySend(p, false); !got.Send || got.Reasons != nil {
			t.Errorf("%s: a draft is held back: %+v", unit, got)
		}
	}
}
