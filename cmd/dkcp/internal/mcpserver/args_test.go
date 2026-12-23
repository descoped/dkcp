package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestDuplicateKeysAreRefused checks the rule on the arguments document
// itself: a key twice in one object is an error at every depth, and the
// same key in two different objects is not.
func TestDuplicateKeysAreRefused(t *testing.T) {
	deep := func(n int) string { return strings.Repeat(`{"a":`, n) + "1" + strings.Repeat("}", n) }
	tests := []struct {
		name string
		raw  string
		ok   bool
		key  string
	}{
		{"no arguments", ``, true, ""},
		{"null", `null`, true, ""},
		{"an empty object", `{}`, true, ""},
		{"distinct keys", `{"query":"a","limit":2,"terms":["a","a"]}`, true, ""},
		{"the same key in two objects", `{"x":{"k":1},"y":{"k":2},"z":[{"k":1},{"k":2}]}`, true, ""},
		{"the same string as a key and as a value", `{"query":"query","terms":["terms","query"]}`, true, ""},
		{"a key twice", `{"query":"a","query":"b"}`, false, "query"},
		{"a key twice with the same value", `{"limit":1,"limit":1}`, false, "limit"},
		{"a key twice, far apart", `{"query":"a","limit":1,"terms":[],"query":"b"}`, false, "query"},
		{"a key twice, once escaped", `{"query":"a","\u0071uery":"b"}`, false, "query"},
		{"an unknown key twice", `{"zzz":1,"zzz":2}`, false, "zzz"},
		{"the empty key twice", `{"":1,"":2}`, false, ""},
		{"a key twice in a nested object", `{"x":{"k":1,"k":2}}`, false, "k"},
		{"a key twice in an object in a list", `{"terms":[{"k":1,"k":2}]}`, false, "k"},
		{"a key twice after a nested object closed", `{"a":{"b":1},"a":2}`, false, "a"},
		{"a key twice after a nested list closed", `{"a":[1,[2]],"a":2}`, false, "a"},
		{"a key twice with a number too large to hold", `{"limit":1e999,"limit":2}`, false, "limit"},
		{"nested to the limit", deep(maxArgumentDepth), true, ""},
		{"nested past the limit", deep(maxArgumentDepth + 1), false, ""},
		{"a list", `["query"]`, false, ""},
		{"a string", `"query"`, false, ""},
		{"not JSON", `{"query":`, false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args, info := parseArgs(json.RawMessage(tt.raw))
			if tt.ok {
				if info != nil || args == nil {
					t.Fatalf("refused: %+v", info)
				}
				return
			}
			if info == nil || info.Code != CodeInvalidArguments {
				t.Fatalf("accepted, or refused without the code: %+v", info)
			}
			if tt.key != "" && info.Data["argument"] != tt.key {
				t.Errorf("the error names %v, want %q", info.Data["argument"], tt.key)
			}
		})
	}
}

// TestToolsRefuseDuplicateArguments sends a repeated argument to every
// tool. The JSON decoder would keep the last value and say nothing.
func TestToolsRefuseDuplicateArguments(t *testing.T) {
	f := docsFixture()
	cs := connect(t, f, testConfig())
	calls := map[string]string{
		ToolSearch:        `{"query":"deploy","query":"logo"}`,
		ToolGetUnit:       `{"unit_id":"deploy-guide","unit_id":"logo"}`,
		ToolListManifests: `{"as_of":"2026-06-15","as_of":"2020-01-01"}`,
	}
	for tool, arguments := range calls {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: json.RawMessage(arguments)})
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		var env struct {
			Results []json.RawMessage `json:"results"`
			Error   *ErrorInfo        `json:"error"`
		}
		if err := json.Unmarshal([]byte(raw(t, res.StructuredContent)), &env); err != nil {
			t.Fatal(err)
		}
		if !res.IsError || env.Error == nil || env.Error.Code != CodeInvalidArguments || len(env.Results) != 0 {
			t.Errorf("%s with a repeated argument: %s", tool, raw(t, res))
		}
	}
	if n := len(f.searches) + f.readCount(); n != 0 {
		t.Errorf("the catalog was asked %d times for calls that are refused", n)
	}
	// The same arguments, each given once, are served.
	if res := call(t, cs, ToolGetUnit, map[string]any{"unit_id": "deploy-guide"}, nil); res.IsError {
		t.Errorf("get_unit: %s", raw(t, res))
	}
}
