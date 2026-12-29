package catalog

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
)

// TestEmptySearchHasAHint: a search without a result says why, with a code and a constant text, in the structured
// content and in a text block of its own.
func TestEmptySearchHasAHint(t *testing.T) {
	text := head +
		unitYAML("guide", "guide.md", "sensitivity: public", "hints: {token_estimate: 500}") +
		unitYAML("notes", "notes.md", "sensitivity: public", "hints: {token_estimate: 900}") +
		unitYAML("strict", "strict.md", "sensitivity: public", "triggers: [billing]", "not_for: [refunds]", "not_for_strict: true") +
		unitYAML("old", "old.md", "sensitivity: public", "triggers: [legacy]", "deprecated: true")
	cs := overMemory(t, newServer(t, open(t, writeTree(t, map[string]string{"knowledge.yaml": text}), options()), mcpserver.Config{}))
	for _, tc := range []struct {
		name     string
		args     map[string]any
		code     string // empty: there are results and no hint
		excluded map[string]int
	}{
		{"a result", map[string]any{"query": "handbook"}, "", map[string]int{"no_match": 1, "deprecated": 1}},
		{"no unit matches", map[string]any{"query": "zeppelin"}, "no_match", map[string]int{"no_match": 3, "deprecated": 1}},
		{"no unit matches, and a filter excludes some", map[string]any{"query": "legacy"}, "no_match", map[string]int{"no_match": 3, "deprecated": 1}},
		{"a filter excludes every unit", map[string]any{"query": "handbook", "audience": "operator"}, "filtered", map[string]int{"audience": 4}},
		{"a unit matches and is excluded", map[string]any{"terms": []string{"billing", "refunds"}}, "filtered",
			map[string]int{"no_match": 2, "not_for_strict": 1, "deprecated": 1}},
		{"no unit fits the budget", map[string]any{"query": "handbook", "max_token_budget": 100}, "over_budget",
			map[string]int{"over_budget": 2, "no_match": 1, "deprecated": 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "search_knowledge", Arguments: tc.args})
			if err != nil {
				t.Fatal(err)
			}
			out := search(t, cs, tc.args)
			if !maps.Equal(out.Excluded, tc.excluded) {
				t.Errorf("excluded %v, want %v", out.Excluded, tc.excluded)
			}
			var blocks []string
			for _, c := range res.Content {
				blocks = append(blocks, c.(*mcp.TextContent).Text)
			}
			if tc.code == "" {
				if len(out.Results) == 0 || out.Hint != nil || strings.Contains(strings.Join(blocks, ""), `"hint"`) {
					t.Errorf("%d results, hint %+v, text %q", len(out.Results), out.Hint, blocks)
				}
				return
			}
			if len(out.Results) != 0 || out.Hint == nil || out.Hint.Code != tc.code || out.Hint.Message == "" || out.Error != nil || res.IsError {
				t.Fatalf("%d results, hint %+v, error %+v", len(out.Results), out.Hint, out.Error)
			}
			var block struct{ Hint mcpserver.Hint }
			if len(blocks) != 2 || blocks[0] != "[]" || json.Unmarshal([]byte(blocks[1]), &block) != nil || block.Hint != *out.Hint {
				t.Errorf("text %q, want the empty list and the hint", blocks)
			}
			for _, id := range []string{"guide", "notes", "strict", "old"} {
				if strings.Contains(strings.Join(blocks, ""), id) {
					t.Errorf("the text names the unit %s: %q", id, blocks)
				}
			}
		})
	}
}

// TestHiddenUnitChangesNoCountAndNoHint: an answer is the same bytes with units above the limit of the server and
// without them, whatever the search is.
func TestHiddenUnitChangesNoCountAndNoHint(t *testing.T) {
	shown := unitYAML("guide", "guide.md", "sensitivity: public", "hints: {token_estimate: 500}")
	hidden := unitYAML("secret", "secret.md", "sensitivity: confidential", "triggers: [handbook, merger]", "hints: {token_estimate: 1}") +
		unitYAML("unlabelled", "unlabelled.md", "triggers: [handbook, merger]")
	answers := func(units string, args map[string]any) string {
		cs := overMemory(t, newServer(t, open(t, writeTree(t, map[string]string{"knowledge.yaml": head + units}), options()),
			mcpserver.Config{SensitivityMax: "public"}))
		res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "search_knowledge", Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(res)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	for _, args := range []map[string]any{
		{"query": "handbook"}, {"query": "merger"}, {"query": "zeppelin"}, {"query": "handbook", "audience": "operator"},
		{"query": "handbook", "max_token_budget": 10}, {"query": "handbook", "sensitivity_max": "restricted"},
	} {
		if with, without := answers(shown+hidden, args), answers(shown, args); with != without {
			t.Errorf("%v:\nwith hidden units %s\nwithout           %s", args, with, without)
		}
		// A manifest has at least one unit, so with only hidden units the answer is the same for any number of them.
		if two, one := answers(hidden, args), answers(unitYAML("other", "other.md"), args); two != one {
			t.Errorf("only hidden units, %v:\ntwo %s\none %s", args, two, one)
		}
	}
}

// TestSearchAnswerDoesNotGrowWithTheManifest: the units that do not match add a number to an answer and no list.
func TestSearchAnswerDoesNotGrowWithTheManifest(t *testing.T) {
	size := func(others int) int {
		text := head + unitYAML("guide", "guide.md")
		for i := range others {
			text += unitYAML(fmt.Sprintf("other-%d", i), fmt.Sprintf("other-%d.md", i), "triggers: [something]")
		}
		cs := overMemory(t, newServer(t, open(t, writeTree(t, map[string]string{"knowledge.yaml": text}), options()), mcpserver.Config{}))
		res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "search_knowledge", Arguments: map[string]any{"query": "handbook"}})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(res)
		if err != nil {
			t.Fatal(err)
		}
		return len(raw)
	}
	// One more digit for each power of ten.
	if few, many := size(1), size(300); many > few+2 {
		t.Errorf("%d bytes with 1 other unit, %d bytes with 300", few, many)
	}
}
